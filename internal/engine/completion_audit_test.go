package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"jumai/internal/metadata"
	"jumai/internal/model"
	"jumai/internal/store"
)

func newCompletionTestService(t *testing.T) *Service {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	svc, err := NewService(st, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	return svc
}

func TestCompletionCreateEmptySeriesFoldersLifecycle(t *testing.T) {
	svc := newCompletionTestService(t)
	mediaRoot := filepath.Join(t.TempDir(), "media_library")
	if err := os.MkdirAll(mediaRoot, 0o755); err != nil {
		t.Fatalf("mkdir mediaRoot: %v", err)
	}

	if _, err := svc.AddRootFolder(mediaRoot, 0, 0); err != nil {
		t.Fatalf("AddRootFolder: %v", err)
	}

	created, _, _, err := svc.AddSeriesEx(AddSeriesInput{
		CatalogItem: model.CatalogSeriesItem{
			Title:             "星际回响",
			OriginalTitle:     "Starlight Echo",
			Year:              2026,
			MediaType:         "tv",
			SeriesType:        model.SeriesStandard,
			Status:            model.SeriesContinuing,
			SeasonsCount:      2,
			EpisodesPerSeason: 2,
		},
		QualityProfileID: "qp-1080-web",
		RootFolder:       mediaRoot,
		MonitorStrategy:  model.MonitorAll,
	})
	if err != nil {
		t.Fatalf("AddSeriesEx: %v", err)
	}

	naming := svc.GetBootstrapPayload().Workspace.Naming
	seriesRel := FormatSeriesFolder(naming.SeriesFolderFormat, created, naming.ReplaceIllegalCharacters)
	seriesDir := filepath.Join(mediaRoot, seriesRel)
	season1Dir := filepath.Join(seriesDir, FormatSeasonFolder(naming.SeasonFolderFormat, 1, naming.ReplaceIllegalCharacters))
	season2Dir := filepath.Join(seriesDir, FormatSeasonFolder(naming.SeasonFolderFormat, 2, naming.ReplaceIllegalCharacters))

	for _, wantDir := range []string{seriesDir, season1Dir, season2Dir} {
		st, statErr := os.Stat(wantDir)
		if statErr != nil || !st.IsDir() {
			t.Fatalf("expected physical empty directory %s to be auto-created, err=%v", wantDir, statErr)
		}
	}

	naming.CreateEmptySeriesFolders = false
	if _, _, err := svc.UpdateNamingConfig(naming); err != nil {
		t.Fatalf("UpdateNamingConfig(disable): %v", err)
	}

	second, _, _, err := svc.AddSeriesEx(AddSeriesInput{
		CatalogItem: model.CatalogSeriesItem{
			Title:             "深海迷航",
			OriginalTitle:     "Abyss Voyage",
			Year:              2025,
			MediaType:         "tv",
			SeriesType:        model.SeriesStandard,
			Status:            model.SeriesContinuing,
			SeasonsCount:      1,
			EpisodesPerSeason: 2,
		},
		QualityProfileID: "qp-1080-web",
		RootFolder:       mediaRoot,
		MonitorStrategy:  model.MonitorAll,
	})
	if err != nil {
		t.Fatalf("AddSeriesEx(second): %v", err)
	}

	secondDir := filepath.Join(mediaRoot, FormatSeriesFolder(naming.SeriesFolderFormat, second, naming.ReplaceIllegalCharacters))
	if _, statErr := os.Stat(secondDir); !os.IsNotExist(statErr) {
		t.Fatalf("expected no empty folder when CreateEmptySeriesFolders=false, got err=%v", statErr)
	}

	naming.CreateEmptySeriesFolders = true
	if _, _, err := svc.UpdateNamingConfig(naming); err != nil {
		t.Fatalf("UpdateNamingConfig(re-enable): %v", err)
	}
	secondS1Dir := filepath.Join(secondDir, FormatSeasonFolder(naming.SeasonFolderFormat, 1, naming.ReplaceIllegalCharacters))
	if st, statErr := os.Stat(secondS1Dir); statErr != nil || !st.IsDir() {
		t.Fatalf("expected backfilled empty season directory %s after re-enabling, err=%v", secondS1Dir, statErr)
	}
}

func TestCompletionLiveSearchIndexerRulesAndLanguageScoring(t *testing.T) {
	router := newMockDownloadRouter(t)
	var observedLimit string
	blockedHash := strings.Repeat("1", 40)
	goodZhHash := strings.Repeat("2", 40)
	goodEnHash := strings.Repeat("3", 40)
	nonFLHash := strings.Repeat("4", 40)
	noFlagHash := strings.Repeat("5", 40)

	router.register("pt-hdr.local", 9200, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("t") == "caps" {
			w.Header().Set("Content-Type", "application/xml")
			_, _ = w.Write([]byte(`<?xml version="1.0"?><caps><searching><search available="yes"/><tv-search available="yes"/></searching></caps>`))
			return
		}
		observedLimit = r.URL.Query().Get("limit")
		w.Header().Set("Content-Type", "application/rss+xml")
		pub := time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC1123Z)
		_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:torznab="http://torznab.com/schemas/2015/feed">
  <channel>
    <title>PT Test</title>
    <item>
      <title>Starlight.Echo.S01E01.2160p.WEB-DL.HDR.CHS.ENG-GRP</title>
      <link>magnet:?xt=urn:btih:%s</link>
      <pubDate>%s</pubDate>
      <torznab:attr name="seeders" value="45"/>
      <torznab:attr name="peers" value="50"/>
      <torznab:attr name="downloadvolumefactor" value="0"/>
      <torznab:attr name="infohash" value="%s"/>
    </item>
    <item>
      <title>Starlight.Echo.S01E01.2160p.WEB-DL.HDR.ENG-GRP</title>
      <link>magnet:?xt=urn:btih:%s</link>
      <pubDate>%s</pubDate>
      <torznab:attr name="seeders" value="45"/>
      <torznab:attr name="peers" value="50"/>
      <torznab:attr name="downloadvolumefactor" value="0"/>
      <torznab:attr name="infohash" value="%s"/>
    </item>
    <item>
      <title>Starlight.Echo.S01E01.2160p.WEB-DL.HDR.NonFree-GRP</title>
      <link>magnet:?xt=urn:btih:%s</link>
      <pubDate>%s</pubDate>
      <torznab:attr name="seeders" value="60"/>
      <torznab:attr name="peers" value="65"/>
      <torznab:attr name="downloadvolumefactor" value="1"/>
      <torznab:attr name="infohash" value="%s"/>
    </item>
    <item>
      <title>Starlight.Echo.S01E01.2160p.WEB-DL.SDR.CHS-GRP</title>
      <link>magnet:?xt=urn:btih:%s</link>
      <pubDate>%s</pubDate>
      <torznab:attr name="seeders" value="60"/>
      <torznab:attr name="peers" value="65"/>
      <torznab:attr name="downloadvolumefactor" value="0"/>
      <torznab:attr name="infohash" value="%s"/>
    </item>
    <item>
      <title>Starlight.Echo.S01E01.2160p.WEB-DL.HDR.BlockedHash-GRP</title>
      <link>magnet:?xt=urn:btih:%s</link>
      <pubDate>%s</pubDate>
      <torznab:attr name="seeders" value="80"/>
      <torznab:attr name="peers" value="85"/>
      <torznab:attr name="downloadvolumefactor" value="0"/>
      <torznab:attr name="infohash" value="%s"/>
    </item>
  </channel>
</rss>`,
			goodZhHash, pub, goodZhHash,
			goodEnHash, pub, goodEnHash,
			nonFLHash, pub, nonFLHash,
			noFlagHash, pub, noFlagHash,
			blockedHash, pub, blockedHash,
		)
	}))

	ser := model.Series{
		ID:            "ser-echo",
		Title:         "星际回响",
		OriginalTitle: "Starlight Echo",
		Year:          2026,
		SeriesType:    model.SeriesStandard,
	}
	ep := model.Episode{
		ID:            "ep-1",
		SeasonNumber:  1,
		EpisodeNumber: 1,
		Status:        model.EpisodeMissing,
	}
	prof := &model.QualityProfile{
		ID:               "qp-4k",
		Name:             "4K HDR 中字",
		Cutoff:           model.QualityWEBDL2160p,
		UpgradeAllowed:   true,
		AllowedQualities: []model.QualityTier{model.QualityWEBDL2160p, model.QualityWEBDL1080p},
		Language:         "中英双语",
	}
	ix := model.Indexer{
		ID:                      "idx-pt",
		Name:                    "PT-HDR",
		Implementation:          "Torznab",
		Protocol:                "Torrent",
		URL:                     "http://pt-hdr.local:9200",
		APIPath:                 "/api",
		Categories:              []int{5000},
		EnableInteractiveSearch: true,
		EnableAutomaticSearch:   true,
		FreeleechOnly:           true,
		RequiredFlags:           []string{"HDR"},
		QueryLimit:              17,
		TimeoutSeconds:          8,
		Priority:                10,
	}
	blk := []model.BlocklistItem{
		{
			ID:          "blk-hash",
			SeriesID:    "ser-echo",
			SourceTitle: "bad-release-" + blockedHash,
		},
	}

	cands, diags, _ := SearchLiveReleases(context.Background(), ser, ep, "", prof, []model.Indexer{ix}, blk, 5, false)
	if len(diags) != 1 || !diags[0].OK {
		t.Fatalf("expected healthy indexer diag, got %+v", diags)
	}
	if observedLimit != "17" {
		t.Fatalf("expected indexer QueryLimit=17 to be honored in HTTP request, got %q", observedLimit)
	}
	if len(cands) != 5 {
		t.Fatalf("expected 5 candidates returned, got %d", len(cands))
	}

	byHash := make(map[string]model.ReleaseCandidate, len(cands))
	for _, c := range cands {
		byHash[NormalizeInfoHash(c.InfoHash)] = c
	}

	zhRel := byHash[goodZhHash]
	enRel := byHash[goodEnHash]
	if len(zhRel.Rejections) != 0 || len(enRel.Rejections) != 0 {
		t.Fatalf("expected valid freeleech HDR releases to have 0 rejections, zh=%v en=%v", zhRel.Rejections, enRel.Rejections)
	}
	if zhRel.Score-enRel.Score != 35 {
		t.Fatalf("expected Chinese release to receive +35 language bonus over English release, got zh=%d en=%d", zhRel.Score, enRel.Score)
	}
	if len(byHash[nonFLHash].Rejections) == 0 || !strings.Contains(strings.Join(byHash[nonFLHash].Rejections, ";"), "Freeleech") {
		t.Fatalf("expected non-freeleech candidate to be rejected by FreeleechOnly, got %v", byHash[nonFLHash].Rejections)
	}
	if len(byHash[noFlagHash].Rejections) == 0 || !strings.Contains(strings.Join(byHash[noFlagHash].Rejections, ";"), "HDR") {
		t.Fatalf("expected SDR candidate to be rejected by RequiredFlags=[HDR], got %v", byHash[noFlagHash].Rejections)
	}
	if len(byHash[blockedHash].Rejections) == 0 || !strings.Contains(strings.Join(byHash[blockedHash].Rejections, ";"), "黑名单") {
		t.Fatalf("expected InfoHash-blocklisted candidate to be rejected, got %v", byHash[blockedHash].Rejections)
	}

	nowUnix := time.Now().Unix()
	usenetIdx := model.Indexer{
		Name:               "NZB-Delay",
		Protocol:           "Usenet",
		UsenetDelayMinutes: 30,
	}
	usenetRel := model.ReleaseCandidate{
		Title:         "Starlight.Echo.S01E01.1080p.WEB-DL",
		Protocol:      "Usenet",
		Quality:       model.QualityWEBDL1080p,
		DownloadURL:   "https://nzb.invalid/get/123.nzb",
		PublishedUnix: nowUnix - 5*60,
	}
	rejs := EvaluateLiveReleaseWithIndexer(usenetRel, usenetIdx, 1, prof, nil, ser.ID, "", nowUnix)
	if len(rejs) == 0 || !strings.Contains(strings.Join(rejs, ";"), "Usenet 传播延迟") {
		t.Fatalf("expected Usenet propagation delay rejection, got %v", rejs)
	}
}

func TestCompletionDownloadSubmitPrioritySeedingOverridesAndTagRouting(t *testing.T) {
	router := newMockDownloadRouter(t)

	var qbMu sync.Mutex
	qbFields := map[string]string{}
	var qbTopPrioHashes string
	testHash := strings.Repeat("ab", 20)

	router.register("qb-pt.local", 8080, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/api/v2/app/version"):
			_, _ = w.Write([]byte("v4.6.5"))
		case strings.HasSuffix(r.URL.Path, "/api/v2/torrents/add"):
			if err := r.ParseMultipartForm(2 << 20); err == nil && r.MultipartForm != nil {
				qbMu.Lock()
				for k, vals := range r.MultipartForm.Value {
					if len(vals) > 0 {
						qbFields[k] = vals[0]
					}
				}
				qbMu.Unlock()
			}
			_, _ = w.Write([]byte("Ok."))
		case strings.HasSuffix(r.URL.Path, "/api/v2/torrents/info"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `[{"hash":%q,"name":"Starlight.Echo.S01.Complete.2160p","state":"downloading","progress":0.1,"save_path":"/downloads"}]`, testHash)
		case strings.HasSuffix(r.URL.Path, "/api/v2/torrents/topPrio"):
			raw, _ := io.ReadAll(r.Body)
			vals, _ := url.ParseQuery(string(raw))
			qbMu.Lock()
			qbTopPrioHashes = vals.Get("hashes")
			qbMu.Unlock()
			_, _ = w.Write([]byte("Ok."))
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))

	qbClient := model.DownloadClient{
		ID:                   "dc-qb-pt",
		Name:                 "qB-PT",
		Implementation:       "qBittorrent",
		Protocol:             "Torrent",
		Host:                 "qb-pt.local",
		Port:                 8080,
		Category:             "tv",
		Tags:                 []string{"jumai"},
		RecentPriority:       "first",
		SeedRatioLimit:       1.2,
		SeedTimeLimitMinutes: 60,
		Enabled:              true,
		Priority:             5,
		Status:               "online",
	}
	ptIdx := model.Indexer{
		ID:                        "idx-mteam",
		Name:                      "M-Team",
		Implementation:            "Torznab",
		Protocol:                  "Torrent",
		URL:                       "https://pt.invalid",
		Categories:                []int{5000},
		SeedRatio:                 2.5,
		SeedTimeMinutes:           180,
		SeasonPackSeedTimeMinutes: 720,
		Tags:                      []string{"pt-vip"},
	}
	seasonPackRel := model.ReleaseCandidate{
		Title:     "Starlight.Echo.S01.Complete.2160p.WEB-DL",
		Indexer:   "M-Team",
		Protocol:  "Torrent",
		Quality:   model.QualityWEBDL2160p,
		InfoHash:  testHash,
		MagnetURL: "magnet:?xt=urn:btih:" + testHash,
	}

	sub, err := SubmitDownloadTask(context.Background(), qbClient, seasonPackRel, model.SeriesStandard, DownloadSubmitOptions{
		Indexer:    &ptIdx,
		SeriesTags: []string{"4k-hdr", "jumai"},
	})
	if err != nil {
		t.Fatalf("SubmitDownloadTask(qBittorrent): %v", err)
	}
	if sub.ExternalID != testHash {
		t.Fatalf("expected ExternalID=%s, got %s", testHash, sub.ExternalID)
	}

	qbMu.Lock()
	gotRatio := qbFields["ratioLimit"]
	gotSeedTime := qbFields["seedingTimeLimit"]
	gotTags := qbFields["tags"]
	gotTopPrio := qbTopPrioHashes
	qbMu.Unlock()

	if gotRatio != "2.50" {
		t.Fatalf("expected indexer SeedRatio=2.50 to override client 1.20, got %q", gotRatio)
	}
	if gotSeedTime != "720" {
		t.Fatalf("expected season-pack SeasonPackSeedTimeMinutes=720 to apply, got %q", gotSeedTime)
	}
	if gotTags != "jumai,pt-vip,4k-hdr" {
		t.Fatalf("expected deduplicated merged tags 'jumai,pt-vip,4k-hdr', got %q", gotTags)
	}
	if gotTopPrio != testHash {
		t.Fatalf("expected RecentPriority='first' to invoke /api/v2/torrents/topPrio with %s, got %q", testHash, gotTopPrio)
	}

	var trMu sync.Mutex
	var trMethods []string
	var trAddArgs map[string]any
	var trSetArgs map[string]any

	router.register("tr-pt.local", 9091, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method    string         `json:"method"`
			Arguments map[string]any `json:"arguments"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		trMu.Lock()
		trMethods = append(trMethods, req.Method)
		switch req.Method {
		case "torrent-add":
			trAddArgs = req.Arguments
		case "torrent-set":
			trSetArgs = req.Arguments
		}
		trMu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		if req.Method == "torrent-add" {
			_, _ = fmt.Fprintf(w, `{"result":"success","arguments":{"torrent-added":{"id":9,"hashString":%q,"name":"Ep01"}}}`, testHash)
			return
		}
		_, _ = w.Write([]byte(`{"result":"success","arguments":{}}`))
	}))

	trClient := model.DownloadClient{
		ID:             "dc-tr",
		Name:           "Transmission-High",
		Implementation: "Transmission",
		Protocol:       "Torrent",
		Host:           "tr-pt.local",
		Port:           9091,
		Tags:           []string{"nas"},
		RecentPriority: "first",
		Enabled:        true,
	}
	singleEpRel := model.ReleaseCandidate{
		Title:     "Starlight.Echo.S01E01.1080p.WEB-DL",
		Indexer:   "M-Team",
		Protocol:  "Torrent",
		Quality:   model.QualityWEBDL1080p,
		InfoHash:  testHash,
		MagnetURL: "magnet:?xt=urn:btih:" + testHash,
	}
	if _, err := SubmitDownloadTask(context.Background(), trClient, singleEpRel, model.SeriesStandard, DownloadSubmitOptions{
		Indexer:    &ptIdx,
		SeriesTags: []string{"scifi"},
	}); err != nil {
		t.Fatalf("SubmitDownloadTask(Transmission): %v", err)
	}

	trMu.Lock()
	methodsJoined := strings.Join(trMethods, ",")
	bwPrio := trAddArgs["bandwidthPriority"]
	ratioSet := trSetArgs["seedRatioLimit"]
	trMu.Unlock()
	if methodsJoined != "torrent-add,torrent-set,queue-move-top" {
		t.Fatalf("expected Transmission RPC sequence torrent-add,torrent-set,queue-move-top, got %q", methodsJoined)
	}
	if fmt.Sprintf("%v", bwPrio) != "1" || fmt.Sprintf("%v", ratioSet) != "2.5" {
		t.Fatalf("expected bandwidthPriority=1 and seedRatioLimit=2.5, got bw=%v ratio=%v", bwPrio, ratioSet)
	}

	// Aria2 single-episode seed-time=180 & changePosition POS_SET
	var ariaMethods []string
	router.register("aria2.local", 6800, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		ariaMethods = append(ariaMethods, req.Method)
		w.Header().Set("Content-Type", "application/json")
		if req.Method == "aria2.changePosition" {
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":"jumai-rpc","result":0}`))
			return
		}
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":"jumai-rpc","result":"gid-001"}`))
	}))
	ariaClient := model.DownloadClient{
		ID:             "dc-aria2",
		Name:           "Aria2",
		Implementation: "Aria2",
		Protocol:       "Torrent",
		Host:           "aria2.local",
		Port:           6800,
		RecentPriority: "first",
		Enabled:        true,
	}
	if _, err := SubmitDownloadTask(context.Background(), ariaClient, singleEpRel, model.SeriesStandard, DownloadSubmitOptions{
		Indexer: &ptIdx,
	}); err != nil {
		t.Fatalf("SubmitDownloadTask(Aria2): %v", err)
	}
	if strings.Join(ariaMethods, ",") != "aria2.addUri,aria2.changePosition" {
		t.Fatalf("expected Aria2 methods aria2.addUri,aria2.changePosition, got %v", ariaMethods)
	}

	// Tag-based download client routing in GrabRelease
	svc := newCompletionTestService(t)
	router.register("qb-untagged.local", 8081, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected submission to untagged client on path %s", r.URL.Path)
		w.WriteHeader(http.StatusInternalServerError)
	}))

	serCreated, _, _, err := svc.AddSeriesEx(AddSeriesInput{
		CatalogItem: model.CatalogSeriesItem{
			Title:             "标签分流测试剧",
			OriginalTitle:     "Tag Routing Show",
			Year:              2026,
			SeasonsCount:      1,
			EpisodesPerSeason: 1,
		},
		QualityProfileID: "qp-1080-web",
		RootFolder:       t.TempDir(),
		MonitorStrategy:  model.MonitorAll,
	})
	if err != nil {
		t.Fatalf("AddSeriesEx: %v", err)
	}
	wantTags := []string{"pt-vip", "4k-hdr"}
	updatedSer, err := svc.UpdateSeries(serCreated.ID, UpdateSeriesInput{Tags: &wantTags})
	if err != nil {
		t.Fatalf("UpdateSeries(Tags): %v", err)
	}
	if len(updatedSer.Tags) != 2 {
		t.Fatalf("expected normalized 2 tags on series, got %v", updatedSer.Tags)
	}

	svc.mu.Lock()
	svc.state.Workspace.Indexers = []model.Indexer{NormalizeIndexer(ptIdx)}
	svc.state.Workspace.DownloadClients = []model.DownloadClient{
		NormalizeDownloadClient(model.DownloadClient{
			ID:             "dc-default-first",
			Name:           "Default-Prio1",
			Implementation: "qBittorrent",
			Protocol:       "Torrent",
			Host:           "qb-untagged.local",
			Port:           8081,
			Tags:           []string{"public"},
			Enabled:        true,
			Priority:       1,
			Status:         "online",
		}),
		NormalizeDownloadClient(model.DownloadClient{
			ID:             "dc-tagged-pt",
			Name:           "Tagged-PT-Prio10",
			Implementation: "qBittorrent",
			Protocol:       "Torrent",
			Host:           "qb-pt.local",
			Port:           8080,
			Tags:           []string{"pt-vip", "4k-hdr"},
			RecentPriority: "first",
			Enabled:        true,
			Priority:       10,
			Status:         "online",
		}),
	}
	_ = svc.persistLocked()
	svc.mu.Unlock()

	epID := updatedSer.Seasons[0].Episodes[0].ID
	qItem, err := svc.GrabRelease(updatedSer.ID, epID, singleEpRel)
	if err != nil {
		t.Fatalf("GrabRelease: %v", err)
	}
	if qItem.DownloadClientID != "dc-tagged-pt" {
		t.Fatalf("expected tag routing to select dc-tagged-pt despite higher priority on Default-Prio1, got %s (%s)", qItem.DownloadClientID, qItem.DownloadClient)
	}
}

