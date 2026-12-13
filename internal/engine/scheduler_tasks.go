package engine

import (
	"context"
	"fmt"
	"strings"
	"time"

	"jumai/internal/ai"
	"jumai/internal/model"
	"jumai/internal/store"
)

const (
	MinScheduledIntervalMinutes = 1
	MaxScheduledIntervalMinutes = 10080 // 7 days
)

// CanonicalScheduledTasks returns the standard background task descriptors and default intervals.
func CanonicalScheduledTasks() []model.ScheduledTaskInfo {
	return []model.ScheduledTaskInfo{
		{
			ID:              "task-rss-sync",
			Name:            "RSS 增量订阅同步",
			Description:     "轮询所有已启用 RSS 的索引器并自动抓取符合画质阈值的缺失或升级分集",
			IntervalMinutes: 15,
			LastRunAt:       "尚未运行",
			LastResult:      "等待首次执行",
		},
		{
			ID:              "task-auto-rename",
			Name:            "媒体库自动重命名与目录整理",
			Description:     "扫描存储目录未规范视频与已入库分集，按模板自动重命名视频及同目录外挂字幕",
			IntervalMinutes: 30,
			LastRunAt:       "尚未运行",
			LastResult:      "等待首次执行",
		},
		{
			ID:              "task-clean-folders",
			Name:            "多余与空文件夹自底向上自动清理",
			Description:     "从最底层向上扫描存储目录（最高 5 层）：无视频但含其他文件的目录自动移入 archiver 下，完全空白的目录直接移除",
			IntervalMinutes: 60,
			LastRunAt:       "尚未运行",
			LastResult:      "等待首次执行",
		},
		{
			ID:              "task-refresh-series",
			Name:            "剧集排期与磁盘扫描",
			Description:     "同步剧集播出日期状态（即将播出 → 缺失）并更新媒体根目录可用容量",
			IntervalMinutes: 60,
			LastRunAt:       "尚未运行",
			LastResult:      "等待首次执行",
		},
		{
			ID:              "task-ai-scan",
			Name:            "AI 智能扫描路径与影视入库",
			Description:     "调用已配置的 AI 模型扫描媒体库根目录新增影片与剧集，自动匹配元数据并入库",
			IntervalMinutes: 60,
			LastRunAt:       "尚未运行",
			LastResult:      "等待首次执行",
		},
		{
			ID:              "task-health-check",
			Name:            "系统组件健康巡检",
			Description:     "实时并发探测索引器、下载客户端 RPC、存储根目录读写容量、TMDB/豆瓣元数据与 AI 服务连通性",
			IntervalMinutes: 30,
			LastRunAt:       "尚未运行",
			LastResult:      "等待首次执行",
		},
		{
			ID:              "task-notification-digest",
			Name:            "通知汇总与 Webhook 定时投递",
			Description:     "按账号时区检查每日晚间汇总 (21:00) 与每周播出入库周报，向外部 Webhook 与通知中心投递汇总消息",
			IntervalMinutes: 5,
			LastRunAt:       "尚未运行",
			LastResult:      "等待首次执行",
		},
	}
}

// ClampTaskIntervalMinutes normalizes a task interval in minutes into [1, 10080].
func ClampTaskIntervalMinutes(v, fallback int) int {
	if fallback < MinScheduledIntervalMinutes {
		fallback = 15
	}
	if v < MinScheduledIntervalMinutes {
		return fallback
	}
	if v > MaxScheduledIntervalMinutes {
		return MaxScheduledIntervalMinutes
	}
	return v
}

