package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"jumai/internal/model"
	"jumai/internal/security"
)

// CustomWebhookTransport allows integration tests to intercept outbound Webhook HTTP traffic
// deterministically without opening loopback sockets. When nil, a real HTTP transport is used.
var CustomWebhookTransport http.RoundTripper

const (
	maxPendingDigestEvents = 200
	digestRetryBackoff     = 10 * time.Minute
)

func allowLocalOutboundURLs() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("JUMAI_ALLOW_LOCAL_URLS")), "true")
}

func isForbiddenOutboundIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return true
	}
	if v4 := ip.To4(); v4 != nil && v4[0] == 0 {
		return true
	}
	return false
}

// ValidateSafeExternalURL verifies http(s) scheme and blocks loopback, Docker host-gateway, and link-local/cloud-metadata SSRF targets.
func ValidateSafeExternalURL(raw string) (string, error) {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return "", nil
	}
	u, err := url.Parse(clean)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || strings.TrimSpace(u.Host) == "" {
		return "", fmt.Errorf("%w: 地址格式无效，需为以 http:// 或 https:// 开头的完整 URL", ErrValidation)
	}
	if allowLocalOutboundURLs() {
		return clean, nil
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "localhost" ||
		strings.HasSuffix(host, ".localhost") ||
		host == "host.docker.internal" ||
		host == "gateway.docker.internal" ||
		host == "metadata.google.internal" {
		return "", fmt.Errorf("%w: 安全策略禁止访问本机环回或宿主机内部地址 (%s)", ErrValidation, host)
	}
	if ip := net.ParseIP(host); ip != nil && isForbiddenOutboundIP(ip) {
		return "", fmt.Errorf("%w: 安全策略禁止访问环回或链路本地元数据地址 (%s)", ErrValidation, host)
	}
	return clean, nil
}

// NewSafeExternalHTTPClient builds an HTTP client whose DialContext and CheckRedirect block loopback/link-local SSRF and DNS rebinding.
func NewSafeExternalHTTPClient(timeout time.Duration, customRT http.RoundTripper) *http.Client {
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	checkRedirect := func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return fmt.Errorf("%w: 重定向次数过多", ErrValidation)
		}
		if _, err := ValidateSafeExternalURL(req.URL.String()); err != nil {
			return err
		}
		return nil
	}
	if customRT != nil {
		return &http.Client{
			Timeout:       timeout,
			Transport:     customRT,
			CheckRedirect: checkRedirect,
		}
	}
	dialer := &net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	return &http.Client{
		Timeout:       timeout,
		CheckRedirect: checkRedirect,
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				if allowLocalOutboundURLs() {
					return dialer.DialContext(ctx, network, addr)
				}
				host, port, err := net.SplitHostPort(addr)
				if err != nil {
					return nil, err
				}
				ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
				if err != nil {
					return nil, err
				}
				for _, ipAddr := range ips {
					if isForbiddenOutboundIP(ipAddr.IP) {
						return nil, fmt.Errorf("%w: 目标域名解析到了受保护的内部地址 (%s)", ErrValidation, ipAddr.IP.String())
					}
				}
				if len(ips) == 0 {
					return nil, fmt.Errorf("无法解析目标主机 %s", host)
				}
				return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
			},
			TLSHandshakeTimeout:   6 * time.Second,
			ResponseHeaderTimeout: timeout,
		},
	}
}

func newWebhookHTTPClient(timeout time.Duration) *http.Client {
	return NewSafeExternalHTTPClient(timeout, CustomWebhookTransport)
}

func NormalizeDigestFrequency(raw model.DigestFrequency) (model.DigestFrequency, error) {
	clean := model.DigestFrequency(strings.ToLower(strings.TrimSpace(string(raw))))
	switch clean {
	case "", model.DigestRealtime:
		return model.DigestRealtime, nil
	case model.DigestDaily:
		return model.DigestDaily, nil
	case model.DigestWeekly:
		return model.DigestWeekly, nil
	default:
		return "", fmt.Errorf("%w: 不支持的通知汇总频率 %s（需为 realtime、daily 或 weekly）", ErrValidation, raw)
	}
}

func ValidateWebhookURL(raw string) (string, error) {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return "", nil
	}
	valid, err := ValidateSafeExternalURL(clean)
	if err != nil {
		return "", fmt.Errorf("%w: Webhook %s", ErrValidation, strings.TrimPrefix(err.Error(), ErrValidation.Error()+": "))
	}
	return valid, nil
}

func NormalizeAndValidateNotificationPrefs(input, prev model.NotificationPrefs) (model.NotificationPrefs, error) {
	freq, err := NormalizeDigestFrequency(input.DigestFrequency)
	if err != nil {
		return model.NotificationPrefs{}, err
	}
	webhookURL, err := ValidateWebhookURL(input.WebhookURL)
	if err != nil {
		return model.NotificationPrefs{}, err
	}

	out := model.NotificationPrefs{
		OnGrab:             input.OnGrab,
		OnImport:           input.OnImport,
		OnUpgrade:          input.OnUpgrade,
		OnHealthIssue:      input.OnHealthIssue,
		DigestFrequency:    freq,
		WebhookURL:         webhookURL,
		PendingDigestCount: prev.PendingDigestCount,
		LastDigestSentAt:   prev.LastDigestSentAt,
		LastWebhookSentAt:  prev.LastWebhookSentAt,
		LastWebhookStatus:  prev.LastWebhookStatus,
		LastWebhookDetail:  prev.LastWebhookDetail,
	}
	if strings.TrimSpace(prev.WebhookURL) != webhookURL {
		out.LastWebhookSentAt = ""
		out.LastWebhookStatus = ""
		out.LastWebhookDetail = ""
	}
	return out, nil
}

