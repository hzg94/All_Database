package engine

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"jumai/internal/indexer"
	"jumai/internal/model"
	"jumai/internal/store"
)

// isLegacyFakeSeedIndexer identifies the 4 placeholder fake indexers shipped in the original prototype.
func isLegacyFakeSeedIndexer(idx model.Indexer) bool {
	lowerID := strings.ToLower(strings.TrimSpace(idx.ID))
	lowerURL := strings.ToLower(strings.TrimSpace(idx.URL))

	if u, err := url.Parse(idx.URL); err == nil {
		host := strings.ToLower(u.Hostname())
		if strings.HasSuffix(host, ".local") && (lowerID == "idx-mteam" || lowerID == "idx-prowlarr-hd" || strings.Contains(host, "m-team.local") || strings.Contains(host, "prowlarr.local")) {
			return true
		}
	}
	if strings.Contains(lowerURL, "nyaa.si/api/torznab") || (lowerID == "idx-nyaa" && strings.Contains(strings.ToLower(idx.APIPath), "torznab")) {
		return true
	}
	if lowerID == "idx-nzbgeek" && strings.Contains(lowerURL, "api.nzbgeek.info") && strings.TrimSpace(idx.APIKey) == "" {
		return true
	}
	return false
}

// MigrateLegacyFakeIndexers upgrades prototype fake indexers (.local / fake nyaa torznab / keyless nzbgeek)
// ONLY when legacy prototype entries were present, never forcibly refilling an intentionally emptied indexer list.
func MigrateLegacyFakeIndexers(ws *model.WorkspaceSnapshot) bool {
	changed := false

	kept := make([]model.Indexer, 0, len(ws.Indexers))
	removedFake := false
	for _, ix := range ws.Indexers {
		if isLegacyFakeSeedIndexer(ix) {
			removedFake = true
			changed = true
			continue
		}
		kept = append(kept, NormalizeIndexer(ix))
	}

	if removedFake {
		existingIDs := make(map[string]bool, len(kept))
		existingURLs := make(map[string]bool, len(kept))
		for _, k := range kept {
			existingIDs[k.ID] = true
			existingURLs[strings.ToLower(strings.TrimRight(k.URL, "/"))] = true
		}
		merged := make([]model.Indexer, 0, len(store.DefaultRealIndexers())+len(kept))
		for _, def := range store.DefaultRealIndexers() {
			normDef := NormalizeIndexer(def)
			urlKey := strings.ToLower(strings.TrimRight(normDef.URL, "/"))
			if !existingIDs[normDef.ID] && !existingURLs[urlKey] {
				merged = append(merged, normDef)
				changed = true
			}
		}
		merged = append(merged, kept...)
		ws.Indexers = merged
	} else {
		ws.Indexers = kept
	}

	if cleanLegacySeedWorkspaceData(ws) {
		changed = true
	}

	return changed
}

var legacyFakeSeriesIDs = map[string]bool{
	"ser-deep-orbit": true,
	"ser-nordic-fog": true,
	"ser-clockwork":  true,
	"ser-kitchen":    true,
	"ser-aether":     true,
	"ser-desert":     true,
}

var legacyFakeDownloadClientIDs = map[string]bool{
	"dc-qb":  true,
	"dc-tr":  true,
	"dc-sab": true,
}

var legacyFakeHistoryIDs = map[string]bool{
	"hist-2": true,
	"hist-3": true,
	"hist-4": true,
}

var legacyFakeBlocklistIDs = map[string]bool{
	"blk-1": true,
	"blk-2": true,
}

var legacyFakeCatalogIDs = map[string]bool{
	"cat-threshold":             true,
	"cat-winter-station":        true,
	"cat-silk-railway":          true,
	"cat-starlight-mech":        true,
	"cat-glass-court":           true,
	"cat-harbor-jazz":           true,
	"cat-quantum-garden":        true,
	"cat-paper-lantern":         true,
	"cat-real-frieren":          true,
	"cat-real-dandadan":         true,
	"cat-real-dungeon-meshi":    true,
	"cat-real-apocalypse-hotel": true,
}

var legacyFakeNotificationIDs = map[string]bool{
	"ntf-seed-1": true,
	"ntf-seed-2": true,
}

