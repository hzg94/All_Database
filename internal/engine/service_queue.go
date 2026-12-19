package engine

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"jumai/internal/indexer"
	"jumai/internal/model"
	"jumai/internal/security"
	"jumai/internal/store"
)

func resolveClientForQueueItem(clients []model.DownloadClient, q model.QueueItem) (model.DownloadClient, bool) {
	wantProto := normalizeReleaseProtocol(q.Protocol)
	if q.DownloadClientID != "" {
		for _, raw := range clients {
			if raw.ID == q.DownloadClientID {
				return NormalizeDownloadClient(raw), true
			}
		}
	}
	if q.DownloadClient != "" {
		for _, raw := range clients {
			if strings.EqualFold(strings.TrimSpace(raw.Name), strings.TrimSpace(q.DownloadClient)) {
				return NormalizeDownloadClient(raw), true
			}
		}
	}
	_, protoMatched := filterDownloadClientsForProtocol(clients, wantProto)
	if len(protoMatched) > 0 {
		for _, c := range protoMatched {
			if c.Status == "online" {
				return c, true
			}
		}
		return protoMatched[0], true
	}
	return model.DownloadClient{}, false
}

func effectiveRemoveSource(dc model.DownloadClient) bool {
	if dc.RemoveSourceFiles != nil {
		return *dc.RemoveSourceFiles
	}
	return dc.RemoveCompletedDownloads
}

type localSourceCleanupPlan struct {
	candidateFiles []string
	candidateDirs  []string
	protectedRoots map[string]bool
	stopDirs       []string
	dbPath         string
}

func (p *localSourceCleanupPlan) cleanupParentDirs(startDir string) {
	if p == nil || len(p.stopDirs) == 0 {
		return
	}
	cleanStart := filepath.Clean(strings.TrimSpace(startDir))
	if cleanStart == "" || cleanStart == "." || cleanStart == "/" {
		return
	}
	for _, stopDir := range p.stopDirs {
		if stopDir == "" {
			continue
		}
		if strings.HasPrefix(cleanStart, stopDir+string(os.PathSeparator)) {
			cleanupEmptyParentDirs(cleanStart, stopDir)
		}
	}
}

func (p *localSourceCleanupPlan) isSafeCandidate(cleanPath string) bool {
	if cleanPath == "" || cleanPath == "." || cleanPath == "/" {
		return false
	}
	if isProtectedSystemPath(cleanPath, p.dbPath) {
		return false
	}
	return !hasPathOrDescendantInSet(cleanPath, p.protectedRoots)
}

func (p *localSourceCleanupPlan) execute() int {
	if p == nil {
		return 0
	}
	removed := 0
	for _, cand := range p.candidateFiles {
		if !p.isSafeCandidate(cand) {
			continue
		}
		st, err := os.Stat(cand)
		if err != nil || st.IsDir() {
			continue
		}
		if err := os.Remove(cand); err == nil {
			removed++
			candDir := filepath.Dir(cand)
			for _, sc := range FindSidecarFiles(cand) {
				cleanSC := filepath.Clean(filepath.Join(candDir, sc))
				if p.isSafeCandidate(cleanSC) {
					if scErr := os.Remove(cleanSC); scErr == nil {
						removed++
					}
				}
			}
			p.cleanupParentDirs(filepath.Dir(cand))
		}
	}
	for _, cand := range p.candidateDirs {
		if !p.isSafeCandidate(cand) {
			continue
		}
		st, err := os.Stat(cand)
		if err != nil || !st.IsDir() {
			continue
		}
		if err := os.RemoveAll(cand); err == nil {
			removed++
			p.cleanupParentDirs(filepath.Dir(cand))
		}
	}
	return removed
}

func (s *Service) hasOtherQueueItemForTaskLocked(excludeQueueID string, item model.QueueItem) bool {
	wantExt := strings.ToLower(strings.TrimSpace(item.ExternalID))
	wantHash := NormalizeInfoHash(item.InfoHash)
	wantContent := strings.TrimSpace(item.ContentPath)
	for _, q := range s.state.Workspace.Queue {
		if q.ID == excludeQueueID {
			continue
		}
		if wantExt != "" && strings.EqualFold(strings.TrimSpace(q.ExternalID), wantExt) {
			return true
		}
		if wantHash != "" && NormalizeInfoHash(q.InfoHash) == wantHash {
			return true
		}
		if wantContent != "" && sameCleanSlashPath(q.ContentPath, wantContent) {
			return true
		}
	}
	return false
}

