package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	"jumai/internal/ai"
	"jumai/internal/metadata"
	"jumai/internal/model"
	"jumai/internal/security"
	"jumai/internal/store"
)

var (
	reNfoTagTitle     = regexp.MustCompile(`(?is)<title>\s*([^<]+?)\s*</title>`)
	reNfoTagOrigTitle = regexp.MustCompile(`(?is)<originaltitle>\s*([^<]+?)\s*</originaltitle>`)
	reNfoTagYear      = regexp.MustCompile(`(?is)<year>\s*(\d{4})\s*</year>`)
	reNfoTagTMDB      = regexp.MustCompile(`(?is)<(?:tmdbid|uniqueid[^>]*type=["']tmdb["'][^>]*)>\s*(\d+)\s*</(?:tmdbid|uniqueid)>`)
	reNfoTagIMDb      = regexp.MustCompile(`(?is)<(?:imdbid|id|uniqueid[^>]*type=["']imdb["'][^>]*)>\s*(tt\d{5,10})\s*</(?:imdbid|id|uniqueid)>`)
	reNormalizeGroup  = regexp.MustCompile(`[\s·:：\-—_!！?？,，.。'’"“”()（）\[\]【】]+`)
)

func (s *Service) getAIConfigSnapshot() model.AIConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return store.NormalizeAIConfig(s.state.Workspace.AI)
}

// UpdateAIConfig updates and persists the AI recognition engine configuration.
func (s *Service) UpdateAIConfig(cfg model.AIConfig) (model.AIConfig, error) {
	normalized := store.NormalizeAIConfig(cfg)
	normalized.Enabled = cfg.Enabled
	normalized.APIKey = strings.TrimSpace(cfg.APIKey)
	normalized.HttpProxy = strings.TrimSpace(cfg.HttpProxy)
	normalized.BaseURL = strings.TrimSpace(cfg.BaseURL)
	normalized.Model = strings.TrimSpace(cfg.Model)
	normalized.AutoScanOnSchedule = cfg.AutoScanOnSchedule

	if normalized.BaseURL == "" || normalized.Model == "" {
		normalized = store.NormalizeAIConfig(normalized)
		normalized.APIKey = strings.TrimSpace(cfg.APIKey)
		normalized.HttpProxy = strings.TrimSpace(cfg.HttpProxy)
		normalized.Enabled = cfg.Enabled
		normalized.AutoScanOnSchedule = cfg.AutoScanOnSchedule
	}

	if normalized.Enabled {
		if err := ai.ValidateConfig(normalized, true); err != nil {
			return model.AIConfig{}, fmt.Errorf("%w: %s", ErrValidation, err.Error())
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	prev := store.NormalizeAIConfig(s.state.Workspace.AI)
	if normalized.Enabled &&
		prev.Provider == normalized.Provider &&
		prev.BaseURL == normalized.BaseURL &&
		prev.Model == normalized.Model &&
		strings.TrimSpace(s.state.Workspace.AI.APIKey) == normalized.APIKey &&
		prev.HttpProxy == normalized.HttpProxy {
		normalized.Status = s.state.Workspace.AI.Status
		normalized.LatencyMs = s.state.Workspace.AI.LatencyMs
		normalized.LastMessage = s.state.Workspace.AI.LastMessage
		normalized.LastCheckedAt = s.state.Workspace.AI.LastCheckedAt
	} else {
		normalized.Status = ""
		normalized.LatencyMs = 0
		normalized.LastMessage = ""
		normalized.LastCheckedAt = ""
	}
	s.state.Workspace.AI = normalized
	if err := s.persistLocked(); err != nil {
		return model.AIConfig{}, err
	}
	s.broadcastState("workspace_updated", map[string]any{"aiConfigUpdated": true})
	return normalized, nil
}

// TestAIProvider runs a real connectivity & model inference probe against the configured AI endpoint.
func (s *Service) TestAIProvider(ctx context.Context, draft *model.AIConfig) (bool, int, string) {
	cfg := s.getAIConfigSnapshot()
	if draft != nil {
		savedKey := cfg.APIKey
		merged := store.NormalizeAIConfig(*draft)
		merged.APIKey = strings.TrimSpace(draft.APIKey)
		if merged.APIKey == "" {
			merged.APIKey = savedKey
		}
		merged.HttpProxy = strings.TrimSpace(draft.HttpProxy)
		merged.Enabled = true
		cfg = merged
	}
	ok, ms, detail := s.ai.TestConnection(ctx, cfg)

	nowLabel := FormatLocalTimestamp(time.Now())
	s.mu.Lock()
	cur := store.NormalizeAIConfig(s.state.Workspace.AI)
	changed := false
	if cur.Provider == cfg.Provider &&
		cur.BaseURL == cfg.BaseURL &&
		cur.Model == cfg.Model &&
		strings.TrimSpace(s.state.Workspace.AI.APIKey) == strings.TrimSpace(cfg.APIKey) &&
		cur.HttpProxy == cfg.HttpProxy {
		if ok {
			s.state.Workspace.AI.Status = "online"
		} else {
			s.state.Workspace.AI.Status = "offline"
		}
		s.state.Workspace.AI.LatencyMs = ms
		s.state.Workspace.AI.LastMessage = detail
		s.state.Workspace.AI.LastCheckedAt = nowLabel
		_ = s.persistLocked()
		changed = true
	}
	s.mu.Unlock()
	if changed {
		s.broadcastState("workspace_updated", nil)
	}
	return ok, ms, detail
}

type scannedLocalMedia struct {
	filePath  string
	relPath   string
	fileName  string
	scanRoot  string
	sizeBytes int64
	sizeGB    float64
	nfoHint   string
	nfoTmdbID int
	nfoImdbID string
	boundTo   string
}

func fileDevInoKey(st os.FileInfo) (string, bool) {
	if st == nil {
		return "", false
	}
	stat, ok := st.Sys().(*syscall.Stat_t)
	if !ok || stat == nil {
		return "", false
	}
	return fmt.Sprintf("%d:%d", stat.Dev, stat.Ino), true
}

type boundFileIndex struct {
	byPath   map[string]boundFileMeta
	byDevIno map[string]boundFileMeta
}

func buildBoundFileIndex(seriesList []model.Series) boundFileIndex {
	byPath := indexBoundFiles(seriesList)
	byDevIno := make(map[string]boundFileMeta, len(byPath))
	for cleanPath, meta := range byPath {
		if st, err := os.Stat(cleanPath); err == nil && !st.IsDir() {
			if key, ok := fileDevInoKey(st); ok {
				byDevIno[key] = meta
			}
		}
	}
	return boundFileIndex{
		byPath:   byPath,
		byDevIno: byDevIno,
	}
}

func isIgnoredDirectoryName(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "@eadir", "#recycle", "$recycle.bin", "system volume information", "lost+found", "__macosx":
		return true
	}
	return false
}

func isExtraOrSampleDir(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "sample", "samples", "trailer", "trailers", "extras", "extra", "featurettes", "bonus", "behind the scenes", "deleted scenes", "花絮", "预告", "预告片", "特典映像":
		return true
	}
	return false
}

func extractNfoHint(videoPath, scanRoot string) (string, int, string) {
	dir := filepath.Dir(videoPath)
	stem := strings.TrimSuffix(filepath.Base(videoPath), filepath.Ext(videoPath))
	candidates := []string{
		filepath.Join(dir, stem+".nfo"),
		filepath.Join(dir, "movie.nfo"),
		filepath.Join(dir, "tvshow.nfo"),
	}
	parentDir := filepath.Dir(dir)
	cleanScanRoot := filepath.Clean(scanRoot)
	if parentDir != dir && (parentDir == cleanScanRoot || strings.HasPrefix(parentDir, cleanScanRoot+string(os.PathSeparator))) {
		candidates = append(candidates, filepath.Join(parentDir, "tvshow.nfo"))
	}

	for _, nfoPath := range candidates {
		info, err := os.Stat(nfoPath)
		if err != nil || info.IsDir() || info.Size() == 0 || info.Size() > 64*1024 {
			continue
		}
		raw, err := os.ReadFile(nfoPath)
		if err != nil {
			continue
		}
		text := string(raw)
		var parts []string
		var nfoTmdbID int
		var nfoImdbID string
		if m := reNfoTagTitle.FindStringSubmatch(text); len(m) == 2 {
			parts = append(parts, "title="+strings.TrimSpace(m[1]))
		}
		if m := reNfoTagOrigTitle.FindStringSubmatch(text); len(m) == 2 {
			parts = append(parts, "orig="+strings.TrimSpace(m[1]))
		}
		if m := reNfoTagYear.FindStringSubmatch(text); len(m) == 2 {
			parts = append(parts, "year="+m[1])
		}
		if m := reNfoTagTMDB.FindStringSubmatch(text); len(m) == 2 {
			if id, pErr := strconv.Atoi(strings.TrimSpace(m[1])); pErr == nil && id > 0 {
				nfoTmdbID = id
				parts = append(parts, "tmdb="+m[1])
			}
		}
		if m := reNfoTagIMDb.FindStringSubmatch(text); len(m) == 2 {
			nfoImdbID = strings.TrimSpace(m[1])
			parts = append(parts, "imdb="+nfoImdbID)
		}
		if len(parts) > 0 {
			return strings.Join(parts, "; "), nfoTmdbID, nfoImdbID
		}
	}
	return "", 0, ""
}

type diskDiscoverEvent struct {
	relPath        string
	fileName       string
	status         string // "candidate" | "skipped_bound" | "skipped_sample"
	totalFound     int
	skippedBound   int
	skippedSamples int
	candidates     int
}

