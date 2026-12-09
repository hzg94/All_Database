package engine

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"jumai/internal/model"
	"jumai/internal/sse"
	"jumai/internal/store"
)

type capturedWebhookReq struct {
	Host     string
	Path     string
	EventHdr string
	FreqHdr  string
	RawBody  string
	JSONBody map[string]any
}

type webhookMockRoundTripper struct {
	mu       sync.Mutex
	handlers map[string]func(req *http.Request, body []byte) (int, string)
	captured []capturedWebhookReq
}

func installEngineWebhookMock(t *testing.T) *webhookMockRoundTripper {
	t.Helper()
	rt := &webhookMockRoundTripper{
		handlers: make(map[string]func(req *http.Request, body []byte) (int, string)),
	}
	prev := CustomWebhookTransport
	CustomWebhookTransport = rt
	t.Cleanup(func() {
		CustomWebhookTransport = prev
	})
	return rt
}

func (rt *webhookMockRoundTripper) onHost(host string, fn func(req *http.Request, body []byte) (int, string)) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.handlers[host] = fn
}

func (rt *webhookMockRoundTripper) requests() []capturedWebhookReq {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	out := make([]capturedWebhookReq, len(rt.captured))
	copy(out, rt.captured)
	return out
}

func (rt *webhookMockRoundTripper) resetCaptured() {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.captured = nil
}

func (rt *webhookMockRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	var raw []byte
	if req.Body != nil {
		raw, _ = io.ReadAll(req.Body)
		_ = req.Body.Close()
	}
	var parsed map[string]any
	_ = json.Unmarshal(raw, &parsed)

	rt.mu.Lock()
	rt.captured = append(rt.captured, capturedWebhookReq{
		Host:     req.URL.Host,
		Path:     req.URL.Path,
		EventHdr: req.Header.Get("X-Jumai-Event"),
		FreqHdr:  req.Header.Get("X-Jumai-Frequency"),
		RawBody:  string(raw),
		JSONBody: parsed,
	})
	fn := rt.handlers[req.URL.Host]
	rt.mu.Unlock()

	rec := httptest.NewRecorder()
	rec.Header().Set("Content-Type", "application/json")
	if fn != nil {
		code, respBody := fn(req, raw)
		rec.WriteHeader(code)
		if respBody != "" {
			_, _ = rec.WriteString(respBody)
		}
	} else {
		rec.WriteHeader(http.StatusOK)
		_, _ = rec.WriteString(`{"ok":true}`)
	}
	resp := rec.Result()
	resp.Request = req
	return resp, nil
}

func TestWebhookPlatformFormattingAndValidation(t *testing.T) {
	mock := installEngineWebhookMock(t)

	if _, err := NormalizeAndValidateNotificationPrefs(model.NotificationPrefs{
		DigestFrequency: "invalid-freq",
	}, model.NotificationPrefs{}); err == nil {
		t.Fatalf("expected error on invalid digestFrequency")
	}
	if _, err := NormalizeAndValidateNotificationPrefs(model.NotificationPrefs{
		DigestFrequency: model.DigestRealtime,
		WebhookURL:      "not-an-http-endpoint",
	}, model.NotificationPrefs{}); err == nil {
		t.Fatalf("expected error on non-http(s) webhookUrl")
	}

	mock.onHost("bark.local", func(req *http.Request, body []byte) (int, string) {
		return http.StatusOK, `{"code":200,"message":"success"}`
	})
	barkRes := DeliverWebhookLive(context.Background(), "https://bark.local/push", WebhookEventPayload{
		EventType: "import",
		Frequency: model.DigestRealtime,
		Title:     "《三体》S01E01 已入库",
		Message:   "已硬链接归档至 /media/tv",
	})
	if !barkRes.OK || barkRes.Provider != "Bark" {
		t.Fatalf("expected Bark success, got %+v", barkRes)
	}

	mock.onHost("receiver.local", func(req *http.Request, body []byte) (int, string) {
		return http.StatusOK, `{"errcode":310000,"errmsg":"rejected"}`
	})
	appErrRes := DeliverWebhookLive(context.Background(), "https://receiver.local/callback", WebhookEventPayload{
		EventType: "test",
		Title:     "测试",
		Message:   "测试消息",
	})
	if appErrRes.OK || !strings.Contains(appErrRes.Detail, "310000") {
		t.Fatalf("expected errcode=310000 inside HTTP 200 to be flagged as failure, got %+v", appErrRes)
	}

	reqs := mock.requests()
	if len(reqs) != 2 {
		t.Fatalf("expected 2 webhook requests, got %d", len(reqs))
	}
	if reqs[0].JSONBody["body"] != "已硬链接归档至 /media/tv" {
		t.Fatalf("expected Bark body field, got %s", reqs[0].RawBody)
	}
}