var legacyFakeTaskResults = map[string]bool{
	"已扫描 3 个在线索引器，队列正常":   true,
	"全部入库分集命名符合当前模板规范":    true,
	"已校验 6 部剧集与 3 个存储根目录": true,
	"发现 1 项索引器警告":         true,
	"自动重命名巡检已就绪":          true,
}

func cleanLegacySeedWorkspaceData(ws *model.WorkspaceSnapshot) bool {
	changed := false

	cleanSeries := make([]model.Series, 0, len(ws.Series))
	for _, s := range ws.Series {
		if legacyFakeSeriesIDs[s.ID] {
			changed = true
			continue
		}
		cleanSeries = append(cleanSeries, s)
	}
	ws.Series = cleanSeries

	cleanClients := make([]model.DownloadClient, 0, len(ws.DownloadClients))
	for _, c := range ws.DownloadClients {
		if legacyFakeDownloadClientIDs[c.ID] {
			changed = true
			continue
		}
		cleanClients = append(cleanClients, c)
	}
	ws.DownloadClients = cleanClients

	cleanHistory := make([]model.HistoryRecord, 0, len(ws.History))
	for _, h := range ws.History {
		if legacyFakeHistoryIDs[h.ID] {
			changed = true
			continue
		}
		cleanHistory = append(cleanHistory, h)
	}
	ws.History = cleanHistory

	cleanBlocklist := make([]model.BlocklistItem, 0, len(ws.Blocklist))
	for _, b := range ws.Blocklist {
		if legacyFakeBlocklistIDs[b.ID] {
			changed = true
			continue
		}
		cleanBlocklist = append(cleanBlocklist, b)
	}
	ws.Blocklist = cleanBlocklist

	cleanCatalog := make([]model.CatalogSeriesItem, 0, len(ws.Catalog))
	for _, c := range ws.Catalog {
		if legacyFakeCatalogIDs[c.CatalogID] {
			changed = true
			continue
		}
		cleanCatalog = append(cleanCatalog, c)
	}
	ws.Catalog = cleanCatalog

	cleanNotifs := make([]model.NotificationItem, 0, len(ws.Notifications))
	for _, n := range ws.Notifications {
		if legacyFakeNotificationIDs[n.ID] {
			changed = true
			continue
		}
		cleanNotifs = append(cleanNotifs, n)
	}
	ws.Notifications = cleanNotifs

	for i := range ws.ScheduledTasks {
		if legacyFakeTaskResults[ws.ScheduledTasks[i].LastResult] {
			ws.ScheduledTasks[i].LastRunAt = "尚未运行"
			ws.ScheduledTasks[i].LastResult = "等待首次执行"
			changed = true
		}
	}

	return changed
}

// EvaluateLiveReleaseRejections evaluates blocklist, quality profile, and seeder rules on real release items.
// For pure RSS indexers that do not expose tracker seeder counts (SeedersKnown == false), seeder threshold is skipped.
func EvaluateLiveReleaseRejections(
	rel model.ReleaseCandidate,
	minSeeders int,
	profile *model.QualityProfile,
	blocklist []model.BlocklistItem,
	currentQuality model.QualityTier,
) []string {
	idx := model.Indexer{
		Name:           rel.Indexer,
		Protocol:       rel.Protocol,
		MinimumSeeders: minSeeders,
	}
	return EvaluateLiveReleaseWithIndexer(rel, idx, minSeeders, profile, blocklist, "", currentQuality, time.Now().Unix())
}

// EvaluateLiveReleaseWithIndexer evaluates a live search release against all indexer-level rules
// (actionable download payload, series/InfoHash blocklist, MinimumSeeders, FreeleechOnly, RequiredFlags, UsenetDelayMinutes)
// and QualityProfile rules, keeping interactive & automatic search 100% consistent with RSS sync.
func EvaluateLiveReleaseWithIndexer(
	rel model.ReleaseCandidate,
	idx model.Indexer,
	globalMinSeeders int,
	profile *model.QualityProfile,
	blocklist []model.BlocklistItem,
	seriesID string,
	currentQuality model.QualityTier,
	nowUnix int64,
) []string {
	outcome := EvaluateRssReleaseCandidate(
		rel,
		idx,
		globalMinSeeders,
		profile,
		blocklist,
		seriesID,
		currentQuality,
		nowUnix,
	)
	if len(outcome.Rejections) == 0 {
		return []string{}
	}
	return outcome.Rejections
}