func (s *Service) buildLocalSourceCleanupPlanLocked(
	dc model.DownloadClient,
	hasClient bool,
	item model.QueueItem,
	extraProtectedPaths ...string,
) *localSourceCleanupPlan {
	protectedRoots := make(map[string]bool)
	addProtected := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || trimmed == "." {
			return
		}
		clean := filepath.Clean(trimmed)
		if clean != "" && clean != "." {
			protectedRoots[clean] = true
		}
	}

	seenRoots := make(map[string]bool)
	var libraryRoots []string
	addLibRoot := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || !strings.HasPrefix(trimmed, "/") {
			return
		}
		clean := filepath.Clean(trimmed)
		if clean != "" && clean != "." && !seenRoots[clean] {
			seenRoots[clean] = true
			libraryRoots = append(libraryRoots, clean)
		}
	}

	for _, rf := range s.state.Workspace.RootFolders {
		addProtected(rf.Path)
		addLibRoot(rf.Path)
	}
	for _, ser := range s.state.Workspace.Series {
		addProtected(ser.RootFolder)
		addLibRoot(ser.RootFolder)
		for _, sea := range ser.Seasons {
			for _, ep := range sea.Episodes {
				addProtected(ep.FilePath)
			}
		}
	}
	for _, epPath := range extraProtectedPaths {
		addProtected(epPath)
	}

	stopSeen := make(map[string]bool)
	var stopDirs []string
	addStopDir := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return
		}
		clean := filepath.Clean(trimmed)
		if clean != "" && clean != "." && clean != "/" && !stopSeen[clean] {
			stopSeen[clean] = true
			stopDirs = append(stopDirs, clean)
		}
		addProtected(clean)
	}

	if hasClient {
		addStopDir(dc.LocalPath)
		addStopDir(dc.SavePath)
		addStopDir(MapDownloadClientPath(dc, dc.SavePath))
		addProtected(dc.RemotePath)
	}
	addStopDir(item.SavePath)
	if hasClient {
		addStopDir(MapDownloadClientPath(dc, item.SavePath))
	}

	baseSaveRaw := strings.TrimSpace(item.SavePath)
	if baseSaveRaw == "" && hasClient {
		baseSaveRaw = strings.TrimSpace(dc.SavePath)
	}

	seenCand := make(map[string]bool)
	var candFiles []string
	var candDirs []string
	addCand := func(cand string) {
		clean := filepath.Clean(strings.TrimSpace(cand))
		if clean == "" || clean == "." || clean == "/" || seenCand[clean] {
			return
		}
		seenCand[clean] = true
		if isProtectedSystemPath(clean, s.store.Path()) || hasPathOrDescendantInSet(clean, protectedRoots) {
			return
		}
		st, err := os.Stat(clean)
		if err != nil {
			return
		}
		if st.IsDir() {
			candDirs = append(candDirs, clean)
		} else {
			candFiles = append(candFiles, clean)
		}
	}

	for _, rawTF := range item.TaskFiles {
		cleanTF := strings.TrimSpace(rawTF)
		if cleanTF == "" {
			continue
		}
		fullRaw := cleanTF
		if !strings.HasPrefix(cleanTF, "/") && !strings.Contains(cleanTF, ":\\") && baseSaveRaw != "" {
			fullRaw = strings.TrimRight(baseSaveRaw, "/\\") + "/" + strings.TrimLeft(cleanTF, "/\\")
		}
		for _, cand := range expandMappedDownloadPaths(dc, fullRaw, baseSaveRaw, libraryRoots) {
			addCand(cand)
		}
	}

	if rawContent := strings.TrimSpace(item.ContentPath); rawContent != "" {
		for _, cand := range expandMappedDownloadPaths(dc, rawContent, baseSaveRaw, libraryRoots) {
			addCand(cand)
		}
	}

	return &localSourceCleanupPlan{
		candidateFiles: candFiles,
		candidateDirs:  candDirs,
		protectedRoots: protectedRoots,
		stopDirs:       stopDirs,
		dbPath:         s.store.Path(),
	}
}

type postImportClientCleanup struct {
	client           model.DownloadClient
	externalID       string
	infoHash         string
	removeClientTask bool
	deleteFiles      bool
	localPlan        *localSourceCleanupPlan
}

func (c *postImportClientCleanup) run() {
	if c == nil {
		return
	}
	if c.removeClientTask && (c.externalID != "" || c.infoHash != "") {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		_ = RemoveDownloadTask(ctx, c.client, c.externalID, c.infoHash, c.deleteFiles)
		cancel()
	}
	if c.deleteFiles && c.localPlan != nil {
		_ = c.localPlan.execute()
	}
}

func (s *Service) buildDownloadResolveContextLocked(dc model.DownloadClient, item model.QueueItem, allowSharedFallback bool) DownloadResolveContext {
	naming, _ := NormalizeNamingConfig(s.state.Workspace.Naming, false)

	seenRoots := make(map[string]bool)
	roots := make([]string, 0, len(s.state.Workspace.RootFolders)+4)
	addRoot := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || !strings.HasPrefix(trimmed, "/") {
			return
		}
		clean := filepath.Clean(trimmed)
		if clean != "" && clean != "." && !seenRoots[clean] {
			seenRoots[clean] = true
			roots = append(roots, clean)
		}
	}
	for _, rf := range s.state.Workspace.RootFolders {
		addRoot(rf.Path)
	}
	for _, ser := range s.state.Workspace.Series {
		addRoot(ser.RootFolder)
	}

	downloadRoots := make(map[string]bool)
	for _, rawDL := range []string{item.SavePath, dc.SavePath, dc.LocalPath} {
		if mapped := MapDownloadClientPath(dc, rawDL); mapped != "" && mapped != "/" {
			downloadRoots[filepath.Clean(mapped)] = true
		}
	}

	seenProtected := make(map[string]bool)
	protected := make([]string, 0, len(s.state.Workspace.Series)*2)
	addProtected := func(dir string) {
		clean := filepath.Clean(strings.TrimSpace(dir))
		if clean == "" || clean == "." || clean == "/" || seenRoots[clean] || downloadRoots[clean] || seenProtected[clean] {
			return
		}
		seenProtected[clean] = true
		protected = append(protected, clean)
	}

	bound := make(map[string]string)
	for _, ser := range s.state.Workspace.Series {
		for _, candDir := range candidateDedicatedSeriesDirs(ser, naming) {
			addProtected(candDir)
		}
		for _, sea := range ser.Seasons {
			for _, otherEp := range sea.Episodes {
				rawFP := strings.TrimSpace(otherEp.FilePath)
				if otherEp.Status != model.EpisodeDownloaded || rawFP == "" || !strings.HasPrefix(rawFP, "/") {
					continue
				}
				cleanFP := filepath.Clean(rawFP)
				bound[cleanFP] = otherEp.ID
				epDir := filepath.Dir(cleanFP)
				if isPathInsideAnyDirList(epDir, roots) {
					addProtected(epDir)
				}
			}
		}
	}

	return DownloadResolveContext{
		LibraryRoots:            roots,
		ProtectedSeriesDirs:     protected,
		BoundEpisodeFiles:       bound,
		AllowSharedSaveFallback: allowSharedFallback,
	}
}

