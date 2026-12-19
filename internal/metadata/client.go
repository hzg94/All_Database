package metadata

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"jumai/internal/model"
	"jumai/internal/netutil"
)

var (
	ErrMetadataNotFound = errors.New("未找到匹配的影视元数据")
	ErrAPIKeyMissing    = errors.New("尚未配置 TMDB API Key 或 Read Access Token")
	ErrImageDisallowed  = errors.New("不允许代理非白名单域名的图片地址")
)

const (
	defaultBrowserUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	mobileBrowserUA  = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1"
)

// ImageFetchResult holds fetched image bytes along with HTTP/cache metadata.
type ImageFetchResult struct {
	Data        []byte
	ContentType string
	ETag        string
	CacheStatus string // "HIT-MEM" | "HIT-DISK" | "MISS" | "BYPASS"
}

// Provider manages TMDB and Douban metadata retrieval, hybrid fusion, two-tier (L1 memory + L2 disk) TTL caching, and anti-hotlink image proxying.
type Provider struct {
	cacheDir      string
	cacheMu       sync.Mutex
	cfg           model.MetadataConfig
	generation    uint64
	memData       *lruCache[memDataEntry]
	memImages     *lruCache[memImageEntry]
	diskIndex     map[string]*diskRecord
	hits          int64
	memoryHits    int64
	diskHits      int64
	misses        int64
	lastWarmedAt  time.Time
	lastPrunedAt  time.Time
	lastClearedAt time.Time

	listFlights   *flightGroup[[]model.CatalogSeriesItem]
	detailFlights *flightGroup[model.CatalogSeriesItem]
	imageFlights  *flightGroup[ImageFetchResult]
}

// NewProvider creates an in-memory-only metadata Provider (suitable for ephemeral runs and unit tests).
func NewProvider() *Provider {
	return NewProviderWithCacheDir("")
}

// NewProviderWithCacheDir creates a metadata Provider backed by L1 LRU memory cache and L2 persistent disk cache under cacheDir.
func NewProviderWithCacheDir(cacheDir string) *Provider {
	p := &Provider{
		cacheDir:      strings.TrimSpace(cacheDir),
		memData:       newLRUCache[memDataEntry](maxMemoryDataEntries, 0),
		memImages:     newLRUCache[memImageEntry](maxMemoryImageEntries, maxMemoryImageBytes),
		diskIndex:     make(map[string]*diskRecord),
		listFlights:   newFlightGroup[[]model.CatalogSeriesItem](),
		detailFlights: newFlightGroup[model.CatalogSeriesItem](),
		imageFlights:  newFlightGroup[ImageFetchResult](),
	}
	if p.cacheDir != "" {
		p.initDiskCache()
	}
	return p
}

var (
	customTransportMu sync.RWMutex
	customTransport   http.RoundTripper
)

// SetCustomTransport overrides the underlying HTTP RoundTripper (used for offline/sandboxed unit & integration tests).
func SetCustomTransport(rt http.RoundTripper) {
	customTransportMu.Lock()
	customTransport = rt
	customTransportMu.Unlock()
}

func buildHTTPClient(cfg model.MetadataConfig, timeout time.Duration) *http.Client {
	customTransportMu.RLock()
	rt := customTransport
	customTransportMu.RUnlock()
	return netutil.BuildProxyHTTPClient(netutil.ProxyClientOptions{
		Timeout:         timeout,
		ProxyURL:        cfg.HttpProxy,
		CustomTransport: rt,
	})
}

