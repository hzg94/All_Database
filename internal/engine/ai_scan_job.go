package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"jumai/internal/ai"
	"jumai/internal/model"
	"jumai/internal/security"
)

const maxAIScanFeedEntries = 120

func cloneAIScanPreview(p *model.AIScanPreviewResult) *model.AIScanPreviewResult {
	if p == nil {
		return nil
	}
	out := *p
	out.ScannedPaths = cloneNonNilSlice(p.ScannedPaths)
	out.UnidentifiedFiles = append([]string(nil), p.UnidentifiedFiles...)
	out.IgnoredItems = cloneNonNilSlice(p.IgnoredItems)
	out.Warnings = append([]string(nil), p.Warnings...)
	groups := make([]model.AIScanWorkGroup, 0, len(p.Groups))
	for i := range p.Groups {
		groups = append(groups, cloneAIScanWorkGroup(&p.Groups[i]))
	}
	out.Groups = groups
	return &out
}

func cloneAIScanApplyResult(r *model.AIScanApplyResult) *model.AIScanApplyResult {
	if r == nil {
		return nil
	}
	out := *r
	out.Groups = cloneNonNilSlice(r.Groups)
	out.Errors = append([]string(nil), r.Errors...)
	return &out
}

func cloneAIScanJob(job *model.AIScanJob) *model.AIScanJob {
	if job == nil {
		return nil
	}
	out := *job
	out.Request.Paths = append([]string(nil), job.Request.Paths...)
	out.Feed = cloneNonNilSlice(job.Feed)
	out.Preview = cloneAIScanPreview(job.Preview)
	out.ApplyResult = cloneAIScanApplyResult(job.ApplyResult)
	return &out
}

// GetBackgroundAIScanJob returns a snapshot of the active or latest tracked AI scan job, if any.
func (s *Service) GetBackgroundAIScanJob() *model.AIScanJob {
	s.aiScanMu.Lock()
	defer s.aiScanMu.Unlock()
	return cloneAIScanJob(s.aiScanJob)
}

func newInitialAIScanJob(jobID string, req model.AIScanRequest, prep preparedAIScanInputs, trigger string, nowLabel string) *model.AIScanJob {
	return &model.AIScanJob{
		ID:         jobID,
		Status:     model.AIScanJobRunning,
		Phase:      "discovering",
		AutoImport: req.AutoImport,
		Trigger:    trigger,
		Request:    req,
		StartedAt:  nowLabel,
		UpdatedAt:  nowLabel,
		StatusLine: "正在连接并扫描目标路径中的视频文件...",
		Feed:       []model.AIScanFeedEntry{},
		Preview: &model.AIScanPreviewResult{
			ScanID:       "pending",
			ScannedPaths: cloneNonNilSlice(prep.targetPaths),
			AIProvider:   string(prep.aiCfg.Provider),
			AIModel:      prep.aiCfg.Model,
			ImportMode:   prep.importMode,
			Groups:       []model.AIScanWorkGroup{},
			Warnings:     append([]string(nil), prep.warnings...),
		},
	}
}

func upsertAIScanFeedEntry(feed []model.AIScanFeedEntry, entry model.AIScanFeedEntry) []model.AIScanFeedEntry {
	for i := range feed {
		if feed[i].Key == entry.Key {
			if entry.Index == 0 {
				entry.Index = feed[i].Index
			}
			if entry.SizeGB == 0 {
				entry.SizeGB = feed[i].SizeGB
			}
			feed[i] = entry
			return feed
		}
	}
	next := make([]model.AIScanFeedEntry, 0, minInt(len(feed)+1, maxAIScanFeedEntries))
	next = append(next, entry)
	limit := maxAIScanFeedEntries - 1
	if len(feed) < limit {
		limit = len(feed)
	}
	next = append(next, feed[:limit]...)
	return next
}

