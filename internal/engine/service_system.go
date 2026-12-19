package engine

import (
	"context"
	"fmt"
	"strings"
	"time"

	"jumai/internal/model"
	"jumai/internal/security"
	"jumai/internal/store"
)

// ============================================================================
// Scheduled Tasks, Notifications, Backup / Restore & Calendar Feed
// ============================================================================

func (s *Service) RunScheduledTask(taskID string) (string, error) {
	now := time.Now()
	nowLabel := FormatLocalTimestamp(now)
	var result string

	if taskID == "task-rss-sync" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		_, res, err := s.RunRssSync(ctx, RssSyncOptions{Trigger: "manual"})
		return res, err
	}

	if taskID == "task-ai-scan" {
		return s.runScheduledAIScanTask(taskID)
	}

	if taskID == "task-clean-folders" {
		return s.runCleanFoldersTask(taskID, "task")
	}

	if taskID == "task-health-check" {
		report, err := s.RunHealthCheckLive(context.Background())
		if err != nil {
			return "", err
		}
		return report.Summary, nil
	}

	if taskID == "task-notification-digest" {
		s.setScheduledTaskRunning(taskID, true)
		defer s.setScheduledTaskRunning(taskID, false)

		finNow := time.Now()
		nowLabel = FormatLocalTimestamp(finNow)
		_, summary := s.FlushAllConfiguredDigests(finNow)
		s.mu.Lock()
		for i := range s.state.Workspace.ScheduledTasks {
			if s.state.Workspace.ScheduledTasks[i].ID == taskID {
				s.state.Workspace.ScheduledTasks[i].LastRunAt = nowLabel
				s.state.Workspace.ScheduledTasks[i].LastResult = summary
				s.state.Workspace.ScheduledTasks[i].Running = false
				break
			}
		}
		if err := s.persistLocked(); err != nil {
			s.mu.Unlock()
			return "", err
		}
		s.mu.Unlock()
		s.recordScheduledTaskRun(taskID, finNow)
		s.broadcastState("workspace_updated", map[string]any{"task": taskID, "result": summary})
		return summary, nil
	}

	if taskID != "task-auto-rename" && taskID != "task-refresh-series" {
		return "", ErrNotFound
	}

	s.setScheduledTaskRunning(taskID, true)
	defer s.setScheduledTaskRunning(taskID, false)

	var hydratedMap map[string]model.CatalogSeriesItem
	if taskID == "task-refresh-series" {
		hydratedMap = s.hydrateLinkedSeriesBatch("")
	}

	s.mu.Lock()
	switch taskID {
	case "task-auto-rename":
		renameRes := s.executeRenameLocked(nil, nil, nil, true, true, "定时任务自动重命名整理")
		s.ensureEmptySeriesFoldersLocked(nil)
		if renameRes.RenamedCount == 0 && renameRes.ImportedCount == 0 {
			result = "巡检完成：所有入库分集均符合当前命名规则"
		} else {
			result = fmt.Sprintf("自动重命名 %d 集，本地磁盘新识别归档 %d 集", renameRes.RenamedCount, renameRes.ImportedCount)
			if renameRes.SidecarMoves > 0 {
				result += fmt.Sprintf("（含 %d 个外挂字幕/NFO）", renameRes.SidecarMoves)
			}
		}

	case "task-refresh-series":
		loc, canonicalTZ := s.primaryLocationLocked()
		nowInTZ := time.Now().In(loc)
		today := FormatTodayISO(nowInTZ)
		nowLabel = FormatLocalTimestamp(nowInTZ)
		flipped := 0
		metaSynced := 0
		rssBump := false
		for i := range s.state.Workspace.Series {
			ser := &s.state.Workspace.Series[i]
			if hydrated, ok := hydratedMap[ser.ID]; ok {
				if mergedCnt := mergeExternalMetadataIntoSeries(ser, hydrated, today, false); mergedCnt > 0 {
					metaSynced++
					if ser.Monitored {
						rssBump = true
					}
				}
			}
			normalizeSeriesSlices(ser)
			ser.LastRefreshedAt = nowLabel
			for j := range ser.Seasons {
				for k := range ser.Seasons[j].Episodes {
					ep := &ser.Seasons[j].Episodes[k]
					if ep.Status == model.EpisodeUpcoming && ep.AirDate != "" {
						aired := ep.AirDate <= today
						if slot, ok := ConvertEpisodeAirSlot(*ser, *ep, canonicalTZ); ok {
							aired = slot.LocalDateISO <= today
						}
						if aired {
							ep.Status = model.EpisodeMissing
							flipped++
							if ser.Monitored && ser.Seasons[j].Monitored && ep.Monitored {
								rssBump = true
							}
						}
					}
				}
			}
		}
		if rssBump {
			s.bumpRssLibraryMonitorVersionLocked()
		}
		missingReset, _ := s.reconcileSeriesDiskFilesLocked(nil, today, canonicalTZ)
		autoRenamed := 0
		if s.state.Workspace.Naming.RenameEpisodes && s.state.Workspace.Naming.AutoRenameOnScan {
			rRes := s.executeRenameLocked(nil, nil, nil, true, false, "磁盘扫描自动重命名")
			autoRenamed = rRes.RenamedCount + rRes.ImportedCount
		}
		s.ensureEmptySeriesFoldersLocked(nil)
		for i := range s.state.Workspace.RootFolders {
			s.state.Workspace.RootFolders[i] = ProbeRootFolder(s.state.Workspace.RootFolders[i], s.state.Workspace.Series)
		}
		extraParts := make([]string, 0, 3)
		if metaSynced > 0 {
			extraParts = append(extraParts, fmt.Sprintf("更新在线元数据 %d 部", metaSynced))
		}
		if missingReset > 0 {
			extraParts = append(extraParts, fmt.Sprintf("校准缺失磁盘文件 %d 集", missingReset))
		}
		if autoRenamed > 0 {
			extraParts = append(extraParts, fmt.Sprintf("自动重命名整理 %d 集", autoRenamed))
		}
		if len(extraParts) > 0 {
			result = fmt.Sprintf("已同步 %d 部剧集排期（%d 集转待抓），%s", len(s.state.Workspace.Series), flipped, strings.Join(extraParts, "，"))
		} else {
			result = fmt.Sprintf("已同步 %d 部剧集排期（%d 集转入待抓状态）并刷新磁盘余量", len(s.state.Workspace.Series), flipped)
		}
	}

	for i := range s.state.Workspace.ScheduledTasks {
		if s.state.Workspace.ScheduledTasks[i].ID == taskID {
			s.state.Workspace.ScheduledTasks[i].LastRunAt = nowLabel
			s.state.Workspace.ScheduledTasks[i].LastResult = result
			s.state.Workspace.ScheduledTasks[i].Running = false
			break
		}
	}

	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return "", err
	}
	metaSnap := store.NormalizeMetadataConfig(s.state.Workspace.Metadata)
	s.mu.Unlock()
	if taskID == "task-refresh-series" && s.meta != nil {
		s.meta.PruneCache(metaSnap)
	}
	s.recordScheduledTaskRun(taskID, time.Now())
	s.broadcastState("workspace_updated", map[string]any{"task": taskID, "result": result})
	return result, nil
}

