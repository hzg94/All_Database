package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jumai/internal/model"
	"jumai/internal/store"
)

func TestAutoRenameOnNamingRuleAndSeriesUpdate(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store failed: %v", err)
	}
	defer func() { _ = st.Close() }()

	svc, err := NewService(st, nil)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	// Add a series and bind a downloaded episode to test auto-rename on naming rule update
	mediaRoot := t.TempDir()
	created, _, err := svc.AddSeries(AddSeriesInput{
		CatalogItem: model.CatalogSeriesItem{
			Title:             "深空轨道",
			OriginalTitle:     "Deep Orbit",
			Year:              2024,
			SeriesType:        model.SeriesStandard,
			SeasonsCount:      1,
			EpisodesPerSeason: 1,
		},
		QualityProfileID: "qp-4k-hdr",
		RootFolder:       mediaRoot,
		MonitorStrategy:  model.MonitorAll,
	})
	if err != nil {
		t.Fatalf("AddSeries failed: %v", err)
	}
	ep1ID := created.Seasons[0].Episodes[0].ID
	rawDir := filepath.Join(mediaRoot, "incoming")
	if err := os.MkdirAll(rawDir, 0o755); err != nil {
		t.Fatalf("mkdir rawDir failed: %v", err)
	}
	rawFile := filepath.Join(rawDir, "Deep.Orbit.S01E01.2160p.WEB-DL-FLUX.mkv")
	if err := os.WriteFile(rawFile, []byte("dummy-mkv"), 0o644); err != nil {
		t.Fatalf("write rawFile failed: %v", err)
	}
	if _, err := svc.ManualBindFiles(model.ManualBindRequest{
		Mode: model.ManualBindHardlink,
		Items: []model.ManualBindItemInput{
			{FilePath: rawFile, SeriesID: created.ID, EpisodeID: ep1ID},
		},
	}); err != nil {
		t.Fatalf("ManualBindFiles failed: %v", err)
	}

	boot := svc.GetBootstrapPayload()
	cfg := boot.Workspace.Naming
	cfg.RenameEpisodes = true
	cfg.AutoRenameOnUpdate = true
	cfg.SeriesFolderFormat = "{Series Title} ({Year})"
	cfg.StandardEpisodeFormat = "{Series Title} ({Year}) - S{season:00}E{episode:00} - {Episode Title} [{Quality Full}]"

	_, renameRes, err := svc.UpdateNamingConfig(cfg)
	if err != nil {
		t.Fatalf("UpdateNamingConfig failed: %v", err)
	}
	if renameRes.RenamedCount == 0 {
		t.Fatalf("expected existing downloaded episodes to be auto-renamed on naming rule update, got 0")
	}

	after := svc.GetBootstrapPayload()
	foundUpdated := false
	for _, ser := range after.Workspace.Series {
		if ser.ID != created.ID {
			continue
		}
		for _, sea := range ser.Seasons {
			for _, ep := range sea.Episodes {
				if ep.ID == ep1ID {
					foundUpdated = true
					if !strings.Contains(ep.FilePath, "/深空轨道 (2024)/Season 01/深空轨道 (2024) - S01E01 - 第 1 集 [WEBDL-2160p].mkv") {
						t.Fatalf("unexpected auto-renamed episode path: %s", ep.FilePath)
					}
				}
			}
		}
	}
	if !foundUpdated {
		t.Fatalf("ep1 not found")
	}

	// Verify PreviewRename returns 0 remaining items after full auto-rename
	remaining := svc.PreviewRename(nil, nil, false)
	if len(remaining) != 0 {
		t.Fatalf("expected 0 remaining library rename items, got %d", len(remaining))
	}
}