// StartBackgroundAIScan validates scan parameters and launches a detached server-side AI scan job.
func (s *Service) StartBackgroundAIScan(req model.AIScanRequest, trigger string) (model.AIScanJob, error) {
	if strings.TrimSpace(trigger) == "" {
		trigger = "background"
	}
	prep, err := s.prepareAIScanInputs(req)
	if err != nil {
		return model.AIScanJob{}, err
	}

	nowLabel := FormatLocalTimestamp(time.Now())
	jobID := security.GenerateID("aiscanjob")
	jobCtx, cancel := context.WithCancel(context.Background())
	doneCh := make(chan struct{})

	s.aiScanMu.Lock()
	if s.aiScanJob != nil && s.aiScanJob.Status == model.AIScanJobRunning {
		s.aiScanMu.Unlock()
		cancel()
		return model.AIScanJob{}, fmt.Errorf("%w: 当前已有后台 AI 扫描任务正在运行，请先查看进度或停止后再发起新任务", ErrConflict)
	}
	s.aiScanJob = newInitialAIScanJob(jobID, req, prep, trigger, nowLabel)
	s.aiScanCancel = cancel
	s.aiScanStopID = ""
	s.aiScanDoneCh = doneCh
	initialSnap := cloneAIScanJob(s.aiScanJob)
	s.aiScanMu.Unlock()

	s.broadcastState("ai_scan_progress", initialSnap)

	go func() {
		defer close(doneCh)
		defer cancel()
		_, _, _ = s.runTrackedAIScan(jobCtx, jobID, req, trigger)
	}()

	return *initialSnap, nil
}

// StopBackgroundAIScan cancels an active background AI scan while preserving all already-identified results.
func (s *Service) StopBackgroundAIScan(jobID string) (*model.AIScanJob, error) {
	s.aiScanMu.Lock()
	if s.aiScanJob == nil {
		s.aiScanMu.Unlock()
		return nil, ErrNotFound
	}
	if strings.TrimSpace(jobID) != "" && s.aiScanJob.ID != strings.TrimSpace(jobID) {
		s.aiScanMu.Unlock()
		return nil, ErrNotFound
	}
	if s.aiScanJob.Status != model.AIScanJobRunning {
		snap := cloneAIScanJob(s.aiScanJob)
		s.aiScanMu.Unlock()
		return snap, nil
	}
	s.aiScanStopID = s.aiScanJob.ID
	cancel := s.aiScanCancel
	doneCh := s.aiScanDoneCh
	s.aiScanMu.Unlock()

	if cancel != nil {
		cancel()
	}
	if doneCh != nil {
		select {
		case <-doneCh:
		case <-time.After(2 * time.Second):
		}
	}
	return s.GetBackgroundAIScanJob(), nil
}

// ClearBackgroundAIScan dismisses a finished background AI scan job from the status tracker.
func (s *Service) ClearBackgroundAIScan(jobID string) error {
	s.aiScanMu.Lock()
	if s.aiScanJob == nil {
		s.aiScanMu.Unlock()
		return nil
	}
	if strings.TrimSpace(jobID) != "" && s.aiScanJob.ID != strings.TrimSpace(jobID) {
		s.aiScanMu.Unlock()
		return ErrNotFound
	}
	if s.aiScanJob.Status == model.AIScanJobRunning {
		s.aiScanMu.Unlock()
		return fmt.Errorf("%w: 后台扫描任务仍在运行中，请先停止后再关闭", ErrValidation)
	}
	s.aiScanJob = nil
	s.aiScanCancel = nil
	s.aiScanStopID = ""
	s.aiScanDoneCh = nil
	s.aiScanMu.Unlock()

	s.broadcastState("ai_scan_progress", nil)
	return nil
}

func (s *Service) markAIScanJobApplied(jobID string, applyRes model.AIScanApplyResult) {
	cleanID := strings.TrimSpace(jobID)
	if cleanID == "" {
		return
	}
	s.aiScanMu.Lock()
	if s.aiScanJob == nil || s.aiScanJob.ID != cleanID {
		s.aiScanMu.Unlock()
		return
	}
	nowLabel := FormatLocalTimestamp(time.Now())
	s.aiScanJob.Status = model.AIScanJobCompleted
	s.aiScanJob.Phase = "done"
	s.aiScanJob.UpdatedAt = nowLabel
	if s.aiScanJob.FinishedAt == "" {
		s.aiScanJob.FinishedAt = nowLabel
	}
	s.aiScanJob.ApplyResult = cloneAIScanApplyResult(&applyRes)
	s.aiScanJob.StatusLine = fmt.Sprintf(
		"已完成入库：新增 %d 部影视、关联 %d 部，共绑定 %d 个文件",
		applyRes.CreatedSeriesCount,
		applyRes.UpdatedSeriesCount,
		applyRes.BoundFilesCount,
	)
	snap := cloneAIScanJob(s.aiScanJob)
	s.aiScanMu.Unlock()

	s.broadcastState("ai_scan_progress", snap)
}

