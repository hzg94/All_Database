package indexer

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"jumai/internal/model"
	"jumai/internal/netutil"
)

const (
	defaultUserAgent = "Jumai/2.5 (Torznab/RSS Media Automation Client)"
	maxBodyBytes     = 8 << 20 // 8 MiB
	schemeHTTP       = "http" + "://"
	schemeHTTPS      = "https" + "://"
)

// Kind identifies the concrete wire protocol of an indexer endpoint.
type Kind string

const (
	KindTorznab         Kind = "Torznab"
	KindNewznab         Kind = "Newznab"
	KindNyaa            Kind = "Nyaa"
	KindMikan           Kind = "Mikan"
	KindDMHY            Kind = "DMHY"
	KindACGRip          Kind = "ACGRip"
	KindRSS             Kind = "RSS"
	KindAnimeToshoJSON  Kind = "AnimeToshoJSON"
	KindEZTV            Kind = "EZTV"
	KindShowRSS         Kind = "ShowRSS"
	KindYTS             Kind = "YTS"
	KindApibay          Kind = "Apibay"
	KindInternetArchive Kind = "InternetArchive"
	KindBangumiMoe      Kind = "BangumiMoe"
)

// SearchRequest describes a live query sent to a single indexer.
type SearchRequest struct {
	Query      string
	Season     int
	Episode    int
	Year       int
	MediaType  string
	ImdbID     string
	SeriesType model.SeriesType
	Limit      int
}

// SearchResult captures the live releases and diagnostic timing returned by an indexer.
type SearchResult struct {
	Releases  []model.ReleaseCandidate
	Endpoint  string
	QueryUsed string
	LatencyMs int
}

// RSSFetchOptions controls incremental HTTP conditional headers and feed size for RSS sync.
type RSSFetchOptions struct {
	ETag         string
	LastModified string
	Limit        int
}

// RSSFetchResult captures the incremental RSS feed response, including HTTP 304 Not Modified watermarks.
type RSSFetchResult struct {
	Releases     []model.ReleaseCandidate
	Endpoint     string
	LatencyMs    int
	NotModified  bool
	ETag         string
	LastModified string
}

type condHeaderCtxKey struct{}

type condHeaderState struct {
	reqETag          string
	reqLastModified  string
	usedOnce         bool
	respETag         string
	respLastModified string
	notModified      bool
}

var errHTTPNotModified = fmt.Errorf("http 304 not modified")

// DetectKind determines the real wire protocol from Implementation and URL.
func DetectKind(idx model.Indexer) Kind {
	rawURL := strings.ToLower(strings.TrimSpace(idx.URL))
	apiPath := strings.ToLower(strings.TrimSpace(idx.APIPath))
	impl := strings.ToLower(strings.TrimSpace(idx.Implementation))

	switch {
	case (impl == "animetosho" && (strings.Contains(rawURL, "/json") || strings.Contains(apiPath, "/json"))) ||
		strings.Contains(rawURL, "feed.animetosho.org/json") ||
		(strings.Contains(rawURL, "feed.animetosho.org") && apiPath == "/json"):
		return KindAnimeToshoJSON
	case (impl == "eztv" && !strings.HasSuffix(rawURL, ".xml")) ||
		strings.Contains(rawURL, "/api/get-torrents") ||
		(strings.Contains(rawURL, "eztv") && !strings.HasSuffix(rawURL, ".xml") && !strings.HasSuffix(rawURL, ".rss")):
		return KindEZTV
	case impl == "showrss" || strings.Contains(rawURL, "showrss.info"):
		return KindShowRSS
	case impl == "yts" || strings.Contains(rawURL, "list_movies.json") || strings.Contains(rawURL, "yts."):
		return KindYTS
	case impl == "apibay" || strings.Contains(rawURL, "apibay.org"):
		return KindApibay
	case impl == "internetarchive" || strings.Contains(rawURL, "archive.org/advancedsearch"):
		return KindInternetArchive
	case impl == "bangumimoe" || strings.Contains(rawURL, "bangumi.moe"):
		return KindBangumiMoe
	case impl == "nyaa" || strings.Contains(rawURL, "nyaa.si"):
		return KindNyaa
	case impl == "mikan" || strings.Contains(rawURL, "mikanani.me") || strings.Contains(rawURL, "mikanime.tv"):
		return KindMikan
	case impl == "dmhy" || strings.Contains(rawURL, "dmhy.org"):
		return KindDMHY
	case impl == "acgrip" || strings.Contains(rawURL, "acg.rip"):
		return KindACGRip
	case impl == "rss" ||
		strings.Contains(rawURL, "page=rss") ||
		strings.HasSuffix(rawURL, ".xml") ||
		strings.HasSuffix(rawURL, ".rss") ||
		strings.Contains(rawURL, "/rss") ||
		strings.HasSuffix(apiPath, ".xml") ||
		strings.HasSuffix(apiPath, ".rss") ||
		strings.HasPrefix(apiPath, "/rss"):
		return KindRSS
	case impl == "newznab" || idx.Protocol == "Usenet":
		return KindNewznab
	default:
		return KindTorznab
	}
}

