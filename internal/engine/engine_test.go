package engine

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jumai/internal/model"
	"jumai/internal/store"
)

func TestNoDefaultDownloadTasksAndLegacyCleanup(t *testing.T) {
	seed := store.DefaultWorkspaceSnapshot()
	if len(seed.Queue) != 0 || len(seed.Series) != 0 || len(seed.DownloadClients) != 0 ||
		len(seed.History) != 0 || len(seed.Blocklist) != 0 || len(seed.Catalog) != 0 || len(seed.Notifications) != 0 {
		t.Fatalf("expected clean default snapshot without fake demo data, got series=%d clients=%d queue=%d history=%d blocklist=%d catalog=%d notifs=%d",
			len(seed.Series), len(seed.DownloadClients), len(seed.Queue), len(seed.History), len(seed.Blocklist), len(seed.Catalog), len(seed.Notifications))
	}
	if len(seed.Indexers) != 0 || len(store.PublicIndexerPresets()) < 5 || len(seed.QualityProfiles) != 3 {
		t.Fatalf("expected 0 pre-seeded indexers, >=5 public indexer presets, and 3 quality profiles, got indexers=%d presets=%d profiles=%d",
			len(seed.Indexers), len(store.PublicIndexerPresets()), len(seed.QualityProfiles))
	}

	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store failed: %v", err)
	}
	defer func() { _ = st.Close() }()

	loaded, err := st.Load()
	if err != nil {
		t.Fatalf("load store failed: %v", err)
	}
	loaded.Workspace.Series = []model.Series{
		{
			ID:     "ser-deep-orbit",
			Title:  "深空轨道",
			Status: model.SeriesContinuing,
			Seasons: []model.Season{
				{
					SeasonNumber: 2,
					Episodes: []model.Episode{
						{ID: "ep-do-202", SeasonNumber: 2, EpisodeNumber: 2, Status: model.EpisodeDownloading},
					},
				},
			},
		},
		{
			ID:     "ser-user-1",
			Title:  "用户真实剧集",
			Status: model.SeriesContinuing,
			Seasons: []model.Season{
				{
					SeasonNumber: 1,
					Episodes: []model.Episode{
						{ID: "ep-user-101", SeasonNumber: 1, EpisodeNumber: 1, Status: model.EpisodeDownloading},
						{ID: "ep-user-102", SeasonNumber: 1, EpisodeNumber: 2, Status: model.EpisodeDownloading},
					},
				},
			},
		},
	}
	loaded.Workspace.DownloadClients = []model.DownloadClient{
		{ID: "dc-qb", Name: "qBittorrent NAS 主节点"},
		{ID: "dc-user-1", Name: "My qBittorrent", Implementation: "qBittorrent", Host: "127.0.0.1", Port: 8080},
	}
	loaded.Workspace.Catalog = []model.CatalogSeriesItem{
		{CatalogID: "cat-threshold", Title: "临界协议"},
		{CatalogID: "cat-real-frieren", Title: "葬送的芙莉莲"},
		{CatalogID: "douban-12345", Title: "用户添加的剧集"},
	}
	loaded.Workspace.Queue = []model.QueueItem{
		{ID: "q-1", SeriesID: "ser-deep-orbit", EpisodeID: "ep-do-202", Status: "downloading"},
		{ID: "q-2", SeriesID: "ser-user-1", EpisodeID: "ep-user-101", Status: "downloading"},
		{ID: "q-user-1", SeriesID: "ser-user-1", EpisodeID: "ep-user-102", Status: "downloading"},
	}
	loaded.Accounts = []model.UserAccount{
		{
			Profile: model.UserProfile{
				ID:       "usr-1",
				Username: "admin",
				Sessions: []model.UserSessionDevice{
					{ID: "sess-real", TokenHash: "hash"},
					{ID: "sess-prowlarr-bridge", TokenHash: "bridge-apikey"},
				},
			},
		},
	}
	if err := st.Save(loaded); err != nil {
		t.Fatalf("save legacy state failed: %v", err)
	}

	svc, err := NewService(st, nil)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	boot := svc.GetBootstrapPayload()
	if len(boot.Workspace.Queue) != 1 || boot.Workspace.Queue[0].ID != "q-user-1" {
		t.Fatalf("expected legacy default queue tasks removed and user task retained, got %+v", boot.Workspace.Queue)
	}
	if len(boot.Workspace.Series) != 1 || boot.Workspace.Series[0].ID != "ser-user-1" {
		t.Fatalf("expected legacy fake series removed and user series retained, got %+v", boot.Workspace.Series)
	}
	if len(boot.Workspace.DownloadClients) != 1 || boot.Workspace.DownloadClients[0].ID != "dc-user-1" {
		t.Fatalf("expected legacy fake download client removed and user client retained, got %+v", boot.Workspace.DownloadClients)
	}
	if len(boot.Workspace.Catalog) != 1 || boot.Workspace.Catalog[0].CatalogID != "douban-12345" {
		t.Fatalf("expected legacy fake/preset catalog removed and user catalog retained, got %+v", boot.Workspace.Catalog)
	}
	for _, ep := range boot.Workspace.Series[0].Seasons[0].Episodes {
		if ep.ID == "ep-user-101" && ep.Status != model.EpisodeMissing {
			t.Fatalf("expected orphaned %s reverted to missing, got %s", ep.ID, ep.Status)
		}
		if ep.ID == "ep-user-102" && ep.Status != model.EpisodeDownloading {
			t.Fatalf("expected active user queue episode %s to remain downloading, got %s", ep.ID, ep.Status)
		}
	}
	afterReload, err := st.Load()
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if len(afterReload.Accounts) != 1 || len(afterReload.Accounts[0].Profile.Sessions) != 1 || afterReload.Accounts[0].Profile.Sessions[0].ID != "sess-real" {
		t.Fatalf("expected fake prowlarr bridge session purged, got %+v", afterReload.Accounts)
	}
}

