package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"jumai/internal/model"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func installMockMetadataTransport(t *testing.T) model.MetadataConfig {
	t.Helper()

	const (
		tmdbBase   = "https://mock-tmdb.test"
		doubanBase = "https://mock-douban.test"
		imgBase    = "https://mock-img.test"
	)

	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		host := strings.ToLower(r.URL.Hostname())

		switch host {
		case "mock-img.test":
			rec.Header().Set("Content-Type", "image/jpeg")
			_, _ = rec.Write([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F'})
			return rec.Result(), nil

		case "mock-tmdb.test":
			apiKey := r.URL.Query().Get("api_key")
			authHeader := r.Header.Get("Authorization")
			if apiKey != "demo-v3-key" && authHeader != "Bearer eyJ.demo.v4.token" {
				rec.WriteHeader(http.StatusUnauthorized)
				_, _ = rec.Write([]byte(`{"status_message":"Invalid key"}`))
				return rec.Result(), nil
			}
			rec.Header().Set("Content-Type", "application/json; charset=utf-8")
			switch r.URL.Path {
			case "/configuration":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"images": map[string]any{"secure_base_url": imgBase + "/"},
				})
			case "/search/multi", "/search/tv":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"results": []map[string]any{
						{
							"id":             95396,
							"media_type":     "tv",
							"name":           "人生切割术",
							"original_name":  "Severance",
							"first_air_date": "2022-02-18",
							"poster_path":    "/severance_poster.jpg",
							"backdrop_path":  "/severance_bg.jpg",
							"overview":       "TMDB 剧集简介：职场与生活记忆平衡的科幻寓言。",
							"vote_average":   8.4,
							"vote_count":     1820,
							"genre_ids":      []int{18, 9648, 10765},
							"origin_country": []string{"US"},
						},
					},
				})
			case "/trending/all/week", "/trending/tv/week":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"results": []map[string]any{
						{
							"id":             95396,
							"media_type":     "tv",
							"name":           "人生切割术",
							"original_name":  "Severance",
							"first_air_date": "2022-02-18",
							"poster_path":    "/severance_poster.jpg",
							"vote_average":   8.4,
							"vote_count":     1820,
							"genre_ids":      []int{18, 10765},
						},
					},
				})
			case "/find/tt11280740":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"tv_results": []map[string]any{
						{
							"id":             95396,
							"name":           "人生切割术",
							"original_name":  "Severance",
							"first_air_date": "2022-02-18",
							"poster_path":    "/severance_poster.jpg",
							"vote_average":   8.4,
							"vote_count":     1820,
						},
					},
				})
			case "/tv/95396":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"id":                 95396,
					"name":               "人生切割术",
					"original_name":      "Severance",
					"first_air_date":     "2022-02-18",
					"status":             "Returning Series",
					"poster_path":        "/severance_poster.jpg",
					"backdrop_path":      "/severance_bg.jpg",
					"overview":           "Mark leads a team of office workers whose memories have been divided between work and personal lives.",
					"vote_average":       8.4,
					"vote_count":         1820,
					"episode_run_time":   []int{52},
					"number_of_seasons":  1,
					"number_of_episodes": 2,
					"origin_country":     []string{"US"},
					"genres":             []map[string]any{{"id": 18, "name": "剧情"}, {"id": 10765, "name": "科幻"}},
					"networks":           []map[string]any{{"name": "Apple TV+"}},
					"created_by":         []map[string]any{{"name": "Dan Erickson"}},
					"external_ids":       map[string]any{"imdb_id": "tt11280740"},
					"credits":            map[string]any{"cast": []map[string]any{{"name": "Adam Scott"}, {"name": "Britt Lower"}}},
					"seasons":            []map[string]any{{"season_number": 0, "episode_count": 1}, {"season_number": 1, "name": "第 1 季", "episode_count": 2, "air_date": "2022-02-18"}},
				})
			case "/tv/95396/season/1":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"season_number": 1,
					"name":          "第 1 季",
					"overview":      "第一季分集剧情",
					"poster_path":   "/s1.jpg",
					"air_date":      "2022-02-18",
					"episodes": []map[string]any{
						{
							"episode_number": 1,
							"season_number":  1,
							"name":           "好消息",
							"overview":       "马克接任宏观数据精检部主管。",
							"air_date":       "2022-02-18",
							"still_path":     "/ep1.jpg",
							"vote_average":   8.2,
						},
						{
							"episode_number": 2,
							"season_number":  1,
							"name":           "半环路",
							"overview":       "新成员海莉加入团队。",
							"air_date":       "2022-02-25",
							"still_path":     "/ep2.jpg",
							"vote_average":   8.5,
						},
					},
				})
			case "/movie/157336":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"id":             157336,
					"title":          "星际穿越",
					"original_title": "Interstellar",
					"release_date":   "2014-11-07",
					"status":         "Released",
					"runtime":        169,
					"poster_path":    "/interstellar.jpg",
					"overview":       "宇航员穿越虫洞寻找人类新家园。",
					"vote_average":   8.7,
					"vote_count":     35000,
					"imdb_id":        "tt0816692",
					"genres":         []map[string]any{{"id": 878, "name": "科幻"}},
					"credits": map[string]any{
						"cast": []map[string]any{{"name": "Matthew McConaughey"}},
						"crew": []map[string]any{{"name": "Christopher Nolan", "job": "Director"}},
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
								"target_id":   "34894753",
								"target_type": "tv",
								"target": map[string]any{
									"id":            "34894753",
									"title":         "人生切割术 第一季",
									"year":          "2022",
									"cover_url":     imgBase + "/p1.jpg",
									"card_subtitle": "2022 / 美国 / 剧情 科幻 悬疑 / 本·斯蒂勒 / 亚当·斯科特 布丽特·洛薇尔",
									"rating":        map[string]any{"value": 9.1, "count": 148000},
								},
							},
						},
					},
				})
			case "/j/subject_suggest":
				_ = json.NewEncoder(rec).Encode([]map[string]any{
					{
						"id":        "34894753",
						"title":     "人生切割术 第一季",
						"sub_title": "Severance",
						"img":       imgBase + "/p1.jpg",
						"year":      "2022",
						"type":      "movie",
						"episode":   "9",
					},
				})
			case "/j/search_subjects":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"subjects": []map[string]any{
						{
							"id":     "34894753",
							"title":  "人生切割术",
							"rate":   "9.1",
							"cover":  imgBase + "/p1.jpg",
							"is_new": false,
						},
					},
				})
			case "/tv/34894753":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"id":             "34894753",
					"title":          "人生切割术",
					"original_title": "Severance",
					"year":           "2022",
					"type":           "tv",
					"subtype":        "tv",
					"intro":          "豆瓣高分中文剧情简介：卢蒙工业团队探索工作与生活记忆平衡的科幻悬疑故事。",
					"episodes_count": 9,
					"durations":      []string{"55分钟"},
					"genres":         []string{"剧情", "科幻", "悬疑"},
					"countries":      []string{"美国"},
					"pic":            map[string]any{"large": imgBase + "/p1.jpg"},
					"rating":         map[string]any{"value": 9.1, "count": 148000},
					"directors":      []map[string]any{{"name": "本·斯蒂勒"}},
					"actors":         []map[string]any{{"name": "亚当·斯科特"}, {"name": "布丽特·洛薇尔"}},
				})
			case "/tv/999888":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"id":             "999888",
					"title":          "葬送的芙莉莲",
					"original_title": "葬送のフリーレン",
					"year":           "2023",
					"type":           "tv",
					"intro":          "精灵魔法使芙莉莲重新踏上旅途。",
					"episodes_count": 28,
					"genres":         []string{"动画", "奇幻"},
					"countries":      []string{"日本"},
					"pic":            map[string]any{"large": imgBase + "/frieren.jpg"},
					"rating":         map[string]any{"value": 9.5, "count": 210000},
					"directors":      []map[string]any{{"name": "斋藤圭一郎"}},
					"actors":         []map[string]any{{"name": "种崎敦美"}},
				})
			default:
				http.NotFound(rec, r)
			}
			return rec.Result(), nil
		}

		http.NotFound(rec, r)
		return rec.Result(), nil
	})

	SetCustomTransport(rt)
	t.Cleanup(func() { SetCustomTransport(nil) })

	return model.MetadataConfig{
		PreferSource:     model.MetadataSourceHybrid,
		TmdbEnabled:      true,
		TmdbAPIKey:       "demo-v3-key",
		TmdbBaseURL:      tmdbBase,
		TmdbImageBaseURL: imgBase,
		TmdbLanguage:     "zh-CN",
		DoubanEnabled:    true,
		DoubanBaseURL:    doubanBase,
		DoubanMobileURL:  doubanBase,
		EnableImageProxy: true,
	}
}