// resolveEpisodeImportDestination builds the target library path for a newly downloaded episode.
// If the series already has in-place bound episodes organized in a dedicated series/season folder under ser.RootFolder
// (e.g. /media/动漫/F/FX战士久留美(2026)/Season 01 when RootFolder is /media), it archives new episodes into that
// existing series directory instead of splitting the series across two folders.
func resolveEpisodeImportDestination(
	ser model.Series,
	ep model.Episode,
	qual model.QualityTier,
	grp string,
	srcBaseName string,
	srcExt string,
	naming model.MediaNamingConfig,
) (folderPath string, fileName string, dstFullPath string) {
	folderPath, fileName, dstFullPath = BuildEpisodeFilePathWithExt(
		ser,
		ep,
		qual,
		grp,
		srcBaseName,
		srcExt,
		naming,
	)

	rawRoot := strings.TrimSpace(ser.RootFolder)
	if rawRoot == "" || !strings.HasPrefix(rawRoot, "/") {
		return folderPath, fileName, dstFullPath
	}
	cleanRoot := filepath.Clean(rawRoot)

	// 1. Check same-season existing in-place bound episodes inside ser.RootFolder
	for _, sea := range ser.Seasons {
		if sea.SeasonNumber != ep.SeasonNumber {
			continue
		}
		for _, other := range sea.Episodes {
			if other.ID == ep.ID || other.Status != model.EpisodeDownloaded || !other.ManualInPlace || strings.TrimSpace(other.FilePath) == "" {
				continue
			}
			epDir := filepath.Dir(filepath.Clean(strings.TrimSpace(other.FilePath)))
			if epDir == cleanRoot || !strings.HasPrefix(epDir, cleanRoot+string(os.PathSeparator)) {
				continue
			}
			if st, err := os.Stat(epDir); err != nil || !st.IsDir() {
				continue
			}
			parentDir := filepath.Dir(epDir)
			dirSeason, isSeasonDir := inferSeasonFromDir(epDir)
			if (isSeasonDir && dirSeason == ep.SeasonNumber && filenameMatchesSeriesTitle(filepath.Base(parentDir), ser)) ||
				filenameMatchesSeriesTitle(filepath.Base(epDir), ser) {
				return epDir, fileName, filepath.Join(epDir, fileName)
			}
		}
	}

	// 2. Check other-season existing in-place bound episodes inside ser.RootFolder to anchor the series folder
	seasonDirName := FormatSeasonFolder(naming.SeasonFolderFormat, ep.SeasonNumber, naming.ReplaceIllegalCharacters)
	for _, sea := range ser.Seasons {
		for _, other := range sea.Episodes {
			if other.Status != model.EpisodeDownloaded || !other.ManualInPlace || strings.TrimSpace(other.FilePath) == "" {
				continue
			}
			epDir := filepath.Dir(filepath.Clean(strings.TrimSpace(other.FilePath)))
			if _, isSeasonDir := inferSeasonFromDir(epDir); !isSeasonDir {
				continue
			}
			seriesDirOnDisk := filepath.Dir(epDir)
			if seriesDirOnDisk == cleanRoot || !strings.HasPrefix(seriesDirOnDisk, cleanRoot+string(os.PathSeparator)) {
				continue
			}
			if st, err := os.Stat(seriesDirOnDisk); err == nil && st.IsDir() && filenameMatchesSeriesTitle(filepath.Base(seriesDirOnDisk), ser) {
				targetDir := filepath.Join(seriesDirOnDisk, seasonDirName)
				return targetDir, fileName, filepath.Join(targetDir, fileName)
			}
		}
	}

	return folderPath, fileName, dstFullPath
}

// importQueueItemPhysicalLocked locates the real downloaded video on disk, hardlinks/copies/moves it (plus sidecar subtitles)
// into the series root folder using the configured naming template, and updates library state.
func (s *Service) importQueueItemPhysicalLocked(queueID string) (*postImportClientCleanup, string, error) {
	return s.importQueueItemPhysicalWithOptionsLocked(queueID, nil)
}