func TestRealtimeWebhookPushAndCategoryFiltering(t *testing.T) {
	mock := installEngineWebhookMock(t)
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	svc, err := NewService(st, sse.NewHub())
	if err != nil {
		t.Fatalf("new service: %v", err)
	}

	owner, _, err := svc.SetupOwner(SetupOwnerInput{
		Username:        "admin",
		DisplayName:     "管理员",
		Email:           "admin@jumai.local",
		Password:        "jumai2026",
		ConfirmPassword: "jumai2026",
	}, "GoTest", "127.0.0.1")
	if err != nil {
		t.Fatalf("setup owner: %v", err)
	}

	_, err = svc.UpdateProfile(owner.ID, "", UpdateProfileInput{
		Notifications: &model.NotificationPrefs{
			OnGrab:          true,
			OnImport:        true,
			OnUpgrade:       false,
			OnHealthIssue:   true,
			DigestFrequency: model.DigestRealtime,
			WebhookURL:      "https://notify.local/push",
		},
	})
	if err != nil {
		t.Fatalf("update profile notifications: %v", err)
	}

	svc.mu.Lock()
	svc.pushNotificationLocked("grab", "已抓取《漫长的季节》S01E01", "1080p WEB-DL", "ser-1")
	svc.pushNotificationLocked("upgrade", "《漫长的季节》S01E01 洗版升级", "2160p HDR", "ser-1")
	svc.pushNotificationLocked("import", "《漫长的季节》S01E01 已入库", "硬链接成功", "ser-1")
	_ = svc.persistLocked()
	svc.mu.Unlock()

	svc.WaitPendingWebhooks()

	reqs := mock.requests()
	if len(reqs) != 2 {
		t.Fatalf("expected 2 realtime webhook pushes (grab + import, excluding disabled upgrade), got %d", len(reqs))
	}
	gotPair := reqs[0].EventHdr + "," + reqs[1].EventHdr
	if gotPair != "grab,import" && gotPair != "import,grab" {
		t.Fatalf("unexpected X-Jumai-Event headers: %s, %s", reqs[0].EventHdr, reqs[1].EventHdr)
	}

	boot := svc.GetBootstrapPayload()
	if len(boot.Workspace.Notifications) != 2 {
		t.Fatalf("expected 2 in-app notifications in realtime mode, got %d", len(boot.Workspace.Notifications))
	}
}

