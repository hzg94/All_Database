package engine

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"jumai/internal/indexer"
	"jumai/internal/model"
	"jumai/internal/security"
)

var (
	reSxxExx         = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])s(\d{1,2})[\s._-]*e(\d{1,3})(?:v\d+)?(?:[^a-z0-9]|$)`)
	reNxNN           = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(\d{1,2})x(\d{2,3})(?:[^a-z0-9]|$)`)
	reChineseSE      = regexp.MustCompile(`第\s*(\d{1,2})\s*季[\s._-]*第\s*(\d{1,3})\s*[集话話期]`)
	reSeasonFolder   = regexp.MustCompile(`(?i)(?:season[\s._-]*(\d{1,2})|^s(\d{1,2})$|第\s*(\d{1,2})\s*季)`)
	reExplicitEp     = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:ep?[\s._-]*(\d{1,3})|第\s*(\d{1,3})\s*[集话話期])(?:v\d+)?(?:[^a-z0-9]|$)`)
	reAnimeDashEp    = regexp.MustCompile(`(?:-\s*|\[)(\d{2,3})(?:v\d+)?(?:\s*[\[\(]|\s+-|\])`)
	reComicVolChap   = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:vol\.?|v)\s*(\d{1,3})[\s._-]*(?:ch\.?|chapter|c)\s*(\d{1,4})(?:[^a-z0-9]|$)`)
	reComicChineseVC = regexp.MustCompile(`第\s*(\d{1,3})\s*卷[\s._-]*第\s*(\d{1,4})\s*[话話回章]`)
	reComicVolOnly   = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:vol\.?|v)\s*(\d{1,3})(?:[^a-z0-9]|$)|第\s*(\d{1,3})\s*卷`)
	reComicChapOnly  = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:ch\.?|chapter|c)\s*(\d{1,4})(?:[^a-z0-9]|$)|第\s*(\d{1,4})\s*[话話回章]`)
	reAirDateToken   = regexp.MustCompile(`(20\d{2})[-._](0[1-9]|1[0-2])[-._](0[1-9]|[12]\d|3[01])`)
	reSkipSampleFile = regexp.MustCompile(`(?i)(?:^|[\s._\-\[\(])(sample|trailer|pv\d*|ncop\d*|nced\d*|cm\d*|menu)(?:$|[\s._\-\]\)])`)
	reTokenSplit     = regexp.MustCompile(`[^\p{L}\p{N}]+`)
)

var recognizedSidecarExts = map[string]bool{
	".srt": true,
	".ass": true,
	".ssa": true,
	".vtt": true,
	".sub": true,
	".idx": true,
	".sup": true,
	".nfo": true,
	".smi": true,
	".lrc": true,
	".xml": true,
}

const (
	legacyDefaultSeriesFolderFormat    = "{Series Title}"
	legacyDefaultStandardEpisodeFormat = "{Series Title} - S{season:00}E{episode:00} - {Episode Title} [{Quality Full}][{Release Group}]"
	legacyDefaultAnimeEpisodeFormat    = "[{Release Group}] {Series Title} - {episode:00} [{Quality Full}]"
	legacyDefaultDailyEpisodeFormat    = "{Series Title} - {Air-Date} - {Episode Title} [{Quality Full}]"
	legacyDefaultSeasonFolderFormat    = "Season {season:00}"
)

func isLegacyDefaultNaming(cfg model.MediaNamingConfig) bool {
	return strings.TrimSpace(cfg.SeriesFolderFormat) == legacyDefaultSeriesFolderFormat &&
		strings.TrimSpace(cfg.StandardEpisodeFormat) == legacyDefaultStandardEpisodeFormat &&
		strings.TrimSpace(cfg.AnimeEpisodeFormat) == legacyDefaultAnimeEpisodeFormat &&
		strings.TrimSpace(cfg.DailyEpisodeFormat) == legacyDefaultDailyEpisodeFormat &&
		strings.TrimSpace(cfg.SeasonFolderFormat) == legacyDefaultSeasonFolderFormat
}

