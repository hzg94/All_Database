package engine

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"jumai/internal/metadata"
	"jumai/internal/model"
	"jumai/internal/store"
)

func (s *Service) getMetadataConfigSnapshot() model.MetadataConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return store.NormalizeMetadataConfig(s.state.Workspace.Metadata)
}

func (s *Service) SearchMetadata(ctx context.Context, query, source, mediaType string) (metadata.SearchResponse, error) {
	cfg := s.getMetadataConfigSnapshot()
	return s.meta.Search(ctx, cfg, query, source, mediaType)
}

func (s *Service) TrendingMetadata(ctx context.Context, source, mediaType, tag string) (metadata.SearchResponse, error) {
	cfg := s.getMetadataConfigSnapshot()
	return s.meta.Trending(ctx, cfg, source, mediaType, tag)
}

func (s *Service) GetMetadataDetail(ctx context.Context, source, mediaType string, tmdbID int, doubanID string, bangumiID int, anilistID int, mangadexID string, imdbID string) (model.CatalogSeriesItem, error) {
	cfg := s.getMetadataConfigSnapshot()
	cleanDouban := strings.TrimSpace(doubanID)
	cleanMangaDex := strings.TrimSpace(mangadexID)
	cleanIMDb := strings.TrimSpace(imdbID)
	if tmdbID <= 0 && cleanDouban == "" && bangumiID <= 0 && anilistID <= 0 && cleanMangaDex == "" && cleanIMDb == "" {
		return model.CatalogSeriesItem{}, fmt.Errorf("%w: 请提供有效的外部元数据 ID（tmdbId / doubanId / imdbId / bangumiId / anilistId / mangadexId）", ErrValidation)
	}
	seed := model.CatalogSeriesItem{
		Source:     model.MetadataSource(strings.ToLower(strings.TrimSpace(source))),
		MediaType:  strings.ToLower(strings.TrimSpace(mediaType)),
		TmdbID:     tmdbID,
		DoubanID:   cleanDouban,
		ImdbID:     cleanIMDb,
		BangumiID:  bangumiID,
		AniListID:  anilistID,
		MangaDexID: cleanMangaDex,
	}
	item, err := s.meta.HydrateDetail(ctx, cfg, seed)
	if err != nil {
		if errors.Is(err, metadata.ErrMetadataNotFound) {
			return model.CatalogSeriesItem{}, ErrNotFound
		}
		return model.CatalogSeriesItem{}, err
	}
	if item.Title == "" {
		return model.CatalogSeriesItem{}, ErrNotFound
	}
	return item, nil
}

func (s *Service) ProxyMetadataImage(ctx context.Context, rawURL string) ([]byte, string, error) {
	res, err := s.ProxyMetadataImageEx(ctx, rawURL)
	if err != nil {
		return nil, "", err
	}
	return res.Data, res.ContentType, nil
}

func (s *Service) ProxyMetadataImageEx(ctx context.Context, rawURL string) (metadata.ImageFetchResult, error) {
	cfg := s.getMetadataConfigSnapshot()
	res, err := s.meta.FetchImageEx(ctx, cfg, rawURL)
	if err != nil {
		if errors.Is(err, metadata.ErrImageDisallowed) {
			return metadata.ImageFetchResult{}, fmt.Errorf("%w: %s", ErrValidation, err.Error())
		}
		return metadata.ImageFetchResult{}, err
	}
	return res, nil
}

func (s *Service) GetMetadataCacheStats(includeEntries bool) model.MetadataCacheStats {
	cfg := s.getMetadataConfigSnapshot()
	return s.meta.CacheStats(cfg, includeEntries)
}

func (s *Service) ClearMetadataCache(scope string) (model.MetadataCacheClearResult, error) {
	norm := strings.ToLower(strings.TrimSpace(scope))
	if norm == "" {
		norm = "all"
	}
	switch norm {
	case "all", "data", "images":
	default:
		return model.MetadataCacheClearResult{}, fmt.Errorf("%w: 不支持的缓存清理范围 %q", ErrValidation, scope)
	}

	removed, freed := s.meta.ClearCacheScope(norm)
	cfg := s.getMetadataConfigSnapshot()
	stats := s.meta.CacheStats(cfg, true)

	label := "全部元数据与海报缓存"
	switch norm {
	case "data":
		label = "元数据检索与详情缓存"
	case "images":
		label = "海报与剧照图片缓存"
	}
	msg := fmt.Sprintf("已清理%s（共移除 %d 个条目，释放 %s）", label, removed, formatCacheBytes(freed))

	s.broadcastState("workspace_updated", map[string]any{"metadataCacheUpdated": true})
	return model.MetadataCacheClearResult{
		Scope:          norm,
		RemovedEntries: removed,
		FreedBytes:     freed,
		Message:        msg,
		Stats:          stats,
	}, nil
}

func (s *Service) PruneMetadataCache() model.MetadataCachePruneResult {
	cfg := s.getMetadataConfigSnapshot()
	expRemoved, capEvicted, freed := s.meta.PruneCache(cfg)
	stats := s.meta.CacheStats(cfg, true)

	var msg string
	if expRemoved == 0 && capEvicted == 0 {
		msg = "缓存状态健康，暂无过期或超额条目需要清理"
	} else {
		msg = fmt.Sprintf("已清理 %d 个过期条目、%d 个超额淘汰条目，共释放 %s", expRemoved, capEvicted, formatCacheBytes(freed))
	}

	s.broadcastState("workspace_updated", map[string]any{"metadataCacheUpdated": true})
	return model.MetadataCachePruneResult{
		RemovedExpired: expRemoved,
		EvictedForCap:  capEvicted,
		FreedBytes:     freed,
		Message:        msg,
		Stats:          stats,
	}
}