// ReconcileScheduledTasksLocked ensures all canonical scheduled tasks exist, clears stale Running flags,
// and enforces strict 1-to-1 bidirectional interval consistency between Workspace.Automation and Workspace.ScheduledTasks.
func ReconcileScheduledTasksLocked(ws *model.WorkspaceSnapshot) bool {
	if ws == nil {
		return false
	}
	changed := false
	canonical := CanonicalScheduledTasks()
	existingByID := make(map[string]model.ScheduledTaskInfo, len(ws.ScheduledTasks))
	for _, t := range ws.ScheduledTasks {
		existingByID[t.ID] = t
	}

	rebuilt := make([]model.ScheduledTaskInfo, 0, len(canonical)+len(ws.ScheduledTasks))
	seen := make(map[string]bool, len(canonical))

	for _, def := range canonical {
		seen[def.ID] = true
		cur, exists := existingByID[def.ID]
		if !exists {
			rebuilt = append(rebuilt, def)
			changed = true
			continue
		}
		if cur.Running {
			cur.Running = false
			changed = true
		}
		if strings.TrimSpace(cur.Name) == "" {
			cur.Name = def.Name
			changed = true
		}
		if strings.TrimSpace(cur.Description) == "" ||
			(cur.ID == "task-health-check" && cur.Description == "检测索引器连通性、下载客户端可用状态与磁盘剩余空间阈值") {
			cur.Description = def.Description
			changed = true
		}
		if strings.TrimSpace(cur.LastRunAt) == "" {
			cur.LastRunAt = "尚未运行"
			changed = true
		}
		if strings.TrimSpace(cur.LastResult) == "" {
			cur.LastResult = "等待首次执行"
			changed = true
		}
		normInterval := ClampTaskIntervalMinutes(cur.IntervalMinutes, def.IntervalMinutes)
		if cur.IntervalMinutes != normInterval {
			cur.IntervalMinutes = normInterval
			changed = true
		}
		rebuilt = append(rebuilt, cur)
	}

	// Preserve any custom/extra scheduled task entries in order
	for _, extra := range ws.ScheduledTasks {
		if seen[extra.ID] {
			continue
		}
		if extra.Running {
			extra.Running = false
			changed = true
		}
		normInterval := ClampTaskIntervalMinutes(extra.IntervalMinutes, 30)
		if extra.IntervalMinutes != normInterval {
			extra.IntervalMinutes = normInterval
			changed = true
		}
		rebuilt = append(rebuilt, extra)
	}

	if len(rebuilt) != len(ws.ScheduledTasks) {
		changed = true
	} else {
		for i := range rebuilt {
			if rebuilt[i] != ws.ScheduledTasks[i] {
				changed = true
				break
			}
		}
	}
	ws.ScheduledTasks = rebuilt

	// Bidirectional sync: Automation.RssSyncIntervalMinutes <-> ScheduledTasks["task-rss-sync"].IntervalMinutes
	rssTaskIdx := -1
	healthTaskIdx := -1
	for i := range ws.ScheduledTasks {
		switch ws.ScheduledTasks[i].ID {
		case "task-rss-sync":
			rssTaskIdx = i
		case "task-health-check":
			healthTaskIdx = i
		}
	}

	if rssTaskIdx >= 0 {
		if ws.Automation.RssSyncIntervalMinutes >= MinScheduledIntervalMinutes {
			wantRss := ClampTaskIntervalMinutes(ws.Automation.RssSyncIntervalMinutes, 15)
			if ws.Automation.RssSyncIntervalMinutes != wantRss {
				ws.Automation.RssSyncIntervalMinutes = wantRss
				changed = true
			}
			if ws.ScheduledTasks[rssTaskIdx].IntervalMinutes != wantRss {
				ws.ScheduledTasks[rssTaskIdx].IntervalMinutes = wantRss
				changed = true
			}
		} else {
			fallback := ClampTaskIntervalMinutes(ws.ScheduledTasks[rssTaskIdx].IntervalMinutes, 15)
			ws.Automation.RssSyncIntervalMinutes = fallback
			ws.ScheduledTasks[rssTaskIdx].IntervalMinutes = fallback
			changed = true
		}
	}

	// Bidirectional sync: Automation.HealthCheckIntervalMinutes <-> ScheduledTasks["task-health-check"].IntervalMinutes
	if healthTaskIdx >= 0 {
		if ws.Automation.HealthCheckIntervalMinutes >= MinScheduledIntervalMinutes {
			wantHealth := ClampTaskIntervalMinutes(ws.Automation.HealthCheckIntervalMinutes, 30)
			if ws.Automation.HealthCheckIntervalMinutes != wantHealth {
				ws.Automation.HealthCheckIntervalMinutes = wantHealth
				changed = true
			}
			if ws.ScheduledTasks[healthTaskIdx].IntervalMinutes != wantHealth {
				ws.ScheduledTasks[healthTaskIdx].IntervalMinutes = wantHealth
				changed = true
			}
		} else {
			fallback := ClampTaskIntervalMinutes(ws.ScheduledTasks[healthTaskIdx].IntervalMinutes, 30)
			ws.Automation.HealthCheckIntervalMinutes = fallback
			ws.ScheduledTasks[healthTaskIdx].IntervalMinutes = fallback
			changed = true
		}
	}

	if ws.Automation.MinSeeders < 1 {
		ws.Automation.MinSeeders = 3
		changed = true
	}

	return changed
}