// NormalizeNamingConfig ensures required templates are populated and migrates legacy configs cleanly.
func NormalizeNamingConfig(cfg model.MediaNamingConfig, isStartupMigration bool) (model.MediaNamingConfig, bool) {
	changed := false

	if isStartupMigration && isLegacyDefaultNaming(cfg) {
		cfg.SeriesFolderFormat = model.DefaultSeriesFolderFormat
		cfg.StandardEpisodeFormat = model.DefaultEpisodeFormat
		cfg.AnimeEpisodeFormat = model.DefaultEpisodeFormat
		cfg.DailyEpisodeFormat = model.DefaultEpisodeFormat
		cfg.SeasonFolderFormat = model.DefaultSeasonFolderFormat
		if strings.TrimSpace(cfg.MovieFolderFormat) == "" {
			cfg.MovieFolderFormat = model.DefaultMovieFolderFormat
		}
		if strings.TrimSpace(cfg.MovieFileFormat) == "" {
			cfg.MovieFileFormat = model.DefaultMovieFileFormat
		}
		if strings.TrimSpace(cfg.MangaFolderFormat) == "" {
			cfg.MangaFolderFormat = model.DefaultMangaFolderFormat
		}
		if strings.TrimSpace(cfg.MangaChapterFormat) == "" {
			cfg.MangaChapterFormat = model.DefaultMangaChapterFormat
		}
		cfg.CleanMaxDepth = NormalizeFolderCleanMaxDepth(cfg.CleanMaxDepth)
		if arch, err := NormalizeFolderCleanArchiveDir(cfg.CleanArchiveDir); err == nil {
			cfg.CleanArchiveDir = arch
		} else {
			cfg.CleanArchiveDir = model.DefaultFolderCleanArchiveDir
		}
		return cfg, true
	}

	if strings.TrimSpace(cfg.StandardEpisodeFormat) == "" {
		cfg.StandardEpisodeFormat = model.DefaultEpisodeFormat
		changed = true
	}
	if strings.TrimSpace(cfg.AnimeEpisodeFormat) == "" {
		cfg.AnimeEpisodeFormat = model.DefaultEpisodeFormat
		changed = true
	}
	if strings.TrimSpace(cfg.DailyEpisodeFormat) == "" {
		cfg.DailyEpisodeFormat = model.DefaultEpisodeFormat
		changed = true
	}
	if strings.TrimSpace(cfg.SeasonFolderFormat) == "" {
		cfg.SeasonFolderFormat = model.DefaultSeasonFolderFormat
		changed = true
	}
	if strings.TrimSpace(cfg.MovieFolderFormat) == "" {
		cfg.MovieFolderFormat = model.DefaultMovieFolderFormat
		changed = true
	}
	if strings.TrimSpace(cfg.MovieFileFormat) == "" {
		cfg.MovieFileFormat = model.DefaultMovieFileFormat
		changed = true
	}
	if strings.TrimSpace(cfg.MangaFolderFormat) == "" {
		cfg.MangaFolderFormat = model.DefaultMangaFolderFormat
		changed = true
	}
	if strings.TrimSpace(cfg.MangaChapterFormat) == "" {
		cfg.MangaChapterFormat = model.DefaultMangaChapterFormat
		changed = true
	}
	if strings.TrimSpace(cfg.SeriesFolderFormat) == "" {
		cfg.SeriesFolderFormat = model.DefaultSeriesFolderFormat
		changed = true
		if isStartupMigration && cfg.RenameEpisodes && !cfg.AutoRenameOnUpdate && !cfg.AutoRenameOnScan && !cfg.RenameSidecarFiles {
			cfg.AutoRenameOnUpdate = true
			cfg.AutoRenameOnScan = true
			cfg.RenameSidecarFiles = true
		}
	}

	normDepth := NormalizeFolderCleanMaxDepth(cfg.CleanMaxDepth)
	if cfg.CleanMaxDepth != normDepth {
		cfg.CleanMaxDepth = normDepth
		if !isStartupMigration {
			changed = true
		}
	}
	normArchive, archErr := NormalizeFolderCleanArchiveDir(cfg.CleanArchiveDir)
	if archErr != nil {
		normArchive = model.DefaultFolderCleanArchiveDir
	}
	if cfg.CleanArchiveDir != normArchive {
		cfg.CleanArchiveDir = normArchive
		if !isStartupMigration {
			changed = true
		}
	}

	return cfg, changed
}

func isSidecarCandidate(videoPath string, entryName string) (newSuffix string, ok bool) {
	videoBase := filepath.Base(videoPath)
	videoExt := filepath.Ext(videoBase)
	videoStem := strings.TrimSuffix(videoBase, videoExt)
	if videoStem == "" || entryName == videoBase {
		return "", false
	}

	if len(entryName) <= len(videoStem) {
		return "", false
	}
	if !strings.EqualFold(entryName[:len(videoStem)], videoStem) {
		return "", false
	}

	rest := entryName[len(videoStem):]
	if !strings.HasPrefix(rest, ".") && !strings.HasPrefix(rest, "_") && !strings.HasPrefix(rest, "-") {
		return "", false
	}

	sideExt := strings.ToLower(filepath.Ext(entryName))
	if !recognizedSidecarExts[sideExt] {
		return "", false
	}
	return rest, true
}

// FindSidecarFiles returns sorted sidecar filenames (e.g. subtitles, NFO) sharing the same stem in the video's directory.
func FindSidecarFiles(videoPath string) []string {
	dir := filepath.Dir(videoPath)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, de := range entries {
		if de.IsDir() {
			continue
		}
		if _, ok := isSidecarCandidate(videoPath, de.Name()); ok {
			out = append(out, de.Name())
		}
	}
	sort.Strings(out)
	return out
}

// MoveVideoAndSidecars moves a physical video file and (optionally) matching sidecar files to dstVideoPath.
func MoveVideoAndSidecars(srcVideoPath, dstVideoPath string, renameSidecars bool, stopRoot string) (physicalMoved bool, sidecarsMoved int, err error) {
	srcClean := filepath.Clean(srcVideoPath)
	dstClean := filepath.Clean(dstVideoPath)

	info, statErr := os.Stat(srcClean)
	if statErr != nil || info.IsDir() {
		// Virtual / non-local path: no physical disk file to move
		return false, 0, nil
	}

	// Collect sidecars before moving the primary video file
	type sidecarPlan struct {
		src string
		dst string
	}
	var plans []sidecarPlan
	if renameSidecars {
		srcDir := filepath.Dir(srcClean)
		dstDir := filepath.Dir(dstClean)
		dstStem := strings.TrimSuffix(filepath.Base(dstClean), filepath.Ext(dstClean))
		if entries, rErr := os.ReadDir(srcDir); rErr == nil {
			for _, de := range entries {
				if de.IsDir() {
					continue
				}
				if suffix, ok := isSidecarCandidate(srcClean, de.Name()); ok {
					plans = append(plans, sidecarPlan{
						src: filepath.Join(srcDir, de.Name()),
						dst: filepath.Join(dstDir, dstStem+suffix),
					})
				}
			}
		}
	}

	if err := moveSingleFileSafe(srcClean, dstClean); err != nil {
		return false, 0, err
	}

	for _, p := range plans {
		if mErr := moveSingleFileSafe(p.src, p.dst); mErr == nil {
			sidecarsMoved++
		}
	}

	if filepath.Dir(srcClean) != filepath.Dir(dstClean) && strings.TrimSpace(stopRoot) != "" {
		cleanupEmptyParentDirs(filepath.Dir(srcClean), stopRoot)
	}

	return true, sidecarsMoved, nil
}