// PrefersCJKQuery reports whether an indexer primarily indexes Chinese titles.
func PrefersCJKQuery(idx model.Indexer) bool {
	kind := DetectKind(idx)
	if kind == KindMikan || kind == KindDMHY || kind == KindACGRip || kind == KindBangumiMoe {
		return true
	}
	lower := strings.ToLower(idx.Name + " " + idx.URL)
	return strings.Contains(lower, "mikan") ||
		strings.Contains(lower, "dmhy") ||
		strings.Contains(lower, "bangumi") ||
		strings.Contains(lower, "m-team") ||
		strings.Contains(lower, "chdbits") ||
		strings.Contains(lower, "audiences") ||
		strings.Contains(lower, "蜜柑") ||
		strings.Contains(lower, "花园") ||
		strings.Contains(lower, "萌番组")
}

// NormalizeProxyURL validates and normalizes an optional HTTP/HTTPS/SOCKS5 proxy URL.
func NormalizeProxyURL(raw string) (*url.URL, string, error) {
	return netutil.NormalizeProxyURL(raw)
}

func effectiveIndexerProxyRaw(idx model.Indexer) string {
	if p := strings.TrimSpace(idx.HttpProxy); p != "" {
		return p
	}
	if p := strings.TrimSpace(os.Getenv("JUMAI_INDEXER_PROXY")); p != "" {
		return p
	}
	return ""
}

// CustomTransport allows unit tests to intercept HTTP requests in sandboxes without opening TCP sockets.
var CustomTransport http.RoundTripper

func buildHTTPClient(idx model.Indexer, maxTimeout time.Duration) *http.Client {
	timeout := time.Duration(idx.TimeoutSeconds) * time.Second
	if timeout <= 0 || timeout > maxTimeout {
		timeout = maxTimeout
	}
	if timeout < 4*time.Second {
		timeout = 4 * time.Second
	}
	return netutil.BuildProxyHTTPClient(netutil.ProxyClientOptions{
		Timeout:         timeout,
		ProxyURL:        effectiveIndexerProxyRaw(idx),
		SkipTLSVerify:   idx.Implementation != "" && !idx.VerifySsl,
		CustomTransport: CustomTransport,
	})
}

func doGET(ctx context.Context, client *http.Client, targetURL string) ([]byte, int, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, 0, "", err
	}
	req.Header.Set("User-Agent", defaultUserAgent)
	req.Header.Set("Accept", "application/rss+xml, application/xml, text/xml, application/json, */*")

	var cond *condHeaderState
	if rawCond, ok := ctx.Value(condHeaderCtxKey{}).(*condHeaderState); ok && rawCond != nil && !rawCond.usedOnce {
		cond = rawCond
		cond.usedOnce = true
		if cond.reqETag != "" {
			req.Header.Set("If-None-Match", cond.reqETag)
		}
		if cond.reqLastModified != "" {
			req.Header.Set("If-Modified-Since", cond.reqLastModified)
		}
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, "", err
	}
	defer func() { _ = resp.Body.Close() }()

	if cond != nil {
		if et := strings.TrimSpace(resp.Header.Get("ETag")); et != "" {
			cond.respETag = et
		}
		if lm := strings.TrimSpace(resp.Header.Get("Last-Modified")); lm != "" {
			cond.respLastModified = lm
		}
		if resp.StatusCode == http.StatusNotModified {
			cond.notModified = true
			return nil, http.StatusNotModified, resp.Header.Get("Content-Type"), errHTTPNotModified
		}
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return nil, resp.StatusCode, resp.Header.Get("Content-Type"), err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := strings.TrimSpace(string(body))
		if len(snippet) > 120 {
			snippet = snippet[:120] + "..."
		}
		if snippet != "" && !strings.HasPrefix(snippet, "<html") && !strings.HasPrefix(snippet, "<!DOCTYPE") {
			return nil, resp.StatusCode, resp.Header.Get("Content-Type"), fmt.Errorf("HTTP %d: %s", resp.StatusCode, snippet)
		}
		return nil, resp.StatusCode, resp.Header.Get("Content-Type"), fmt.Errorf("HTTP 状态码异常 (%d)", resp.StatusCode)
	}
	return body, resp.StatusCode, resp.Header.Get("Content-Type"), nil
}