func (s *Service) WarmMetadataCache(ctx context.Context, includeStills bool) (model.MetadataCacheWarmResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	started := time.Now()

	s.mu.RLock()
	cfg := store.NormalizeMetadataConfig(s.state.Workspace.Metadata)
	seriesSnap := make([]model.Series, len(s.state.Workspace.Series))
	copy(seriesSnap, s.state.Workspace.Series)
	s.mu.RUnlock()

	if !metadata.IsCacheEnabled(cfg) {
		return model.MetadataCacheWarmResult{}, fmt.Errorf("%w: 请先在「系统设置 → 影视元数据」中开启元数据缓存功能", ErrValidation)
	}

	tmdbReady := cfg.TmdbEnabled && strings.TrimSpace(cfg.TmdbAPIKey) != ""
	doubanReady := cfg.DoubanEnabled
	omdbReady := cfg.OmdbEnabled && strings.TrimSpace(cfg.OmdbAPIKey) != ""
	bangumiReady := cfg.BangumiEnabled
	anilistReady := cfg.AniListEnabled
	mangadexReady := cfg.MangaDexEnabled

	type warmMetaTarget struct {
		seed model.CatalogSeriesItem
	}
	var metaTargets []warmMetaTarget
	imgURLSet := make(map[string]bool)
	addImageURL := func(raw string) {
		clean := strings.TrimSpace(raw)
		if clean == "" || imgURLSet[clean] {
			return
		}
		if metadata.IsAllowedImageURL(clean, cfg) {
			imgURLSet[clean] = true
		}
	}

	for _, ser := range seriesSnap {
		canWarm := (ser.TmdbID > 0 && tmdbReady) ||
			(strings.TrimSpace(ser.DoubanID) != "" && doubanReady) ||
			(strings.TrimSpace(ser.ImdbID) != "" && omdbReady) ||
			(ser.BangumiID > 0 && bangumiReady) ||
			(ser.AniListID > 0 && anilistReady) ||
			(strings.TrimSpace(ser.MangaDexID) != "" && mangadexReady)
		if canWarm {
			metaTargets = append(metaTargets, warmMetaTarget{
				seed: model.CatalogSeriesItem{
					Source:        ser.Source,
					MediaType:     ser.MediaType,
					Title:         ser.Title,
					OriginalTitle: ser.OriginalTitle,
					Year:          ser.Year,
					TmdbID:        ser.TmdbID,
					DoubanID:      ser.DoubanID,
					ImdbID:        ser.ImdbID,
					BangumiID:     ser.BangumiID,
					AniListID:     ser.AniListID,
					MangaDexID:    ser.MangaDexID,
					MalID:         ser.MalID,
				},
			})
		}
		addImageURL(ser.PosterURL)
		addImageURL(ser.BackdropURL)
		for _, sea := range ser.Seasons {
			addImageURL(sea.PosterURL)
			if includeStills {
				for _, ep := range sea.Episodes {
					addImageURL(ep.StillURL)
				}
			}
		}
	}

	var (
		mu         sync.Mutex
		metaWarmed int
		imgWarmed  int
		failCnt    int
	)

	// Step 1: Warm hydrated metadata entries concurrently (and collect any newly discovered image URLs)
	if len(metaTargets) > 0 {
		sem := make(chan struct{}, 4)
		var wg sync.WaitGroup
		for _, tgt := range metaTargets {
			if ctx.Err() != nil {
				break
			}
			wg.Add(1)
			go func(seed model.CatalogSeriesItem) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()

				reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
				defer cancel()

				hydrated, err := s.meta.HydrateDetail(reqCtx, cfg, seed)
				mu.Lock()
				if err != nil || hydrated.Title == "" {
					failCnt++
				} else {
					metaWarmed++
					addImageURL(hydrated.PosterURL)
					addImageURL(hydrated.BackdropURL)
					for _, sea := range hydrated.Seasons {
						addImageURL(sea.PosterURL)
						if includeStills {
							for _, ep := range sea.Episodes {
								addImageURL(ep.StillURL)
							}
						}
					}
				}
				mu.Unlock()
			}(tgt.seed)
		}
		wg.Wait()
	}

	// Step 2: Warm poster/backdrop/season images concurrently
	imgURLs := make([]string, 0, len(imgURLSet))
	for u := range imgURLSet {
		imgURLs = append(imgURLs, u)
	}
	if len(imgURLs) > 0 {
		sem := make(chan struct{}, 4)
		var wg sync.WaitGroup
		for _, u := range imgURLs {
			if ctx.Err() != nil {
				break
			}
			wg.Add(1)
			go func(targetURL string) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()

				reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
				defer cancel()

				_, _, err := s.meta.FetchImage(reqCtx, cfg, targetURL)
				mu.Lock()
				if err != nil {
					failCnt++
				} else {
					imgWarmed++
				}
				mu.Unlock()
			}(u)
		}
		wg.Wait()
	}

	s.meta.MarkWarmed(time.Now())
	stats := s.meta.CacheStats(cfg, true)
	durMs := int(time.Since(started).Milliseconds())
	msg := fmt.Sprintf("缓存预热完成：同步 %d 部剧集元数据、缓存 %d 张海报/背景图（耗时 %d ms）", metaWarmed, imgWarmed, durMs)
	if failCnt > 0 {
		msg += fmt.Sprintf("，%d 项拉取失败", failCnt)
	}

	s.broadcastState("workspace_updated", map[string]any{"metadataCacheUpdated": true})
	return model.MetadataCacheWarmResult{
		TotalSeries:    len(seriesSnap),
		MetadataWarmed: metaWarmed,
		ImagesWarmed:   imgWarmed,
		FailedCount:    failCnt,
		DurationMs:     durMs,
		Message:        msg,
		Stats:          stats,
	}, nil
}

func formatCacheBytes(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.2f GB", float64(b)/(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.2f MB", float64(b)/(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(b)/(1<<10))
	default:
		return fmt.Sprintf("%d B", b)
	}
}

