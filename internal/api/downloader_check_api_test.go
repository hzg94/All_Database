package api

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"

	"jumai/internal/engine"
	"jumai/internal/indexer"
	"jumai/internal/model"
)

type apiMockTransport struct {
	mu       sync.RWMutex
	handlers map[string]http.Handler
}

func installAPIMockTransport(t *testing.T) *apiMockTransport {
	t.Helper()
	tr := &apiMockTransport{
		handlers: make(map[string]http.Handler),
	}
	prevDL := engine.CustomDownloadTransport
	prevWH := engine.CustomWebhookTransport
	prevIdx := indexer.CustomTransport
	engine.CustomDownloadTransport = tr
	engine.CustomWebhookTransport = tr
	indexer.CustomTransport = tr
	t.Cleanup(func() {
		engine.CustomDownloadTransport = prevDL
		engine.CustomWebhookTransport = prevWH
		indexer.CustomTransport = prevIdx
	})
	return tr
}

func (tr *apiMockTransport) register(addr string, h http.Handler) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.handlers[addr] = h
}

func (tr *apiMockTransport) RoundTrip(req *http.Request) (*http.Response, error) {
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

func TestDownloadEndpointsRequireAvailableDownloader(t *testing.T) {
	tr := installAPIMockTransport(t)
	srv, _ := setupTestServer(t)

	recSetup := doReq(t, srv, http.MethodPost, "/api/v3/auth/setup", "", "", map[string]any{
		"username":        "admin",
		"displayName":     "管理员",
		"email":           "admin@jumai.local",
		"password":        "jumai2026",
		"confirmPassword": "jumai2026",
	})
	if recSetup.Code != http.StatusOK {
		t.Fatalf("setup failed: %s", recSetup.Body.String())
	}
	var auth struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(recSetup.Body).Decode(&auth)

	libDir := t.TempDir()
	dlDir := t.TempDir()

	// Add series with searchMissingNow=true without any download client -> 201 Created with warning, 0 queued
	recAdd := doReq(t, srv, http.MethodPost, "/api/v3/series", auth.Token, "", map[string]any{
		"catalogItem": map[string]any{
			"title":             "接口下载校验剧",
			"originalTitle":     "API Downloader Check",
			"year":              2026,
			"seriesType":        "standard",
			"seasonsCount":      1,
			"episodesPerSeason": 2,
		},
		"qualityProfileId": "qp-1080-web",
		"rootFolder":       libDir,
		"monitorStrategy":  "all",
		"searchMissingNow": true,
	})
	if recAdd.Code != http.StatusCreated {
		t.Fatalf("expected 201 on add series, got %d: %s", recAdd.Code, recAdd.Body.String())
	}
	var addResp struct {
		OK            bool         `json:"ok"`
		CreatedSeries model.Series `json:"createdSeries"`
		QueuedCount   int          `json:"queuedCount"`
		Warning       string       `json:"warning"`
	}
	_ = json.NewDecoder(recAdd.Body).Decode(&addResp)
	if addResp.QueuedCount != 0 || addResp.Warning == "" {
		t.Fatalf("expected queuedCount=0 and non-empty warning, got %+v", addResp)
	}

	seriesID := addResp.CreatedSeries.ID
	ep1ID := addResp.CreatedSeries.Seasons[0].Episodes[0].ID
	infoHash := "1111222233334444555566667777888899990000"

	check400 := func(name, method, path string, body any) {
		t.Helper()
		rec := doReq(t, srv, method, path, auth.Token, "", body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: expected 400, got %d: %s", name, rec.Code, rec.Body.String())
		}
	}

	releasePayload := map[string]any{
		"seriesId":  seriesID,
		"episodeId": ep1ID,
		"release": map[string]any{
			"id":        "rel-api-1",
			"title":     "API.Downloader.Check.S01E01.1080p.WEB.mkv",
			"indexer":   "TestIdx",
			"protocol":  "Torrent",
			"quality":   "WEBDL-1080p",
			"sizeGB":    1.4,
			"infoHash":  infoHash,
			"magnetUrl": "magnet:?xt=urn:btih:" + infoHash + "&dn=API.Downloader.Check.S01E01",
		},
	}

	check400("POST /api/v3/releases/grab", http.MethodPost, "/api/v3/releases/grab", releasePayload)
	check400("POST /api/v3/search/episode", http.MethodPost, "/api/v3/search/episode", map[string]any{
		"seriesId":  seriesID,
		"episodeId": ep1ID,
	})
	check400("POST /api/v3/search/series/{id}/missing", http.MethodPost, "/api/v3/search/series/"+seriesID+"/missing", nil)
	check400("POST /api/v3/series/{id}/seasons/1/search", http.MethodPost, "/api/v3/series/"+seriesID+"/seasons/1/search", nil)
	check400("POST /api/v3/search/missing", http.MethodPost, "/api/v3/search/missing", nil)
	check400("POST /api/v3/search/cutoff", http.MethodPost, "/api/v3/search/cutoff", nil)

	// Disable AutoImportCompleted first so we can test POST /api/v3/queue/sync -> completed -> POST /api/v3/queue/{id}/import
	recAuto := doReq(t, srv, http.MethodPut, "/api/v3/settings/automation", auth.Token, "", map[string]any{
		"autoDownloadSimulation": true,
		"autoImportCompleted":    false,
		"rssSyncIntervalMinutes": 15,
		"minSeeders":             1,
	})
	if recAuto.Code != http.StatusOK {
		t.Fatalf("update automation failed: %s", recAuto.Body.String())
	}

	var qbProgress float64 = 0.25
	var qbState = "downloading"
	completedFile := filepath.Join(dlDir, "API.Downloader.Check.S01E01.1080p.WEB.mkv")

	tr.register("127.0.0.1:18090", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/app/version":
			_, _ = w.Write([]byte("v4.6.7"))
		case "/api/v2/app/webapiVersion":
			_, _ = w.Write([]byte("2.9.3"))
		case "/api/v2/app/defaultSavePath":
			_, _ = w.Write([]byte("/remote-dl"))
		case "/api/v2/torrents/add":
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"hash":         infoHash,
					"infohash_v1":  infoHash,
					"name":         "API.Downloader.Check.S01E01.1080p.WEB.mkv",
					"size":         1503238553,
					"total_size":   1503238553,
					"progress":     qbProgress,
					"dlspeed":      10485760,
					"eta":          120,
					"state":        qbState,
					"save_path":    "/remote-dl",
					"content_path": "/remote-dl/API.Downloader.Check.S01E01.1080p.WEB.mkv",
				},
			})
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))

	recSaveDC := doReq(t, srv, http.MethodPost, "/api/v3/settings/download-clients", auth.Token, "", map[string]any{
		"name":           "API-Mock-qB",
		"implementation": "qBittorrent",
		"host":           "127.0.0.1",
		"port":           18090,
		"remotePath":     "/remote-dl",
		"localPath":      dlDir,
		"enabled":        true,
	})
	if recSaveDC.Code != http.StatusOK {
		t.Fatalf("save download client failed (%d): %s", recSaveDC.Code, recSaveDC.Body.String())
	}

	recGrabOK := doReq(t, srv, http.MethodPost, "/api/v3/releases/grab", auth.Token, "", releasePayload)
	if recGrabOK.Code != http.StatusOK {
		t.Fatalf("expected 200 grabbing release with online downloader, got %d: %s", recGrabOK.Code, recGrabOK.Body.String())
	}
	var grabResp struct {
		QueueItem model.QueueItem `json:"queueItem"`
	}
	_ = json.NewDecoder(recGrabOK.Body).Decode(&grabResp)
	if grabResp.QueueItem.ExternalID != infoHash || grabResp.QueueItem.Progress != 25 {
		t.Fatalf("expected real queue item synced at 25%%, got %+v", grabResp.QueueItem)
	}

	// Simulate torrent finishing on disk and in qBittorrent, then call POST /api/v3/queue/sync & POST /api/v3/queue/{id}/import
	_ = os.WriteFile(completedFile, []byte("real-downloaded-mkv-data"), 0o644)
	qbProgress = 1.0
	qbState = "uploading"

	recSync := doReq(t, srv, http.MethodPost, "/api/v3/queue/sync", auth.Token, "", nil)
	if recSync.Code != http.StatusOK {
		t.Fatalf("POST /api/v3/queue/sync failed (%d): %s", recSync.Code, recSync.Body.String())
	}

	recImport := doReq(t, srv, http.MethodPost, "/api/v3/queue/"+grabResp.QueueItem.ID+"/import", auth.Token, "", nil)
	if recImport.Code != http.StatusOK {
		t.Fatalf("POST /api/v3/queue/{id}/import failed (%d): %s", recImport.Code, recImport.Body.String())
	}
	var importResp struct {
		Bootstrap struct {
			Workspace model.WorkspaceSnapshot `json:"workspace"`
		} `json:"bootstrap"`
	}
	_ = json.NewDecoder(recImport.Body).Decode(&importResp)
	if len(importResp.Bootstrap.Workspace.Queue) != 0 {
		t.Fatalf("expected queue cleared after import, got %+v", importResp.Bootstrap.Workspace.Queue)
	}
	epAfter := importResp.Bootstrap.Workspace.Series[0].Seasons[0].Episodes[0]
	if epAfter.Status != model.EpisodeDownloaded || epAfter.FilePath == "" {
		t.Fatalf("expected episode downloaded with real FilePath, got %+v", epAfter)
	}
	if _, err := os.Stat(epAfter.FilePath); err != nil {
		t.Fatalf("expected physical media file on disk at %s: %v", epAfter.FilePath, err)
	}
}