func TestCompletionDiskMissingFileCalibrationAndScheduledMetadataRefresh(t *testing.T) {
	metadata.SetCustomTransport(mockRoundTripper(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/tv/998877"):
			_, _ = rec.WriteString(`{
				"id": 998877,
				"name": "校准测试剧",
				"original_name": "Calibration Show",
				"first_air_date": "2026-01-10",
				"status": "Returning Series",
				"overview": "来自定时任务自动刷新的最新剧情简介",
				"vote_average": 8.7,
				"vote_count": 420,
				"genres": [{"id": 18, "name": "剧情"}],
				"networks": [{"name": "HBO"}],
				"number_of_seasons": 1,
				"seasons": [{"season_number": 1, "episode_count": 3, "air_date": "2026-01-10"}]
			}`)
		case strings.HasSuffix(r.URL.Path, "/tv/998877/season/1"):
			_, _ = rec.WriteString(`{
				"season_number": 1,
				"name": "Season 1",
				"episodes": [
					{"episode_number": 1, "name": "第 1 集", "air_date": "2026-01-10"},
					{"episode_number": 2, "name": "第 2 集", "air_date": "2026-01-17"},
					{"episode_number": 3, "name": "第 3 集：新公开", "air_date": "2026-01-24"}
				]
			}`)
		default:
			rec.WriteHeader(http.StatusNotFound)
		}
		resp := rec.Result()
		resp.Request = r
		return resp, nil
	}))
	t.Cleanup(func() { metadata.SetCustomTransport(nil) })

	svc := newCompletionTestService(t)
	rootDir := filepath.Join(t.TempDir(), "tv_root")
	if err := os.MkdirAll(rootDir, 0o755); err != nil {
		t.Fatalf("mkdir rootDir: %v", err)
	}
	rf, err := svc.AddRootFolder(rootDir, 0, 0)
	if err != nil {
		t.Fatalf("AddRootFolder: %v", err)
	}

	ep1Video := filepath.Join(rootDir, "Calibration.Show.S01E01.1080p.mkv")
	if err := os.WriteFile(ep1Video, make([]byte, 2048), 0o644); err != nil {
		t.Fatalf("write ep1Video: %v", err)
	}

	svc.mu.Lock()
	svc.state.Workspace.Metadata.TmdbEnabled = true
	svc.state.Workspace.Metadata.TmdbAPIKey = strings.Repeat("t", 12)
	svc.state.Workspace.Metadata.DoubanEnabled = false
	svc.state.Workspace.Naming.AutoRenameOnScan = false
	svc.state.Workspace.Series = []model.Series{
		{
			ID:               "ser-calib",
			Title:            "校准测试剧",
			OriginalTitle:    "Calibration Show",
			Year:             2026,
			MediaType:        "tv",
			Source:           model.MetadataSourceTMDB,
			TmdbID:           998877,
			Status:           model.SeriesContinuing,
			SeriesType:       model.SeriesStandard,
			Monitored:        true,
			QualityProfileID: "qp-1080-web",
			RootFolder:       rf.Path,
			Overview:         "旧简介",
			Seasons: []model.Season{
				{
					SeasonNumber: 1,
					Monitored:    true,
					Episodes: []model.Episode{
						{
							ID:            "ep-calib-1",
							SeasonNumber:  1,
							EpisodeNumber: 1,
							Title:         "第 1 集",
							AirDate:       "2026-01-10",
							Monitored:     true,
							Status:        model.EpisodeDownloaded,
							Quality:       model.QualityWEBDL1080p,
							SizeGB:        1.5,
							FilePath:      ep1Video,
						},
						{
							ID:            "ep-calib-2",
							SeasonNumber:  1,
							EpisodeNumber: 2,
							Title:         "第 2 集",
							AirDate:       "2026-01-17",
							Monitored:     true,
							Status:        model.EpisodeDownloaded,
							Quality:       model.QualityWEBDL1080p,
							FilePath:      "",
						},
					},
				},
			},
		},
	}
	_ = svc.persistLocked()
	svc.mu.Unlock()

	if err := os.Remove(ep1Video); err != nil {
		t.Fatalf("remove ep1Video: %v", err)
	}

	msg, err := svc.RunScheduledTask("task-refresh-series")
	if err != nil {
		t.Fatalf("RunScheduledTask(task-refresh-series): %v", err)
	}
	if !strings.Contains(msg, "更新在线元数据") || !strings.Contains(msg, "校准缺失磁盘文件") {
		t.Fatalf("expected task summary to report metadata sync & missing disk calibration, got %q", msg)
	}

	ws := svc.GetBootstrapPayload().Workspace
	gotSer := ws.Series[0]
	if gotSer.Overview != "来自定时任务自动刷新的最新剧情简介" {
		t.Fatalf("expected scheduled refresh to update series overview from TMDB, got %q", gotSer.Overview)
	}
	if len(gotSer.Seasons[0].Episodes) != 3 {
		t.Fatalf("expected TMDB hydration to append newly announced Episode 3, got %d episodes", len(gotSer.Seasons[0].Episodes))
	}
	ep1After := gotSer.Seasons[0].Episodes[0]
	if ep1After.Status != model.EpisodeMissing || ep1After.FilePath != "" || ep1After.Quality != "" {
		t.Fatalf("expected deleted disk file on S01E01 to reset to missing with empty FilePath, got %+v", ep1After)
	}
	ep2After := gotSer.Seasons[0].Episodes[1]
	if ep2After.Status != model.EpisodeMissing || ep2After.FilePath != "" {
		t.Fatalf("expected downloaded S01E02 without real disk file to reset to missing (not fabricate path), got %+v", ep2After)
	}

	svc.mu.Lock()
	svc.state.Workspace.RootFolders[0].Accessible = false
	svc.state.Workspace.Series[0].Seasons[0].Episodes[0].Status = model.EpisodeDownloaded
	svc.state.Workspace.Series[0].Seasons[0].Episodes[0].FilePath = filepath.Join(rootDir, "unmounted_nas_ep.mkv")
	svc.state.Workspace.Series[0].Seasons[0].Episodes[0].Quality = model.QualityWEBDL1080p
	today := FormatTodayISO(time.Now())
	resetCnt, _ := svc.reconcileSeriesDiskFilesLocked(nil, today, "Asia/Shanghai")
	epProtected := svc.state.Workspace.Series[0].Seasons[0].Episodes[0]
	svc.mu.Unlock()

	if resetCnt != 0 || epProtected.Status != model.EpisodeDownloaded {
		t.Fatalf("expected offline/unmounted RootFolder to preserve downloaded episode state, resetCnt=%d status=%s", resetCnt, epProtected.Status)
	}
}

