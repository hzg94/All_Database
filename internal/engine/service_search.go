package engine

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"jumai/internal/model"
	"jumai/internal/security"
)

// ============================================================================
// Release Search, Grab & Queue / Import Automation
// ============================================================================

func (s *Service) findProfileLocked(id string) *model.QualityProfile {
	for i := range s.state.Workspace.QualityProfiles {
		if s.state.Workspace.QualityProfiles[i].ID == id {
			return &s.state.Workspace.QualityProfiles[i]
		}
	}
	return nil
}

func trimValidationPrefix(msg string) string {
	return strings.TrimPrefix(msg, ErrValidation.Error()+": ")
}

func normalizeReleaseProtocol(protocol string) string {
	if strings.EqualFold(strings.TrimSpace(protocol), "Usenet") {
		return "Usenet"
	}
	return "Torrent"
}

func filterDownloadClientsForProtocol(clients []model.DownloadClient, wantProto string) (enabledAll, protoMatched []model.DownloadClient) {
	for _, raw := range clients {
		if !raw.Enabled {
			continue
		}
		c := NormalizeDownloadClient(raw)
		enabledAll = append(enabledAll, c)
		if wantProto == "" || c.Protocol == wantProto {
			protoMatched = append(protoMatched, c)
		}
	}
	sort.Slice(enabledAll, func(i, j int) bool {
		return enabledAll[i].Priority < enabledAll[j].Priority
	})
	sort.Slice(protoMatched, func(i, j int) bool {
		return protoMatched[i].Priority < protoMatched[j].Priority
	})
	return enabledAll, protoMatched
}

func findIndexerInSliceByName(indexers []model.Indexer, name string) *model.Indexer {
	clean := strings.TrimSpace(name)
	if clean == "" {
		return nil
	}
	for i := range indexers {
		if strings.EqualFold(strings.TrimSpace(indexers[i].Name), clean) {
			cp := NormalizeIndexer(indexers[i])
			return &cp
		}
	}
	return nil
}

func pickPreferredOnlineClient(
	onlinePool []model.DownloadClient,
	indexers []model.Indexer,
	seriesType model.SeriesType,
	indexerName string,
	routingTags ...string,
) model.DownloadClient {
	matchedIx := findIndexerInSliceByName(indexers, indexerName)
	if matchedIx != nil && matchedIx.DownloadClientID != "" {
		for _, c := range onlinePool {
			if c.ID == matchedIx.DownloadClientID {
				return c
			}
		}
	}

	wantTags := make(map[string]bool)
	for _, raw := range routingTags {
		if t := strings.ToLower(strings.TrimSpace(raw)); t != "" {
			wantTags[t] = true
		}
	}
	if matchedIx != nil {
		for _, raw := range matchedIx.Tags {
			if t := strings.ToLower(strings.TrimSpace(raw)); t != "" {
				wantTags[t] = true
			}
		}
	}
	if len(wantTags) > 0 {
		bestIdx := -1
		bestOverlap := 0
		for i, c := range onlinePool {
			overlap := 0
			seenClientTag := make(map[string]bool, len(c.Tags))
			for _, ct := range c.Tags {
				lct := strings.ToLower(strings.TrimSpace(ct))
				if lct != "" && !seenClientTag[lct] && wantTags[lct] {
					seenClientTag[lct] = true
					overlap++
				}
			}
			if overlap > bestOverlap {
				bestOverlap = overlap
				bestIdx = i
			}
		}
		if bestIdx >= 0 {
			return onlinePool[bestIdx]
		}
	}

	if seriesType == model.SeriesAnime {
		for _, c := range onlinePool {
			if c.AnimeCategory != "" || strings.Contains(strings.ToLower(c.Category), "anime") {
				return c
			}
		}
	}
	return onlinePool[0]
}

