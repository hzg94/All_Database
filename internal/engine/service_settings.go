package engine

import (
	"context"
	"fmt"
	"math"
	"os"
	"strings"
	"time"

	"jumai/internal/indexer"
	"jumai/internal/model"
	"jumai/internal/security"
	"jumai/internal/store"
)

// ============================================================================
// Settings Management (Profiles, Indexers, Clients, RootFolders, Naming, Automation)
// ============================================================================

func (s *Service) SaveQualityProfile(p model.QualityProfile) (model.QualityProfile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return model.QualityProfile{}, fmt.Errorf("%w: 画质方案名称不能为空", ErrValidation)
	}
	if p.Cutoff == "" {
		p.Cutoff = model.QualityWEBDL1080p
	}
	if len(p.AllowedQualities) == 0 {
		p.AllowedQualities = []model.QualityTier{p.Cutoff}
	}
	if p.Language == "" {
		p.Language = "中英双语"
	}

	if p.ID == "" {
		p.ID = security.GenerateID("qp")
		s.state.Workspace.QualityProfiles = append(s.state.Workspace.QualityProfiles, p)
	} else {
		updated := false
		for i := range s.state.Workspace.QualityProfiles {
			if s.state.Workspace.QualityProfiles[i].ID == p.ID {
				s.state.Workspace.QualityProfiles[i] = p
				updated = true
				break
			}
		}
		if !updated {
			s.state.Workspace.QualityProfiles = append(s.state.Workspace.QualityProfiles, p)
		}
	}

	if err := s.persistBucketsLocked(store.BucketQualityProfiles); err != nil {
		return model.QualityProfile{}, err
	}
	s.broadcastState("workspace_updated", nil)
	return p, nil
}

func (s *Service) DeleteQualityProfile(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.state.Workspace.QualityProfiles) <= 1 {
		return fmt.Errorf("%w: 至少需要保留一个画质配置方案", ErrValidation)
	}
	for _, ser := range s.state.Workspace.Series {
		if ser.QualityProfileID == id {
			return fmt.Errorf("%w: 剧集《%s》正在使用该画质方案，请先切换该剧集的画质配置", ErrValidation, ser.Title)
		}
	}
	next := make([]model.QualityProfile, 0, len(s.state.Workspace.QualityProfiles))
	found := false
	for _, qp := range s.state.Workspace.QualityProfiles {
		if qp.ID == id {
			found = true
			continue
		}
		next = append(next, qp)
	}
	if !found {
		return ErrNotFound
	}
	s.state.Workspace.QualityProfiles = next
	if err := s.persistBucketsLocked(store.BucketQualityProfiles); err != nil {
		return err
	}
	s.broadcastState("workspace_updated", nil)
	return nil
}

