package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"jumai/internal/model"
)

func sameCleanSlashPath(a, b string) bool {
	ca := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(a), "\\", "/"), "/")
	cb := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(b), "\\", "/"), "/")
	if ca == "" || cb == "" {
		return false
	}
	return filepath.Clean(ca) == filepath.Clean(cb) || strings.EqualFold(filepath.Clean(ca), filepath.Clean(cb))
}

// DownloadResolveContext carries library isolation boundaries so download resolution can never
// scan library root folders or link an unrelated / already-bound media library episode file.
type DownloadResolveContext struct {
	LibraryRoots            []string
	ProtectedSeriesDirs     []string
	BoundEpisodeFiles       map[string]string
	AllowSharedSaveFallback bool
}

func isPathEqualOrInsideDir(targetPath, dirPath string) bool {
	if targetPath == "" || dirPath == "" || dirPath == "." {
		return false
	}
	ct := filepath.Clean(targetPath)
	cd := filepath.Clean(dirPath)
	if cd == "/" {
		return true
	}
	return ct == cd || strings.HasPrefix(ct, cd+string(os.PathSeparator))
}

func isDirLibraryRootOrAncestor(dirPath string, libraryRoots []string) bool {
	cleanDir := filepath.Clean(strings.TrimSpace(dirPath))
	if cleanDir == "" || cleanDir == "." || cleanDir == "/" {
		return true
	}
	for _, rawRoot := range libraryRoots {
		if strings.TrimSpace(rawRoot) == "" {
			continue
		}
		lr := filepath.Clean(strings.TrimSpace(rawRoot))
		if lr == "" || lr == "." {
			continue
		}
		// Block if cleanDir IS a library root OR is an ancestor of a library root
		if cleanDir == lr || strings.HasPrefix(lr, cleanDir+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}

func isPathInsideAnyDirList(targetPath string, dirs []string) bool {
	for _, d := range dirs {
		if isPathEqualOrInsideDir(targetPath, d) {
			return true
		}
	}
	return false
}

// expandMappedDownloadPaths generates ordered local candidate paths for a specific file or torrent folder
// reported by a download client, preserving the exact relative filename/subpath from the client's SavePath
// (e.g. handling Docker setups where RemotePath=/downloads -> LocalPath=/media while files reside at /media/downloads/<rel>).
func expandMappedDownloadPaths(
	dc model.DownloadClient,
	rawTargetPath string,
	rawSaveRoot string,
	libraryRoots []string,
) []string {
	trimmed := strings.TrimSpace(rawTargetPath)
	if trimmed == "" {
		return nil
	}
	seen := make(map[string]bool)
	out := make([]string, 0, 6)
	addPath := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		if clean == "" || clean == "." || clean == "/" || seen[clean] {
			return
		}
		seen[clean] = true
		out = append(out, clean)
	}

	// 1. Direct RemotePath -> LocalPath mapping
	addPath(MapDownloadClientPath(dc, trimmed))

	// 2. Exact relative-path preservation against SavePath / LocalPath / Docker media root
	normTarget := strings.TrimRight(strings.ReplaceAll(trimmed, "\\", "/"), "/")
	for _, rawBase := range []string{rawSaveRoot, dc.SavePath, dc.RemotePath} {
		normBase := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(rawBase), "\\", "/"), "/")
		if normBase == "" || normBase == "/" {
			continue
		}
		if len(normTarget) <= len(normBase) ||
			!strings.EqualFold(normTarget[:len(normBase)], normBase) ||
			normTarget[len(normBase)] != '/' {
			continue
		}
		relSlash := strings.TrimLeft(normTarget[len(normBase):], "/")
		if relSlash == "" || relSlash == "." {
			continue
		}
		relOS := filepath.FromSlash(relSlash)
		baseFolderName := filepath.Base(filepath.Clean(normBase))
		validBaseFolder := baseFolderName != "" && baseFolderName != "." && baseFolderName != "/"

		if localP := strings.TrimSpace(dc.LocalPath); localP != "" {
			addPath(filepath.Join(localP, relOS))
			if validBaseFolder {
				addPath(filepath.Join(localP, baseFolderName, relOS))
			}
		}
		if dcSave := strings.TrimSpace(dc.SavePath); dcSave != "" {
			mappedSave := MapDownloadClientPath(dc, dcSave)
			if mappedSave != "" {
				addPath(filepath.Join(mappedSave, relOS))
				if validBaseFolder {
					addPath(filepath.Join(mappedSave, baseFolderName, relOS))
				}
			}
		}
		if validBaseFolder {
			for _, lr := range libraryRoots {
				cleanLR := strings.TrimSpace(lr)
				if cleanLR != "" {
					addPath(filepath.Join(cleanLR, baseFolderName, relOS))
				}
			}
		}
	}

	return out
}

