package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"jumai/internal/model"
)

type mockAITransport func(*http.Request) (*http.Response, error)

func (f mockAITransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestResolveEndpoints(t *testing.T) {
	if got := resolveOpenAIEndpoint("https://api.openai.com/v1"); got != "https://api.openai.com/v1/chat/completions" {
		t.Fatalf("unexpected OpenAI endpoint: %s", got)
	}
	if got := resolveOpenAIEndpoint("https://api.deepseek.com"); got != "https://api.deepseek.com/v1/chat/completions" {
		t.Fatalf("unexpected DeepSeek endpoint: %s", got)
	}
	if got := resolveOpenAIEndpoint("https://dashscope.aliyuncs.com/compatible-mode/v1"); got != "https://dashscope.aliyuncs.com/compatible-mode/v1/chat/completions" {
		t.Fatalf("unexpected DashScope endpoint: %s", got)
	}
	if got := resolveAnthropicEndpoint("https://api.anthropic.com"); got != "https://api.anthropic.com/v1/messages" {
		t.Fatalf("unexpected Anthropic endpoint: %s", got)
	}
	if got := resolveGeminiEndpoint("https://generativelanguage.googleapis.com/v1beta", "gemini-2.5-flash"); got != "https://generativelanguage.googleapis.com/v1beta/models/gemini-2.5-flash:generateContent" {
		t.Fatalf("unexpected Gemini endpoint: %s", got)
	}
}

func TestIdentifyMediaFilesAcrossProviders(t *testing.T) {
	SetCustomTransport(mockAITransport(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Type", "application/json")

		switch {
		case strings.Contains(r.URL.Host, "openai.test"):
			if r.Header.Get("Authorization") != "Bearer sk-openai" {
				rec.WriteHeader(http.StatusUnauthorized)
				return rec.Result(), nil
			}
			// Simulate DeepSeek/reasoning think block + markdown code fence
			_ = json.NewEncoder(rec).Encode(map[string]any{
				"choices": []map[string]any{
					{
						"message": map[string]any{
							"content": "<think>Analyzing filenames...</think>\n```json\n{\"items\":[{\"idx\":0,\"ignore\":false,\"mediaType\":\"tv\",\"seriesType\":\"anime\",\"title\":\"葬送的芙莉莲\",\"originalTitle\":\"葬送のフリーレン\",\"searchQuery\":\"葬送的芙莉莲\",\"year\":2023,\"seasonNumber\":1,\"episodeNumber\":3,\"quality\":\"WEBDL-1080p\",\"releaseGroup\":\"Sakurato\",\"confidence\":\"high\",\"reason\":\"日番命名匹配\"},{\"idx\":1,\"ignore\":false,\"mediaType\":\"movie\",\"seriesType\":\"standard\",\"title\":\"流浪地球2\",\"originalTitle\":\"The Wandering Earth II\",\"searchQuery\":\"流浪地球2\",\"year\":2023,\"seasonNumber\":1,\"episodeNumber\":1,\"quality\":\"WEBDL-2160p\",\"releaseGroup\":\"LOCAL\",\"confidence\":\"high\",\"reason\":\"院线电影文件\"}]}\n```",
						},
					},
				},
			})

		case strings.Contains(r.URL.Host, "anthropic.test"):
			if r.Header.Get("x-api-key") != "sk-claude" {
				rec.WriteHeader(http.StatusUnauthorized)
				return rec.Result(), nil
			}
			_ = json.NewEncoder(rec).Encode(map[string]any{
				"content": []map[string]any{
					{"type": "text", "text": `{"items":[{"idx":0,"ignore":false,"mediaType":"tv","seriesType":"standard","title":"人生切割术","originalTitle":"Severance","searchQuery":"Severance","year":2022,"seasonNumber":2,"episodeNumber":1,"confidence":"high"}]}`},
				},
			})

		case strings.Contains(r.URL.Host, "gemini.test"):
			if r.Header.Get("x-goog-api-key") != "sk-gemini" {
				rec.WriteHeader(http.StatusUnauthorized)
				return rec.Result(), nil
			}
			_ = json.NewEncoder(rec).Encode(map[string]any{
				"candidates": []map[string]any{
					{
						"content": map[string]any{
							"parts": []map[string]any{
								{"text": `{"ok":true}`},
							},
						},
					},
				},
			})
		default:
			rec.WriteHeader(http.StatusNotFound)
		}
		return rec.Result(), nil
	}))
	t.Cleanup(func() { SetCustomTransport(nil) })

	client := NewClient()

	// 1. OpenAI-compatible batch identification with think-block & fenced JSON
	cfgOpenAI := model.AIConfig{
		Enabled:   true,
		Provider:  model.AIProviderOpenAI,
		BaseURL:   "https://openai.test/v1",
		APIKey:    "sk-openai",
		Model:     "deepseek-chat",
		BatchSize: 10,
	}
	files := []FilePromptItem{
		{Index: 0, RelPath: "Frieren/[Sakurato] Sousou no Frieren [03][1080p].mkv", FileName: "[Sakurato] Sousou no Frieren [03][1080p].mkv", SizeGB: 0.72},
		{Index: 1, RelPath: "Movies/流浪地球2.2023.2160p.WEB-DL.mp4", FileName: "流浪地球2.2023.2160p.WEB-DL.mp4", SizeGB: 11.4},
	}
	res, warnings, err := client.IdentifyMediaFiles(context.Background(), cfgOpenAI, files, nil)
	if err != nil {
		t.Fatalf("IdentifyMediaFiles OpenAI failed: %v", err)
	}
	if len(warnings) != 0 {
		t.Fatalf("expected 0 warnings, got %v", warnings)
	}
	if res[0].Title != "葬送的芙莉莲" || res[0].SeriesType != model.SeriesAnime || res[0].EpisodeNumber != 3 {
		t.Fatalf("unexpected item[0]: %+v", res[0])
	}
	if res[1].MediaType != "movie" || res[1].SeasonNumber != 1 || res[1].EpisodeNumber != 1 {
		t.Fatalf("unexpected movie item[1]: %+v", res[1])
	}

	// 2. Anthropic provider
	cfgClaude := model.AIConfig{
		Enabled:  true,
		Provider: model.AIProviderAnthropic,
		BaseURL:  "https://anthropic.test",
		APIKey:   "sk-claude",
		Model:    "claude-3-5-haiku-latest",
	}
	resC, _, err := client.IdentifyMediaFiles(context.Background(), cfgClaude, []FilePromptItem{
		{Index: 0, RelPath: "Severance.S02E01.2160p.WEB-DL-FLUX.mkv", FileName: "Severance.S02E01.2160p.WEB-DL-FLUX.mkv", SizeGB: 3.1},
	}, nil)
	if err != nil {
		t.Fatalf("IdentifyMediaFiles Anthropic failed: %v", err)
	}
	if resC[0].Title != "人生切割术" || resC[0].SeasonNumber != 2 || resC[0].Quality != model.QualityWEBDL2160p {
		t.Fatalf("unexpected Anthropic result: %+v", resC[0])
	}

	// 3. Gemini TestConnection
	cfgGemini := model.AIConfig{
		Enabled:  true,
		Provider: model.AIProviderGemini,
		BaseURL:  "https://gemini.test/v1beta",
		APIKey:   "sk-gemini",
		Model:    "gemini-2.5-flash",
	}
	ok, _, detail := client.TestConnection(context.Background(), cfgGemini)
	if !ok {
		t.Fatalf("expected Gemini TestConnection to succeed, got: %s", detail)
	}
}

