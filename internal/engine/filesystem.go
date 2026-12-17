package engine

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"jumai/internal/model"
)

func isPathWritable(dirPath string) bool {
	info, err := os.Stat(dirPath)
	if err != nil || !info.IsDir() {
		return false
	}
	// POSIX W_OK = 0x2
	return syscall.Access(dirPath, 0x2) == nil
}

func nearestExistingDir(targetPath string) (string, bool) {
	cur := filepath.Clean(targetPath)
	for {
		if info, err := os.Stat(cur); err == nil && info.IsDir() {
			return cur, true
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return "/", false
}

func statDiskSpaceGB(targetPath string) (freeGB float64, totalGB float64, ok bool) {
	existing, found := nearestExistingDir(targetPath)
	if !found {
		return 0, 0, false
	}
	var stat syscall.Statfs_t
	if err := syscall.Statfs(existing, &stat); err == nil && stat.Blocks > 0 {
		total := float64(stat.Blocks*uint64(stat.Bsize)) / (1024 * 1024 * 1024)
		free := float64(stat.Bavail*uint64(stat.Bsize)) / (1024 * 1024 * 1024)
		return math.Round(free*10) / 10, math.Round(total*10) / 10, true
	}
	return 0, 0, false
}

func defaultBrowseStartPath() string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Clean(home)
	}
	if wd, err := os.Getwd(); err == nil && wd != "" {
		return filepath.Clean(wd)
	}
	return "/"
}

func normalizeBrowsePath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return defaultBrowseStartPath()
	}
	if !strings.HasPrefix(trimmed, "/") {
		trimmed = "/" + trimmed
	}
	return filepath.Clean(trimmed)
}

func buildQuickRoots() []model.FileSystemQuickRoot {
	roots := make([]model.FileSystemQuickRoot, 0, 8)
	seen := make(map[string]bool)

	addLocal := func(label, p, cat string) {
		clean := filepath.Clean(p)
		if seen[clean] {
			return
		}
		info, err := os.Stat(clean)
		if err != nil || !info.IsDir() {
			return
		}
		seen[clean] = true
		freeGB, totalGB, _ := statDiskSpaceGB(clean)
		roots = append(roots, model.FileSystemQuickRoot{
			Label:        label,
			Path:         clean,
			Category:     cat,
			FreeSpaceGB:  freeGB,
			TotalSpaceGB: totalGB,
			IsSimulated:  false,
		})
	}

	if home, err := os.UserHomeDir(); err == nil && home != "" {
		addLocal("用户主目录", home, "local")
		addLocal("下载目录 (Downloads)", filepath.Join(home, "Downloads"), "local")
		addLocal("影片目录 (Movies)", filepath.Join(home, "Movies"), "local")
	}
	if wd, err := os.Getwd(); err == nil && wd != "" {
		addLocal("项目运行目录", wd, "local")
	}
	addLocal("临时目录 (/tmp)", "/tmp", "local")
	addLocal("系统根目录 (/)", "/", "local")

	for _, volRoot := range []string{"/Volumes", "/mnt", "/media"} {
		if entries, err := os.ReadDir(volRoot); err == nil {
			for _, e := range entries {
				if strings.HasPrefix(e.Name(), ".") {
					continue
				}
				full := filepath.Join(volRoot, e.Name())
				addLocal("挂载卷 · "+e.Name(), full, "volume")
				if len(roots) >= 12 {
					break
				}
			}
		}
	}

	return roots
}

type boundFileMeta struct {
	seriesID    string
	seriesTitle string
	episodeID   string
	episodeCode string
}

func indexBoundFiles(seriesList []model.Series) map[string]boundFileMeta {
	bound := make(map[string]boundFileMeta)
	for _, ser := range seriesList {
		for _, sea := range ser.Seasons {
			for _, ep := range sea.Episodes {
				if ep.Status == model.EpisodeDownloaded && strings.TrimSpace(ep.FilePath) != "" {
					clean := filepath.Clean(strings.TrimSpace(ep.FilePath))
					bound[clean] = boundFileMeta{
						seriesID:    ser.ID,
						seriesTitle: ser.Title,
						episodeID:   ep.ID,
						episodeCode: FormatEpisodeCode(ep.SeasonNumber, ep.EpisodeNumber),
					}
				}
			}
		}
	}
	return bound
}

// BrowseFileSystem lists real host directories (and optionally files) for the File Manager & Manual Bind Modals.
func (s *Service) BrowseFileSystem(rawPath string, includeFiles, showHidden bool) model.FileSystemBrowsePayload {
	s.mu.RLock()
	rootFolders := append([]model.RootFolder(nil), s.state.Workspace.RootFolders...)
	seriesList := append([]model.Series(nil), s.state.Workspace.Series...)
	s.mu.RUnlock()

	cleanPath := normalizeBrowsePath(rawPath)
	parentPath := ""
	if cleanPath != "/" {
		parentPath = filepath.Dir(cleanPath)
	}

	mountedSet := make(map[string]model.RootFolder, len(rootFolders))
	for _, rf := range rootFolders {
		mountedSet[filepath.Clean(rf.Path)] = rf
	}

	seriesCountByRoot := make(map[string]int)
	for _, ser := range seriesList {
		if strings.TrimSpace(ser.RootFolder) != "" {
			seriesCountByRoot[filepath.Clean(ser.RootFolder)]++
		}
	}

	var boundMap map[string]boundFileMeta
	if includeFiles {
		boundMap = indexBoundFiles(seriesList)
	}

	quickRoots := buildQuickRoots()
	_, alreadyMounted := mountedSet[cleanPath]

	freeGB, totalGB, _ := statDiskSpaceGB(cleanPath)
	info, statErr := os.Stat(cleanPath)
	if statErr != nil {
		anc, found := nearestExistingDir(cleanPath)
		parentWritable := found && isPathWritable(anc)
		return model.FileSystemBrowsePayload{
			CurrentPath:    cleanPath,
			ParentPath:     parentPath,
			Exists:         false,
			IsDir:          false,
			Writable:       false,
			ParentWritable: parentWritable,
			IsSimulated:    !parentWritable,
			AlreadyMounted: alreadyMounted,
			FreeSpaceGB:    freeGB,
			TotalSpaceGB:   totalGB,
			Entries:        []model.FileSystemEntry{},
			QuickRoots:     quickRoots,
		}
	}

	if !info.IsDir() {
		dirOfFile := filepath.Dir(cleanPath)
		return s.BrowseFileSystem(dirOfFile, includeFiles, showHidden)
	}

	writable := isPathWritable(cleanPath)
	parentWritable := writable
	if parentPath != "" {
		parentWritable = isPathWritable(parentPath)
	}

	dirEntries, readErr := os.ReadDir(cleanPath)
	readWarning := ""
	if readErr != nil {
		readWarning = "该目录受系统权限保护，无法列出部分子项"
	}

	entries := make([]model.FileSystemEntry, 0, len(dirEntries))

	for _, de := range dirEntries {
		name := de.Name()
		if !showHidden && strings.HasPrefix(name, ".") {
			continue
		}

		entryPath := filepath.Join(cleanPath, name)
		isDir := de.IsDir()
		var sizeBytes int64
		var modLabel string

		if deInfo, err := os.Stat(entryPath); err == nil {
			isDir = deInfo.IsDir()
			if !isDir {
				sizeBytes = deInfo.Size()
			}
			modLabel = FormatLocalTimestamp(deInfo.ModTime())
		} else if fi, err := de.Info(); err == nil {
			if !isDir {
				sizeBytes = fi.Size()
			}
			modLabel = FormatLocalTimestamp(fi.ModTime())
		}

		if !isDir && !includeFiles {
			continue
		}

		entryType := "file"
		entryWritable := false
		var isMedia bool
		var bMeta boundFileMeta
		if isDir {
			entryType = "directory"
			entryWritable = isPathWritable(entryPath)
		} else {
			isMedia = IsMediaVideoFile(name)
			if boundMap != nil {
				bMeta = boundMap[filepath.Clean(entryPath)]
			}
		}
		_, childMounted := mountedSet[entryPath]

		entries = append(entries, model.FileSystemEntry{
			Name:             name,
			Path:             entryPath,
			Type:             entryType,
			SizeBytes:        sizeBytes,
			ModifiedAt:       modLabel,
			Writable:         entryWritable,
			IsSimulated:      false,
			AlreadyMounted:   childMounted,
			SeriesCount:      seriesCountByRoot[entryPath],
			IsMediaFile:      isMedia,
			BoundSeriesID:    bMeta.seriesID,
			BoundSeriesTitle: bMeta.seriesTitle,
			BoundEpisodeID:   bMeta.episodeID,
			BoundEpisodeCode: bMeta.episodeCode,
		})
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Type != entries[j].Type {
			return entries[i].Type == "directory"
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})

	return model.FileSystemBrowsePayload{
		CurrentPath:    cleanPath,
		ParentPath:     parentPath,
		Exists:         true,
		IsDir:          true,
		Writable:       writable,
		ParentWritable: parentWritable,
		IsSimulated:    false,
		AlreadyMounted: alreadyMounted,
		FreeSpaceGB:    freeGB,
		TotalSpaceGB:   totalGB,
		Entries:        entries,
		QuickRoots:     quickRoots,
		ReadWarning:    readWarning,
	}
}

