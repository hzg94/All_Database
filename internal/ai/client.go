package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"jumai/internal/indexer"
	"jumai/internal/model"
	"jumai/internal/netutil"
)

var (
	ErrAIConfigInvalid = errors.New("AI 服务配置不完整")
	thinkBlockRegex    = regexp.MustCompile(`(?s)<think>.*?</think>`)
)

// FilePromptItem describes one local media file passed to the AI classifier.
type FilePromptItem struct {
	Index    int     `json:"idx"`
	RelPath  string  `json:"relPath"`
	FileName string  `json:"fileName"`
	SizeGB   float64 `json:"sizeGB"`
	NfoHint  string  `json:"nfoHint,omitempty"`
}

// ExistingSeriesHint gives the AI context about titles already tracked in the user's library.
type ExistingSeriesHint struct {
	Title         string `json:"title"`
	OriginalTitle string `json:"originalTitle,omitempty"`
	Year          int    `json:"year,omitempty"`
	MediaType     string `json:"mediaType,omitempty"`
}

// IdentifiedFile is one normalized AI classification result mapped back to FilePromptItem.Index.
type IdentifiedFile struct {
	Index         int               `json:"idx"`
	Ignore        bool              `json:"ignore"`
	MediaType     string            `json:"mediaType"`  // "tv" | "movie" | "manga"
	SeriesType    model.SeriesType  `json:"seriesType"` // "standard" | "anime" | "daily" | "manga"
	Title         string            `json:"title"`
	OriginalTitle string            `json:"originalTitle"`
	SearchQuery   string            `json:"searchQuery"`
	Year          int               `json:"year"`
	SeasonNumber  int               `json:"seasonNumber"`
	EpisodeNumber int               `json:"episodeNumber"`
	EpisodeTitle  string            `json:"episodeTitle,omitempty"`
	Quality       model.QualityTier `json:"quality,omitempty"`
	ReleaseGroup  string            `json:"releaseGroup,omitempty"`
	Confidence    string            `json:"confidence"` // "high" | "medium" | "low"
	Reason        string            `json:"reason,omitempty"`
}

// Client calls OpenAI-compatible, Anthropic, or Google Gemini endpoints.
type Client struct{}

func NewClient() *Client {
	return &Client{}
}

var (
	customTransportMu sync.RWMutex
	customTransport   http.RoundTripper
)

// SetCustomTransport overrides the underlying HTTP RoundTripper (used for offline unit & integration tests).
func SetCustomTransport(rt http.RoundTripper) {
	customTransportMu.Lock()
	customTransport = rt
	customTransportMu.Unlock()
}

func buildHTTPClient(cfg model.AIConfig, timeout time.Duration) *http.Client {
	if timeout <= 0 {
		if cfg.TimeoutSeconds > 0 {
			timeout = time.Duration(cfg.TimeoutSeconds) * time.Second
		} else {
			timeout = 60 * time.Second
		}
	}

	customTransportMu.RLock()
	rt := customTransport
	customTransportMu.RUnlock()

	return netutil.BuildProxyHTTPClient(netutil.ProxyClientOptions{
		Timeout:         timeout,
		ProxyURL:        cfg.HttpProxy,
		CustomTransport: rt,
	})
}

func isLocalOrPrivateHost(rawURL string) bool {
	return netutil.IsLocalOrPrivateHost(rawURL)
}

// ValidateConfig verifies that the AI configuration has valid endpoint and model settings.
func ValidateConfig(cfg model.AIConfig, requireEnabled bool) error {
	if requireEnabled && !cfg.Enabled {
		return fmt.Errorf("%w: AI 智能识别尚未启用，请在「系统设置 → AI 智能扫描」中启用并保存配置", ErrAIConfigInvalid)
	}
	base := strings.TrimSpace(cfg.BaseURL)
	if base == "" {
		return fmt.Errorf("%w: 请填写 AI API 服务地址 (Base URL)", ErrAIConfigInvalid)
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%w: AI API 服务地址格式无效，需以 http:// 或 https:// 开头", ErrAIConfigInvalid)
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return fmt.Errorf("%w: 请填写 AI 模型名称 (Model)", ErrAIConfigInvalid)
	}
	if strings.TrimSpace(cfg.APIKey) == "" {
		if cfg.Provider == model.AIProviderAnthropic || cfg.Provider == model.AIProviderGemini || !isLocalOrPrivateHost(base) {
			return fmt.Errorf("%w: 请填写 AI API Key（本地模型如 Ollama 可填写任意占位符或使用内网地址）", ErrAIConfigInvalid)
		}
	}
	return nil
}