func (s *Service) importQueueItemPhysicalWithOptionsLocked(queueID string, removeSourceOverride *bool) (*postImportClientCleanup, string, error) {
	qIdx := -1
	for i, q := range s.state.Workspace.Queue {
		if q.ID == queueID {
			qIdx = i
			break
		}
	}
	if qIdx == -1 {
		return nil, "", ErrNotFound
	}
	item := s.state.Workspace.Queue[qIdx]

	dc, hasClient := resolveClientForQueueItem(s.state.Workspace.DownloadClients, item)

	sIdx, seaIdx, epIdx := -1, -1, -1
	for i := range s.state.Workspace.Series {
		if s.state.Workspace.Series[i].ID != item.SeriesID {
			continue
		}
		sIdx = i
		for j := range s.state.Workspace.Series[i].Seasons {
			for k := range s.state.Workspace.Series[i].Seasons[j].Episodes {
				if s.state.Workspace.Series[i].Seasons[j].Episodes[k].ID == item.EpisodeID {
					seaIdx = j
					epIdx = k
					break
				}
			}
			if seaIdx != -1 {
				break
			}
		}
		break
	}
	if sIdx == -1 || seaIdx == -1 || epIdx == -1 {
		// Orphaned queue item whose series/episode was deleted
		s.state.Workspace.Queue = append(s.state.Workspace.Queue[:qIdx], s.state.Workspace.Queue[qIdx+1:]...)
		return nil, "", nil
	}

	ser := &s.state.Workspace.Series[sIdx]
	ep := &ser.Seasons[seaIdx].Episodes[epIdx]

	if strings.TrimSpace(ser.RootFolder) == "" {
		return nil, "", fmt.Errorf("%w: 剧集《%s》尚未配置媒体库存储根目录，无法归档入库", ErrValidation, ser.Title)
	}

	// Verify download actually completed BEFORE resolving disk files (prevents importing pre-allocated incomplete files)
	if item.Status != "completed" && item.Progress < 99.9 {
		return nil, "", fmt.Errorf("%w: 任务在 %s 中尚未下载完成（当前真实进度 %.1f%%），请等待下载 100%% 完成后再入库", ErrValidation, item.DownloadClient, item.Progress)
	}

	rctx := s.buildDownloadResolveContextLocked(dc, item, true)
	srcVideoPath, resolveErr := ResolveCompletedVideoFileWithContext(dc, item, *ser, *ep, rctx)
	if resolveErr != nil {
		return nil, "", resolveErr
	}

	grp := ExtractReleaseGroup(item.ReleaseTitle)
	if grp == "" || grp == "AUTO" || grp == "WEB" {
		if fileGrp := indexer.ExtractReleaseGroup(filepath.Base(srcVideoPath)); fileGrp != "" && fileGrp != "WEB" {
			grp = fileGrp
		}
	}
	qual := item.Quality
	if qual == "" {
		qual = indexer.ParseQuality(filepath.Base(srcVideoPath))
	}

	naming, _ := NormalizeNamingConfig(s.state.Workspace.Naming, false)
	folderPath, fileName, dstFullPath := resolveEpisodeImportDestination(
		*ser,
		*ep,
		qual,
		grp,
		filepath.Base(srcVideoPath),
		filepath.Ext(srcVideoPath),
		naming,
	)

	moveSource := false
	if removeSourceOverride != nil {
		moveSource = *removeSourceOverride
	} else if hasClient {
		moveSource = effectiveRemoveSource(dc)
	}
	stopCleanupDir := ""
	if hasClient && dc.SavePath != "" {
		stopCleanupDir = MapDownloadClientPath(dc, dc.SavePath)
	} else if item.SavePath != "" {
		stopCleanupDir = MapDownloadClientPath(dc, item.SavePath)
	}

	methodUsed, sidecarsMoved, fileBytes, impErr := ImportCompletedVideoAndSidecars(
		srcVideoPath,
		dstFullPath,
		moveSource,
		naming.RenameSidecarFiles,
		stopCleanupDir,
	)
	if impErr != nil {
		return nil, "", impErr
	}

	oldFilePath := strings.TrimSpace(ep.FilePath)
	isUpgrade := ep.Quality != "" && model.QualityRank[qual] > model.QualityRank[ep.Quality]
	oldQuality := ep.Quality
	if oldFilePath != "" && filepath.Clean(oldFilePath) != filepath.Clean(dstFullPath) {
		_ = os.Remove(oldFilePath)
	}

	realSizeGB := computeFileSizeGB(fileBytes)
	if realSizeGB <= 0 {
		realSizeGB = item.SizeGB
	}

	// Remove completed item from queue
	s.state.Workspace.Queue = append(s.state.Workspace.Queue[:qIdx], s.state.Workspace.Queue[qIdx+1:]...)

	nowLabel := FormatLocalTimestamp(time.Now())
	ep.Status = model.EpisodeDownloaded
	ep.Quality = qual
	ep.SizeGB = realSizeGB
	ep.ReleaseGroup = grp
	ep.FilePath = dstFullPath
	ep.ManualInPlace = false
	ser.LastRefreshedAt = nowLabel

	// Refresh physical Statfs disk capacity on all root folders
	for i := range s.state.Workspace.RootFolders {
		s.state.Workspace.RootFolders[i] = ProbeRootFolder(s.state.Workspace.RootFolders[i], s.state.Workspace.Series)
	}

	sidecarNote := ""
	if sidecarsMoved > 0 {
		sidecarNote = fmt.Sprintf("（同步归档 %d 个外挂字幕/NFO）", sidecarsMoved)
	}

	sourceNote := "，已保留下载原文件"
	if moveSource {
		sourceNote = "，已移除下载原文件"
	}

	evtType := model.HistoryImported
	detail := fmt.Sprintf("下载完成，已通过%s重命名为 %s 并归档至 %s%s%s", methodUsed, fileName, folderPath, sidecarNote, sourceNote)
	ntfCat := "import"
	ntfTitle := fmt.Sprintf("《%s》%s 已真实入库", ser.Title, FormatEpisodeCode(ep.SeasonNumber, ep.EpisodeNumber))
	if isUpgrade {
		evtType = model.HistoryUpgraded
		detail = fmt.Sprintf("画质洗版升级 (%s → %s)，已通过%s重命名入库至 %s%s%s", oldQuality, qual, methodUsed, folderPath, sidecarNote, sourceNote)
		ntfCat = "upgrade"
		ntfTitle = fmt.Sprintf("《%s》%s 画质升级完成", ser.Title, FormatEpisodeCode(ep.SeasonNumber, ep.EpisodeNumber))
	}

	hist := model.HistoryRecord{
		ID:             security.GenerateID("hist"),
		SeriesID:       ser.ID,
		SeriesTitle:    ser.Title,
		SeasonNumber:   ep.SeasonNumber,
		EpisodeNumber:  ep.EpisodeNumber,
		EpisodeTitle:   ep.Title,
		EventType:      evtType,
		Quality:        qual,
		SourceTitle:    item.ReleaseTitle,
		Indexer:        item.Indexer,
		DownloadClient: item.DownloadClient,
		Timestamp:      nowLabel,
		Details:        detail,
	}
	s.state.Workspace.History = append([]model.HistoryRecord{hist}, s.state.Workspace.History...)
	s.pushNotificationLocked(ntfCat, ntfTitle, detail, ser.ID)

	hasSibling := s.hasOtherQueueItemForTaskLocked(item.ID, item)
	shouldRemoveClientTask := hasClient &&
		(dc.RemoveCompletedDownloads ||
			(removeSourceOverride != nil && *removeSourceOverride) ||
			(dc.RemoveSourceFiles != nil && *dc.RemoveSourceFiles))

	var cleanup *postImportClientCleanup
	if !hasSibling && ((shouldRemoveClientTask && (item.ExternalID != "" || item.InfoHash != "")) || moveSource) {
		var localPlan *localSourceCleanupPlan
		if moveSource {
			localPlan = s.buildLocalSourceCleanupPlanLocked(dc, hasClient, item, dstFullPath)
		}
		cleanup = &postImportClientCleanup{
			client:           dc,
			externalID:       item.ExternalID,
			infoHash:         item.InfoHash,
			removeClientTask: shouldRemoveClientTask && (item.ExternalID != "" || item.InfoHash != ""),
			deleteFiles:      moveSource,
			localPlan:        localPlan,
		}
	}
	return cleanup, dstFullPath, nil
}