func summarizeDownloadClientFailures(clients []model.DownloadClient) string {
	for _, c := range clients {
		if strings.TrimSpace(c.LastMessage) != "" {
			return fmt.Sprintf("%s：%s", c.Name, c.LastMessage)
		}
	}
	if len(clients) > 0 {
		return fmt.Sprintf("%s 连接未就绪", clients[0].Name)
	}
	return "连接未就绪"
}

func (s *Service) hasOnlineEnabledClientLocked(protocol string) bool {
	wantProto := ""
	if strings.TrimSpace(protocol) != "" {
		wantProto = normalizeReleaseProtocol(protocol)
	}
	_, protoMatched := filterDownloadClientsForProtocol(s.state.Workspace.DownloadClients, wantProto)
	for _, c := range protoMatched {
		if c.Status == "online" {
			return true
		}
	}
	return false
}

func (s *Service) selectOnlineClientLocked(protocol string, seriesType model.SeriesType, indexerName string, routingTags ...string) (chosen model.DownloadClient, toProbe []model.DownloadClient, needsProbe bool, err error) {
	if len(s.state.Workspace.DownloadClients) == 0 {
		return model.DownloadClient{}, nil, false, fmt.Errorf("%w: 尚未配置任何下载器，无法创建下载任务；请前往「系统设置 → 下载客户端」添加并启用下载器", ErrValidation)
	}
	wantProto := ""
	if strings.TrimSpace(protocol) != "" {
		wantProto = normalizeReleaseProtocol(protocol)
	}
	enabledAll, protoMatched := filterDownloadClientsForProtocol(s.state.Workspace.DownloadClients, wantProto)
	if len(enabledAll) == 0 {
		return model.DownloadClient{}, nil, false, fmt.Errorf("%w: 所有下载器均已停用，无法创建下载任务；请前往「系统设置 → 下载客户端」启用至少一个下载器", ErrValidation)
	}
	if len(protoMatched) == 0 {
		return model.DownloadClient{}, nil, false, fmt.Errorf("%w: 当前没有已启用的 %s 协议下载器，无法创建下载任务；请前往「系统设置 → 下载客户端」配置对应下载器", ErrValidation, wantProto)
	}
	onlinePool := make([]model.DownloadClient, 0, len(protoMatched))
	for _, c := range protoMatched {
		if c.Status == "online" {
			onlinePool = append(onlinePool, c)
		}
	}
	if len(onlinePool) == 0 {
		detail := summarizeDownloadClientFailures(protoMatched)
		if wantProto == "" {
			return model.DownloadClient{}, protoMatched, true, fmt.Errorf("%w: 当前没有连通在线的下载器（%s），无法创建下载任务；请前往「系统设置 → 下载客户端」检查连接状态", ErrValidation, detail)
		}
		return model.DownloadClient{}, protoMatched, true, fmt.Errorf("%w: 当前没有连通在线的 %s 下载器（%s），无法创建下载任务；请前往「系统设置 → 下载客户端」测试并确保下载器在线", ErrValidation, wantProto, detail)
	}
	return pickPreferredOnlineClient(onlinePool, s.state.Workspace.Indexers, seriesType, indexerName, routingTags...), nil, false, nil
}

