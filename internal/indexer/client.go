package indexer

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"jumai/internal/model"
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
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return nil, "", nil
	}
	if !strings.Contains(clean, "://") {
		clean = schemeHTTP + clean
	}
	pu, err := url.Parse(clean)
	if err != nil || pu.Host == "" {
		return nil, clean, fmt.Errorf("代理地址格式无效 (%s)，支持 http / https / socks5 代理格式", raw)
	}
	scheme := strings.ToLower(pu.Scheme)
	switch scheme {
	case "http", "https", "socks5", "socks5h":
		return pu, clean, nil
	default:
		return nil, clean, fmt.Errorf("不支持的代理协议 %q，请使用 http、https 或 socks5", pu.Scheme)
	}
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
	if CustomTransport != nil {
		return &http.Client{
			Timeout:   timeout,
			Transport: CustomTransport,
		}
	}
	skipVerify := idx.Implementation != "" && !idx.VerifySsl
	proxyFn := http.ProxyFromEnvironment
	if proxyRaw := effectiveIndexerProxyRaw(idx); proxyRaw != "" {
		if pu, _, err := NormalizeProxyURL(proxyRaw); err == nil && pu != nil {
			proxyFn = http.ProxyURL(pu)
		}
	}
	tr := &http.Transport{
		Proxy: proxyFn,
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: skipVerify, //nolint:gosec // user-configurable SSL verification toggle for NAS self-signed certs
		},
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
	}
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

func resolveTorznabEndpoint(idx model.Indexer) string {
	base := strings.TrimSpace(idx.URL)
	if strings.Contains(base, "?") {
		return base
	}
	base = strings.TrimRight(base, "/")
	apiPath := strings.TrimSpace(idx.APIPath)
	if apiPath == "" {
		apiPath = "/api"
	} else if !strings.HasPrefix(apiPath, "/") {
		apiPath = "/" + apiPath
	}
	apiPath = strings.TrimRight(apiPath, "/")
	if strings.HasSuffix(strings.ToLower(base), strings.ToLower(apiPath)) {
		return base
	}
	lowerBase := strings.ToLower(base)
	for _, known := range []string{"/torznab", "/nabapi", "/rss", "/rss2"} {
		if strings.HasSuffix(lowerBase, known) && (apiPath == "/api" || apiPath == "") {
			return base
		}
	}
	return base + apiPath
}

func effectiveTorznabAPIKey(endpoint string, idx model.Indexer) string {
	key := strings.TrimSpace(idx.APIKey)
	if key == "" && strings.Contains(strings.ToLower(endpoint), "animetosho.org") {
		return "0"
	}
	return key
}

