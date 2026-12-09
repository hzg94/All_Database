package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jumai/internal/ai"
	"jumai/internal/metadata"
	"jumai/internal/model"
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
				"genres": []map[string]any{{"id": 16, "name": "动画"}},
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
