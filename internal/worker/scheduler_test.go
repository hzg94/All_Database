package worker_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"jumai/internal/api"
	"jumai/internal/engine"
	"jumai/internal/indexer"
	"jumai/internal/model"
	"jumai/internal/sse"
	"jumai/internal/store"
	"jumai/internal/worker"
)

type schedulerMockRouter struct {
	mu       sync.RWMutex
	handlers map[string]http.Handler
}

func newSchedulerMockRouter(t *testing.T) *schedulerMockRouter {
	t.Helper()
	r := &schedulerMockRouter{
		handlers: make(map[string]http.Handler),
	}
	prevDL := engine.CustomDownloadTransport
	prevIdx := indexer.CustomTransport
	engine.CustomDownloadTransport = r
	indexer.CustomTransport = r
	t.Cleanup(func() {
		engine.CustomDownloadTransport = prevDL
		indexer.CustomTransport = prevIdx
	})
	return r
}

func (r *schedulerMockRouter) register(host string, port int, h http.Handler) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.handlers[fmt.Sprintf("%s:%d", host, port)] = h
}

func (r *schedulerMockRouter) RoundTrip(req *http.Request) (*http.Response, error) {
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

func findScheduledTask(tasks []model.ScheduledTaskInfo, id string) (model.ScheduledTaskInfo, bool) {
	for _, t := range tasks {
		if t.ID == id {
			return t, true
		}
	}
	return model.ScheduledTaskInfo{}, false
}

func waitForCondition(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(12 * time.Millisecond)
	}
	t.Fatalf("timed out after %v waiting for %s", timeout, desc)
}