func NotificationCategoryEnabled(prefs model.NotificationPrefs, category string) bool {
	switch strings.ToLower(strings.TrimSpace(category)) {
	case "grab":
		return prefs.OnGrab
	case "import":
		return prefs.OnImport
	case "upgrade":
		return prefs.OnUpgrade
	case "health":
		return prefs.OnHealthIssue
	default:
		return true
	}
}

// DetectWebhookProvider identifies common Webhook ecosystems by URL pattern so Jumai can emit
// their native JSON schema automatically.
func DetectWebhookProvider(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "标准 JSON Webhook"
	}
	host := strings.ToLower(u.Hostname())
	path := strings.ToLower(u.Path)

	switch {
	case (strings.Contains(host, "discord.com") || strings.Contains(host, "discordapp.com")) && strings.Contains(path, "/api/webhooks/"):
		return "Discord"
	case (strings.Contains(host, "feishu.cn") || strings.Contains(host, "larksuite.com")) && strings.Contains(path, "/bot/"):
		return "飞书 / Lark"
	case strings.Contains(host, "dingtalk.com") && strings.Contains(path, "/robot/"):
		return "钉钉机器人"
	case strings.Contains(host, "qyapi.weixin.qq.com") && strings.Contains(path, "/webhook/"):
		return "企业微信机器人"
	case strings.Contains(host, "hooks.slack.com"):
		return "Slack"
	case strings.Contains(host, "api.telegram.org") && strings.Contains(path, "/bot"):
		return "Telegram Bot"
	case strings.HasSuffix(path, "/message") && u.Query().Get("token") != "":
		return "Gotify"
	case strings.Contains(host, "api.day.app") || strings.Contains(host, "bark") || strings.HasSuffix(path, "/push"):
		return "Bark"
	default:
		return "标准 JSON Webhook"
	}
}

type WebhookDigestStats struct {
	MonitoredSeries    int `json:"monitoredSeries"`
	TotalSeries        int `json:"totalSeries"`
	DownloadedEpisodes int `json:"downloadedEpisodes"`
	MissingEpisodes    int `json:"missingEpisodes"`
	UpcomingWeekCount  int `json:"upcomingWeekCount"`
	GrabCount          int `json:"grabCount"`
	ImportCount        int `json:"importCount"`
	UpgradeCount       int `json:"upgradeCount"`
	HealthCount        int `json:"healthCount"`
}

type WebhookEventPayload struct {
	EventType string                      `json:"eventType"` // "grab" | "import" | "upgrade" | "health" | "system" | "digest" | "test"
	Frequency model.DigestFrequency       `json:"frequency"` // "realtime" | "daily" | "weekly"
	Title     string                      `json:"title"`
	Message   string                      `json:"message"`
	SeriesID  string                      `json:"seriesId,omitempty"`
	Timestamp string                      `json:"timestamp"`
	SentAt    string                      `json:"sentAt"`
	Items     []model.DigestBufferedEvent `json:"items,omitempty"`
	Stats     *WebhookDigestStats         `json:"stats,omitempty"`
}

func discordEmbedColor(eventType string) int {
	switch eventType {
	case "grab":
		return 0x0EA5E9 // sky-500
	case "import":
		return 0x10B981 // emerald-500
	case "upgrade":
		return 0x6366F1 // indigo-500
	case "health":
		return 0xF59E0B // amber-500
	case "digest":
		return 0x8B5CF6 // violet-500
	default:
		return 0x0284C7 // sky-600
	}
}