func clampIndexerTimeout(timeoutSeconds int) time.Duration {
	sec := timeoutSeconds
	if sec <= 0 {
		sec = 12
	} else if sec < 5 {
		sec = 5
	} else if sec > 60 {
		sec = 60
	}
	return time.Duration(sec) * time.Second
}

func clampIndexerQueryLimit(queryLimit, defaultLimit int) int {
	if queryLimit > 0 {
		if queryLimit > 100 {
			return 100
		}
		return queryLimit
	}
	return defaultLimit
}

// SearchLiveReleases queries all active indexers concurrently over real HTTP and scores the returned candidates.
// It NEVER fabricates fake releases.
func SearchLiveReleases(
	ctx context.Context,
	series model.Series,
	episode model.Episode,
	customQuery string,
	profile *model.QualityProfile,
	indexers []model.Indexer,
	blocklist []model.BlocklistItem,
	minSeeders int,
	forAuto bool,
) ([]model.ReleaseCandidate, []model.IndexerQueryDiag, string) {
	active := make([]model.Indexer, 0, len(indexers))
	for _, rawIdx := range indexers {
		idx := NormalizeIndexer(rawIdx)
		if forAuto && idx.EnableAutomaticSearch {
			active = append(active, idx)
		} else if !forAuto && idx.EnableInteractiveSearch {
			active = append(active, idx)
		}
	}
	sort.Slice(active, func(i, j int) bool {
		return active[i].Priority < active[j].Priority
	})

	trimmedCustom := strings.TrimSpace(customQuery)
	browseLatestRSS := trimmedCustom == "__rss__"
	displayQuery := trimmedCustom
	if browseLatestRSS {
		displayQuery = ""
	} else if displayQuery == "" {
		displayQuery = indexer.BuildEpisodeQuery(series, episode, false)
	}

	if len(active) == 0 {
		return []model.ReleaseCandidate{}, []model.IndexerQueryDiag{}, displayQuery
	}

	type idxOutcome struct {
		idx  model.Indexer
		res  indexer.SearchResult
		diag model.IndexerQueryDiag
	}

	outcomes := make([]idxOutcome, len(active))
	var wg sync.WaitGroup
	for i, ix := range active {
		wg.Add(1)
		go func(slot int, targetIdx model.Indexer) {
			defer wg.Done()
			q := trimmedCustom
			if browseLatestRSS {
				q = ""
			} else if q == "" {
				q = indexer.BuildEpisodeQuery(series, episode, indexer.PrefersCJKQuery(targetIdx))
			}

			defaultLimit := 35
			if forAuto {
				defaultLimit = 25
			}
			limit := clampIndexerQueryLimit(targetIdx.QueryLimit, defaultLimit)
			idxCtx, cancel := context.WithTimeout(ctx, clampIndexerTimeout(targetIdx.TimeoutSeconds))
			defer cancel()

			res, err := indexer.Search(idxCtx, targetIdx, indexer.SearchRequest{
				Query:      q,
				Year:       series.Year,
				MediaType:  series.MediaType,
				ImdbID:     series.ImdbID,
				Season:     episode.SeasonNumber,
				Episode:    episode.EpisodeNumber,
				SeriesType: series.SeriesType,
				Limit:      limit,
			})
			diag := model.IndexerQueryDiag{
				IndexerID:      targetIdx.ID,
				IndexerName:    targetIdx.Name,
				Implementation: string(indexer.DetectKind(targetIdx)),
				Query:          q,
				Endpoint:       res.Endpoint,
				Count:          len(res.Releases),
				LatencyMs:      res.LatencyMs,
				OK:             err == nil,
			}
			if err != nil {
				diag.Message = err.Error()
			} else {
				diag.Message = fmt.Sprintf("返回 %d 条真实结果", len(res.Releases))
			}
			outcomes[slot] = idxOutcome{
				idx:  targetIdx,
				res:  res,
				diag: diag,
			}
		}(i, ix)
	}
	wg.Wait()

	var currentQuality model.QualityTier
	if episode.Status == model.EpisodeDownloaded {
		currentQuality = episode.Quality
	}

	nowUnix := time.Now().Unix()
	diags := make([]model.IndexerQueryDiag, 0, len(outcomes))
	dedup := make(map[string]int)
	merged := make([]model.ReleaseCandidate, 0, 64)

	for _, out := range outcomes {
		diags = append(diags, out.diag)
		if !out.diag.OK {
			continue
		}

		for _, rel := range out.res.Releases {
			exactEpMatch := indexer.MatchesEpisode(rel.Title, series, episode)
			if forAuto && !exactEpMatch {
				continue
			}

			rel.Rejections = EvaluateLiveReleaseWithIndexer(
				rel,
				out.idx,
				minSeeders,
				profile,
				blocklist,
				series.ID,
				currentQuality,
				nowUnix,
			)
			if currentQuality != "" && model.QualityRank[rel.Quality] > model.QualityRank[currentQuality] {
				rel.IsUpgrade = true
			}

			qRank := model.QualityRank[rel.Quality]
			seedBonus := minInt(rel.Seeders, 120)
			if !rel.SeedersKnown {
				seedBonus = 25 // Neutral bonus for pure RSS sources without tracker peer scrape
			}
			score := qRank*100 + seedBonus - out.idx.Priority
			if profile != nil {
				if rel.Quality == profile.Cutoff {
					score += 250
				}
				score += ScoreReleaseLanguageBonus(rel, profile)
			}
			if rel.Freeleech {
				score += 40
			}
			if exactEpMatch {
				score += 180
			}
			if len(rel.Rejections) > 0 {
				score -= 1000
			}
			rel.Score = score

			key := NormalizeInfoHash(rel.InfoHash)
			if key == "" && rel.MagnetURL != "" {
				key = NormalizeInfoHash(indexer.ExtractInfoHashFromMagnet(rel.MagnetURL))
			}
			if key == "" {
				key = strings.ToLower(strings.TrimSpace(rel.Title))
			}
			if existingPos, seen := dedup[key]; seen {
				if rel.Score > merged[existingPos].Score {
					merged[existingPos] = rel
				}
				continue
			}
			dedup[key] = len(merged)
			merged = append(merged, rel)
		}
	}

	sort.SliceStable(merged, func(i, j int) bool {
		return merged[i].Score > merged[j].Score
	})
	return merged, diags, displayQuery
}

