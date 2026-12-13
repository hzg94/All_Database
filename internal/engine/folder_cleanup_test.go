package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jumai/internal/model"
	"jumai/internal/sse"
	"jumai/internal/store"
)

func mustWriteFile(t *testing.T, fullPath string, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(fullPath), err)
	}
	if err := os.WriteFile(fullPath, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", fullPath, err)
	}
}

func mustMkdirAll(t *testing.T, dirPath string) {
	t.Helper()
	if err := os.MkdirAll(dirPath, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dirPath, err)
	}
}

func assertPathExists(t *testing.T, p string) {
	t.Helper()
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("expected path to exist: %s (err=%v)", p, err)
	}
}

func assertPathNotExists(t *testing.T, p string) {
	t.Helper()
	if _, err := os.Lstat(p); !os.IsNotExist(err) {
		t.Fatalf("expected path NOT to exist: %s (err=%v)", p, err)
	}
}

func TestBottomUpFolderCleanup_Max5Levels_ArchiveAndRemove(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	svc, err := NewService(st, sse.NewHub())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	rootDir := t.TempDir()
	if _, err := svc.AddRootFolder(rootDir, 0, 0); err != nil {
		t.Fatalf("AddRootFolder: %v", err)
	}

	// 1. 5-level nested empty folder tree with OS junk (.DS_Store, Thumbs.db, desktop.ini, AppleDouble ._S01E01.mkv)
	emptyL5 := filepath.Join(rootDir, "EmptyTree", "L2", "L3", "L4", "L5")
	mustMkdirAll(t, emptyL5)
	mustWriteFile(t, filepath.Join(emptyL5, ".DS_Store"), "macjunk")
	mustWriteFile(t, filepath.Join(emptyL5, "._S01E01.mkv"), "appledouble-not-a-real-video")
	mustWriteFile(t, filepath.Join(rootDir, "EmptyTree", "L2", "Thumbs.db"), "winjunk")
	mustWriteFile(t, filepath.Join(rootDir, "EmptyTree", "desktop.ini"), "inijunk")

	// 2. Folder with NO video but HAS other files (subtitles, NFO, artwork) -> must move under <root>/archiver/SubsOnly/...
	mustWriteFile(t, filepath.Join(rootDir, "SubsOnly", "Season 01", "S01E01.zh-CN.ass"), "dialogue")
	mustWriteFile(t, filepath.Join(rootDir, "SubsOnly", "Season 01", "S01E01.srt"), "1\n00:00:01,000 --> 00:00:02,000\nhi")
	mustWriteFile(t, filepath.Join(rootDir, "SubsOnly", "tvshow.nfo"), "<tvshow><title>SubsOnly</title></tvshow>")

	// 3. Mixed series folder:
	// - ShowA/Season 01 has a real video -> KEEP ShowA and ShowA/Season 01
	// - ShowA/Season 02 is empty -> REMOVE ShowA/Season 02
	// - ShowA/Extras has only non-video files -> MOVE ShowA/Extras to <root>/archiver/ShowA/Extras
	mustWriteFile(t, filepath.Join(rootDir, "ShowA", "Season 01", "ShowA.S01E01.1080p.mkv"), "video-bytes")
	mustWriteFile(t, filepath.Join(rootDir, "ShowA", "Season 01", "ShowA.S01E01.1080p.zh.srt"), "sub-bytes")
	mustMkdirAll(t, filepath.Join(rootDir, "ShowA", "Season 02"))
	mustWriteFile(t, filepath.Join(rootDir, "ShowA", "Extras", "interview.txt"), "notes")
	mustWriteFile(t, filepath.Join(rootDir, "ShowA", "Extras", "poster.jpg"), "jpeg")

	// 4. Collision-safe archive merge when destination in archiver already has a file with the same name
	mustWriteFile(t, filepath.Join(rootDir, "archiver", "ArtworkPack", "readme.txt"), "existing-archived-readme")
	mustWriteFile(t, filepath.Join(rootDir, "ArtworkPack", "Posters", "cover.png"), "png-data")
	mustWriteFile(t, filepath.Join(rootDir, "ArtworkPack", "readme.txt"), "newly-archived-readme")

	// Step A: Dry-run preview must NOT mutate disk and must emit items strictly in bottom-up depth order (5 -> 4 -> 3 -> 2 -> 1)
	dryRes, err := svc.CleanRedundantFolders(model.FolderCleanupRequest{
		DryRun: true,
	})
	if err != nil {
		t.Fatalf("DryRun CleanRedundantFolders: %v", err)
	}
	if !dryRes.DryRun || dryRes.MaxDepth != 5 || dryRes.ArchiveDir != "archiver" {
		t.Fatalf("unexpected dryRun header: %+v", dryRes)
	}
	if len(dryRes.Items) == 0 {
		t.Fatalf("expected planned cleanup items in dryRun")
	}
	prevDepth := 5
	for _, it := range dryRes.Items {
		if it.Depth > prevDepth {
			t.Fatalf("expected strict bottom-up non-increasing depth order, saw depth %d after %d (items=%+v)", it.Depth, prevDepth, dryRes.Items)
		}
		prevDepth = it.Depth
	}
	// Verify disk untouched after dry-run
	assertPathExists(t, emptyL5)
	assertPathExists(t, filepath.Join(rootDir, "SubsOnly", "Season 01", "S01E01.zh-CN.ass"))

	// Step B: Execute real bottom-up cleanup
	execRes, err := svc.CleanRedundantFolders(model.FolderCleanupRequest{
		DryRun: false,
	})
	if err != nil {
		t.Fatalf("Execute CleanRedundantFolders: %v", err)
	}
	if execRes.RemovedDirs < 6 { // EmptyTree L5..L1 (5 dirs) + ShowA/Season 02 (1 dir) = 6
		t.Fatalf("expected at least 6 removed empty folders, got %d (%+v)", execRes.RemovedDirs, execRes)
	}
	if execRes.ArchivedDirs < 5 { // SubsOnly/Season 01, SubsOnly, ShowA/Extras, ArtworkPack/Posters, ArtworkPack
		t.Fatalf("expected at least 5 archived folders, got %d (%+v)", execRes.ArchivedDirs, execRes)
	}

	// Verify 1: Entire 5-level EmptyTree collapsed and disappeared
	assertPathNotExists(t, filepath.Join(rootDir, "EmptyTree"))

	// Verify 2: SubsOnly moved into <root>/archiver/SubsOnly with all files intact
	assertPathNotExists(t, filepath.Join(rootDir, "SubsOnly"))
	assertPathExists(t, filepath.Join(rootDir, "archiver", "SubsOnly", "Season 01", "S01E01.zh-CN.ass"))
	assertPathExists(t, filepath.Join(rootDir, "archiver", "SubsOnly", "Season 01", "S01E01.srt"))
	assertPathExists(t, filepath.Join(rootDir, "archiver", "SubsOnly", "tvshow.nfo"))

	// Verify 3: ShowA/Season 01 (with video) kept intact, while Season 02 removed & Extras archived
	assertPathExists(t, filepath.Join(rootDir, "ShowA", "Season 01", "ShowA.S01E01.1080p.mkv"))
	assertPathExists(t, filepath.Join(rootDir, "ShowA", "Season 01", "ShowA.S01E01.1080p.zh.srt"))
	assertPathNotExists(t, filepath.Join(rootDir, "ShowA", "Season 02"))
	assertPathNotExists(t, filepath.Join(rootDir, "ShowA", "Extras"))
	assertPathExists(t, filepath.Join(rootDir, "archiver", "ShowA", "Extras", "interview.txt"))
	assertPathExists(t, filepath.Join(rootDir, "archiver", "ShowA", "Extras", "poster.jpg"))

	// Verify 4: Collision-safe merge preserved both existing and newly archived readme.txt
	assertPathNotExists(t, filepath.Join(rootDir, "ArtworkPack"))
	assertPathExists(t, filepath.Join(rootDir, "archiver", "ArtworkPack", "Posters", "cover.png"))
	origBytes, err := os.ReadFile(filepath.Join(rootDir, "archiver", "ArtworkPack", "readme.txt"))
	if err != nil || string(origBytes) != "existing-archived-readme" {
		t.Fatalf("expected existing archived readme.txt to remain untouched, got %q err=%v", string(origBytes), err)
	}
	newBytes, err := os.ReadFile(filepath.Join(rootDir, "archiver", "ArtworkPack", "readme_archived_1.txt"))
	if err != nil || string(newBytes) != "newly-archived-readme" {
		t.Fatalf("expected collided file to be saved as readme_archived_1.txt, got %q err=%v", string(newBytes), err)
	}

	// Step C: Idempotency check - running again must skip `archiver` and make zero changes
	secondRes, err := svc.CleanRedundantFolders(model.FolderCleanupRequest{
		DryRun: false,
	})
	if err != nil {
		t.Fatalf("Second CleanRedundantFolders: %v", err)
	}
	if secondRes.RemovedDirs != 0 || secondRes.ArchivedDirs != 0 || len(secondRes.Items) != 0 {
		t.Fatalf("expected second run to be completely idempotent (0 changes), got %+v", secondRes)
	}
}