func TestIdentifyMangaComicFiles(t *testing.T) {
	SetCustomTransport(mockAITransport(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(rec).Encode(map[string]any{
			"choices": []map[string]any{
				{
					"message": map[string]any{
						"content": `{"items":[{"idx":0,"ignore":false,"mediaType":"comic","seriesType":"standard","title":"迷宫饭","originalTitle":"ダンジョン飯","searchQuery":"迷宫饭","year":2014,"seasonNumber":2,"episodeNumber":15,"confidence":"high","reason":"CBZ 漫画章节"},{"idx":1,"ignore":false,"mediaType":"manga","seriesType":"manga","title":"葬送的芙莉莲","originalTitle":"葬送のフリーレン","searchQuery":"葬送的芙莉莲","year":2020,"seasonNumber":0,"episodeNumber":1,"confidence":"high","reason":"漫画单行本"}]}`,
					},
				},
			},
		})
		return rec.Result(), nil
	}))
	t.Cleanup(func() { SetCustomTransport(nil) })

	client := NewClient()
	cfg := model.AIConfig{
		Enabled:   true,
		Provider:  model.AIProviderOpenAI,
		BaseURL:   "https://openai.test/v1",
		APIKey:    "sk-test",
		Model:     "gpt-4o-mini",
		BatchSize: 10,
	}
	files := []FilePromptItem{
		{Index: 0, RelPath: "Manga/迷宫饭 Vol.02 Ch.015.cbz", FileName: "迷宫饭 Vol.02 Ch.015.cbz", SizeGB: 0.04},
		{Index: 1, RelPath: "Manga/葬送的芙莉莲 Vol.01.epub", FileName: "葬送的芙莉莲 Vol.01.epub", SizeGB: 0.08},
	}
	res, warnings, err := client.IdentifyMediaFiles(context.Background(), cfg, files, nil)
	if err != nil {
		t.Fatalf("IdentifyMediaFiles manga failed: %v", err)
	}
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if res[0].MediaType != "manga" || res[0].SeriesType != model.SeriesManga || res[0].SeasonNumber != 2 || res[0].EpisodeNumber != 15 {
		t.Fatalf("expected comic normalized to manga S02E15, got %+v", res[0])
	}
	if res[1].MediaType != "manga" || res[1].SeriesType != model.SeriesManga || res[1].SeasonNumber != 1 || res[1].EpisodeNumber != 1 {
		t.Fatalf("expected manga season 0 clamped to 1, got %+v", res[1])
	}
}