func defaultDownloadResolveContext(ser model.Series) DownloadResolveContext {
	var roots []string
	var protected []string
	bound := make(map[string]string)
	if rf := strings.TrimSpace(ser.RootFolder); rf != "" {
		roots = append(roots, filepath.Clean(rf))
	}
	for _, sea := range ser.Seasons {
		for _, otherEp := range sea.Episodes {
			if otherEp.Status == model.EpisodeDownloaded && strings.TrimSpace(otherEp.FilePath) != "" {
				cleanFP := filepath.Clean(strings.TrimSpace(otherEp.FilePath))
				bound[cleanFP] = otherEp.ID
				if len(roots) > 0 && isPathInsideAnyDirList(cleanFP, roots) {
					protected = append(protected, filepath.Dir(cleanFP))
				}
			}
		}
	}
	return DownloadResolveContext{
		LibraryRoots:            roots,
		ProtectedSeriesDirs:     protected,
		BoundEpisodeFiles:       bound,
		AllowSharedSaveFallback: true,
	}
}

// ResolveCompletedVideoFile finds the actual downloaded video file on disk for a completed QueueItem.
func ResolveCompletedVideoFile(
	dc model.DownloadClient,
	item model.QueueItem,
	ser model.Series,
	ep model.Episode,
) (string, error) {
	return ResolveCompletedVideoFileWithContext(dc, item, ser, ep, defaultDownloadResolveContext(ser))
}