func TestBottomUpFolderCleanup_MaxDepth5CapAndDeepVideoProtection(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	svc, err := NewService(st, sse.NewHub())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	rootDir := t.TempDir()
	if _, err := svc.AddRootFolder(rootDir, 0, 0); err != nil {
		t.Fatalf("AddRootFolder: %v", err)
	}

	// Case 1: Video located at depth 6 inside a 5-level parent that also has an NFO at depth 5.
	// Even though depth 1..5 have no direct video files, depth 5 MUST NOT be misclassified as video-free!
	deepVideoFile := filepath.Join(rootDir, "DeepVault", "D2", "D3", "D4", "D5", "D6", "feature.mp4")
	mustWriteFile(t, deepVideoFile, "real-video-at-depth-6")
	mustWriteFile(t, filepath.Join(rootDir, "DeepVault", "D2", "D3", "D4", "D5", "notes.nfo"), "metadata")

	// Case 2: Video at depth 5, with an empty folder at depth 6 (`WithVideoAt5/.../L5/L6Empty`).
	// Because max scan depth is capped at 5, `L6Empty` (at depth 6) must NOT be separately scanned or deleted.
	l5Dir := filepath.Join(rootDir, "WithVideoAt5", "L2", "L3", "L4", "L5")
	mustWriteFile(t, filepath.Join(l5Dir, "episode.mkv"), "video-at-depth-5")
	l6Empty := filepath.Join(l5Dir, "L6Empty")
	mustMkdirAll(t, l6Empty)

	// Request MaxDepth: 99 -> must clamp to 5
	res, err := svc.CleanRedundantFolders(model.FolderCleanupRequest{
		MaxDepth: 99,
		DryRun:   false,
	})
	if err != nil {
		t.Fatalf("CleanRedundantFolders: %v", err)
	}
	if res.MaxDepth != 5 {
		t.Fatalf("expected MaxDepth to clamp to 5, got %d", res.MaxDepth)
	}
	if res.RemovedDirs != 0 || res.ArchivedDirs != 0 {
		t.Fatalf("expected 0 folders removed or archived, got %+v", res)
	}
	assertPathExists(t, deepVideoFile)
	assertPathExists(t, filepath.Join(rootDir, "DeepVault", "D2", "D3", "D4", "D5", "notes.nfo"))
	assertPathExists(t, l6Empty)

	// Also verify custom lower maxDepth (e.g., MaxDepth = 2) only scans up to 2 levels
	mustMkdirAll(t, filepath.Join(rootDir, "ShallowTest", "S2"))
	res2, err := svc.CleanRedundantFolders(model.FolderCleanupRequest{
		MaxDepth: 2,
		DryRun:   false,
	})
	if err != nil {
		t.Fatalf("CleanRedundantFolders depth=2: %v", err)
	}
	if res2.MaxDepth != 2 || res2.RemovedDirs != 2 {
		t.Fatalf("expected 2 directories removed at MaxDepth=2, got %+v", res2)
	}
	assertPathNotExists(t, filepath.Join(rootDir, "ShallowTest"))
}