// ListInteractiveReleasesWithQuery performs a live interactive search across enabled indexers with optional custom query override.
func (s *Service) ListInteractiveReleasesWithQuery(seriesID, episodeID, customQuery string) ([]model.ReleaseCandidate, []model.IndexerQueryDiag, string, error) {
	s.mu.RLock()
	var (
		foundSer *model.Series
		foundEp  *model.Episode
		prof     *model.QualityProfile
	)
	for i := range s.state.Workspace.Series {
		if s.state.Workspace.Series[i].ID != seriesID {
			continue
		}
		serCopy := s.state.Workspace.Series[i]
		foundSer = &serCopy
		if p := s.findProfileLocked(serCopy.QualityProfileID); p != nil {
			pCopy := *p
			prof = &pCopy
		}
		for _, season := range serCopy.Seasons {
			for _, ep := range season.Episodes {
				if ep.ID == episodeID {
					epCopy := ep
					foundEp = &epCopy
					break
				}
			}
		}
		break
	}
	indexersCopy := append([]model.Indexer(nil), s.state.Workspace.Indexers...)
	blocklistCopy := append([]model.BlocklistItem(nil), s.state.Workspace.Blocklist...)
	minSeeders := s.state.Workspace.Automation.MinSeeders
	s.mu.RUnlock()

	if foundSer == nil || foundEp == nil {
		return nil, nil, "", ErrNotFound
	}

	cands, diags, effectiveQuery := SearchLiveReleases(
		context.Background(),
		*foundSer,
		*foundEp,
		customQuery,
		prof,
		indexersCopy,
		blocklistCopy,
		minSeeders,
		false,
	)
	return cands, diags, effectiveQuery, nil
}