func (s *Service) CompleteQueueImport(queueID string) error {
	return s.CompleteQueueImportWithOptions(queueID, nil)
}

func (s *Service) CompleteQueueImportWithOptions(queueID string, removeSourceOverride *bool) error {
	// Poll live download client state first so ContentPath / Progress are up to date
	_, _, _ = s.syncDownloadQueueInternal(false)

	s.mu.Lock()
	// Check if queueID still exists
	exists := false
	for _, q := range s.state.Workspace.Queue {
		if q.ID == queueID {
			exists = true
			break
		}
	}
	if !exists {
		s.mu.Unlock()
		return ErrNotFound
	}

	cleanup, _, err := s.importQueueItemPhysicalWithOptionsLocked(queueID, removeSourceOverride)
	if err != nil {
		// Persist the diagnostic error message onto the queue item for UI visibility
		for i := range s.state.Workspace.Queue {
			if s.state.Workspace.Queue[i].ID == queueID {
				s.state.Workspace.Queue[i].ErrorMessage = trimValidationPrefix(err.Error())
				break
			}
		}
		_ = s.persistLocked()
		s.mu.Unlock()
		s.broadcastState("queue_progress", s.state.Workspace.Queue)
		return err
	}
	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return err
	}
	s.mu.Unlock()

	if cleanup != nil {
		cleanup.run()
	}
	s.broadcastState("workspace_updated", map[string]any{"imported": queueID})
	return nil
}

func (s *Service) ToggleQueuePause(queueID string) error {
	s.mu.RLock()
	var (
		found      bool
		qCopy      model.QueueItem
		seriesType model.SeriesType
		clients    []model.DownloadClient
	)
	for _, q := range s.state.Workspace.Queue {
		if q.ID == queueID {
			found = true
			qCopy = q
			for _, ser := range s.state.Workspace.Series {
				if ser.ID == q.SeriesID {
					seriesType = ser.SeriesType
					break
				}
			}
			break
		}
	}
	clients = append([]model.DownloadClient(nil), s.state.Workspace.DownloadClients...)
	s.mu.RUnlock()
	if !found {
		return ErrNotFound
	}

	wantResume := qCopy.Status == "paused" || qCopy.Status == "queued"
	var targetClient model.DownloadClient
	if wantResume {
		// Verify an enabled online client is available for this protocol
		onlineClient, err := s.ensureOnlineDownloadClient(qCopy.Protocol, seriesType, qCopy.Indexer, true)
		if err != nil {
			return err
		}
		if bound, ok := resolveClientForQueueItem(clients, qCopy); ok && bound.Enabled && bound.Protocol == normalizeReleaseProtocol(qCopy.Protocol) {
			targetClient = bound
		} else {
			targetClient = onlineClient
		}
	} else {
		bound, ok := resolveClientForQueueItem(clients, qCopy)
		if !ok || !bound.Enabled {
			return fmt.Errorf("%w: 关联的下载客户端未启用或不存在，无法暂停远端任务", ErrValidation)
		}
		targetClient = bound
	}

	if qCopy.ExternalID != "" || qCopy.InfoHash != "" {
		rpcCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		err := SetDownloadTaskPaused(rpcCtx, targetClient, qCopy.ExternalID, qCopy.InfoHash, !wantResume)
		cancel()
		if err != nil {
			return err
		}
	}

	s.mu.Lock()
	for i := range s.state.Workspace.Queue {
		if s.state.Workspace.Queue[i].ID == queueID {
			q := &s.state.Workspace.Queue[i]
			if wantResume {
				q.DownloadClient = targetClient.Name
				q.DownloadClientID = targetClient.ID
				q.Status = "downloading"
				q.ErrorMessage = ""
			} else {
				q.Status = "paused"
				q.SpeedMBps = 0
				q.EtaMinutes = 0
			}
			if err := s.persistLocked(); err != nil {
				s.mu.Unlock()
				return err
			}
			queueSnap := append([]model.QueueItem(nil), s.state.Workspace.Queue...)
			s.mu.Unlock()
			s.broadcastState("queue_progress", queueSnap)
			return nil
		}
	}
	s.mu.Unlock()
	return ErrNotFound
}

func (s *Service) RemoveQueueItem(queueID string, addToBlocklist bool) error {
	return s.RemoveQueueItemWithOptions(queueID, addToBlocklist, nil)
}