func TestBottomUpFolderCleanup_ProtectsActiveQueueAndPreventsEmptySeriesFolderConflict(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	svc, err := NewService(st, sse.NewHub())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	rootDir := t.TempDir()
	if _, err := svc.AddRootFolder(rootDir, 0, 0); err != nil {
		t.Fatalf("AddRootFolder: %v", err)
	}

	// Enable AutoCleanFolders + CreateEmptySeriesFolders simultaneously:
	// AutoCleanFolders must take precedence so adding a series does NOT pre-create empty folders that would immediately be deleted.
	naming := svc.GetBootstrapPayload().Workspace.Naming
	naming.CreateEmptySeriesFolders = true
	naming.AutoCleanFolders = true
	naming.CleanMaxDepth = 5
	naming.CleanArchiveDir = "archiver"
	savedNaming, _, err := svc.UpdateNamingConfig(naming)
	if err != nil {
		t.Fatalf("UpdateNamingConfig: %v", err)
	}
	if !savedNaming.AutoCleanFolders || savedNaming.CleanMaxDepth != 5 || savedNaming.CleanArchiveDir != "archiver" {
		t.Fatalf("unexpected saved naming config: %+v", savedNaming)
	}

	// Reject path traversal in CleanArchiveDir
	namingBad := savedNaming
	namingBad.CleanArchiveDir = "../outside"
	if _, _, err := svc.UpdateNamingConfig(namingBad); err == nil || !strings.Contains(err.Error(), "..") {
		t.Fatalf("expected validation error for '../outside' CleanArchiveDir, got %v", err)
	}

	createdSer, _, _, err := svc.AddSeriesEx(AddSeriesInput{
		CatalogItem: model.CatalogSeriesItem{
			Title:             "深空测试剧",
			OriginalTitle:     "Deep Test",
			Year:              2026,
			SeriesType:        model.SeriesStandard,
			SeasonsCount:      1,
			EpisodesPerSeason: 2,
		},
		QualityProfileID: "qp-1080-web",
		RootFolder:       rootDir,
		MonitorStrategy:  model.MonitorAll,
	})
	if err != nil {
		t.Fatalf("AddSeriesEx: %v", err)
	}

	// Verify no empty series folder was pre-created while AutoCleanFolders is enabled
	entries, _ := os.ReadDir(rootDir)
	if len(entries) != 0 {
		t.Fatalf("expected 0 pre-created empty series folders when AutoCleanFolders=true, got %d", len(entries))
	}

	// Simulate an active downloading queue folder (only .part metadata file so far, no .mkv yet)
	activeDlDir := filepath.Join(rootDir, "ActiveDownloadingRelease")
	mustWriteFile(t, filepath.Join(activeDlDir, "release.nfo"), "downloading...")

	svc.mu.Lock()
	svc.state.Workspace.Queue = append(svc.state.Workspace.Queue, model.QueueItem{
		ID:          "q-active-1",
		SeriesID:    createdSer.ID,
		SeriesTitle: createdSer.Title,
		EpisodeID:   createdSer.Seasons[0].Episodes[0].ID,
		ContentPath: activeDlDir,
		Status:      "downloading",
	})
	svc.mu.Unlock()

	res, err := svc.CleanRedundantFolders(model.FolderCleanupRequest{DryRun: false})
	if err != nil {
		t.Fatalf("CleanRedundantFolders: %v", err)
	}
	if res.ArchivedDirs != 0 || res.RemovedDirs != 0 {
		t.Fatalf("expected active download ContentPath directory to be protected, got %+v", res)
	}
	assertPathExists(t, filepath.Join(activeDlDir, "release.nfo"))
}