func resolveOpenAIEndpoint(baseURL string) string {
	clean := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.HasSuffix(strings.ToLower(clean), "/chat/completions") {
		return clean
	}
	u, err := url.Parse(clean)
	if err == nil && (u.Path == "" || u.Path == "/") {
		return clean + "/v1/chat/completions"
	}
	return clean + "/chat/completions"
}

func resolveAnthropicEndpoint(baseURL string) string {
	clean := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	lower := strings.ToLower(clean)
	if strings.HasSuffix(lower, "/messages") {
		return clean
	}
	u, err := url.Parse(clean)
	if err == nil && (u.Path == "" || u.Path == "/") {
		return clean + "/v1/messages"
	}
	return clean + "/messages"
}

func resolveGeminiEndpoint(baseURL, modelName string) string {
	clean := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.Contains(strings.ToLower(clean), ":generatecontent") {
		return clean
	}
	m := strings.TrimPrefix(strings.TrimSpace(modelName), "models/")
	return fmt.Sprintf("%s/models/%s:generateContent", clean, url.PathEscape(m))
}

func (c *Client) invokeChat(ctx context.Context, cfg model.AIConfig, systemPrompt, userPrompt string, maxTokens int) (string, error) {
	if err := ValidateConfig(cfg, false); err != nil {
		return "", err
	}
	if maxTokens <= 0 {
		maxTokens = 4096
	}

	client := buildHTTPClient(cfg, 0)
	provider := cfg.Provider
	if provider == "" {
		provider = model.AIProviderOpenAI
	}

	switch provider {
	case model.AIProviderAnthropic:
		payload := map[string]any{
			"model":       strings.TrimSpace(cfg.Model),
			"max_tokens":  maxTokens,
			"temperature": 0.1,
			"system":      systemPrompt,
			"messages": []map[string]string{
				{"role": "user", "content": userPrompt},
			},
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return "", err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, resolveAnthropicEndpoint(cfg.BaseURL), bytes.NewReader(raw))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("anthropic-version", "2023-06-01")
		if strings.TrimSpace(cfg.APIKey) != "" {
			req.Header.Set("x-api-key", strings.TrimSpace(cfg.APIKey))
		}
		return doLLMRequest(client, req, func(body []byte) (string, error) {
			var resp struct {
				Content []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
				Error *struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.Unmarshal(body, &resp); err != nil {
				return "", fmt.Errorf("解析 Anthropic 响应失败: %w", err)
			}
			if resp.Error != nil && resp.Error.Message != "" {
				return "", errors.New(resp.Error.Message)
			}
			var parts []string
			for _, p := range resp.Content {
				if strings.TrimSpace(p.Text) != "" {
					parts = append(parts, p.Text)
				}
			}
			if len(parts) == 0 {
				return "", errors.New("Anthropic 返回内容为空")
			}
			return strings.Join(parts, "\n"), nil
		})

	case model.AIProviderGemini:
		payload := map[string]any{
			"systemInstruction": map[string]any{
				"parts": []map[string]string{{"text": systemPrompt}},
			},
			"contents": []map[string]any{
				{
					"role":  "user",
					"parts": []map[string]string{{"text": userPrompt}},
				},
			},
			"generationConfig": map[string]any{
				"temperature":      0.1,
				"maxOutputTokens":  maxTokens,
				"responseMimeType": "application/json",
			},
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return "", err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, resolveGeminiEndpoint(cfg.BaseURL, cfg.Model), bytes.NewReader(raw))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/json")
		if strings.TrimSpace(cfg.APIKey) != "" {
			req.Header.Set("x-goog-api-key", strings.TrimSpace(cfg.APIKey))
		}
		return doLLMRequest(client, req, func(body []byte) (string, error) {
			var resp struct {
				Candidates []struct {
					Content struct {
						Parts []struct {
							Text string `json:"text"`
						} `json:"parts"`
					} `json:"content"`
				} `json:"candidates"`
				Error *struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.Unmarshal(body, &resp); err != nil {
				return "", fmt.Errorf("解析 Gemini 响应失败: %w", err)
			}
			if resp.Error != nil && resp.Error.Message != "" {
				return "", errors.New(resp.Error.Message)
			}
			if len(resp.Candidates) == 0 || len(resp.Candidates[0].Content.Parts) == 0 {
				return "", errors.New("Gemini 返回内容为空")
			}
			var parts []string
			for _, p := range resp.Candidates[0].Content.Parts {
				if strings.TrimSpace(p.Text) != "" {
					parts = append(parts, p.Text)
				}
			}
			return strings.Join(parts, "\n"), nil
		})

	default:
		payload := map[string]any{
			"model":       strings.TrimSpace(cfg.Model),
			"temperature": 0.1,
			"max_tokens":  maxTokens,
			"messages": []map[string]string{
				{"role": "system", "content": systemPrompt},
				{"role": "user", "content": userPrompt},
			},
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return "", err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, resolveOpenAIEndpoint(cfg.BaseURL), bytes.NewReader(raw))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/json")
		if strings.TrimSpace(cfg.APIKey) != "" {
			req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.APIKey))
		}
		return doLLMRequest(client, req, func(body []byte) (string, error) {
			var resp struct {
				Choices []struct {
					Message struct {
						Content string `json:"content"`
					} `json:"message"`
					Text string `json:"text"`
				} `json:"choices"`
				Error *struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.Unmarshal(body, &resp); err != nil {
				return "", fmt.Errorf("解析 AI 响应 JSON 失败: %w", err)
			}
			if resp.Error != nil && resp.Error.Message != "" {
				return "", errors.New(resp.Error.Message)
			}
			if len(resp.Choices) == 0 {
				return "", errors.New("AI 模型未返回任何 choices 内容")
			}
			content := strings.TrimSpace(resp.Choices[0].Message.Content)
			if content == "" {
				content = strings.TrimSpace(resp.Choices[0].Text)
			}
			if content == "" {
				return "", errors.New("AI 模型返回消息内容为空")
			}
			return content, nil
		})
	}
}

func doLLMRequest(client *http.Client, req *http.Request, parseFn func([]byte) (string, error)) (string, error) {
	req.Header.Set("User-Agent", "Jumai/2.5 (AI Media Scanner)")
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("请求 AI 服务失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", fmt.Errorf("读取 AI 服务响应失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var errWrap struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
			Message string `json:"message"`
		}
		if json.Unmarshal(body, &errWrap) == nil {
			if errWrap.Error.Message != "" {
				return "", fmt.Errorf("AI 接口错误 (HTTP %d): %s", resp.StatusCode, errWrap.Error.Message)
			}
			if errWrap.Message != "" {
				return "", fmt.Errorf("AI 接口错误 (HTTP %d): %s", resp.StatusCode, errWrap.Message)
			}
		}
		snippet := strings.TrimSpace(string(body))
		if len(snippet) > 220 {
			snippet = snippet[:220] + "..."
		}
		return "", fmt.Errorf("AI 接口返回异常状态 HTTP %d: %s", resp.StatusCode, snippet)
	}
	return parseFn(body)
}

// TestConnection performs a real minimal LLM API call to verify endpoint, API key, and model readiness.
func (c *Client) TestConnection(ctx context.Context, cfg model.AIConfig) (bool, int, string) {
	if err := ValidateConfig(cfg, false); err != nil {
		return false, 0, err.Error()
	}
	tCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	start := time.Now()
	reply, err := c.invokeChat(
		tCtx,
		cfg,
		"You are a connectivity probe. Reply ONLY with JSON {\"ok\":true}.",
		"ping",
		64,
	)
	ms := int(time.Since(start).Milliseconds())
	if ms < 1 {
		ms = 1
	}
	if err != nil {
		return false, ms, err.Error()
	}
	preview := strings.TrimSpace(strings.ReplaceAll(reply, "\n", " "))
	if len(preview) > 80 {
		preview = preview[:80] + "..."
	}
	return true, ms, fmt.Sprintf("AI 模型 [%s] 连通正常，返回响应：%s", cfg.Model, preview)
}

const mediaIdentifySystemPrompt = `你是一个专业的影视与漫画媒体库识别与归档助手（支持电影、电视剧、纪录片、综艺、日本动画番剧与漫画/轻小说电子书）。
你的任务是根据扫描到的本地媒体文件（视频及 .cbz/.cbr/.cb7/.cbt/.pdf/.epub/.mobi/.azw3 漫画文件）相对路径、文件名、文件大小及可选 NFO / ComicInfo.xml 线索，精确识别每条文件对应的作品与季/卷、集/话信息。

严格输出 JSON 对象，格式如下（不要输出任何 Markdown 解释文字）：
{
  "items": [
    {
      "idx": 0,
      "ignore": false,
      "mediaType": "tv",
      "seriesType": "standard",
      "title": "简体中文标准译名",
      "originalTitle": "原名/英文名/日文原名",
      "searchQuery": "用于检索 TMDB/豆瓣/Bangumi/AniList/MangaDex 的纯净作品名（不含季号/卷号/年份/分辨率/字幕组）",
      "year": 2024,
      "seasonNumber": 1,
      "episodeNumber": 1,
      "episodeTitle": "",
      "quality": "WEBDL-1080p",
      "releaseGroup": "",
      "confidence": "high",
      "reason": "简短中文识别依据"
    }
  ]
}

规则说明：
1. mediaType 只能是 "tv"（剧集/番剧/纪录片分集/综艺）、"movie"（独立电影/剧场版）或 "manga"（漫画/绘本/单行本，如 .cbz/.cbr/.cb7/.cbt/.pdf/.epub/.mobi/.azw3）。
2. seriesType 只能是 "standard"（常规剧集/电影）、"anime"（动画/番剧）、"daily"（日播/日期编号节目）或 "manga"（漫画，mediaType="manga" 时固定用 "manga"）。
3. 如果是电影（mediaType = "movie"），seasonNumber 固定为 1，episodeNumber 固定为 1。
4. 如果是漫画（mediaType = "manga"），seasonNumber 表示卷号（Vol，无卷号默认为 1），episodeNumber 表示话号/章号（Ch，仅有卷号时填卷号或 1）。
5. 如果是剧集或动画，准确提取 seasonNumber（特典/OVA/SP 为 0，其余通常从 1 开始）和 episodeNumber；注意区分 1080p/720p/2160p/x264/x265/年份与集号！
6. 若文件路径看起来是片花、预告片、Sample、Trailer、NCOP、NCED、Menu、花絮 Extras，设置 "ignore": true。
7. 若提供了已有库内作品列表，且文件明显属于其中某部作品（含中英文或别名对应），请优先沿用库内作品的 title 和 originalTitle 以便自动合并。
8. quality 若能识别，请仅使用以下枚举之一：SDTV, WEBDL-720p, Bluray-720p, WEBDL-1080p, Bluray-1080p, WEBDL-2160p, Remux-2160p；不确定或为漫画可留空字符串。
9. confidence 只能是 "high"、"medium" 或 "low"。
10. 必须为输入中的每一个 idx 返回对应记录。`

// IdentifySingleMediaFile classifies a single local media file via the configured AI provider for real-time one-by-one scanning.
func (c *Client) IdentifySingleMediaFile(
	ctx context.Context,
	cfg model.AIConfig,
	file FilePromptItem,
	existingHints []ExistingSeriesHint,
) (IdentifiedFile, error) {
	if err := ValidateConfig(cfg, true); err != nil {
		return IdentifiedFile{}, err
	}
	if len(existingHints) > 80 {
		existingHints = existingHints[:80]
	}

	reqBody := map[string]any{
		"files": []FilePromptItem{file},
	}
	if len(existingHints) > 0 {
		reqBody["existingLibrarySeries"] = existingHints
	}
	payloadBytes, err := json.Marshal(reqBody)
	if err != nil {
		return IdentifiedFile{}, err
	}
	userPrompt := "请识别以下单个本地路径扫描到的影视文件，并返回完整 JSON（确保 items 中包含该文件记录）：\n" + string(payloadBytes)

	rawReply, err := c.invokeChat(ctx, cfg, mediaIdentifySystemPrompt, userPrompt, 1024)
	if err != nil {
		return IdentifiedFile{}, err
	}

	parsedList, parseErr := parseIdentifiedJSON(rawReply)
	if parseErr != nil {
		return IdentifiedFile{}, parseErr
	}
	if len(parsedList) == 0 {
		return IdentifiedFile{}, errors.New("AI 未返回该文件的识别记录")
	}

	chosen := parsedList[0]
	for _, item := range parsedList {
		if item.Index == file.Index {
			chosen = item
			break
		}
	}
	chosen.Index = file.Index
	return normalizeIdentifiedItem(chosen, file), nil
}

// IdentifyMediaFiles sends local media file metadata in batches (or 1-by-1 when BatchSize <= 1) to the configured AI provider.
func (c *Client) IdentifyMediaFiles(
	ctx context.Context,
	cfg model.AIConfig,
	files []FilePromptItem,
	existingHints []ExistingSeriesHint,
) (map[int]IdentifiedFile, []string, error) {
	if err := ValidateConfig(cfg, true); err != nil {
		return nil, nil, err
	}
	if len(files) == 0 {
		return map[int]IdentifiedFile{}, nil, nil
	}

	batchSize := cfg.BatchSize
	if batchSize <= 0 {
		batchSize = 1
	}

	if len(existingHints) > 80 {
		existingHints = existingHints[:80]
	}

	results := make(map[int]IdentifiedFile, len(files))
	var warnings []string
	var lastErr error
	successBatches := 0

	for start := 0; start < len(files); start += batchSize {
		end := start + batchSize
		if end > len(files) {
			end = len(files)
		}
		chunk := files[start:end]

		if len(chunk) == 1 {
			singleRes, err := c.IdentifySingleMediaFile(ctx, cfg, chunk[0], existingHints)
			if err != nil {
				lastErr = err
				warnings = append(warnings, fmt.Sprintf("第 %d 个文件 (%s) AI 识别失败: %v", start+1, chunk[0].RelPath, err))
				continue
			}
			successBatches++
			results[chunk[0].Index] = singleRes
			continue
		}

		reqBody := map[string]any{
			"files": chunk,
		}
		if len(existingHints) > 0 {
			reqBody["existingLibrarySeries"] = existingHints
		}
		payloadBytes, err := json.Marshal(reqBody)
		if err != nil {
			return nil, warnings, err
		}
		userPrompt := "请识别以下本地路径扫描到的影视文件，并返回完整 JSON（确保每个 idx 都有对应项）：\n" + string(payloadBytes)

		rawReply, err := c.invokeChat(ctx, cfg, mediaIdentifySystemPrompt, userPrompt, 4096)
		if err != nil {
			lastErr = err
			warnings = append(warnings, fmt.Sprintf("第 %d–%d 个文件批次 AI 识别失败: %v", start+1, end, err))
			continue
		}

		parsedList, parseErr := parseIdentifiedJSON(rawReply)
		if parseErr != nil {
			lastErr = parseErr
			warnings = append(warnings, fmt.Sprintf("第 %d–%d 个文件批次 AI 返回解析失败: %v", start+1, end, parseErr))
			continue
		}

		successBatches++
		byIdx := make(map[int]FilePromptItem, len(chunk))
		for _, item := range chunk {
			byIdx[item.Index] = item
		}
		for _, rawItem := range parsedList {
			srcFile, ok := byIdx[rawItem.Index]
			if !ok {
				continue
			}
			results[rawItem.Index] = normalizeIdentifiedItem(rawItem, srcFile)
		}
	}

	if successBatches == 0 && lastErr != nil {
		return nil, warnings, lastErr
	}
	return results, warnings, nil
}

func extractJSONPayload(raw string) string {
	clean := thinkBlockRegex.ReplaceAllString(raw, "")
	clean = strings.TrimSpace(clean)

	// Strip markdown ```json ... ``` fences if present
	if strings.HasPrefix(clean, "```") {
		if firstNL := strings.IndexByte(clean, '\n'); firstNL != -1 {
			clean = clean[firstNL+1:]
		}
		if lastFence := strings.LastIndex(clean, "```"); lastFence != -1 {
			clean = clean[:lastFence]
		}
		clean = strings.TrimSpace(clean)
	}

	objStart := strings.IndexByte(clean, '{')
	arrStart := strings.IndexByte(clean, '[')
	if objStart != -1 && (arrStart == -1 || objStart < arrStart) {
		if objEnd := strings.LastIndexByte(clean, '}'); objEnd > objStart {
			return clean[objStart : objEnd+1]
		}
	}
	if arrStart != -1 {
		if arrEnd := strings.LastIndexByte(clean, ']'); arrEnd > arrStart {
			return clean[arrStart : arrEnd+1]
		}
	}
	return clean
}

func parseIdentifiedJSON(raw string) ([]IdentifiedFile, error) {
	jsonText := extractJSONPayload(raw)
	if jsonText == "" {
		return nil, errors.New("AI 响应为空")
	}

	if strings.HasPrefix(jsonText, "[") {
		var list []IdentifiedFile
		if err := json.Unmarshal([]byte(jsonText), &list); err != nil {
			return nil, err
		}
		return list, nil
	}

	var wrapped struct {
		Items   []IdentifiedFile `json:"items"`
		Results []IdentifiedFile `json:"results"`
		Files   []IdentifiedFile `json:"files"`
	}
	if err := json.Unmarshal([]byte(jsonText), &wrapped); err != nil {
		return nil, err
	}
	if len(wrapped.Items) > 0 {
		return wrapped.Items, nil
	}
	if len(wrapped.Results) > 0 {
		return wrapped.Results, nil
	}
	if len(wrapped.Files) > 0 {
		return wrapped.Files, nil
	}

	// Fallback: handle direct single JSON object (e.g. {"idx":0,"title":"...","ignore":false})
	var single struct {
		IdentifiedFile
		HasTitle  *string `json:"title"`
		HasIgnore *bool   `json:"ignore"`
	}
	if err := json.Unmarshal([]byte(jsonText), &single); err == nil && (single.HasTitle != nil || single.HasIgnore != nil) {
		return []IdentifiedFile{single.IdentifiedFile}, nil
	}
	return []IdentifiedFile{}, nil
}

func normalizeIdentifiedItem(item IdentifiedFile, src FilePromptItem) IdentifiedFile {
	item.Title = strings.TrimSpace(item.Title)
	item.OriginalTitle = strings.TrimSpace(item.OriginalTitle)
	item.SearchQuery = strings.TrimSpace(item.SearchQuery)
	item.EpisodeTitle = strings.TrimSpace(item.EpisodeTitle)
	item.ReleaseGroup = strings.TrimSpace(item.ReleaseGroup)
	item.Reason = strings.TrimSpace(item.Reason)

	rawMT := strings.ToLower(strings.TrimSpace(item.MediaType))
	rawST := model.SeriesType(strings.ToLower(strings.TrimSpace(string(item.SeriesType))))
	switch {
	case rawMT == "movie":
		item.MediaType = "movie"
		item.SeasonNumber = 1
		item.EpisodeNumber = 1
	case rawMT == "manga" || rawMT == "comic" || rawMT == "comics" || rawST == model.SeriesManga:
		item.MediaType = "manga"
		if item.SeasonNumber <= 0 {
			item.SeasonNumber = 1
		}
		if item.EpisodeNumber <= 0 && !item.Ignore {
			item.EpisodeNumber = 1
		}
	default:
		item.MediaType = "tv"
		if item.SeasonNumber < 0 {
			item.SeasonNumber = 1
		}
		if item.EpisodeNumber <= 0 && !item.Ignore {
			item.EpisodeNumber = 1
		}
	}

	if item.MediaType == "manga" {
		item.SeriesType = model.SeriesManga
	} else {
		switch rawST {
		case model.SeriesAnime:
			item.SeriesType = model.SeriesAnime
		case model.SeriesDaily:
			item.SeriesType = model.SeriesDaily
		default:
			item.SeriesType = model.SeriesStandard
		}
	}

	if item.SearchQuery == "" {
		if item.Title != "" {
			item.SearchQuery = item.Title
		} else {
			item.SearchQuery = item.OriginalTitle
		}
	}
	if item.Title == "" {
		item.Title = item.SearchQuery
	}
	if item.OriginalTitle == "" {
		item.OriginalTitle = item.Title
	}
	if item.Year < 1900 || item.Year > 2100 {
		item.Year = 0
	}

	if model.QualityRank[item.Quality] == 0 {
		item.Quality = indexer.ParseQuality(src.FileName)
	}
	if item.ReleaseGroup == "" {
		grp := indexer.ExtractReleaseGroup(src.FileName)
		if grp != "" && grp != "WEB" {
			item.ReleaseGroup = grp
		} else {
			item.ReleaseGroup = "LOCAL"
		}
	}

	switch strings.ToLower(strings.TrimSpace(item.Confidence)) {
	case "high", "medium", "low":
		item.Confidence = strings.ToLower(strings.TrimSpace(item.Confidence))
	default:
		item.Confidence = "medium"
	}

	return item
}
