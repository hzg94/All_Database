package api

import (
	"crypto/sha1"
	"encoding/hex"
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

	"jumai/internal/model"
)

type qbDeleteRecord struct {
	Hashes      string
	DeleteFiles string
}

type mockQBState struct {
	mu       sync.Mutex
	torrents map[string]map[string]any
	files    map[string][]map[string]any
	deletes  []qbDeleteRecord
}

func newMockQBHandler() (http.Handler, *mockQBState) {
	st := &mockQBState{
		torrents: make(map[string]map[string]any),
		files:    make(map[string][]map[string]any),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v2/auth/login", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "SID", Value: "test-sid", Path: "/"})
		_, _ = io.WriteString(w, "Ok.")
	})
	mux.HandleFunc("/api/v2/app/version", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "v4.6.5")
	})
	mux.HandleFunc("/api/v2/torrents/add", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "Ok.")
	})
	mux.HandleFunc("/api/v2/torrents/info", func(w http.ResponseWriter, r *http.Request) {
		st.mu.Lock()
		defer st.mu.Unlock()
		list := make([]map[string]any, 0, len(st.torrents))
		for _, t := range st.torrents {
			list = append(list, t)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(list)
	})
	mux.HandleFunc("/api/v2/torrents/files", func(w http.ResponseWriter, r *http.Request) {
		st.mu.Lock()
		defer st.mu.Unlock()
		h := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("hash")))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(st.files[h])
	})
	mux.HandleFunc("/api/v2/torrents/delete", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		vals, _ := url.ParseQuery(string(body))
		st.mu.Lock()
		st.deletes = append(st.deletes, qbDeleteRecord{
			Hashes:      vals.Get("hashes"),
			DeleteFiles: vals.Get("deleteFiles"),
		})
		for _, h := range strings.Split(vals.Get("hashes"), "|") {
			delete(st.torrents, strings.ToLower(strings.TrimSpace(h)))
		}
		st.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	})
	return mux, st
}

func makeSHA1Hash(seed string) string {
	sum := sha1.Sum([]byte(seed))
	return strings.ToLower(hex.EncodeToString(sum[:]))
}

func assertAPIStatus(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int) {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("expected HTTP %d, got %d: %s", wantStatus, rec.Code, rec.Body.String())
	}
}

