package engine

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"syscall"
	"time"

	"jumai/internal/model"
)

var xmlStringValueRegex = regexp.MustCompile(`<string>\s*([^<]+?)\s*</string>`)

// NormalizeDownloadClient fills in protocol defaults, cleans paths/tags,
// and ensures backward compatibility with legacy DownloadClient records.
func NormalizeDownloadClient(dc model.DownloadClient) model.DownloadClient {
	dc.Name = strings.TrimSpace(dc.Name)
	rawHost := strings.TrimSpace(dc.Host)
	if strings.HasPrefix(strings.ToLower(rawHost), "https://") {
		dc.UseSSL = true
		rawHost = rawHost[8:]
	} else if strings.HasPrefix(strings.ToLower(rawHost), "http://") {
		rawHost = rawHost[7:]
	}
	if slashIdx := strings.Index(rawHost, "/"); slashIdx != -1 {
		if dc.URLBase == "" {
			dc.URLBase = rawHost[slashIdx:]
		}
		rawHost = rawHost[:slashIdx]
	}
	// Strip accidental :port from host if user typed 192.168.1.10:8080 into host field
	if h, pStr, splitErr := net.SplitHostPort(rawHost); splitErr == nil && h != "" {
		rawHost = h
		var parsedPort int
		if _, scanErr := fmt.Sscanf(pStr, "%d", &parsedPort); scanErr == nil && parsedPort > 0 && parsedPort <= 65535 {
			dc.Port = parsedPort
		}
	}
	dc.Host = strings.TrimSpace(rawHost)

	switch dc.Implementation {
	case "qBittorrent", "Transmission", "Deluge", "rTorrent", "Aria2", "SABnzbd", "NZBGet":
	default:
		dc.Implementation = "qBittorrent"
	}

	if dc.Implementation == "SABnzbd" || dc.Implementation == "NZBGet" {
		dc.Protocol = "Usenet"
	} else {
		dc.Protocol = "Torrent"
	}

	urlBase := strings.TrimSpace(dc.URLBase)
	if urlBase != "" {
		if !strings.HasPrefix(urlBase, "/") {
			urlBase = "/" + urlBase
		}
		urlBase = strings.TrimRight(urlBase, "/")
	} else {
		switch dc.Implementation {
		case "Transmission":
			urlBase = "/transmission/rpc"
		case "Deluge":
			urlBase = "/json"
		case "rTorrent":
			urlBase = "/RPC2"
		case "Aria2":
			urlBase = "/jsonrpc"
		case "NZBGet":
			urlBase = "/jsonrpc"
		}
	}
	dc.URLBase = urlBase

	dc.Username = strings.TrimSpace(dc.Username)
	dc.APIKey = strings.TrimSpace(dc.APIKey)
	dc.Category = strings.TrimSpace(dc.Category)
	if dc.Category == "" {
		if dc.Protocol == "Usenet" {
			dc.Category = "tv"
		} else {
			dc.Category = "tv-sonarr"
		}
	}
	dc.AnimeCategory = strings.TrimSpace(dc.AnimeCategory)
	dc.SavePath = strings.TrimSpace(dc.SavePath)
	dc.RemotePath = strings.TrimSpace(dc.RemotePath)
	dc.LocalPath = strings.TrimSpace(dc.LocalPath)

	if len(dc.Tags) > 0 {
		cleanTags := make([]string, 0, len(dc.Tags))
		seen := make(map[string]bool, len(dc.Tags))
		for _, t := range dc.Tags {
			trimmed := strings.TrimSpace(t)
			if trimmed == "" {
				continue
			}
			key := strings.ToLower(trimmed)
			if !seen[key] {
				seen[key] = true
				cleanTags = append(cleanTags, trimmed)
			}
		}
		dc.Tags = cleanTags
	}

	switch dc.InitialState {
	case "start", "forceStart", "paused":
	default:
		dc.InitialState = "start"
	}

	switch dc.ContentLayout {
	case "original", "subfolder", "noSubfolder":
	default:
		dc.ContentLayout = "original"
	}

	switch dc.RecentPriority {
	case "default", "first":
	default:
		dc.RecentPriority = "default"
	}

	if dc.SeedRatioLimit < 0 {
		dc.SeedRatioLimit = 0
	}
	if dc.SeedTimeLimitMinutes < 0 {
		dc.SeedTimeLimitMinutes = 0
	}
	if dc.RemoveSourceFiles != nil {
		v := *dc.RemoveSourceFiles
		dc.RemoveSourceFiles = &v
	}
	if dc.Implementation != "Aria2" {
		dc.DontSaveTorrent = false
	}

	if dc.Priority < 1 {
		dc.Priority = 1
	}
	if dc.Priority > 50 {
		dc.Priority = 50
	}
	return dc
}