func (s *Service) UpdateMetadataConfig(cfg model.MetadataConfig) (model.MetadataConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	prev := store.NormalizeMetadataConfig(s.state.Workspace.Metadata)
	normalized := store.NormalizeMetadataConfig(cfg)
	// Preserve explicitly cleared APIKey/HttpProxy/DoubanCookie if user cleared them
	normalized.TmdbAPIKey = strings.TrimSpace(cfg.TmdbAPIKey)
	normalized.DoubanCookie = strings.TrimSpace(cfg.DoubanCookie)
	normalized.OmdbAPIKey = strings.TrimSpace(cfg.OmdbAPIKey)
	normalized.BangumiAccessToken = strings.TrimSpace(cfg.BangumiAccessToken)
	normalized.HttpProxy = strings.TrimSpace(cfg.HttpProxy)
	normalized.TmdbEnabled = cfg.TmdbEnabled
	normalized.DoubanEnabled = cfg.DoubanEnabled
	normalized.OmdbEnabled = cfg.OmdbEnabled
	normalized.BangumiEnabled = cfg.BangumiEnabled
	normalized.AniListEnabled = cfg.AniListEnabled
	normalized.MangaDexEnabled = cfg.MangaDexEnabled
	normalized.EnableImageProxy = cfg.EnableImageProxy

	switch normalized.PreferSource {
	case model.MetadataSourceHybrid, model.MetadataSourceTMDB, model.MetadataSourceDouban:
	default:
		normalized.PreferSource = model.MetadataSourceHybrid
	}
	switch normalized.PreferMangaSource {
	case model.MetadataSourceHybrid, model.MetadataSourceBangumi, model.MetadataSourceAniList, model.MetadataSourceMangaDex:
	default:
		normalized.PreferMangaSource = model.MetadataSourceHybrid
	}

	if normalized.TmdbEnabled &&
		normalized.TmdbAPIKey != "" &&
		prev.TmdbBaseURL == normalized.TmdbBaseURL &&
		strings.TrimSpace(s.state.Workspace.Metadata.TmdbAPIKey) == normalized.TmdbAPIKey &&
		prev.HttpProxy == normalized.HttpProxy {
		normalized.TmdbStatus = s.state.Workspace.Metadata.TmdbStatus
		normalized.TmdbLatencyMs = s.state.Workspace.Metadata.TmdbLatencyMs
		normalized.TmdbLastMessage = s.state.Workspace.Metadata.TmdbLastMessage
		normalized.TmdbLastCheckedAt = s.state.Workspace.Metadata.TmdbLastCheckedAt
	} else {
		normalized.TmdbStatus = ""
		normalized.TmdbLatencyMs = 0
		normalized.TmdbLastMessage = ""
		normalized.TmdbLastCheckedAt = ""
	}

	if normalized.DoubanEnabled &&
		prev.DoubanBaseURL == normalized.DoubanBaseURL &&
		prev.DoubanMobileURL == normalized.DoubanMobileURL &&
		strings.TrimSpace(s.state.Workspace.Metadata.DoubanCookie) == normalized.DoubanCookie &&
		prev.HttpProxy == normalized.HttpProxy {
		normalized.DoubanStatus = s.state.Workspace.Metadata.DoubanStatus
		normalized.DoubanLatencyMs = s.state.Workspace.Metadata.DoubanLatencyMs
		normalized.DoubanLastMessage = s.state.Workspace.Metadata.DoubanLastMessage
		normalized.DoubanLastCheckedAt = s.state.Workspace.Metadata.DoubanLastCheckedAt
	} else {
		normalized.DoubanStatus = ""
		normalized.DoubanLatencyMs = 0
		normalized.DoubanLastMessage = ""
		normalized.DoubanLastCheckedAt = ""
	}

	if normalized.OmdbEnabled &&
		normalized.OmdbAPIKey != "" &&
		prev.OmdbBaseURL == normalized.OmdbBaseURL &&
		strings.TrimSpace(s.state.Workspace.Metadata.OmdbAPIKey) == normalized.OmdbAPIKey &&
		prev.HttpProxy == normalized.HttpProxy {
		normalized.OmdbStatus = s.state.Workspace.Metadata.OmdbStatus
		normalized.OmdbLatencyMs = s.state.Workspace.Metadata.OmdbLatencyMs
		normalized.OmdbLastMessage = s.state.Workspace.Metadata.OmdbLastMessage
		normalized.OmdbLastCheckedAt = s.state.Workspace.Metadata.OmdbLastCheckedAt
	} else {
		normalized.OmdbStatus = ""
		normalized.OmdbLatencyMs = 0
		normalized.OmdbLastMessage = ""
		normalized.OmdbLastCheckedAt = ""
	}

	if normalized.BangumiEnabled &&
		prev.BangumiBaseURL == normalized.BangumiBaseURL &&
		strings.TrimSpace(s.state.Workspace.Metadata.BangumiAccessToken) == normalized.BangumiAccessToken &&
		prev.HttpProxy == normalized.HttpProxy {
		normalized.BangumiStatus = s.state.Workspace.Metadata.BangumiStatus
		normalized.BangumiLatencyMs = s.state.Workspace.Metadata.BangumiLatencyMs
		normalized.BangumiLastMessage = s.state.Workspace.Metadata.BangumiLastMessage
		normalized.BangumiLastCheckedAt = s.state.Workspace.Metadata.BangumiLastCheckedAt
	} else {
		normalized.BangumiStatus = ""
		normalized.BangumiLatencyMs = 0
		normalized.BangumiLastMessage = ""
		normalized.BangumiLastCheckedAt = ""
	}

	if normalized.AniListEnabled &&
		prev.AniListBaseURL == normalized.AniListBaseURL &&
		prev.HttpProxy == normalized.HttpProxy {
		normalized.AniListStatus = s.state.Workspace.Metadata.AniListStatus
		normalized.AniListLatencyMs = s.state.Workspace.Metadata.AniListLatencyMs
		normalized.AniListLastMessage = s.state.Workspace.Metadata.AniListLastMessage
		normalized.AniListLastCheckedAt = s.state.Workspace.Metadata.AniListLastCheckedAt
	} else {
		normalized.AniListStatus = ""
		normalized.AniListLatencyMs = 0
		normalized.AniListLastMessage = ""
		normalized.AniListLastCheckedAt = ""
	}

	if normalized.MangaDexEnabled &&
		prev.MangaDexBaseURL == normalized.MangaDexBaseURL &&
		prev.MangaDexCoverBaseURL == normalized.MangaDexCoverBaseURL &&
		prev.HttpProxy == normalized.HttpProxy {
		normalized.MangaDexStatus = s.state.Workspace.Metadata.MangaDexStatus
		normalized.MangaDexLatencyMs = s.state.Workspace.Metadata.MangaDexLatencyMs
		normalized.MangaDexLastMessage = s.state.Workspace.Metadata.MangaDexLastMessage
		normalized.MangaDexLastCheckedAt = s.state.Workspace.Metadata.MangaDexLastCheckedAt
	} else {
		normalized.MangaDexStatus = ""
		normalized.MangaDexLatencyMs = 0
		normalized.MangaDexLastMessage = ""
		normalized.MangaDexLastCheckedAt = ""
	}

	providerChanged := prev.TmdbEnabled != normalized.TmdbEnabled ||
		prev.TmdbAPIKey != normalized.TmdbAPIKey ||
		prev.TmdbBaseURL != normalized.TmdbBaseURL ||
		prev.TmdbImageBaseURL != normalized.TmdbImageBaseURL ||
		prev.TmdbLanguage != normalized.TmdbLanguage ||
		prev.DoubanEnabled != normalized.DoubanEnabled ||
		prev.DoubanBaseURL != normalized.DoubanBaseURL ||
		prev.DoubanMobileURL != normalized.DoubanMobileURL ||
		prev.OmdbEnabled != normalized.OmdbEnabled ||
		prev.OmdbAPIKey != normalized.OmdbAPIKey ||
		prev.OmdbBaseURL != normalized.OmdbBaseURL ||
		prev.BangumiEnabled != normalized.BangumiEnabled ||
		prev.BangumiAccessToken != normalized.BangumiAccessToken ||
		prev.BangumiBaseURL != normalized.BangumiBaseURL ||
		prev.AniListEnabled != normalized.AniListEnabled ||
		prev.AniListBaseURL != normalized.AniListBaseURL ||
		prev.MangaDexEnabled != normalized.MangaDexEnabled ||
		prev.MangaDexBaseURL != normalized.MangaDexBaseURL ||
		prev.MangaDexCoverBaseURL != normalized.MangaDexCoverBaseURL ||
		prev.PreferSource != normalized.PreferSource ||
		prev.PreferMangaSource != normalized.PreferMangaSource

	s.state.Workspace.Metadata = normalized
	if providerChanged {
		s.meta.ClearDataCache()
	}
	s.meta.ApplyConfig(normalized)

	if err := s.persistBucketsLocked(store.BucketMetadata); err != nil {
		return model.MetadataConfig{}, err
	}
	s.broadcastState("workspace_updated", map[string]any{"metadataConfigUpdated": true})
	return normalized, nil
}