// BuildWebhookHTTPRequest constructs a platform-native HTTP POST request for the target Webhook endpoint.
func BuildWebhookHTTPRequest(ctx context.Context, rawURL string, payload WebhookEventPayload) (*http.Request, string, error) {
	cleanURL, err := ValidateWebhookURL(rawURL)
	if err != nil {
		return nil, "", err
	}
	if payload.SentAt == "" {
		payload.SentAt = time.Now().Format(time.RFC3339)
	}
	if payload.Timestamp == "" {
		payload.Timestamp = FormatLocalTimestamp(time.Now())
	}
	if payload.Frequency == "" {
		payload.Frequency = model.DigestRealtime
	}

	provider := DetectWebhookProvider(cleanURL)
	var bodyObj any

	switch provider {
	case "Discord":
		desc := payload.Message
		if len(desc) > 3900 {
			desc = desc[:3900] + "…"
		}
		bodyObj = map[string]any{
			"username": "剧脉 Jumai",
			"content":  fmt.Sprintf("**%s**", payload.Title),
			"embeds": []map[string]any{
				{
					"title":       payload.Title,
					"description": desc,
					"color":       discordEmbedColor(payload.EventType),
					"timestamp":   payload.SentAt,
					"footer": map[string]any{
						"text": fmt.Sprintf("剧脉 Jumai · %s (%s)", payload.EventType, payload.Frequency),
					},
				},
			},
		}

	case "飞书 / Lark":
		bodyObj = map[string]any{
			"msg_type": "text",
			"content": map[string]any{
				"text": fmt.Sprintf("【剧脉 Jumai】%s\n%s\n时间：%s", payload.Title, payload.Message, payload.Timestamp),
			},
		}

	case "钉钉机器人":
		bodyObj = map[string]any{
			"msgtype": "markdown",
			"markdown": map[string]any{
				"title": payload.Title,
				"text":  fmt.Sprintf("### %s\n\n%s\n\n> 剧脉 Jumai · %s", payload.Title, strings.ReplaceAll(payload.Message, "\n", "\n\n"), payload.Timestamp),
			},
		}

	case "企业微信机器人":
		bodyObj = map[string]any{
			"msgtype": "markdown",
			"markdown": map[string]any{
				"content": fmt.Sprintf("**%s**\n%s\n> 剧脉 Jumai · %s", payload.Title, payload.Message, payload.Timestamp),
			},
		}

	case "Slack":
		bodyObj = map[string]any{
			"text": fmt.Sprintf("*%s*\n%s", payload.Title, payload.Message),
		}

	case "Telegram Bot":
		u, _ := url.Parse(cleanURL)
		chatID := ""
		if u != nil {
			chatID = strings.TrimSpace(u.Query().Get("chat_id"))
		}
		tgMap := map[string]any{
			"text": fmt.Sprintf("【剧脉 Jumai】%s\n%s", payload.Title, payload.Message),
		}
		if chatID != "" {
			tgMap["chat_id"] = chatID
		}
		bodyObj = tgMap

	case "Gotify":
		priority := 5
		if payload.EventType == "health" {
			priority = 8
		}
		bodyObj = map[string]any{
			"title":    payload.Title,
			"message":  payload.Message,
			"priority": priority,
		}

	case "Bark":
		barkPayload := map[string]any{
			"title":     payload.Title,
			"body":      payload.Message,
			"group":     "剧脉 Jumai",
			"eventType": payload.EventType,
			"frequency": payload.Frequency,
			"timestamp": payload.Timestamp,
		}
		if payload.SeriesID != "" {
			barkPayload["seriesId"] = payload.SeriesID
		}
		bodyObj = barkPayload

	default:
		unified := map[string]any{
			"source":    "jumai",
			"eventType": payload.EventType,
			"frequency": payload.Frequency,
			"title":     payload.Title,
			"message":   payload.Message,
			"body":      payload.Message,
			"text":      fmt.Sprintf("%s\n%s", payload.Title, payload.Message),
			"content":   fmt.Sprintf("**%s**\n%s", payload.Title, payload.Message),
			"group":     "剧脉 Jumai",
			"timestamp": payload.Timestamp,
			"sentAt":    payload.SentAt,
		}
		if payload.SeriesID != "" {
			unified["seriesId"] = payload.SeriesID
		}
		if len(payload.Items) > 0 {
			unified["items"] = payload.Items
		}
		if payload.Stats != nil {
			unified["stats"] = payload.Stats
		}
		bodyObj = unified
	}

	rawJSON, err := json.Marshal(bodyObj)
	if err != nil {
		return nil, provider, fmt.Errorf("编码 Webhook JSON 负载失败: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cleanURL, bytes.NewReader(rawJSON))
	if err != nil {
		return nil, provider, fmt.Errorf("构建 Webhook 请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("User-Agent", "Jumai/2.5 (Media Automation Webhook)")
	req.Header.Set("X-Jumai-Event", payload.EventType)
	req.Header.Set("X-Jumai-Frequency", string(payload.Frequency))
	return req, provider, nil
}

func inspectWebhookAppError(rawBody []byte) string {
	trimmed := bytes.TrimSpace(rawBody)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return ""
	}
	var obj map[string]any
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return ""
	}
	// DingTalk / Enterprise WeChat: {"errcode": 93000, "errmsg": "..."}
	if ec, ok := obj["errcode"].(float64); ok && int(ec) != 0 {
		msg, _ := obj["errmsg"].(string)
		if msg != "" {
			return fmt.Sprintf("错误码 %d: %s", int(ec), msg)
		}
		return fmt.Sprintf("错误码 %d", int(ec))
	}
	// Feishu / Bark: {"code": 19001, "msg": "..."} or {"code": 400, "message": "..."}
	if codeVal, ok := obj["code"].(float64); ok {
		codeInt := int(codeVal)
		if codeInt != 0 && codeInt != 200 {
			msg, _ := obj["msg"].(string)
			if msg == "" {
				msg, _ = obj["message"].(string)
			}
			if msg != "" {
				return fmt.Sprintf("状态码 %d: %s", codeInt, msg)
			}
			return fmt.Sprintf("状态码 %d", codeInt)
		}
	}
	// Telegram: {"ok": false, "description": "..."}
	if okFlag, exists := obj["ok"].(bool); exists && !okFlag {
		desc, _ := obj["description"].(string)
		if desc == "" {
			desc, _ = obj["error"].(string)
		}
		if desc != "" {
			return desc
		}
		return "远端接口返回 ok=false"
	}
	return ""
}

// DeliverWebhookLive sends a real HTTP POST payload to rawURL and verifies both HTTP status and platform response body.
func DeliverWebhookLive(ctx context.Context, rawURL string, payload WebhookEventPayload) model.WebhookTestOutcome {
	start := time.Now()
	req, provider, err := BuildWebhookHTTPRequest(ctx, rawURL, payload)
	if err != nil {
		return model.WebhookTestOutcome{
			Attempted: true,
			OK:        false,
			Provider:  provider,
			Detail:    trimValidationPrefix(err.Error()),
		}
	}

	client := newWebhookHTTPClient(8 * time.Second)
	resp, err := client.Do(req)
	ms := int(time.Since(start).Milliseconds())
	if ms < 1 {
		ms = 1
	}
	if err != nil {
		return model.WebhookTestOutcome{
			Attempted: true,
			OK:        false,
			Provider:  provider,
			LatencyMs: ms,
			Detail:    fmt.Sprintf("%s 推送连接失败 (%d ms): %v", provider, ms, err),
		}
	}
	defer func() { _ = resp.Body.Close() }()

	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := strings.TrimSpace(string(respBytes))
		if len(snippet) > 120 {
			snippet = snippet[:120] + "…"
		}
		if snippet != "" {
			return model.WebhookTestOutcome{
				Attempted:  true,
				OK:         false,
				Provider:   provider,
				StatusCode: resp.StatusCode,
				LatencyMs:  ms,
				Detail:     fmt.Sprintf("%s 返回 HTTP %d (%d ms): %s", provider, resp.StatusCode, ms, snippet),
			}
		}
		return model.WebhookTestOutcome{
			Attempted:  true,
			OK:         false,
			Provider:   provider,
			StatusCode: resp.StatusCode,
			LatencyMs:  ms,
			Detail:     fmt.Sprintf("%s 返回错误状态码 HTTP %d (%d ms)", provider, resp.StatusCode, ms),
		}
	}

	if appErr := inspectWebhookAppError(respBytes); appErr != "" {
		return model.WebhookTestOutcome{
			Attempted:  true,
			OK:         false,
			Provider:   provider,
			StatusCode: resp.StatusCode,
			LatencyMs:  ms,
			Detail:     fmt.Sprintf("%s 拒绝投递 (%d ms): %s", provider, ms, appErr),
		}
	}

	return model.WebhookTestOutcome{
		Attempted:  true,
		OK:         true,
		Provider:   provider,
		StatusCode: resp.StatusCode,
		LatencyMs:  ms,
		Detail:     fmt.Sprintf("%s 推送成功 (HTTP %d, %d ms)", provider, resp.StatusCode, ms),
	}
}

// LoadAccountTimezone resolves the user's configured IANA timezone with built-in fixed-offset fallbacks
// so minimal container images without system tzdata still evaluate 21:00 local schedules accurately.
func LoadAccountTimezone(tz string) *time.Location {
	clean := strings.TrimSpace(tz)
	if clean == "" {
		clean = "Asia/Shanghai"
	}
	if loc, err := time.LoadLocation(clean); err == nil && loc != nil {
		return loc
	}
	switch clean {
	case "Asia/Shanghai", "Asia/Hong_Kong", "Asia/Taipei", "Asia/Singapore":
		return time.FixedZone(clean, 8*3600)
	case "Asia/Tokyo", "Asia/Seoul":
		return time.FixedZone(clean, 9*3600)
	case "UTC", "Etc/UTC":
		return time.UTC
	default:
		return time.FixedZone("Asia/Shanghai", 8*3600)
	}
}

// WaitPendingWebhooks blocks until all asynchronous real-time webhook deliveries have completed.
func (s *Service) WaitPendingWebhooks() {
	s.webhookWG.Wait()
}

func (s *Service) dispatchRealtimeWebhookAsync(accountID, webhookURL string, payload WebhookEventPayload) {
	cleanURL := strings.TrimSpace(webhookURL)
	if cleanURL == "" {
		return
	}
	s.webhookWG.Add(1)
	go func() {
		defer s.webhookWG.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		outcome := DeliverWebhookLive(ctx, cleanURL, payload)
		cancel()

		nowLabel := FormatLocalTimestamp(time.Now())
		s.mu.Lock()
		changed := false
		for i := range s.state.Accounts {
			if s.state.Accounts[i].Profile.ID != accountID {
				continue
			}
			// Only update status if the account's WebhookURL was not changed to something else mid-flight
			if strings.TrimSpace(s.state.Accounts[i].Profile.Notifications.WebhookURL) != cleanURL {
				break
			}
			prefs := &s.state.Accounts[i].Profile.Notifications
			prefs.LastWebhookSentAt = nowLabel
			if outcome.OK {
				prefs.LastWebhookStatus = "ok"
			} else {
				prefs.LastWebhookStatus = "error"
			}
			prefs.LastWebhookDetail = outcome.Detail
			changed = true
			break
		}
		if changed {
			_ = s.persistLocked()
		}
		s.mu.Unlock()
	}()
}

func (s *Service) appendPendingDigestEventLocked(accIdx int, ev model.DigestBufferedEvent) {
	if accIdx < 0 || accIdx >= len(s.state.Accounts) {
		return
	}
	acc := &s.state.Accounts[accIdx]
	acc.PendingDigest = append(acc.PendingDigest, ev)
	if len(acc.PendingDigest) > maxPendingDigestEvents {
		acc.PendingDigest = acc.PendingDigest[len(acc.PendingDigest)-maxPendingDigestEvents:]
	}
	acc.Profile.Notifications.PendingDigestCount = len(acc.PendingDigest)
}

func categoryLabelCN(cat string) string {
	switch cat {
	case "grab":
		return "抓取"
	case "import":
		return "入库"
	case "upgrade":
		return "洗版"
	case "health":
		return "告警"
	default:
		return "系统"
	}
}

func (s *Service) buildAccountDigestPayloadLocked(
	acc model.UserAccount,
	freq model.DigestFrequency,
	now time.Time,
) (title string, message string, payload WebhookEventPayload) {
	loc := LoadAccountTimezone(acc.Profile.Timezone)
	localNow := now.In(loc)
	todayISO := localNow.Format("2006-01-02")
	weekEndISO := localNow.AddDate(0, 0, 7).Format("2006-01-02")

	var stats WebhookDigestStats
	stats.TotalSeries = len(s.state.Workspace.Series)

	type upcomingItem struct {
		airDate string
		label   string
	}
	upcomingList := make([]upcomingItem, 0, 8)

	for _, ser := range s.state.Workspace.Series {
		if ser.Monitored {
			stats.MonitoredSeries++
		}
		for _, sea := range ser.Seasons {
			for _, ep := range sea.Episodes {
				switch ep.Status {
				case model.EpisodeDownloaded:
					stats.DownloadedEpisodes++
				case model.EpisodeMissing:
					if ser.Monitored && ep.Monitored {
						stats.MissingEpisodes++
					}
				}
				if ser.Monitored && ep.Monitored && ep.AirDate >= todayISO && ep.AirDate <= weekEndISO && ep.Status != model.EpisodeDownloaded {
					stats.UpcomingWeekCount++
					upcomingList = append(upcomingList, upcomingItem{
						airDate: ep.AirDate,
						label:   fmt.Sprintf("%s《%s》%s", strings.TrimPrefix(ep.AirDate[5:], "0"), ser.Title, FormatEpisodeCode(ep.SeasonNumber, ep.EpisodeNumber)),
					})
				}
			}
		}
	}

	sort.Slice(upcomingList, func(i, j int) bool {
		if upcomingList[i].airDate == upcomingList[j].airDate {
			return upcomingList[i].label < upcomingList[j].label
		}
		return upcomingList[i].airDate < upcomingList[j].airDate
	})

	for _, ev := range acc.PendingDigest {
		switch ev.Category {
		case "grab":
			stats.GrabCount++
		case "import":
			stats.ImportCount++
		case "upgrade":
			stats.UpgradeCount++
		case "health":
			stats.HealthCount++
		}
	}

	var lines []string
	if freq == model.DigestWeekly {
		title = fmt.Sprintf("每周播出与入库周报 (%s)", todayISO)
		lines = append(lines, fmt.Sprintf("媒体库概览：监控中 %d/%d 部剧集 · 已入库 %d 集 · 待抓缺失 %d 集",
			stats.MonitoredSeries, stats.TotalSeries, stats.DownloadedEpisodes, stats.MissingEpisodes))
		if len(acc.PendingDigest) > 0 {
			lines = append(lines, fmt.Sprintf("本周自动化事件共 %d 条（抓取 %d · 入库 %d · 洗版 %d · 巡检 %d）：",
				len(acc.PendingDigest), stats.GrabCount, stats.ImportCount, stats.UpgradeCount, stats.HealthCount))
		} else {
			lines = append(lines, "本周暂无新增抓取或入库告警事件。")
		}
	} else {
		title = fmt.Sprintf("每日晚间自动化汇总 (%s)", todayISO)
		if len(acc.PendingDigest) > 0 {
			lines = append(lines, fmt.Sprintf("今日共汇总 %d 条自动化事件（抓取 %d · 入库 %d · 洗版 %d · 巡检 %d）：",
				len(acc.PendingDigest), stats.GrabCount, stats.ImportCount, stats.UpgradeCount, stats.HealthCount))
		} else {
			lines = append(lines, fmt.Sprintf("当前无待汇总的新增事件（监控中 %d 部剧集 · 已入库 %d 集 · 待抓缺失 %d 集）。",
				stats.MonitoredSeries, stats.DownloadedEpisodes, stats.MissingEpisodes))
		}
	}

	if len(acc.PendingDigest) > 0 {
		limit := 8
		startIdx := 0
		if len(acc.PendingDigest) > limit {
			startIdx = len(acc.PendingDigest) - limit
		}
		for _, ev := range acc.PendingDigest[startIdx:] {
			lines = append(lines, fmt.Sprintf("• [%s] %s — %s", categoryLabelCN(ev.Category), ev.Title, ev.Message))
		}
		if startIdx > 0 {
			lines = append(lines, fmt.Sprintf("…以及更早的 %d 条事件", startIdx))
		}
	}

	if freq == model.DigestWeekly || stats.UpcomingWeekCount > 0 {
		if len(upcomingList) > 0 {
			previewCount := len(upcomingList)
			if previewCount > 6 {
				previewCount = 6
			}
			labels := make([]string, 0, previewCount)
			for i := 0; i < previewCount; i++ {
				labels = append(labels, upcomingList[i].label)
			}
			suffix := ""
			if len(upcomingList) > previewCount {
				suffix = fmt.Sprintf(" 等 %d 集", len(upcomingList))
			}
			lines = append(lines, fmt.Sprintf("未来 7 天排期：%s%s", strings.Join(labels, "、"), suffix))
		} else if freq == model.DigestWeekly {
			lines = append(lines, "未来 7 天暂无已监控的待播分集。")
		}
	}

	message = strings.Join(lines, "\n")
	itemsCopy := append([]model.DigestBufferedEvent(nil), acc.PendingDigest...)
	statsCopy := stats
	payload = WebhookEventPayload{
		EventType: "digest",
		Frequency: freq,
		Title:     title,
		Message:   message,
		Timestamp: localNow.Format("2006-01-02 15:04"),
		SentAt:    localNow.Format(time.RFC3339),
		Items:     itemsCopy,
		Stats:     &statsCopy,
	}
	return title, message, payload
}

type pendingDigestDelivery struct {
	accountID     string
	isPrimary     bool
	windowID      string
	webhookURL    string
	bufferedCount int
	title         string
	message       string
	payload       WebhookEventPayload
}

func (s *Service) canRetryDigestAccount(accountID string, now time.Time) bool {
	s.digestRetryMu.Lock()
	defer s.digestRetryMu.Unlock()
	if s.digestRetryAfter == nil {
		return true
	}
	next, ok := s.digestRetryAfter[accountID]
	if !ok {
		return true
	}
	return !now.Before(next)
}

func (s *Service) markDigestRetryBackoff(accountID string, next time.Time) {
	s.digestRetryMu.Lock()
	defer s.digestRetryMu.Unlock()
	if s.digestRetryAfter == nil {
		s.digestRetryAfter = make(map[string]time.Time)
	}
	if next.IsZero() {
		delete(s.digestRetryAfter, accountID)
	} else {
		s.digestRetryAfter[accountID] = next
	}
}

// ProcessDueNotificationDigests evaluates all accounts configured with daily (21:00) or weekly (Sunday 21:00)
// digest schedules in their respective timezones and dispatches due summaries via Webhook and in-app notifications.
func (s *Service) ProcessDueNotificationDigests(now time.Time) (int, string) {
	return s.runDigestSweep(now, false)
}

// FlushAllConfiguredDigests immediately flushes pending daily/weekly digests across all accounts
// (invoked when manually running "task-notification-digest" from Settings).
func (s *Service) FlushAllConfiguredDigests(now time.Time) (int, string) {
	return s.runDigestSweep(now, true)
}

func (s *Service) runDigestSweep(now time.Time, forceAll bool) (int, string) {
	s.mu.Lock()
	jobs := make([]pendingDigestDelivery, 0, len(s.state.Accounts))
	quietWindowUpdated := false

	for i := range s.state.Accounts {
		acc := &s.state.Accounts[i]
		freq, err := NormalizeDigestFrequency(acc.Profile.Notifications.DigestFrequency)
		if err != nil || freq == model.DigestRealtime {
			if forceAll && len(acc.PendingDigest) > 0 {
				freq = model.DigestDaily
			} else {
				continue
			}
		}

		loc := LoadAccountTimezone(acc.Profile.Timezone)
		localNow := now.In(loc)
		var windowID string

		if !forceAll {
			switch freq {
			case model.DigestDaily:
				if localNow.Hour() < 21 {
					continue
				}
				windowID = "daily:" + localNow.Format("2006-01-02")
				if acc.LastDigestWindowID == windowID {
					continue
				}
				if len(acc.PendingDigest) == 0 {
					acc.LastDigestWindowID = windowID
					quietWindowUpdated = true
					continue
				}
			case model.DigestWeekly:
				if localNow.Weekday() != time.Sunday || localNow.Hour() < 21 {
					continue
				}
				isoYear, isoWeek := localNow.ISOWeek()
				windowID = fmt.Sprintf("weekly:%04d-W%02d", isoYear, isoWeek)
				if acc.LastDigestWindowID == windowID {
					continue
				}
				if len(acc.PendingDigest) == 0 && len(s.state.Workspace.Series) == 0 && strings.TrimSpace(acc.Profile.Notifications.WebhookURL) == "" {
					acc.LastDigestWindowID = windowID
					quietWindowUpdated = true
					continue
				}
			}
			if !s.canRetryDigestAccount(acc.Profile.ID, now) {
				continue
			}
		} else {
			if freq == model.DigestDaily && len(acc.PendingDigest) == 0 && strings.TrimSpace(acc.Profile.Notifications.WebhookURL) == "" {
				continue
			}
		}

		title, msg, payload := s.buildAccountDigestPayloadLocked(*acc, freq, now)
		jobs = append(jobs, pendingDigestDelivery{
			accountID:     acc.Profile.ID,
			isPrimary:     i == 0,
			windowID:      windowID,
			webhookURL:    strings.TrimSpace(acc.Profile.Notifications.WebhookURL),
			bufferedCount: len(acc.PendingDigest),
			title:         title,
			message:       msg,
			payload:       payload,
		})
	}

	if quietWindowUpdated && len(jobs) == 0 {
		_ = s.persistLocked()
	}
	s.mu.Unlock()

	if len(jobs) == 0 {
		return 0, "当前无待投递的汇总通知队列"
	}

	type jobOutcome struct {
		job     pendingDigestDelivery
		webhook model.WebhookTestOutcome
	}
	outcomes := make([]jobOutcome, len(jobs))
	for idx, job := range jobs {
		var wh model.WebhookTestOutcome
		if job.webhookURL != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			wh = DeliverWebhookLive(ctx, job.webhookURL, job.payload)
			cancel()
		}
		outcomes[idx] = jobOutcome{job: job, webhook: wh}
	}

	nowLabel := FormatLocalTimestamp(now)
	s.mu.Lock()
	flushed := 0
	totalEvents := 0
	webhookSuccess := 0
	webhookFailed := 0
	var lastFailureDetail string

	for _, res := range outcomes {
		for i := range s.state.Accounts {
			acc := &s.state.Accounts[i]
			if acc.Profile.ID != res.job.accountID {
				continue
			}
			prefs := &acc.Profile.Notifications
			if res.webhook.Attempted {
				prefs.LastWebhookSentAt = nowLabel
				prefs.LastWebhookDetail = res.webhook.Detail
				if res.webhook.OK {
					prefs.LastWebhookStatus = "ok"
					webhookSuccess++
				} else {
					prefs.LastWebhookStatus = "error"
					webhookFailed++
					lastFailureDetail = res.webhook.Detail
					s.markDigestRetryBackoff(acc.Profile.ID, now.Add(digestRetryBackoff))
					// Keep PendingDigest intact when external Webhook fails so buffered events are not lost
					break
				}
			}

			s.markDigestRetryBackoff(acc.Profile.ID, time.Time{})
			flushed++
			totalEvents += res.job.bufferedCount
			if res.job.bufferedCount > 0 && len(acc.PendingDigest) >= res.job.bufferedCount {
				acc.PendingDigest = acc.PendingDigest[res.job.bufferedCount:]
			} else {
				acc.PendingDigest = nil
			}
			prefs.PendingDigestCount = len(acc.PendingDigest)
			prefs.LastDigestSentAt = nowLabel
			if res.job.windowID != "" {
				acc.LastDigestWindowID = res.job.windowID
			}

			if res.job.isPrimary {
				ntf := model.NotificationItem{
					ID:        security.GenerateID("ntf"),
					Category:  "system",
					Title:     res.job.title,
					Message:   res.job.message,
					Timestamp: res.job.payload.Timestamp,
					Read:      false,
				}
				s.state.Workspace.Notifications = append([]model.NotificationItem{ntf}, s.state.Workspace.Notifications...)
				if len(s.state.Workspace.Notifications) > 50 {
					s.state.Workspace.Notifications = s.state.Workspace.Notifications[:50]
				}
			}
			break
		}
	}

	summaryParts := make([]string, 0, 3)
	if flushed > 0 {
		summaryParts = append(summaryParts, fmt.Sprintf("已汇总投递 %d 个账号（合并 %d 条事件）", flushed, totalEvents))
	}
	if webhookSuccess > 0 {
		summaryParts = append(summaryParts, fmt.Sprintf("Webhook 成功 %d 次", webhookSuccess))
	}
	if webhookFailed > 0 {
		summaryParts = append(summaryParts, fmt.Sprintf("Webhook 失败 %d 次（已保留待发队列：%s）", webhookFailed, lastFailureDetail))
	}
	summary := strings.Join(summaryParts, "，")
	if summary == "" {
		summary = "当前无待投递的汇总通知队列"
	}

	if !forceAll && (flushed > 0 || webhookFailed > 0) {
		for i := range s.state.Workspace.ScheduledTasks {
			if s.state.Workspace.ScheduledTasks[i].ID == "task-notification-digest" {
				s.state.Workspace.ScheduledTasks[i].LastRunAt = nowLabel
				s.state.Workspace.ScheduledTasks[i].LastResult = summary
				break
			}
		}
	}

	_ = s.persistLocked()
	s.mu.Unlock()

	if flushed > 0 || webhookFailed > 0 {
		s.broadcastState("workspace_updated", map[string]any{"digestFlushed": flushed})
	}
	return flushed, summary
}