// BuildDownloadClientRPCURL builds the target RPC/API URL for a download client configuration.
func BuildDownloadClientRPCURL(dc model.DownloadClient) string {
	scheme := "http"
	if dc.UseSSL {
		scheme = "https"
	}
	addr := net.JoinHostPort(dc.Host, fmt.Sprintf("%d", dc.Port))
	base := strings.TrimRight(dc.URLBase, "/")

	var suffix string
	switch dc.Implementation {
	case "qBittorrent":
		cleanBase := strings.TrimSuffix(base, "/api/v2")
		suffix = cleanBase + "/api/v2/app/version"
	case "Transmission":
		if base != "" {
			suffix = base
		} else {
			suffix = "/transmission/rpc"
		}
	case "Deluge":
		if base != "" {
			suffix = base
		} else {
			suffix = "/json"
		}
	case "rTorrent":
		if base != "" {
			suffix = base
		} else {
			suffix = "/RPC2"
		}
	case "Aria2":
		if base != "" {
			suffix = base
		} else {
			suffix = "/jsonrpc"
		}
	case "SABnzbd":
		cleanBase := strings.TrimSuffix(base, "/api")
		suffix = cleanBase + "/api?mode=queue"
	case "NZBGet":
		if base != "" {
			suffix = base
		} else {
			suffix = "/jsonrpc"
		}
	default:
		suffix = base
	}
	return fmt.Sprintf("%s://%s%s", scheme, addr, suffix)
}

// isSimulatedLANHost is retained only for legacy indexer helper references in package engine.
// Download client testing NEVER uses simulated LAN bypasses.
func isSimulatedLANHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if strings.HasSuffix(h, ".local") || strings.HasPrefix(h, "192.168.") || strings.HasPrefix(h, "10.") {
		return true
	}
	if strings.HasPrefix(h, "172.") {
		parts := strings.Split(h, ".")
		if len(parts) >= 2 {
			switch parts[1] {
			case "16", "17", "18", "19", "20", "21", "22", "23", "24", "25", "26", "27", "28", "29", "30", "31":
				return true
			}
		}
	}
	return false
}

// CustomDownloadTransport allows unit tests to intercept HTTP wire requests in restricted sandboxes without opening TCP listen sockets.
// In production this is always nil and real TCP/TLS sockets are used.
var CustomDownloadTransport http.RoundTripper

func newDownloadClientHTTP(dc model.DownloadClient, timeout time.Duration) *http.Client {
	jar, _ := cookiejar.New(nil)
	if CustomDownloadTransport != nil {
		return &http.Client{
			Timeout:   timeout,
			Transport: CustomDownloadTransport,
			Jar:       jar,
		}
	}
	dialer := &net.Dialer{
		Timeout:   3 * time.Second,
		KeepAlive: 15 * time.Second,
	}
	transport := &http.Transport{
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   3 * time.Second,
		ResponseHeaderTimeout: timeout,
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: dc.SkipCertVerify, //nolint:gosec // explicit user toggle for self-signed NAS certs
		},
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		Jar:       jar,
	}
}

func humanizeDownloadClientNetError(dc model.DownloadClient, addr string, err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	lower := strings.ToLower(msg)

	switch {
	case errors.Is(err, syscall.ECONNREFUSED) || strings.Contains(lower, "connection refused"):
		return fmt.Sprintf("连接被拒绝 (%s)：目标主机可达，但端口 %d 未开放或 %s 未运行", addr, dc.Port, dc.Implementation)
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(lower, "i/o timeout") || strings.Contains(lower, "timeout") || strings.Contains(lower, "deadline exceeded"):
		return fmt.Sprintf("连接超时 (%s)：无法访问该主机或端口，请核对 IP 地址、防火墙或 Docker 端口映射", addr)
	case strings.Contains(lower, "no such host"):
		return fmt.Sprintf("域名解析失败 (%s)：无法解析主机地址，请检查域名或局域网 DNS", dc.Host)
	case strings.Contains(lower, "no route to host") || strings.Contains(lower, "network is unreachable") || strings.Contains(lower, "host is down"):
		return fmt.Sprintf("网络不可达 (%s)：目标局域网主机离线或跨网段路由不通", addr)
	case strings.Contains(lower, "http response to https client"):
		return fmt.Sprintf("TLS 协议不匹配 (%s)：该端口运行的是明文 HTTP，请关闭「启用 HTTPS / SSL」", addr)
	case strings.Contains(lower, "x509:") || strings.Contains(lower, "certificate"):
		return fmt.Sprintf("SSL 证书校验失败 (%s)：%v（若使用局域网自签名证书，请开启「跳过自签名 SSL 证书校验」）", addr, err)
	default:
		return fmt.Sprintf("连接 %s (%s) 失败：%v", dc.Implementation, addr, err)
	}
}

