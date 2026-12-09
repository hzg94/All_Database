package engine

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"jumai/internal/indexer"
	"jumai/internal/model"
	"jumai/internal/store"
)

func TestMatchesEpisodeBoundariesMultiEpAndAnimeSeasons(t *testing.T) {
	stdShow := model.Series{
		Title:         "深空轨道",
		OriginalTitle: "Deep Orbit",
		Year:          2026,
		SeriesType:    model.SeriesStandard,
	}
	ep1 := model.Episode{SeasonNumber: 1, EpisodeNumber: 1}
	ep2 := model.Episode{SeasonNumber: 1, EpisodeNumber: 2}
	ep10 := model.Episode{SeasonNumber: 1, EpisodeNumber: 10}

	// Must NOT false-match S01E01 against S01E010
	if indexer.MatchesEpisode("Deep.Orbit.S01E010.1080p.WEB-DL.mkv", stdShow, ep1) {
		t.Fatalf("expected S01E010 NOT to false-match S01E01")
	}
	if !indexer.MatchesEpisode("Deep.Orbit.S01E010.1080p.WEB-DL.mkv", stdShow, ep10) {
		t.Fatalf("expected S01E010 to match episode 10")
	}

	// Multi-episode premiere releases (S01E01E02 and S01E01-E02)
	if !indexer.MatchesEpisode("Deep.Orbit.S01E01E02.2160p.WEB-DL-FLUX.mkv", stdShow, ep1) ||
		!indexer.MatchesEpisode("Deep.Orbit.S01E01E02.2160p.WEB-DL-FLUX.mkv", stdShow, ep2) {
		t.Fatalf("expected S01E01E02 to match both ep1 and ep2")
	}
	if !indexer.MatchesEpisode("Deep.Orbit.S01E01-02.1080p.WEB-DL.mkv", stdShow, ep2) {
		t.Fatalf("expected S01E01-02 range to match ep2")
	}
	// Full-season 24-episode pack must NOT pretend to be a single episode match
	if indexer.MatchesEpisode("Deep.Orbit.S01E01-E24.1080p.WEB-DL.Complete", stdShow, ep1) {
		t.Fatalf("expected 24-episode pack S01E01-E24 not to match single-episode rule")
	}

	// Anime season isolation & v2 revision support
	anime := model.Series{
		Title:         "葬送的芙莉莲",
		OriginalTitle: "Sousou no Frieren",
		SeriesType:    model.SeriesAnime,
	}
	animeS1E4 := model.Episode{SeasonNumber: 1, EpisodeNumber: 4}
	animeS2E4 := model.Episode{SeasonNumber: 2, EpisodeNumber: 4}

	if !indexer.MatchesEpisode("[SubsPlease] Sousou no Frieren - 04v2 (1080p) [ABCD1234].mkv", anime, animeS1E4) {
		t.Fatalf("expected 04v2 anime release to match S1E4")
	}
	if indexer.MatchesEpisode("[ANi] 葬送的芙莉莲 第二季 - 04 [1080P][Baha][WEB-DL]", anime, animeS1E4) {
		t.Fatalf("expected explicit 第二季 release NOT to match Season 1 episode 4")
	}
	if !indexer.MatchesEpisode("[ANi] 葬送的芙莉莲 第二季 - 04 [1080P][Baha][WEB-DL]", anime, animeS2E4) {
		t.Fatalf("expected explicit 第二季 release to match Season 2 episode 4")
	}
}