func (s *Service) ensureSchedulerStateLocked() {
	if s.autoTaskInFlight == nil {
		s.autoTaskInFlight = make(map[string]bool)
	}
	if s.taskLastRun == nil {
		s.taskLastRun = make(map[string]time.Time)
	}
	if s.schedNotify == nil {
		s.schedNotify = make(chan struct{}, 1)
	}
}

// seedScheduledTaskTimestampsLocked hydrates in-memory taskLastRun timestamps from persisted workspace state.
// Must be called while holding s.mu (or during exclusive initialization in NewService).
func (s *Service) seedScheduledTaskTimestampsLocked() {
	loc, _ := s.primaryLocationLocked()
	if loc == nil {
		loc = time.Local
	}
	now := time.Now()

	s.schedMu.Lock()
	defer s.schedMu.Unlock()
	s.ensureSchedulerStateLocked()
	s.taskLastRun = make(map[string]time.Time, len(s.state.Workspace.ScheduledTasks))

	for _, t := range s.state.Workspace.ScheduledTasks {
		if t.ID == "task-rss-sync" && s.state.Workspace.RssSync.LastSyncUnix > 0 {
			ts := time.Unix(s.state.Workspace.RssSync.LastSyncUnix, 0)
			if !ts.After(now.Add(2 * time.Minute)) {
				s.taskLastRun[t.ID] = ts
				continue
			}
		}
		raw := strings.TrimSpace(t.LastRunAt)
		if raw == "" || raw == "尚未运行" {
			continue
		}
		parsed, err := time.ParseInLocation("2006-01-02 15:04", raw, time.Local)
		if err != nil {
			parsed, err = time.ParseInLocation("2006-01-02 15:04", raw, loc)
		}
		if err == nil && !parsed.After(now.Add(2*time.Minute)) {
			s.taskLastRun[t.ID] = parsed
		}
	}
}

// SchedulerNotify returns a wakeup channel signaled whenever task intervals or runnable prerequisites change.
func (s *Service) SchedulerNotify() <-chan struct{} {
	s.schedMu.Lock()
	s.ensureSchedulerStateLocked()
	ch := s.schedNotify
	s.schedMu.Unlock()
	return ch
}

func (s *Service) notifyScheduler() {
	s.schedMu.Lock()
	s.ensureSchedulerStateLocked()
	ch := s.schedNotify
	s.schedMu.Unlock()

	select {
	case ch <- struct{}{}:
	default:
	}
}

func (s *Service) recordScheduledTaskRun(taskID string, ranAt time.Time) {
	if ranAt.IsZero() {
		ranAt = time.Now()
	}
	s.schedMu.Lock()
	s.ensureSchedulerStateLocked()
	s.taskLastRun[taskID] = ranAt
	s.schedMu.Unlock()
}

