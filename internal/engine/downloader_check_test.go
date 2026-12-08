package engine

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"jumai/internal/model"
	"jumai/internal/store"
)

func startMockQBServer(t *testing.T) (host string, port int) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/app/version":
			_, _ = w.Write([]byte("v4.6.7"))
		case "/api/v2/app/webapiVersion":
			_, _ = w.Write([]byte("2.9.3"))
		case "/api/v2/app/defaultSavePath":
			_, _ = w.Write([]byte("/downloads"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parse mock server url failed: %v", err)
	}
	p, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatalf("parse mock server port failed: %v", err)
	}
	return u.Hostname(), p
}

func startMockSABServer(t *testing.T) (host string, port int) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"queue":{"version":"4.3.2","diskspace1":"120.5"}}`))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parse mock sab url failed: %v", err)
	}
	p, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatalf("parse mock sab port failed: %v", err)
	}
	return u.Hostname(), p
}

func closedLocalPort(t *testing.T) (host string, port int) {
	t.Helper()
	srv := httptest.NewServer(http.NewServeMux())
	u, _ := url.Parse(srv.URL)
	p, _ := strconv.Atoi(u.Port())
	srv.Close()
	return u.Hostname(), p
}

func TestDownloadTasksRequireEnabledOnlineProtocolMatchedClient(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store failed: %v", err)
	}
	defer func() { _ = st.Close() }()

	svc, err := NewService(st, nil)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	// Add a series with SearchMissingNow=true when no downloader exists:
	// Series creation must succeed with a warning and 0 queued items.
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
	rel := model.ReleaseCandidate{
		ID:       "rel-1",
		Title:    "Downloader.Check.Show.S01E01.1080p.WEB-DL.mkv",
		Indexer:  "TestIdx",
		Protocol: "Torrent",
		Quality:  model.QualityWEBDL1080p,
		SizeGB:   1.5,
	}

	// 1. No download clients configured -> all download/search paths must reject with ErrValidation
	assertValidationErr := func(name string, gotErr error, substr string) {
		t.Helper()
		if !errors.Is(gotErr, ErrValidation) {
			t.Fatalf("%s: expected ErrValidation, got %v", name, gotErr)
		}
		if substr != "" && !strings.Contains(gotErr.Error(), substr) {
			t.Fatalf("%s: expected error containing %q, got %v", name, substr, gotErr)
		}
	}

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

	// 2. Add an unreachable (closed-port) download client -> SaveDownloadClient marks offline;
	// GrabRelease probes again and rejects with ErrValidation.
	deadHost, deadPort := closedLocalPort(t)
	deadDC, err := svc.SaveDownloadClient(model.DownloadClient{
		Name:           "Offline-qB",
		Implementation: "qBittorrent",
		Host:           deadHost,
		Port:           deadPort,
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

	// 3. Disable all clients -> rejected with disabled message
	deadDC.Enabled = false
	if _, err := svc.SaveDownloadClient(deadDC); err != nil {
		t.Fatalf("SaveDownloadClient(disable) failed: %v", err)
	}
	_, err = svc.GrabRelease(created.ID, ep1ID, rel)
	assertValidationErr("GrabRelease(disabled client)", err, "所有下载器均已停用")

	// 4. Add an online Usenet (SABnzbd) client only, then grab a Torrent release -> protocol mismatch rejection
	sabHost, sabPort := startMockSABServer(t)
	sabDC, err := svc.SaveDownloadClient(model.DownloadClient{
		Name:           "Online-SAB",
		Implementation: "SABnzbd",
		Host:           sabHost,
		Port:           sabPort,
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

	// 5. Add an online qBittorrent client -> GrabRelease succeeds
	qbHost, qbPort := startMockQBServer(t)
	qbDC, err := svc.SaveDownloadClient(model.DownloadClient{
		Name:           "Online-qB",
		Implementation: "qBittorrent",
		Host:           qbHost,
		Port:           qbPort,
		Enabled:        true,
	})
	if err != nil {
		t.Fatalf("SaveDownloadClient(qB) failed: %v", err)
	}
	if qbDC.Status != "online" {
		t.Fatalf("expected qBittorrent online, got %s (%s)", qbDC.Status, qbDC.LastMessage)
	}

	qItem, err := svc.GrabRelease(created.ID, ep1ID, rel)
	if err != nil {
		t.Fatalf("GrabRelease(online client) failed: %v", err)
	}
	if qItem.DownloadClient != "Online-qB" || qItem.Status != "downloading" {
		t.Fatalf("unexpected queue item: %+v", qItem)
	}

	// 6. Pause task, delete qB client, then try resuming -> must reject with ErrValidation
	if err := svc.ToggleQueuePause(qItem.ID); err != nil {
		t.Fatalf("ToggleQueuePause(pause) failed: %v", err)
	}
	if err := svc.DeleteDownloadClient(qbDC.ID); err != nil {
		t.Fatalf("DeleteDownloadClient failed: %v", err)
	}
	err = svc.ToggleQueuePause(qItem.ID)
	assertValidationErr("ToggleQueuePause(resume without Torrent client)", err, "Torrent")

	// Re-add online qB client -> resume succeeds, then disabling qB pauses active simulation ticks
	qbDC2, err := svc.SaveDownloadClient(model.DownloadClient{
		Name:           fmt.Sprintf("Online-qB-%d", qbPort),
		Implementation: "qBittorrent",
		Host:           qbHost,
		Port:           qbPort,
		Enabled:        true,
	})
	if err != nil {
		t.Fatalf("re-add qB failed: %v", err)
	}
	if err := svc.ToggleQueuePause(qItem.ID); err != nil {
		t.Fatalf("ToggleQueuePause(resume with online client) failed: %v", err)
	}

	if _, err := svc.UpdateAutomationConfig(model.AutomationConfig{
		AutoDownloadSimulation: true,
		AutoImportCompleted:    true,
		RssSyncIntervalMinutes: 15,
		MinSeeders:             3,
	}); err != nil {
		t.Fatalf("UpdateAutomationConfig failed: %v", err)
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