func inferSeasonFromDir(dirPath string) (int, bool) {
	base := filepath.Base(dirPath)
	if strings.EqualFold(base, "Specials") || base == "特别篇" || base == "SP" {
		return 0, true
	}
	if m := reSeasonFolder.FindStringSubmatch(base); len(m) == 4 {
		for _, g := range m[1:] {
			if g != "" {
				if n, err := strconv.Atoi(g); err == nil {
					return n, true
				}
			}
		}
	}
	return 0, false
}

func filenameMatchesSeriesTitle(fileName string, series model.Series) bool {
	lower := strings.ToLower(fileName)
	for _, rawTitle := range []string{series.Title, series.OriginalTitle} {
		clean := strings.TrimSpace(rawTitle)
		if clean == "" {
			continue
		}
		// CJK match
		hasHan := false
		var hanRunes []rune
		for _, r := range clean {
			if unicode.Is(unicode.Han, r) {
				hasHan = true
				hanRunes = append(hanRunes, r)
			} else if unicode.IsDigit(r) {
				hanRunes = append(hanRunes, r)
			}
		}
		if hasHan {
			if len(hanRunes) >= 2 && strings.Contains(lower, strings.ToLower(string(hanRunes))) {
				return true
			}
			continue
		}
		// Latin token match
		parts := reTokenSplit.Split(strings.ToLower(clean), -1)
		var tokens []string
		for _, p := range parts {
			if p == "" || p == "the" || p == "a" || p == "an" || p == "of" {
				continue
			}
			tokens = append(tokens, p)
		}
		if len(tokens) == 0 {
			continue
		}
		hit := 0
		for _, tok := range tokens {
			if strings.Contains(lower, tok) {
				hit++
			}
		}
		if hit == len(tokens) || (len(tokens) >= 3 && hit >= len(tokens)-1) {
			return true
		}
	}
	return false
}

// ParseVideoFilenameEpisode matches a video file path on disk to an episode of the given series.
func ParseVideoFilenameEpisode(videoPath string, series model.Series, insideSeriesDir bool) (seasonNum int, epNum int, matched bool) {
	base := filepath.Base(videoPath)
	if strings.HasPrefix(base, ".") || strings.HasPrefix(base, "._") {
		return 0, 0, false
	}
	ext := strings.ToLower(filepath.Ext(base))
	if !IsMediaFileExt(ext) {
		return 0, 0, false
	}
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if reSkipSampleFile.MatchString(stem) {
		return 0, 0, false
	}

	// If scanning directly inside a shared RootFolder (not a dedicated series subdirectory), require series title match
	if !insideSeriesDir && !filenameMatchesSeriesTitle(stem, series) {
		return 0, 0, false
	}

	isMovie := strings.EqualFold(strings.TrimSpace(series.MediaType), "movie")
	if isMovie {
		if IsMediaVideoExt(ext) && hasEpisodeInSeries(series, 1, 1) {
			return 1, 1, true
		}
		return 0, 0, false
	}

	isManga := strings.EqualFold(strings.TrimSpace(series.MediaType), "manga") || series.SeriesType == model.SeriesManga
	if isManga && IsMediaComicExt(ext) {
		if m := reComicVolChap.FindStringSubmatch(stem); len(m) == 3 {
			vn, _ := strconv.Atoi(m[1])
			cn, _ := strconv.Atoi(m[2])
			if hasEpisodeInSeries(series, vn, cn) {
				return vn, cn, true
			}
			if hasEpisodeInSeries(series, 1, cn) {
				return 1, cn, true
			}
		}
		if m := reComicChineseVC.FindStringSubmatch(stem); len(m) == 3 {
			vn, _ := strconv.Atoi(m[1])
			cn, _ := strconv.Atoi(m[2])
			if hasEpisodeInSeries(series, vn, cn) {
				return vn, cn, true
			}
			if hasEpisodeInSeries(series, 1, cn) {
				return 1, cn, true
			}
		}
		if m := reComicChapOnly.FindStringSubmatch(stem); len(m) == 3 {
			raw := m[1]
			if raw == "" {
				raw = m[2]
			}
			if cn, err := strconv.Atoi(raw); err == nil && cn > 0 {
				if hasEpisodeInSeries(series, 1, cn) {
					return 1, cn, true
				}
				for _, sea := range series.Seasons {
					if hasEpisodeInSeries(series, sea.SeasonNumber, cn) {
						return sea.SeasonNumber, cn, true
					}
				}
			}
		}
		if m := reComicVolOnly.FindStringSubmatch(stem); len(m) == 3 {
			raw := m[1]
			if raw == "" {
				raw = m[2]
			}
			if vn, err := strconv.Atoi(raw); err == nil && vn > 0 {
				if hasEpisodeInSeries(series, vn, 1) {
					return vn, 1, true
				}
				if hasEpisodeInSeries(series, 1, vn) {
					return 1, vn, true
				}
			}
		}
		if matches := reAnimeDashEp.FindAllStringSubmatch(stem, -1); len(matches) > 0 {
			for _, m := range matches {
				if cn, err := strconv.Atoi(m[1]); err == nil && cn > 0 && hasEpisodeInSeries(series, 1, cn) {
					return 1, cn, true
				}
			}
		}
		return 0, 0, false
	}

	// 1. S01E02 / s1e2 / S01.E02
	if m := reSxxExx.FindStringSubmatch(stem); len(m) == 3 {
		sn, _ := strconv.Atoi(m[1])
		en, _ := strconv.Atoi(m[2])
		if hasEpisodeInSeries(series, sn, en) {
			return sn, en, true
		}
	}

	// 2. 1x02 / 01x02
	if m := reNxNN.FindStringSubmatch(stem); len(m) == 3 {
		sn, _ := strconv.Atoi(m[1])
		en, _ := strconv.Atoi(m[2])
		if hasEpisodeInSeries(series, sn, en) {
			return sn, en, true
		}
	}

	// 3. 第1季第2集
	if m := reChineseSE.FindStringSubmatch(stem); len(m) == 3 {
		sn, _ := strconv.Atoi(m[1])
		en, _ := strconv.Atoi(m[2])
		if hasEpisodeInSeries(series, sn, en) {
			return sn, en, true
		}
	}

	// 4. AirDate matching (Daily shows or date-named releases like 2026.12.04)
	if m := reAirDateToken.FindStringSubmatch(stem); len(m) == 4 {
		isoDate := fmt.Sprintf("%s-%s-%s", m[1], m[2], m[3])
		for _, sea := range series.Seasons {
			for _, ep := range sea.Episodes {
				if ep.AirDate == isoDate {
					return sea.SeasonNumber, ep.EpisodeNumber, true
				}
			}
		}
	}

	// Determine default season context from parent directory or single-season series
	defaultSeason := 1
	if dirSeason, ok := inferSeasonFromDir(filepath.Dir(videoPath)); ok {
		defaultSeason = dirSeason
	} else if len(series.Seasons) == 1 {
		defaultSeason = series.Seasons[0].SeasonNumber
	}

	// 5. Explicit EP02 / E02 / 第02集 / 第2话
	if m := reExplicitEp.FindStringSubmatch(stem); len(m) == 3 {
		rawEp := m[1]
		if rawEp == "" {
			rawEp = m[2]
		}
		if en, err := strconv.Atoi(rawEp); err == nil {
			if hasEpisodeInSeries(series, defaultSeason, en) {
				return defaultSeason, en, true
			}
		}
	}

	// 6. Anime style "- 02 [1080p]" or "[02]"
	if matches := reAnimeDashEp.FindAllStringSubmatch(stem, -1); len(matches) > 0 {
		for _, m := range matches {
			en, err := strconv.Atoi(m[1])
			if err != nil {
				continue
			}
			// Guard against resolution/codec numbers like 264, 265, 480, 720
			if en == 264 || en == 265 || en == 480 || en == 720 {
				continue
			}
			if hasEpisodeInSeries(series, defaultSeason, en) {
				return defaultSeason, en, true
			}
		}
	}

	return 0, 0, false
}