// FlushAccountDigestNow compiles and sends the current user's digest summary immediately on demand.
func (s *Service) FlushAccountDigestNow(userID, tokenHash string, now time.Time) (model.DigestFlushOutcome, model.UserProfile, error) {
	s.mu.RLock()
	accIdx := -1
	for i, acc := range s.state.Accounts {
		if acc.Profile.ID == userID {
			accIdx = i
			break
		}
	}
	if accIdx == -1 {
		s.mu.RUnlock()
		return model.DigestFlushOutcome{}, model.UserProfile{}, ErrNotFound
	}
	accCopy := s.state.Accounts[accIdx]
	isPrimary := accIdx == 0
	freq, _ := NormalizeDigestFrequency(accCopy.Profile.Notifications.DigestFrequency)
	effectiveFreq := freq
	if effectiveFreq == model.DigestRealtime {
		effectiveFreq = model.DigestDaily
	}
	title, message, payload := s.buildAccountDigestPayloadLocked(accCopy, effectiveFreq, now)
	webhookURL := strings.TrimSpace(accCopy.Profile.Notifications.WebhookURL)
	bufferedCount := len(accCopy.PendingDigest)
	s.mu.RUnlock()

	var whOutcome model.WebhookTestOutcome
	if webhookURL != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		whOutcome = DeliverWebhookLive(ctx, webhookURL, payload)
		cancel()
	}

	nowLabel := FormatLocalTimestamp(now)
	s.mu.Lock()
	targetIdx := -1
	for i := range s.state.Accounts {
		if s.state.Accounts[i].Profile.ID == userID {
			targetIdx = i
			break
		}
	}
	if targetIdx == -1 {
		s.mu.Unlock()
		return model.DigestFlushOutcome{}, model.UserProfile{}, ErrNotFound
	}

	acc := &s.state.Accounts[targetIdx]
	prefs := &acc.Profile.Notifications
	flushedAccounts := 0

	if whOutcome.Attempted {
		prefs.LastWebhookSentAt = nowLabel
		prefs.LastWebhookDetail = whOutcome.Detail
		if whOutcome.OK {
			prefs.LastWebhookStatus = "ok"
		} else {
			prefs.LastWebhookStatus = "error"
		}
	}

	if !whOutcome.Attempted || whOutcome.OK {
		flushedAccounts = 1
		s.markDigestRetryBackoff(acc.Profile.ID, time.Time{})
		if bufferedCount > 0 && len(acc.PendingDigest) >= bufferedCount {
			acc.PendingDigest = acc.PendingDigest[bufferedCount:]
		} else {
			acc.PendingDigest = nil
		}
		prefs.PendingDigestCount = len(acc.PendingDigest)
		prefs.LastDigestSentAt = nowLabel

		if isPrimary {
			ntf := model.NotificationItem{
				ID:        security.GenerateID("ntf"),
				Category:  "system",
				Title:     title,
				Message:   message,
				Timestamp: payload.Timestamp,
				Read:      false,
			}
			s.state.Workspace.Notifications = append([]model.NotificationItem{ntf}, s.state.Workspace.Notifications...)
			if len(s.state.Workspace.Notifications) > 50 {
				s.state.Workspace.Notifications = s.state.Workspace.Notifications[:50]
			}
		}
	}

	_ = s.persistLocked()
	updatedUser := sanitizeUserForSession(*acc, tokenHash)
	s.mu.Unlock()

	if flushedAccounts > 0 {
		s.broadcastState("workspace_updated", map[string]any{"digestFlushed": flushedAccounts})
	}

	return model.DigestFlushOutcome{
		FlushedAccounts:     flushedAccounts,
		BufferedEventsCount: bufferedCount,
		Frequency:           effectiveFreq,
		SummaryTitle:        title,
		SummaryMessage:      message,
		Webhook:             whOutcome,
	}, updatedUser, nil
}