func readBoundedString(r io.Reader, limit int64) string {
	b, _ := io.ReadAll(io.LimitReader(r, limit))
	return strings.TrimSpace(string(b))
}

func looksLikeHTMLOrPlainHttpOnHttpsMismatch(status int, body string) (isTLSOnHTTP bool, isHTML bool) {
	lower := strings.ToLower(body)
	if status == http.StatusBadRequest && strings.Contains(lower, "plain http request was sent to https port") {
		return true, true
	}
	if strings.Contains(lower, "<!doctype html") || strings.Contains(lower, "<html") {
		return false, true
	}
	return false, false
}

// ProbeDownloadClientLive performs a 100% real protocol-level RPC authentication & version handshake
// against qBittorrent, Transmission, Deluge, rTorrent, Aria2, SABnzbd, or NZBGet with ZERO fake bypasses.
func ProbeDownloadClientLive(ctx context.Context, raw model.DownloadClient) (ok bool, latencyMs int, serverVersion string, detail string) {
	dc := NormalizeDownloadClient(raw)
	if dc.Host == "" || dc.Port <= 0 || dc.Port > 65535 {
		return false, 0, "", "主机地址或端口号无效（端口范围 1–65535）"
	}

	scheme := "http"
	if dc.UseSSL {
		scheme = "https"
	}
	addr := net.JoinHostPort(dc.Host, fmt.Sprintf("%d", dc.Port))
	origin := fmt.Sprintf("%s://%s", scheme, addr)

	start := time.Now()
	elapsedMs := func() int {
		ms := int(time.Since(start).Milliseconds())
		if ms < 1 {
			ms = 1
		}
		return ms
	}

	client := newDownloadClientHTTP(dc, 6*time.Second)

	switch dc.Implementation {
	case "qBittorrent":
		return probeQBittorrent(ctx, client, dc, origin, addr, elapsedMs)
	case "Transmission":
		return probeTransmission(ctx, client, dc, origin, addr, elapsedMs)
	case "Deluge":
		return probeDeluge(ctx, client, dc, origin, addr, elapsedMs)
	case "rTorrent":
		return probeRTorrent(ctx, client, dc, origin, addr, elapsedMs)
	case "Aria2":
		return probeAria2(ctx, client, dc, origin, addr, elapsedMs)
	case "SABnzbd":
		return probeSABnzbd(ctx, client, dc, origin, addr, elapsedMs)
	case "NZBGet":
		return probeNZBGet(ctx, client, dc, origin, addr, elapsedMs)
	default:
		return false, 0, "", fmt.Sprintf("不支持的下载客户端类型: %s", dc.Implementation)
	}
}