func (s *Service) applyAIScanJobEventLocked(job *model.AIScanJob, ev model.AIScanStreamEvent) {
	if job == nil {
		return
	}
	job.UpdatedAt = FormatLocalTimestamp(time.Now())
	if ev.Phase != "" {
		job.Phase = ev.Phase
	}
	if ev.CurrentIndex > 0 {
		job.CurrentIndex = ev.CurrentIndex
	}
	if ev.TotalCandidates >= 0 && (ev.TotalCandidates > 0 || ev.Type == "completed") {
		job.TotalCandidates = ev.TotalCandidates
	}
	if ev.Message != "" {
		job.StatusLine = ev.Message
	}

	if ev.Preview != nil {
		job.Preview = cloneAIScanPreview(ev.Preview)
	} else if job.Preview != nil {
		if ev.TotalFilesFound > 0 {
			job.Preview.TotalFilesFound = ev.TotalFilesFound
		}
		if ev.SkippedBoundFiles > 0 {
			job.Preview.SkippedBoundFiles = ev.SkippedBoundFiles
		}
		if ev.SkippedSamples > 0 {
			job.Preview.SkippedSamples = ev.SkippedSamples
		}
		if ev.IdentifiedFiles > 0 {
			job.Preview.IdentifiedFiles = ev.IdentifiedFiles
		}
		if ev.IgnoredByAIFiles > 0 {
			job.Preview.IgnoredByAIFiles = ev.IgnoredByAIFiles
		}
	}

	switch ev.Type {
	case "file_discovered":
		if ev.CurrentRelPath != "" {
			job.CurrentRelPath = ev.CurrentRelPath
			job.CurrentSizeGB = 0
		}
	case "ai_calling":
		rel := ev.CurrentRelPath
		if rel == "" {
			rel = ev.CurrentFileName
		}
		job.CurrentRelPath = rel
		job.CurrentFilePath = ev.CurrentFilePath
		job.CurrentSizeGB = ev.CurrentSizeGB
		if rel != "" {
			key := ev.CurrentFilePath
			if key == "" {
				key = rel
			}
			job.Feed = upsertAIScanFeedEntry(job.Feed, model.AIScanFeedEntry{
				Key:     key,
				Index:   ev.CurrentIndex,
				RelPath: rel,
				SizeGB:  ev.CurrentSizeGB,
				Status:  "calling",
				Detail:  "正在调用 AI 模型识别...",
			})
		}
	case "file_identified":
		cand := ev.FileCandidate
		grp := ev.Group
		rel := ev.CurrentRelPath
		if cand != nil && cand.RelPath != "" {
			rel = cand.RelPath
		} else if rel == "" {
			rel = ev.CurrentFileName
		}
		if cand != nil && cand.FilePath != "" {
			job.LatestIdentifiedPath = cand.FilePath
		}
		if rel != "" {
			epTag := ""
			if grp != nil && grp.MediaType == "movie" {
				epTag = "电影"
			} else if cand != nil {
				epTag = fmt.Sprintf("S%02dE%02d", cand.SeasonNumber, cand.EpisodeNumber)
			}
			detail := "AI 识别完成"
			if grp != nil {
				if epTag != "" {
					detail = fmt.Sprintf("《%s》· %s", grp.Title, epTag)
				} else {
					detail = fmt.Sprintf("《%s》", grp.Title)
				}
			}
			key := ev.CurrentFilePath
			if cand != nil && cand.FilePath != "" {
				key = cand.FilePath
			}
			if key == "" {
				key = rel
			}
			sizeGB := ev.CurrentSizeGB
			if cand != nil && cand.SizeGB > 0 {
				sizeGB = cand.SizeGB
			}
			job.Feed = upsertAIScanFeedEntry(job.Feed, model.AIScanFeedEntry{
				Key:     key,
				Index:   ev.CurrentIndex,
				RelPath: rel,
				SizeGB:  sizeGB,
				Status:  "identified",
				Detail:  detail,
			})
		}
	case "group_updated":
		if ev.Group != nil && ev.CurrentRelPath != "" {
			g := ev.Group
			metaBadge := "已匹配元数据"
			if g.MatchedCatalogItem != nil {
				if g.MatchedCatalogItem.TmdbID > 0 {
					metaBadge = fmt.Sprintf("TMDB #%d", g.MatchedCatalogItem.TmdbID)
				} else if g.MatchedCatalogItem.DoubanID != "" {
					metaBadge = fmt.Sprintf("豆瓣 #%s", g.MatchedCatalogItem.DoubanID)
				}
			}
			job.StatusLine = fmt.Sprintf("《%s》%s", g.Title, metaBadge)
		}
	case "file_skipped_bound":
		rel := ev.CurrentRelPath
		if ev.FileCandidate != nil && ev.FileCandidate.RelPath != "" {
			rel = ev.FileCandidate.RelPath
		} else if rel == "" {
			rel = ev.CurrentFileName
		}
		if rel != "" {
			key := ev.CurrentFilePath
			if ev.FileCandidate != nil && ev.FileCandidate.FilePath != "" {
				key = ev.FileCandidate.FilePath
			}
			if key == "" {
				key = rel
			}
			sizeGB := ev.CurrentSizeGB
			if ev.FileCandidate != nil && ev.FileCandidate.SizeGB > 0 {
				sizeGB = ev.FileCandidate.SizeGB
			}
			detail := strings.TrimSpace(ev.Message)
			if detail == "" {
				detail = "库中已存在，自动跳过"
			}
			job.Feed = upsertAIScanFeedEntry(job.Feed, model.AIScanFeedEntry{
				Key:     key,
				Index:   ev.CurrentIndex,
				RelPath: rel,
				SizeGB:  sizeGB,
				Status:  "skipped",
				Detail:  detail,
			})
		}
	case "file_ignored":
		rel := ev.CurrentRelPath
		if ev.FileCandidate != nil && ev.FileCandidate.RelPath != "" {
			rel = ev.FileCandidate.RelPath
		} else if rel == "" {
			rel = ev.CurrentFileName
		}
		if rel != "" {
			key := ev.CurrentFilePath
			if ev.FileCandidate != nil && ev.FileCandidate.FilePath != "" {
				key = ev.FileCandidate.FilePath
			}
			if key == "" {
				key = rel
			}
			sizeGB := ev.CurrentSizeGB
			if ev.FileCandidate != nil && ev.FileCandidate.SizeGB > 0 {
				sizeGB = ev.FileCandidate.SizeGB
			}
			detail := "AI 过滤为花絮/无关视频"
			if ev.FileCandidate != nil && ev.FileCandidate.Reason != "" {
				detail = fmt.Sprintf("过滤花絮/特典（%s）", ev.FileCandidate.Reason)
			}
			job.Feed = upsertAIScanFeedEntry(job.Feed, model.AIScanFeedEntry{
				Key:     key,
				Index:   ev.CurrentIndex,
				RelPath: rel,
				SizeGB:  sizeGB,
				Status:  "ignored",
				Detail:  detail,
			})
		}
	case "file_failed":
		rel := ev.CurrentRelPath
		if rel == "" {
			rel = ev.CurrentFileName
		}
		if rel != "" {
			key := ev.CurrentFilePath
			if key == "" {
				key = rel
			}
			detail := ev.Error
			if detail == "" {
				detail = "AI 识别失败"
			}
			job.Feed = upsertAIScanFeedEntry(job.Feed, model.AIScanFeedEntry{
				Key:     key,
				Index:   ev.CurrentIndex,
				RelPath: rel,
				SizeGB:  ev.CurrentSizeGB,
				Status:  "failed",
				Detail:  detail,
			})
		}
	case "completed":
		job.CurrentFilePath = ""
		job.CurrentRelPath = ""
		job.CurrentSizeGB = 0
		job.Phase = "done"
		if ev.ApplyResult != nil {
			job.ApplyResult = cloneAIScanApplyResult(ev.ApplyResult)
		}
	}
}