func hasEpisodeInSeries(series model.Series, seasonNum, epNum int) bool {
	for _, sea := range series.Seasons {
		if sea.SeasonNumber != seasonNum {
			continue
		}
		for _, ep := range sea.Episodes {
			if ep.EpisodeNumber == epNum {
				return true
			}
		}
	}
	return false
}

func candidateSeriesScanDirs(series model.Series, naming model.MediaNamingConfig) []struct {
	dir             string
	insideSeriesDir bool
} {
	root := strings.TrimSpace(series.RootFolder)
	if root == "" {
		return nil
	}
	cleanRoot := filepath.Clean(root)
	info, err := os.Stat(cleanRoot)
	if err != nil || !info.IsDir() {
		return nil
	}

	seen := make(map[string]bool)
	var out []struct {
		dir             string
		insideSeriesDir bool
	}

	addDir := func(p string, inside bool) {
		cp := filepath.Clean(p)
		if seen[cp] {
			return
		}
		if st, sErr := os.Stat(cp); sErr == nil && st.IsDir() {
			seen[cp] = true
			out = append(out, struct {
				dir             string
				insideSeriesDir bool
			}{dir: cp, insideSeriesDir: inside})
		}
	}

	formattedDir := FormatSeriesFolder(naming.SeriesFolderFormat, series, naming.ReplaceIllegalCharacters)
	addDir(filepath.Join(cleanRoot, formattedDir), true)
	if strings.EqualFold(strings.TrimSpace(series.MediaType), "movie") && strings.TrimSpace(naming.MovieFolderFormat) != "" {
		addDir(filepath.Join(cleanRoot, FormatSeriesFolder(naming.MovieFolderFormat, series, naming.ReplaceIllegalCharacters)), true)
	}
	if (strings.EqualFold(strings.TrimSpace(series.MediaType), "manga") || series.SeriesType == model.SeriesManga) && strings.TrimSpace(naming.MangaFolderFormat) != "" {
		addDir(filepath.Join(cleanRoot, FormatSeriesFolder(naming.MangaFolderFormat, series, naming.ReplaceIllegalCharacters)), true)
	}
	addDir(filepath.Join(cleanRoot, series.Title), true)
	titleInitial := TitleInitial(series.Title)
	addDir(filepath.Join(cleanRoot, titleInitial, series.Title), true)
	if series.Year > 0 {
		addDir(filepath.Join(cleanRoot, fmt.Sprintf("%s (%d)", series.Title, series.Year)), true)
		addDir(filepath.Join(cleanRoot, fmt.Sprintf("%s(%d)", series.Title, series.Year)), true)
		addDir(filepath.Join(cleanRoot, titleInitial, fmt.Sprintf("%s (%d)", series.Title, series.Year)), true)
		addDir(filepath.Join(cleanRoot, titleInitial, fmt.Sprintf("%s(%d)", series.Title, series.Year)), true)
	}
	if orig := strings.TrimSpace(series.OriginalTitle); orig != "" {
		origInitial := TitleInitial(orig)
		addDir(filepath.Join(cleanRoot, orig), true)
		addDir(filepath.Join(cleanRoot, origInitial, orig), true)
		if series.Year > 0 {
			addDir(filepath.Join(cleanRoot, fmt.Sprintf("%s (%d)", orig, series.Year)), true)
			addDir(filepath.Join(cleanRoot, fmt.Sprintf("%s(%d)", orig, series.Year)), true)
			addDir(filepath.Join(cleanRoot, origInitial, fmt.Sprintf("%s (%d)", orig, series.Year)), true)
			addDir(filepath.Join(cleanRoot, origInitial, fmt.Sprintf("%s(%d)", orig, series.Year)), true)
		}
	}

	// Also check matching subdirectories in cleanRoot (e.g. "Deep.Orbit.S01.1080p") or inside 1-letter initial directories ("S/...")
	if entries, rErr := os.ReadDir(cleanRoot); rErr == nil {
		for _, de := range entries {
			if !de.IsDir() || strings.HasPrefix(de.Name(), ".") {
				continue
			}
			subPath := filepath.Join(cleanRoot, de.Name())
			if !seen[subPath] && filenameMatchesSeriesTitle(de.Name(), series) {
				addDir(subPath, true)
			}
			if len([]rune(de.Name())) == 1 {
				if subEntries, sErr := os.ReadDir(subPath); sErr == nil {
					for _, subDe := range subEntries {
						if !subDe.IsDir() || strings.HasPrefix(subDe.Name(), ".") {
							continue
						}
						nestedPath := filepath.Join(subPath, subDe.Name())
						if !seen[nestedPath] && filenameMatchesSeriesTitle(subDe.Name(), series) {
							addDir(nestedPath, true)
						}
					}
				}
			}
		}
	}

	// Finally scan top-level files directly placed in cleanRoot (with strict series title matching)
	addDir(cleanRoot, false)
	return out
}

