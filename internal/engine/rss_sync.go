package engine

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"jumai/internal/indexer"
	"jumai/internal/model"
)

const (
	maxRssSeenItems         = 4000
	maxConcurrentRssFetches = 6
)

// RssSyncOptions configures an incremental or full RSS synchronization pass.
type RssSyncOptions struct {
	Trigger         string // "manual" | "scheduled" | "full_resync"
	ForceFullResync bool
}

// BuildRssItemFingerprint computes a deterministic unique fingerprint for an RSS release item scoped to an indexer.
func BuildRssItemFingerprint(indexerID string, rel model.ReleaseCandidate) string {
	hash := NormalizeInfoHash(rel.InfoHash)
	if hash == "" && rel.MagnetURL != "" {
		hash = NormalizeInfoHash(indexer.ExtractInfoHashFromMagnet(rel.MagnetURL))
	}
	var identity string
	switch {
	case hash != "":
		identity = "btih:" + hash
	case strings.TrimSpace(rel.GUID) != "":
		identity = "guid:" + strings.TrimSpace(rel.GUID)
	case strings.TrimSpace(rel.DownloadURL) != "":
		identity = "dl:" + strings.TrimSpace(rel.DownloadURL)
	case strings.TrimSpace(rel.MagnetURL) != "":
		identity = "mag:" + strings.ToLower(strings.TrimSpace(rel.MagnetURL))
	default:
		identity = "title:" + strings.ToLower(strings.TrimSpace(rel.PageURL)) + "|" + strings.ToLower(strings.TrimSpace(rel.Title))
	}
	sum := sha1.Sum([]byte(strings.TrimSpace(indexerID) + "|" + identity))
	return "rssfp-" + hex.EncodeToString(sum[:12])
}

func buildGlobalReleasePayloadKey(rel model.ReleaseCandidate) string {
	if h := NormalizeInfoHash(rel.InfoHash); h != "" {
		return "btih:" + h
	}
	if h := NormalizeInfoHash(indexer.ExtractInfoHashFromMagnet(rel.MagnetURL)); h != "" {
		return "btih:" + h
	}
	if dl := strings.TrimSpace(rel.DownloadURL); dl != "" {
		return "dl:" + dl
	}
	if mag := strings.TrimSpace(rel.MagnetURL); mag != "" {
		return "mag:" + strings.ToLower(mag)
	}
	if t := strings.ToLower(strings.TrimSpace(rel.Title)); t != "" {
		return "title:" + t
	}
	return ""
}

type rssEvalOutcome struct {
	Rejections          []string
	DeferredUsenetDelay bool
	IsUpgrade           bool
}

// EvaluateRssReleaseCandidate validates an RSS item against download link requirements, blocklist, seeder rules,
// indexer-level Freeleech / RequiredFlags / UsenetDelay settings, and the series' QualityProfile.
func EvaluateRssReleaseCandidate(
	rel model.ReleaseCandidate,
	idx model.Indexer,
	globalMinSeeders int,
	profile *model.QualityProfile,
	blocklist []model.BlocklistItem,
	seriesID string,
	baselineQuality model.QualityTier,
	nowUnix int64,
) rssEvalOutcome {
	var out rssEvalOutcome
	proto := normalizeReleaseProtocol(rel.Protocol)

	// 1. Validate actionable download payload
	if proto == "Usenet" {
		if strings.TrimSpace(rel.DownloadURL) == "" {
			out.Rejections = append(out.Rejections, "缺少有效的 NZB 下载地址")
		}
	} else {
		hasMagnet := strings.HasPrefix(strings.ToLower(strings.TrimSpace(rel.MagnetURL)), "magnet:")
		hasDL := strings.TrimSpace(rel.DownloadURL) != ""
		hasHash := NormalizeInfoHash(rel.InfoHash) != ""
		if !hasMagnet && !hasDL && !hasHash {
			out.Rejections = append(out.Rejections, "缺少有效的磁力链接、种子地址或 InfoHash")
		}
	}

	// 2. Blocklist check (global or series-scoped, matching title or BTIH InfoHash)
	lowerTitle := strings.ToLower(strings.TrimSpace(rel.Title))
	relHash := NormalizeInfoHash(rel.InfoHash)
	if relHash == "" && rel.MagnetURL != "" {
		relHash = NormalizeInfoHash(indexer.ExtractInfoHashFromMagnet(rel.MagnetURL))
	}
	for _, b := range blocklist {
		if b.SeriesID != "" && seriesID != "" && b.SeriesID != seriesID {
			continue
		}
		bTitle := strings.ToLower(strings.TrimSpace(b.SourceTitle))
		if bTitle != "" && (bTitle == lowerTitle || (relHash != "" && strings.Contains(bTitle, relHash))) {
			out.Rejections = append(out.Rejections, "该资源位于黑名单中")
			break
		}
	}

	// 3. Seeder threshold (skipped when pure XML RSS feed does not report peer counts)
	effectiveMin := globalMinSeeders
	if effectiveMin <= 0 {
		effectiveMin = 1
	}
	if idx.MinimumSeeders > effectiveMin {
		effectiveMin = idx.MinimumSeeders
	}
	if proto == "Torrent" && rel.SeedersKnown && rel.Seeders < effectiveMin {
		out.Rejections = append(out.Rejections, fmt.Sprintf("做种数低于阈值 (%d < %d)", rel.Seeders, effectiveMin))
	}

	// 4. Indexer-level FreeleechOnly & RequiredFlags
	if proto == "Torrent" && idx.FreeleechOnly && !rel.Freeleech {
		out.Rejections = append(out.Rejections, fmt.Sprintf("索引器「%s」已开启仅抓取 Freeleech 种子", idx.Name))
	}
	if len(idx.RequiredFlags) > 0 {
		haystack := lowerTitle + " " + strings.ToLower(rel.Language)
		if rel.Freeleech {
			haystack += " freeleech free"
		}
		for _, rawFlag := range idx.RequiredFlags {
			flag := strings.ToLower(strings.TrimSpace(rawFlag))
			if flag == "" {
				continue
			}
			if !strings.Contains(haystack, flag) {
				out.Rejections = append(out.Rejections, fmt.Sprintf("未命中必选标记 %q", rawFlag))
			}
		}
	}

	// 5. Quality Profile & Cutoff Upgrade check
	if profile != nil {
		allowed := false
		for _, q := range profile.AllowedQualities {
			if q == rel.Quality {
				allowed = true
				break
			}
		}
		if !allowed {
			out.Rejections = append(out.Rejections, fmt.Sprintf("画质 %s 未包含在方案「%s」允许列表中", rel.Quality, profile.Name))
		}
		if baselineQuality != "" {
			if !profile.UpgradeAllowed {
				out.Rejections = append(out.Rejections, fmt.Sprintf("方案「%s」已关闭洗版升级", profile.Name))
			} else if model.QualityRank[rel.Quality] <= model.QualityRank[baselineQuality] {
				out.Rejections = append(out.Rejections, fmt.Sprintf("画质未高于当前版本 (%s)", baselineQuality))
			} else {
				out.IsUpgrade = true
			}
		}
	} else if baselineQuality != "" {
		if model.QualityRank[rel.Quality] <= model.QualityRank[baselineQuality] {
			out.Rejections = append(out.Rejections, fmt.Sprintf("画质未高于当前版本 (%s)", baselineQuality))
		} else {
			out.IsUpgrade = true
		}
	}

	// 6. Usenet propagation delay check (only defer if otherwise valid!)
	if len(out.Rejections) == 0 && proto == "Usenet" && idx.UsenetDelayMinutes > 0 && rel.PublishedUnix > 0 {
		ageSec := nowUnix - rel.PublishedUnix
		if ageSec >= 0 && ageSec < int64(idx.UsenetDelayMinutes)*60 {
			out.DeferredUsenetDelay = true
			out.Rejections = append(out.Rejections, fmt.Sprintf("Usenet 传播延迟等待中 (%d 分钟)", idx.UsenetDelayMinutes))
		}
	}

	return out
}