func buildTorznabCapsURL(endpoint string, idx model.Indexer) string {
	u, err := url.Parse(endpoint)
	if err != nil {
		return endpoint
	}
	q := u.Query()
	q.Set("t", "caps")
	if key := effectiveTorznabAPIKey(endpoint, idx); key != "" {
		q.Set("apikey", key)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func buildTorznabSearchURL(endpoint string, idx model.Indexer, query string, limit int, includeCats bool) string {
	u, err := url.Parse(endpoint)
	if err != nil {
		return endpoint
	}
	q := u.Query()
	q.Set("t", "search")
	if strings.TrimSpace(query) != "" {
		q.Set("q", strings.TrimSpace(query))
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if key := effectiveTorznabAPIKey(endpoint, idx); key != "" {
		q.Set("apikey", key)
	}
	if includeCats {
		cats := append([]int{}, idx.Categories...)
		cats = append(cats, idx.AnimeCategories...)
		if len(cats) > 0 {
			seen := map[int]bool{}
			strs := make([]string, 0, len(cats))
			for _, c := range cats {
				if c > 0 && !seen[c] {
					seen[c] = true
					strs = append(strs, strconv.Itoa(c))
				}
			}
			if len(strs) > 0 {
				q.Set("cat", strings.Join(strs, ","))
			}
		}
	}
	u.RawQuery = q.Encode()
	if extra := strings.TrimLeft(strings.TrimSpace(idx.AdditionalParameters), "&?"); extra != "" {
		if u.RawQuery != "" {
			u.RawQuery += "&" + extra
		} else {
			u.RawQuery = extra
		}
	}
	return u.String()
}

func searchTorznab(ctx context.Context, client *http.Client, idx model.Indexer, req SearchRequest) ([]model.ReleaseCandidate, string, error) {
	endpoint := resolveTorznabEndpoint(idx)
	targetURL := buildTorznabSearchURL(endpoint, idx, req.Query, req.Limit, true)
	body, _, _, err := doGET(ctx, client, targetURL)
	if err != nil {
		return nil, targetURL, err
	}
	if apiErr := checkNewznabXMLError(body); apiErr != "" {
		return nil, targetURL, fmt.Errorf("Torznab 错误: %s", apiErr)
	}
	items, err := parseRSSOrAtomItems(body, idx)
	if err != nil {
		return nil, targetURL, err
	}
	if len(items) == 0 && (len(idx.Categories) > 0 || len(idx.AnimeCategories) > 0) {
		retryURL := buildTorznabSearchURL(endpoint, idx, req.Query, req.Limit, false)
		if retryURL != targetURL {
			if body2, _, _, err2 := doGET(ctx, client, retryURL); err2 == nil && checkNewznabXMLError(body2) == "" {
				if items2, errParse := parseRSSOrAtomItems(body2, idx); errParse == nil && len(items2) > 0 {
					return items2, retryURL, nil
				}
			}
		}
	}
	return items, targetURL, nil
}

type xmlNewznabError struct {
	XMLName     xml.Name `xml:"error"`
	Code        string   `xml:"code,attr"`
	Description string   `xml:"description,attr"`
}

func checkNewznabXMLError(body []byte) string {
	trimmed := bytes.TrimSpace(body)
	if !bytes.Contains(trimmed, []byte("<error")) {
		return ""
	}
	var e xmlNewznabError
	if err := xml.Unmarshal(trimmed, &e); err == nil && e.XMLName.Local == "error" && (e.Code != "" || e.Description != "") {
		if e.Description != "" {
			return fmt.Sprintf("%s (code %s)", e.Description, e.Code)
		}
		return "error code " + e.Code
	}
	return ""
}

type xmlTorznabCaps struct {
	XMLName xml.Name `xml:"caps"`
	Server  struct {
		Title   string `xml:"title,attr"`
		Version string `xml:"version,attr"`
	} `xml:"server"`
	Searching struct {
		Search struct {
			Available string `xml:"available,attr"`
		} `xml:"search"`
		TVSearch struct {
			Available string `xml:"available,attr"`
		} `xml:"tv-search"`
		MovieSearch struct {
			Available string `xml:"available,attr"`
		} `xml:"movie-search"`
	} `xml:"searching"`
}

func parseTorznabCaps(body []byte) (string, []string, bool) {
	var c xmlTorznabCaps
	if err := xml.Unmarshal(bytes.TrimSpace(body), &c); err != nil || c.XMLName.Local != "caps" {
		return "", nil, false
	}
	caps := []string{"caps"}
	if strings.EqualFold(c.Searching.Search.Available, "yes") {
		caps = append(caps, "search")
	}
	if strings.EqualFold(c.Searching.TVSearch.Available, "yes") {
		caps = append(caps, "tv-search")
	}
	if len(caps) == 1 {
		caps = append(caps, "rss-feed")
	}
	return strings.TrimSpace(c.Server.Title), caps, true
}

// ============================================================================
// 2. Universal RSS 2.0 & Atom 1.0 Parser
// ============================================================================

type xmlRSSFeed struct {
	Channel struct {
		Title string       `xml:"title"`
		Items []xmlRSSItem `xml:"item"`
	} `xml:"channel"`
}

type xmlAtomFeed struct {
	XMLName xml.Name `xml:"feed"`
	Entries []struct {
		Title   string `xml:"title"`
		ID      string `xml:"id"`
		Updated string `xml:"updated"`
		Summary string `xml:"summary"`
		Links   []struct {
			Href   string `xml:"href,attr"`
			Rel    string `xml:"rel,attr"`
			Type   string `xml:"type,attr"`
			Length string `xml:"length,attr"`
		} `xml:"link"`
	} `xml:"entry"`
}

type xmlRSSItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	Comments    string `xml:"comments"`
	PubDate     string `xml:"pubDate"`
	Description string `xml:"description"`
	Size        string `xml:"size"`
	RawTitle    string `xml:"raw_title"`
	TVInfoHash  string `xml:"info_hash"`

	Enclosure struct {
		URL    string `xml:"url,attr"`
		Length string `xml:"length,attr"`
		Type   string `xml:"type,attr"`
	} `xml:"enclosure"`

	// Matches <torznab:attr name="..." value="..."/> AND <newznab:attr name="..." value="..."/>
	Attrs []struct {
		Name  string `xml:"name,attr"`
		Value string `xml:"value,attr"`
	} `xml:"attr"`

	// Nyaa namespace fields (<nyaa:seeders>, <nyaa:leechers>, <nyaa:infoHash>, <nyaa:size>)
	NyaaSeeders  string `xml:"https://nyaa.si/xmlns/nyaa seeders"`
	NyaaLeechers string `xml:"https://nyaa.si/xmlns/nyaa leechers"`
	NyaaInfoHash string `xml:"https://nyaa.si/xmlns/nyaa infoHash"`
	NyaaSize     string `xml:"https://nyaa.si/xmlns/nyaa size"`

	// Mikan & Torrent RSS <torrent> block
	TorrentBlock struct {
		Link          string `xml:"link"`
		ContentLength string `xml:"contentLength"`
		PubDate       string `xml:"pubDate"`
		InfoHash      string `xml:"infoHash"`
		MagnetURI     string `xml:"magnetURI"`
		Seeds         string `xml:"seeds"`
		Peers         string `xml:"peers"`
	} `xml:"torrent"`

	TorrentSeeds         string `xml:"seeds"`
	TorrentPeers         string `xml:"peers"`
	TorrentInfoHash      string `xml:"infoHash"`
	TorrentMagnetURI     string `xml:"magnetURI"`
	TorrentContentLength string `xml:"contentLength"`
}

func parseRSSOrAtomItems(body []byte, idx model.Indexer) ([]model.ReleaseCandidate, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("索引器返回空响应")
	}

	var rss xmlRSSFeed
	if err := xml.Unmarshal(trimmed, &rss); err == nil && (len(rss.Channel.Items) > 0 || bytes.Contains(trimmed, []byte("<channel"))) {
		out := make([]model.ReleaseCandidate, 0, len(rss.Channel.Items))
		proto := idx.Protocol
		if proto == "" {
			proto = "Torrent"
		}
		for _, it := range rss.Channel.Items {
			title := strings.TrimSpace(it.RawTitle)
			if title == "" {
				title = strings.TrimSpace(it.Title)
			}
			if title == "" {
				continue
			}

			var (
				sizeGB       float64
				seeders      int
				leechers     int
				seedersKnown bool
				freeleech    = detectTitleFreeleech(title)
				downloadURL  string
				magnetURL    string
				infoHash     string
				pageURL      string
			)

			// 1. Torznab / Newznab extended attributes
			var peers int
			var peersKnown bool
			for _, a := range it.Attrs {
				k := strings.ToLower(strings.TrimSpace(a.Name))
				v := strings.TrimSpace(a.Value)
				switch k {
				case "seeders":
					if n, err := strconv.Atoi(v); err == nil {
						seeders = n
						seedersKnown = true
					}
				case "leechers":
					if n, err := strconv.Atoi(v); err == nil {
						leechers = n
					}
				case "peers":
					if n, err := strconv.Atoi(v); err == nil {
						peers = n
						peersKnown = true
					}
				case "size":
					if g := ParseSizeGB(v); g > 0 {
						sizeGB = g
					}
				case "infohash":
					infoHash = strings.ToLower(v)
				case "magneturl":
					if strings.HasPrefix(strings.ToLower(v), "magnet:") {
						magnetURL = v
					}
				case "downloadvolumefactor":
					if fv, err := strconv.ParseFloat(v, 64); err == nil && fv == 0 {
						freeleech = true
					}
				}
			}
			if seedersKnown && leechers == 0 && peersKnown && peers > seeders {
				leechers = peers - seeders
			}

			// 2. Nyaa fields
			if it.NyaaSeeders != "" {
				if n, err := strconv.Atoi(strings.TrimSpace(it.NyaaSeeders)); err == nil {
					seeders = n
					seedersKnown = true
				}
			}
			if it.NyaaLeechers != "" {
				if n, err := strconv.Atoi(strings.TrimSpace(it.NyaaLeechers)); err == nil {
					leechers = n
				}
			}
			if it.NyaaInfoHash != "" && infoHash == "" {
				infoHash = strings.ToLower(strings.TrimSpace(it.NyaaInfoHash))
			}
			if it.NyaaSize != "" && sizeGB == 0 {
				sizeGB = ParseSizeGB(it.NyaaSize)
			}

			// 3. ShowRSS / Mikan / Torrent namespace fields
			if infoHash == "" && it.TVInfoHash != "" {
				infoHash = strings.ToLower(strings.TrimSpace(it.TVInfoHash))
			}
			if !seedersKnown && (it.TorrentSeeds != "" || it.TorrentBlock.Seeds != "") {
				rawS := it.TorrentSeeds
				if rawS == "" {
					rawS = it.TorrentBlock.Seeds
				}
				if n, err := strconv.Atoi(strings.TrimSpace(rawS)); err == nil {
					seeders = n
					seedersKnown = true
				}
			}
			if leechers == 0 && (it.TorrentPeers != "" || it.TorrentBlock.Peers != "") {
				rawP := it.TorrentPeers
				if rawP == "" {
					rawP = it.TorrentBlock.Peers
				}
				if n, err := strconv.Atoi(strings.TrimSpace(rawP)); err == nil && n >= seeders {
					leechers = n - seeders
				}
			}
			if infoHash == "" {
				if it.TorrentInfoHash != "" {
					infoHash = strings.ToLower(strings.TrimSpace(it.TorrentInfoHash))
				} else if it.TorrentBlock.InfoHash != "" {
					infoHash = strings.ToLower(strings.TrimSpace(it.TorrentBlock.InfoHash))
				}
			}
			if magnetURL == "" {
				if strings.HasPrefix(strings.ToLower(it.TorrentMagnetURI), "magnet:") {
					magnetURL = strings.TrimSpace(it.TorrentMagnetURI)
				} else if strings.HasPrefix(strings.ToLower(it.TorrentBlock.MagnetURI), "magnet:") {
					magnetURL = strings.TrimSpace(it.TorrentBlock.MagnetURI)
				}
			}

			// 4. Enclosure & Links
			encURL := strings.TrimSpace(it.Enclosure.URL)
			if strings.HasPrefix(strings.ToLower(encURL), "magnet:") {
				if magnetURL == "" {
					magnetURL = encURL
				}
			} else if encURL != "" {
				downloadURL = encURL
			}

			linkStr := strings.TrimSpace(it.Link)
			guidStr := strings.TrimSpace(it.GUID)
			commentsStr := strings.TrimSpace(it.Comments)

			if strings.HasPrefix(strings.ToLower(linkStr), "magnet:") {
				if magnetURL == "" {
					magnetURL = linkStr
				}
			} else if strings.HasSuffix(strings.ToLower(linkStr), ".torrent") || strings.Contains(strings.ToLower(linkStr), "/download/") {
				if downloadURL == "" {
					downloadURL = linkStr
				}
			} else if strings.HasPrefix(linkStr, "http") {
				pageURL = linkStr
			}

			if pageURL == "" {
				if strings.HasPrefix(commentsStr, "http") {
					pageURL = commentsStr
				} else if strings.HasPrefix(guidStr, "http") {
					pageURL = guidStr
				} else if strings.HasPrefix(it.TorrentBlock.Link, "http") {
					pageURL = strings.TrimSpace(it.TorrentBlock.Link)
				}
			}

			if infoHash == "" && magnetURL != "" {
				infoHash = ExtractInfoHashFromMagnet(magnetURL)
			}
			if magnetURL == "" && infoHash != "" && proto == "Torrent" {
				magnetURL = BuildMagnetURI(infoHash, title)
			}

			// 5. Size
			if sizeGB == 0 {
				for _, candidateSize := range []string{
					it.Size,
					it.TorrentBlock.ContentLength,
					it.TorrentContentLength,
					it.Enclosure.Length,
					it.Description,
					title,
				} {
					if g := ParseSizeGB(candidateSize); g > 0 {
						sizeGB = g
						break
					}
				}
			}

			// 6. Publish Date
			pubRaw := it.PubDate
			if pubRaw == "" {
				pubRaw = it.TorrentBlock.PubDate
			}
			pubTime, pubOK := ParsePubDate(pubRaw)
			ageHours, pubLabel := computeAgeAndPubLabel(pubTime, pubOK)

			uniq := infoHash
			if uniq == "" {
				uniq = guidStr + "|" + downloadURL + "|" + linkStr
			}

			out = append(out, model.ReleaseCandidate{
				ID:            makeCandidateID(idx.ID, title, uniq),
				GUID:          guidStr,
				Title:         title,
				Indexer:       idx.Name,
				Protocol:      proto,
				Quality:       ParseQuality(title),
				SizeGB:        sizeGB,
				Seeders:       seeders,
				Leechers:      leechers,
				SeedersKnown:  seedersKnown,
				Freeleech:     freeleech,
				AgeHours:      ageHours,
				PublishedAt:   pubLabel,
				PublishedUnix: computePubUnix(pubTime, pubOK),
				Language:      ParseLanguage(title),
				ReleaseGroup:  ExtractReleaseGroup(title),
				DownloadURL:   downloadURL,
				MagnetURL:     magnetURL,
				InfoHash:      infoHash,
				PageURL:       pageURL,
				Rejections:    []string{},
			})
		}
		return out, nil
	}

	// Atom 1.0 feed fallback
	var atom xmlAtomFeed
	if err := xml.Unmarshal(trimmed, &atom); err == nil && atom.XMLName.Local == "feed" {
		out := make([]model.ReleaseCandidate, 0, len(atom.Entries))
		proto := idx.Protocol
		if proto == "" {
			proto = "Torrent"
		}
		for _, ent := range atom.Entries {
			title := strings.TrimSpace(ent.Title)
			if title == "" {
				continue
			}
			var downloadURL, magnetURL, pageURL string
			var sizeGB float64
			for _, ln := range ent.Links {
				href := strings.TrimSpace(ln.Href)
				if strings.HasPrefix(strings.ToLower(href), "magnet:") {
					magnetURL = href
				} else if ln.Rel == "enclosure" || strings.HasSuffix(strings.ToLower(href), ".torrent") || strings.Contains(ln.Type, "bittorrent") {
					downloadURL = href
					if sizeGB == 0 {
						sizeGB = ParseSizeGB(ln.Length)
					}
				} else if pageURL == "" && strings.HasPrefix(href, "http") {
					pageURL = href
				}
			}
			if sizeGB == 0 {
				sizeGB = ParseSizeGB(ent.Summary)
			}
			infoHash := ExtractInfoHashFromMagnet(magnetURL)
			pubTime, pubOK := ParsePubDate(ent.Updated)
			ageHours, pubLabel := computeAgeAndPubLabel(pubTime, pubOK)
			out = append(out, model.ReleaseCandidate{
				ID:            makeCandidateID(idx.ID, title, ent.ID),
				GUID:          strings.TrimSpace(ent.ID),
				Title:         title,
				Indexer:       idx.Name,
				Protocol:      proto,
				Quality:       ParseQuality(title),
				SizeGB:        sizeGB,
				SeedersKnown:  false,
				Freeleech:     detectTitleFreeleech(title),
				AgeHours:      ageHours,
				PublishedAt:   pubLabel,
				PublishedUnix: computePubUnix(pubTime, pubOK),
				Language:      ParseLanguage(title),
				ReleaseGroup:  ExtractReleaseGroup(title),
				DownloadURL:   downloadURL,
				MagnetURL:     magnetURL,
				InfoHash:      infoHash,
				PageURL:       pageURL,
				Rejections:    []string{},
			})
		}
		return out, nil
	}

	return nil, fmt.Errorf("无法解析 XML 索引源（非标准 Torznab / RSS 2.0 / Atom 格式）")
}

// ============================================================================
// 3. Nyaa.si, Mikan Project, DMHY, ACG.RIP & Generic RSS Search Builders
// ============================================================================

func searchNyaa(ctx context.Context, client *http.Client, idx model.Indexer, req SearchRequest) ([]model.ReleaseCandidate, string, error) {
	base := strings.TrimSpace(idx.URL)
	u, err := url.Parse(base)
	if err != nil {
		return nil, base, err
	}
	if u.Path == "/api/torznab" || u.Path == "/api" || u.Path == "/torznab" {
		u.Path = "/"
	}
	q := u.Query()
	q.Set("page", "rss")
	if q.Get("c") == "" {
		q.Set("c", "1_0")
	}
	if strings.TrimSpace(req.Query) != "" {
		q.Set("q", strings.TrimSpace(req.Query))
		if req.SeriesType == model.SeriesStandard && !strings.Contains(strings.ToLower(idx.URL), "c=") {
			q.Set("c", "0_0")
		}
	}
	u.RawQuery = q.Encode()
	target := u.String()

	body, _, _, err := doGET(ctx, client, target)
	if err != nil {
		return nil, target, err
	}
	items, err := parseRSSOrAtomItems(body, idx)
	return items, target, err
}

func searchMikan(ctx context.Context, client *http.Client, idx model.Indexer, req SearchRequest) ([]model.ReleaseCandidate, string, error) {
	base := strings.TrimSpace(idx.URL)
	u, err := url.Parse(base)
	if err != nil {
		return nil, base, err
	}
	if strings.TrimSpace(req.Query) != "" {
		u.Path = "/RSS/Search"
		q := url.Values{}
		q.Set("searchstr", strings.TrimSpace(req.Query))
		u.RawQuery = q.Encode()
	} else if u.Path == "" || u.Path == "/" || u.Path == "/api" {
		u.Path = "/RSS/Classic"
		u.RawQuery = ""
	}
	target := u.String()

	body, _, _, err := doGET(ctx, client, target)
	if err != nil {
		return nil, target, err
	}
	items, err := parseRSSOrAtomItems(body, idx)
	return items, target, err
}

func searchDMHY(ctx context.Context, client *http.Client, idx model.Indexer, req SearchRequest) ([]model.ReleaseCandidate, string, error) {
	base := strings.TrimSpace(idx.URL)
	u, err := url.Parse(base)
	if err != nil {
		return nil, base, err
	}
	if u.Path == "" || u.Path == "/" || u.Path == "/api" {
		u.Path = "/topics/rss/rss.xml"
	}
	q := u.Query()
	if strings.TrimSpace(req.Query) != "" {
		q.Set("keyword", strings.TrimSpace(req.Query))
	}
	u.RawQuery = q.Encode()
	target := u.String()

	body, _, _, err := doGET(ctx, client, target)
	if err != nil {
		return nil, target, err
	}
	items, err := parseRSSOrAtomItems(body, idx)
	return items, target, err
}

func searchACGRip(ctx context.Context, client *http.Client, idx model.Indexer, req SearchRequest) ([]model.ReleaseCandidate, string, error) {
	base := strings.TrimSpace(idx.URL)
	u, err := url.Parse(base)
	if err != nil {
		return nil, base, err
	}
	if !strings.HasSuffix(u.Path, ".xml") {
		u.Path = "/.xml"
	}
	q := u.Query()
	if strings.TrimSpace(req.Query) != "" {
		q.Set("term", strings.TrimSpace(req.Query))
	}
	u.RawQuery = q.Encode()
	target := u.String()

	body, _, _, err := doGET(ctx, client, target)
	if err != nil {
		return nil, target, err
	}
	items, err := parseRSSOrAtomItems(body, idx)
	return items, target, err
}

func searchGenericRSS(ctx context.Context, client *http.Client, idx model.Indexer, req SearchRequest) ([]model.ReleaseCandidate, string, error) {
	target := strings.TrimSpace(idx.URL)
	if idx.APIPath != "" && idx.APIPath != "/api" && !strings.HasSuffix(strings.ToLower(target), strings.ToLower(idx.APIPath)) {
		target = strings.TrimRight(target, "/") + idx.APIPath
	}
	supportsQueryParam := false
	if strings.Contains(target, "{q}") {
		target = strings.ReplaceAll(target, "{q}", url.QueryEscape(strings.TrimSpace(req.Query)))
		supportsQueryParam = true
	}

	body, _, _, err := doGET(ctx, client, target)
	if err != nil {
		return nil, target, err
	}
	items, err := parseRSSOrAtomItems(body, idx)
	if err != nil {
		return nil, target, err
	}
	if !supportsQueryParam && strings.TrimSpace(req.Query) != "" {
		items = filterCandidatesByQuery(items, req.Query)
	}
	return items, target, nil
}

func filterCandidatesByQuery(items []model.ReleaseCandidate, query string) []model.ReleaseCandidate {
	tokens := significantTokens(query)
	if len(tokens) == 0 {
		return items
	}
	filtered := make([]model.ReleaseCandidate, 0, len(items))
	for _, it := range items {
		lower := strings.ToLower(it.Title)
		ok := true
		for _, tok := range tokens {
			if !strings.Contains(lower, tok) {
				ok = false
				break
			}
		}
		if ok {
			filtered = append(filtered, it)
		}
	}
	return filtered
}

// ============================================================================
// 4. AnimeTosho JSON API (https://feed.animetosho.org/json)
// ============================================================================

type animeToshoRow struct {
	ID         int    `json:"id"`
	Title      string `json:"title"`
	Link       string `json:"link"`
	Timestamp  int64  `json:"timestamp"`
	TorrentURL string `json:"torrent_url"`
	InfoHash   string `json:"info_hash"`
	MagnetURI  string `json:"magnet_uri"`
	Seeders    *int   `json:"seeders"`
	Leechers   *int   `json:"leechers"`
	TotalSize  int64  `json:"total_size"`
}

func searchAnimeToshoJSON(ctx context.Context, client *http.Client, idx model.Indexer, req SearchRequest) ([]model.ReleaseCandidate, string, error) {
	base := strings.TrimSpace(idx.URL)
	u, err := url.Parse(base)
	if err != nil {
		return nil, base, err
	}
	if u.Path == "" || u.Path == "/" || u.Path == "/api" {
		u.Path = "/json"
	}
	q := u.Query()
	if strings.TrimSpace(req.Query) != "" {
		q.Set("q", strings.TrimSpace(req.Query))
	}
	q.Set("num", strconv.Itoa(req.Limit))
	u.RawQuery = q.Encode()
	target := u.String()

	body, _, _, err := doGET(ctx, client, target)
	if err != nil {
		return nil, target, err
	}

	var rows []animeToshoRow
	if err := json.Unmarshal(bytes.TrimSpace(body), &rows); err != nil {
		return nil, target, fmt.Errorf("AnimeTosho JSON 解析失败: %w", err)
	}

	out := make([]model.ReleaseCandidate, 0, len(rows))
	for _, r := range rows {
		title := strings.TrimSpace(r.Title)
		if title == "" {
			continue
		}
		seeders := 0
		leechers := 0
		seedersKnown := false
		if r.Seeders != nil {
			seeders = *r.Seeders
			seedersKnown = true
		}
		if r.Leechers != nil {
			leechers = *r.Leechers
		}
		infoHash := strings.ToLower(strings.TrimSpace(r.InfoHash))
		magnet := strings.TrimSpace(r.MagnetURI)
		if magnet == "" && infoHash != "" {
			magnet = BuildMagnetURI(infoHash, title)
		}
		var pubTime time.Time
		pubOK := false
		if r.Timestamp > 0 {
			pubTime = time.Unix(r.Timestamp, 0)
			pubOK = true
		}
		ageHours, pubLabel := computeAgeAndPubLabel(pubTime, pubOK)

		out = append(out, model.ReleaseCandidate{
			ID:            makeCandidateID(idx.ID, title, infoHash),
			GUID:          strconv.Itoa(r.ID),
			Title:         title,
			Indexer:       idx.Name,
			Protocol:      "Torrent",
			Quality:       ParseQuality(title),
			SizeGB:        BytesToGB(r.TotalSize),
			Seeders:       seeders,
			Leechers:      leechers,
			SeedersKnown:  seedersKnown,
			Freeleech:     detectTitleFreeleech(title),
			AgeHours:      ageHours,
			PublishedAt:   pubLabel,
			PublishedUnix: computePubUnix(pubTime, pubOK),
			Language:      ParseLanguage(title),
			ReleaseGroup:  ExtractReleaseGroup(title),
			DownloadURL:   strings.TrimSpace(r.TorrentURL),
			MagnetURL:     magnet,
			InfoHash:      infoHash,
			PageURL:       strings.TrimSpace(r.Link),
			Rejections:    []string{},
		})
	}
	return out, target, nil
}