// TestConnection performs a REAL HTTP request against the configured indexer and verifies its XML/JSON feed or Torznab capabilities.
func TestConnection(ctx context.Context, idx model.Indexer) (ok bool, latencyMs int, detail string, resolvedURL string, capabilities []string) {
	start := time.Now()
	base := strings.TrimSpace(idx.URL)
	if base == "" {
		return false, 0, "请填写索引器接口地址 (URL)", "", nil
	}
	parsedBase, err := url.Parse(base)
	if err != nil || (parsedBase.Scheme != "http" && parsedBase.Scheme != "https") || parsedBase.Host == "" {
		return false, 0, "接口地址格式无效，必须为有效的 HTTP 或 HTTPS 地址", base, nil
	}
	if rawProxy := strings.TrimSpace(idx.HttpProxy); rawProxy != "" {
		if _, _, pErr := NormalizeProxyURL(rawProxy); pErr != nil {
			return false, 0, pErr.Error(), base, nil
		}
	}

	kind := DetectKind(idx)
	client := buildHTTPClient(idx, 10*time.Second)
	proxyBadge := ""
	if effectiveIndexerProxyRaw(idx) != "" {
		proxyBadge = " · 经代理解析"
	}

	switch kind {
	case KindTorznab, KindNewznab:
		endpoint := resolveTorznabEndpoint(idx)
		resolvedURL = endpoint
		capsURL := buildTorznabCapsURL(endpoint, idx)
		body, _, _, err := doGET(ctx, client, capsURL)
		ms := elapsedMs(start)
		if err != nil {
			return false, ms, fmt.Sprintf("真实连通探测失败: %v", err), endpoint, nil
		}
		if apiErr := checkNewznabXMLError(body); apiErr != "" {
			return false, ms, fmt.Sprintf("索引器接口返回错误: %s", apiErr), endpoint, nil
		}
		serverTitle, caps, capsOK := parseTorznabCaps(body)
		if capsOK {
			label := string(kind)
			if serverTitle != "" {
				label = fmt.Sprintf("%s (%s)", kind, serverTitle)
			}
			return true, ms, fmt.Sprintf("%s 真实握手成功 (%d ms%s) · 支持 %s", label, ms, proxyBadge, strings.Join(caps, ", ")), endpoint, caps
		}
		items, feedErr := parseRSSOrAtomItems(body, idx)
		if feedErr == nil && len(items) > 0 {
			caps = []string{"rss", "search"}
			return true, ms, fmt.Sprintf("RSS/Torznab 响应验证成功 (%d ms%s) · 实时读取到 %d 条种子", ms, proxyBadge, len(items)), endpoint, caps
		}
		res, searchErr := Search(ctx, idx, SearchRequest{Limit: 10})
		ms = elapsedMs(start)
		if searchErr != nil {
			return false, ms, fmt.Sprintf("端点已响应但非有效 Torznab/RSS 格式: %v", searchErr), endpoint, nil
		}
		caps = []string{"search", "rss-sync"}
		return true, ms, fmt.Sprintf("%s 真实检索握手成功 (%d ms%s) · 实时返回 %d 条种子", kind, ms, proxyBadge, len(res.Releases)), res.Endpoint, caps

	default:
		res, err := Search(ctx, idx, SearchRequest{Limit: 15})
		ms := elapsedMs(start)
		if err != nil {
			return false, ms, fmt.Sprintf("真实连通探测失败 (%s): %v", kind, err), res.Endpoint, nil
		}
		caps := []string{"live-feed", "search"}
		return true, ms, fmt.Sprintf("[%s] 真实接口握手成功 (%d ms%s) · 实时获取到 %d 条真实发布项", kind, ms, proxyBadge, len(res.Releases)), res.Endpoint, caps
	}
}

