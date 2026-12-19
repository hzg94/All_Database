package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"jumai/internal/ai"
	"jumai/internal/indexer"
	"jumai/internal/model"
	"jumai/internal/store"
)

func severitySortRank(sev string) int {
	switch sev {
	case "error":
		return 0
	case "warning":
		return 1
	default:
		return 2
	}
}

// ComputeHealthChecks evaluates workspace health checks without a store path override.
func ComputeHealthChecks(ws model.WorkspaceSnapshot) []model.HealthCheckItem {
	return ComputeHealthChecksWithStore(ws, "")
}

// ComputeHealthChecksWithStore synthesizes real-time probe telemetry and configuration diagnostics
// across indexers, download clients, root folders, metadata providers, AI scanner, download queue, and database storage.
func ComputeHealthChecksWithStore(ws model.WorkspaceSnapshot, dbPath string) []model.HealthCheckItem {
	checks := make([]model.HealthCheckItem, 0, 12)

	// 1. Indexers
	enabledIndexers := 0
	enabledOnlineIndexers := 0
	onlineProbedIndexers := 0
	totalOnlineLatency := 0
	latestIndexerCheck := ""

	for _, idx := range ws.Indexers {
		isEnabled := idx.EnableRss || idx.EnableAutomaticSearch || idx.EnableInteractiveSearch
		if isEnabled {
			enabledIndexers++
			if idx.Status == "online" {
				enabledOnlineIndexers++
			}
		}
		if idx.Status == "online" && idx.LastCheckedAt != "" {
			onlineProbedIndexers++
			totalOnlineLatency += idx.LatencyMs
			if idx.LastCheckedAt > latestIndexerCheck {
				latestIndexerCheck = idx.LastCheckedAt
			}
		}
	}

	if enabledIndexers == 0 {
		checks = append(checks, model.HealthCheckItem{
			ID:       "hc-no-indexer",
			Source:   "索引器",
			Severity: "error",
			Message:  "当前没有启用任何可用索引器，RSS 订阅与自动检索将无法工作",
			Action:   "settings:indexers",
		})
	}

	for _, idx := range ws.Indexers {
		isEnabled := idx.EnableRss || idx.EnableAutomaticSearch || idx.EnableInteractiveSearch
		switch idx.Status {
		case "offline":
			sev := "warning"
			if isEnabled && enabledOnlineIndexers == 0 {
				sev = "error"
			}
			msg := fmt.Sprintf("索引器「%s」真实握手失败（离线），请检查网络连通性或配置 HTTP/SOCKS5 代理", idx.Name)
			if detail := strings.TrimSpace(idx.LastMessage); detail != "" {
				msg = fmt.Sprintf("索引器「%s」实时连通探测失败：%s", idx.Name, detail)
			}
			checks = append(checks, model.HealthCheckItem{
				ID:         "hc-idx-" + idx.ID,
				Source:     "索引器",
				Target:     idx.Name,
				Severity:   sev,
				Message:    msg,
				Action:     "settings:indexers",
				LatencyMs:  idx.LatencyMs,
				CheckedAt:  idx.LastCheckedAt,
				LiveProbed: idx.LastCheckedAt != "",
			})
		case "unverified", "warning", "":
			msg := fmt.Sprintf("索引器「%s」尚未执行真实连通性验证或存在响应告警", idx.Name)
			if idx.Status == "warning" && strings.TrimSpace(idx.LastMessage) != "" {
				msg = fmt.Sprintf("索引器「%s」响应告警：%s", idx.Name, strings.TrimSpace(idx.LastMessage))
			}
			checks = append(checks, model.HealthCheckItem{
				ID:         "hc-idx-" + idx.ID,
				Source:     "索引器",
				Target:     idx.Name,
				Severity:   "warning",
				Message:    msg,
				Action:     "settings:indexers",
				LatencyMs:  idx.LatencyMs,
				CheckedAt:  idx.LastCheckedAt,
				LiveProbed: idx.LastCheckedAt != "",
			})
		}
	}

	if onlineProbedIndexers > 0 {
		avgMs := totalOnlineLatency / onlineProbedIndexers
		checks = append(checks, model.HealthCheckItem{
			ID:         "hc-idx-online",
			Source:     "索引器",
			Target:     fmt.Sprintf("%d/%d 在线", onlineProbedIndexers, len(ws.Indexers)),
			Severity:   "ok",
			Message:    fmt.Sprintf("%d 个索引器实时 HTTP 握手在线（平均延迟 %d ms）", onlineProbedIndexers, avgMs),
			LatencyMs:  avgMs,
			CheckedAt:  latestIndexerCheck,
			LiveProbed: true,
		})
	}

	// 2. Download Clients & LocalPath Mappings
	enabledClients := 0
	onlineClients := 0
	offlineClients := 0
	for _, c := range ws.DownloadClients {
		if !c.Enabled {
			continue
		}
		enabledClients++
		switch c.Status {
		case "online":
			onlineClients++
		case "offline", "warning":
			offlineClients++
		}
	}

	if len(ws.DownloadClients) == 0 {
		checks = append(checks, model.HealthCheckItem{
			ID:       "hc-no-client",
			Source:   "下载客户端",
			Severity: "error",
			Message:  "尚未配置任何下载器，无法创建下载任务；请前往「下载客户端」添加并启用可用节点",
			Action:   "settings:clients",
		})
	} else if enabledClients == 0 {
		checks = append(checks, model.HealthCheckItem{
			ID:       "hc-no-client",
			Source:   "下载客户端",
			Severity: "error",
			Message:  "所有下载客户端均已停用，无法创建下载任务；请至少启用一个下载器",
			Action:   "settings:clients",
		})
	} else {
		if onlineClients == 0 && offlineClients == enabledClients {
			checks = append(checks, model.HealthCheckItem{
				ID:       "hc-client-offline",
				Source:   "下载客户端",
				Severity: "error",
				Message:  "所有已启用的下载客户端均连接失败（离线），无法创建下载任务",
				Action:   "settings:clients",
			})
		}

		for _, c := range ws.DownloadClients {
			if !c.Enabled {
				continue
			}
			switch c.Status {
			case "offline", "warning":
				sev := "warning"
				if onlineClients == 0 {
					sev = "error"
				}
				detail := strings.TrimSpace(c.LastMessage)
				if detail == "" {
					detail = "RPC 握手失败（离线）"
				}
				checks = append(checks, model.HealthCheckItem{
					ID:         "hc-dc-" + c.ID,
					Source:     "下载客户端",
					Target:     c.Name,
					Severity:   sev,
					Message:    fmt.Sprintf("下载器「%s」(%s) 实时连通失败：%s", c.Name, c.Implementation, detail),
					Action:     "settings:clients",
					LatencyMs:  c.LatencyMs,
					CheckedAt:  c.LastCheckedAt,
					LiveProbed: c.LastCheckedAt != "",
				})
			case "online":
				if c.LastCheckedAt != "" {
					verLabel := strings.TrimSpace(c.ServerVersion)
					if verLabel == "" {
						verLabel = c.Implementation
					}
					checks = append(checks, model.HealthCheckItem{
						ID:         "hc-dc-ok-" + c.ID,
						Source:     "下载客户端",
						Target:     c.Name,
						Severity:   "ok",
						Message:    fmt.Sprintf("下载器「%s」(%s) RPC 实时握手在线", c.Name, verLabel),
						LatencyMs:  c.LatencyMs,
						CheckedAt:  c.LastCheckedAt,
						LiveProbed: true,
					})
				}
			default:
				checks = append(checks, model.HealthCheckItem{
					ID:       "hc-client-unverified-" + c.ID,
					Source:   "下载客户端",
					Target:   c.Name,
					Severity: "warning",
					Message:  fmt.Sprintf("已启用的下载器「%s」尚未执行实时 RPC 连通验证，建议执行巡检或测试连接", c.Name),
					Action:   "settings:clients",
				})
			}

			if localMap := strings.TrimSpace(c.LocalPath); localMap != "" {
				cleanLocal := filepath.Clean(localMap)
				if info, err := os.Stat(cleanLocal); err != nil || !info.IsDir() {
					checks = append(checks, model.HealthCheckItem{
						ID:       "hc-dc-path-" + c.ID,
						Source:   "路径映射",
						Target:   c.Name,
						Severity: "warning",
						Message:  fmt.Sprintf("下载器「%s」配置的本地映射路径 %s 不存在或不可访问，下载完成后可能无法自动归档", c.Name, cleanLocal),
						Action:   "settings:clients",
					})
				}
			}
		}
	}

	// 3. Storage Root Folders & Disk Thresholds
	if len(ws.RootFolders) == 0 {
		checks = append(checks, model.HealthCheckItem{
			ID:       "hc-no-root-folder",
			Source:   "存储路径",
			Severity: "warning",
			Message:  "尚未配置媒体库存储路径，请前往「媒体命名与存储」通过文件管理器添加路径",
			Action:   "settings:naming",
		})
	} else {
		healthyRoots := 0
		healthyFreeGB := 0.0
		latestRootCheck := ""

		for _, rf := range ws.RootFolders {
			if !rf.IsSimulated && !rf.Accessible {
				detail := strings.TrimSpace(rf.LastMessage)
				msg := fmt.Sprintf("媒体库存储根目录 %s 不存在或已断开挂载，无法读写媒体文件", rf.Path)
				if detail != "" {
					msg = fmt.Sprintf("媒体库存储根目录 %s 不可访问：%s", rf.Path, detail)
				}
				checks = append(checks, model.HealthCheckItem{
					ID:         "hc-rf-offline-" + rf.ID,
					Source:     "存储路径",
					Target:     rf.Path,
					Severity:   "error",
					Message:    msg,
					Action:     "settings:naming",
					CheckedAt:  rf.LastCheckedAt,
					LiveProbed: rf.LastCheckedAt != "",
				})
				continue
			}

			hasRootWarning := false
			if !rf.IsSimulated && rf.Accessible && !rf.Writable && rf.LastCheckedAt != "" {
				hasRootWarning = true
				checks = append(checks, model.HealthCheckItem{
					ID:         "hc-rf-readonly-" + rf.ID,
					Source:     "存储权限",
					Target:     rf.Path,
					Severity:   "warning",
					Message:    fmt.Sprintf("媒体库根目录 %s 当前为只读权限，无法硬链接或写入重命名媒体文件", rf.Path),
					Action:     "settings:naming",
					CheckedAt:  rf.LastCheckedAt,
					LiveProbed: true,
				})
			}

			if rf.TotalSpaceGB > 0 {
				freeRatio := rf.FreeSpaceGB / rf.TotalSpaceGB
				if rf.FreeSpaceGB < 10 || (rf.FreeSpaceGB < 20 && freeRatio < 0.05) || freeRatio < 0.03 {
					hasRootWarning = true
					checks = append(checks, model.HealthCheckItem{
						ID:         "hc-disk-" + rf.ID,
						Source:     "存储空间",
						Target:     rf.Path,
						Severity:   "error",
						Message:    fmt.Sprintf("根目录 %s 剩余空间严重不足 (仅剩 %.1f GB)", rf.Path, rf.FreeSpaceGB),
						Action:     "settings:naming",
						CheckedAt:  rf.LastCheckedAt,
						LiveProbed: !rf.IsSimulated && rf.LastCheckedAt != "",
					})
				} else if rf.FreeSpaceGB < 25 || (rf.FreeSpaceGB < 100 && freeRatio < 0.10) || freeRatio < 0.08 {
					hasRootWarning = true
					checks = append(checks, model.HealthCheckItem{
						ID:         "hc-disk-" + rf.ID,
						Source:     "存储空间",
						Target:     rf.Path,
						Severity:   "warning",
						Message:    fmt.Sprintf("根目录 %s 剩余空间偏低 (仅剩 %.1f GB)", rf.Path, rf.FreeSpaceGB),
						Action:     "settings:naming",
						CheckedAt:  rf.LastCheckedAt,
						LiveProbed: !rf.IsSimulated && rf.LastCheckedAt != "",
					})
				}
			}

			if !hasRootWarning && rf.Accessible && rf.LastCheckedAt != "" {
				healthyRoots++
				healthyFreeGB += rf.FreeSpaceGB
				if rf.LastCheckedAt > latestRootCheck {
					latestRootCheck = rf.LastCheckedAt
				}
			}
		}

		if healthyRoots > 0 {
			checks = append(checks, model.HealthCheckItem{
				ID:         "hc-rf-ok",
				Source:     "存储路径",
				Target:     fmt.Sprintf("%d 个挂载目录", healthyRoots),
				Severity:   "ok",
				Message:    fmt.Sprintf("%d 个媒体库根目录读写与容量正常（合计可用 %.1f GB）", healthyRoots, healthyFreeGB),
				CheckedAt:  latestRootCheck,
				LiveProbed: true,
			})
		}
	}

	// 4. Metadata Providers (TMDB, Douban, OMDb, Bangumi, AniList, MangaDex)
	meta := store.NormalizeMetadataConfig(ws.Metadata)
	anyMetaEnabled := meta.TmdbEnabled || meta.DoubanEnabled || meta.OmdbEnabled || meta.BangumiEnabled || meta.AniListEnabled || meta.MangaDexEnabled
	if !anyMetaEnabled {
		checks = append(checks, model.HealthCheckItem{
			ID:       "hc-meta-disabled",
			Source:   "影视元数据",
			Severity: "warning",
			Message:  "所有影视与漫画元数据源均已停用，新增作品将无法自动获取海报与排期",
			Action:   "settings:metadata",
		})
	} else {
		addMetaCheck := func(id, target, label, status, lastMsg string, latencyMs int, checkedAt string) {
			switch status {
			case "offline":
				detail := strings.TrimSpace(lastMsg)
				if detail == "" {
					detail = "接口无法连接或响应异常"
				}
				checks = append(checks, model.HealthCheckItem{
					ID:         id,
					Source:     "元数据",
					Target:     target,
					Severity:   "warning",
					Message:    fmt.Sprintf("%s接口实时连通失败：%s", label, detail),
					Action:     "settings:metadata",
					LatencyMs:  latencyMs,
					CheckedAt:  checkedAt,
					LiveProbed: checkedAt != "",
				})
			case "online":
				msg := strings.TrimSpace(lastMsg)
				if msg == "" {
					msg = label + "接口实时连通正常"
				}
				checks = append(checks, model.HealthCheckItem{
					ID:         id + "-ok",
					Source:     "元数据",
					Target:     target,
					Severity:   "ok",
					Message:    msg,
					LatencyMs:  latencyMs,
					CheckedAt:  checkedAt,
					LiveProbed: true,
				})
			}
		}
		if meta.TmdbEnabled {
			if strings.TrimSpace(meta.TmdbAPIKey) == "" {
				if meta.PreferSource == model.MetadataSourceTMDB {
					checks = append(checks, model.HealthCheckItem{
						ID:       "hc-meta-tmdb-nokey",
						Source:   "影视元数据",
						Target:   "TMDB",
						Severity: "warning",
						Message:  "首选元数据源已设为 TMDB，但尚未填写 TMDB API Key 或 Read Access Token",
						Action:   "settings:metadata",
					})
				}
			} else {
				addMetaCheck("hc-meta-tmdb", "TMDB", "TMDB 元数据", meta.TmdbStatus, meta.TmdbLastMessage, meta.TmdbLatencyMs, meta.TmdbLastCheckedAt)
			}
		}
		if meta.DoubanEnabled {
			addMetaCheck("hc-meta-douban", "豆瓣影视", "豆瓣影视元数据", meta.DoubanStatus, meta.DoubanLastMessage, meta.DoubanLatencyMs, meta.DoubanLastCheckedAt)
		}
		if meta.OmdbEnabled && strings.TrimSpace(meta.OmdbAPIKey) != "" {
			addMetaCheck("hc-meta-omdb", "OMDb", "OMDb 电影评分", meta.OmdbStatus, meta.OmdbLastMessage, meta.OmdbLatencyMs, meta.OmdbLastCheckedAt)
		}
		if meta.BangumiEnabled {
			addMetaCheck("hc-meta-bangumi", "Bangumi", "Bangumi 漫画元数据", meta.BangumiStatus, meta.BangumiLastMessage, meta.BangumiLatencyMs, meta.BangumiLastCheckedAt)
		}
		if meta.AniListEnabled {
			addMetaCheck("hc-meta-anilist", "AniList", "AniList 漫画元数据", meta.AniListStatus, meta.AniListLastMessage, meta.AniListLatencyMs, meta.AniListLastCheckedAt)
		}
		if meta.MangaDexEnabled {
			addMetaCheck("hc-meta-mangadex", "MangaDex", "MangaDex 漫画元数据", meta.MangaDexStatus, meta.MangaDexLastMessage, meta.MangaDexLatencyMs, meta.MangaDexLastCheckedAt)
		}
	}

	// 5. AI Recognition Service (when enabled)
	if ws.AI.Enabled {
		normAI := store.NormalizeAIConfig(ws.AI)
		normAI.Enabled = true
		normAI.APIKey = strings.TrimSpace(ws.AI.APIKey)
		targetLabel := fmt.Sprintf("%s · %s", normAI.Provider, normAI.Model)

		if vErr := ai.ValidateConfig(normAI, true); vErr != nil {
			checks = append(checks, model.HealthCheckItem{
				ID:       "hc-ai-config",
				Source:   "AI 智能扫描",
				Target:   targetLabel,
				Severity: "warning",
				Message:  vErr.Error(),
				Action:   "settings:ai",
			})
		} else {
			switch ws.AI.Status {
			case "offline":
				detail := strings.TrimSpace(ws.AI.LastMessage)
				if detail == "" {
					detail = "AI 接口请求失败"
				}
				checks = append(checks, model.HealthCheckItem{
					ID:         "hc-ai-offline",
					Source:     "AI 智能扫描",
					Target:     targetLabel,
					Severity:   "warning",
					Message:    fmt.Sprintf("AI 模型 [%s] 实时连通探测失败：%s", normAI.Model, detail),
					Action:     "settings:ai",
					LatencyMs:  ws.AI.LatencyMs,
					CheckedAt:  ws.AI.LastCheckedAt,
					LiveProbed: ws.AI.LastCheckedAt != "",
				})
			case "online":
				msg := strings.TrimSpace(ws.AI.LastMessage)
				if msg == "" {
					msg = fmt.Sprintf("AI 模型 [%s] 实时连通正常", normAI.Model)
				}
				checks = append(checks, model.HealthCheckItem{
					ID:         "hc-ai-ok",
					Source:     "AI 智能扫描",
					Target:     targetLabel,
					Severity:   "ok",
					Message:    msg,
					LatencyMs:  ws.AI.LatencyMs,
					CheckedAt:  ws.AI.LastCheckedAt,
					LiveProbed: true,
				})
			}
		}
	}

	// 6. Active Download Queue Failures & Import Blockers
	for _, q := range ws.Queue {
		if q.Status == "failed" {
			msg := fmt.Sprintf("《%s》%s 下载任务异常，等待重试或拉黑重抓", q.SeriesTitle, FormatEpisodeCode(q.SeasonNumber, q.EpisodeNumber))
			if q.ErrorMessage != "" {
				msg = fmt.Sprintf("《%s》%s：%s", q.SeriesTitle, FormatEpisodeCode(q.SeasonNumber, q.EpisodeNumber), q.ErrorMessage)
			}
			checks = append(checks, model.HealthCheckItem{
				ID:       "hc-q-" + q.ID,
				Source:   "下载队列",
				Target:   q.DownloadClient,
				Severity: "warning",
				Message:  msg,
				Action:   "activity:queue",
			})
		} else if q.Status == "completed" && q.ErrorMessage != "" {
			checks = append(checks, model.HealthCheckItem{
				ID:       "hc-q-imp-" + q.ID,
				Source:   "下载入库",
				Target:   q.DownloadClient,
				Severity: "warning",
				Message:  fmt.Sprintf("《%s》%s 已下载完成但自动归档受阻：%s", q.SeriesTitle, FormatEpisodeCode(q.SeasonNumber, q.EpisodeNumber), q.ErrorMessage),
				Action:   "settings:clients",
			})
		}
	}

	// 7. Database File Directory Health
	if trimmedDB := strings.TrimSpace(dbPath); trimmedDB != "" {
		dbDir := filepath.Dir(filepath.Clean(trimmedDB))
		if info, err := os.Stat(dbDir); err != nil || !info.IsDir() || !isPathWritable(dbDir) {
			checks = append(checks, model.HealthCheckItem{
				ID:       "hc-db-unwritable",
				Source:   "数据库存储",
				Target:   trimmedDB,
				Severity: "error",
				Message:  fmt.Sprintf("数据库所在目录 %s 不可访问或无写入权限，状态持久化将失败", dbDir),
				Action:   "settings:system",
			})
		}
	}

	sort.SliceStable(checks, func(i, j int) bool {
		return severitySortRank(checks[i].Severity) < severitySortRank(checks[j].Severity)
	})

	if len(checks) == 0 {
		checks = append(checks, model.HealthCheckItem{
			ID:       "hc-all-ok",
			Source:   "系统巡检",
			Severity: "ok",
			Message:  "所有索引器、下载客户端与媒体库存储根目录均运行正常",
		})
	}
	return checks
}