func (s *Service) clearScheduledTaskRun(taskID string) {
	s.schedMu.Lock()
	s.ensureSchedulerStateLocked()
	delete(s.taskLastRun, taskID)
	s.schedMu.Unlock()
}

// setScheduledTaskRunning updates the Running flag on a scheduled task and broadcasts progress via SSE.
func (s *Service) setScheduledTaskRunning(taskID string, running bool) {
	s.mu.Lock()
	changed := false
	for i := range s.state.Workspace.ScheduledTasks {
		if s.state.Workspace.ScheduledTasks[i].ID == taskID {
			if s.state.Workspace.ScheduledTasks[i].Running != running {
				s.state.Workspace.ScheduledTasks[i].Running = running
				changed = true
			}
			break
		}
	}
	s.mu.Unlock()
	if changed {
		s.broadcastState("workspace_updated", map[string]any{
			"task":    taskID,
			"running": running,
		})
	}
}

func (s *Service) tryBeginAutoTask(taskID string) bool {
	s.schedMu.Lock()
	defer s.schedMu.Unlock()
	s.ensureSchedulerStateLocked()
	if s.autoTaskInFlight[taskID] {
		return false
	}
	s.autoTaskInFlight[taskID] = true
	return true
}

func (s *Service) finishAutoTask(taskID string) {
	s.schedMu.Lock()
	s.ensureSchedulerStateLocked()
	delete(s.autoTaskInFlight, taskID)
	s.schedMu.Unlock()
}

// UpdateScheduledTaskInterval updates a single task's IntervalMinutes, synchronizes AutomationConfig
// for RSS sync & health check tasks, persists the configuration, and immediately wakes the background scheduler.
func (s *Service) UpdateScheduledTaskInterval(taskID string, intervalMinutes int) (model.ScheduledTaskInfo, error) {
	cleanID := strings.TrimSpace(taskID)
	if cleanID == "" {
		return model.ScheduledTaskInfo{}, ErrNotFound
	}
	if intervalMinutes < MinScheduledIntervalMinutes || intervalMinutes > MaxScheduledIntervalMinutes {
		return model.ScheduledTaskInfo{}, fmt.Errorf(
			"%w: 定时任务执行周期需在 %d 至 %d 分钟之间",
			ErrValidation,
			MinScheduledIntervalMinutes,
			MaxScheduledIntervalMinutes,
		)
	}

	s.mu.Lock()
	targetIdx := -1
	for i := range s.state.Workspace.ScheduledTasks {
		if s.state.Workspace.ScheduledTasks[i].ID == cleanID {
			targetIdx = i
			break
		}
	}
	if targetIdx == -1 {
		s.mu.Unlock()
		return model.ScheduledTaskInfo{}, ErrNotFound
	}

	s.state.Workspace.ScheduledTasks[targetIdx].IntervalMinutes = intervalMinutes
	switch cleanID {
	case "task-rss-sync":
		s.state.Workspace.Automation.RssSyncIntervalMinutes = intervalMinutes
	case "task-health-check":
		s.state.Workspace.Automation.HealthCheckIntervalMinutes = intervalMinutes
	}

	updatedTask := s.state.Workspace.ScheduledTasks[targetIdx]
	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return model.ScheduledTaskInfo{}, err
	}
	s.mu.Unlock()

	s.broadcastState("workspace_updated", map[string]any{
		"taskUpdated":     cleanID,
		"intervalMinutes": intervalMinutes,
	})
	s.notifyScheduler()
	return updatedTask, nil
}