// PreviewIndexer fetches live RSS / search items directly from a single configured indexer for real-time inspection in Settings.
func (s *Service) PreviewIndexer(id, query string) ([]model.ReleaseCandidate, model.IndexerQueryDiag, error) {
	s.mu.RLock()
	var target *model.Indexer
	for i := range s.state.Workspace.Indexers {
		if s.state.Workspace.Indexers[i].ID == id {
			cp := NormalizeIndexer(s.state.Workspace.Indexers[i])
			target = &cp
			break
		}
	}
	s.mu.RUnlock()

	if target == nil {
		return nil, model.IndexerQueryDiag{}, ErrNotFound
	}

	ctx, cancel := context.WithTimeout(context.Background(), clampIndexerTimeout(target.TimeoutSeconds))
	defer cancel()

	res, err := indexer.Search(ctx, *target, indexer.SearchRequest{
		Query: strings.TrimSpace(query),
		Limit: clampIndexerQueryLimit(target.QueryLimit, 30),
	})
	diag := model.IndexerQueryDiag{
		IndexerID:      target.ID,
		IndexerName:    target.Name,
		Implementation: string(indexer.DetectKind(*target)),
		Query:          strings.TrimSpace(query),
		Endpoint:       res.Endpoint,
		Count:          len(res.Releases),
		LatencyMs:      res.LatencyMs,
		OK:             err == nil,
	}
	if err != nil {
		diag.Message = err.Error()
		return []model.ReleaseCandidate{}, diag, nil
	}
	diag.Message = fmt.Sprintf("实时获取到 %d 条真实索引记录 (%d ms)", len(res.Releases), res.LatencyMs)

	// Persist fresh online latency & timestamp
	s.mu.Lock()
	for i := range s.state.Workspace.Indexers {
		if s.state.Workspace.Indexers[i].ID == id {
			s.state.Workspace.Indexers[i].Status = "online"
			s.state.Workspace.Indexers[i].LatencyMs = res.LatencyMs
			s.state.Workspace.Indexers[i].LastCheckedAt = FormatLocalTimestamp(time.Now())
			s.state.Workspace.Indexers[i].LastMessage = diag.Message
			_ = s.persistLocked()
			break
		}
	}
	s.mu.Unlock()

	return res.Releases, diag, nil
}

// TestIndexerConfig tests an unsaved draft indexer configuration strictly over real HTTP.
func (s *Service) TestIndexerConfig(draft model.Indexer) (bool, int, string, string, []string, error) {
	s.mu.RLock()
	if draft.ID != "" && draft.APIKey == "" {
		for _, existing := range s.state.Workspace.Indexers {
			if existing.ID == draft.ID {
				draft.APIKey = existing.APIKey
				break
			}
		}
	}
	s.mu.RUnlock()

	if strings.TrimSpace(draft.HttpProxy) != "" {
		if _, _, err := indexer.NormalizeProxyURL(draft.HttpProxy); err != nil {
			return false, 0, fmt.Sprintf("HTTP 代理地址无效：%v", err), "", nil, nil
		}
	}

	norm := NormalizeIndexer(draft)
	ctx, cancel := context.WithTimeout(context.Background(), clampIndexerTimeout(norm.TimeoutSeconds))
	defer cancel()
	ok, ms, detail, resolvedURL, caps := indexer.TestConnection(ctx, norm)
	return ok, ms, detail, resolvedURL, caps, nil
}

// TestAllIndexers probes every configured indexer concurrently over real HTTP and persists their real status & latency.
func (s *Service) TestAllIndexers() (onlineCount int, totalCount int, err error) {
	s.mu.RLock()
	list := make([]model.Indexer, len(s.state.Workspace.Indexers))
	copy(list, s.state.Workspace.Indexers)
	s.mu.RUnlock()

	totalCount = len(list)
	if totalCount == 0 {
		return 0, 0, nil
	}

	type probeRes struct {
		id     string
		ok     bool
		ms     int
		detail string
	}
	results := make([]probeRes, totalCount)
	ctx, cancel := context.WithTimeout(context.Background(), 14*time.Second)
	defer cancel()

	var wg sync.WaitGroup
	for i, ix := range list {
		wg.Add(1)
		go func(slot int, target model.Indexer) {
			defer wg.Done()
			norm := NormalizeIndexer(target)
			ok, ms, detail, _, _ := indexer.TestConnection(ctx, norm)
			results[slot] = probeRes{id: target.ID, ok: ok, ms: ms, detail: detail}
		}(i, ix)
	}
	wg.Wait()

	nowLabel := FormatLocalTimestamp(time.Now())
	byID := make(map[string]probeRes, totalCount)
	for _, r := range results {
		byID[r.id] = r
		if r.ok {
			onlineCount++
		}
	}

	s.mu.Lock()
	for i := range s.state.Workspace.Indexers {
		if r, ok := byID[s.state.Workspace.Indexers[i].ID]; ok {
			if r.ok {
				s.state.Workspace.Indexers[i].Status = "online"
				s.state.Workspace.Indexers[i].LatencyMs = r.ms
			} else {
				s.state.Workspace.Indexers[i].Status = "offline"
				s.state.Workspace.Indexers[i].LatencyMs = r.ms
			}
			s.state.Workspace.Indexers[i].LastCheckedAt = nowLabel
			s.state.Workspace.Indexers[i].LastMessage = r.detail
		}
	}
	err = s.persistLocked()
	s.mu.Unlock()
	if err == nil {
		s.broadcastState("workspace_updated", nil)
	}
	return onlineCount, totalCount, err
}