func collectMediaFilesForAIScan(
	ctx context.Context,
	scanRoots []string,
	recursive bool,
	maxDepth int,
	skipBound bool,
	skipSamples bool,
	minSizeMB float64,
	boundIdx boundFileIndex,
	maxFiles int,
	onDiscover func(diskDiscoverEvent),
) (files []scannedLocalMedia, totalFound int, skippedBound int, skippedSamples int, truncated bool) {
	if maxDepth <= 0 {
		maxDepth = 16
	}
	if maxDepth > 32 {
		maxDepth = 32
	}
	hasFileLimit := maxFiles > 0

	seen := make(map[string]bool)
	isCancelled := func() bool {
		return ctx != nil && ctx.Err() != nil
	}

	for _, root := range scanRoots {
		if isCancelled() {
			break
		}
		cleanRoot := filepath.Clean(root)
		info, err := os.Stat(cleanRoot)
		if err != nil {
			continue
		}

		addFile := func(fullPath string, st os.FileInfo, inExtraDir bool) {
			if isCancelled() || seen[fullPath] {
				return
			}
			name := filepath.Base(fullPath)
			if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "._") {
				return
			}
			if !IsMediaVideoFile(name) {
				return
			}
			totalFound++
			rel, rErr := filepath.Rel(cleanRoot, fullPath)
			if rErr != nil || rel == "." {
				rel = name
			}
			relSlash := filepath.ToSlash(rel)

			emitDiscover := func(status string) {
				if onDiscover == nil {
					return
				}
				onDiscover(diskDiscoverEvent{
					relPath:        relSlash,
					fileName:       name,
					status:         status,
					totalFound:     totalFound,
					skippedBound:   skippedBound,
					skippedSamples: skippedSamples,
					candidates:     len(files),
				})
			}

			stem := strings.TrimSuffix(name, filepath.Ext(name))
			parentBase := filepath.Base(filepath.Dir(fullPath))
			if skipSamples && (inExtraDir || reSkipSampleFile.MatchString(stem) || isExtraOrSampleDir(parentBase)) {
				skippedSamples++
				emitDiscover("skipped_sample")
				return
			}
			if minSizeMB > 0 && float64(st.Size())/(1024*1024) < minSizeMB {
				skippedSamples++
				emitDiscover("skipped_sample")
				return
			}
			var boundLabel string
			bm, isBound := boundIdx.byPath[fullPath]
			if !isBound {
				if devIno, ok := fileDevInoKey(st); ok {
					bm, isBound = boundIdx.byDevIno[devIno]
				}
			}
			if isBound {
				boundLabel = fmt.Sprintf("《%s》%s", bm.seriesTitle, bm.episodeCode)
				if skipBound {
					skippedBound++
					emitDiscover("skipped_bound")
					return
				}
			}
			if hasFileLimit && len(files) >= maxFiles {
				truncated = true
				return
			}
			seen[fullPath] = true
			nfoHint, nfoTmdbID, nfoImdbID := extractNfoHint(fullPath, cleanRoot)
			files = append(files, scannedLocalMedia{
				filePath:  fullPath,
				relPath:   relSlash,
				fileName:  name,
				scanRoot:  cleanRoot,
				sizeBytes: st.Size(),
				sizeGB:    computeFileSizeGB(st.Size()),
				nfoHint:   nfoHint,
				nfoTmdbID: nfoTmdbID,
				nfoImdbID: nfoImdbID,
				boundTo:   boundLabel,
			})
			emitDiscover("candidate")
		}

		if !info.IsDir() {
			addFile(cleanRoot, info, false)
			continue
		}

		seenDirs := make(map[string]bool)
		var walk func(cur string, depth int, inExtraDir bool)
		walk = func(cur string, depth int, inExtraDir bool) {
			if isCancelled() {
				return
			}
			if hasFileLimit && len(files) >= maxFiles {
				truncated = true
				return
			}
			realDir := cur
			if resolved, rErr := filepath.EvalSymlinks(cur); rErr == nil && resolved != "" {
				realDir = resolved
			}
			if seenDirs[realDir] {
				return
			}
			seenDirs[realDir] = true
			entries, rErr := os.ReadDir(cur)
			if rErr != nil {
				return
			}
			sort.Slice(entries, func(i, j int) bool {
				return strings.ToLower(entries[i].Name()) < strings.ToLower(entries[j].Name())
			})
			for _, de := range entries {
				if isCancelled() {
					return
				}
				name := de.Name()
				if isIgnoredDirectoryName(name) {
					continue
				}
				full := filepath.Join(cur, name)
				st, sErr := os.Stat(full)
				if sErr != nil {
					continue
				}
				if st.IsDir() {
					if recursive && depth < maxDepth {
						walk(full, depth+1, inExtraDir || isExtraOrSampleDir(name))
					}
					continue
				}
				addFile(filepath.Clean(full), st, inExtraDir)
			}
		}
		walk(cleanRoot, 0, false)
	}

	return files, totalFound, skippedBound, skippedSamples, truncated
}

func normalizeGroupTitleKey(s string) string {
	clean := strings.ToLower(strings.TrimSpace(s))
	return reNormalizeGroup.ReplaceAllString(clean, "")
}

func isConflictingAnimeSeriesType(a, b model.SeriesType, mediaType string) bool {
	if strings.EqualFold(strings.TrimSpace(mediaType), "movie") || a == "" || b == "" {
		return false
	}
	return (a == model.SeriesAnime) != (b == model.SeriesAnime)
}

