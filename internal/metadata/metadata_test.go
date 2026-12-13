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