// DueScheduledTasks evaluates all workspace scheduled tasks against their configured IntervalMinutes
// and returns the IDs of tasks that are currently due and not already running.
func (s *Service) DueScheduledTasks(now time.Time, minuteUnit time.Duration) []string {
	if minuteUnit <= 0 {
		minuteUnit = time.Minute
	}
	if now.IsZero() {
		now = time.Now()
	}

	s.mu.RLock()
	tasksSnap := make([]model.ScheduledTaskInfo, len(s.state.Workspace.ScheduledTasks))
	copy(tasksSnap, s.state.Workspace.ScheduledTasks)
	naming, _ := NormalizeNamingConfig(s.state.Workspace.Naming, false)
	rawAI := s.state.Workspace.AI
	aiCfg := store.NormalizeAIConfig(rawAI)
	aiCfg.Enabled = rawAI.Enabled
	aiCfg.AutoScanOnSchedule = rawAI.AutoScanOnSchedule
	aiCfg.APIKey = strings.TrimSpace(rawAI.APIKey)
	hasRoots := len(s.state.Workspace.RootFolders) > 0
	s.mu.RUnlock()

	aiAutoEligible := aiCfg.Enabled && aiCfg.AutoScanOnSchedule && hasRoots && ai.ValidateConfig(aiCfg, true) == nil
	renameAutoEligible := naming.RenameEpisodes && naming.AutoRenameOnScan
	cleanAutoEligible := naming.AutoCleanFolders && hasRoots

	s.schedMu.Lock()
	s.ensureSchedulerStateLocked()
	due := make([]string, 0, len(tasksSnap))
	for _, t := range tasksSnap {
		if t.Running || s.autoTaskInFlight[t.ID] {
			continue
		}
		switch t.ID {
		case "task-ai-scan":
			if !aiAutoEligible {
				continue
			}
		case "task-auto-rename":
			if !renameAutoEligible {
				continue
			}
		case "task-clean-folders":
			if !cleanAutoEligible {
				continue
			}
		}

		intervalMin := ClampTaskIntervalMinutes(t.IntervalMinutes, 15)
		intervalDur := time.Duration(intervalMin) * minuteUnit
		lastRun, hasRun := s.taskLastRun[t.ID]
		if !hasRun || lastRun.IsZero() || now.Sub(lastRun) >= intervalDur {
			due = append(due, t.ID)
		}
	}
	s.schedMu.Unlock()

	return due
}

// RunScheduledTaskAuto executes a single due scheduled task in the background with single-flight protection.
func (s *Service) RunScheduledTaskAuto(ctx context.Context, taskID string) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return
	}
	if !s.tryBeginAutoTask(taskID) {
		return
	}
	defer s.finishAutoTask(taskID)

	switch taskID {
	case "task-rss-sync":
		runCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		_, _, _ = s.RunRssSync(runCtx, RssSyncOptions{Trigger: "scheduled"})

	case "task-health-check":
		runCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
		_, _ = s.RunHealthCheckWithOptions(runCtx, true)

	case "task-auto-rename":
		s.runScheduledAutoRename()

	case "task-clean-folders":
		s.runScheduledCleanFolders()

	case "task-refresh-series":
		_, _ = s.RunScheduledTask("task-refresh-series")

	case "task-ai-scan":
		s.RunScheduledAIScanIfEnabled()

	case "task-notification-digest":
		s.runScheduledNotificationDigest(time.Now())

	default:
		_, _ = s.RunScheduledTask(taskID)
	}
}