func matchExistingSeriesForAI(
	seriesList []model.Series,
	title, origTitle, searchQuery, mediaType string,
	seriesType model.SeriesType,
	year int,
	tmdbID int,
	doubanID string,
	imdbID string,
) *model.Series {
	for i := range seriesList {
		ser := &seriesList[i]
		if tmdbID > 0 && ser.TmdbID == tmdbID && (mediaType == "" || ser.MediaType == "" || ser.MediaType == mediaType) {
			return ser
		}
		if doubanID != "" && ser.DoubanID == doubanID {
			return ser
		}
		if imdbID != "" && ser.ImdbID != "" && strings.EqualFold(ser.ImdbID, imdbID) {
			return ser
		}
	}

	candKeys := []string{
		normalizeGroupTitleKey(title),
		normalizeGroupTitleKey(origTitle),
		normalizeGroupTitleKey(searchQuery),
	}

	for i := range seriesList {
		ser := &seriesList[i]
		if mediaType != "" && ser.MediaType != "" && ser.MediaType != mediaType {
			continue
		}
		if tmdbID > 0 && ser.TmdbID > 0 && ser.TmdbID != tmdbID {
			continue
		}
		if doubanID != "" && ser.DoubanID != "" && ser.DoubanID != doubanID {
			continue
		}
		if isConflictingAnimeSeriesType(seriesType, ser.SeriesType, mediaType) {
			continue
		}
		if mediaType == "movie" && year > 0 && ser.Year > 0 && absInt(year-ser.Year) > 2 {
			continue
		}
		serKeys := []string{
			normalizeGroupTitleKey(ser.Title),
			normalizeGroupTitleKey(ser.OriginalTitle),
		}
		for _, ck := range candKeys {
			if ck == "" {
				continue
			}
			for _, sk := range serKeys {
				if sk != "" && ck == sk {
					return ser
				}
			}
		}
	}
	return nil
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func scoreCatalogCandidateForAI(group model.AIScanWorkGroup, cand model.CatalogSeriesItem) int {
	score := 0
	if group.MediaType != "" && cand.MediaType != "" {
		if group.MediaType == cand.MediaType {
			score += 30
		} else {
			score -= 50
		}
	}

	// Isolate anime vs live-action TV works sharing identical titles (e.g. 全职高手 2017 anime vs 2019 40-ep live-action drama)
	if !strings.EqualFold(group.MediaType, "movie") && metadata.HasDefinitiveGenreInfo(cand) {
		candIsAnime := metadata.IsAnimeCatalogItem(cand)
		switch group.SeriesType {
		case model.SeriesAnime:
			if candIsAnime {
				score += 45
			} else {
				score -= 80
			}
		case model.SeriesStandard, model.SeriesDaily:
			if candIsAnime {
				score -= 45
			} else {
				score += 15
			}
		}
	}

	hasLaterSeasonFile := false
	for _, f := range group.Files {
		if f.SeasonNumber >= 2 {
			hasLaterSeasonFile = true
			break
		}
	}

	if group.Year > 0 && cand.Year > 0 {
		diff := absInt(group.Year - cand.Year)
		switch {
		case diff == 0:
			score += 30
		case diff == 1:
			score += 18
		case diff > 2:
			// Avoid penalizing multi-season TV/anime whose TMDB premiere year is Season 1's air year while scanned files belong to Season 2+
			if !(hasLaterSeasonFile && cand.Year < group.Year && diff <= 15) {
				score -= 30
			}
		}
	}

	groupKeys := []string{
		normalizeGroupTitleKey(group.SearchQuery),
		normalizeGroupTitleKey(group.Title),
		normalizeGroupTitleKey(group.OriginalTitle),
	}
	candKeys := []string{
		normalizeGroupTitleKey(cand.Title),
		normalizeGroupTitleKey(cand.OriginalTitle),
	}

	bestTitleScore := 0
	for _, gk := range groupKeys {
		if gk == "" {
			continue
		}
		for _, ck := range candKeys {
			if ck == "" {
				continue
			}
			if gk == ck {
				if 120 > bestTitleScore {
					bestTitleScore = 120
				}
			} else if len([]rune(gk)) >= 2 && len([]rune(ck)) >= 2 && (strings.Contains(ck, gk) || strings.Contains(gk, ck)) {
				if 65 > bestTitleScore {
					bestTitleScore = 65
				}
			}
		}
	}
	score += bestTitleScore

	if cand.TmdbID > 0 {
		score += 10
	}
	if cand.DoubanID != "" {
		score += 8
	}
	if cand.PosterURL != "" {
		score += 5
	}
	return score
}

func (s *Service) matchGroupWithMetadata(
	ctx context.Context,
	metaCfg model.MetadataConfig,
	group model.AIScanWorkGroup,
) *model.CatalogSeriesItem {
	// If NFO already supplied a TMDB ID, hydrate directly by TMDB ID first
	if group.MatchedCatalogItem != nil && group.MatchedCatalogItem.TmdbID > 0 {
		seed := *group.MatchedCatalogItem
		if seed.MediaType == "" {
			seed.MediaType = group.MediaType
		}
		if hydrated, err := s.meta.HydrateDetail(ctx, metaCfg, seed); err == nil && hydrated.Title != "" && hydrated.TmdbID > 0 {
			return &hydrated
		}
	}

	queries := make([]string, 0, 4)
	seenQ := map[string]bool{}
	if group.MatchedCatalogItem != nil && strings.TrimSpace(group.MatchedCatalogItem.ImdbID) != "" {
		imdbQ := strings.TrimSpace(group.MatchedCatalogItem.ImdbID)
		seenQ[strings.ToLower(imdbQ)] = true
		queries = append(queries, imdbQ)
	}
	for _, q := range []string{group.SearchQuery, group.Title, group.OriginalTitle} {
		clean := strings.TrimSpace(q)
		if clean == "" {
			continue
		}
		lk := strings.ToLower(clean)
		if !seenQ[lk] {
			seenQ[lk] = true
			queries = append(queries, clean)
		}
	}
	if len(queries) == 0 {
		return nil
	}

	var allCandidates []model.CatalogSeriesItem
	var matchedDirectID bool
	for _, q := range queries {
		resp, err := s.meta.Search(ctx, metaCfg, q, "", group.MediaType)
		if err == nil && len(resp.Items) > 0 {
			allCandidates = resp.Items
			matchedDirectID = strings.HasPrefix(strings.ToLower(q), "tmdb:") || strings.HasPrefix(strings.ToLower(q), "tt")
			break
		}
		// Fallback to searching across all mediaTypes if strict mediaType filter returned empty
		if group.MediaType != "" {
			respAll, errAll := s.meta.Search(ctx, metaCfg, q, "", "all")
			if errAll == nil && len(respAll.Items) > 0 {
				allCandidates = respAll.Items
				matchedDirectID = strings.HasPrefix(strings.ToLower(q), "tmdb:") || strings.HasPrefix(strings.ToLower(q), "tt")
				break
			}
		}
	}
	if len(allCandidates) == 0 {
		return nil
	}

	bestIdx := -1
	bestScore := -1000
	for i, cand := range allCandidates {
		sc := scoreCatalogCandidateForAI(group, cand)
		if sc > bestScore {
			bestScore = sc
			bestIdx = i
		}
	}
	if bestIdx < 0 || (!matchedDirectID && bestScore < 50) {
		return nil
	}

	chosen := allCandidates[bestIdx]
	hydrated, err := s.meta.HydrateDetail(ctx, metaCfg, chosen)
	if err == nil && hydrated.Title != "" {
		return &hydrated
	}
	return &chosen
}

func pickDefaultRootForGroup(
	filePaths []string,
	seriesType model.SeriesType,
	explicitRoot string,
	rootFolders []model.RootFolder,
	fallbackScanPath string,
) string {
	if clean := strings.TrimSpace(explicitRoot); clean != "" {
		return filepath.Clean(clean)
	}
	// 1. Prefer a mounted RootFolder that is an ancestor of the scanned files
	for _, fp := range filePaths {
		cleanFP := filepath.Clean(fp)
		for _, rf := range rootFolders {
			cleanRF := filepath.Clean(rf.Path)
			if cleanFP == cleanRF || strings.HasPrefix(cleanFP, cleanRF+"/") {
				return cleanRF
			}
		}
	}
	// 2. Match anime folder for anime series
	if seriesType == model.SeriesAnime {
		for _, rf := range rootFolders {
			lower := strings.ToLower(rf.Path)
			if strings.Contains(lower, "anime") || strings.Contains(rf.Path, "动漫") || strings.Contains(rf.Path, "番") {
				return filepath.Clean(rf.Path)
			}
		}
	}
	// 3. First non-simulated local RootFolder, then any RootFolder
	for _, rf := range rootFolders {
		if !rf.IsSimulated && strings.TrimSpace(rf.Path) != "" {
			return filepath.Clean(rf.Path)
		}
	}
	if len(rootFolders) > 0 && strings.TrimSpace(rootFolders[0].Path) != "" {
		return filepath.Clean(rootFolders[0].Path)
	}
	return filepath.Clean(fallbackScanPath)
}

func pickDefaultProfileForGroup(
	seriesType model.SeriesType,
	files []model.AIScanFileCandidate,
	explicitProfile string,
	profiles []model.QualityProfile,
) string {
	if clean := strings.TrimSpace(explicitProfile); clean != "" {
		return clean
	}
	if seriesType == model.SeriesAnime {
		for _, p := range profiles {
			if strings.Contains(strings.ToLower(p.ID), "anime") || strings.Contains(p.Name, "动漫") {
				return p.ID
			}
		}
	}
	for _, f := range files {
		if f.Quality == model.QualityWEBDL2160p || f.Quality == model.QualityRemux2160p {
			for _, p := range profiles {
				if strings.Contains(strings.ToLower(p.ID), "4k") || strings.Contains(strings.ToLower(p.Name), "4k") {
					return p.ID
				}
			}
		}
	}
	if len(profiles) > 0 {
		return profiles[0].ID
	}
	return "qp-1080-web"
}

func containsHanRunes(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

type preparedAIScanInputs struct {
	aiCfg           model.AIConfig
	metaCfg         model.MetadataConfig
	seriesList      []model.Series
	rootFolders     []model.RootFolder
	profiles        []model.QualityProfile
	targetPaths     []string
	warnings        []string
	importMode      model.ManualBindMode
	monitorStrategy model.MonitorStrategy
}

func (s *Service) prepareAIScanInputs(req model.AIScanRequest) (preparedAIScanInputs, error) {
	s.mu.RLock()
	aiCfg := store.NormalizeAIConfig(s.state.Workspace.AI)
	metaCfg := store.NormalizeMetadataConfig(s.state.Workspace.Metadata)
	seriesList := append([]model.Series(nil), s.state.Workspace.Series...)
	rootFolders := append([]model.RootFolder(nil), s.state.Workspace.RootFolders...)
	profiles := append([]model.QualityProfile(nil), s.state.Workspace.QualityProfiles...)
	s.mu.RUnlock()

	if err := ai.ValidateConfig(aiCfg, true); err != nil {
		return preparedAIScanInputs{}, fmt.Errorf("%w: %s", ErrValidation, err.Error())
	}

	var warnings []string
	targetPaths := make([]string, 0, len(req.Paths)+len(rootFolders))
	seenRoots := make(map[string]bool)

	if len(req.Paths) > 0 {
		for _, raw := range req.Paths {
			trimmed := strings.TrimSpace(raw)
			if trimmed == "" {
				continue
			}
			if !strings.HasPrefix(trimmed, "/") {
				return preparedAIScanInputs{}, fmt.Errorf("%w: 扫描路径必须为以 / 开头的绝对路径 (%s)", ErrValidation, trimmed)
			}
			clean := filepath.Clean(trimmed)
			if _, err := os.Stat(clean); err != nil {
				return preparedAIScanInputs{}, fmt.Errorf("%w: 本地路径不存在或无法访问：%s", ErrValidation, clean)
			}
			if !seenRoots[clean] {
				seenRoots[clean] = true
				targetPaths = append(targetPaths, clean)
			}
		}
	} else {
		for _, rf := range rootFolders {
			clean := filepath.Clean(rf.Path)
			if info, err := os.Stat(clean); err == nil && info.IsDir() {
				if !seenRoots[clean] {
					seenRoots[clean] = true
					targetPaths = append(targetPaths, clean)
				}
			} else if !rf.IsSimulated {
				warnings = append(warnings, fmt.Sprintf("存储路径 %s 当前不可访问，已跳过", rf.Path))
			}
		}
	}

	if len(targetPaths) == 0 {
		return preparedAIScanInputs{}, fmt.Errorf("%w: 未找到可扫描的本地有效目录，请先挂载本地存储路径或手动指定路径", ErrValidation)
	}

	importMode := req.ImportMode
	if importMode == "" {
		importMode = aiCfg.DefaultImportMode
	}
	importMode = normalizeBindMode(importMode)

	monitorStrategy := req.MonitorStrategy
	switch monitorStrategy {
	case model.MonitorAll, model.MonitorFuture, model.MonitorMissing, model.MonitorNone:
	default:
		monitorStrategy = model.MonitorAll
	}

	return preparedAIScanInputs{
		aiCfg:           aiCfg,
		metaCfg:         metaCfg,
		seriesList:      seriesList,
		rootFolders:     rootFolders,
		profiles:        profiles,
		targetPaths:     targetPaths,
		warnings:        warnings,
		importMode:      importMode,
		monitorStrategy: monitorStrategy,
	}, nil
}

// ValidateAIScanRequest checks AI provider readiness and target path validity before starting an HTTP stream.
func (s *Service) ValidateAIScanRequest(req model.AIScanRequest) error {
	_, err := s.prepareAIScanInputs(req)
	return err
}

func cloneAIScanWorkGroup(grp *model.AIScanWorkGroup) model.AIScanWorkGroup {
	if grp == nil {
		return model.AIScanWorkGroup{Files: []model.AIScanFileCandidate{}}
	}
	out := *grp
	out.Files = cloneNonNilSlice(grp.Files)
	return out
}

func normalizeGroupMediaTypeForID(mt string) string {
	switch strings.ToLower(strings.TrimSpace(mt)) {
	case "movie":
		return "movie"
	case "tv", "anime":
		return "tv"
	default:
		return ""
	}
}

func externalGroupIDKeys(mediaType string, tmdbID int, doubanID, imdbID string) []string {
	keys := make([]string, 0, 3)
	if tmdbID > 0 {
		mt := normalizeGroupMediaTypeForID(mediaType)
		if mt != "" {
			keys = append(keys, fmt.Sprintf("tmdb:%s:%d", mt, tmdbID))
		} else {
			keys = append(keys, fmt.Sprintf("tmdb::%d", tmdbID))
		}
	}
	if d := strings.TrimSpace(doubanID); d != "" {
		keys = append(keys, "douban:"+d)
	}
	if im := strings.ToLower(strings.TrimSpace(imdbID)); im != "" {
		keys = append(keys, "imdb:"+im)
	}
	return keys
}

func isCandidateAlreadyInLibrary(ser *model.Series, grpMediaType string, cand model.AIScanFileCandidate) (string, bool) {
	if ser == nil {
		return "", false
	}
	mt := strings.ToLower(strings.TrimSpace(ser.MediaType))
	if mt == "" {
		mt = strings.ToLower(strings.TrimSpace(grpMediaType))
	}
	if mt == "movie" {
		for _, season := range ser.Seasons {
			for _, ep := range season.Episodes {
				if ep.Status == model.EpisodeDownloaded {
					return fmt.Sprintf("库中已有电影《%s》", ser.Title), true
				}
			}
		}
		return "", false
	}

	sn := cand.SeasonNumber
	if sn < 0 {
		sn = 1
	}
	en := cand.EpisodeNumber
	if en <= 0 {
		en = 1
	}
	for _, season := range ser.Seasons {
		for _, ep := range season.Episodes {
			epSn := ep.SeasonNumber
			if epSn == 0 && season.SeasonNumber > 0 {
				epSn = season.SeasonNumber
			}
			if ep.Status == model.EpisodeDownloaded && epSn == sn && ep.EpisodeNumber == en {
				return fmt.Sprintf("库中已有《%s》%s", ser.Title, FormatEpisodeCode(sn, en)), true
			}
		}
	}
	return "", false
}

func applyCatalogItemToGroup(grp *model.AIScanWorkGroup, cat *model.CatalogSeriesItem) {
	if grp == nil || cat == nil {
		return
	}
	catCopy := *cat
	grp.MatchedCatalogItem = &catCopy
	if strings.TrimSpace(catCopy.Title) != "" {
		grp.Title = catCopy.Title
	}
	if strings.TrimSpace(catCopy.OriginalTitle) != "" {
		grp.OriginalTitle = catCopy.OriginalTitle
	}
	if catCopy.Year > 0 {
		grp.Year = catCopy.Year
	}
	if catCopy.MediaType != "" {
		grp.MediaType = catCopy.MediaType
	}
	if catCopy.SeriesType != "" {
		grp.SeriesType = catCopy.SeriesType
	}
}

func mergeWorkGroups(dst, src *model.AIScanWorkGroup) {
	if dst == nil || src == nil || dst == src {
		return
	}
	seenPaths := make(map[string]bool, len(dst.Files)+len(src.Files))
	for _, f := range dst.Files {
		seenPaths[f.FilePath] = true
	}
	for _, f := range src.Files {
		if f.FilePath != "" && seenPaths[f.FilePath] {
			continue
		}
		seenPaths[f.FilePath] = true
		dst.Files = append(dst.Files, f)
	}

	if src.MatchedCatalogItem != nil {
		if dst.MatchedCatalogItem == nil {
			applyCatalogItemToGroup(dst, src.MatchedCatalogItem)
		} else {
			if dst.MatchedCatalogItem.TmdbID == 0 && src.MatchedCatalogItem.TmdbID > 0 {
				dst.MatchedCatalogItem.TmdbID = src.MatchedCatalogItem.TmdbID
			}
			if dst.MatchedCatalogItem.DoubanID == "" && src.MatchedCatalogItem.DoubanID != "" {
				dst.MatchedCatalogItem.DoubanID = src.MatchedCatalogItem.DoubanID
			}
			if dst.MatchedCatalogItem.ImdbID == "" && src.MatchedCatalogItem.ImdbID != "" {
				dst.MatchedCatalogItem.ImdbID = src.MatchedCatalogItem.ImdbID
			}
		}
	}

	if dst.Year == 0 && src.Year > 0 {
		dst.Year = src.Year
	}
	if !containsHanRunes(dst.Title) && containsHanRunes(src.Title) {
		dst.Title = src.Title
	}
	if strings.TrimSpace(dst.OriginalTitle) == "" && strings.TrimSpace(src.OriginalTitle) != "" {
		dst.OriginalTitle = src.OriginalTitle
	}
	if strings.TrimSpace(dst.SearchQuery) == "" && strings.TrimSpace(src.SearchQuery) != "" {
		dst.SearchQuery = src.SearchQuery
	}
	if dst.SeriesType != model.SeriesAnime && src.SeriesType == model.SeriesAnime {
		dst.SeriesType = src.SeriesType
	}
	if src.Confidence > dst.Confidence {
		dst.Confidence = src.Confidence
	}
	if dst.ExistingSeriesID == "" && src.ExistingSeriesID != "" {
		dst.ExistingSeriesID = src.ExistingSeriesID
		dst.ExistingSeriesTitle = src.ExistingSeriesTitle
	}
	dst.Selected = dst.Selected || src.Selected
}

func removeGroupOrderKey(order *[]string, target string) {
	if order == nil {
		return
	}
	out := (*order)[:0]
	for _, k := range *order {
		if k != target {
			out = append(out, k)
		}
	}
	*order = out
}

// ScanPathsWithAIStream scans local paths one file at a time, calls AI for each file sequentially,
// and emits real-time progress events as each file and work group is discovered, identified, and hydrated.
func (s *Service) ScanPathsWithAIStream(
	ctx context.Context,
	req model.AIScanRequest,
	onEvent func(model.AIScanStreamEvent),
) (model.AIScanPreviewResult, *model.AIScanApplyResult, error) {
	prep, err := s.prepareAIScanInputs(req)
	if err != nil {
		return model.AIScanPreviewResult{}, nil, err
	}

	emit := func(ev model.AIScanStreamEvent) {
		if onEvent != nil {
			onEvent(ev)
		}
	}

	nowLabel := FormatLocalTimestamp(time.Now())
	preview := model.AIScanPreviewResult{
		ScanID:       security.GenerateID("aiscan"),
		ScannedAt:    nowLabel,
		ScannedPaths: prep.targetPaths,
		AIProvider:   string(prep.aiCfg.Provider),
		AIModel:      prep.aiCfg.Model,
		ImportMode:   prep.importMode,
		Groups:       []model.AIScanWorkGroup{},
		Warnings:     append([]string(nil), prep.warnings...),
	}

	groupOrder := make([]string, 0)
	groupMap := make(map[string]*model.AIScanWorkGroup)
	groupScanRoots := make(map[string]string)
	groupMetaChecked := make(map[string]bool)
	aliasKeyToCanonical := make(map[string]string)
	extIDToCanonical := make(map[string]string)
	existingSeriesToCanonical := make(map[string]string)

	type cachedResolvedGroupMeta struct {
		cat            *model.CatalogSeriesItem
		existingSeries *model.Series
	}
	resolvedMetaByExtID := make(map[string]cachedResolvedGroupMeta)
	resolvedMetaByKey := make(map[string]cachedResolvedGroupMeta)

	resolveCanonicalKey := func(k string) string {
		for hops := 0; hops < 16; hops++ {
			next, ok := aliasKeyToCanonical[k]
			if !ok || next == "" || next == k {
				break
			}
			k = next
		}
		return k
	}

	registerGroupExternalIDs := func(canonicalKey string, grp *model.AIScanWorkGroup, matchedExisting *model.Series) {
		if grp != nil && grp.MatchedCatalogItem != nil {
			mt := grp.MediaType
			if strings.TrimSpace(grp.MatchedCatalogItem.MediaType) != "" {
				mt = grp.MatchedCatalogItem.MediaType
			}
			for _, ek := range externalGroupIDKeys(mt, grp.MatchedCatalogItem.TmdbID, grp.MatchedCatalogItem.DoubanID, grp.MatchedCatalogItem.ImdbID) {
				extIDToCanonical[ek] = canonicalKey
			}
		}
		if matchedExisting != nil {
			existingSeriesToCanonical[matchedExisting.ID] = canonicalKey
			for _, ek := range externalGroupIDKeys(matchedExisting.MediaType, matchedExisting.TmdbID, matchedExisting.DoubanID, matchedExisting.ImdbID) {
				extIDToCanonical[ek] = canonicalKey
			}
		}
	}

	cacheResolvedMeta := func(canonicalKey string, grp *model.AIScanWorkGroup, matchedExisting *model.Series) {
		if grp == nil || (grp.MatchedCatalogItem == nil && matchedExisting == nil) {
			return
		}
		var catCopy *model.CatalogSeriesItem
		if grp.MatchedCatalogItem != nil {
			c := *grp.MatchedCatalogItem
			catCopy = &c
		}
		entry := cachedResolvedGroupMeta{
			cat:            catCopy,
			existingSeries: matchedExisting,
		}
		resolvedMetaByKey[canonicalKey] = entry
		if catCopy != nil {
			mt := grp.MediaType
			if strings.TrimSpace(catCopy.MediaType) != "" {
				mt = catCopy.MediaType
			}
			for _, ek := range externalGroupIDKeys(mt, catCopy.TmdbID, catCopy.DoubanID, catCopy.ImdbID) {
				resolvedMetaByExtID[ek] = entry
			}
		}
		if matchedExisting != nil {
			for _, ek := range externalGroupIDKeys(matchedExisting.MediaType, matchedExisting.TmdbID, matchedExisting.DoubanID, matchedExisting.ImdbID) {
				resolvedMetaByExtID[ek] = entry
			}
		}
	}

	findCanonicalGroupFor := func(selfKey string, grp *model.AIScanWorkGroup, matchedExisting *model.Series) string {
		if matchedExisting != nil {
			if canon, ok := existingSeriesToCanonical[matchedExisting.ID]; ok {
				canon = resolveCanonicalKey(canon)
				if canon != "" && canon != selfKey {
					if _, alive := groupMap[canon]; alive {
						return canon
					}
				}
			}
		}
		var keys []string
		if grp != nil && grp.MatchedCatalogItem != nil {
			mt := grp.MediaType
			if strings.TrimSpace(grp.MatchedCatalogItem.MediaType) != "" {
				mt = grp.MatchedCatalogItem.MediaType
			}
			keys = append(keys, externalGroupIDKeys(mt, grp.MatchedCatalogItem.TmdbID, grp.MatchedCatalogItem.DoubanID, grp.MatchedCatalogItem.ImdbID)...)
		}
		if matchedExisting != nil {
			keys = append(keys, externalGroupIDKeys(matchedExisting.MediaType, matchedExisting.TmdbID, matchedExisting.DoubanID, matchedExisting.ImdbID)...)
		}
		for _, ek := range keys {
			if canon, ok := extIDToCanonical[ek]; ok {
				canon = resolveCanonicalKey(canon)
				if canon != "" && canon != selfKey {
					if _, alive := groupMap[canon]; alive {
						return canon
					}
				}
			}
		}
		return ""
	}

	snapshotPreview := func() model.AIScanPreviewResult {
		snap := preview
		snap.ScannedPaths = cloneNonNilSlice(preview.ScannedPaths)
		snap.UnidentifiedFiles = append([]string(nil), preview.UnidentifiedFiles...)
		snap.IgnoredItems = append([]model.AIScanFileCandidate(nil), preview.IgnoredItems...)
		snap.Warnings = append([]string(nil), preview.Warnings...)
		groups := make([]model.AIScanWorkGroup, 0, len(groupOrder))
		for _, k := range groupOrder {
			groups = append(groups, cloneAIScanWorkGroup(groupMap[k]))
		}
		snap.Groups = groups
		return snap
	}

	initSnap := snapshotPreview()
	emit(model.AIScanStreamEvent{
		Type:    "scan_started",
		Phase:   "discovering",
		Preview: &initSnap,
		Message: "正在逐个扫描目标目录中的视频文件...",
	})

	boundIdx := buildBoundFileIndex(prep.seriesList)
	scanned, totalFound, skippedBound, skippedSamples, truncated := collectMediaFilesForAIScan(
		ctx,
		prep.targetPaths,
		req.Recursive,
		req.MaxDepth,
		req.SkipBound,
		req.SkipSamples,
		req.MinFileSizeMB,
		boundIdx,
		req.MaxFiles,
		func(ev diskDiscoverEvent) {
			preview.TotalFilesFound = ev.totalFound
			preview.SkippedBoundFiles = ev.skippedBound
			preview.SkippedSamples = ev.skippedSamples
			if onEvent == nil {
				return
			}
			var msg string
			switch ev.status {
			case "skipped_bound":
				msg = fmt.Sprintf("跳过已入库文件：%s", ev.relPath)
			case "skipped_sample":
				msg = fmt.Sprintf("过滤采样/花絮文件：%s", ev.relPath)
			default:
				msg = fmt.Sprintf("发现待识别视频 (%d)：%s", ev.candidates, ev.relPath)
			}
			emit(model.AIScanStreamEvent{
				Type:              "file_discovered",
				Phase:             "discovering",
				TotalCandidates:   ev.candidates,
				TotalFilesFound:   ev.totalFound,
				SkippedBoundFiles: ev.skippedBound,
				SkippedSamples:    ev.skippedSamples,
				CurrentRelPath:    ev.relPath,
				CurrentFileName:   ev.fileName,
				Message:           msg,
			})
		},
	)
	if err := ctx.Err(); err != nil {
		return snapshotPreview(), nil, err
	}
	preview.TotalFilesFound = totalFound
	preview.SkippedBoundFiles = skippedBound
	preview.SkippedSamples = skippedSamples
	if truncated && req.MaxFiles > 0 {
		preview.Warnings = append(preview.Warnings, fmt.Sprintf("单次扫描文件数已达设定上限 (%d 个)，部分深层文件未纳入本次识别", req.MaxFiles))
	}

	if len(scanned) == 0 {
		var emptyApply *model.AIScanApplyResult
		if req.AutoImport {
			emptyApply = &model.AIScanApplyResult{
				ImportMode: prep.importMode,
				Groups:     []model.AIScanApplyGroupOutcome{},
			}
		}
		doneSnap := snapshotPreview()
		emit(model.AIScanStreamEvent{
			Type:              "completed",
			Phase:             "done",
			TotalFilesFound:   totalFound,
			SkippedBoundFiles: skippedBound,
			SkippedSamples:    skippedSamples,
			Preview:           &doneSnap,
			ApplyResult:       emptyApply,
			Message:           "扫描完成：未发现待识别的新增视频文件",
		})
		return doneSnap, emptyApply, nil
	}

	existingHints := make([]ai.ExistingSeriesHint, 0, len(prep.seriesList))
	for _, ser := range prep.seriesList {
		existingHints = append(existingHints, ai.ExistingSeriesHint{
			Title:         ser.Title,
			OriginalTitle: ser.OriginalTitle,
			Year:          ser.Year,
			MediaType:     ser.MediaType,
		})
	}

	refreshGroupBindings := func(key string, grp *model.AIScanWorkGroup) *model.Series {
		sort.Slice(grp.Files, func(i, j int) bool {
			if grp.Files[i].SeasonNumber != grp.Files[j].SeasonNumber {
				return grp.Files[i].SeasonNumber < grp.Files[j].SeasonNumber
			}
			if grp.Files[i].EpisodeNumber != grp.Files[j].EpisodeNumber {
				return grp.Files[i].EpisodeNumber < grp.Files[j].EpisodeNumber
			}
			return grp.Files[i].RelPath < grp.Files[j].RelPath
		})

		filePaths := make([]string, len(grp.Files))
		for idx, f := range grp.Files {
			filePaths[idx] = f.FilePath
		}

		var tmdbID int
		var doubanID, imdbID string
		if grp.MatchedCatalogItem != nil {
			tmdbID = grp.MatchedCatalogItem.TmdbID
			doubanID = grp.MatchedCatalogItem.DoubanID
			imdbID = grp.MatchedCatalogItem.ImdbID
		}

		matchedExisting := matchExistingSeriesForAI(
			prep.seriesList,
			grp.Title,
			grp.OriginalTitle,
			grp.SearchQuery,
			grp.MediaType,
			grp.SeriesType,
			grp.Year,
			tmdbID,
			doubanID,
			imdbID,
		)
		if matchedExisting != nil {
			grp.ExistingSeriesID = matchedExisting.ID
			grp.ExistingSeriesTitle = matchedExisting.Title
			grp.TargetRootFolder = matchedExisting.RootFolder
			grp.QualityProfileID = matchedExisting.QualityProfileID
			if strings.TrimSpace(grp.TargetRootFolder) == "" {
				grp.TargetRootFolder = pickDefaultRootForGroup(filePaths, grp.SeriesType, req.TargetRootFolder, prep.rootFolders, groupScanRoots[key])
			}
		} else {
			grp.ExistingSeriesID = ""
			grp.ExistingSeriesTitle = ""
			grp.TargetRootFolder = pickDefaultRootForGroup(filePaths, grp.SeriesType, req.TargetRootFolder, prep.rootFolders, groupScanRoots[key])
			grp.QualityProfileID = pickDefaultProfileForGroup(grp.SeriesType, grp.Files, req.QualityProfileID, prep.profiles)
		}
		return matchedExisting
	}

	processIdentifiedFile := func(i int, sc scannedLocalMedia, idRes ai.IdentifiedFile) {
		cand := model.AIScanFileCandidate{
			FilePath:       sc.filePath,
			RelPath:        sc.relPath,
			FileName:       sc.fileName,
			SizeBytes:      sc.sizeBytes,
			SizeGB:         sc.sizeGB,
			SeasonNumber:   idRes.SeasonNumber,
			EpisodeNumber:  idRes.EpisodeNumber,
			EpisodeTitle:   idRes.EpisodeTitle,
			Quality:        idRes.Quality,
			ReleaseGroup:   idRes.ReleaseGroup,
			Confidence:     idRes.Confidence,
			Reason:         idRes.Reason,
			Ignore:         idRes.Ignore,
			Selected:       !idRes.Ignore,
			AlreadyBoundTo: sc.boundTo,
		}

		if idRes.Ignore {
			preview.IgnoredByAIFiles++
			preview.IgnoredItems = append(preview.IgnoredItems, cand)
			snap := snapshotPreview()
			emit(model.AIScanStreamEvent{
				Type:              "file_ignored",
				Phase:             "identifying",
				CurrentIndex:      i + 1,
				TotalCandidates:   len(scanned),
				TotalFilesFound:   preview.TotalFilesFound,
				SkippedBoundFiles: preview.SkippedBoundFiles,
				SkippedSamples:    preview.SkippedSamples,
				IdentifiedFiles:   preview.IdentifiedFiles,
				IgnoredByAIFiles:  preview.IgnoredByAIFiles,
				CurrentFilePath:   sc.filePath,
				CurrentRelPath:    sc.relPath,
				CurrentFileName:   sc.fileName,
				CurrentSizeGB:     sc.sizeGB,
				FileCandidate:     &cand,
				Preview:           &snap,
				Message:           fmt.Sprintf("过滤花絮/无关视频：%s", sc.fileName),
			})
			return
		}

		normKeyTitle := normalizeGroupTitleKey(idRes.SearchQuery)
		if normKeyTitle == "" {
			normKeyTitle = normalizeGroupTitleKey(idRes.Title)
		}
		if normKeyTitle == "" {
			normKeyTitle = normalizeGroupTitleKey(idRes.OriginalTitle)
		}
		subKind := "std"
		if idRes.MediaType != "movie" && idRes.SeriesType == model.SeriesAnime {
			subKind = "anime"
		}
		baseKey := fmt.Sprintf("%s:%s::%s", idRes.MediaType, subKind, normKeyTitle)
		targetKey := resolveCanonicalKey(baseKey)
		if existingG, exists := groupMap[targetKey]; exists {
			nfoSameExt := false
			if existingG.MatchedCatalogItem != nil {
				if (sc.nfoTmdbID > 0 && existingG.MatchedCatalogItem.TmdbID == sc.nfoTmdbID) ||
					(sc.nfoImdbID != "" && strings.EqualFold(existingG.MatchedCatalogItem.ImdbID, sc.nfoImdbID)) {
					nfoSameExt = true
				}
			}
			if !nfoSameExt && idRes.Year > 0 && existingG.Year > 0 && absInt(idRes.Year-existingG.Year) > 2 && idRes.MediaType == "movie" {
				yearKey := fmt.Sprintf("%s::%d", baseKey, idRes.Year)
				targetKey = resolveCanonicalKey(yearKey)
			}
		}

		nfoExtKeys := externalGroupIDKeys(idRes.MediaType, sc.nfoTmdbID, "", sc.nfoImdbID)
		for _, ek := range nfoExtKeys {
			if mappedCanon, ok := extIDToCanonical[ek]; ok {
				mappedCanon = resolveCanonicalKey(mappedCanon)
				if _, alive := groupMap[mappedCanon]; alive {
					if targetKey != mappedCanon {
						aliasKeyToCanonical[targetKey] = mappedCanon
						targetKey = mappedCanon
					}
					break
				}
			}
		}

		grp, exists := groupMap[targetKey]
		var matchedExisting *model.Series
		if !exists {
			grp = &model.AIScanWorkGroup{
				GroupKey:        targetKey,
				Title:           idRes.Title,
				OriginalTitle:   idRes.OriginalTitle,
				SearchQuery:     idRes.SearchQuery,
				Year:            idRes.Year,
				MediaType:       idRes.MediaType,
				SeriesType:      idRes.SeriesType,
				Confidence:      idRes.Confidence,
				MonitorStrategy: prep.monitorStrategy,
				Selected:        true,
				Files:           []model.AIScanFileCandidate{},
			}
			// Restore cached metadata if a previously matching group was pruned empty
			if cached, ok := resolvedMetaByKey[targetKey]; ok {
				if cached.cat != nil {
					applyCatalogItemToGroup(grp, cached.cat)
					groupMetaChecked[targetKey] = true
				}
			} else {
				for _, ek := range nfoExtKeys {
					if cached, ok := resolvedMetaByExtID[ek]; ok {
						if cached.cat != nil {
							applyCatalogItemToGroup(grp, cached.cat)
							groupMetaChecked[targetKey] = true
						}
						break
					}
				}
			}
			if grp.MatchedCatalogItem == nil && (sc.nfoTmdbID > 0 || sc.nfoImdbID != "") {
				grp.MatchedCatalogItem = &model.CatalogSeriesItem{
					Title:         idRes.Title,
					OriginalTitle: idRes.OriginalTitle,
					Year:          idRes.Year,
					MediaType:     idRes.MediaType,
					SeriesType:    idRes.SeriesType,
					TmdbID:        sc.nfoTmdbID,
					ImdbID:        sc.nfoImdbID,
				}
			}

			matchedExisting = refreshGroupBindings(targetKey, grp)
			if dupCanon := findCanonicalGroupFor(targetKey, grp, matchedExisting); dupCanon != "" {
				canonGrp := groupMap[dupCanon]
				mergeWorkGroups(canonGrp, grp)
				aliasKeyToCanonical[targetKey] = dupCanon
				targetKey = dupCanon
				grp = canonGrp
				exists = true
				matchedExisting = refreshGroupBindings(targetKey, grp)
			}
		} else {
			if grp.Year == 0 && idRes.Year > 0 {
				grp.Year = idRes.Year
			}
			if !containsHanRunes(grp.Title) && containsHanRunes(idRes.Title) {
				grp.Title = idRes.Title
			}
			if grp.SeriesType != model.SeriesAnime && idRes.SeriesType == model.SeriesAnime {
				grp.SeriesType = model.SeriesAnime
			}
			if grp.MatchedCatalogItem == nil && (sc.nfoTmdbID > 0 || sc.nfoImdbID != "") {
				grp.MatchedCatalogItem = &model.CatalogSeriesItem{
					Title:         grp.Title,
					OriginalTitle: grp.OriginalTitle,
					Year:          grp.Year,
					MediaType:     grp.MediaType,
					SeriesType:    grp.SeriesType,
					TmdbID:        sc.nfoTmdbID,
					ImdbID:        sc.nfoImdbID,
				}
				if req.MatchMetadata && grp.ExistingSeriesID == "" {
					groupMetaChecked[targetKey] = false
				}
			}
			matchedExisting = refreshGroupBindings(targetKey, grp)
			if dupCanon := findCanonicalGroupFor(targetKey, grp, matchedExisting); dupCanon != "" {
				canonGrp := groupMap[dupCanon]
				mergeWorkGroups(canonGrp, grp)
				delete(groupMap, targetKey)
				delete(groupScanRoots, targetKey)
				removeGroupOrderKey(&groupOrder, targetKey)
				aliasKeyToCanonical[targetKey] = dupCanon
				targetKey = dupCanon
				grp = canonGrp
				matchedExisting = refreshGroupBindings(targetKey, grp)
			}
		}

		// Auto-skip duplicates whose work/episode is already downloaded in library
		if req.SkipBound && matchedExisting != nil {
			if reason, already := isCandidateAlreadyInLibrary(matchedExisting, grp.MediaType, cand); already {
				preview.SkippedBoundFiles++
				if !exists {
					cacheResolvedMeta(targetKey, grp, matchedExisting)
				}
				snapSkip := snapshotPreview()
				emit(model.AIScanStreamEvent{
					Type:              "file_skipped_bound",
					Phase:             "identifying",
					CurrentIndex:      i + 1,
					TotalCandidates:   len(scanned),
					TotalFilesFound:   preview.TotalFilesFound,
					SkippedBoundFiles: preview.SkippedBoundFiles,
					SkippedSamples:    preview.SkippedSamples,
					IdentifiedFiles:   preview.IdentifiedFiles,
					IgnoredByAIFiles:  preview.IgnoredByAIFiles,
					CurrentFilePath:   sc.filePath,
					CurrentRelPath:    sc.relPath,
					CurrentFileName:   sc.fileName,
					CurrentSizeGB:     sc.sizeGB,
					FileCandidate:     &cand,
					Preview:           &snapSkip,
					Message:           fmt.Sprintf("%s，已自动跳过 (%s)", reason, sc.fileName),
				})
				return
			}
		}

		if !exists {
			groupMap[targetKey] = grp
			groupOrder = append(groupOrder, targetKey)
			groupScanRoots[targetKey] = sc.scanRoot
		}
		preview.IdentifiedFiles++
		grp.Files = append(grp.Files, cand)
		matchedExisting = refreshGroupBindings(targetKey, grp)
		registerGroupExternalIDs(targetKey, grp, matchedExisting)
		cacheResolvedMeta(targetKey, grp, matchedExisting)

		grpCopy := cloneAIScanWorkGroup(grp)
		snap := snapshotPreview()
		epLabel := fmt.Sprintf("S%02dE%02d", cand.SeasonNumber, cand.EpisodeNumber)
		if grp.MediaType == "movie" {
			epLabel = "电影正片"
		}
		emit(model.AIScanStreamEvent{
			Type:              "file_identified",
			Phase:             "identifying",
			CurrentIndex:      i + 1,
			TotalCandidates:   len(scanned),
			TotalFilesFound:   preview.TotalFilesFound,
			SkippedBoundFiles: preview.SkippedBoundFiles,
			SkippedSamples:    preview.SkippedSamples,
			IdentifiedFiles:   preview.IdentifiedFiles,
			IgnoredByAIFiles:  preview.IgnoredByAIFiles,
			CurrentFilePath:   sc.filePath,
			CurrentRelPath:    sc.relPath,
			CurrentFileName:   sc.fileName,
			CurrentSizeGB:     sc.sizeGB,
			FileCandidate:     &cand,
			Group:             &grpCopy,
			Preview:           &snap,
			Message:           fmt.Sprintf("AI 识别：《%s》· %s", grp.Title, epLabel),
		})

		// Match TMDB/Douban metadata once per newly created group right away so poster & badge appear live
		if !groupMetaChecked[targetKey] {
			groupMetaChecked[targetKey] = true
			if grp.ExistingSeriesID == "" && req.MatchMetadata {
				emit(model.AIScanStreamEvent{
					Type:            "metadata_matching",
					Phase:           "identifying",
					CurrentIndex:    i + 1,
					TotalCandidates: len(scanned),
					CurrentRelPath:  sc.relPath,
					Group:           &grpCopy,
					Message:         fmt.Sprintf("正在匹配 TMDB/豆瓣元数据：《%s》...", grp.Title),
				})
				if cat := s.matchGroupWithMetadata(ctx, prep.metaCfg, *grp); cat != nil {
					applyCatalogItemToGroup(grp, cat)
					matchedExisting = refreshGroupBindings(targetKey, grp)

					// Merge into an existing canonical group if both resolved to the same TMDB/Douban/IMDB ID or library series
					if canonKey := findCanonicalGroupFor(targetKey, grp, matchedExisting); canonKey != "" && canonKey != targetKey {
						canonGrp := groupMap[canonKey]
						mergeWorkGroups(canonGrp, grp)
						delete(groupMap, targetKey)
						delete(groupScanRoots, targetKey)
						removeGroupOrderKey(&groupOrder, targetKey)
						aliasKeyToCanonical[targetKey] = canonKey
						targetKey = canonKey
						grp = canonGrp
						matchedExisting = refreshGroupBindings(targetKey, grp)
					}

					registerGroupExternalIDs(targetKey, grp, matchedExisting)
					cacheResolvedMeta(targetKey, grp, matchedExisting)

					type skippedFileNote struct {
						cand   model.AIScanFileCandidate
						reason string
					}
					var prunedSkipped []skippedFileNote
					if req.SkipBound && matchedExisting != nil {
						kept := make([]model.AIScanFileCandidate, 0, len(grp.Files))
						for _, f := range grp.Files {
							if reason, already := isCandidateAlreadyInLibrary(matchedExisting, grp.MediaType, f); already {
								prunedSkipped = append(prunedSkipped, skippedFileNote{cand: f, reason: reason})
								preview.SkippedBoundFiles++
								if preview.IdentifiedFiles > 0 {
									preview.IdentifiedFiles--
								}
							} else {
								kept = append(kept, f)
							}
						}
						grp.Files = kept
						if len(grp.Files) == 0 {
							cacheResolvedMeta(targetKey, grp, matchedExisting)
							delete(groupMap, targetKey)
							delete(groupScanRoots, targetKey)
							removeGroupOrderKey(&groupOrder, targetKey)
						} else if len(prunedSkipped) > 0 {
							refreshGroupBindings(targetKey, grp)
						}
					}

					for _, pf := range prunedSkipped {
						snapSkip := snapshotPreview()
						emit(model.AIScanStreamEvent{
							Type:              "file_skipped_bound",
							Phase:             "identifying",
							CurrentIndex:      i + 1,
							TotalCandidates:   len(scanned),
							TotalFilesFound:   preview.TotalFilesFound,
							SkippedBoundFiles: preview.SkippedBoundFiles,
							SkippedSamples:    preview.SkippedSamples,
							IdentifiedFiles:   preview.IdentifiedFiles,
							IgnoredByAIFiles:  preview.IgnoredByAIFiles,
							CurrentFilePath:   pf.cand.FilePath,
							CurrentRelPath:    pf.cand.RelPath,
							CurrentFileName:   pf.cand.FileName,
							CurrentSizeGB:     pf.cand.SizeGB,
							FileCandidate:     &pf.cand,
							Preview:           &snapSkip,
							Message:           fmt.Sprintf("%s，已自动跳过 (%s)", pf.reason, pf.cand.FileName),
						})
					}

					if len(grp.Files) > 0 {
						updatedCopy := cloneAIScanWorkGroup(grp)
						snapMeta := snapshotPreview()
						emit(model.AIScanStreamEvent{
							Type:              "group_updated",
							Phase:             "identifying",
							CurrentIndex:      i + 1,
							TotalCandidates:   len(scanned),
							TotalFilesFound:   preview.TotalFilesFound,
							SkippedBoundFiles: preview.SkippedBoundFiles,
							SkippedSamples:    preview.SkippedSamples,
							IdentifiedFiles:   preview.IdentifiedFiles,
							IgnoredByAIFiles:  preview.IgnoredByAIFiles,
							CurrentRelPath:    sc.relPath,
							Group:             &updatedCopy,
							Preview:           &snapMeta,
							Message:           fmt.Sprintf("已匹配在线元数据：《%s》", grp.Title),
						})
					}
				}
			}
		}
	}

	useOneByOne := req.OneByOne || prep.aiCfg.BatchSize <= 1

	if useOneByOne {
		var lastAIErr error
		successCount := 0

		for i, sc := range scanned {
			if err := ctx.Err(); err != nil {
				return snapshotPreview(), nil, err
			}

			emit(model.AIScanStreamEvent{
				Type:              "ai_calling",
				Phase:             "identifying",
				CurrentIndex:      i + 1,
				TotalCandidates:   len(scanned),
				TotalFilesFound:   preview.TotalFilesFound,
				SkippedBoundFiles: preview.SkippedBoundFiles,
				SkippedSamples:    preview.SkippedSamples,
				IdentifiedFiles:   preview.IdentifiedFiles,
				IgnoredByAIFiles:  preview.IgnoredByAIFiles,
				CurrentFilePath:   sc.filePath,
				CurrentRelPath:    sc.relPath,
				CurrentFileName:   sc.fileName,
				CurrentSizeGB:     sc.sizeGB,
				Message:           fmt.Sprintf("正在调用 AI 识别 (%d/%d)：%s", i+1, len(scanned), sc.relPath),
			})

			promptItem := ai.FilePromptItem{
				Index:    i,
				RelPath:  sc.relPath,
				FileName: sc.fileName,
				SizeGB:   sc.sizeGB,
				NfoHint:  sc.nfoHint,
			}

			idRes, callErr := s.ai.IdentifySingleMediaFile(ctx, prep.aiCfg, promptItem, existingHints)
			if callErr != nil {
				if ctx.Err() != nil {
					return snapshotPreview(), nil, ctx.Err()
				}
				lastAIErr = callErr
				warnMsg := fmt.Sprintf("第 %d 个文件 (%s) AI 识别失败: %v", i+1, sc.relPath, callErr)
				preview.Warnings = append(preview.Warnings, warnMsg)
				preview.UnidentifiedFiles = append(preview.UnidentifiedFiles, sc.relPath)
				snap := snapshotPreview()
				emit(model.AIScanStreamEvent{
					Type:              "file_failed",
					Phase:             "identifying",
					CurrentIndex:      i + 1,
					TotalCandidates:   len(scanned),
					TotalFilesFound:   preview.TotalFilesFound,
					SkippedBoundFiles: preview.SkippedBoundFiles,
					SkippedSamples:    preview.SkippedSamples,
					IdentifiedFiles:   preview.IdentifiedFiles,
					IgnoredByAIFiles:  preview.IgnoredByAIFiles,
					CurrentFilePath:   sc.filePath,
					CurrentRelPath:    sc.relPath,
					CurrentFileName:   sc.fileName,
					CurrentSizeGB:     sc.sizeGB,
					Preview:           &snap,
					Error:             callErr.Error(),
					Message:           warnMsg,
				})
				continue
			}

			successCount++
			processIdentifiedFile(i, sc, idRes)
		}

		if successCount == 0 && lastAIErr != nil {
			return snapshotPreview(), nil, fmt.Errorf("调用 AI 识别媒体文件失败: %w", lastAIErr)
		}
	} else {
		batchSize := prep.aiCfg.BatchSize
		if batchSize <= 1 {
			batchSize = 1
		}
		var lastAIErr error
		successCount := 0

		for start := 0; start < len(scanned); start += batchSize {
			if err := ctx.Err(); err != nil {
				return snapshotPreview(), nil, err
			}
			end := start + batchSize
			if end > len(scanned) {
				end = len(scanned)
			}

			first := scanned[start]
			emit(model.AIScanStreamEvent{
				Type:              "ai_calling",
				Phase:             "identifying",
				CurrentIndex:      start + 1,
				TotalCandidates:   len(scanned),
				TotalFilesFound:   preview.TotalFilesFound,
				SkippedBoundFiles: preview.SkippedBoundFiles,
				SkippedSamples:    preview.SkippedSamples,
				IdentifiedFiles:   preview.IdentifiedFiles,
				IgnoredByAIFiles:  preview.IgnoredByAIFiles,
				CurrentFilePath:   first.filePath,
				CurrentRelPath:    first.relPath,
				CurrentFileName:   first.fileName,
				CurrentSizeGB:     first.sizeGB,
				Message:           fmt.Sprintf("正在批量调用 AI 识别 (%d–%d/%d)：%s", start+1, end, len(scanned), first.relPath),
			})

			chunkItems := make([]ai.FilePromptItem, 0, end-start)
			for i := start; i < end; i++ {
				sc := scanned[i]
				chunkItems = append(chunkItems, ai.FilePromptItem{
					Index:    i,
					RelPath:  sc.relPath,
					FileName: sc.fileName,
					SizeGB:   sc.sizeGB,
					NfoHint:  sc.nfoHint,
				})
			}

			identifiedMap, aiWarnings, aiErr := s.ai.IdentifyMediaFiles(ctx, prep.aiCfg, chunkItems, existingHints)
			preview.Warnings = append(preview.Warnings, aiWarnings...)
			if aiErr != nil {
				if ctx.Err() != nil {
					return snapshotPreview(), nil, ctx.Err()
				}
				lastAIErr = aiErr
				for i := start; i < end; i++ {
					sc := scanned[i]
					preview.UnidentifiedFiles = append(preview.UnidentifiedFiles, sc.relPath)
					snap := snapshotPreview()
					emit(model.AIScanStreamEvent{
						Type:              "file_failed",
						Phase:             "identifying",
						CurrentIndex:      i + 1,
						TotalCandidates:   len(scanned),
						TotalFilesFound:   preview.TotalFilesFound,
						SkippedBoundFiles: preview.SkippedBoundFiles,
						SkippedSamples:    preview.SkippedSamples,
						IdentifiedFiles:   preview.IdentifiedFiles,
						IgnoredByAIFiles:  preview.IgnoredByAIFiles,
						CurrentFilePath:   sc.filePath,
						CurrentRelPath:    sc.relPath,
						CurrentFileName:   sc.fileName,
						CurrentSizeGB:     sc.sizeGB,
						Preview:           &snap,
						Error:             aiErr.Error(),
						Message:           fmt.Sprintf("批次 AI 识别失败 (%s): %v", sc.relPath, aiErr),
					})
				}
				continue
			}

			for i := start; i < end; i++ {
				if err := ctx.Err(); err != nil {
					return snapshotPreview(), nil, err
				}
				sc := scanned[i]
				idRes, ok := identifiedMap[i]
				if !ok {
					preview.UnidentifiedFiles = append(preview.UnidentifiedFiles, sc.relPath)
					continue
				}
				successCount++
				processIdentifiedFile(i, sc, idRes)
			}
		}

		if successCount == 0 && lastAIErr != nil {
			return snapshotPreview(), nil, fmt.Errorf("调用 AI 识别媒体文件失败: %w", lastAIErr)
		}
	}

	finalPreview := snapshotPreview()
	groups := finalPreview.Groups

	if !req.AutoImport || len(groups) == 0 {
		var emptyApply *model.AIScanApplyResult
		if req.AutoImport && len(groups) == 0 {
			emptyApply = &model.AIScanApplyResult{
				ImportMode: prep.importMode,
				Groups:     []model.AIScanApplyGroupOutcome{},
			}
		}
		emit(model.AIScanStreamEvent{
			Type:              "completed",
			Phase:             "done",
			CurrentIndex:      len(scanned),
			TotalCandidates:   len(scanned),
			TotalFilesFound:   finalPreview.TotalFilesFound,
			SkippedBoundFiles: finalPreview.SkippedBoundFiles,
			SkippedSamples:    finalPreview.SkippedSamples,
			IdentifiedFiles:   finalPreview.IdentifiedFiles,
			IgnoredByAIFiles:  finalPreview.IgnoredByAIFiles,
			Preview:           &finalPreview,
			ApplyResult:       emptyApply,
			Message:           fmt.Sprintf("AI 逐个扫描完成：共识别 %d 部影视、%d 个视频文件", len(groups), finalPreview.IdentifiedFiles),
		})
		return finalPreview, emptyApply, nil
	}

	emit(model.AIScanStreamEvent{
		Type:            "importing",
		Phase:           "importing",
		CurrentIndex:    len(scanned),
		TotalCandidates: len(scanned),
		Preview:         &finalPreview,
		Message:         fmt.Sprintf("正在自动建库并绑定 %d 部影视 (%d 个文件)...", len(groups), finalPreview.IdentifiedFiles),
	})

	applyReq := model.AIScanApplyRequest{
		ImportMode:       prep.importMode,
		QualityProfileID: req.QualityProfileID,
		MonitorStrategy:  prep.monitorStrategy,
		Groups:           make([]model.AIScanApplyGroup, 0, len(groups)),
	}
	for _, g := range groups {
		if !g.Selected || len(g.Files) == 0 {
			continue
		}
		filesInput := make([]model.AIScanApplyFile, 0, len(g.Files))
		for _, f := range g.Files {
			if !f.Selected {
				continue
			}
			filesInput = append(filesInput, model.AIScanApplyFile{
				FilePath:      f.FilePath,
				SeasonNumber:  f.SeasonNumber,
				EpisodeNumber: f.EpisodeNumber,
				EpisodeTitle:  f.EpisodeTitle,
				Quality:       f.Quality,
				ReleaseGroup:  f.ReleaseGroup,
			})
		}
		if len(filesInput) == 0 {
			continue
		}
		applyReq.Groups = append(applyReq.Groups, model.AIScanApplyGroup{
			ExistingSeriesID: g.ExistingSeriesID,
			CatalogItem:      g.MatchedCatalogItem,
			Title:            g.Title,
			OriginalTitle:    g.OriginalTitle,
			Year:             g.Year,
			MediaType:        g.MediaType,
			SeriesType:       g.SeriesType,
			RootFolder:       g.TargetRootFolder,
			QualityProfileID: g.QualityProfileID,
			MonitorStrategy:  g.MonitorStrategy,
			Files:            filesInput,
		})
	}

	if len(applyReq.Groups) == 0 {
		emptyApply := &model.AIScanApplyResult{
			ImportMode: prep.importMode,
			Groups:     []model.AIScanApplyGroupOutcome{},
		}
		emit(model.AIScanStreamEvent{
			Type:            "completed",
			Phase:           "done",
			CurrentIndex:    len(scanned),
			TotalCandidates: len(scanned),
			Preview:         &finalPreview,
			ApplyResult:     emptyApply,
			Message:         "扫描完成：无待导入文件",
		})
		return finalPreview, emptyApply, nil
	}

	applyRes, applyErr := s.ApplyAIScan(ctx, applyReq)
	if applyErr != nil {
		return finalPreview, nil, applyErr
	}

	emit(model.AIScanStreamEvent{
		Type:              "completed",
		Phase:             "done",
		CurrentIndex:      len(scanned),
		TotalCandidates:   len(scanned),
		TotalFilesFound:   finalPreview.TotalFilesFound,
		SkippedBoundFiles: finalPreview.SkippedBoundFiles,
		SkippedSamples:    finalPreview.SkippedSamples,
		IdentifiedFiles:   finalPreview.IdentifiedFiles,
		IgnoredByAIFiles:  finalPreview.IgnoredByAIFiles,
		Preview:           &finalPreview,
		ApplyResult:       &applyRes,
		Bootstrap:         s.GetBootstrapPayload(),
		Message:           fmt.Sprintf("AI 扫描并自动入库完成：新增 %d 部、关联 %d 部，共绑定 %d 个文件", applyRes.CreatedSeriesCount, applyRes.UpdatedSeriesCount, applyRes.BoundFilesCount),
	})
	return finalPreview, &applyRes, nil
}

// ScanPathsWithAI scans specified local paths (or all existing RootFolders), calls the configured AI model
// to identify movies & TV episodes, matches TMDB/Douban metadata, and optionally imports them immediately.
func (s *Service) ScanPathsWithAI(
	ctx context.Context,
	req model.AIScanRequest,
) (model.AIScanPreviewResult, *model.AIScanApplyResult, error) {
	return s.ScanPathsWithAIStream(ctx, req, nil)
}

func buildFallbackCatalogFromAIGroup(g model.AIScanApplyGroup) model.CatalogSeriesItem {
	var cat model.CatalogSeriesItem
	if g.CatalogItem != nil {
		cat = *g.CatalogItem
	}
	if strings.TrimSpace(cat.Title) == "" {
		cat.Title = strings.TrimSpace(g.Title)
	}
	if strings.TrimSpace(cat.OriginalTitle) == "" {
		cat.OriginalTitle = strings.TrimSpace(g.OriginalTitle)
	}
	if cat.OriginalTitle == "" {
		cat.OriginalTitle = cat.Title
	}
	if cat.Year <= 0 {
		cat.Year = g.Year
	}
	if cat.MediaType == "" {
		cat.MediaType = g.MediaType
	}
	if cat.MediaType == "" {
		cat.MediaType = "tv"
	}
	if cat.SeriesType == "" {
		cat.SeriesType = g.SeriesType
	}
	if cat.SeriesType == "" {
		cat.SeriesType = model.SeriesStandard
	}
	if cat.MediaType == "movie" {
		if cat.Network == "" {
			cat.Network = "院线电影"
		}
		if cat.Status == "" {
			cat.Status = model.SeriesEnded
		}
		if len(cat.Genres) == 0 {
			cat.Genres = []string{"电影"}
		}
		if cat.RuntimeMinutes <= 0 {
			cat.RuntimeMinutes = 115
		}
		if len(cat.Seasons) == 0 {
			cat.SeasonsCount = 1
			cat.EpisodesPerSeason = 1
			cat.Seasons = []model.Season{
				{
					SeasonNumber: 1,
					Title:        "正片",
					Monitored:    true,
					Episodes: []model.Episode{
						{
							SeasonNumber:  1,
							EpisodeNumber: 1,
							Title:         cat.Title + " (正片)",
							AirDate:       "",
							Monitored:     true,
							Status:        model.EpisodeMissing,
						},
					},
				},
			}
		}
	} else {
		maxSeason := 1
		maxEp := 1
		for _, f := range g.Files {
			if f.SeasonNumber > maxSeason {
				maxSeason = f.SeasonNumber
			}
			if f.EpisodeNumber > maxEp {
				maxEp = f.EpisodeNumber
			}
		}
		if cat.SeasonsCount <= 0 {
			cat.SeasonsCount = minInt(maxSeason, 12)
		}
		if cat.EpisodesPerSeason <= 0 {
			cat.EpisodesPerSeason = minInt(maxEp, 36)
		}
		if cat.Overview == "" {
			cat.Overview = fmt.Sprintf("由 AI 智能扫描路径自动识别入库的%s作品。", map[model.SeriesType]string{
				model.SeriesAnime: "动画",
				model.SeriesDaily: "日播",
			}[cat.SeriesType])
		}
	}
	if cat.Source == "" {
		cat.Source = model.MetadataSourceLocal
	}
	return cat
}

// ApplyAIScan creates missing library entries for AI-identified works and binds all confirmed files.
func (s *Service) ApplyAIScan(ctx context.Context, req model.AIScanApplyRequest) (model.AIScanApplyResult, error) {
	if len(req.Groups) == 0 {
		return model.AIScanApplyResult{}, fmt.Errorf("%w: 请至少选择一个要导入的影视作品", ErrValidation)
	}

	mode := normalizeBindMode(req.ImportMode)
	defaultStrategy := req.MonitorStrategy
	switch defaultStrategy {
	case model.MonitorAll, model.MonitorFuture, model.MonitorMissing, model.MonitorNone:
	default:
		defaultStrategy = model.MonitorAll
	}

	s.mu.RLock()
	defaultQP := strings.TrimSpace(req.QualityProfileID)
	if defaultQP == "" && len(s.state.Workspace.QualityProfiles) > 0 {
		defaultQP = s.state.Workspace.QualityProfiles[0].ID
	}
	defaultRF := ""
	if len(s.state.Workspace.RootFolders) > 0 {
		defaultRF = s.state.Workspace.RootFolders[0].Path
	}
	existingSeriesSnapshot := append([]model.Series(nil), s.state.Workspace.Series...)
	metaCfg := store.NormalizeMetadataConfig(s.state.Workspace.Metadata)
	s.mu.RUnlock()

	result := model.AIScanApplyResult{
		ImportMode: mode,
		Groups:     make([]model.AIScanApplyGroupOutcome, 0, len(req.Groups)),
	}

	// Track newly created series within this batch so multiple groups mapping to same work merge smoothly
	localSeriesCache := append([]model.Series(nil), existingSeriesSnapshot...)
	createdInBatch := make(map[string]bool)
	countedUpdated := make(map[string]bool)
	outcomeIdxBySeriesID := make(map[string]int)
	seenApplyPaths := make(map[string]bool)

	for _, grp := range req.Groups {
		if len(grp.Files) == 0 {
			continue
		}

		targetSeriesID := strings.TrimSpace(grp.ExistingSeriesID)
		targetSeriesTitle := strings.TrimSpace(grp.Title)
		targetMediaType := grp.MediaType
		if targetMediaType == "" {
			targetMediaType = "tv"
		}
		createdNew := false

		// Verify existing ID or check if series already exists by title/external ID
		if targetSeriesID != "" {
			found := false
			for _, ser := range localSeriesCache {
				if ser.ID == targetSeriesID {
					found = true
					targetSeriesTitle = ser.Title
					if ser.MediaType != "" {
						targetMediaType = ser.MediaType
					}
					break
				}
			}
			if !found {
				targetSeriesID = ""
			}
		}

		cat := buildFallbackCatalogFromAIGroup(grp)
		if targetSeriesID == "" {
			if matched := matchExistingSeriesForAI(
				localSeriesCache,
				cat.Title,
				cat.OriginalTitle,
				cat.Title,
				cat.MediaType,
				cat.SeriesType,
				cat.Year,
				cat.TmdbID,
				cat.DoubanID,
				cat.ImdbID,
			); matched != nil {
				targetSeriesID = matched.ID
				targetSeriesTitle = matched.Title
				if matched.MediaType != "" {
					targetMediaType = matched.MediaType
				}
			}
		}

		if targetSeriesID == "" {
			// Hydrate from TMDB/Douban if external ID is available and seasons aren't hydrated yet
			if (cat.TmdbID > 0 || cat.DoubanID != "") && len(cat.Seasons) == 0 {
				hCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
				if hydrated, err := s.meta.HydrateDetail(hCtx, metaCfg, cat); err == nil && hydrated.Title != "" {
					cat = hydrated
				}
				cancel()
			}
			// Guarantee movie has a 1x1 slot
			if cat.MediaType == "movie" && len(cat.Seasons) == 0 {
				cat.Seasons = []model.Season{
					{
						SeasonNumber: 1,
						Title:        "正片",
						Monitored:    true,
						Episodes: []model.Episode{
							{
								SeasonNumber:  1,
								EpisodeNumber: 1,
								Title:         cat.Title + " (正片)",
								AirDate:       "",
								Monitored:     true,
								Status:        model.EpisodeMissing,
							},
						},
					},
				}
			}

			rf := strings.TrimSpace(grp.RootFolder)
			if rf == "" {
				rf = defaultRF
			}
			if rf == "" {
				rf = filepath.Dir(filepath.Clean(grp.Files[0].FilePath))
			}
			qp := strings.TrimSpace(grp.QualityProfileID)
			if qp == "" {
				qp = defaultQP
			}
			strat := grp.MonitorStrategy
			if strat == "" {
				strat = defaultStrategy
			}

			createdSeries, err := s.createSeriesDirect(AddSeriesInput{
				CatalogItem:     cat,
				QualityProfileID: qp,
				RootFolder:      rf,
				MonitorStrategy: strat,
				SaveToCatalog:   true,
			})
			if err != nil {
				result.Errors = append(result.Errors, fmt.Sprintf("创建《%s》失败: %v", cat.Title, err))
				continue
			}
			targetSeriesID = createdSeries.ID
			targetSeriesTitle = createdSeries.Title
			if createdSeries.MediaType != "" {
				targetMediaType = createdSeries.MediaType
			}
			createdNew = true
			createdInBatch[targetSeriesID] = true
			localSeriesCache = append([]model.Series{createdSeries}, localSeriesCache...)
			result.CreatedSeriesCount++
		} else if !createdInBatch[targetSeriesID] && !countedUpdated[targetSeriesID] {
			countedUpdated[targetSeriesID] = true
			result.UpdatedSeriesCount++
		}

		bindItems := make([]model.ManualBindItemInput, 0, len(grp.Files))
		for _, f := range grp.Files {
			if f.FilePath != "" && seenApplyPaths[f.FilePath] {
				continue
			}
			if f.FilePath != "" {
				seenApplyPaths[f.FilePath] = true
			}
			sn := f.SeasonNumber
			en := f.EpisodeNumber
			if targetMediaType == "movie" {
				if sn <= 0 {
					sn = 1
				}
				if en <= 0 {
					en = 1
				}
			} else if en <= 0 {
				en = 1
			}
			bindItems = append(bindItems, model.ManualBindItemInput{
				FilePath:      f.FilePath,
				SeriesID:      targetSeriesID,
				SeasonNumber:  sn,
				EpisodeNumber: en,
				EpisodeTitle:  f.EpisodeTitle,
				Quality:       f.Quality,
				ReleaseGroup:  f.ReleaseGroup,
			})
		}
		if len(bindItems) == 0 {
			if createdNew {
				if _, exists := outcomeIdxBySeriesID[targetSeriesID]; !exists {
					outcomeIdxBySeriesID[targetSeriesID] = len(result.Groups)
					result.Groups = append(result.Groups, model.AIScanApplyGroupOutcome{
						SeriesID:    targetSeriesID,
						SeriesTitle: targetSeriesTitle,
						MediaType:   targetMediaType,
						CreatedNew:  true,
					})
				}
			}
			continue
		}

		bindRes, bErr := s.manualBindFilesWithSource(model.ManualBindRequest{
			Mode:  mode,
			Items: bindItems,
		}, "AI 智能扫描入库", false)
		if bErr != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("绑定《%s》文件失败: %v", targetSeriesTitle, bErr))
			continue
		}

		createdSlots := 0
		for _, br := range bindRes.Results {
			if br.CreatedSlot {
				createdSlots++
			}
		}
		result.BoundFilesCount += bindRes.BoundCount
		if existingIdx, ok := outcomeIdxBySeriesID[targetSeriesID]; ok {
			result.Groups[existingIdx].BoundCount += bindRes.BoundCount
			result.Groups[existingIdx].CreatedSlots += createdSlots
		} else {
			outcomeIdxBySeriesID[targetSeriesID] = len(result.Groups)
			result.Groups = append(result.Groups, model.AIScanApplyGroupOutcome{
				SeriesID:     targetSeriesID,
				SeriesTitle:  targetSeriesTitle,
				MediaType:    targetMediaType,
				CreatedNew:   createdNew,
				BoundCount:   bindRes.BoundCount,
				CreatedSlots: createdSlots,
			})
		}
	}

	if result.BoundFilesCount > 0 || result.CreatedSeriesCount > 0 {
		touchedIDs := make(map[string]bool, len(result.Groups))
		for _, gOut := range result.Groups {
			if gOut.SeriesID != "" {
				touchedIDs[gOut.SeriesID] = true
			}
		}
		s.mu.Lock()
		if len(touchedIDs) > 0 {
			s.ensureEmptySeriesFoldersLocked(touchedIDs)
		}
		summary := fmt.Sprintf(
			"AI 自动扫描路径完成：新增 %d 部影视、关联 %d 部已有影视，共入库绑定 %d 个视频文件",
			result.CreatedSeriesCount,
			result.UpdatedSeriesCount,
			result.BoundFilesCount,
		)
		firstSeriesID := ""
		if len(result.Groups) > 0 {
			firstSeriesID = result.Groups[0].SeriesID
		}
		s.pushNotificationLocked("import", "AI 影视扫描入库完成", summary, firstSeriesID)
		_ = s.persistLocked()
		s.mu.Unlock()
		s.broadcastState("workspace_updated", map[string]any{
			"aiScanned":       true,
			"createdSeries":   result.CreatedSeriesCount,
			"boundFilesCount": result.BoundFilesCount,
		})
	}

	if req.JobID != "" {
		s.markAIScanJobApplied(req.JobID, result)
	}

	return result, nil
}