func (s *Service) probeDownloadClientsLiveAndSave(candidates []model.DownloadClient) {
	if len(candidates) == 0 {
		return
	}
	type probeOutcome struct {
		target model.DownloadClient
		ok     bool
		ms     int
		ver    string
		detail string
	}
	outcomes := make([]probeOutcome, len(candidates))
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()

	var wg sync.WaitGroup
	for i, c := range candidates {
		wg.Add(1)
		go func(slot int, dc model.DownloadClient) {
			defer wg.Done()
			ok, ms, ver, detail := ProbeDownloadClientLive(ctx, dc)
			outcomes[slot] = probeOutcome{
				target: dc,
				ok:     ok,
				ms:     ms,
				ver:    ver,
				detail: detail,
			}
		}(i, c)
	}
	wg.Wait()

	nowLabel := FormatLocalTimestamp(time.Now())
	s.mu.Lock()
	changed := false
	for _, out := range outcomes {
		for i := range s.state.Workspace.DownloadClients {
			cur := &s.state.Workspace.DownloadClients[i]
			if cur.ID != out.target.ID {
				continue
			}
			normCur := NormalizeDownloadClient(*cur)
			if normCur.Host != out.target.Host || normCur.Port != out.target.Port || normCur.Implementation != out.target.Implementation || normCur.UseSSL != out.target.UseSSL {
				break
			}
			nextStatus := "offline"
			nextVer := ""
			if out.ok {
				nextStatus = "online"
				nextVer = out.ver
			}
			if cur.Status != nextStatus || cur.LastMessage != out.detail || cur.ServerVersion != nextVer {
				changed = true
			}
			cur.Status = nextStatus
			cur.LatencyMs = out.ms
			cur.ServerVersion = nextVer
			cur.LastMessage = out.detail
			cur.LastCheckedAt = nowLabel
			break
		}
	}
	if changed {
		_ = s.persistLocked()
	}
	s.mu.Unlock()
	if changed {
		s.broadcastState("workspace_updated", nil)
	}
}

func (s *Service) ensureOnlineDownloadClient(protocol string, seriesType model.SeriesType, indexerName string, allowProbe bool, routingTags ...string) (model.DownloadClient, error) {
	s.mu.RLock()
	chosen, toProbe, needsProbe, err := s.selectOnlineClientLocked(protocol, seriesType, indexerName, routingTags...)
	s.mu.RUnlock()
	if err == nil {
		return chosen, nil
	}
	if !needsProbe || !allowProbe {
		return model.DownloadClient{}, err
	}
	s.probeDownloadClientsLiveAndSave(toProbe)

	s.mu.RLock()
	chosen, _, _, err = s.selectOnlineClientLocked(protocol, seriesType, indexerName, routingTags...)
	s.mu.RUnlock()
	return chosen, err
}

func (s *Service) ListInteractiveReleases(seriesID, episodeID string) ([]model.ReleaseCandidate, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, ser := range s.state.Workspace.Series {
		if ser.ID != seriesID {
			continue
		}
		prof := s.findProfileLocked(ser.QualityProfileID)
		for _, season := range ser.Seasons {
			for _, ep := range season.Episodes {
				if ep.ID == episodeID {
					return GenerateReleaseCandidates(
						ser,
						ep,
						prof,
						s.state.Workspace.Indexers,
						s.state.Workspace.Blocklist,
						s.state.Workspace.Automation.MinSeeders,
						false,
					), nil
				}
			}
		}
	}
	return nil, ErrNotFound
}