func TestBuildEpisodeFilePathStandardAndAnime(t *testing.T) {
	naming := model.MediaNamingConfig{
		RenameEpisodes:           true,
		StandardEpisodeFormat:    "{Series Title} - S{season:00}E{episode:00} - {Episode Title} [{Quality Full}][{Release Group}]",
		AnimeEpisodeFormat:       "[{Release Group}] {Series Title} - {episode:00} [{Quality Full}]",
		DailyEpisodeFormat:       "{Series Title} - {Air-Date} - {Episode Title} [{Quality Full}]",
		SeasonFolderFormat:       "Season {season:00}",
		ReplaceIllegalCharacters: true,
	}

	stdSeries := model.Series{
		Title:      "深空:轨道?",
		SeriesType: model.SeriesStandard,
		RootFolder: "/media/uhd-series",
	}
	ep := model.Episode{
		SeasonNumber:  2,
		EpisodeNumber: 3,
		Title:         "远日点/盲区",
		AirDate:       "2026-12-04",
	}

	_, stdName, stdFull := BuildEpisodeFilePath(stdSeries, ep, model.QualityWEBDL2160p, "FLUX", "", naming)
	if strings.ContainsAny(stdName, ":?/") {
		t.Fatalf("expected illegal characters stripped, got %s", stdName)
	}
	if !strings.HasSuffix(stdFull, ".mkv") || !strings.Contains(stdFull, "Season 02") {
		t.Fatalf("unexpected standard full path: %s", stdFull)
	}

	animeSeries := model.Series{
		Title:      "苍穹回响",
		SeriesType: model.SeriesAnime,
		RootFolder: "/media/anime",
	}
	_, animeName, _ := BuildEpisodeFilePath(animeSeries, ep, model.QualityBluray1080p, "VCB-Studio", "", naming)
	if animeName != "[VCB-Studio] 苍穹回响 - 03 [Bluray-1080p].mkv" {
		t.Fatalf("unexpected anime filename: %s", animeName)
	}
}

