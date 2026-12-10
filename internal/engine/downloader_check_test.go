package engine

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"

	"jumai/internal/indexer"
	"jumai/internal/model"
	"jumai/internal/store"
)

type mockDownloadRouter struct {
	mu       sync.RWMutex
	handlers map[string]http.Handler
}

func newMockDownloadRouter(t *testing.T) *mockDownloadRouter {
	t.Helper()
	r := &mockDownloadRouter{
		handlers: make(map[string]http.Handler),
	}
	prevDL := CustomDownloadTransport
	prevIdx := indexer.CustomTransport
	CustomDownloadTransport = r
	indexer.CustomTransport = r
	t.Cleanup(func() {
		CustomDownloadTransport = prevDL
		indexer.CustomTransport = prevIdx
	})
	return r
}

func (r *mockDownloadRouter) register(host string, port int, h http.Handler) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.handlers[fmt.Sprintf("%s:%d", host, port)] = h
}

func (r *mockDownloadRouter) RoundTrip(req *http.Request) (*http.Response, error) {
	r.mu.RLock()
	h, ok := r.handlers[req.URL.Host]
	r.mu.RUnlock()
	if !ok {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	resp := rec.Result()
	resp.Request = req
	return resp, nil
}

func startMockQBServer(t *testing.T) (host string, port int) {
	t.Helper()
	router := newMockDownloadRouter(t)
	router.register("127.0.0.1", 18077, newStatefulMockQB())
	return "127.0.0.1", 18077
}

type statefulMockQB struct {
	mu          sync.Mutex
	torrents    map[string]*qbTorrentInfoRow
	order       []string
	deleteCalls []string
	pauseCalls  []string
	resumeCalls []string
}

func newStatefulMockQB() *statefulMockQB {
	return &statefulMockQB{
		torrents: make(map[string]*qbTorrentInfoRow),
	}
}

func (m *statefulMockQB) setTorrentProgress(hash string, progressFrac float64, dlspeed int64, eta int64, state, savePath, contentPath string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := strings.ToLower(hash)
	row, ok := m.torrents[h]
	if !ok {
		row = &qbTorrentInfoRow{
			Hash:       h,
			InfohashV1: h,
			Name:       h,
			Size:       1610612736,
			TotalSize:  1610612736,
		}
		m.torrents[h] = row
		m.order = append(m.order, h)
	}
	row.Progress = progressFrac
	row.Dlspeed = dlspeed
	row.Eta = eta
	row.State = state
	if savePath != "" {
		row.SavePath = savePath
	}
	if contentPath != "" {
		row.ContentPath = contentPath
	}
}

func (m *statefulMockQB) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/api/v2/auth/login":
		http.SetCookie(w, &http.Cookie{Name: "SID", Value: "mock-qb-sid", Path: "/"})
		_, _ = w.Write([]byte("Ok."))
	case "/api/v2/app/version":
		_, _ = w.Write([]byte("v4.6.7"))
	case "/api/v2/app/webapiVersion":
		_, _ = w.Write([]byte("2.9.3"))
	case "/api/v2/app/defaultSavePath":
		_, _ = w.Write([]byte("/downloads"))
	case "/api/v2/torrents/add":
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			http.Error(w, "bad multipart", http.StatusBadRequest)
			return
		}
		savePath := r.FormValue("savepath")
		if savePath == "" {
			savePath = "/downloads"
		}
		cat := r.FormValue("category")
		paused := r.FormValue("paused") == "true" || r.FormValue("stopped") == "true"
		state := "downloading"
		if paused {
			state = "pausedDL"
		}

		var hash, name string
		var size int64 = 1500 * 1024 * 1024
		if files := r.MultipartForm.File["torrents"]; len(files) > 0 {
			f, err := files[0].Open()
			if err == nil {
				raw, _ := io.ReadAll(f)
				_ = f.Close()
				if meta, ok := ParseTorrentBytesInfo(raw); ok {
					hash = meta.InfoHash
					name = meta.Name
					if meta.TotalSize > 0 {
						size = meta.TotalSize
					}
				}
			}
		}
		if hash == "" {
			urls := r.FormValue("urls")
			if urls == "" && r.MultipartForm != nil && len(r.MultipartForm.Value["urls"]) > 0 {
				urls = r.MultipartForm.Value["urls"][0]
			}
			hash = NormalizeInfoHash(urls)
			name = "Magnet-" + hash
		}
		if hash == "" {
			http.Error(w, fmt.Sprintf("Fails. form=%v", r.Form), http.StatusUnsupportedMediaType)
			return
		}

		m.mu.Lock()
		h := strings.ToLower(hash)
		if _, exists := m.torrents[h]; !exists {
			m.order = append(m.order, h)
		}
		m.torrents[h] = &qbTorrentInfoRow{
			Hash:        h,
			InfohashV1:  h,
			Name:        name,
			Size:        size,
			TotalSize:   size,
			Progress:    0.05,
			Dlspeed:     12 * 1024 * 1024,
			Eta:         180,
			State:       state,
			Category:    cat,
			SavePath:    savePath,
			ContentPath: filepath.Join(savePath, name),
			AddedOn:     1700000000 + int64(len(m.order)),
		}
		m.mu.Unlock()
		_, _ = w.Write([]byte("Ok."))

	case "/api/v2/torrents/info":
		filter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("hashes")))
		m.mu.Lock()
		rows := make([]qbTorrentInfoRow, 0, len(m.order))
		for _, h := range m.order {
			row, ok := m.torrents[h]
			if !ok {
				continue
			}
			if filter != "" && filter != h {
				continue
			}
			rows = append(rows, *row)
		}
		m.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(rows)

	case "/api/v2/torrents/pause", "/api/v2/torrents/stop":
		_ = r.ParseForm()
		h := strings.ToLower(strings.TrimSpace(r.FormValue("hashes")))
		m.mu.Lock()
		m.pauseCalls = append(m.pauseCalls, h)
		if row, ok := m.torrents[h]; ok {
			row.State = "pausedDL"
			row.Dlspeed = 0
		}
		m.mu.Unlock()
		w.WriteHeader(http.StatusOK)

	case "/api/v2/torrents/resume", "/api/v2/torrents/start":
		_ = r.ParseForm()
		h := strings.ToLower(strings.TrimSpace(r.FormValue("hashes")))
		m.mu.Lock()
		m.resumeCalls = append(m.resumeCalls, h)
		if row, ok := m.torrents[h]; ok {
			if row.Progress >= 1.0 {
				row.State = "uploading"
			} else {
				row.State = "downloading"
				row.Dlspeed = 15 * 1024 * 1024
			}
		}
		m.mu.Unlock()
		w.WriteHeader(http.StatusOK)

	case "/api/v2/torrents/delete":
		_ = r.ParseForm()
		h := strings.ToLower(strings.TrimSpace(r.FormValue("hashes")))
		delFiles := r.FormValue("deleteFiles")
		m.mu.Lock()
		m.deleteCalls = append(m.deleteCalls, fmt.Sprintf("%s:deleteFiles=%s", h, delFiles))
		delete(m.torrents, h)
		m.mu.Unlock()
		w.WriteHeader(http.StatusOK)

	default:
		http.NotFound(w, r)
	}
}

