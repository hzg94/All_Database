package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jumai/internal/model"
)

func TestManualBindAPIEndpoints(t *testing.T) {
	srv, _ := setupTestServer(t)

	// 1. Initialize owner
	recSetup := doReq(t, srv, http.MethodPost, "/api/v3/auth/setup", "", "", map[string]any{
		"username":        "admin",
		"displayName":     "测试管理员",
		"email":           "admin@jumai.local",
		"password":        "jumai2026",
		"confirmPassword": "jumai2026",
	})
	if recSetup.Code != http.StatusOK {
		t.Fatalf("owner setup failed: %s", recSetup.Body.String())
	}
	var auth struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(recSetup.Body).Decode(&auth)

	// 2. Create viewer user to verify RBAC enforcement
	_ = doReq(t, srv, http.MethodPost, "/api/v3/members", auth.Token, "", map[string]any{
		"username":    "viewer1",
		"displayName": "只读访客",
		"email":       "viewer1@jumai.local",
		"password":    "viewer123",
		"role":        "viewer",
	})
	recVLogin := doReq(t, srv, http.MethodPost, "/api/v3/auth/login", "", "", map[string]any{
		"identifier": "viewer1",
		"password":   "viewer123",
	})
	var viewerAuth struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(recVLogin.Body).Decode(&viewerAuth)

	// 3. Create local video files on disk
	mediaDir := t.TempDir()
	libDir := t.TempDir()
	vid1 := filepath.Join(mediaDir, "Orbit.Test.S01E01.2160p.WEB-DL-FLUX.mkv")
	vid2 := filepath.Join(mediaDir, "Orbit.Test.S01E02.1080p.Bluray-SPARKS.mp4")
	for _, p := range []string{vid1, vid2} {
		if err := os.WriteFile(p, []byte(strings.Repeat("fake-mkv-stream-", 2048)), 0o644); err != nil {
			t.Fatalf("write test file failed: %v", err)
		}
	}

	// Add a series mounted at libDir
	recAdd := doReq(t, srv, http.MethodPost, "/api/v3/series", auth.Token, "", map[string]any{
		"catalogItem": map[string]any{
			"title":             "轨道测试剧",
			"originalTitle":     "Orbit Test",
			"year":              2026,
			"seriesType":        "standard",
			"seasonsCount":      1,
			"episodesPerSeason": 2,
		},
		"qualityProfileId": "qp-4k-hdr",
		"rootFolder":       libDir,
		"monitorStrategy":  "all",
	})
	if recAdd.Code != http.StatusCreated {
		t.Fatalf("add series failed: %s", recAdd.Body.String())
	}
	var addResp struct {
		CreatedSeries model.Series `json:"createdSeries"`
	}
	_ = json.NewDecoder(recAdd.Body).Decode(&addResp)
	seriesID := addResp.CreatedSeries.ID
	ep1ID := addResp.CreatedSeries.Seasons[0].Episodes[0].ID

	// 4. Viewer must receive 403 Forbidden on manual bind
	recForbidden := doReq(t, srv, http.MethodPost, "/api/v3/manual-bind", viewerAuth.Token, "", map[string]any{
		"mode": "inplace",
		"items": []map[string]any{
			{"filePath": vid1, "seriesId": seriesID, "episodeId": ep1ID},
		},
	})
	if recForbidden.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer manual bind, got %d", recForbidden.Code)
	}

	// 5. Preview directory scan endpoint
	recPrev := doReq(t, srv, http.MethodPost, "/api/v3/manual-bind/preview", auth.Token, "", map[string]any{
		"dirPath":   mediaDir,
		"seriesId":  seriesID,
		"recursive": true,
		"mediaOnly": true,
	})
	if recPrev.Code != http.StatusOK {
		t.Fatalf("preview failed (%d): %s", recPrev.Code, recPrev.Body.String())
	}
	var prevResp struct {
		OK         bool                        `json:"ok"`
		Candidates []model.ManualBindCandidate `json:"candidates"`
	}
	_ = json.NewDecoder(recPrev.Body).Decode(&prevResp)
	if !prevResp.OK || len(prevResp.Candidates) != 2 {
		t.Fatalf("expected 2 preview candidates, got %+v", prevResp)
	}

	// 6. Single-episode bind route (/api/v3/series/{id}/episodes/{episodeId}/bind)
	recSingle := doReq(t, srv, http.MethodPost, "/api/v3/series/"+seriesID+"/episodes/"+ep1ID+"/bind", auth.Token, "", map[string]any{
		"filePath":     vid1,
		"mode":         "inplace",
		"quality":      "WEBDL-2160p",
		"releaseGroup": "FLUX",
	})
	if recSingle.Code != http.StatusOK {
		t.Fatalf("single episode bind failed (%d): %s", recSingle.Code, recSingle.Body.String())
	}

	// 7. Batch bind route (/api/v3/manual-bind) with copy mode on vid2
	recBatch := doReq(t, srv, http.MethodPost, "/api/v3/manual-bind", auth.Token, "", map[string]any{
		"mode": "copy",
		"items": []map[string]any{
			{
				"filePath":      vid2,
				"seriesId":      seriesID,
				"seasonNumber":  1,
				"episodeNumber": 2,
			},
		},
	})
	if recBatch.Code != http.StatusOK {
		t.Fatalf("batch bind failed (%d): %s", recBatch.Code, recBatch.Body.String())
	}
	var batchResp struct {
		OK     bool                     `json:"ok"`
		Result model.ManualBindResponse `json:"result"`
	}
	_ = json.NewDecoder(recBatch.Body).Decode(&batchResp)
	if !batchResp.OK || batchResp.Result.BoundCount != 1 || !strings.HasSuffix(batchResp.Result.Results[0].BoundPath, ".mp4") {
		t.Fatalf("unexpected batch bind response: %+v", batchResp)
	}
}