func TestHybridSearchAndHydrateDetail(t *testing.T) {
	cfg := installMockMetadataTransport(t)
	prov := NewProvider()
	ctx := context.Background()

	okT, _, msgT := prov.TestTMDB(ctx, cfg)
	if !okT {
		t.Fatalf("expected TMDB v3 connectivity test to pass, got: %s", msgT)
	}

	cfgBearer := cfg
	cfgBearer.TmdbAPIKey = "eyJ.demo.v4.token"
	okBearer, _, msgBearer := prov.TestTMDB(ctx, cfgBearer)
	if !okBearer {
		t.Fatalf("expected TMDB v4 Bearer connectivity test to pass, got: %s", msgBearer)
	}

	okD, _, msgD := prov.TestDouban(ctx, cfg)
	if !okD {
		t.Fatalf("expected Douban connectivity test to pass, got: %s", msgD)
	}

	searchRes, err := prov.Search(ctx, cfg, "Severance", "hybrid", "all")
	if err != nil {
		t.Fatalf("hybrid search failed: %v", err)
	}
	if len(searchRes.Items) == 0 {
		t.Fatalf("expected merged search items, got 0 (warnings=%v)", searchRes.Warnings)
	}
	top := searchRes.Items[0]
	if top.TmdbID != 95396 || top.DoubanID != "34894753" {
		t.Fatalf("expected hybrid item to link tmdbId=95396 & doubanId=34894753, got tmdb=%d douban=%s", top.TmdbID, top.DoubanID)
	}
	if top.DoubanRating != 9.1 || top.Rating != 8.4 {
		t.Fatalf("expected doubanRating=9.1 & tmdb rating=8.4, got douban=%.1f tmdb=%.1f", top.DoubanRating, top.Rating)
	}

	hydrated, err := prov.HydrateDetail(ctx, cfg, top)
	if err != nil {
		t.Fatalf("hydrate detail failed: %v", err)
	}
	if hydrated.ImdbID != "tt11280740" {
		t.Fatalf("expected imdbId=tt11280740, got %s", hydrated.ImdbID)
	}
	if !strings.Contains(hydrated.Overview, "豆瓣高分中文剧情简介") {
		t.Fatalf("expected Douban Chinese overview to enrich hydrated item, got: %s", hydrated.Overview)
	}
	if len(hydrated.Seasons) != 1 || len(hydrated.Seasons[0].Episodes) != 2 {
		t.Fatalf("expected 1 season with 2 real TMDB episodes, got %+v", hydrated.Seasons)
	}
	if hydrated.Seasons[0].Episodes[0].Title != "好消息" {
		t.Fatalf("unexpected episode 1 title: %s", hydrated.Seasons[0].Episodes[0].Title)
	}

	imdbSearch, err := prov.Search(ctx, cfg, "tt11280740", "tmdb", "all")
	if err != nil || len(imdbSearch.Items) == 0 || imdbSearch.Items[0].TmdbID != 95396 {
		t.Fatalf("expected IMDb lookup tt11280740 -> tmdb 95396, got err=%v items=%+v", err, imdbSearch.Items)
	}

	movieDetail, err := prov.GetTMDBDetail(ctx, cfg, "movie", 157336)
	if err != nil || movieDetail.Title != "星际穿越" || len(movieDetail.Seasons) != 1 {
		t.Fatalf("expected movie detail with 1 feature episode, got err=%v item=%+v", err, movieDetail)
	}

	frieren, err := prov.GetDoubanDetail(ctx, cfg, "999888")
	if err != nil {
		t.Fatalf("expected Douban anime detail to succeed, got: %v", err)
	}
	if frieren.Title != "葬送的芙莉莲" || frieren.SeriesType != model.SeriesAnime || frieren.DoubanRating != 9.5 {
		t.Fatalf("unexpected Douban anime item: %+v", frieren)
	}
	if len(frieren.Seasons) != 1 || len(frieren.Seasons[0].Episodes) != 28 {
		t.Fatalf("expected 28 episodes from Douban detail, got %+v", frieren.Seasons)
	}
	for _, ep := range frieren.Seasons[0].Episodes {
		if ep.AirDate != "" || ep.Status != model.EpisodeMissing {
			t.Fatalf("expected undated 2023 episode to have empty AirDate and EpisodeMissing status, got airDate=%q status=%s", ep.AirDate, ep.Status)
		}
	}
}

