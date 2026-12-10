package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"jumai/internal/ai"
	"jumai/internal/metadata"
	"jumai/internal/model"
)

type mockAIScanTransport func(*http.Request) (*http.Response, error)

func (f mockAIScanTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestAIScanAPIEndpointsEndToEnd(t *testing.T) {
	srv, _ := setupTestServer(t)

	// Setup owner
	recSetup := doReq(t, srv, http.MethodPost, "/api/v3/auth/setup", "", "", map[string]any{
		"username":        "aiadmin",
		"displayName":     "AI 管理员",
		"email":           "ai@jumai.local",
		"password":        "jumai2026",
		"confirmPassword": "jumai2026",
	})
	if recSetup.Code != http.StatusOK {
		t.Fatalf("setup failed: %s", recSetup.Body.String())
	}
	var auth struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(recSetup.Body).Decode(&auth)

	// Prepare local media path with a TV show and a movie
	scanDir := t.TempDir()
	epPath := filepath.Join(scanDir, "Severance.S01E01.1080p.WEB-DL.mkv")
	moviePath := filepath.Join(scanDir, "Inception.2010.1080p.BluRay.mkv")
	for _, fp := range []string{epPath, moviePath} {
		if err := os.WriteFile(fp, []byte(strings.Repeat("video", 256)), 0o644); err != nil {
			t.Fatalf("write file failed: %v", err)
		}
	}

	ai.SetCustomTransport(mockAIScanTransport(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Type", "application/json")
		var body struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		userMsg := ""
		if len(body.Messages) > 1 {
			userMsg = body.Messages[1].Content
		}
		if strings.TrimSpace(userMsg) == "ping" {
			_ = json.NewEncoder(rec).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]any{"content": `{"ok":true}`}}},
			})
			return rec.Result(), nil
		}

		idx := strings.Index(userMsg, "{")
		var parsed struct {
			Files []ai.FilePromptItem `json:"files"`
		}
		if idx >= 0 {
			_ = json.Unmarshal([]byte(userMsg[idx:]), &parsed)
		}
		items := make([]map[string]any, 0, len(parsed.Files))
		for _, f := range parsed.Files {
			if strings.Contains(f.FileName, "Inception") {
				items = append(items, map[string]any{
					"idx": f.Index, "ignore": false, "mediaType": "movie", "seriesType": "standard",
					"title": "盗梦空间", "originalTitle": "Inception", "searchQuery": "盗梦空间",
					"year": 2010, "seasonNumber": 1, "episodeNumber": 1, "quality": "Bluray-1080p", "confidence": "high",
				})
			} else {
				items = append(items, map[string]any{
					"idx": f.Index, "ignore": false, "mediaType": "tv", "seriesType": "standard",
					"title": "人生切割术", "originalTitle": "Severance", "searchQuery": "人生切割术",
					"year": 2022, "seasonNumber": 1, "episodeNumber": 1, "quality": "WEBDL-1080p", "confidence": "high",
				})
			}
		}
		raw, _ := json.Marshal(map[string]any{"items": items})
		_ = json.NewEncoder(rec).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": string(raw)}}},
		})
		return rec.Result(), nil
	}))
	t.Cleanup(func() { ai.SetCustomTransport(nil) })

	// Disable online Douban/TMDB calls in this test so AI fallback local catalog works cleanly offline
	metadata.SetCustomTransport(mockAIScanTransport(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		rec.WriteHeader(http.StatusNotFound)
		return rec.Result(), nil
	}))
	t.Cleanup(func() { metadata.SetCustomTransport(nil) })

	// 1. Test AI connection endpoint
	recTest := doReq(t, srv, http.MethodPost, "/api/v3/settings/ai/test", auth.Token, "", map[string]any{
		"config": model.AIConfig{
			Enabled:  true,
			Provider: model.AIProviderOpenAI,
			BaseURL:  "https://mock-ai.test/v1",
			APIKey:   "sk-mock",
			Model:    "gpt-4o-mini",
		},
	})
	if recTest.Code != http.StatusOK {
		t.Fatalf("AI test failed: %s", recTest.Body.String())
	}
	var testResp struct {
		OK bool `json:"ok"`
	}
	_ = json.NewDecoder(recTest.Body).Decode(&testResp)
	if !testResp.OK {
		t.Fatalf("expected AI test ok=true")
	}

	// 2. Save AI config
	recSave := doReq(t, srv, http.MethodPut, "/api/v3/settings/ai", auth.Token, "", model.AIConfig{
		Enabled:           true,
		Provider:          model.AIProviderOpenAI,
		BaseURL:           "https://mock-ai.test/v1",
		APIKey:            "sk-mock",
		Model:             "gpt-4o-mini",
		DefaultImportMode: model.ManualBindInPlace,
	})
	if recSave.Code != http.StatusOK {
		t.Fatalf("PUT /api/v3/settings/ai failed: %s", recSave.Body.String())
	}

	// 3. Stream scan preview endpoint (NDJSON one-by-one events)
	recStream := doReq(t, srv, http.MethodPost, "/api/v3/ai/scan/stream", auth.Token, "", model.AIScanRequest{
		Paths:         []string{scanDir},
		Recursive:     true,
		SkipBound:     true,
		SkipSamples:   true,
		MatchMetadata: false,
		AutoImport:    false,
	})
	if recStream.Code != http.StatusOK {
		t.Fatalf("POST /api/v3/ai/scan/stream failed: %s", recStream.Body.String())
	}
	lines := strings.Split(strings.TrimSpace(recStream.Body.String()), "\n")
	var streamCalling, streamIdentified int
	var finalStreamPreview *model.AIScanPreviewResult
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var ev model.AIScanStreamEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("invalid NDJSON frame %q: %v", line, err)
		}
		if ev.Type == "ai_calling" {
			streamCalling++
		}
		if ev.Type == "file_identified" {
			streamIdentified++
		}
		if ev.Type == "completed" && ev.Preview != nil {
			finalStreamPreview = ev.Preview
		}
	}
	if streamCalling != 2 || streamIdentified != 2 || finalStreamPreview == nil || len(finalStreamPreview.Groups) != 2 {
		t.Fatalf("unexpected stream frames: calling=%d identified=%d finalPreview=%+v", streamCalling, streamIdentified, finalStreamPreview)
	}

	// 4. Synchronous scan preview endpoint
	recScan := doReq(t, srv, http.MethodPost, "/api/v3/ai/scan", auth.Token, "", model.AIScanRequest{
		Paths:         []string{scanDir},
		Recursive:     true,
		SkipBound:     true,
		SkipSamples:   true,
		MatchMetadata: false,
		AutoImport:    false,
	})
	if recScan.Code != http.StatusOK {
		t.Fatalf("POST /api/v3/ai/scan failed: %s", recScan.Body.String())
	}
	var scanResp struct {
		OK      bool                      `json:"ok"`
		Preview model.AIScanPreviewResult `json:"preview"`
	}
	_ = json.NewDecoder(recScan.Body).Decode(&scanResp)
	if !scanResp.OK || len(scanResp.Preview.Groups) != 2 {
		t.Fatalf("expected 2 identified groups, got %+v", scanResp)
	}

	// 4. Apply endpoint
	applyGroups := make([]model.AIScanApplyGroup, 0, len(scanResp.Preview.Groups))
	for _, g := range scanResp.Preview.Groups {
		files := make([]model.AIScanApplyFile, 0, len(g.Files))
		for _, f := range g.Files {
			files = append(files, model.AIScanApplyFile{
				FilePath:      f.FilePath,
				SeasonNumber:  f.SeasonNumber,
				EpisodeNumber: f.EpisodeNumber,
				Quality:       f.Quality,
				ReleaseGroup:  f.ReleaseGroup,
			})
		}
		applyGroups = append(applyGroups, model.AIScanApplyGroup{
			Title:         g.Title,
			OriginalTitle: g.OriginalTitle,
			Year:          g.Year,
			MediaType:     g.MediaType,
			SeriesType:    g.SeriesType,
			RootFolder:    scanDir,
			Files:         files,
		})
	}
	recApply := doReq(t, srv, http.MethodPost, "/api/v3/ai/scan/apply", auth.Token, "", model.AIScanApplyRequest{
		ImportMode: model.ManualBindInPlace,
		Groups:     applyGroups,
	})
	if recApply.Code != http.StatusOK {
		t.Fatalf("POST /api/v3/ai/scan/apply failed: %s", recApply.Body.String())
	}
	var applyResp struct {
		OK        bool                    `json:"ok"`
		Result    model.AIScanApplyResult `json:"result"`
		Bootstrap struct {
			Workspace model.WorkspaceSnapshot `json:"workspace"`
		} `json:"bootstrap"`
	}
	_ = json.NewDecoder(recApply.Body).Decode(&applyResp)
	if !applyResp.OK || applyResp.Result.CreatedSeriesCount != 2 || applyResp.Result.BoundFilesCount != 2 {
		t.Fatalf("unexpected apply result: %+v", applyResp.Result)
	}
	if len(applyResp.Bootstrap.Workspace.Series) != 2 {
		t.Fatalf("expected 2 series in workspace, got %d", len(applyResp.Bootstrap.Workspace.Series))
	}
}

