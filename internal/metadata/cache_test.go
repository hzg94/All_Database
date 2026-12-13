package metadata

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"jumai/internal/model"
)

func installCountingMockTransport(t *testing.T, delay time.Duration) (model.MetadataConfig, *atomic.Int32, *atomic.Int32) {
	t.Helper()

	var metaHits atomic.Int32
	var imgHits atomic.Int32

	const (
		tmdbBase   = "https://mock-tmdb.test"
		doubanBase = "https://mock-douban.test"
		imgBase    = "https://mock-img.test"
	)

	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if delay > 0 {
			time.Sleep(delay)
		}
		rec := httptest.NewRecorder()
		host := strings.ToLower(r.URL.Hostname())

		switch host {
		case "mock-img.test":
			imgHits.Add(1)
			rec.Header().Set("Content-Type", "image/jpeg")
			_, _ = rec.Write([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', byte(len(r.URL.Path))})
			return rec.Result(), nil

		case "mock-tmdb.test":
			metaHits.Add(1)
			rec.Header().Set("Content-Type", "application/json; charset=utf-8")
			switch r.URL.Path {
			case "/search/multi", "/search/tv":
				_, _ = rec.Write([]byte(`{"results":[{"id":95396,"media_type":"tv","name":"人生切割术","original_name":"Severance","first_air_date":"2022-02-18","poster_path":"/sev.jpg","backdrop_path":"/sev_bg.jpg","vote_average":8.4,"vote_count":1820,"genre_ids":[18,10765],"origin_country":["US"]}]}`))
			case "/tv/95396":
				_, _ = rec.Write([]byte(`{"id":95396,"name":"人生切割术","original_name":"Severance","first_air_date":"2022-02-18","status":"Returning Series","poster_path":"/sev.jpg","backdrop_path":"/sev_bg.jpg","overview":"TMDB Severance overview","vote_average":8.4,"vote_count":1820,"episode_run_time":[52],"number_of_seasons":1,"number_of_episodes":1,"origin_country":["US"],"genres":[{"id":18,"name":"剧情"}],"external_ids":{"imdb_id":"tt11280740"},"seasons":[{"season_number":1,"name":"第 1 季","episode_count":1,"air_date":"2022-02-18"}]}`))
			case "/tv/95396/season/1":
				_, _ = rec.Write([]byte(`{"season_number":1,"name":"第 1 季","episodes":[{"episode_number":1,"season_number":1,"name":"好消息","air_date":"2022-02-18","still_path":"/ep1.jpg","vote_average":8.2}]}`))
			default:
				http.NotFound(rec, r)
			}
			return rec.Result(), nil

		case "mock-douban.test":
			metaHits.Add(1)
			rec.Header().Set("Content-Type", "application/json; charset=utf-8")
			switch r.URL.Path {
			case "/search":
				_, _ = rec.Write([]byte(`{"subjects":{"items":[{"target_id":"34894753","target_type":"tv","target":{"id":"34894753","title":"人生切割术 第一季","year":"2022","cover_url":"https://mock-img.test/db_sev.jpg","card_subtitle":"2022 / 美国 / 剧情 科幻","rating":{"value":9.1,"count":148000}}}]}}`))
			case "/j/subject_suggest":
				_, _ = rec.Write([]byte(`[]`))
			case "/tv/34894753":
				_, _ = rec.Write([]byte(`{"id":"34894753","title":"人生切割术","original_title":"Severance","year":"2022","type":"tv","intro":"豆瓣高分中文简介","episodes_count":9,"genres":["剧情","科幻"],"countries":["美国"],"pic":{"large":"https://mock-img.test/db_sev.jpg"},"rating":{"value":9.1,"count":148000}}`))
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

	enabled := true
	cfg := model.MetadataConfig{
		PreferSource:      model.MetadataSourceHybrid,
		TmdbEnabled:       true,
		TmdbAPIKey:        "demo-v3-key",
		TmdbBaseURL:       tmdbBase,
		TmdbImageBaseURL:  imgBase,
		TmdbLanguage:      "zh-CN",
		DoubanEnabled:     true,
		DoubanBaseURL:     doubanBase,
		DoubanMobileURL:   doubanBase,
		EnableImageProxy:  true,
		CacheEnabled:      &enabled,
		CacheTTLHours:     24,
		ImageCacheTTLDays: 7,
		CacheMaxSizeMB:    64,
	}
	return cfg, &metaHits, &imgHits
}

func TestPersistentCacheSurvivesRestart(t *testing.T) {
	cfg, metaHits, imgHits := installCountingMockTransport(t, 0)
	cacheDir := t.TempDir()
	ctx := context.Background()

	prov1 := NewProviderWithCacheDir(cacheDir)
	prov1.ApplyConfig(cfg)

	// 1. First search -> upstream miss
	res1, err := prov1.Search(ctx, cfg, "Severance", "hybrid", "all")
	if err != nil || len(res1.Items) == 0 {
		t.Fatalf("Search 1 failed: err=%v len=%d", err, len(res1.Items))
	}
	if res1.CacheHit {
		t.Fatalf("expected CacheHit=false on cold search")
	}
	if metaHits.Load() == 0 {
		t.Fatalf("expected upstream metadata calls on cold search")
	}

	// 2. Second search on prov1 -> L1 memory hit
	hitsBefore := metaHits.Load()
	res2, err := prov1.Search(ctx, cfg, "Severance", "hybrid", "all")
	if err != nil || !res2.CacheHit || metaHits.Load() != hitsBefore {
		t.Fatalf("expected L1 memory cache hit with 0 upstream calls: err=%v hit=%v hits=%d->%d", err, res2.CacheHit, hitsBefore, metaHits.Load())
	}

	// 3. Hydrate detail + fetch image on prov1
	hydrated1, err := prov1.HydrateDetail(ctx, cfg, res1.Items[0])
	if err != nil || hydrated1.TmdbID != 95396 {
		t.Fatalf("HydrateDetail 1 failed: err=%v item=%+v", err, hydrated1)
	}
	img1, err := prov1.FetchImageEx(ctx, cfg, "https://mock-img.test/sev.jpg")
	if err != nil || img1.CacheStatus != "MISS" {
		t.Fatalf("expected image MISS on first fetch, got err=%v status=%s", err, img1.CacheStatus)
	}
	img2, err := prov1.FetchImageEx(ctx, cfg, "https://mock-img.test/sev.jpg")
	if err != nil || img2.CacheStatus != "HIT-MEM" || imgHits.Load() != 1 {
		t.Fatalf("expected image HIT-MEM on second fetch, got err=%v status=%s hits=%d", err, img2.CacheStatus, imgHits.Load())
	}

	// 4. Simulate process restart: new Provider pointing at same cacheDir, with upstream counters reset
	metaHits.Store(0)
	imgHits.Store(0)

	prov2 := NewProviderWithCacheDir(cacheDir)
	prov2.ApplyConfig(cfg)

	resAfterRestart, err := prov2.Search(ctx, cfg, "Severance", "hybrid", "all")
	if err != nil || len(resAfterRestart.Items) == 0 || !resAfterRestart.CacheHit {
		t.Fatalf("expected search hit from L2 disk cache after restart, got err=%v hit=%v len=%d", err, resAfterRestart.CacheHit, len(resAfterRestart.Items))
	}
	hydratedAfterRestart, err := prov2.HydrateDetail(ctx, cfg, resAfterRestart.Items[0])
	if err != nil || hydratedAfterRestart.Title != hydrated1.Title || len(hydratedAfterRestart.Seasons) != 1 {
		t.Fatalf("expected hydrated detail from L2 disk cache after restart, got err=%v item=%+v", err, hydratedAfterRestart)
	}
	if metaHits.Load() != 0 {
		t.Fatalf("expected 0 upstream metadata calls after restart, got %d", metaHits.Load())
	}

	imgDisk, err := prov2.FetchImageEx(ctx, cfg, "https://mock-img.test/sev.jpg")
	if err != nil || imgDisk.CacheStatus != "HIT-DISK" || imgHits.Load() != 0 {
		t.Fatalf("expected image HIT-DISK after restart with 0 upstream fetches, got err=%v status=%s hits=%d", err, imgDisk.CacheStatus, imgHits.Load())
	}
	imgMemPromoted, err := prov2.FetchImageEx(ctx, cfg, "https://mock-img.test/sev.jpg")
	if err != nil || imgMemPromoted.CacheStatus != "HIT-MEM" || imgHits.Load() != 0 {
		t.Fatalf("expected image promoted to HIT-MEM, got err=%v status=%s hits=%d", err, imgMemPromoted.CacheStatus, imgHits.Load())
	}

	stats := prov2.CacheStats(cfg, true)
	if !stats.Persistent || stats.DataEntries == 0 || stats.ImageEntries == 0 || stats.DiskHits < 2 {
		t.Fatalf("unexpected cache stats after restart: %+v", stats)
	}
}

func TestSingleflightDeduplicatesConcurrentRequests(t *testing.T) {
	cfg, metaHits, imgHits := installCountingMockTransport(t, 25*time.Millisecond)
	prov := NewProviderWithCacheDir(t.TempDir())
	ctx := context.Background()

	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers*2)

	for i := 0; i < workers; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			it, err := prov.GetTMDBDetail(ctx, cfg, "tv", 95396)
			if err != nil || it.TmdbID != 95396 {
				errs <- fmt.Errorf("GetTMDBDetail err=%v id=%d", err, it.TmdbID)
			}
		}()
		go func() {
			defer wg.Done()
			res, err := prov.FetchImageEx(ctx, cfg, "https://mock-img.test/concurrent.jpg")
			if err != nil || len(res.Data) == 0 {
				errs <- fmt.Errorf("FetchImageEx err=%v len=%d", err, len(res.Data))
			}
		}()
	}
	wg.Wait()
	close(errs)

	for e := range errs {
		t.Fatal(e)
	}

	// /tv/95396 + /tv/95396/season/1 = 2 TMDB HTTP calls total across all 8 concurrent callers
	if got := metaHits.Load(); got != 2 {
		t.Fatalf("expected singleflight to collapse 8 concurrent detail calls into 2 upstream TMDB HTTP requests, got %d", got)
	}
	if got := imgHits.Load(); got != 1 {
		t.Fatalf("expected singleflight to collapse 8 concurrent image calls into 1 upstream HTTP request, got %d", got)
	}
}

func TestCacheBypassDisableAndScopedClear(t *testing.T) {
	cfg, metaHits, imgHits := installCountingMockTransport(t, 0)
	prov := NewProviderWithCacheDir(t.TempDir())
	ctx := context.Background()

	// Warm both data & image caches
	if _, err := prov.Search(ctx, cfg, "Severance", "tmdb", "tv"); err != nil {
		t.Fatalf("warm search: %v", err)
	}
	if _, err := prov.FetchImageEx(ctx, cfg, "https://mock-img.test/a.jpg"); err != nil {
		t.Fatalf("warm image: %v", err)
	}

	// Bypass cache should hit upstream and refresh cache
	beforeBypass := metaHits.Load()
	bypassRes, err := prov.Search(WithBypassCache(ctx), cfg, "Severance", "tmdb", "tv")
	if err != nil || bypassRes.CacheHit || metaHits.Load() <= beforeBypass {
		t.Fatalf("expected WithBypassCache to bypass cache and hit upstream: err=%v hit=%v", err, bypassRes.CacheHit)
	}

	// Scoped clear ("data") must keep cached images intact
	removedData, _ := prov.ClearCacheScope("data")
	if removedData == 0 {
		t.Fatalf("expected removedData > 0")
	}
	imgAfterDataClear, err := prov.FetchImageEx(ctx, cfg, "https://mock-img.test/a.jpg")
	if err != nil || imgAfterDataClear.CacheStatus != "HIT-MEM" || imgHits.Load() != 1 {
		t.Fatalf("expected image cache preserved after data-only clear, got status=%s hits=%d", imgAfterDataClear.CacheStatus, imgHits.Load())
	}

	// Scoped clear ("images") removes images
	removedImgs, freedImgs := prov.ClearCacheScope("images")
	if removedImgs == 0 || freedImgs == 0 {
		t.Fatalf("expected image clear to report removed=%d freed=%d", removedImgs, freedImgs)
	}

	// Disabling cache bypasses reads & writes
	disabled := false
	cfg.CacheEnabled = &disabled
	metaHits.Store(0)
	imgHits.Store(0)

	for i := 0; i < 2; i++ {
		r, err := prov.Search(ctx, cfg, "Severance", "tmdb", "tv")
		if err != nil || r.CacheHit {
			t.Fatalf("expected no cache hit when disabled")
		}
		imgRes, err := prov.FetchImageEx(ctx, cfg, "https://mock-img.test/a.jpg")
		if err != nil || imgRes.CacheStatus != "BYPASS" {
			t.Fatalf("expected BYPASS when disabled, got %s (err=%v)", imgRes.CacheStatus, err)
		}
	}
	if metaHits.Load() != 2 || imgHits.Load() != 2 {
		t.Fatalf("expected 2 upstream metadata & 2 image hits when disabled, got meta=%d img=%d", metaHits.Load(), imgHits.Load())
	}
}

func TestLRUEvictionPruneAndMutationIsolation(t *testing.T) {
	cfg, _, _ := installCountingMockTransport(t, 0)
	prov := NewProviderWithCacheDir(t.TempDir())
	ctx := context.Background()

	// Mutation isolation check on memory cache
	item1, err := prov.GetTMDBDetail(ctx, cfg, "tv", 95396)
	if err != nil {
		t.Fatalf("GetTMDBDetail: %v", err)
	}
	origGenre := item1.Genres[0]
	origEpTitle := item1.Seasons[0].Episodes[0].Title
	item1.Genres[0] = "MUTATED_GENRE"
	item1.Seasons[0].Episodes[0].Title = "MUTATED_EPISODE"

	item2, err := prov.GetTMDBDetail(ctx, cfg, "tv", 95396)
	if err != nil {
		t.Fatalf("GetTMDBDetail cached: %v", err)
	}
	if item2.Genres[0] != origGenre || item2.Seasons[0].Episodes[0].Title != origEpTitle {
		t.Fatalf("L1 memory cache leaked caller mutation: got genre=%q ep=%q", item2.Genres[0], item2.Seasons[0].Episodes[0].Title)
	}

	// Direct LRU eviction check (verify only oldest item is evicted, not whole map wiped)
	lru := newLRUCache[int](3, 0)
	now := time.Now()
	exp := now.Add(time.Hour)
	lru.set("k1", 1, 0, exp, now)
	lru.set("k2", 2, 0, exp, now)
	lru.set("k3", 3, 0, exp, now)
	_, _ = lru.get("k1", now) // refresh k1 so k2 becomes LRU
	lru.set("k4", 4, 0, exp, now)
	if lru.len() != 3 {
		t.Fatalf("expected LRU size 3, got %d", lru.len())
	}
	if _, ok := lru.get("k2", now); ok {
		t.Fatalf("expected least recently used k2 to be evicted")
	}
	if _, ok := lru.get("k1", now); !ok {
		t.Fatalf("expected recently touched k1 to remain cached")
	}

	// Prune expired entry check on Provider
	prov.storeCachedData(cfg, prov.currentGeneration(), "expired:test", dataFetchMeta{
		Category: "search",
		Source:   "tmdb",
		Label:    "expired",
	}, []model.CatalogSeriesItem{{Title: "Old"}}, 5*time.Millisecond)
	time.Sleep(20 * time.Millisecond)

	removedExp, _, _ := prov.PruneCache(cfg)
	if removedExp < 1 {
		t.Fatalf("expected PruneCache to remove expired entry, got removedExp=%d", removedExp)
	}
}