func (s *Service) runTrackedAIScan(
	ctx context.Context,
	jobID string,
	req model.AIScanRequest,
	trigger string,
) (model.AIScanPreviewResult, *model.AIScanApplyResult, error) {
	var lastDiscoveryBroadcast time.Time
	var lastProgressBroadcast time.Time

	onEvent := func(ev model.AIScanStreamEvent) {
		var snap *model.AIScanJob
		shouldBroadcast := false

		s.aiScanMu.Lock()
		if s.aiScanJob != nil && s.aiScanJob.ID == jobID {
			s.applyAIScanJobEventLocked(s.aiScanJob, ev)
			now := time.Now()
			switch ev.Type {
			case "file_discovered":
				if lastDiscoveryBroadcast.IsZero() || now.Sub(lastDiscoveryBroadcast) >= 180*time.Millisecond {
					lastDiscoveryBroadcast = now
					shouldBroadcast = true
					snap = cloneAIScanJob(s.aiScanJob)
				}
			case "completed":
				// Final completed frame will be broadcast after finalizing job.Status below
			case "scan_started", "importing", "group_updated", "error":
				lastProgressBroadcast = now
				shouldBroadcast = true
				snap = cloneAIScanJob(s.aiScanJob)
			default:
				// For large libraries (>100 candidates), throttle high-frequency per-file SSE snapshots to avoid flooding clients
				if s.aiScanJob.TotalCandidates <= 100 || lastProgressBroadcast.IsZero() || now.Sub(lastProgressBroadcast) >= 250*time.Millisecond {
					lastProgressBroadcast = now
					shouldBroadcast = true
					snap = cloneAIScanJob(s.aiScanJob)
				}
			}
		}
		s.aiScanMu.Unlock()

		if shouldBroadcast && snap != nil {
			s.broadcastState("ai_scan_progress", snap)
		}
	}

	preview, applyRes, scanErr := s.ScanPathsWithAIStream(ctx, req, onEvent)

	s.aiScanMu.Lock()
	var finalSnap *model.AIScanJob
	if s.aiScanJob != nil && s.aiScanJob.ID == jobID {
		nowLabel := FormatLocalTimestamp(time.Now())
		s.aiScanJob.UpdatedAt = nowLabel
		s.aiScanJob.FinishedAt = nowLabel
		s.aiScanJob.CurrentFilePath = ""
		s.aiScanJob.CurrentRelPath = ""
		s.aiScanJob.CurrentSizeGB = 0
		if preview.ScanID != "" {
			s.aiScanJob.Preview = cloneAIScanPreview(&preview)
		}

		switch {
		case scanErr == nil:
			s.aiScanJob.Status = model.AIScanJobCompleted
			s.aiScanJob.Phase = "done"
			if applyRes != nil {
				s.aiScanJob.ApplyResult = cloneAIScanApplyResult(applyRes)
			}
			if req.AutoImport && applyRes != nil && (applyRes.CreatedSeriesCount > 0 || applyRes.BoundFilesCount > 0) {
				s.aiScanJob.StatusLine = fmt.Sprintf(
					"后台扫描并入库完成：新增 %d 部、关联 %d 部，共绑定 %d 个文件",
					applyRes.CreatedSeriesCount,
					applyRes.UpdatedSeriesCount,
					applyRes.BoundFilesCount,
				)
			} else if len(preview.Groups) > 0 {
				s.aiScanJob.StatusLine = fmt.Sprintf(
					"后台扫描完成：识别 %d 部影视、%d 个视频文件，等待确认入库",
					len(preview.Groups),
					preview.IdentifiedFiles,
				)
			} else {
				s.aiScanJob.StatusLine = fmt.Sprintf(
					"扫描完成（共发现 %d 个视频，跳过已入库 %d 个），暂无待识别的新增文件",
					preview.TotalFilesFound,
					preview.SkippedBoundFiles,
				)
			}
		case errors.Is(scanErr, context.Canceled) && s.aiScanStopID == jobID:
			s.aiScanJob.Status = model.AIScanJobStopped
			s.aiScanJob.Phase = "stopped"
			s.aiScanJob.Error = ""
			s.aiScanJob.StatusLine = "已手动停止扫描（已保留已识别的影视结果，可继续确认入库）"
		default:
			s.aiScanJob.Status = model.AIScanJobFailed
			s.aiScanJob.Phase = "done"
			cleanErr := trimValidationPrefix(scanErr.Error())
			s.aiScanJob.Error = cleanErr
			s.aiScanJob.StatusLine = "AI 扫描执行失败：" + cleanErr
		}

		s.aiScanCancel = nil
		finalSnap = cloneAIScanJob(s.aiScanJob)
	}
	s.aiScanMu.Unlock()

	if trigger == "background" && scanErr == nil {
		if !req.AutoImport {
			s.mu.Lock()
			if len(preview.Groups) > 0 {
				s.pushNotificationLocked(
					"import",
					"后台 AI 扫描完成（待确认入库）",
					fmt.Sprintf("后台扫描共识别 %d 部影视、%d 个视频文件，点击右下角进度卡片即可核对并导入媒体库", len(preview.Groups), preview.IdentifiedFiles),
					"",
				)
			} else {
				s.pushNotificationLocked(
					"import",
					"后台 AI 扫描完成",
					fmt.Sprintf("巡检完成（共发现 %d 个本地视频，跳过已入库 %d 个），暂无待识别的新增影视", preview.TotalFilesFound, preview.SkippedBoundFiles),
					"",
				)
			}
			_ = s.persistLocked()
			s.mu.Unlock()
			s.broadcastState("workspace_updated", map[string]any{"aiBackgroundScanCompleted": true})
		} else if applyRes == nil || (applyRes.BoundFilesCount == 0 && applyRes.CreatedSeriesCount == 0) {
			s.mu.Lock()
			s.pushNotificationLocked(
				"import",
				"后台 AI 扫描完成",
				fmt.Sprintf("巡检完成（共发现 %d 个本地视频，跳过已入库 %d 个），暂无待入库的新增影视", preview.TotalFilesFound, preview.SkippedBoundFiles),
				"",
			)
			_ = s.persistLocked()
			s.mu.Unlock()
			s.broadcastState("workspace_updated", map[string]any{"aiBackgroundScanCompleted": true})
		}
	}

	if finalSnap != nil {
		s.broadcastState("ai_scan_progress", finalSnap)
	}
	return preview, applyRes, scanErr
}