func TestTitleInitialAndDefaultNamingRule(t *testing.T) {
	initialCases := []struct {
		title string
		want  string
	}{
		{"深空轨道", "S"},
		{"苍穹回响", "C"},
		{"葬送的芙莉莲", "Z"},
		{"长津湖", "C"},
		{"重庆森林", "C"},
		{"《三体》", "S"},
		{"FX战士久留美", "F"},
		{"Deep Orbit", "D"},
		{"Élite", "E"},
		{"2001太空漫游", "#"},
		{"", "#"},
	}
	for _, tc := range initialCases {
		if got := TitleInitial(tc.title); got != tc.want {
			t.Fatalf("TitleInitial(%q) = %q, want %q", tc.title, got, tc.want)
		}
	}

	resCases := []struct {
		q    model.QualityTier
		want string
	}{
		{model.QualitySDTV, "480P"},
		{model.QualityWEBDL720p, "720P"},
		{model.QualityBluray720p, "720P"},
		{model.QualityWEBDL1080p, "1080P"},
		{model.QualityBluray1080p, "1080P"},
		{model.QualityWEBDL2160p, "2160P"},
		{model.QualityRemux2160p, "2160P"},
	}
	for _, tc := range resCases {
		if got := FormatResolutionLabel(tc.q); got != tc.want {
			t.Fatalf("FormatResolutionLabel(%q) = %q, want %q", tc.q, got, tc.want)
		}
	}

	naming := store.DefaultWorkspaceSnapshot().Naming
	if naming.SeriesFolderFormat != "{Title Initial}/{Series Title}({Year})" {
		t.Fatalf("unexpected default SeriesFolderFormat: %s", naming.SeriesFolderFormat)
	}
	if naming.SeasonFolderFormat != "Season {season:00}" {
		t.Fatalf("unexpected default SeasonFolderFormat: %s", naming.SeasonFolderFormat)
	}
	if naming.StandardEpisodeFormat != "{Series Title}({Year}) - S{season:00}E{episode:00} - {Resolution}" ||
		naming.AnimeEpisodeFormat != "{Series Title}({Year}) - S{season:00}E{episode:00} - {Resolution}" ||
		naming.DailyEpisodeFormat != "{Series Title}({Year}) - S{season:00}E{episode:00} - {Resolution}" {
		t.Fatalf("unexpected default episode formats: %+v", naming)
	}

	pathCases := []struct {
		series model.Series
		ep     model.Episode
		qual   model.QualityTier
		src    string
		want   string
	}{
		{
			series: model.Series{Title: "深空轨道", Year: 2024, SeriesType: model.SeriesStandard, RootFolder: "/media/tv"},
			ep:     model.Episode{SeasonNumber: 1, EpisodeNumber: 1},
			qual:   model.QualityWEBDL1080p,
			src:    "Deep.Orbit.S01E01.1080p.mkv",
			want:   "/media/tv/S/深空轨道(2024)/Season 01/深空轨道(2024) - S01E01 - 1080P.mkv",
		},
		{
			series: model.Series{Title: "FX战士久留美", Year: 2026, SeriesType: model.SeriesAnime, RootFolder: "/media/anime"},
			ep:     model.Episode{SeasonNumber: 1, EpisodeNumber: 3},
			qual:   model.QualityBluray1080p,
			src:    "kurumi-03.mp4",
			want:   "/media/anime/F/FX战士久留美(2026)/Season 01/FX战士久留美(2026) - S01E03 - 1080P.mp4",
		},
		{
			series: model.Series{Title: "Deep Orbit", Year: 2025, SeriesType: model.SeriesDaily, RootFolder: "/media/tv"},
			ep:     model.Episode{SeasonNumber: 2, EpisodeNumber: 5},
			qual:   model.QualityWEBDL2160p,
			src:    "",
			want:   "/media/tv/D/Deep Orbit(2025)/Season 02/Deep Orbit(2025) - S02E05 - 2160P.mkv",
		},
		{
			series: model.Series{Title: "Fate/Zero", Year: 2011, SeriesType: model.SeriesAnime, RootFolder: "/media/anime"},
			ep:     model.Episode{SeasonNumber: 1, EpisodeNumber: 1},
			qual:   model.QualityWEBDL1080p,
			src:    "",
			want:   "/media/anime/F/Fate Zero(2011)/Season 01/Fate Zero(2011) - S01E01 - 1080P.mkv",
		},
		{
			series: model.Series{Title: "深空轨道", Year: 0, SeriesType: model.SeriesStandard, RootFolder: "/media/tv"},
			ep:     model.Episode{SeasonNumber: 1, EpisodeNumber: 1},
			qual:   model.QualityWEBDL1080p,
			src:    "",
			want:   "/media/tv/S/深空轨道/Season 01/深空轨道 - S01E01 - 1080P.mkv",
		},
	}
	for _, tc := range pathCases {
		_, _, got := BuildEpisodeFilePath(tc.series, tc.ep, tc.qual, "WEB", tc.src, naming)
		if got != tc.want {
			t.Fatalf("BuildEpisodeFilePath(%s) = %q, want %q", tc.series.Title, got, tc.want)
		}
	}
}

