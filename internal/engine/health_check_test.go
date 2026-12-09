package engine

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"

	"jumai/internal/ai"
	"jumai/internal/indexer"
	"jumai/internal/metadata"
	"jumai/internal/model"
	"jumai/internal/store"
)

type healthMockTransport struct {
	mu       sync.RWMutex
	handlers map[string]http.Handler
}

func installHealthMockTransports(t *testing.T) *healthMockTransport {
	t.Helper()
	tr := &healthMockTransport{
		handlers: make(map[string]http.Handler),
	}
	prevIdx := indexer.CustomTransport
	prevDL := CustomDownloadTransport

	indexer.CustomTransport = tr
	CustomDownloadTransport = tr
	metadata.SetCustomTransport(tr)
	ai.SetCustomTransport(tr)

	t.Cleanup(func() {
		indexer.CustomTransport = prevIdx
		CustomDownloadTransport = prevDL
		metadata.SetCustomTransport(nil)
		ai.SetCustomTransport(nil)
	})
	return tr
}

func (tr *healthMockTransport) register(host string, h http.Handler) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.handlers[host] = h
}

func (tr *healthMockTransport) unregister(host string) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	delete(tr.handlers, host)
}

func (tr *healthMockTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	tr.mu.RLock()
	h, ok := tr.handlers[req.URL.Host]
	tr.mu.RUnlock()
	if !ok {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	resp := rec.Result()
	resp.Request = req
	return resp, nil
}

func TestRunHealthCheckLiveTransitionsAndFilesystemProbes(t *testing.T) {
	tr := installHealthMockTransports(t)

	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store failed: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	svc, err := NewService(st, nil)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	physRoot := filepath.Join(t.TempDir(), "mounted-tv")
	if err := os.MkdirAll(physRoot, 0o755); err != nil {
		t.Fatalf("mkdir physRoot failed: %v", err)
	}
	dlLocalDir := filepath.Join(t.TempDir(), "downloads-local")
	if err := os.MkdirAll(dlLocalDir, 0o755); err != nil {
		t.Fatalf("mkdir dlLocalDir failed: %v", err)
	}

	// Register live mock HTTP/RPC handlers for all external subsystems
	registerHealthyHandlers := func() {
		tr.register("idx.health.test", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			if r.URL.Query().Get("t") == "caps" {
				_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><caps><server title="TestTorznab"/><searching><search available="yes"/><tv-search available="yes"/></searching><categories><category id="5000" name="TV"/></categories></caps>`))
				return
			}
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>TestTorznab</title><item><title>Sample.Show.S01E01.1080p.WEB-DL.mkv</title><enclosure url="https://idx.health.test/dl/1.torrent" length="1073741824" type="application/x-bittorrent"/></item></channel></rss>`))
		}))

		tr.register("127.0.0.1:18190", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v2/auth/login":
				_, _ = w.Write([]byte("Ok."))
			case "/api/v2/app/version":
				_, _ = w.Write([]byte("v4.6.7"))
			case "/api/v2/app/webapiVersion":
				_, _ = w.Write([]byte("2.9.3"))
			case "/api/v2/torrents/info":
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte("[]"))
			default:
				w.WriteHeader(http.StatusOK)
			}
		}))

		tr.register("tmdb.health.test", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == "/3/configuration" {
				_, _ = w.Write([]byte(`{"images":{"secure_base_url":"https://image.tmdb.org/t/p/"}}`))
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}))

		tr.register("douban.health.test", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == "/j/subject_suggest" {
				_, _ = w.Write([]byte(`[{"id":"26647087","title":"三体","sub_title":"Three-Body","year":"2023","type":"tv","episode":"30"}]`))
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}))

		tr.register("ai.health.test", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == "/v1/chat/completions" {
				_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"ok\":true}"}}]}`))
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}))
	}
	registerHealthyHandlers()

	// Mount real physical root folder + virtual simulated /media/virtual-nas root folder
	rfAdded, err := svc.AddRootFolder(physRoot, 0, 0)
	if err != nil {
		t.Fatalf("AddRootFolder failed: %v", err)
	}
	if rfAdded.IsSimulated || !rfAdded.Accessible {
		t.Fatalf("expected physical root folder to be non-simulated and accessible, got %+v", rfAdded)
	}
	rfVirtual, err := svc.AddRootFolder("/media/virtual-nas", 8000, 5200)
	if err != nil {
		t.Fatalf("AddRootFolder virtual failed: %v", err)
	}
	if !rfVirtual.IsSimulated || !rfVirtual.Accessible {
		t.Fatalf("expected virtual /media/virtual-nas to be simulated and accessible, got %+v", rfVirtual)
	}

	// Save an unverified Torznab indexer
	savedIdx, err := svc.SaveIndexer(model.Indexer{
		Name:                    "HealthTest Torznab",
		Implementation:          "Torznab",
		Protocol:                "Torrent",
		URL:                     "https://idx.health.test",
		APIPath:                 "/api",
		Categories:              []int{5000},
		EnableRss:               true,
		EnableAutomaticSearch:   true,
		EnableInteractiveSearch: true,
		Status:                  "unverified",
	})
	if err != nil {
		t.Fatalf("SaveIndexer failed: %v", err)
	}

	// Save one enabled qBittorrent client + one disabled client
	if _, err := svc.SaveDownloadClient(model.DownloadClient{
		ID:             "dc-live-qb",
		Name:           "Live qBittorrent",
		Implementation: "qBittorrent",
		Host:           "127.0.0.1",
		Port:           18190,
		RemotePath:     "/downloads",
		LocalPath:      dlLocalDir,
		Enabled:        true,
	}); err != nil {
		t.Fatalf("SaveDownloadClient enabled failed: %v", err)
	}
	if _, err := svc.SaveDownloadClient(model.DownloadClient{
		ID:             "dc-disabled-tr",
		Name:           "Disabled Transmission",
		Implementation: "Transmission",
		Host:           "127.0.0.1",
		Port:           19091,
		Enabled:        false,
	}); err != nil {
		t.Fatalf("SaveDownloadClient disabled failed: %v", err)
	}

	// Configure TMDB + Douban metadata providers
	if _, err := svc.UpdateMetadataConfig(model.MetadataConfig{
		TmdbEnabled:      true,
		TmdbAPIKey:       "tmdb_v3_test_key_123456",
		TmdbBaseURL:      "https://tmdb.health.test/3",
		TmdbImageBaseURL: "https://image.tmdb.org/t/p/w500",
		TmdbLanguage:     "zh-CN",
		DoubanEnabled:    true,
		DoubanBaseURL:    "https://douban.health.test",
		DoubanMobileURL:  "https://douban.health.test/rexxar/api/v2",
		PreferSource:     model.MetadataSourceHybrid,
	}); err != nil {
		t.Fatalf("UpdateMetadataConfig failed: %v", err)
	}

	// Configure enabled AI recognition service
	if _, err := svc.UpdateAIConfig(model.AIConfig{
		Enabled:  true,
		Provider: model.AIProviderOpenAI,
		BaseURL:  "https://ai.health.test",
		APIKey:   "sk-test-health-key",
		Model:    "gpt-4o-mini",
	}); err != nil {
		t.Fatalf("UpdateAIConfig failed: %v", err)
	}

	// Phase 1: Run live health check when all configured subsystems are reachable
	report1, err := svc.RunHealthCheckLive(context.Background())
	if err != nil {
		t.Fatalf("RunHealthCheckLive phase 1 failed: %v", err)
	}
	if report1.IssueCount != 0 || report1.ErrorCount != 0 || report1.WarningCount != 0 {
		raw, _ := json.MarshalIndent(report1, "", "  ")
		t.Fatalf("expected 0 issues in healthy phase 1, got:\n%s", string(raw))
	}
	if report1.OnlineCount != report1.TotalProbed || report1.TotalProbed < 7 {
		t.Fatalf("expected all >=7 active probes online, got online=%d total=%d", report1.OnlineCount, report1.TotalProbed)
	}

	foundSkippedDC := false
	for _, p := range report1.Probes {
		if p.ID == "dc-disabled-tr" && p.Status == "skipped" {
			foundSkippedDC = true
		}
	}
	if !foundSkippedDC {
		t.Fatalf("expected disabled download client to record status=skipped in probes: %+v", report1.Probes)
	}

	boot1 := svc.GetBootstrapPayload()
	if boot1.Workspace.Indexers[0].ID != savedIdx.ID || boot1.Workspace.Indexers[0].Status != "online" || boot1.Workspace.Indexers[0].LastCheckedAt == "" {
		t.Fatalf("expected indexer persisted as online with LastCheckedAt, got %+v", boot1.Workspace.Indexers[0])
	}
	for _, dc := range boot1.Workspace.DownloadClients {
		if dc.ID == "dc-live-qb" && (dc.Status != "online" || !strings.Contains(dc.ServerVersion, "v4.6.7")) {
			t.Fatalf("expected enabled qBittorrent online with version v4.6.7, got %+v", dc)
		}
	}
	if boot1.Workspace.Metadata.TmdbStatus != "online" || boot1.Workspace.Metadata.DoubanStatus != "online" {
		t.Fatalf("expected TMDB & Douban statuses persisted as online, got %+v", boot1.Workspace.Metadata)
	}
	if boot1.Workspace.AI.Status != "online" || boot1.Workspace.AI.LastCheckedAt == "" {
		t.Fatalf("expected AI status persisted as online, got %+v", boot1.Workspace.AI)
	}
	for _, stTask := range boot1.SystemStatus.ScheduledTasks {
		if stTask.ID == "task-health-check" {
			if stTask.Running || stTask.LastRunAt == "" || stTask.LastResult != report1.Summary {
				t.Fatalf("unexpected task-health-check state after run: %+v", stTask)
			}
		}
	}

	// Phase 2: Simulate multi-subsystem network outage + physical root folder & LocalPath unmounting
	tr.unregister("idx.health.test")
	tr.unregister("127.0.0.1:18190")
	tr.register("tmdb.health.test", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"status_message":"Invalid API key"}`))
	}))
	tr.register("ai.health.test", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":{"message":"upstream model unavailable"}}`))
	}))
	if err := os.RemoveAll(physRoot); err != nil {
		t.Fatalf("remove physRoot failed: %v", err)
	}
	if err := os.RemoveAll(dlLocalDir); err != nil {
		t.Fatalf("remove dlLocalDir failed: %v", err)
	}

	taskSummary2, err := svc.RunScheduledTask("task-health-check")
	if err != nil {
		t.Fatalf("RunScheduledTask(task-health-check) phase 2 failed: %v", err)
	}
	if !strings.Contains(taskSummary2, "异常") || !strings.Contains(taskSummary2, "告警") {
		t.Fatalf("expected summary to report errors and warnings, got %q", taskSummary2)
	}

	boot2 := svc.GetBootstrapPayload()
	if boot2.Workspace.Indexers[0].Status != "offline" {
		t.Fatalf("expected unreachable indexer to flip to offline, got %+v", boot2.Workspace.Indexers[0])
	}
	for _, dc := range boot2.Workspace.DownloadClients {
		if dc.ID == "dc-live-qb" && dc.Status != "offline" {
			t.Fatalf("expected unreachable qBittorrent to flip to offline, got %+v", dc)
		}
	}
	if boot2.Workspace.Metadata.TmdbStatus != "offline" {
		t.Fatalf("expected 401 TMDB to flip to offline, got %+v", boot2.Workspace.Metadata)
	}
	if boot2.Workspace.AI.Status != "offline" {
		t.Fatalf("expected 502 AI to flip to offline, got %+v", boot2.Workspace.AI)
	}

	foundPhysOffline := false
	foundSimVirtual := false
	for _, rf := range boot2.Workspace.RootFolders {
		if rf.ID == rfAdded.ID {
			if rf.Accessible || rf.IsSimulated {
				t.Fatalf("expected deleted physical root folder to stay IsSimulated=false and flip Accessible=false, got %+v", rf)
			}
			foundPhysOffline = true
		}
		if strings.HasPrefix(rf.Path, "/media/") && rf.IsSimulated {
			if !rf.Accessible {
				t.Fatalf("expected virtual /media/* simulated root folder to stay Accessible=true, got %+v", rf)
			}
			foundSimVirtual = true
		}
	}
	if !foundPhysOffline || !foundSimVirtual {
		t.Fatalf("expected both physical offline root and virtual simulated root verified, got %+v", boot2.Workspace.RootFolders)
	}

	checkIDs := make(map[string]model.HealthCheckItem)
	for _, hc := range boot2.SystemStatus.HealthChecks {
		checkIDs[hc.ID] = hc
	}
	for _, expectedID := range []string{
		"hc-idx-" + savedIdx.ID,
		"hc-dc-dc-live-qb",
		"hc-dc-path-dc-live-qb",
		"hc-rf-offline-" + rfAdded.ID,
		"hc-meta-tmdb",
		"hc-ai-offline",
	} {
		if _, ok := checkIDs[expectedID]; !ok {
			t.Fatalf("expected health check item %q in %+v", expectedID, boot2.SystemStatus.HealthChecks)
		}
	}

	foundHealthNotif := false
	for _, n := range boot2.Workspace.Notifications {
		if n.Category == "health" && strings.Contains(n.Title, "健康巡检") {
			foundHealthNotif = true
			break
		}
	}
	if !foundHealthNotif {
		t.Fatalf("expected health notification pushed on outage, got %+v", boot2.Workspace.Notifications)
	}

	// Phase 3: Restore physical directories and upstream endpoints -> verify clean recovery
	if err := os.MkdirAll(physRoot, 0o755); err != nil {
		t.Fatalf("recreate physRoot failed: %v", err)
	}
	if err := os.MkdirAll(dlLocalDir, 0o755); err != nil {
		t.Fatalf("recreate dlLocalDir failed: %v", err)
	}
	registerHealthyHandlers()

	report3, err := svc.RunHealthCheckLive(context.Background())
	if err != nil {
		t.Fatalf("RunHealthCheckLive phase 3 recovery failed: %v", err)
	}
	if report3.IssueCount != 0 || report3.OfflineCount != 0 {
		raw, _ := json.MarshalIndent(report3, "", "  ")
		t.Fatalf("expected full recovery with 0 issues and 0 offline components, got:\n%s", string(raw))
	}
}