func (s *Service) TestMetadataProvider(ctx context.Context, target string, draft *model.MetadataConfig) (bool, int, string) {
	saved := s.getMetadataConfigSnapshot()
	cfg := saved
	if draft != nil {
		savedKey := cfg.TmdbAPIKey
		savedCookie := cfg.DoubanCookie
		savedOmdbKey := cfg.OmdbAPIKey
		savedBgmToken := cfg.BangumiAccessToken
		cfg = store.NormalizeMetadataConfig(*draft)
		cfg.TmdbAPIKey = strings.TrimSpace(draft.TmdbAPIKey)
		if cfg.TmdbAPIKey == "" {
			cfg.TmdbAPIKey = savedKey
		}
		cfg.DoubanCookie = strings.TrimSpace(draft.DoubanCookie)
		if cfg.DoubanCookie == "" {
			cfg.DoubanCookie = savedCookie
		}
		cfg.OmdbAPIKey = strings.TrimSpace(draft.OmdbAPIKey)
		if cfg.OmdbAPIKey == "" {
			cfg.OmdbAPIKey = savedOmdbKey
		}
		cfg.BangumiAccessToken = strings.TrimSpace(draft.BangumiAccessToken)
		if cfg.BangumiAccessToken == "" {
			cfg.BangumiAccessToken = savedBgmToken
		}
		cfg.HttpProxy = strings.TrimSpace(draft.HttpProxy)
	}

	normTarget := strings.ToLower(strings.TrimSpace(target))
	type probeRes struct {
		ran bool
		ok  bool
		ms  int
		msg string
	}
	var resT, resD, resO, resB, resA, resM probeRes

	switch normTarget {
	case "tmdb":
		resT.ok, resT.ms, resT.msg = s.meta.TestTMDB(ctx, cfg)
		resT.ran = true
	case "douban":
		resD.ok, resD.ms, resD.msg = s.meta.TestDouban(ctx, cfg)
		resD.ran = true
	case "omdb":
		resO.ok, resO.ms, resO.msg = s.meta.TestOMDb(ctx, cfg)
		resO.ran = true
	case "bangumi":
		resB.ok, resB.ms, resB.msg = s.meta.TestBangumi(ctx, cfg)
		resB.ran = true
	case "anilist":
		resA.ok, resA.ms, resA.msg = s.meta.TestAniList(ctx, cfg)
		resA.ran = true
	case "mangadex":
		resM.ok, resM.ms, resM.msg = s.meta.TestMangaDex(ctx, cfg)
		resM.ran = true
	default:
		var wg sync.WaitGroup
		run := func(dst *probeRes, fn func(context.Context, model.MetadataConfig) (bool, int, string)) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				dst.ok, dst.ms, dst.msg = fn(ctx, cfg)
				dst.ran = true
			}()
		}
		run(&resT, s.meta.TestTMDB)
		run(&resD, s.meta.TestDouban)
		if cfg.OmdbEnabled || strings.TrimSpace(cfg.OmdbAPIKey) != "" {
			run(&resO, s.meta.TestOMDb)
		}
		if cfg.BangumiEnabled {
			run(&resB, s.meta.TestBangumi)
		}
		if cfg.AniListEnabled {
			run(&resA, s.meta.TestAniList)
		}
		if cfg.MangaDexEnabled {
			run(&resM, s.meta.TestMangaDex)
		}
		wg.Wait()
	}

	nowLabel := FormatLocalTimestamp(time.Now())
	statusStr := func(ok bool) string {
		if ok {
			return "online"
		}
		return "offline"
	}

	s.mu.Lock()
	cur := store.NormalizeMetadataConfig(s.state.Workspace.Metadata)
	changed := false
	if resT.ran && cur.TmdbBaseURL == cfg.TmdbBaseURL && strings.TrimSpace(cur.TmdbAPIKey) == strings.TrimSpace(cfg.TmdbAPIKey) && cur.HttpProxy == cfg.HttpProxy {
		s.state.Workspace.Metadata.TmdbStatus = statusStr(resT.ok)
		s.state.Workspace.Metadata.TmdbLatencyMs = resT.ms
		s.state.Workspace.Metadata.TmdbLastMessage = resT.msg
		s.state.Workspace.Metadata.TmdbLastCheckedAt = nowLabel
		changed = true
	}
	if resD.ran && cur.DoubanBaseURL == cfg.DoubanBaseURL && cur.HttpProxy == cfg.HttpProxy {
		s.state.Workspace.Metadata.DoubanStatus = statusStr(resD.ok)
		s.state.Workspace.Metadata.DoubanLatencyMs = resD.ms
		s.state.Workspace.Metadata.DoubanLastMessage = resD.msg
		s.state.Workspace.Metadata.DoubanLastCheckedAt = nowLabel
		changed = true
	}
	if resO.ran && cur.OmdbBaseURL == cfg.OmdbBaseURL && strings.TrimSpace(cur.OmdbAPIKey) == strings.TrimSpace(cfg.OmdbAPIKey) && cur.HttpProxy == cfg.HttpProxy {
		s.state.Workspace.Metadata.OmdbStatus = statusStr(resO.ok)
		s.state.Workspace.Metadata.OmdbLatencyMs = resO.ms
		s.state.Workspace.Metadata.OmdbLastMessage = resO.msg
		s.state.Workspace.Metadata.OmdbLastCheckedAt = nowLabel
		changed = true
	}
	if resB.ran && cur.BangumiBaseURL == cfg.BangumiBaseURL && strings.TrimSpace(cur.BangumiAccessToken) == strings.TrimSpace(cfg.BangumiAccessToken) && cur.HttpProxy == cfg.HttpProxy {
		s.state.Workspace.Metadata.BangumiStatus = statusStr(resB.ok)
		s.state.Workspace.Metadata.BangumiLatencyMs = resB.ms
		s.state.Workspace.Metadata.BangumiLastMessage = resB.msg
		s.state.Workspace.Metadata.BangumiLastCheckedAt = nowLabel
		changed = true
	}
	if resA.ran && cur.AniListBaseURL == cfg.AniListBaseURL && cur.HttpProxy == cfg.HttpProxy {
		s.state.Workspace.Metadata.AniListStatus = statusStr(resA.ok)
		s.state.Workspace.Metadata.AniListLatencyMs = resA.ms
		s.state.Workspace.Metadata.AniListLastMessage = resA.msg
		s.state.Workspace.Metadata.AniListLastCheckedAt = nowLabel
		changed = true
	}
	if resM.ran && cur.MangaDexBaseURL == cfg.MangaDexBaseURL && cur.MangaDexCoverBaseURL == cfg.MangaDexCoverBaseURL && cur.HttpProxy == cfg.HttpProxy {
		s.state.Workspace.Metadata.MangaDexStatus = statusStr(resM.ok)
		s.state.Workspace.Metadata.MangaDexLatencyMs = resM.ms
		s.state.Workspace.Metadata.MangaDexLastMessage = resM.msg
		s.state.Workspace.Metadata.MangaDexLastCheckedAt = nowLabel
		changed = true
	}
	if changed {
		_ = s.persistBucketsLocked(store.BucketMetadata)
	}
	s.mu.Unlock()
	if changed {
		s.broadcastState("workspace_updated", nil)
	}

	switch normTarget {
	case "tmdb":
		return resT.ok, resT.ms, resT.msg
	case "douban":
		return resD.ok, resD.ms, resD.msg
	case "omdb":
		return resO.ok, resO.ms, resO.msg
	case "bangumi":
		return resB.ok, resB.ms, resB.msg
	case "anilist":
		return resA.ok, resA.ms, resA.msg
	case "mangadex":
		return resM.ok, resM.ms, resM.msg
	default:
		parts := []string{}
		anyOK := false
		maxMs := 0
		for _, pair := range []struct {
			name string
			r    probeRes
		}{
			{"TMDB", resT}, {"豆瓣", resD}, {"OMDb", resO},
			{"Bangumi", resB}, {"AniList", resA}, {"MangaDex", resM},
		} {
			if !pair.r.ran {
				continue
			}
			if pair.r.ok {
				anyOK = true
			}
			if pair.r.ms > maxMs {
				maxMs = pair.r.ms
			}
			parts = append(parts, fmt.Sprintf("%s: %s", pair.name, pair.r.msg))
		}
		return anyOK, maxMs, strings.Join(parts, " | ")
	}
}

