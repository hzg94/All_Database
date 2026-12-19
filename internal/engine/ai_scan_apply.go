package engine

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"jumai/internal/ai"
	"jumai/internal/model"
	"jumai/internal/security"
	"jumai/internal/store"
)

func buildFallbackCatalogFromAIGroup(g model.AIScanApplyGroup) model.CatalogSeriesItem {
	var cat model.CatalogSeriesItem
	if g.CatalogItem != nil {
		cat = *g.CatalogItem
	}
	if strings.TrimSpace(cat.Title) == "" {
		cat.Title = strings.TrimSpace(g.Title)
	}
	if strings.TrimSpace(cat.OriginalTitle) == "" {
		cat.OriginalTitle = strings.TrimSpace(g.OriginalTitle)
	}
	if cat.OriginalTitle == "" {
		cat.OriginalTitle = cat.Title
	}
	if cat.Year <= 0 {
		cat.Year = g.Year
	}
	if cat.MediaType == "" {
		cat.MediaType = g.MediaType
	}
	if cat.MediaType == "" {
		cat.MediaType = "tv"
	}
	if cat.SeriesType == "" {
		cat.SeriesType = g.SeriesType
	}
	if cat.SeriesType == "" {
		cat.SeriesType = model.SeriesStandard
	}
	if cat.MediaType == "manga" || cat.SeriesType == model.SeriesManga {
		cat.MediaType = "manga"
		cat.SeriesType = model.SeriesManga
		if cat.Network == "" {
			cat.Network = "漫画连载"
		}
		if len(cat.Genres) == 0 {
			cat.Genres = []string{"漫画"}
		}
		maxVol := 1
		maxCh := 1
		for _, f := range g.Files {
			if f.SeasonNumber > maxVol {
				maxVol = f.SeasonNumber
			}
			if f.EpisodeNumber > maxCh {
				maxCh = f.EpisodeNumber
			}
		}
		if cat.SeasonsCount <= 0 {
			cat.SeasonsCount = minInt(maxVol, 12)
		}
		if cat.EpisodesPerSeason <= 0 {
			cat.EpisodesPerSeason = minInt(maxCh, 50)
		}
		if cat.Overview == "" {
			cat.Overview = "由 AI 智能扫描路径自动识别入库的漫画作品。"
		}
	} else if cat.MediaType == "movie" {
		if cat.Network == "" {
			cat.Network = "院线电影"
		}
		if cat.Status == "" {
			cat.Status = model.SeriesEnded
		}
		if len(cat.Genres) == 0 {
			cat.Genres = []string{"电影"}
		}
		if cat.RuntimeMinutes <= 0 {
			cat.RuntimeMinutes = 115
		}
		if len(cat.Seasons) == 0 {
			cat.SeasonsCount = 1
			cat.EpisodesPerSeason = 1
			cat.Seasons = []model.Season{
				{
					SeasonNumber: 1,
					Title:        "正片",
					Monitored:    true,
					Episodes: []model.Episode{
						{
							SeasonNumber:  1,
							EpisodeNumber: 1,
							Title:         cat.Title + " (正片)",
							AirDate:       "",
							Monitored:     true,
							Status:        model.EpisodeMissing,
						},
					},
				},
			}
		}
	} else {
		maxSeason := 1
		maxEp := 1
		for _, f := range g.Files {
			if f.SeasonNumber > maxSeason {
				maxSeason = f.SeasonNumber
			}
			if f.EpisodeNumber > maxEp {
				maxEp = f.EpisodeNumber
			}
		}
		if cat.SeasonsCount <= 0 {
			cat.SeasonsCount = minInt(maxSeason, 12)
		}
		if cat.EpisodesPerSeason <= 0 {
			cat.EpisodesPerSeason = minInt(maxEp, 36)
		}
		if cat.Overview == "" {
			cat.Overview = fmt.Sprintf("由 AI 智能扫描路径自动识别入库的%s作品。", map[model.SeriesType]string{
				model.SeriesAnime: "动画",
				model.SeriesDaily: "日播",
			}[cat.SeriesType])
		}
	}
	if cat.Source == "" {
		cat.Source = model.MetadataSourceLocal
	}
	return cat
}