func (s *Service) SaveIndexer(idx model.Indexer) (model.Indexer, error) {
	idx.Name = strings.TrimSpace(idx.Name)
	idx.URL = strings.TrimSpace(idx.URL)
	if idx.Name == "" || idx.URL == "" {
		return model.Indexer{}, fmt.Errorf("%w: 请填写索引器名称与服务器地址", ErrValidation)
	}
	if rawProxy := strings.TrimSpace(idx.HttpProxy); rawProxy != "" {
		_, normProxy, pErr := indexer.NormalizeProxyURL(rawProxy)
		if pErr != nil {
			return model.Indexer{}, fmt.Errorf("%w: %s", ErrValidation, pErr.Error())
		}
		idx.HttpProxy = normProxy
	}

	s.mu.RLock()
	var prev *model.Indexer
	if idx.ID != "" {
		for i := range s.state.Workspace.Indexers {
			if s.state.Workspace.Indexers[i].ID == idx.ID {
				cp := s.state.Workspace.Indexers[i]
				prev = &cp
				break
			}
		}
	}
	s.mu.RUnlock()

	if prev != nil && idx.APIKey == "" && prev.APIKey != "" {
		idx.APIKey = prev.APIKey
	}

	idx = NormalizeIndexer(idx)
	isNabImpl := idx.Implementation == "Torznab" || idx.Implementation == "Newznab" || idx.Implementation == "Prowlarr"
	if isNabImpl && len(idx.Categories) == 0 && len(idx.AnimeCategories) == 0 {
		return model.Indexer{}, fmt.Errorf("%w: 请至少配置一个剧集分类 (5000–5080) 或动漫番剧分类 (5070)", ErrValidation)
	}

	needLiveProbe := prev == nil ||
		prev.Implementation != idx.Implementation ||
		prev.URL != idx.URL ||
		prev.APIPath != idx.APIPath ||
		prev.APIKey != idx.APIKey ||
		prev.HttpProxy != idx.HttpProxy ||
		prev.VerifySsl != idx.VerifySsl ||
		prev.AdditionalParameters != idx.AdditionalParameters

	if needLiveProbe {
		probeCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		ok, ms, detail, _, _ := indexer.TestConnection(probeCtx, idx)
		cancel()
		if ok {
			idx.Status = "online"
		} else {
			idx.Status = "offline"
		}
		idx.LatencyMs = ms
		idx.LastCheckedAt = FormatLocalTimestamp(time.Now())
		idx.LastMessage = detail
	} else if prev != nil {
		idx.Status = prev.Status
		idx.LatencyMs = prev.LatencyMs
		idx.LastCheckedAt = prev.LastCheckedAt
		idx.LastMessage = prev.LastMessage
	}

	s.mu.Lock()
	if idx.ID == "" {
		idx.ID = security.GenerateID("idx")
		s.state.Workspace.Indexers = append(s.state.Workspace.Indexers, idx)
	} else {
		updated := false
		for i := range s.state.Workspace.Indexers {
			if s.state.Workspace.Indexers[i].ID == idx.ID {
				s.state.Workspace.Indexers[i] = idx
				updated = true
				break
			}
		}
		if !updated {
			s.state.Workspace.Indexers = append(s.state.Workspace.Indexers, idx)
		}
	}
	wakeRss := false
	if idx.EnableRss && (prev == nil || !prev.EnableRss || prev.URL != idx.URL) {
		_, hasCursor := s.state.Workspace.RssSync.Cursors[idx.ID]
		if !hasCursor || s.state.Workspace.RssSync.LastReport == nil || s.state.Workspace.RssSync.LastReport.EnabledRssIndexers == 0 {
			wakeRss = true
		}
	}
	if err := s.persistBucketsLocked(store.BucketIndexers); err != nil {
		s.mu.Unlock()
		return model.Indexer{}, err
	}
	s.mu.Unlock()
	if wakeRss {
		s.clearScheduledTaskRun("task-rss-sync")
		s.notifyScheduler()
	}
	s.broadcastState("workspace_updated", nil)
	return idx, nil
}

func (s *Service) DeleteIndexer(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make([]model.Indexer, 0, len(s.state.Workspace.Indexers))
	found := false
	for _, ix := range s.state.Workspace.Indexers {
		if ix.ID == id {
			found = true
			continue
		}
		next = append(next, ix)
	}
	if !found {
		return ErrNotFound
	}
	s.state.Workspace.Indexers = next
	if s.state.Workspace.RssSync.Cursors != nil {
		delete(s.state.Workspace.RssSync.Cursors, id)
	}
	if len(s.state.Workspace.RssSync.SeenItems) > 0 {
		keptSeen := make([]model.RssSeenItem, 0, len(s.state.Workspace.RssSync.SeenItems))
		for _, item := range s.state.Workspace.RssSync.SeenItems {
			if item.IndexerID != id {
				keptSeen = append(keptSeen, item)
			}
		}
		s.state.Workspace.RssSync.SeenItems = keptSeen
		s.state.Workspace.RssSync.SeenItemsCount = len(keptSeen)
	}
	if err := s.persistBucketsLocked(store.BucketIndexers, store.BucketRssSync); err != nil {
		return err
	}
	s.broadcastState("workspace_updated", nil)
	return nil
}