func makeDiskPreviewID(seriesID, episodeID, diskPath string) string {
	sum := sha1.Sum([]byte(seriesID + "|" + episodeID + "|" + diskPath))
	return "disk-" + hex.EncodeToString(sum[:6])
}

func (s *Service) buildRenamePreviewsLocked(
	seriesIDSet map[string]bool,
	seasonFilter *int,
	scanDisk bool,
	forceTemplate bool,
) []model.RenamePreviewItem {
	naming, _ := NormalizeNamingConfig(s.state.Workspace.Naming, false)
	evalNaming := naming
	if forceTemplate {
		evalNaming.RenameEpisodes = true
	}

	if !evalNaming.RenameEpisodes {
		return []model.RenamePreviewItem{}
	}

	items := make([]model.RenamePreviewItem, 0)
	mappedPaths := make(map[string]bool)
	plannedTargets := make(map[string]string) // targetPath -> itemID

	for _, ser := range s.state.Workspace.Series {
		for _, sea := range ser.Seasons {
			for _, ep := range sea.Episodes {
				if ep.FilePath != "" {
					mappedPaths[filepath.Clean(ep.FilePath)] = true
				}
			}
		}
	}

	for _, ser := range s.state.Workspace.Series {
		if len(seriesIDSet) > 0 && !seriesIDSet[ser.ID] {
			continue
		}

		// 1. Check already-imported episodes in library whose FilePath diverges from current naming template
		for _, sea := range ser.Seasons {
			if seasonFilter != nil && sea.SeasonNumber != *seasonFilter {
				continue
			}
			for _, ep := range sea.Episodes {
				if ep.Status != model.EpisodeDownloaded && strings.TrimSpace(ep.FilePath) == "" {
					continue
				}
				if !forceTemplate && ep.ManualInPlace {
					continue
				}
				qual := ep.Quality
				if qual == "" {
					qual = model.QualityWEBDL1080p
				}
				grp := strings.TrimSpace(ep.ReleaseGroup)
				if grp == "" {
					if ep.FilePath != "" {
						grp = indexer.ExtractReleaseGroup(filepath.Base(ep.FilePath))
					} else {
						grp = "WEB"
					}
				}

				_, _, expectedPath := BuildEpisodeFilePath(ser, ep, qual, grp, "", evalNaming)
				curPath := strings.TrimSpace(ep.FilePath)
				if curPath == expectedPath {
					continue
				}

				existingExists := false
				var sidecars []string
				var sizeGB = ep.SizeGB
				if curPath != "" {
					if st, err := os.Stat(curPath); err == nil && !st.IsDir() {
						existingExists = true
						if sizeGB <= 0 {
							sizeGB = indexer.BytesToGB(st.Size())
						}
						if naming.RenameSidecarFiles {
							sidecars = FindSidecarFiles(curPath)
						}
					}
				}

				conflict := ""
				if prevID, dup := plannedTargets[expectedPath]; dup && prevID != ep.ID {
					conflict = "与本次重命名队列中另一分集目标路径冲突"
				} else if dstInfo, dErr := os.Stat(expectedPath); dErr == nil {
					if !existingExists {
						conflict = "目标磁盘路径已存在同名文件"
					} else if srcInfo, sErr := os.Stat(curPath); sErr == nil && !os.SameFile(srcInfo, dstInfo) {
						conflict = "目标磁盘路径已存在其他文件，为防覆盖将跳过物理移动"
					}
				}
				plannedTargets[expectedPath] = ep.ID

				displayOld := curPath
				if displayOld == "" {
					displayOld = "（尚未生成标准路径记录）"
				}

				items = append(items, model.RenamePreviewItem{
					ID:             ep.ID,
					SeriesID:       ser.ID,
					SeriesTitle:    ser.Title,
					SeasonNumber:   ep.SeasonNumber,
					EpisodeNumber:  ep.EpisodeNumber,
					EpisodeID:      ep.ID,
					EpisodeTitle:   ep.Title,
					Quality:        qual,
					ReleaseGroup:   grp,
					SizeGB:         sizeGB,
					Source:         "library",
					ExistingPath:   displayOld,
					NewPath:        expectedPath,
					ExistingExists: existingExists,
					SidecarFiles:   sidecars,
					Conflict:       conflict,
				})
			}
		}

		// 2. Scan local disk directories for unmapped video files belonging to this series
		if !scanDisk {
			continue
		}
		scanTargets := candidateSeriesScanDirs(ser, evalNaming)
		if len(scanTargets) == 0 {
			continue
		}

		// Track best candidate per episode on disk so we don't emit duplicate files for the same episode
		bestDiskPerEp := make(map[string]model.RenamePreviewItem)

		for _, target := range scanTargets {
			if !target.insideSeriesDir {
				// Top-level RootFolder: only inspect direct child files (avoid walking unrelated series folders)
				entries, rErr := os.ReadDir(target.dir)
				if rErr != nil {
					continue
				}
				for _, de := range entries {
					if de.IsDir() {
						continue
					}
					fullP := filepath.Clean(filepath.Join(target.dir, de.Name()))
					if mappedPaths[fullP] {
						continue
					}
					if cand, ok := s.evaluateUnmappedDiskFileLocked(ser, fullP, false, seasonFilter, evalNaming); ok {
						if prev, exists := bestDiskPerEp[cand.EpisodeID]; !exists || cand.SizeGB > prev.SizeGB {
							bestDiskPerEp[cand.EpisodeID] = cand
						}
					}
				}
				continue
			}

			// Dedicated series folder: walk up to depth 3
			baseDepth := strings.Count(target.dir, string(os.PathSeparator))
			_ = filepath.WalkDir(target.dir, func(p string, d os.DirEntry, wErr error) error {
				if wErr != nil {
					return nil
				}
				if d.IsDir() {
					if p != target.dir && strings.HasPrefix(d.Name(), ".") {
						return filepath.SkipDir
					}
					if strings.Count(p, string(os.PathSeparator))-baseDepth > 3 {
						return filepath.SkipDir
					}
					return nil
				}
				cleanP := filepath.Clean(p)
				if mappedPaths[cleanP] {
					return nil
				}
				if cand, ok := s.evaluateUnmappedDiskFileLocked(ser, cleanP, true, seasonFilter, evalNaming); ok {
					if prev, exists := bestDiskPerEp[cand.EpisodeID]; !exists || cand.SizeGB > prev.SizeGB {
						bestDiskPerEp[cand.EpisodeID] = cand
					}
				}
				return nil
			})
		}

		// Merge discovered disk items (skip if episode already had a physical existing library item queued unless episode was missing)
		epListOrder := make([]string, 0, len(bestDiskPerEp))
		for epID := range bestDiskPerEp {
			epListOrder = append(epListOrder, epID)
		}
		sort.Strings(epListOrder)

		for _, epID := range epListOrder {
			cand := bestDiskPerEp[epID]
			if prevOwner, dup := plannedTargets[cand.NewPath]; dup && prevOwner != cand.ID {
				cand.Conflict = "目标路径存在冲突文件"
			} else if dstInfo, dErr := os.Stat(cand.NewPath); dErr == nil {
				if srcInfo, sErr := os.Stat(cand.ExistingPath); sErr == nil && !os.SameFile(srcInfo, dstInfo) {
					cand.Conflict = "目标路径已存在其他物理文件"
				}
			}
			plannedTargets[cand.NewPath] = cand.ID
			items = append(items, cand)
		}
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].SeriesTitle != items[j].SeriesTitle {
			return items[i].SeriesTitle < items[j].SeriesTitle
		}
		if items[i].SeasonNumber != items[j].SeasonNumber {
			return items[i].SeasonNumber < items[j].SeasonNumber
		}
		if items[i].EpisodeNumber != items[j].EpisodeNumber {
			return items[i].EpisodeNumber < items[j].EpisodeNumber
		}
		return items[i].Source < items[j].Source
	})

	return items
}