func TestDailyAndWeeklyDigestBufferingPersistenceAndRetry(t *testing.T) {
	mock := installEngineWebhookMock(t)
	dir := t.TempDir()

	st1, err := store.Open(dir)
	if err != nil {
		t.Fatalf("open store 1: %v", err)
	}
	svc1, err := NewService(st1, sse.NewHub())
	if err != nil {
		t.Fatalf("new service 1: %v", err)
	}

	owner, rawToken, err := svc1.SetupOwner(SetupOwnerInput{
		Username:        "admin",
		DisplayName:     "林深",
		Email:           "admin@jumai.local",
		Password:        "jumai2026",
		ConfirmPassword: "jumai2026",
	}, "GoTest", "127.0.0.1")
	if err != nil {
		t.Fatalf("setup owner: %v", err)
	}

	_, err = svc1.UpdateProfile(owner.ID, "", UpdateProfileInput{
		Notifications: &model.NotificationPrefs{
			OnGrab:          true,
			OnImport:        true,
			OnUpgrade:       true,
			OnHealthIssue:   true,
			DigestFrequency: model.DigestDaily,
			WebhookURL:      "https://digest.local/hook",
		},
	})
	if err != nil {
		t.Fatalf("set daily digest prefs: %v", err)
	}

	svc1.mu.Lock()
	svc1.state.Workspace.Series = append(svc1.state.Workspace.Series, model.Series{
		ID:        "ser-digest-1",
		Title:     "深空回响",
		Year:      2026,
		Monitored: true,
		Seasons: []model.Season{
			{
				SeasonNumber: 1,
				Monitored:    true,
				Episodes: []model.Episode{
					{
						ID:            "ep-d1",
						SeasonNumber:  1,
						EpisodeNumber: 5,
						Title:         "第五集",
						AirDate:       "2026-12-15",
						Monitored:     true,
						Status:        model.EpisodeUpcoming,
					},
				},
			},
		},
	})
	svc1.pushNotificationLocked("grab", "已抓取《深空回响》S01E03", "WEBDL-2160p", "ser-digest-1")
	svc1.pushNotificationLocked("import", "《深空回响》S01E03 已入库", "硬链接至 /media/tv", "ser-digest-1")
	if err := svc1.persistLocked(); err != nil {
		svc1.mu.Unlock()
		t.Fatalf("persist buffered state: %v", err)
	}
	svc1.mu.Unlock()
	svc1.WaitPendingWebhooks()

	if got := len(mock.requests()); got != 0 {
		t.Fatalf("expected 0 realtime webhooks while in daily digest mode, got %d", got)
	}
	if notifs := len(svc1.GetBootstrapPayload().Workspace.Notifications); notifs != 0 {
		t.Fatalf("expected 0 immediate in-app notifications before daily digest window, got %d", notifs)
	}
	if authSt := svc1.GetAuthStatus(rawToken); authSt.User == nil || authSt.User.Notifications.PendingDigestCount != 2 {
		t.Fatalf("expected PendingDigestCount=2 before restart, got %+v", authSt.User)
	}

	_ = st1.Close()

	st2, err := store.Open(dir)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	t.Cleanup(func() { _ = st2.Close() })
	svc2, err := NewService(st2, sse.NewHub())
	if err != nil {
		t.Fatalf("new service 2: %v", err)
	}

	uRestarted, _, authErr := svc2.AuthenticateRequest("", owner.APIKey)
	if authErr != nil || uRestarted == nil || uRestarted.Notifications.PendingDigestCount != 2 {
		t.Fatalf("expected PendingDigestCount=2 after SQLite restart, got user=%+v err=%v", uRestarted, authErr)
	}

	cst := LoadAccountTimezone("Asia/Shanghai")

	flushedEarly, _ := svc2.ProcessDueNotificationDigests(time.Date(2026, 12, 9, 20, 30, 0, 0, cst))
	if flushedEarly != 0 || len(mock.requests()) != 0 {
		t.Fatalf("expected 0 digests flushed at 20:30 CST, got flushed=%d reqs=%d", flushedEarly, len(mock.requests()))
	}

	mock.onHost("digest.local", func(req *http.Request, body []byte) (int, string) {
		return http.StatusBadGateway, "upstream unavailable"
	})
	flushedFail, _ := svc2.ProcessDueNotificationDigests(time.Date(2026, 12, 9, 21, 0, 0, 0, cst))
	if flushedFail != 0 {
		t.Fatalf("expected flushed=0 when webhook returns 502, got %d", flushedFail)
	}
	if uAfterFail, _, _ := svc2.AuthenticateRequest("", owner.APIKey); uAfterFail == nil || uAfterFail.Notifications.PendingDigestCount != 2 || uAfterFail.Notifications.LastWebhookStatus != "error" {
		t.Fatalf("expected PendingDigestCount=2 preserved and status=error on 502, got %+v", uAfterFail)
	}

	mock.resetCaptured()
	_, _ = svc2.ProcessDueNotificationDigests(time.Date(2026, 12, 9, 21, 1, 0, 0, cst))
	if len(mock.requests()) != 0 {
		t.Fatalf("expected retry backoff to suppress immediate retry at 21:01 CST, got %d requests", len(mock.requests()))
	}

	mock.onHost("digest.local", func(req *http.Request, body []byte) (int, string) {
		return http.StatusNoContent, ""
	})
	flushedOK, summary := svc2.ProcessDueNotificationDigests(time.Date(2026, 12, 9, 21, 12, 0, 0, cst))
	if flushedOK != 1 {
		t.Fatalf("expected 1 account flushed at 21:12 CST, got %d (%s)", flushedOK, summary)
	}
	reqs := mock.requests()
	if len(reqs) != 1 || reqs[0].EventHdr != "digest" || reqs[0].FreqHdr != "daily" {
		t.Fatalf("expected 1 daily digest webhook request, got %+v", reqs)
	}
	if !strings.Contains(reqs[0].RawBody, "深空回响") {
		t.Fatalf("expected digest body to mention buffered series event, got %s", reqs[0].RawBody)
	}
	if uAfterOK, _, _ := svc2.AuthenticateRequest("", owner.APIKey); uAfterOK == nil || uAfterOK.Notifications.PendingDigestCount != 0 || uAfterOK.Notifications.LastWebhookStatus != "ok" {
		t.Fatalf("expected PendingDigestCount=0 and LastWebhookStatus=ok after flush, got %+v", uAfterOK)
	}

	mock.resetCaptured()
	flushedDup, _ := svc2.ProcessDueNotificationDigests(time.Date(2026, 12, 9, 21, 45, 0, 0, cst))
	if flushedDup != 0 || len(mock.requests()) != 0 {
		t.Fatalf("expected duplicate daily window to be skipped, got flushed=%d", flushedDup)
	}

	_, err = svc2.UpdateProfile(owner.ID, "", UpdateProfileInput{
		Notifications: &model.NotificationPrefs{
			OnGrab:          true,
			OnImport:        true,
			OnUpgrade:       true,
			OnHealthIssue:   true,
			DigestFrequency: model.DigestWeekly,
			WebhookURL:      "https://digest.local/weekly",
		},
	})
	if err != nil {
		t.Fatalf("switch to weekly digest: %v", err)
	}

	if fSat, _ := svc2.ProcessDueNotificationDigests(time.Date(2026, 12, 12, 21, 5, 0, 0, cst)); fSat != 0 {
		t.Fatalf("expected weekly digest NOT to fire on Saturday, got %d", fSat)
	}
	if fSun, _ := svc2.ProcessDueNotificationDigests(time.Date(2026, 12, 13, 21, 5, 0, 0, cst)); fSun != 1 {
		t.Fatalf("expected weekly digest to fire on Sunday 21:05 CST, got %d", fSun)
	}
	wReqs := mock.requests()
	if len(wReqs) != 1 || wReqs[0].FreqHdr != "weekly" || !strings.Contains(wReqs[0].RawBody, "每周播出与入库周报") || !strings.Contains(wReqs[0].RawBody, "S01E05") {
		t.Fatalf("expected weekly report with upcoming S01E05 airing schedule, got %+v", wReqs)
	}
}
