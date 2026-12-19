package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"jumai/internal/model"
)

var extraCleanupVideoExts = map[string]bool{
	".vob":  true,
	".strm": true,
	".3gp":  true,
	".ogv":  true,
	".divx": true,
	".m2v":  true,
	".tp":   true,
}

// NormalizeFolderCleanMaxDepth clamps the bottom-up folder scan depth into [1, 5] (defaulting 0 to 5).
func NormalizeFolderCleanMaxDepth(depth int) int {
	if depth <= 0 {
		return model.DefaultFolderCleanMaxDepth
	}
	if depth > model.MaxFolderCleanDepthLimit {
		return model.MaxFolderCleanDepthLimit
	}
	return depth
}

// NormalizeFolderCleanArchiveDir validates and normalizes the target archive folder name or absolute path.
func NormalizeFolderCleanArchiveDir(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return model.DefaultFolderCleanArchiveDir, nil
	}
	if strings.HasPrefix(trimmed, "/") {
		clean := filepath.Clean(trimmed)
		if clean == "/" || clean == "." {
			return "", fmt.Errorf("%w: archiver 归档目录不能设置为系统根目录 /", ErrValidation)
		}
		return clean, nil
	}

	slashNorm := strings.ReplaceAll(trimmed, "\\", "/")
	for _, seg := range strings.Split(slashNorm, "/") {
		if seg == ".." {
			return "", fmt.Errorf("%w: archiver 归档目录名称不能包含上级路径跳转 (..)", ErrValidation)
		}
	}
	clean := filepath.Clean(slashNorm)
	if clean == "" || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("%w: archiver 归档目录名称无效", ErrValidation)
	}
	return clean, nil
}

func isIgnorableOSJunkFile(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	return lower == ".ds_store" ||
		lower == "thumbs.db" ||
		lower == "desktop.ini" ||
		strings.HasPrefix(lower, "._")
}

var incompleteDownloadExts = map[string]bool{
	".!qb":        true,
	".part":       true,
	".aria2":      true,
	".bc!":        true,
	".crdownload": true,
	".ut!":        true,
	".partial":    true,
}

func isIncompleteDownloadTempFile(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" || isIgnorableOSJunkFile(lower) {
		return false
	}
	return incompleteDownloadExts[filepath.Ext(lower)]
}

func isRealVideoFileForCleanup(name string) bool {
	if isIgnorableOSJunkFile(name) {
		return false
	}
	if IsMediaVideoFile(name) || IsMediaComicFile(name) {
		return true
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(name)))
	return extraCleanupVideoExts[ext]
}

func isArchiveSelfOrDescendant(candidatePath, scanRoot, archiveBase, archiveSetting string) bool {
	cleanCand := filepath.Clean(candidatePath)
	cleanArch := filepath.Clean(archiveBase)
	if cleanCand == cleanArch || strings.HasPrefix(cleanCand, cleanArch+string(os.PathSeparator)) {
		return true
	}
	// Case-insensitive guard for APFS / SMB / ExFAT volumes
	if strings.EqualFold(cleanCand, cleanArch) ||
		strings.HasPrefix(strings.ToLower(cleanCand), strings.ToLower(cleanArch)+string(os.PathSeparator)) {
		return true
	}
	if !strings.HasPrefix(archiveSetting, "/") {
		firstSeg := strings.Split(filepath.ToSlash(archiveSetting), "/")[0]
		if filepath.Dir(cleanCand) == filepath.Clean(scanRoot) && strings.EqualFold(filepath.Base(cleanCand), firstSeg) {
			return true
		}
	}
	return false
}

type cleanupProtectionSet struct {
	dbPath              string
	mountedRoots        map[string]bool
	boundFiles          map[string]bool
	activeDownloadPaths map[string]bool
	downloadRootDirs    map[string]bool
}