// ScoreReleaseLanguageBonus awards a +35 bonus when a release's language metadata or title tags match
// the preferred language configured on the series' QualityProfile.
func ScoreReleaseLanguageBonus(rel model.ReleaseCandidate, profile *model.QualityProfile) int {
	if profile == nil {
		return 0
	}
	pref := strings.ToLower(strings.TrimSpace(profile.Language))
	if pref == "" {
		return 0
	}
	hay := strings.ToLower(rel.Language + " " + rel.Title)

	hasAny := func(target string, tokens ...string) bool {
		for _, tok := range tokens {
			if strings.Contains(target, tok) {
				return true
			}
		}
		return false
	}

	wantsChinese := hasAny(pref, "中", "简", "繁", "双语", "国语", "粤", "chinese", "chs", "cht", "zh")
	hasChinese := hasAny(hay, "中", "简", "繁", "双语", "国语", "粤", "chs", "cht", "chinese", "chi", "zh-cn", "zh-tw", "mandarin", "cantonese")
	if wantsChinese && hasChinese {
		return 35
	}

	wantsJapanese := hasAny(pref, "日", "japanese", "jpn", "jp")
	hasJapanese := hasAny(hay, "日", "jpn", "japanese", "[jp]", ".jp.", "ja-jp")
	if wantsJapanese && hasJapanese {
		return 35
	}

	wantsEnglish := hasAny(pref, "英", "english", "eng") && !wantsChinese
	hasEnglish := hasAny(hay, "英", "english", "eng", "en-us")
	if wantsEnglish && hasEnglish {
		return 35
	}

	wantsMulti := hasAny(pref, "多音轨", "原音", "原盘", "multi", "dual")
	hasMulti := hasAny(hay, "多音轨", "双语", "multi", "dual-audio", "dual.audio", "2audio", "3audio")
	if wantsMulti && (hasMulti || hasChinese) {
		return 35
	}

	return 0
}

func scoreRssReleaseCandidate(
	rel model.ReleaseCandidate,
	idx model.Indexer,
	profile *model.QualityProfile,
) int {
	qRank := model.QualityRank[rel.Quality]
	seedBonus := minInt(rel.Seeders, 120)
	if !rel.SeedersKnown {
		seedBonus = 25
	}
	score := qRank*100 + seedBonus - idx.Priority + 180
	if profile != nil {
		if rel.Quality == profile.Cutoff {
			score += 250
		}
		score += ScoreReleaseLanguageBonus(rel, profile)
	}
	if rel.Freeleech {
		score += 40
	}
	return score
}

func (s *Service) bumpRssLibraryMonitorVersionLocked() {
	next := time.Now().Unix()
	if next <= s.state.Workspace.RssSync.LastSyncUnix {
		next = s.state.Workspace.RssSync.LastSyncUnix + 1
	}
	for _, cur := range s.state.Workspace.RssSync.Cursors {
		if next <= cur.LastSyncedUnix {
			next = cur.LastSyncedUnix + 1
		}
	}
	if next <= s.state.Workspace.RssSync.LibraryMonitorChangedUnix {
		next = s.state.Workspace.RssSync.LibraryMonitorChangedUnix + 1
	}
	s.state.Workspace.RssSync.LibraryMonitorChangedUnix = next
}