func (s *Service) TestIndexer(id string) (bool, int, string, string, []string, error) {
	s.mu.RLock()
	var target *model.Indexer
	for i := range s.state.Workspace.Indexers {
		if s.state.Workspace.Indexers[i].ID == id {
			cp := s.state.Workspace.Indexers[i]
			target = &cp
			break
		}
	}
	s.mu.RUnlock()
	if target == nil {
		return false, 0, "", "", nil, ErrNotFound
	}

	ok, ms, detail, resolvedURL, caps := TestIndexerConnectivity(*target)

	s.mu.Lock()
	for i := range s.state.Workspace.Indexers {
		if s.state.Workspace.Indexers[i].ID == id {
			if ok {
				s.state.Workspace.Indexers[i].Status = "online"
			} else {
				s.state.Workspace.Indexers[i].Status = "offline"
			}
			s.state.Workspace.Indexers[i].LatencyMs = ms
			s.state.Workspace.Indexers[i].LastCheckedAt = FormatLocalTimestamp(time.Now())
			s.state.Workspace.Indexers[i].LastMessage = detail
			_ = s.persistBucketsLocked(store.BucketIndexers)
			break
		}
	}
	s.mu.Unlock()
	s.broadcastState("workspace_updated", nil)
	return ok, ms, detail, resolvedURL, caps, nil
}

func (s *Service) SaveDownloadClient(dc model.DownloadClient) (model.DownloadClient, error) {
	s.mu.RLock()
	existingCount := len(s.state.Workspace.DownloadClients)
	var prev *model.DownloadClient
	if dc.ID != "" {
		for i := range s.state.Workspace.DownloadClients {
			if s.state.Workspace.DownloadClients[i].ID == dc.ID {
				cp := s.state.Workspace.DownloadClients[i]
				prev = &cp
				break
			}
		}
	}
	s.mu.RUnlock()

	if dc.Priority <= 0 {
		dc.Priority = existingCount + 1
	}
	dc = NormalizeDownloadClient(dc)
	if dc.Name == "" || dc.Host == "" || dc.Port <= 0 || dc.Port > 65535 {
		return model.DownloadClient{}, fmt.Errorf("%w: 请填写完整的客户端名称、主机地址与有效端口 (1–65535)", ErrValidation)
	}

	needLiveProbe := prev == nil ||
		prev.Implementation != dc.Implementation ||
		prev.Host != dc.Host ||
		prev.Port != dc.Port ||
		prev.UseSSL != dc.UseSSL ||
		prev.SkipCertVerify != dc.SkipCertVerify ||
		prev.URLBase != dc.URLBase ||
		prev.Username != dc.Username ||
		prev.Password != dc.Password ||
		prev.APIKey != dc.APIKey

	if needLiveProbe {
		probeCtx, cancel := context.WithTimeout(context.Background(), 3200*time.Millisecond)
		ok, ms, ver, detail := ProbeDownloadClientLive(probeCtx, dc)
		cancel()
		if ok {
			dc.Status = "online"
			dc.ServerVersion = ver
		} else {
			dc.Status = "offline"
			dc.ServerVersion = ""
		}
		dc.LatencyMs = ms
		dc.LastMessage = detail
		dc.LastCheckedAt = FormatLocalTimestamp(time.Now())
	} else if prev != nil {
		dc.Status = prev.Status
		dc.LatencyMs = prev.LatencyMs
		dc.ServerVersion = prev.ServerVersion
		dc.LastMessage = prev.LastMessage
		dc.LastCheckedAt = prev.LastCheckedAt
	}

	s.mu.Lock()
	if dc.ID == "" {
		dc.ID = security.GenerateID("dc")
		s.state.Workspace.DownloadClients = append(s.state.Workspace.DownloadClients, dc)
	} else {
		updated := false
		for i := range s.state.Workspace.DownloadClients {
			if s.state.Workspace.DownloadClients[i].ID == dc.ID {
				s.state.Workspace.DownloadClients[i] = dc
				updated = true
				break
			}
		}
		if !updated {
			s.state.Workspace.DownloadClients = append(s.state.Workspace.DownloadClients, dc)
		}
	}
	retryDeferredRss := dc.Enabled && dc.Status == "online" &&
		s.state.Workspace.RssSync.LastReport != nil &&
		s.state.Workspace.RssSync.LastReport.SkippedDownloaderReason != ""
	if err := s.persistBucketsLocked(store.BucketDownloadClients); err != nil {
		s.mu.Unlock()
		return model.DownloadClient{}, err
	}
	s.mu.Unlock()
	if retryDeferredRss {
		s.clearScheduledTaskRun("task-rss-sync")
		s.notifyScheduler()
	}
	s.broadcastState("workspace_updated", nil)
	return dc, nil
}

