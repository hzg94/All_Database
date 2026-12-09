package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"jumai/internal/model"
)

func setupOwnerForDeleteTests(t *testing.T, srv *Server) string {
	t.Helper()
	rec := doReq(t, srv, http.MethodPost, "/api/v3/auth/setup", "", "", map[string]any{
		"username":        "admin",
		"displayName":     "管理员",
		"email":           "admin@jumai.local",
		"password":        "JumaiTest!2026",
		"confirmPassword": "JumaiTest!2026",
		"rememberMe":      true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("setup owner failed: %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode setup response: %v", err)
	}
	return resp.Token
}

func TestDeleteEpisodeFileAndSeriesRemovesPhysicalFiles(t *testing.T) {
	srv, _ := setupTestServer(t)
	token := setupOwnerForDeleteTests(t, srv)

	mediaRoot := filepath.Join(t.TempDir(), "media-library")
	if err := os.MkdirAll(mediaRoot, 0o755); err != nil {
		t.Fatalf("mkdir mediaRoot: %v", err)
	}

	recMount := doReq(t, srv, http.MethodPost, "/api/v3/settings/root-folders", token, "", map[string]any{
		"path": mediaRoot,
	})
	if recMount.Code != http.StatusOK {
		t.Fatalf("mount root folder failed: %d %s", recMount.Code, recMount.Body.String())
	}

	recBoot := doReq(t, srv, http.MethodGet, "/api/v3/bootstrap", token, "", nil)
	var boot struct {
		Workspace model.WorkspaceSnapshot `json:"workspace"`
	}
	_ = json.Unmarshal(recBoot.Body.Bytes(), &boot)
	qpID := boot.Workspace.QualityProfiles[0].ID

	// Add Series A
	recAddA := doReq(t, srv, http.MethodPost, "/api/v3/series", token, "", map[string]any{
		"catalogItem": map[string]any{
			"title":             "深空回响",
			"originalTitle":     "Deep Space Echo",
			"year":              2026,
			"network":           "HBO",
			"status":            "continuing",
			"seriesType":        "standard",
			"seasonsCount":      1,
			"episodesPerSeason": 3,
		},
		"qualityProfileId": qpID,
		"rootFolder":       mediaRoot,
		"monitorStrategy":  "all",
		"searchMissingNow": false,
	})
	if recAddA.Code != http.StatusCreated {
		t.Fatalf("add series A failed: %d %s", recAddA.Code, recAddA.Body.String())
	}
	var addAResp struct {
		CreatedSeries model.Series `json:"createdSeries"`
	}
	_ = json.Unmarshal(recAddA.Body.Bytes(), &addAResp)
	seriesA := addAResp.CreatedSeries
	ep1ID := seriesA.Seasons[0].Episodes[0].ID
	ep2ID := seriesA.Seasons[0].Episodes[1].ID
	ep3ID := seriesA.Seasons[0].Episodes[2].ID

	// Stage source files and bind E01 & E02 via copy mode into canonical library folder
	stagingDir := filepath.Join(t.TempDir(), "staging")
	if err := os.MkdirAll(stagingDir, 0o755); err != nil {
		t.Fatalf("mkdir staging: %v", err)
	}
	srcE1 := filepath.Join(stagingDir, "Deep.Space.Echo.S01E01.1080p.WEB-DL.mkv")
	srcE2 := filepath.Join(stagingDir, "Deep.Space.Echo.S01E02.1080p.WEB-DL.mkv")
	_ = os.WriteFile(srcE1, []byte("video-payload-e01"), 0o644)
	_ = os.WriteFile(srcE2, []byte("video-payload-e02"), 0o644)

	recBind := doReq(t, srv, http.MethodPost, "/api/v3/manual-bind", token, "", map[string]any{
		"mode": "copy",
		"items": []map[string]any{
			{"filePath": srcE1, "seriesId": seriesA.ID, "episodeId": ep1ID},
			{"filePath": srcE2, "seriesId": seriesA.ID, "episodeId": ep2ID},
		},
	})
	if recBind.Code != http.StatusOK {
		t.Fatalf("manual bind failed: %d %s", recBind.Code, recBind.Body.String())
	}
	var bindResp struct {
		Result model.ManualBindResponse `json:"result"`
	}
	_ = json.Unmarshal(recBind.Body.Bytes(), &bindResp)
	boundE1Path := bindResp.Result.Results[0].BoundPath
	boundE2Path := bindResp.Result.Results[1].BoundPath

	// Create sidecar subtitle & NFO next to E01, plus tvshow.nfo in series root
	e1Sidecar := boundE1Path[:len(boundE1Path)-len(filepath.Ext(boundE1Path))] + ".zh-CN.ass"
	if err := os.WriteFile(e1Sidecar, []byte("subtitle-e01"), 0o644); err != nil {
		t.Fatalf("write sidecar: %v", err)
	}
	seriesADir := filepath.Dir(filepath.Dir(boundE1Path))
	tvshowNfo := filepath.Join(seriesADir, "tvshow.nfo")
	_ = os.WriteFile(tvshowNfo, []byte("<tvshow><title>深空回响</title></tvshow>"), 0o644)

	// 1. Delete Episode 1 file -> physical video + sidecar must be deleted, E02 must remain
	recDelEp1 := doReq(t, srv, http.MethodDelete, "/api/v3/series/"+seriesA.ID+"/episodes/"+ep1ID+"/file", token, "", nil)
	if recDelEp1.Code != http.StatusOK {
		t.Fatalf("delete episode 1 file failed: %d %s", recDelEp1.Code, recDelEp1.Body.String())
	}
	var delEp1Resp struct {
		OK              bool `json:"ok"`
		DeletedFiles    int  `json:"deletedFiles"`
		DeletedSidecars int  `json:"deletedSidecars"`
	}
	_ = json.Unmarshal(recDelEp1.Body.Bytes(), &delEp1Resp)
	if delEp1Resp.DeletedFiles != 1 || delEp1Resp.DeletedSidecars != 1 {
		t.Fatalf("expected 1 deleted video + 1 deleted sidecar, got %+v", delEp1Resp)
	}
	if _, err := os.Stat(boundE1Path); !os.IsNotExist(err) {
		t.Fatalf("expected E01 physical video file removed from disk, stat err=%v", err)
	}
	if _, err := os.Stat(e1Sidecar); !os.IsNotExist(err) {
		t.Fatalf("expected E01 sidecar subtitle removed from disk, stat err=%v", err)
	}
	if _, err := os.Stat(boundE2Path); err != nil {
		t.Fatalf("expected E02 physical video file untouched, got err=%v", err)
	}

	// Ensure auto-rename scan does NOT re-import deleted E01
	recScan := doReq(t, srv, http.MethodGet, "/api/v3/rename?seriesIds="+seriesA.ID+"&scanDisk=true", token, "", nil)
	var scanResp struct {
		Count int `json:"count"`
	}
	_ = json.Unmarshal(recScan.Body.Bytes(), &scanResp)
	if scanResp.Count != 0 {
		t.Fatalf("expected 0 unmapped files after physical episode deletion, got %d", scanResp.Count)
	}

	// 2. Shared multi-episode file test: bind one physical file in-place to both E01 and E03
	sharedPath := filepath.Join(stagingDir, "Deep.Space.Echo.S01E01E03.Special.mkv")
	_ = os.WriteFile(sharedPath, []byte("shared-multi-ep"), 0o644)
	recBindShared := doReq(t, srv, http.MethodPost, "/api/v3/manual-bind", token, "", map[string]any{
		"mode": "in_place",
		"items": []map[string]any{
			{"filePath": sharedPath, "seriesId": seriesA.ID, "episodeId": ep1ID},
			{"filePath": sharedPath, "seriesId": seriesA.ID, "episodeId": ep3ID},
		},
	})
	if recBindShared.Code != http.StatusOK {
		t.Fatalf("bind shared failed: %d %s", recBindShared.Code, recBindShared.Body.String())
	}

	// Deleting E01 must keep sharedPath alive while E03 still references it
	recUnlinkFirst := doReq(t, srv, http.MethodDelete, "/api/v3/series/"+seriesA.ID+"/episodes/"+ep1ID+"/file", token, "", nil)
	if recUnlinkFirst.Code != http.StatusOK {
		t.Fatalf("unlink shared E01 failed: %d %s", recUnlinkFirst.Code, recUnlinkFirst.Body.String())
	}
	if _, err := os.Stat(sharedPath); err != nil {
		t.Fatalf("expected shared file preserved while still bound to E03: %v", err)
	}

	// Deleting E03 (the last reference) must physically delete sharedPath from disk
	recUnlinkLast := doReq(t, srv, http.MethodDelete, "/api/v3/series/"+seriesA.ID+"/episodes/"+ep3ID+"/file", token, "", nil)
	if recUnlinkLast.Code != http.StatusOK {
		t.Fatalf("unlink shared E03 failed: %d %s", recUnlinkLast.Code, recUnlinkLast.Body.String())
	}
	if _, err := os.Stat(sharedPath); !os.IsNotExist(err) {
		t.Fatalf("expected shared file deleted once last bound episode removed, err=%v", err)
	}

	// 3. Add Series B in the same mediaRoot so we verify sibling series isolation when deleting Series A
	recAddB := doReq(t, srv, http.MethodPost, "/api/v3/series", token, "", map[string]any{
		"catalogItem": map[string]any{
			"title":             "凛冬档案",
			"originalTitle":     "Winter Dossier",
			"year":              2025,
			"network":           "Netflix",
			"status":            "ended",
			"seriesType":        "standard",
			"seasonsCount":      1,
			"episodesPerSeason": 2,
		},
		"qualityProfileId": qpID,
		"rootFolder":       mediaRoot,
		"monitorStrategy":  "all",
		"searchMissingNow": false,
	})
	if recAddB.Code != http.StatusCreated {
		t.Fatalf("add series B failed: %d %s", recAddB.Code, recAddB.Body.String())
	}
	var addBResp struct {
		CreatedSeries model.Series `json:"createdSeries"`
	}
	_ = json.Unmarshal(recAddB.Body.Bytes(), &addBResp)
	seriesB := addBResp.CreatedSeries

	srcB1 := filepath.Join(stagingDir, "Winter.Dossier.S01E01.1080p.mkv")
	_ = os.WriteFile(srcB1, []byte("video-b01"), 0o644)
	recBindB := doReq(t, srv, http.MethodPost, "/api/v3/manual-bind", token, "", map[string]any{
		"mode": "copy",
		"items": []map[string]any{
			{"filePath": srcB1, "seriesId": seriesB.ID, "episodeId": seriesB.Seasons[0].Episodes[0].ID},
		},
	})
	var bindBResp struct {
		Result model.ManualBindResponse `json:"result"`
	}
	_ = json.Unmarshal(recBindB.Body.Bytes(), &bindBResp)
	boundB1Path := bindBResp.Result.Results[0].BoundPath

	// Delete Series A (default deleteFiles=true) -> boundE2Path, tvshow.nfo, and seriesADir must be deleted, while Series B and mediaRoot survive
	recDelSeriesA := doReq(t, srv, http.MethodDelete, "/api/v3/series/"+seriesA.ID, token, "", nil)
	if recDelSeriesA.Code != http.StatusOK {
		t.Fatalf("delete series A failed: %d %s", recDelSeriesA.Code, recDelSeriesA.Body.String())
	}
	var delAResp struct {
		OK           bool `json:"ok"`
		DeletedFiles int  `json:"deletedFiles"`
		DeletedDirs  int  `json:"deletedDirs"`
	}
	_ = json.Unmarshal(recDelSeriesA.Body.Bytes(), &delAResp)
	if delAResp.DeletedFiles < 1 || delAResp.DeletedDirs < 1 {
		t.Fatalf("expected physical files and series folder deleted for Series A, got %+v", delAResp)
	}
	if _, err := os.Stat(boundE2Path); !os.IsNotExist(err) {
		t.Fatalf("expected Series A E02 video removed from disk, err=%v", err)
	}
	if _, err := os.Stat(seriesADir); !os.IsNotExist(err) {
		t.Fatalf("expected Series A dedicated directory removed from disk, err=%v", err)
	}
	if _, err := os.Stat(mediaRoot); err != nil {
		t.Fatalf("expected mounted mediaRoot preserved: %v", err)
	}
	if _, err := os.Stat(boundB1Path); err != nil {
		t.Fatalf("expected sibling Series B file preserved: %v", err)
	}

	// 4. Test deleteFiles=false preserves physical files when explicitly requested
	recAddC := doReq(t, srv, http.MethodPost, "/api/v3/series", token, "", map[string]any{
		"catalogItem": map[string]any{
			"title":             "保留测试剧",
			"originalTitle":     "Keep Files Show",
			"year":              2026,
			"seasonsCount":      1,
			"episodesPerSeason": 1,
		},
		"qualityProfileId": qpID,
		"rootFolder":       mediaRoot,
		"monitorStrategy":  "all",
	})
	var addCResp struct {
		CreatedSeries model.Series `json:"createdSeries"`
	}
	_ = json.Unmarshal(recAddC.Body.Bytes(), &addCResp)
	seriesC := addCResp.CreatedSeries

	srcC1 := filepath.Join(stagingDir, "Keep.Files.Show.S01E01.1080p.mkv")
	_ = os.WriteFile(srcC1, []byte("video-c01"), 0o644)
	recBindC := doReq(t, srv, http.MethodPost, "/api/v3/manual-bind", token, "", map[string]any{
		"mode": "copy",
		"items": []map[string]any{
			{"filePath": srcC1, "seriesId": seriesC.ID, "episodeId": seriesC.Seasons[0].Episodes[0].ID},
		},
	})
	var bindCResp struct {
		Result model.ManualBindResponse `json:"result"`
	}
	_ = json.Unmarshal(recBindC.Body.Bytes(), &bindCResp)
	boundC1Path := bindCResp.Result.Results[0].BoundPath

	recDelKeep := doReq(t, srv, http.MethodDelete, "/api/v3/series/"+seriesC.ID+"?deleteFiles=false", token, "", nil)
	if recDelKeep.Code != http.StatusOK {
		t.Fatalf("delete series C with deleteFiles=false failed: %d %s", recDelKeep.Code, recDelKeep.Body.String())
	}
	if _, err := os.Stat(boundC1Path); err != nil {
		t.Fatalf("expected Series C file preserved when deleteFiles=false, got err=%v", err)
	}

	// 5. Batch delete via POST /api/v3/series/mass-edit (default deleteFiles=true) removes Series B physical files
	recMassDel := doReq(t, srv, http.MethodPost, "/api/v3/series/mass-edit", token, "", map[string]any{
		"seriesIds": []string{seriesB.ID},
		"delete":    true,
	})
	if recMassDel.Code != http.StatusOK {
		t.Fatalf("mass delete series B failed: %d %s", recMassDel.Code, recMassDel.Body.String())
	}
	if _, err := os.Stat(boundB1Path); !os.IsNotExist(err) {
		t.Fatalf("expected Series B file deleted on mass-edit delete, err=%v", err)
	}
}

func TestDeleteInPlaceMovieInSharedDirectoryPreservesUnrelatedFiles(t *testing.T) {
	srv, _ := setupTestServer(t)
	token := setupOwnerForDeleteTests(t, srv)

	sharedMoviesDir := filepath.Join(t.TempDir(), "shared-movies")
	if err := os.MkdirAll(sharedMoviesDir, 0o755); err != nil {
		t.Fatalf("mkdir sharedMoviesDir: %v", err)
	}
	movieAPath := filepath.Join(sharedMoviesDir, "Interstellar.2014.2160p.mkv")
	movieASub := filepath.Join(sharedMoviesDir, "Interstellar.2014.2160p.zh.srt")
	unrelatedMovie := filepath.Join(sharedMoviesDir, "Arrival.2016.2160p.mkv")
	_ = os.WriteFile(movieAPath, []byte("movie-a"), 0o644)
	_ = os.WriteFile(movieASub, []byte("sub-a"), 0o644)
	_ = os.WriteFile(unrelatedMovie, []byte("movie-b"), 0o644)

	recBoot := doReq(t, srv, http.MethodGet, "/api/v3/bootstrap", token, "", nil)
	var boot struct {
		Workspace model.WorkspaceSnapshot `json:"workspace"`
	}
	_ = json.Unmarshal(recBoot.Body.Bytes(), &boot)

	recAdd := doReq(t, srv, http.MethodPost, "/api/v3/series", token, "", map[string]any{
		"catalogItem": map[string]any{
			"title":             "星际穿越",
			"originalTitle":     "Interstellar",
			"year":              2014,
			"mediaType":         "movie",
			"seasonsCount":      1,
			"episodesPerSeason": 1,
		},
		"qualityProfileId": boot.Workspace.QualityProfiles[0].ID,
		"rootFolder":       sharedMoviesDir,
		"monitorStrategy":  "all",
	})
	if recAdd.Code != http.StatusCreated {
		t.Fatalf("add movie failed: %d %s", recAdd.Code, recAdd.Body.String())
	}
	var addResp struct {
		CreatedSeries model.Series `json:"createdSeries"`
	}
	_ = json.Unmarshal(recAdd.Body.Bytes(), &addResp)
	movieSeries := addResp.CreatedSeries

	recBind := doReq(t, srv, http.MethodPost, "/api/v3/manual-bind", token, "", map[string]any{
		"mode": "in_place",
		"items": []map[string]any{
			{
				"filePath":  movieAPath,
				"seriesId":  movieSeries.ID,
				"episodeId": movieSeries.Seasons[0].Episodes[0].ID,
			},
		},
	})
	if recBind.Code != http.StatusOK {
		t.Fatalf("bind movie in_place failed: %d %s", recBind.Code, recBind.Body.String())
	}

	recDel := doReq(t, srv, http.MethodDelete, "/api/v3/series/"+movieSeries.ID, token, "", nil)
	if recDel.Code != http.StatusOK {
		t.Fatalf("delete movie failed: %d %s", recDel.Code, recDel.Body.String())
	}

	if _, err := os.Stat(movieAPath); !os.IsNotExist(err) {
		t.Fatalf("expected movieAPath deleted, err=%v", err)
	}
	if _, err := os.Stat(movieASub); !os.IsNotExist(err) {
		t.Fatalf("expected movieASub sidecar deleted, err=%v", err)
	}
	if _, err := os.Stat(unrelatedMovie); err != nil {
		t.Fatalf("expected unrelatedMovie in shared folder untouched, got err=%v", err)
	}
}