func TestDiskScanAndPhysicalAutoRenameWithSidecars(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store failed: %v", err)
	}
	defer func() { _ = st.Close() }()

	svc, err := NewService(st, nil)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	mediaRoot := t.TempDir()
	if _, err := svc.AddRootFolder(mediaRoot, 0, 0); err != nil {
		t.Fatalf("AddRootFolder failed: %v", err)
	}

	// Add anime series "苍穹回响" pointing to physical mediaRoot (disable AutoRenameOnScan to test explicit preview + execute)
	boot := svc.GetBootstrapPayload()
	namingCfg := boot.Workspace.Naming
	namingCfg.AutoRenameOnScan = false
	if _, _, err := svc.UpdateNamingConfig(namingCfg); err != nil {
		t.Fatalf("UpdateNamingConfig failed: %v", err)
	}
	aether, _, err := svc.AddSeries(AddSeriesInput{
		CatalogItem: model.CatalogSeriesItem{
			Title:             "苍穹回响",
			OriginalTitle:     "Echoes of Aether",
			Year:              2026,
			SeriesType:        model.SeriesAnime,
			SeasonsCount:      1,
			EpisodesPerSeason: 4,
		},
		QualityProfileID: "qp-anime-1080",
		RootFolder:       mediaRoot,
		MonitorStrategy:  model.MonitorAll,
	})
	if err != nil {
		t.Fatalf("AddSeries failed: %v", err)
	}

	// Drop messy unmapped video + sidecar subtitle files for Episode 3 (missing) in series folder
	incomingDir := filepath.Join(mediaRoot, "Echoes of Aether")
	if err := os.MkdirAll(incomingDir, 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	rawVideo := filepath.Join(incomingDir, "[ANi] Echoes of Aether - 03 [1080P][Baha][WEB-DL].mp4")
	rawSubCHS := filepath.Join(incomingDir, "[ANi] Echoes of Aether - 03 [1080P][Baha][WEB-DL].zh-CN.ass")
	rawNFO := filepath.Join(incomingDir, "[ANi] Echoes of Aether - 03 [1080P][Baha][WEB-DL].nfo")

	for _, fp := range []string{rawVideo, rawSubCHS, rawNFO} {
		if err := os.WriteFile(fp, []byte("dummy-media-content"), 0o644); err != nil {
			t.Fatalf("write dummy file failed: %v", err)
		}
	}

	// Preview rename for aether with disk scan enabled
	previews := svc.PreviewRename([]string{aether.ID}, nil, true)
	var diskItem *model.RenamePreviewItem
	for i := range previews {
		if previews[i].Source == "disk_unmapped" && previews[i].EpisodeNumber == 3 {
			diskItem = &previews[i]
			break
		}
	}
	if diskItem == nil {
		t.Fatalf("expected disk_unmapped preview item for episode 3, got %+v", previews)
	}
	if len(diskItem.SidecarFiles) != 2 {
		t.Fatalf("expected 2 sidecar files (.zh-CN.ass and .nfo), got %+v", diskItem.SidecarFiles)
	}
	if !strings.HasSuffix(diskItem.NewPath, ".mp4") {
		t.Fatalf("expected preserved .mp4 extension, got %s", diskItem.NewPath)
	}

	// Execute auto-rename
	execRes, err := svc.ExecuteRename(ExecuteRenameInput{
		SeriesIDs: []string{aether.ID},
		ItemIDs:   []string{diskItem.ID},
		ScanDisk:  true,
	})
	if err != nil {
		t.Fatalf("ExecuteRename failed: %v", err)
	}
	if execRes.ImportedCount != 1 || execRes.PhysicalMoves != 1 || execRes.SidecarMoves != 2 {
		t.Fatalf("unexpected ExecuteRename metrics: %+v", execRes)
	}

	// Verify physical video and sidecar files exist at the new organized path
	if _, err := os.Stat(diskItem.NewPath); err != nil {
		t.Fatalf("expected renamed video at %s: %v", diskItem.NewPath, err)
	}
	newStem := strings.TrimSuffix(diskItem.NewPath, ".mp4")
	if _, err := os.Stat(newStem + ".zh-CN.ass"); err != nil {
		t.Fatalf("expected renamed subtitle at %s.zh-CN.ass: %v", newStem, err)
	}
	if _, err := os.Stat(newStem + ".nfo"); err != nil {
		t.Fatalf("expected renamed nfo at %s.nfo: %v", newStem, err)
	}
	if !strings.Contains(diskItem.NewPath, "/C/苍穹回响(2026)/Season 01/苍穹回响(2026) - S01E03 - 1080P.mp4") {
		t.Fatalf("expected new default naming path, got %s", diskItem.NewPath)
	}
}

func TestLegacyDefaultNamingMigrationAndInitialCleanup(t *testing.T) {
	legacy := model.MediaNamingConfig{
		RenameEpisodes:           true,
		AutoRenameOnUpdate:       true,
		AutoRenameOnScan:         true,
		RenameSidecarFiles:       true,
		SeriesFolderFormat:       "{Series Title}",
		StandardEpisodeFormat:    "{Series Title} - S{season:00}E{episode:00} - {Episode Title} [{Quality Full}][{Release Group}]",
		AnimeEpisodeFormat:       "[{Release Group}] {Series Title} - {episode:00} [{Quality Full}]",
		DailyEpisodeFormat:       "{Series Title} - {Air-Date} - {Episode Title} [{Quality Full}]",
		SeasonFolderFormat:       "Season {season:00}",
		ReplaceIllegalCharacters: true,
		CreateEmptySeriesFolders: true,
	}
	migrated, changed := NormalizeNamingConfig(legacy, true)
	if !changed {
		t.Fatalf("expected legacy default naming config to migrate on startup")
	}
	if migrated.SeriesFolderFormat != model.DefaultSeriesFolderFormat ||
		migrated.StandardEpisodeFormat != model.DefaultEpisodeFormat ||
		migrated.AnimeEpisodeFormat != model.DefaultEpisodeFormat ||
		migrated.DailyEpisodeFormat != model.DefaultEpisodeFormat {
		t.Fatalf("unexpected migrated naming config: %+v", migrated)
	}

	custom := legacy
	custom.SeriesFolderFormat = "{Series Title} ({Year})"
	kept, changedCustom := NormalizeNamingConfig(custom, true)
	if changedCustom || kept.SeriesFolderFormat != "{Series Title} ({Year})" {
		t.Fatalf("expected customized naming config to remain untouched, got changed=%v cfg=%+v", changedCustom, kept)
	}

	// Verify cleanupEmptyParentDirs removes Season -> Series -> Initial up to stopRoot
	root := t.TempDir()
	srcDir := filepath.Join(root, "S", "深空轨道(2024)", "Season 01")
	dstDir := filepath.Join(root, "深空轨道 (2024)", "Season 01")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatalf("mkdir srcDir: %v", err)
	}
	srcFile := filepath.Join(srcDir, "深空轨道(2024) - S01E01 - 1080P.mkv")
	dstFile := filepath.Join(dstDir, "深空轨道 (2024) - S01E01.mkv")
	if err := os.WriteFile(srcFile, []byte("video"), 0o644); err != nil {
		t.Fatalf("write srcFile: %v", err)
	}
	moved, _, err := MoveVideoAndSidecars(srcFile, dstFile, false, root)
	if err != nil || !moved {
		t.Fatalf("MoveVideoAndSidecars failed: moved=%v err=%v", moved, err)
	}
	if _, err := os.Stat(filepath.Join(root, "S")); !os.IsNotExist(err) {
		t.Fatalf("expected empty initial folder S to be cleaned up, stat err=%v", err)
	}
}