// ResolveCompletedVideoFileWithContext locates the physical downloaded video file belonging strictly to item,
// enforcing library-folder isolation and series-title checks so unrelated shows in /media or shared download folders
// can never be mistakenly hardlinked.
func ResolveCompletedVideoFileWithContext(
	dc model.DownloadClient,
	item model.QueueItem,
	ser model.Series,
	ep model.Episode,
	rctx DownloadResolveContext,
) (string, error) {
	isValidDownloadVideoFile := func(cleanPath string) bool {
		info, err := os.Stat(cleanPath)
		if err != nil || info.IsDir() {
			return false
		}
		name := filepath.Base(cleanPath)
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "._") || !IsMediaVideoFile(name) {
			return false
		}
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		if reSkipSampleFile.MatchString(stem) {
			return false
		}
		// Guard against incomplete Aria2 downloads still holding a .aria2 control file
		if _, ariaErr := os.Stat(cleanPath + ".aria2"); ariaErr == nil {
			return false
		}
		// Never steal a physical file already bound to another library episode
		if rctx.BoundEpisodeFiles != nil {
			if ownerID, bound := rctx.BoundEpisodeFiles[cleanPath]; bound && ownerID != "" {
				if ownerID != ep.ID {
					return false
				}
				// Even for the same episode (e.g. quality upgrade), don't re-pick its old archived library file
				if isPathInsideAnyDirList(cleanPath, rctx.ProtectedSeriesDirs) {
					return false
				}
			}
		}
		// Never pick files sitting inside protected media library series/season folders
		if isPathInsideAnyDirList(cleanPath, rctx.ProtectedSeriesDirs) {
			return false
		}
		return true
	}

	matchEpisodeFromTaskVideos := func(videos []string, requireSeriesTitle bool, containerRoot string) (string, bool) {
		if len(videos) == 0 {
			return "", false
		}
		var epMatched []string
		for _, vf := range videos {
			if requireSeriesTitle {
				titleOK := filenameMatchesSeriesTitle(filepath.Base(vf), ser)
				if !titleOK && containerRoot != "" {
					parentDir := filepath.Dir(vf)
					if filepath.Clean(parentDir) != filepath.Clean(containerRoot) {
						titleOK = filenameMatchesSeriesTitle(filepath.Base(parentDir), ser)
					}
				}
				if !titleOK {
					continue
				}
			}
			if sn, en, ok := ParseVideoFilenameEpisode(vf, ser, !requireSeriesTitle); ok && sn == ep.SeasonNumber && en == ep.EpisodeNumber {
				epMatched = append(epMatched, vf)
				continue
			}
			if sn, en, conf := ParseSeasonEpisodeFromPath(vf, ep.SeasonNumber); conf != "unmatched" && sn == ep.SeasonNumber && en == ep.EpisodeNumber {
				epMatched = append(epMatched, vf)
			}
		}
		if len(epMatched) > 0 {
			return pickLargestFile(epMatched), true
		}
		return "", false
	}

	isSingleVideoSafeForEpisode := func(vf string) bool {
		if strings.EqualFold(strings.TrimSpace(ser.MediaType), "movie") {
			return true
		}
		// Reject if the single video explicitly parses to a DIFFERENT season/episode
		if sn, en, conf := ParseSeasonEpisodeFromPath(vf, ep.SeasonNumber); conf == "parsed" {
			if sn != ep.SeasonNumber || en != ep.EpisodeNumber {
				return false
			}
		}
		return true
	}

	baseSaveRaw := strings.TrimSpace(item.SavePath)
	if baseSaveRaw == "" {
		baseSaveRaw = strings.TrimSpace(dc.SavePath)
	}

	var checkedPaths []string
	recordChecked := func(p string) {
		for _, existing := range checkedPaths {
			if existing == p {
				return
			}
		}
		checkedPaths = append(checkedPaths, p)
	}

	// 1. Authoritative Torrent/Task File List from Download Client RPC (qBittorrent / Transmission / Aria2 / Deluge)
	if len(item.TaskFiles) > 0 {
		var validTaskVideos []string
		seenTaskVid := make(map[string]bool)
		for _, rawTF := range item.TaskFiles {
			cleanTF := strings.TrimSpace(rawTF)
			if cleanTF == "" {
				continue
			}
			fullRaw := cleanTF
			if !strings.HasPrefix(cleanTF, "/") && !strings.Contains(cleanTF, ":\\") && baseSaveRaw != "" {
				fullRaw = strings.TrimRight(strings.ReplaceAll(baseSaveRaw, "\\", "/"), "/") + "/" + strings.TrimLeft(strings.ReplaceAll(cleanTF, "\\", "/"), "/")
			}
			for _, cand := range expandMappedDownloadPaths(dc, fullRaw, baseSaveRaw, rctx.LibraryRoots) {
				recordChecked(cand)
				if !seenTaskVid[cand] && isValidDownloadVideoFile(cand) {
					seenTaskVid[cand] = true
					validTaskVideos = append(validTaskVideos, cand)
					break
				}
			}
		}
		if len(validTaskVideos) > 0 {
			if chosen, ok := matchEpisodeFromTaskVideos(validTaskVideos, false, ""); ok {
				return chosen, nil
			}
			if len(validTaskVideos) == 1 && isSingleVideoSafeForEpisode(validTaskVideos[0]) {
				return validTaskVideos[0], nil
			}
		}
	}

	// 2. Explicit ContentPath reported by Download Client RPC (distinct from shared global SavePath)
	rawContent := strings.TrimSpace(item.ContentPath)
	hasSpecificContentPath := rawContent != "" &&
		!sameCleanSlashPath(rawContent, item.SavePath) &&
		!sameCleanSlashPath(rawContent, dc.SavePath)

	sharedSaveRoots := make(map[string]bool)
	for _, sp := range []string{item.SavePath, dc.SavePath} {
		if mapped := MapDownloadClientPath(dc, sp); mapped != "" {
			sharedSaveRoots[filepath.Clean(mapped)] = true
		}
	}
	if lp := strings.TrimSpace(dc.LocalPath); lp != "" {
		sharedSaveRoots[filepath.Clean(lp)] = true
	}

	if hasSpecificContentPath {
		for _, candPath := range expandMappedDownloadPaths(dc, rawContent, baseSaveRaw, rctx.LibraryRoots) {
			recordChecked(candPath)
			info, err := os.Stat(candPath)
			if err != nil {
				// If ContentPath lacked a file extension (e.g. NZB / task title), check exact stem + video ext in same directory
				if filepath.Ext(candPath) == "" || !IsMediaVideoExt(filepath.Ext(candPath)) {
					parentDir := filepath.Dir(candPath)
					wantStem := filepath.Base(candPath)
					if entries, rErr := os.ReadDir(parentDir); rErr == nil {
						for _, de := range entries {
							if de.IsDir() || !IsMediaVideoFile(de.Name()) {
								continue
							}
							stem := strings.TrimSuffix(de.Name(), filepath.Ext(de.Name()))
							if strings.EqualFold(stem, wantStem) {
								exactFile := filepath.Join(parentDir, de.Name())
								if isValidDownloadVideoFile(exactFile) {
									return exactFile, nil
								}
							}
						}
					}
				}
				continue
			}

			if !info.IsDir() {
				if isValidDownloadVideoFile(candPath) {
					return candPath, nil
				}
				continue
			}

			// Dedicated torrent directory: never walk if it is a library root, protected series dir, or shared global SavePath
			if isDirLibraryRootOrAncestor(candPath, rctx.LibraryRoots) ||
				isPathInsideAnyDirList(candPath, rctx.ProtectedSeriesDirs) ||
				sharedSaveRoots[candPath] {
				continue
			}

			videoFiles, err := collectVideoCandidatesForImport(candPath, rctx, isValidDownloadVideoFile)
			if err != nil || len(videoFiles) == 0 {
				continue
			}
			if chosen, ok := matchEpisodeFromTaskVideos(videoFiles, false, candPath); ok {
				return chosen, nil
			}
			if len(videoFiles) == 1 && isSingleVideoSafeForEpisode(videoFiles[0]) {
				return videoFiles[0], nil
			}
		}

		// CRITICAL: The download client reported a specific ContentPath, and none of its mapped paths exist or contain a valid video.
		// Never fall back to scanning shared SavePath or /media, which could hardlink another show's file!
		primaryMapped := MapDownloadClientPath(dc, rawContent)
		hint := "请确认下载目录已挂载至剧脉同一存储卷下，并在「下载客户端 → 高级设置」核对远程路径映射 (RemotePath → LocalPath)"
		if primaryMapped != "" && primaryMapped != filepath.Clean(strings.ReplaceAll(rawContent, "\\", "/")) {
			return "", fmt.Errorf("%w: 本地无法访问下载器上报的文件路径「%s」（映射后路径「%s」不存在）；%s", ErrValidation, rawContent, primaryMapped, hint)
		}
		return "", fmt.Errorf("%w: 本地无法找到下载器上报的落盘文件「%s」；%s", ErrValidation, rawContent, hint)
	}

	if len(item.TaskFiles) > 0 {
		primary := ""
		if len(checkedPaths) > 0 {
			primary = checkedPaths[0]
		}
		hint := "请确认下载目录已挂载至剧脉同一存储卷下，并在「下载客户端 → 高级设置」核对远程路径映射 (RemotePath → LocalPath)"
		return "", fmt.Errorf("%w: 本地无法找到种子文件列表对应的视频文件 (%s)；%s", ErrValidation, primary, hint)
	}

	// 3. Fallback when client did not report a specific ContentPath: check exact task/release stem first,
	// then (if allowed) scan non-library shared SavePath with STRICT series-title + episode matching.
	var saveDirs []string
	addSaveDir := func(raw string) {
		mapped := MapDownloadClientPath(dc, raw)
		if mapped == "" {
			return
		}
		for _, existing := range saveDirs {
			if existing == mapped {
				return
			}
		}
		saveDirs = append(saveDirs, mapped)
	}
	addSaveDir(item.SavePath)
	addSaveDir(dc.SavePath)

	if len(saveDirs) == 0 {
		return "", fmt.Errorf("%w: 下载客户端尚未返回落盘文件路径，请检查客户端保存目录配置", ErrValidation)
	}

	// 3a. Exact stem/subfolder match for ClientTaskName / ReleaseTitle inside SavePath
	taskTitles := make([]string, 0, 2)
	for _, t := range []string{item.ClientTaskName, item.ReleaseTitle} {
		cleanT := strings.TrimSpace(t)
		if cleanT != "" && !strings.ContainsAny(cleanT, "/\\") {
			taskTitles = append(taskTitles, cleanT)
		}
	}
	for _, sDir := range saveDirs {
		recordChecked(sDir)
		for _, title := range taskTitles {
			exactCand := filepath.Join(sDir, title)
			if st, err := os.Stat(exactCand); err == nil {
				if !st.IsDir() && isValidDownloadVideoFile(exactCand) {
					return exactCand, nil
				}
				if st.IsDir() && !isDirLibraryRootOrAncestor(exactCand, rctx.LibraryRoots) && !isPathInsideAnyDirList(exactCand, rctx.ProtectedSeriesDirs) {
					if vids, vErr := collectVideoCandidatesForImport(exactCand, rctx, isValidDownloadVideoFile); vErr == nil && len(vids) > 0 {
						if chosen, ok := matchEpisodeFromTaskVideos(vids, false, exactCand); ok {
							return chosen, nil
						}
						if len(vids) == 1 && isSingleVideoSafeForEpisode(vids[0]) {
							return vids[0], nil
						}
					}
				}
			}
			if entries, rErr := os.ReadDir(sDir); rErr == nil {
				wantStem := strings.TrimSuffix(title, filepath.Ext(title))
				for _, de := range entries {
					if de.IsDir() || !IsMediaVideoFile(de.Name()) {
						continue
					}
					stem := strings.TrimSuffix(de.Name(), filepath.Ext(de.Name()))
					if strings.EqualFold(stem, title) || (wantStem != "" && strings.EqualFold(stem, wantStem)) {
						candFile := filepath.Join(sDir, de.Name())
						if isValidDownloadVideoFile(candFile) {
							return candFile, nil
						}
					}
				}
			}
		}
	}

	// 3b. Shared SavePath scan (STRICTLY blocked on library roots/ancestors, and STRICTLY requires series title + episode match)
	if rctx.AllowSharedSaveFallback {
		for _, sDir := range saveDirs {
			if isDirLibraryRootOrAncestor(sDir, rctx.LibraryRoots) || isPathInsideAnyDirList(sDir, rctx.ProtectedSeriesDirs) {
				continue
			}
			info, err := os.Stat(sDir)
			if err != nil || !info.IsDir() {
				continue
			}
			videoFiles, err := collectVideoCandidatesForImport(sDir, rctx, isValidDownloadVideoFile)
			if err != nil || len(videoFiles) == 0 {
				continue
			}
			if chosen, ok := matchEpisodeFromTaskVideos(videoFiles, true, sDir); ok {
				return chosen, nil
			}
		}
	}

	primaryPath := saveDirs[0]
	if len(checkedPaths) > 0 {
		primaryPath = checkedPaths[0]
	}
	hint := "请确认下载已完成，若下载器运行在 Docker 或远程 NAS，请在「下载客户端 → 高级设置」配置远程路径映射 (RemotePath → LocalPath)"
	return "", fmt.Errorf("%w: 本地无法找到与《%s》%s 匹配的下载完成视频文件 (%s)；%s",
		ErrValidation, ser.Title, FormatEpisodeCode(ep.SeasonNumber, ep.EpisodeNumber), primaryPath, hint)
}