func probeQBittorrent(
	ctx context.Context,
	client *http.Client,
	dc model.DownloadClient,
	origin string,
	addr string,
	elapsedMs func() int,
) (bool, int, string, string) {
	basePath := strings.TrimSuffix(strings.TrimRight(dc.URLBase, "/"), "/api/v2")
	baseURL := origin + basePath

	// Step 1: Perform /api/v2/auth/login if credentials are supplied
	if dc.Username != "" || dc.Password != "" {
		form := url.Values{}
		form.Set("username", dc.Username)
		form.Set("password", dc.Password)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/v2/auth/login", strings.NewReader(form.Encode()))
		if err != nil {
			return false, 0, "", fmt.Sprintf("构建 qBittorrent 登录请求失败: %v", err)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", origin)
		req.Header.Set("Referer", baseURL+"/")
		req.Header.Set("User-Agent", "Jumai/2.5 (qBittorrent RPC Probe)")

		resp, err := client.Do(req)
		if err != nil {
			return false, elapsedMs(), "", humanizeDownloadClientNetError(dc, addr, err)
		}
		loginBody := readBoundedString(resp.Body, 16*1024)
		_ = resp.Body.Close()

		if tlsMismatch, _ := looksLikeHTMLOrPlainHttpOnHttpsMismatch(resp.StatusCode, loginBody); tlsMismatch {
			return false, elapsedMs(), "", fmt.Sprintf("协议不匹配 (%s)：目标端口启用了 HTTPS，请开启「启用 HTTPS / SSL」", addr)
		}
		if resp.StatusCode == http.StatusForbidden {
			return false, elapsedMs(), "", fmt.Sprintf("qBittorrent 拒绝登录 (HTTP 403)：IP 可能因多次密码错误被临时封禁，或启用了 Host Header 校验 (%s)", loginBody)
		}
		if strings.EqualFold(loginBody, "Fails.") {
			return false, elapsedMs(), "", "qBittorrent 登录认证失败：WebUI 用户名或密码错误"
		}
	}

	// Step 2: Query authenticated /api/v2/app/version to verify genuine qBittorrent daemon & session
	verReq, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/v2/app/version", nil)
	if err != nil {
		return false, 0, "", fmt.Sprintf("构建 qBittorrent 版本探测失败: %v", err)
	}
	verReq.Header.Set("Origin", origin)
	verReq.Header.Set("Referer", baseURL+"/")
	verReq.Header.Set("User-Agent", "Jumai/2.5 (qBittorrent RPC Probe)")

	verResp, err := client.Do(verReq)
	if err != nil {
		return false, elapsedMs(), "", humanizeDownloadClientNetError(dc, addr, err)
	}
	appVer := readBoundedString(verResp.Body, 16*1024)
	_ = verResp.Body.Close()

	if tlsMismatch, isHTML := looksLikeHTMLOrPlainHttpOnHttpsMismatch(verResp.StatusCode, appVer); tlsMismatch {
		return false, elapsedMs(), "", fmt.Sprintf("协议不匹配 (%s)：目标端口启用了 HTTPS，请开启「启用 HTTPS / SSL」", addr)
	} else if isHTML {
		return false, elapsedMs(), "", fmt.Sprintf("端口 %s 返回了 HTML 网页而非 qBittorrent API（请确认端口或 URL Base 是否正确）", addr)
	}

	if verResp.StatusCode == http.StatusUnauthorized || verResp.StatusCode == http.StatusForbidden {
		if dc.Username == "" && dc.Password == "" {
			return false, elapsedMs(), "", "qBittorrent 需要身份验证 (HTTP 403)：请填写 WebUI 用户名与密码"
		}
		return false, elapsedMs(), "", "qBittorrent 会话未授权 (HTTP 403)：用户名或密码无效"
	}
	if verResp.StatusCode != http.StatusOK {
		return false, elapsedMs(), "", fmt.Sprintf("qBittorrent API 返回异常状态 HTTP %d（请确认端口与 URL Base 路径）", verResp.StatusCode)
	}
	if appVer == "" || len(appVer) > 40 || strings.ContainsAny(appVer, "<>{}\n") {
		return false, elapsedMs(), "", fmt.Sprintf("端口 %s 响应不是有效的 qBittorrent WebUI 实例", addr)
	}

	// Step 3: Fetch WebAPI version & default save path on the same keep-alive session
	apiVer := ""
	if apiReq, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/v2/app/webapiVersion", nil); reqErr == nil {
		apiReq.Header.Set("Origin", origin)
		apiReq.Header.Set("Referer", baseURL+"/")
		if apiResp, doErr := client.Do(apiReq); doErr == nil {
			v := readBoundedString(apiResp.Body, 256)
			_ = apiResp.Body.Close()
			if apiResp.StatusCode == http.StatusOK && len(v) <= 24 && !strings.ContainsAny(v, "<>{}") {
				apiVer = v
			}
		}
	}

	defaultDir := ""
	if dirReq, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/v2/app/defaultSavePath", nil); reqErr == nil {
		dirReq.Header.Set("Origin", origin)
		dirReq.Header.Set("Referer", baseURL+"/")
		if dirResp, doErr := client.Do(dirReq); doErr == nil {
			d := readBoundedString(dirResp.Body, 1024)
			_ = dirResp.Body.Close()
			if dirResp.StatusCode == http.StatusOK && len(d) > 0 && len(d) <= 260 && !strings.ContainsAny(d, "<>{}") {
				defaultDir = d
			}
		}
	}

	ms := elapsedMs()
	verLabel := fmt.Sprintf("qBittorrent %s", appVer)
	extra := []string{}
	if apiVer != "" {
		extra = append(extra, "WebAPI "+apiVer)
	}
	if defaultDir != "" {
		extra = append(extra, "默认目录 "+defaultDir)
	}
	extra = append(extra, fmt.Sprintf("%d ms", ms))
	return true, ms, verLabel, fmt.Sprintf("%s 真实登录与握手成功 [%s]", verLabel, strings.Join(extra, " · "))
}

