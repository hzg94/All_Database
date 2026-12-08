package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"jumai/internal/model"
)

func TestDownloadEndpointsRequireAvailableDownloader(t *testing.T) {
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
		"rootFolder":       t.TempDir(),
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

	// All grab/search endpoints must return 400 VALIDATION_ERROR without a downloader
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
			"id":       "rel-api-1",
			"title":    "API.Downloader.Check.S01E01.1080p.WEB.mkv",
			"indexer":  "TestIdx",
			"protocol": "Torrent",
			"quality":  "WEBDL-1080p",
			"sizeGB":   1.4,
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

	// Configure an online mock qBittorrent downloader via API -> grab must succeed with 200 OK
	mockQB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/app/version":
			_, _ = w.Write([]byte("v4.6.7"))
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	t.Cleanup(mockQB.Close)
	u, _ := url.Parse(mockQB.URL)
	port, _ := strconv.Atoi(u.Port())

	recSaveDC := doReq(t, srv, http.MethodPost, "/api/v3/settings/download-clients", auth.Token, "", map[string]any{
		"name":           "API-Mock-qB",
		"implementation": "qBittorrent",
		"host":           u.Hostname(),
		"port":           port,
		"enabled":        true,
	})
	if recSaveDC.Code != http.StatusOK {
		t.Fatalf("save download client failed (%d): %s", recSaveDC.Code, recSaveDC.Body.String())
	}

	recGrabOK := doReq(t, srv, http.MethodPost, "/api/v3/releases/grab", auth.Token, "", releasePayload)
	if recGrabOK.Code != http.StatusOK {
		t.Fatalf("expected 200 grabbing release with online downloader, got %d: %s", recGrabOK.Code, recGrabOK.Body.String())
	}
}
