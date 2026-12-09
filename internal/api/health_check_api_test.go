package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"jumai/internal/ai"
	"jumai/internal/engine"
	"jumai/internal/metadata"
	"jumai/internal/model"
)

func TestLiveHealthCheckAPIEndpointsAndRBAC(t *testing.T) {
	tr := installAPIMockTransport(t)
	metadata.SetCustomTransport(tr)
	ai.SetCustomTransport(tr)
	t.Cleanup(func() {
		metadata.SetCustomTransport(nil)
		ai.SetCustomTransport(nil)
	})

	srv, _ := setupTestServer(t)

	// 1. Setup owner (admin) and create a viewer + curator account
	recSetup := doReq(t, srv, http.MethodPost, "/api/v3/auth/setup", "", "", map[string]any{
		"username":        "admin",
		"displayName":     "管理员",
		"email":           "admin@jumai.local",
		"password":        "JumaiHealth!2026",
		"confirmPassword": "JumaiHealth!2026",
	})
	if recSetup.Code != http.StatusOK {
		t.Fatalf("setup failed (%d): %s", recSetup.Code, recSetup.Body.String())
	}
	var adminAuth struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(recSetup.Body).Decode(&adminAuth)

	createAndLogin := func(username, role string) string {
		t.Helper()
		recM := doReq(t, srv, http.MethodPost, "/api/v3/members", adminAuth.Token, "", map[string]any{
			"username":    username,
			"displayName": username,
			"email":       username + "@jumai.local",
			"password":    "MemberPass!2026",
			"role":        role,
		})
		if recM.Code != http.StatusOK {
			t.Fatalf("create member %s failed: %s", username, recM.Body.String())
		}
		recL := doReq(t, srv, http.MethodPost, "/api/v3/auth/login", "", "", map[string]any{
			"identifier": username,
			"password":   "MemberPass!2026",
		})
		if recL.Code != http.StatusOK {
			t.Fatalf("login member %s failed: %s", username, recL.Body.String())
		}
		var out struct {
			Token string `json:"token"`
		}
		_ = json.NewDecoder(recL.Body).Decode(&out)
		return out.Token
	}

	viewerToken := createAndLogin("viewer01", "viewer")
	curatorToken := createAndLogin("curator01", "curator")

	// 2. RBAC: viewer must receive 403 Forbidden on both health check endpoints
	recViewerDirect := doReq(t, srv, http.MethodPost, "/api/v3/system/health/check", viewerToken, "", nil)
	if recViewerDirect.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer on POST /api/v3/system/health/check, got %d", recViewerDirect.Code)
	}
	recViewerTask := doReq(t, srv, http.MethodPost, "/api/v3/system/tasks/task-health-check/run", viewerToken, "", nil)
	if recViewerTask.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer on POST /api/v3/system/tasks/task-health-check/run, got %d", recViewerTask.Code)
	}

	// 3. Configure live mock endpoints for Torznab, qBittorrent, Douban, and a physical root folder
	tr.register("torznab.api.test", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		if r.URL.Query().Get("t") == "caps" {
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><caps><searching><search available="yes"/><tv-search available="yes"/></searching><categories><category id="5000" name="TV"/></categories></caps>`))
			return
		}
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><item><title>Test.S01E01.1080p.mkv</title><enclosure url="https://torznab.api.test/1.torrent" length="1048576" type="application/x-bittorrent"/></item></channel></rss>`))
	}))
	tr.register("127.0.0.1:18290", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/app/version":
			_, _ = w.Write([]byte("v4.6.6"))
		case "/api/v2/app/webapiVersion":
			_, _ = w.Write([]byte("2.9.3"))
		case "/api/v2/torrents/info":
			_, _ = w.Write([]byte("[]"))
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	tr.register("douban.api.test", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"id":"26647087","title":"三体","year":"2023","type":"tv"}]`))
	}))

	physRoot := filepath.Join(t.TempDir(), "api-tv-library")
	if err := os.MkdirAll(physRoot, 0o755); err != nil {
		t.Fatalf("mkdir physRoot failed: %v", err)
	}

	if rec := doReq(t, srv, http.MethodPost, "/api/v3/settings/root-folders", adminAuth.Token, "", map[string]any{
		"path": physRoot,
	}); rec.Code != http.StatusOK {
		t.Fatalf("mount root folder failed: %s", rec.Body.String())
	}

	if rec := doReq(t, srv, http.MethodPost, "/api/v3/settings/indexers", adminAuth.Token, "", map[string]any{
		"name":                    "API Torznab",
		"implementation":          "Torznab",
		"protocol":                "Torrent",
		"url":                     "https://torznab.api.test",
		"apiPath":                 "/api",
		"categories":              []int{5000},
		"enableRss":               true,
		"enableAutomaticSearch":   true,
		"enableInteractiveSearch": true,
	}); rec.Code != http.StatusOK {
		t.Fatalf("save indexer failed: %s", rec.Body.String())
	}

	if rec := doReq(t, srv, http.MethodPost, "/api/v3/settings/download-clients", adminAuth.Token, "", map[string]any{
		"name":           "API qBittorrent",
		"implementation": "qBittorrent",
		"host":           "127.0.0.1",
		"port":           18290,
		"enabled":        true,
	}); rec.Code != http.StatusOK {
		t.Fatalf("save download client failed: %s", rec.Body.String())
	}

	if rec := doReq(t, srv, http.MethodPut, "/api/v3/settings/metadata", adminAuth.Token, "", map[string]any{
		"tmdbEnabled":     false,
		"doubanEnabled":   true,
		"doubanBaseUrl":   "https://douban.api.test",
		"doubanMobileUrl": "https://douban.api.test/rexxar/api/v2",
		"preferSource":    "douban",
	}); rec.Code != http.StatusOK {
		t.Fatalf("update metadata config failed: %s", rec.Body.String())
	}

	// 4. Curator executes POST /api/v3/system/health/check -> receives structured report + updated bootstrap
	recCheck := doReq(t, srv, http.MethodPost, "/api/v3/system/health/check", curatorToken, "", nil)
	if recCheck.Code != http.StatusOK {
		t.Fatalf("POST /api/v3/system/health/check failed (%d): %s", recCheck.Code, recCheck.Body.String())
	}
	var checkResp struct {
		OK        bool                        `json:"ok"`
		Result    string                      `json:"result"`
		Report    model.HealthCheckReport     `json:"report"`
		Bootstrap engine.FullBootstrapPayload `json:"bootstrap"`
	}
	if err := json.NewDecoder(recCheck.Body).Decode(&checkResp); err != nil {
		t.Fatalf("decode health check response failed: %v", err)
	}
	if !checkResp.OK || checkResp.Report.IssueCount != 0 || checkResp.Report.OnlineCount < 5 {
		t.Fatalf("expected healthy live check report with >=5 online probes, got %+v", checkResp.Report)
	}
	if checkResp.Result != checkResp.Report.Summary {
		t.Fatalf("expected result == report.summary, got result=%q summary=%q", checkResp.Result, checkResp.Report.Summary)
	}

	hasLiveProbedItem := false
	for _, hc := range checkResp.Bootstrap.SystemStatus.HealthChecks {
		if hc.LiveProbed && hc.CheckedAt != "" {
			hasLiveProbedItem = true
			break
		}
	}
	if !hasLiveProbedItem {
		t.Fatalf("expected liveProbed health items in bootstrap.systemStatus.healthChecks, got %+v", checkResp.Bootstrap.SystemStatus.HealthChecks)
	}

	// 5. POST /api/v3/system/tasks/task-health-check/run also returns structured report
	recTask := doReq(t, srv, http.MethodPost, "/api/v3/system/tasks/task-health-check/run", adminAuth.Token, "", nil)
	if recTask.Code != http.StatusOK {
		t.Fatalf("POST /api/v3/system/tasks/task-health-check/run failed (%d): %s", recTask.Code, recTask.Body.String())
	}
	var taskResp struct {
		OK     bool                     `json:"ok"`
		Result string                   `json:"result"`
		Report *model.HealthCheckReport `json:"report"`
	}
	if err := json.NewDecoder(recTask.Body).Decode(&taskResp); err != nil {
		t.Fatalf("decode task run response failed: %v", err)
	}
	if !taskResp.OK || taskResp.Report == nil || taskResp.Report.TotalProbed != checkResp.Report.TotalProbed {
		t.Fatalf("expected non-nil report from task-health-check run endpoint, got %+v", taskResp)
	}
}
