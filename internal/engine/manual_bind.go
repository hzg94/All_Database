package engine

import (
	"fmt"
	"math"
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
	reManualSeasonEpStd   = regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9])S(\d{1,2})\s*[._\- ]?\s*E(\d{1,4})(?:[^A-Za-z0-9]|$)`)
	reManualSeasonEpX     = regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9])(\d{1,2})x(\d{2,4})(?:[^A-Za-z0-9]|$)`)
	reManualSeasonEpCJK   = regexp.MustCompile(`第\s*(\d{1,2})\s*季[^\d]{0,12}第\s*(\d{1,4})\s*[集话話期回]`)
	reManualSeasonHint    = regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9])(?:Season|S)\s*0*(\d{1,2})(?:[^A-Za-z0-9]|$)`)
	reManualSeasonCJKHint = regexp.MustCompile(`第\s*([0-9一二三四五六七八九十]+)\s*季`)
	reManualEpCJK         = regexp.MustCompile(`第\s*(\d{1,4})\s*[集话話期回]`)
	reManualEpExplicit    = regexp.MustCompile(`(?i)(?:^|[\s.\-_\[【(])(?:EP|E|Episode)\s*(\d{1,4})(?:v\d)?(?:[\s.\-_\]】)]|$)`)
	reManualAnimeDashEp   = regexp.MustCompile(`(?:^|\s)-\s*(\d{1,4})(?:v\d)?\s*(?:[\[(【.]|\s|$)`)
	reManualAnimeBrackEp  = regexp.MustCompile(`\[(\d{1,3})(?:v\d)?\]`)
	reManualPureDigitsEp  = regexp.MustCompile(`^0*(\d{1,4})(?:v\d)?$`)
	reManualNoiseTokens   = regexp.MustCompile(`(?i)(\[[0-9A-Fa-f]{8}\]|\b(?:2160p|1080p|1080i|720p|576p|480p|4k|uhd|fhd|x264|x265|h\.?264|h\.?265|hevc|av1|10bit|8bit|hdr10\+?|hdr|dv|ddp5\.1|dd5\.1|aac2\.0|flac|mp4|mkv)\b|\b(?:199\d|20[0-3]\d)\b)`)
	reManualSplitTokens   = regexp.MustCompile(`[^\p{L}\p{N}]+`)
)

// IsMediaVideoFile reports whether filename has a recognized video media extension.
func IsMediaVideoFile(name string) bool {
	return IsMediaVideoExt(filepath.Ext(strings.TrimSpace(name)))
}

func parseCJKNumeral(raw string) int {
	raw = strings.TrimSpace(raw)
	if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
		return n
	}
	cjkMap := map[string]int{
		"一": 1, "二": 2, "三": 3, "四": 4, "五": 5,
		"六": 6, "七": 7, "八": 8, "九": 9, "十": 10,
		"十一": 11, "十二": 12,
	}
	if v, ok := cjkMap[raw]; ok {
		return v
	}
	return 0
}

func isIgnoredResolutionOrCodecNumber(n int) bool {
	switch n {
	case 264, 265, 480, 576, 720, 1080, 2160, 4096:
		return true
	}
	return false
}

// ParseSeasonEpisodeFromPath extracts Season & Episode numbers from a local file path and parent directories.
func ParseSeasonEpisodeFromPath(filePath string, defaultSeason int) (season int, episode int, confidence string) {
	if defaultSeason <= 0 {
		defaultSeason = 1
	}
	cleanPath := filepath.Clean(strings.TrimSpace(filePath))
	base := filepath.Base(cleanPath)
	ext := filepath.Ext(base)
	stem := strings.TrimSpace(strings.TrimSuffix(base, ext))
	parentBase := filepath.Base(filepath.Dir(cleanPath))

	// 1. Explicit SxxExx / 1x02 / 第X季第Y集 on filename stem
	if m := reManualSeasonEpStd.FindStringSubmatch(stem); len(m) == 3 {
		sn, _ := strconv.Atoi(m[1])
		en, _ := strconv.Atoi(m[2])
		if en > 0 {
			return sn, en, "parsed"
		}
	}
	if m := reManualSeasonEpCJK.FindStringSubmatch(stem); len(m) == 3 {
		sn, _ := strconv.Atoi(m[1])
		en, _ := strconv.Atoi(m[2])
		if en > 0 {
			return sn, en, "parsed"
		}
	}
	// Comic volume/chapter patterns (e.g. Vol.02 Ch.015 / 第2卷 第15话 / Vol.02 / Ch.015)
	if m := reComicVolChap.FindStringSubmatch(stem); len(m) == 3 {
		vn, _ := strconv.Atoi(m[1])
		cn, _ := strconv.Atoi(m[2])
		if cn > 0 {
			return maxInt(1, vn), cn, "parsed"
		}
	}
	if m := reComicChineseVC.FindStringSubmatch(stem); len(m) == 3 {
		vn, _ := strconv.Atoi(m[1])
		cn, _ := strconv.Atoi(m[2])
		if cn > 0 {
			return maxInt(1, vn), cn, "parsed"
		}
	}
	if IsMediaComicExt(ext) {
		if m := reComicChapOnly.FindStringSubmatch(stem); len(m) == 3 {
			raw := m[1]
			if raw == "" {
				raw = m[2]
			}
			if cn, err := strconv.Atoi(raw); err == nil && cn > 0 {
				return defaultSeason, cn, "parsed"
			}
		}
		if m := reComicVolOnly.FindStringSubmatch(stem); len(m) == 3 {
			raw := m[1]
			if raw == "" {
				raw = m[2]
			}
			if vn, err := strconv.Atoi(raw); err == nil && vn > 0 {
				return vn, 1, "parsed"
			}
		}
	}
	if m := reManualSeasonEpX.FindStringSubmatch(stem); len(m) == 3 {
		sn, _ := strconv.Atoi(m[1])
		en, _ := strconv.Atoi(m[2])
		// Guard against resolution dimensions like 1920x1080 or 1280x720
		if sn <= 30 && en > 0 && !isIgnoredResolutionOrCodecNumber(en) {
			return sn, en, "parsed"
		}
	}

	// 2. Detect season hint from filename or parent directory (e.g. "Season 02", "S2", "第二季")
	seasonHint := defaultSeason
	for _, candidate := range []string{stem, parentBase} {
		if candidate == "" || candidate == "." || candidate == "/" {
			continue
		}
		if strings.EqualFold(candidate, "specials") || strings.EqualFold(candidate, "ova") || strings.EqualFold(candidate, "sp") {
			seasonHint = 0
			break
		}
		if m := reManualSeasonCJKHint.FindStringSubmatch(candidate); len(m) == 2 {
			if parsed := parseCJKNumeral(m[1]); parsed > 0 {
				seasonHint = parsed
				break
			}
		}
		if m := reManualSeasonHint.FindStringSubmatch(candidate); len(m) == 2 {
			if parsed, err := strconv.Atoi(m[1]); err == nil && parsed >= 0 && parsed <= 50 {
				seasonHint = parsed
				break
			}
		}
	}

	// 3. Episode-only patterns after removing resolution/codec/year/CRC noise
	cleanedStem := strings.TrimSpace(reManualNoiseTokens.ReplaceAllString(stem, " "))

	if m := reManualEpCJK.FindStringSubmatch(cleanedStem); len(m) == 2 {
		if en, err := strconv.Atoi(m[1]); err == nil && en > 0 {
			return seasonHint, en, "parsed"
		}
	}
	if m := reManualEpExplicit.FindStringSubmatch(cleanedStem); len(m) == 2 {
		if en, err := strconv.Atoi(m[1]); err == nil && en > 0 && !isIgnoredResolutionOrCodecNumber(en) {
			return seasonHint, en, "parsed"
		}
	}
	if m := reManualAnimeDashEp.FindStringSubmatch(cleanedStem); len(m) == 2 {
		if en, err := strconv.Atoi(m[1]); err == nil && en > 0 && !isIgnoredResolutionOrCodecNumber(en) {
			return seasonHint, en, "parsed"
		}
	}
	for _, m := range reManualAnimeBrackEp.FindAllStringSubmatch(cleanedStem, -1) {
		if len(m) == 2 {
			if en, err := strconv.Atoi(m[1]); err == nil && en > 0 && !isIgnoredResolutionOrCodecNumber(en) {
				return seasonHint, en, "guessed"
			}
		}
	}
	if m := reManualPureDigitsEp.FindStringSubmatch(strings.TrimSpace(stem)); len(m) == 2 {
		if en, err := strconv.Atoi(m[1]); err == nil && en > 0 && !isIgnoredResolutionOrCodecNumber(en) {
			return seasonHint, en, "guessed"
		}
	}

	return 0, 0, "unmatched"
}

func stripCJKCore(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Han, r) || unicode.IsDigit(r) {
			return r
		}
		return -1
	}, s)
}

func tokenWords(s string) []string {
	parts := reManualSplitTokens.Split(strings.ToLower(s), -1)
	stop := map[string]bool{"the": true, "a": true, "an": true, "of": true, "and": true, "season": true}
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p == "" || (len(parts) > 1 && stop[p]) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// MatchSeriesFromPath attempts to match a local file path (filename + parent folders) against library series.
func MatchSeriesFromPath(filePath string, seriesList []model.Series) string {
	return MatchSeriesFromPathWithNaming(filePath, seriesList, model.MediaNamingConfig{
		SeriesFolderFormat:       model.DefaultSeriesFolderFormat,
		ReplaceIllegalCharacters: true,
	})
}

// MatchSeriesFromPathWithNaming matches a local file path against library series considering configured folder templates.
func MatchSeriesFromPathWithNaming(filePath string, seriesList []model.Series, naming model.MediaNamingConfig) string {
	if len(seriesList) == 0 {
		return ""
	}
	clean := filepath.Clean(strings.TrimSpace(filePath))
	dir1 := filepath.Base(filepath.Dir(clean))
	dir2 := filepath.Base(filepath.Dir(filepath.Dir(clean)))
	haystack := strings.ToLower(strings.Join([]string{filepath.Base(clean), dir1, dir2}, " "))
	haystackCJK := stripCJKCore(haystack)

	bestID := ""
	bestScore := 0

	for _, ser := range seriesList {
		// Direct root folder prefix match
		if strings.TrimSpace(ser.RootFolder) != "" {
			cleanRoot := filepath.Clean(ser.RootFolder)
			seriesDir := filepath.Join(cleanRoot, ser.Title)
			formattedSeriesDir := filepath.Join(cleanRoot, FormatSeriesFolder(naming.SeriesFolderFormat, ser, naming.ReplaceIllegalCharacters))
			if strings.HasPrefix(clean, seriesDir+"/") || strings.HasPrefix(clean, formattedSeriesDir+"/") {
				return ser.ID
			}
		}

		score := 0
		for _, title := range []string{ser.Title, ser.OriginalTitle} {
			t := strings.TrimSpace(title)
			if t == "" {
				continue
			}
			cjk := stripCJKCore(t)
			if len([]rune(cjk)) >= 2 && strings.Contains(haystackCJK, strings.ToLower(cjk)) {
				cand := 100 + len([]rune(cjk))*5
				if cand > score {
					score = cand
				}
				continue
			}
			words := tokenWords(t)
			if len(words) == 0 {
				continue
			}
			matched := 0
			for _, w := range words {
				if strings.Contains(haystack, w) {
					matched++
				}
			}
			if matched == len(words) {
				cand := 80 + len(words)*5
				if cand > score {
					score = cand
				}
			} else if len(words) >= 3 && matched >= len(words)-1 {
				cand := 55 + matched*4
				if cand > score {
					score = cand
				}
			}
		}

		if score > bestScore {
			bestScore = score
			bestID = ser.ID
		}
	}

	return bestID
}

func normalizeBindMode(mode model.ManualBindMode) model.ManualBindMode {
	switch strings.ToLower(strings.TrimSpace(string(mode))) {
	case string(model.ManualBindHardlink):
		return model.ManualBindHardlink
	case string(model.ManualBindCopy):
		return model.ManualBindCopy
	case string(model.ManualBindMove):
		return model.ManualBindMove
	default:
		return model.ManualBindInPlace
	}
}

func computeFileSizeGB(sizeBytes int64) float64 {
	if sizeBytes <= 0 {
		return 0
	}
	gb := math.Round((float64(sizeBytes)/(1024*1024*1024))*100) / 100
	if gb < 0.01 {
		return 0.01
	}
	return gb
}

func detectLocalFileGroup(fileName string) string {
	grp := indexer.ExtractReleaseGroup(fileName)
	if grp == "" || grp == "WEB" {
		lower := strings.ToLower(fileName)
		if !strings.Contains(lower, "web") {
			return "LOCAL"
		}
	}
	return grp
}

func collectMediaFilesFromDir(rootDir string, recursive bool, mediaOnly bool, maxFiles int) ([]string, error) {
	cleanDir := filepath.Clean(strings.TrimSpace(rootDir))
	info, err := os.Stat(cleanDir)
	if err != nil {
		return nil, fmt.Errorf("%w: 本地目录不存在或无法访问 (%s)", ErrValidation, cleanDir)
	}
	if !info.IsDir() {
		return []string{cleanDir}, nil
	}

	hasFileLimit := maxFiles > 0
	out := make([]string, 0, 32)
	seenDirs := make(map[string]bool)

	var walkDepth func(cur string, depth int)
	walkDepth = func(cur string, depth int) {
		if hasFileLimit && len(out) >= maxFiles {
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
			if hasFileLimit && len(out) >= maxFiles {
				return
			}
			name := de.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			full := filepath.Join(cur, name)
			st, sErr := os.Stat(full)
			if sErr != nil {
				continue
			}
			if st.IsDir() {
				if recursive && depth < 16 {
					walkDepth(full, depth+1)
				}
				continue
			}
			if mediaOnly && !IsMediaFile(name) {
				continue
			}
			out = append(out, full)
		}
	}

	walkDepth(cleanDir, 0)
	return out, nil
}

// PreviewManualBind inspects local files or scans a local directory and proposes series/season/episode mappings.
func (s *Service) PreviewManualBind(req model.ManualBindPreviewRequest) ([]model.ManualBindCandidate, error) {
	s.mu.RLock()
	seriesList := append([]model.Series(nil), s.state.Workspace.Series...)
	naming := s.state.Workspace.Naming
	s.mu.RUnlock()

	mode := normalizeBindMode(req.Mode)
	seenPaths := make(map[string]bool)
	targetFiles := make([]string, 0, len(req.FilePaths)+16)

	for _, raw := range req.FilePaths {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if !strings.HasPrefix(trimmed, "/") {
			trimmed = "/" + trimmed
		}
		clean := filepath.Clean(trimmed)
		info, err := os.Stat(clean)
		if err != nil {
			return nil, fmt.Errorf("%w: 未找到本地文件 %s", ErrValidation, clean)
		}
		if info.IsDir() {
			scanned, sErr := collectMediaFilesFromDir(clean, req.Recursive, true, 0)
			if sErr != nil {
				return nil, sErr
			}
			for _, sf := range scanned {
				if !seenPaths[sf] {
					seenPaths[sf] = true
					targetFiles = append(targetFiles, sf)
				}
			}
			continue
		}
		if !seenPaths[clean] {
			seenPaths[clean] = true
			targetFiles = append(targetFiles, clean)
		}
	}

	if strings.TrimSpace(req.DirPath) != "" {
		rawDir := strings.TrimSpace(req.DirPath)
		if !strings.HasPrefix(rawDir, "/") {
			rawDir = "/" + rawDir
		}
		mediaOnly := req.MediaOnly
		if len(req.FilePaths) == 0 && !req.MediaOnly {
			// Default directory scans to media video files unless caller explicitly passed files
			mediaOnly = true
		}
		scanned, err := collectMediaFilesFromDir(rawDir, req.Recursive, mediaOnly, 0)
		if err != nil {
			return nil, err
		}
		for _, sf := range scanned {
			if !seenPaths[sf] {
				seenPaths[sf] = true
				targetFiles = append(targetFiles, sf)
			}
		}
	}

	seriesMap := make(map[string]model.Series, len(seriesList))
	for _, ser := range seriesList {
		seriesMap[ser.ID] = ser
	}
	boundMap := indexBoundFiles(seriesList)

	candidates := make([]model.ManualBindCandidate, 0, len(targetFiles))
	singleExactEpisode := len(targetFiles) == 1 && strings.TrimSpace(req.SeriesID) != "" && strings.TrimSpace(req.EpisodeID) != ""

	for _, fp := range targetFiles {
		info, err := os.Stat(fp)
		if err != nil || info.IsDir() {
			continue
		}
		fileName := filepath.Base(fp)
		sizeBytes := info.Size()
		qual := indexer.ParseQuality(fileName)
		grp := detectLocalFileGroup(fileName)

		matchedSeriesID := strings.TrimSpace(req.SeriesID)
		if matchedSeriesID == "" {
			matchedSeriesID = MatchSeriesFromPathWithNaming(fp, seriesList, naming)
		}

		defaultSeason := 1
		if ser, ok := seriesMap[matchedSeriesID]; ok && len(ser.Seasons) == 1 {
			defaultSeason = ser.Seasons[0].SeasonNumber
		}

		var matchedSeason, matchedEpisode int
		var matchedEpisodeID, confidence string

		if singleExactEpisode {
			if ser, ok := seriesMap[matchedSeriesID]; ok {
				for _, sea := range ser.Seasons {
					for _, ep := range sea.Episodes {
						if ep.ID == req.EpisodeID {
							matchedSeason = ep.SeasonNumber
							matchedEpisode = ep.EpisodeNumber
							matchedEpisodeID = ep.ID
							confidence = "exact"
							break
						}
					}
				}
			}
		}

		if confidence == "" {
			sn, en, conf := ParseSeasonEpisodeFromPath(fp, defaultSeason)
			matchedSeason = sn
			matchedEpisode = en
			confidence = conf

			if ser, ok := seriesMap[matchedSeriesID]; ok && en > 0 {
				for _, sea := range ser.Seasons {
					if sea.SeasonNumber == sn {
						for _, ep := range sea.Episodes {
							if ep.EpisodeNumber == en {
								matchedEpisodeID = ep.ID
								break
							}
						}
					}
				}
			}
		}

		var alreadyBoundTo string
		if bm, ok := boundMap[fp]; ok {
			alreadyBoundTo = fmt.Sprintf("《%s》%s", bm.seriesTitle, bm.episodeCode)
		}

		previewPath := fp
		if mode != model.ManualBindInPlace && matchedSeriesID != "" && matchedEpisode > 0 {
			if ser, ok := seriesMap[matchedSeriesID]; ok && strings.TrimSpace(ser.RootFolder) != "" {
				sampleEp := model.Episode{
					SeasonNumber:  maxInt(0, matchedSeason),
					EpisodeNumber: matchedEpisode,
					Title:         fmt.Sprintf("第 %d 集", matchedEpisode),
				}
				if matchedEpisodeID != "" {
					for _, sea := range ser.Seasons {
						for _, ep := range sea.Episodes {
							if ep.ID == matchedEpisodeID {
								sampleEp = ep
								break
							}
						}
					}
				}
				_, _, previewPath = BuildEpisodeFilePathWithExt(
					ser,
					sampleEp,
					qual,
					grp,
					fileName,
					filepath.Ext(fp),
					naming,
				)
			}
		}

		candidates = append(candidates, model.ManualBindCandidate{
			FilePath:          fp,
			FileName:          fileName,
			SizeBytes:         sizeBytes,
			SizeGB:            computeFileSizeGB(sizeBytes),
			IsMediaFile:       IsMediaFile(fileName),
			DetectedQuality:   qual,
			DetectedGroup:     grp,
			MatchedSeriesID:   matchedSeriesID,
			MatchedSeason:     matchedSeason,
			MatchedEpisode:    matchedEpisode,
			MatchedEpisodeID:  matchedEpisodeID,
			MatchConfidence:   confidence,
			AlreadyBoundTo:    alreadyBoundTo,
			TargetPreviewPath: previewPath,
		})
	}

	return candidates, nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func organizeLocalMediaFile(srcPath, dstPath string, mode model.ManualBindMode, allowMoveSource bool) (string, error) {
	cleanSrc := filepath.Clean(srcPath)
	if mode == model.ManualBindInPlace {
		return cleanSrc, nil
	}

	cleanDst := filepath.Clean(dstPath)
	if cleanSrc == cleanDst {
		return cleanDst, nil
	}

	dstDir := filepath.Dir(cleanDst)
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return "", fmt.Errorf("%w: 无法创建目标媒体库目录 %s（请确认剧集根目录为本地可写路径，或改用「原位直连绑定」）", ErrValidation, dstDir)
	}

	srcInfo, err := os.Stat(cleanSrc)
	if err != nil {
		return "", fmt.Errorf("%w: 读取本地源文件失败 (%v)", ErrValidation, err)
	}

	// If destination exists and points to the exact same inode as source, hardlink/move is already satisfied
	if dstInfo, dErr := os.Stat(cleanDst); dErr == nil {
		if os.SameFile(srcInfo, dstInfo) {
			if mode == model.ManualBindMove && allowMoveSource && cleanSrc != cleanDst {
				_ = os.Remove(cleanSrc)
			}
			return cleanDst, nil
		}
		if err := os.Remove(cleanDst); err != nil {
			return "", fmt.Errorf("%w: 无法覆盖已有目标文件 %s (%v)", ErrValidation, cleanDst, err)
		}
	}

	switch mode {
	case model.ManualBindHardlink:
		if err := os.Link(cleanSrc, cleanDst); err != nil {
			if isCrossDeviceErr(err) {
				return "", fmt.Errorf("%w: 源文件与媒体库根目录位于不同磁盘分区，系统不支持跨分区硬链接；请改用「原位直连绑定」或「复制/移动入库」", ErrValidation)
			}
			return "", fmt.Errorf("%w: 创建硬链接失败 (%v)", ErrValidation, err)
		}
		return cleanDst, nil

	case model.ManualBindCopy:
		if err := copyFileAtomic(cleanSrc, cleanDst, srcInfo.Mode().Perm()); err != nil {
			return "", fmt.Errorf("%w: 复制文件至媒体库失败 (%v)", ErrValidation, err)
		}
		return cleanDst, nil

	case model.ManualBindMove:
		if !allowMoveSource {
			// Same source file is bound to multiple episodes in one batch: copy for earlier items, move on last
			if err := copyFileAtomic(cleanSrc, cleanDst, srcInfo.Mode().Perm()); err != nil {
				return "", fmt.Errorf("%w: 多集共用源文件复制失败 (%v)", ErrValidation, err)
			}
			return cleanDst, nil
		}
		if err := os.Rename(cleanSrc, cleanDst); err != nil {
			if isCrossDeviceErr(err) {
				if cErr := copyFileAtomic(cleanSrc, cleanDst, srcInfo.Mode().Perm()); cErr != nil {
					return "", fmt.Errorf("%w: 跨分区移动文件失败 (%v)", ErrValidation, cErr)
				}
				_ = os.Remove(cleanSrc)
				return cleanDst, nil
			}
			return "", fmt.Errorf("%w: 移动文件至媒体库失败 (%v)", ErrValidation, err)
		}
		return cleanDst, nil

	default:
		return cleanSrc, nil
	}
}

type validatedBindPlan struct {
	item         model.ManualBindItemInput
	cleanSrc     string
	sizeBytes    int64
	sizeGB       float64
	quality      model.QualityTier
	releaseGroup string
	isLastForSrc bool
}

// ManualBindFiles binds one or more local files to specific series episodes (with optional hardlink/copy/move organization).
func (s *Service) ManualBindFiles(req model.ManualBindRequest) (model.ManualBindResponse, error) {
	return s.manualBindFilesWithSource(req, "本地手动绑定", true)
}

func (s *Service) manualBindFilesWithSource(req model.ManualBindRequest, sourceLabel string, emitNotification bool) (model.ManualBindResponse, error) {
	if strings.TrimSpace(sourceLabel) == "" {
		sourceLabel = "本地手动绑定"
	}
	if len(req.Items) == 0 {
		return model.ManualBindResponse{}, fmt.Errorf("%w: 请至少选择一个需要绑定的本地文件", ErrValidation)
	}

	mode := normalizeBindMode(req.Mode)

	// Pre-validate all file paths & quality tiers before acquiring write lock or touching disk
	plans := make([]validatedBindPlan, 0, len(req.Items))
	lastOccurrenceBySrc := make(map[string]int, len(req.Items))

	for idx, rawItem := range req.Items {
		rawPath := strings.TrimSpace(rawItem.FilePath)
		if rawPath == "" || !strings.HasPrefix(rawPath, "/") {
			return model.ManualBindResponse{}, fmt.Errorf("%w: 本地文件路径必须为以 / 开头的绝对路径", ErrValidation)
		}
		cleanSrc := filepath.Clean(rawPath)
		info, err := os.Stat(cleanSrc)
		if err != nil {
			return model.ManualBindResponse{}, fmt.Errorf("%w: 本地文件不存在或无读取权限：%s", ErrValidation, cleanSrc)
		}
		if info.IsDir() {
			return model.ManualBindResponse{}, fmt.Errorf("%w: 路径 %s 是文件夹，请选择具体的视频文件", ErrValidation, cleanSrc)
		}
		if strings.TrimSpace(rawItem.SeriesID) == "" {
			return model.ManualBindResponse{}, fmt.Errorf("%w: 请为文件「%s」指定目标剧集", ErrValidation, filepath.Base(cleanSrc))
		}
		if strings.TrimSpace(rawItem.EpisodeID) == "" && rawItem.EpisodeNumber <= 0 {
			return model.ManualBindResponse{}, fmt.Errorf("%w: 请为文件「%s」选择目标分集或填写有效集号", ErrValidation, filepath.Base(cleanSrc))
		}
		if rawItem.SeasonNumber < 0 {
			return model.ManualBindResponse{}, fmt.Errorf("%w: 季号不能小于 0", ErrValidation)
		}

		qual := rawItem.Quality
		if qual == "" || model.QualityRank[qual] == 0 {
			qual = indexer.ParseQuality(filepath.Base(cleanSrc))
		}
		grp := strings.TrimSpace(rawItem.ReleaseGroup)
		if grp == "" {
			grp = detectLocalFileGroup(filepath.Base(cleanSrc))
		}

		lastOccurrenceBySrc[cleanSrc] = idx
		plans = append(plans, validatedBindPlan{
			item:         rawItem,
			cleanSrc:     cleanSrc,
			sizeBytes:    info.Size(),
			sizeGB:       computeFileSizeGB(info.Size()),
			quality:      qual,
			releaseGroup: grp,
		})
	}

	for idx := range plans {
		plans[idx].isLastForSrc = lastOccurrenceBySrc[plans[idx].cleanSrc] == idx
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	// Verify all referenced series exist before mutating files on disk
	seriesIdxMap := make(map[string]int, len(s.state.Workspace.Series))
	for i, ser := range s.state.Workspace.Series {
		seriesIdxMap[ser.ID] = i
	}
	for _, pl := range plans {
		sIdx, exists := seriesIdxMap[pl.item.SeriesID]
		if !exists {
			return model.ManualBindResponse{}, fmt.Errorf("%w: 未找到目标剧集 (%s)", ErrNotFound, pl.item.SeriesID)
		}
		ser := s.state.Workspace.Series[sIdx]
		if mode != model.ManualBindInPlace && strings.TrimSpace(ser.RootFolder) == "" {
			return model.ManualBindResponse{}, fmt.Errorf("%w: 剧集《%s》尚未配置根目录，无法执行整理入库；请改用「原位直连绑定」或先为剧集设置根目录", ErrValidation, ser.Title)
		}
		if strings.TrimSpace(pl.item.EpisodeID) != "" {
			foundEp := false
			for _, sea := range ser.Seasons {
				for _, ep := range sea.Episodes {
					if ep.ID == pl.item.EpisodeID {
						foundEp = true
						break
					}
				}
			}
			if !foundEp {
				return model.ManualBindResponse{}, fmt.Errorf("%w: 在《%s》中未找到指定分集 (%s)", ErrNotFound, ser.Title, pl.item.EpisodeID)
			}
		}
	}

	loc, _ := s.primaryLocationLocked()
	now := time.Now().In(loc)
	nowLabel := FormatLocalTimestamp(now)
	results := make([]model.ManualBindItemResult, 0, len(plans))
	boundEpisodeIDs := make(map[string]bool, len(plans))

	modeLabel := map[model.ManualBindMode]string{
		model.ManualBindInPlace:  "手动原位直连绑定",
		model.ManualBindHardlink: "手动硬链接整理入库",
		model.ManualBindCopy:     "手动复制重命名入库",
		model.ManualBindMove:     "手动移动重命名入库",
	}[mode]

	for _, pl := range plans {
		sIdx := seriesIdxMap[pl.item.SeriesID]
		ser := &s.state.Workspace.Series[sIdx]

		var targetSeasonIdx = -1
		var targetEpIdx = -1
		var createdSlot bool

		if strings.TrimSpace(pl.item.EpisodeID) != "" {
			for j := range ser.Seasons {
				for k := range ser.Seasons[j].Episodes {
					if ser.Seasons[j].Episodes[k].ID == pl.item.EpisodeID {
						targetSeasonIdx = j
						targetEpIdx = k
						break
					}
				}
				if targetSeasonIdx != -1 {
					break
				}
			}
		} else {
			sn := pl.item.SeasonNumber
			en := pl.item.EpisodeNumber
			for j := range ser.Seasons {
				if ser.Seasons[j].SeasonNumber == sn {
					targetSeasonIdx = j
					for k := range ser.Seasons[j].Episodes {
						if ser.Seasons[j].Episodes[k].EpisodeNumber == en {
							targetEpIdx = k
							break
						}
					}
					break
				}
			}

			if targetSeasonIdx == -1 {
				newSeason := model.Season{
					SeasonNumber: sn,
					Monitored:    ser.Monitored,
					Episodes:     []model.Episode{},
				}
				ser.Seasons = append(ser.Seasons, newSeason)
				sort.Slice(ser.Seasons, func(a, b int) bool {
					return ser.Seasons[a].SeasonNumber < ser.Seasons[b].SeasonNumber
				})
				for j := range ser.Seasons {
					if ser.Seasons[j].SeasonNumber == sn {
						targetSeasonIdx = j
						break
					}
				}
			}

			if targetEpIdx == -1 {
				epTitle := strings.TrimSpace(pl.item.EpisodeTitle)
				if epTitle == "" {
					switch {
					case strings.EqualFold(strings.TrimSpace(ser.MediaType), "manga") || ser.SeriesType == model.SeriesManga:
						epTitle = fmt.Sprintf("第 %d 话", en)
					case strings.EqualFold(strings.TrimSpace(ser.MediaType), "movie"):
						epTitle = ser.Title + " (正片)"
					default:
						epTitle = fmt.Sprintf("第 %d 集", en)
					}
				}
				epID := fmt.Sprintf("ep-%s-s%de%d", ser.ID, sn, en)
				// Ensure unique episode ID
				for _, existingEp := range ser.Seasons[targetSeasonIdx].Episodes {
					if existingEp.ID == epID {
						epID = security.GenerateID(fmt.Sprintf("ep-s%de%d", sn, en))
						break
					}
				}
				inferredAirDate := ""
				if m := reAirDateToken.FindStringSubmatch(filepath.Base(pl.cleanSrc)); len(m) == 4 {
					inferredAirDate = fmt.Sprintf("%s-%s-%s", m[1], m[2], m[3])
				}
				newEp := model.Episode{
					ID:            epID,
					SeasonNumber:  sn,
					EpisodeNumber: en,
					Title:         epTitle,
					AirDate:       inferredAirDate,
					Monitored:     ser.Seasons[targetSeasonIdx].Monitored,
					Status:        model.EpisodeMissing,
				}
				ser.Seasons[targetSeasonIdx].Episodes = append(ser.Seasons[targetSeasonIdx].Episodes, newEp)
				sort.Slice(ser.Seasons[targetSeasonIdx].Episodes, func(a, b int) bool {
					return ser.Seasons[targetSeasonIdx].Episodes[a].EpisodeNumber < ser.Seasons[targetSeasonIdx].Episodes[b].EpisodeNumber
				})
				for k := range ser.Seasons[targetSeasonIdx].Episodes {
					if ser.Seasons[targetSeasonIdx].Episodes[k].ID == epID {
						targetEpIdx = k
						break
					}
				}
				createdSlot = true
			}
		}

		ep := &ser.Seasons[targetSeasonIdx].Episodes[targetEpIdx]

		finalPath := pl.cleanSrc
		if mode != model.ManualBindInPlace {
			_, _, dstFullPath := BuildEpisodeFilePathWithExt(
				*ser,
				*ep,
				pl.quality,
				pl.releaseGroup,
				filepath.Base(pl.cleanSrc),
				filepath.Ext(pl.cleanSrc),
				s.state.Workspace.Naming,
			)
			organized, oErr := organizeLocalMediaFile(pl.cleanSrc, dstFullPath, mode, pl.isLastForSrc)
			if oErr != nil {
				return model.ManualBindResponse{}, oErr
			}
			finalPath = organized
		}

		wasDownloaded := ep.Status == model.EpisodeDownloaded && ep.Quality != ""
		isUpgrade := wasDownloaded && model.QualityRank[pl.quality] > model.QualityRank[ep.Quality]
		oldQuality := ep.Quality
		oldSize := ep.SizeGB

		ep.Status = model.EpisodeDownloaded
		ep.Quality = pl.quality
		ep.SizeGB = pl.sizeGB
		ep.ReleaseGroup = pl.releaseGroup
		ep.FilePath = finalPath
		ep.ManualInPlace = mode == model.ManualBindInPlace
		ser.LastRefreshedAt = nowLabel

		boundEpisodeIDs[ep.ID] = true

		// Adjust simulated virtual root folder disk space if applicable
		deltaGB := pl.sizeGB - oldSize
		for rfIdx := range s.state.Workspace.RootFolders {
			if s.state.Workspace.RootFolders[rfIdx].Path == ser.RootFolder && s.state.Workspace.RootFolders[rfIdx].IsSimulated {
				nextFree := math.Max(0, s.state.Workspace.RootFolders[rfIdx].FreeSpaceGB-deltaGB)
				s.state.Workspace.RootFolders[rfIdx].FreeSpaceGB = math.Round(nextFree*100) / 100
			}
		}

		epCode := FormatEpisodeCode(ep.SeasonNumber, ep.EpisodeNumber)
		evtType := model.HistoryImported
		detail := fmt.Sprintf("%s：%s", modeLabel, finalPath)
		if mode != model.ManualBindInPlace && finalPath != pl.cleanSrc {
			detail = fmt.Sprintf("%s：%s → %s", modeLabel, filepath.Base(pl.cleanSrc), finalPath)
		}
		if isUpgrade {
			evtType = model.HistoryUpgraded
			detail = fmt.Sprintf("%s并升级画质 (%s → %s)：%s", modeLabel, oldQuality, pl.quality, finalPath)
		}

		hist := model.HistoryRecord{
			ID:             security.GenerateID("hist"),
			SeriesID:       ser.ID,
			SeriesTitle:    ser.Title,
			SeasonNumber:   ep.SeasonNumber,
			EpisodeNumber:  ep.EpisodeNumber,
			EpisodeTitle:   ep.Title,
			EventType:      evtType,
			Quality:        pl.quality,
			SourceTitle:    filepath.Base(pl.cleanSrc),
			Indexer:        sourceLabel,
			DownloadClient: modeLabel,
			Timestamp:      nowLabel,
			Details:        detail,
		}
		s.state.Workspace.History = append([]model.HistoryRecord{hist}, s.state.Workspace.History...)

		results = append(results, model.ManualBindItemResult{
			SeriesID:      ser.ID,
			SeriesTitle:   ser.Title,
			EpisodeID:     ep.ID,
			SeasonNumber:  ep.SeasonNumber,
			EpisodeNumber: ep.EpisodeNumber,
			EpisodeCode:   epCode,
			SourcePath:    pl.cleanSrc,
			BoundPath:     finalPath,
			Quality:       pl.quality,
			ReleaseGroup:  pl.releaseGroup,
			SizeGB:        pl.sizeGB,
			CreatedSlot:   createdSlot,
		})
	}

	// Remove any active download queue items whose episodes were just manually bound
	if len(s.state.Workspace.Queue) > 0 && len(boundEpisodeIDs) > 0 {
		filteredQueue := make([]model.QueueItem, 0, len(s.state.Workspace.Queue))
		for _, q := range s.state.Workspace.Queue {
			if !boundEpisodeIDs[q.EpisodeID] {
				filteredQueue = append(filteredQueue, q)
			}
		}
		s.state.Workspace.Queue = filteredQueue
	}

	// Refresh real disk space stats on physical root folders
	for i := range s.state.Workspace.RootFolders {
		s.state.Workspace.RootFolders[i] = ProbeRootFolder(s.state.Workspace.RootFolders[i], s.state.Workspace.Series)
	}

	if emitNotification {
		if len(results) == 1 {
			r := results[0]
			s.pushNotificationLocked(
				"import",
				fmt.Sprintf("已手动绑定《%s》%s", r.SeriesTitle, r.EpisodeCode),
				fmt.Sprintf("%s (%s, %.2f GB)", r.BoundPath, r.Quality, r.SizeGB),
				r.SeriesID,
			)
		} else if len(results) > 1 {
			first := results[0]
			s.pushNotificationLocked(
				"import",
				fmt.Sprintf("批量手动绑定完成（共 %d 集）", len(results)),
				fmt.Sprintf("已通过「%s」将 %d 个本地视频文件绑定至《%s》等剧集", modeLabel, len(results), first.SeriesTitle),
				first.SeriesID,
			)
		}
	}

	if err := s.persistLocked(); err != nil {
		return model.ManualBindResponse{}, err
	}

	resp := model.ManualBindResponse{
		BoundCount: len(results),
		Mode:       mode,
		Results:    results,
	}
	s.broadcastState("workspace_updated", map[string]any{"manualBound": len(results)})
	return resp, nil
}