func (s *Service) hydrateCatalogItemForAdd(cat model.CatalogSeriesItem) model.CatalogSeriesItem {
	hasID := cat.TmdbID > 0 ||
		strings.TrimSpace(cat.DoubanID) != "" ||
		strings.TrimSpace(cat.ImdbID) != "" ||
		cat.BangumiID > 0 ||
		cat.AniListID > 0 ||
		strings.TrimSpace(cat.MangaDexID) != ""
	if !hasID {
		return cat
	}
	cfg := s.getMetadataConfigSnapshot()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	hydrated, err := s.meta.HydrateDetail(ctx, cfg, cat)
	if err != nil || hydrated.Title == "" {
		return cat
	}
	// Preserve user overrides if explicitly set in catalog item
	if cat.PosterKey != "" && hydrated.PosterKey == "" {
		hydrated.PosterKey = cat.PosterKey
	}
	return hydrated
}

func applyCatalogExtendedFields(ser *model.Series, cat model.CatalogSeriesItem, clearMissing bool) {
	if clearMissing || strings.TrimSpace(cat.ReleaseDate) != "" {
		ser.ReleaseDate = strings.TrimSpace(cat.ReleaseDate)
	}
	if clearMissing || strings.TrimSpace(cat.Tagline) != "" {
		ser.Tagline = strings.TrimSpace(cat.Tagline)
	}
	if clearMissing || strings.TrimSpace(cat.Certification) != "" {
		ser.Certification = strings.TrimSpace(cat.Certification)
	}
	if clearMissing || strings.TrimSpace(cat.CollectionName) != "" {
		ser.CollectionName = strings.TrimSpace(cat.CollectionName)
	}
	if clearMissing || cat.Budget > 0 {
		ser.Budget = cat.Budget
	}
	if clearMissing || cat.Revenue > 0 {
		ser.Revenue = cat.Revenue
	}
	if clearMissing || strings.TrimSpace(cat.BoxOffice) != "" {
		ser.BoxOffice = strings.TrimSpace(cat.BoxOffice)
	}
	if clearMissing || strings.TrimSpace(cat.Awards) != "" {
		ser.Awards = strings.TrimSpace(cat.Awards)
	}
	if clearMissing || cat.ImdbRating > 0 {
		ser.ImdbRating = cat.ImdbRating
	}
	if clearMissing || cat.RottenTomatoesRating > 0 {
		ser.RottenTomatoesRating = cat.RottenTomatoesRating
	}
	if clearMissing || cat.MetacriticScore > 0 {
		ser.MetacriticScore = cat.MetacriticScore
	}
	if clearMissing || len(cat.Writers) > 0 {
		ser.Writers = cloneNonNilSlice(cat.Writers)
	}
	if clearMissing || cat.BangumiRating > 0 {
		ser.BangumiRating = cat.BangumiRating
	}
	if clearMissing || cat.AniListRating > 0 {
		ser.AniListRating = cat.AniListRating
	}
	if clearMissing || len(cat.Authors) > 0 {
		ser.Authors = cloneNonNilSlice(cat.Authors)
	}
	if clearMissing || strings.TrimSpace(cat.Publisher) != "" {
		ser.Publisher = strings.TrimSpace(cat.Publisher)
	}
	if clearMissing || strings.TrimSpace(cat.Demographic) != "" {
		ser.Demographic = strings.TrimSpace(cat.Demographic)
	}
	if clearMissing || cat.VolumesCount > 0 {
		ser.VolumesCount = cat.VolumesCount
	}
	if clearMissing || cat.ChaptersCount > 0 {
		ser.ChaptersCount = cat.ChaptersCount
	}
	if clearMissing || strings.TrimSpace(cat.ISBN) != "" {
		ser.ISBN = strings.TrimSpace(cat.ISBN)
	}
	if clearMissing {
		ser.BangumiID = cat.BangumiID
		ser.AniListID = cat.AniListID
		ser.MangaDexID = strings.TrimSpace(cat.MangaDexID)
		ser.MalID = cat.MalID
	} else {
		if cat.BangumiID > 0 {
			ser.BangumiID = cat.BangumiID
		}
		if cat.AniListID > 0 {
			ser.AniListID = cat.AniListID
		}
		if strings.TrimSpace(cat.MangaDexID) != "" {
			ser.MangaDexID = strings.TrimSpace(cat.MangaDexID)
		}
		if cat.MalID > 0 {
			ser.MalID = cat.MalID
		}
	}
}