func TestCompletionMultiAccountRealtimeNotificationNotLost(t *testing.T) {
	svc := newCompletionTestService(t)

	svc.mu.Lock()
	svc.state.Accounts = []model.UserAccount{
		{
			Profile: model.UserProfile{
				ID:       "usr-1",
				Username: "admin_daily",
				Role:     model.RoleAdmin,
				Timezone: "Asia/Shanghai",
				Notifications: model.NotificationPrefs{
					OnGrab:          true,
					DigestFrequency: model.DigestDaily,
				},
			},
		},
		{
			Profile: model.UserProfile{
				ID:       "usr-2",
				Username: "curator_rt",
				Role:     model.RoleCurator,
				Timezone: "Asia/Shanghai",
				Notifications: model.NotificationPrefs{
					OnGrab:          true,
					DigestFrequency: model.DigestRealtime,
				},
			},
		},
	}
	svc.state.Workspace.Notifications = nil
	svc.pushNotificationLocked("grab", "已抓取《星际回响》S01E01", "测试多账号实时通知保留", "ser-echo")
	notifs := append([]model.NotificationItem(nil), svc.state.Workspace.Notifications...)
	ownerBuffered := len(svc.state.Accounts[0].PendingDigest)
	svc.mu.Unlock()

	if len(notifs) != 1 {
		t.Fatalf("expected 1 in-app notification written when account 1 uses realtime and account 0 uses daily digest, got %d", len(notifs))
	}
	if ownerBuffered != 1 {
		t.Fatalf("expected account 0 daily digest buffer to hold 1 event, got %d", ownerBuffered)
	}
}