func (s *Service) RemoveQueueItemWithOptions(queueID string, addToBlocklist bool, deleteFilesOverride *bool) error {
	s.mu.RLock()
	var (
		found   bool
		qCopy   model.QueueItem
		clients []model.DownloadClient
	)
	for _, q := range s.state.Workspace.Queue {
		if q.ID == queueID {
			found = true
			qCopy = q
			break
		}
	}
	clients = append([]model.DownloadClient(nil), s.state.Workspace.DownloadClients...)
	dc, hasClient := resolveClientForQueueItem(clients, qCopy)
	hasSibling := found && s.hasOtherQueueItemForTaskLocked(queueID, qCopy)

	var shouldDeleteFiles bool
	if found {
		if deleteFilesOverride != nil {
			shouldDeleteFiles = *deleteFilesOverride
		} else {
			shouldDeleteFiles = (hasClient && dc.RemoveFailedDownloads) || addToBlocklist || qCopy.Status != "completed"
		}
	}
	var localPlan *localSourceCleanupPlan
	if found && shouldDeleteFiles && !hasSibling {
		localPlan = s.buildLocalSourceCleanupPlanLocked(dc, hasClient, qCopy)
	}
	s.mu.RUnlock()
	if !found {
		return ErrNotFound
	}

	// Remove task from remote download client over real RPC before purging local queue entry
	if !hasSibling && (qCopy.ExternalID != "" || qCopy.InfoHash != "") {
		if hasClient && dc.Enabled {
			rpcCtx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			_ = RemoveDownloadTask(rpcCtx, dc, qCopy.ExternalID, qCopy.InfoHash, shouldDeleteFiles)
			cancel()
		}
	}
	if shouldDeleteFiles && !hasSibling && localPlan != nil {
		_ = localPlan.execute()
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	qIdx := -1
	for i, q := range s.state.Workspace.Queue {
		if q.ID == queueID {
			qIdx = i
			break
		}
	}
	if qIdx == -1 {
		return ErrNotFound
	}
	item := s.state.Workspace.Queue[qIdx]
	s.state.Workspace.Queue = append(s.state.Workspace.Queue[:qIdx], s.state.Workspace.Queue[qIdx+1:]...)

	nowLabel := FormatLocalTimestamp(time.Now())
	if addToBlocklist {
		blk := model.BlocklistItem{
			ID:          security.GenerateID("blk"),
			SeriesID:    item.SeriesID,
			SeriesTitle: item.SeriesTitle,
			EpisodeCode: FormatEpisodeCode(item.SeasonNumber, item.EpisodeNumber),
			SourceTitle: item.ReleaseTitle,
			Quality:     item.Quality,
			Indexer:     item.Indexer,
			Reason:      "手动取消下载并加入黑名单",
			BlockedAt:   nowLabel,
		}
		s.state.Workspace.Blocklist = append([]model.BlocklistItem{blk}, s.state.Workspace.Blocklist...)
	}

	sourceAction := "已保留磁盘原文件"
	if shouldDeleteFiles {
		sourceAction = "已同时移除下载原文件"
	}
	details := fmt.Sprintf("已取消下载任务并同步通知 %s 移除远端队列（%s）", item.DownloadClient, sourceAction)
	if addToBlocklist {
		details = fmt.Sprintf("已从 %s 移除远端任务并加入黑名单（%s）", item.DownloadClient, sourceAction)
	}
	hist := model.HistoryRecord{
		ID:             security.GenerateID("hist"),
		SeriesID:       item.SeriesID,
		SeriesTitle:    item.SeriesTitle,
		SeasonNumber:   item.SeasonNumber,
		EpisodeNumber:  item.EpisodeNumber,
		EpisodeTitle:   item.EpisodeTitle,
		EventType:      model.HistoryDeleted,
		Quality:        item.Quality,
		SourceTitle:    item.ReleaseTitle,
		DownloadClient: item.DownloadClient,
		Timestamp:      nowLabel,
		Details:        details,
	}
	s.state.Workspace.History = append([]model.HistoryRecord{hist}, s.state.Workspace.History...)

	for i := range s.state.Workspace.Series {
		if s.state.Workspace.Series[i].ID != item.SeriesID {
			continue
		}
		for j := range s.state.Workspace.Series[i].Seasons {
			for k := range s.state.Workspace.Series[i].Seasons[j].Episodes {
				ep := &s.state.Workspace.Series[i].Seasons[j].Episodes[k]
				if ep.ID == item.EpisodeID && ep.Status == model.EpisodeDownloading {
					if ep.FilePath != "" || ep.Quality != "" {
						ep.Status = model.EpisodeDownloaded
					} else {
						ep.Status = model.EpisodeMissing
					}
				}
			}
		}
	}

	if err := s.persistLocked(); err != nil {
		return err
	}
	s.broadcastState("workspace_updated", nil)
	return nil
}

func (s *Service) ClearHistory() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Workspace.History = []model.HistoryRecord{}
	if err := s.persistBucketsLocked(store.BucketHistory); err != nil {
		return err
	}
	s.broadcastState("workspace_updated", nil)
	return nil
}

func (s *Service) AddManualBlocklistItem(sourceTitle, indexer, reason string, quality model.QualityTier) (model.BlocklistItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	clean := strings.TrimSpace(sourceTitle)
	if clean == "" {
		return model.BlocklistItem{}, fmt.Errorf("%w: 资源名称不能为空", ErrValidation)
	}
	if indexer == "" {
		indexer = "手动拦截"
	}
	if reason == "" {
		reason = "管理员手动添加拦截规则"
	}
	if quality == "" {
		quality = model.QualityWEBDL1080p
	}
	blk := model.BlocklistItem{
		ID:          security.GenerateID("blk"),
		SeriesTitle: "全局规则",
		EpisodeCode: "ALL",
		SourceTitle: clean,
		Quality:     quality,
		Indexer:     indexer,
		Reason:      reason,
		BlockedAt:   FormatLocalTimestamp(time.Now()),
	}
	s.state.Workspace.Blocklist = append([]model.BlocklistItem{blk}, s.state.Workspace.Blocklist...)
	if err := s.persistBucketsLocked(store.BucketBlocklist); err != nil {
		return model.BlocklistItem{}, err
	}
	s.broadcastState("workspace_updated", nil)
	return blk, nil
}

func (s *Service) RemoveBlocklistItem(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make([]model.BlocklistItem, 0, len(s.state.Workspace.Blocklist))
	found := false
	for _, b := range s.state.Workspace.Blocklist {
		if b.ID == id {
			found = true
			continue
		}
		next = append(next, b)
	}
	if !found {
		return ErrNotFound
	}
	s.state.Workspace.Blocklist = next
	s.bumpRssLibraryMonitorVersionLocked()
	if err := s.persistBucketsLocked(store.BucketBlocklist, store.BucketRssSync); err != nil {
		return err
	}
	s.broadcastState("workspace_updated", nil)
	return nil
}

