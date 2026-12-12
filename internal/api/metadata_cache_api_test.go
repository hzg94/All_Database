package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"jumai/internal/engine"
	"jumai/internal/metadata"
	"jumai/internal/model"
	"jumai/internal/sse"
	"jumai/internal/store"
)

func TestMetadataCacheAPIEndToEnd(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	hub := sse.NewHub()
	svc, err := engine.NewService(st, hub)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	srv := NewServer(svc, hub, "", t.TempDir())

	// Setup admin + viewer accounts
	recSetup := doReq(t, srv, http.MethodPost, "/api/v3/auth/setup", "", "", map[string]any{
		"username":        "cacheadmin",
		"displayName":     "缓存管理员",
		"email":           "cache@jumai.local",
		"password":        "jumai2026",
		"confirmPassword": "jumai2026",
	})
	if recSetup.Code != http.StatusOK {
		t.Fatalf("setup failed: %s", recSetup.Body.String())
	}
	var adminAuth struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(recSetup.Body).Decode(&adminAuth)

	recMember := doReq(t, srv, http.MethodPost, "/api/v3/members", adminAuth.Token, "", map[string]any{
		"username":    "viewer01",
		"displayName": "只读成员",
		"email":       "viewer@jumai.local",
		"role":        "viewer",
		"password":    "jumai2026",
	})
	if recMember.Code != http.StatusOK && recMember.Code != http.StatusCreated {
		t.Fatalf("create viewer failed (%d): %s", recMember.Code, recMember.Body.String())
	}
	recLogin := doReq(t, srv, http.MethodPost, "/api/v3/auth/login", "", "", map[string]any{
		"identifier": "viewer01",
		"password":   "jumai2026",
	})
	var viewerAuth struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(recLogin.Body).Decode(&viewerAuth)

	var tmdbHits atomic.Int32
	var doubanHits atomic.Int32
	var imgHits atomic.Int32

	const (
		tmdbBase   = "https://mock-tmdb.test"
		doubanBase = "https://mock-douban.test"
		imgBase    = "https://mock-img.test"
	)

	metadata.SetCustomTransport(mockMetaTransport(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		switch strings.ToLower(r.URL.Hostname()) {
		case "mock-img.test":
			imgHits.Add(1)
			rec.Header().Set("Content-Type", "image/jpeg")
			_, _ = rec.Write([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F'})
			return rec.Result(), nil

		case "mock-tmdb.test":
			tmdbHits.Add(1)
			rec.Header().Set("Content-Type", "application/json; charset=utf-8")
			switch r.URL.Path {
			case "/search/multi":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"results": []map[string]any{
						{
							"id":             209867,
							"media_type":     "tv",
							"name":           "葬送的芙莉莲",
							"original_name":  "葬送のフリーレン",
							"first_air_date": "2023-09-29",
							"poster_path":    "/frieren_poster.jpg",
							"backdrop_path":  "/frieren_bg.jpg",
							"vote_average":   8.9,
							"vote_count":     1400,
							"genre_ids":      []int{16, 10765},
							"origin_country": []string{"JP"},
						},
					},
				})
			case "/tv/209867":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"id":                 209867,
					"name":               "葬送的芙莉莲",
					"original_name":      "葬送のフリーレン",
					"first_air_date":     "2023-09-29",
					"status":             "Returning Series",
					"poster_path":        "/frieren_poster.jpg",
					"backdrop_path":      "/frieren_bg.jpg",
					"overview":           "精灵魔法使芙莉莲的旅程。",
					"vote_average":       8.9,
					"vote_count":         1400,
					"episode_run_time":   []int{24},
					"number_of_seasons":  1,
					"number_of_episodes": 1,
					"origin_country":     []string{"JP"},
					"genres":             []map[string]any{{"id": 16, "name": "动画"}},
					"external_ids":       map[string]any{"imdb_id": "tt22248376"},
					"seasons":            []map[string]any{{"season_number": 1, "name": "第 1 季", "episode_count": 1, "air_date": "2023-09-29"}},
				})
			case "/tv/209867/season/1":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"season_number": 1,
					"name":          "第 1 季",
					"episodes": []map[string]any{
						{"episode_number": 1, "season_number": 1, "name": "冒险的终点", "air_date": "2023-09-29", "vote_average": 9.1},
					},
				})
			default:
				http.NotFound(rec, r)
			}
			return rec.Result(), nil

		case "mock-douban.test":
			doubanHits.Add(1)
			rec.Header().Set("Content-Type", "application/json; charset=utf-8")
			switch r.URL.Path {
			case "/search":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"subjects": map[string]any{
						"items": []map[string]any{
							{
								"target_id":   "36092613",
								"target_type": "tv",
								"target": map[string]any{
									"id":            "36092613",
									"title":         "葬送的芙莉莲",
									"year":          "2023",
									"cover_url":     imgBase + "/frieren_douban.jpg",
									"card_subtitle": "2023 / 日本 / 动画 奇幻",
									"rating":        map[string]any{"value": 9.5, "count": 210000},
								},
							},
						},
					},
				})
			case "/j/subject_suggest":
				_ = json.NewEncoder(rec).Encode([]map[string]any{})
			case "/tv/36092613":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"id":             "36092613",
					"title":          "葬送的芙莉莲",
					"original_title": "葬送のフリーレン",
					"year":           "2023",
					"type":           "tv",
					"intro":          "豆瓣中文简介。",
					"episodes_count": 28,
					"genres":         []string{"动画", "奇幻"},
					"countries":      []string{"日本"},
					"pic":            map[string]any{"large": imgBase + "/frieren_douban.jpg"},
					"rating":         map[string]any{"value": 9.5, "count": 210000},
				})
			default:
				http.NotFound(rec, r)
			}
			return rec.Result(), nil
		}
		http.NotFound(rec, r)
		return rec.Result(), nil
	}))
	t.Cleanup(func() { metadata.SetCustomTransport(nil) })

	// 1. Save MetadataConfig with explicit cache policy
	metaCfg := model.MetadataConfig{
		PreferSource:      model.MetadataSourceHybrid,
		TmdbEnabled:       true,
		TmdbAPIKey:        "demo-tmdb-key",
		TmdbBaseURL:       tmdbBase,
		TmdbImageBaseURL:  imgBase,
		TmdbLanguage:      "zh-CN",
		DoubanEnabled:     true,
		DoubanBaseURL:     doubanBase,
		DoubanMobileURL:   doubanBase,
		EnableImageProxy:  true,
		CacheEnabled:      store.BoolPtr(true),
		CacheTTLHours:     12,
		ImageCacheTTLDays: 14,
		CacheMaxSizeMB:    256,
	}
	recCfg := doReq(t, srv, http.MethodPut, "/api/v3/settings/metadata", adminAuth.Token, "", metaCfg)
	if recCfg.Code != http.StatusOK {
		t.Fatalf("PUT /api/v3/settings/metadata failed: %d %s", recCfg.Code, recCfg.Body.String())
	}

	// 2. Search cold -> cacheHit=false; Search warm -> cacheHit=true; Search ?refresh=true -> cacheHit=false
	recS1 := doReq(t, srv, http.MethodGet, "/api/v3/metadata/search?q="+url.QueryEscape("葬送的芙莉莲")+"&source=hybrid", adminAuth.Token, "", nil)
	if recS1.Code != http.StatusOK {
		t.Fatalf("search 1 failed: %s", recS1.Body.String())
	}
	var s1 struct {
		Result struct {
			Items    []model.CatalogSeriesItem `json:"items"`
			CacheHit bool                      `json:"cacheHit"`
		} `json:"result"`
	}
	_ = json.NewDecoder(recS1.Body).Decode(&s1)
	if s1.Result.CacheHit || len(s1.Result.Items) == 0 {
		t.Fatalf("expected cold search cacheHit=false with items, got %+v", s1.Result)
	}

	tmdbBefore := tmdbHits.Load()
	doubanBefore := doubanHits.Load()
	recS2 := doReq(t, srv, http.MethodGet, "/api/v3/metadata/search?q="+url.QueryEscape("葬送的芙莉莲")+"&source=hybrid", adminAuth.Token, "", nil)
	var s2 struct {
		Result struct {
			CacheHit bool `json:"cacheHit"`
		} `json:"result"`
	}
	_ = json.NewDecoder(recS2.Body).Decode(&s2)
	if !s2.Result.CacheHit || tmdbHits.Load() != tmdbBefore || doubanHits.Load() != doubanBefore {
		t.Fatalf("expected cached search with 0 upstream calls, got hit=%v tmdb=%d->%d db=%d->%d", s2.Result.CacheHit, tmdbBefore, tmdbHits.Load(), doubanBefore, doubanHits.Load())
	}

	recSRefresh := doReq(t, srv, http.MethodGet, "/api/v3/metadata/search?q="+url.QueryEscape("葬送的芙莉莲")+"&source=hybrid&refresh=true", adminAuth.Token, "", nil)
	var sRef struct {
		Result struct {
			CacheHit bool `json:"cacheHit"`
		} `json:"result"`
	}
	_ = json.NewDecoder(recSRefresh.Body).Decode(&sRef)
	if sRef.Result.CacheHit || tmdbHits.Load() <= tmdbBefore {
		t.Fatalf("expected refresh=true to bypass cache and hit upstream")
	}

	// 3. Image proxy caching + ETag + 304 Not Modified
	imgTarget := url.QueryEscape(imgBase + "/frieren_poster.jpg")
	recImg1 := doReq(t, srv, http.MethodGet, "/api/v3/metadata/image?url="+imgTarget, "", "", nil)
	if recImg1.Code != http.StatusOK || recImg1.Header().Get("X-Jumai-Cache") != "MISS" {
		t.Fatalf("expected image MISS, got %d cache=%s", recImg1.Code, recImg1.Header().Get("X-Jumai-Cache"))
	}
	etag := recImg1.Header().Get("ETag")
	if etag == "" {
		t.Fatalf("expected ETag header on proxied image")
	}

	recImg2 := doReq(t, srv, http.MethodGet, "/api/v3/metadata/image?url="+imgTarget, "", "", nil)
	if recImg2.Code != http.StatusOK || recImg2.Header().Get("X-Jumai-Cache") != "HIT-MEM" || imgHits.Load() != 1 {
		t.Fatalf("expected image HIT-MEM with 1 total upstream hit, got %d cache=%s hits=%d", recImg2.Code, recImg2.Header().Get("X-Jumai-Cache"), imgHits.Load())
	}

	req304 := httptest.NewRequest(http.MethodGet, "/api/v3/metadata/image?url="+imgTarget, nil)
	req304.Header.Set("If-None-Match", etag)
	rec304 := httptest.NewRecorder()
	srv.ServeHTTP(rec304, req304)
	if rec304.Code != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified when If-None-Match matches ETag, got %d", rec304.Code)
	}

	// 4. Add series -> clear cache -> warm cache -> verify stats -> RBAC checks
	recAdd := doReq(t, srv, http.MethodPost, "/api/v3/series", adminAuth.Token, "", map[string]any{
		"catalogItem":      s1.Result.Items[0],
		"qualityProfileId": "qp-anime-1080",
		"rootFolder":       "/media/anime",
		"monitorStrategy":  "all",
		"searchMissingNow": false,
	})
	if recAdd.Code != http.StatusCreated {
		t.Fatalf("add series failed: %d %s", recAdd.Code, recAdd.Body.String())
	}
	var addResp struct {
		CreatedSeries model.Series `json:"createdSeries"`
	}
	_ = json.NewDecoder(recAdd.Body).Decode(&addResp)

	// Viewer cannot clear/warm/prune, but CAN view stats
	if rec := doReq(t, srv, http.MethodGet, "/api/v3/metadata/cache", viewerAuth.Token, "", nil); rec.Code != http.StatusOK {
		t.Fatalf("expected viewer to read cache stats, got %d", rec.Code)
	}
	if rec := doReq(t, srv, http.MethodPost, "/api/v3/metadata/cache/clear", viewerAuth.Token, "", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer clearing cache, got %d", rec.Code)
	}
	if rec := doReq(t, srv, http.MethodPost, "/api/v3/metadata/cache/warm", viewerAuth.Token, "", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer warming cache, got %d", rec.Code)
	}

	// Clear all cache
	recClear := doReq(t, srv, http.MethodPost, "/api/v3/metadata/cache/clear", adminAuth.Token, "", map[string]any{"scope": "all"})
	if recClear.Code != http.StatusOK {
		t.Fatalf("clear cache failed: %d %s", recClear.Code, recClear.Body.String())
	}
	var clearResp struct {
		Result model.MetadataCacheClearResult `json:"result"`
	}
	_ = json.NewDecoder(recClear.Body).Decode(&clearResp)
	if clearResp.Result.Stats.DataEntries != 0 || clearResp.Result.Stats.ImageEntries != 0 {
		t.Fatalf("expected 0 entries after full clear, got %+v", clearResp.Result.Stats)
	}

	// Warm library metadata & posters
	recWarm := doReq(t, srv, http.MethodPost, "/api/v3/metadata/cache/warm", adminAuth.Token, "", map[string]any{"includeStills": false})
	if recWarm.Code != http.StatusOK {
		t.Fatalf("warm cache failed: %d %s", recWarm.Code, recWarm.Body.String())
	}
	var warmResp struct {
		Result model.MetadataCacheWarmResult `json:"result"`
	}
	_ = json.NewDecoder(recWarm.Body).Decode(&warmResp)
	if warmResp.Result.MetadataWarmed < 1 || warmResp.Result.ImagesWarmed < 1 || warmResp.Result.Stats.DataEntries == 0 || warmResp.Result.Stats.ImageEntries == 0 {
		t.Fatalf("expected warm result to populate metadata & images, got %+v", warmResp.Result)
	}

	// Explicit single-series refresh bypasses read cache to pull fresh upstream metadata
	tmdbBeforeRefresh := tmdbHits.Load()
	recRefresh := doReq(t, srv, http.MethodPost, "/api/v3/series/"+addResp.CreatedSeries.ID+"/refresh", adminAuth.Token, "", nil)
	if recRefresh.Code != http.StatusOK {
		t.Fatalf("series refresh failed: %d %s", recRefresh.Code, recRefresh.Body.String())
	}
	if tmdbHits.Load() <= tmdbBeforeRefresh {
		t.Fatalf("expected explicit series refresh to bypass cache and query TMDB")
	}

	// Prune endpoint works cleanly
	recPrune := doReq(t, srv, http.MethodPost, "/api/v3/metadata/cache/prune", adminAuth.Token, "", nil)
	if recPrune.Code != http.StatusOK {
		t.Fatalf("prune failed: %d %s", recPrune.Code, recPrune.Body.String())
	}

	// Populate search cache again before restart (since step 4 cleared all caches and only warmed series details/images)
	recPreRestartSearch := doReq(t, srv, http.MethodGet, "/api/v3/metadata/search?q="+url.QueryEscape("葬送的芙莉莲")+"&source=hybrid", adminAuth.Token, "", nil)
	if recPreRestartSearch.Code != http.StatusOK {
		t.Fatalf("pre-restart search failed (%d): %s", recPreRestartSearch.Code, recPreRestartSearch.Body.String())
	}

	// 5. Restart Service on the same dir -> verify persisted L2 disk cache serves image & search with 0 upstream requests
	st2, err := store.Open(dir)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	t.Cleanup(func() { _ = st2.Close() })
	svc2, err := engine.NewService(st2, sse.NewHub())
	if err != nil {
		t.Fatalf("restart NewService: %v", err)
	}
	srv2 := NewServer(svc2, sse.NewHub(), "", t.TempDir())

	imgHits.Store(0)
	tmdbHits.Store(0)
	doubanHits.Store(0)

	recLogin2 := doReq(t, srv2, http.MethodPost, "/api/v3/auth/login", "", "", map[string]any{
		"identifier": "cacheadmin",
		"password":   "jumai2026",
	})
	if recLogin2.Code != http.StatusOK {
		t.Fatalf("login after restart failed (%d): %s", recLogin2.Code, recLogin2.Body.String())
	}
	var adminAuth2 struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(recLogin2.Body).Decode(&adminAuth2)

	recRestartImg := doReq(t, srv2, http.MethodGet, "/api/v3/metadata/image?url="+imgTarget, "", "", nil)
	if recRestartImg.Code != http.StatusOK || recRestartImg.Header().Get("X-Jumai-Cache") != "HIT-DISK" || imgHits.Load() != 0 {
		t.Fatalf("expected HIT-DISK after service restart with 0 upstream image hits, got code=%d cache=%s hits=%d", recRestartImg.Code, recRestartImg.Header().Get("X-Jumai-Cache"), imgHits.Load())
	}
	recRestartSearch := doReq(t, srv2, http.MethodGet, "/api/v3/metadata/search?q="+url.QueryEscape("葬送的芙莉莲")+"&source=hybrid", adminAuth2.Token, "", nil)
	if recRestartSearch.Code != http.StatusOK {
		t.Fatalf("restart search failed (%d): %s", recRestartSearch.Code, recRestartSearch.Body.String())
	}
	var restartS struct {
		Result struct {
			Items    []model.CatalogSeriesItem `json:"items"`
			CacheHit bool                      `json:"cacheHit"`
		} `json:"result"`
	}
	_ = json.NewDecoder(recRestartSearch.Body).Decode(&restartS)
	if !restartS.Result.CacheHit || len(restartS.Result.Items) == 0 || tmdbHits.Load() != 0 || doubanHits.Load() != 0 {
		t.Fatalf("expected persisted search cache hit after service restart, got hit=%v len=%d tmdb=%d db=%d body=%s", restartS.Result.CacheHit, len(restartS.Result.Items), tmdbHits.Load(), doubanHits.Load(), recRestartSearch.Body.String())
	}
}