// CreateFileSystemDirectory creates a new folder on local disk.
func (s *Service) CreateFileSystemDirectory(parentPath, name, fullPath string) (string, error) {
	var target string
	if strings.TrimSpace(fullPath) != "" {
		raw := strings.TrimSpace(fullPath)
		if !strings.HasPrefix(raw, "/") {
			return "", fmt.Errorf("%w: 目录路径必须以 / 开头", ErrValidation)
		}
		target = filepath.Clean(raw)
	} else {
		cleanParent := strings.TrimSpace(parentPath)
		cleanName := strings.TrimSpace(name)
		if cleanParent == "" || !strings.HasPrefix(cleanParent, "/") {
			return "", fmt.Errorf("%w: 父级路径无效", ErrValidation)
		}
		if cleanName == "" {
			return "", fmt.Errorf("%w: 请输入新文件夹名称", ErrValidation)
		}
		if strings.ContainsAny(cleanName, `/\`) || cleanName == "." || cleanName == ".." {
			return "", fmt.Errorf("%w: 文件夹名称不能包含路径分隔符或 ..", ErrValidation)
		}
		target = filepath.Join(filepath.Clean(cleanParent), cleanName)
	}

	if target == "/" || target == "." {
		return "", fmt.Errorf("%w: 无法直接创建系统根目录", ErrValidation)
	}

	if err := os.MkdirAll(target, 0o755); err != nil {
		return "", fmt.Errorf("%w: 创建本地目录失败（%v）", ErrValidation, err)
	}
	return target, nil
}

func isProtectedSystemPath(cleanTarget, dbPath string) bool {
	if cleanTarget == "" || cleanTarget == "." || cleanTarget == "/" {
		return true
	}

	protectedTrees := []string{
		"/System",
		"/usr",
		"/bin",
		"/sbin",
		"/dev",
		"/proc",
		"/sys",
	}
	for _, tree := range protectedTrees {
		if cleanTarget == tree || strings.HasPrefix(cleanTarget, tree+"/") {
			return true
		}
	}

	exactRoots := []string{
		"/etc",
		"/private",
		"/private/etc",
		"/var",
		"/private/var",
		"/tmp",
		"/private/tmp",
		"/Library",
		"/Applications",
		"/Users",
		"/home",
		"/Volumes",
		"/mnt",
		"/media",
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		exactRoots = append(exactRoots, filepath.Clean(home))
	}
	if wd, err := os.Getwd(); err == nil && wd != "" {
		exactRoots = append(exactRoots, filepath.Clean(wd))
	}
	for _, root := range exactRoots {
		if cleanTarget == root {
			return true
		}
	}

	if strings.TrimSpace(dbPath) != "" {
		cleanDB := filepath.Clean(dbPath)
		if cleanTarget == cleanDB || strings.HasPrefix(cleanDB, cleanTarget+"/") {
			return true
		}
	}

	return false
}

func rewriteSubpath(original, oldBase, newBase string) (string, bool) {
	trimmed := strings.TrimSpace(original)
	if trimmed == "" {
		return original, false
	}
	cleanOrig := filepath.Clean(trimmed)
	if cleanOrig == oldBase {
		return newBase, true
	}
	if strings.HasPrefix(cleanOrig, oldBase+"/") {
		return newBase + cleanOrig[len(oldBase):], true
	}
	return original, false
}

// applyWorkspacePathRelocationLocked updates mounted root folders, series roots, and bound episode file paths after a rename or move.
func (s *Service) applyWorkspacePathRelocationLocked(relocations [][2]string) bool {
	if len(relocations) == 0 {
		return false
	}
	changed := false
	for _, pair := range relocations {
		oldPath, newPath := pair[0], pair[1]
		if oldPath == "" || newPath == "" || oldPath == newPath {
			continue
		}
		for i := range s.state.Workspace.RootFolders {
			if next, ok := rewriteSubpath(s.state.Workspace.RootFolders[i].Path, oldPath, newPath); ok {
				s.state.Workspace.RootFolders[i].Path = next
				changed = true
			}
		}
		for i := range s.state.Workspace.Series {
			if next, ok := rewriteSubpath(s.state.Workspace.Series[i].RootFolder, oldPath, newPath); ok {
				s.state.Workspace.Series[i].RootFolder = next
				changed = true
			}
			for j := range s.state.Workspace.Series[i].Seasons {
				for k := range s.state.Workspace.Series[i].Seasons[j].Episodes {
					ep := &s.state.Workspace.Series[i].Seasons[j].Episodes[k]
					if next, ok := rewriteSubpath(ep.FilePath, oldPath, newPath); ok {
						ep.FilePath = next
						changed = true
					}
				}
			}
		}
	}
	if changed {
		for i := range s.state.Workspace.RootFolders {
			s.state.Workspace.RootFolders[i] = ProbeRootFolder(s.state.Workspace.RootFolders[i], s.state.Workspace.Series)
		}
	}
	return changed
}

// RenameFileSystemEntry renames a local file or directory and keeps bound library references in sync.
func (s *Service) RenameFileSystemEntry(rawPath, newName string) (string, bool, error) {
	trimmedPath := strings.TrimSpace(rawPath)
	if trimmedPath == "" || !strings.HasPrefix(trimmedPath, "/") {
		return "", false, fmt.Errorf("%w: 目标路径必须为以 / 开头的绝对路径", ErrValidation)
	}
	cleanSrc := filepath.Clean(trimmedPath)
	if isProtectedSystemPath(cleanSrc, s.store.Path()) {
		return "", false, fmt.Errorf("%w: 该系统或应用核心路径受保护，禁止重命名", ErrValidation)
	}

	cleanName := strings.TrimSpace(newName)
	if cleanName == "" {
		return "", false, fmt.Errorf("%w: 请输入新的文件或文件夹名称", ErrValidation)
	}
	if strings.ContainsAny(cleanName, `/\`) || cleanName == "." || cleanName == ".." {
		return "", false, fmt.Errorf("%w: 名称不能包含路径分隔符或 ..", ErrValidation)
	}

	srcInfo, err := os.Stat(cleanSrc)
	if err != nil {
		return "", false, fmt.Errorf("%w: 原路径不存在或无访问权限 (%s)", ErrNotFound, cleanSrc)
	}

	dstPath := filepath.Join(filepath.Dir(cleanSrc), cleanName)
	if dstPath == cleanSrc {
		return dstPath, false, nil
	}

	if dstInfo, dErr := os.Stat(dstPath); dErr == nil {
		if !os.SameFile(srcInfo, dstInfo) {
			return "", false, fmt.Errorf("%w: 同目录下已存在「%s」", ErrValidation, cleanName)
		}
	}

	if err := os.Rename(cleanSrc, dstPath); err != nil {
		return "", false, fmt.Errorf("%w: 重命名失败（%v）", ErrValidation, err)
	}

	s.mu.Lock()
	wsChanged := s.applyWorkspacePathRelocationLocked([][2]string{{cleanSrc, dstPath}})
	if wsChanged {
		_ = s.persistLocked()
	}
	s.mu.Unlock()

	if wsChanged {
		s.broadcastState("workspace_updated", map[string]any{"fsRenamed": dstPath})
	}
	return dstPath, wsChanged, nil
}

func copyDirectoryRecursive(srcDir, dstDir string) error {
	srcInfo, err := os.Stat(srcDir)
	if err != nil {
		return err
	}
	perm := srcInfo.Mode().Perm()
	if perm == 0 {
		perm = 0o755
	}
	if err := os.MkdirAll(dstDir, perm); err != nil {
		return err
	}
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		srcChild := filepath.Join(srcDir, entry.Name())
		dstChild := filepath.Join(dstDir, entry.Name())
		childInfo, sErr := os.Lstat(srcChild)
		if sErr != nil {
			return sErr
		}
		if childInfo.Mode()&os.ModeSymlink != 0 {
			linkTarget, lErr := os.Readlink(srcChild)
			if lErr == nil {
				_ = os.Remove(dstChild)
				_ = os.Symlink(linkTarget, dstChild)
			}
			continue
		}
		if childInfo.IsDir() {
			if err := copyDirectoryRecursive(srcChild, dstChild); err != nil {
				return err
			}
		} else {
			if err := copyFileAtomic(srcChild, dstChild, childInfo.Mode().Perm()); err != nil {
				return err
			}
		}
	}
	return nil
}

func nextCopyDuplicatePath(destDir, baseName string, isDir bool) string {
	ext := ""
	stem := baseName
	if !isDir {
		ext = filepath.Ext(baseName)
		stem = strings.TrimSuffix(baseName, ext)
	}
	for idx := 1; idx <= 99; idx++ {
		suffix := " (副本)"
		if idx > 1 {
			suffix = fmt.Sprintf(" (副本 %d)", idx)
		}
		cand := filepath.Join(destDir, stem+suffix+ext)
		if _, err := os.Stat(cand); os.IsNotExist(err) {
			return cand
		}
	}
	return filepath.Join(destDir, stem+" (副本)"+ext)
}

// TransferFileSystemEntries copies or moves one or more files/directories into rawDestDir.
func (s *Service) TransferFileSystemEntries(mode string, sourcePaths []string, rawDestDir string, overwrite bool) (int, bool, error) {
	normMode := strings.ToLower(strings.TrimSpace(mode))
	if normMode != "copy" && normMode != "move" {
		return 0, false, fmt.Errorf("%w: 传输模式仅支持 copy 或 move", ErrValidation)
	}
	if len(sourcePaths) == 0 {
		return 0, false, fmt.Errorf("%w: 请先选择要复制或移动的项目", ErrValidation)
	}

	trimmedDest := strings.TrimSpace(rawDestDir)
	if trimmedDest == "" || !strings.HasPrefix(trimmedDest, "/") {
		return 0, false, fmt.Errorf("%w: 目标目录无效", ErrValidation)
	}
	cleanDestDir := filepath.Clean(trimmedDest)
	destInfo, err := os.Stat(cleanDestDir)
	if err != nil || !destInfo.IsDir() {
		return 0, false, fmt.Errorf("%w: 目标目录不存在或不是文件夹 (%s)", ErrValidation, cleanDestDir)
	}

	type transferPlan struct {
		src   string
		dst   string
		isDir bool
	}
	plans := make([]transferPlan, 0, len(sourcePaths))
	seenSrc := make(map[string]bool, len(sourcePaths))

	for _, rawSrc := range sourcePaths {
		t := strings.TrimSpace(rawSrc)
		if t == "" {
			continue
		}
		if !strings.HasPrefix(t, "/") {
			return 0, false, fmt.Errorf("%w: 源路径必须为以 / 开头的绝对路径", ErrValidation)
		}
		cleanSrc := filepath.Clean(t)
		if seenSrc[cleanSrc] {
			continue
		}
		seenSrc[cleanSrc] = true

		if normMode == "move" && isProtectedSystemPath(cleanSrc, s.store.Path()) {
			return 0, false, fmt.Errorf("%w: 系统或应用核心路径受保护，禁止移动 (%s)", ErrValidation, cleanSrc)
		}

		sInfo, sErr := os.Stat(cleanSrc)
		if sErr != nil {
			return 0, false, fmt.Errorf("%w: 未找到源路径 %s", ErrNotFound, cleanSrc)
		}

		baseName := filepath.Base(cleanSrc)
		dstPath := filepath.Join(cleanDestDir, baseName)

		if sInfo.IsDir() && (cleanDestDir == cleanSrc || strings.HasPrefix(cleanDestDir, cleanSrc+"/")) {
			return 0, false, fmt.Errorf("%w: 无法将文件夹「%s」复制或移动到其自身或其子目录中", ErrValidation, baseName)
		}

		if dstPath == cleanSrc {
			if normMode == "move" {
				continue
			}
			dstPath = nextCopyDuplicatePath(cleanDestDir, baseName, sInfo.IsDir())
		} else if _, existErr := os.Stat(dstPath); existErr == nil {
			if !overwrite {
				return 0, false, fmt.Errorf("%w: 目标目录已存在同名项「%s」，请开启覆盖或先重命名", ErrValidation, baseName)
			}
		}

		plans = append(plans, transferPlan{
			src:   cleanSrc,
			dst:   dstPath,
			isDir: sInfo.IsDir(),
		})
	}

	relocations := make([][2]string, 0, len(plans))
	completed := 0

	for _, pl := range plans {
		if overwrite && pl.src != pl.dst {
			if _, err := os.Stat(pl.dst); err == nil {
				if isProtectedSystemPath(pl.dst, s.store.Path()) {
					return completed, false, fmt.Errorf("%w: 目标路径受系统保护，无法覆盖 (%s)", ErrValidation, pl.dst)
				}
				_ = os.RemoveAll(pl.dst)
			}
		}

		if normMode == "copy" {
			if pl.isDir {
				if err := copyDirectoryRecursive(pl.src, pl.dst); err != nil {
					return completed, false, fmt.Errorf("%w: 复制文件夹「%s」失败（%v）", ErrValidation, filepath.Base(pl.src), err)
				}
			} else {
				info, _ := os.Stat(pl.src)
				perm := os.FileMode(0o644)
				if info != nil {
					perm = info.Mode().Perm()
				}
				if err := copyFileAtomic(pl.src, pl.dst, perm); err != nil {
					return completed, false, fmt.Errorf("%w: 复制文件「%s」失败（%v）", ErrValidation, filepath.Base(pl.src), err)
				}
			}
			completed++
		} else {
			if err := os.Rename(pl.src, pl.dst); err != nil {
				if errors.Is(err, syscall.EXDEV) {
					if pl.isDir {
						if cErr := copyDirectoryRecursive(pl.src, pl.dst); cErr != nil {
							return completed, false, fmt.Errorf("%w: 跨分区移动文件夹失败（%v）", ErrValidation, cErr)
						}
					} else {
						info, _ := os.Stat(pl.src)
						perm := os.FileMode(0o644)
						if info != nil {
							perm = info.Mode().Perm()
						}
						if cErr := copyFileAtomic(pl.src, pl.dst, perm); cErr != nil {
							return completed, false, fmt.Errorf("%w: 跨分区移动文件失败（%v）", ErrValidation, cErr)
						}
					}
					_ = os.RemoveAll(pl.src)
				} else {
					return completed, false, fmt.Errorf("%w: 移动「%s」失败（%v）", ErrValidation, filepath.Base(pl.src), err)
				}
			}
			relocations = append(relocations, [2]string{pl.src, pl.dst})
			completed++
		}
	}

	wsChanged := false
	if len(relocations) > 0 {
		s.mu.Lock()
		wsChanged = s.applyWorkspacePathRelocationLocked(relocations)
		if wsChanged {
			_ = s.persistLocked()
		}
		s.mu.Unlock()
		if wsChanged {
			s.broadcastState("workspace_updated", map[string]any{"fsMoved": completed})
		}
	}

	return completed, wsChanged, nil
}

// DeleteFileSystemEntries safely deletes selected files or directories from local disk and cleans up bound episode states.
func (s *Service) DeleteFileSystemEntries(rawPaths []string) (int, bool, error) {
	if len(rawPaths) == 0 {
		return 0, false, fmt.Errorf("%w: 请先选择要删除的文件或文件夹", ErrValidation)
	}

	s.mu.RLock()
	mountedRoots := make(map[string]bool, len(s.state.Workspace.RootFolders))
	for _, rf := range s.state.Workspace.RootFolders {
		mountedRoots[filepath.Clean(rf.Path)] = true
	}
	s.mu.RUnlock()

	targets := make([]string, 0, len(rawPaths))
	seen := make(map[string]bool, len(rawPaths))

	for _, raw := range rawPaths {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if !strings.HasPrefix(trimmed, "/") {
			return 0, false, fmt.Errorf("%w: 删除路径必须为以 / 开头的绝对路径", ErrValidation)
		}
		clean := filepath.Clean(trimmed)
		if seen[clean] {
			continue
		}
		seen[clean] = true

		if isProtectedSystemPath(clean, s.store.Path()) {
			return 0, false, fmt.Errorf("%w: 系统或数据库核心路径受保护，禁止删除 (%s)", ErrValidation, clean)
		}
		for mountedPath := range mountedRoots {
			if clean == mountedPath || strings.HasPrefix(mountedPath, clean+"/") {
				return 0, false, fmt.Errorf("%w: 目录「%s」包含已挂载的媒体库根目录，请先在左侧取消挂载后再删除", ErrValidation, clean)
			}
		}
		if _, err := os.Lstat(clean); err != nil {
			return 0, false, fmt.Errorf("%w: 待删除路径不存在 (%s)", ErrNotFound, clean)
		}
		targets = append(targets, clean)
	}

	deleted := 0
	for _, clean := range targets {
		if err := os.RemoveAll(clean); err != nil {
			return deleted, false, fmt.Errorf("%w: 删除「%s」失败（%v）", ErrValidation, filepath.Base(clean), err)
		}
		deleted++
	}

	wsChanged := false
	s.mu.Lock()
	for i := range s.state.Workspace.Series {
		ser := &s.state.Workspace.Series[i]
		for j := range ser.Seasons {
			for k := range ser.Seasons[j].Episodes {
				ep := &ser.Seasons[j].Episodes[k]
				if ep.Status != model.EpisodeDownloaded || strings.TrimSpace(ep.FilePath) == "" {
					continue
				}
				cleanEpPath := filepath.Clean(strings.TrimSpace(ep.FilePath))
				for _, delTarget := range targets {
					if cleanEpPath == delTarget || strings.HasPrefix(cleanEpPath, delTarget+"/") {
						ep.Status = model.EpisodeMissing
						ep.FilePath = ""
						ep.Quality = ""
						ep.SizeGB = 0
						ep.ReleaseGroup = ""
						ep.ManualInPlace = false
						wsChanged = true
						break
					}
				}
			}
		}
	}
	if len(s.state.Workspace.RootFolders) > 0 {
		for i := range s.state.Workspace.RootFolders {
			s.state.Workspace.RootFolders[i] = ProbeRootFolder(s.state.Workspace.RootFolders[i], s.state.Workspace.Series)
		}
	}
	if wsChanged {
		_ = s.persistLocked()
	}
	s.mu.Unlock()

	if wsChanged {
		s.broadcastState("workspace_updated", map[string]any{"fsDeleted": deleted})
	}
	return deleted, wsChanged, nil
}

// DeleteMediaStats summarizes physical disk files, sidecars, and directories removed during episode or series deletion.
type DeleteMediaStats struct {
	DeletedFiles    int `json:"deletedFiles"`
	DeletedSidecars int `json:"deletedSidecars"`
	DeletedDirs     int `json:"deletedDirs"`
}

func hasPathOrDescendantInSet(dirPath string, pathSet map[string]bool) bool {
	if len(pathSet) == 0 {
		return false
	}
	cleanDir := filepath.Clean(dirPath)
	if pathSet[cleanDir] {
		return true
	}
	prefix := cleanDir + "/"
	for p := range pathSet {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}

func isInsideAnyRootSet(target string, roots map[string]bool) bool {
	clean := filepath.Clean(target)
	for r := range roots {
		if r == "" || r == "/" {
			continue
		}
		if strings.HasPrefix(clean, r+"/") {
			return true
		}
	}
	return false
}

func isScrapOrArtworkSidecarFile(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == ".ds_store" || lower == "thumbs.db" || lower == "desktop.ini" || strings.HasPrefix(lower, "._") {
		return true
	}
	ext := strings.ToLower(filepath.Ext(lower))
	if recognizedSidecarExts[ext] {
		return true
	}
	switch ext {
	case ".jpg", ".jpeg", ".png", ".webp", ".tbn":
		stem := strings.TrimSuffix(lower, ext)
		for _, prefix := range []string{
			"poster", "fanart", "banner", "landscape", "clearlogo", "clearart",
			"logo", "thumb", "folder", "cover", "backdrop", "disc", "season",
		} {
			if stem == prefix || strings.HasPrefix(stem, prefix+"-") || strings.HasPrefix(stem, prefix+"_") || strings.HasPrefix(stem, "season0") || strings.HasPrefix(stem, "season1") || strings.HasPrefix(stem, "season2") {
				return true
			}
		}
	}
	return false
}

func directoryHasOnlyScrapMetadata(dirPath string) bool {
	info, err := os.Lstat(dirPath)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return false
	}
	baseDepth := strings.Count(filepath.Clean(dirPath), string(os.PathSeparator))
	onlyScrap := true
	walkErr := filepath.WalkDir(dirPath, func(p string, d os.DirEntry, wErr error) error {
		if wErr != nil {
			onlyScrap = false
			return filepath.SkipAll
		}
		if p == dirPath {
			return nil
		}
		if strings.Count(filepath.Clean(p), string(os.PathSeparator))-baseDepth > 3 {
			onlyScrap = false
			return filepath.SkipAll
		}
		if d.Type()&os.ModeSymlink != 0 {
			onlyScrap = false
			return filepath.SkipAll
		}
		if d.IsDir() {
			return nil
		}
		if IsMediaVideoFile(d.Name()) || !isScrapOrArtworkSidecarFile(d.Name()) {
			onlyScrap = false
			return filepath.SkipAll
		}
		return nil
	})
	return walkErr == nil && onlyScrap
}

func countMediaVideosInDir(dirPath string) int {
	count := 0
	_ = filepath.WalkDir(dirPath, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if IsMediaVideoFile(d.Name()) {
			count++
		}
		return nil
	})
	return count
}

func pruneEmptyMediaParentDirs(startDir, seriesRoot, dbPath string, protectedRoots map[string]bool, allowedContainingRoots map[string]bool) int {
	removed := 0
	cleanSeriesRoot := ""
	if strings.TrimSpace(seriesRoot) != "" && strings.HasPrefix(strings.TrimSpace(seriesRoot), "/") {
		cleanSeriesRoot = filepath.Clean(strings.TrimSpace(seriesRoot))
	}
	cur := filepath.Clean(startDir)
	for range 5 {
		if cur == "" || cur == "." || cur == "/" {
			break
		}
		if isProtectedSystemPath(cur, dbPath) || hasPathOrDescendantInSet(cur, protectedRoots) {
			break
		}
		inAllowedTree := (cleanSeriesRoot != "" && strings.HasPrefix(cur, cleanSeriesRoot+"/")) ||
			isInsideAnyRootSet(cur, allowedContainingRoots)
		if !inAllowedTree {
			break
		}
		entries, err := os.ReadDir(cur)
		if err != nil {
			break
		}
		realEntries := 0
		var junkFiles []string
		for _, e := range entries {
			lower := strings.ToLower(e.Name())
			if !e.IsDir() && (lower == ".ds_store" || lower == "thumbs.db" || lower == "desktop.ini") {
				junkFiles = append(junkFiles, filepath.Join(cur, e.Name()))
				continue
			}
			realEntries++
		}
		if realEntries > 0 {
			break
		}
		for _, jf := range junkFiles {
			_ = os.Remove(jf)
		}
		if err := os.Remove(cur); err != nil {
			break
		}
		removed++
		cur = filepath.Dir(cur)
	}
	return removed
}

func candidateDedicatedSeriesDirs(ser model.Series, naming model.MediaNamingConfig) []string {
	rawRoot := strings.TrimSpace(ser.RootFolder)
	if rawRoot == "" || !strings.HasPrefix(rawRoot, "/") {
		return nil
	}
	cleanRoot := filepath.Clean(rawRoot)
	if cleanRoot == "/" || cleanRoot == "." {
		return nil
	}

	seen := make(map[string]bool)
	out := make([]string, 0, 6)
	addCandidate := func(rel string) {
		rel = strings.TrimSpace(rel)
		if rel == "" || rel == "." || rel == ".." {
			return
		}
		full := filepath.Clean(filepath.Join(cleanRoot, rel))
		if full == cleanRoot || !strings.HasPrefix(full, cleanRoot+"/") || seen[full] {
			return
		}
		seen[full] = true
		out = append(out, full)
	}

	addCandidate(FormatSeriesFolder(naming.SeriesFolderFormat, ser, naming.ReplaceIllegalCharacters))

	cleanTitle := sanitizeSinglePathSegment(ser.Title, naming.ReplaceIllegalCharacters)
	if cleanTitle != "" {
		addCandidate(cleanTitle)
		if ser.Year > 0 {
			addCandidate(fmt.Sprintf("%s (%d)", cleanTitle, ser.Year))
			addCandidate(fmt.Sprintf("%s(%d)", cleanTitle, ser.Year))
		}
	}

	cleanOrig := sanitizeSinglePathSegment(ser.OriginalTitle, naming.ReplaceIllegalCharacters)
	if cleanOrig != "" && !strings.EqualFold(cleanOrig, cleanTitle) {
		addCandidate(cleanOrig)
		if ser.Year > 0 {
			addCandidate(fmt.Sprintf("%s (%d)", cleanOrig, ser.Year))
			addCandidate(fmt.Sprintf("%s(%d)", cleanOrig, ser.Year))
		}
	}

	return out
}

// deleteSingleEpisodePhysicalFileLocked removes a bound episode video file, its matching sidecars, and empty season/series parent folders.
func (s *Service) deleteSingleEpisodePhysicalFileLocked(
	rawVideoPath string,
	seriesRoot string,
	stillReferencedFiles map[string]bool,
	protectedRoots map[string]bool,
	mountedRoots map[string]bool,
) (stats DeleteMediaStats, sharedWithOtherEpisode bool, fileExisted bool, err error) {
	trimmed := strings.TrimSpace(rawVideoPath)
	if trimmed == "" || !strings.HasPrefix(trimmed, "/") {
		return stats, false, false, nil
	}
	cleanVideo := filepath.Clean(trimmed)
	if stillReferencedFiles[cleanVideo] {
		return stats, true, true, nil
	}

	dbPath := s.store.Path()
	if isProtectedSystemPath(cleanVideo, dbPath) || protectedRoots[cleanVideo] {
		return stats, false, false, fmt.Errorf("%w: 目标路径受系统或媒体库根目录保护，禁止删除 (%s)", ErrValidation, cleanVideo)
	}

	info, lErr := os.Lstat(cleanVideo)
	if lErr != nil {
		if errors.Is(lErr, os.ErrNotExist) {
			return stats, false, false, nil
		}
		return stats, false, false, fmt.Errorf("%w: 访问磁盘物理文件失败（%v）", ErrValidation, lErr)
	}
	if info.IsDir() {
		return stats, false, true, fmt.Errorf("%w: 分集文件路径指向了文件夹而非视频文件，已中止删除 (%s)", ErrValidation, cleanVideo)
	}

	sidecars := FindSidecarFiles(cleanVideo)
	if rmErr := os.Remove(cleanVideo); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
		return stats, false, true, fmt.Errorf("%w: 删除磁盘物理视频文件失败（%v）", ErrValidation, rmErr)
	}
	stats.DeletedFiles++

	videoDir := filepath.Dir(cleanVideo)
	for _, scName := range sidecars {
		scPath := filepath.Clean(filepath.Join(videoDir, scName))
		if stillReferencedFiles[scPath] || isProtectedSystemPath(scPath, dbPath) || protectedRoots[scPath] {
			continue
		}
		if scErr := os.Remove(scPath); scErr == nil {
			stats.DeletedSidecars++
		}
	}

	stats.DeletedDirs += pruneEmptyMediaParentDirs(videoDir, seriesRoot, dbPath, protectedRoots, mountedRoots)
	return stats, false, true, nil
}

// deleteSeriesPhysicalFilesLocked removes all physical episode video files, sidecars, and dedicated series directories for deletedSeries.
func (s *Service) deleteSeriesPhysicalFilesLocked(deletedSeries []model.Series, remainingSeries []model.Series) (DeleteMediaStats, error) {
	var total DeleteMediaStats
	if len(deletedSeries) == 0 {
		return total, nil
	}

	dbPath := s.store.Path()
	naming, _ := NormalizeNamingConfig(s.state.Workspace.Naming, false)

	mountedRoots := make(map[string]bool, len(s.state.Workspace.RootFolders))
	protectedRoots := make(map[string]bool, len(s.state.Workspace.RootFolders)+len(deletedSeries)+len(remainingSeries))
	for _, rf := range s.state.Workspace.RootFolders {
		if clean := filepath.Clean(strings.TrimSpace(rf.Path)); clean != "" && strings.HasPrefix(clean, "/") {
			mountedRoots[clean] = true
			protectedRoots[clean] = true
		}
	}
	for _, ser := range deletedSeries {
		if raw := strings.TrimSpace(ser.RootFolder); raw != "" && strings.HasPrefix(raw, "/") {
			clean := filepath.Clean(raw)
			protectedRoots[clean] = true
			mountedRoots[clean] = true
		}
	}
	for _, ser := range remainingSeries {
		if raw := strings.TrimSpace(ser.RootFolder); raw != "" && strings.HasPrefix(raw, "/") {
			clean := filepath.Clean(raw)
			protectedRoots[clean] = true
			mountedRoots[clean] = true
		}
	}

	stillReferencedFiles := make(map[string]bool)
	remainingProtectedDirs := make(map[string]bool)
	for _, ser := range remainingSeries {
		for _, d := range candidateDedicatedSeriesDirs(ser, naming) {
			remainingProtectedDirs[d] = true
		}
		for _, sea := range ser.Seasons {
			for _, ep := range sea.Episodes {
				rawFP := strings.TrimSpace(ep.FilePath)
				if rawFP == "" || !strings.HasPrefix(rawFP, "/") {
					continue
				}
				cleanFP := filepath.Clean(rawFP)
				stillReferencedFiles[cleanFP] = true
				remainingProtectedDirs[filepath.Dir(cleanFP)] = true
			}
		}
	}

	type epFileTarget struct {
		path       string
		seriesRoot string
		series     model.Series
	}
	seenFiles := make(map[string]bool)
	fileTargets := make([]epFileTarget, 0)

	for _, ser := range deletedSeries {
		for _, sea := range ser.Seasons {
			for _, ep := range sea.Episodes {
				rawFP := strings.TrimSpace(ep.FilePath)
				if rawFP == "" || !strings.HasPrefix(rawFP, "/") {
					continue
				}
				cleanFP := filepath.Clean(rawFP)
				if seenFiles[cleanFP] || stillReferencedFiles[cleanFP] {
					continue
				}
				if isProtectedSystemPath(cleanFP, dbPath) || protectedRoots[cleanFP] {
					return total, fmt.Errorf("%w: 分集路径受系统或媒体库根目录保护，禁止删除 (%s)", ErrValidation, cleanFP)
				}
				if info, err := os.Lstat(cleanFP); err == nil && info.IsDir() {
					return total, fmt.Errorf("%w: 分集路径异常指向了文件夹而非视频文件，已中止删除 (%s)", ErrValidation, cleanFP)
				}
				seenFiles[cleanFP] = true
				fileTargets = append(fileTargets, epFileTarget{
					path:       cleanFP,
					seriesRoot: ser.RootFolder,
					series:     ser,
				})
			}
		}
	}

	// 1. Delete all bound episode video files & matching sidecars
	inPlaceParentDirs := make([]epFileTarget, 0, len(fileTargets))
	for _, ft := range fileTargets {
		st, _, _, err := s.deleteSingleEpisodePhysicalFileLocked(
			ft.path,
			ft.seriesRoot,
			stillReferencedFiles,
			protectedRoots,
			mountedRoots,
		)
		if err != nil {
			return total, err
		}
		total.DeletedFiles += st.DeletedFiles
		total.DeletedSidecars += st.DeletedSidecars
		total.DeletedDirs += st.DeletedDirs
		inPlaceParentDirs = append(inPlaceParentDirs, epFileTarget{
			path:       filepath.Dir(ft.path),
			seriesRoot: ft.seriesRoot,
			series:     ft.series,
		})
	}

	// 2. Remove dedicated series folders under each deleted series's RootFolder
	seenDirs := make(map[string]bool)
	for _, ser := range deletedSeries {
		cleanRoot := ""
		if raw := strings.TrimSpace(ser.RootFolder); raw != "" && strings.HasPrefix(raw, "/") {
			cleanRoot = filepath.Clean(raw)
		}
		for _, candDir := range candidateDedicatedSeriesDirs(ser, naming) {
			if seenDirs[candDir] {
				continue
			}
			seenDirs[candDir] = true

			if isProtectedSystemPath(candDir, dbPath) ||
				hasPathOrDescendantInSet(candDir, protectedRoots) ||
				hasPathOrDescendantInSet(candDir, stillReferencedFiles) ||
				hasPathOrDescendantInSet(candDir, remainingProtectedDirs) {
				continue
			}

			info, err := os.Lstat(candDir)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				return total, fmt.Errorf("%w: 访问剧集目录「%s」失败（%v）", ErrValidation, candDir, err)
			}
			if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				continue
			}

			extraVideos := countMediaVideosInDir(candDir)
			if rmErr := os.RemoveAll(candDir); rmErr != nil {
				return total, fmt.Errorf("%w: 删除剧集物理目录「%s」失败（%v）", ErrValidation, candDir, rmErr)
			}
			total.DeletedFiles += extraVideos
			total.DeletedDirs++
			total.DeletedDirs += pruneEmptyMediaParentDirs(filepath.Dir(candDir), cleanRoot, dbPath, protectedRoots, mountedRoots)
		}
	}

	// 3. Clean up non-canonical in-place release folders if only scrap metadata/artwork remains (zero other video files)
	for _, pd := range inPlaceParentDirs {
		curDir := filepath.Clean(pd.path)
		if seenDirs[curDir] || curDir == "" || curDir == "." || curDir == "/" {
			continue
		}
		seenDirs[curDir] = true

		cleanRoot := ""
		if raw := strings.TrimSpace(pd.seriesRoot); raw != "" && strings.HasPrefix(raw, "/") {
			cleanRoot = filepath.Clean(raw)
		}
		inRoot := cleanRoot != "" && strings.HasPrefix(curDir, cleanRoot+"/")
		matchesTitle := filenameMatchesSeriesTitle(filepath.Base(curDir), pd.series)
		if !inRoot && !matchesTitle {
			continue
		}
		if isProtectedSystemPath(curDir, dbPath) ||
			hasPathOrDescendantInSet(curDir, protectedRoots) ||
			hasPathOrDescendantInSet(curDir, stillReferencedFiles) ||
			hasPathOrDescendantInSet(curDir, remainingProtectedDirs) {
			continue
		}
		if directoryHasOnlyScrapMetadata(curDir) {
			if err := os.RemoveAll(curDir); err == nil {
				total.DeletedDirs++
				total.DeletedDirs += pruneEmptyMediaParentDirs(filepath.Dir(curDir), cleanRoot, dbPath, protectedRoots, mountedRoots)
			}
		}
	}

	return total, nil
}

func resolveAnchoredInPlaceSeriesDir(ser model.Series, cleanRoot string) string {
	for _, sea := range ser.Seasons {
		for _, ep := range sea.Episodes {
			if ep.Status != model.EpisodeDownloaded || !ep.ManualInPlace || strings.TrimSpace(ep.FilePath) == "" {
				continue
			}
			epDir := filepath.Dir(filepath.Clean(strings.TrimSpace(ep.FilePath)))
			if epDir == cleanRoot || !strings.HasPrefix(epDir, cleanRoot+string(os.PathSeparator)) {
				continue
			}
			if _, isSeasonDir := inferSeasonFromDir(epDir); isSeasonDir {
				parentDir := filepath.Dir(epDir)
				if parentDir != cleanRoot && strings.HasPrefix(parentDir, cleanRoot+string(os.PathSeparator)) {
					if st, err := os.Stat(parentDir); err == nil && st.IsDir() && filenameMatchesSeriesTitle(filepath.Base(parentDir), ser) {
						return parentDir
					}
				}
			} else if st, err := os.Stat(epDir); err == nil && st.IsDir() && filenameMatchesSeriesTitle(filepath.Base(epDir), ser) {
				return epDir
			}
		}
	}
	return ""
}

// ensureEmptySeriesFoldersLocked creates missing physical series and monitored season directories on writable local RootFolders
// whenever MediaNamingConfig.CreateEmptySeriesFolders is enabled.
func (s *Service) ensureEmptySeriesFoldersLocked(seriesIDSet map[string]bool) int {
	naming, _ := NormalizeNamingConfig(s.state.Workspace.Naming, false)
	if !naming.CreateEmptySeriesFolders || naming.AutoCleanFolders {
		return 0
	}

	rootByPath := make(map[string]model.RootFolder, len(s.state.Workspace.RootFolders))
	mountedSet := make(map[string]bool, len(s.state.Workspace.RootFolders))
	for _, rf := range s.state.Workspace.RootFolders {
		if clean := filepath.Clean(strings.TrimSpace(rf.Path)); clean != "" && strings.HasPrefix(clean, "/") {
			rootByPath[clean] = rf
			mountedSet[clean] = true
		}
	}

	dbPath := s.store.Path()
	created := 0

	for _, ser := range s.state.Workspace.Series {
		if len(seriesIDSet) > 0 && !seriesIDSet[ser.ID] {
			continue
		}
		rawRoot := strings.TrimSpace(ser.RootFolder)
		if rawRoot == "" || !strings.HasPrefix(rawRoot, "/") {
			continue
		}
		cleanRoot := filepath.Clean(rawRoot)
		if cleanRoot == "/" || cleanRoot == "." || isProtectedCleanupScanRoot(cleanRoot, dbPath, mountedSet, defaultAllowedCleanupMountRoots, isProtectedSystemPath) {
			continue
		}
		if rf, mounted := rootByPath[cleanRoot]; mounted {
			if rf.IsSimulated || !rf.Accessible || !rf.Writable {
				continue
			}
		}
		rootInfo, err := os.Stat(cleanRoot)
		if err != nil || !rootInfo.IsDir() || !isPathWritable(cleanRoot) {
			continue
		}

		seriesDir := resolveAnchoredInPlaceSeriesDir(ser, cleanRoot)
		if seriesDir == "" {
			relSeries := strings.TrimSpace(FormatSeriesFolder(naming.SeriesFolderFormat, ser, naming.ReplaceIllegalCharacters))
			if relSeries == "" || relSeries == "." || relSeries == ".." {
				continue
			}
			seriesDir = filepath.Clean(filepath.Join(cleanRoot, relSeries))
		}
		if seriesDir == cleanRoot || !strings.HasPrefix(seriesDir, cleanRoot+string(os.PathSeparator)) || isProtectedSystemPath(seriesDir, dbPath) {
			continue
		}

		if _, sErr := os.Stat(seriesDir); errors.Is(sErr, os.ErrNotExist) {
			if mkErr := os.MkdirAll(seriesDir, 0o755); mkErr != nil {
				continue
			}
			created++
		}

		if strings.EqualFold(strings.TrimSpace(ser.MediaType), "movie") {
			continue
		}

		for _, sea := range ser.Seasons {
			if !sea.Monitored {
				continue
			}
			seasonRel := strings.TrimSpace(FormatSeasonFolder(naming.SeasonFolderFormat, sea.SeasonNumber, naming.ReplaceIllegalCharacters))
			if seasonRel == "" || seasonRel == "." || seasonRel == ".." {
				continue
			}
			seasonDir := filepath.Clean(filepath.Join(seriesDir, seasonRel))
			if seasonDir == seriesDir || !strings.HasPrefix(seasonDir, seriesDir+string(os.PathSeparator)) {
				continue
			}
			if _, seaErr := os.Stat(seasonDir); errors.Is(seaErr, os.ErrNotExist) {
				if mkErr := os.MkdirAll(seasonDir, 0o755); mkErr == nil {
					created++
				}
			}
		}
	}

	return created
}

// reconcileSeriesDiskFilesLocked calibrates downloaded episode records against real local disk files:
// - Skips virtual/simulated RootFolders and temporarily unmounted/offline RootFolders so transient NAS disconnects never wipe library state.
// - Resets episodes whose bound video file was deleted on disk back to missing/upcoming and clears stale metadata.
// - Checks disk before backfilling empty FilePath on downloaded episodes, avoiding fabricated non-existent local file paths.
// - Refreshes SizeGB when on-disk file size changed.
func (s *Service) reconcileSeriesDiskFilesLocked(seriesIDSet map[string]bool, todayISO, canonicalTZ string) (missingReset int, sizeUpdated int) {
	naming, _ := NormalizeNamingConfig(s.state.Workspace.Naming, false)

	rootByPath := make(map[string]model.RootFolder, len(s.state.Workspace.RootFolders))
	for _, rf := range s.state.Workspace.RootFolders {
		if clean := filepath.Clean(strings.TrimSpace(rf.Path)); clean != "" && strings.HasPrefix(clean, "/") {
			rootByPath[clean] = rf
		}
	}

	resolveUnboundStatus := func(ser model.Series, ep model.Episode) model.EpisodeStatus {
		if ep.AirDate != "" {
			aired := ep.AirDate <= todayISO
			if slot, ok := ConvertEpisodeAirSlot(ser, ep, canonicalTZ); ok {
				aired = slot.LocalDateISO <= todayISO
			}
			if !aired {
				return model.EpisodeUpcoming
			}
		}
		return model.EpisodeMissing
	}

	classifyRoot := func(cleanRoot string) (simulated bool, offline bool) {
		if cleanRoot == "" || cleanRoot == "." {
			return false, true
		}
		if rf, ok := rootByPath[cleanRoot]; ok {
			if rf.IsSimulated {
				return true, false
			}
			if !rf.Accessible {
				return false, true
			}
		}
		st, err := os.Stat(cleanRoot)
		if err != nil || !st.IsDir() {
			return false, true
		}
		return false, false
	}

	isFileOnSkippedMount := func(cleanFP, seriesCleanRoot string) bool {
		for rPath, rf := range rootByPath {
			if cleanFP == rPath || strings.HasPrefix(cleanFP, rPath+string(os.PathSeparator)) {
				if rf.IsSimulated || !rf.Accessible {
					return true
				}
				st, err := os.Stat(rPath)
				return err != nil || !st.IsDir()
			}
		}
		if seriesCleanRoot != "" && (cleanFP == seriesCleanRoot || strings.HasPrefix(cleanFP, seriesCleanRoot+string(os.PathSeparator))) {
			return false
		}
		for _, volPrefix := range []string{"/Volumes/", "/mnt/", "/media/"} {
			if strings.HasPrefix(cleanFP, volPrefix) {
				rem := strings.TrimPrefix(cleanFP, volPrefix)
				if slash := strings.IndexByte(rem, '/'); slash > 0 {
					mountRoot := volPrefix + rem[:slash]
					if st, err := os.Stat(mountRoot); err != nil || !st.IsDir() {
						return true
					}
				}
			}
		}
		return false
	}

	rssBump := false
	for i := range s.state.Workspace.Series {
		if len(seriesIDSet) > 0 && !seriesIDSet[s.state.Workspace.Series[i].ID] {
			continue
		}
		ser := &s.state.Workspace.Series[i]
		rawRoot := strings.TrimSpace(ser.RootFolder)
		cleanRoot := ""
		if rawRoot != "" && strings.HasPrefix(rawRoot, "/") {
			cleanRoot = filepath.Clean(rawRoot)
		}
		simulated, offline := classifyRoot(cleanRoot)

		for j := range ser.Seasons {
			for k := range ser.Seasons[j].Episodes {
				ep := &ser.Seasons[j].Episodes[k]
				if ep.Status != model.EpisodeDownloaded {
					continue
				}
				rawFP := strings.TrimSpace(ep.FilePath)
				if rawFP == "" {
					grp := ep.ReleaseGroup
					if grp == "" {
						grp = "WEB"
					}
					_, _, fullPath := BuildEpisodeFilePath(*ser, *ep, ep.Quality, grp, "", naming)
					if simulated {
						ep.FilePath = fullPath
						sizeUpdated++
					} else if !offline {
						if st, err := os.Stat(fullPath); err == nil && !st.IsDir() {
							ep.FilePath = fullPath
							if diskGB := computeFileSizeGB(st.Size()); diskGB > 0 {
								ep.SizeGB = diskGB
							}
							sizeUpdated++
						} else if errors.Is(err, os.ErrNotExist) || (err == nil && st.IsDir()) {
							ep.Status = resolveUnboundStatus(*ser, *ep)
							ep.FilePath = ""
							ep.Quality = ""
							ep.SizeGB = 0
							ep.ReleaseGroup = ""
							ep.ManualInPlace = false
							missingReset++
							if ser.Monitored && ser.Seasons[j].Monitored && ep.Monitored {
								rssBump = true
							}
						}
					}
					continue
				}

				if simulated || offline || !strings.HasPrefix(rawFP, "/") {
					continue
				}
				cleanFP := filepath.Clean(rawFP)
				if isFileOnSkippedMount(cleanFP, cleanRoot) {
					continue
				}
				st, err := os.Stat(cleanFP)
				if err != nil {
					if errors.Is(err, os.ErrNotExist) {
						ep.Status = resolveUnboundStatus(*ser, *ep)
						ep.FilePath = ""
						ep.Quality = ""
						ep.SizeGB = 0
						ep.ReleaseGroup = ""
						ep.ManualInPlace = false
						missingReset++
						if ser.Monitored && ser.Seasons[j].Monitored && ep.Monitored {
							rssBump = true
						}
					}
					continue
				}
				if st.IsDir() {
					ep.Status = resolveUnboundStatus(*ser, *ep)
					ep.FilePath = ""
					ep.Quality = ""
					ep.SizeGB = 0
					ep.ReleaseGroup = ""
					ep.ManualInPlace = false
					missingReset++
					if ser.Monitored && ser.Seasons[j].Monitored && ep.Monitored {
						rssBump = true
					}
					continue
				}
				if diskGB := computeFileSizeGB(st.Size()); diskGB > 0 && math.Abs(ep.SizeGB-diskGB) >= 0.01 {
					ep.SizeGB = diskGB
					sizeUpdated++
				}
			}
		}
	}

	if rssBump {
		s.bumpRssLibraryMonitorVersionLocked()
	}
	return missingReset, sizeUpdated
}