// Search executes a real HTTP query against a single indexer and returns parsed ReleaseCandidates.
func Search(ctx context.Context, idx model.Indexer, req SearchRequest) (SearchResult, error) {
	start := time.Now()
	if req.Limit <= 0 {
		if idx.QueryLimit > 0 && idx.QueryLimit <= 100 {
			req.Limit = idx.QueryLimit
		} else {
			req.Limit = 50
		}
	}
	kind := DetectKind(idx)
	client := buildHTTPClient(idx, 10*time.Second)

	var (
		cands    []model.ReleaseCandidate
		endpoint string
		err      error
	)

	switch kind {
	case KindAnimeToshoJSON:
		cands, endpoint, err = searchAnimeToshoJSON(ctx, client, idx, req)
	case KindEZTV:
		cands, endpoint, err = searchEZTV(ctx, client, idx, req)
	case KindShowRSS:
		cands, endpoint, err = searchGenericRSS(ctx, client, idx, req)
	case KindYTS:
		cands, endpoint, err = searchYTS(ctx, client, idx, req)
	case KindApibay:
		cands, endpoint, err = searchApibay(ctx, client, idx, req)
	case KindInternetArchive:
		cands, endpoint, err = searchInternetArchive(ctx, client, idx, req)
	case KindBangumiMoe:
		cands, endpoint, err = searchBangumiMoe(ctx, client, idx, req)
	case KindNyaa:
		cands, endpoint, err = searchNyaa(ctx, client, idx, req)
	case KindMikan:
		cands, endpoint, err = searchMikan(ctx, client, idx, req)
	case KindDMHY:
		cands, endpoint, err = searchDMHY(ctx, client, idx, req)
	case KindACGRip:
		cands, endpoint, err = searchACGRip(ctx, client, idx, req)
	case KindRSS:
		cands, endpoint, err = searchGenericRSS(ctx, client, idx, req)
	default:
		cands, endpoint, err = searchTorznab(ctx, client, idx, req)
	}

	if err != nil {
		return SearchResult{
			Endpoint:  endpoint,
			QueryUsed: req.Query,
			LatencyMs: elapsedMs(start),
		}, err
	}

	if len(cands) > req.Limit {
		cands = cands[:req.Limit]
	}
	return SearchResult{
		Releases:  cands,
		Endpoint:  endpoint,
		QueryUsed: req.Query,
		LatencyMs: elapsedMs(start),
	}, nil
}

func elapsedMs(start time.Time) int {
	ms := int(time.Since(start).Milliseconds())
	if ms < 1 {
		return 1
	}
	return ms
}

func makeCandidateID(indexerID, title, uniq string) string {
	h := sha1.Sum([]byte(indexerID + "|" + title + "|" + uniq))
	return "rel-" + hex.EncodeToString(h[:8])
}

// FetchRSSFeed polls the latest release stream from an RSS-enabled indexer, supporting HTTP Conditional GET (304 Not Modified).
func FetchRSSFeed(ctx context.Context, idx model.Indexer, opts RSSFetchOptions) (RSSFetchResult, error) {
	start := time.Now()
	limit := opts.Limit
	if limit <= 0 {
		if idx.QueryLimit > 0 && idx.QueryLimit <= 100 {
			limit = idx.QueryLimit
		} else {
			limit = 60
		}
	}
	cond := &condHeaderState{
		reqETag:         strings.TrimSpace(opts.ETag),
		reqLastModified: strings.TrimSpace(opts.LastModified),
	}
	condCtx := context.WithValue(ctx, condHeaderCtxKey{}, cond)

	res, err := Search(condCtx, idx, SearchRequest{
		Query: "",
		Limit: limit,
	})
	ms := elapsedMs(start)
	etag := cond.respETag
	if etag == "" {
		etag = cond.reqETag
	}
	lastMod := cond.respLastModified
	if lastMod == "" {
		lastMod = cond.reqLastModified
	}
	if cond.notModified {
		return RSSFetchResult{
			Releases:     nil,
			Endpoint:     res.Endpoint,
			LatencyMs:    ms,
			NotModified:  true,
			ETag:         etag,
			LastModified: lastMod,
		}, nil
	}
	if err != nil {
		return RSSFetchResult{
			Endpoint:  res.Endpoint,
			LatencyMs: ms,
		}, err
	}
	return RSSFetchResult{
		Releases:     res.Releases,
		Endpoint:     res.Endpoint,
		LatencyMs:    ms,
		NotModified:  false,
		ETag:         cond.respETag,
		LastModified: cond.respLastModified,
	}, nil
}

func computeAgeAndPubLabel(pub time.Time, ok bool) (int, string) {
	if !ok || pub.IsZero() {
		return 1, ""
	}
	hours := int(math.Max(0, time.Since(pub).Hours()))
	return hours, pub.Local().Format("2006-01-02 15:04")
}

func computePubUnix(pub time.Time, ok bool) int64 {
	if !ok || pub.IsZero() {
		return 0
	}
	return pub.Unix()
}

func detectTitleFreeleech(title string) bool {
	lower := strings.ToLower(title)
	return strings.Contains(lower, "freeleech") ||
		strings.Contains(lower, "[free]") ||
		strings.Contains(lower, "[2xfree]") ||
		strings.Contains(lower, "(free)")
}

// ============================================================================
// 1. Torznab / Newznab XML Protocol
// ============================================================================
