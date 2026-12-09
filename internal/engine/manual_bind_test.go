package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jumai/internal/model"
	"jumai/internal/store"
)

func TestParseSeasonEpisodeFromPath(t *testing.T) {
	cases := []struct {
		path       string
		defSeason  int
		wantSeason int
		wantEp     int
	}{
		{"/downloads/Deep.Orbit.S02E03.2160p.WEB-DL.x265-FLUX.mkv", 1, 2, 3},
		{"/downloads/Nordic.Fog.1x04.1080p.Bluray.mkv", 1, 1, 4},
		{"/downloads/[SubsPlease] Frieren - 12 (1080p) [A1B2C3D4].mkv", 1, 1, 12},
		{"/downloads/Season 02/[VCB-Studio] 苍穹回响 [05][Ma10p_1080p][x265_flac].mkv", 1, 2, 5},
		{"/downloads/深空轨道/第二季/第06集.mp4", 1, 2, 6},
		{"/downloads/某剧集/第1季第08话.mkv", 1, 1, 8},
		{"/downloads/MyShow/Season 3/07.mp4", 1, 3, 7},
		{"/downloads/Specials/EP01.1080p.mkv", 1, 0, 1},
	}

	for _, tc := range cases {
		sn, en, conf := ParseSeasonEpisodeFromPath(tc.path, tc.defSeason)
		if sn != tc.wantSeason || en != tc.wantEp || conf == "unmatched" {
			t.Fatalf("ParseSeasonEpisodeFromPath(%q) = (S%02dE%02d, %s), want S%02dE%02d",
				tc.path, sn, en, conf, tc.wantSeason, tc.wantEp)
		}
	}
}

