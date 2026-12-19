package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	"jumai/internal/sse"
	"jumai/internal/store"
)

type mockRoundTripper func(*http.Request) (*http.Response, error)

func (f mockRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestAIScanPathsPreviewAndAutoImport(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store failed: %v", err)
	}
	defer func() { _ = st.Close() }()

	svc, err := NewService(st, nil)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	mediaRoot := t.TempDir()
	if _, err := svc.AddRootFolder(mediaRoot, 0, 0); err != nil {
		t.Fatalf("AddRootFolder failed: %v", err)
	}

	// Pre-add an existing series ("深空轨道") to test merging new episodes into an existing series
	existingSeries, _, err := svc.AddSeries(AddSeriesInput{
		CatalogItem: model.CatalogSeriesItem{
			Title:             "深空轨道",
			OriginalTitle:     "Deep Orbit",
			Year:              2024,
			MediaType:         "tv",
			SeriesType:        model.SeriesStandard,
			SeasonsCount:      1,
			EpisodesPerSeason: 2,
		},
		QualityProfileID: "qp-4k-hdr",
		RootFolder:       mediaRoot,
		MonitorStrategy:  model.MonitorAll,
	})
	if err != nil {
		t.Fatalf("AddSeries failed: %v", err)
	}

	// Create local files:
	// 1. Existing series episode 1 (already bound) -> should be skipped when SkipBound=true
	// 2. Existing series episode 2 (unbound) -> should merge into existingSeries
	// 3. New anime series ("葬送的芙莉莲") E01 & E02
	// 4. New movie ("流浪地球2")
	// 5. Trailer/sample file -> should be skipped by SkipSamples
	// 6. Extra bonus clip -> AI marks ignore=true
	existingBound := filepath.Join(mediaRoot, "Deep.Orbit.S01E01.2160p.WEB-DL.mkv")
	existingNewEp := filepath.Join(mediaRoot, "Deep.Orbit.S01E02.2160p.WEB-DL.mkv")
	animeDir := filepath.Join(mediaRoot, "Frieren")
	movieDir := filepath.Join(mediaRoot, "Movies")
	sampleDir := filepath.Join(mediaRoot, "Samples")
	for _, dir := range []string{animeDir, movieDir, sampleDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir failed: %v", err)
		}
	}

	animeEp1 := filepath.Join(animeDir, "[Sakurato] Sousou no Frieren [01][1080p].mkv")
	animeEp2 := filepath.Join(animeDir, "[Sakurato] Sousou no Frieren [02][1080p].mkv")
	movieFile := filepath.Join(movieDir, "The.Wandering.Earth.II.2023.2160p.mp4")
	movieNfo := filepath.Join(movieDir, "The.Wandering.Earth.II.2023.2160p.nfo")
	bonusFile := filepath.Join(animeDir, "Creditless_OP.mkv")
	sampleFile := filepath.Join(sampleDir, "Deep.Orbit.sample.mkv")

	for _, fp := range []string{existingBound, existingNewEp, animeEp1, animeEp2, movieFile, bonusFile, sampleFile} {
		if err := os.WriteFile(fp, []byte(strings.Repeat("payload-", 512)), 0o644); err != nil {
			t.Fatalf("write media file failed: %v", err)
		}
	}
	if err := os.WriteFile(movieNfo, []byte(`<movie><title>流浪地球2</title><year>2023</year></movie>`), 0o644); err != nil {
		t.Fatalf("write nfo failed: %v", err)
	}

	// Bind existingBound beforehand so SkipBound skips it
	if _, err := svc.ManualBindFiles(model.ManualBindRequest{
		Mode: model.ManualBindInPlace,
		Items: []model.ManualBindItemInput{
			{
				FilePath:  existingBound,
				SeriesID:  existingSeries.ID,
				EpisodeID: existingSeries.Seasons[0].Episodes[0].ID,
			},
		},
	}); err != nil {
		t.Fatalf("ManualBindFiles failed: %v", err)
	}

	// Setup mock AI and mock TMDB/Douban transports
	aiCalls := 0
	ai.SetCustomTransport(mockRoundTripper(func(r *http.Request) (*http.Response, error) {
		aiCalls++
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

		// Parse out the prompt files so indices match regardless of filesystem sort order
		jsonIdx := strings.Index(userMsg, "{")
		var promptData struct {
			Files []ai.FilePromptItem `json:"files"`
		}
		if jsonIdx >= 0 {
			_ = json.Unmarshal([]byte(userMsg[jsonIdx:]), &promptData)
		}

		items := make([]map[string]any, 0, len(promptData.Files))
		for _, f := range promptData.Files {
			switch {
			case strings.Contains(f.FileName, "Creditless_OP"):
				items = append(items, map[string]any{
					"idx": f.Index, "ignore": true, "mediaType": "tv", "seriesType": "anime",
					"title": "葬送的芙莉莲", "confidence": "high", "reason": "片头曲特典",
				})
			case strings.Contains(f.FileName, "Deep.Orbit"):
				items = append(items, map[string]any{
					"idx": f.Index, "ignore": false, "mediaType": "tv", "seriesType": "standard",
					"title": "深空轨道", "originalTitle": "Deep Orbit", "searchQuery": "深空轨道",
					"year": 2024, "seasonNumber": 1, "episodeNumber": 2, "quality": "WEBDL-2160p", "confidence": "high",
				})
			case strings.Contains(f.FileName, "Frieren") && strings.Contains(f.FileName, "[01]"):
				items = append(items, map[string]any{
					"idx": f.Index, "ignore": false, "mediaType": "tv", "seriesType": "anime",
					"title": "葬送的芙莉莲", "originalTitle": "葬送のフリーレン", "searchQuery": "葬送的芙莉莲",
					"year": 2023, "seasonNumber": 1, "episodeNumber": 1, "quality": "WEBDL-1080p", "releaseGroup": "Sakurato", "confidence": "high",
				})
			case strings.Contains(f.FileName, "Frieren") && strings.Contains(f.FileName, "[02]"):
				items = append(items, map[string]any{
					"idx": f.Index, "ignore": false, "mediaType": "tv", "seriesType": "anime",
					"title": "葬送的芙莉莲", "originalTitle": "葬送のフリーレン", "searchQuery": "葬送的芙莉莲",
					"year": 2023, "seasonNumber": 1, "episodeNumber": 2, "quality": "WEBDL-1080p", "releaseGroup": "Sakurato", "confidence": "high",
				})
			case strings.Contains(f.FileName, "Wandering.Earth"):
				if !strings.Contains(f.NfoHint, "流浪地球2") {
					t.Errorf("expected NFO hint on Wandering Earth II, got %q", f.NfoHint)
				}
				items = append(items, map[string]any{
					"idx": f.Index, "ignore": false, "mediaType": "movie", "seriesType": "standard",
					"title": "流浪地球2", "originalTitle": "The Wandering Earth II", "searchQuery": "流浪地球2",
					"year": 2023, "seasonNumber": 1, "episodeNumber": 1, "quality": "WEBDL-2160p", "confidence": "high",
				})
			}
		}

		replyBytes, _ := json.Marshal(map[string]any{"items": items})
		_ = json.NewEncoder(rec).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"content": string(replyBytes)}},
			},
		})
		return rec.Result(), nil
	}))
	t.Cleanup(func() { ai.SetCustomTransport(nil) })

	metadata.SetCustomTransport(mockRoundTripper(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Type", "application/json; charset=utf-8")
		switch r.URL.Path {
		case "/search/tv":
			_ = json.NewEncoder(rec).Encode(map[string]any{
				"results": []map[string]any{
					{
						"id": 209867, "media_type": "tv", "name": "葬送的芙莉莲", "original_name": "葬送のフリーレン",
						"first_air_date": "2023-09-29", "vote_average": 8.9, "genre_ids": []int{16}, "origin_country": []string{"JP"},
					},
				},
			})
		case "/tv/209867":
			_ = json.NewEncoder(rec).Encode(map[string]any{
				"id": 209867, "name": "葬送的芙莉莲", "original_name": "葬送のフリーレン",
				"first_air_date": "2023-09-29", "status": "Returning Series",
				"genres":  []map[string]any{{"id": 16, "name": "动画"}},
				"seasons": []map[string]any{{"season_number": 1, "name": "第 1 季", "episode_count": 2}},
			})
		case "/tv/209867/season/1":
			_ = json.NewEncoder(rec).Encode(map[string]any{
				"season_number": 1,
				"episodes": []map[string]any{
					{"episode_number": 1, "season_number": 1, "name": "冒险的终点", "air_date": "2023-09-29"},
					{"episode_number": 2, "season_number": 1, "name": "并不一定要是魔法", "air_date": "2023-09-29"},
				},
			})
		case "/search/movie":
			_ = json.NewEncoder(rec).Encode(map[string]any{
				"results": []map[string]any{
					{
						"id": 842675, "media_type": "movie", "title": "流浪地球2", "original_title": "流浪地球2",
						"release_date": "2023-01-22", "vote_average": 8.1, "genre_ids": []int{878},
					},
				},
			})
		case "/movie/842675":
			_ = json.NewEncoder(rec).Encode(map[string]any{
				"id": 842675, "title": "流浪地球2", "original_title": "流浪地球2",
				"release_date": "2023-01-22", "runtime": 173, "vote_average": 8.1,
				"genres": []map[string]any{{"id": 878, "name": "科幻"}},
			})
		default:
			_ = json.NewEncoder(rec).Encode(map[string]any{})
		}
		return rec.Result(), nil
	}))
	t.Cleanup(func() { metadata.SetCustomTransport(nil) })

	// Configure TMDB + AI
	if _, err := svc.UpdateMetadataConfig(model.MetadataConfig{
		TmdbEnabled:   true,
		TmdbAPIKey:    "mock-key",
		TmdbBaseURL:   "https://tmdb.test",
		DoubanEnabled: false,
		PreferSource:  model.MetadataSourceTMDB,
	}); err != nil {
		t.Fatalf("UpdateMetadataConfig failed: %v", err)
	}
	if _, err := svc.UpdateAIConfig(model.AIConfig{
		Enabled:           true,
		Provider:          model.AIProviderOpenAI,
		BaseURL:           "https://ai.test/v1",
		APIKey:            "sk-test",
		Model:             "gpt-4o-mini",
		DefaultImportMode: model.ManualBindInPlace,
	}); err != nil {
		t.Fatalf("UpdateAIConfig failed: %v", err)
	}

	// 1. Preview scan first (default BatchSize=1 scans and calls AI one file at a time)
	var streamEvents []model.AIScanStreamEvent
	preview, applyRes, err := svc.ScanPathsWithAIStream(context.Background(), model.AIScanRequest{
		Recursive:     true,
		SkipBound:     true,
		SkipSamples:   true,
		MatchMetadata: true,
		AutoImport:    false,
	}, func(ev model.AIScanStreamEvent) {
		streamEvents = append(streamEvents, ev)
	})
	if err != nil {
		t.Fatalf("ScanPathsWithAIStream preview failed: %v", err)
	}
	if applyRes != nil {
		t.Fatalf("expected nil applyRes on preview")
	}
	if aiCalls != 5 {
		t.Fatalf("expected 5 one-by-one AI calls for 5 candidate files, got %d", aiCalls)
	}
	aiCallingCount := 0
	fileIdentifiedCount := 0
	fileIgnoredCount := 0
	completedCount := 0
	for _, ev := range streamEvents {
		switch ev.Type {
		case "ai_calling":
			aiCallingCount++
		case "file_identified":
			fileIdentifiedCount++
		case "file_ignored":
			fileIgnoredCount++
		case "completed":
			completedCount++
		}
	}
	if aiCallingCount != 5 || fileIdentifiedCount != 4 || fileIgnoredCount != 1 || completedCount != 1 {
		t.Fatalf("unexpected stream event counts: calling=%d identified=%d ignored=%d completed=%d", aiCallingCount, fileIdentifiedCount, fileIgnoredCount, completedCount)
	}
	if preview.SkippedBoundFiles != 1 || preview.SkippedSamples != 1 {
		t.Fatalf("expected 1 skipped bound and 1 skipped sample, got bound=%d sample=%d", preview.SkippedBoundFiles, preview.SkippedSamples)
	}
	if preview.IgnoredByAIFiles != 1 || len(preview.Groups) != 3 {
		t.Fatalf("expected 1 AI-ignored and 3 groups, got ignored=%d groups=%d", preview.IgnoredByAIFiles, len(preview.Groups))
	}

	// 2. Full auto-import run via scheduled task
	taskMsg, err := svc.RunScheduledTask("task-ai-scan")
	if err != nil {
		t.Fatalf("RunScheduledTask(task-ai-scan) failed: %v", err)
	}
	if !strings.Contains(taskMsg, "新增 2 部") || !strings.Contains(taskMsg, "绑定入库 4 集") {
		t.Fatalf("unexpected task-ai-scan result message: %s", taskMsg)
	}

	boot := svc.GetBootstrapPayload()
	if len(boot.Workspace.Series) != 3 {
		t.Fatalf("expected 3 series in library after AI scan, got %d", len(boot.Workspace.Series))
	}

	foundFrieren := false
	foundMovie := false
	for _, ser := range boot.Workspace.Series {
		switch ser.Title {
		case "葬送的芙莉莲":
			foundFrieren = true
			if ser.TmdbID != 209867 || ser.SeriesType != model.SeriesAnime {
				t.Fatalf("expected Frieren TMDB #209867 anime, got tmdb=%d type=%s", ser.TmdbID, ser.SeriesType)
			}
			if len(ser.Seasons) == 0 || len(ser.Seasons[0].Episodes) < 2 {
				t.Fatalf("expected Frieren episodes hydrated")
			}
			for _, ep := range ser.Seasons[0].Episodes {
				if ep.Status != model.EpisodeDownloaded {
					t.Fatalf("expected Frieren ep %d downloaded, got %s", ep.EpisodeNumber, ep.Status)
				}
			}
		case "流浪地球2":
			foundMovie = true
			if ser.MediaType != "movie" || ser.TmdbID != 842675 {
				t.Fatalf("expected movie metadata on Wandering Earth II, got mediaType=%s tmdb=%d", ser.MediaType, ser.TmdbID)
			}
			if ser.Seasons[0].Episodes[0].Status != model.EpisodeDownloaded || ser.Seasons[0].Episodes[0].FilePath != movieFile {
				t.Fatalf("expected movie episode bound to %s, got %+v", movieFile, ser.Seasons[0].Episodes[0])
			}
		case "深空轨道":
			if ser.Seasons[0].Episodes[1].Status != model.EpisodeDownloaded || ser.Seasons[0].Episodes[1].FilePath != existingNewEp {
				t.Fatalf("expected existing series ep2 merged & bound to %s", existingNewEp)
			}
		}
	}
	if !foundFrieren || !foundMovie {
		t.Fatalf("missing imported works: frieren=%v movie=%v", foundFrieren, foundMovie)
	}

	// 3. Re-running scan with SkipBound=true should find 0 unbound files
	preview2, apply2, err := svc.ScanPathsWithAI(context.Background(), model.AIScanRequest{
		Recursive:     true,
		SkipBound:     true,
		SkipSamples:   true,
		MatchMetadata: true,
		AutoImport:    true,
	})
	if err != nil {
		t.Fatalf("second ScanPathsWithAI failed: %v", err)
	}
	if len(preview2.Groups) != 0 || apply2.BoundFilesCount != 0 {
		t.Fatalf("expected 0 unbound groups on second scan, got groups=%d bound=%d", len(preview2.Groups), apply2.BoundFilesCount)
	}
}