func (s *Service) runScheduledAutoRename() {
	s.setScheduledTaskRunning("task-auto-rename", true)
	defer s.setScheduledTaskRunning("task-auto-rename", false)

	now := time.Now()
	nowLabel := FormatLocalTimestamp(now)

	s.mu.Lock()
	naming, _ := NormalizeNamingConfig(s.state.Workspace.Naming, false)
	if !naming.RenameEpisodes || !naming.AutoRenameOnScan {
		s.mu.Unlock()
		s.recordScheduledTaskRun("task-auto-rename", now)
		return
	}

	res := s.executeRenameLocked(nil, nil, nil, true, false, "后台定时自动重命名")
	var result string
	if res.RenamedCount == 0 && res.ImportedCount == 0 {
		result = "巡检完成：所有入库分集均符合当前命名规则"
	} else {
		result = fmt.Sprintf("自动重命名 %d 集，本地磁盘新识别归档 %d 集", res.RenamedCount, res.ImportedCount)
		if res.SidecarMoves > 0 {
			result += fmt.Sprintf("（含 %d 个外挂字幕/NFO）", res.SidecarMoves)
		}
	}

	for i := range s.state.Workspace.ScheduledTasks {
		if s.state.Workspace.ScheduledTasks[i].ID == "task-auto-rename" {
			s.state.Workspace.ScheduledTasks[i].LastRunAt = nowLabel
			s.state.Workspace.ScheduledTasks[i].LastResult = result
			s.state.Workspace.ScheduledTasks[i].Running = false
			break
		}
	}
	_ = s.persistLocked()
	s.mu.Unlock()

	s.recordScheduledTaskRun("task-auto-rename", now)
	s.broadcastState("workspace_updated", map[string]any{
		"task":        "task-auto-rename",
		"result":      result,
		"autoRenamed": res.RenamedCount + res.ImportedCount,
	})
}

func (s *Service) runCleanFoldersTask(taskID, trigger string) (string, error) {
	s.setScheduledTaskRunning(taskID, true)
	defer s.setScheduledTaskRunning(taskID, false)

	res, err := s.cleanRedundantFoldersInternal(model.FolderCleanupRequest{
		DryRun: false,
	}, trigger)
	now := time.Now()
	nowLabel := FormatLocalTimestamp(now)
	if err != nil {
		s.recordScheduledTaskRun(taskID, now)
		return "", err
	}

	summary := FormatFolderCleanupSummary(res)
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

	s.recordScheduledTaskRun(taskID, now)
	s.broadcastState("workspace_updated", map[string]any{
		"task":         taskID,
		"result":       summary,
		"removedDirs":  res.RemovedDirs,
		"archivedDirs": res.ArchivedDirs,
	})
	return summary, nil
}

func (s *Service) runScheduledCleanFolders() {
	s.mu.RLock()
	naming, _ := NormalizeNamingConfig(s.state.Workspace.Naming, false)
	s.mu.RUnlock()
	if !naming.AutoCleanFolders {
		s.recordScheduledTaskRun("task-clean-folders", time.Now())
		return
	}
	_, _ = s.runCleanFoldersTask("task-clean-folders", "scheduled")
}

func (s *Service) runScheduledNotificationDigest(now time.Time) {
	s.setScheduledTaskRunning("task-notification-digest", true)
	defer s.setScheduledTaskRunning("task-notification-digest", false)

	flushed, summary := s.ProcessDueNotificationDigests(now)
	nowLabel := FormatLocalTimestamp(now)

	s.mu.Lock()
	updated := false
	for i := range s.state.Workspace.ScheduledTasks {
		if s.state.Workspace.ScheduledTasks[i].ID == "task-notification-digest" {
			// ProcessDueNotificationDigests already updates LastRunAt/LastResult when flushed > 0;
			// also initialize LastRunAt on first sweep or when no prior timestamp exists so UI reflects live scheduler activity.
			if flushed == 0 && (s.state.Workspace.ScheduledTasks[i].LastRunAt == "" || s.state.Workspace.ScheduledTasks[i].LastRunAt == "尚未运行") {
				s.state.Workspace.ScheduledTasks[i].LastRunAt = nowLabel
				s.state.Workspace.ScheduledTasks[i].LastResult = summary
				updated = true
			}
			s.state.Workspace.ScheduledTasks[i].Running = false
			break
		}
	}
	if updated {
		_ = s.persistLocked()
	}
	s.mu.Unlock()

	s.recordScheduledTaskRun("task-notification-digest", now)
	if updated {
		s.broadcastState("workspace_updated", map[string]any{
			"task":   "task-notification-digest",
			"result": summary,
		})
	}
}