func (s *Service) DeleteDownloadClient(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make([]model.DownloadClient, 0, len(s.state.Workspace.DownloadClients))
	found := false
	for _, c := range s.state.Workspace.DownloadClients {
		if c.ID == id {
			found = true
			continue
		}
		next = append(next, c)
	}
	if !found {
		return ErrNotFound
	}
	s.state.Workspace.DownloadClients = next
	if err := s.persistBucketsLocked(store.BucketDownloadClients); err != nil {
		return err
	}
	s.broadcastState("workspace_updated", nil)
	return nil
}

func (s *Service) TestDownloadClient(id string) (bool, int, string, string, error) {
	s.mu.RLock()
	var target *model.DownloadClient
	for i := range s.state.Workspace.DownloadClients {
		if s.state.Workspace.DownloadClients[i].ID == id {
			cp := s.state.Workspace.DownloadClients[i]
			target = &cp
			break
		}
	}
	s.mu.RUnlock()
	if target == nil {
		return false, 0, "", "", ErrNotFound
	}

	ctx, cancel := context.WithTimeout(context.Background(), 6500*time.Millisecond)
	defer cancel()
	ok, ms, ver, detail := ProbeDownloadClientLive(ctx, *target)

	s.mu.Lock()
	for i := range s.state.Workspace.DownloadClients {
		if s.state.Workspace.DownloadClients[i].ID == id {
			c := &s.state.Workspace.DownloadClients[i]
			if ok {
				c.Status = "online"
				c.ServerVersion = ver
			} else {
				c.Status = "offline"
				c.ServerVersion = ""
			}
			c.LatencyMs = ms
			c.LastMessage = detail
			c.LastCheckedAt = FormatLocalTimestamp(time.Now())
			_ = s.persistBucketsLocked(store.BucketDownloadClients)
			break
		}
	}
	s.mu.Unlock()
	s.broadcastState("workspace_updated", nil)
	return ok, ms, ver, detail, nil
}

func (s *Service) AddRootFolder(path string, totalSpaceGB, freeSpaceGB float64) (model.RootFolder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	clean := strings.TrimSpace(path)
	if clean == "" || !strings.HasPrefix(clean, "/") {
		return model.RootFolder{}, fmt.Errorf("%w: 根目录需为以 / 开头的绝对路径", ErrValidation)
	}
	clean = strings.TrimRight(clean, "/")
	if clean == "" {
		clean = "/"
	}
	for _, existing := range s.state.Workspace.RootFolders {
		if existing.Path == clean {
			return model.RootFolder{}, fmt.Errorf("%w: 该根目录路径已存在", ErrValidation)
		}
	}

	if totalSpaceGB <= 0 {
		totalSpaceGB = 8000
	}
	if freeSpaceGB <= 0 || freeSpaceGB > totalSpaceGB {
		freeSpaceGB = math.Round(totalSpaceGB*0.65*10) / 10
	}

	info, statErr := os.Stat(clean)
	if statErr == nil && !info.IsDir() {
		return model.RootFolder{}, fmt.Errorf("%w: 目标路径存在但不是文件夹 (%s)", ErrValidation, clean)
	}
	isSimulated := statErr != nil

	rf := ProbeRootFolder(model.RootFolder{
		ID:           security.GenerateID("rf"),
		Path:         clean,
		TotalSpaceGB: totalSpaceGB,
		FreeSpaceGB:  freeSpaceGB,
		IsSimulated:  isSimulated,
	}, s.state.Workspace.Series)

	s.state.Workspace.RootFolders = append(s.state.Workspace.RootFolders, rf)
	s.ensureEmptySeriesFoldersLocked(nil)
	if err := s.persistBucketsLocked(store.BucketRootFolders); err != nil {
		return model.RootFolder{}, err
	}
	s.broadcastState("workspace_updated", nil)
	return rf, nil
}