func (s *Service) grabReleaseLocked(
	seriesIdx, seasonIdx, epIdx int,
	rel model.ReleaseCandidate,
	client model.DownloadClient,
	submitted SubmittedDownloadTask,
) model.QueueItem {
	ser := &s.state.Workspace.Series[seriesIdx]
	ep := &ser.Seasons[seasonIdx].Episodes[epIdx]

	nowLabel := FormatLocalTimestamp(time.Now())
	qStatus := submitted.Status
	if qStatus == "" {
		if client.InitialState == "paused" {
			qStatus = "paused"
		} else {
			qStatus = "downloading"
		}
	}
	sizeGB := submitted.SizeGB
	if sizeGB <= 0 {
		sizeGB = rel.SizeGB
	}
	infoHash := NormalizeInfoHash(submitted.InfoHash)
	if infoHash == "" {
		infoHash = NormalizeInfoHash(rel.InfoHash)
	}
	extID := strings.TrimSpace(submitted.ExternalID)
	if extID == "" {
		extID = infoHash
	}

	qItem := model.QueueItem{
		ID:               security.GenerateID("q"),
		SeriesID:         ser.ID,
		SeriesTitle:      ser.Title,
		EpisodeID:        ep.ID,
		SeasonNumber:     ep.SeasonNumber,
		EpisodeNumber:    ep.EpisodeNumber,
		EpisodeTitle:     ep.Title,
		ReleaseTitle:     rel.Title,
		Quality:          rel.Quality,
		Protocol:         normalizeReleaseProtocol(rel.Protocol),
		Indexer:          rel.Indexer,
		DownloadClient:   client.Name,
		DownloadClientID: client.ID,
		ExternalID:       extID,
		InfoHash:         infoHash,
		MagnetURL:        strings.TrimSpace(rel.MagnetURL),
		DownloadURL:      strings.TrimSpace(rel.DownloadURL),
		ClientTaskName:   strings.TrimSpace(submitted.Name),
		TaskFiles:        append([]string(nil), submitted.Files...),
		ContentPath:      strings.TrimSpace(submitted.ContentPath),
		SavePath:         strings.TrimSpace(submitted.SavePath),
		ClientState:      strings.TrimSpace(submitted.ClientState),
		SizeGB:           sizeGB,
		Progress:         submitted.Progress,
		SpeedMBps:        submitted.SpeedMBps,
		EtaMinutes:       submitted.EtaMinutes,
		Status:           qStatus,
		AddedAt:          nowLabel,
	}

	// Replace any existing queue item for the same episode
	filteredQ := make([]model.QueueItem, 0, len(s.state.Workspace.Queue)+1)
	filteredQ = append(filteredQ, qItem)
	for _, existing := range s.state.Workspace.Queue {
		if existing.EpisodeID != ep.ID {
			filteredQ = append(filteredQ, existing)
		}
	}
	s.state.Workspace.Queue = filteredQ
	ep.Status = model.EpisodeDownloading

	detail := fmt.Sprintf("从 %s 抓取资源并真实推送至 %s", rel.Indexer, client.Name)
	if extID != "" {
		shortID := extID
		if len(shortID) > 12 {
			shortID = shortID[:12]
		}
		detail = fmt.Sprintf("从 %s 抓取资源并真实推送至 %s (任务标识 %s)", rel.Indexer, client.Name, shortID)
	}

	hist := model.HistoryRecord{
		ID:             security.GenerateID("hist"),
		SeriesID:       ser.ID,
		SeriesTitle:    ser.Title,
		SeasonNumber:   ep.SeasonNumber,
		EpisodeNumber:  ep.EpisodeNumber,
		EpisodeTitle:   ep.Title,
		EventType:      model.HistoryGrabbed,
		Quality:        rel.Quality,
		SourceTitle:    rel.Title,
		Indexer:        rel.Indexer,
		DownloadClient: client.Name,
		Timestamp:      nowLabel,
		Details:        detail,
	}
	s.state.Workspace.History = append([]model.HistoryRecord{hist}, s.state.Workspace.History...)

	code := FormatEpisodeCode(ep.SeasonNumber, ep.EpisodeNumber)
	s.pushNotificationLocked(
		"grab",
		fmt.Sprintf("已抓取《%s》%s", ser.Title, code),
		fmt.Sprintf("%s (%s) 已通过 RPC 推送至 %s", rel.Title, rel.Quality, client.Name),
		ser.ID,
	)
	return qItem
}