func (s *Service) evaluateUnmappedDiskFileLocked(
	ser model.Series,
	cleanPath string,
	insideSeriesDir bool,
	seasonFilter *int,
	evalNaming model.MediaNamingConfig,
) (model.RenamePreviewItem, bool) {
	sn, en, ok := ParseVideoFilenameEpisode(cleanPath, ser, insideSeriesDir)
	if !ok {
		return model.RenamePreviewItem{}, false
	}
	if seasonFilter != nil && sn != *seasonFilter {
		return model.RenamePreviewItem{}, false
	}

	var targetEp *model.Episode
	for i := range ser.Seasons {
		if ser.Seasons[i].SeasonNumber != sn {
			continue
		}
		for j := range ser.Seasons[i].Episodes {
			if ser.Seasons[i].Episodes[j].EpisodeNumber == en {
				epCopy := ser.Seasons[i].Episodes[j]
				targetEp = &epCopy
				break
			}
		}
	}
	if targetEp == nil {
		return model.RenamePreviewItem{}, false
	}

	// If this episode already points to an existing physical file on disk, don't overwrite it with another stray file
	if targetEp.Status == model.EpisodeDownloaded && targetEp.FilePath != "" {
		if st, err := os.Stat(targetEp.FilePath); err == nil && !st.IsDir() {
			return model.RenamePreviewItem{}, false
		}
	}

	st, err := os.Stat(cleanPath)
	if err != nil || st.IsDir() {
		return model.RenamePreviewItem{}, false
	}

	baseName := filepath.Base(cleanPath)
	qual := indexer.ParseQuality(baseName)
	// Upgrade SDTV fallback to 1080p only if filename has zero resolution hints and profile cutoff is 1080p+, otherwise keep parsed quality
	if qual == model.QualitySDTV && !strings.Contains(strings.ToLower(baseName), "480p") && !strings.Contains(strings.ToLower(baseName), "sdtv") {
		qual = model.QualityWEBDL1080p
	}
	grp := indexer.ExtractReleaseGroup(baseName)
	sizeGB := indexer.BytesToGB(st.Size())
	if sizeGB <= 0 && st.Size() > 0 {
		sizeGB = 0.01
	}

	_, _, expectedPath := BuildEpisodeFilePath(ser, *targetEp, qual, grp, baseName, evalNaming)

	var sidecars []string
	if evalNaming.RenameSidecarFiles {
		sidecars = FindSidecarFiles(cleanPath)
	}

	return model.RenamePreviewItem{
		ID:             makeDiskPreviewID(ser.ID, targetEp.ID, cleanPath),
		SeriesID:       ser.ID,
		SeriesTitle:    ser.Title,
		SeasonNumber:   sn,
		EpisodeNumber:  en,
		EpisodeID:      targetEp.ID,
		EpisodeTitle:   targetEp.Title,
		Quality:        qual,
		ReleaseGroup:   grp,
		SizeGB:         sizeGB,
		Source:         "disk_unmapped",
		ExistingPath:   cleanPath,
		NewPath:        expectedPath,
		ExistingExists: true,
		SidecarFiles:   sidecars,
	}, true
}