func (p cleanupProtectionSet) isProtectedDir(cleanDir, scanRoot string) bool {
	if cleanDir == "" || cleanDir == "." || cleanDir == "/" {
		return true
	}
	if isProtectedSystemPath(cleanDir, p.dbPath) {
		return true
	}
	// Protect nested mounted RootFolders (excluding scanRoot itself which is depth 0)
	for rf := range p.mountedRoots {
		if rf == scanRoot {
			continue
		}
		if cleanDir == rf || strings.HasPrefix(rf, cleanDir+string(os.PathSeparator)) {
			return true
		}
	}
	// Protect directories containing bound library episode files
	if hasPathOrDescendantInSet(cleanDir, p.boundFiles) {
		return true
	}
	// Protect download client root SavePath directories
	if hasPathOrDescendantInSet(cleanDir, p.downloadRootDirs) {
		return true
	}
	// Protect active downloading tasks (both ancestors and descendants of active ContentPath)
	for dlPath := range p.activeDownloadPaths {
		if cleanDir == dlPath ||
			strings.HasPrefix(dlPath, cleanDir+string(os.PathSeparator)) ||
			strings.HasPrefix(cleanDir, dlPath+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}

func (s *Service) buildCleanupProtectionSetLocked() cleanupProtectionSet {
	ps := cleanupProtectionSet{
		dbPath:              s.store.Path(),
		mountedRoots:        make(map[string]bool, len(s.state.Workspace.RootFolders)),
		boundFiles:          make(map[string]bool),
		activeDownloadPaths: make(map[string]bool),
		downloadRootDirs:    make(map[string]bool),
	}

	for _, rf := range s.state.Workspace.RootFolders {
		raw := strings.TrimSpace(rf.Path)
		if raw != "" && strings.HasPrefix(raw, "/") {
			ps.mountedRoots[filepath.Clean(raw)] = true
		}
	}

	for _, ser := range s.state.Workspace.Series {
		for _, sea := range ser.Seasons {
			for _, ep := range sea.Episodes {
				rawFP := strings.TrimSpace(ep.FilePath)
				if ep.Status == model.EpisodeDownloaded && rawFP != "" && strings.HasPrefix(rawFP, "/") {
					cleanFP := filepath.Clean(rawFP)
					if _, err := os.Lstat(cleanFP); err == nil {
						ps.boundFiles[cleanFP] = true
					}
				}
			}
		}
	}

	for _, dc := range s.state.Workspace.DownloadClients {
		for _, raw := range []string{dc.SavePath, dc.LocalPath, MapDownloadClientPath(dc, dc.SavePath)} {
			trimmed := strings.TrimSpace(raw)
			if trimmed != "" && strings.HasPrefix(trimmed, "/") {
				clean := filepath.Clean(trimmed)
				if clean != "/" && clean != "." {
					ps.downloadRootDirs[clean] = true
				}
			}
		}
	}

	for _, q := range s.state.Workspace.Queue {
		dc, hasClient := resolveClientForQueueItem(s.state.Workspace.DownloadClients, q)
		for _, raw := range []string{q.ContentPath} {
			trimmed := strings.TrimSpace(raw)
			if trimmed == "" {
				continue
			}
			if strings.HasPrefix(trimmed, "/") {
				ps.activeDownloadPaths[filepath.Clean(trimmed)] = true
			}
			if hasClient {
				if mapped := MapDownloadClientPath(dc, trimmed); strings.HasPrefix(mapped, "/") {
					ps.activeDownloadPaths[filepath.Clean(mapped)] = true
				}
			}
		}
	}

	return ps
}

type cleanupDirNode struct {
	path             string
	relPath          string
	scanRoot         string
	archiveBase      string
	depth            int
	protected        bool
	directVideos     int
	directOtherFiles int
	directSizeBytes  int64
	deepVideos       int
	deepOtherFiles   int
	deepSizeBytes    int64
	sampleFiles      []string
	children         []*cleanupDirNode

	// Computed during bottom-up evaluation
	hasVideo    bool
	keptSubdirs int
	action      model.FolderCleanupActionType
	targetPath  string
}

func appendSampleFile(samples []string, relOrName string) []string {
	if len(samples) >= 5 || relOrName == "" {
		return samples
	}
	return append(samples, relOrName)
}

// inspectSubtreeBeyondMaxDepth scans descendants below depth == maxDepth so a depth-5 folder
// containing a depth-6+ video is never misclassified as video-free.
func inspectSubtreeBeyondMaxDepth(startSubdir, baseNodeDir string) (videos int, otherFiles int, sizeBytes int64, samples []string, hasProtected bool) {
	_ = filepath.WalkDir(startSubdir, func(p string, d os.DirEntry, wErr error) error {
		if wErr != nil {
			hasProtected = true
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			// Treat symlinks conservatively as non-removable content
			if d.IsDir() {
				hasProtected = true
				return filepath.SkipDir
			}
			otherFiles++
			rel, rErr := filepath.Rel(baseNodeDir, p)
			if rErr != nil {
				rel = d.Name()
			}
			samples = appendSampleFile(samples, filepath.ToSlash(rel))
			return nil
		}
		if d.IsDir() {
			if p != startSubdir && isIgnoredDirectoryName(d.Name()) {
				// System metadata dirs like @eaDir or .git inside deeper tree count as non-empty if non-junk
				if strings.HasPrefix(d.Name(), ".") {
					hasProtected = true
					return filepath.SkipDir
				}
			}
			return nil
		}
		name := d.Name()
		if isIgnorableOSJunkFile(name) {
			return nil
		}
		if isIncompleteDownloadTempFile(name) {
			hasProtected = true
			return nil
		}
		if isRealVideoFileForCleanup(name) {
			videos++
			return nil
		}
		otherFiles++
		if fi, err := d.Info(); err == nil {
			sizeBytes += fi.Size()
		}
		rel, rErr := filepath.Rel(baseNodeDir, p)
		if rErr != nil {
			rel = name
		}
		samples = appendSampleFile(samples, filepath.ToSlash(rel))
		return nil
	})
	return videos, otherFiles, sizeBytes, samples, hasProtected
}

func buildCleanupDirTree(
	scanRoot string,
	archiveBase string,
	archiveSetting string,
	maxDepth int,
	protect cleanupProtectionSet,
	scannedDirs *int,
) (*cleanupDirNode, error) {
	rootNode := &cleanupDirNode{
		path:        scanRoot,
		relPath:     ".",
		scanRoot:    scanRoot,
		archiveBase: archiveBase,
		depth:       0,
	}

	var walk func(node *cleanupDirNode)
	walk = func(node *cleanupDirNode) {
		entries, err := os.ReadDir(node.path)
		if err != nil {
			node.protected = true
			return
		}
		sort.Slice(entries, func(i, j int) bool {
			return strings.ToLower(entries[i].Name()) < strings.ToLower(entries[j].Name())
		})

		for _, de := range entries {
			name := de.Name()
			fullPath := filepath.Join(node.path, name)

			info, lErr := os.Lstat(fullPath)
			if lErr != nil {
				node.protected = true
				continue
			}

			// Never follow symlinks
			if info.Mode()&os.ModeSymlink != 0 {
				if node.depth > 0 {
					node.directOtherFiles++
					node.sampleFiles = appendSampleFile(node.sampleFiles, name)
				}
				continue
			}

			if info.IsDir() {
				if isArchiveSelfOrDescendant(fullPath, scanRoot, archiveBase, archiveSetting) {
					continue
				}
				if isIgnoredDirectoryName(name) {
					// Keep hidden system directories (e.g. .git, .stfolder, #recycle) untouched at root,
					// and prevent deleting a parent folder that holds a hidden directory like .git.
					if node.depth > 0 {
						node.keptSubdirs++
					}
					continue
				}

				if node.depth >= maxDepth {
					// Reached maxDepth (up to 5 levels): do not descend for separate actions,
					// but inspect deeper files to ensure accurate video/other-file classification for this level-5 folder.
					vCnt, oCnt, sz, deepSamples, deepProt := inspectSubtreeBeyondMaxDepth(fullPath, node.path)
					node.deepVideos += vCnt
					node.deepOtherFiles += oCnt
					node.deepSizeBytes += sz
					for _, s := range deepSamples {
						node.sampleFiles = appendSampleFile(node.sampleFiles, s)
					}
					if deepProt || protect.isProtectedDir(fullPath, scanRoot) {
						node.protected = true
					}
					continue
				}

				rel, rErr := filepath.Rel(scanRoot, fullPath)
				if rErr != nil {
					rel = name
				}
				child := &cleanupDirNode{
					path:        fullPath,
					relPath:     filepath.ToSlash(rel),
					scanRoot:    scanRoot,
					archiveBase: archiveBase,
					depth:       node.depth + 1,
					protected:   protect.isProtectedDir(fullPath, scanRoot),
				}
				*scannedDirs++
				walk(child)
				node.children = append(node.children, child)
				continue
			}

			// Regular file
			if node.depth == 0 {
				// Files sitting directly inside scanRoot (level 0) are outside subfolder cleanup
				continue
			}
			if isIgnorableOSJunkFile(name) {
				continue
			}
			if isIncompleteDownloadTempFile(name) {
				node.protected = true
				continue
			}
			if isRealVideoFileForCleanup(name) {
				node.directVideos++
				continue
			}
			node.directOtherFiles++
			node.directSizeBytes += info.Size()
			node.sampleFiles = appendSampleFile(node.sampleFiles, name)
		}
	}

	walk(rootNode)
	return rootNode, nil
}

// evaluateCleanupTreeBottomUp evaluates the directory tree strictly from the deepest level (maxDepth, up to 5)
// upward to level 1, collecting FolderCleanupItems in bottom-up execution order.
func evaluateCleanupTreeBottomUp(root *cleanupDirNode, maxDepth int) []model.FolderCleanupItem {
	byDepth := make([][]*cleanupDirNode, maxDepth+1)
	var collect func(n *cleanupDirNode)
	collect = func(n *cleanupDirNode) {
		if n.depth >= 1 && n.depth <= maxDepth {
			byDepth[n.depth] = append(byDepth[n.depth], n)
		}
		for _, ch := range n.children {
			collect(ch)
		}
	}
	collect(root)

	items := make([]model.FolderCleanupItem, 0)

	// Process strictly from bottom (maxDepth) up to level 1
	for d := maxDepth; d >= 1; d-- {
		nodes := byDepth[d]
		sort.Slice(nodes, func(i, j int) bool {
			return nodes[i].path < nodes[j].path
		})

		for _, n := range nodes {
			for _, ch := range n.children {
				if ch.hasVideo {
					n.hasVideo = true
				}
				if ch.action == "" {
					// Child is kept in place (contains video or protected)
					n.keptSubdirs++
				}
			}

			if n.directVideos > 0 || n.deepVideos > 0 {
				n.hasVideo = true
			}

			if n.protected || n.hasVideo || n.keptSubdirs > 0 {
				n.action = ""
				continue
			}

			totalOther := n.directOtherFiles + n.deepOtherFiles
			totalBytes := n.directSizeBytes + n.deepSizeBytes

			if totalOther > 0 {
				n.action = model.FolderCleanupArchive
				n.targetPath = filepath.Join(n.archiveBase, filepath.FromSlash(n.relPath))
				items = append(items, model.FolderCleanupItem{
					Path:            n.path,
					RelPath:         n.relPath,
					ScanRoot:        n.scanRoot,
					Depth:           n.depth,
					Action:          model.FolderCleanupArchive,
					TargetPath:      n.targetPath,
					OtherFilesCount: totalOther,
					SampleFiles:     append([]string(nil), n.sampleFiles...),
					TotalSizeBytes:  totalBytes,
				})
			} else {
				n.action = model.FolderCleanupRemove
				items = append(items, model.FolderCleanupItem{
					Path:     n.path,
					RelPath:  n.relPath,
					ScanRoot: n.scanRoot,
					Depth:    n.depth,
					Action:   model.FolderCleanupRemove,
				})
			}
		}
	}

	return items
}

func nextArchivedCollisionPath(destDir, fileName string) string {
	ext := filepath.Ext(fileName)
	stem := strings.TrimSuffix(fileName, ext)
	for idx := 1; idx <= 999; idx++ {
		cand := filepath.Join(destDir, fmt.Sprintf("%s_archived_%d%s", stem, idx, ext))
		if _, err := os.Lstat(cand); os.IsNotExist(err) {
			return cand
		}
	}
	return filepath.Join(destDir, fmt.Sprintf("%s_archived_%d%s", stem, time.Now().UnixNano(), ext))
}

func removeOSJunkFilesInDir(dirPath string) {
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return
	}
	for _, de := range entries {
		if !de.IsDir() && isIgnorableOSJunkFile(de.Name()) {
			_ = os.Remove(filepath.Join(dirPath, de.Name()))
		}
	}
}

// moveOrMergeDirectoryToArchive moves srcDir to dstDir (fast O(1) rename when dstDir doesn't exist),
// or recursively merges files into dstDir without overwriting existing files when dstDir already exists
// (e.g. when a deeper child folder was archived first during the bottom-up pass).
func moveOrMergeDirectoryToArchive(srcDir, dstDir string) error {
	cleanSrc := filepath.Clean(srcDir)
	cleanDst := filepath.Clean(dstDir)
	if cleanSrc == cleanDst {
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(cleanDst), 0o755); err != nil {
		return err
	}

	if _, dstErr := os.Lstat(cleanDst); os.IsNotExist(dstErr) {
		removeOSJunkFilesInDir(cleanSrc)
		if err := os.Rename(cleanSrc, cleanDst); err == nil {
			return nil
		} else if isCrossDeviceErr(err) {
			if cErr := copyDirectoryRecursive(cleanSrc, cleanDst); cErr != nil {
				return cErr
			}
			return os.RemoveAll(cleanSrc)
		}
		// Fall through to entry-by-entry merge if os.Rename failed for another reason
	}

	if err := os.MkdirAll(cleanDst, 0o755); err != nil {
		return err
	}

	entries, err := os.ReadDir(cleanSrc)
	if err != nil {
		return err
	}
	for _, de := range entries {
		name := de.Name()
		srcChild := filepath.Join(cleanSrc, name)
		info, lErr := os.Lstat(srcChild)
		if lErr != nil {
			return lErr
		}
		if info.Mode()&os.ModeSymlink != 0 {
			dstChild := filepath.Join(cleanDst, name)
			if _, eErr := os.Lstat(dstChild); eErr == nil {
				dstChild = nextArchivedCollisionPath(cleanDst, name)
			}
			linkTarget, rErr := os.Readlink(srcChild)
			if rErr != nil {
				return rErr
			}
			if sErr := os.Symlink(linkTarget, dstChild); sErr != nil {
				return sErr
			}
			_ = os.Remove(srcChild)
			continue
		}
		if info.IsDir() {
			if err := moveOrMergeDirectoryToArchive(srcChild, filepath.Join(cleanDst, name)); err != nil {
				return err
			}
			continue
		}
		if isIgnorableOSJunkFile(name) {
			_ = os.Remove(srcChild)
			continue
		}
		dstFile := filepath.Join(cleanDst, name)
		if _, eErr := os.Lstat(dstFile); eErr == nil {
			dstFile = nextArchivedCollisionPath(cleanDst, name)
		}
		if err := moveSingleFileSafe(srcChild, dstFile); err != nil {
			return err
		}
	}

	removeOSJunkFilesInDir(cleanSrc)
	return os.Remove(cleanSrc)
}

func verifyDirStillVideoFreeOnDisk(dirPath string, allowSubdirs bool) (hasVideo bool, hasSubdirs bool, hasOtherFiles bool, err error) {
	info, lErr := os.Lstat(dirPath)
	if lErr != nil {
		return false, false, false, lErr
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return false, false, true, fmt.Errorf("目标不是普通文件夹")
	}

	if !allowSubdirs {
		entries, rErr := os.ReadDir(dirPath)
		if rErr != nil {
			return false, false, false, rErr
		}
		for _, de := range entries {
			full := filepath.Join(dirPath, de.Name())
			st, sErr := os.Lstat(full)
			if sErr != nil {
				return false, false, false, sErr
			}
			if st.Mode()&os.ModeSymlink != 0 {
				hasOtherFiles = true
				continue
			}
			if st.IsDir() {
				hasSubdirs = true
				continue
			}
			if isIgnorableOSJunkFile(de.Name()) {
				continue
			}
			if isRealVideoFileForCleanup(de.Name()) || isIncompleteDownloadTempFile(de.Name()) {
				return true, hasSubdirs, hasOtherFiles, nil
			}
			hasOtherFiles = true
		}
		return false, hasSubdirs, hasOtherFiles, nil
	}

	walkErr := filepath.WalkDir(dirPath, func(p string, d os.DirEntry, wErr error) error {
		if wErr != nil {
			return wErr
		}
		if p == dirPath {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			hasOtherFiles = true
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			hasSubdirs = true
			return nil
		}
		if isIgnorableOSJunkFile(d.Name()) {
			return nil
		}
		if isRealVideoFileForCleanup(d.Name()) || isIncompleteDownloadTempFile(d.Name()) {
			hasVideo = true
			return filepath.SkipAll
		}
		hasOtherFiles = true
		return nil
	})
	return hasVideo, hasSubdirs, hasOtherFiles, walkErr
}

var defaultAllowedCleanupMountRoots = map[string]bool{
	"/media": true,
}

func overlapsRuntimeOrDBPath(cleanTarget, dbPath string) bool {
	if cleanTarget == "" || cleanTarget == "." || cleanTarget == "/" {
		return true
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" && cleanTarget == filepath.Clean(home) {
		return true
	}
	if wd, err := os.Getwd(); err == nil && wd != "" && cleanTarget == filepath.Clean(wd) {
		return true
	}
	if strings.TrimSpace(dbPath) != "" {
		cleanDB := filepath.Clean(dbPath)
		if cleanTarget == cleanDB || strings.HasPrefix(cleanDB, cleanTarget+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}

// isProtectedCleanupScanRoot checks whether cleanTarget is forbidden as a top-level cleanup scan root.
// Configured library RootFolders at `/media` (common in Docker setups mounting `./media:/media`) are
// allowed as depth-0 scan roots provided they do not overlap with the runtime directory or database path.
func isProtectedCleanupScanRoot(
	cleanTarget, dbPath string,
	mountedRoots, allowedMountRoots map[string]bool,
	systemPathCheck func(string, string) bool,
) bool {
	if systemPathCheck == nil {
		systemPathCheck = isProtectedSystemPath
	}
	if !systemPathCheck(cleanTarget, dbPath) {
		return false
	}
	if allowedMountRoots[cleanTarget] && mountedRoots[cleanTarget] && !overlapsRuntimeOrDBPath(cleanTarget, dbPath) {
		return false
	}
	return true
}

// CleanRedundantFolders scans target root folders from bottom up (maximum 5 levels deep):
// - Folders with no videos and no other files are removed directly.
// - Folders with no videos but containing other files are moved under `archiver` preserving relative hierarchy.
func (s *Service) CleanRedundantFolders(req model.FolderCleanupRequest) (model.FolderCleanupResult, error) {
	return s.cleanRedundantFoldersInternal(req, "manual")
}

func (s *Service) cleanRedundantFoldersInternal(req model.FolderCleanupRequest, trigger string) (model.FolderCleanupResult, error) {
	return s.cleanRedundantFoldersWithPolicy(req, trigger, isProtectedSystemPath, defaultAllowedCleanupMountRoots)
}

func (s *Service) cleanRedundantFoldersWithPolicy(
	req model.FolderCleanupRequest,
	trigger string,
	systemPathCheck func(string, string) bool,
	allowedMountRoots map[string]bool,
) (model.FolderCleanupResult, error) {
	if systemPathCheck == nil {
		systemPathCheck = isProtectedSystemPath
	}
	s.cleanFoldersMu.Lock()
	defer s.cleanFoldersMu.Unlock()

	s.mu.RLock()
	naming, _ := NormalizeNamingConfig(s.state.Workspace.Naming, false)
	rootFolders := append([]model.RootFolder(nil), s.state.Workspace.RootFolders...)
	protect := s.buildCleanupProtectionSetLocked()
	s.mu.RUnlock()

	maxDepth := req.MaxDepth
	if maxDepth <= 0 {
		maxDepth = naming.CleanMaxDepth
	}
	maxDepth = NormalizeFolderCleanMaxDepth(maxDepth)

	rawArchive := strings.TrimSpace(req.ArchiveDir)
	if rawArchive == "" {
		rawArchive = naming.CleanArchiveDir
	}
	archiveDir, err := NormalizeFolderCleanArchiveDir(rawArchive)
	if err != nil {
		return model.FolderCleanupResult{}, err
	}
	if strings.HasPrefix(archiveDir, "/") && systemPathCheck(archiveDir, protect.dbPath) {
		return model.FolderCleanupResult{}, fmt.Errorf("%w: archiver 归档路径受系统保护，禁止写入 (%s)", ErrValidation, archiveDir)
	}

	var warnings []string
	scanRoots := make([]string, 0, len(req.Paths)+len(rootFolders))
	seenRoots := make(map[string]bool)

	if len(req.Paths) > 0 {
		for _, raw := range req.Paths {
			trimmed := strings.TrimSpace(raw)
			if trimmed == "" {
				continue
			}
			if !strings.HasPrefix(trimmed, "/") {
				return model.FolderCleanupResult{}, fmt.Errorf("%w: 扫描目录必须为以 / 开头的绝对路径 (%s)", ErrValidation, trimmed)
			}
			clean := filepath.Clean(trimmed)
			if isProtectedCleanupScanRoot(clean, protect.dbPath, protect.mountedRoots, allowedMountRoots, systemPathCheck) {
				if allowedMountRoots[clean] && !protect.mountedRoots[clean] && !overlapsRuntimeOrDBPath(clean, protect.dbPath) {
					return model.FolderCleanupResult{}, fmt.Errorf("%w: %s 为系统挂载根目录，未添加为媒体库根目录前禁止执行自动清理；请先将其挂载为媒体库根目录或选择其下子目录", ErrValidation, clean)
				}
				return model.FolderCleanupResult{}, fmt.Errorf("%w: 该系统或应用核心目录受保护，禁止执行自动清理 (%s)", ErrValidation, clean)
			}
			info, sErr := os.Stat(clean)
			if sErr != nil || !info.IsDir() {
				return model.FolderCleanupResult{}, fmt.Errorf("%w: 扫描目录不存在或不是有效文件夹 (%s)", ErrValidation, clean)
			}
			if !strings.HasPrefix(archiveDir, "/") {
				firstSeg := strings.Split(filepath.ToSlash(archiveDir), "/")[0]
				if strings.EqualFold(filepath.Base(clean), firstSeg) {
					return model.FolderCleanupResult{}, fmt.Errorf("%w: 当前路径本身即为 %s 归档目录，无需重复清理 (%s)", ErrValidation, firstSeg, clean)
				}
			} else if clean == archiveDir || strings.HasPrefix(clean, archiveDir+string(os.PathSeparator)) {
				return model.FolderCleanupResult{}, fmt.Errorf("%w: 不能直接对 archiver 归档目录执行清理 (%s)", ErrValidation, clean)
			}
			if !seenRoots[clean] {
				seenRoots[clean] = true
				scanRoots = append(scanRoots, clean)
			}
		}
	} else {
		for _, rf := range rootFolders {
			if rf.IsSimulated {
				continue
			}
			raw := strings.TrimSpace(rf.Path)
			if raw == "" || !strings.HasPrefix(raw, "/") {
				continue
			}
			clean := filepath.Clean(raw)
			if isProtectedCleanupScanRoot(clean, protect.dbPath, protect.mountedRoots, allowedMountRoots, systemPathCheck) {
				continue
			}
			info, sErr := os.Stat(clean)
			if sErr != nil || !info.IsDir() {
				warnings = append(warnings, fmt.Sprintf("根目录 %s 当前离线或不可访问，已跳过", clean))
				continue
			}
			if !isPathWritable(clean) {
				warnings = append(warnings, fmt.Sprintf("根目录 %s 为只读权限，已跳过", clean))
				continue
			}
			if !seenRoots[clean] {
				seenRoots[clean] = true
				scanRoots = append(scanRoots, clean)
			}
		}
	}

	res := model.FolderCleanupResult{
		ScannedRoots: scanRoots,
		MaxDepth:     maxDepth,
		ArchiveDir:   archiveDir,
		DryRun:       req.DryRun,
		Warnings:     warnings,
		Items:        []model.FolderCleanupItem{},
	}

	if len(scanRoots) == 0 {
		return res, nil
	}

	// Avoid nested overlapping scanRoots (keep ancestor or distinct trees)
	sort.Strings(scanRoots)
	dedupedRoots := make([]string, 0, len(scanRoots))
	for _, r := range scanRoots {
		nested := false
		for _, prev := range dedupedRoots {
			if strings.HasPrefix(r, prev+string(os.PathSeparator)) {
				nested = true
				break
			}
		}
		if !nested {
			dedupedRoots = append(dedupedRoots, r)
		}
	}
	res.ScannedRoots = dedupedRoots

	resolveArchiveBase := func(root string, idx int) string {
		if !strings.HasPrefix(archiveDir, "/") {
			return filepath.Join(root, archiveDir)
		}
		if len(dedupedRoots) == 1 {
			return archiveDir
		}
		base := filepath.Base(root)
		if base == "" || base == "/" || base == "." {
			base = fmt.Sprintf("root_%d", idx+1)
		}
		return filepath.Join(archiveDir, base)
	}

	plannedItems := make([]model.FolderCleanupItem, 0)
	for idx, root := range dedupedRoots {
		archBase := resolveArchiveBase(root, idx)
		if root == archBase || strings.HasPrefix(root, archBase+string(os.PathSeparator)) {
			res.Warnings = append(res.Warnings, fmt.Sprintf("跳过归档目录自身：%s", root))
			continue
		}
		tree, tErr := buildCleanupDirTree(root, archBase, archiveDir, maxDepth, protect, &res.ScannedDirs)
		if tErr != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("扫描 %s 失败: %v", root, tErr))
			continue
		}
		rootItems := evaluateCleanupTreeBottomUp(tree, maxDepth)
		plannedItems = append(plannedItems, rootItems...)
	}

	if req.DryRun {
		for _, it := range plannedItems {
			switch it.Action {
			case model.FolderCleanupRemove:
				res.RemovedDirs++
			case model.FolderCleanupArchive:
				res.ArchivedDirs++
				res.ArchivedFiles += it.OtherFilesCount
				res.ReclaimedBytes += it.TotalSizeBytes
			}
		}
		res.Items = plannedItems
		return res, nil
	}

	selectedSet := make(map[string]bool, len(req.ItemPaths))
	hasSelectionFilter := len(req.ItemPaths) > 0
	for _, raw := range req.ItemPaths {
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			selectedSet[filepath.Clean(trimmed)] = true
		}
	}

	// Execute strictly in bottom-up order as planned
	for i := range plannedItems {
		it := &plannedItems[i]
		cleanPath := filepath.Clean(it.Path)
		if hasSelectionFilter && !selectedSet[cleanPath] {
			it.Skipped = true
			res.SkippedDirs++
			continue
		}

		allowSubdirs := it.Depth >= maxDepth
		hasVideo, hasSubdirs, hasOtherFiles, vErr := verifyDirStillVideoFreeOnDisk(cleanPath, allowSubdirs)
		if vErr != nil {
			if errors.Is(vErr, os.ErrNotExist) {
				it.Skipped = true
				res.SkippedDirs++
				continue
			}
			it.Error = vErr.Error()
			res.SkippedDirs++
			res.Warnings = append(res.Warnings, fmt.Sprintf("检查目录 %s 失败: %v", it.RelPath, vErr))
			continue
		}
		if hasVideo {
			it.Skipped = true
			res.SkippedDirs++
			res.Warnings = append(res.Warnings, fmt.Sprintf("目录 %s 内检测到视频文件，已安全跳过", it.RelPath))
			continue
		}

		switch it.Action {
		case model.FolderCleanupRemove:
			if hasOtherFiles || (!allowSubdirs && hasSubdirs) {
				it.Skipped = true
				res.SkippedDirs++
				res.Warnings = append(res.Warnings, fmt.Sprintf("目录 %s 仍包含未清理子项，已跳过移除", it.RelPath))
				continue
			}
			var rmErr error
			if allowSubdirs && hasSubdirs {
				// Depth-5 folder containing only empty depth-6+ subdirectories & OS junk
				rmErr = os.RemoveAll(cleanPath)
			} else {
				removeOSJunkFilesInDir(cleanPath)
				rmErr = os.Remove(cleanPath)
			}
			if rmErr != nil {
				it.Error = rmErr.Error()
				res.SkippedDirs++
				res.Warnings = append(res.Warnings, fmt.Sprintf("移除空目录 %s 失败: %v", it.RelPath, rmErr))
				continue
			}
			it.Executed = true
			res.RemovedDirs++

		case model.FolderCleanupArchive:
			if !allowSubdirs && hasSubdirs {
				// A child subdirectory was intentionally left unselected by user: move only direct non-video files
				movedDirect := 0
				var movedBytes int64
				if entries, rErr := os.ReadDir(cleanPath); rErr == nil {
					if mkErr := os.MkdirAll(it.TargetPath, 0o755); mkErr == nil {
						for _, de := range entries {
							if isIgnorableOSJunkFile(de.Name()) || isRealVideoFileForCleanup(de.Name()) || isIncompleteDownloadTempFile(de.Name()) {
								continue
							}
							srcF := filepath.Join(cleanPath, de.Name())
							st, lErr := os.Lstat(srcF)
							if lErr != nil || st.IsDir() {
								continue
							}
							dstF := filepath.Join(it.TargetPath, de.Name())
							if _, eErr := os.Lstat(dstF); eErr == nil {
								dstF = nextArchivedCollisionPath(it.TargetPath, de.Name())
							}
							if st.Mode()&os.ModeSymlink != 0 {
								if linkTarget, rlErr := os.Readlink(srcF); rlErr == nil {
									if symErr := os.Symlink(linkTarget, dstF); symErr == nil {
										_ = os.Remove(srcF)
										movedDirect++
									}
								}
								continue
							}
							if mErr := moveSingleFileSafe(srcF, dstF); mErr == nil {
								movedDirect++
								movedBytes += st.Size()
							}
						}
					}
				}
				if movedDirect > 0 {
					it.Executed = true
					res.ArchivedDirs++
					res.ArchivedFiles += movedDirect
					res.ReclaimedBytes += movedBytes
				} else {
					it.Skipped = true
					res.SkippedDirs++
				}
				continue
			}

			if err := moveOrMergeDirectoryToArchive(cleanPath, it.TargetPath); err != nil {
				it.Error = err.Error()
				res.SkippedDirs++
				res.Warnings = append(res.Warnings, fmt.Sprintf("归档目录 %s 至 archiver 失败: %v", it.RelPath, err))
				continue
			}
			it.Executed = true
			res.ArchivedDirs++
			res.ArchivedFiles += it.OtherFilesCount
			res.ReclaimedBytes += it.TotalSizeBytes
		}
	}

	res.Items = plannedItems

	if res.RemovedDirs > 0 || res.ArchivedDirs > 0 {
		s.mu.Lock()
		for i := range s.state.Workspace.RootFolders {
			s.state.Workspace.RootFolders[i] = ProbeRootFolder(s.state.Workspace.RootFolders[i], s.state.Workspace.Series)
		}
		summary := FormatFolderCleanupSummary(res)
		if trigger == "scheduled" || trigger == "task" {
			s.pushNotificationLocked("system", "自动清理多余文件夹完成", summary, "")
		}
		_ = s.persistLocked()
		s.mu.Unlock()

		s.broadcastState("workspace_updated", map[string]any{
			"foldersCleaned": true,
			"removedDirs":    res.RemovedDirs,
			"archivedDirs":   res.ArchivedDirs,
		})
	}

	return res, nil
}

// FormatFolderCleanupSummary formats a human-readable summary string for notifications and scheduled task logs.
func FormatFolderCleanupSummary(res model.FolderCleanupResult) string {
	if len(res.ScannedRoots) == 0 {
		return "暂无可扫描的本地可写存储根目录"
	}
	if res.RemovedDirs == 0 && res.ArchivedDirs == 0 {
		return fmt.Sprintf("自底向上巡检 %d 个目录（最高 %d 层）：未发现空文件夹或无视频冗余目录", res.ScannedDirs, res.MaxDepth)
	}
	parts := make([]string, 0, 2)
	if res.ArchivedDirs > 0 {
		parts = append(parts, fmt.Sprintf("移入 %s 归档 %d 个无视频目录（含 %d 个文件）", res.ArchiveDir, res.ArchivedDirs, res.ArchivedFiles))
	}
	if res.RemovedDirs > 0 {
		parts = append(parts, fmt.Sprintf("移除 %d 个空文件夹", res.RemovedDirs))
	}
	return fmt.Sprintf("自底向上扫描 %d 个目录（最高 %d 层）：%s", res.ScannedDirs, res.MaxDepth, strings.Join(parts, "，"))
}