// IsAllowedImageURL verifies that an image URL belongs to TMDB, Douban, or a configured custom metadata host.
func IsAllowedImageURL(rawURL string, cfg model.MetadataConfig) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	allowedSuffixes := []string{
		"doubanio.com",
		"douban.com",
		"tmdb.org",
		"themoviedb.org",
		"m.media-amazon.com",
		"ia.media-imdb.com",
		"img.omdbapi.com",
		"lain.bgm.tv",
		"bgm.tv",
		"bangumi.tv",
		"chii.in",
		"s4.anilist.co",
		"anilist.co",
		"uploads.mangadex.org",
		"mangadex.org",
	}
	for _, sfx := range allowedSuffixes {
		if host == sfx || strings.HasSuffix(host, "."+sfx) {
			return true
		}
	}
	// Allow custom hosts explicitly configured by admin (e.g. self-hosted reverse proxy or local test server)
	for _, customBase := range []string{
		cfg.TmdbImageBaseURL,
		cfg.TmdbBaseURL,
		cfg.DoubanBaseURL,
		cfg.DoubanMobileURL,
		cfg.OmdbBaseURL,
		cfg.BangumiBaseURL,
		cfg.AniListBaseURL,
		cfg.MangaDexBaseURL,
		cfg.MangaDexCoverBaseURL,
	} {
		if cu, err := url.Parse(strings.TrimSpace(customBase)); err == nil && cu.Hostname() != "" {
			if strings.EqualFold(host, cu.Hostname()) {
				return true
			}
		}
	}
	return false
}

// FetchImage downloads and caches a poster/still image with anti-hotlink Referer headers.
func (p *Provider) FetchImage(ctx context.Context, cfg model.MetadataConfig, targetURL string) ([]byte, string, error) {
	res, err := p.FetchImageEx(ctx, cfg, targetURL)
	if err != nil {
		return nil, "", err
	}
	return res.Data, res.ContentType, nil
}

// FetchImageEx downloads and caches a poster/still image via L1 memory -> L2 disk -> singleflight HTTP fetch.
func (p *Provider) FetchImageEx(ctx context.Context, cfg model.MetadataConfig, targetURL string) (ImageFetchResult, error) {
	cleanURL := strings.TrimSpace(targetURL)
	if !IsAllowedImageURL(cleanURL, cfg) {
		return ImageFetchResult{}, ErrImageDisallowed
	}
	if ctx != nil && ctx.Err() != nil {
		return ImageFetchResult{}, ctx.Err()
	}

	enabled := IsCacheEnabled(cfg)
	bypass := shouldBypassCache(ctx)

	if enabled && !bypass {
		if cached, ok := p.getCachedImage(cleanURL); ok {
			p.cacheMu.Lock()
			p.hits++
			p.memoryHits++
			p.cacheMu.Unlock()
			return ImageFetchResult{
				Data:        bytes.Clone(cached.data),
				ContentType: cached.contentType,
				ETag:        cached.etag,
				CacheStatus: "HIT-MEM",
			}, nil
		}

		if diskEntry, ok := p.getDiskImage(cleanURL); ok {
			now := time.Now()
			p.cacheMu.Lock()
			if int64(len(diskEntry.data)) <= maxSingleMemoryImageBytes {
				p.memImages.set(cleanURL, memImageEntry{
					key:         cleanURL,
					data:        bytes.Clone(diskEntry.data),
					contentType: diskEntry.contentType,
					etag:        diskEntry.etag,
					createdAt:   diskEntry.createdAt,
					expiresAt:   diskEntry.expiresAt,
				}, int64(len(diskEntry.data)), diskEntry.expiresAt, now)
			}
			p.hits++
			p.diskHits++
			p.cacheMu.Unlock()
			return ImageFetchResult{
				Data:        bytes.Clone(diskEntry.data),
				ContentType: diskEntry.contentType,
				ETag:        diskEntry.etag,
				CacheStatus: "HIT-DISK",
			}, nil
		}
	}

	p.cacheMu.Lock()
	p.misses++
	gen := p.generation
	p.cacheMu.Unlock()

	sfKey := cleanURL
	if bypass {
		sfKey = "bypass:" + cleanURL
	}

	res, err := p.imageFlights.do(ctx, sfKey, func(runCtx context.Context) (ImageFetchResult, error) {
		if enabled && !bypass {
			if cached, ok := p.getCachedImage(cleanURL); ok {
				return ImageFetchResult{
					Data:        bytes.Clone(cached.data),
					ContentType: cached.contentType,
					ETag:        cached.etag,
					CacheStatus: "HIT-MEM",
				}, nil
			}
		}

		client := buildHTTPClient(cfg, 12*time.Second)
		client.CheckRedirect = func(redirectReq *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("上游图片重定向次数过多")
			}
			if !IsAllowedImageURL(redirectReq.URL.String(), cfg) {
				return ErrImageDisallowed
			}
			return nil
		}
		req, err := http.NewRequestWithContext(runCtx, http.MethodGet, cleanURL, nil)
		if err != nil {
			return ImageFetchResult{}, err
		}
		req.Header.Set("User-Agent", defaultBrowserUA)
		req.Header.Set("Accept", "image/avif,image/webp,image/apng,image/*,*/*;q=0.8")

		lowerURL := strings.ToLower(cleanURL)
		switch {
		case strings.Contains(lowerURL, "doubanio.com") || strings.Contains(lowerURL, "douban.com"):
			req.Header.Set("Referer", "https://movie.douban.com/")
		case strings.Contains(lowerURL, "bgm.tv") || strings.Contains(lowerURL, "bangumi.tv") || strings.Contains(lowerURL, "chii.in"):
			req.Header.Set("Referer", "https://bgm.tv/")
		case strings.Contains(lowerURL, "mangadex.org"):
			req.Header.Set("Referer", "https://mangadex.org/")
		}

		resp, err := client.Do(req)
		if err != nil {
			return ImageFetchResult{}, err
		}
		defer func() { _ = resp.Body.Close() }()

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return ImageFetchResult{}, fmt.Errorf("上游图片响应状态异常 (%d)", resp.StatusCode)
		}

		data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		if err != nil {
			return ImageFetchResult{}, err
		}
		contentType := resp.Header.Get("Content-Type")
		if contentType == "" {
			contentType = http.DetectContentType(data)
		}
		etag := computeETag(data)

		if enabled {
			p.storeCachedImage(cfg, gen, cleanURL, data, contentType, etag, cacheImageTTL(cfg))
		}

		status := "MISS"
		if bypass || !enabled {
			status = "BYPASS"
		}
		return ImageFetchResult{
			Data:        data,
			ContentType: contentType,
			ETag:        etag,
			CacheStatus: status,
		}, nil
	})
	if err != nil {
		return ImageFetchResult{}, err
	}
	res.Data = bytes.Clone(res.Data)
	return res, nil
}

