package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"jumai/internal/metadata"
	"jumai/internal/model"
)

type mockMetaTransport func(*http.Request) (*http.Response, error)

func (f mockMetaTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestMetadataAPIEndToEnd(t *testing.T) {
	srv, _ := setupTestServer(t)

	recSetup := doReq(t, srv, http.MethodPost, "/api/v3/auth/setup", "", "", map[string]any{
		"username":        "metaadmin",
		"displayName":     "元数据管理员",
		"email":           "meta@jumai.local",
		"password":        "jumai2026",
		"confirmPassword": "jumai2026",
	})
	if recSetup.Code != http.StatusOK {
		t.Fatalf("owner setup failed: %s", recSetup.Body.String())
	}
	var auth struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(recSetup.Body).Decode(&auth)

	const (
		tmdbBase   = "https://mock-tmdb.test"
		doubanBase = "https://mock-douban.test"
		imgBase    = "https://mock-img.test"
	)

	metadata.SetCustomTransport(mockMetaTransport(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		host := strings.ToLower(r.URL.Hostname())

		switch host {
		case "mock-img.test":
			rec.Header().Set("Content-Type", "image/jpeg")
			_, _ = rec.Write([]byte{0xFF, 0xD8, 0xFF, 0xD9})
			return rec.Result(), nil

		case "mock-tmdb.test":
			rec.Header().Set("Content-Type", "application/json; charset=utf-8")
			switch r.URL.Path {
			case "/configuration":
				_ = json.NewEncoder(rec).Encode(map[string]any{"images": map[string]any{"secure_base_url": imgBase + "/"}})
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
					"overview":           "打倒魔王之后精灵魔法使芙莉莲的新旅程。",
					"vote_average":       8.9,
					"vote_count":         1400,
					"episode_run_time":   []int{24},
					"number_of_seasons":  1,
					"number_of_episodes": 2,
					"origin_country":     []string{"JP"},
					"genres":             []map[string]any{{"id": 16, "name": "动画"}, {"id": 10765, "name": "奇幻"}},
					"networks":           []map[string]any{{"name": "Nippon TV"}},
					"external_ids":       map[string]any{"imdb_id": "tt22248376"},
					"credits":            map[string]any{"cast": []map[string]any{{"name": "Atsumi Tanezaki"}, {"name": "Kana Ichinose"}}},
					"seasons":            []map[string]any{{"season_number": 1, "name": "第 1 季", "episode_count": 2, "air_date": "2023-09-29"}},
				})
			case "/tv/209867/season/1":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"season_number": 1,
					"name":          "第 1 季",
					"episodes": []map[string]any{
						{"episode_number": 1, "season_number": 1, "name": "冒险的终点", "air_date": "2023-09-29", "vote_average": 9.1},
						{"episode_number": 2, "season_number": 1, "name": "并不一定要是魔法", "air_date": "2023-09-29", "vote_average": 9.0},
					},
				})
			default:
				http.NotFound(rec, r)
			}
			return rec.Result(), nil

		case "mock-douban.test":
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
									"card_subtitle": "2023 / 日本 / 动画 奇幻 / 斋藤圭一郎 / 种崎敦美 市之濑加那",
									"rating":        map[string]any{"value": 9.5, "count": 210000},
								},
							},
						},
					},
				})
			case "/j/subject_suggest":
				_ = json.NewEncoder(rec).Encode([]map[string]any{})
			case "/j/search_subjects":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"subjects": []map[string]any{
						{"id": "36092613", "title": "葬送的芙莉莲", "rate": "9.5", "cover": imgBase + "/frieren_douban.jpg"},
					},
				})
			case "/tv/36092613":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"id":             "36092613",
					"title":          "葬送的芙莉莲",
					"original_title": "葬送のフリーレン",
					"year":           "2023",
					"type":           "tv",
					"intro":          "豆瓣中文简介：勇者辛美尔一行讨伐魔王凯旋后，精灵芙莉莲理解人类情感的旅途。",
					"episodes_count": 28,
					"genres":         []string{"动画", "奇幻"},
					"countries":      []string{"日本"},
					"pic":            map[string]any{"large": imgBase + "/frieren_douban.jpg"},
					"rating":         map[string]any{"value": 9.5, "count": 210000},
					"directors":      []map[string]any{{"name": "斋藤圭一郎"}},
					"actors":         []map[string]any{{"name": "种崎敦美"}, {"name": "市之濑加那"}},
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

	// 1. Save MetadataConfig
	metaCfg := model.MetadataConfig{
		PreferSource:     model.MetadataSourceHybrid,
		TmdbEnabled:      true,
		TmdbAPIKey:       "demo-tmdb-key",
		TmdbBaseURL:      tmdbBase,
		TmdbImageBaseURL: imgBase,
		TmdbLanguage:     "zh-CN",
		DoubanEnabled:    true,
		DoubanBaseURL:    doubanBase,
		DoubanMobileURL:  doubanBase,
		EnableImageProxy: true,
	}
	recCfg := doReq(t, srv, http.MethodPut, "/api/v3/settings/metadata", auth.Token, "", metaCfg)
	if recCfg.Code != http.StatusOK {
		t.Fatalf("PUT /api/v3/settings/metadata failed (%d): %s", recCfg.Code, recCfg.Body.String())
	}

	// 2. Connectivity test
	recTest := doReq(t, srv, http.MethodPost, "/api/v3/settings/metadata/test", auth.Token, "", map[string]any{
		"target": "all",
	})
	if recTest.Code != http.StatusOK {
		t.Fatalf("metadata test endpoint failed: %s", recTest.Body.String())
	}
	var testPayload struct {
		OK     bool   `json:"ok"`
		Detail string `json:"detail"`
	}
	_ = json.NewDecoder(recTest.Body).Decode(&testPayload)
	if !testPayload.OK {
		t.Fatalf("expected metadata connectivity ok=true, got detail=%s", testPayload.Detail)
	}

	// 3. Hybrid Search
	recSearch := doReq(t, srv, http.MethodGet, "/api/v3/metadata/search?q="+url.QueryEscape("葬送的芙莉莲")+"&source=hybrid", auth.Token, "", nil)
	if recSearch.Code != http.StatusOK {
		t.Fatalf("metadata search failed (%d): %s", recSearch.Code, recSearch.Body.String())
	}
	var searchPayload struct {
		OK     bool `json:"ok"`
		Result struct {
			Items []model.CatalogSeriesItem `json:"items"`
		} `json:"result"`
	}
	_ = json.NewDecoder(recSearch.Body).Decode(&searchPayload)
	if !searchPayload.OK || len(searchPayload.Result.Items) == 0 {
		t.Fatalf("expected non-empty hybrid search result, got %s", recSearch.Body.String())
	}
	item := searchPayload.Result.Items[0]
	if item.TmdbID != 209867 || item.DoubanID != "36092613" {
		t.Fatalf("expected fused TMDB+Douban IDs, got %+v", item)
	}

	// 4. Add series from online hybrid result -> automatically hydrates TMDB episodes & Douban ratings/cast
	recAdd := doReq(t, srv, http.MethodPost, "/api/v3/series", auth.Token, "", map[string]any{
		"catalogItem":      item,
		"qualityProfileId": "qp-anime-1080",
		"rootFolder":       "/media/anime",
		"monitorStrategy":  "all",
		"searchMissingNow": false,
		"saveToCatalog":    true,
	})
	if recAdd.Code != http.StatusCreated {
		t.Fatalf("add hydrated series failed (%d): %s", recAdd.Code, recAdd.Body.String())
	}
	var addPayload struct {
		OK            bool         `json:"ok"`
		CreatedSeries model.Series `json:"createdSeries"`
	}
	_ = json.NewDecoder(recAdd.Body).Decode(&addPayload)
	created := addPayload.CreatedSeries
	if created.TmdbID != 209867 || created.DoubanID != "36092613" || created.ImdbID != "tt22248376" {
		t.Fatalf("expected external IDs persisted on created series, got %+v", created)
	}
	if created.Rating != 8.9 || created.DoubanRating != 9.5 {
		t.Fatalf("expected ratings 8.9 & 9.5, got tmdb=%.1f douban=%.1f", created.Rating, created.DoubanRating)
	}
	if len(created.Seasons) != 1 || len(created.Seasons[0].Episodes) != 2 || created.Seasons[0].Episodes[0].Title != "冒险的终点" {
		t.Fatalf("expected real hydrated TMDB episodes on created series, got %+v", created.Seasons)
	}

	// 5. Match existing series via POST /api/v3/series/{id}/match-metadata
	recMatch := doReq(t, srv, http.MethodPost, "/api/v3/series/"+created.ID+"/match-metadata", auth.Token, "", map[string]any{
		"catalogItem": map[string]any{
			"source":   "douban",
			"doubanId": "36092613",
		},
		"overwriteTitle": false,
	})
	if recMatch.Code != http.StatusOK {
		t.Fatalf("match-metadata failed (%d): %s", recMatch.Code, recMatch.Body.String())
	}

	// 6. Public allowlisted image proxy GET /api/v3/metadata/image
	recImg := doReq(t, srv, http.MethodGet, "/api/v3/metadata/image?url="+url.QueryEscape(imgBase+"/frieren_poster.jpg"), "", "", nil)
	if recImg.Code != http.StatusOK || recImg.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("expected 200 image/jpeg from image proxy, got %d (%s)", recImg.Code, recImg.Body.String())
	}

	recImgBlocked := doReq(t, srv, http.MethodGet, "/api/v3/metadata/image?url="+url.QueryEscape("https://untrusted-cdn.example.invalid/poster.jpg"), "", "", nil)
	if recImgBlocked.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for non-allowlisted image proxy target, got %d", recImgBlocked.Code)
	}
}