func (s *Service) ClearBlocklist() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Workspace.Blocklist = []model.BlocklistItem{}
	s.bumpRssLibraryMonitorVersionLocked()
	if err := s.persistBucketsLocked(store.BucketBlocklist, store.BucketRssSync); err != nil {
		return err
	}
	s.broadcastState("workspace_updated", nil)
	return nil
}

func matchLiveDownloadTask(q model.QueueItem, tasks []LiveDownloadTask) (LiveDownloadTask, bool) {
	wantExt := strings.ToLower(strings.TrimSpace(q.ExternalID))
	wantHash := NormalizeInfoHash(q.InfoHash)
	if wantHash == "" && q.MagnetURL != "" {
		wantHash = NormalizeInfoHash(q.MagnetURL)
	}
	if wantHash == "" && len(wantExt) == 40 {
		wantHash = wantExt
	}

	if wantExt != "" {
		for _, t := range tasks {
			if strings.EqualFold(strings.TrimSpace(t.ExternalID), wantExt) ||
				(t.PreviousExternalID != "" && strings.EqualFold(strings.TrimSpace(t.PreviousExternalID), wantExt)) ||
				(t.InfoHashV2 != "" && strings.HasPrefix(strings.ToLower(t.InfoHashV2), wantExt)) {
				return t, true
			}
		}
	}
	if wantHash != "" {
		for _, t := range tasks {
			if NormalizeInfoHash(t.InfoHash) == wantHash ||
				strings.EqualFold(strings.TrimSpace(t.ExternalID), wantHash) ||
				(t.InfoHashV2 != "" && strings.HasPrefix(strings.ToLower(t.InfoHashV2), wantHash)) {
				return t, true
			}
		}
	}

	for _, rawTitle := range []string{q.ClientTaskName, q.ReleaseTitle} {
		wantTitle := strings.ToLower(strings.TrimSpace(rawTitle))
		if wantTitle == "" {
			continue
		}
		for _, t := range tasks {
			tn := strings.ToLower(strings.TrimSpace(t.Name))
			if tn == "" {
				continue
			}
			if tn == wantTitle || strings.TrimSuffix(tn, filepath.Ext(tn)) == strings.TrimSuffix(wantTitle, filepath.Ext(wantTitle)) {
				return t, true
			}
		}
	}
	return LiveDownloadTask{}, false
}

// SyncDownloadQueue polls all active download clients over real RPC, updates live progress/speed/paths,
// and triggers physical file hardlink/move import when tasks complete and AutoImportCompleted is enabled.
func (s *Service) SyncDownloadQueue() (syncedCount int, importedCount int, err error) {
	return s.syncDownloadQueueInternal(true)
}