// TestUserWebhook validates and executes a real live HTTP push against overrideURL (or the user's saved WebhookURL).
func (s *Service) TestUserWebhook(userID, tokenHash, overrideURL string) (model.WebhookTestOutcome, *model.UserProfile, error) {
	s.mu.RLock()
	accIdx := -1
	for i, acc := range s.state.Accounts {
		if acc.Profile.ID == userID {
			accIdx = i
			break
		}
	}
	if accIdx == -1 {
		s.mu.RUnlock()
		return model.WebhookTestOutcome{}, nil, ErrNotFound
	}
	savedURL := strings.TrimSpace(s.state.Accounts[accIdx].Profile.Notifications.WebhookURL)
	freq, _ := NormalizeDigestFrequency(s.state.Accounts[accIdx].Profile.Notifications.DigestFrequency)
	displayName := s.state.Accounts[accIdx].Profile.DisplayName
	tz := s.state.Accounts[accIdx].Profile.Timezone
	s.mu.RUnlock()

	targetURL := strings.TrimSpace(overrideURL)
	if targetURL == "" {
		targetURL = savedURL
	}
	if targetURL == "" {
		return model.WebhookTestOutcome{}, nil, fmt.Errorf("%w: 请先填写外部 Webhook 回调地址 (http:// 或 https://)", ErrValidation)
	}
	validURL, err := ValidateWebhookURL(targetURL)
	if err != nil {
		return model.WebhookTestOutcome{}, nil, err
	}

	now := time.Now().In(LoadAccountTimezone(tz))
	payload := WebhookEventPayload{
		EventType: "test",
		Frequency: freq,
		Title:     "剧脉 Webhook 连通性测试成功",
		Message:   fmt.Sprintf("账号「%s」配置的外部 Webhook 回调通道已真实连通（当前汇总策略：%s）。", displayName, freq),
		Timestamp: now.Format("2006-01-02 15:04"),
		SentAt:    now.Format(time.RFC3339),
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	outcome := DeliverWebhookLive(ctx, validURL, payload)
	cancel()

	var userPtr *model.UserProfile
	s.mu.Lock()
	for i := range s.state.Accounts {
		if s.state.Accounts[i].Profile.ID != userID {
			continue
		}
		if savedURL != "" && savedURL == validURL {
			prefs := &s.state.Accounts[i].Profile.Notifications
			prefs.LastWebhookSentAt = FormatLocalTimestamp(time.Now())
			if outcome.OK {
				prefs.LastWebhookStatus = "ok"
			} else {
				prefs.LastWebhookStatus = "error"
			}
			prefs.LastWebhookDetail = outcome.Detail
			_ = s.persistLocked()
		}
		u := sanitizeUserForSession(s.state.Accounts[i], tokenHash)
		userPtr = &u
		break
	}
	s.mu.Unlock()

	return outcome, userPtr, nil
}