func probeTransmission(
	ctx context.Context,
	client *http.Client,
	dc model.DownloadClient,
	origin string,
	addr string,
	elapsedMs func() int,
) (bool, int, string, string) {
	rpcPath := dc.URLBase
	if rpcPath == "" {
		rpcPath = "/transmission/rpc"
	}
	endpoint := origin + rpcPath
	payload := []byte(`{"method":"session-get"}`)

	sendReq := func(sessionID string) (*http.Response, string, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
		if err != nil {
			return nil, "", err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "Jumai/2.5 (Transmission RPC Probe)")
		if sessionID != "" {
			req.Header.Set("X-Transmission-Session-Id", sessionID)
		}
		if dc.Username != "" || dc.Password != "" {
			req.SetBasicAuth(dc.Username, dc.Password)
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, "", err
		}
		body := readBoundedString(resp.Body, 64*1024)
		_ = resp.Body.Close()
		return resp, body, nil
	}

	resp, body, err := sendReq("")
	if err != nil {
		return false, elapsedMs(), "", humanizeDownloadClientNetError(dc, addr, err)
	}
	if tlsMismatch, _ := looksLikeHTMLOrPlainHttpOnHttpsMismatch(resp.StatusCode, body); tlsMismatch {
		return false, elapsedMs(), "", fmt.Sprintf("协议不匹配 (%s)：目标端口启用了 HTTPS，请开启「启用 HTTPS / SSL」", addr)
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return false, elapsedMs(), "", "Transmission RPC 认证失败 (HTTP 401/403)：请核对用户名与密码"
	}
	if resp.StatusCode == http.StatusConflict {
		sid := strings.TrimSpace(resp.Header.Get("X-Transmission-Session-Id"))
		if sid == "" {
			return false, elapsedMs(), "", fmt.Sprintf("端口 %s 返回 HTTP 409 但缺少 X-Transmission-Session-Id，非有效 Transmission RPC 服务", addr)
		}
		resp, body, err = sendReq(sid)
		if err != nil {
			return false, elapsedMs(), "", humanizeDownloadClientNetError(dc, addr, err)
		}
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return false, elapsedMs(), "", "Transmission RPC 认证失败 (HTTP 401/403)：请核对用户名与密码"
	}
	if resp.StatusCode != http.StatusOK {
		return false, elapsedMs(), "", fmt.Sprintf("Transmission RPC 返回 HTTP %d（请确认 RPC 路径是否为 %s）", resp.StatusCode, rpcPath)
	}

	var parsed struct {
		Result    string `json:"result"`
		Arguments struct {
			Version     string `json:"version"`
			RPCVersion  int    `json:"rpc-version"`
			DownloadDir string `json:"download-dir"`
		} `json:"arguments"`
	}
	if err := json.Unmarshal([]byte(body), &parsed); err != nil || parsed.Result != "success" || parsed.Arguments.Version == "" {
		return false, elapsedMs(), "", fmt.Sprintf("端口 %s 返回的数据不是有效的 Transmission RPC 响应", addr)
	}

	ms := elapsedMs()
	verLabel := "Transmission " + parsed.Arguments.Version
	detail := fmt.Sprintf("%s (RPC v%d) 真实会话认证成功", verLabel, parsed.Arguments.RPCVersion)
	if parsed.Arguments.DownloadDir != "" {
		detail += fmt.Sprintf(" [下载目录: %s · %d ms]", parsed.Arguments.DownloadDir, ms)
	} else {
		detail += fmt.Sprintf(" [%d ms]", ms)
	}
	return true, ms, verLabel, detail
}

