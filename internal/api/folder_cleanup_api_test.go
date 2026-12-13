package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"jumai/internal/api"
	"jumai/internal/engine"
	"jumai/internal/model"
	"jumai/internal/sse"
	"jumai/internal/store"
	"jumai/internal/worker"
)

func mustWriteAPITestFile(t *testing.T, fullPath, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(fullPath), err)
	}
	if err := os.WriteFile(fullPath, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", fullPath, err)
	}
}

func TestCleanFoldersRESTAPI_DryRunSelectiveAndScheduledWorker(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	hub := sse.NewHub()
	svc, err := engine.NewService(st, hub)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	// Disable external metadata HTTP probes so background health check completes instantaneously
	metaCfg := svc.GetBootstrapPayload().Workspace.Metadata
	metaCfg.TmdbEnabled = false
	metaCfg.DoubanEnabled = false
	if _, err := svc.UpdateMetadataConfig(metaCfg); err != nil {
		t.Fatalf("UpdateMetadataConfig: %v", err)
	}

	_, token, err := svc.SetupOwner(engine.SetupOwnerInput{
		Username:        "cleanadmin",
		DisplayName:     "CleanAdmin",
		Email:           "clean@example.com",
		Password:        "AdminPass123",
		ConfirmPassword: "AdminPass123",
	}, "Go-Test", "127.0.0.1")
	if err != nil {
		t.Fatalf("SetupOwner: %v", err)
	}

	rootDir := t.TempDir()
	if _, err := svc.AddRootFolder(rootDir, 0, 0); err != nil {
		t.Fatalf("AddRootFolder: %v", err)
	}

	srv := api.NewServer(svc, hub, "", "")

	// Build directory fixtures:
	// - KeepVideo/S01/ep1.mkv (must stay untouched)
	// - NonVideoDocs/Sub1/readme.md & NonVideoDocs/poster.jpg (should move under archiver/NonVideoDocs/...)
	// - PureEmpty/E2/E3/E4/E5 (5 levels deep empty folders -> remove all 5 levels)
	// - SkipMeEmpty (will be unchecked in selective execution first, then cleaned automatically by background scheduler!)
	mustWriteAPITestFile(t, filepath.Join(rootDir, "KeepVideo", "S01", "ep1.mkv"), "video")
	mustWriteAPITestFile(t, filepath.Join(rootDir, "NonVideoDocs", "Sub1", "readme.md"), "doc-content")
	mustWriteAPITestFile(t, filepath.Join(rootDir, "NonVideoDocs", "poster.jpg"), "jpg-content")
	if err := os.MkdirAll(filepath.Join(rootDir, "PureEmpty", "E2", "E3", "E4", "E5"), 0o755); err != nil {
		t.Fatalf("mkdir PureEmpty: %v", err)
	}
	skipMeDir := filepath.Join(rootDir, "SkipMeEmpty")
	if err := os.MkdirAll(skipMeDir, 0o755); err != nil {
		t.Fatalf("mkdir SkipMeEmpty: %v", err)
	}

	callCleanAPI := func(payload map[string]any) (*httptest.ResponseRecorder, map[string]any) {
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "/api/v3/filesystem/clean-folders", bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec, out
	}

	// 1. Dry-run preview via POST /api/v3/filesystem/clean-folders
	recDry, bodyDry := callCleanAPI(map[string]any{
		"paths":      []string{rootDir},
		"maxDepth":   5,
		"archiveDir": "archiver",
		"dryRun":     true,
	})
	if recDry.Code != http.StatusOK {
		t.Fatalf("dryRun expected 200, got %d: %s", recDry.Code, recDry.Body.String())
	}
	var dryParsed struct {
		OK     bool                      `json:"ok"`
		Result model.FolderCleanupResult `json:"result"`
	}
	if err := json.Unmarshal(recDry.Body.Bytes(), &dryParsed); err != nil {
		t.Fatalf("unmarshal dryRun: %v", err)
	}
	if !dryParsed.OK || dryParsed.Result.RemovedDirs != 6 || dryParsed.Result.ArchivedDirs != 2 {
		t.Fatalf("expected dryRun removed=6 archived=2, got %+v (raw=%v)", dryParsed.Result, bodyDry)
	}

	// 2. Selective execution excluding `SkipMeEmpty`, with `browsePath` refresh
	selected := make([]string, 0, len(dryParsed.Result.Items))
	for _, it := range dryParsed.Result.Items {
		if it.Path == skipMeDir {
			continue
		}
		selected = append(selected, it.Path)
	}
	recExec, _ := callCleanAPI(map[string]any{
		"paths":        []string{rootDir},
		"maxDepth":     5,
		"archiveDir":   "archiver",
		"dryRun":       false,
		"itemPaths":    selected,
		"browsePath":   rootDir,
		"includeFiles": true,
	})
	if recExec.Code != http.StatusOK {
		t.Fatalf("exec expected 200, got %d: %s", recExec.Code, recExec.Body.String())
	}
	var execParsed struct {
		OK     bool                           `json:"ok"`
		Result model.FolderCleanupResult      `json:"result"`
		Browse *model.FileSystemBrowsePayload `json:"browse"`
	}
	if err := json.Unmarshal(recExec.Body.Bytes(), &execParsed); err != nil {
		t.Fatalf("unmarshal exec: %v", err)
	}
	if execParsed.Result.RemovedDirs != 5 || execParsed.Result.ArchivedDirs != 2 || execParsed.Result.SkippedDirs != 1 {
		t.Fatalf("expected removed=5 archived=2 skipped=1, got %+v", execParsed.Result)
	}
	if execParsed.Browse == nil || execParsed.Browse.CurrentPath != filepath.Clean(rootDir) {
		t.Fatalf("expected refreshed browse payload for %s, got %+v", rootDir, execParsed.Browse)
	}

	// Verify disk state after selective execution:
	// - SkipMeEmpty still exists (was excluded)
	// - PureEmpty removed
	// - NonVideoDocs archived under <root>/archiver/NonVideoDocs
	// - KeepVideo intact
	if _, err := os.Stat(skipMeDir); err != nil {
		t.Fatalf("expected unselected SkipMeEmpty to remain on disk: %v", err)
	}
	if _, err := os.Stat(filepath.Join(rootDir, "PureEmpty")); !os.IsNotExist(err) {
		t.Fatalf("expected PureEmpty to be removed")
	}
	if _, err := os.Stat(filepath.Join(rootDir, "archiver", "NonVideoDocs", "Sub1", "readme.md")); err != nil {
		t.Fatalf("expected NonVideoDocs/Sub1/readme.md in archiver: %v", err)
	}
	if _, err := os.Stat(filepath.Join(rootDir, "KeepVideo", "S01", "ep1.mkv")); err != nil {
		t.Fatalf("expected KeepVideo/S01/ep1.mkv untouched: %v", err)
	}

	// 3. Enable AutoCleanFolders via PUT /api/v3/settings/naming and verify worker.Scheduler automatically cleans `SkipMeEmpty`!
	namingCfg := svc.GetBootstrapPayload().Workspace.Naming
	namingCfg.AutoCleanFolders = true
	namingCfg.CleanMaxDepth = 5
	namingCfg.CleanArchiveDir = "archiver"
	rawNaming, _ := json.Marshal(namingCfg)
	reqNaming := httptest.NewRequest(http.MethodPut, "/api/v3/settings/naming", bytes.NewReader(rawNaming))
	reqNaming.Header.Set("Authorization", "Bearer "+token)
	reqNaming.Header.Set("Content-Type", "application/json")
	recNaming := httptest.NewRecorder()
	srv.ServeHTTP(recNaming, reqNaming)
	if recNaming.Code != http.StatusOK {
		t.Fatalf("PUT /api/v3/settings/naming failed: %d %s", recNaming.Code, recNaming.Body.String())
	}

	if _, err := svc.UpdateScheduledTaskInterval("task-clean-folders", 1); err != nil {
		t.Fatalf("UpdateScheduledTaskInterval: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	sched := worker.NewSchedulerWithOptions(svc, worker.Options{
		QueueInterval: 100 * time.Millisecond,
		CheckInterval: 15 * time.Millisecond,
		MinuteUnit:    35 * time.Millisecond,
	})
	sched.Start(ctx)
	defer func() {
		cancel()
		sched.Wait()
	}()

	deadline := time.Now().Add(2 * time.Second)
	cleanedByScheduler := false
	for time.Now().Before(deadline) {
		_, statErr := os.Stat(skipMeDir)
		boot := svc.GetBootstrapPayload()
		var cleanTask model.ScheduledTaskInfo
		for _, tInfo := range boot.SystemStatus.ScheduledTasks {
			if tInfo.ID == "task-clean-folders" {
				cleanTask = tInfo
				break
			}
		}
		if os.IsNotExist(statErr) && cleanTask.LastRunAt != "尚未运行" && strings.Contains(cleanTask.LastResult, "最高 5 层") {
			cleanedByScheduler = true
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !cleanedByScheduler {
		t.Fatalf("timed out waiting for worker.Scheduler to run task-clean-folders and remove SkipMeEmpty")
	}

	// 4. Also verify manual POST /api/v3/system/tasks/task-clean-folders/run works over HTTP
	reqTask := httptest.NewRequest(http.MethodPost, "/api/v3/system/tasks/task-clean-folders/run", nil)
	reqTask.Header.Set("Authorization", "Bearer "+token)
	recTask := httptest.NewRecorder()
	srv.ServeHTTP(recTask, reqTask)
	if recTask.Code != http.StatusOK {
		t.Fatalf("POST /api/v3/system/tasks/task-clean-folders/run failed: %d %s", recTask.Code, recTask.Body.String())
	}
}