func (s *Service) syncRssTaskIntervalLocked() bool {
	want := s.state.Workspace.Automation.RssSyncIntervalMinutes
	if want < 1 {
		want = 15
	}
	changed := false
	for i := range s.state.Workspace.ScheduledTasks {
		if s.state.Workspace.ScheduledTasks[i].ID == "task-rss-sync" {
			if s.state.Workspace.ScheduledTasks[i].IntervalMinutes != want {
				s.state.Workspace.ScheduledTasks[i].IntervalMinutes = want
				changed = true
			}
			break
		}
	}
	return changed
}

type rssWantedEpisode struct {
	series          model.Series
	seasonNumber    int
	episode         model.Episode
	profile         *model.QualityProfile
	isUpgradeTarget bool
	baselineQuality model.QualityTier
}

type rssMatchedCandidate struct {
	rel         model.ReleaseCandidate
	idx         model.Indexer
	fingerprint string
	isUpgrade   bool
	score       int
}

// RunScheduledRssSyncIfDue is called periodically by the background scheduler and triggers incremental RSS sync
// dynamically whenever Automation.RssSyncIntervalMinutes has elapsed since the previous sync.
func (s *Service) RunScheduledRssSyncIfDue() {
	s.mu.RLock()
	enabledRssCount := 0
	for _, ix := range s.state.Workspace.Indexers {
		if ix.EnableRss {
			enabledRssCount++
		}
	}
	intervalMin := s.state.Workspace.Automation.RssSyncIntervalMinutes
	if intervalMin < 1 {
		intervalMin = 15
	}
	lastUnix := s.state.Workspace.RssSync.LastSyncUnix
	s.mu.RUnlock()

	if enabledRssCount == 0 {
		return
	}
	if lastUnix > 0 && time.Since(time.Unix(lastUnix, 0)) < time.Duration(intervalMin)*time.Minute {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	_, _, _ = s.RunRssSync(ctx, RssSyncOptions{Trigger: "scheduled"})
}

// ResetRssSyncState clears saved RSS HTTP ETag / Last-Modified cursors and seen-item watermarks,
// and optionally executes an immediate full RSS pass.
func (s *Service) ResetRssSyncState(ctx context.Context, runNow bool) (model.RssSyncReport, string, error) {
	s.rssMu.Lock()
	s.mu.Lock()
	s.state.Workspace.RssSync = model.RssSyncState{
		LibraryMonitorChangedUnix: time.Now().Unix(),
		SeenItemsCount:            0,
		Cursors:                   map[string]model.RssIndexerCursor{},
		SeenItems:                 []model.RssSeenItem{},
	}
	err := s.persistLocked()
	s.mu.Unlock()
	s.rssMu.Unlock()
	if err != nil {
		return model.RssSyncReport{}, "", err
	}
	s.clearScheduledTaskRun("task-rss-sync")

	if !runNow {
		msg := "已重置 RSS 增量同步游标与已读指纹缓存，下次轮询将全量扫描订阅流"
		s.broadcastState("workspace_updated", map[string]any{"rssReset": true})
		s.notifyScheduler()
		return model.RssSyncReport{
			RunAt:   FormatLocalTimestamp(time.Now()),
			Trigger: "reset",
		}, msg, nil
	}

	return s.RunRssSync(ctx, RssSyncOptions{
		Trigger:         "full_resync",
		ForceFullResync: true,
	})
}

// RunRssSync executes a true incremental RSS synchronization pass across all EnableRss indexers:
// 1. Concurrent HTTP RSS polling with ETag / Last-Modified (304 Not Modified) conditional requests
// 2. Per-item fingerprint deduplication with library-change awareness and retry-safe deferral when downloaders are offline
// 3. Episode matching for both missing episodes and cutoff-unmet quality upgrades
// 4. Ranked candidate selection, per-indexer GrabLimit enforcement, and real RPC submission to online download clients
func (s *Service) RunRssSync(ctx context.Context, opts RssSyncOptions) (model.RssSyncReport, string, error) {
	trigger := strings.TrimSpace(opts.Trigger)
	if trigger == "" {
		if opts.ForceFullResync {
			trigger = "full_resync"
		} else {
			trigger = "manual"
		}
	}

	if trigger == "scheduled" {
		if !s.rssMu.TryLock() {
			return model.RssSyncReport{}, "RSS 增量同步正在运行中", nil
		}
	} else {
		s.rssMu.Lock()
	}
	defer s.rssMu.Unlock()

	start := time.Now()
	nowUnix := start.Unix()

	s.setScheduledTaskRunning("task-rss-sync", true)
	defer s.setScheduledTaskRunning("task-rss-sync", false)

	// Step 1: Flip aired upcoming episodes -> missing (respecting user timezone) & snapshot current workspace state
	s.mu.Lock()
	loc, canonicalTZ := s.primaryLocationLocked()
	nowInTZ := start.In(loc)
	nowLabel := FormatLocalTimestamp(nowInTZ)
	today := FormatTodayISO(nowInTZ)
	s.syncRssTaskIntervalLocked()
	airedFlipped := 0
	for i := range s.state.Workspace.Series {
		ser := &s.state.Workspace.Series[i]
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
						airedFlipped++
					}
				}
			}
		}
	}

	rssIndexers := make([]model.Indexer, 0, len(s.state.Workspace.Indexers))
	for _, rawIx := range s.state.Workspace.Indexers {
		if !rawIx.EnableRss {
			continue
		}
		rssIndexers = append(rssIndexers, NormalizeIndexer(rawIx))
	}
	sort.SliceStable(rssIndexers, func(i, j int) bool {
		return rssIndexers[i].Priority < rssIndexers[j].Priority
	})

	activeQueueByEp := make(map[string]model.QueueItem, len(s.state.Workspace.Queue))
	for _, q := range s.state.Workspace.Queue {
		if q.Status != "failed" {
			activeQueueByEp[q.EpisodeID] = q
		}
	}

	wantedList := make([]rssWantedEpisode, 0, 32)
	wantedByEpID := make(map[string]int)
	for _, ser := range s.state.Workspace.Series {
		if !ser.Monitored {
			continue
		}
		var profCopy *model.QualityProfile
		if p := s.findProfileLocked(ser.QualityProfileID); p != nil {
			cp := *p
			profCopy = &cp
		}
		for _, sea := range ser.Seasons {
			if !sea.Monitored {
				continue
			}
			for _, ep := range sea.Episodes {
				if !ep.Monitored || ep.Status == model.EpisodeUpcoming {
					continue
				}
				queuedItem, inQueue := activeQueueByEp[ep.ID]

				switch ep.Status {
				case model.EpisodeMissing:
					if inQueue {
						// Already actively queued/downloading; only consider if profile allows upgrading beyond queued quality
						if profCopy != nil && profCopy.UpgradeAllowed && queuedItem.Quality != "" &&
							model.QualityRank[queuedItem.Quality] < model.QualityRank[profCopy.Cutoff] {
							wantedByEpID[ep.ID] = len(wantedList)
							wantedList = append(wantedList, rssWantedEpisode{
								series:          ser,
								seasonNumber:    sea.SeasonNumber,
								episode:         ep,
								profile:         profCopy,
								isUpgradeTarget: true,
								baselineQuality: queuedItem.Quality,
							})
						}
						continue
					}
					wantedByEpID[ep.ID] = len(wantedList)
					wantedList = append(wantedList, rssWantedEpisode{
						series:          ser,
						seasonNumber:    sea.SeasonNumber,
						episode:         ep,
						profile:         profCopy,
						isUpgradeTarget: false,
						baselineQuality: "",
					})

				case model.EpisodeDownloading:
					if inQueue && profCopy != nil && profCopy.UpgradeAllowed && queuedItem.Quality != "" &&
						model.QualityRank[queuedItem.Quality] < model.QualityRank[profCopy.Cutoff] {
						baseline := queuedItem.Quality
						if ep.Quality != "" && model.QualityRank[ep.Quality] > model.QualityRank[baseline] {
							baseline = ep.Quality
						}
						wantedByEpID[ep.ID] = len(wantedList)
						wantedList = append(wantedList, rssWantedEpisode{
							series:          ser,
							seasonNumber:    sea.SeasonNumber,
							episode:         ep,
							profile:         profCopy,
							isUpgradeTarget: true,
							baselineQuality: baseline,
						})
					} else if !inQueue {
						// Orphaned downloading status without active queue item -> treat as missing
						wantedByEpID[ep.ID] = len(wantedList)
						wantedList = append(wantedList, rssWantedEpisode{
							series:          ser,
							seasonNumber:    sea.SeasonNumber,
							episode:         ep,
							profile:         profCopy,
							isUpgradeTarget: false,
							baselineQuality: "",
						})
					}

				case model.EpisodeDownloaded:
					if profCopy == nil || !profCopy.UpgradeAllowed {
						continue
					}
					baseline := ep.Quality
					if inQueue && model.QualityRank[queuedItem.Quality] > model.QualityRank[baseline] {
						baseline = queuedItem.Quality
					}
					if baseline == "" || model.QualityRank[baseline] < model.QualityRank[profCopy.Cutoff] {
						wantedByEpID[ep.ID] = len(wantedList)
						wantedList = append(wantedList, rssWantedEpisode{
							series:          ser,
							seasonNumber:    sea.SeasonNumber,
							episode:         ep,
							profile:         profCopy,
							isUpgradeTarget: true,
							baselineQuality: baseline,
						})
					}
				}
			}
		}
	}

	blocklistSnap := append([]model.BlocklistItem(nil), s.state.Workspace.Blocklist...)
	globalMinSeeders := s.state.Workspace.Automation.MinSeeders
	if globalMinSeeders < 1 {
		globalMinSeeders = 1
	}

	prevState := s.state.Workspace.RssSync
	prevCursors := make(map[string]model.RssIndexerCursor, len(prevState.Cursors))
	for k, v := range prevState.Cursors {
		prevCursors[k] = v
	}
	seenMap := make(map[string]model.RssSeenItem, len(prevState.SeenItems)+128)
	for _, item := range prevState.SeenItems {
		if item.Fingerprint != "" {
			seenMap[item.Fingerprint] = item
		}
	}
	libChangedUnix := prevState.LibraryMonitorChangedUnix
	syncStamp := nowUnix
	if syncStamp < libChangedUnix {
		syncStamp = libChangedUnix
	}
	s.mu.Unlock()

	report := model.RssSyncReport{
		RunAt:              nowLabel,
		Trigger:            trigger,
		EnabledRssIndexers: len(rssIndexers),
		GrabbedItems:       []model.RssGrabbedItemSummary{},
		IndexerSummaries:   make([]model.RssIndexerSyncSummary, 0, len(rssIndexers)),
	}

	if len(rssIndexers) == 0 {
		resultMsg := "已轮询 0 个 RSS 索引器，新增自动抓取 0 集"
		report.DurationMs = int(time.Since(start).Milliseconds())
		s.mu.Lock()
		s.state.Workspace.RssSync.LastSyncUnix = nowUnix
		s.state.Workspace.RssSync.SeenItemsCount = len(s.state.Workspace.RssSync.SeenItems)
		s.state.Workspace.RssSync.LastReport = &report
		for i := range s.state.Workspace.ScheduledTasks {
			if s.state.Workspace.ScheduledTasks[i].ID == "task-rss-sync" {
				s.state.Workspace.ScheduledTasks[i].LastRunAt = nowLabel
				s.state.Workspace.ScheduledTasks[i].LastResult = resultMsg
				s.state.Workspace.ScheduledTasks[i].Running = false
				break
			}
		}
		err := s.persistLocked()
		s.mu.Unlock()
		s.recordScheduledTaskRun("task-rss-sync", time.Now())
		if err != nil {
			return report, "", err
		}
		s.broadcastState("workspace_updated", map[string]any{"task": "task-rss-sync", "result": resultMsg})
		return report, resultMsg, nil
	}

	// Step 2: Poll all RSS-enabled indexers concurrently over real HTTP
	type pollOutcome struct {
		idx model.Indexer
		res indexer.RSSFetchResult
		err error
	}
	outcomes := make([]pollOutcome, len(rssIndexers))
	sem := make(chan struct{}, maxConcurrentRssFetches)
	var wg sync.WaitGroup

	for i, ix := range rssIndexers {
		wg.Add(1)
		go func(slot int, targetIdx model.Indexer) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			var etag, lastMod string
			if !opts.ForceFullResync {
				if cur, ok := prevCursors[targetIdx.ID]; ok && cur.LastSyncedUnix > 0 && libChangedUnix <= cur.LastSyncedUnix {
					etag = cur.ETag
					lastMod = cur.LastModified
				}
			}

			timeoutSec := targetIdx.TimeoutSeconds
			if timeoutSec < 6 {
				timeoutSec = 12
			} else if timeoutSec > 25 {
				timeoutSec = 25
			}
			reqCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSec)*time.Second)
			defer cancel()

			limit := 60
			if targetIdx.QueryLimit > 0 && targetIdx.QueryLimit <= 100 {
				limit = targetIdx.QueryLimit
			}
			res, err := indexer.FetchRSSFeed(reqCtx, targetIdx, indexer.RSSFetchOptions{
				ETag:         etag,
				LastModified: lastMod,
				Limit:        limit,
			})
			outcomes[slot] = pollOutcome{
				idx: targetIdx,
				res: res,
				err: err,
			}
		}(i, ix)
	}
	wg.Wait()

	// Step 3: Process incremental items, update cursors, and match wanted episodes
	nextCursors := make(map[string]model.RssIndexerCursor, len(prevCursors)+len(rssIndexers))
	for k, v := range prevCursors {
		nextCursors[k] = v
	}

	pendingSeen := make(map[string]model.RssSeenItem, 256)
	deferredFingerprints := make(map[string]bool)
	deferredByIndexer := make(map[string]int)
	matchesByEp := make(map[string][]rssMatchedCandidate)
	indexerSummarySlotByID := make(map[string]int, len(rssIndexers))

	type liveIdxStatusUpdate struct {
		status    string
		latencyMs int
		message   string
	}
	idxStatusUpdates := make(map[string]liveIdxStatusUpdate, len(rssIndexers))

	for _, out := range outcomes {
		ix := out.idx
		prevCur := prevCursors[ix.ID]

		if out.err != nil {
			report.FailedIndexers++
			errMsg := fmt.Sprintf("RSS 拉取失败：%v", out.err)
			cur := prevCur
			cur.IndexerID = ix.ID
			cur.IndexerName = ix.Name
			cur.LastSyncedAt = nowLabel
			cur.LastSyncedUnix = syncStamp
			cur.LatencyMs = out.res.LatencyMs
			cur.NotModified304 = false
			cur.LastError = out.err.Error()
			nextCursors[ix.ID] = cur

			idxStatusUpdates[ix.ID] = liveIdxStatusUpdate{
				status:    "offline",
				latencyMs: out.res.LatencyMs,
				message:   errMsg,
			}
			indexerSummarySlotByID[ix.ID] = len(report.IndexerSummaries)
			report.IndexerSummaries = append(report.IndexerSummaries, model.RssIndexerSyncSummary{
				IndexerID:   ix.ID,
				IndexerName: ix.Name,
				OK:          false,
				LatencyMs:   out.res.LatencyMs,
				Message:     out.err.Error(),
			})
			continue
		}

		report.SucceededIndexers++

		if out.res.NotModified {
			report.NotModifiedIndexers++
			msg := fmt.Sprintf("RSS 增量检查无变更 (HTTP 304, %d ms)", out.res.LatencyMs)
			cur := prevCur
			cur.IndexerID = ix.ID
			cur.IndexerName = ix.Name
			cur.ETag = out.res.ETag
			cur.LastModified = out.res.LastModified
			cur.LastSyncedAt = nowLabel
			cur.LastSyncedUnix = syncStamp
			cur.LastNewItems = 0
			cur.LastMatchedItems = 0
			cur.LastGrabbedItems = 0
			cur.NotModified304 = true
			cur.LatencyMs = out.res.LatencyMs
			cur.LastError = ""
			nextCursors[ix.ID] = cur

			idxStatusUpdates[ix.ID] = liveIdxStatusUpdate{
				status:    "online",
				latencyMs: out.res.LatencyMs,
				message:   msg,
			}
			indexerSummarySlotByID[ix.ID] = len(report.IndexerSummaries)
			report.IndexerSummaries = append(report.IndexerSummaries, model.RssIndexerSyncSummary{
				IndexerID:      ix.ID,
				IndexerName:    ix.Name,
				OK:             true,
				NotModified304: true,
				LatencyMs:      out.res.LatencyMs,
				Message:        "HTTP 304 源未变更",
			})
			continue
		}

		feedCount := len(out.res.Releases)
		report.TotalFeedItems += feedCount
		idxNew := 0
		idxSkipped := 0
		idxMatched := 0
		var topFP string
		var maxPubUnix int64 = prevCur.LastPublishedUnix

		for pos, rel := range out.res.Releases {
			fp := BuildRssItemFingerprint(ix.ID, rel)
			if pos == 0 {
				topFP = fp
			}
			if rel.PublishedUnix > maxPubUnix {
				maxPubUnix = rel.PublishedUnix
			}

			existingSeen, wasSeen := seenMap[fp]
			if !wasSeen {
				idxNew++
				report.IncrementalNewItems++
			}

			shouldSkipSeen := !opts.ForceFullResync && wasSeen && existingSeen.SeenAtUnix >= libChangedUnix
			if shouldSkipSeen {
				idxSkipped++
				report.SkippedSeenItems++
				continue
			}

			pendingSeen[fp] = model.RssSeenItem{
				Fingerprint:   fp,
				IndexerID:     ix.ID,
				Title:         rel.Title,
				PublishedUnix: rel.PublishedUnix,
				SeenAtUnix:    syncStamp,
			}

			if len(wantedList) == 0 {
				continue
			}

			itemMatchedAny := false
			for wi := range wantedList {
				target := &wantedList[wi]
				if !indexer.MatchesEpisode(rel.Title, target.series, target.episode) {
					continue
				}

				eval := EvaluateRssReleaseCandidate(
					rel,
					ix,
					globalMinSeeders,
					target.profile,
					blocklistSnap,
					target.series.ID,
					target.baselineQuality,
					nowUnix,
				)
				if eval.DeferredUsenetDelay {
					deferredFingerprints[fp] = true
					deferredByIndexer[ix.ID]++
					continue
				}
				if len(eval.Rejections) > 0 {
					continue
				}

				itemMatchedAny = true
				candRel := rel
				candRel.IsUpgrade = target.isUpgradeTarget || eval.IsUpgrade
				candRel.Score = scoreRssReleaseCandidate(candRel, ix, target.profile)

				matchesByEp[target.episode.ID] = append(matchesByEp[target.episode.ID], rssMatchedCandidate{
					rel:         candRel,
					idx:         ix,
					fingerprint: fp,
					isUpgrade:   candRel.IsUpgrade,
					score:       candRel.Score,
				})
			}
			if itemMatchedAny {
				idxMatched++
			}
		}

		msg := fmt.Sprintf("RSS 同步 %d 条（新增 %d 条）· %d ms", feedCount, idxNew, out.res.LatencyMs)
		cur := model.RssIndexerCursor{
			IndexerID:          ix.ID,
			IndexerName:        ix.Name,
			ETag:               out.res.ETag,
			LastModified:       out.res.LastModified,
			LastTopFingerprint: topFP,
			LastPublishedUnix:  maxPubUnix,
			LastSyncedAt:       nowLabel,
			LastSyncedUnix:     syncStamp,
			LastTotalItems:     feedCount,
			LastNewItems:       idxNew,
			LastMatchedItems:   idxMatched,
			NotModified304:     false,
			LatencyMs:          out.res.LatencyMs,
		}
		if cur.LastTopFingerprint == "" {
			cur.LastTopFingerprint = prevCur.LastTopFingerprint
		}
		nextCursors[ix.ID] = cur

		idxStatusUpdates[ix.ID] = liveIdxStatusUpdate{
			status:    "online",
			latencyMs: out.res.LatencyMs,
			message:   msg,
		}
		indexerSummarySlotByID[ix.ID] = len(report.IndexerSummaries)
		report.IndexerSummaries = append(report.IndexerSummaries, model.RssIndexerSyncSummary{
			IndexerID:    ix.ID,
			IndexerName:  ix.Name,
			OK:           true,
			TotalItems:   feedCount,
			NewItems:     idxNew,
			SkippedSeen:  idxSkipped,
			MatchedItems: idxMatched,
			LatencyMs:    out.res.LatencyMs,
			Message:      msg,
		})
	}

	// Step 4: Rank & grab best release for each matched episode
	report.MatchedEpisodes = len(matchesByEp)
	matchedEpIDs := make([]string, 0, len(matchesByEp))
	for epID := range matchesByEp {
		matchedEpIDs = append(matchedEpIDs, epID)
	}
	sort.SliceStable(matchedEpIDs, func(i, j int) bool {
		ti := wantedList[wantedByEpID[matchedEpIDs[i]]]
		tj := wantedList[wantedByEpID[matchedEpIDs[j]]]
		if ti.isUpgradeTarget != tj.isUpgradeTarget {
			return !ti.isUpgradeTarget // missing episodes before cutoff upgrades
		}
		if ti.series.Title != tj.series.Title {
			return ti.series.Title < tj.series.Title
		}
		if ti.episode.SeasonNumber != tj.episode.SeasonNumber {
			return ti.episode.SeasonNumber < tj.episode.SeasonNumber
		}
		return ti.episode.EpisodeNumber < tj.episode.EpisodeNumber
	})

	probedProto := make(map[string]bool)
	grabsByIndexer := make(map[string]int)
	submittedPayloads := make(map[string]bool)
	var cleanups []*postImportClientCleanup
	var firstDownloaderSkipReason string

	for _, epID := range matchedEpIDs {
		target := wantedList[wantedByEpID[epID]]
		cands := matchesByEp[epID]
		sort.SliceStable(cands, func(i, j int) bool {
			if cands[i].score != cands[j].score {
				return cands[i].score > cands[j].score
			}
			if cands[i].rel.Seeders != cands[j].rel.Seeders {
				return cands[i].rel.Seeders > cands[j].rel.Seeders
			}
			return cands[i].idx.Priority < cands[j].idx.Priority
		})

		grabbedForEp := false
		skippedByPayloadDedup := false
		var epTransferErr error

		for _, cand := range cands {
			if cand.idx.GrabLimit > 0 && grabsByIndexer[cand.idx.ID] >= cand.idx.GrabLimit {
				deferredFingerprints[cand.fingerprint] = true
				deferredByIndexer[cand.idx.ID]++
				continue
			}

			payloadKey := buildGlobalReleasePayloadKey(cand.rel)
			if payloadKey != "" && submittedPayloads[payloadKey] {
				// Multi-episode release already submitted in this sync cycle
				skippedByPayloadDedup = true
				break
			}

			proto := normalizeReleaseProtocol(cand.rel.Protocol)
			allowProbe := !probedProto[proto]
			probedProto[proto] = true

			dc, dcErr := s.ensureOnlineDownloadClient(cand.rel.Protocol, target.series.SeriesType, cand.rel.Indexer, allowProbe, target.series.Tags...)
			if dcErr != nil {
				epTransferErr = dcErr
				if firstDownloaderSkipReason == "" {
					firstDownloaderSkipReason = trimValidationPrefix(dcErr.Error())
				}
				continue
			}

			idxCopy := cand.idx
			subCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			submitted, subErr := SubmitDownloadTask(subCtx, dc, cand.rel, target.series.SeriesType, DownloadSubmitOptions{
				Indexer:    &idxCopy,
				SeriesTags: target.series.Tags,
			})
			cancel()
			if subErr != nil {
				epTransferErr = subErr
				if firstDownloaderSkipReason == "" {
					firstDownloaderSkipReason = trimValidationPrefix(subErr.Error())
				}
				continue
			}

			// Commit grab into workspace under lock
			s.mu.Lock()
			recorded := false
			var grabbedQ model.QueueItem
			for si := range s.state.Workspace.Series {
				if s.state.Workspace.Series[si].ID != target.series.ID {
					continue
				}
				for sj := range s.state.Workspace.Series[si].Seasons {
					for sk := range s.state.Workspace.Series[si].Seasons[sj].Episodes {
						ep := &s.state.Workspace.Series[si].Seasons[sj].Episodes[sk]
						if ep.ID != target.episode.ID {
							continue
						}
						if ep.Status == model.EpisodeUpcoming {
							break
						}
						grabbedQ = s.grabReleaseLocked(si, sj, sk, cand.rel, dc, submitted)
						recorded = true
						if grabbedQ.Status == "completed" && s.state.Workspace.Automation.AutoImportCompleted {
							if cleanup, _, impErr := s.importQueueItemPhysicalLocked(grabbedQ.ID); impErr == nil && cleanup != nil {
								cleanups = append(cleanups, cleanup)
							}
						}
						break
					}
					if recorded {
						break
					}
				}
				break
			}
			s.mu.Unlock()

			if recorded {
				grabbedForEp = true
				if payloadKey != "" {
					submittedPayloads[payloadKey] = true
				}
				grabsByIndexer[cand.idx.ID]++
				if slot, ok := indexerSummarySlotByID[cand.idx.ID]; ok {
					report.IndexerSummaries[slot].GrabbedItems++
				}
				if cur, ok := nextCursors[cand.idx.ID]; ok {
					cur.LastGrabbedItems++
					nextCursors[cand.idx.ID] = cur
				}
				if cand.isUpgrade {
					report.GrabbedUpgradeCount++
				} else {
					report.GrabbedMissingCount++
				}
				report.GrabbedItems = append(report.GrabbedItems, model.RssGrabbedItemSummary{
					SeriesID:       target.series.ID,
					SeriesTitle:    target.series.Title,
					EpisodeID:      target.episode.ID,
					EpisodeCode:    FormatEpisodeCode(target.episode.SeasonNumber, target.episode.EpisodeNumber),
					ReleaseTitle:   cand.rel.Title,
					Indexer:        cand.rel.Indexer,
					Quality:        cand.rel.Quality,
					DownloadClient: dc.Name,
					IsUpgrade:      cand.isUpgrade,
				})
				break
			}
		}

		// Retry-safety: if this wanted episode matched valid RSS items, but could NOT be grabbed because the
		// download client was missing, offline, or rejected submission, do NOT mark its candidates as seen!
		if !grabbedForEp && !skippedByPayloadDedup && epTransferErr != nil {
			for _, cand := range cands {
				if !deferredFingerprints[cand.fingerprint] {
					deferredFingerprints[cand.fingerprint] = true
					deferredByIndexer[cand.idx.ID]++
				}
			}
		}
	}

	for _, c := range cleanups {
		c.run()
	}

	if firstDownloaderSkipReason != "" && (report.GrabbedMissingCount+report.GrabbedUpgradeCount) == 0 && report.MatchedEpisodes > 0 {
		report.SkippedDownloaderReason = firstDownloaderSkipReason
	}
	report.DeferredRetryItems = len(deferredFingerprints)

	// Clear ETag/LastModified on any indexer with deferred retry items so the next sync fetches 200 OK instead of 304
	for idxID, defCnt := range deferredByIndexer {
		if defCnt > 0 {
			if cur, ok := nextCursors[idxID]; ok {
				cur.ETag = ""
				cur.LastModified = ""
				nextCursors[idxID] = cur
			}
		}
	}

	// Merge non-deferred pendingSeen entries into bounded SeenItems cache
	for fp, entry := range pendingSeen {
		if deferredFingerprints[fp] {
			continue
		}
		seenMap[fp] = entry
	}
	mergedSeen := make([]model.RssSeenItem, 0, len(seenMap))
	for _, entry := range seenMap {
		if deferredFingerprints[entry.Fingerprint] {
			continue
		}
		mergedSeen = append(mergedSeen, entry)
	}
	sort.SliceStable(mergedSeen, func(i, j int) bool {
		if mergedSeen[i].SeenAtUnix != mergedSeen[j].SeenAtUnix {
			return mergedSeen[i].SeenAtUnix > mergedSeen[j].SeenAtUnix
		}
		return mergedSeen[i].Fingerprint < mergedSeen[j].Fingerprint
	})
	if len(mergedSeen) > maxRssSeenItems {
		mergedSeen = mergedSeen[:maxRssSeenItems]
	}

	report.DurationMs = int(time.Since(start).Milliseconds())
	if report.DurationMs < 1 {
		report.DurationMs = 1
	}

	resultMsg := formatRssSyncResultSummary(report, airedFlipped)

	// Step 5: Persist updated indexer health, RSS incremental cursors/seen cache, and ScheduledTasks status
	s.mu.Lock()
	for i := range s.state.Workspace.Indexers {
		id := s.state.Workspace.Indexers[i].ID
		if upd, ok := idxStatusUpdates[id]; ok {
			s.state.Workspace.Indexers[i].Status = upd.status
			s.state.Workspace.Indexers[i].LatencyMs = upd.latencyMs
			s.state.Workspace.Indexers[i].LastCheckedAt = nowLabel
			s.state.Workspace.Indexers[i].LastMessage = upd.message
		}
	}
	s.state.Workspace.RssSync = model.RssSyncState{
		LastSyncUnix:              nowUnix,
		LibraryMonitorChangedUnix: s.state.Workspace.RssSync.LibraryMonitorChangedUnix,
		SeenItemsCount:            len(mergedSeen),
		Cursors:                   nextCursors,
		SeenItems:                 mergedSeen,
		LastReport:                &report,
	}
	for i := range s.state.Workspace.ScheduledTasks {
		if s.state.Workspace.ScheduledTasks[i].ID == "task-rss-sync" {
			s.state.Workspace.ScheduledTasks[i].LastRunAt = nowLabel
			s.state.Workspace.ScheduledTasks[i].LastResult = resultMsg
			s.state.Workspace.ScheduledTasks[i].Running = false
			break
		}
	}
	err := s.persistLocked()
	s.mu.Unlock()
	s.recordScheduledTaskRun("task-rss-sync", time.Now())
	if err != nil {
		return report, "", err
	}

	s.broadcastState("workspace_updated", map[string]any{
		"task":      "task-rss-sync",
		"result":    resultMsg,
		"rssReport": report,
	})
	return report, resultMsg, nil
}