func TestDoubanPubdateParsingAndDailyDramaSchedule(t *testing.T) {
	got := extractDoubanFirstAirDate(
		[]string{"2026-10(东京电影节)", "2026-10-4(日本)", "2026-10-12(中国台湾)"},
		[]string{"日本"},
	)
	if got != "2026-10-04" {
		t.Fatalf("extractDoubanFirstAirDate = %q, want 2026-10-04", got)
	}

	cnSeasons := buildDoubanFallbackSeasons("tv", "长安夜行录", 1, 40, "2026-11-01", 2026, []string{"中国大陆"}, model.SeriesStandard)
	if len(cnSeasons) != 1 || len(cnSeasons[0].Episodes) != 40 {
		t.Fatalf("expected 40 episodes preserved, got %+v", cnSeasons)
	}
	if cnSeasons[0].Episodes[0].AirDate != "2026-11-01" || cnSeasons[0].Episodes[1].AirDate != "2026-11-01" || cnSeasons[0].Episodes[2].AirDate != "2026-11-02" {
		t.Fatalf("unexpected daily drama cadence: ep1=%s ep2=%s ep3=%s",
			cnSeasons[0].Episodes[0].AirDate, cnSeasons[0].Episodes[1].AirDate, cnSeasons[0].Episodes[2].AirDate)
	}
}