func buildSeasonsFromHydrated(
	seriesID string,
	rawSeasons []model.Season,
	strategy model.MonitorStrategy,
	today string,
) []model.Season {
	seasons := make([]model.Season, 0, len(rawSeasons))
	for _, rs := range rawSeasons {
		if rs.SeasonNumber <= 0 || len(rs.Episodes) == 0 {
			continue
		}
		eps := make([]model.Episode, 0, len(rs.Episodes))
		for _, rep := range rs.Episodes {
			if rep.EpisodeNumber <= 0 {
				continue
			}
			var isFuture bool
			if rep.AirDate == "" {
				isFuture = rep.Status != model.EpisodeMissing && rep.Status != model.EpisodeDownloaded
			} else {
				isFuture = rep.AirDate > today
			}
			var monitored bool
			switch strategy {
			case model.MonitorAll:
				monitored = true
			case model.MonitorFuture:
				monitored = isFuture
			case model.MonitorMissing:
				monitored = !isFuture
			default:
				monitored = false
			}
			st := model.EpisodeMissing
			if isFuture {
				st = model.EpisodeUpcoming
			}
			epTitle := strings.TrimSpace(rep.Title)
			if epTitle == "" {
				epTitle = fmt.Sprintf("第 %d 集", rep.EpisodeNumber)
			}
			eps = append(eps, model.Episode{
				ID:            fmt.Sprintf("ep-%s-s%de%d", seriesID, rs.SeasonNumber, rep.EpisodeNumber),
				SeasonNumber:  rs.SeasonNumber,
				EpisodeNumber: rep.EpisodeNumber,
				Title:         epTitle,
				AirDate:       rep.AirDate,
				Overview:      rep.Overview,
				StillURL:      rep.StillURL,
				Rating:        rep.Rating,
				Monitored:     monitored,
				Status:        st,
			})
		}
		if len(eps) == 0 {
			continue
		}
		seasons = append(seasons, model.Season{
			SeasonNumber: rs.SeasonNumber,
			Title:        rs.Title,
			Overview:     rs.Overview,
			PosterURL:    rs.PosterURL,
			AirDate:      rs.AirDate,
			Monitored:    strategy != model.MonitorNone,
			Episodes:     eps,
		})
	}
	return seasons
}

type mergeMetadataOptions struct {
	OverwriteTitle     bool
	Rebind             bool
	ReplaceExternalIDs bool
	ActiveQueueEpIDs   map[string]bool
}

func episodeHasProtectedState(ep model.Episode, activeQueueEpIDs map[string]bool) bool {
	if ep.Status == model.EpisodeDownloaded || ep.Status == model.EpisodeDownloading {
		return true
	}
	if strings.TrimSpace(ep.FilePath) != "" {
		return true
	}
	if len(activeQueueEpIDs) > 0 && activeQueueEpIDs[ep.ID] {
		return true
	}
	return false
}

// mergeExternalMetadataIntoSeries non-destructively merges hydrated TMDB/Douban metadata and episodes into an existing Series.
func mergeExternalMetadataIntoSeries(ser *model.Series, hydrated model.CatalogSeriesItem, today string, overwriteTitle bool) int {
	return mergeExternalMetadataIntoSeriesWithOptions(ser, hydrated, today, mergeMetadataOptions{
		OverwriteTitle: overwriteTitle,
	})
}

