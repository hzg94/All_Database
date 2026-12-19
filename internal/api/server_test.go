package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jumai/internal/engine"
	"jumai/internal/model"
	"jumai/internal/sse"
	"jumai/internal/store"
)

func setupTestServer(t *testing.T) (*Server, *engine.Service) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatalf("failed to open sqlite store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	hub := sse.NewHub()
	svc, err := engine.NewService(st, hub)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}
	return NewServer(svc, hub, "", ""), svc
}

func doReq(t *testing.T, srv *Server, method, path, token, apiKey string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body failed: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if apiKey != "" {
		req.Header.Set("X-Api-Key", apiKey)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func TestEndToEndLifecycle(t *testing.T) {
	srv, svc := setupTestServer(t)

	// 1. Initial auth status should be uninitialized
	rec := doReq(t, srv, http.MethodGet, "/api/v3/auth/status", "", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var stResp engine.AuthStatusResponse
	_ = json.NewDecoder(rec.Body).Decode(&stResp)
	if stResp.Initialized {
		t.Fatalf("expected uninitialized instance")
	}

	// 2. Owner setup
	rec = doReq(t, srv, http.MethodPost, "/api/v3/auth/setup", "", "", map[string]any{
		"username":        "admin",
		"displayName":     "林深",
		"email":           "admin@jumai.local",
		"password":        "jumai2026",
		"confirmPassword": "jumai2026",
		"rememberMe":      true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("owner setup failed (%d): %s", rec.Code, rec.Body.String())
	}
	var setupData struct {
		OK    bool              `json:"ok"`
		Token string            `json:"token"`
		User  model.UserProfile `json:"user"`
	}
	_ = json.NewDecoder(rec.Body).Decode(&setupData)
	if !setupData.OK || setupData.Token == "" || setupData.User.APIKey == "" {
		t.Fatalf("expected valid token and API key")
	}
	if len(setupData.User.Sessions) != 1 {
		t.Fatalf("expected only 1 real owner session on setup, got %d", len(setupData.User.Sessions))
	}

	// 3. Second setup attempt should be rejected (private instance)
	recDup := doReq(t, srv, http.MethodPost, "/api/v3/auth/setup", "", "", map[string]any{
		"username":        "hacker",
		"displayName":     "Hacker",
		"email":           "h@jumai.local",
		"password":        "jumai2026",
		"confirmPassword": "jumai2026",
	})
	if recDup.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on duplicate setup, got %d", recDup.Code)
	}

	// 4. Test X-Api-Key Sonarr v3 compatibility on /api/v3/series and /api/v3/feed/calendar.ics
	recSeries := doReq(t, srv, http.MethodGet, "/api/v3/series", "", setupData.User.APIKey, nil)
	if recSeries.Code != http.StatusOK {
		t.Fatalf("expected 200 via X-Api-Key, got %d", recSeries.Code)
	}
	var seriesList []model.Series
	_ = json.NewDecoder(recSeries.Body).Decode(&seriesList)
	if len(seriesList) != 0 {
		t.Fatalf("expected 0 seeded series in clean database, got %d", len(seriesList))
	}

	recICS := doReq(t, srv, http.MethodGet, "/api/v3/feed/calendar.ics?apikey="+setupData.User.APIKey, "", "", nil)
	if recICS.Code != http.StatusOK || !strings.Contains(recICS.Body.String(), "BEGIN:VCALENDAR") {
		t.Fatalf("expected valid iCalendar feed, got %d", recICS.Code)
	}

	// 5. Enable TOTP 2FA and test login enforcement
	recTOTP := doReq(t, srv, http.MethodPost, "/api/v3/auth/totp/setup", setupData.Token, "", nil)
	if recTOTP.Code != http.StatusOK {
		t.Fatalf("totp setup failed: %s", recTOTP.Body.String())
	}
	var totpData struct {
		Setup engine.TOTPSetupPayload `json:"setup"`
	}
	_ = json.NewDecoder(recTOTP.Body).Decode(&totpData)
	if totpData.Setup.SampleCode == "" {
		t.Fatalf("expected sample TOTP code")
	}

	recVerify := doReq(t, srv, http.MethodPost, "/api/v3/auth/totp/verify", setupData.Token, "", map[string]any{
		"code": totpData.Setup.SampleCode,
	})
	if recVerify.Code != http.StatusOK {
		t.Fatalf("totp verify failed: %s", recVerify.Body.String())
	}

	// Login without TOTP code must return 401 TOTP_REQUIRED
	recLoginNoOTP := doReq(t, srv, http.MethodPost, "/api/v3/auth/login", "", "", map[string]any{
		"identifier": "admin",
		"password":   "jumai2026",
	})
	if recLoginNoOTP.Code != http.StatusUnauthorized || !strings.Contains(recLoginNoOTP.Body.String(), "TOTP_REQUIRED") {
		t.Fatalf("expected TOTP_REQUIRED, got %d: %s", recLoginNoOTP.Code, recLoginNoOTP.Body.String())
	}

	// Login with valid TOTP code must succeed
	recLoginOTP := doReq(t, srv, http.MethodPost, "/api/v3/auth/login", "", "", map[string]any{
		"identifier": "admin",
		"password":   "jumai2026",
		"totpCode":   totpData.Setup.SampleCode,
	})
	if recLoginOTP.Code != http.StatusOK {
		t.Fatalf("login with TOTP failed: %s", recLoginOTP.Body.String())
	}

	// Register a real reachable local test qBittorrent stub via CustomDownloadTransport so download client checks succeed in sandbox
	tr := installAPIMockTransport(t)
	tr.register("127.0.0.1:18099", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/app/version":
			_, _ = w.Write([]byte("v4.6.5"))
		case "/api/v2/app/webapiVersion":
			_, _ = w.Write([]byte("2.9.3"))
		case "/api/v2/torrents/info":
			_, _ = w.Write([]byte("[]"))
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	recClient := doReq(t, srv, http.MethodPost, "/api/v3/settings/download-clients", setupData.Token, "", map[string]any{
		"name":           "Test qBittorrent",
		"implementation": "qBittorrent",
		"host":           "127.0.0.1",
		"port":           18099,
		"enabled":        true,
	})
	if recClient.Code != http.StatusOK {
		t.Fatalf("save download client failed (%d): %s", recClient.Code, recClient.Body.String())
	}

	// 6. Add custom anime series & verify anime naming on import
	recAdd := doReq(t, srv, http.MethodPost, "/api/v3/series", setupData.Token, "", map[string]any{
		"catalogItem": map[string]any{
			"title":             "星轨幻想曲",
			"originalTitle":     "Starrail Fantasia",
			"year":              2026,
			"network":           "Tokyo MX",
			"status":            "continuing",
			"seriesType":        "anime",
			"seasonsCount":      1,
			"episodesPerSeason": 3,
		},
		"qualityProfileId": "qp-anime-1080",
		"rootFolder":       "/media/anime",
		"monitorStrategy":  "all",
		"searchMissingNow": true,
		"saveToCatalog":    true,
	})
	if recAdd.Code != http.StatusCreated {
		t.Fatalf("add series failed (%d): %s", recAdd.Code, recAdd.Body.String())
	}
	var addSeriesResp struct {
		CreatedSeries model.Series `json:"createdSeries"`
	}
	_ = json.NewDecoder(recAdd.Body).Decode(&addSeriesResp)

	// Enable auto download simulation & tick until auto-imported
	_, err := svc.UpdateAutomationConfig(model.AutomationConfig{
		AutoDownloadSimulation: true,
		AutoImportCompleted:    true,
		RssSyncIntervalMinutes: 15,
		MinSeeders:             3,
	})
	if err != nil {
		t.Fatalf("update automation failed: %v", err)
	}
	for range 15 {
		svc.TickQueueSimulation()
	}

	boot := svc.GetBootstrapPayload()
	if len(boot.Workspace.Queue) != 0 {
		t.Fatalf("expected all active queue items to auto-import, remaining=%d", len(boot.Workspace.Queue))
	}

	// 7. Cutoff Unmet batch search
	recCutoff := doReq(t, srv, http.MethodPost, "/api/v3/search/cutoff", setupData.Token, "", nil)
	if recCutoff.Code != http.StatusOK {
		t.Fatalf("cutoff search failed: %s", recCutoff.Body.String())
	}

	// 8. Member RBAC enforcement: viewer cannot delete series
	recMember := doReq(t, srv, http.MethodPost, "/api/v3/members", setupData.Token, "", map[string]any{
		"username":    "guest",
		"displayName": "访客只读",
		"email":       "guest@jumai.local",
		"password":    "guest123",
		"role":        "viewer",
	})
	if recMember.Code != http.StatusOK {
		t.Fatalf("create viewer member failed: %s", recMember.Body.String())
	}
	recViewerLogin := doReq(t, srv, http.MethodPost, "/api/v3/auth/login", "", "", map[string]any{
		"identifier": "guest",
		"password":   "guest123",
	})
	var viewerAuth struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(recViewerLogin.Body).Decode(&viewerAuth)

	recForbidden := doReq(t, srv, http.MethodDelete, "/api/v3/series/"+addSeriesResp.CreatedSeries.ID, viewerAuth.Token, "", nil)
	if recForbidden.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for viewer deleting series, got %d", recForbidden.Code)
	}

	// 9. Theme & night mode preference persistence on user profile
	recTheme := doReq(t, srv, http.MethodPatch, "/api/v3/auth/profile", setupData.Token, "", map[string]any{
		"themeMode":   "dark",
		"accentTheme": "indigo",
	})
	if recTheme.Code != http.StatusOK {
		t.Fatalf("expected 200 updating theme preferences, got %d: %s", recTheme.Code, recTheme.Body.String())
	}
	var themeResp struct {
		OK   bool              `json:"ok"`
		User model.UserProfile `json:"user"`
	}
	_ = json.NewDecoder(recTheme.Body).Decode(&themeResp)
	if themeResp.User.ThemeMode != "dark" || themeResp.User.AccentTheme != "indigo" {
		t.Fatalf("expected persisted themeMode=dark & accentTheme=indigo, got %+v", themeResp.User)
	}

	recInvalidTheme := doReq(t, srv, http.MethodPatch, "/api/v3/auth/profile", setupData.Token, "", map[string]any{
		"themeMode": "neon-invalid",
	})
	if recInvalidTheme.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid themeMode, got %d", recInvalidTheme.Code)
	}

	// 10. File Manager Modal endpoints: browse filesystem, mkdir, and mount new root folder
	tempRoot := t.TempDir()
	recBrowse := doReq(t, srv, http.MethodGet, "/api/v3/filesystem?path="+tempRoot, setupData.Token, "", nil)
	if recBrowse.Code != http.StatusOK {
		t.Fatalf("expected 200 browsing filesystem, got %d: %s", recBrowse.Code, recBrowse.Body.String())
	}
	var browseResp struct {
		OK     bool                          `json:"ok"`
		Browse model.FileSystemBrowsePayload `json:"browse"`
	}
	_ = json.NewDecoder(recBrowse.Body).Decode(&browseResp)
	if !browseResp.OK || !browseResp.Browse.Exists || !browseResp.Browse.Writable {
		t.Fatalf("expected existing writable temp directory, got %+v", browseResp.Browse)
	}

	recMkdir := doReq(t, srv, http.MethodPost, "/api/v3/filesystem/mkdir", setupData.Token, "", map[string]any{
		"parentPath": tempRoot,
		"name":       "tv-4k-library",
	})
	if recMkdir.Code != http.StatusOK {
		t.Fatalf("expected 200 creating subdirectory, got %d: %s", recMkdir.Code, recMkdir.Body.String())
	}
	var mkdirResp struct {
		OK          bool   `json:"ok"`
		CreatedPath string `json:"createdPath"`
	}
	_ = json.NewDecoder(recMkdir.Body).Decode(&mkdirResp)
	if !mkdirResp.OK || !strings.HasSuffix(mkdirResp.CreatedPath, "/tv-4k-library") {
		t.Fatalf("unexpected createdPath: %+v", mkdirResp)
	}

	recMount := doReq(t, srv, http.MethodPost, "/api/v3/settings/root-folders", setupData.Token, "", map[string]any{
		"path": mkdirResp.CreatedPath,
	})
	if recMount.Code != http.StatusOK {
		t.Fatalf("expected 200 mounting root folder from file manager, got %d: %s", recMount.Code, recMount.Body.String())
	}

	// 11. Standalone File Manager operations: mkdir stayInParent, rename, copy/move transfer, and safe delete
	recSubA := doReq(t, srv, http.MethodPost, "/api/v3/filesystem/mkdir", setupData.Token, "", map[string]any{
		"parentPath":   tempRoot,
		"name":         "staging-raw",
		"stayInParent": true,
	})
	if recSubA.Code != http.StatusOK {
		t.Fatalf("expected 200 creating staging-raw, got %d: %s", recSubA.Code, recSubA.Body.String())
	}

	recRename := doReq(t, srv, http.MethodPost, "/api/v3/filesystem/rename", setupData.Token, "", map[string]any{
		"path":       tempRoot + "/staging-raw",
		"newName":    "staging-media",
		"browsePath": tempRoot,
	})
	if recRename.Code != http.StatusOK {
		t.Fatalf("expected 200 renaming directory, got %d: %s", recRename.Code, recRename.Body.String())
	}

	recCopy := doReq(t, srv, http.MethodPost, "/api/v3/filesystem/transfer", setupData.Token, "", map[string]any{
		"mode":        "copy",
		"sourcePaths": []string{tempRoot + "/staging-media"},
		"destDir":     tempRoot,
	})
	if recCopy.Code != http.StatusOK {
		t.Fatalf("expected 200 duplicating directory in-place, got %d: %s", recCopy.Code, recCopy.Body.String())
	}

	// Deleting a mounted root folder directly should be blocked until unmounted
	recBlockedDel := doReq(t, srv, http.MethodPost, "/api/v3/filesystem/delete", setupData.Token, "", map[string]any{
		"paths": []string{mkdirResp.CreatedPath},
	})
	if recBlockedDel.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when attempting to delete mounted root folder, got %d", recBlockedDel.Code)
	}

	recSafeDel := doReq(t, srv, http.MethodPost, "/api/v3/filesystem/delete", setupData.Token, "", map[string]any{
		"paths":      []string{tempRoot + "/staging-media", tempRoot + "/staging-media (副本)"},
		"browsePath": tempRoot,
	})
	if recSafeDel.Code != http.StatusOK {
		t.Fatalf("expected 200 deleting unmounted directories, got %d: %s", recSafeDel.Code, recSafeDel.Body.String())
	}
}

func TestAutoRenameAPIEndpoints(t *testing.T) {
	srv, _ := setupTestServer(t)

	recSetup := doReq(t, srv, http.MethodPost, "/api/v3/auth/setup", "", "", map[string]any{
		"username":        "admin",
		"displayName":     "管理员",
		"email":           "admin@jumai.local",
		"password":        "JumaiTest!2026",
		"confirmPassword": "JumaiTest!2026",
		"rememberMe":      true,
	})
	if recSetup.Code != http.StatusOK {
		t.Fatalf("setup failed: %d %s", recSetup.Code, recSetup.Body.String())
	}
	var setupData struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(recSetup.Body.Bytes(), &setupData)

	mediaRoot := filepath.Join(t.TempDir(), "media-tv")
	if err := os.MkdirAll(mediaRoot, 0o755); err != nil {
		t.Fatalf("mkdir mediaRoot: %v", err)
	}
	recRF := doReq(t, srv, http.MethodPost, "/api/v3/settings/root-folders", setupData.Token, "", map[string]any{
		"path": mediaRoot,
	})
	if recRF.Code != http.StatusOK {
		t.Fatalf("mount root folder failed: %d %s", recRF.Code, recRF.Body.String())
	}

	// Add a series pointing to mediaRoot (initially disable AutoRenameOnScan to test explicit preview + execute)
	recBoot := doReq(t, srv, http.MethodGet, "/api/v3/bootstrap", setupData.Token, "", nil)
	var boot struct {
		Workspace model.WorkspaceSnapshot `json:"workspace"`
	}
	_ = json.Unmarshal(recBoot.Body.Bytes(), &boot)

	namingCfg := boot.Workspace.Naming
	namingCfg.AutoRenameOnScan = false
	recDisableScan := doReq(t, srv, http.MethodPut, "/api/v3/settings/naming", setupData.Token, "", namingCfg)
	if recDisableScan.Code != http.StatusOK {
		t.Fatalf("update naming failed: %d %s", recDisableScan.Code, recDisableScan.Body.String())
	}

	recAdd := doReq(t, srv, http.MethodPost, "/api/v3/series", setupData.Token, "", map[string]any{
		"catalogItem": map[string]any{
			"id":                "cat-rename-api",
			"title":             "星河观测站",
			"originalTitle":     "Starlight Observatory",
			"year":              2026,
			"network":           "Bilibili",
			"status":            "continuing",
			"seriesType":        "standard",
			"seasonsCount":      1,
			"episodesPerSeason": 3,
		},
		"qualityProfileId": boot.Workspace.QualityProfiles[0].ID,
		"rootFolder":       mediaRoot,
		"monitorStrategy":  "all",
		"searchMissingNow": false,
	})
	if recAdd.Code != http.StatusCreated && recAdd.Code != http.StatusOK {
		t.Fatalf("add series failed: %d %s", recAdd.Code, recAdd.Body.String())
	}
	var addResp struct {
		CreatedSeries model.Series `json:"createdSeries"`
	}
	_ = json.Unmarshal(recAdd.Body.Bytes(), &addResp)
	seriesID := addResp.CreatedSeries.ID

	// Place an unorganized local MP4 video + accompanying .zh-CN.ass subtitle in the series directory
	rawSeasonDir := filepath.Join(mediaRoot, "星河观测站", "S1")
	if err := os.MkdirAll(rawSeasonDir, 0o755); err != nil {
		t.Fatalf("mkdir rawSeasonDir: %v", err)
	}
	rawVideo := filepath.Join(rawSeasonDir, "Starlight.Observatory.S01E01.2160p.WEB-DL-FLUX.mp4")
	rawSub := filepath.Join(rawSeasonDir, "Starlight.Observatory.S01E01.2160p.WEB-DL-FLUX.zh-CN.ass")
	_ = os.WriteFile(rawVideo, []byte("fake-video-payload"), 0o644)
	_ = os.WriteFile(rawSub, []byte("fake-subtitle-payload"), 0o644)

	// 1. Preview rename via GET /api/v3/rename
	recPrev := doReq(t, srv, http.MethodGet, "/api/v3/rename?seriesIds="+seriesID+"&scanDisk=true", setupData.Token, "", nil)
	if recPrev.Code != http.StatusOK {
		t.Fatalf("GET /api/v3/rename failed: %d %s", recPrev.Code, recPrev.Body.String())
	}
	var prevResp struct {
		OK    bool                      `json:"ok"`
		Count int                       `json:"count"`
		Items []model.RenamePreviewItem `json:"items"`
	}
	_ = json.Unmarshal(recPrev.Body.Bytes(), &prevResp)
	if !prevResp.OK || prevResp.Count != 1 {
		t.Fatalf("expected 1 disk_unmapped rename candidate, got %+v", prevResp)
	}
	if prevResp.Items[0].Source != "disk_unmapped" || len(prevResp.Items[0].SidecarFiles) != 1 {
		t.Fatalf("unexpected preview item: %+v", prevResp.Items[0])
	}

	// 2. Execute rename via POST /api/v3/rename
	recExec := doReq(t, srv, http.MethodPost, "/api/v3/rename", setupData.Token, "", map[string]any{
		"seriesIds": []string{seriesID},
		"itemIds":   []string{prevResp.Items[0].ID},
		"scanDisk":  true,
	})
	if recExec.Code != http.StatusOK {
		t.Fatalf("POST /api/v3/rename failed: %d %s", recExec.Code, recExec.Body.String())
	}
	var execResp struct {
		OK     bool                        `json:"ok"`
		Result model.RenameExecutionResult `json:"result"`
	}
	_ = json.Unmarshal(recExec.Body.Bytes(), &execResp)
	if execResp.Result.ImportedCount != 1 || execResp.Result.SidecarMoves != 1 {
		t.Fatalf("expected 1 imported + 1 sidecar renamed, got %+v", execResp.Result)
	}
	renamedPath := execResp.Result.Items[0].NewPath
	if !strings.HasSuffix(renamedPath, ".mp4") {
		t.Fatalf("expected .mp4 extension preserved, got %s", renamedPath)
	}
	if _, err := os.Stat(renamedPath); err != nil {
		t.Fatalf("expected physical renamed video at %s: %v", renamedPath, err)
	}
	expectedSidecar := strings.TrimSuffix(renamedPath, ".mp4") + ".zh-CN.ass"
	if _, err := os.Stat(expectedSidecar); err != nil {
		t.Fatalf("expected physical renamed sidecar at %s: %v", expectedSidecar, err)
	}

	// 3. Update SeriesFolderFormat via PUT /api/v3/settings/naming with AutoRenameOnUpdate=true and verify physical folder migration
	namingCfg.AutoRenameOnUpdate = true
	namingCfg.SeriesFolderFormat = "{Series Title} ({Year})"
	recSaveNaming := doReq(t, srv, http.MethodPut, "/api/v3/settings/naming", setupData.Token, "", namingCfg)
	if recSaveNaming.Code != http.StatusOK {
		t.Fatalf("PUT /api/v3/settings/naming failed: %d %s", recSaveNaming.Code, recSaveNaming.Body.String())
	}
	var saveNamingResp struct {
		OK           bool                        `json:"ok"`
		RenameResult model.RenameExecutionResult `json:"renameResult"`
	}
	_ = json.Unmarshal(recSaveNaming.Body.Bytes(), &saveNamingResp)
	if saveNamingResp.RenameResult.RenamedCount < 1 {
		t.Fatalf("expected auto-rename on naming config update to rename >=1 episode, got %+v", saveNamingResp.RenameResult)
	}
	var migratedTarget string
	for _, it := range saveNamingResp.RenameResult.Items {
		if it.SeriesID == seriesID {
			migratedTarget = it.NewPath
			break
		}
	}
	if !strings.Contains(migratedTarget, "星河观测站 (2026)/Season 01/") {
		t.Fatalf("expected migrated series folder with year, got %s", migratedTarget)
	}
	if _, err := os.Stat(migratedTarget); err != nil {
		t.Fatalf("expected migrated video on disk at %s: %v", migratedTarget, err)
	}
}

func TestMemberRoleEditAndPasswordReset(t *testing.T) {
	srv, _ := setupTestServer(t)

	// 1. Setup initial admin owner
	recSetup := doReq(t, srv, http.MethodPost, "/api/v3/auth/setup", "", "", map[string]any{
		"username":        "owner",
		"displayName":     "主管理员",
		"email":           "owner@jumai.local",
		"password":        "OwnerPass!2026",
		"confirmPassword": "OwnerPass!2026",
		"rememberMe":      true,
	})
	if recSetup.Code != http.StatusOK {
		t.Fatalf("setup failed: %d %s", recSetup.Code, recSetup.Body.String())
	}
	var ownerAuth struct {
		Token string            `json:"token"`
		User  model.UserProfile `json:"user"`
	}
	_ = json.Unmarshal(recSetup.Body.Bytes(), &ownerAuth)

	// 2. Create a viewer member
	recCreate := doReq(t, srv, http.MethodPost, "/api/v3/members", ownerAuth.Token, "", map[string]any{
		"username":    "collab01",
		"displayName": "协作成员",
		"email":       "collab01@jumai.local",
		"password":    "InitialPass123",
		"role":        "viewer",
	})
	if recCreate.Code != http.StatusOK {
		t.Fatalf("create member failed: %d %s", recCreate.Code, recCreate.Body.String())
	}
	var createResp struct {
		Member  model.UserProfile   `json:"member"`
		Members []model.UserProfile `json:"members"`
	}
	_ = json.Unmarshal(recCreate.Body.Bytes(), &createResp)
	memberID := createResp.Member.ID

	// 3. Login as viewer member and verify viewer cannot edit members or add series
	recLogin1 := doReq(t, srv, http.MethodPost, "/api/v3/auth/login", "", "", map[string]any{
		"identifier": "collab01",
		"password":   "InitialPass123",
	})
	if recLogin1.Code != http.StatusOK {
		t.Fatalf("member initial login failed: %d %s", recLogin1.Code, recLogin1.Body.String())
	}
	var memberAuth1 struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(recLogin1.Body.Bytes(), &memberAuth1)

	// Viewer attempting to promote themselves must receive 403 Forbidden
	recSelfEscalate := doReq(t, srv, http.MethodPatch, "/api/v3/members/"+memberID, memberAuth1.Token, "", map[string]any{
		"role": "admin",
	})
	if recSelfEscalate.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer calling PATCH /api/v3/members, got %d", recSelfEscalate.Code)
	}

	// Viewer attempting to add series must receive 403 Forbidden
	recViewerAddSeries := doReq(t, srv, http.MethodPost, "/api/v3/series", memberAuth1.Token, "", map[string]any{
		"catalogItem": map[string]any{
			"title":             "权限校验测试剧",
			"year":              2026,
			"seasonsCount":      1,
			"episodesPerSeason": 2,
		},
		"qualityProfileId": "qp-1080-web",
		"rootFolder":       "/media/tv",
		"monitorStrategy":  "all",
	})
	if recViewerAddSeries.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer adding series, got %d", recViewerAddSeries.Code)
	}

	// 4. Admin promotes member from viewer -> curator and updates displayName & email
	recPromote := doReq(t, srv, http.MethodPatch, "/api/v3/members/"+memberID, ownerAuth.Token, "", map[string]any{
		"role":        "curator",
		"displayName": "资深策展员",
		"email":       "curator01@jumai.local",
	})
	if recPromote.Code != http.StatusOK {
		t.Fatalf("promote member failed: %d %s", recPromote.Code, recPromote.Body.String())
	}
	var promoteResp struct {
		OK     bool              `json:"ok"`
		Member model.UserProfile `json:"member"`
	}
	_ = json.Unmarshal(recPromote.Body.Bytes(), &promoteResp)
	if promoteResp.Member.Role != model.RoleCurator || promoteResp.Member.DisplayName != "资深策展员" || promoteResp.Member.Email != "curator01@jumai.local" {
		t.Fatalf("unexpected updated member profile: %+v", promoteResp.Member)
	}

	// Promoted curator can now add series immediately using their active session
	recCuratorAddSeries := doReq(t, srv, http.MethodPost, "/api/v3/series", memberAuth1.Token, "", map[string]any{
		"catalogItem": map[string]any{
			"title":             "权限校验测试剧",
			"year":              2026,
			"seasonsCount":      1,
			"episodesPerSeason": 2,
		},
		"qualityProfileId": "qp-1080-web",
		"rootFolder":       "/media/tv",
		"monitorStrategy":  "all",
	})
	if recCuratorAddSeries.Code != http.StatusCreated {
		t.Fatalf("expected 201 for promoted curator adding series, got %d: %s", recCuratorAddSeries.Code, recCuratorAddSeries.Body.String())
	}

	// Curator STILL cannot reset another member's password (admin only -> 403)
	recCuratorResetForbidden := doReq(t, srv, http.MethodPost, "/api/v3/members/"+ownerAuth.User.ID+"/password", memberAuth1.Token, "", map[string]any{
		"newPassword":     "Hacked123!",
		"confirmPassword": "Hacked123!",
	})
	if recCuratorResetForbidden.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for curator resetting password, got %d", recCuratorResetForbidden.Code)
	}

	// 5. Admin self-demotion protection & invalid role / duplicate email validation
	recSelfDemote := doReq(t, srv, http.MethodPatch, "/api/v3/members/"+ownerAuth.User.ID, ownerAuth.Token, "", map[string]any{
		"role": "curator",
	})
	if recSelfDemote.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 preventing admin self-demotion, got %d: %s", recSelfDemote.Code, recSelfDemote.Body.String())
	}

	recInvalidRole := doReq(t, srv, http.MethodPatch, "/api/v3/members/"+memberID, ownerAuth.Token, "", map[string]any{
		"role": "superroot",
	})
	if recInvalidRole.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid role, got %d", recInvalidRole.Code)
	}

	recDupEmail := doReq(t, srv, http.MethodPatch, "/api/v3/members/"+memberID, ownerAuth.Token, "", map[string]any{
		"email": "owner@jumai.local",
	})
	if recDupEmail.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on duplicate email, got %d", recDupEmail.Code)
	}

	// 6. Enable TOTP on collab01, then test admin password reset + session revocation + optional TOTP reset
	recTotpSetup := doReq(t, srv, http.MethodPost, "/api/v3/auth/totp/setup", memberAuth1.Token, "", nil)
	var totpData struct {
		Setup engine.TOTPSetupPayload `json:"setup"`
	}
	_ = json.Unmarshal(recTotpSetup.Body.Bytes(), &totpData)
	recTotpVerify := doReq(t, srv, http.MethodPost, "/api/v3/auth/totp/verify", memberAuth1.Token, "", map[string]any{
		"code": totpData.Setup.SampleCode,
	})
	if recTotpVerify.Code != http.StatusOK {
		t.Fatalf("member totp verify failed: %d %s", recTotpVerify.Code, recTotpVerify.Body.String())
	}

	// Password reset validation errors (short password & mismatched confirmation)
	recShortPwd := doReq(t, srv, http.MethodPost, "/api/v3/members/"+memberID+"/password", ownerAuth.Token, "", map[string]any{
		"newPassword":     "123",
		"confirmPassword": "123",
	})
	if recShortPwd.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on short password reset, got %d", recShortPwd.Code)
	}

	recMismatchPwd := doReq(t, srv, http.MethodPost, "/api/v3/members/"+memberID+"/password", ownerAuth.Token, "", map[string]any{
		"newPassword":     "ResetPass!2026",
		"confirmPassword": "DifferentPass!2026",
	})
	if recMismatchPwd.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on mismatched password confirmation, got %d", recMismatchPwd.Code)
	}

	// Admin resets member password with revokeSessions=true and resetTotp=true
	recResetPwd := doReq(t, srv, http.MethodPost, "/api/v3/members/"+memberID+"/password", ownerAuth.Token, "", map[string]any{
		"newPassword":     "ResetPass!2026",
		"confirmPassword": "ResetPass!2026",
		"revokeSessions":  true,
		"resetTotp":       true,
	})
	if recResetPwd.Code != http.StatusOK {
		t.Fatalf("reset member password failed: %d %s", recResetPwd.Code, recResetPwd.Body.String())
	}

	// Old session token of collab01 must now be revoked (401 Unauthorized)
	recOldSession := doReq(t, srv, http.MethodGet, "/api/v3/bootstrap", memberAuth1.Token, "", nil)
	if recOldSession.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for revoked member session after password reset, got %d", recOldSession.Code)
	}

	// Old password must fail (401 Unauthorized)
	recOldPwdLogin := doReq(t, srv, http.MethodPost, "/api/v3/auth/login", "", "", map[string]any{
		"identifier": "collab01",
		"password":   "InitialPass123",
	})
	if recOldPwdLogin.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 logging in with old password, got %d", recOldPwdLogin.Code)
	}

	// New password must succeed directly without TOTP (since resetTotp=true unbound 2FA)
	recNewPwdLogin := doReq(t, srv, http.MethodPost, "/api/v3/auth/login", "", "", map[string]any{
		"identifier": "curator01@jumai.local",
		"password":   "ResetPass!2026",
	})
	if recNewPwdLogin.Code != http.StatusOK {
		t.Fatalf("expected 200 logging in with reset password and updated email, got %d: %s", recNewPwdLogin.Code, recNewPwdLogin.Body.String())
	}
}