func TestRematchPrunesStaleEpisodesAndIsolatesAnimeVsLiveAction(t *testing.T) {
	srv, _ := setupTestServer(t)

	recSetup := doReq(t, srv, http.MethodPost, "/api/v3/auth/setup", "", "", map[string]any{
		"username":        "qzadmin",
		"displayName":     "管理员",
		"email":           "qz@jumai.local",
		"password":        "jumai2026",
		"confirmPassword": "jumai2026",
	})
	if recSetup.Code != http.StatusOK {
		t.Fatalf("owner setup failed: %s", recSetup.Body.String())
	}
	var auth struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(recSetup.Body).Decode(&auth)

	const (
		tmdbBase   = "https://mock-tmdb.test"
		doubanBase = "https://mock-douban.test"
		imgBase    = "https://mock-img.test"
	)

	makeEpisodes := func(count int, prefix string, airDate string) []map[string]any {
		out := make([]map[string]any, 0, count)
		for i := 1; i <= count; i++ {
			out = append(out, map[string]any{
				"episode_number": i,
				"season_number":  1,
				"name":           prefix + " 第" + jsonNumberString(i) + "集",
				"air_date":       airDate,
			})
		}
		return out
	}

	metadata.SetCustomTransport(mockMetaTransport(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		host := strings.ToLower(r.URL.Hostname())
		rec.Header().Set("Content-Type", "application/json; charset=utf-8")

		switch host {
		case "mock-tmdb.test":
			switch r.URL.Path {
			case "/search/tv", "/search/multi":
				// Deliberately return the 2019 40-episode live-action drama FIRST, and the 2017 12-episode anime SECOND
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"results": []map[string]any{
						{
							"id":             91438,
							"media_type":     "tv",
							"name":           "全职高手",
							"original_name":  "全职高手",
							"first_air_date": "2019-07-24",
							"genre_ids":      []int{18, 10759},
							"origin_country": []string{"CN"},
							"vote_average":   7.4,
						},
						{
							"id":             71225,
							"media_type":     "tv",
							"name":           "全职高手",
							"original_name":  "全职高手",
							"first_air_date": "2017-04-07",
							"genre_ids":      []int{16, 10759},
							"origin_country": []string{"CN"},
							"vote_average":   8.2,
						},
					},
				})
			case "/tv/91438":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"id":                 91438,
					"name":               "全职高手",
					"original_name":      "The King's Avatar",
					"first_air_date":     "2019-07-24",
					"status":             "Ended",
					"number_of_seasons":  1,
					"number_of_episodes": 40,
					"origin_country":     []string{"CN"},
					"genres":             []map[string]any{{"id": 18, "name": "剧情"}},
					"external_ids":       map[string]any{"imdb_id": "tt10675790"},
					"seasons":            []map[string]any{{"season_number": 1, "name": "第 1 季", "episode_count": 40, "air_date": "2019-07-24"}},
				})
			case "/tv/91438/season/1":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"season_number": 1,
					"name":          "第 1 季",
					"episodes":      makeEpisodes(40, "真人剧", "2019-07-24"),
				})
			case "/tv/71225":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"id":                 71225,
					"name":               "全职高手",
					"original_name":      "全职高手",
					"first_air_date":     "2017-04-07",
					"status":             "Returning Series",
					"number_of_seasons":  1,
					"number_of_episodes": 12,
					"origin_country":     []string{"CN"},
					"genres":             []map[string]any{{"id": 16, "name": "动画"}},
					"external_ids":       map[string]any{"imdb_id": "tt6859260"},
					"seasons":            []map[string]any{{"season_number": 1, "name": "第 1 季", "episode_count": 12, "air_date": "2017-04-07"}},
				})
			case "/tv/71225/season/1":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"season_number": 1,
					"name":          "第 1 季",
					"episodes":      makeEpisodes(12, "动画", "2017-04-07"),
				})
			default:
				http.NotFound(rec, r)
			}
			return rec.Result(), nil

		case "mock-douban.test":
			switch r.URL.Path {
			case "/search":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"subjects": map[string]any{
						"items": []map[string]any{
							{
								"target_id":   "27195020",
								"target_type": "tv",
								"target": map[string]any{
									"id":            "27195020",
									"title":         "全职高手",
									"year":          "2019",
									"card_subtitle": "2019 / 中国大陆 / 剧情 / 杨洋 江疏影",
									"rating":        map[string]any{"value": 7.3, "count": 180000},
								},
							},
							{
								"target_id":   "30246519",
								"target_type": "tv",
								"target": map[string]any{
									"id":            "30246519",
									"title":         "全职高手 第二季",
									"year":          "2020",
									"card_subtitle": "2020 / 中国大陆 / 动画 / 张杰",
									"rating":        map[string]any{"value": 7.8, "count": 65000},
								},
							},
						},
					},
				})
			case "/j/subject_suggest":
				_ = json.NewEncoder(rec).Encode([]map[string]any{})
			case "/tv/26877106":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"id":             "26877106",
					"title":          "全职高手 第一季",
					"original_title": "全职高手",
					"year":           "2017",
					"type":           "tv",
					"intro":          "网游荣耀中被誉为教科书级别的顶尖高手叶修重返巅峰。",
					"episodes_count": 12,
					"genres":         []string{"动画", "剧情"},
					"countries":      []string{"中国大陆"},
					"rating":         map[string]any{"value": 8.3, "count": 160000},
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

	metaCfg := model.MetadataConfig{
		PreferSource:     model.MetadataSourceHybrid,
		TmdbEnabled:      true,
		TmdbAPIKey:       "demo-tmdb-key",
		TmdbBaseURL:      tmdbBase,
		TmdbImageBaseURL: imgBase,
		TmdbLanguage:     "zh-CN",
		DoubanEnabled:    true,
		DoubanBaseURL:    doubanBase,
		DoubanMobileURL:  doubanBase,
		EnableImageProxy: true,
	}
	if rec := doReq(t, srv, http.MethodPut, "/api/v3/settings/metadata", auth.Token, "", metaCfg); rec.Code != http.StatusOK {
		t.Fatalf("save metadata config failed: %s", rec.Body.String())
	}

	// 1. Verify Hybrid Search never cross-fuses 2020 Anime Season 2 (Douban #30246519) onto 2019 Live-Action (TMDB #91438)
	recSearch := doReq(t, srv, http.MethodGet, "/api/v3/metadata/search?q="+url.QueryEscape("全职高手")+"&source=hybrid&mediaType=tv", auth.Token, "", nil)
	if recSearch.Code != http.StatusOK {
		t.Fatalf("hybrid search failed: %s", recSearch.Body.String())
	}
	var searchOut struct {
		Result struct {
			Items []model.CatalogSeriesItem `json:"items"`
		} `json:"result"`
	}
	_ = json.NewDecoder(recSearch.Body).Decode(&searchOut)
	for _, it := range searchOut.Result.Items {
		if it.TmdbID == 91438 && it.DoubanID == "30246519" {
			t.Fatalf("2019 live-action TMDB #91438 must NOT fuse with 2020 anime Douban #30246519: %+v", it)
		}
	}

	// 2. Suppose series was initially added as the wrong 40-episode 2019 live-action drama (#91438)
	recAddWrong := doReq(t, srv, http.MethodPost, "/api/v3/series", auth.Token, "", map[string]any{
		"catalogItem": map[string]any{
			"title":      "全职高手",
			"mediaType":  "tv",
			"seriesType": "standard",
			"source":     "tmdb",
			"tmdbId":     91438,
			"doubanId":   "27195020",
			"year":       2019,
		},
		"qualityProfileId": "qp-1080-web",
		"rootFolder":       "/media/anime",
		"monitorStrategy":  "all",
	})
	if recAddWrong.Code != http.StatusCreated {
		t.Fatalf("add wrong 40-ep series failed (%d): %s", recAddWrong.Code, recAddWrong.Body.String())
	}
	var added struct {
		CreatedSeries model.Series `json:"createdSeries"`
	}
	_ = json.NewDecoder(recAddWrong.Body).Decode(&added)
	if len(added.CreatedSeries.Seasons) != 1 || len(added.CreatedSeries.Seasons[0].Episodes) != 40 {
		t.Fatalf("expected 40 episodes on wrong live-action match, got %d", len(added.CreatedSeries.Seasons[0].Episodes))
	}

	// 3. Re-match to TMDB #71225 (12-episode anime) -> E13..E40 must be pruned back to 12 episodes, SeriesType -> anime, Year -> 2017
	recRematch := doReq(t, srv, http.MethodPost, "/api/v3/series/"+added.CreatedSeries.ID+"/match-metadata", auth.Token, "", map[string]any{
		"catalogItem": map[string]any{
			"source":    "tmdb",
			"mediaType": "tv",
			"tmdbId":    71225,
		},
		"overwriteTitle": false,
	})
	if recRematch.Code != http.StatusOK {
		t.Fatalf("rematch to anime failed (%d): %s", recRematch.Code, recRematch.Body.String())
	}
	var rematchResp struct {
		Series model.Series `json:"series"`
	}
	_ = json.NewDecoder(recRematch.Body).Decode(&rematchResp)
	fixed := rematchResp.Series
	if len(fixed.Seasons) != 1 || len(fixed.Seasons[0].Episodes) != 12 {
		t.Fatalf("expected episode count pruned from 40 back to 12 after rematch, got %d", len(fixed.Seasons[0].Episodes))
	}
	if fixed.SeriesType != model.SeriesAnime || fixed.Year != 2017 || fixed.TmdbID != 71225 {
		t.Fatalf("expected anime/2017/tmdb=71225 after rematch, got type=%s year=%d tmdb=%d", fixed.SeriesType, fixed.Year, fixed.TmdbID)
	}

	// 4. Also verify Douban-only rematch (when TMDB API key is empty) prunes 40 episodes back to 12 and clears stale TmdbID
	recAddWrong2 := doReq(t, srv, http.MethodPost, "/api/v3/series", auth.Token, "", map[string]any{
		"catalogItem": map[string]any{
			"title":      "全职高手",
			"mediaType":  "tv",
			"seriesType": "standard",
			"source":     "tmdb",
			"tmdbId":     91438,
			"year":       2019,
		},
		"qualityProfileId": "qp-1080-web",
		"rootFolder":       "/media/tv",
		"monitorStrategy":  "all",
	})
	if recAddWrong2.Code != http.StatusCreated {
		t.Fatalf("expected coexisting live-action + anime series allowed, got (%d): %s", recAddWrong2.Code, recAddWrong2.Body.String())
	}
	var added2 struct {
		CreatedSeries model.Series `json:"createdSeries"`
	}
	_ = json.NewDecoder(recAddWrong2.Body).Decode(&added2)

	doubanOnlyCfg := metaCfg
	doubanOnlyCfg.TmdbAPIKey = ""
	if rec := doReq(t, srv, http.MethodPut, "/api/v3/settings/metadata", auth.Token, "", doubanOnlyCfg); rec.Code != http.StatusOK {
		t.Fatalf("switch to douban-only failed: %s", rec.Body.String())
	}

	recRematchDouban := doReq(t, srv, http.MethodPost, "/api/v3/series/"+added2.CreatedSeries.ID+"/match-metadata", auth.Token, "", map[string]any{
		"catalogItem": map[string]any{
			"source":   "douban",
			"doubanId": "26877106",
		},
		"overwriteTitle": true,
	})
	if recRematchDouban.Code != http.StatusOK {
		t.Fatalf("douban-only rematch failed (%d): %s", recRematchDouban.Code, recRematchDouban.Body.String())
	}
	var rematchDoubanResp struct {
		Series model.Series `json:"series"`
	}
	_ = json.NewDecoder(recRematchDouban.Body).Decode(&rematchDoubanResp)
	fixedDB := rematchDoubanResp.Series
	if len(fixedDB.Seasons) != 1 || len(fixedDB.Seasons[0].Episodes) != 12 {
		t.Fatalf("expected Douban-only rematch to prune 40 episodes back to 12, got %d", len(fixedDB.Seasons[0].Episodes))
	}
	if fixedDB.TmdbID != 0 || fixedDB.DoubanID != "26877106" || fixedDB.SeriesType != model.SeriesAnime {
		t.Fatalf("expected stale TmdbID cleared and DoubanID=26877106 anime set, got tmdb=%d douban=%s type=%s", fixedDB.TmdbID, fixedDB.DoubanID, fixedDB.SeriesType)
	}
}

func jsonNumberString(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