func TestAllowlistedImageProxy(t *testing.T) {
	cfg := installMockMetadataTransport(t)
	prov := NewProvider()
	ctx := context.Background()

	data, ct, err := prov.FetchImage(ctx, cfg, "https://mock-img.test/severance_poster.jpg")
	if err != nil || len(data) == 0 || ct != "image/jpeg" {
		t.Fatalf("expected proxied image from allowlisted host, got err=%v ct=%s", err, ct)
	}

	_, _, errDisallowed := prov.FetchImage(ctx, cfg, "https://untrusted-cdn.example.invalid/poster.jpg")
	if !errors.Is(errDisallowed, ErrImageDisallowed) {
		t.Fatalf("expected ErrImageDisallowed on non-allowlisted host, got %v", errDisallowed)
	}
}

func TestMovieOMDbAndMangaProvidersEndToEnd(t *testing.T) {
	const (
		tmdbBase     = "https://mock-tmdb.test"
		doubanBase   = "https://mock-douban.test"
		omdbBase     = "https://mock-omdb.test"
		bangumiBase  = "https://mock-bgm.test"
		anilistBase  = "https://mock-anilist.test"
		mangadexBase = "https://mock-md.test"
		mdCoverBase  = "https://mock-md-uploads.test"
		imgBase      = "https://mock-img.test"
		mdUUID       = "11111111-2222-3333-4444-555555555555"
	)

	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Type", "application/json; charset=utf-8")
		host := strings.ToLower(r.URL.Hostname())

		switch host {
		case "mock-tmdb.test":
			switch r.URL.Path {
			case "/configuration":
				_ = json.NewEncoder(rec).Encode(map[string]any{"images": map[string]any{"secure_base_url": imgBase + "/"}})
			case "/trending/movie/week":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"results": []map[string]any{
						{
							"id":             693134,
							"media_type":     "movie",
							"title":          "沙丘2",
							"original_title": "Dune: Part Two",
							"release_date":   "2024-02-27",
							"poster_path":    "/dune2.jpg",
							"vote_average":   8.2,
							"vote_count":     5400,
							"genre_ids":      []int{878, 12},
						},
					},
				})
			case "/movie/693134":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"id":                    693134,
					"title":                 "沙丘2",
					"original_title":        "Dune: Part Two",
					"tagline":               "Long live the fighters.",
					"release_date":          "2024-02-27",
					"status":                "Released",
					"runtime":               166,
					"budget":                190000000,
					"revenue":               714000000,
					"poster_path":           "/dune2.jpg",
					"backdrop_path":         "/dune2_bg.jpg",
					"overview":              "保罗·厄崔迪与弗雷曼人联手复仇。",
					"vote_average":          8.2,
					"vote_count":            5400,
					"imdb_id":               "tt15239678",
					"belongs_to_collection": map[string]any{"name": "Dune Collection"},
					"production_countries":  []map[string]any{{"iso_3166_1": "US"}},
					"genres":                []map[string]any{{"id": 878, "name": "科幻"}},
					"credits": map[string]any{
						"cast": []map[string]any{{"name": "Timothee Chalamet"}},
						"crew": []map[string]any{
							{"name": "Denis Villeneuve", "job": "Director"},
							{"name": "Jon Spaihts", "job": "Screenplay"},
							{"name": "Denis Villeneuve", "job": "Writer"},
						},
					},
					"release_dates": map[string]any{
						"results": []map[string]any{
							{"iso_3166_1": "CN", "release_dates": []map[string]any{{"certification": ""}}},
							{"iso_3166_1": "US", "release_dates": []map[string]any{{"certification": "PG-13"}}},
						},
					},
				})
			case "/search/movie":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"results": []map[string]any{
						{
							"id":             693134,
							"title":          "沙丘2",
							"original_title": "Dune: Part Two",
							"release_date":   "2024-02-27",
							"vote_average":   8.2,
							"vote_count":     5400,
						},
					},
				})
			default:
				http.NotFound(rec, r)
			}
			return rec.Result(), nil

		case "mock-omdb.test":
			if r.URL.Query().Get("apikey") != "omdb-secret" {
				rec.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(rec).Encode(map[string]any{"Response": "False", "Error": "Invalid API key!"})
				return rec.Result(), nil
			}
			switch {
			case r.URL.Query().Get("i") != "":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"Response":   "True",
					"Title":      "Dune: Part Two",
					"Year":       "2024",
					"Rated":      "PG-13",
					"Released":   "01 Mar 2024",
					"Runtime":    "166 min",
					"Genre":      "Action, Adventure, Drama",
					"Director":   "Denis Villeneuve",
					"Writer":     "Denis Villeneuve, Jon Spaihts",
					"Actors":     "Timothee Chalamet, Zendaya",
					"Plot":       "Paul Atreides unites with the Fremen.",
					"Country":    "United States",
					"Awards":     "Won 2 Oscars",
					"Poster":     "https://m.media-amazon.com/images/dune2.jpg",
					"BoxOffice":  "$282,144,358",
					"Metascore":  "79",
					"imdbRating": "8.5",
					"imdbVotes":  "500,000",
					"imdbID":     r.URL.Query().Get("i"),
					"Type":       "movie",
					"Ratings": []map[string]any{
						{"Source": "Internet Movie Database", "Value": "8.5/10"},
						{"Source": "Rotten Tomatoes", "Value": "92%"},
						{"Source": "Metacritic", "Value": "79/100"},
					},
				})
			case r.URL.Query().Get("t") != "":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"Response":   "True",
					"Title":      "Dune: Part Two",
					"Year":       "2024",
					"imdbID":     "tt15239678",
					"imdbRating": "8.5",
					"BoxOffice":  "$282,144,358",
					"Type":       "movie",
				})
			case r.URL.Query().Get("s") != "":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"Response": "True",
					"Search": []map[string]any{
						{
							"Title":  "Dune: Part Two",
							"Year":   "2024",
							"imdbID": "tt15239678",
							"Type":   "movie",
							"Poster": "https://m.media-amazon.com/images/dune2.jpg",
						},
					},
				})
			default:
				http.NotFound(rec, r)
			}
			return rec.Result(), nil

		case "mock-bgm.test":
			switch r.URL.Path {
			case "/v0/subjects/127700":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"id":      127700,
					"type":    1,
					"name":    "ダンジョン飯",
					"name_cn": "迷宫饭",
					"summary": "在迷宫深处烹饪魔物生存的奇幻漫画。",
					"date":    "2014-02-15",
					"volumes": 14,
					"eps":     97,
					"rating":  map[string]any{"score": 8.8, "total": 9800},
					"images":  map[string]any{"large": "https://lain.bgm.tv/pic/cover/l/dm.jpg"},
					"tags":    []map[string]any{{"name": "奇幻"}, {"name": "美食"}},
					"infobox": []map[string]any{
						{"key": "作者", "value": "九井諒子"},
						{"key": "出版社", "value": []map[string]any{{"k": "", "v": "KADOKAWA"}, {"k": "", "v": "ENTERBRAIN"}}},
						{"key": "ISBN", "value": "978-4047301535"},
					},
				})
			case "/v0/search/subjects":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"data": []map[string]any{
						{
							"id":      127700,
							"type":    1,
							"name":    "ダンジョン飯",
							"name_cn": "迷宫饭",
							"summary": "在迷宫深处烹饪魔物。",
							"date":    "2014-02-15",
							"volumes": 14,
							"eps":     97,
							"rating":  map[string]any{"score": 8.8, "total": 9800},
							"images":  map[string]any{"common": "https://lain.bgm.tv/pic/cover/c/dm.jpg"},
							"infobox": []map[string]any{
								{"key": "作者", "value": "九井諒子"},
							},
						},
					},
				})
			default:
				http.NotFound(rec, r)
			}
			return rec.Result(), nil

		case "mock-anilist.test":
			var body struct {
				Query string `json:"query"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			switch {
			case strings.Contains(body.Query, "Media("):
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"data": map[string]any{
						"Media": map[string]any{
							"id":           86082,
							"idMal":        85781,
							"title":        map[string]any{"romaji": "Dungeon Meshi", "english": "Delicious in Dungeon", "native": "ダンジョン飯"},
							"description":  "Adventurers cook <i>monsters</i> inside a dungeon.",
							"status":       "FINISHED",
							"volumes":      14,
							"chapters":     97,
							"averageScore": 86,
							"popularity":   62000,
							"genres":       []string{"Adventure", "Fantasy"},
							"countryOfOrigin": "JP",
							"startDate":    map[string]any{"year": 2014, "month": 2, "day": 15},
							"coverImage":   map[string]any{"extraLarge": "https://s4.anilist.co/file/dm.jpg"},
							"staff": map[string]any{
								"edges": []map[string]any{
									{"role": "Story & Art", "node": map[string]any{"name": map[string]any{"full": "Ryoko Kui"}}},
								},
							},
						},
					},
				})
			default:
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"data": map[string]any{
						"Page": map[string]any{
							"media": []map[string]any{
								{
									"id":           86082,
									"idMal":        85781,
									"title":        map[string]any{"romaji": "Dungeon Meshi", "english": "Delicious in Dungeon", "native": "ダンジョン飯"},
									"description":  "Adventurers cook monsters.",
									"status":       "FINISHED",
									"volumes":      14,
									"chapters":     97,
									"averageScore": 86,
									"popularity":   62000,
									"genres":       []string{"Adventure", "Fantasy"},
									"countryOfOrigin": "JP",
									"startDate":    map[string]any{"year": 2014, "month": 2, "day": 15},
									"coverImage":   map[string]any{"large": "https://s4.anilist.co/file/dm.jpg"},
								},
							},
						},
					},
				})
			}
			return rec.Result(), nil

		case "mock-md.test":
			switch r.URL.Path {
			case "/manga/" + mdUUID + "/aggregate":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"result": "ok",
					"volumes": map[string]any{
						"1": map[string]any{
							"volume": "1",
							"chapters": map[string]any{
								"1": map[string]any{"chapter": "1"},
								"2": map[string]any{"chapter": "2"},
							},
						},
						"2": map[string]any{
							"volume": "2",
							"chapters": map[string]any{
								"15": map[string]any{"chapter": "15"},
							},
						},
					},
				})
			case "/manga/" + mdUUID:
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"data": map[string]any{
						"id": "11111111-2222-3333-4444-555555555555",
						"attributes": map[string]any{
							"title":                  map[string]any{"en": "Delicious in Dungeon"},
							"altTitles":              []map[string]string{{"zh": "迷宫饭"}, {"ja": "ダンジョン飯"}},
							"description":            map[string]any{"en": "Monsters are delicious."},
							"status":                 "completed",
							"year":                   2014,
							"publicationDemographic": "seinen",
							"lastVolume":             "14",
							"lastChapter":            "97",
							"originalLanguage":       "ja",
							"links":                  map[string]string{"al": "86082", "mal": "85781"},
							"tags":                   []map[string]any{{"attributes": map[string]any{"name": map[string]any{"en": "Fantasy"}}}},
						},
						"relationships": []map[string]any{
							{"type": "author", "attributes": map[string]any{"name": "Ryoko Kui"}},
							{"type": "cover_art", "attributes": map[string]any{"fileName": "dm.jpg"}},
						},
					},
				})
			case "/manga":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"data": []map[string]any{
						{
							"id": mdUUID,
							"attributes": map[string]any{
								"title":                  map[string]any{"en": "Delicious in Dungeon"},
								"altTitles":              []map[string]string{{"zh": "迷宫饭"}, {"ja": "ダンジョン飯"}},
								"description":            map[string]any{"en": "Monsters are delicious."},
								"status":                 "completed",
								"year":                   2014,
								"publicationDemographic": "seinen",
								"lastVolume":             "14",
								"lastChapter":            "97",
								"links":                  map[string]string{"al": "86082", "mal": "85781"},
							},
							"relationships": []map[string]any{
								{"type": "author", "attributes": map[string]any{"name": "Ryoko Kui"}},
								{"type": "cover_art", "attributes": map[string]any{"fileName": "dm.jpg"}},
							},
						},
					},
				})
			default:
				http.NotFound(rec, r)
			}
			return rec.Result(), nil

		case "mock-douban.test":
			_ = json.NewEncoder(rec).Encode(map[string]any{"subjects": map[string]any{"items": []any{}}})
			return rec.Result(), nil
		}

		http.NotFound(rec, r)
		return rec.Result(), nil
	})

	SetCustomTransport(rt)
	t.Cleanup(func() { SetCustomTransport(nil) })

	cfg := model.MetadataConfig{
		PreferSource:         model.MetadataSourceHybrid,
		PreferMangaSource:    model.MetadataSourceHybrid,
		TmdbEnabled:          true,
		TmdbAPIKey:           "demo-v3-key",
		TmdbBaseURL:          tmdbBase,
		TmdbImageBaseURL:     imgBase,
		TmdbLanguage:         "zh-CN",
		DoubanEnabled:        true,
		DoubanBaseURL:        doubanBase,
		DoubanMobileURL:      doubanBase,
		OmdbEnabled:          true,
		OmdbAPIKey:           "omdb-secret",
		OmdbBaseURL:          omdbBase,
		BangumiEnabled:       true,
		BangumiBaseURL:       bangumiBase,
		AniListEnabled:       true,
		AniListBaseURL:       anilistBase,
		MangaDexEnabled:      true,
		MangaDexBaseURL:      mangadexBase,
		MangaDexCoverBaseURL: mdCoverBase,
		EnableImageProxy:     true,
	}

	prov := NewProvider()
	ctx := context.Background()

	// 1. Connectivity probes for all new providers
	if ok, _, msg := prov.TestOMDb(ctx, cfg); !ok {
		t.Fatalf("TestOMDb failed: %s", msg)
	}
	if ok, _, msg := prov.TestBangumi(ctx, cfg); !ok {
		t.Fatalf("TestBangumi failed: %s", msg)
	}
	if ok, _, msg := prov.TestAniList(ctx, cfg); !ok {
		t.Fatalf("TestAniList failed: %s", msg)
	}
	if ok, _, msg := prov.TestMangaDex(ctx, cfg); !ok {
		t.Fatalf("TestMangaDex failed: %s", msg)
	}

	// 2. TMDB movie trending & TMDB+OMDb movie detail fusion
	movieTrend, err := prov.Trending(ctx, cfg, "tmdb", "movie", "")
	if err != nil || len(movieTrend.Items) == 0 || movieTrend.Items[0].TmdbID != 693134 {
		t.Fatalf("expected movie trending item 693134, got err=%v items=%+v", err, movieTrend.Items)
	}
	movieDetail, err := prov.HydrateDetail(ctx, cfg, movieTrend.Items[0])
	if err != nil {
		t.Fatalf("HydrateDetail movie failed: %v", err)
	}
	if movieDetail.Tagline != "Long live the fighters." || movieDetail.Certification != "PG-13" || movieDetail.CollectionName != "Dune Collection" {
		t.Fatalf("unexpected movie TMDB enrichment: %+v", movieDetail)
	}
	if movieDetail.ImdbRating != 8.5 || movieDetail.RottenTomatoesRating != 92 || movieDetail.MetacriticScore != 79 || movieDetail.BoxOffice != "$282,144,358" || movieDetail.Awards != "Won 2 Oscars" {
		t.Fatalf("unexpected movie OMDb enrichment: imdb=%.1f rt=%d mc=%d box=%s awards=%s",
			movieDetail.ImdbRating, movieDetail.RottenTomatoesRating, movieDetail.MetacriticScore, movieDetail.BoxOffice, movieDetail.Awards)
	}
	if len(movieDetail.Writers) != 2 {
		t.Fatalf("expected 2 deduped writers, got %v", movieDetail.Writers)
	}

	// 3. OMDb direct title & search
	if omdbRes, err := prov.SearchOMDb(ctx, cfg, "Dune", "movie"); err != nil || len(omdbRes) == 0 || omdbRes[0].ImdbID != "tt15239678" {
		t.Fatalf("SearchOMDb failed: err=%v res=%+v", err, omdbRes)
	}
	if byTitle, err := prov.GetOMDbDetailByTitle(ctx, cfg, "Dune: Part Two", 2024); err != nil || byTitle.ImdbID != "tt15239678" {
		t.Fatalf("GetOMDbDetailByTitle failed: err=%v item=%+v", err, byTitle)
	}

	// 4. Manga provider shortcuts (Bangumi, AniList, MangaDex)
	bgmRes, err := prov.Search(ctx, cfg, "bgm:127700", "hybrid", "manga")
	if err != nil || len(bgmRes.Items) == 0 || bgmRes.Items[0].BangumiID != 127700 || bgmRes.Items[0].Publisher != "KADOKAWA" || bgmRes.Items[0].ISBN != "978-4047301535" {
		t.Fatalf("Bangumi shortcut failed (check string+array infobox): err=%v items=%+v", err, bgmRes.Items)
	}
	alRes, err := prov.Search(ctx, cfg, "anilist:86082", "hybrid", "manga")
	if err != nil || len(alRes.Items) == 0 || alRes.Items[0].AniListID != 86082 || alRes.Items[0].AniListRating != 8.6 || strings.Contains(alRes.Items[0].Overview, "<i>") {
		t.Fatalf("AniList shortcut failed: err=%v items=%+v", err, alRes.Items)
	}
	mdRes, err := prov.Search(ctx, cfg, "mangadex:"+mdUUID, "hybrid", "manga")
	if err != nil || len(mdRes.Items) == 0 || mdRes.Items[0].MangaDexID != mdUUID || len(mdRes.Items[0].Seasons) != 2 {
		t.Fatalf("MangaDex shortcut + aggregate failed: err=%v items=%+v", err, mdRes.Items)
	}

	// 5. Three-source hybrid manga search & detail fusion
	hybridManga, err := prov.Search(ctx, cfg, "迷宫饭", "hybrid", "manga")
	if err != nil || len(hybridManga.Items) == 0 {
		t.Fatalf("hybrid manga search failed: err=%v warnings=%v", err, hybridManga.Warnings)
	}
	mTop := hybridManga.Items[0]
	if mTop.BangumiID != 127700 || mTop.AniListID != 86082 || mTop.MangaDexID != mdUUID {
		t.Fatalf("expected 3-source manga fusion IDs, got bgm=%d al=%d md=%s", mTop.BangumiID, mTop.AniListID, mTop.MangaDexID)
	}
	hydratedManga, err := prov.HydrateDetail(ctx, cfg, mTop)
	if err != nil {
		t.Fatalf("HydrateDetail manga failed: %v", err)
	}
	if hydratedManga.BangumiRating != 8.8 || hydratedManga.AniListRating != 8.6 || hydratedManga.Publisher != "KADOKAWA" || len(hydratedManga.Seasons) != 2 {
		t.Fatalf("unexpected hydrated manga fusion: %+v", hydratedManga)
	}

	// 6. Image proxy allowlist for new provider CDNs
	for _, allowed := range []string{
		"https://m.media-amazon.com/images/M/test.jpg",
		"https://lain.bgm.tv/pic/cover/l/test.jpg",
		"https://s4.anilist.co/file/anilistcdn/media/manga/cover/large/test.jpg",
		"https://uploads.mangadex.org/covers/abc/def.jpg",
	} {
		if !IsAllowedImageURL(allowed, cfg) {
			t.Fatalf("expected %s to be allowlisted", allowed)
		}
	}
}