func TestLanguageAndTimezonePersistenceAndICSFeed(t *testing.T) {
	srv, _ := setupTestServer(t)

	recSetup := doReq(t, srv, http.MethodPost, "/api/v3/auth/setup", "", "", map[string]any{
		"username":        "owner",
		"displayName":     "管理员",
		"email":           "owner@jumai.local",
		"password":        "OwnerPass!2026",
		"confirmPassword": "OwnerPass!2026",
		"rememberMe":      true,
	})
	if recSetup.Code != http.StatusOK {
		t.Fatalf("setup failed: %d %s", recSetup.Code, recSetup.Body.String())
	}
	var ownerAuth struct {
		Token string            `json:"token"`
		User  model.UserProfile `json:"user"`
	}
	_ = json.Unmarshal(recSetup.Body.Bytes(), &ownerAuth)

	// Invalid timezone and language must return 400 Bad Request
	recBadTZ := doReq(t, srv, http.MethodPatch, "/api/v3/auth/profile", ownerAuth.Token, "", map[string]any{
		"timezone": "Mars/Olympus_Mons",
	})
	if recBadTZ.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid timezone, got %d", recBadTZ.Code)
	}

	recBadLang := doReq(t, srv, http.MethodPatch, "/api/v3/auth/profile", ownerAuth.Token, "", map[string]any{
		"language": "de-DE",
	})
	if recBadLang.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unsupported language, got %d", recBadLang.Code)
	}

	// Update profile timezone to Asia/Tokyo and language to en-US
	recUpdate := doReq(t, srv, http.MethodPatch, "/api/v3/auth/profile", ownerAuth.Token, "", map[string]any{
		"timezone": "Asia/Tokyo",
		"language": "en-US",
	})
	if recUpdate.Code != http.StatusOK {
		t.Fatalf("update profile failed: %d %s", recUpdate.Code, recUpdate.Body.String())
	}
	var profResp struct {
		User model.UserProfile `json:"user"`
	}
	_ = json.Unmarshal(recUpdate.Body.Bytes(), &profResp)
	if profResp.User.Timezone != "Asia/Tokyo" || profResp.User.Language != "en-US" {
		t.Fatalf("unexpected saved user prefs: tz=%s lang=%s", profResp.User.Timezone, profResp.User.Language)
	}

	// Add a US series with an explicit episode airDate so we can verify timezone conversion in ICS feed
	recAdd := doReq(t, srv, http.MethodPost, "/api/v3/series", ownerAuth.Token, "", map[string]any{
		"catalogItem": map[string]any{
			"title":         "人生切割术",
			"originalTitle": "Severance",
			"year":          2025,
			"originCountry": "US",
			"network":       "Apple TV+",
			"status":        "continuing",
			"seriesType":    "standard",
			"seasons": []map[string]any{
				{
					"seasonNumber": 2,
					"monitored":    true,
					"episodes": []map[string]any{
						{
							"seasonNumber":  2,
							"episodeNumber": 1,
							"title":         "Hello, Ms. Cobel",
							"airDate":       "2026-12-06",
						},
					},
				},
			},
		},
		"qualityProfileId": "qp-4k-hdr",
		"rootFolder":       "/media/tv",
		"monitorStrategy":  "all",
	})
	if recAdd.Code != http.StatusCreated {
		t.Fatalf("add series failed: %d %s", recAdd.Code, recAdd.Body.String())
	}

	// 1. Default calendar.ics uses authenticated user's saved prefs (Asia/Tokyo + en-US)
	// US 2026-12-06 21:00 ET -> 2026-12-07 11:00 Asia/Tokyo
	recICS := doReq(t, srv, http.MethodGet, "/api/v3/feed/calendar.ics?apikey="+ownerAuth.User.APIKey, "", "", nil)
	if recICS.Code != http.StatusOK {
		t.Fatalf("calendar.ics failed: %d", recICS.Code)
	}
	icsBody := recICS.Body.String()
	for _, needle := range []string{
		"X-WR-CALNAME:Jumai · TV Broadcast Schedule",
		"X-WR-TIMEZONE:Asia/Tokyo",
		"DTSTART;TZID=Asia/Tokyo:20261207T110000",
		"SUMMARY:Severance - S02E01 - Hello\\, Ms. Cobel",
	} {
		if !strings.Contains(icsBody, needle) {
			t.Fatalf("expected %q in user-localized ICS feed, got:\n%s", needle, icsBody)
		}
	}

	// 2. Query override (?tz=America/New_York&lang=zh-TW) overrides profile prefs cleanly
	recOverride := doReq(t, srv, http.MethodGet, "/api/v3/feed/calendar.ics?apikey="+ownerAuth.User.APIKey+"&tz=America/New_York&lang=zh-TW", "", "", nil)
	if recOverride.Code != http.StatusOK {
		t.Fatalf("calendar.ics override failed: %d", recOverride.Code)
	}
	overrideBody := recOverride.Body.String()
	for _, needle := range []string{
		"X-WR-CALNAME:劇脈 · 劇集播出排期",
		"X-WR-TIMEZONE:America/New_York",
		"DTSTART;TZID=America/New_York:20261206T210000",
	} {
		if !strings.Contains(overrideBody, needle) {
			t.Fatalf("expected %q in overridden ICS feed, got:\n%s", needle, overrideBody)
		}
	}
}