func (s *Service) MarkAllNotificationsRead() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.Workspace.Notifications {
		s.state.Workspace.Notifications[i].Read = true
	}
	if err := s.persistBucketsLocked(store.BucketNotifications); err != nil {
		return err
	}
	s.broadcastState("workspace_updated", nil)
	return nil
}

func (s *Service) ClearNotifications() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Workspace.Notifications = []model.NotificationItem{}
	if err := s.persistBucketsLocked(store.BucketNotifications); err != nil {
		return err
	}
	s.broadcastState("workspace_updated", nil)
	return nil
}

func (s *Service) SendTestNotification() (model.NotificationItem, error) {
	item, _, _, err := s.SendTestNotificationForUser("", "")
	return item, err
}

func (s *Service) SendTestNotificationForUser(userID, tokenHash string) (model.NotificationItem, model.WebhookTestOutcome, *model.UserProfile, error) {
	s.mu.RLock()
	accIdx := -1
	if userID != "" {
		for i, acc := range s.state.Accounts {
			if acc.Profile.ID == userID {
				accIdx = i
				break
			}
		}
	} else if len(s.state.Accounts) > 0 {
		accIdx = 0
	}
	var webhookURL string
	var freq model.DigestFrequency = model.DigestRealtime
	var tz string = "Asia/Shanghai"
	var targetUserID string
	if accIdx >= 0 {
		acc := s.state.Accounts[accIdx]
		targetUserID = acc.Profile.ID
		webhookURL = strings.TrimSpace(acc.Profile.Notifications.WebhookURL)
		if normF, fErr := NormalizeDigestFrequency(acc.Profile.Notifications.DigestFrequency); fErr == nil {
			freq = normF
		}
		if strings.TrimSpace(acc.Profile.Timezone) != "" {
			tz = acc.Profile.Timezone
		}
	}
	s.mu.RUnlock()

	now := time.Now().In(LoadAccountTimezone(tz))
	nowLabel := FormatLocalTimestamp(now)
	title := "测试通知推送成功"
	msg := "剧脉自动化通知管道连接正常，抓取、入库、洗版与健康巡检事件将按偏好送达。"

	var whOutcome model.WebhookTestOutcome
	if webhookURL != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		whOutcome = DeliverWebhookLive(ctx, webhookURL, WebhookEventPayload{
			EventType: "test",
			Frequency: freq,
			Title:     title,
			Message:   msg,
			Timestamp: nowLabel,
			SentAt:    now.Format(time.RFC3339),
		})
		cancel()
		if whOutcome.OK {
			msg = fmt.Sprintf("通知中心与外部 %s 均已真实送达 (%d ms)。", whOutcome.Provider, whOutcome.LatencyMs)
		} else {
			title = "站内通知正常 · Webhook 推送异常"
			msg = fmt.Sprintf("站内通知已写入，但外部 Webhook 投递失败：%s", whOutcome.Detail)
		}
	}

	item := model.NotificationItem{
		ID:        security.GenerateID("ntf"),
		Category:  "system",
		Title:     title,
		Message:   msg,
		Timestamp: nowLabel,
		Read:      false,
	}

	var userPtr *model.UserProfile
	s.mu.Lock()
	s.state.Workspace.Notifications = append([]model.NotificationItem{item}, s.state.Workspace.Notifications...)
	if len(s.state.Workspace.Notifications) > 50 {
		s.state.Workspace.Notifications = s.state.Workspace.Notifications[:50]
	}
	if targetUserID != "" {
		for i := range s.state.Accounts {
			if s.state.Accounts[i].Profile.ID != targetUserID {
				continue
			}
			if whOutcome.Attempted && strings.TrimSpace(s.state.Accounts[i].Profile.Notifications.WebhookURL) == webhookURL {
				prefs := &s.state.Accounts[i].Profile.Notifications
				prefs.LastWebhookSentAt = nowLabel
				if whOutcome.OK {
					prefs.LastWebhookStatus = "ok"
				} else {
					prefs.LastWebhookStatus = "error"
				}
				prefs.LastWebhookDetail = whOutcome.Detail
			}
			u := sanitizeUserForSession(s.state.Accounts[i], tokenHash)
			userPtr = &u
			break
		}
	}
	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return model.NotificationItem{}, whOutcome, nil, err
	}
	s.mu.Unlock()

	s.broadcastState("workspace_updated", nil)
	return item, whOutcome, userPtr, nil
}