func TestIncrementalRssSyncEndToEnd(t *testing.T) {
	router := newMockDownloadRouter(t)

	var (
		feedMu          sync.Mutex
		feedETag        = `"etag-rss-v1"`
		feedLastMod     = "Wed, 09 Dec 2026 08:00:00 GMT"
		feedItemsXML    string
		sawIfNoneMatch  string
		sawIfModSince   string
		nonRssPolledCnt int
	)

	hashEp1Low := "1111111111111111111111111111111111111111"
	hashEp1High := "2222222222222222222222222222222222222222"
	hashEp2 := "3333333333333333333333333333333333333333"
	hashEp3 := "4444444444444444444444444444444444444444"
	hashEp4 := "5555555555555555555555555555555555555555"
	hashEp2Upgrade := "6666666666666666666666666666666666666666"
	hashSeriesB := "7777777777777777777777777777777777777777"

	router.register("rss-primary.local", 9100, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		feedMu.Lock()
		inm := r.Header.Get("If-None-Match")
		ims := r.Header.Get("If-Modified-Since")
		sawIfNoneMatch = inm
		sawIfModSince = ims
		curETag := feedETag
		curLM := feedLastMod
		curXML := feedItemsXML
		feedMu.Unlock()

		if inm != "" && inm == curETag {
			w.Header().Set("ETag", curETag)
			w.Header().Set("Last-Modified", curLM)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
		if curETag != "" {
			w.Header().Set("ETag", curETag)
		}
		if curLM != "" {
			w.Header().Set("Last-Modified", curLM)
		}
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><rss version="2.0" xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel><title>PrimaryRSS</title>` + curXML + `</channel></rss>`))
	}))

	// Secondary indexer with EnableRss=false: must NEVER be polled during task-rss-sync
	router.register("search-only.local", 9101, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("t") == "caps" {
			_, _ = w.Write([]byte(`<?xml version="1.0"?><caps><server title="SearchOnly"/><searching><search available="yes"/></searching></caps>`))
			return
		}
		feedMu.Lock()
		nonRssPolledCnt++
		feedMu.Unlock()
		_, _ = w.Write([]byte(`<?xml version="1.0"?><rss version="2.0"><channel><title>SearchOnly</title></channel></rss>`))
	}))

	dataDir := t.TempDir()
	st, err := store.Open(dataDir)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	svc, err := NewService(st, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	// Configure initial feed with 3 missing episodes (testing removal of legacy 2-episode cap + multi-quality ranking)
	// plus an episode for Series B ("Quantum Harbor") not yet added to library!
	feedMu.Lock()
	feedItemsXML = fmt.Sprintf(`
		<item>
			<title>Nebula.Chronicles.S01E01.720p.WEB-DL-LOW</title>
			<guid>neb-e1-720</guid>
			<link>magnet:?xt=urn:btih:%s</link>
			<torznab:attr name="seeders" value="15"/>
		</item>
		<item>
			<title>Nebula.Chronicles.S01E01.1080p.WEB-DL-FLUX</title>
			<guid>neb-e1-1080</guid>
			<link>magnet:?xt=urn:btih:%s</link>
			<torznab:attr name="seeders" value="88"/>
			<torznab:attr name="downloadvolumefactor" value="0"/>
		</item>
		<item>
			<title>Nebula.Chronicles.S01E02.720p.WEB-DL-GRP</title>
			<guid>neb-e2-720</guid>
			<link>magnet:?xt=urn:btih:%s</link>
			<torznab:attr name="seeders" value="22"/>
		</item>
		<item>
			<title>Nebula.Chronicles.S01E03.1080p.WEB-DL-FLUX</title>
			<guid>neb-e3-1080</guid>
			<link>magnet:?xt=urn:btih:%s</link>
			<torznab:attr name="seeders" value="45"/>
		</item>
		<item>
			<title>Quantum.Harbor.S01E01.1080p.WEB-DL-NTb</title>
			<guid>qh-e1-1080</guid>
			<link>magnet:?xt=urn:btih:%s</link>
			<torznab:attr name="seeders" value="50"/>
		</item>
	`, hashEp1Low, hashEp1High, hashEp2, hashEp3, hashSeriesB)
	feedMu.Unlock()

	if _, err := svc.SaveIndexer(model.Indexer{
		Name:                    "Primary-RSS",
		Implementation:          "RSS",
		Protocol:                "Torrent",
		URL:                     "http://rss-primary.local:9100/rss.xml",
		Categories:              []int{5000},
		EnableRss:               true,
		EnableAutomaticSearch:   true,
		EnableInteractiveSearch: true,
		Priority:                10,
	}); err != nil {
		t.Fatalf("SaveIndexer(Primary-RSS): %v", err)
	}
	if _, err := svc.SaveIndexer(model.Indexer{
		Name:                    "SearchOnly-Torznab",
		Implementation:          "Torznab",
		Protocol:                "Torrent",
		URL:                     "http://search-only.local:9101",
		APIPath:                 "/api",
		Categories:              []int{5000},
		EnableRss:               false,
		EnableAutomaticSearch:   true,
		EnableInteractiveSearch: true,
		Priority:                5,
	}); err != nil {
		t.Fatalf("SaveIndexer(SearchOnly): %v", err)
	}

	seriesA, _, _, err := svc.AddSeriesEx(AddSeriesInput{
		CatalogItem: model.CatalogSeriesItem{
			Title:             "星云纪事",
			OriginalTitle:     "Nebula Chronicles",
			Year:              2026,
			SeriesType:        model.SeriesStandard,
			SeasonsCount:      1,
			EpisodesPerSeason: 4,
		},
		QualityProfileID: "qp-1080-web",
		RootFolder:       t.TempDir(),
		MonitorStrategy:  model.MonitorAll,
	})
	if err != nil {
		t.Fatalf("AddSeriesEx(seriesA): %v", err)
	}
	// Make all 4 episodes missing (in case episode 4 defaulted to upcoming)
	svc.mu.Lock()
	for k := range svc.state.Workspace.Series[0].Seasons[0].Episodes {
		svc.state.Workspace.Series[0].Seasons[0].Episodes[k].Status = model.EpisodeMissing
		svc.state.Workspace.Series[0].Seasons[0].Episodes[k].Monitored = true
	}
	_ = svc.persistLocked()
	svc.mu.Unlock()

	// Phase 1: Run RSS sync BEFORE configuring download client -> must defer matched items for retry!
	repNoDL, msgNoDL, err := svc.RunRssSync(context.Background(), RssSyncOptions{Trigger: "manual"})
	if err != nil {
		t.Fatalf("RunRssSync(no downloader) failed: %v", err)
	}
	if !strings.Contains(msgNoDL, "跳过自动抓取") || repNoDL.MatchedEpisodes != 3 || repNoDL.DeferredRetryItems == 0 {
		t.Fatalf("expected 3 matched episodes deferred when downloader missing, got msg=%q rep=%+v", msgNoDL, repNoDL)
	}

	// Phase 2: Bring qBittorrent online -> next incremental RSS sync MUST retry & grab all 3 episodes, picking 1080p over 720p for E01!
	mockQB := newStatefulMockQB()
	router.register("127.0.0.1", 18091, mockQB)
	if _, err := svc.SaveDownloadClient(model.DownloadClient{
		Name:           "RSS-qB",
		Implementation: "qBittorrent",
		Host:           "127.0.0.1",
		Port:           18091,
		Enabled:        true,
	}); err != nil {
		t.Fatalf("SaveDownloadClient: %v", err)
	}

	rep1, msg1, err := svc.RunRssSync(context.Background(), RssSyncOptions{Trigger: "manual"})
	if err != nil {
		t.Fatalf("RunRssSync(phase 2) failed: %v", err)
	}
	if rep1.GrabbedMissingCount != 3 || rep1.EnabledRssIndexers != 1 {
		t.Fatalf("expected 3 missing episodes grabbed from 1 RSS indexer, got msg=%q rep=%+v", msg1, rep1)
	}
	feedMu.Lock()
	if nonRssPolledCnt != 0 {
		feedMu.Unlock()
		t.Fatalf("expected EnableRss=false indexer never to be polled, got %d requests", nonRssPolledCnt)
	}
	feedMu.Unlock()

	// Verify E01 picked the higher-ranked 1080p Freeleech release (hashEp1High) rather than 720p (hashEp1Low)
	boot1 := svc.GetBootstrapPayload()
	foundEp1High := false
	for _, q := range boot1.Workspace.Queue {
		if q.SeasonNumber == 1 && q.EpisodeNumber == 1 && q.InfoHash == hashEp1High && q.Quality == model.QualityWEBDL1080p {
			foundEp1High = true
		}
	}
	if !foundEp1High {
		t.Fatalf("expected S01E01 to grab best 1080p candidate (%s), queue=%+v", hashEp1High, boot1.Workspace.Queue)
	}
	if boot1.Workspace.RssSync.SeenItemsCount != 5 {
		t.Fatalf("expected 5 seen items persisted in RssSync state, got %d", boot1.Workspace.RssSync.SeenItemsCount)
	}

	// Phase 3: Unchanged feed returns HTTP 304 Not Modified via If-None-Match
	rep304, msg304, err := svc.RunRssSync(context.Background(), RssSyncOptions{Trigger: "scheduled"})
	if err != nil {
		t.Fatalf("RunRssSync(304) failed: %v", err)
	}
	feedMu.Lock()
	gotINM, gotIMS := sawIfNoneMatch, sawIfModSince
	feedMu.Unlock()
	if gotINM != `"etag-rss-v1"` || gotIMS == "" {
		t.Fatalf("expected If-None-Match and If-Modified-Since headers sent, got INM=%q IMS=%q", gotINM, gotIMS)
	}
	if rep304.NotModifiedIndexers != 1 || rep304.IncrementalNewItems != 0 || rep304.GrabbedMissingCount != 0 {
		t.Fatalf("expected HTTP 304 short-circuit report, got msg=%q rep=%+v", msg304, rep304)
	}

	// Phase 4: Mark S01E02 as already downloaded @ WEBDL-720p (below cutoff WEBDL-1080p),
	// then publish 2 new items in feed v2: S01E04 (missing) + S01E02 1080p (cutoff upgrade) alongside old items!
	svc.mu.Lock()
	cleanQ := make([]model.QueueItem, 0, len(svc.state.Workspace.Queue))
	for _, q := range svc.state.Workspace.Queue {
		if !(q.SeriesID == seriesA.ID && q.EpisodeNumber == 2) {
			cleanQ = append(cleanQ, q)
		}
	}
	svc.state.Workspace.Queue = cleanQ
	svc.state.Workspace.Series[0].Seasons[0].Episodes[1].Status = model.EpisodeDownloaded
	svc.state.Workspace.Series[0].Seasons[0].Episodes[1].Quality = model.QualityWEBDL720p
	_ = svc.persistLocked()
	svc.mu.Unlock()

	feedMu.Lock()
	feedETag = `"etag-rss-v2"`
	feedItemsXML += fmt.Sprintf(`
		<item>
			<title>Nebula.Chronicles.S01E04.1080p.WEB-DL-FLUX</title>
			<guid>neb-e4-1080</guid>
			<link>magnet:?xt=urn:btih:%s</link>
			<torznab:attr name="seeders" value="60"/>
		</item>
		<item>
			<title>Nebula.Chronicles.S01E02.1080p.WEB-DL-PROPER</title>
			<guid>neb-e2-1080-upg</guid>
			<link>magnet:?xt=urn:btih:%s</link>
			<torznab:attr name="seeders" value="75"/>
		</item>
	`, hashEp4, hashEp2Upgrade)
	feedMu.Unlock()

	repDelta, msgDelta, err := svc.RunRssSync(context.Background(), RssSyncOptions{Trigger: "manual"})
	if err != nil {
		t.Fatalf("RunRssSync(delta) failed: %v", err)
	}
	if repDelta.SkippedSeenItems != 5 || repDelta.IncrementalNewItems != 2 {
		t.Fatalf("expected 5 skipped seen items and 2 incremental new items, got rep=%+v", repDelta)
	}
	if repDelta.GrabbedMissingCount != 1 || repDelta.GrabbedUpgradeCount != 1 {
		t.Fatalf("expected 1 missing grab (E04) + 1 cutoff upgrade grab (E02), got msg=%q rep=%+v", msgDelta, repDelta)
	}

	// Phase 5: Add newly monitored Series B ("Quantum Harbor") AFTER its RSS item was already seen in Phase 2!
	// Monotonic LibraryMonitorChangedUnix bump must bypass 304 and match Quantum Harbor S01E01 immediately (even within the same second)!
	if _, _, _, err := svc.AddSeriesEx(AddSeriesInput{
		CatalogItem: model.CatalogSeriesItem{
			Title:             "量子港湾",
			OriginalTitle:     "Quantum Harbor",
			Year:              2026,
			Status:            model.SeriesEnded,
			SeriesType:        model.SeriesStandard,
			SeasonsCount:      1,
			EpisodesPerSeason: 1,
		},
		QualityProfileID: "qp-1080-web",
		RootFolder:       t.TempDir(),
		MonitorStrategy:  model.MonitorAll,
	}); err != nil {
		t.Fatalf("AddSeriesEx(Quantum Harbor): %v", err)
	}

	repNewSeries, _, err := svc.RunRssSync(context.Background(), RssSyncOptions{Trigger: "manual"})
	if err != nil {
		t.Fatalf("RunRssSync(after adding Series B) failed: %v", err)
	}
	if repNewSeries.GrabbedMissingCount != 1 {
		t.Fatalf("expected newly monitored Series B S01E01 to be matched from existing RSS feed, got rep=%+v", repNewSeries)
	}

	// Phase 6: Verify SQLite persistence across service restart & automation interval sync
	if _, err := svc.UpdateAutomationConfig(model.AutomationConfig{
		AutoImportCompleted:    true,
		RssSyncIntervalMinutes: 8,
		MinSeeders:             3,
	}); err != nil {
		t.Fatalf("UpdateAutomationConfig: %v", err)
	}

	svcReloaded, err := NewService(st, nil)
	if err != nil {
		t.Fatalf("reload NewService: %v", err)
	}
	bootReloaded := svcReloaded.GetBootstrapPayload()
	if bootReloaded.Workspace.RssSync.SeenItemsCount != 7 || bootReloaded.Workspace.RssSync.LastReport == nil {
		t.Fatalf("expected persisted RssSync state (7 seen items + LastReport) across restart, got %+v", bootReloaded.Workspace.RssSync)
	}
	for _, task := range bootReloaded.SystemStatus.ScheduledTasks {
		if task.ID == "task-rss-sync" && task.IntervalMinutes != 8 {
			t.Fatalf("expected task-rss-sync IntervalMinutes synced to 8, got %d", task.IntervalMinutes)
		}
	}
}