func formatRssSyncResultSummary(r model.RssSyncReport, airedFlipped int) string {
	totalGrabbed := r.GrabbedMissingCount + r.GrabbedUpgradeCount

	if r.SucceededIndexers == 0 && r.FailedIndexers > 0 {
		return fmt.Sprintf("轮询 %d 个 RSS 索引器全部失败，请检查网络或代理设置", r.EnabledRssIndexers)
	}

	var feedPart string
	switch {
	case r.NotModifiedIndexers == r.SucceededIndexers && r.SucceededIndexers > 0:
		feedPart = fmt.Sprintf("全部 %d 个在线源无新发布 (HTTP 304)", r.SucceededIndexers)
	case r.SkippedSeenItems > 0:
		feedPart = fmt.Sprintf("新增 %d 条 / 跳过已读 %d 条", r.IncrementalNewItems, r.SkippedSeenItems)
	default:
		feedPart = fmt.Sprintf("解析 %d 条增量发布", r.IncrementalNewItems)
	}

	if r.SkippedDownloaderReason != "" && totalGrabbed == 0 && r.MatchedEpisodes > 0 {
		return fmt.Sprintf(
			"已轮询 %d/%d 个 RSS 索引器（%s，命中 %d 集），但因下载器不可用跳过自动抓取：%s",
			r.SucceededIndexers,
			r.EnabledRssIndexers,
			feedPart,
			r.MatchedEpisodes,
			r.SkippedDownloaderReason,
		)
	}

	grabPart := fmt.Sprintf("新增自动抓取 %d 集", totalGrabbed)
	if totalGrabbed > 0 && r.GrabbedUpgradeCount > 0 && r.GrabbedMissingCount > 0 {
		grabPart = fmt.Sprintf("自动抓取 %d 集（补缺 %d 集 + 画质洗版 %d 集）", totalGrabbed, r.GrabbedMissingCount, r.GrabbedUpgradeCount)
	} else if totalGrabbed > 0 && r.GrabbedUpgradeCount > 0 {
		grabPart = fmt.Sprintf("自动抓取画质洗版 %d 集", r.GrabbedUpgradeCount)
	}

	extra := ""
	if airedFlipped > 0 {
		extra = fmt.Sprintf("，自动转入今日开播 %d 集", airedFlipped)
	}
	if r.FailedIndexers > 0 {
		extra += fmt.Sprintf("（%d 个源连接失败）", r.FailedIndexers)
	}

	return fmt.Sprintf(
		"已轮询 %d/%d 个 RSS 索引器（%s），%s%s",
		r.SucceededIndexers,
		r.EnabledRssIndexers,
		feedPart,
		grabPart,
		extra,
	)
}