func buildSyntheticTorrentBytes(name string, fileLength int64) (raw []byte, expectedInfoHash string) {
	infoDict := fmt.Sprintf("d6:lengthi%de4:name%d:%s12:piece lengthi262144e6:pieces20:01234567890123456789e", fileLength, len(name), name)
	sum := sha1.Sum([]byte(infoDict))
	expectedInfoHash = hex.EncodeToString(sum[:])
	full := fmt.Sprintf("d8:announce27:http://tracker.local/announ4:info%se", infoDict)
	return []byte(full), expectedInfoHash
}

func TestDownloadTasksRequireEnabledOnlineProtocolMatchedClient(t *testing.T) {
	router := newMockDownloadRouter(t)

	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store failed: %v", err)
	}
	defer func() { _ = st.Close() }()

	svc, err := NewService(st, nil)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	created, queued, warn, err := svc.AddSeriesEx(AddSeriesInput{
		CatalogItem: model.CatalogSeriesItem{
			Title:             "下载校验测试剧",
			OriginalTitle:     "Downloader Check Show",
			Year:              2026,
			SeriesType:        model.SeriesStandard,
			SeasonsCount:      1,
			EpisodesPerSeason: 2,
		},
		QualityProfileID: "qp-1080-web",
		RootFolder:       t.TempDir(),
		MonitorStrategy:  model.MonitorAll,
		SearchMissingNow: true,
	})
	if err != nil {
		t.Fatalf("AddSeriesEx failed: %v", err)
	}
	if queued != 0 || warn == "" {
		t.Fatalf("expected queued=0 and warning when no downloader exists, got queued=%d warn=%q", queued, warn)
	}

	ep1ID := created.Seasons[0].Episodes[0].ID
	testHash := "0123456789abcdef0123456789abcdef01234567"
	rel := model.ReleaseCandidate{
		ID:        "rel-1",
		Title:     "Downloader.Check.Show.S01E01.1080p.WEB-DL.mkv",
		Indexer:   "TestIdx",
		Protocol:  "Torrent",
		Quality:   model.QualityWEBDL1080p,
		SizeGB:    1.5,
		InfoHash:  testHash,
		MagnetURL: "magnet:?xt=urn:btih:" + testHash + "&dn=Downloader.Check.Show.S01E01",
	}

	assertValidationErr := func(name string, gotErr error, substr string) {
		t.Helper()
		if !errors.Is(gotErr, ErrValidation) {
			t.Fatalf("%s: expected ErrValidation, got %v", name, gotErr)
		}
		if substr != "" && !strings.Contains(gotErr.Error(), substr) {
			t.Fatalf("%s: expected error containing %q, got %v", name, substr, gotErr)
		}
	}

	// 1. No download clients configured
	_, err = svc.GrabRelease(created.ID, ep1ID, rel)
	assertValidationErr("GrabRelease(no client)", err, "尚未配置任何下载器")

	_, _, err = svc.AutoSearchEpisode(created.ID, ep1ID)
	assertValidationErr("AutoSearchEpisode(no client)", err, "尚未配置任何下载器")

	_, err = svc.SearchSeriesMissing(created.ID)
	assertValidationErr("SearchSeriesMissing(no client)", err, "尚未配置任何下载器")

	_, err = svc.SearchSeasonMissing(created.ID, 1)
	assertValidationErr("SearchSeasonMissing(no client)", err, "尚未配置任何下载器")

	_, err = svc.SearchAllMissing()
	assertValidationErr("SearchAllMissing(no client)", err, "尚未配置任何下载器")

	_, err = svc.SearchAllCutoffUnmet()
	assertValidationErr("SearchAllCutoffUnmet(no client)", err, "尚未配置任何下载器")

	router.register("rss-mock.local", 9117, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>MockRSS</title><item><title>Downloader.Check.Show.S01E01.1080p.WEB-DL</title><link>magnet:?xt=urn:btih:` + testHash + `</link></item></channel></rss>`))
	}))
	if _, err := svc.SaveIndexer(model.Indexer{
		Name:                    "Mock-RSS",
		Implementation:          "RSS",
		Protocol:                "Torrent",
		URL:                     "http://rss-mock.local:9117/rss.xml",
		Categories:              []int{5000},
		EnableRss:               true,
		EnableAutomaticSearch:   true,
		EnableInteractiveSearch: true,
	}); err != nil {
		t.Fatalf("SaveIndexer(Mock-RSS) failed: %v", err)
	}

	rssRes, err := svc.RunScheduledTask("task-rss-sync")
	if err != nil {
		t.Fatalf("RunScheduledTask(task-rss-sync) failed: %v", err)
	}
	if !strings.Contains(rssRes, "跳过自动抓取") {
		t.Fatalf("expected rss task to report skipped due to missing downloader, got %q", rssRes)
	}
	if len(svc.GetBootstrapPayload().Workspace.Queue) != 0 {
		t.Fatalf("expected 0 queue items when no downloader exists")
	}

	// 2. Unreachable (closed-port) download client -> offline
	deadDC, err := svc.SaveDownloadClient(model.DownloadClient{
		Name:           "Offline-qB",
		Implementation: "qBittorrent",
		Host:           "127.0.0.1",
		Port:           19999,
		Enabled:        true,
	})
	if err != nil {
		t.Fatalf("SaveDownloadClient(offline) failed: %v", err)
	}
	if deadDC.Status != "offline" {
		t.Fatalf("expected offline status on unreachable port, got %s", deadDC.Status)
	}
	_, err = svc.GrabRelease(created.ID, ep1ID, rel)
	assertValidationErr("GrabRelease(offline client)", err, "没有连通在线的 Torrent 下载器")

	// 3. Disable all clients
	deadDC.Enabled = false
	if _, err := svc.SaveDownloadClient(deadDC); err != nil {
		t.Fatalf("SaveDownloadClient(disable) failed: %v", err)
	}
	_, err = svc.GrabRelease(created.ID, ep1ID, rel)
	assertValidationErr("GrabRelease(disabled client)", err, "所有下载器均已停用")

	// 4. Online SABnzbd (Usenet) only -> Torrent protocol mismatch rejection
	router.register("127.0.0.1", 18085, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"queue":{"version":"4.3.2","diskspace1":"120.5"}}`))
			return
		}
		http.NotFound(w, r)
	}))
	sabDC, err := svc.SaveDownloadClient(model.DownloadClient{
		Name:           "Online-SAB",
		Implementation: "SABnzbd",
		Host:           "127.0.0.1",
		Port:           18085,
		APIKey:         "sab-test-key",
		Enabled:        true,
	})
	if err != nil {
		t.Fatalf("SaveDownloadClient(SAB) failed: %v", err)
	}
	if sabDC.Status != "online" {
		t.Fatalf("expected SABnzbd online, got %s (%s)", sabDC.Status, sabDC.LastMessage)
	}
	_, err = svc.GrabRelease(created.ID, ep1ID, rel)
	assertValidationErr("GrabRelease(protocol mismatch)", err, "Torrent")

	// 5. Reject Torrent release without magnet/torrent URL or infoHash (no fake grab!)
	mockQB := newStatefulMockQB()
	router.register("127.0.0.1", 18080, mockQB)
	qbDC, err := svc.SaveDownloadClient(model.DownloadClient{
		Name:           "Online-qB",
		Implementation: "qBittorrent",
		Host:           "127.0.0.1",
		Port:           18080,
		Enabled:        true,
	})
	if err != nil {
		t.Fatalf("SaveDownloadClient(qB) failed: %v", err)
	}
	if qbDC.Status != "online" {
		t.Fatalf("expected qBittorrent online, got %s (%s)", qbDC.Status, qbDC.LastMessage)
	}

	_, err = svc.GrabRelease(created.ID, ep1ID, model.ReleaseCandidate{
		ID:       "rel-empty",
		Title:    "Empty.No.Link.S01E01.1080p.mkv",
		Indexer:  "TestIdx",
		Protocol: "Torrent",
		Quality:  model.QualityWEBDL1080p,
	})
	assertValidationErr("GrabRelease(missing magnet/downloadUrl)", err, "缺少有效的磁力链接")

	// 6. Real GrabRelease pushes magnet over RPC to qBittorrent
	qItem, err := svc.GrabRelease(created.ID, ep1ID, rel)
	if err != nil {
		t.Fatalf("GrabRelease(online client) failed: %v", err)
	}
	if qItem.DownloadClient != "Online-qB" || qItem.ExternalID != testHash || qItem.Status != "downloading" {
		t.Fatalf("unexpected queue item: %+v", qItem)
	}

	// 7. Pause task via real RPC, delete qB client, then try resuming -> must reject
	if err := svc.ToggleQueuePause(qItem.ID); err != nil {
		t.Fatalf("ToggleQueuePause(pause) failed: %v", err)
	}
	if len(mockQB.pauseCalls) != 1 || mockQB.pauseCalls[0] != testHash {
		t.Fatalf("expected real RPC pause call for %s, got %+v", testHash, mockQB.pauseCalls)
	}
	if err := svc.DeleteDownloadClient(qbDC.ID); err != nil {
		t.Fatalf("DeleteDownloadClient failed: %v", err)
	}
	err = svc.ToggleQueuePause(qItem.ID)
	assertValidationErr("ToggleQueuePause(resume without Torrent client)", err, "Torrent")

	// Re-add online qB client -> resume succeeds over RPC, then disabling qB pauses active sync
	qbDC2, err := svc.SaveDownloadClient(model.DownloadClient{
		Name:           "Online-qB-18080",
		Implementation: "qBittorrent",
		Host:           "127.0.0.1",
		Port:           18080,
		Enabled:        true,
	})
	if err != nil {
		t.Fatalf("re-add qB failed: %v", err)
	}
	if err := svc.ToggleQueuePause(qItem.ID); err != nil {
		t.Fatalf("ToggleQueuePause(resume with online client) failed: %v", err)
	}
	if len(mockQB.resumeCalls) != 1 || mockQB.resumeCalls[0] != testHash {
		t.Fatalf("expected real RPC resume call for %s, got %+v", testHash, mockQB.resumeCalls)
	}

	qbDC2.Enabled = false
	if _, err := svc.SaveDownloadClient(qbDC2); err != nil {
		t.Fatalf("disable qB2 failed: %v", err)
	}
	svc.TickQueueSimulation()
	bootAfterTick := svc.GetBootstrapPayload()
	if len(bootAfterTick.Workspace.Queue) != 1 || bootAfterTick.Workspace.Queue[0].Status != "paused" {
		t.Fatalf("expected active download paused when client disabled, got %+v", bootAfterTick.Workspace.Queue)
	}
}