func probeDeluge(
	ctx context.Context,
	client *http.Client,
	dc model.DownloadClient,
	origin string,
	addr string,
	elapsedMs func() int,
) (bool, int, string, string) {
	rpcPath := dc.URLBase
	if rpcPath == "" {
		rpcPath = "/json"
	}
	endpoint := origin + rpcPath

	callDeluge := func(method string, params any, id int) (*http.Response, string, error) {
		reqObj := map[string]any{
			"method": method,
			"params": params,
			"id":     id,
		}
		rawBytes, _ := json.Marshal(reqObj)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBytes))
		if err != nil {
			return nil, "", err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return nil, "", err
		}
		body := readBoundedString(resp.Body, 64*1024)
		_ = resp.Body.Close()
		return resp, body, nil
	}

	resp, body, err := callDeluge("auth.login", []string{dc.Password}, 1)
	if err != nil {
		return false, elapsedMs(), "", humanizeDownloadClientNetError(dc, addr, err)
	}
	if tlsMismatch, _ := looksLikeHTMLOrPlainHttpOnHttpsMismatch(resp.StatusCode, body); tlsMismatch {
		return false, elapsedMs(), "", fmt.Sprintf("协议不匹配 (%s)：目标端口启用了 HTTPS，请开启「启用 HTTPS / SSL」", addr)
	}
	if resp.StatusCode != http.StatusOK {
		return false, elapsedMs(), "", fmt.Sprintf("Deluge WebUI JSON-RPC 返回 HTTP %d（默认端口 8112，路径 /json）", resp.StatusCode)
	}

	var authRes struct {
		Result bool `json:"result"`
		Error  *struct {
			Message string `json:"message"`
			Code    int    `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &authRes); err != nil {
		return false, elapsedMs(), "", fmt.Sprintf("端口 %s 响应不是有效的 Deluge JSON-RPC 服务", addr)
	}
	if authRes.Error != nil {
		return false, elapsedMs(), "", fmt.Sprintf("Deluge RPC 错误：%s", authRes.Error.Message)
	}
	if !authRes.Result {
		return false, elapsedMs(), "", "Deluge WebUI 登录认证失败：访问密码不正确"
	}

	verLabel := "Deluge WebUI"
	if _, infoBody, infoErr := callDeluge("daemon.info", []any{}, 2); infoErr == nil {
		var infoRes struct {
			Result string `json:"result"`
		}
		if json.Unmarshal([]byte(infoBody), &infoRes) == nil && infoRes.Result != "" {
			verLabel = "Deluge " + infoRes.Result
		}
	}

	ms := elapsedMs()
	return true, ms, verLabel, fmt.Sprintf("%s JSON-RPC 真实登录握手成功 [%d ms]", verLabel, ms)
}

func probeRTorrent(
	ctx context.Context,
	client *http.Client,
	dc model.DownloadClient,
	origin string,
	addr string,
	elapsedMs func() int,
) (bool, int, string, string) {
	rpcPath := dc.URLBase
	if rpcPath == "" {
		rpcPath = "/RPC2"
	}
	endpoint := origin + rpcPath
	xmlPayload := `<?xml version="1.0"?><methodCall><methodName>system.client_version</methodName><params></params></methodCall>`

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(xmlPayload))
	if err != nil {
		return false, 0, "", fmt.Sprintf("构建 rTorrent XML-RPC 请求失败: %v", err)
	}
	req.Header.Set("Content-Type", "text/xml")
	if dc.Username != "" || dc.Password != "" {
		req.SetBasicAuth(dc.Username, dc.Password)
	}

	resp, err := client.Do(req)
	if err != nil {
		return false, elapsedMs(), "", humanizeDownloadClientNetError(dc, addr, err)
	}
	body := readBoundedString(resp.Body, 32*1024)
	_ = resp.Body.Close()

	if tlsMismatch, _ := looksLikeHTMLOrPlainHttpOnHttpsMismatch(resp.StatusCode, body); tlsMismatch {
		return false, elapsedMs(), "", fmt.Sprintf("协议不匹配 (%s)：目标端口启用了 HTTPS，请开启「启用 HTTPS / SSL」", addr)
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return false, elapsedMs(), "", "rTorrent XML-RPC 认证失败 (HTTP 401/403)：请核对 HTTP Basic 用户名与密码"
	}
	if resp.StatusCode != http.StatusOK {
		return false, elapsedMs(), "", fmt.Sprintf("rTorrent XML-RPC 返回 HTTP %d（请确认 RPC 路径如 /RPC2）", resp.StatusCode)
	}
	if !strings.Contains(body, "<methodResponse>") || strings.Contains(body, "<fault>") {
		return false, elapsedMs(), "", fmt.Sprintf("端口 %s 返回内容不是有效的 rTorrent XML-RPC 响应", addr)
	}

	ver := ""
	if m := xmlStringValueRegex.FindStringSubmatch(body); len(m) > 1 {
		ver = strings.TrimSpace(m[1])
	}
	ms := elapsedMs()
	verLabel := "rTorrent"
	if ver != "" {
		verLabel = "rTorrent " + ver
	}
	return true, ms, verLabel, fmt.Sprintf("%s XML-RPC 真实握手成功 [%d ms]", verLabel, ms)
}

func probeAria2(
	ctx context.Context,
	client *http.Client,
	dc model.DownloadClient,
	origin string,
	addr string,
	elapsedMs func() int,
) (bool, int, string, string) {
	rpcPath := dc.URLBase
	if rpcPath == "" {
		rpcPath = "/jsonrpc"
	}
	endpoint := origin + rpcPath

	params := []any{}
	if dc.APIKey != "" {
		sec := strings.TrimPrefix(dc.APIKey, "token:")
		params = append(params, "token:"+sec)
	}
	reqObj := map[string]any{
		"jsonrpc": "2.0",
		"id":      "jumai-probe",
		"method":  "aria2.getVersion",
		"params":  params,
	}
	rawBytes, _ := json.Marshal(reqObj)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBytes))
	if err != nil {
		return false, 0, "", fmt.Sprintf("构建 Aria2 JSON-RPC 请求失败: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if dc.Username != "" || dc.Password != "" {
		req.SetBasicAuth(dc.Username, dc.Password)
	}

	resp, err := client.Do(req)
	if err != nil {
		return false, elapsedMs(), "", humanizeDownloadClientNetError(dc, addr, err)
	}
	body := readBoundedString(resp.Body, 32*1024)
	_ = resp.Body.Close()

	if tlsMismatch, _ := looksLikeHTMLOrPlainHttpOnHttpsMismatch(resp.StatusCode, body); tlsMismatch {
		return false, elapsedMs(), "", fmt.Sprintf("协议不匹配 (%s)：目标端口启用了 HTTPS，请开启「启用 HTTPS / SSL」", addr)
	}

	var rpcRes struct {
		Result *struct {
			Version         string   `json:"version"`
			EnabledFeatures []string `json:"enabledFeatures"`
		} `json:"result"`
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &rpcRes); err != nil {
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return false, elapsedMs(), "", "Aria2 HTTP 访问被拒绝 (HTTP 401/403)"
		}
		return false, elapsedMs(), "", fmt.Sprintf("端口 %s 返回内容不是有效的 Aria2 JSON-RPC 响应 (HTTP %d)", addr, resp.StatusCode)
	}
	if rpcRes.Error != nil {
		if strings.Contains(strings.ToLower(rpcRes.Error.Message), "unauthorized") {
			return false, elapsedMs(), "", "Aria2 RPC 密钥鉴权失败 (Unauthorized)：请核对 rpc-secret 令牌"
		}
		return false, elapsedMs(), "", fmt.Sprintf("Aria2 RPC 返回错误：%s (code %d)", rpcRes.Error.Message, rpcRes.Error.Code)
	}
	if rpcRes.Result == nil || rpcRes.Result.Version == "" {
		return false, elapsedMs(), "", fmt.Sprintf("端口 %s 未返回有效的 Aria2 版本信息", addr)
	}

	hasBT := false
	for _, f := range rpcRes.Result.EnabledFeatures {
		if strings.EqualFold(f, "BitTorrent") {
			hasBT = true
			break
		}
	}
	ms := elapsedMs()
	verLabel := "Aria2 v" + rpcRes.Result.Version
	btNote := "BitTorrent 模块已启用"
	if !hasBT && len(rpcRes.Result.EnabledFeatures) > 0 {
		btNote = "警告: 当前 Aria2 未编译 BitTorrent 模块"
	}
	return true, ms, verLabel, fmt.Sprintf("%s JSON-RPC 真实鉴权通过 [%s · %d ms]", verLabel, btNote, ms)
}

func probeSABnzbd(
	ctx context.Context,
	client *http.Client,
	dc model.DownloadClient,
	origin string,
	addr string,
	elapsedMs func() int,
) (bool, int, string, string) {
	if dc.APIKey == "" {
		return false, 0, "", "SABnzbd 必须填写 API Key 才能验证队列访问权限"
	}
	basePath := strings.TrimSuffix(strings.TrimRight(dc.URLBase, "/"), "/api")
	q := url.Values{}
	q.Set("mode", "queue")
	q.Set("limit", "1")
	q.Set("output", "json")
	q.Set("apikey", dc.APIKey)
	endpoint := fmt.Sprintf("%s%s/api?%s", origin, basePath, q.Encode())

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return false, 0, "", fmt.Sprintf("构建 SABnzbd 请求失败: %v", err)
	}
	if dc.Username != "" || dc.Password != "" {
		req.SetBasicAuth(dc.Username, dc.Password)
	}

	resp, err := client.Do(req)
	if err != nil {
		return false, elapsedMs(), "", humanizeDownloadClientNetError(dc, addr, err)
	}
	body := readBoundedString(resp.Body, 64*1024)
	_ = resp.Body.Close()

	if tlsMismatch, _ := looksLikeHTMLOrPlainHttpOnHttpsMismatch(resp.StatusCode, body); tlsMismatch {
		return false, elapsedMs(), "", fmt.Sprintf("协议不匹配 (%s)：目标端口启用了 HTTPS，请开启「启用 HTTPS / SSL」", addr)
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return false, elapsedMs(), "", "SABnzbd HTTP 认证失败 (HTTP 401/403)"
	}

	var sabRes struct {
		Error string `json:"error"`
		Queue *struct {
			Version    string `json:"version"`
			Diskspace1 string `json:"diskspace1"`
		} `json:"queue"`
	}
	if err := json.Unmarshal([]byte(body), &sabRes); err != nil {
		return false, elapsedMs(), "", fmt.Sprintf("端口 %s 返回内容不是有效的 SABnzbd JSON API 响应 (HTTP %d)", addr, resp.StatusCode)
	}
	if sabRes.Error != "" {
		return false, elapsedMs(), "", fmt.Sprintf("SABnzbd API Key 鉴权失败：%s", sabRes.Error)
	}
	if sabRes.Queue == nil || sabRes.Queue.Version == "" {
		return false, elapsedMs(), "", fmt.Sprintf("端口 %s 未返回有效的 SABnzbd 队列数据", addr)
	}

	ms := elapsedMs()
	verLabel := "SABnzbd " + sabRes.Queue.Version
	extra := fmt.Sprintf("%d ms", ms)
	if sabRes.Queue.Diskspace1 != "" {
		extra = fmt.Sprintf("可用空间 %s GB · %d ms", sabRes.Queue.Diskspace1, ms)
	}
	return true, ms, verLabel, fmt.Sprintf("%s API 真实鉴权通过 [%s]", verLabel, extra)
}

func probeNZBGet(
	ctx context.Context,
	client *http.Client,
	dc model.DownloadClient,
	origin string,
	addr string,
	elapsedMs func() int,
) (bool, int, string, string) {
	rpcPath := dc.URLBase
	if rpcPath == "" {
		rpcPath = "/jsonrpc"
	}
	endpoint := origin + rpcPath
	payload := []byte(`{"version":"1.1","method":"version","params":[]}`)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return false, 0, "", fmt.Sprintf("构建 NZBGet JSON-RPC 请求失败: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if dc.Username != "" || dc.Password != "" {
		req.SetBasicAuth(dc.Username, dc.Password)
	}

	resp, err := client.Do(req)
	if err != nil {
		return false, elapsedMs(), "", humanizeDownloadClientNetError(dc, addr, err)
	}
	body := readBoundedString(resp.Body, 32*1024)
	_ = resp.Body.Close()

	if tlsMismatch, _ := looksLikeHTMLOrPlainHttpOnHttpsMismatch(resp.StatusCode, body); tlsMismatch {
		return false, elapsedMs(), "", fmt.Sprintf("协议不匹配 (%s)：目标端口启用了 HTTPS，请开启「启用 HTTPS / SSL」", addr)
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return false, elapsedMs(), "", "NZBGet 认证失败 (HTTP 401/403)：请核对 ControlUsername 与密码"
	}
	if resp.StatusCode != http.StatusOK {
		return false, elapsedMs(), "", fmt.Sprintf("NZBGet JSON-RPC 返回 HTTP %d", resp.StatusCode)
	}

	var nzbRes struct {
		Result string `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &nzbRes); err != nil {
		return false, elapsedMs(), "", fmt.Sprintf("端口 %s 返回内容不是有效的 NZBGet JSON-RPC 响应", addr)
	}
	if nzbRes.Error != nil {
		return false, elapsedMs(), "", fmt.Sprintf("NZBGet RPC 错误：%s", nzbRes.Error.Message)
	}
	if nzbRes.Result == "" {
		return false, elapsedMs(), "", fmt.Sprintf("端口 %s 未返回有效的 NZBGet 版本号", addr)
	}

	ms := elapsedMs()
	verLabel := "NZBGet v" + nzbRes.Result
	return true, ms, verLabel, fmt.Sprintf("%s JSON-RPC 真实认证通过 [%d ms]", verLabel, ms)
}