func (s *Service) runScheduledAIScanTask(taskID string) (string, error) {
	s.setScheduledTaskRunning(taskID, true)
	defer s.setScheduledTaskRunning(taskID, false)

	var result string
	aiCfg := s.getAIConfigSnapshot()
	if err := ai.ValidateConfig(aiCfg, true); err != nil {
		result = "AI 智能扫描未启用或配置不完整，请先前往「系统设置 → AI 智能扫描」配置并启用"
	} else {
		req := model.AIScanRequest{
			Recursive:     true,
			SkipBound:     true,
			SkipSamples:   true,
			MatchMetadata: true,
			AutoImport:    true,
		}
		prep, prepErr := s.prepareAIScanInputs(req)
		if prepErr != nil {
			result = fmt.Sprintf("AI 扫描执行异常：%s", trimValidationPrefix(prepErr.Error()))
		} else {
			nowLabel := FormatLocalTimestamp(time.Now())
			jobID := security.GenerateID("aiscanjob")
			scanCtx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
			doneCh := make(chan struct{})

			s.aiScanMu.Lock()
			if s.aiScanJob != nil && s.aiScanJob.Status == model.AIScanJobRunning {
				s.aiScanMu.Unlock()
				cancel()
				result = "跳过本轮自动扫描：已有后台 AI 扫描任务正在运行中"
			} else {
				s.aiScanJob = newInitialAIScanJob(jobID, req, prep, "scheduled", nowLabel)
				s.aiScanCancel = cancel
				s.aiScanStopID = ""
				s.aiScanDoneCh = doneCh
				initSnap := cloneAIScanJob(s.aiScanJob)
				s.aiScanMu.Unlock()

				s.broadcastState("ai_scan_progress", initSnap)
				preview, applyRes, scanErr := func() (model.AIScanPreviewResult, *model.AIScanApplyResult, error) {
					defer close(doneCh)
					defer cancel()
					return s.runTrackedAIScan(scanCtx, jobID, req, "scheduled")
				}()

				if scanErr != nil {
					if errors.Is(scanErr, context.Canceled) {
						result = fmt.Sprintf("已手动停止 AI 扫描（保留 %d 部已识别影视）", len(preview.Groups))
					} else {
						result = fmt.Sprintf("AI 扫描执行异常：%s", trimValidationPrefix(scanErr.Error()))
					}
				} else if applyRes != nil && (applyRes.CreatedSeriesCount > 0 || applyRes.BoundFilesCount > 0) {
					result = fmt.Sprintf("AI 扫描 %d 个新文件：识别 %d 部影视，新增 %d 部、关联 %d 部，成功绑定入库 %d 集",
						preview.IdentifiedFiles, len(preview.Groups), applyRes.CreatedSeriesCount, applyRes.UpdatedSeriesCount, applyRes.BoundFilesCount)
				} else {
					result = fmt.Sprintf("AI 巡检完成（共发现 %d 个本地视频，跳过已入库 %d 个），暂无待导入的新增影视",
						preview.TotalFilesFound, preview.SkippedBoundFiles)
				}
			}
		}
	}

	finNow := time.Now()
	nowLabel := FormatLocalTimestamp(finNow)
	s.mu.Lock()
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
	s.mu.Unlock()
	s.recordScheduledTaskRun(taskID, finNow)
	s.broadcastState("workspace_updated", map[string]any{"task": taskID, "result": result})
	return result, nil
}