func (s *Service) GrabRelease(seriesID, episodeID string, rel model.ReleaseCandidate) (model.QueueItem, error) {
	s.mu.RLock()
	found := false
	var seriesType model.SeriesType
	var seriesTags []string
	matchedIdx := findIndexerInSliceByName(s.state.Workspace.Indexers, rel.Indexer)
	for i := range s.state.Workspace.Series {
		if s.state.Workspace.Series[i].ID != seriesID {
			continue
		}
		seriesType = s.state.Workspace.Series[i].SeriesType
		seriesTags = append([]string(nil), s.state.Workspace.Series[i].Tags...)
		for j := range s.state.Workspace.Series[i].Seasons {
			for k := range s.state.Workspace.Series[i].Seasons[j].Episodes {
				if s.state.Workspace.Series[i].Seasons[j].Episodes[k].ID == episodeID {
					found = true
					break
				}
			}
			if found {
				break
			}
		}
		break
	}
	s.mu.RUnlock()
	if !found {
		return model.QueueItem{}, ErrNotFound
	}

	client, err := s.ensureOnlineDownloadClient(rel.Protocol, seriesType, rel.Indexer, true, seriesTags...)
	if err != nil {
		return model.QueueItem{}, err
	}

	submitCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	submitted, err := SubmitDownloadTask(submitCtx, client, rel, seriesType, DownloadSubmitOptions{
		Indexer:    matchedIdx,
		SeriesTags: seriesTags,
	})
	cancel()
	if err != nil {
		return model.QueueItem{}, err
	}

	var postCleanup *postImportClientCleanup
	s.mu.Lock()
	var createdQ model.QueueItem
	recorded := false
	for i := range s.state.Workspace.Series {
		if s.state.Workspace.Series[i].ID != seriesID {
			continue
		}
		for j := range s.state.Workspace.Series[i].Seasons {
			for k := range s.state.Workspace.Series[i].Seasons[j].Episodes {
				if s.state.Workspace.Series[i].Seasons[j].Episodes[k].ID == episodeID {
					createdQ = s.grabReleaseLocked(i, j, k, rel, client, submitted)
					recorded = true
					if createdQ.Status == "completed" && s.state.Workspace.Automation.AutoImportCompleted {
						if cleanup, _, impErr := s.importQueueItemPhysicalLocked(createdQ.ID); impErr == nil {
							postCleanup = cleanup
						}
					}
					break
				}
			}
			if recorded {
				break
			}
		}
		break
	}
	if !recorded {
		s.mu.Unlock()
		return model.QueueItem{}, ErrNotFound
	}
	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return model.QueueItem{}, err
	}
	s.mu.Unlock()

	if postCleanup != nil {
		postCleanup.run()
	}
	s.broadcastState("workspace_updated", map[string]any{"grabbed": createdQ.ID})
	return createdQ, nil
}

type episodeSearchTarget struct {
	seriesID  string
	episodeID string
}