func TestBootstrapSlicesNeverSerializeAsNull(t *testing.T) {
	srv, _ := setupTestServer(t)

	recSetup := doReq(t, srv, http.MethodPost, "/api/v3/auth/setup", "", "", map[string]any{
		"username":        "admin",
		"displayName":     "Admin",
		"email":           "admin@jumai.local",
		"password":        "jumai2026",
		"confirmPassword": "jumai2026",
		"rememberMe":      true,
	})
	if recSetup.Code != http.StatusOK {
		t.Fatalf("setup failed: %d %s", recSetup.Code, recSetup.Body.String())
	}
	var setupResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(recSetup.Body.Bytes(), &setupResp)

	assertJSONArrayField := func(obj map[string]any, key string) []any {
		t.Helper()
		val, exists := obj[key]
		if !exists {
			t.Fatalf("expected key %q to exist in JSON object", key)
		}
		arr, ok := val.([]any)
		if !ok || arr == nil {
			t.Fatalf("expected %q to serialize as JSON array [], got %T (%v)", key, val, val)
		}
		return arr
	}

	// Empty /api/v3/series must be [] rather than null
	recSeries := doReq(t, srv, http.MethodGet, "/api/v3/series", setupResp.Token, "", nil)
	if recSeries.Code != http.StatusOK {
		t.Fatalf("GET /api/v3/series failed: %d", recSeries.Code)
	}
	if strings.TrimSpace(recSeries.Body.String()) != "[]" {
		t.Fatalf("expected empty /api/v3/series to be [], got %s", recSeries.Body.String())
	}

	// Fresh /api/v3/bootstrap must have non-null arrays for all collection fields (especially queue/notifications/history)
	recBoot := doReq(t, srv, http.MethodGet, "/api/v3/bootstrap", setupResp.Token, "", nil)
	if recBoot.Code != http.StatusOK {
		t.Fatalf("GET /api/v3/bootstrap failed: %d %s", recBoot.Code, recBoot.Body.String())
	}
	var rawBoot map[string]any
	if err := json.Unmarshal(recBoot.Body.Bytes(), &rawBoot); err != nil {
		t.Fatalf("unmarshal bootstrap failed: %v", err)
	}
	ws, ok := rawBoot["workspace"].(map[string]any)
	if !ok {
		t.Fatalf("missing workspace map in bootstrap")
	}
	for _, key := range []string{
		"series",
		"qualityProfiles",
		"indexers",
		"downloadClients",
		"rootFolders",
		"queue",
		"history",
		"blocklist",
		"catalog",
		"notifications",
		"scheduledTasks",
	} {
		assertJSONArrayField(ws, key)
	}
	sys, ok := rawBoot["systemStatus"].(map[string]any)
	if !ok {
		t.Fatalf("missing systemStatus map in bootstrap")
	}
	assertJSONArrayField(sys, "healthChecks")
	assertJSONArrayField(sys, "scheduledTasks")

	// Add a series without genres and verify nested arrays remain non-null []
	recAdd := doReq(t, srv, http.MethodPost, "/api/v3/series", setupResp.Token, "", map[string]any{
		"catalogItem": map[string]any{
			"title":      "无标签测试剧集",
			"year":       2026,
			"status":     "continuing",
			"seriesType": "standard",
		},
		"qualityProfileId": "qp-1080-web",
		"rootFolder":       "/media/tv",
		"monitorStrategy":  "none",
	})
	if recAdd.Code != http.StatusCreated {
		t.Fatalf("add series failed: %d %s", recAdd.Code, recAdd.Body.String())
	}
	var addResp map[string]any
	_ = json.Unmarshal(recAdd.Body.Bytes(), &addResp)
	createdSer := addResp["createdSeries"].(map[string]any)
	assertJSONArrayField(createdSer, "genres")
	seasons := assertJSONArrayField(createdSer, "seasons")
	if len(seasons) == 0 {
		t.Fatalf("expected non-empty seasons on created series")
	}
	firstSeason := seasons[0].(map[string]any)
	assertJSONArrayField(firstSeason, "episodes")
}