// ApplyAIScan creates missing library entries for AI-identified works and binds all confirmed files.
func (s *Service) ApplyAIScan(ctx context.Context, req model.AIScanApplyRequest) (model.AIScanApplyResult, error) {
	if len(req.Groups) == 0 {
		return model.AIScanApplyResult{}, fmt.Errorf("%w: 请至少选择一个要导入的影视作品", ErrValidation)
	}

	mode := normalizeBindMode(req.ImportMode)
	defaultStrategy := req.MonitorStrategy
	switch defaultStrategy {
	case model.MonitorAll, model.MonitorFuture, model.MonitorMissing, model.MonitorNone:
	default:
		defaultStrategy = model.MonitorAll
	}

	s.mu.RLock()
	defaultQP := strings.TrimSpace(req.QualityProfileID)
	if defaultQP == "" && len(s.state.Workspace.QualityProfiles) > 0 {
		defaultQP = s.state.Workspace.QualityProfiles[0].ID
	}
	defaultRF := ""
	if len(s.state.Workspace.RootFolders) > 0 {
		defaultRF = s.state.Workspace.RootFolders[0].Path
	}
	existingSeriesSnapshot := append([]model.Series(nil), s.state.Workspace.Series...)
	metaCfg := store.NormalizeMetadataConfig(s.state.Workspace.Metadata)
	s.mu.RUnlock()

	result := model.AIScanApplyResult{
		ImportMode: mode,
		Groups:     make([]model.AIScanApplyGroupOutcome, 0, len(req.Groups)),
	}

	// Track newly created series within this batch so multiple groups mapping to same work merge smoothly
	localSeriesCache := append([]model.Series(nil), existingSeriesSnapshot...)
	createdInBatch := make(map[string]bool)
	countedUpdated := make(map[string]bool)
	outcomeIdxBySeriesID := make(map[string]int)
	seenApplyPaths := make(map[string]bool)

	for _, grp := range req.Groups {
		if len(grp.Files) == 0 {
			continue
		}

		targetSeriesID := strings.TrimSpace(grp.ExistingSeriesID)
		targetSeriesTitle := strings.TrimSpace(grp.Title)
		targetMediaType := grp.MediaType
		if targetMediaType == "" {
			targetMediaType = "tv"
		}
		createdNew := false

		// Verify existing ID or check if series already exists by title/external ID
		if targetSeriesID != "" {
			found := false
			for _, ser := range localSeriesCache {
				if ser.ID == targetSeriesID {
					found = true
					targetSeriesTitle = ser.Title
					if ser.MediaType != "" {
						targetMediaType = ser.MediaType
					}
					break
				}
			}
			if !found {
				targetSeriesID = ""
			}
		}

		cat := buildFallbackCatalogFromAIGroup(grp)
		if targetSeriesID == "" {
			if matched := matchExistingSeriesForAI(
				localSeriesCache,
				cat.Title,
				cat.OriginalTitle,
				cat.Title,
				cat.MediaType,
				cat.SeriesType,
				cat.Year,
				cat.TmdbID,
				cat.DoubanID,
				cat.ImdbID,
				cat.BangumiID,
				cat.AniListID,
				cat.MangaDexID,
			); matched != nil {
				targetSeriesID = matched.ID
				targetSeriesTitle = matched.Title
				if matched.MediaType != "" {
					targetMediaType = matched.MediaType
				}
			}
		}

		if targetSeriesID == "" {
			// Hydrate from external metadata providers if an external ID is available and seasons aren't hydrated yet
			hasExtID := cat.TmdbID > 0 || cat.DoubanID != "" || cat.BangumiID > 0 || cat.AniListID > 0 || cat.MangaDexID != ""
			if hasExtID && len(cat.Seasons) == 0 {
				hCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
				if hydrated, err := s.meta.HydrateDetail(hCtx, metaCfg, cat); err == nil && hydrated.Title != "" {
					cat = hydrated
				}
				cancel()
			}
			// Guarantee movie has a 1x1 slot
			if cat.MediaType == "movie" && len(cat.Seasons) == 0 {
				cat.Seasons = []model.Season{
					{
						SeasonNumber: 1,
						Title:        "正片",
						Monitored:    true,
						Episodes: []model.Episode{
							{
								SeasonNumber:  1,
								EpisodeNumber: 1,
								Title:         cat.Title + " (正片)",
								AirDate:       "",
								Monitored:     true,
								Status:        model.EpisodeMissing,
							},
						},
					},
				}
			}

			rf := strings.TrimSpace(grp.RootFolder)
			if rf == "" {
				rf = defaultRF
			}
			if rf == "" {
				rf = filepath.Dir(filepath.Clean(grp.Files[0].FilePath))
			}
			qp := strings.TrimSpace(grp.QualityProfileID)
			if qp == "" {
				qp = defaultQP
			}
			strat := grp.MonitorStrategy
			if strat == "" {
				strat = defaultStrategy
			}

			createdSeries, err := s.createSeriesDirect(AddSeriesInput{
				CatalogItem:      cat,
				QualityProfileID: qp,
				RootFolder:       rf,
				MonitorStrategy:  strat,
				SaveToCatalog:    true,
			})
			if err != nil {
				result.Errors = append(result.Errors, fmt.Sprintf("创建《%s》失败: %v", cat.Title, err))
				continue
			}
			targetSeriesID = createdSeries.ID
			targetSeriesTitle = createdSeries.Title
			if createdSeries.MediaType != "" {
				targetMediaType = createdSeries.MediaType
			}
			createdNew = true
			createdInBatch[targetSeriesID] = true
			localSeriesCache = append([]model.Series{createdSeries}, localSeriesCache...)
			result.CreatedSeriesCount++
		} else if !createdInBatch[targetSeriesID] && !countedUpdated[targetSeriesID] {
			countedUpdated[targetSeriesID] = true
			result.UpdatedSeriesCount++
		}

		bindItems := make([]model.ManualBindItemInput, 0, len(grp.Files))
		for _, f := range grp.Files {
			if f.FilePath != "" && seenApplyPaths[f.FilePath] {
				continue
			}
			if f.FilePath != "" {
				seenApplyPaths[f.FilePath] = true
			}
			sn := f.SeasonNumber
			en := f.EpisodeNumber
			if targetMediaType == "movie" {
				if sn <= 0 {
					sn = 1
				}
				if en <= 0 {
					en = 1
				}
			} else if en <= 0 {
				en = 1
			}
			bindItems = append(bindItems, model.ManualBindItemInput{
				FilePath:      f.FilePath,
				SeriesID:      targetSeriesID,
				SeasonNumber:  sn,
				EpisodeNumber: en,
				EpisodeTitle:  f.EpisodeTitle,
				Quality:       f.Quality,
				ReleaseGroup:  f.ReleaseGroup,
			})
		}
		if len(bindItems) == 0 {
			if createdNew {
				if _, exists := outcomeIdxBySeriesID[targetSeriesID]; !exists {
					outcomeIdxBySeriesID[targetSeriesID] = len(result.Groups)
					result.Groups = append(result.Groups, model.AIScanApplyGroupOutcome{
						SeriesID:    targetSeriesID,
						SeriesTitle: targetSeriesTitle,
						MediaType:   targetMediaType,
						CreatedNew:  true,
					})
				}
			}
			continue
		}

		bindRes, bErr := s.manualBindFilesWithSource(model.ManualBindRequest{
			Mode:  mode,
			Items: bindItems,
		}, "AI 智能扫描入库", false)
		if bErr != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("绑定《%s》文件失败: %v", targetSeriesTitle, bErr))
			continue
		}

		createdSlots := 0
		for _, br := range bindRes.Results {
			if br.CreatedSlot {
				createdSlots++
			}
		}
		result.BoundFilesCount += bindRes.BoundCount
		if existingIdx, ok := outcomeIdxBySeriesID[targetSeriesID]; ok {
			result.Groups[existingIdx].BoundCount += bindRes.BoundCount
			result.Groups[existingIdx].CreatedSlots += createdSlots
		} else {
			outcomeIdxBySeriesID[targetSeriesID] = len(result.Groups)
			result.Groups = append(result.Groups, model.AIScanApplyGroupOutcome{
				SeriesID:     targetSeriesID,
				SeriesTitle:  targetSeriesTitle,
				MediaType:    targetMediaType,
				CreatedNew:   createdNew,
				BoundCount:   bindRes.BoundCount,
				CreatedSlots: createdSlots,
			})
		}
	}

	if result.BoundFilesCount > 0 || result.CreatedSeriesCount > 0 {
		touchedIDs := make(map[string]bool, len(result.Groups))
		for _, gOut := range result.Groups {
			if gOut.SeriesID != "" {
				touchedIDs[gOut.SeriesID] = true
			}
		}
		s.mu.Lock()
		if len(touchedIDs) > 0 {
			s.ensureEmptySeriesFoldersLocked(touchedIDs)
		}
		summary := fmt.Sprintf(
			"AI 自动扫描路径完成：新增 %d 部影视、关联 %d 部已有影视，共入库绑定 %d 个视频文件",
			result.CreatedSeriesCount,
			result.UpdatedSeriesCount,
			result.BoundFilesCount,
		)
		firstSeriesID := ""
		if len(result.Groups) > 0 {
			firstSeriesID = result.Groups[0].SeriesID
		}
		s.pushNotificationLocked("import", "AI 影视扫描入库完成", summary, firstSeriesID)
		_ = s.persistLocked()
		s.mu.Unlock()
		s.broadcastState("workspace_updated", map[string]any{
			"aiScanned":       true,
			"createdSeries":   result.CreatedSeriesCount,
			"boundFilesCount": result.BoundFilesCount,
		})
	}

	if req.JobID != "" {
		s.markAIScanJobApplied(req.JobID, result)
	}

	return result, nil
}