func TestBackgroundAIScanAPIEndpoints(t *testing.T) {
	srv, _ := setupTestServer(t)

	recSetup := doReq(t, srv, http.MethodPost, "/api/v3/auth/setup", "", "", map[string]any{
		"username":        "bgadmin",
		"displayName":     "后台扫描管理员",
		"email":           "bg@jumai.local",
		"password":        "jumai2026",
		"confirmPassword": "jumai2026",
	})
	if recSetup.Code != http.StatusOK {
		t.Fatalf("setup failed: %s", recSetup.Body.String())
	}
	var auth struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(recSetup.Body).Decode(&auth)

	scanDir := t.TempDir()
	f1 := filepath.Join(scanDir, "Andor.S01E01.1080p.mkv")
	f2 := filepath.Join(scanDir, "Andor.S01E02.1080p.mkv")
	for _, fp := range []string{f1, f2} {
		if err := os.WriteFile(fp, []byte(strings.Repeat("v", 256)), 0o644); err != nil {
			t.Fatalf("write file failed: %v", err)
		}
	}

	firstDone := make(chan struct{})
	secondStarted := make(chan struct{})
	var callNum atomic.Int32
	ai.SetCustomTransport(mockAIScanTransport(func(r *http.Request) (*http.Response, error) {
		n := callNum.Add(1)
		if n == 2 {
			close(secondStarted)
			<-r.Context().Done()
			return nil, r.Context().Err()
		}
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Type", "application/json")
		raw, _ := json.Marshal(map[string]any{
			"items": []map[string]any{
				{
					"idx": 0, "ignore": false, "mediaType": "tv", "seriesType": "standard",
					"title": "安多", "originalTitle": "Andor", "searchQuery": "安多",
					"year": 2022, "seasonNumber": 1, "episodeNumber": 1, "quality": "WEBDL-1080p", "confidence": "high",
				},
			},
		})
		_ = json.NewEncoder(rec).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": string(raw)}}},
		})
		close(firstDone)
		return rec.Result(), nil
	}))
	t.Cleanup(func() { ai.SetCustomTransport(nil) })

	if recSave := doReq(t, srv, http.MethodPut, "/api/v3/settings/ai", auth.Token, "", model.AIConfig{
		Enabled:           true,
		Provider:          model.AIProviderOpenAI,
		BaseURL:           "https://mock-ai.test/v1",
		APIKey:            "sk-mock",
		Model:             "gpt-4o-mini",
		DefaultImportMode: model.ManualBindInPlace,
	}); recSave.Code != http.StatusOK {
		t.Fatalf("PUT /api/v3/settings/ai failed: %s", recSave.Body.String())
	}

	// Initially no background scan job
	recGet0 := doReq(t, srv, http.MethodGet, "/api/v3/ai/scan/background", auth.Token, "", nil)
	if recGet0.Code != http.StatusOK {
		t.Fatalf("GET /api/v3/ai/scan/background failed: %s", recGet0.Body.String())
	}

	// Start background scan
	recStart := doReq(t, srv, http.MethodPost, "/api/v3/ai/scan/background", auth.Token, "", model.AIScanRequest{
		Paths:         []string{scanDir},
		Recursive:     true,
		SkipBound:     true,
		SkipSamples:   true,
		OneByOne:      true,
		MatchMetadata: false,
		AutoImport:    false,
	})
	if recStart.Code != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted from POST /api/v3/ai/scan/background, got %d (%s)", recStart.Code, recStart.Body.String())
	}
	var startResp struct {
		OK  bool            `json:"ok"`
		Job model.AIScanJob `json:"job"`
	}
	_ = json.NewDecoder(recStart.Body).Decode(&startResp)
	if !startResp.OK || startResp.Job.ID == "" || startResp.Job.Status != model.AIScanJobRunning {
		t.Fatalf("unexpected start response: %+v", startResp)
	}

	select {
	case <-firstDone:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for first file")
	}
	select {
	case <-secondStarted:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for second file to begin")
	}

	// Starting a concurrent job returns 409 Conflict
	recConflict := doReq(t, srv, http.MethodPost, "/api/v3/ai/scan/background", auth.Token, "", model.AIScanRequest{
		Paths:     []string{scanDir},
		Recursive: true,
	})
	if recConflict.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict on duplicate background scan, got %d (%s)", recConflict.Code, recConflict.Body.String())
	}

	// Stop the active background scan and verify partial group preserved
	recStop := doReq(t, srv, http.MethodPost, "/api/v3/ai/scan/background/stop", auth.Token, "", map[string]any{
		"jobId": startResp.Job.ID,
	})
	if recStop.Code != http.StatusOK {
		t.Fatalf("POST /api/v3/ai/scan/background/stop failed: %s", recStop.Body.String())
	}
	var stopResp struct {
		OK  bool            `json:"ok"`
		Job model.AIScanJob `json:"job"`
	}
	_ = json.NewDecoder(recStop.Body).Decode(&stopResp)
	if stopResp.Job.Status != model.AIScanJobStopped || stopResp.Job.Preview == nil || len(stopResp.Job.Preview.Groups) != 1 {
		t.Fatalf("unexpected stop response: %+v", stopResp.Job)
	}

	// Apply with jobId
	g := stopResp.Job.Preview.Groups[0]
	recApply := doReq(t, srv, http.MethodPost, "/api/v3/ai/scan/apply", auth.Token, "", model.AIScanApplyRequest{
		JobID:      stopResp.Job.ID,
		ImportMode: model.ManualBindInPlace,
		Groups: []model.AIScanApplyGroup{
			{
				Title:         g.Title,
				OriginalTitle: g.OriginalTitle,
				Year:          g.Year,
				MediaType:     g.MediaType,
				SeriesType:    g.SeriesType,
				RootFolder:    scanDir,
				Files: []model.AIScanApplyFile{
					{
						FilePath:      g.Files[0].FilePath,
						SeasonNumber:  g.Files[0].SeasonNumber,
						EpisodeNumber: g.Files[0].EpisodeNumber,
						Quality:       g.Files[0].Quality,
					},
				},
			},
		},
	})
	if recApply.Code != http.StatusOK {
		t.Fatalf("POST /api/v3/ai/scan/apply failed: %s", recApply.Body.String())
	}

	// Clear job
	recClear := doReq(t, srv, http.MethodDelete, "/api/v3/ai/scan/background?jobId="+stopResp.Job.ID, auth.Token, "", nil)
	if recClear.Code != http.StatusOK {
		t.Fatalf("DELETE /api/v3/ai/scan/background failed: %s", recClear.Body.String())
	}
	recGetAfter := doReq(t, srv, http.MethodGet, "/api/v3/ai/scan/background", auth.Token, "", nil)
	var afterResp struct {
		OK  bool             `json:"ok"`
		Job *model.AIScanJob `json:"job"`
	}
	_ = json.NewDecoder(recGetAfter.Body).Decode(&afterResp)
	if afterResp.Job != nil {
		t.Fatalf("expected nil job after DELETE, got %+v", afterResp.Job)
	}
}