func TestRealDownloadLifecycleAndPhysicalImport(t *testing.T) {
	router := newMockDownloadRouter(t)

	libraryRoot := filepath.Join(t.TempDir(), "media-library")
	localDownloadsDir := filepath.Join(t.TempDir(), "nas-downloads")
	if err := os.MkdirAll(libraryRoot, 0o755); err != nil {
		t.Fatalf("mkdir libraryRoot: %v", err)
	}
	if err := os.MkdirAll(localDownloadsDir, 0o755); err != nil {
		t.Fatalf("mkdir localDownloadsDir: %v", err)
	}

	// Build real bencoded .torrent file & register torrent / Prowlarr 302 redirect server
	torrentBytesEp1, hashEp1 := buildSyntheticTorrentBytes("Star.Voyage.S01E01.1080p.WEB-DL-FLUX", 1800*1024*1024)
	hashEp2 := "fedcba9876543210fedcba9876543210fedcba98"

	router.register("indexer.local", 9696, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/download/ep1.torrent":
			w.Header().Set("Content-Type", "application/x-bittorrent")
			_, _ = w.Write(torrentBytesEp1)
		case "/prowlarr/redirect-ep2":
			w.Header().Set("Location", "magnet:?xt=urn:btih:"+hashEp2+"&dn=Star.Voyage.S01E02.1080p.WEB-DL-FLUX")
			w.WriteHeader(http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))

	mockQB := newStatefulMockQB()
	router.register("127.0.0.1", 18081, mockQB)

	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	svc, err := NewService(st, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	if _, err := svc.AddRootFolder(libraryRoot, 0, 0); err != nil {
		t.Fatalf("AddRootFolder: %v", err)
	}

	// Configure qBittorrent with RemotePath (/downloads) -> LocalPath (localDownloadsDir), preserving seeding (RemoveCompletedDownloads=false)
	qbClient, err := svc.SaveDownloadClient(model.DownloadClient{
		Name:                     "NAS-qBittorrent",
		Implementation:           "qBittorrent",
		Host:                     "127.0.0.1",
		Port:                     18081,
		Category:                 "tv-jumai",
		SavePath:                 "/downloads",
		RemotePath:               "/downloads",
		LocalPath:                localDownloadsDir,
		RemoveCompletedDownloads: false,
		Enabled:                  true,
	})
	if err != nil {
		t.Fatalf("SaveDownloadClient: %v", err)
	}

	series, _, _, err := svc.AddSeriesEx(AddSeriesInput{
		CatalogItem: model.CatalogSeriesItem{
			Title:             "星际远航",
			OriginalTitle:     "Star Voyage",
			Year:              2026,
			SeriesType:        model.SeriesStandard,
			SeasonsCount:      1,
			EpisodesPerSeason: 3,
		},
		QualityProfileID: "qp-1080-web",
		RootFolder:       libraryRoot,
		MonitorStrategy:  model.MonitorAll,
	})
	if err != nil {
		t.Fatalf("AddSeriesEx: %v", err)
	}
	ep1ID := series.Seasons[0].Episodes[0].ID
	ep2ID := series.Seasons[0].Episodes[1].ID
	ep3ID := series.Seasons[0].Episodes[2].ID

	// Case A: Grab Episode 1 via HTTP .torrent URL -> verifies Bencode SHA-1 InfoHash extraction & multipart upload
	q1, err := svc.GrabRelease(series.ID, ep1ID, model.ReleaseCandidate{
		ID:          "rel-ep1",
		Title:       "Star.Voyage.S01E01.1080p.WEB-DL-FLUX",
		Indexer:     "LocalTorznab",
		Protocol:    "Torrent",
		Quality:     model.QualityWEBDL1080p,
		DownloadURL: "http://indexer.local:9696/download/ep1.torrent",
	})
	if err != nil {
		t.Fatalf("GrabRelease(.torrent) failed: %v", err)
	}
	if q1.InfoHash != hashEp1 || q1.ExternalID != hashEp1 {
		t.Fatalf("expected Bencode SHA-1 infoHash %s, got infoHash=%s externalID=%s", hashEp1, q1.InfoHash, q1.ExternalID)
	}

	// Attempt premature manual import before 100% completion -> must fail cleanly with real progress message
	if impErr := svc.CompleteQueueImport(q1.ID); !errors.Is(impErr, ErrValidation) || !strings.Contains(impErr.Error(), "尚未下载完成") {
		t.Fatalf("expected premature import validation error, got: %v", impErr)
	}

	// Advance live progress on qBittorrent to 45.5% @ 20 MB/s and sync
	mockQB.setTorrentProgress(hashEp1, 0.455, 20*1024*1024, 65, "downloading", "/downloads", "/downloads/Star.Voyage.S01E01.1080p.WEB-DL-FLUX")
	synced, imported, err := svc.SyncDownloadQueue()
	if err != nil || synced != 1 || imported != 0 {
		t.Fatalf("SyncDownloadQueue mid-flight failed: synced=%d imported=%d err=%v", synced, imported, err)
	}
	curQ := svc.GetBootstrapPayload().Workspace.Queue[0]
	if curQ.Progress != 45.5 || curQ.SpeedMBps != 20 || curQ.EtaMinutes != 2 {
		t.Fatalf("expected live progress=45.5 speed=20 eta=2, got %+v", curQ)
	}

	// Create actual completed files in localDownloadsDir (matching RemotePath "/downloads/Star.Voyage.S01E01.1080p.WEB-DL-FLUX")
	ep1DownloadFolder := filepath.Join(localDownloadsDir, "Star.Voyage.S01E01.1080p.WEB-DL-FLUX")
	if err := os.MkdirAll(ep1DownloadFolder, 0o755); err != nil {
		t.Fatalf("mkdir ep1DownloadFolder: %v", err)
	}
	srcEp1Video := filepath.Join(ep1DownloadFolder, "Star.Voyage.S01E01.1080p.WEB-DL-FLUX.mkv")
	srcEp1Sub := filepath.Join(ep1DownloadFolder, "Star.Voyage.S01E01.1080p.WEB-DL-FLUX.zh-CN.ass")
	srcEp1Sample := filepath.Join(ep1DownloadFolder, "Star.Voyage.S01E01.sample.mkv")
	_ = os.WriteFile(srcEp1Video, []byte("real-ep1-video-binary-stream-1080p"), 0o644)
	_ = os.WriteFile(srcEp1Sub, []byte("[Script Info]\nTitle: Ep1 Chinese Sub"), 0o644)
	_ = os.WriteFile(srcEp1Sample, []byte("tiny-sample-should-be-ignored"), 0o644)

	// Mark torrent 100% completed (seeding) in qBittorrent -> SyncDownloadQueue must auto-hardlink video + sidecar into library!
	mockQB.setTorrentProgress(hashEp1, 1.0, 0, 0, "uploading", "/downloads", "/downloads/Star.Voyage.S01E01.1080p.WEB-DL-FLUX")
	synced, imported, err = svc.SyncDownloadQueue()
	if err != nil || imported != 1 {
		t.Fatalf("expected auto-import of completed torrent (synced=%d imported=%d err=%v)", synced, imported, err)
	}

	boot := svc.GetBootstrapPayload()
	if len(boot.Workspace.Queue) != 0 {
		t.Fatalf("expected queue empty after auto-import, got %+v", boot.Workspace.Queue)
	}
	importedEp1 := boot.Workspace.Series[0].Seasons[0].Episodes[0]
	if importedEp1.Status != model.EpisodeDownloaded || importedEp1.FilePath == "" {
		t.Fatalf("expected ep1 status=downloaded with FilePath, got %+v", importedEp1)
	}
	dstInfo, err := os.Stat(importedEp1.FilePath)
	if err != nil {
		t.Fatalf("expected physical imported file at %s: %v", importedEp1.FilePath, err)
	}
	srcInfo, err := os.Stat(srcEp1Video)
	if err != nil {
		t.Fatalf("expected seeding source file preserved at %s: %v", srcEp1Video, err)
	}
	if !os.SameFile(srcInfo, dstInfo) {
		t.Fatalf("expected physical hardlink (same inode) between %s and %s", srcEp1Video, importedEp1.FilePath)
	}
	expectedSubPath := strings.TrimSuffix(importedEp1.FilePath, ".mkv") + ".zh-CN.ass"
	if _, err := os.Stat(expectedSubPath); err != nil {
		t.Fatalf("expected sidecar subtitle imported to %s: %v", expectedSubPath, err)
	}

	// Case B: Enable RemoveCompletedDownloads=true and grab Episode 2 via Prowlarr 302 magnet: redirect
	qbClient.RemoveCompletedDownloads = true
	if _, err := svc.SaveDownloadClient(qbClient); err != nil {
		t.Fatalf("update qbClient RemoveCompletedDownloads: %v", err)
	}

	q2, err := svc.GrabRelease(series.ID, ep2ID, model.ReleaseCandidate{
		ID:          "rel-ep2",
		Title:       "Star.Voyage.S01E02.1080p.WEB-DL-FLUX",
		Indexer:     "Prowlarr",
		Protocol:    "Torrent",
		Quality:     model.QualityWEBDL1080p,
		DownloadURL: "http://indexer.local:9696/prowlarr/redirect-ep2",
	})
	if err != nil {
		t.Fatalf("GrabRelease(302 magnet redirect) failed: %v", err)
	}
	if q2.InfoHash != hashEp2 {
		t.Fatalf("expected redirected magnet infoHash %s, got %s", hashEp2, q2.InfoHash)
	}

	srcEp2Video := filepath.Join(localDownloadsDir, "Star.Voyage.S01E02.1080p.WEB-DL-FLUX.mp4")
	_ = os.WriteFile(srcEp2Video, []byte("real-ep2-mp4-video-stream"), 0o644)
	mockQB.setTorrentProgress(hashEp2, 1.0, 0, 0, "pausedUP", "/downloads", "/downloads/Star.Voyage.S01E02.1080p.WEB-DL-FLUX.mp4")

	_, imported2, err := svc.SyncDownloadQueue()
	if err != nil || imported2 != 1 {
		t.Fatalf("expected ep2 move-import, got imported=%d err=%v", imported2, err)
	}
	importedEp2 := svc.GetBootstrapPayload().Workspace.Series[0].Seasons[0].Episodes[1]
	if _, err := os.Stat(importedEp2.FilePath); err != nil {
		t.Fatalf("expected moved ep2 file in library at %s: %v", importedEp2.FilePath, err)
	}
	if _, err := os.Stat(srcEp2Video); !os.IsNotExist(err) {
		t.Fatalf("expected source file moved away when RemoveCompletedDownloads=true, stat err=%v", err)
	}
	if len(mockQB.deleteCalls) == 0 || !strings.Contains(mockQB.deleteCalls[0], hashEp2+":deleteFiles=true") {
		t.Fatalf("expected post-import qBittorrent delete RPC call, got %+v", mockQB.deleteCalls)
	}

	// Case C: Aria2 JSON-RPC with token auth + magnet followedBy GID resolution + RemoveQueueItem RPC
	_ = svc.DeleteDownloadClient(qbClient.ID)
	hashEp3 := "abcdef0123456789abcdef0123456789abcdef01"
	var aria2RemovedGID string
	router.register("127.0.0.1", 16800, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     any   `json:"id"`
			Method string `json:"method"`
			Params []any `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if len(req.Params) == 0 || req.Params[0] != "token:aria2-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":"1","error":{"code":1,"message":"Unauthorized"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "aria2.getVersion":
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":"1","result":{"version":"1.37.0"}}`))
		case "aria2.addUri":
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":"1","result":"gid-meta-0001"}`))
		case "aria2.tellStatus":
			gid, _ := req.Params[1].(string)
			if gid == "gid-meta-0001" {
				_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":"1","result":{"gid":"gid-meta-0001","status":"complete","totalLength":"0","completedLength":"0","followedBy":["gid-real-0002"]}}`))
			} else {
				_, _ = w.Write([]byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":"1","result":{"gid":"gid-real-0002","status":"active","totalLength":"1000000000","completedLength":"500000000","downloadSpeed":"10485760","infoHash":"%s","dir":"/downloads","bittorrent":{"info":{"name":"Star.Voyage.S01E03"}}}}`, hashEp3)))
			}
		case "aria2.tellActive", "aria2.tellWaiting", "aria2.tellStopped":
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":"1","result":[]}`))
		case "aria2.forceRemove":
			aria2RemovedGID, _ = req.Params[1].(string)
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":"1","result":"gid-real-0002"}`))
		case "aria2.removeDownloadResult":
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":"1","result":"OK"}`))
		}
	}))

	ariaDC, err := svc.SaveDownloadClient(model.DownloadClient{
		Name:           "Aria2-RPC",
		Implementation: "Aria2",
		Host:           "127.0.0.1",
		Port:           16800,
		APIKey:         "aria2-secret",
		SavePath:       "/downloads",
		Enabled:        true,
	})
	if err != nil || ariaDC.Status != "online" {
		t.Fatalf("SaveDownloadClient(Aria2) failed: status=%s err=%v", ariaDC.Status, err)
	}

	q3, err := svc.GrabRelease(series.ID, ep3ID, model.ReleaseCandidate{
		ID:        "rel-ep3",
		Title:     "Star.Voyage.S01E03.1080p.WEB-DL",
		Indexer:   "Nyaa",
		Protocol:  "Torrent",
		Quality:   model.QualityWEBDL1080p,
		MagnetURL: "magnet:?xt=urn:btih:" + hashEp3,
	})
	if err != nil || q3.ExternalID != "gid-meta-0001" {
		t.Fatalf("GrabRelease(Aria2) unexpected: q=%+v err=%v", q3, err)
	}

	_, _, _ = svc.SyncDownloadQueue()
	syncedAriaQ := svc.GetBootstrapPayload().Workspace.Queue[0]
	if syncedAriaQ.ExternalID != "gid-real-0002" || syncedAriaQ.Progress != 50 || syncedAriaQ.SpeedMBps != 10 {
		t.Fatalf("expected Aria2 followedBy GID upgrade to gid-real-0002 @ 50%% 10MB/s, got %+v", syncedAriaQ)
	}

	if err := svc.RemoveQueueItem(syncedAriaQ.ID, true); err != nil {
		t.Fatalf("RemoveQueueItem(Aria2) failed: %v", err)
	}
	if aria2RemovedGID != "gid-real-0002" {
		t.Fatalf("expected Aria2 forceRemove RPC for gid-real-0002, got %q", aria2RemovedGID)
	}
}