// ListPublicIndexerPresets returns all built-in real public indexer presets with normalized defaults.
func (s *Service) ListPublicIndexerPresets() []model.PublicIndexerPreset {
	presets := store.PublicIndexerPresets()
	for i := range presets {
		presets[i].Indexer = NormalizeIndexer(presets[i].Indexer)
		presets[i].Indexer.Status = "unverified"
	}
	return presets
}

func selectAndPreparePublicPresets(presetIDs []string, httpProxy, proxyScope string, defaultRecommended bool) ([]model.PublicIndexerPreset, error) {
	trimmedProxy := strings.TrimSpace(httpProxy)
	scope := strings.ToLower(strings.TrimSpace(proxyScope))
	if scope == "" {
		scope = "recommended"
	}
	var normalizedProxy string
	if trimmedProxy != "" && scope != "none" {
		_, p, err := indexer.NormalizeProxyURL(trimmedProxy)
		if err != nil {
			return nil, fmt.Errorf("%w: HTTP 代理地址无效：%v", ErrValidation, err)
		}
		normalizedProxy = p
	}

	allPresets := store.PublicIndexerPresets()
	wanted := make(map[string]bool, len(presetIDs))
	for _, id := range presetIDs {
		if clean := strings.TrimSpace(id); clean != "" {
			wanted[clean] = true
		}
	}
	if len(wanted) == 0 {
		if !defaultRecommended {
			return nil, fmt.Errorf("%w: 请至少勾选一个公开索引源", ErrValidation)
		}
		for _, p := range allPresets {
			if p.Recommended {
				wanted[p.ID] = true
			}
		}
	}

	selected := make([]model.PublicIndexerPreset, 0, len(wanted))
	for _, p := range allPresets {
		if !wanted[p.ID] {
			continue
		}
		ix := NormalizeIndexer(p.Indexer)
		ix.Status = "unverified"
		switch scope {
		case "none":
			ix.HttpProxy = ""
		case "all":
			ix.HttpProxy = normalizedProxy
		default:
			if p.NeedsProxy {
				ix.HttpProxy = normalizedProxy
			} else {
				ix.HttpProxy = ""
			}
		}
		p.Indexer = ix
		selected = append(selected, p)
	}
	if len(selected) == 0 {
		return nil, fmt.Errorf("%w: 未匹配到有效的公开源预设 ID", ErrValidation)
	}
	return selected, nil
}

// ProbePublicIndexerPresets executes concurrent real HTTP handshakes against selected presets without persisting them.
func (s *Service) ProbePublicIndexerPresets(presetIDs []string, httpProxy, proxyScope string) ([]model.PublicIndexerProbeOutcome, int, error) {
	selected, err := selectAndPreparePublicPresets(presetIDs, httpProxy, proxyScope, false)
	if err != nil {
		return nil, 0, err
	}

	outcomes := make([]model.PublicIndexerProbeOutcome, len(selected))
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	var wg sync.WaitGroup
	for i, preset := range selected {
		wg.Add(1)
		go func(slot int, p model.PublicIndexerPreset) {
			defer wg.Done()
			ok, ms, detail, resolvedURL, caps := indexer.TestConnection(ctx, p.Indexer)
			st := "offline"
			if ok {
				st = "online"
			}
			outcomes[slot] = model.PublicIndexerProbeOutcome{
				ID:           p.ID,
				Name:         p.Indexer.Name,
				OK:           ok,
				Status:       st,
				LatencyMs:    ms,
				Detail:       detail,
				ResolvedURL:  resolvedURL,
				Capabilities: caps,
			}
		}(i, preset)
	}
	wg.Wait()

	onlineCount := 0
	for _, o := range outcomes {
		if o.OK {
			onlineCount++
		}
	}
	return outcomes, onlineCount, nil
}