func TestNormalizeAndProbeIndexer(t *testing.T) {
	legacyScheme := "http" + "://"
	legacy := model.Indexer{
		ID:       "idx-legacy",
		Name:     "Prowlarr / Legacy",
		Protocol: "Torrent",
		URL:      legacyScheme + "prowlarr.local:9696/1/api",
		Priority: 15,
	}
	norm := NormalizeIndexer(legacy)
	if norm.Implementation != "Prowlarr" {
		t.Fatalf("expected Prowlarr implementation, got %s", norm.Implementation)
	}
	if norm.APIPath != "/api" || strings.HasSuffix(norm.URL, "/api") {
		t.Fatalf("expected clean base URL and /api path, got url=%s apiPath=%s", norm.URL, norm.APIPath)
	}
	if len(norm.Categories) == 0 || !norm.VerifySsl {
		t.Fatalf("expected migrated default categories and verifySsl=true")
	}

	// Fake .local domains must NOT return simulated green handshakes anymore
	norm.TimeoutSeconds = 5
	if okLocal, _, _, _, _ := TestIndexerConnectivity(norm); okLocal {
		t.Fatalf("expected unreachable .local host to fail real connectivity check")
	}

	noCats := norm
	noCats.Categories = []int{}
	noCats.AnimeCategories = []int{}
	if okEmpty, _, _, _, _ := TestIndexerConnectivity(noCats); okEmpty {
		t.Fatalf("expected connectivity validation failure when both TV and Anime categories are empty")
	}

	// Direct RSS / Nyaa URLs with query parameters must not be mangled with /api
	nyaaNorm := NormalizeIndexer(model.Indexer{
		ID:             "idx-nyaa",
		Name:           "Nyaa.si (RSS)",
		Implementation: "Nyaa",
		URL:            "https://nyaa.si/?page=rss",
	})
	if got := ResolveIndexerEndpointURL(nyaaNorm); got != "https://nyaa.si/?page=rss" {
		t.Fatalf("expected preserved Nyaa RSS URL, got %s", got)
	}

	// Legacy fake seed indexers must migrate automatically to real public indexers
	ws := model.WorkspaceSnapshot{
		Indexers: []model.Indexer{
			{ID: "idx-mteam", Name: "M-Team (PT)", URL: "https://api.m-team.local/torznab"},
			{ID: "idx-prowlarr-hd", Name: "Prowlarr / CHDBits", URL: legacyScheme + "prowlarr.local:9696/1/api"},
			{ID: "idx-nyaa", Name: "Nyaa Anime Indexer", URL: "https://nyaa.si/api/torznab"},
			{ID: "idx-nzbgeek", Name: "NZBGeek Usenet", URL: "https://api.nzbgeek.info"},
		},
	}
	if !MigrateLegacyFakeIndexers(&ws) {
		t.Fatalf("expected MigrateLegacyFakeIndexers to report migration")
	}
	if len(ws.Indexers) < 13 {
		t.Fatalf("expected at least 13 real indexers after migration, got %d", len(ws.Indexers))
	}
	for _, ix := range ws.Indexers {
		if strings.Contains(ix.URL, ".local") || strings.Contains(ix.URL, "nyaa.si/api/torznab") {
			t.Fatalf("unexpected legacy fake indexer remaining after migration: %+v", ix)
		}
		if ix.Status != "unverified" {
			t.Fatalf("expected migrated unprobed indexer %s to have status=unverified, got %s", ix.ID, ix.Status)
		}
	}

	// Intentionally emptied indexer list must NEVER be forcibly refilled
	emptyWS := model.WorkspaceSnapshot{Indexers: []model.Indexer{}}
	MigrateLegacyFakeIndexers(&emptyWS)
	if len(emptyWS.Indexers) != 0 {
		t.Fatalf("expected empty indexer list to stay empty without forced refill, got %d", len(emptyWS.Indexers))
	}
}