func (s *Service) syncDownloadQueueInternal(allowAutoImport bool) (syncedCount int, importedCount int, err error) {
	s.mu.RLock()
	if len(s.state.Workspace.Queue) == 0 {
		s.mu.RUnlock()
		return 0, 0, nil
	}
	queueSnap := append([]model.QueueItem(nil), s.state.Workspace.Queue...)
	clientsSnap := append([]model.DownloadClient(nil), s.state.Workspace.DownloadClients...)
	autoImport := allowAutoImport && s.state.Workspace.Automation.AutoImportCompleted
	s.mu.RUnlock()

	type clientPollGroup struct {
		client model.DownloadClient
		items  []model.QueueItem
	}
	groups := make(map[string]*clientPollGroup)
	for _, q := range queueSnap {
		dc, ok := resolveClientForQueueItem(clientsSnap, q)
		if !ok || !dc.Enabled {
			continue
		}
		key := dc.ID
		if key == "" {
			key = dc.Name
		}
		grp, exists := groups[key]
		if !exists {
			grp = &clientPollGroup{client: dc}
			groups[key] = grp
		}
		grp.items = append(grp.items, q)
	}

	type pollResult struct {
		tasks []LiveDownloadTask
		err   error
	}
	results := make(map[string]pollResult, len(groups))
	if len(groups) > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
		var wg sync.WaitGroup
		var resMu sync.Mutex
		for key, grp := range groups {
			wg.Add(1)
			go func(k string, g *clientPollGroup) {
				defer wg.Done()
				tasks, qErr := QueryDownloadClientTasks(ctx, g.client, g.items)
				resMu.Lock()
				results[k] = pollResult{tasks: tasks, err: qErr}
				resMu.Unlock()
			}(key, grp)
		}
		wg.Wait()
		cancel()
	}

	var cleanups []*postImportClientCleanup
	s.mu.Lock()
	changed := false
	statusChanged := false
	toAutoImport := make([]string, 0)

	for i := range s.state.Workspace.Queue {
		q := &s.state.Workspace.Queue[i]
		dc, ok := resolveClientForQueueItem(s.state.Workspace.DownloadClients, *q)
		if !ok || !dc.Enabled {
			if q.Status == "downloading" || q.SpeedMBps != 0 {
				q.Status = "paused"
				q.SpeedMBps = 0
				q.EtaMinutes = 0
				q.ErrorMessage = "关联的下载客户端已停用或被移除"
				changed = true
				statusChanged = true
			}
			continue
		}

		key := dc.ID
		if key == "" {
			key = dc.Name
		}
		pr, polled := results[key]
		if !polled {
			continue
		}
		if pr.err != nil {
			errMsg := fmt.Sprintf("同步 %s 队列失败：%s", dc.Name, trimValidationPrefix(pr.err.Error()))
			if q.Status == "downloading" || q.SpeedMBps != 0 || q.ErrorMessage != errMsg {
				if q.Status == "downloading" {
					q.Status = "paused"
					statusChanged = true
				}
				q.SpeedMBps = 0
				q.EtaMinutes = 0
				q.ErrorMessage = errMsg
				changed = true
			}
			continue
		}

		live, matched := matchLiveDownloadTask(*q, pr.tasks)
		if !matched {
			// Only check disk for auto-removed completed tasks when the task was already marked completed (>=99.9%)
			// OR had an explicit task-specific ContentPath/TaskFiles (never scan shared SavePath on an unmatched task!).
			hasSpecificPath := len(q.TaskFiles) > 0 ||
				(strings.TrimSpace(q.ContentPath) != "" &&
					!sameCleanSlashPath(q.ContentPath, q.SavePath) &&
					!sameCleanSlashPath(q.ContentPath, dc.SavePath))
			if q.Status == "completed" || q.Progress >= 99.9 || (hasSpecificPath && q.Progress >= 95.0) {
				var serMatch *model.Series
				var epMatch *model.Episode
				for si := range s.state.Workspace.Series {
					if s.state.Workspace.Series[si].ID == q.SeriesID {
						serMatch = &s.state.Workspace.Series[si]
						for sj := range serMatch.Seasons {
							for sk := range serMatch.Seasons[sj].Episodes {
								if serMatch.Seasons[sj].Episodes[sk].ID == q.EpisodeID {
									epMatch = &serMatch.Seasons[sj].Episodes[sk]
								}
							}
						}
					}
				}
				if serMatch != nil && epMatch != nil {
					rctx := s.buildDownloadResolveContextLocked(dc, *q, false)
					if _, rErr := ResolveCompletedVideoFileWithContext(dc, *q, *serMatch, *epMatch, rctx); rErr == nil {
						if q.Status != "completed" || q.Progress != 100 {
							q.Status = "completed"
							q.Progress = 100
							q.SpeedMBps = 0
							q.EtaMinutes = 0
							q.ErrorMessage = ""
							changed = true
							statusChanged = true
						}
						if autoImport {
							toAutoImport = append(toAutoImport, q.ID)
						}
						syncedCount++
						continue
					}
				}
			}

			missMsg := fmt.Sprintf("在 %s 队列中未找到该任务（可能已在下载器内被手动移除）", dc.Name)
			if q.Status != "failed" || q.ErrorMessage != missMsg || q.SpeedMBps != 0 {
				q.Status = "failed"
				q.SpeedMBps = 0
				q.EtaMinutes = 0
				q.ErrorMessage = missMsg
				changed = true
				statusChanged = true
			}
			continue
		}

		syncedCount++
		prevStatus := q.Status
		if live.ExternalID != "" && q.ExternalID != live.ExternalID {
			q.ExternalID = live.ExternalID
			changed = true
		}
		if live.InfoHash != "" && q.InfoHash == "" {
			q.InfoHash = live.InfoHash
			changed = true
		}
		if strings.TrimSpace(live.Name) != "" && q.ClientTaskName != strings.TrimSpace(live.Name) {
			q.ClientTaskName = strings.TrimSpace(live.Name)
			changed = true
		}
		if len(live.Files) > 0 && len(live.Files) != len(q.TaskFiles) {
			q.TaskFiles = append([]string(nil), live.Files...)
			changed = true
		}
		if live.SavePath != "" && q.SavePath != live.SavePath {
			q.SavePath = live.SavePath
			changed = true
		}
		if live.ContentPath != "" && q.ContentPath != live.ContentPath {
			q.ContentPath = live.ContentPath
			changed = true
		}
		if live.ClientState != "" && q.ClientState != live.ClientState {
			q.ClientState = live.ClientState
			changed = true
		}
		if live.TotalBytes > 0 {
			liveGB := computeFileSizeGB(live.TotalBytes)
			if liveGB > 0 && math.Abs(q.SizeGB-liveGB) >= 0.01 {
				q.SizeGB = liveGB
				changed = true
			}
		}
		if math.Abs(q.Progress-live.Progress) >= 0.1 {
			q.Progress = live.Progress
			changed = true
		}
		if math.Abs(q.SpeedMBps-live.SpeedMBps) >= 0.05 {
			q.SpeedMBps = live.SpeedMBps
			changed = true
		}
		if q.EtaMinutes != live.EtaMinutes {
			q.EtaMinutes = live.EtaMinutes
			changed = true
		}
		if q.Status != live.Status {
			q.Status = live.Status
			changed = true
			statusChanged = true
		}
		// Preserve import path diagnostic error if already completed, otherwise use client's live error
		if live.Status != "completed" && q.ErrorMessage != live.ErrorMessage {
			q.ErrorMessage = live.ErrorMessage
			changed = true
		}
		if prevStatus != "completed" && live.Status == "completed" {
			q.ErrorMessage = ""
		}

		if q.Status == "completed" && autoImport {
			toAutoImport = append(toAutoImport, q.ID)
		}
	}

	for _, id := range toAutoImport {
		cleanup, _, impErr := s.importQueueItemPhysicalLocked(id)
		if impErr == nil {
			importedCount++
			changed = true
			statusChanged = true
			if cleanup != nil {
				cleanups = append(cleanups, cleanup)
			}
		} else {
			errText := trimValidationPrefix(impErr.Error())
			for i := range s.state.Workspace.Queue {
				if s.state.Workspace.Queue[i].ID == id && s.state.Workspace.Queue[i].ErrorMessage != errText {
					s.state.Workspace.Queue[i].ErrorMessage = errText
					changed = true
					break
				}
			}
		}
	}

	var queueAfter []model.QueueItem
	if changed {
		if importedCount == 0 && !statusChanged {
			_ = s.persistBucketsLocked(store.BucketQueue)
		} else {
			_ = s.persistLocked()
		}
		queueAfter = cloneNonNilSlice(s.state.Workspace.Queue)
	}
	s.mu.Unlock()

	for _, c := range cleanups {
		c.run()
	}

	if changed {
		if importedCount > 0 || statusChanged {
			s.broadcastState("workspace_updated", map[string]any{"autoImported": importedCount})
		} else {
			s.broadcastState("queue_progress", queueAfter)
		}
	}
	return syncedCount, importedCount, nil
}

// TickQueueSimulation delegates directly to real download client RPC synchronization (retaining method signature for compatibility).
func (s *Service) TickQueueSimulation() {
	_, _, _ = s.SyncDownloadQueue()
}