// TestDownloadClientConnectivity validates parameters and executes a real protocol-level RPC handshake.
func TestDownloadClientConnectivity(raw model.DownloadClient) (ok bool, latencyMs int, detail string) {
	ctx, cancel := context.WithTimeout(context.Background(), 6500*time.Millisecond)
	defer cancel()
	ok, latencyMs, _, detail = ProbeDownloadClientLive(ctx, raw)
	return ok, latencyMs, detail
}

// TestDownloadClientConfig tests an unsaved or draft download client payload directly from the modal over real network + RPC.
func (s *Service) TestDownloadClientConfig(dc model.DownloadClient) (bool, int, string, string, error) {
	s.mu.RLock()
	if dc.ID != "" && dc.Password == "" && dc.APIKey == "" {
		for _, existing := range s.state.Workspace.DownloadClients {
			if existing.ID == dc.ID {
				if dc.Password == "" {
					dc.Password = existing.Password
				}
				if dc.APIKey == "" {
					dc.APIKey = existing.APIKey
				}
				break
			}
		}
	}
	s.mu.RUnlock()

	ctx, cancel := context.WithTimeout(context.Background(), 6500*time.Millisecond)
	defer cancel()
	ok, ms, ver, detail := ProbeDownloadClientLive(ctx, dc)
	return ok, ms, ver, detail, nil
}
