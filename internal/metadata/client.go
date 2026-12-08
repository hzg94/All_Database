package metadata

import (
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

type cacheEntry struct {
	value     any
	expiresAt time.Time
}

type imageCacheEntry struct {
	data        []byte
	contentType string
	expiresAt   time.Time
}

// Provider manages TMDB and Douban metadata retrieval, hybrid fusion, TTL caching, and anti-hotlink image proxying.
type Provider struct {
	mu       sync.RWMutex
	cache    map[string]cacheEntry
	imgMu    sync.RWMutex
	imgCache map[string]imageCacheEntry
}

func NewProvider() *Provider {
	return &Provider{
		cache:    make(map[string]cacheEntry),
		imgCache: make(map[string]imageCacheEntry),
	}
}

func (p *Provider) ClearCache() {
	p.mu.Lock()
	p.cache = make(map[string]cacheEntry)
	p.mu.Unlock()

	p.imgMu.Lock()
	p.imgCache = make(map[string]imageCacheEntry)
	p.imgMu.Unlock()
}

func (p *Provider) getCached(key string) (any, bool) {
	p.mu.RLock()
	entry, ok := p.cache[key]
	p.mu.RUnlock()
	if !ok || time.Now().After(entry.expiresAt) {
		return nil, false
	}
	return entry.value, true
}

func (p *Provider) setCached(key string, val any, ttl time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.cache) > 400 {
		now := time.Now()
		for k, v := range p.cache {
			if now.After(v.expiresAt) {
				delete(p.cache, k)
			}
		}
		if len(p.cache) > 400 {
			p.cache = make(map[string]cacheEntry)
		}
	}
	p.cache[key] = cacheEntry{
		value:     val,
		expiresAt: time.Now().Add(ttl),
	}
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
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	customTransportMu.RLock()
	rt := customTransport
	customTransportMu.RUnlock()
	if rt != nil {
		return &http.Client{
			Timeout:   timeout,
			Transport: rt,
		}
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	proxyRaw := strings.TrimSpace(cfg.HttpProxy)
	if proxyRaw != "" {
		if pu, err := url.Parse(proxyRaw); err == nil && pu.Host != "" {
			transport.Proxy = http.ProxyURL(pu)
		}
	} else {
		transport.Proxy = http.ProxyFromEnvironment
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
	}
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
	}
	for _, sfx := range allowedSuffixes {
		if host == sfx || strings.HasSuffix(host, "."+sfx) {
			return true
		}
	}
	// Allow custom hosts explicitly configured by admin (e.g. self-hosted reverse proxy or local test server)
	for _, customBase := range []string{cfg.TmdbImageBaseURL, cfg.TmdbBaseURL, cfg.DoubanBaseURL, cfg.DoubanMobileURL} {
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
	cleanURL := strings.TrimSpace(targetURL)
	if !IsAllowedImageURL(cleanURL, cfg) {
		return nil, "", ErrImageDisallowed
	}

	p.imgMu.RLock()
	cached, ok := p.imgCache[cleanURL]
	p.imgMu.RUnlock()
	if ok && time.Now().Before(cached.expiresAt) {
		return cached.data, cached.contentType, nil
	}

	client := buildHTTPClient(cfg, 12*time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cleanURL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", defaultBrowserUA)
	req.Header.Set("Accept", "image/avif,image/webp,image/apng,image/*,*/*;q=0.8")

	lowerURL := strings.ToLower(cleanURL)
	if strings.Contains(lowerURL, "doubanio.com") || strings.Contains(lowerURL, "douban.com") {
		req.Header.Set("Referer", "https://movie.douban.com/")
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("上游图片响应状态异常 (%d)", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, "", err
	}
	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = http.DetectContentType(data)
	}

	p.imgMu.Lock()
	if len(p.imgCache) > 120 {
		now := time.Now()
		for k, v := range p.imgCache {
			if now.After(v.expiresAt) {
				delete(p.imgCache, k)
			}
		}
		if len(p.imgCache) > 120 {
			p.imgCache = make(map[string]imageCacheEntry)
		}
	}
	p.imgCache[cleanURL] = imageCacheEntry{
		data:        data,
		contentType: contentType,
		expiresAt:   time.Now().Add(30 * time.Minute),
	}
	p.imgMu.Unlock()

	return data, contentType, nil
}

func pickAccentHue(seriesType model.SeriesType, genres []string) string {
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