func TestQueueImportRemoveSourceOptions(t *testing.T) {
	tr := installAPIMockTransport(t)
	qbHandler, qbState := newMockQBHandler()
	tr.register("127.0.0.1:28081", qbHandler)

	srv, svc := setupTestServer(t)
	token := setupOwnerForDeleteTests(t, srv)
	qpID := svc.GetBootstrapPayload().Workspace.QualityProfiles[0].ID

	tmpDir := t.TempDir()
	libraryRoot := filepath.Join(tmpDir, "library")
	downloadsDir := filepath.Join(tmpDir, "downloads")
	if err := os.MkdirAll(libraryRoot, 0o755); err != nil {
		t.Fatalf("mkdir libraryRoot: %v", err)
	}
	if err := os.MkdirAll(downloadsDir, 0o755); err != nil {
		t.Fatalf("mkdir downloadsDir: %v", err)
	}

	assertAPIStatus(t, doReq(t, srv, http.MethodPost, "/api/v3/settings/root-folders", token, "", map[string]any{
		"path": libraryRoot,
	}), http.StatusOK)

	// Configure qBittorrent with removeCompletedDownloads=true and explicit removeSourceFiles=false
	rec := doReq(t, srv, http.MethodPost, "/api/v3/settings/download-clients", token, "", map[string]any{
		"name":                     "qB-KeepSource",
		"implementation":           "qBittorrent",
		"host":                     "127.0.0.1",
		"port":                     28081,
		"category":                 "tv-sonarr",
		"savePath":                 "/downloads",
		"remotePath":               "/downloads",
		"localPath":                downloadsDir,
		"removeCompletedDownloads": true,
		"removeSourceFiles":        false,
		"enabled":                  true,
	})
	assertAPIStatus(t, rec, http.StatusOK)
	var clientResp struct {
		Client model.DownloadClient `json:"client"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &clientResp); err != nil {
		t.Fatalf("decode client resp: %v", err)
	}
	if clientResp.Client.RemoveSourceFiles == nil || *clientResp.Client.RemoveSourceFiles {
		t.Fatalf("expected persisted removeSourceFiles=false, got %v", clientResp.Client.RemoveSourceFiles)
	}

	// Create Series with 3 episodes
	addSerRec := doReq(t, srv, http.MethodPost, "/api/v3/series", token, "", map[string]any{
		"catalogItem": map[string]any{
			"title":             "Test Source Control",
			"originalTitle":     "Test Source Control",
			"year":              2026,
			"network":           "HBO",
			"status":            "continuing",
			"seriesType":        "standard",
			"seasonsCount":      1,
			"episodesPerSeason": 3,
		},
		"qualityProfileId": qpID,
		"rootFolder":       libraryRoot,
		"monitorStrategy":  "all",
	})
	assertAPIStatus(t, addSerRec, http.StatusCreated)
	assertAPIStatus(t, doReq(t, srv, http.MethodPut, "/api/v3/settings/automation", token, "", map[string]any{
		"autoImportCompleted": false,
	}), http.StatusOK)

	bs := svc.GetBootstrapPayload()
	ser := bs.Workspace.Series[len(bs.Workspace.Series)-1]
	eps := ser.Seasons[0].Episodes

	setupEpRelease := func(epIdx int, folderName, videoName, sidecarName, extraName string) (queueID string, hash string, folderPath, videoPath, extraPath string) {
		hash = makeSHA1Hash(fmt.Sprintf("hash-%d", epIdx))
		folderPath = filepath.Join(downloadsDir, folderName)
		if err := os.MkdirAll(folderPath, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", folderPath, err)
		}
		videoPath = filepath.Join(folderPath, videoName)
		sidecarPath := filepath.Join(folderPath, sidecarName)
		extraPath = filepath.Join(folderPath, extraName)
		if err := os.WriteFile(videoPath, []byte(fmt.Sprintf("video-payload-%d", epIdx)), 0o644); err != nil {
			t.Fatalf("write video: %v", err)
		}
		if err := os.WriteFile(sidecarPath, []byte("sub"), 0o644); err != nil {
			t.Fatalf("write sidecar: %v", err)
		}
		if err := os.WriteFile(extraPath, []byte("extra"), 0o644); err != nil {
			t.Fatalf("write extra: %v", err)
		}

		qbState.mu.Lock()
		qbState.torrents[hash] = map[string]any{
			"hash":         hash,
			"name":         folderName,
			"size":         1024 * 1024 * 500,
			"progress":     1.0,
			"dlspeed":      0,
			"eta":          0,
			"state":        "uploading",
			"save_path":    "/downloads",
			"content_path": "/downloads/" + folderName,
			"category":     "tv-sonarr",
		}
		qbState.files[hash] = []map[string]any{
			{"name": folderName + "/" + videoName, "size": 1024 * 1024 * 490},
			{"name": folderName + "/" + sidecarName, "size": 2048},
			{"name": folderName + "/" + extraName, "size": 512},
		}
		qbState.mu.Unlock()

		grabRec := doReq(t, srv, http.MethodPost, "/api/v3/releases/grab", token, "", map[string]any{
			"seriesId":  ser.ID,
			"episodeId": eps[epIdx].ID,
			"release": map[string]any{
				"id":          fmt.Sprintf("rel-%d", epIdx),
				"title":       folderName,
				"indexer":     "TestTracker",
				"protocol":    "Torrent",
				"quality":     "WEBDL-1080p",
				"downloadUrl": fmt.Sprintf("magnet:?xt=urn:btih:%s", hash),
			},
		})
		assertAPIStatus(t, grabRec, http.StatusOK)

		curQ := svc.GetBootstrapPayload().Workspace.Queue
		for _, q := range curQ {
			if q.EpisodeID == eps[epIdx].ID {
				queueID = q.ID
				break
			}
		}
		if queueID == "" {
			t.Fatalf("queue item not created for ep %d", epIdx)
		}
		return queueID, hash, folderPath, videoPath, extraPath
	}

	// Case 1: Client removeCompletedDownloads=true & removeSourceFiles=false, no override -> keeps original files & sends deleteFiles=false
	q1, h1, _, v1, ex1 := setupEpRelease(0, "Test.Source.Control.S01E01.1080p.WEB-DL-GRP", "Test.Source.Control.S01E01.mkv", "Test.Source.Control.S01E01.ass", "sample.txt")
	assertAPIStatus(t, doReq(t, srv, http.MethodPost, "/api/v3/queue/"+q1+"/import", token, "", nil), http.StatusOK)

	if _, err := os.Stat(v1); err != nil {
		t.Fatalf("Case 1 expected source video preserved when removeSourceFiles=false: %v", err)
	}
	if _, err := os.Stat(ex1); err != nil {
		t.Fatalf("Case 1 expected extra file preserved: %v", err)
	}
	qbState.mu.Lock()
	if len(qbState.deletes) != 1 || qbState.deletes[0].Hashes != h1 || qbState.deletes[0].DeleteFiles != "false" {
		t.Fatalf("Case 1 expected qB delete(hashes=%s, deleteFiles=false), got %+v", h1, qbState.deletes)
	}
	qbState.mu.Unlock()

	// Case 2: Client removeCompletedDownloads=false & removeSourceFiles=false, explicit ?removeSource=true -> moves & cleans folder + deleteFiles=true
	assertAPIStatus(t, doReq(t, srv, http.MethodPost, "/api/v3/settings/download-clients", token, "", map[string]any{
		"id":                       clientResp.Client.ID,
		"name":                     "qB-KeepSource",
		"implementation":           "qBittorrent",
		"host":                     "127.0.0.1",
		"port":                     28081,
		"category":                 "tv-sonarr",
		"savePath":                 "/downloads",
		"remotePath":               "/downloads",
		"localPath":                downloadsDir,
		"removeCompletedDownloads": false,
		"removeSourceFiles":        false,
		"enabled":                  true,
	}), http.StatusOK)

	q2, h2, f2, v2, ex2 := setupEpRelease(1, "Test.Source.Control.S01E02.1080p.WEB-DL-GRP", "Test.Source.Control.S01E02.mkv", "Test.Source.Control.S01E02.srt", "readme.txt")
	assertAPIStatus(t, doReq(t, srv, http.MethodPost, "/api/v3/queue/"+q2+"/import?removeSource=true", token, "", nil), http.StatusOK)

	if _, err := os.Stat(v2); !os.IsNotExist(err) {
		t.Fatalf("Case 2 expected source video removed when removeSource=true, stat err=%v", err)
	}
	if _, err := os.Stat(ex2); !os.IsNotExist(err) {
		t.Fatalf("Case 2 expected leftover folder extra file removed, stat err=%v", err)
	}
	if _, err := os.Stat(f2); !os.IsNotExist(err) {
		t.Fatalf("Case 2 expected download release directory removed, stat err=%v", err)
	}
	serAfter2 := svc.GetBootstrapPayload().Workspace.Series[len(svc.GetBootstrapPayload().Workspace.Series)-1]
	ep2ImportedPath := serAfter2.Seasons[0].Episodes[1].FilePath
	if ep2ImportedPath == "" {
		t.Fatalf("Case 2 expected ep2 FilePath populated")
	}
	if _, err := os.Stat(ep2ImportedPath); err != nil {
		t.Fatalf("Case 2 expected library file to exist at %s: %v", ep2ImportedPath, err)
	}
	qbState.mu.Lock()
	if len(qbState.deletes) != 2 || qbState.deletes[1].Hashes != h2 || qbState.deletes[1].DeleteFiles != "true" {
		t.Fatalf("Case 2 expected qB delete(hashes=%s, deleteFiles=true), got %+v", h2, qbState.deletes)
	}
	qbState.mu.Unlock()

	// Case 3: Client removeCompletedDownloads=true & removeSourceFiles=true, explicit ?removeSource=false override -> keeps original files & sends deleteFiles=false
	assertAPIStatus(t, doReq(t, srv, http.MethodPost, "/api/v3/settings/download-clients", token, "", map[string]any{
		"id":                       clientResp.Client.ID,
		"name":                     "qB-KeepSource",
		"implementation":           "qBittorrent",
		"host":                     "127.0.0.1",
		"port":                     28081,
		"category":                 "tv-sonarr",
		"savePath":                 "/downloads",
		"remotePath":               "/downloads",
		"localPath":                downloadsDir,
		"removeCompletedDownloads": true,
		"removeSourceFiles":        true,
		"enabled":                  true,
	}), http.StatusOK)

	q3, h3, _, v3, _ := setupEpRelease(2, "Test.Source.Control.S01E03.1080p.WEB-DL-GRP", "Test.Source.Control.S01E03.mkv", "Test.Source.Control.S01E03.ass", "nfo.txt")
	assertAPIStatus(t, doReq(t, srv, http.MethodPost, "/api/v3/queue/"+q3+"/import?removeSource=false", token, "", nil), http.StatusOK)

	if _, err := os.Stat(v3); err != nil {
		t.Fatalf("Case 3 expected source video preserved when override removeSource=false: %v", err)
	}
	qbState.mu.Lock()
	if len(qbState.deletes) != 3 || qbState.deletes[2].Hashes != h3 || qbState.deletes[2].DeleteFiles != "false" {
		t.Fatalf("Case 3 expected qB delete(hashes=%s, deleteFiles=false), got %+v", h3, qbState.deletes)
	}
	qbState.mu.Unlock()
}

func TestQueueRemoveDeleteFilesOptionsAndLocalCleanup(t *testing.T) {
	tr := installAPIMockTransport(t)
	qbHandler, qbState := newMockQBHandler()
	tr.register("127.0.0.1:28082", qbHandler)

	var (
		ariaMu          sync.Mutex
		ariaRemovedGIDs []string
		ariaFolder      string
		ariaVideo       string
		ariaSidecar     string
		downloadsDir    string
	)
	tr.register("127.0.0.1:26800", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var rpc struct {
			Method string `json:"method"`
			Params []any  `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&rpc)
		w.Header().Set("Content-Type", "application/json")
		switch rpc.Method {
		case "aria2.getVersion":
			_, _ = io.WriteString(w, `{"id":"1","jsonrpc":"2.0","result":{"version":"1.37.0"}}`)
		case "aria2.addUri":
			_, _ = io.WriteString(w, `{"id":"1","jsonrpc":"2.0","result":"aria-gid-01"}`)
		case "aria2.tellStatus":
			resp := map[string]any{
				"id":      "1",
				"jsonrpc": "2.0",
				"result": map[string]any{
					"gid":             "aria-gid-01",
					"status":          "complete",
					"totalLength":     "1000",
					"completedLength": "1000",
					"downloadSpeed":   "0",
					"dir":             ariaFolder,
					"files": []map[string]any{
						{"path": ariaVideo},
						{"path": ariaSidecar},
					},
				},
			}
			_ = json.NewEncoder(w).Encode(resp)
		case "aria2.forceRemove":
			ariaMu.Lock()
			if len(rpc.Params) >= 2 {
				ariaRemovedGIDs = append(ariaRemovedGIDs, fmt.Sprint(rpc.Params[1]))
			}
			ariaMu.Unlock()
			_, _ = io.WriteString(w, `{"id":"1","jsonrpc":"2.0","result":"aria-gid-01"}`)
		case "aria2.removeDownloadResult":
			_, _ = io.WriteString(w, `{"id":"1","jsonrpc":"2.0","result":"OK"}`)
		default:
			_, _ = io.WriteString(w, `{"id":"1","jsonrpc":"2.0","result":{}}`)
		}
	}))

	srv, svc := setupTestServer(t)
	token := setupOwnerForDeleteTests(t, srv)
	qpID := svc.GetBootstrapPayload().Workspace.QualityProfiles[0].ID

	tmpDir := t.TempDir()
	libraryRoot := filepath.Join(tmpDir, "library")
	downloadsDir = filepath.Join(tmpDir, "downloads")
	if err := os.MkdirAll(libraryRoot, 0o755); err != nil {
		t.Fatalf("mkdir libraryRoot: %v", err)
	}
	if err := os.MkdirAll(downloadsDir, 0o755); err != nil {
		t.Fatalf("mkdir downloadsDir: %v", err)
	}

	assertAPIStatus(t, doReq(t, srv, http.MethodPost, "/api/v3/settings/root-folders", token, "", map[string]any{
		"path": libraryRoot,
	}), http.StatusOK)

	recQB := doReq(t, srv, http.MethodPost, "/api/v3/settings/download-clients", token, "", map[string]any{
		"name":                     "qB-QueueTest",
		"implementation":           "qBittorrent",
		"host":                     "127.0.0.1",
		"port":                     28082,
		"category":                 "tv-sonarr",
		"savePath":                 downloadsDir,
		"remotePath":               downloadsDir,
		"localPath":                downloadsDir,
		"removeCompletedDownloads": false,
		"removeFailedDownloads":    true,
		"enabled":                  true,
		"priority":                 1,
	})
	assertAPIStatus(t, recQB, http.StatusOK)

	recAria := doReq(t, srv, http.MethodPost, "/api/v3/settings/download-clients", token, "", map[string]any{
		"name":           "Aria2-QueueTest",
		"implementation": "Aria2",
		"host":           "127.0.0.1",
		"port":           26800,
		"apiKey":         "secret",
		"savePath":       downloadsDir,
		"remotePath":     downloadsDir,
		"localPath":      downloadsDir,
		"enabled":        true,
		"priority":       2,
	})
	assertAPIStatus(t, recAria, http.StatusOK)

	addSerRec := doReq(t, srv, http.MethodPost, "/api/v3/series", token, "", map[string]any{
		"catalogItem": map[string]any{
			"title":             "Remove Queue Test",
			"originalTitle":     "Remove Queue Test",
			"year":              2026,
			"network":           "HBO",
			"status":            "continuing",
			"seriesType":        "standard",
			"seasonsCount":      1,
			"episodesPerSeason": 3,
		},
		"qualityProfileId": qpID,
		"rootFolder":       libraryRoot,
		"monitorStrategy":  "all",
	})
	assertAPIStatus(t, addSerRec, http.StatusCreated)
	assertAPIStatus(t, doReq(t, srv, http.MethodPut, "/api/v3/settings/automation", token, "", map[string]any{
		"autoImportCompleted": false,
	}), http.StatusOK)

	ser := svc.GetBootstrapPayload().Workspace.Series[len(svc.GetBootstrapPayload().Workspace.Series)-1]
	eps := ser.Seasons[0].Episodes

	unrelatedFile := filepath.Join(downloadsDir, "Unrelated.Keep.mkv")
	if err := os.WriteFile(unrelatedFile, []byte("unrelated"), 0o644); err != nil {
		t.Fatalf("write unrelatedFile: %v", err)
	}
	libShowDir := filepath.Join(libraryRoot, "Remove Queue Test", "Season 01")
	if err := os.MkdirAll(libShowDir, 0o755); err != nil {
		t.Fatalf("mkdir libShowDir: %v", err)
	}
	libProtectedFile := filepath.Join(libShowDir, "Remove Queue Test - S01E01.mkv")
	if err := os.WriteFile(libProtectedFile, []byte("lib-video"), 0o644); err != nil {
		t.Fatalf("write libProtectedFile: %v", err)
	}

	// Case A: qBittorrent task removed with deleteFiles=false (keeps disk file & tells qB deleteFiles=false)
	hA := makeSHA1Hash("queue-keep")
	keepFile := filepath.Join(downloadsDir, "Remove.Queue.Test.S01E01.mkv")
	if err := os.WriteFile(keepFile, []byte("keep-source"), 0o644); err != nil {
		t.Fatalf("write keepFile: %v", err)
	}
	qbState.mu.Lock()
	qbState.torrents[hA] = map[string]any{
		"hash":         hA,
		"name":         "Remove.Queue.Test.S01E01",
		"size":         1000,
		"progress":     0.4,
		"state":        "downloading",
		"save_path":    downloadsDir,
		"content_path": keepFile,
		"category":     "tv-sonarr",
	}
	qbState.mu.Unlock()
	assertAPIStatus(t, doReq(t, srv, http.MethodPost, "/api/v3/releases/grab", token, "", map[string]any{
		"seriesId":  ser.ID,
		"episodeId": eps[0].ID,
		"release": map[string]any{
			"id":          "q-keep",
			"title":       "Remove.Queue.Test.S01E01.1080p",
			"indexer":     "TestTracker",
			"protocol":    "Torrent",
			"quality":     "WEBDL-1080p",
			"downloadUrl": "magnet:?xt=urn:btih:" + hA,
		},
	}), http.StatusOK)
	_, _, _ = svc.SyncDownloadQueue()

	var qAID string
	for _, q := range svc.GetBootstrapPayload().Workspace.Queue {
		if q.EpisodeID == eps[0].ID {
			qAID = q.ID
			break
		}
	}
	assertAPIStatus(t, doReq(t, srv, http.MethodDelete, "/api/v3/queue/"+qAID+"?blocklist=false&deleteFiles=false", token, "", nil), http.StatusOK)
	if _, err := os.Stat(keepFile); err != nil {
		t.Fatalf("Case A expected keepFile preserved when deleteFiles=false: %v", err)
	}
	qbState.mu.Lock()
	if len(qbState.deletes) != 1 || qbState.deletes[0].Hashes != hA || qbState.deletes[0].DeleteFiles != "false" {
		t.Fatalf("Case A expected qB deleteFiles=false, got %+v", qbState.deletes)
	}
	qbState.mu.Unlock()

	// Case B: Aria2 task (RPC has no deleteFiles) removed with blocklist=true&deleteFiles=true -> local fallback deletes folder & keeps unrelatedFile
	qbClient := svc.GetBootstrapPayload().Workspace.DownloadClients[0]
	qbClient.Enabled = false
	if _, err := svc.SaveDownloadClient(qbClient); err != nil {
		t.Fatalf("disable qB: %v", err)
	}

	ariaFolder = filepath.Join(downloadsDir, "Aria2.Release.S01E02")
	if err := os.MkdirAll(ariaFolder, 0o755); err != nil {
		t.Fatalf("mkdir ariaFolder: %v", err)
	}
	ariaVideo = filepath.Join(ariaFolder, "ep02.mkv")
	ariaSidecar = filepath.Join(ariaFolder, "ep02.srt")
	_ = os.WriteFile(ariaVideo, []byte("aria-video"), 0o644)
	_ = os.WriteFile(ariaSidecar, []byte("aria-sub"), 0o644)

	assertAPIStatus(t, doReq(t, srv, http.MethodPost, "/api/v3/releases/grab", token, "", map[string]any{
		"seriesId":  ser.ID,
		"episodeId": eps[1].ID,
		"release": map[string]any{
			"id":          "q-aria",
			"title":       "Remove.Queue.Test.S01E02.1080p",
			"indexer":     "TestTracker",
			"protocol":    "Torrent",
			"quality":     "WEBDL-1080p",
			"downloadUrl": "magnet:?xt=urn:btih:" + makeSHA1Hash("aria-ep2"),
		},
	}), http.StatusOK)
	_, _, _ = svc.SyncDownloadQueue()

	var qBID string
	for _, q := range svc.GetBootstrapPayload().Workspace.Queue {
		if q.EpisodeID == eps[1].ID {
			qBID = q.ID
			break
		}
	}
	assertAPIStatus(t, doReq(t, srv, http.MethodDelete, "/api/v3/queue/"+qBID+"?blocklist=true&deleteFiles=true", token, "", nil), http.StatusOK)

	ariaMu.Lock()
	if len(ariaRemovedGIDs) == 0 || ariaRemovedGIDs[0] != "aria-gid-01" {
		t.Fatalf("Case B expected aria2.forceRemove(aria-gid-01), got %v", ariaRemovedGIDs)
	}
	ariaMu.Unlock()
	if _, err := os.Stat(ariaVideo); !os.IsNotExist(err) {
		t.Fatalf("Case B expected ariaVideo removed by local fallback, stat err=%v", err)
	}
	if _, err := os.Stat(ariaSidecar); !os.IsNotExist(err) {
		t.Fatalf("Case B expected ariaSidecar removed by local fallback, stat err=%v", err)
	}
	if _, err := os.Stat(ariaFolder); !os.IsNotExist(err) {
		t.Fatalf("Case B expected empty ariaFolder pruned up to downloadsDir, stat err=%v", err)
	}
	if _, err := os.Stat(unrelatedFile); err != nil {
		t.Fatalf("Case B expected unrelatedFile preserved: %v", err)
	}
	if _, err := os.Stat(libProtectedFile); err != nil {
		t.Fatalf("Case B expected library file preserved: %v", err)
	}
	afterBS := svc.GetBootstrapPayload()
	if len(afterBS.Workspace.Blocklist) == 0 || !strings.Contains(afterBS.Workspace.History[0].Details, "移除下载原文件") {
		t.Fatalf("Case B expected blocklist & history remove-source note, got blocklist=%+v hist=%+v", afterBS.Workspace.Blocklist, afterBS.Workspace.History)
	}

	// Case C: Invalid boolean query parameter returns 400
	assertAPIStatus(t, doReq(t, srv, http.MethodDelete, "/api/v3/queue/any-id?deleteFiles=maybe", token, "", nil), http.StatusBadRequest)
	assertAPIStatus(t, doReq(t, srv, http.MethodPost, "/api/v3/queue/any-id/import?removeSource=maybe", token, "", nil), http.StatusBadRequest)

	// Case D: Auto-import honors removeSourceFiles=true even when removeCompletedDownloads=false
	qbClient.Enabled = true
	f := false
	trVal := true
	qbClient.RemoveCompletedDownloads = f
	qbClient.RemoveSourceFiles = &trVal
	if _, err := svc.SaveDownloadClient(qbClient); err != nil {
		t.Fatalf("update qB removeSourceFiles=true: %v", err)
	}
	assertAPIStatus(t, doReq(t, srv, http.MethodPut, "/api/v3/settings/automation", token, "", map[string]any{
		"autoImportCompleted": true,
	}), http.StatusOK)

	hD := makeSHA1Hash("auto-import-remove-source")
	autoFolder := filepath.Join(downloadsDir, "Remove.Queue.Test.S01E03.1080p")
	if err := os.MkdirAll(autoFolder, 0o755); err != nil {
		t.Fatalf("mkdir autoFolder: %v", err)
	}
	autoVideo := filepath.Join(autoFolder, "Remove.Queue.Test.S01E03.mkv")
	if err := os.WriteFile(autoVideo, []byte("auto-video"), 0o644); err != nil {
		t.Fatalf("write autoVideo: %v", err)
	}
	qbState.mu.Lock()
	qbState.torrents[hD] = map[string]any{
		"hash":         hD,
		"name":         "Remove.Queue.Test.S01E03.1080p",
		"size":         2048,
		"progress":     1.0,
		"state":        "uploading",
		"save_path":    downloadsDir,
		"content_path": autoFolder,
		"category":     "tv-sonarr",
	}
	qbState.files[hD] = []map[string]any{
		{"name": "Remove.Queue.Test.S01E03.1080p/Remove.Queue.Test.S01E03.mkv", "size": 2048},
	}
	qbState.mu.Unlock()
	assertAPIStatus(t, doReq(t, srv, http.MethodPost, "/api/v3/releases/grab", token, "", map[string]any{
		"seriesId":  ser.ID,
		"episodeId": eps[2].ID,
		"release": map[string]any{
			"id":          "q-auto",
			"title":       "Remove.Queue.Test.S01E03.1080p.WEB-DL-GRP",
			"indexer":     "TestTracker",
			"protocol":    "Torrent",
			"quality":     "WEBDL-1080p",
			"downloadUrl": "magnet:?xt=urn:btih:" + hD,
		},
	}), http.StatusOK)

	syncRec := doReq(t, srv, http.MethodPost, "/api/v3/queue/sync", token, "", nil)
	assertAPIStatus(t, syncRec, http.StatusOK)

	if _, err := os.Stat(autoVideo); !os.IsNotExist(err) {
		t.Fatalf("Case D expected autoVideo removed after auto-import with removeSourceFiles=true, stat err=%v", err)
	}
	if _, err := os.Stat(autoFolder); !os.IsNotExist(err) {
		t.Fatalf("Case D expected autoFolder cleaned after auto-import, stat err=%v", err)
	}
	serFinal := svc.GetBootstrapPayload().Workspace.Series[len(svc.GetBootstrapPayload().Workspace.Series)-1]
	if ep3Path := serFinal.Seasons[0].Episodes[2].FilePath; ep3Path == "" {
		t.Fatalf("Case D expected ep3 FilePath populated after auto-import")
	} else if _, err := os.Stat(ep3Path); err != nil {
		t.Fatalf("Case D expected ep3 imported library file at %s: %v", ep3Path, err)
	}
	qbState.mu.Lock()
	lastDel := qbState.deletes[len(qbState.deletes)-1]
	qbState.mu.Unlock()
	if lastDel.Hashes != hD || lastDel.DeleteFiles != "true" {
		t.Fatalf("Case D expected qB deleteFiles=true for hash=%s, got %+v", hD, lastDel)
	}
}