// createSeriesDirect inserts a prepared CatalogSeriesItem into the library without triggering eager search or pre-bind disk rename.
func (s *Service) createSeriesDirect(input AddSeriesInput) (model.Series, error) {
	cat := input.CatalogItem
	title := strings.TrimSpace(cat.Title)
	if title == "" {
		return model.Series{}, fmt.Errorf("%w: 剧集标题不能为空", ErrValidation)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, existing := range s.state.Workspace.Series {
		if cat.TmdbID > 0 && existing.TmdbID == cat.TmdbID && (cat.MediaType == "" || existing.MediaType == "" || existing.MediaType == cat.MediaType) {
			return existing, nil
		}
		if cat.DoubanID != "" && existing.DoubanID == cat.DoubanID {
			return existing, nil
		}
		if cat.TmdbID > 0 && existing.TmdbID > 0 && existing.TmdbID != cat.TmdbID {
			continue
		}
		if cat.DoubanID != "" && existing.DoubanID != "" && existing.DoubanID != cat.DoubanID {
			continue
		}
		if isConflictingAnimeSeriesType(cat.SeriesType, existing.SeriesType, cat.MediaType) {
			continue
		}
		if strings.EqualFold(existing.Title, title) && (cat.MediaType == "" || existing.MediaType == "" || existing.MediaType == cat.MediaType) {
			return existing, nil
		}
	}

	if cat.CatalogID == "" {
		cat.CatalogID = security.GenerateID("cat")
	}
	if cat.OriginalTitle == "" {
		cat.OriginalTitle = title
	}
	if cat.Year <= 0 {
		cat.Year = time.Now().Year()
	}
	if cat.Network == "" {
		cat.Network = "Streaming"
	}
	if cat.Status == "" {
		cat.Status = model.SeriesContinuing
	}
	if cat.SeriesType == "" {
		cat.SeriesType = model.SeriesStandard
	}
	if cat.RuntimeMinutes <= 0 {
		if cat.SeriesType == model.SeriesAnime {
			cat.RuntimeMinutes = 24
		} else if cat.MediaType == "movie" {
			cat.RuntimeMinutes = 115
		} else {
			cat.RuntimeMinutes = 50
		}
	}
	if len(cat.Genres) == 0 {
		if cat.MediaType == "movie" {
			cat.Genres = []string{"电影"}
		} else {
			cat.Genres = []string{"剧情"}
		}
	}
	if cat.AccentHue == "" {
		cat.AccentHue = "#0EA5E9"
	}
	if cat.SeasonsCount <= 0 {
		cat.SeasonsCount = 1
	}
	if len(cat.Seasons) == 0 {
		if cat.SeasonsCount > 12 {
			cat.SeasonsCount = 12
		}
		if cat.EpisodesPerSeason <= 0 {
			cat.EpisodesPerSeason = 6
		}
		if cat.EpisodesPerSeason > 36 {
			cat.EpisodesPerSeason = 36
		}
	}

	if input.SaveToCatalog {
		existsInCat := false
		for _, c := range s.state.Workspace.Catalog {
			if strings.EqualFold(c.Title, cat.Title) || (cat.TmdbID > 0 && c.TmdbID == cat.TmdbID) || (cat.DoubanID != "" && c.DoubanID == cat.DoubanID) {
				existsInCat = true
				break
			}
		}
		if !existsInCat {
			catCopy := cat
			catCopy.Seasons = nil
			s.state.Workspace.Catalog = append([]model.CatalogSeriesItem{catCopy}, s.state.Workspace.Catalog...)
		}
	}

	seriesID := security.GenerateID("ser")
	loc, _ := s.primaryLocationLocked()
	now := time.Now().In(loc)
	today := FormatTodayISO(now)

	var seasons []model.Season
	if len(cat.Seasons) > 0 {
		seasons = buildSeasonsFromHydrated(seriesID, cat.Seasons, input.MonitorStrategy, today)
	}
	if len(seasons) == 0 {
		seasons = make([]model.Season, 0, cat.SeasonsCount)
		for sn := 1; sn <= cat.SeasonsCount; sn++ {
			eps := make([]model.Episode, 0, cat.EpisodesPerSeason)
			for en := 1; en <= cat.EpisodesPerSeason; en++ {
				epTitle := fmt.Sprintf("第 %d 集", en)
				if cat.MediaType == "movie" {
					epTitle = title + " (正片)"
				}
				eps = append(eps, model.Episode{
					ID:            fmt.Sprintf("ep-%s-s%de%d", seriesID, sn, en),
					SeasonNumber:  sn,
					EpisodeNumber: en,
					Title:         epTitle,
					AirDate:       "",
					Monitored:     input.MonitorStrategy != model.MonitorNone,
					Status:        model.EpisodeMissing,
				})
			}
			seasonTitle := ""
			if cat.MediaType == "movie" {
				seasonTitle = "正片"
			}
			seasons = append(seasons, model.Season{
				SeasonNumber: sn,
				Title:        seasonTitle,
				Monitored:    input.MonitorStrategy != model.MonitorNone,
				Episodes:     eps,
			})
		}
	}

	posterKey := cat.PosterKey
	if posterKey == "" {
		posterKey = cat.CatalogID
	}

	created := model.Series{
		ID:               seriesID,
		Title:            title,
		OriginalTitle:    cat.OriginalTitle,
		Year:             cat.Year,
		MediaType:        cat.MediaType,
		Source:           cat.Source,
		TmdbID:           cat.TmdbID,
		ImdbID:           cat.ImdbID,
		DoubanID:         cat.DoubanID,
		PosterURL:        strings.TrimSpace(cat.PosterURL),
		BackdropURL:      strings.TrimSpace(cat.BackdropURL),
		Rating:           cat.Rating,
		DoubanRating:     cat.DoubanRating,
		VoteCount:        cat.VoteCount,
		Cast:             cat.Cast,
		Directors:        cat.Directors,
		OriginCountry:    cat.OriginCountry,
		Network:          cat.Network,
		Status:           cat.Status,
		SeriesType:       cat.SeriesType,
		Monitored:        input.MonitorStrategy != model.MonitorNone,
		QualityProfileID: input.QualityProfileID,
		RootFolder:       input.RootFolder,
		RuntimeMinutes:   cat.RuntimeMinutes,
		Genres:           cloneNonNilSlice(cat.Genres),
		Overview:         cat.Overview,
		PosterKey:        posterKey,
		AccentHue:        cat.AccentHue,
		AddedAt:          today,
		LastRefreshedAt:  FormatLocalTimestamp(now),
		Seasons:          seasons,
	}

	s.state.Workspace.Series = append([]model.Series{created}, s.state.Workspace.Series...)
	if created.Monitored {
		s.bumpRssLibraryMonitorVersionLocked()
	}
	if err := s.persistLocked(); err != nil {
		return model.Series{}, err
	}
	return created, nil
}

// RunScheduledAIScanIfEnabled is invoked periodically by the background scheduler when AutoScanOnSchedule is enabled.
func (s *Service) RunScheduledAIScanIfEnabled() {
	s.mu.RLock()
	aiCfg := store.NormalizeAIConfig(s.state.Workspace.AI)
	hasRoots := len(s.state.Workspace.RootFolders) > 0
	s.mu.RUnlock()

	if !aiCfg.Enabled || !aiCfg.AutoScanOnSchedule || !hasRoots {
		return
	}
	if ai.ValidateConfig(aiCfg, true) != nil {
		return
	}
	_, _ = s.RunScheduledTask("task-ai-scan")
}
