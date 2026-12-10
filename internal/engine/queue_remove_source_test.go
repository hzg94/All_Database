package engine

import (
	"os"
	"path/filepath"
	"testing"

	"jumai/internal/model"
	"jumai/internal/store"
)

func boolPtr(v bool) *bool {
	return &v
}

func TestLocalSourceCleanupRespectsProtectedRootsAndSiblings(t *testing.T) {
	tmpDir := t.TempDir()
	st, err := store.Open(filepath.Join(tmpDir, "data"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	svc, err := NewService(st, nil)
	if err != nil {
		t.Fatalf("new service: %v", err)
	}

	libraryRoot := filepath.Join(tmpDir, "library")
	downloadsRoot := filepath.Join(tmpDir, "downloads")
	packFolder := filepath.Join(downloadsRoot, "Season.Pack.S01")
	if err := os.MkdirAll(libraryRoot, 0o755); err != nil {
		t.Fatalf("mkdir libraryRoot: %v", err)
	}
	if err := os.MkdirAll(packFolder, 0o755); err != nil {
		t.Fatalf("mkdir packFolder: %v", err)
	}

	if _, err := svc.AddRootFolder(libraryRoot, 0, 0); err != nil {
		t.Fatalf("AddRootFolder: %v", err)
	}

	ser, _, _, err := svc.AddSeriesEx(AddSeriesInput{
		CatalogItem: model.CatalogSeriesItem{
			Title:             "Guard Test",
			OriginalTitle:     "Guard Test",
			Year:              2026,
			Network:           "HBO",
			Status:            model.SeriesContinuing,
			SeriesType:        model.SeriesStandard,
			SeasonsCount:      1,
			EpisodesPerSeason: 2,
		},
		QualityProfileID: svc.GetBootstrapPayload().Workspace.QualityProfiles[0].ID,
		RootFolder:       libraryRoot,
		MonitorStrategy:  model.MonitorAll,
	})
	if err != nil {
		t.Fatalf("AddSeriesEx: %v", err)
	}
	ep1 := ser.Seasons[0].Episodes[0]
	ep2 := ser.Seasons[0].Episodes[1]

	// Create files in packFolder plus an unrelated file in downloadsRoot and a bound library file
	ep1Src := filepath.Join(packFolder, "ep01.mkv")
	ep2Src := filepath.Join(packFolder, "ep02.mkv")
	keepOther := filepath.Join(downloadsRoot, "Other.File.mkv")
	boundLibFile := filepath.Join(libraryRoot, "Guard Test", "Season 01", "Guard Test - S01E01.mkv")
	_ = os.MkdirAll(filepath.Dir(boundLibFile), 0o755)
	_ = os.WriteFile(ep1Src, []byte("e1"), 0o644)
	_ = os.WriteFile(ep2Src, []byte("e2"), 0o644)
	_ = os.WriteFile(keepOther, []byte("other"), 0o644)
	_ = os.WriteFile(boundLibFile, []byte("lib"), 0o644)

	svc.mu.Lock()
	svc.state.Workspace.Series[len(svc.state.Workspace.Series)-1].Seasons[0].Episodes[0].FilePath = boundLibFile
	svc.state.Workspace.Queue = []model.QueueItem{
		{
			ID:             "q-sib-1",
			SeriesID:       ser.ID,
			SeriesTitle:    ser.Title,
			EpisodeID:      ep1.ID,
			SeasonNumber:   1,
			EpisodeNumber:  1,
			ReleaseTitle:   "Guard.Test.S01",
			DownloadClient: "MockQB",
			ExternalID:     "hash-pack-shared",
			InfoHash:       "hash-pack-shared",
			ContentPath:    packFolder,
			SavePath:       downloadsRoot,
			Status:         "completed",
		},
		{
			ID:             "q-sib-2",
			SeriesID:       ser.ID,
			SeriesTitle:    ser.Title,
			EpisodeID:      ep2.ID,
			SeasonNumber:   1,
			EpisodeNumber:  2,
			ReleaseTitle:   "Guard.Test.S01",
			DownloadClient: "MockQB",
			ExternalID:     "hash-pack-shared",
			InfoHash:       "hash-pack-shared",
			ContentPath:    packFolder,
			SavePath:       downloadsRoot,
			Status:         "completed",
		},
		{
			ID:             "q-root-bad-path",
			SeriesID:       ser.ID,
			SeriesTitle:    ser.Title,
			EpisodeID:      ep2.ID,
			SeasonNumber:   1,
			EpisodeNumber:  2,
			ReleaseTitle:   "BadRootPointer",
			DownloadClient: "MockQB",
			ContentPath:    downloadsRoot,
			SavePath:       downloadsRoot,
			Status:         "completed",
		},
		{
			ID:             "q-bound-inplace",
			SeriesID:       ser.ID,
			SeriesTitle:    ser.Title,
			EpisodeID:      ep1.ID,
			SeasonNumber:   1,
			EpisodeNumber:  1,
			ReleaseTitle:   "BoundInPlace",
			DownloadClient: "MockQB",
			ContentPath:    boundLibFile,
			SavePath:       downloadsRoot,
			Status:         "completed",
		},
	}
	svc.mu.Unlock()

	// 1. Removing q-sib-1 with deleteFiles=true while q-sib-2 shares the season pack must preserve packFolder
	if err := svc.RemoveQueueItemWithOptions("q-sib-1", false, boolPtr(true)); err != nil {
		t.Fatalf("remove q-sib-1: %v", err)
	}
	if _, err := os.Stat(ep2Src); err != nil {
		t.Fatalf("expected sibling pack file %s preserved while sibling remains in queue: %v", ep2Src, err)
	}

	// 2. Removing q-root-bad-path where ContentPath == downloadsRoot must never delete downloadsRoot
	if err := svc.RemoveQueueItemWithOptions("q-root-bad-path", false, boolPtr(true)); err != nil {
		t.Fatalf("remove q-root-bad-path: %v", err)
	}
	if _, err := os.Stat(keepOther); err != nil {
		t.Fatalf("expected downloadsRoot and unrelated file %s preserved: %v", keepOther, err)
	}

	// 3. Removing q-bound-inplace pointing at an active library episode file must never delete boundLibFile
	if err := svc.RemoveQueueItemWithOptions("q-bound-inplace", false, boolPtr(true)); err != nil {
		t.Fatalf("remove q-bound-inplace: %v", err)
	}
	if _, err := os.Stat(boundLibFile); err != nil {
		t.Fatalf("expected bound library file %s protected: %v", boundLibFile, err)
	}

	// 4. Removing the last sibling q-sib-2 with deleteFiles=true now safely removes packFolder while leaving keepOther & boundLibFile
	if err := svc.RemoveQueueItemWithOptions("q-sib-2", false, boolPtr(true)); err != nil {
		t.Fatalf("remove q-sib-2: %v", err)
	}
	if _, err := os.Stat(packFolder); !os.IsNotExist(err) {
		t.Fatalf("expected packFolder removed once last sibling deleted, stat err=%v", err)
	}
	if _, err := os.Stat(keepOther); err != nil {
		t.Fatalf("expected unrelated file preserved after packFolder removal: %v", err)
	}
	if _, err := os.Stat(boundLibFile); err != nil {
		t.Fatalf("expected bound library file preserved: %v", err)
	}
}