func TestNoForcedRefillAndUnprobedOnlineSanitizationOnStartup(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatalf("open store failed: %v", err)
	}
	defer func() { _ = st.Close() }()

	schemeS := "https" + "://"
	loaded, err := st.Load()
	if err != nil {
		t.Fatalf("load failed: %v", err)
	}
	loaded.Workspace.Indexers = []model.Indexer{
		{
			ID:             "idx-fake-online",
			Name:           "Legacy Unprobed Online",
			Implementation: "Mikan",
			Protocol:       "Torrent",
			URL:            schemeS + "mikanani.me/RSS/Classic",
			Status:         "online",
		},
		{
			ID:             "idx-probed-online",
			Name:           "Verified Online",
			Implementation: "Torznab",
			Protocol:       "Torrent",
			URL:            schemeS + "feed.animetosho.org",
			APIPath:        "/api",
			Status:         "online",
			LatencyMs:      84,
			LastCheckedAt:  "2026-12-09 10:00",
			LastMessage:    "Torznab 真实握手成功",
		},
	}
	if err := st.Save(loaded); err != nil {
		t.Fatalf("save state failed: %v", err)
	}

	svc, err := NewService(st, nil)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	boot := svc.GetBootstrapPayload()
	if len(boot.Workspace.Indexers) != 2 {
		t.Fatalf("expected 2 indexers without forced refill, got %d", len(boot.Workspace.Indexers))
	}
	for _, ix := range boot.Workspace.Indexers {
		if ix.ID == "idx-fake-online" && ix.Status != "unverified" {
			t.Fatalf("expected unprobed fake online indexer sanitized to unverified, got %s", ix.Status)
		}
		if ix.ID == "idx-probed-online" && ix.Status != "online" {
			t.Fatalf("expected verified online indexer to stay online, got %s", ix.Status)
		}
	}

	for _, ix := range boot.Workspace.Indexers {
		if err := svc.DeleteIndexer(ix.ID); err != nil {
			t.Fatalf("delete indexer %s failed: %v", ix.ID, err)
		}
	}
	svcRestarted, err := NewService(st, nil)
	if err != nil {
		t.Fatalf("restart NewService failed: %v", err)
	}
	if got := len(svcRestarted.GetBootstrapPayload().Workspace.Indexers); got != 0 {
		t.Fatalf("expected 0 indexers after user deleted all and restarted, got %d", got)
	}
}

