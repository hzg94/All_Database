package api

import (
	"encoding/json"
	"net/http"
	"sync"
	"testing"

	"jumai/internal/engine"
	"jumai/internal/model"
)

func TestIncrementalRssSyncAPIEndpointsAndRBAC(t *testing.T) {
	tr := installAPIMockTransport(t)
	srv, _ := setupTestServer(t)

	// 1. Setup owner (admin) + viewer + curator
	recSetup := doReq(t, srv, http.MethodPost, "/api/v3/auth/setup", "", "", map[string]any{
		"username":        "admin",
		"displayName":     "管理员",
		"email":           "admin@jumai.local",
		"password":        "JumaiRss!2026",
		"confirmPassword": "JumaiRss!2026",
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

	viewerToken := createAndLogin("rssviewer", "viewer")
	curatorToken := createAndLogin("rsscurator", "curator")

	// 2. RBAC: viewer must get 403 Forbidden on both run & reset endpoints
	if rec := doReq(t, srv, http.MethodPost, "/api/v3/system/tasks/task-rss-sync/run", viewerToken, "", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer on task-rss-sync/run, got %d", rec.Code)
	}
	if rec := doReq(t, srv, http.MethodPost, "/api/v3/system/rss-sync/reset", viewerToken, "", map[string]any{"runNow": true}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer on rss-sync/reset, got %d", rec.Code)
	}

	// 3. Register mock RSS feed with ETag + mock qBittorrent RPC server
	var (
		mu       sync.Mutex
		curETag  = `"api-rss-etag-1"`
		addedCnt int
	)
	tr.register("rss.api.test", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		et := curETag
		mu.Unlock()
		if r.Header.Get("If-None-Match") == et {
			w.Header().Set("ETag", et)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
		w.Header().Set("ETag", et)
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:torznab="http://torznab.com/schemas/2015/feed">
  <channel>
    <title>ApiRssFeed</title>
    <item>
      <title>Solar.Echo.S01E01.1080p.WEB-DL-FLUX</title>
      <guid>solar-e1</guid>
      <link>magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa</link>
      <torznab:attr name="seeders" value="42"/>
    </item>
  </channel>
</rss>`))
	}))

	tr.register("127.0.0.1:18391", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/app/version":
			_, _ = w.Write([]byte("v4.6.6"))
		case "/api/v2/app/webapiVersion":
			_, _ = w.Write([]byte("2.9.3"))
		case "/api/v2/torrents/add":
			mu.Lock()
			addedCnt++
			mu.Unlock()
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			_, _ = w.Write([]byte(`[{"hash":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","name":"Solar.Echo.S01E01.1080p.WEB-DL-FLUX","size":1500000000,"progress":0.25,"dlspeed":5242880,"eta":120,"state":"downloading","save_path":"/downloads"}]`))
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))

	if rec := doReq(t, srv, http.MethodPost, "/api/v3/settings/indexers", adminAuth.Token, "", map[string]any{
		"name":                    "API-RSS-Feed",
		"implementation":          "RSS",
		"protocol":                "Torrent",
		"url":                     "https://rss.api.test/rss.xml",
		"enableRss":               true,
		"enableAutomaticSearch":   false,
		"enableInteractiveSearch": true,
	}); rec.Code != http.StatusOK {
		t.Fatalf("save RSS indexer failed: %s", rec.Body.String())
	}

	if rec := doReq(t, srv, http.MethodPost, "/api/v3/settings/download-clients", adminAuth.Token, "", map[string]any{
		"name":           "API-RSS-qB",
		"implementation": "qBittorrent",
		"host":           "127.0.0.1",
		"port":           18391,
		"enabled":        true,
	}); rec.Code != http.StatusOK {
		t.Fatalf("save qBittorrent client failed: %s", rec.Body.String())
	}

	if rec := doReq(t, srv, http.MethodPost, "/api/v3/series", curatorToken, "", map[string]any{
		"catalogItem": map[string]any{
			"title":             "日冕回响",
			"originalTitle":     "Solar Echo",
			"year":              2026,
			"status":            "ended",
			"seriesType":        "standard",
			"seasonsCount":      1,
			"episodesPerSeason": 1,
		},
		"qualityProfileId": "qp-1080-web",
		"rootFolder":       t.TempDir(),
		"monitorStrategy":  "all",
		"searchMissingNow": false,
	}); rec.Code != http.StatusCreated {
		t.Fatalf("add series failed (%d): %s", rec.Code, rec.Body.String())
	}

	// 4. First incremental RSS sync grabs S01E01 and populates rssReport + lightweight bootstrap
	recRun1 := doReq(t, srv, http.MethodPost, "/api/v3/system/tasks/task-rss-sync/run", curatorToken, "", nil)
	if recRun1.Code != http.StatusOK {
		t.Fatalf("task-rss-sync/run failed (%d): %s", recRun1.Code, recRun1.Body.String())
	}
	var run1 struct {
		OK        bool                        `json:"ok"`
		Result    string                      `json:"result"`
		RssReport *model.RssSyncReport        `json:"rssReport"`
		Bootstrap engine.FullBootstrapPayload `json:"bootstrap"`
	}
	if err := json.NewDecoder(recRun1.Body).Decode(&run1); err != nil {
		t.Fatalf("decode run1 failed: %v", err)
	}
	if !run1.OK || run1.RssReport == nil || run1.RssReport.GrabbedMissingCount != 1 {
		t.Fatalf("expected 1 grabbed missing episode on run1, got %+v", run1.RssReport)
	}
	if run1.Bootstrap.Workspace.RssSync.SeenItemsCount != 1 || len(run1.Bootstrap.Workspace.RssSync.SeenItems) != 0 {
		t.Fatalf("expected SeenItemsCount=1 and omitted raw SeenItems in bootstrap, got %+v", run1.Bootstrap.Workspace.RssSync)
	}

	// 5. Second incremental RSS sync hits HTTP 304 Not Modified
	recRun2 := doReq(t, srv, http.MethodPost, "/api/v3/system/tasks/task-rss-sync/run", curatorToken, "", nil)
	if recRun2.Code != http.StatusOK {
		t.Fatalf("second task-rss-sync/run failed: %s", recRun2.Body.String())
	}
	var run2 struct {
		RssReport *model.RssSyncReport `json:"rssReport"`
	}
	_ = json.NewDecoder(recRun2.Body).Decode(&run2)
	if run2.RssReport == nil || run2.RssReport.NotModifiedIndexers != 1 {
		t.Fatalf("expected NotModifiedIndexers=1 on unchanged ETag, got %+v", run2.RssReport)
	}

	// 6. Reset cursors with runNow=false clears seenItemsCount, then reset with runNow=true performs full resync
	recResetOnly := doReq(t, srv, http.MethodPost, "/api/v3/system/rss-sync/reset", curatorToken, "", map[string]any{
		"runNow": false,
	})
	if recResetOnly.Code != http.StatusOK {
		t.Fatalf("rss-sync/reset(runNow=false) failed: %s", recResetOnly.Body.String())
	}
	var resetOnly struct {
		Bootstrap engine.FullBootstrapPayload `json:"bootstrap"`
	}
	_ = json.NewDecoder(recResetOnly.Body).Decode(&resetOnly)
	if resetOnly.Bootstrap.Workspace.RssSync.SeenItemsCount != 0 {
		t.Fatalf("expected SeenItemsCount=0 after reset, got %d", resetOnly.Bootstrap.Workspace.RssSync.SeenItemsCount)
	}

	recResetRun := doReq(t, srv, http.MethodPost, "/api/v3/system/rss-sync/reset", curatorToken, "", map[string]any{
		"runNow": true,
	})
	if recResetRun.Code != http.StatusOK {
		t.Fatalf("rss-sync/reset(runNow=true) failed: %s", recResetRun.Body.String())
	}
	var resetRun struct {
		RssReport *model.RssSyncReport        `json:"rssReport"`
		Bootstrap engine.FullBootstrapPayload `json:"bootstrap"`
	}
	_ = json.NewDecoder(recResetRun.Body).Decode(&resetRun)
	if resetRun.RssReport == nil || resetRun.RssReport.Trigger != "full_resync" || resetRun.RssReport.TotalFeedItems != 1 {
		t.Fatalf("expected full_resync with TotalFeedItems=1, got %+v", resetRun.RssReport)
	}
	if resetRun.Bootstrap.Workspace.RssSync.SeenItemsCount != 1 {
		t.Fatalf("expected SeenItemsCount=1 after full resync, got %d", resetRun.Bootstrap.Workspace.RssSync.SeenItemsCount)
	}
}
