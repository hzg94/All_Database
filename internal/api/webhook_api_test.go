package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"jumai/internal/model"
)

func TestWebhookAndDigestAPIEndpoints(t *testing.T) {
	tr := installAPIMockTransport(t)
	srv, svc := setupTestServer(t)

	var (
		whMu       sync.Mutex
		whPayloads []string
		whEvents   []string
	)
	tr.register("bark.local", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		whMu.Lock()
		whPayloads = append(whPayloads, string(raw))
		whEvents = append(whEvents, r.Header.Get("X-Jumai-Event"))
		whMu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":200,"message":"success"}`))
	}))

	tr.register("127.0.0.1:18095", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/app/version":
			_, _ = w.Write([]byte("v4.6.7"))
		case "/api/v2/app/webapiVersion":
			_, _ = w.Write([]byte("2.9.3"))
		case "/api/v2/torrents/add":
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			_, _ = w.Write([]byte("[]"))
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))

	// 1. Setup owner
	recSetup := doReq(t, srv, http.MethodPost, "/api/v3/auth/setup", "", "", map[string]any{
		"username":        "admin",
		"displayName":     "管理员",
		"email":           "admin@jumai.local",
		"password":        "jumai2026",
		"confirmPassword": "jumai2026",
	})
	if recSetup.Code != http.StatusOK {
		t.Fatalf("setup failed: %d %s", recSetup.Code, recSetup.Body.String())
	}
	var auth struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(recSetup.Body).Decode(&auth)

	// 2. Reject invalid webhookUrl in PATCH /api/v3/auth/profile
	recBadURL := doReq(t, srv, http.MethodPatch, "/api/v3/auth/profile", auth.Token, "", map[string]any{
		"notifications": map[string]any{
			"onGrab":          true,
			"digestFrequency": "realtime",
			"webhookUrl":      "javascript:alert(1)",
		},
	})
	if recBadURL.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid webhookUrl, got %d: %s", recBadURL.Code, recBadURL.Body.String())
	}

	// 3. Test unsaved candidate Webhook via POST /api/v3/notifications/webhook/test
	recProbe := doReq(t, srv, http.MethodPost, "/api/v3/notifications/webhook/test", auth.Token, "", map[string]any{
		"webhookUrl": "https://bark.local/push",
	})
	if recProbe.Code != http.StatusOK {
		t.Fatalf("webhook test failed: %d %s", recProbe.Code, recProbe.Body.String())
	}
	var probeResp struct {
		OK      bool                     `json:"ok"`
		Webhook model.WebhookTestOutcome `json:"webhook"`
	}
	_ = json.NewDecoder(recProbe.Body).Decode(&probeResp)
	if !probeResp.OK || !probeResp.Webhook.OK || probeResp.Webhook.Provider != "Bark" {
		t.Fatalf("expected live Bark probe success, got %+v", probeResp)
	}

	// 4. Save Realtime WebhookURL and verify POST /api/v3/notifications/test dispatches external HTTP push
	recSaveRealtime := doReq(t, srv, http.MethodPatch, "/api/v3/auth/profile", auth.Token, "", map[string]any{
		"notifications": map[string]any{
			"onGrab":          true,
			"onImport":        true,
			"onUpgrade":       true,
			"onHealthIssue":   true,
			"digestFrequency": "realtime",
			"webhookUrl":      "https://bark.local/push",
		},
	})
	if recSaveRealtime.Code != http.StatusOK {
		t.Fatalf("save realtime prefs failed: %d %s", recSaveRealtime.Code, recSaveRealtime.Body.String())
	}

	recTestNotif := doReq(t, srv, http.MethodPost, "/api/v3/notifications/test", auth.Token, "", nil)
	if recTestNotif.Code != http.StatusOK {
		t.Fatalf("POST /api/v3/notifications/test failed: %d %s", recTestNotif.Code, recTestNotif.Body.String())
	}
	var testNotifResp struct {
		OK      bool                     `json:"ok"`
		Webhook model.WebhookTestOutcome `json:"webhook"`
		User    model.UserProfile        `json:"user"`
	}
	_ = json.NewDecoder(recTestNotif.Body).Decode(&testNotifResp)
	if !testNotifResp.Webhook.Attempted || !testNotifResp.Webhook.OK || testNotifResp.User.Notifications.LastWebhookStatus != "ok" {
		t.Fatalf("expected test notification to push to saved webhook and update status, got %+v", testNotifResp)
	}

	// 5. Switch to Daily Digest mode, perform a real release grab, verify event is buffered (0 immediate webhook), then flush via API!
	recSaveDaily := doReq(t, srv, http.MethodPatch, "/api/v3/auth/profile", auth.Token, "", map[string]any{
		"notifications": map[string]any{
			"onGrab":          true,
			"onImport":        true,
			"onUpgrade":       true,
			"onHealthIssue":   true,
			"digestFrequency": "daily",
			"webhookUrl":      "https://bark.local/push",
		},
	})
	if recSaveDaily.Code != http.StatusOK {
		t.Fatalf("save daily prefs failed: %d %s", recSaveDaily.Code, recSaveDaily.Body.String())
	}

	// Register online qBittorrent and add a series
	recDC := doReq(t, srv, http.MethodPost, "/api/v3/settings/download-clients", auth.Token, "", map[string]any{
		"name":           "qB-Webhook-Test",
		"implementation": "qBittorrent",
		"host":           "127.0.0.1",
		"port":           18095,
		"enabled":        true,
	})
	if recDC.Code != http.StatusOK {
		t.Fatalf("save dc failed: %s", recDC.Body.String())
	}

	recAdd := doReq(t, srv, http.MethodPost, "/api/v3/series", auth.Token, "", map[string]any{
		"catalogItem": map[string]any{
			"title":             "汇总推送测试剧",
			"originalTitle":     "Digest Push Test",
			"year":              2026,
			"seriesType":        "standard",
			"seasonsCount":      1,
			"episodesPerSeason": 2,
		},
		"qualityProfileId": "qp-1080-web",
		"rootFolder":       t.TempDir(),
		"monitorStrategy":  "all",
		"searchMissingNow": false,
	})
	if recAdd.Code != http.StatusCreated {
		t.Fatalf("add series failed: %d %s", recAdd.Code, recAdd.Body.String())
	}
	var addResp struct {
		CreatedSeries model.Series `json:"createdSeries"`
	}
	_ = json.NewDecoder(recAdd.Body).Decode(&addResp)

	whMu.Lock()
	countBeforeGrab := len(whPayloads)
	whMu.Unlock()

	infoHash := "abcdef1234567890abcdef1234567890abcdef12"
	recGrab := doReq(t, srv, http.MethodPost, "/api/v3/releases/grab", auth.Token, "", map[string]any{
		"seriesId":  addResp.CreatedSeries.ID,
		"episodeId": addResp.CreatedSeries.Seasons[0].Episodes[0].ID,
		"release": map[string]any{
			"id":        "rel-wh-1",
			"title":     "Digest.Push.Test.S01E01.1080p.WEB-DL.mkv",
			"indexer":   "TestIdx",
			"protocol":  "Torrent",
			"quality":   "WEBDL-1080p",
			"sizeGB":    1.8,
			"infoHash":  infoHash,
			"magnetUrl": "magnet:?xt=urn:btih:" + infoHash,
		},
	})
	if recGrab.Code != http.StatusOK {
		t.Fatalf("grab failed: %d %s", recGrab.Code, recGrab.Body.String())
	}
	svc.WaitPendingWebhooks()

	whMu.Lock()
	countAfterGrab := len(whPayloads)
	whMu.Unlock()
	if countAfterGrab != countBeforeGrab {
		t.Fatalf("expected grab in daily digest mode to buffer without immediate webhook, before=%d after=%d", countBeforeGrab, countAfterGrab)
	}

	// Verify GET /api/v3/auth/status reports pendingDigestCount == 1
	recAuthSt := doReq(t, srv, http.MethodGet, "/api/v3/auth/status", auth.Token, "", nil)
	var authSt struct {
		User model.UserProfile `json:"user"`
	}
	_ = json.NewDecoder(recAuthSt.Body).Decode(&authSt)
	if authSt.User.Notifications.PendingDigestCount != 1 {
		t.Fatalf("expected pendingDigestCount=1, got %d", authSt.User.Notifications.PendingDigestCount)
	}

	// Flush digest on demand via POST /api/v3/notifications/digest/flush
	recFlush := doReq(t, srv, http.MethodPost, "/api/v3/notifications/digest/flush", auth.Token, "", nil)
	if recFlush.Code != http.StatusOK {
		t.Fatalf("digest flush failed: %d %s", recFlush.Code, recFlush.Body.String())
	}
	var flushResp struct {
		OK     bool                     `json:"ok"`
		Digest model.DigestFlushOutcome `json:"digest"`
		User   model.UserProfile        `json:"user"`
	}
	_ = json.NewDecoder(recFlush.Body).Decode(&flushResp)
	if !flushResp.OK || flushResp.Digest.BufferedEventsCount != 1 || !flushResp.Digest.Webhook.OK || flushResp.User.Notifications.PendingDigestCount != 0 {
		t.Fatalf("unexpected digest flush response: %+v", flushResp)
	}

	whMu.Lock()
	lastPayload := whPayloads[len(whPayloads)-1]
	lastEvent := whEvents[len(whEvents)-1]
	whMu.Unlock()
	if lastEvent != "digest" || !strings.Contains(lastPayload, "汇总推送测试剧") {
		t.Fatalf("expected flushed webhook payload to contain buffered grab event, event=%s body=%s", lastEvent, lastPayload)
	}

	// Also verify running scheduled task "task-notification-digest" via POST /api/v3/system/tasks/task-notification-digest/run succeeds
	recTask := doReq(t, srv, http.MethodPost, "/api/v3/system/tasks/task-notification-digest/run", auth.Token, "", nil)
	if recTask.Code != http.StatusOK {
		t.Fatalf("expected 200 running task-notification-digest, got %d: %s", recTask.Code, recTask.Body.String())
	}
}