func TestMovieAndMangaNamingAndParsing(t *testing.T) {
	naming, _ := NormalizeNamingConfig(model.MediaNamingConfig{
		RenameEpisodes:           true,
		ReplaceIllegalCharacters: true,
	}, false)

	// 1. Movie flat folder & filename
	movie := model.Series{
		Title:         "沙丘2",
		OriginalTitle: "Dune: Part Two",
		Year:          2024,
		MediaType:     "movie",
		SeriesType:    model.SeriesStandard,
		RootFolder:    "/media/movies",
		Seasons: []model.Season{
			{
				SeasonNumber: 1,
				Episodes: []model.Episode{
					{ID: "ep-m1", SeasonNumber: 1, EpisodeNumber: 1, Title: "沙丘2 (正片)"},
				},
			},
		},
	}
	folder, fileName, fullPath := BuildEpisodeFilePathWithExt(
		movie,
		movie.Seasons[0].Episodes[0],
		model.QualityWEBDL2160p,
		"WEB",
		"/media/movies/dune.mkv",
		"",
		naming,
	)
	if folder != "/media/movies/S/沙丘2(2024)" {
		t.Fatalf("unexpected movie folder: %q", folder)
	}
	if fileName != "沙丘2(2024) - 2160P.mkv" {
		t.Fatalf("unexpected movie filename: %q", fileName)
	}
	if fullPath != "/media/movies/S/沙丘2(2024)/沙丘2(2024) - 2160P.mkv" {
		t.Fatalf("unexpected movie fullPath: %q", fullPath)
	}

	// 2. Manga flat folder, default .cbz ext, custom {Author} template & .pdf preservation
	manga := model.Series{
		Title:         "迷宫饭",
		OriginalTitle: "ダンジョン飯",
		Year:          2014,
		MediaType:     "manga",
		SeriesType:    model.SeriesManga,
		Authors:       []string{"九井谅子"},
		RootFolder:    "/media/manga",
		Seasons: []model.Season{
			{
				SeasonNumber: 2,
				Episodes: []model.Episode{
					{ID: "ep-c1", SeasonNumber: 2, EpisodeNumber: 15, Title: "第 15 话"},
				},
			},
			{
				SeasonNumber: 3,
				Episodes: []model.Episode{
					{ID: "ep-c2", SeasonNumber: 3, EpisodeNumber: 1, Title: "第 1 话"},
				},
			},
		},
	}
	mFolder, mFile, mFull := BuildEpisodeFilePathWithExt(
		manga,
		manga.Seasons[0].Episodes[0],
		model.QualityWEBDL1080p,
		"",
		"",
		"",
		naming,
	)
	if mFolder != "/media/manga/M/迷宫饭(2014)" || mFile != "迷宫饭 - Vol.02 Ch.015.cbz" || mFull != "/media/manga/M/迷宫饭(2014)/迷宫饭 - Vol.02 Ch.015.cbz" {
		t.Fatalf("unexpected manga default path: folder=%q file=%q full=%q", mFolder, mFile, mFull)
	}

	authorNaming := naming
	authorNaming.MangaFolderFormat = "{Author}/{Series Title}"
	_, mPdfFile, mPdfFull := BuildEpisodeFilePathWithExt(
		manga,
		manga.Seasons[0].Episodes[0],
		model.QualityWEBDL1080p,
		"",
		"raw_chapter.pdf",
		"",
		authorNaming,
	)
	if mPdfFile != "迷宫饭 - Vol.02 Ch.015.pdf" || mPdfFull != "/media/manga/九井谅子/迷宫饭/迷宫饭 - Vol.02 Ch.015.pdf" {
		t.Fatalf("unexpected manga custom author/.pdf path: file=%q full=%q", mPdfFile, mPdfFull)
	}

	// 3. Comic extension checks
	if !IsMediaComicFile("Vol.02 Ch.015.cbz") || !IsMediaComicFile("book.pdf") || IsMediaComicFile("ep01.mkv") {
		t.Fatalf("unexpected IsMediaComicFile classification")
	}

	// 4. Parsing movie .mkv and manga .cbz filenames
	if sn, en, ok := ParseVideoFilenameEpisode("/media/movies/S/沙丘2(2024)/Dune.Part.Two.2024.2160p.mkv", movie, true); !ok || sn != 1 || en != 1 {
		t.Fatalf("expected movie .mkv parsed as S1E1, got ok=%v S%dE%d", ok, sn, en)
	}
	mangaCases := []struct {
		path    string
		wantVol int
		wantCh  int
	}{
		{"/media/manga/迷宫饭/迷宫饭 - Vol.02 Ch.015.cbz", 2, 15},
		{"/media/manga/迷宫饭/迷宫饭 第2卷 第15话.cbz", 2, 15},
		{"/media/manga/迷宫饭/迷宫饭 Vol.03.cbz", 3, 1},
	}
	for _, tc := range mangaCases {
		sn, en, ok := ParseVideoFilenameEpisode(tc.path, manga, true)
		if !ok || sn != tc.wantVol || en != tc.wantCh {
			t.Fatalf("ParseVideoFilenameEpisode(%q) = (ok=%v S%dE%d), want (true S%dE%d)", tc.path, ok, sn, en, tc.wantVol, tc.wantCh)
		}
	}
}