func (s *Service) DeleteRootFolder(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var targetPath string
	for _, rf := range s.state.Workspace.RootFolders {
		if rf.ID == id {
			targetPath = rf.Path
			break
		}
	}
	if targetPath == "" {
		return ErrNotFound
	}
	for _, ser := range s.state.Workspace.Series {
		if ser.RootFolder == targetPath {
			return fmt.Errorf("%w: 剧集《%s》正挂载在该根目录下，请先迁移剧集根目录", ErrValidation, ser.Title)
		}
	}
	next := make([]model.RootFolder, 0, len(s.state.Workspace.RootFolders))
	for _, rf := range s.state.Workspace.RootFolders {
		if rf.ID != id {
			next = append(next, rf)
		}
	}
	s.state.Workspace.RootFolders = next
	if err := s.persistBucketsLocked(store.BucketRootFolders); err != nil {
		return err
	}
	s.broadcastState("workspace_updated", nil)
	return nil
}

func (s *Service) UpdateNamingConfig(cfg model.MediaNamingConfig) (model.MediaNamingConfig, model.RenameExecutionResult, error) {
	normArch, archErr := NormalizeFolderCleanArchiveDir(cfg.CleanArchiveDir)
	if archErr != nil {
		return model.MediaNamingConfig{}, model.RenameExecutionResult{}, archErr
	}
	if strings.HasPrefix(normArch, "/") && isProtectedSystemPath(normArch, s.store.Path()) {
		return model.MediaNamingConfig{}, model.RenameExecutionResult{}, fmt.Errorf("%w: archiver 归档路径受系统保护，禁止写入 (%s)", ErrValidation, normArch)
	}
	cfg.CleanArchiveDir = normArch

	s.mu.Lock()
	normCfg, _ := NormalizeNamingConfig(cfg, false)
	s.state.Workspace.Naming = normCfg
	var renameRes model.RenameExecutionResult
	if normCfg.RenameEpisodes && normCfg.AutoRenameOnUpdate {
		renameRes = s.executeRenameLocked(nil, nil, nil, normCfg.AutoRenameOnScan, false, "命名规则变更自动重命名")
	}
	s.ensureEmptySeriesFoldersLocked(nil)
	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return model.MediaNamingConfig{}, model.RenameExecutionResult{}, err
	}
	s.mu.Unlock()
	s.broadcastState("workspace_updated", map[string]any{"namingUpdated": true, "renamed": renameRes.RenamedCount})
	s.notifyScheduler()
	return normCfg, renameRes, nil
}

func (s *Service) UpdateAutomationConfig(cfg model.AutomationConfig) (model.AutomationConfig, error) {
	s.mu.Lock()
	cfg.RssSyncIntervalMinutes = ClampTaskIntervalMinutes(cfg.RssSyncIntervalMinutes, 15)
	if cfg.HealthCheckIntervalMinutes < MinScheduledIntervalMinutes {
		curHealth := s.state.Workspace.Automation.HealthCheckIntervalMinutes
		if curHealth < MinScheduledIntervalMinutes {
			for _, t := range s.state.Workspace.ScheduledTasks {
				if t.ID == "task-health-check" && t.IntervalMinutes >= MinScheduledIntervalMinutes {
					curHealth = t.IntervalMinutes
					break
				}
			}
		}
		cfg.HealthCheckIntervalMinutes = ClampTaskIntervalMinutes(curHealth, 30)
	} else {
		cfg.HealthCheckIntervalMinutes = ClampTaskIntervalMinutes(cfg.HealthCheckIntervalMinutes, 30)
	}
	if cfg.MinSeeders < 1 {
		cfg.MinSeeders = 1
	}
	s.state.Workspace.Automation = cfg
	ReconcileScheduledTasksLocked(&s.state.Workspace)
	cfg = s.state.Workspace.Automation
	if err := s.persistBucketsLocked(store.BucketAutomation, store.BucketScheduledTasks); err != nil {
		s.mu.Unlock()
		return model.AutomationConfig{}, err
	}
	s.mu.Unlock()
	s.broadcastState("workspace_updated", map[string]any{
		"automationUpdated":          true,
		"rssSyncIntervalMinutes":     cfg.RssSyncIntervalMinutes,
		"healthCheckIntervalMinutes": cfg.HealthCheckIntervalMinutes,
	})
	s.notifyScheduler()
	return cfg, nil
}