func TestHardlinkImportNeverLinksUnrelatedSeriesInMediaRootOrSharedDir(t *testing.T) {
	router := newMockDownloadRouter(t)

	// Unified /media root matching Docker Compose (- ./media:/media) where existing Emby/Jellyfin shows
	// already reside alongside a /media/downloads folder.
	mediaRoot := filepath.Join(t.TempDir(), "media")
	downloadsDir := filepath.Join(mediaRoot, "downloads")
	otherShowDir := filepath.Join(mediaRoot, "G", "怪奇物语(2016)", "Season 01")
	if err := os.MkdirAll(downloadsDir, 0o755); err != nil {
		t.Fatalf("mkdir downloadsDir: %v", err)
	}
	if err := os.MkdirAll(otherShowDir, 0o755); err != nil {
		t.Fatalf("mkdir otherShowDir: %v", err)
	}

	// Plant a larger existing S01E09.mkv + 3 scraped sidecar files (.nfo, .zh.srt, .ass) of another show in /media
	otherLibraryVideo := filepath.Join(otherShowDir, "怪奇物语(2016) - S01E09 - 1080P.mkv")
	_ = os.WriteFile(otherLibraryVideo, []byte(strings.Repeat("unrelated-other-show-mkv-", 200)), 0o644)
	_ = os.WriteFile(filepath.Join(otherShowDir, "怪奇物语(2016) - S01E09 - 1080P.nfo"), []byte("<episodedetails/>"), 0o644)
	_ = os.WriteFile(filepath.Join(otherShowDir, "怪奇物语(2016) - S01E09 - 1080P.zh.srt"), []byte("1\n00:00:01,000 --> 00:00:02,000\nsub1"), 0o644)
	_ = os.WriteFile(filepath.Join(otherShowDir, "怪奇物语(2016) - S01E09 - 1080P.ass"), []byte("[Script Info]"), 0o644)

	// Also plant an unrelated S01E09.mkv + 3 sidecars in the shared /media/downloads directory
	otherDownloadVideo := filepath.Join(downloadsDir, "Another.Drama.S01E09.1080p.WEB-DL.mkv")
	_ = os.WriteFile(otherDownloadVideo, []byte(strings.Repeat("unrelated-download-drama-", 200)), 0o644)
	_ = os.WriteFile(filepath.Join(downloadsDir, "Another.Drama.S01E09.1080p.WEB-DL.nfo"), []byte("nfo"), 0o644)
	_ = os.WriteFile(filepath.Join(downloadsDir, "Another.Drama.S01E09.1080p.WEB-DL.chs.srt"), []byte("srt"), 0o644)
	_ = os.WriteFile(filepath.Join(downloadsDir, "Another.Drama.S01E09.1080p.WEB-DL.cht.ass"), []byte("ass"), 0o644)

	mockQB := newStatefulMockQB()
	router.register("127.0.0.1", 18092, mockQB)

	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	svc, err := NewService(st, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	if _, err := svc.AddRootFolder(mediaRoot, 0, 0); err != nil {
		t.Fatalf("AddRootFolder: %v", err)
	}

	// Simulate common Docker Compose misconfiguration: qBittorrent saves to /downloads,
	// while user mapped RemotePath=/downloads -> LocalPath=/media (off by /downloads).
	_, err = svc.SaveDownloadClient(model.DownloadClient{
		Name:                     "Docker-qB",
		Implementation:           "qBittorrent",
		Host:                     "127.0.0.1",
		Port:                     18092,
		SavePath:                 "/downloads",
		RemotePath:               "/downloads",
		LocalPath:                mediaRoot,
		RemoveCompletedDownloads: false,
		Enabled:                  true,
	})
	if err != nil {
		t.Fatalf("SaveDownloadClient: %v", err)
	}

	kurumi, _, _, err := svc.AddSeriesEx(AddSeriesInput{
		CatalogItem: model.CatalogSeriesItem{
			Title:             "FX战士久留美",
			OriginalTitle:     "FX戦士くるみちゃん",
			Year:              2026,
			SeriesType:        model.SeriesAnime,
			SeasonsCount:      1,
			EpisodesPerSeason: 12,
		},
		QualityProfileID: "qp-anime-1080",
		RootFolder:       mediaRoot,
		MonitorStrategy:  model.MonitorAll,
	})
	if err != nil {
		t.Fatalf("AddSeriesEx: %v", err)
	}
	ep9ID := kurumi.Seasons[0].Episodes[8].ID
	hashEp9 := "9999888877776666555544443333222211110009"
	relTitle := "【悠哈璃羽字幕社】[FX战士久留美 / FX Senshi Kurumi-chan][09][1080p HEVC][CHT_JP][繁日内嵌]"

	q9, err := svc.GrabRelease(kurumi.ID, ep9ID, model.ReleaseCandidate{
		ID:        "rel-kurumi-09",
		Title:     relTitle,
		Indexer:   "动漫花园 DMHY",
		Protocol:  "Torrent",
		Quality:   model.QualityWEBDL1080p,
		InfoHash:  hashEp9,
		MagnetURL: "magnet:?xt=urn:btih:" + hashEp9 + "&dn=" + relTitle,
	})
	if err != nil {
		t.Fatalf("GrabRelease: %v", err)
	}

	// 1. Even if target file already pre-allocated on disk while download is at 25%, manual import MUST reject
	realKurumiMP4 := filepath.Join(downloadsDir, "[UHA-WINGS][FX Senshi Kurumi-chan][09][x265 1080p][CHT_JP].mp4")
	_ = os.WriteFile(realKurumiMP4, []byte("kurumi-ep09-real-hardsub-mp4-stream"), 0o644)
	mockQB.setTorrentProgress(hashEp9, 0.25, 8*1024*1024, 90, "downloading", "/downloads", "/downloads/[UHA-WINGS][FX Senshi Kurumi-chan][09][x265 1080p][CHT_JP].mp4")
	if impErr := svc.CompleteQueueImport(q9.ID); !errors.Is(impErr, ErrValidation) || !strings.Contains(impErr.Error(), "尚未下载完成") {
		t.Fatalf("expected premature manual import rejection even with pre-allocated file on disk, got %v", impErr)
	}

	// 2. When qBittorrent reports an unmounted container path that does NOT exist locally, it MUST NOT fall back to linking
	// the unrelated S01E09.mkv from /media/G/怪奇物语(2016) or /media/downloads/Another.Drama!
	mockQB.setTorrentProgress(hashEp9, 1.0, 0, 0, "uploading", "/unmounted-box", "/unmounted-box/[UHA-WINGS][FX Senshi Kurumi-chan][09][x265 1080p][CHT_JP].mp4")
	_, importedWrong, syncErr := svc.SyncDownloadQueue()
	if syncErr != nil || importedWrong != 0 {
		t.Fatalf("expected 0 auto-imports when reported ContentPath is inaccessible, got imported=%d err=%v", importedWrong, syncErr)
	}
	qAfterFail := svc.GetBootstrapPayload().Workspace.Queue
	if len(qAfterFail) != 1 || qAfterFail[0].ErrorMessage == "" {
		t.Fatalf("expected queue item retained with path diagnostic ErrorMessage, got %+v", qAfterFail)
	}

	// 3. When qBittorrent reports ContentPath under /downloads (and real file is at /media/downloads/<exact-file>),
	// SyncDownloadQueue must link the EXACT Kurumi .mp4 (with 0 unrelated sidecars) — NOT the other show's .mkv!
	mockQB.setTorrentProgress(hashEp9, 1.0, 0, 0, "uploading", "/downloads", "/downloads/[UHA-WINGS][FX Senshi Kurumi-chan][09][x265 1080p][CHT_JP].mp4")
	_, importedOK, syncErr := svc.SyncDownloadQueue()
	if syncErr != nil || importedOK != 1 {
		t.Fatalf("expected exact Kurumi .mp4 auto-imported, got imported=%d err=%v", importedOK, syncErr)
	}

	boot := svc.GetBootstrapPayload()
	gotEp9 := boot.Workspace.Series[0].Seasons[0].Episodes[8]
	wantDst := filepath.Join(mediaRoot, "F", "FX战士久留美(2026)", "Season 01", "FX战士久留美(2026) - S01E09 - 1080P.mp4")
	if gotEp9.FilePath != wantDst {
		t.Fatalf("expected imported FilePath=%s, got %s", wantDst, gotEp9.FilePath)
	}
	srcStat, err := os.Stat(realKurumiMP4)
	if err != nil {
		t.Fatalf("stat realKurumiMP4: %v", err)
	}
	dstStat, err := os.Stat(gotEp9.FilePath)
	if err != nil {
		t.Fatalf("stat dst FilePath: %v", err)
	}
	otherStat, _ := os.Stat(otherLibraryVideo)
	if !os.SameFile(srcStat, dstStat) {
		t.Fatalf("expected hardlink inode to match realKurumiMP4, but SameFile=false")
	}
	if otherStat != nil && os.SameFile(otherStat, dstStat) {
		t.Fatalf("CRITICAL: hardlink points to unrelated library series file!")
	}
	if len(boot.Workspace.History) == 0 || strings.Contains(boot.Workspace.History[0].Details, "外挂字幕/NFO") {
		t.Fatalf("expected 0 unrelated sidecar/NFO imports in history, got %q", boot.Workspace.History[0].Details)
	}

	// 4. Verify sub-categorized existing ManualInPlace series folder anchoring (e.g. /media/动漫/F/FX战士久留美(2026)/Season 01)
	subCatSeasonDir := filepath.Join(mediaRoot, "动漫", "F", "FX战士久留美(2026)", "Season 01")
	if err := os.MkdirAll(subCatSeasonDir, 0o755); err != nil {
		t.Fatalf("mkdir subCatSeasonDir: %v", err)
	}
	ep1InPlace := filepath.Join(subCatSeasonDir, "FX战士久留美(2026) - S01E01 - 1080P.mp4")
	_ = os.WriteFile(ep1InPlace, []byte("kurumi-ep01-existing"), 0o644)
	ep1ID := kurumi.Seasons[0].Episodes[0].ID
	if _, err := svc.ManualBindFiles(model.ManualBindRequest{
		Mode:  model.ManualBindInPlace,
		Items: []model.ManualBindItemInput{{FilePath: ep1InPlace, SeriesID: kurumi.ID, EpisodeID: ep1ID}},
	}); err != nil {
		t.Fatalf("ManualBindFiles(ep1 inplace): %v", err)
	}

	ep10ID := kurumi.Seasons[0].Episodes[9].ID
	hashEp10 := "aaaa888877776666555544443333222211110010"
	realKurumiEp10 := filepath.Join(downloadsDir, "[UHA-WINGS][FX Senshi Kurumi-chan][10][x265 1080p][CHT_JP].mp4")
	_ = os.WriteFile(realKurumiEp10, []byte("kurumi-ep10-real-mp4"), 0o644)
	if _, err := svc.GrabRelease(kurumi.ID, ep10ID, model.ReleaseCandidate{
		ID:        "rel-kurumi-10",
		Title:     "【悠哈璃羽字幕社】[FX战士久留美 / FX Senshi Kurumi-chan][10][1080p HEVC][CHT_JP][繁日内嵌]",
		Indexer:   "动漫花园 DMHY",
		Protocol:  "Torrent",
		Quality:   model.QualityWEBDL1080p,
		InfoHash:  hashEp10,
		MagnetURL: "magnet:?xt=urn:btih:" + hashEp10,
	}); err != nil {
		t.Fatalf("GrabRelease(ep10): %v", err)
	}
	mockQB.setTorrentProgress(hashEp10, 1.0, 0, 0, "uploading", "/downloads", "/downloads/[UHA-WINGS][FX Senshi Kurumi-chan][10][x265 1080p][CHT_JP].mp4")
	if _, imp10, err := svc.SyncDownloadQueue(); err != nil || imp10 != 1 {
		t.Fatalf("expected ep10 imported alongside existing sub-category folder: imp=%d err=%v", imp10, err)
	}
	gotEp10 := svc.GetBootstrapPayload().Workspace.Series[0].Seasons[0].Episodes[9]
	wantEp10Dst := filepath.Join(subCatSeasonDir, "FX战士久留美(2026) - S01E10 - 1080P.mp4")
	if gotEp10.FilePath != wantEp10Dst {
		t.Fatalf("expected ep10 archived into existing series season folder %s, got %s", wantEp10Dst, gotEp10.FilePath)
	}
}

func TestAria2DontSaveTorrentOption(t *testing.T) {
	// 1. NormalizeDownloadClient preserves DontSaveTorrent for Aria2 only
	normAria := NormalizeDownloadClient(model.DownloadClient{
		Implementation:  "Aria2",
		Host:            "127.0.0.1",
		Port:            6800,
		DontSaveTorrent: true,
	})
	if !normAria.DontSaveTorrent {
		t.Fatalf("expected NormalizeDownloadClient to preserve DontSaveTorrent=true for Aria2")
	}
	normQB := NormalizeDownloadClient(model.DownloadClient{
		Implementation:  "qBittorrent",
		Host:            "127.0.0.1",
		Port:            8080,
		DontSaveTorrent: true,
	})
	if normQB.DontSaveTorrent {
		t.Fatalf("expected NormalizeDownloadClient to clear DontSaveTorrent for non-Aria2 clients")
	}

	router := newMockDownloadRouter(t)
	torrentBytes, torrentHash := buildSyntheticTorrentBytes("Aria2.DontSave.S01E01.1080p", 1024*1024*500)
	router.register("idx-aria2.local", 9696, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/dl/ep1.torrent" {
			w.Header().Set("Content-Type", "application/x-bittorrent")
			_, _ = w.Write(torrentBytes)
			return
		}
		http.NotFound(w, r)
	}))

	type ariaCall struct {
		method string
		opts   map[string]any
	}
	var (
		callsMu sync.Mutex
		calls   []ariaCall
	)
	router.register("127.0.0.1", 16801, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string `json:"method"`
			Params []any  `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		var opts map[string]any
		switch req.Method {
		case "aria2.addUri":
			if len(req.Params) >= 3 {
				if m, ok := req.Params[2].(map[string]any); ok {
					opts = m
				}
			}
		case "aria2.addTorrent":
			if len(req.Params) >= 4 {
				if m, ok := req.Params[3].(map[string]any); ok {
					opts = m
				}
			}
		}
		callsMu.Lock()
		calls = append(calls, ariaCall{method: req.Method, opts: opts})
		callsMu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":"jumai-rpc","result":"gid-test-1"}`))
	}))

	takeLastCall := func() ariaCall {
		t.Helper()
		callsMu.Lock()
		defer callsMu.Unlock()
		if len(calls) == 0 {
			t.Fatalf("expected at least one aria2 RPC call")
		}
		last := calls[len(calls)-1]
		calls = calls[:0]
		return last
	}

	baseDC := model.DownloadClient{
		ID:             "dc-aria2-test",
		Name:           "Aria2-Test",
		Implementation: "Aria2",
		Host:           "127.0.0.1",
		Port:           16801,
		APIKey:         "secret-token",
		SavePath:       "/downloads",
		Enabled:        true,
	}

	magnetRel := model.ReleaseCandidate{
		ID:        "rel-magnet",
		Title:     "Aria2.Magnet.S01E01.1080p",
		Protocol:  "Torrent",
		InfoHash:  torrentHash,
		MagnetURL: "magnet:?xt=urn:btih:" + torrentHash,
	}
	torrentRel := model.ReleaseCandidate{
		ID:          "rel-torrent",
		Title:       "Aria2.Torrent.S01E01.1080p",
		Protocol:    "Torrent",
		DownloadURL: "http://idx-aria2.local:9696/dl/ep1.torrent",
	}
	uriFallbackRel := model.ReleaseCandidate{
		ID:          "rel-uri-torrent",
		Title:       "Aria2.URI.S01E01.1080p",
		Protocol:    "Torrent",
		DownloadURL: "ftp://idx-aria2.local/dl/ep1.torrent",
	}

	// 2. Default (DontSaveTorrent=false) leaves metadata-saving options unset
	dcDefault := baseDC
	dcDefault.DontSaveTorrent = false
	if _, err := SubmitDownloadTask(context.Background(), dcDefault, magnetRel, model.SeriesStandard); err != nil {
		t.Fatalf("SubmitDownloadTask(default magnet): %v", err)
	}
	c := takeLastCall()
	if c.method != "aria2.addUri" {
		t.Fatalf("expected aria2.addUri, got %s", c.method)
	}
	if _, exists := c.opts["bt-save-metadata"]; exists {
		t.Fatalf("expected no bt-save-metadata when DontSaveTorrent=false, got %+v", c.opts)
	}
	if _, exists := c.opts["rpc-save-upload-metadata"]; exists {
		t.Fatalf("expected no rpc-save-upload-metadata when DontSaveTorrent=false, got %+v", c.opts)
	}

	if _, err := SubmitDownloadTask(context.Background(), dcDefault, torrentRel, model.SeriesStandard); err != nil {
		t.Fatalf("SubmitDownloadTask(default torrent): %v", err)
	}
	c = takeLastCall()
	if c.method != "aria2.addTorrent" {
		t.Fatalf("expected aria2.addTorrent, got %s", c.method)
	}
	if _, exists := c.opts["rpc-save-upload-metadata"]; exists {
		t.Fatalf("expected no rpc-save-upload-metadata when DontSaveTorrent=false, got %+v", c.opts)
	}

	// 3. Enabled (DontSaveTorrent=true) injects string "false" / "mem" flags across addUri and addTorrent
	dcDontSave := baseDC
	dcDontSave.DontSaveTorrent = true

	if _, err := SubmitDownloadTask(context.Background(), dcDontSave, magnetRel, model.SeriesStandard); err != nil {
		t.Fatalf("SubmitDownloadTask(dontSave magnet): %v", err)
	}
	c = takeLastCall()
	if c.method != "aria2.addUri" {
		t.Fatalf("expected aria2.addUri, got %s", c.method)
	}
	if c.opts["bt-save-metadata"] != "false" || c.opts["rpc-save-upload-metadata"] != "false" {
		t.Fatalf("expected bt-save-metadata='false' and rpc-save-upload-metadata='false', got %+v", c.opts)
	}
	if _, exists := c.opts["follow-torrent"]; exists {
		t.Fatalf("did not expect follow-torrent for magnet URI, got %+v", c.opts)
	}

	if _, err := SubmitDownloadTask(context.Background(), dcDontSave, torrentRel, model.SeriesStandard); err != nil {
		t.Fatalf("SubmitDownloadTask(dontSave torrent): %v", err)
	}
	c = takeLastCall()
	if c.method != "aria2.addTorrent" {
		t.Fatalf("expected aria2.addTorrent, got %s", c.method)
	}
	if c.opts["rpc-save-upload-metadata"] != "false" || c.opts["bt-save-metadata"] != "false" {
		t.Fatalf("expected rpc-save-upload-metadata='false' and bt-save-metadata='false' on addTorrent, got %+v", c.opts)
	}

	if _, err := SubmitDownloadTask(context.Background(), dcDontSave, uriFallbackRel, model.SeriesStandard); err != nil {
		t.Fatalf("SubmitDownloadTask(dontSave direct uri): %v", err)
	}
	c = takeLastCall()
	if c.method != "aria2.addUri" {
		t.Fatalf("expected aria2.addUri, got %s", c.method)
	}
	if c.opts["follow-torrent"] != "mem" || c.opts["bt-save-metadata"] != "false" || c.opts["rpc-save-upload-metadata"] != "false" {
		t.Fatalf("expected follow-torrent='mem', bt-save-metadata='false', rpc-save-upload-metadata='false', got %+v", c.opts)
	}
}