// LoadPublicIndexerPresets imports or updates selected public indexer presets and performs concurrent real HTTP probing.
func (s *Service) LoadPublicIndexerPresets(presetIDs []string, httpProxy, proxyScope string, probeLive bool) (addedCount int, updatedCount int, onlineCount int, outcomes []model.PublicIndexerProbeOutcome, err error) {
	selected, err := selectAndPreparePublicPresets(presetIDs, httpProxy, proxyScope, true)
	if err != nil {
		return 0, 0, 0, nil, err
	}

	outcomes = make([]model.PublicIndexerProbeOutcome, len(selected))
	nowLabel := FormatLocalTimestamp(time.Now())

	if probeLive {
		ctx, cancel := context.WithTimeout(context.Background(), 14*time.Second)
		defer cancel()
		var wg sync.WaitGroup
		for i := range selected {
			wg.Add(1)
			go func(slot int) {
				defer wg.Done()
				p := &selected[slot]
				ok, ms, detail, resolvedURL, caps := indexer.TestConnection(ctx, p.Indexer)
				if ok {
					p.Indexer.Status = "online"
				} else {
					p.Indexer.Status = "offline"
				}
				p.Indexer.LatencyMs = ms
				p.Indexer.LastCheckedAt = nowLabel
				p.Indexer.LastMessage = detail
				outcomes[slot] = model.PublicIndexerProbeOutcome{
					ID:           p.ID,
					Name:         p.Indexer.Name,
					OK:           ok,
					Status:       p.Indexer.Status,
					LatencyMs:    ms,
					Detail:       detail,
					ResolvedURL:  resolvedURL,
					Capabilities: caps,
				}
			}(i)
		}
		wg.Wait()
	} else {
		for i := range selected {
			p := &selected[i]
			p.Indexer.Status = "unverified"
			p.Indexer.LatencyMs = 0
			p.Indexer.LastCheckedAt = ""
			p.Indexer.LastMessage = "尚未执行握手探测"
			outcomes[i] = model.PublicIndexerProbeOutcome{
				ID:     p.ID,
				Name:   p.Indexer.Name,
				OK:     false,
				Status: "unverified",
				Detail: p.Indexer.LastMessage,
			}
		}
	}

	for _, o := range outcomes {
		if o.OK {
			onlineCount++
		}
	}

	normURLKey := func(raw string) string {
		return strings.ToLower(strings.TrimRight(strings.TrimSpace(raw), "/"))
	}

	s.mu.Lock()
	for _, p := range selected {
		incoming := p.Indexer
		matchedIdx := -1
		incomingURL := normURLKey(incoming.URL)
		for idxPos, existing := range s.state.Workspace.Indexers {
			if existing.ID == incoming.ID || (incomingURL != "" && normURLKey(existing.URL) == incomingURL) {
				matchedIdx = idxPos
				break
			}
		}
		if matchedIdx >= 0 {
			prev := s.state.Workspace.Indexers[matchedIdx]
			incoming.ID = prev.ID
			if prev.DownloadClientID != "" && incoming.DownloadClientID == "" {
				incoming.DownloadClientID = prev.DownloadClientID
			}
			s.state.Workspace.Indexers[matchedIdx] = incoming
			updatedCount++
		} else {
			s.state.Workspace.Indexers = append(s.state.Workspace.Indexers, incoming)
			addedCount++
		}
	}
	sort.SliceStable(s.state.Workspace.Indexers, func(i, j int) bool {
		return s.state.Workspace.Indexers[i].Priority < s.state.Workspace.Indexers[j].Priority
	})
	s.pushNotificationLocked(
		"system",
		"公开索引源导入与真实握手完成",
		fmt.Sprintf("新增 %d 个、更新 %d 个公开源，真实握手在线 %d/%d 个", addedCount, updatedCount, onlineCount, len(selected)),
		"",
	)
	err = s.persistLocked()
	s.mu.Unlock()
	if err == nil {
		s.broadcastState("workspace_updated", nil)
	}
	return addedCount, updatedCount, onlineCount, outcomes, err
}