func mergeExternalMetadataIntoSeriesWithOptions(
	ser *model.Series,
	hydrated model.CatalogSeriesItem,
	today string,
	opts mergeMetadataOptions,
) int {
	updated := 0
	switchingWork := opts.ReplaceExternalIDs &&
		((hydrated.TmdbID > 0 && ser.TmdbID != hydrated.TmdbID) ||
			(strings.TrimSpace(hydrated.DoubanID) != "" && ser.DoubanID != strings.TrimSpace(hydrated.DoubanID)) ||
			(hydrated.BangumiID > 0 && ser.BangumiID != hydrated.BangumiID) ||
			(hydrated.AniListID > 0 && ser.AniListID != hydrated.AniListID) ||
			(strings.TrimSpace(hydrated.MangaDexID) != "" && !strings.EqualFold(ser.MangaDexID, strings.TrimSpace(hydrated.MangaDexID))) ||
			(hydrated.TmdbID == 0 && ser.TmdbID > 0) ||
			(strings.TrimSpace(hydrated.DoubanID) == "" && ser.DoubanID != "") ||
			(hydrated.BangumiID == 0 && ser.BangumiID > 0) ||
			(hydrated.AniListID == 0 && ser.AniListID > 0) ||
			(strings.TrimSpace(hydrated.MangaDexID) == "" && ser.MangaDexID != ""))

	if (opts.OverwriteTitle || strings.TrimSpace(ser.Title) == "") && strings.TrimSpace(hydrated.Title) != "" {
		ser.Title = strings.TrimSpace(hydrated.Title)
	}
	if strings.TrimSpace(hydrated.OriginalTitle) != "" && (opts.Rebind || opts.OverwriteTitle || ser.OriginalTitle == "" || ser.OriginalTitle == ser.Title) {
		ser.OriginalTitle = strings.TrimSpace(hydrated.OriginalTitle)
	}
	if hydrated.Year > 0 && (opts.Rebind || opts.OverwriteTitle || ser.Year == 0) {
		ser.Year = hydrated.Year
	}
	if hydrated.MediaType != "" {
		ser.MediaType = hydrated.MediaType
	}
	if hydrated.SeriesType != "" {
		ser.SeriesType = hydrated.SeriesType
	}
	if hydrated.Source != "" {
		ser.Source = hydrated.Source
	}

	if opts.ReplaceExternalIDs {
		ser.TmdbID = hydrated.TmdbID
		ser.DoubanID = strings.TrimSpace(hydrated.DoubanID)
		ser.ImdbID = strings.TrimSpace(hydrated.ImdbID)
	} else {
		if hydrated.TmdbID > 0 {
			ser.TmdbID = hydrated.TmdbID
		}
		if hydrated.DoubanID != "" {
			ser.DoubanID = hydrated.DoubanID
		}
		if hydrated.ImdbID != "" {
			ser.ImdbID = hydrated.ImdbID
		}
	}

	if hydrated.PosterURL != "" {
		ser.PosterURL = hydrated.PosterURL
	} else if switchingWork {
		ser.PosterURL = ""
	}
	if hydrated.BackdropURL != "" {
		ser.BackdropURL = hydrated.BackdropURL
	} else if switchingWork {
		ser.BackdropURL = ""
	}

	if hydrated.Rating > 0 {
		ser.Rating = hydrated.Rating
	} else if switchingWork {
		ser.Rating = hydrated.DoubanRating
	}
	if hydrated.DoubanRating > 0 {
		ser.DoubanRating = hydrated.DoubanRating
	} else if switchingWork && strings.TrimSpace(hydrated.DoubanID) == "" {
		ser.DoubanRating = 0
	}
	if hydrated.VoteCount > 0 || switchingWork {
		ser.VoteCount = hydrated.VoteCount
	}
	if len(hydrated.Cast) > 0 || switchingWork {
		ser.Cast = hydrated.Cast
	}
	if len(hydrated.Directors) > 0 || switchingWork {
		ser.Directors = hydrated.Directors
	}
	if hydrated.OriginCountry != "" || switchingWork {
		ser.OriginCountry = hydrated.OriginCountry
	}
	if hydrated.Network != "" && (opts.Rebind || opts.OverwriteTitle || ser.Network == "" || ser.Network == "Streaming" || strings.HasPrefix(ser.Network, "TMDB") || strings.HasPrefix(ser.Network, "豆瓣")) {
		ser.Network = hydrated.Network
	}
	if hydrated.Status != "" {
		ser.Status = hydrated.Status
	}
	if hydrated.RuntimeMinutes > 0 {
		ser.RuntimeMinutes = hydrated.RuntimeMinutes
	}
	if len(hydrated.Genres) > 0 {
		ser.Genres = hydrated.Genres
	}
	if strings.TrimSpace(hydrated.Overview) != "" && !strings.HasPrefix(hydrated.Overview, "豆瓣词条 #") && !strings.HasPrefix(hydrated.Overview, "来自 TMDB") {
		ser.Overview = strings.TrimSpace(hydrated.Overview)
	}
	applyCatalogExtendedFields(ser, hydrated, switchingWork)

	// Merge seasons/episodes when hydrated source comes from TMDB/Hybrid/manga providers, when series currently has no seasons,
	// or when the user explicitly re-matched metadata (e.g. fixing a 40-ep wrong match via TMDB or Douban).
	hasMangaSeasons := hydrated.BangumiID > 0 || hydrated.AniListID > 0 || strings.TrimSpace(hydrated.MangaDexID) != ""
	shouldMergeSeasons := len(hydrated.Seasons) > 0 && (hydrated.TmdbID > 0 || hasMangaSeasons || len(ser.Seasons) == 0 || opts.Rebind)
	if !shouldMergeSeasons {
		return updated
	}

	existingSeasonMap := make(map[int]*model.Season, len(ser.Seasons))
	for i := range ser.Seasons {
		existingSeasonMap[ser.Seasons[i].SeasonNumber] = &ser.Seasons[i]
	}

	hydratedSeasonNums := make(map[int]bool, len(hydrated.Seasons))
	for _, hs := range hydrated.Seasons {
		if hs.SeasonNumber <= 0 || len(hs.Episodes) == 0 {
			continue
		}
		hydratedSeasonNums[hs.SeasonNumber] = true
		targetSeason, exists := existingSeasonMap[hs.SeasonNumber]
		if !exists {
			newEps := make([]model.Episode, 0, len(hs.Episodes))
			for _, hep := range hs.Episodes {
				if hep.EpisodeNumber <= 0 {
					continue
				}
				var isFuture bool
				if hep.AirDate == "" {
					isFuture = hep.Status != model.EpisodeMissing && hep.Status != model.EpisodeDownloaded
				} else {
					isFuture = hep.AirDate > today
				}
				st := model.EpisodeMissing
				if isFuture {
					st = model.EpisodeUpcoming
				}
				epTitle := strings.TrimSpace(hep.Title)
				if epTitle == "" {
					epTitle = fmt.Sprintf("第 %d 集", hep.EpisodeNumber)
				}
				newEps = append(newEps, model.Episode{
					ID:            fmt.Sprintf("ep-%s-s%de%d", ser.ID, hs.SeasonNumber, hep.EpisodeNumber),
					SeasonNumber:  hs.SeasonNumber,
					EpisodeNumber: hep.EpisodeNumber,
					Title:         epTitle,
					AirDate:       hep.AirDate,
					Overview:      hep.Overview,
					StillURL:      hep.StillURL,
					Rating:        hep.Rating,
					Monitored:     ser.Monitored,
					Status:        st,
				})
				updated++
			}
			sort.Slice(newEps, func(a, b int) bool {
				return newEps[a].EpisodeNumber < newEps[b].EpisodeNumber
			})
			ser.Seasons = append(ser.Seasons, model.Season{
				SeasonNumber: hs.SeasonNumber,
				Title:        hs.Title,
				Overview:     hs.Overview,
				PosterURL:    hs.PosterURL,
				AirDate:      hs.AirDate,
				Monitored:    ser.Monitored,
				Episodes:     newEps,
			})
			continue
		}

		if hs.Title != "" {
			targetSeason.Title = hs.Title
		}
		if hs.Overview != "" || switchingWork {
			targetSeason.Overview = hs.Overview
		}
		if hs.PosterURL != "" || switchingWork {
			targetSeason.PosterURL = hs.PosterURL
		}
		if hs.AirDate != "" {
			targetSeason.AirDate = hs.AirDate
		}

		epMap := make(map[int]*model.Episode, len(targetSeason.Episodes))
		for k := range targetSeason.Episodes {
			epMap[targetSeason.Episodes[k].EpisodeNumber] = &targetSeason.Episodes[k]
		}

		hydratedEpNums := make(map[int]bool, len(hs.Episodes))
		for _, hep := range hs.Episodes {
			if hep.EpisodeNumber <= 0 {
				continue
			}
			hydratedEpNums[hep.EpisodeNumber] = true
			if existingEp, ok := epMap[hep.EpisodeNumber]; ok {
				if hep.Title != "" && existingEp.Title != hep.Title {
					existingEp.Title = hep.Title
					updated++
				}
				if hep.AirDate != "" && existingEp.AirDate != hep.AirDate {
					existingEp.AirDate = hep.AirDate
					updated++
				}
				if hep.Overview != "" || switchingWork {
					existingEp.Overview = hep.Overview
				}
				if hep.StillURL != "" || switchingWork {
					existingEp.StillURL = hep.StillURL
				}
				if hep.Rating > 0 || switchingWork {
					existingEp.Rating = hep.Rating
				}
				if existingEp.Status == model.EpisodeUpcoming && existingEp.AirDate != "" && existingEp.AirDate <= today {
					existingEp.Status = model.EpisodeMissing
					updated++
				} else if existingEp.Status == model.EpisodeMissing && (existingEp.AirDate > today || (existingEp.AirDate == "" && hep.Status == model.EpisodeUpcoming)) && !episodeHasProtectedState(*existingEp, opts.ActiveQueueEpIDs) {
					existingEp.Status = model.EpisodeUpcoming
					updated++
				}
			} else {
				var isFuture bool
				if hep.AirDate == "" {
					isFuture = hep.Status != model.EpisodeMissing && hep.Status != model.EpisodeDownloaded
				} else {
					isFuture = hep.AirDate > today
				}
				st := model.EpisodeMissing
				if isFuture {
					st = model.EpisodeUpcoming
				}
				epTitle := strings.TrimSpace(hep.Title)
				if epTitle == "" {
					epTitle = fmt.Sprintf("第 %d 集", hep.EpisodeNumber)
				}
				targetSeason.Episodes = append(targetSeason.Episodes, model.Episode{
					ID:            fmt.Sprintf("ep-%s-s%de%d", ser.ID, hs.SeasonNumber, hep.EpisodeNumber),
					SeasonNumber:  hs.SeasonNumber,
					EpisodeNumber: hep.EpisodeNumber,
					Title:         epTitle,
					AirDate:       hep.AirDate,
					Overview:      hep.Overview,
					StillURL:      hep.StillURL,
					Rating:        hep.Rating,
					Monitored:     targetSeason.Monitored,
					Status:        st,
				})
				updated++
			}
		}

		// On explicit re-match, prune leftover unbound episode slots (e.g. E13..E40 from a wrong 40-ep match)
		if opts.Rebind {
			keptEps := make([]model.Episode, 0, len(targetSeason.Episodes))
			for _, ep := range targetSeason.Episodes {
				if hydratedEpNums[ep.EpisodeNumber] || episodeHasProtectedState(ep, opts.ActiveQueueEpIDs) {
					keptEps = append(keptEps, ep)
				} else {
					updated++
				}
			}
			targetSeason.Episodes = keptEps
		}

		sort.Slice(targetSeason.Episodes, func(a, b int) bool {
			return targetSeason.Episodes[a].EpisodeNumber < targetSeason.Episodes[b].EpisodeNumber
		})
	}

	// On explicit re-match, prune stale seasons not present in hydrated metadata unless they hold bound/downloading episodes
	if opts.Rebind {
		keptSeasons := make([]model.Season, 0, len(ser.Seasons))
		for _, sea := range ser.Seasons {
			if hydratedSeasonNums[sea.SeasonNumber] {
				keptSeasons = append(keptSeasons, sea)
				continue
			}
			var protectedEps []model.Episode
			for _, ep := range sea.Episodes {
				if episodeHasProtectedState(ep, opts.ActiveQueueEpIDs) {
					protectedEps = append(protectedEps, ep)
				} else {
					updated++
				}
			}
			if len(protectedEps) > 0 {
				sea.Episodes = protectedEps
				keptSeasons = append(keptSeasons, sea)
			} else {
				updated++
			}
		}
		ser.Seasons = keptSeasons
	}

	sort.Slice(ser.Seasons, func(a, b int) bool {
		return ser.Seasons[a].SeasonNumber < ser.Seasons[b].SeasonNumber
	})

	return updated
}