func TestSchedulerAutomaticallyTriggersRssSyncAndHealthCheck(t *testing.T) {
	router := newSchedulerMockRouter(t)

	var rssHits atomic.Int32
	var qbProbeHits atomic.Int32
	var qbAddHits atomic.Int32
	const ep1Hash = "11223344556677889900aabbccddeeff00112233"

	router.register("rss-auto.local", 9101, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := rssHits.Add(1)
		w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
		w.Header().Set("ETag", fmt.Sprintf(`"etag-v%d"`, n))
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0">
  <channel>
    <title>AutoSchedRSS</title>
    <item>
      <guid>sched-ep1</guid>
      <title>Orbit.Signal.S01E01.1080p.WEB-DL-JUMAI</title>
      <link>magnet:?xt=urn:btih:` + ep1Hash + `&amp;dn=Orbit.Signal.S01E01.1080p.WEB-DL-JUMAI</link>
    </item>
  </channel>
</rss>`))
	}))

	var addedMu sync.Mutex
	addedHashes := make([]string, 0, 2)
	router.register("127.0.0.1", 18091, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "sched-sid", Path: "/"})
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/app/version":
			qbProbeHits.Add(1)
			_, _ = w.Write([]byte("v4.6.7"))
		case "/api/v2/app/webapiVersion":
			_, _ = w.Write([]byte("2.9.3"))
		case "/api/v2/app/defaultSavePath":
			_, _ = w.Write([]byte("/downloads"))
		case "/api/v2/torrents/add":
			_ = r.ParseMultipartForm(4 << 20)
			qbAddHits.Add(1)
			addedMu.Lock()
			addedHashes = append(addedHashes, ep1Hash)
			addedMu.Unlock()
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			addedMu.Lock()
			hasItem := len(addedHashes) > 0
			addedMu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			if hasItem {
				_, _ = w.Write([]byte(`[{"hash":"` + ep1Hash + `","name":"Orbit.Signal.S01E01.1080p.WEB-DL-JUMAI","size":1610612736,"total_size":1610612736,"progress":0.35,"dlspeed":8388608,"eta":120,"state":"downloading","save_path":"/downloads","content_path":"/downloads/Orbit.Signal.S01E01.1080p.WEB-DL-JUMAI.mkv"}]`))
			} else {
				_, _ = w.Write([]byte(`[]`))
			}
		default:
			http.NotFound(w, r)
		}
	}))

	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	svc, err := engine.NewService(st, sse.NewHub())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	rootDir := t.TempDir()
	if _, err := svc.AddRootFolder(rootDir, 0, 0); err != nil {
		t.Fatalf("AddRootFolder: %v", err)
	}

	// Disable external metadata providers so health check only probes local mock endpoints deterministically
	metaCfg := svc.GetBootstrapPayload().Workspace.Metadata
	metaCfg.TmdbEnabled = false
	metaCfg.DoubanEnabled = false
	if _, err := svc.UpdateMetadataConfig(metaCfg); err != nil {
		t.Fatalf("UpdateMetadataConfig: %v", err)
	}

	// Enable RSS ONLY (EnableAutomaticSearch=false) to prove RSS subscription sync works independently of search
	if _, err := svc.SaveIndexer(model.Indexer{
		Name:                    "Auto-RSS-Feed",
		Implementation:          "RSS",
		Protocol:                "Torrent",
		URL:                     "http://rss-auto.local:9101/rss.xml",
		Categories:              []int{5000},
		EnableRss:               true,
		EnableAutomaticSearch:   false,
		EnableInteractiveSearch: false,
	}); err != nil {
		t.Fatalf("SaveIndexer: %v", err)
	}

	if _, err := svc.SaveDownloadClient(model.DownloadClient{
		Name:           "Auto-qBittorrent",
		Implementation: "qBittorrent",
		Host:           "127.0.0.1",
		Port:           18091,
		Category:       "tv",
		Enabled:        true,
	}); err != nil {
		t.Fatalf("SaveDownloadClient: %v", err)
	}

	if _, _, _, err := svc.AddSeriesEx(engine.AddSeriesInput{
		CatalogItem: model.CatalogSeriesItem{
			Title:             "轨道信号",
			OriginalTitle:     "Orbit Signal",
			Year:              2026,
			SeriesType:        model.SeriesStandard,
			SeasonsCount:      1,
			EpisodesPerSeason: 2,
		},
		QualityProfileID: "qp-1080-web",
		RootFolder:       rootDir,
		MonitorStrategy:  model.MonitorAll,
		SearchMissingNow: false,
	}); err != nil {
		t.Fatalf("AddSeriesEx: %v", err)
	}

	// Configure short intervals (2 units for RSS, 2 units for Health Check, 1 unit = 45ms)
	if _, err := svc.UpdateAutomationConfig(model.AutomationConfig{
		AutoImportCompleted:        true,
		RssSyncIntervalMinutes:     2,
		HealthCheckIntervalMinutes: 2,
		MinSeeders:                 1,
	}); err != nil {
		t.Fatalf("UpdateAutomationConfig: %v", err)
	}

	// Reset counters accrued during SaveIndexer/SaveDownloadClient initial probes
	rssHits.Store(0)
	qbProbeHits.Store(0)

	ctx, cancel := context.WithCancel(context.Background())
	sched := worker.NewSchedulerWithOptions(svc, worker.Options{
		QueueInterval: 60 * time.Millisecond,
		CheckInterval: 15 * time.Millisecond,
		MinuteUnit:    45 * time.Millisecond,
	})
	sched.Start(ctx)
	defer func() {
		cancel()
		sched.Wait()
	}()

	// Verify BOTH RSS incremental sync AND live health check are automatically triggered across >= 2 cycles without manual calls
	waitForCondition(t, 2500*time.Millisecond, "automatic RSS grab and multi-cycle health check", func() bool {
		boot := svc.GetBootstrapPayload()
		rssTask, ok1 := findScheduledTask(boot.SystemStatus.ScheduledTasks, "task-rss-sync")
		hcTask, ok2 := findScheduledTask(boot.SystemStatus.ScheduledTasks, "task-health-check")
		if !ok1 || !ok2 {
			return false
		}
		return qbAddHits.Load() >= 1 &&
			rssHits.Load() >= 2 &&
			qbProbeHits.Load() >= 2 &&
			rssTask.LastRunAt != "尚未运行" &&
			hcTask.LastRunAt != "尚未运行" &&
			strings.Contains(hcTask.LastResult, "实时探测") &&
			len(boot.Workspace.Queue) == 1
	})
}

func TestIntervalBidirectionalSyncDynamicRescheduleAndTaskPatchAPI(t *testing.T) {
	router := newSchedulerMockRouter(t)

	var rssPolls atomic.Int32
	router.register("rss-dyn.local", 9102, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rssPolls.Add(1)
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>DynRSS</title></channel></rss>`))
	}))

	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	hub := sse.NewHub()
	svc, err := engine.NewService(st, hub)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	// Disable external metadata HTTP probes so health checks execute purely locally in < 5ms
	metaCfg := svc.GetBootstrapPayload().Workspace.Metadata
	metaCfg.TmdbEnabled = false
	metaCfg.DoubanEnabled = false
	_, _ = svc.UpdateMetadataConfig(metaCfg)

	if _, err := svc.SaveIndexer(model.Indexer{
		Name:           "Dyn-RSS",
		Implementation: "RSS",
		Protocol:       "Torrent",
		URL:            "http://rss-dyn.local:9102/feed.xml",
		Categories:     []int{5000},
		EnableRss:      true,
	}); err != nil {
		t.Fatalf("SaveIndexer: %v", err)
	}

	// 1. Verify initial defaults are aligned
	boot0 := svc.GetBootstrapPayload()
	if boot0.Workspace.Automation.RssSyncIntervalMinutes != 15 || boot0.Workspace.Automation.HealthCheckIntervalMinutes != 30 {
		t.Fatalf("unexpected default automation intervals: %+v", boot0.Workspace.Automation)
	}
	rssT0, _ := findScheduledTask(boot0.SystemStatus.ScheduledTasks, "task-rss-sync")
	hcT0, _ := findScheduledTask(boot0.SystemStatus.ScheduledTasks, "task-health-check")
	if rssT0.IntervalMinutes != 15 || hcT0.IntervalMinutes != 30 {
		t.Fatalf("expected default task intervals 15 & 30, got rss=%d health=%d", rssT0.IntervalMinutes, hcT0.IntervalMinutes)
	}

	// 2. Verify UpdateAutomationConfig syncs -> ScheduledTasks
	if _, err := svc.UpdateAutomationConfig(model.AutomationConfig{
		AutoImportCompleted:        true,
		RssSyncIntervalMinutes:     120,
		HealthCheckIntervalMinutes: 180,
		MinSeeders:                 4,
	}); err != nil {
		t.Fatalf("UpdateAutomationConfig: %v", err)
	}
	boot1 := svc.GetBootstrapPayload()
	rssT1, _ := findScheduledTask(boot1.SystemStatus.ScheduledTasks, "task-rss-sync")
	hcT1, _ := findScheduledTask(boot1.SystemStatus.ScheduledTasks, "task-health-check")
	if rssT1.IntervalMinutes != 120 || hcT1.IntervalMinutes != 180 {
		t.Fatalf("expected UpdateAutomationConfig to sync task intervals to 120 & 180, got rss=%d health=%d", rssT1.IntervalMinutes, hcT1.IntervalMinutes)
	}

	// 3. Start background scheduler with long intervals (120 * 40ms = 4.8s); only initial startup run should fire
	rssPolls.Store(0)
	ctx, cancel := context.WithCancel(context.Background())
	sched := worker.NewSchedulerWithOptions(svc, worker.Options{
		QueueInterval: 200 * time.Millisecond,
		CheckInterval: 250 * time.Millisecond, // deliberately slow check ticker so instant notifyCh wakeup is proven
		MinuteUnit:    40 * time.Millisecond,
	})
	sched.Start(ctx)
	defer func() {
		cancel()
		sched.Wait()
	}()

	waitForCondition(t, 1200*time.Millisecond, "initial startup RSS & health check execution", func() bool {
		b := svc.GetBootstrapPayload()
		hc, _ := findScheduledTask(b.SystemStatus.ScheduledTasks, "task-health-check")
		return rssPolls.Load() >= 1 && hc.LastRunAt != "尚未运行"
	})

	countAfterInit := rssPolls.Load()
	time.Sleep(90 * time.Millisecond)
	if got := rssPolls.Load(); got != countAfterInit {
		t.Fatalf("expected no second poll while interval is 120 units (4.8s), got %d -> %d", countAfterInit, got)
	}

	// 4. Test PATCH /api/v3/system/tasks/{id} over HTTP: shorten task-rss-sync to 1 unit (40ms) and task-health-check to 18 min
	_, token, err := svc.SetupOwner(engine.SetupOwnerInput{
		Username:        "schedadmin",
		DisplayName:     "SchedAdmin",
		Email:           "sched@example.com",
		Password:        "AdminPass123",
		ConfirmPassword: "AdminPass123",
	}, "Go-Test", "127.0.0.1")
	if err != nil {
		t.Fatalf("SetupOwner: %v", err)
	}

	srv := api.NewServer(svc, hub, "", "")
	patchTask := func(taskID string, interval int) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]any{"intervalMinutes": interval})
		req := httptest.NewRequest(http.MethodPatch, "/api/v3/system/tasks/"+taskID, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		return rec
	}

	// Invalid interval (0) -> 400
	if rec := patchTask("task-rss-sync", 0); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on intervalMinutes=0, got %d (%s)", rec.Code, rec.Body.String())
	}
	// Unknown task -> 404
	if rec := patchTask("task-does-not-exist", 10); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on unknown task ID, got %d", rec.Code)
	}

	// Update task-health-check via PATCH -> must sync back to Workspace.Automation.HealthCheckIntervalMinutes
	recHC := patchTask("task-health-check", 18)
	if recHC.Code != http.StatusOK {
		t.Fatalf("PATCH task-health-check failed: %d %s", recHC.Code, recHC.Body.String())
	}
	if got := svc.GetBootstrapPayload().Workspace.Automation.HealthCheckIntervalMinutes; got != 18 {
		t.Fatalf("expected PATCH task-health-check to sync Automation.HealthCheckIntervalMinutes=18, got %d", got)
	}

	// Update task-rss-sync to 1 unit (40ms) -> must sync Automation.RssSyncIntervalMinutes=1 AND wake live scheduler immediately!
	recRSS := patchTask("task-rss-sync", 1)
	if recRSS.Code != http.StatusOK {
		t.Fatalf("PATCH task-rss-sync failed: %d %s", recRSS.Code, recRSS.Body.String())
	}
	if got := svc.GetBootstrapPayload().Workspace.Automation.RssSyncIntervalMinutes; got != 1 {
		t.Fatalf("expected PATCH task-rss-sync to sync Automation.RssSyncIntervalMinutes=1, got %d", got)
	}

	waitForCondition(t, 800*time.Millisecond, "live dynamically rescheduled RSS polls", func() bool {
		return rssPolls.Load() >= countAfterInit+2
	})
}