func (s *Service) autoSearchSingleTarget(target episodeSearchTarget, probedProto map[string]bool) (grabbed bool, releaseTitle string, clientErr error, found bool) {
	s.mu.RLock()
	var (
		serCopy    model.Series
		epCopy     model.Episode
		profCopy   *model.QualityProfile
		idxCopy    []model.Indexer
		blkCopy    []model.BlocklistItem
		minSeeders int
	)
	for i := range s.state.Workspace.Series {
		if s.state.Workspace.Series[i].ID != target.seriesID {
			continue
		}
		for j := range s.state.Workspace.Series[i].Seasons {
			for k := range s.state.Workspace.Series[i].Seasons[j].Episodes {
				if s.state.Workspace.Series[i].Seasons[j].Episodes[k].ID == target.episodeID {
					found = true
					serCopy = s.state.Workspace.Series[i]
					epCopy = s.state.Workspace.Series[i].Seasons[j].Episodes[k]
					if p := s.findProfileLocked(serCopy.QualityProfileID); p != nil {
						cp := *p
						profCopy = &cp
					}
					idxCopy = append([]model.Indexer(nil), s.state.Workspace.Indexers...)
					blkCopy = append([]model.BlocklistItem(nil), s.state.Workspace.Blocklist...)
					minSeeders = s.state.Workspace.Automation.MinSeeders
					break
				}
			}
			if found {
				break
			}
		}
		break
	}
	s.mu.RUnlock()

	if !found || epCopy.Status == model.EpisodeUpcoming || epCopy.Status == model.EpisodeDownloading {
		return false, "", nil, found
	}

	candidates := GenerateReleaseCandidates(
		serCopy,
		epCopy,
		profCopy,
		idxCopy,
		blkCopy,
		minSeeders,
		true,
	)

	var lastClientErr error
	for _, c := range candidates {
		if len(c.Rejections) > 0 {
			continue
		}
		proto := normalizeReleaseProtocol(c.Protocol)
		allowProbe := !probedProto[proto]
		probedProto[proto] = true
		client, err := s.ensureOnlineDownloadClient(c.Protocol, serCopy.SeriesType, c.Indexer, allowProbe, serCopy.Tags...)
		if err != nil {
			lastClientErr = err
			continue
		}

		matchedIdx := findIndexerInSliceByName(idxCopy, c.Indexer)
		submitCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		submitted, submitErr := SubmitDownloadTask(submitCtx, client, c, serCopy.SeriesType, DownloadSubmitOptions{
			Indexer:    matchedIdx,
			SeriesTags: serCopy.Tags,
		})
		cancel()
		if submitErr != nil {
			lastClientErr = submitErr
			continue
		}

		var postCleanup *postImportClientCleanup
		s.mu.Lock()
		grabbedNow := false
		for i := range s.state.Workspace.Series {
			if s.state.Workspace.Series[i].ID != target.seriesID {
				continue
			}
			for j := range s.state.Workspace.Series[i].Seasons {
				for k := range s.state.Workspace.Series[i].Seasons[j].Episodes {
					ep := &s.state.Workspace.Series[i].Seasons[j].Episodes[k]
					if ep.ID == target.episodeID && ep.Status != model.EpisodeUpcoming && ep.Status != model.EpisodeDownloading {
						q := s.grabReleaseLocked(i, j, k, c, client, submitted)
						grabbedNow = true
						if q.Status == "completed" && s.state.Workspace.Automation.AutoImportCompleted {
							if cleanup, _, impErr := s.importQueueItemPhysicalLocked(q.ID); impErr == nil {
								postCleanup = cleanup
							}
						}
						break
					}
				}
				if grabbedNow {
					break
				}
			}
			break
		}
		if grabbedNow {
			if err := s.persistLocked(); err != nil {
				s.mu.Unlock()
				return false, "", err, true
			}
		}
		s.mu.Unlock()
		if postCleanup != nil {
			postCleanup.run()
		}
		if grabbedNow {
			return true, c.Title, nil, true
		}
		return false, "", nil, true
	}

	return false, "", lastClientErr, true
}

func (s *Service) AutoSearchEpisode(seriesID, episodeID string) (bool, string, error) {
	s.mu.RLock()
	found := false
	eligible := false
	var seriesType model.SeriesType
	for i := range s.state.Workspace.Series {
		if s.state.Workspace.Series[i].ID != seriesID {
			continue
		}
		seriesType = s.state.Workspace.Series[i].SeriesType
		for j := range s.state.Workspace.Series[i].Seasons {
			for k := range s.state.Workspace.Series[i].Seasons[j].Episodes {
				if s.state.Workspace.Series[i].Seasons[j].Episodes[k].ID == episodeID {
					found = true
					st := s.state.Workspace.Series[i].Seasons[j].Episodes[k].Status
					eligible = st != model.EpisodeUpcoming && st != model.EpisodeDownloading
					break
				}
			}
			if found {
				break
			}
		}
		break
	}
	s.mu.RUnlock()

	if !found {
		return false, "", ErrNotFound
	}
	if !eligible {
		return false, "", nil
	}

	if _, err := s.ensureOnlineDownloadClient("", seriesType, "", true); err != nil {
		return false, "", err
	}

	probedProto := make(map[string]bool)
	grabbed, title, err, _ := s.autoSearchSingleTarget(episodeSearchTarget{
		seriesID:  seriesID,
		episodeID: episodeID,
	}, probedProto)
	if err != nil {
		return false, "", err
	}
	if grabbed {
		s.broadcastState("workspace_updated", nil)
	}
	return grabbed, title, nil
}