func TestBackgroundAIScanJobLifecycleStopConflictAndApply(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store failed: %v", err)
	}
	defer func() { _ = st.Close() }()

	hub := sse.NewHub()
	sseCh, unsub := hub.Subscribe()
	defer unsub()

	svc, err := NewService(st, hub)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	mediaRoot := t.TempDir()
	if _, err := svc.AddRootFolder(mediaRoot, 0, 0); err != nil {
		t.Fatalf("AddRootFolder failed: %v", err)
	}

	file1 := filepath.Join(mediaRoot, "Alpha.Show.S01E01.1080p.mkv")
	file2 := filepath.Join(mediaRoot, "Beta.Movie.2024.1080p.mkv")
	for _, fp := range []string{file1, file2} {
		if err := os.WriteFile(fp, []byte(strings.Repeat("v", 512)), 0o644); err != nil {
			t.Fatalf("write file failed: %v", err)
		}
	}

	firstDone := make(chan struct{})
	secondStarted := make(chan struct{})
	var callNum atomic.Int32

	ai.SetCustomTransport(mockRoundTripper(func(r *http.Request) (*http.Response, error) {
		n := callNum.Add(1)
		if n == 2 {
			close(secondStarted)
			<-r.Context().Done()
			return nil, r.Context().Err()
		}
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Type", "application/json")
		replyBytes, _ := json.Marshal(map[string]any{
			"items": []map[string]any{
				{
					"idx":           0,
					"ignore":        false,
					"mediaType":     "tv",
					"seriesType":    "standard",
					"title":         "阿尔法行动",
					"originalTitle": "Alpha Show",
					"searchQuery":   "阿尔法行动",
					"year":          2025,
					"seasonNumber":  1,
					"episodeNumber": 1,
					"quality":       "WEBDL-1080p",
					"confidence":    "high",
				},
			},
		})
		_ = json.NewEncoder(rec).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"content": string(replyBytes)}},
			},
		})
		close(firstDone)
		return rec.Result(), nil
	}))
	t.Cleanup(func() { ai.SetCustomTransport(nil) })

	if _, err := svc.UpdateAIConfig(model.AIConfig{
		Enabled:           true,
		Provider:          model.AIProviderOpenAI,
		BaseURL:           "https://ai.test/v1",
		APIKey:            "sk-test",
		Model:             "gpt-4o-mini",
		DefaultImportMode: model.ManualBindInPlace,
	}); err != nil {
		t.Fatalf("UpdateAIConfig failed: %v", err)
	}

	job, err := svc.StartBackgroundAIScan(model.AIScanRequest{
		Paths:         []string{mediaRoot},
		Recursive:     true,
		SkipBound:     true,
		SkipSamples:   true,
		OneByOne:      true,
		MatchMetadata: false,
		AutoImport:    false,
	}, "background")
	if err != nil {
		t.Fatalf("StartBackgroundAIScan failed: %v", err)
	}
	if job.Status != model.AIScanJobRunning {
		t.Fatalf("expected job running, got %s", job.Status)
	}

	// Wait until file 1 is identified and file 2 AI request is in flight
	select {
	case <-firstDone:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for first AI call")
	}
	select {
	case <-secondStarted:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for second AI call to start")
	}

	// Conflict when starting another background scan while active
	if _, err := svc.StartBackgroundAIScan(model.AIScanRequest{
		Paths:     []string{mediaRoot},
		Recursive: true,
	}, "background"); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict for concurrent background scan, got %v", err)
	}

	// Cannot clear while running
	if err := svc.ClearBackgroundAIScan(job.ID); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation clearing running job, got %v", err)
	}

	// Scheduled task skips cleanly instead of colliding
	schedMsg, err := svc.RunScheduledTask("task-ai-scan")
	if err != nil {
		t.Fatalf("RunScheduledTask failed: %v", err)
	}
	if !strings.Contains(schedMsg, "跳过") {
		t.Fatalf("expected scheduled task to skip while background scan active, got %q", schedMsg)
	}

	// Stop the active background scan; partial results from file 1 must be preserved
	stoppedJob, err := svc.StopBackgroundAIScan(job.ID)
	if err != nil {
		t.Fatalf("StopBackgroundAIScan failed: %v", err)
	}
	if stoppedJob == nil || stoppedJob.Status != model.AIScanJobStopped {
		t.Fatalf("expected stopped job status, got %+v", stoppedJob)
	}
	if stoppedJob.Preview == nil || len(stoppedJob.Preview.Groups) != 1 || stoppedJob.Preview.Groups[0].Title != "阿尔法行动" {
		t.Fatalf("expected preserved partial group 阿尔法行动 after stop, got %+v", stoppedJob.Preview)
	}

	// Apply the preserved group and verify jobId marks job applied
	g := stoppedJob.Preview.Groups[0]
	applyRes, err := svc.ApplyAIScan(context.Background(), model.AIScanApplyRequest{
		JobID:      stoppedJob.ID,
		ImportMode: model.ManualBindInPlace,
		Groups: []model.AIScanApplyGroup{
			{
				Title:         g.Title,
				OriginalTitle: g.OriginalTitle,
				Year:          g.Year,
				MediaType:     g.MediaType,
				SeriesType:    g.SeriesType,
				RootFolder:    mediaRoot,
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
	if err != nil {
		t.Fatalf("ApplyAIScan failed: %v", err)
	}
	if applyRes.BoundFilesCount != 1 {
		t.Fatalf("expected 1 bound file, got %d", applyRes.BoundFilesCount)
	}

	afterApply := svc.GetBackgroundAIScanJob()
	if afterApply == nil || afterApply.Status != model.AIScanJobCompleted || afterApply.ApplyResult == nil || afterApply.ApplyResult.BoundFilesCount != 1 {
		t.Fatalf("expected job updated with applyResult, got %+v", afterApply)
	}

	// Verify SSE emitted ai_scan_progress frames
	sawProgressEvent := false
	for len(sseCh) > 0 {
		raw := <-sseCh
		if strings.Contains(string(raw), `"type":"ai_scan_progress"`) {
			sawProgressEvent = true
			break
		}
	}
	if !sawProgressEvent {
		t.Fatalf("expected at least one ai_scan_progress SSE event")
	}

	// Clear finished job
	if err := svc.ClearBackgroundAIScan(stoppedJob.ID); err != nil {
		t.Fatalf("ClearBackgroundAIScan failed: %v", err)
	}
	if svc.GetBackgroundAIScanJob() != nil {
		t.Fatalf("expected nil job after ClearBackgroundAIScan")
	}
}

func TestBackgroundAIScanBatchModeAndAutoImport(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store failed: %v", err)
	}
	defer func() { _ = st.Close() }()

	svc, err := NewService(st, sse.NewHub())
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	mediaRoot := t.TempDir()
	if _, err := svc.AddRootFolder(mediaRoot, 0, 0); err != nil {
		t.Fatalf("AddRootFolder failed: %v", err)
	}
	for _, name := range []string{"Dune.Part.Two.2024.2160p.mkv", "Severance.S01E01.1080p.mkv"} {
		if err := os.WriteFile(filepath.Join(mediaRoot, name), []byte(strings.Repeat("x", 512)), 0o644); err != nil {
			t.Fatalf("write file failed: %v", err)
		}
	}

	var aiCalls atomic.Int32
	ai.SetCustomTransport(mockRoundTripper(func(r *http.Request) (*http.Response, error) {
		aiCalls.Add(1)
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
		idx := strings.Index(userMsg, "{")
		var parsed struct {
			Files []ai.FilePromptItem `json:"files"`
		}
		if idx >= 0 {
			_ = json.Unmarshal([]byte(userMsg[idx:]), &parsed)
		}
		items := make([]map[string]any, 0, len(parsed.Files))
		for _, f := range parsed.Files {
			if strings.Contains(f.FileName, "Dune") {
				items = append(items, map[string]any{
					"idx": f.Index, "ignore": false, "mediaType": "movie", "seriesType": "standard",
					"title": "沙丘2", "originalTitle": "Dune: Part Two", "searchQuery": "沙丘2",
					"year": 2024, "seasonNumber": 1, "episodeNumber": 1, "quality": "WEBDL-2160p", "confidence": "high",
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

	if _, err := svc.UpdateAIConfig(model.AIConfig{
		Enabled:           true,
		Provider:          model.AIProviderOpenAI,
		BaseURL:           "https://ai.test/v1",
		APIKey:            "sk-test",
		Model:             "gpt-4o-mini",
		BatchSize:         10,
		DefaultImportMode: model.ManualBindInPlace,
	}); err != nil {
		t.Fatalf("UpdateAIConfig failed: %v", err)
	}

	job, err := svc.StartBackgroundAIScan(model.AIScanRequest{
		Paths:         []string{mediaRoot},
		Recursive:     true,
		SkipBound:     true,
		SkipSamples:   true,
		OneByOne:      false,
		MatchMetadata: false,
		AutoImport:    true,
	}, "background")
	if err != nil {
		t.Fatalf("StartBackgroundAIScan failed: %v", err)
	}

	deadline := time.Now().Add(4 * time.Second)
	var doneJob *model.AIScanJob
	for time.Now().Before(deadline) {
		cur := svc.GetBackgroundAIScanJob()
		if cur != nil && cur.ID == job.ID && cur.Status != model.AIScanJobRunning {
			doneJob = cur
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if doneJob == nil || doneJob.Status != model.AIScanJobCompleted {
		t.Fatalf("expected completed batch background job, got %+v", doneJob)
	}
	if aiCalls.Load() != 1 {
		t.Fatalf("expected 1 batched AI call for BatchSize=10, got %d", aiCalls.Load())
	}
	if doneJob.ApplyResult == nil || doneJob.ApplyResult.CreatedSeriesCount != 2 || doneJob.ApplyResult.BoundFilesCount != 2 {
		t.Fatalf("expected 2 created & bound works, got %+v", doneJob.ApplyResult)
	}
}

func TestAIScanAndBrowseUnlimitedFiles(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store failed: %v", err)
	}
	defer func() { _ = st.Close() }()

	svc, err := NewService(st, nil)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	mediaRoot := t.TempDir()
	if _, err := svc.AddRootFolder(mediaRoot, 0, 0); err != nil {
		t.Fatalf("AddRootFolder failed: %v", err)
	}

	const totalVideos = 450
	for i := 1; i <= totalVideos; i++ {
		fp := filepath.Join(mediaRoot, fmt.Sprintf("Long.Running.Anime.E%04d.1080p.mkv", i))
		if err := os.WriteFile(fp, []byte("vid"), 0o644); err != nil {
			t.Fatalf("write file %d failed: %v", i, err)
		}
	}

	// Verify BrowseFileSystem lists all 450 entries (previously truncated at 400)
	browse := svc.BrowseFileSystem(mediaRoot, true, false)
	if len(browse.Entries) != totalVideos {
		t.Fatalf("expected BrowseFileSystem to return all %d entries, got %d", totalVideos, len(browse.Entries))
	}

	// Verify PreviewManualBind discovers all 450 files (previously truncated at 200)
	manualCands, err := svc.PreviewManualBind(model.ManualBindPreviewRequest{
		DirPath:   mediaRoot,
		Recursive: true,
		MediaOnly: true,
	})
	if err != nil {
		t.Fatalf("PreviewManualBind failed: %v", err)
	}
	if len(manualCands) != totalVideos {
		t.Fatalf("expected PreviewManualBind to return all %d candidates, got %d", totalVideos, len(manualCands))
	}

	// Verify AI scan discovers and identifies all 450 files without 400-file truncation
	ai.SetCustomTransport(mockRoundTripper(func(r *http.Request) (*http.Response, error) {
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
		idx := strings.Index(userMsg, "{")
		var parsed struct {
			Files []ai.FilePromptItem `json:"files"`
		}
		if idx >= 0 {
			_ = json.Unmarshal([]byte(userMsg[idx:]), &parsed)
		}
		items := make([]map[string]any, 0, len(parsed.Files))
		for _, f := range parsed.Files {
			items = append(items, map[string]any{
				"idx":           f.Index,
				"ignore":        false,
				"mediaType":     "tv",
				"seriesType":    "anime",
				"title":         "长篇动画",
				"originalTitle": "Long Running Anime",
				"searchQuery":   "长篇动画",
				"year":          2020,
				"seasonNumber":  1,
				"episodeNumber": f.Index + 1,
				"quality":       "WEBDL-1080p",
				"confidence":    "high",
			})
		}
		raw, _ := json.Marshal(map[string]any{"items": items})
		_ = json.NewEncoder(rec).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": string(raw)}}},
		})
		return rec.Result(), nil
	}))
	t.Cleanup(func() { ai.SetCustomTransport(nil) })

	if _, err := svc.UpdateAIConfig(model.AIConfig{
		Enabled:           true,
		Provider:          model.AIProviderOpenAI,
		BaseURL:           "https://ai.test/v1",
		APIKey:            "sk-test",
		Model:             "gpt-4o-mini",
		BatchSize:         80,
		DefaultImportMode: model.ManualBindInPlace,
	}); err != nil {
		t.Fatalf("UpdateAIConfig failed: %v", err)
	}

	preview, _, err := svc.ScanPathsWithAI(context.Background(), model.AIScanRequest{
		Paths:         []string{mediaRoot},
		Recursive:     true,
		SkipBound:     true,
		SkipSamples:   true,
		MatchMetadata: false,
		AutoImport:    false,
	})
	if err != nil {
		t.Fatalf("ScanPathsWithAI failed: %v", err)
	}
	if preview.TotalFilesFound != totalVideos || preview.IdentifiedFiles != totalVideos {
		t.Fatalf("expected all %d files scanned & identified, got found=%d identified=%d", totalVideos, preview.TotalFilesFound, preview.IdentifiedFiles)
	}
	for _, w := range preview.Warnings {
		if strings.Contains(w, "上限") {
			t.Fatalf("unexpected truncation warning: %s", w)
		}
	}
}

func TestAIScanMergeSameTMDBID(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store failed: %v", err)
	}
	defer func() { _ = st.Close() }()

	svc, err := NewService(st, nil)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	mediaRoot := t.TempDir()
	scanRoot := t.TempDir()
	if _, err := svc.AddRootFolder(mediaRoot, 0, 0); err != nil {
		t.Fatalf("AddRootFolder failed: %v", err)
	}

	f1 := filepath.Join(scanRoot, "01_Frieren.E01.mkv")
	f2 := filepath.Join(scanRoot, "02_Sousou.No.Frieren.S01E02.mkv")
	f3 := filepath.Join(scanRoot, "03_Dungeon.Meshi.E01.mkv")
	for _, fp := range []string{f1, f2, f3} {
		if err := os.WriteFile(fp, []byte("vid-payload"), 0o644); err != nil {
			t.Fatalf("write file failed: %v", err)
		}
	}

	ai.SetCustomTransport(mockRoundTripper(func(r *http.Request) (*http.Response, error) {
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
		idx := strings.Index(userMsg, "{")
		var parsed struct {
			Files []ai.FilePromptItem `json:"files"`
		}
		if idx >= 0 {
			_ = json.Unmarshal([]byte(userMsg[idx:]), &parsed)
		}
		items := make([]map[string]any, 0, len(parsed.Files))
		for _, f := range parsed.Files {
			switch {
			case strings.Contains(f.FileName, "01_Frieren"):
				items = append(items, map[string]any{
					"idx": f.Index, "ignore": false, "mediaType": "tv", "seriesType": "anime",
					"title": "Frieren", "originalTitle": "Frieren: Beyond Journey's End",
					"searchQuery": "Frieren", "year": 2023, "seasonNumber": 1, "episodeNumber": 1,
					"quality": "WEBDL-1080p", "confidence": "high",
				})
			case strings.Contains(f.FileName, "02_Sousou"):
				items = append(items, map[string]any{
					"idx": f.Index, "ignore": false, "mediaType": "tv", "seriesType": "anime",
					"title": "Sousou no Frieren", "originalTitle": "Sousou no Frieren",
					"searchQuery": "Sousou no Frieren", "year": 2023, "seasonNumber": 1, "episodeNumber": 2,
					"quality": "WEBDL-1080p", "confidence": "high",
				})
			default:
				items = append(items, map[string]any{
					"idx": f.Index, "ignore": false, "mediaType": "tv", "seriesType": "anime",
					"title": "Dungeon Meshi", "originalTitle": "Delicious in Dungeon",
					"searchQuery": "Dungeon Meshi", "year": 2024, "seasonNumber": 1, "episodeNumber": 1,
					"quality": "WEBDL-1080p", "confidence": "high",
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

	metadata.SetCustomTransport(mockRoundTripper(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Type", "application/json; charset=utf-8")
		switch r.URL.Path {
		case "/search/tv":
			q := strings.ToLower(r.URL.Query().Get("query"))
			if strings.Contains(q, "dungeon") {
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"results": []map[string]any{
						{"id": 210001, "media_type": "tv", "name": "迷宫饭", "original_name": "ダンジョン飯", "first_air_date": "2024-01-04", "genre_ids": []int{16}, "origin_country": []string{"JP"}},
					},
				})
			} else {
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"results": []map[string]any{
						{"id": 209867, "media_type": "tv", "name": "葬送的芙莉莲", "original_name": "葬送のフリーレン", "first_air_date": "2023-09-29", "genre_ids": []int{16}, "origin_country": []string{"JP"}},
					},
				})
			}
		case "/tv/209867":
			_ = json.NewEncoder(rec).Encode(map[string]any{
				"id": 209867, "name": "葬送的芙莉莲", "original_name": "葬送のフリーレン",
				"first_air_date": "2023-09-29", "genres": []map[string]any{{"id": 16, "name": "动画"}},
				"seasons": []map[string]any{{"season_number": 1, "name": "第 1 季", "episode_count": 2}},
			})
		case "/tv/209867/season/1":
			_ = json.NewEncoder(rec).Encode(map[string]any{
				"season_number": 1,
				"episodes": []map[string]any{
					{"episode_number": 1, "season_number": 1, "name": "冒险的终点", "air_date": "2023-09-29"},
					{"episode_number": 2, "season_number": 1, "name": "并不一定要是魔法", "air_date": "2023-10-06"},
				},
			})
		case "/tv/210001":
			_ = json.NewEncoder(rec).Encode(map[string]any{
				"id": 210001, "name": "迷宫饭", "original_name": "ダンジョン飯",
				"first_air_date": "2024-01-04", "genres": []map[string]any{{"id": 16, "name": "动画"}},
				"seasons": []map[string]any{{"season_number": 1, "name": "第 1 季", "episode_count": 1}},
			})
		case "/tv/210001/season/1":
			_ = json.NewEncoder(rec).Encode(map[string]any{
				"season_number": 1,
				"episodes": []map[string]any{
					{"episode_number": 1, "season_number": 1, "name": "火锅", "air_date": "2024-01-04"},
				},
			})
		default:
			_ = json.NewEncoder(rec).Encode(map[string]any{})
		}
		return rec.Result(), nil
	}))
	t.Cleanup(func() { metadata.SetCustomTransport(nil) })

	if _, err := svc.UpdateMetadataConfig(model.MetadataConfig{
		TmdbEnabled:  true,
		TmdbAPIKey:   "mock-key",
		TmdbBaseURL:  "https://tmdb.test",
		PreferSource: model.MetadataSourceTMDB,
	}); err != nil {
		t.Fatalf("UpdateMetadataConfig failed: %v", err)
	}
	if _, err := svc.UpdateAIConfig(model.AIConfig{
		Enabled:           true,
		Provider:          model.AIProviderOpenAI,
		BaseURL:           "https://ai.test/v1",
		APIKey:            "sk-test",
		Model:             "gpt-4o-mini",
		DefaultImportMode: model.ManualBindInPlace,
	}); err != nil {
		t.Fatalf("UpdateAIConfig failed: %v", err)
	}

	// Subcase A: Online metadata lookup merges distinct AI group titles into one TMDB #209867 group
	var events []model.AIScanStreamEvent
	preview, _, err := svc.ScanPathsWithAIStream(context.Background(), model.AIScanRequest{
		Paths:         []string{scanRoot},
		Recursive:     true,
		SkipBound:     true,
		MatchMetadata: true,
		AutoImport:    false,
	}, func(ev model.AIScanStreamEvent) {
		events = append(events, ev)
	})
	if err != nil {
		t.Fatalf("ScanPathsWithAIStream failed: %v", err)
	}
	if len(preview.Groups) != 2 {
		t.Fatalf("expected 2 merged groups (TMDB 209867 & 210001), got %d: %+v", len(preview.Groups), preview.Groups)
	}
	var frierenGrp, dungeonGrp *model.AIScanWorkGroup
	for i := range preview.Groups {
		if preview.Groups[i].MatchedCatalogItem != nil && preview.Groups[i].MatchedCatalogItem.TmdbID == 209867 {
			frierenGrp = &preview.Groups[i]
		} else if preview.Groups[i].MatchedCatalogItem != nil && preview.Groups[i].MatchedCatalogItem.TmdbID == 210001 {
			dungeonGrp = &preview.Groups[i]
		}
	}
	if frierenGrp == nil || len(frierenGrp.Files) != 2 {
		t.Fatalf("expected merged TMDB 209867 group with 2 files, got %+v", frierenGrp)
	}
	if dungeonGrp == nil || len(dungeonGrp.Files) != 1 {
		t.Fatalf("expected separate TMDB 210001 group with 1 file, got %+v", dungeonGrp)
	}
	foundMergedGroupUpdate := false
	for _, ev := range events {
		if ev.Type == "group_updated" && ev.Group != nil && ev.Group.MatchedCatalogItem != nil && ev.Group.MatchedCatalogItem.TmdbID == 209867 && len(ev.Group.Files) == 2 {
			foundMergedGroupUpdate = true
		}
	}
	if !foundMergedGroupUpdate {
		t.Fatalf("expected group_updated event reflecting merged 2-file TMDB #209867 group")
	}

	// Subcase B: Offline scan (MatchMetadata=false) with NFO <tmdbid> merges distinct AI titles too
	nfoDir := t.TempDir()
	nf1 := filepath.Join(nfoDir, "01_AliasA.E01.mkv")
	nf2 := filepath.Join(nfoDir, "02_AliasB.E02.mkv")
	for _, fp := range []string{nf1, nf2} {
		if err := os.WriteFile(fp, []byte("vid"), 0o644); err != nil {
			t.Fatalf("write file failed: %v", err)
		}
		nfoPath := strings.TrimSuffix(fp, filepath.Ext(fp)) + ".nfo"
		if err := os.WriteFile(nfoPath, []byte(`<tvshow><tmdbid>209867</tmdbid><title>葬送的芙莉莲</title></tvshow>`), 0o644); err != nil {
			t.Fatalf("write nfo failed: %v", err)
		}
	}
	nfoPreview, _, err := svc.ScanPathsWithAI(context.Background(), model.AIScanRequest{
		Paths:         []string{nfoDir},
		Recursive:     true,
		SkipBound:     true,
		MatchMetadata: false,
		AutoImport:    false,
	})
	if err != nil {
		t.Fatalf("offline NFO scan failed: %v", err)
	}
	if len(nfoPreview.Groups) != 1 || len(nfoPreview.Groups[0].Files) != 2 {
		t.Fatalf("expected NFO <tmdbid> scan to merge into 1 group of 2 files, got %+v", nfoPreview.Groups)
	}

	// Verify ApplyAIScan merges two groups pointing to the same TMDB work without double-counting
	applyRes, err := svc.ApplyAIScan(context.Background(), model.AIScanApplyRequest{
		ImportMode: model.ManualBindInPlace,
		Groups: []model.AIScanApplyGroup{
			{
				Title:       "Frieren Part A",
				MediaType:   "tv",
				SeriesType:  model.SeriesAnime,
				RootFolder:  mediaRoot,
				CatalogItem: &model.CatalogSeriesItem{Title: "葬送的芙莉莲", TmdbID: 209867, MediaType: "tv", SeriesType: model.SeriesAnime},
				Files: []model.AIScanApplyFile{
					{
						FilePath:      frierenGrp.Files[0].FilePath,
						SeasonNumber:  frierenGrp.Files[0].SeasonNumber,
						EpisodeNumber: frierenGrp.Files[0].EpisodeNumber,
						Quality:       frierenGrp.Files[0].Quality,
					},
				},
			},
			{
				Title:       "Frieren Part B",
				MediaType:   "tv",
				SeriesType:  model.SeriesAnime,
				RootFolder:  mediaRoot,
				CatalogItem: &model.CatalogSeriesItem{Title: "葬送的芙莉莲", TmdbID: 209867, MediaType: "tv", SeriesType: model.SeriesAnime},
				Files: []model.AIScanApplyFile{
					{
						FilePath:      frierenGrp.Files[1].FilePath,
						SeasonNumber:  frierenGrp.Files[1].SeasonNumber,
						EpisodeNumber: frierenGrp.Files[1].EpisodeNumber,
						Quality:       frierenGrp.Files[1].Quality,
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("ApplyAIScan failed: %v", err)
	}
	if applyRes.CreatedSeriesCount != 1 || applyRes.UpdatedSeriesCount != 0 || applyRes.BoundFilesCount != 2 || len(applyRes.Groups) != 1 || applyRes.Groups[0].BoundCount != 2 {
		t.Fatalf("unexpected ApplyAIScan merged outcome: %+v", applyRes)
	}

	// Subcase C: Existing library series matched by title (group 1 skips TMDB lookup) + second alias resolved via TMDB (#209867) must still merge
	aliasDir := t.TempDir()
	a1 := filepath.Join(aliasDir, "01_Zh.Title.S01E01.mkv")
	a2 := filepath.Join(aliasDir, "02_En.Alias.S01E02.mkv")
	for _, fp := range []string{a1, a2} {
		if err := os.WriteFile(fp, []byte("vid"), 0o644); err != nil {
			t.Fatalf("write alias file failed: %v", err)
		}
	}
	// Make S01E01/E02 missing on the newly created TMDB #209867 series by testing on a second existing series (#210001)
	serExisting, _, err := svc.AddSeries(AddSeriesInput{
		CatalogItem: model.CatalogSeriesItem{
			Title:             "迷宫饭",
			TmdbID:            210001,
			Year:              2024,
			MediaType:         "tv",
			SeriesType:        model.SeriesAnime,
			SeasonsCount:      1,
			EpisodesPerSeason: 2,
		},
		RootFolder:      mediaRoot,
		MonitorStrategy: model.MonitorAll,
	})
	if err != nil {
		t.Fatalf("AddSeries(#210001) failed: %v", err)
	}
	if _, err := svc.ManualBindFiles(model.ManualBindRequest{
		Mode: model.ManualBindInPlace,
		Items: []model.ManualBindItemInput{
			{FilePath: f3, SeriesID: serExisting.ID, EpisodeID: serExisting.Seasons[0].Episodes[0].ID},
		},
	}); err != nil {
		t.Fatalf("ManualBindFiles(#210001) failed: %v", err)
	}
	// Override AI transport briefly for aliasDir: 01 -> Chinese title "迷宫饭" E02, 02 -> "Delicious in Dungeon" E01 (skipped or merged)
	ai.SetCustomTransport(mockRoundTripper(func(r *http.Request) (*http.Response, error) {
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
		idx := strings.Index(userMsg, "{")
		var parsed struct {
			Files []ai.FilePromptItem `json:"files"`
		}
		if idx >= 0 {
			_ = json.Unmarshal([]byte(userMsg[idx:]), &parsed)
		}
		items := make([]map[string]any, 0, len(parsed.Files))
		for _, f := range parsed.Files {
			if strings.Contains(f.FileName, "01_Zh") {
				items = append(items, map[string]any{
					"idx": f.Index, "ignore": false, "mediaType": "tv", "seriesType": "anime",
					"title": "迷宫饭", "searchQuery": "迷宫饭", "year": 2024,
					"seasonNumber": 1, "episodeNumber": 2, "quality": "WEBDL-1080p", "confidence": "high",
				})
			} else {
				items = append(items, map[string]any{
					"idx": f.Index, "ignore": false, "mediaType": "tv", "seriesType": "anime",
					"title": "Dungeon Meshi", "searchQuery": "Dungeon Meshi", "year": 2024,
					"seasonNumber": 1, "episodeNumber": 3, "quality": "WEBDL-1080p", "confidence": "high",
				})
			}
		}
		raw, _ := json.Marshal(map[string]any{"items": items})
		_ = json.NewEncoder(rec).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": string(raw)}}},
		})
		return rec.Result(), nil
	}))
	existingMergePrev, _, err := svc.ScanPathsWithAI(context.Background(), model.AIScanRequest{
		Paths:         []string{aliasDir},
		Recursive:     true,
		SkipBound:     true,
		MatchMetadata: true,
		AutoImport:    false,
	})
	if err != nil {
		t.Fatalf("ScanPathsWithAI existing alias merge failed: %v", err)
	}
	if len(existingMergePrev.Groups) != 1 || existingMergePrev.Groups[0].ExistingSeriesID != serExisting.ID || len(existingMergePrev.Groups[0].Files) != 2 {
		t.Fatalf("expected existing library group + TMDB alias group to merge into 1 group of 2 files, got %+v", existingMergePrev.Groups)
	}
}

func TestAIScanAutoSkipAlreadyInLibrary(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store failed: %v", err)
	}
	defer func() { _ = st.Close() }()

	svc, err := NewService(st, nil)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	baseTmp := t.TempDir()
	libraryDir := filepath.Join(baseTmp, "library")
	scanDir := filepath.Join(baseTmp, "downloads")
	for _, d := range []string{libraryDir, scanDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir failed: %v", err)
		}
	}
	if _, err := svc.AddRootFolder(libraryDir, 0, 0); err != nil {
		t.Fatalf("AddRootFolder failed: %v", err)
	}

	libTVEp1 := filepath.Join(libraryDir, "Frieren.S01E01.mkv")
	libMovie := filepath.Join(libraryDir, "WanderingEarth2.mkv")
	for _, fp := range []string{libTVEp1, libMovie} {
		if err := os.WriteFile(fp, []byte(strings.Repeat("lib-", 256)), 0o644); err != nil {
			t.Fatalf("write lib file failed: %v", err)
		}
	}

	// Add existing TV series (Title intentionally Chinese-only so TMDB match is what links English AI titles; S01E01 downloaded, S01E02 missing)
	serTV, _, err := svc.AddSeries(AddSeriesInput{
		CatalogItem: model.CatalogSeriesItem{
			Title:             "葬送的芙莉莲",
			TmdbID:            209867,
			Year:              2023,
			MediaType:         "tv",
			SeriesType:        model.SeriesAnime,
			SeasonsCount:      1,
			EpisodesPerSeason: 2,
		},
		RootFolder:      libraryDir,
		MonitorStrategy: model.MonitorAll,
	})
	if err != nil {
		t.Fatalf("AddSeries(TV) failed: %v", err)
	}
	if _, err := svc.ManualBindFiles(model.ManualBindRequest{
		Mode: model.ManualBindInPlace,
		Items: []model.ManualBindItemInput{
			{FilePath: libTVEp1, SeriesID: serTV.ID, EpisodeID: serTV.Seasons[0].Episodes[0].ID},
		},
	}); err != nil {
		t.Fatalf("ManualBindFiles(TV) failed: %v", err)
	}

	serMovie, _, err := svc.AddSeries(AddSeriesInput{
		CatalogItem: model.CatalogSeriesItem{
			Title:             "流浪地球2",
			TmdbID:            842675,
			Year:              2023,
			MediaType:         "movie",
			SeriesType:        model.SeriesStandard,
			SeasonsCount:      1,
			EpisodesPerSeason: 1,
		},
		RootFolder:      libraryDir,
		MonitorStrategy: model.MonitorAll,
	})
	if err != nil {
		t.Fatalf("AddSeries(Movie) failed: %v", err)
	}
	if _, err := svc.ManualBindFiles(model.ManualBindRequest{
		Mode: model.ManualBindInPlace,
		Items: []model.ManualBindItemInput{
			{FilePath: libMovie, SeriesID: serMovie.ID, EpisodeID: serMovie.Seasons[0].Episodes[0].ID},
		},
	}); err != nil {
		t.Fatalf("ManualBindFiles(Movie) failed: %v", err)
	}

	// Scan directory files:
	// 1. Hardlink to libTVEp1 -> must be skipped pre-AI via dev/ino match
	// 2. Duplicate copy of Frieren S01E01 -> matched to serTV via TMDB #209867 -> auto-skipped & group pruned
	// 3. New Frieren S01E02 (missing in serTV) -> restored cached serTV match, kept in group
	// 4. Duplicate copy of Wandering Earth II movie -> matched to serMovie via TMDB #842675 -> auto-skipped & group pruned
	hardlinkEp1 := filepath.Join(scanDir, "01_hardlink.Frieren.S01E01.mkv")
	if err := os.Link(libTVEp1, hardlinkEp1); err != nil {
		t.Fatalf("os.Link hardlink failed: %v", err)
	}
	dupTVEp1 := filepath.Join(scanDir, "02_Frieren.Dup.S01E01.mkv")
	newTVEp2 := filepath.Join(scanDir, "03_Frieren.New.S01E02.mkv")
	dupMovie := filepath.Join(scanDir, "04_Wandering.Earth.II.mkv")
	for _, fp := range []string{dupTVEp1, newTVEp2, dupMovie} {
		if err := os.WriteFile(fp, []byte("separate-copy-payload"), 0o644); err != nil {
			t.Fatalf("write scan file failed: %v", err)
		}
	}

	aiCalledFiles := make(map[string]bool)
	ai.SetCustomTransport(mockRoundTripper(func(r *http.Request) (*http.Response, error) {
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
		idx := strings.Index(userMsg, "{")
		var parsed struct {
			Files []ai.FilePromptItem `json:"files"`
		}
		if idx >= 0 {
			_ = json.Unmarshal([]byte(userMsg[idx:]), &parsed)
		}
		items := make([]map[string]any, 0, len(parsed.Files))
		for _, f := range parsed.Files {
			aiCalledFiles[f.FileName] = true
			switch {
			case strings.Contains(f.FileName, "S01E01"):
				items = append(items, map[string]any{
					"idx": f.Index, "ignore": false, "mediaType": "tv", "seriesType": "anime",
					"title": "Frieren", "originalTitle": "Frieren: Beyond Journey's End",
					"searchQuery": "Frieren", "year": 2023, "seasonNumber": 1, "episodeNumber": 1,
					"quality": "WEBDL-1080p", "confidence": "high",
				})
			case strings.Contains(f.FileName, "S01E02"):
				items = append(items, map[string]any{
					"idx": f.Index, "ignore": false, "mediaType": "tv", "seriesType": "anime",
					"title": "Frieren", "originalTitle": "Frieren: Beyond Journey's End",
					"searchQuery": "Frieren", "year": 2023, "seasonNumber": 1, "episodeNumber": 2,
					"quality": "WEBDL-1080p", "confidence": "high",
				})
			default:
				items = append(items, map[string]any{
					"idx": f.Index, "ignore": false, "mediaType": "movie", "seriesType": "movie",
					"title": "The Wandering Earth II", "originalTitle": "The Wandering Earth II",
					"searchQuery": "The Wandering Earth II", "year": 2023, "seasonNumber": 1, "episodeNumber": 1,
					"quality": "Bluray-2160p", "confidence": "high",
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

	tmdbTVSearchCount := 0
	metadata.SetCustomTransport(mockRoundTripper(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Type", "application/json; charset=utf-8")
		switch r.URL.Path {
		case "/search/tv":
			tmdbTVSearchCount++
			_ = json.NewEncoder(rec).Encode(map[string]any{
				"results": []map[string]any{
					{"id": 209867, "media_type": "tv", "name": "葬送的芙莉莲", "original_name": "葬送のフリーレン", "first_air_date": "2023-09-29", "genre_ids": []int{16}, "origin_country": []string{"JP"}},
				},
			})
		case "/tv/209867":
			_ = json.NewEncoder(rec).Encode(map[string]any{
				"id": 209867, "name": "葬送的芙莉莲", "original_name": "葬送のフリーレン", "first_air_date": "2023-09-29",
			})
		case "/search/movie":
			_ = json.NewEncoder(rec).Encode(map[string]any{
				"results": []map[string]any{
					{"id": 842675, "media_type": "movie", "title": "流浪地球2", "original_title": "流浪地球2", "release_date": "2023-01-22", "genre_ids": []int{878}},
				},
			})
		case "/movie/842675":
			_ = json.NewEncoder(rec).Encode(map[string]any{
				"id": 842675, "title": "流浪地球2", "original_title": "流浪地球2", "release_date": "2023-01-22",
			})
		default:
			_ = json.NewEncoder(rec).Encode(map[string]any{})
		}
		return rec.Result(), nil
	}))
	t.Cleanup(func() { metadata.SetCustomTransport(nil) })

	if _, err := svc.UpdateMetadataConfig(model.MetadataConfig{
		TmdbEnabled:  true,
		TmdbAPIKey:   "mock-key",
		TmdbBaseURL:  "https://tmdb.test",
		PreferSource: model.MetadataSourceTMDB,
	}); err != nil {
		t.Fatalf("UpdateMetadataConfig failed: %v", err)
	}
	if _, err := svc.UpdateAIConfig(model.AIConfig{
		Enabled:           true,
		Provider:          model.AIProviderOpenAI,
		BaseURL:           "https://ai.test/v1",
		APIKey:            "sk-test",
		Model:             "gpt-4o-mini",
		DefaultImportMode: model.ManualBindInPlace,
	}); err != nil {
		t.Fatalf("UpdateAIConfig failed: %v", err)
	}

	var events []model.AIScanStreamEvent
	preview, _, err := svc.ScanPathsWithAIStream(context.Background(), model.AIScanRequest{
		Paths:         []string{scanDir},
		Recursive:     true,
		SkipBound:     true,
		MatchMetadata: true,
		AutoImport:    false,
	}, func(ev model.AIScanStreamEvent) {
		events = append(events, ev)
	})
	if err != nil {
		t.Fatalf("ScanPathsWithAIStream failed: %v", err)
	}

	if aiCalledFiles["01_hardlink.Frieren.S01E01.mkv"] {
		t.Fatalf("expected hardlink-identical library file to be skipped BEFORE AI invocation")
	}
	if preview.TotalFilesFound != 4 {
		t.Fatalf("expected 4 total files found, got %d", preview.TotalFilesFound)
	}
	if preview.SkippedBoundFiles != 3 {
		t.Fatalf("expected 3 skipped library files (1 hardlink + 1 dup TV ep + 1 dup movie), got %d", preview.SkippedBoundFiles)
	}
	if preview.IdentifiedFiles != 1 {
		t.Fatalf("expected 1 remaining non-duplicate file identified (S01E02), got %d", preview.IdentifiedFiles)
	}
	if len(preview.Groups) != 1 || preview.Groups[0].ExistingSeriesID != serTV.ID || len(preview.Groups[0].Files) != 1 || preview.Groups[0].Files[0].EpisodeNumber != 2 {
		t.Fatalf("expected only S01E02 bound to serTV, got %+v", preview.Groups)
	}
	if tmdbTVSearchCount != 1 {
		t.Fatalf("expected TMDB TV search to run once and be cached across pruned/restored group, got %d", tmdbTVSearchCount)
	}

	skippedEvents := 0
	for _, ev := range events {
		if ev.Type == "file_skipped_bound" {
			skippedEvents++
		}
	}
	if skippedEvents != 2 {
		t.Fatalf("expected 2 post-AI file_skipped_bound events, got %d", skippedEvents)
	}

	// Verify SkipBound=false disables both pre-AI hardlink skip and post-AI library skip
	previewAll, _, err := svc.ScanPathsWithAI(context.Background(), model.AIScanRequest{
		Paths:         []string{scanDir},
		Recursive:     true,
		SkipBound:     false,
		MatchMetadata: true,
		AutoImport:    false,
	})
	if err != nil {
		t.Fatalf("ScanPathsWithAI(SkipBound=false) failed: %v", err)
	}
	if previewAll.SkippedBoundFiles != 0 || previewAll.IdentifiedFiles != 4 || len(previewAll.Groups) != 2 {
		t.Fatalf("expected all 4 files in 2 groups when SkipBound=false, got skipped=%d identified=%d groups=%d",
			previewAll.SkippedBoundFiles, previewAll.IdentifiedFiles, len(previewAll.Groups))
	}

	// Verify background scan job records Status="skipped" feed entries for file_skipped_bound
	bgJob, err := svc.StartBackgroundAIScan(model.AIScanRequest{
		Paths:         []string{scanDir},
		Recursive:     true,
		SkipBound:     true,
		MatchMetadata: true,
		AutoImport:    false,
	}, "background")
	if err != nil {
		t.Fatalf("StartBackgroundAIScan failed: %v", err)
	}
	deadline := time.Now().Add(4 * time.Second)
	var doneBG *model.AIScanJob
	for time.Now().Before(deadline) {
		cur := svc.GetBackgroundAIScanJob()
		if cur != nil && cur.ID == bgJob.ID && cur.Status != model.AIScanJobRunning {
			doneBG = cur
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if doneBG == nil || doneBG.Status != model.AIScanJobCompleted || doneBG.Preview == nil {
		t.Fatalf("expected completed background job, got %+v", doneBG)
	}
	if doneBG.Preview.SkippedBoundFiles != 3 || doneBG.Preview.IdentifiedFiles != 1 || len(doneBG.Preview.Groups) != 1 {
		t.Fatalf("unexpected background preview counts: %+v", doneBG.Preview)
	}
	skippedFeedEntries := 0
	for _, entry := range doneBG.Feed {
		if entry.Status == "skipped" {
			skippedFeedEntries++
		}
	}
	if skippedFeedEntries != 2 {
		t.Fatalf("expected 2 skipped feed entries in background job, got %d (feed=%+v)", skippedFeedEntries, doneBG.Feed)
	}
}

func TestAIScanAnimeVsLiveActionAndRematchPreservesBoundFiles(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store failed: %v", err)
	}
	defer func() { _ = st.Close() }()

	svc, err := NewService(st, nil)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	mediaRoot := t.TempDir()
	if _, err := svc.AddRootFolder(mediaRoot, 0, 0); err != nil {
		t.Fatalf("AddRootFolder failed: %v", err)
	}

	downloadsDir := t.TempDir()
	ep1File := filepath.Join(downloadsDir, "[Gu漫] 全职高手 S01E01 1080p.mkv")
	ep2File := filepath.Join(mediaRoot, "[Gu漫] 全职高手 S01E02 1080p.mkv")
	for _, fp := range []string{ep1File, ep2File} {
		if err := os.WriteFile(fp, []byte(strings.Repeat("qz-", 256)), 0o644); err != nil {
			t.Fatalf("write file failed: %v", err)
		}
	}

	makeEps := func(season, count int, prefix, airDate string) []map[string]any {
		eps := make([]map[string]any, 0, count)
		for i := 1; i <= count; i++ {
			eps = append(eps, map[string]any{
				"episode_number": i,
				"season_number":  season,
				"name":           fmt.Sprintf("%s 第%d集", prefix, i),
				"air_date":       airDate,
			})
		}
		return eps
	}

	metadata.SetCustomTransport(mockRoundTripper(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Type", "application/json; charset=utf-8")
		switch r.URL.Path {
		case "/search/tv", "/search/multi":
			// 2019 40-episode live-action returned FIRST, 2017 anime returned SECOND
			_ = json.NewEncoder(rec).Encode(map[string]any{
				"results": []map[string]any{
					{
						"id": 91438, "media_type": "tv", "name": "全职高手", "original_name": "The King's Avatar",
						"first_air_date": "2019-07-24", "genre_ids": []int{18, 10759}, "origin_country": []string{"CN"},
					},
					{
						"id": 71225, "media_type": "tv", "name": "全职高手", "original_name": "全职高手",
						"first_air_date": "2017-04-07", "genre_ids": []int{16, 10759}, "origin_country": []string{"CN"},
					},
				},
			})
		case "/tv/91438":
			_ = json.NewEncoder(rec).Encode(map[string]any{
				"id": 91438, "name": "全职高手", "original_name": "The King's Avatar",
				"first_air_date": "2019-07-24", "genres": []map[string]any{{"id": 18, "name": "剧情"}},
				"seasons": []map[string]any{{"season_number": 1, "name": "第 1 季", "episode_count": 40}},
			})
		case "/tv/91438/season/1":
			_ = json.NewEncoder(rec).Encode(map[string]any{"season_number": 1, "episodes": makeEps(1, 40, "真人版", "2019-07-24")})
		case "/tv/71225":
			_ = json.NewEncoder(rec).Encode(map[string]any{
				"id": 71225, "name": "全职高手", "original_name": "全职高手",
				"first_air_date": "2017-04-07", "genres": []map[string]any{{"id": 16, "name": "动画"}},
				"seasons": []map[string]any{
					{"season_number": 1, "name": "第 1 季", "episode_count": 12},
					{"season_number": 2, "name": "第 2 季", "episode_count": 12},
				},
			})
		case "/tv/71225/season/1":
			_ = json.NewEncoder(rec).Encode(map[string]any{"season_number": 1, "episodes": makeEps(1, 12, "动画S1", "2017-04-07")})
		case "/tv/71225/season/2":
			_ = json.NewEncoder(rec).Encode(map[string]any{"season_number": 2, "episodes": makeEps(2, 12, "动画S2", "2020-09-25")})
		default:
			_ = json.NewEncoder(rec).Encode(map[string]any{})
		}
		return rec.Result(), nil
	}))
	t.Cleanup(func() { metadata.SetCustomTransport(nil) })

	if _, err := svc.UpdateMetadataConfig(model.MetadataConfig{
		TmdbEnabled:  true,
		TmdbAPIKey:   "mock-key",
		TmdbBaseURL:  "https://tmdb.test",
		PreferSource: model.MetadataSourceTMDB,
	}); err != nil {
		t.Fatalf("UpdateMetadataConfig failed: %v", err)
	}

	// Part A: Suppose a 40-episode wrong match exists and S01E01 already has a bound local file
	wrongSer, _, err := svc.AddSeries(AddSeriesInput{
		CatalogItem: model.CatalogSeriesItem{
			Title:      "全职高手",
			TmdbID:     91438,
			Year:       2019,
			MediaType:  "tv",
			SeriesType: model.SeriesStandard,
			Source:     model.MetadataSourceTMDB,
		},
		RootFolder:      mediaRoot,
		MonitorStrategy: model.MonitorAll,
	})
	if err != nil {
		t.Fatalf("AddSeries wrong 40-ep failed: %v", err)
	}
	if len(wrongSer.Seasons) != 1 || len(wrongSer.Seasons[0].Episodes) != 40 {
		t.Fatalf("expected 40 episodes before rematch, got %d", len(wrongSer.Seasons[0].Episodes))
	}
	if _, err := svc.ManualBindFiles(model.ManualBindRequest{
		Mode: model.ManualBindInPlace,
		Items: []model.ManualBindItemInput{
			{FilePath: ep1File, SeriesID: wrongSer.ID, EpisodeID: wrongSer.Seasons[0].Episodes[0].ID},
		},
	}); err != nil {
		t.Fatalf("ManualBindFiles failed: %v", err)
	}

	// Re-match to anime #71225 -> Season 1 shrinks from 40 to 12 episodes, Season 2 (12 eps) is added, and S01E01 keeps its bound file
	fixedSer, _, err := svc.MatchSeriesMetadata(context.Background(), wrongSer.ID, model.CatalogSeriesItem{
		Source:    model.MetadataSourceTMDB,
		MediaType: "tv",
		TmdbID:    71225,
	}, false)
	if err != nil {
		t.Fatalf("MatchSeriesMetadata failed: %v", err)
	}
	if len(fixedSer.Seasons) != 2 || len(fixedSer.Seasons[0].Episodes) != 12 || len(fixedSer.Seasons[1].Episodes) != 12 {
		t.Fatalf("expected S1=12 eps and S2=12 eps after rematch, got seasons=%+v", fixedSer.Seasons)
	}
	if fixedSer.Seasons[0].Episodes[0].Status != model.EpisodeDownloaded || fixedSer.Seasons[0].Episodes[0].FilePath != ep1File {
		t.Fatalf("expected bound S01E01 file preserved after rematch, got %+v", fixedSer.Seasons[0].Episodes[0])
	}

	// Part B: Verify AI scan on Season 2 (2020) anime file scores anime #71225 above 2019 live-action #91438
	ai.SetCustomTransport(mockRoundTripper(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Type", "application/json")
		raw, _ := json.Marshal(map[string]any{
			"items": []map[string]any{
				{
					"idx": 0, "ignore": false, "mediaType": "tv", "seriesType": "anime",
					"title": "全职高手", "originalTitle": "The King's Avatar", "searchQuery": "全职高手",
					"year": 2020, "seasonNumber": 2, "episodeNumber": 1, "quality": "WEBDL-1080p", "confidence": "high",
				},
			},
		})
		_ = json.NewEncoder(rec).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": string(raw)}}},
		})
		return rec.Result(), nil
	}))
	t.Cleanup(func() { ai.SetCustomTransport(nil) })

	if _, err := svc.UpdateAIConfig(model.AIConfig{
		Enabled:           true,
		Provider:          model.AIProviderOpenAI,
		BaseURL:           "https://ai.test/v1",
		APIKey:            "sk-test",
		Model:             "gpt-4o-mini",
		DefaultImportMode: model.ManualBindInPlace,
	}); err != nil {
		t.Fatalf("UpdateAIConfig failed: %v", err)
	}

	freshStore, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open fresh store failed: %v", err)
	}
	defer func() { _ = freshStore.Close() }()
	freshSvc, err := NewService(freshStore, nil)
	if err != nil {
		t.Fatalf("NewService fresh failed: %v", err)
	}
	_, _ = freshSvc.UpdateMetadataConfig(model.MetadataConfig{
		TmdbEnabled:  true,
		TmdbAPIKey:   "mock-key",
		TmdbBaseURL:  "https://tmdb.test",
		PreferSource: model.MetadataSourceTMDB,
	})
	_, _ = freshSvc.UpdateAIConfig(model.AIConfig{
		Enabled:           true,
		Provider:          model.AIProviderOpenAI,
		BaseURL:           "https://ai.test/v1",
		APIKey:            "sk-test",
		Model:             "gpt-4o-mini",
		DefaultImportMode: model.ManualBindInPlace,
	})
	scanOnlyDir := t.TempDir()
	s2Copy := filepath.Join(scanOnlyDir, "The.Kings.Avatar.2020.S02E01.1080p.mkv")
	if err := os.WriteFile(s2Copy, []byte("vid"), 0o644); err != nil {
		t.Fatalf("write s2Copy failed: %v", err)
	}
	prev, _, err := freshSvc.ScanPathsWithAI(context.Background(), model.AIScanRequest{
		Paths:         []string{scanOnlyDir},
		Recursive:     true,
		SkipBound:     true,
		MatchMetadata: true,
		AutoImport:    false,
	})
	if err != nil {
		t.Fatalf("ScanPathsWithAI failed: %v", err)
	}
	if len(prev.Groups) != 1 || prev.Groups[0].MatchedCatalogItem == nil || prev.Groups[0].MatchedCatalogItem.TmdbID != 71225 {
		t.Fatalf("expected AI scan to select anime TMDB #71225 instead of 40-ep live-action #91438, got %+v", prev.Groups)
	}
}