func collectVideoCandidatesForImport(
	rootDir string,
	rctx DownloadResolveContext,
	isValidFile func(string) bool,
) ([]string, error) {
	var videos []string
	cleanRoot := filepath.Clean(rootDir)
	baseDepth := strings.Count(cleanRoot, string(os.PathSeparator))
	err := filepath.WalkDir(cleanRoot, func(p string, d os.DirEntry, wErr error) error {
		if wErr != nil {
			return nil
		}
		cleanP := filepath.Clean(p)
		if d.IsDir() {
			if cleanP != cleanRoot {
				if strings.HasPrefix(d.Name(), ".") || isExtraOrSampleDir(d.Name()) {
					return filepath.SkipDir
				}
				// Never descend into media library root folders or protected series/season folders
				if isDirLibraryRootOrAncestor(cleanP, rctx.LibraryRoots) || isPathInsideAnyDirList(cleanP, rctx.ProtectedSeriesDirs) {
					return filepath.SkipDir
				}
				if strings.Count(cleanP, string(os.PathSeparator))-baseDepth > 2 {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if isValidFile != nil {
			if isValidFile(cleanP) {
				videos = append(videos, cleanP)
			}
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "._") || !IsMediaVideoFile(name) {
			return nil
		}
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		if reSkipSampleFile.MatchString(stem) {
			return nil
		}
		videos = append(videos, cleanP)
		return nil
	})
	return videos, err
}

func pickLargestFile(paths []string) string {
	best := paths[0]
	var bestSize int64 = -1
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil && st.Size() > bestSize {
			bestSize = st.Size()
			best = p
		}
	}
	return best
}

// ImportCompletedVideoAndSidecars physically links, copies, or moves a downloaded video and its matching sidecar subtitles into the library.
func ImportCompletedVideoAndSidecars(
	srcVideoPath string,
	dstVideoPath string,
	moveSource bool,
	renameSidecars bool,
	stopCleanupDir string,
) (methodUsed string, sidecarsCount int, fileSizeBytes int64, err error) {
	cleanSrc := filepath.Clean(srcVideoPath)
	cleanDst := filepath.Clean(dstVideoPath)

	srcInfo, err := os.Stat(cleanSrc)
	if err != nil || srcInfo.IsDir() {
		return "", 0, 0, fmt.Errorf("%w: 下载源文件不存在或不可读 (%s)", ErrValidation, cleanSrc)
	}
	fileSizeBytes = srcInfo.Size()

	type sidecarPair struct {
		src string
		dst string
	}
	var sidecars []sidecarPair
	if renameSidecars {
		srcDir := filepath.Dir(cleanSrc)
		dstDir := filepath.Dir(cleanDst)
		dstStem := strings.TrimSuffix(filepath.Base(cleanDst), filepath.Ext(cleanDst))
		if entries, rErr := os.ReadDir(srcDir); rErr == nil {
			for _, de := range entries {
				if de.IsDir() {
					continue
				}
				if suffix, ok := isSidecarCandidate(cleanSrc, de.Name()); ok {
					sidecars = append(sidecars, sidecarPair{
						src: filepath.Join(srcDir, de.Name()),
						dst: filepath.Join(dstDir, dstStem+suffix),
					})
				}
			}
		}
	}

	if cleanSrc == cleanDst {
		return "原位归档", 0, fileSizeBytes, nil
	}

	if err := os.MkdirAll(filepath.Dir(cleanDst), 0o755); err != nil {
		return "", 0, 0, fmt.Errorf("%w: 无法创建媒体库目录 %s (%v)", ErrValidation, filepath.Dir(cleanDst), err)
	}

	transferOne := func(src, dst string) (string, error) {
		sInfo, sErr := os.Stat(src)
		if sErr != nil {
			return "", sErr
		}
		if dInfo, dErr := os.Stat(dst); dErr == nil {
			if os.SameFile(sInfo, dInfo) {
				if moveSource && src != dst {
					_ = os.Remove(src)
				}
				return "硬链接", nil
			}
			if rmErr := os.Remove(dst); rmErr != nil {
				return "", rmErr
			}
		}

		if moveSource {
			if mErr := moveSingleFileSafe(src, dst); mErr != nil {
				return "", mErr
			}
			return "移动", nil
		}

		// Default for seeding preservation: Hardlink first, fallback to atomic copy across filesystems (EXDEV)
		if lErr := os.Link(src, dst); lErr == nil {
			return "硬链接", nil
		} else if isCrossDeviceErr(lErr) {
			if cErr := copyFileAtomic(src, dst, sInfo.Mode().Perm()); cErr != nil {
				return "", cErr
			}
			return "跨分区复制", nil
		} else {
			// Fallback to copy on filesystems disallowing hardlinks (e.g. SMB/exFAT mounts)
			if cErr := copyFileAtomic(src, dst, sInfo.Mode().Perm()); cErr != nil {
				return "", fmt.Errorf("硬链接失败 (%v) 且复制回退失败 (%v)", lErr, cErr)
			}
			return "复制", nil
		}
	}

	methodUsed, err = transferOne(cleanSrc, cleanDst)
	if err != nil {
		return "", 0, 0, fmt.Errorf("%w: 导入视频至媒体库失败: %v", ErrValidation, err)
	}

	for _, sc := range sidecars {
		if _, scErr := transferOne(sc.src, sc.dst); scErr == nil {
			sidecarsCount++
		}
	}

	if moveSource && strings.TrimSpace(stopCleanupDir) != "" && filepath.Dir(cleanSrc) != filepath.Clean(stopCleanupDir) {
		cleanupEmptyParentDirs(filepath.Dir(cleanSrc), stopCleanupDir)
	}

	return methodUsed, sidecarsCount, fileSizeBytes, nil
}