// MatchSeriesMetadata binds a library series to a TMDB/Douban entry and immediately syncs posters, ratings, cast, and episode guide.
func (s *Service) MatchSeriesMetadata(ctx context.Context, seriesID string, match model.CatalogSeriesItem, overwriteTitle bool) (model.Series, int, error) {
	explicitSelection := match.TmdbID > 0 ||
		strings.TrimSpace(match.DoubanID) != "" ||
		strings.TrimSpace(match.ImdbID) != "" ||
		match.BangumiID > 0 ||
		match.AniListID > 0 ||
		strings.TrimSpace(match.MangaDexID) != ""

	s.mu.RLock()
	exists := false
	for _, ser := range s.state.Workspace.Series {
		if ser.ID == seriesID {
			exists = true
			if !explicitSelection {
				match.TmdbID = ser.TmdbID
				match.DoubanID = ser.DoubanID
				match.ImdbID = ser.ImdbID
				match.BangumiID = ser.BangumiID
				match.AniListID = ser.AniListID
				match.MangaDexID = ser.MangaDexID
				match.MalID = ser.MalID
				match.MediaType = ser.MediaType
				match.SeriesType = ser.SeriesType
				match.Title = ser.Title
				match.OriginalTitle = ser.OriginalTitle
				match.Year = ser.Year
			}
			break
		}
	}
	cfg := store.NormalizeMetadataConfig(s.state.Workspace.Metadata)
	s.mu.RUnlock()

	if !exists {
		return model.Series{}, 0, ErrNotFound
	}

	hydrated, err := s.meta.HydrateDetail(ctx, cfg, match)
	if err != nil {
		return model.Series{}, 0, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	loc, _ := s.primaryLocationLocked()
	nowInTZ := time.Now().In(loc)
	today := FormatTodayISO(nowInTZ)
	nowLabel := FormatLocalTimestamp(nowInTZ)

	activeQueueEpIDs := make(map[string]bool, len(s.state.Workspace.Queue))
	for _, q := range s.state.Workspace.Queue {
		if q.SeriesID == seriesID && q.EpisodeID != "" {
			activeQueueEpIDs[q.EpisodeID] = true
		}
	}

	for i := range s.state.Workspace.Series {
		if s.state.Workspace.Series[i].ID != seriesID {
			continue
		}
		ser := &s.state.Workspace.Series[i]
		updated := mergeExternalMetadataIntoSeriesWithOptions(ser, hydrated, today, mergeMetadataOptions{
			OverwriteTitle:     overwriteTitle,
			Rebind:             true,
			ReplaceExternalIDs: explicitSelection,
			ActiveQueueEpIDs:   activeQueueEpIDs,
		})
		normalizeSeriesSlices(ser)
		ser.LastRefreshedAt = nowLabel
		if ser.Monitored && updated > 0 {
			s.bumpRssLibraryMonitorVersionLocked()
		}
		if s.state.Workspace.Naming.RenameEpisodes && s.state.Workspace.Naming.AutoRenameOnUpdate {
			rRes := s.executeRenameLocked(map[string]bool{seriesID: true}, nil, nil, s.state.Workspace.Naming.AutoRenameOnScan, false, "元数据匹配自动重命名")
			updated += rRes.RenamedCount + rRes.ImportedCount
		}
		s.ensureEmptySeriesFoldersLocked(map[string]bool{seriesID: true})
		s.writeSeriesMetadataSidecarsLocked(*ser)
		if err := s.persistLocked(); err != nil {
			return model.Series{}, 0, err
		}
		s.broadcastState("workspace_updated", map[string]any{"seriesId": seriesID})
		return s.state.Workspace.Series[i], updated, nil
	}
	return model.Series{}, 0, ErrNotFound
}