func (s *Service) executeRenameLocked(
	seriesIDSet map[string]bool,
	seasonFilter *int,
	itemIDSet map[string]bool,
	scanDisk bool,
	forceTemplate bool,
	triggerReason string,
) model.RenameExecutionResult {
	previews := s.buildRenamePreviewsLocked(seriesIDSet, seasonFilter, scanDisk, forceTemplate)
	res := model.RenameExecutionResult{
		Items: []model.RenameExecutionItem{},
	}
	if len(previews) == 0 {
		return res
	}

	naming, _ := NormalizeNamingConfig(s.state.Workspace.Naming, false)
	nowLabel := FormatLocalTimestamp(time.Now())

	// Index series & episodes for direct in-place mutation
	type epPtr struct {
		ser *model.Series
		ep  *model.Episode
	}
	epLookup := make(map[string]epPtr)
	for i := range s.state.Workspace.Series {
		ser := &s.state.Workspace.Series[i]
		for j := range ser.Seasons {
			for k := range ser.Seasons[j].Episodes {
				ep := &ser.Seasons[j].Episodes[k]
				epLookup[ep.ID] = epPtr{ser: ser, ep: ep}
			}
		}
	}

	for _, item := range previews {
		if len(itemIDSet) > 0 && !itemIDSet[item.ID] && !itemIDSet[item.EpisodeID] {
			continue
		}
		if item.Conflict != "" {
			res.SkippedCount++
			res.Errors = append(res.Errors, fmt.Sprintf("《%s》%s: %s", item.SeriesTitle, FormatEpisodeCode(item.SeasonNumber, item.EpisodeNumber), item.Conflict))
			continue
		}

		target, ok := epLookup[item.EpisodeID]
		if !ok {
			res.SkippedCount++
			continue
		}

		physicalMoved := false
		sidecarsMoved := 0

		if item.ExistingExists && item.ExistingPath != item.NewPath {
			moved, scMoved, err := MoveVideoAndSidecars(
				item.ExistingPath,
				item.NewPath,
				naming.RenameSidecarFiles,
				target.ser.RootFolder,
			)
			if err != nil {
				res.SkippedCount++
				res.Errors = append(res.Errors, fmt.Sprintf("《%s》%s 重命名失败: %v", item.SeriesTitle, FormatEpisodeCode(item.SeasonNumber, item.EpisodeNumber), err))
				continue
			}
			physicalMoved = moved
			sidecarsMoved = scMoved
		}

		oldPath := item.ExistingPath
		target.ep.FilePath = item.NewPath
		target.ep.Status = model.EpisodeDownloaded
		if target.ep.Quality == "" || item.Source == "disk_unmapped" {
			target.ep.Quality = item.Quality
		}
		if target.ep.ReleaseGroup == "" || item.Source == "disk_unmapped" {
			target.ep.ReleaseGroup = item.ReleaseGroup
		}
		if item.SizeGB > 0 && (target.ep.SizeGB <= 0 || item.Source == "disk_unmapped") {
			target.ep.SizeGB = item.SizeGB
		}

		code := FormatEpisodeCode(item.SeasonNumber, item.EpisodeNumber)
		execItem := model.RenameExecutionItem{
			SeriesID:     item.SeriesID,
			SeriesTitle:  item.SeriesTitle,
			EpisodeID:    item.EpisodeID,
			EpisodeCode:  code,
			OldPath:      oldPath,
			NewPath:      item.NewPath,
			PhysicalMove: physicalMoved,
			SidecarMoved: sidecarsMoved,
			Source:       item.Source,
		}
		res.Items = append(res.Items, execItem)

		if physicalMoved {
			res.PhysicalMoves++
		}
		res.SidecarMoves += sidecarsMoved

		evtType := model.HistoryRenamed
		var detail string
		if item.Source == "disk_unmapped" {
			res.ImportedCount++
			evtType = model.HistoryImported
			if oldPath == item.NewPath {
				detail = fmt.Sprintf("[%s] 扫描识别本地规范视频并自动入库: %s", triggerReason, filepath.Base(item.NewPath))
			} else {
				detail = fmt.Sprintf("[%s] 扫描本地视频 %s → 自动重命名为 %s 并归档入库", triggerReason, filepath.Base(oldPath), filepath.Base(item.NewPath))
			}
		} else {
			res.RenamedCount++
			detail = fmt.Sprintf("[%s] %s → %s", triggerReason, filepath.Base(oldPath), filepath.Base(item.NewPath))
		}
		if sidecarsMoved > 0 {
			detail += fmt.Sprintf("（同步重命名 %d 个外挂字幕/元数据文件）", sidecarsMoved)
		}

		hist := model.HistoryRecord{
			ID:            security.GenerateID("hist"),
			SeriesID:      item.SeriesID,
			SeriesTitle:   item.SeriesTitle,
			SeasonNumber:  item.SeasonNumber,
			EpisodeNumber: item.EpisodeNumber,
			EpisodeTitle:  item.EpisodeTitle,
			EventType:     evtType,
			Quality:       target.ep.Quality,
			SourceTitle:   oldPath,
			Timestamp:     nowLabel,
			Details:       detail,
		}
		s.state.Workspace.History = append([]model.HistoryRecord{hist}, s.state.Workspace.History...)
	}

	totalChanged := res.RenamedCount + res.ImportedCount
	if totalChanged > 0 {
		for i := range s.state.Workspace.RootFolders {
			s.state.Workspace.RootFolders[i] = ProbeRootFolder(s.state.Workspace.RootFolders[i], s.state.Workspace.Series)
		}
		summaryMsg := fmt.Sprintf("%s：已完成 %d 集重命名规整", triggerReason, res.RenamedCount)
		if res.ImportedCount > 0 {
			summaryMsg += fmt.Sprintf("，新识别归档本地视频 %d 集", res.ImportedCount)
		}
		if res.SidecarMoves > 0 {
			summaryMsg += fmt.Sprintf("（含 %d 个外挂字幕/NFO）", res.SidecarMoves)
		}
		seriesID := ""
		if len(seriesIDSet) == 1 {
			for id := range seriesIDSet {
				seriesID = id
			}
		}
		s.pushNotificationLocked("import", "自动重命名与目录整理完成", summaryMsg, seriesID)
	}

	return res
}