// createSeriesDirect inserts a prepared CatalogSeriesItem into the library without triggering eager search or pre-bind disk rename.
func (s *Service) createSeriesDirect(input AddSeriesInput) (model.Series, error) {
	cat := input.CatalogItem
	title := strings.TrimSpace(cat.Title)
	if title == "" {
		return model.Series{}, fmt.Errorf("%w: 剧集标题不能为空", ErrValidation)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, existing := range s.state.Workspace.Series {
		if cat.TmdbID > 0 && existing.TmdbID == cat.TmdbID && (cat.MediaType == "" || existing.MediaType == "" || existing.MediaType == cat.MediaType) {
			return existing, nil
		}
		if cat.DoubanID != "" && existing.DoubanID == cat.DoubanID {
			return existing, nil
		}
		if cat.ImdbID != "" && existing.ImdbID != "" && strings.EqualFold(existing.ImdbID, cat.ImdbID) {
			return existing, nil
		}
		if cat.BangumiID > 0 && existing.BangumiID == cat.BangumiID {
			return existing, nil
		}
		if cat.AniListID > 0 && existing.AniListID == cat.AniListID {
			return existing, nil
		}
		if cat.MangaDexID != "" && existing.MangaDexID != "" && strings.EqualFold(existing.MangaDexID, cat.MangaDexID) {
			return existing, nil
		}
		if cat.TmdbID > 0 && existing.TmdbID > 0 && existing.TmdbID != cat.TmdbID {
			continue
		}
		if cat.DoubanID != "" && existing.DoubanID != "" && existing.DoubanID != cat.DoubanID {
			continue
		}
		if cat.BangumiID > 0 && existing.BangumiID > 0 && existing.BangumiID != cat.BangumiID {
			continue
		}
		if cat.AniListID > 0 && existing.AniListID > 0 && existing.AniListID != cat.AniListID {
			continue
		}
		if cat.MangaDexID != "" && existing.MangaDexID != "" && !strings.EqualFold(existing.MangaDexID, cat.MangaDexID) {
			continue
		}
		if isConflictingAnimeSeriesType(cat.SeriesType, existing.SeriesType, cat.MediaType) {
			continue
		}
		if strings.EqualFold(existing.Title, title) && (cat.MediaType == "" || existing.MediaType == "" || existing.MediaType == cat.MediaType) {
			return existing, nil
		}
	}

	if cat.CatalogID == "" {
		cat.CatalogID = security.GenerateID("cat")
	}
	if cat.OriginalTitle == "" {
		cat.OriginalTitle = title
	}
	if cat.Year <= 0 {
		cat.Year = time.Now().Year()
	}
	if cat.Network == "" {
		cat.Network = "Streaming"
	}
	if cat.Status == "" {
		cat.Status = model.SeriesContinuing
	}
	if cat.SeriesType == "" {
		cat.SeriesType = model.SeriesStandard
	}
	if cat.RuntimeMinutes <= 0 {
		if cat.MediaType == "manga" || cat.SeriesType == model.SeriesManga {
			cat.RuntimeMinutes = 0
		} else if cat.SeriesType == model.SeriesAnime {
			cat.RuntimeMinutes = 24
		} else if cat.MediaType == "movie" {
			cat.RuntimeMinutes = 115
		} else {
			cat.RuntimeMinutes = 50
		}
	}
	if len(cat.Genres) == 0 {
		if cat.MediaType == "manga" || cat.SeriesType == model.SeriesManga {
			cat.Genres = []string{"漫画"}
		} else if cat.MediaType == "movie" {
			cat.Genres = []string{"电影"}
		} else {
			cat.Genres = []string{"剧情"}
		}
	}
	if cat.AccentHue == "" {
		cat.AccentHue = "#0EA5E9"
	}
	if cat.SeasonsCount <= 0 {
		cat.SeasonsCount = 1
	}
	if len(cat.Seasons) == 0 {
		if cat.SeasonsCount > 12 {
			cat.SeasonsCount = 12
		}
		if cat.EpisodesPerSeason <= 0 {
			cat.EpisodesPerSeason = 6
		}
		if cat.EpisodesPerSeason > 36 {
			cat.EpisodesPerSeason = 36
		}
	}

	if input.SaveToCatalog {
		existsInCat := false
		for _, c := range s.state.Workspace.Catalog {
			if strings.EqualFold(c.Title, cat.Title) ||
				(cat.TmdbID > 0 && c.TmdbID == cat.TmdbID) ||
				(cat.DoubanID != "" && c.DoubanID == cat.DoubanID) ||
				(cat.BangumiID > 0 && c.BangumiID == cat.BangumiID) ||
				(cat.AniListID > 0 && c.AniListID == cat.AniListID) ||
				(cat.MangaDexID != "" && strings.EqualFold(c.MangaDexID, cat.MangaDexID)) {
				existsInCat = true
				break
			}
		}
		if !existsInCat {
			catCopy := cat
			catCopy.Seasons = nil
			s.state.Workspace.Catalog = append([]model.CatalogSeriesItem{catCopy}, s.state.Workspace.Catalog...)
		}
	}

	seriesID := security.GenerateID("ser")
	loc, _ := s.primaryLocationLocked()
	now := time.Now().In(loc)
	today := FormatTodayISO(now)

	var seasons []model.Season
	if len(cat.Seasons) > 0 {
		seasons = buildSeasonsFromHydrated(seriesID, cat.Seasons, input.MonitorStrategy, today)
	}
	if len(seasons) == 0 {
		seasons = make([]model.Season, 0, cat.SeasonsCount)
		for sn := 1; sn <= cat.SeasonsCount; sn++ {
			eps := make([]model.Episode, 0, cat.EpisodesPerSeason)
			for en := 1; en <= cat.EpisodesPerSeason; en++ {
				epTitle := fmt.Sprintf("第 %d 集", en)
				if cat.MediaType == "movie" {
					epTitle = title + " (正片)"
				} else if cat.MediaType == "manga" || cat.SeriesType == model.SeriesManga {
					epTitle = fmt.Sprintf("第 %d 话", en)
				}
				eps = append(eps, model.Episode{
					ID:            fmt.Sprintf("ep-%s-s%de%d", seriesID, sn, en),
					SeasonNumber:  sn,
					EpisodeNumber: en,
					Title:         epTitle,
					AirDate:       "",
					Monitored:     input.MonitorStrategy != model.MonitorNone,
					Status:        model.EpisodeMissing,
				})
			}
			seasonTitle := ""
			if cat.MediaType == "movie" {
				seasonTitle = "正片"
			} else if cat.MediaType == "manga" || cat.SeriesType == model.SeriesManga {
				seasonTitle = fmt.Sprintf("第 %d 卷", sn)
			}
			seasons = append(seasons, model.Season{
				SeasonNumber: sn,
				Title:        seasonTitle,
				Monitored:    input.MonitorStrategy != model.MonitorNone,
				Episodes:     eps,
			})
		}
	}

	posterKey := cat.PosterKey
	if posterKey == "" {
		posterKey = cat.CatalogID
	}

	created := model.Series{
		ID:               seriesID,
		Title:            title,
		OriginalTitle:    cat.OriginalTitle,
		Year:             cat.Year,
		MediaType:        cat.MediaType,
		Source:           cat.Source,
		TmdbID:           cat.TmdbID,
		ImdbID:           cat.ImdbID,
		DoubanID:         cat.DoubanID,
		PosterURL:        strings.TrimSpace(cat.PosterURL),
		BackdropURL:      strings.TrimSpace(cat.BackdropURL),
		Rating:           cat.Rating,
		DoubanRating:     cat.DoubanRating,
		VoteCount:        cat.VoteCount,
		Cast:             cat.Cast,
		Directors:        cat.Directors,
		OriginCountry:    cat.OriginCountry,
		Network:          cat.Network,
		Status:           cat.Status,
		SeriesType:       cat.SeriesType,
		Monitored:        input.MonitorStrategy != model.MonitorNone,
		QualityProfileID: input.QualityProfileID,
		RootFolder:       input.RootFolder,
		RuntimeMinutes:   cat.RuntimeMinutes,
		Genres:           cloneNonNilSlice(cat.Genres),
		Overview:         cat.Overview,
		PosterKey:        posterKey,
		AccentHue:        cat.AccentHue,
		AddedAt:          today,
		LastRefreshedAt:  FormatLocalTimestamp(now),
		Seasons:          seasons,
	}
	applyCatalogExtendedFields(&created, cat, false)
	normalizeSeriesSlices(&created)

	s.state.Workspace.Series = append([]model.Series{created}, s.state.Workspace.Series...)
	if created.Monitored {
		s.bumpRssLibraryMonitorVersionLocked()
	}
	s.writeSeriesMetadataSidecarsLocked(created)
	if err := s.persistLocked(); err != nil {
		return model.Series{}, err
	}
	return created, nil
}

// RunScheduledAIScanIfEnabled is invoked periodically by the background scheduler when AutoScanOnSchedule is enabled.
func (s *Service) RunScheduledAIScanIfEnabled() {
	s.mu.RLock()
	aiCfg := store.NormalizeAIConfig(s.state.Workspace.AI)
	hasRoots := len(s.state.Workspace.RootFolders) > 0
	s.mu.RUnlock()

	if !aiCfg.Enabled || !aiCfg.AutoScanOnSchedule || !hasRoots {
		return
	}
	if ai.ValidateConfig(aiCfg, true) != nil {
		return
	}
	_, _ = s.RunScheduledTask("task-ai-scan")
}