func TestDownloadClientAria2DontSaveTorrentPersistence(t *testing.T) {
	tr := installAPIMockTransport(t)
	srv, _ := setupTestServer(t)

	recSetup := doReq(t, srv, http.MethodPost, "/api/v3/auth/setup", "", "", map[string]any{
		"username":        "admin",
		"displayName":     "管理员",
		"email":           "admin@jumai.local",
		"password":        "jumai2026",
		"confirmPassword": "jumai2026",
	})
	if recSetup.Code != http.StatusOK {
		t.Fatalf("setup failed: %s", recSetup.Body.String())
	}
	var auth struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(recSetup.Body).Decode(&auth)

	tr.register("127.0.0.1:16802", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":"1","result":{"version":"1.37.0","enabledFeatures":["BitTorrent"]}}`))
	}))

	recCreate := doReq(t, srv, http.MethodPost, "/api/v3/settings/download-clients", auth.Token, "", map[string]any{
		"name":            "API-Aria2",
		"implementation":  "Aria2",
		"host":            "127.0.0.1",
		"port":            16802,
		"apiKey":          "aria2-sec",
		"dontSaveTorrent": true,
		"enabled":         true,
	})
	if recCreate.Code != http.StatusOK {
		t.Fatalf("create Aria2 client failed (%d): %s", recCreate.Code, recCreate.Body.String())
	}
	var createResp struct {
		Client    model.DownloadClient `json:"client"`
		Bootstrap struct {
			Workspace model.WorkspaceSnapshot `json:"workspace"`
		} `json:"bootstrap"`
	}
	if err := json.Unmarshal(recCreate.Body.Bytes(), &createResp); err != nil {
		t.Fatalf("decode create resp: %v", err)
	}
	if !createResp.Client.DontSaveTorrent {
		t.Fatalf("expected persisted client.DontSaveTorrent=true, got false")
	}
	if len(createResp.Bootstrap.Workspace.DownloadClients) != 1 || !createResp.Bootstrap.Workspace.DownloadClients[0].DontSaveTorrent {
		t.Fatalf("expected bootstrap download client DontSaveTorrent=true, got %+v", createResp.Bootstrap.Workspace.DownloadClients)
	}

	// Update back to false
	recUpdate := doReq(t, srv, http.MethodPost, "/api/v3/settings/download-clients", auth.Token, "", map[string]any{
		"id":              createResp.Client.ID,
		"name":            "API-Aria2",
		"implementation":  "Aria2",
		"host":            "127.0.0.1",
		"port":            16802,
		"apiKey":          "aria2-sec",
		"dontSaveTorrent": false,
		"enabled":         true,
	})
	if recUpdate.Code != http.StatusOK {
		t.Fatalf("update Aria2 client failed (%d): %s", recUpdate.Code, recUpdate.Body.String())
	}
	var updateResp struct {
		Client model.DownloadClient `json:"client"`
	}
	if err := json.Unmarshal(recUpdate.Body.Bytes(), &updateResp); err != nil {
		t.Fatalf("decode update resp: %v", err)
	}
	if updateResp.Client.DontSaveTorrent {
		t.Fatalf("expected updated client.DontSaveTorrent=false, got true")
	}
}