// PreviewRename lists all episodes and unmapped local disk files that need renaming according to current naming templates.
func (s *Service) PreviewRename(seriesIDs []string, seasonNumber *int, scanDisk bool) []model.RenamePreviewItem {
	s.mu.RLock()
	defer s.mu.RUnlock()

	idSet := make(map[string]bool, len(seriesIDs))
	for _, id := range seriesIDs {
		clean := strings.TrimSpace(id)
		if clean != "" {
			idSet[clean] = true
		}
	}
	return s.buildRenamePreviewsLocked(idSet, seasonNumber, scanDisk, true)
}

type ExecuteRenameInput struct {
	SeriesIDs    []string `json:"seriesIds"`
	SeasonNumber *int     `json:"seasonNumber,omitempty"`
	ItemIDs      []string `json:"itemIds,omitempty"`
	ScanDisk     bool     `json:"scanDisk"`
}

// ExecuteRename performs batch or selective renaming of library episodes and unmapped local disk files.
func (s *Service) ExecuteRename(input ExecuteRenameInput) (model.RenameExecutionResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	seriesSet := make(map[string]bool, len(input.SeriesIDs))
	for _, id := range input.SeriesIDs {
		if clean := strings.TrimSpace(id); clean != "" {
			seriesSet[clean] = true
		}
	}
	itemSet := make(map[string]bool, len(input.ItemIDs))
	for _, id := range input.ItemIDs {
		if clean := strings.TrimSpace(id); clean != "" {
			itemSet[clean] = true
		}
	}

	res := s.executeRenameLocked(seriesSet, input.SeasonNumber, itemSet, input.ScanDisk, true, "手动重命名整理")
	if res.RenamedCount > 0 || res.ImportedCount > 0 {
		if err := s.persistLocked(); err != nil {
			return model.RenameExecutionResult{}, err
		}
		s.broadcastState("workspace_updated", map[string]any{
			"renamed":  res.RenamedCount,
			"imported": res.ImportedCount,
		})
	}
	return res, nil
}

// RunAutoRenameScan executes scheduled background disk scan & auto-renaming when enabled in MediaNamingConfig.
func (s *Service) RunAutoRenameScan() {
	s.mu.Lock()
	defer s.mu.Unlock()

	naming, _ := NormalizeNamingConfig(s.state.Workspace.Naming, false)
	if !naming.RenameEpisodes || !naming.AutoRenameOnScan {
		return
	}
	res := s.executeRenameLocked(nil, nil, nil, true, false, "后台定时自动重命名")
	if res.RenamedCount > 0 || res.ImportedCount > 0 {
		nowLabel := FormatLocalTimestamp(time.Now())
		for i := range s.state.Workspace.ScheduledTasks {
			if s.state.Workspace.ScheduledTasks[i].ID == "task-auto-rename" {
				s.state.Workspace.ScheduledTasks[i].LastRunAt = nowLabel
				s.state.Workspace.ScheduledTasks[i].LastResult = fmt.Sprintf("自动重命名 %d 集，磁盘新归档 %d 集", res.RenamedCount, res.ImportedCount)
				break
			}
		}
		_ = s.persistLocked()
		s.broadcastState("workspace_updated", map[string]any{"autoRenamed": res.RenamedCount + res.ImportedCount})
	}
}