func (s *Service) searchAndGrabEpisodes(targets []episodeSearchTarget) (int, error) {
	if _, err := s.ensureOnlineDownloadClient("", "", "", true); err != nil {
		return 0, err
	}
	probedProto := make(map[string]bool)
	queued := 0
	var lastClientErr error
	for _, target := range targets {
		ok, _, err, _ := s.autoSearchSingleTarget(target, probedProto)
		if err != nil {
			if errors.Is(err, ErrValidation) {
				lastClientErr = err
				continue
			}
			return queued, err
		}
		if ok {
			queued++
		}
	}
	if queued > 0 {
		s.broadcastState("workspace_updated", nil)
	} else if lastClientErr != nil {
		return 0, lastClientErr
	}
	return queued, nil
}

func (s *Service) SearchSeriesMissing(seriesID string) (int, error) {
	s.mu.RLock()
	targets := make([]episodeSearchTarget, 0)
	for _, ser := range s.state.Workspace.Series {
		if ser.ID != seriesID {
			continue
		}
		for _, sea := range ser.Seasons {
			for _, ep := range sea.Episodes {
				if ep.Monitored && ep.Status == model.EpisodeMissing {
					targets = append(targets, episodeSearchTarget{seriesID: ser.ID, episodeID: ep.ID})
				}
			}
		}
		break
	}
	s.mu.RUnlock()
	return s.searchAndGrabEpisodes(targets)
}

func (s *Service) SearchSeasonMissing(seriesID string, seasonNumber int) (int, error) {
	s.mu.RLock()
	targets := make([]episodeSearchTarget, 0)
	for _, ser := range s.state.Workspace.Series {
		if ser.ID != seriesID {
			continue
		}
		for _, sea := range ser.Seasons {
			if sea.SeasonNumber != seasonNumber {
				continue
			}
			for _, ep := range sea.Episodes {
				if ep.Monitored && ep.Status == model.EpisodeMissing {
					targets = append(targets, episodeSearchTarget{seriesID: ser.ID, episodeID: ep.ID})
				}
			}
		}
		break
	}
	s.mu.RUnlock()
	return s.searchAndGrabEpisodes(targets)
}

func (s *Service) SearchAllMissing() (int, error) {
	s.mu.RLock()
	targets := make([]episodeSearchTarget, 0)
	for _, ser := range s.state.Workspace.Series {
		if !ser.Monitored {
			continue
		}
		for _, sea := range ser.Seasons {
			for _, ep := range sea.Episodes {
				if ep.Monitored && ep.Status == model.EpisodeMissing {
					targets = append(targets, episodeSearchTarget{seriesID: ser.ID, episodeID: ep.ID})
				}
			}
		}
	}
	s.mu.RUnlock()
	return s.searchAndGrabEpisodes(targets)
}

// SearchAllCutoffUnmet automatically upgrades all monitored episodes whose downloaded quality is below profile cutoff.
func (s *Service) SearchAllCutoffUnmet() (int, error) {
	s.mu.RLock()
	targets := make([]episodeSearchTarget, 0)
	for _, ser := range s.state.Workspace.Series {
		if !ser.Monitored {
			continue
		}
		prof := s.findProfileLocked(ser.QualityProfileID)
		if prof == nil || !prof.UpgradeAllowed {
			continue
		}
		cutoffRank := model.QualityRank[prof.Cutoff]
		for _, sea := range ser.Seasons {
			for _, ep := range sea.Episodes {
				if ep.Monitored && ep.Status == model.EpisodeDownloaded && ep.Quality != "" && model.QualityRank[ep.Quality] < cutoffRank {
					targets = append(targets, episodeSearchTarget{seriesID: ser.ID, episodeID: ep.ID})
				}
			}
		}
	}
	s.mu.RUnlock()
	return s.searchAndGrabEpisodes(targets)
}