func (s *Service) ExportWorkspaceBackup() model.WorkspaceSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ws := cloneWorkspaceSnapshotForRead(s.state.Workspace)
	ws.RssSync.SeenItems = cloneNonNilSlice(s.state.Workspace.RssSync.SeenItems)
	ws.RssSync.SeenItemsCount = len(ws.RssSync.SeenItems)
	return ws
}

func (s *Service) ImportWorkspaceBackup(snapshot model.WorkspaceSnapshot) error {
	s.mu.Lock()
	if len(snapshot.QualityProfiles) == 0 {
		s.mu.Unlock()
		return fmt.Errorf("%w: 备份文件缺少必要的画质方案配置", ErrValidation)
	}
	normalizeWorkspaceSnapshotSlices(&snapshot)
	for i := range snapshot.Indexers {
		snapshot.Indexers[i] = NormalizeIndexer(snapshot.Indexers[i])
	}
	for i := range snapshot.DownloadClients {
		snapshot.DownloadClients[i] = NormalizeDownloadClient(snapshot.DownloadClients[i])
	}
	snapshot.Metadata = store.NormalizeMetadataConfig(snapshot.Metadata)
	snapshot.AI = store.NormalizeAIConfig(snapshot.AI)
	snapshot.Naming, _ = NormalizeNamingConfig(snapshot.Naming, true)
	snapshot.RssSync.SeenItemsCount = len(snapshot.RssSync.SeenItems)
	ReconcileScheduledTasksLocked(&snapshot)
	s.state.Workspace = snapshot
	s.seedScheduledTaskTimestampsLocked()
	s.meta.ClearCache()
	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return err
	}
	s.mu.Unlock()
	s.broadcastState("workspace_updated", map[string]any{"restored": true})
	s.notifyScheduler()
	return nil
}

func (s *Service) GenerateICSFeed(includeUnmonitored bool) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	tz, lang := s.primaryUserPrefsLocked()
	return BuildCalendarICSWithPrefs(s.state.Workspace.Series, includeUnmonitored, tz, lang)
}

func (s *Service) GenerateICSFeedForUser(includeUnmonitored bool, timezone, language string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	defTZ, defLang := s.primaryUserPrefsLocked()
	tz := strings.TrimSpace(timezone)
	if tz == "" {
		tz = defTZ
	}
	lang := strings.TrimSpace(language)
	if lang == "" {
		lang = defLang
	}
	return BuildCalendarICSWithPrefs(s.state.Workspace.Series, includeUnmonitored, tz, lang)
}