func TestManualBindInPlaceHardlinkMoveAndSlotCreation(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store failed: %v", err)
	}
	defer func() { _ = st.Close() }()

	svc, err := NewService(st, nil)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	libRoot := t.TempDir()
	srcDir := t.TempDir()

	// Create a test series mounted under writable libRoot
	created, _, err := svc.AddSeries(AddSeriesInput{
		CatalogItem: model.CatalogSeriesItem{
			Title:             "星海旅人",
			OriginalTitle:     "Starlight Voyagers",
			Year:              2026,
			SeriesType:        model.SeriesStandard,
			SeasonsCount:      1,
			EpisodesPerSeason: 2,
		},
		QualityProfileID: "qp-4k-hdr",
		RootFolder:       libRoot,
		MonitorStrategy:  model.MonitorAll,
	})
	if err != nil {
		t.Fatalf("AddSeries failed: %v", err)
	}

	ep1ID := created.Seasons[0].Episodes[0].ID
	ep2ID := created.Seasons[0].Episodes[1].ID

	// Register an online mock qBittorrent client so GrabRelease passes downloader checks
	qbHost, qbPort := startMockQBServer(t)
	if _, err := svc.SaveDownloadClient(model.DownloadClient{
		Name:           "Test-qB",
		Implementation: "qBittorrent",
		Host:           qbHost,
		Port:           qbPort,
		Enabled:        true,
	}); err != nil {
		t.Fatalf("SaveDownloadClient failed: %v", err)
	}

	// Put ep1 in active download queue to verify manual bind clears redundant queue task
	_, err = svc.GrabRelease(created.ID, ep1ID, model.ReleaseCandidate{
		ID:        "rel-test",
		Title:     "Starlight.Voyagers.S01E01.720p.WEB.mkv",
		Indexer:   "TestIdx",
		Protocol:  "Torrent",
		Quality:   model.QualityWEBDL720p,
		SizeGB:    1.2,
		InfoHash:  "0123456789abcdef0123456789abcdef01234567",
		MagnetURL: "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=Starlight.Voyagers.S01E01",
	})
	if err != nil {
		t.Fatalf("GrabRelease failed: %v", err)
	}

	file1 := filepath.Join(srcDir, "Starlight.Voyagers.S01E01.2160p.WEB-DL-FLUX.mkv")
	file2 := filepath.Join(srcDir, "Starlight.Voyagers.S01E02.1080p.Bluray-SPARKS.mp4")
	file3 := filepath.Join(srcDir, "Starlight.Voyagers.S01E03.1080p.WEBDL.mkv")

	for _, fp := range []string{file1, file2, file3} {
		if wErr := os.WriteFile(fp, []byte(strings.Repeat("video-payload-", 1024)), 0o644); wErr != nil {
			t.Fatalf("write test file failed: %v", wErr)
		}
	}

	// 1. Preview directory scan
	cands, err := svc.PreviewManualBind(model.ManualBindPreviewRequest{
		DirPath:   srcDir,
		SeriesID:  created.ID,
		Recursive: true,
		MediaOnly: true,
	})
	if err != nil {
		t.Fatalf("PreviewManualBind failed: %v", err)
	}
	if len(cands) != 3 {
		t.Fatalf("expected 3 preview candidates, got %d", len(cands))
	}
	if cands[0].MatchedEpisodeID != ep1ID || cands[0].DetectedQuality != model.QualityWEBDL2160p {
		t.Fatalf("unexpected candidate[0]: %+v", cands[0])
	}
	if cands[1].MatchedEpisodeID != ep2ID || cands[1].DetectedQuality != model.QualityBluray1080p {
		t.Fatalf("unexpected candidate[1]: %+v", cands[1])
	}
	if cands[2].MatchedSeason != 1 || cands[2].MatchedEpisode != 3 {
		t.Fatalf("expected candidate[2] parsed as S01E03, got %+v", cands[2])
	}

	// 2. Bind E01 in-place (should preserve original path and remove active queue task)
	res1, err := svc.ManualBindFiles(model.ManualBindRequest{
		Mode: model.ManualBindInPlace,
		Items: []model.ManualBindItemInput{
			{
				FilePath:  file1,
				SeriesID:  created.ID,
				EpisodeID: ep1ID,
			},
		},
	})
	if err != nil {
		t.Fatalf("ManualBindFiles inplace failed: %v", err)
	}
	if res1.BoundCount != 1 || res1.Results[0].BoundPath != file1 {
		t.Fatalf("expected inplace boundPath=%s, got %+v", file1, res1)
	}
	if len(svc.GetBootstrapPayload().Workspace.Queue) != 0 {
		t.Fatalf("expected active queue item cleared after manual bind")
	}

	// 3. Bind E02 with hardlink (preserving .mp4 extension!) and E03 by creating new episode slot
	res2, err := svc.ManualBindFiles(model.ManualBindRequest{
		Mode: model.ManualBindHardlink,
		Items: []model.ManualBindItemInput{
			{
				FilePath:  file2,
				SeriesID:  created.ID,
				EpisodeID: ep2ID,
			},
			{
				FilePath:      file3,
				SeriesID:      created.ID,
				SeasonNumber:  1,
				EpisodeNumber: 3,
				EpisodeTitle:  "星门彼岸",
			},
		},
	})
	if err != nil {
		t.Fatalf("ManualBindFiles hardlink failed: %v", err)
	}
	if res2.BoundCount != 2 {
		t.Fatalf("expected 2 bound items, got %d", res2.BoundCount)
	}
	if !strings.HasSuffix(res2.Results[0].BoundPath, ".mp4") {
		t.Fatalf("expected .mp4 extension preserved on hardlink rename, got %s", res2.Results[0].BoundPath)
	}
	if _, statErr := os.Stat(res2.Results[0].BoundPath); statErr != nil {
		t.Fatalf("expected hardlinked destination file on disk: %v", statErr)
	}
	if !res2.Results[1].CreatedSlot {
		t.Fatalf("expected S01E03 slot auto-created")
	}

	// Verify BrowseFileSystem reports BoundSeriesTitle & BoundEpisodeCode
	browse := svc.BrowseFileSystem(srcDir, true, false)
	foundBound := false
	for _, entry := range browse.Entries {
		if entry.Path == file1 && entry.BoundSeriesID == created.ID && entry.BoundEpisodeCode == "S01E01" {
			foundBound = true
		}
	}
	if !foundBound {
		t.Fatalf("expected BrowseFileSystem to annotate file1 as bound to S01E01, entries=%+v", browse.Entries)
	}
}