// RunHealthCheckLive executes an immediate real-time concurrent connectivity probe across all configured components.
func (s *Service) RunHealthCheckLive(ctx context.Context) (model.HealthCheckReport, error) {
	return s.RunHealthCheckWithOptions(ctx, false)
}

// RunHealthCheckWithOptions executes real-time concurrent connectivity probes across all configured indexers,
// enabled download clients (plus live queue RPC sync), mounted root folders, enabled metadata providers (TMDB & Douban),
// enabled AI recognition model, and SQLite database storage, persisting updated statuses and returning a structured report.
// When background is true, it yields gracefully if a manual health check is already running and deduplicates unchanged unread alerts.
func (s *Service) RunHealthCheckWithOptions(ctx context.Context, background bool) (model.HealthCheckReport, error) {
	if background {
		if !s.healthCheckMu.TryLock() {
			return model.HealthCheckReport{}, nil
		}
	} else {
		s.healthCheckMu.Lock()
	}
	defer s.healthCheckMu.Unlock()

	if ctx == nil {
		ctx = context.Background()
	}
	start := time.Now()
	s.setScheduledTaskRunning("task-health-check", true)
	defer s.setScheduledTaskRunning("task-health-check", false)

	// Snapshot current configurations without holding s.mu during live network & disk I/O
	s.mu.RLock()
	indexersSnap := make([]model.Indexer, len(s.state.Workspace.Indexers))
	copy(indexersSnap, s.state.Workspace.Indexers)

	clientsSnap := make([]model.DownloadClient, len(s.state.Workspace.DownloadClients))
	copy(clientsSnap, s.state.Workspace.DownloadClients)

	rootsSnap := make([]model.RootFolder, len(s.state.Workspace.RootFolders))
	copy(rootsSnap, s.state.Workspace.RootFolders)

	seriesSnap := make([]model.Series, len(s.state.Workspace.Series))
	copy(seriesSnap, s.state.Workspace.Series)

	metaSnap := store.NormalizeMetadataConfig(s.state.Workspace.Metadata)
	metaRawKey := strings.TrimSpace(s.state.Workspace.Metadata.TmdbAPIKey)
	if metaRawKey != "" {
		metaSnap.TmdbAPIKey = metaRawKey
	}

	rawAI := s.state.Workspace.AI
	aiSnap := store.NormalizeAIConfig(rawAI)
	aiSnap.Enabled = rawAI.Enabled
	aiSnap.APIKey = strings.TrimSpace(rawAI.APIKey)
	hasQueue := len(s.state.Workspace.Queue) > 0
	s.mu.RUnlock()

	type idxProbeResult struct {
		target model.Indexer
		ok     bool
		ms     int
		detail string
	}
	type dcProbeResult struct {
		target  model.DownloadClient
		probed  bool
		ok      bool
		ms      int
		version string
		detail  string
	}
	type metaProbeResult struct {
		probed bool
		ok     bool
		ms     int
		detail string
	}

	idxOutcomes := make([]idxProbeResult, len(indexersSnap))
	dcOutcomes := make([]dcProbeResult, len(clientsSnap))
	probedRoots := make([]model.RootFolder, len(rootsSnap))
	var tmdbRes, doubanRes, omdbRes, bangumiRes, anilistRes, mangadexRes, aiRes metaProbeResult

	var wg sync.WaitGroup

	// 1. Concurrent Real-Time Indexer HTTP Handshakes (bounded concurrency of 8)
	if len(indexersSnap) > 0 {
		idxSem := make(chan struct{}, 8)
		for i, rawIdx := range indexersSnap {
			wg.Add(1)
			go func(slot int, target model.Indexer) {
				defer wg.Done()
				idxSem <- struct{}{}
				defer func() { <-idxSem }()

				norm := NormalizeIndexer(target)
				pCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
				ok, ms, detail, _, _ := indexer.TestConnection(pCtx, norm)
				cancel()
				idxOutcomes[slot] = idxProbeResult{
					target: norm,
					ok:     ok,
					ms:     ms,
					detail: detail,
				}
			}(i, rawIdx)
		}
	}

	// 2. Concurrent Real-Time Download Client Native RPC Handshakes
	hasEnabledClient := false
	for i, rawDC := range clientsSnap {
		normDC := NormalizeDownloadClient(rawDC)
		if !normDC.Enabled {
			dcOutcomes[i] = dcProbeResult{target: normDC, probed: false}
			continue
		}
		hasEnabledClient = true
		wg.Add(1)
		go func(slot int, target model.DownloadClient) {
			defer wg.Done()
			pCtx, cancel := context.WithTimeout(ctx, 6500*time.Millisecond)
			ok, ms, ver, detail := ProbeDownloadClientLive(pCtx, target)
			cancel()
			dcOutcomes[slot] = dcProbeResult{
				target:  target,
				probed:  true,
				ok:      ok,
				ms:      ms,
				version: ver,
				detail:  detail,
			}
		}(i, normDC)
	}

	// 3. Physical Filesystem & Statfs Probes on Mounted Root Folders
	for i, rf := range rootsSnap {
		wg.Add(1)
		go func(slot int, target model.RootFolder) {
			defer wg.Done()
			probedRoots[slot] = ProbeRootFolder(target, seriesSnap)
		}(i, rf)
	}

	// 4. Real-Time Metadata Connectivity Probes (TMDB, Douban, OMDb, Bangumi, AniList, MangaDex)
	runMetaProbe := func(dst *metaProbeResult, fn func(context.Context, model.MetadataConfig) (bool, int, string)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			pCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			ok, ms, detail := fn(pCtx, metaSnap)
			cancel()
			*dst = metaProbeResult{
				probed: true,
				ok:     ok,
				ms:     ms,
				detail: detail,
			}
		}()
	}
	if metaSnap.TmdbEnabled && strings.TrimSpace(metaSnap.TmdbAPIKey) != "" {
		runMetaProbe(&tmdbRes, s.meta.TestTMDB)
	}
	if metaSnap.DoubanEnabled {
		runMetaProbe(&doubanRes, s.meta.TestDouban)
	}
	if metaSnap.OmdbEnabled && strings.TrimSpace(metaSnap.OmdbAPIKey) != "" {
		runMetaProbe(&omdbRes, s.meta.TestOMDb)
	}
	if metaSnap.BangumiEnabled {
		runMetaProbe(&bangumiRes, s.meta.TestBangumi)
	}
	if metaSnap.AniListEnabled {
		runMetaProbe(&anilistRes, s.meta.TestAniList)
	}
	if metaSnap.MangaDexEnabled {
		runMetaProbe(&mangadexRes, s.meta.TestMangaDex)
	}

	// 5. Real-Time AI Model Connectivity Probe (when AI scanner is enabled)
	if aiSnap.Enabled {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if vErr := ai.ValidateConfig(aiSnap, true); vErr != nil {
				aiRes = metaProbeResult{
					probed: true,
					ok:     false,
					ms:     0,
					detail: vErr.Error(),
				}
				return
			}
			pCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
			ok, ms, detail := s.ai.TestConnection(pCtx, aiSnap)
			cancel()
			aiRes = metaProbeResult{
				probed: true,
				ok:     ok,
				ms:     ms,
				detail: detail,
			}
		}()
	}

	wg.Wait()

	// Sync active download queue tasks over real RPC if queue has items and at least one client is enabled
	if hasQueue && hasEnabledClient {
		_, _, _ = s.syncDownloadQueueInternal(false)
	}

	nowLabel := FormatLocalTimestamp(time.Now())
	probes := make([]model.HealthCheckComponentProbe, 0, len(idxOutcomes)+len(dcOutcomes)+len(probedRoots)+4)
	totalProbed := 0
	onlineCount := 0
	offlineCount := 0

	recordProbe := func(p model.HealthCheckComponentProbe) {
		probes = append(probes, p)
		if p.Status == "skipped" {
			return
		}
		totalProbed++
		if p.OK {
			onlineCount++
		} else {
			offlineCount++
		}
	}

	for _, out := range idxOutcomes {
		st := "offline"
		if out.ok {
			st = "online"
		}
		recordProbe(model.HealthCheckComponentProbe{
			Category:  "indexer",
			ID:        out.target.ID,
			Name:      out.target.Name,
			OK:        out.ok,
			Status:    st,
			LatencyMs: out.ms,
			Detail:    out.detail,
			CheckedAt: nowLabel,
		})
	}

	for _, out := range dcOutcomes {
		if !out.probed {
			recordProbe(model.HealthCheckComponentProbe{
				Category:  "download_client",
				ID:        out.target.ID,
				Name:      out.target.Name,
				OK:        false,
				Status:    "skipped",
				Detail:    "客户端当前已停用，跳过 RPC 探测",
				CheckedAt: nowLabel,
			})
			continue
		}
		st := "offline"
		if out.ok {
			st = "online"
		}
		recordProbe(model.HealthCheckComponentProbe{
			Category:  "download_client",
			ID:        out.target.ID,
			Name:      out.target.Name,
			OK:        out.ok,
			Status:    st,
			LatencyMs: out.ms,
			Detail:    out.detail,
			CheckedAt: nowLabel,
		})
	}

	for _, rf := range probedRoots {
		ok := rf.Accessible && (rf.IsSimulated || rf.Writable)
		st := "online"
		if !rf.Accessible {
			st = "offline"
		} else if !rf.IsSimulated && !rf.Writable {
			st = "warning"
		}
		recordProbe(model.HealthCheckComponentProbe{
			Category:  "root_folder",
			ID:        rf.ID,
			Name:      rf.Path,
			OK:        ok,
			Status:    st,
			Detail:    rf.LastMessage,
			CheckedAt: nowLabel,
		})
	}

	recordMetaProbe := func(r metaProbeResult, id, name string) {
		if !r.probed {
			return
		}
		st := "offline"
		if r.ok {
			st = "online"
		}
		recordProbe(model.HealthCheckComponentProbe{
			Category:  "metadata",
			ID:        id,
			Name:      name,
			OK:        r.ok,
			Status:    st,
			LatencyMs: r.ms,
			Detail:    r.detail,
			CheckedAt: nowLabel,
		})
	}
	recordMetaProbe(tmdbRes, "meta-tmdb", "TMDB API")
	recordMetaProbe(doubanRes, "meta-douban", "豆瓣影视 API")
	recordMetaProbe(omdbRes, "meta-omdb", "OMDb API")
	recordMetaProbe(bangumiRes, "meta-bangumi", "Bangumi API")
	recordMetaProbe(anilistRes, "meta-anilist", "AniList GraphQL")
	recordMetaProbe(mangadexRes, "meta-mangadex", "MangaDex API")

	if aiRes.probed {
		st := "offline"
		if aiRes.ok {
			st = "online"
		}
		recordProbe(model.HealthCheckComponentProbe{
			Category:  "ai",
			ID:        "ai-" + string(aiSnap.Provider),
			Name:      fmt.Sprintf("AI (%s · %s)", aiSnap.Provider, aiSnap.Model),
			OK:        aiRes.ok,
			Status:    st,
			LatencyMs: aiRes.ms,
			Detail:    aiRes.detail,
			CheckedAt: nowLabel,
		})
	}

	dbPath := strings.TrimSpace(s.store.Path())
	if dbPath != "" {
		dbStart := time.Now()
		dbDir := filepath.Dir(filepath.Clean(dbPath))
		info, statErr := os.Stat(dbDir)
		dbOK := statErr == nil && info.IsDir() && isPathWritable(dbDir)
		dbMs := int(time.Since(dbStart).Milliseconds())
		if dbMs < 1 {
			dbMs = 1
		}
		dbStatus := "online"
		dbDetail := fmt.Sprintf("%s 存储目录可读写 (%s)", s.store.EngineName(), dbPath)
		if !dbOK {
			dbStatus = "offline"
			dbDetail = fmt.Sprintf("数据库目录 %s 不可访问或只读", dbDir)
		}
		recordProbe(model.HealthCheckComponentProbe{
			Category:  "database",
			ID:        "db-primary",
			Name:      s.store.EngineName(),
			OK:        dbOK,
			Status:    dbStatus,
			LatencyMs: dbMs,
			Detail:    dbDetail,
			CheckedAt: nowLabel,
		})
	}

	durationMs := int(time.Since(start).Milliseconds())
	if durationMs < 1 {
		durationMs = 1
	}

	// Atomically write back live probe telemetry if underlying targets were not edited concurrently
	idxOutcomeByID := make(map[string]idxProbeResult, len(idxOutcomes))
	for _, out := range idxOutcomes {
		idxOutcomeByID[out.target.ID] = out
	}
	dcOutcomeByID := make(map[string]dcProbeResult, len(dcOutcomes))
	for _, out := range dcOutcomes {
		if out.probed {
			dcOutcomeByID[out.target.ID] = out
		}
	}
	rootByID := make(map[string]model.RootFolder, len(probedRoots))
	for _, rf := range probedRoots {
		rootByID[rf.ID] = rf
	}

	s.mu.Lock()
	for i := range s.state.Workspace.Indexers {
		cur := &s.state.Workspace.Indexers[i]
		out, ok := idxOutcomeByID[cur.ID]
		if !ok {
			continue
		}
		normCur := NormalizeIndexer(*cur)
		if normCur.URL != out.target.URL ||
			normCur.APIPath != out.target.APIPath ||
			normCur.APIKey != out.target.APIKey ||
			normCur.HttpProxy != out.target.HttpProxy ||
			normCur.Implementation != out.target.Implementation {
			continue
		}
		if out.ok {
			cur.Status = "online"
		} else {
			cur.Status = "offline"
		}
		cur.LatencyMs = out.ms
		cur.LastCheckedAt = nowLabel
		cur.LastMessage = out.detail
	}

	for i := range s.state.Workspace.DownloadClients {
		cur := &s.state.Workspace.DownloadClients[i]
		out, ok := dcOutcomeByID[cur.ID]
		if !ok || !cur.Enabled {
			continue
		}
		normCur := NormalizeDownloadClient(*cur)
		if normCur.Host != out.target.Host ||
			normCur.Port != out.target.Port ||
			normCur.Implementation != out.target.Implementation ||
			normCur.UseSSL != out.target.UseSSL ||
			normCur.URLBase != out.target.URLBase ||
			normCur.Username != out.target.Username ||
			normCur.Password != out.target.Password ||
			normCur.APIKey != out.target.APIKey {
			continue
		}
		if out.ok {
			cur.Status = "online"
			cur.ServerVersion = out.version
		} else {
			cur.Status = "offline"
			cur.ServerVersion = ""
		}
		cur.LatencyMs = out.ms
		cur.LastCheckedAt = nowLabel
		cur.LastMessage = out.detail
	}

	for i := range s.state.Workspace.RootFolders {
		cur := &s.state.Workspace.RootFolders[i]
		if probed, ok := rootByID[cur.ID]; ok && probed.Path == cur.Path {
			*cur = probed
		}
	}

	curMeta := store.NormalizeMetadataConfig(s.state.Workspace.Metadata)
	if tmdbRes.probed &&
		s.state.Workspace.Metadata.TmdbEnabled &&
		curMeta.TmdbBaseURL == metaSnap.TmdbBaseURL &&
		strings.TrimSpace(s.state.Workspace.Metadata.TmdbAPIKey) == strings.TrimSpace(metaSnap.TmdbAPIKey) &&
		strings.TrimSpace(curMeta.HttpProxy) == strings.TrimSpace(metaSnap.HttpProxy) {
		if tmdbRes.ok {
			s.state.Workspace.Metadata.TmdbStatus = "online"
		} else {
			s.state.Workspace.Metadata.TmdbStatus = "offline"
		}
		s.state.Workspace.Metadata.TmdbLatencyMs = tmdbRes.ms
		s.state.Workspace.Metadata.TmdbLastMessage = tmdbRes.detail
		s.state.Workspace.Metadata.TmdbLastCheckedAt = nowLabel
	} else if !s.state.Workspace.Metadata.TmdbEnabled || strings.TrimSpace(s.state.Workspace.Metadata.TmdbAPIKey) == "" {
		s.state.Workspace.Metadata.TmdbStatus = ""
		s.state.Workspace.Metadata.TmdbLatencyMs = 0
		s.state.Workspace.Metadata.TmdbLastMessage = ""
		s.state.Workspace.Metadata.TmdbLastCheckedAt = ""
	}

	if doubanRes.probed &&
		s.state.Workspace.Metadata.DoubanEnabled &&
		curMeta.DoubanBaseURL == metaSnap.DoubanBaseURL &&
		strings.TrimSpace(curMeta.HttpProxy) == strings.TrimSpace(metaSnap.HttpProxy) {
		if doubanRes.ok {
			s.state.Workspace.Metadata.DoubanStatus = "online"
		} else {
			s.state.Workspace.Metadata.DoubanStatus = "offline"
		}
		s.state.Workspace.Metadata.DoubanLatencyMs = doubanRes.ms
		s.state.Workspace.Metadata.DoubanLastMessage = doubanRes.detail
		s.state.Workspace.Metadata.DoubanLastCheckedAt = nowLabel
	} else if !s.state.Workspace.Metadata.DoubanEnabled {
		s.state.Workspace.Metadata.DoubanStatus = ""
		s.state.Workspace.Metadata.DoubanLatencyMs = 0
		s.state.Workspace.Metadata.DoubanLastMessage = ""
		s.state.Workspace.Metadata.DoubanLastCheckedAt = ""
	}

	if omdbRes.probed &&
		s.state.Workspace.Metadata.OmdbEnabled &&
		curMeta.OmdbBaseURL == metaSnap.OmdbBaseURL &&
		strings.TrimSpace(s.state.Workspace.Metadata.OmdbAPIKey) == strings.TrimSpace(metaSnap.OmdbAPIKey) &&
		strings.TrimSpace(curMeta.HttpProxy) == strings.TrimSpace(metaSnap.HttpProxy) {
		if omdbRes.ok {
			s.state.Workspace.Metadata.OmdbStatus = "online"
		} else {
			s.state.Workspace.Metadata.OmdbStatus = "offline"
		}
		s.state.Workspace.Metadata.OmdbLatencyMs = omdbRes.ms
		s.state.Workspace.Metadata.OmdbLastMessage = omdbRes.detail
		s.state.Workspace.Metadata.OmdbLastCheckedAt = nowLabel
	} else if !s.state.Workspace.Metadata.OmdbEnabled || strings.TrimSpace(s.state.Workspace.Metadata.OmdbAPIKey) == "" {
		s.state.Workspace.Metadata.OmdbStatus = ""
		s.state.Workspace.Metadata.OmdbLatencyMs = 0
		s.state.Workspace.Metadata.OmdbLastMessage = ""
		s.state.Workspace.Metadata.OmdbLastCheckedAt = ""
	}

	if bangumiRes.probed &&
		s.state.Workspace.Metadata.BangumiEnabled &&
		curMeta.BangumiBaseURL == metaSnap.BangumiBaseURL &&
		strings.TrimSpace(s.state.Workspace.Metadata.BangumiAccessToken) == strings.TrimSpace(metaSnap.BangumiAccessToken) &&
		strings.TrimSpace(curMeta.HttpProxy) == strings.TrimSpace(metaSnap.HttpProxy) {
		if bangumiRes.ok {
			s.state.Workspace.Metadata.BangumiStatus = "online"
		} else {
			s.state.Workspace.Metadata.BangumiStatus = "offline"
		}
		s.state.Workspace.Metadata.BangumiLatencyMs = bangumiRes.ms
		s.state.Workspace.Metadata.BangumiLastMessage = bangumiRes.detail
		s.state.Workspace.Metadata.BangumiLastCheckedAt = nowLabel
	} else if !s.state.Workspace.Metadata.BangumiEnabled {
		s.state.Workspace.Metadata.BangumiStatus = ""
		s.state.Workspace.Metadata.BangumiLatencyMs = 0
		s.state.Workspace.Metadata.BangumiLastMessage = ""
		s.state.Workspace.Metadata.BangumiLastCheckedAt = ""
	}

	if anilistRes.probed &&
		s.state.Workspace.Metadata.AniListEnabled &&
		curMeta.AniListBaseURL == metaSnap.AniListBaseURL &&
		strings.TrimSpace(curMeta.HttpProxy) == strings.TrimSpace(metaSnap.HttpProxy) {
		if anilistRes.ok {
			s.state.Workspace.Metadata.AniListStatus = "online"
		} else {
			s.state.Workspace.Metadata.AniListStatus = "offline"
		}
		s.state.Workspace.Metadata.AniListLatencyMs = anilistRes.ms
		s.state.Workspace.Metadata.AniListLastMessage = anilistRes.detail
		s.state.Workspace.Metadata.AniListLastCheckedAt = nowLabel
	} else if !s.state.Workspace.Metadata.AniListEnabled {
		s.state.Workspace.Metadata.AniListStatus = ""
		s.state.Workspace.Metadata.AniListLatencyMs = 0
		s.state.Workspace.Metadata.AniListLastMessage = ""
		s.state.Workspace.Metadata.AniListLastCheckedAt = ""
	}

	if mangadexRes.probed &&
		s.state.Workspace.Metadata.MangaDexEnabled &&
		curMeta.MangaDexBaseURL == metaSnap.MangaDexBaseURL &&
		curMeta.MangaDexCoverBaseURL == metaSnap.MangaDexCoverBaseURL &&
		strings.TrimSpace(curMeta.HttpProxy) == strings.TrimSpace(metaSnap.HttpProxy) {
		if mangadexRes.ok {
			s.state.Workspace.Metadata.MangaDexStatus = "online"
		} else {
			s.state.Workspace.Metadata.MangaDexStatus = "offline"
		}
		s.state.Workspace.Metadata.MangaDexLatencyMs = mangadexRes.ms
		s.state.Workspace.Metadata.MangaDexLastMessage = mangadexRes.detail
		s.state.Workspace.Metadata.MangaDexLastCheckedAt = nowLabel
	} else if !s.state.Workspace.Metadata.MangaDexEnabled {
		s.state.Workspace.Metadata.MangaDexStatus = ""
		s.state.Workspace.Metadata.MangaDexLatencyMs = 0
		s.state.Workspace.Metadata.MangaDexLastMessage = ""
		s.state.Workspace.Metadata.MangaDexLastCheckedAt = ""
	}

	curAI := store.NormalizeAIConfig(s.state.Workspace.AI)
	if aiRes.probed &&
		s.state.Workspace.AI.Enabled &&
		curAI.Provider == aiSnap.Provider &&
		curAI.BaseURL == aiSnap.BaseURL &&
		curAI.Model == aiSnap.Model &&
		strings.TrimSpace(s.state.Workspace.AI.APIKey) == strings.TrimSpace(aiSnap.APIKey) &&
		strings.TrimSpace(curAI.HttpProxy) == strings.TrimSpace(aiSnap.HttpProxy) {
		if aiRes.ok {
			s.state.Workspace.AI.Status = "online"
		} else {
			s.state.Workspace.AI.Status = "offline"
		}
		s.state.Workspace.AI.LatencyMs = aiRes.ms
		s.state.Workspace.AI.LastMessage = aiRes.detail
		s.state.Workspace.AI.LastCheckedAt = nowLabel
	} else if !s.state.Workspace.AI.Enabled {
		s.state.Workspace.AI.Status = ""
		s.state.Workspace.AI.LatencyMs = 0
		s.state.Workspace.AI.LastMessage = ""
		s.state.Workspace.AI.LastCheckedAt = ""
	}

	checks := ComputeHealthChecksWithStore(s.state.Workspace, dbPath)
	errorCount := 0
	warningCount := 0
	firstIssueMsg := ""
	for _, c := range checks {
		switch c.Severity {
		case "error":
			errorCount++
			if firstIssueMsg == "" {
				firstIssueMsg = c.Message
			}
		case "warning":
			warningCount++
			if firstIssueMsg == "" {
				firstIssueMsg = c.Message
			}
		}
	}
	issueCount := errorCount + warningCount

	issueSigParts := make([]string, 0, issueCount)
	for _, c := range checks {
		if c.Severity == "error" || c.Severity == "warning" {
			issueSigParts = append(issueSigParts, c.ID+":"+c.Severity+":"+c.Message)
		}
	}
	issueDigest := strings.Join(issueSigParts, "|")

	var summary string
	if issueCount == 0 {
		summary = fmt.Sprintf("实时探测 %d 项组件（在线 %d/%d · %d ms）：所有组件连通健康", totalProbed, onlineCount, totalProbed, durationMs)
		s.lastHealthDigest = ""
	} else {
		parts := make([]string, 0, 2)
		if errorCount > 0 {
			parts = append(parts, fmt.Sprintf("%d 项异常", errorCount))
		}
		if warningCount > 0 {
			parts = append(parts, fmt.Sprintf("%d 项告警", warningCount))
		}
		summary = fmt.Sprintf("实时探测 %d 项组件（在线 %d/%d · %d ms）：发现 %s", totalProbed, onlineCount, totalProbed, durationMs, strings.Join(parts, "、"))
		notifDetail := summary
		if firstIssueMsg != "" {
			notifDetail = fmt.Sprintf("%s（首要待处理：%s）", summary, firstIssueMsg)
		}
		hasSameUnread := false
		for _, n := range s.state.Workspace.Notifications {
			if !n.Read && n.Category == "health" && firstIssueMsg != "" && strings.Contains(n.Message, firstIssueMsg) {
				hasSameUnread = true
				break
			}
		}
		if !background || issueDigest != s.lastHealthDigest || !hasSameUnread {
			s.pushNotificationLocked("health", "系统实时健康巡检报告", notifDetail, "")
		}
		s.lastHealthDigest = issueDigest
	}

	for i := range s.state.Workspace.ScheduledTasks {
		if s.state.Workspace.ScheduledTasks[i].ID == "task-health-check" {
			s.state.Workspace.ScheduledTasks[i].LastRunAt = nowLabel
			s.state.Workspace.ScheduledTasks[i].LastResult = summary
			s.state.Workspace.ScheduledTasks[i].Running = false
			break
		}
	}

	persistErr := s.persistLocked()
	s.mu.Unlock()
	s.recordScheduledTaskRun("task-health-check", time.Now())

	if persistErr != nil {
		return model.HealthCheckReport{}, persistErr
	}

	report := model.HealthCheckReport{
		CheckedAt:    nowLabel,
		DurationMs:   durationMs,
		TotalProbed:  totalProbed,
		OnlineCount:  onlineCount,
		OfflineCount: offlineCount,
		IssueCount:   issueCount,
		ErrorCount:   errorCount,
		WarningCount: warningCount,
		Summary:      summary,
		Probes:       probes,
		Checks:       checks,
	}

	s.broadcastState("workspace_updated", map[string]any{
		"task":   "task-health-check",
		"result": summary,
	})
	return report, nil
}