func pickAccentHue(seriesType model.SeriesType, genres []string) string {
	if seriesType == model.SeriesManga {
		joined := strings.Join(genres, ",")
		switch {
		case strings.Contains(joined, "奇幻") || strings.Contains(joined, "Fantasy") || strings.Contains(joined, "魔法"):
			return "#8B5CF6"
		case strings.Contains(joined, "悬疑") || strings.Contains(joined, "Mystery") || strings.Contains(joined, "恐怖") || strings.Contains(joined, "Horror"):
			return "#4F46E5"
		case strings.Contains(joined, "恋爱") || strings.Contains(joined, "爱情") || strings.Contains(joined, "Romance"):
			return "#F43F5E"
		default:
			return "#F97316"
		}
	}
	if seriesType == model.SeriesAnime {
		return "#6366F1"
	}
	joined := strings.Join(genres, ",")
	switch {
	case strings.Contains(joined, "科幻") || strings.Contains(joined, "奇幻"):
		return "#0EA5E9"
	case strings.Contains(joined, "悬疑") || strings.Contains(joined, "犯罪") || strings.Contains(joined, "惊悚"):
		return "#38BDF8"
	case strings.Contains(joined, "历史") || strings.Contains(joined, "战争") || strings.Contains(joined, "纪录"):
		return "#D97706"
	case strings.Contains(joined, "喜剧") || strings.Contains(joined, "爱情") || strings.Contains(joined, "音乐"):
		return "#EC4899"
	case strings.Contains(joined, "动作") || strings.Contains(joined, "冒险"):
		return "#14B8A6"
	default:
		return "#0284C7"
	}
}

func parseYearPrefix(dateStr string) int {
	clean := strings.TrimSpace(dateStr)
	if len(clean) >= 4 {
		var y int
		if _, err := fmt.Sscanf(clean[:4], "%d", &y); err == nil && y >= 1900 && y <= 2100 {
			return y
		}
	}
	return 0
}

func containsCJK(s string) bool {
	for _, r := range s {
		if (r >= 0x4E00 && r <= 0x9FFF) || (r >= 0x3400 && r <= 0x4DBF) {
			return true
		}
	}
	return false
}