func TestComicInfoAndExportMetadataFiles(t *testing.T) {
	tmpDir := t.TempDir()

	// 1. Embedded ComicInfo.xml inside .cbz
	cbzPath := filepath.Join(tmpDir, "迷宫饭 Vol.02 Ch.015.cbz")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	fw, err := zw.Create("ComicInfo.xml")
	if err != nil {
		t.Fatalf("create zip entry failed: %v", err)
	}
	_, _ = fw.Write([]byte(`<ComicInfo><Series>迷宫饭</Series><Volume>2</Volume><Number>15</Number><Web>https://bgm.tv/subject/127700</Web></ComicInfo>`))
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip failed: %v", err)
	}
	if err := os.WriteFile(cbzPath, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write cbz failed: %v", err)
	}
	hint, bgmID, _, _ := ExtractComicInfoHint(cbzPath, tmpDir)
	if bgmID != 127700 {
		t.Fatalf("expected bangumiID=127700 from embedded ComicInfo.xml, got %d (hint=%q)", bgmID, hint)
	}
	for _, needle := range []string{"series=迷宫饭", "vol=2", "ch=15"} {
		if !strings.Contains(hint, needle) {
			t.Fatalf("expected hint %q to contain %q", hint, needle)
		}
	}

	// 2. Sidecar ComicInfo.xml next to .pdf
	sidecarDir := filepath.Join(tmpDir, "sidecar")
	if err := os.MkdirAll(sidecarDir, 0o755); err != nil {
		t.Fatalf("mkdir sidecar failed: %v", err)
	}
	pdfPath := filepath.Join(sidecarDir, "ch01.pdf")
	if err := os.WriteFile(pdfPath, []byte("pdf"), 0o644); err != nil {
		t.Fatalf("write pdf failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sidecarDir, "ComicInfo.xml"), []byte(`<ComicInfo><Series>Delicious in Dungeon</Series><Web>https://anilist.co/manga/86082</Web></ComicInfo>`), 0o644); err != nil {
		t.Fatalf("write sidecar ComicInfo.xml failed: %v", err)
	}
	_, _, alID, _ := ExtractComicInfoHint(pdfPath, tmpDir)
	if alID != 86082 {
		t.Fatalf("expected anilistID=86082 from sidecar ComicInfo.xml, got %d", alID)
	}

	// 3. Generators produce expected XML/JSON tags
	movieSer := model.Series{
		Title:          "沙丘2",
		OriginalTitle:  "Dune: Part Two",
		Year:           2024,
		MediaType:      "movie",
		RootFolder:     filepath.Join(tmpDir, "movies"),
		Tagline:        "Long live the fighters.",
		Certification:  "PG-13",
		CollectionName: "Dune Collection",
		ImdbRating:     8.5,
		ImdbID:         "tt15239678",
		TmdbID:         693134,
		Writers:        []string{"Jon Spaihts"},
	}
	movieNFO := string(GenerateMovieNFO(movieSer))
	for _, needle := range []string{"<movie>", "<tagline>Long live the fighters.</tagline>", "<mpaa>PG-13</mpaa>", "<set>", "<name>Dune Collection</name>", "<imdbrating>8.5</imdbrating>", "<credits>Jon Spaihts</credits>"} {
		if !strings.Contains(movieNFO, needle) {
			t.Fatalf("movie.nfo missing %q:\n%s", needle, movieNFO)
		}
	}

	mangaSer := model.Series{
		Title:         "迷宫饭",
		OriginalTitle: "ダンジョン飯",
		Year:          2014,
		MediaType:     "manga",
		SeriesType:    model.SeriesManga,
		RootFolder:    filepath.Join(tmpDir, "manga"),
		BangumiID:     127700,
		Authors:       []string{"九井谅子"},
		Publisher:     "KADOKAWA",
		VolumesCount:  14,
		ChaptersCount: 97,
	}
	comicXML := string(GenerateComicInfoXML(mangaSer))
	if !strings.Contains(comicXML, "<ComicInfo>") || !strings.Contains(comicXML, "https://bgm.tv/subject/127700") {
		t.Fatalf("unexpected ComicInfo.xml:\n%s", comicXML)
	}
	seriesJSON := string(GenerateMangaSeriesJSON(mangaSer))
	if !strings.Contains(seriesJSON, `"type": "comicSeries"`) || !strings.Contains(seriesJSON, `"bangumi_id": 127700`) {
		t.Fatalf("unexpected series.json:\n%s", seriesJSON)
	}

	tvSer := model.Series{
		Title:      "辐射",
		Year:       2024,
		MediaType:  "tv",
		SeriesType: model.SeriesStandard,
		RootFolder: filepath.Join(tmpDir, "tv"),
		TmdbID:     106379,
	}
	tvNFO := string(GenerateTVShowNFO(tvSer))
	if !strings.Contains(tvNFO, "<tvshow>") || !strings.Contains(tvNFO, "<tmdbid>106379</tmdbid>") {
		t.Fatalf("unexpected tvshow.nfo:\n%s", tvNFO)
	}

	// 4. writeSeriesMetadataFiles writes files into existing temp root directories
	naming, _ := NormalizeNamingConfig(model.MediaNamingConfig{RenameEpisodes: true, ReplaceIllegalCharacters: true}, false)
	for _, tc := range []struct {
		ser       model.Series
		wantFiles []string
	}{
		{movieSer, []string{"movie.nfo"}},
		{mangaSer, []string{"ComicInfo.xml", "series.json"}},
		{tvSer, []string{"tvshow.nfo"}},
	} {
		if err := os.MkdirAll(tc.ser.RootFolder, 0o755); err != nil {
			t.Fatalf("mkdir %s failed: %v", tc.ser.RootFolder, err)
		}
		dir, written, err := writeSeriesMetadataFiles(tc.ser, naming, true)
		if err != nil {
			t.Fatalf("writeSeriesMetadataFiles(%s) failed: %v", tc.ser.Title, err)
		}
		if len(written) != len(tc.wantFiles) {
			t.Fatalf("writeSeriesMetadataFiles(%s) wrote %v, want %v", tc.ser.Title, written, tc.wantFiles)
		}
		for _, wf := range tc.wantFiles {
			info, sErr := os.Stat(filepath.Join(dir, wf))
			if sErr != nil || info.Size() == 0 {
				t.Fatalf("expected non-empty %s in %s (err=%v)", wf, dir, sErr)
			}
		}
	}
}
