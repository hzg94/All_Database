package engine

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"jumai/internal/metadata"
	"jumai/internal/model"
	"jumai/internal/security"
	"jumai/internal/store"
)

// ============================================================================
// Series, Seasons, Episodes & Mass Editor
// ============================================================================

type AddSeriesInput struct {
	CatalogItem      model.CatalogSeriesItem `json:"catalogItem"`
	QualityProfileID string                  `json:"qualityProfileId"`
	RootFolder       string                  `json:"rootFolder"`
	MonitorStrategy  model.MonitorStrategy   `json:"monitorStrategy"`
	SearchMissingNow bool                    `json:"searchMissingNow"`
	SaveToCatalog    bool                    `json:"saveToCatalog"`
}

func (s *Service) AddSeries(input AddSeriesInput) (model.Series, int, error) {
	created, queued, _, err := s.AddSeriesEx(input)
	return created, queued, err
}

func (s *Service) AddSeriesEx(input AddSeriesInput) (model.Series, int, string, error) {
	hasExtID := input.CatalogItem.TmdbID > 0 ||
		strings.TrimSpace(input.CatalogItem.DoubanID) != "" ||
		strings.TrimSpace(input.CatalogItem.ImdbID) != "" ||
		input.CatalogItem.BangumiID > 0 ||
		input.CatalogItem.AniListID > 0 ||
		strings.TrimSpace(input.CatalogItem.MangaDexID) != ""
	if strings.TrimSpace(input.CatalogItem.Title) == "" && !hasExtID {
		return model.Series{}, 0, "", fmt.Errorf("%w: 剧集标题不能为空", ErrValidation)
	}

	// Perform metadata provider detail & episode/chapter hydration outside s.mu lock
	cat := s.hydrateCatalogItemForAdd(input.CatalogItem)

	s.mu.Lock()
	title := strings.TrimSpace(cat.Title)
	if title == "" {
		title = strings.TrimSpace(input.CatalogItem.Title)
	}
	if title == "" {
		s.mu.Unlock()
		return model.Series{}, 0, "", fmt.Errorf("%w: 剧集标题不能为空", ErrValidation)
	}
	cat.Title = title

	for _, existing := range s.state.Workspace.Series {
		if cat.TmdbID > 0 && existing.TmdbID == cat.TmdbID && (cat.MediaType == "" || existing.MediaType == "" || existing.MediaType == cat.MediaType) {
			s.mu.Unlock()
			return model.Series{}, 0, "", fmt.Errorf("%w: 《%s》(TMDB #%d) 已在剧集库中，无需重复添加", ErrValidation, existing.Title, cat.TmdbID)
		}
		if cat.DoubanID != "" && existing.DoubanID == cat.DoubanID {
			s.mu.Unlock()
			return model.Series{}, 0, "", fmt.Errorf("%w: 《%s》(豆瓣 #%s) 已在剧集库中，无需重复添加", ErrValidation, existing.Title, cat.DoubanID)
		}
		if cat.ImdbID != "" && existing.ImdbID != "" && strings.EqualFold(existing.ImdbID, cat.ImdbID) {
			s.mu.Unlock()
			return model.Series{}, 0, "", fmt.Errorf("%w: 《%s》(IMDb %s) 已在媒体库中，无需重复添加", ErrValidation, existing.Title, cat.ImdbID)
		}
		if cat.BangumiID > 0 && existing.BangumiID == cat.BangumiID {
			s.mu.Unlock()
			return model.Series{}, 0, "", fmt.Errorf("%w: 《%s》(Bangumi #%d) 已在媒体库中，无需重复添加", ErrValidation, existing.Title, cat.BangumiID)
		}
		if cat.AniListID > 0 && existing.AniListID == cat.AniListID {
			s.mu.Unlock()
			return model.Series{}, 0, "", fmt.Errorf("%w: 《%s》(AniList #%d) 已在媒体库中，无需重复添加", ErrValidation, existing.Title, cat.AniListID)
		}
		if cat.MangaDexID != "" && existing.MangaDexID != "" && strings.EqualFold(existing.MangaDexID, cat.MangaDexID) {
			s.mu.Unlock()
			return model.Series{}, 0, "", fmt.Errorf("%w: 《%s》(MangaDex) 已在媒体库中，无需重复添加", ErrValidation, existing.Title)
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
			s.mu.Unlock()
			return model.Series{}, 0, "", fmt.Errorf("%w: 《%s》已在剧集库中，无需重复添加", ErrValidation, title)
		}
	}

	isManga := strings.EqualFold(strings.TrimSpace(cat.MediaType), "manga") || cat.SeriesType == model.SeriesManga
	isMovie := strings.EqualFold(strings.TrimSpace(cat.MediaType), "movie")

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
		if isManga {
			if strings.TrimSpace(cat.Publisher) != "" {
				cat.Network = cat.Publisher
			} else {
				cat.Network = "漫画连载"
			}
		} else if isMovie {
			cat.Network = "院线电影"
		} else {
			cat.Network = "Streaming"
		}
	}
	if cat.Status == "" {
		cat.Status = model.SeriesContinuing
	}
	if isManga {
		cat.MediaType = "manga"
		cat.SeriesType = model.SeriesManga
	} else if cat.SeriesType == "" {
		cat.SeriesType = model.SeriesStandard
	}
	if cat.RuntimeMinutes <= 0 {
		if isManga {
			cat.RuntimeMinutes = 0
		} else if isMovie {
			cat.RuntimeMinutes = 115
		} else if cat.SeriesType == model.SeriesAnime {
			cat.RuntimeMinutes = 24
		} else {
			cat.RuntimeMinutes = 50
		}
	}
	if len(cat.Genres) == 0 {
		if isManga {
			cat.Genres = []string{"漫画"}
		} else if isMovie {
			cat.Genres = []string{"电影"}
		} else {
			cat.Genres = []string{"剧情"}
		}
	}
	if cat.AccentHue == "" {
		if isManga {
			cat.AccentHue = "#F97316"
		} else {
			cat.AccentHue = "#0EA5E9"
		}
	}
	if cat.SeasonsCount <= 0 {
		cat.SeasonsCount = 1
	}
	if len(cat.Seasons) == 0 {
		if cat.SeasonsCount > 12 {
			cat.SeasonsCount = 12
		}
		if cat.EpisodesPerSeason <= 0 {
			if isMovie {
				cat.EpisodesPerSeason = 1
			} else {
				cat.EpisodesPerSeason = 6
			}
		}
		if cat.EpisodesPerSeason > 36 && !isManga {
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
				isPastYear := cat.Year > 0 && cat.Year < now.Year()
				isFuture := !isMovie && !isManga && !isPastYear && sn == cat.SeasonsCount && en == cat.EpisodesPerSeason && cat.Status == model.SeriesContinuing
				airDate := ""
				if !isManga && !isPastYear && cat.Source != model.MetadataSourceDouban && cat.Source != model.MetadataSourceLocal {
					if isFuture {
						airDate = FormatTodayISO(now.AddDate(0, 0, 4))
					} else {
						offsetDays := (cat.EpisodesPerSeason - en + 1) * 7
						airDate = FormatTodayISO(now.AddDate(0, 0, -offsetDays))
					}
				}
				var monitored bool
				switch input.MonitorStrategy {
				case model.MonitorAll:
					monitored = true
				case model.MonitorFuture:
					monitored = isFuture
				case model.MonitorMissing:
					monitored = !isFuture
				default:
					monitored = false
				}
				epStatus := model.EpisodeMissing
				if isFuture {
					epStatus = model.EpisodeUpcoming
				}
				epTitle := fmt.Sprintf("第 %d 集", en)
				if isMovie {
					epTitle = title + " (正片)"
				} else if isManga {
					epTitle = fmt.Sprintf("第 %d 话", en)
				}
				eps = append(eps, model.Episode{
					ID:            fmt.Sprintf("ep-%s-s%de%d", seriesID, sn, en),
					SeasonNumber:  sn,
					EpisodeNumber: en,
					Title:         epTitle,
					AirDate:       airDate,
					Monitored:     monitored,
					Status:        epStatus,
				})
			}
			seasonTitle := ""
			if isMovie {
				seasonTitle = "正片"
			} else if isManga {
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

	if s.state.Workspace.Naming.RenameEpisodes && s.state.Workspace.Naming.AutoRenameOnScan {
		s.executeRenameLocked(map[string]bool{seriesID: true}, nil, nil, true, false, "新增剧集目录自动识别重命名")
	}
	s.ensureEmptySeriesFoldersLocked(map[string]bool{seriesID: true})
	s.writeSeriesMetadataSidecarsLocked(s.state.Workspace.Series[0])
	created = s.state.Workspace.Series[0]

	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return model.Series{}, 0, "", err
	}
	s.mu.Unlock()

	queuedCount := 0
	warningMsg := ""
	if input.SearchMissingNow {
		cnt, searchErr := s.SearchSeriesMissing(seriesID)
		if searchErr != nil {
			warningMsg = fmt.Sprintf("已添加《%s》，但%s，未自动推送下载任务", created.Title, trimValidationPrefix(searchErr.Error()))
			s.mu.Lock()
			s.pushNotificationLocked("health", fmt.Sprintf("《%s》未推送下载队列", created.Title), warningMsg, seriesID)
			_ = s.persistLocked()
			s.mu.Unlock()
		} else {
			queuedCount = cnt
			s.mu.RLock()
			for _, ser := range s.state.Workspace.Series {
				if ser.ID == seriesID {
					created = ser
					break
				}
			}
			s.mu.RUnlock()
		}
	}

	s.broadcastState("workspace_updated", map[string]any{"seriesId": seriesID})
	return created, queuedCount, warningMsg, nil
}

type UpdateSeriesInput struct {
	Title            *string             `json:"title,omitempty"`
	OriginalTitle    *string             `json:"originalTitle,omitempty"`
	Network          *string             `json:"network,omitempty"`
	Status           *model.SeriesStatus `json:"status,omitempty"`
	SeriesType       *model.SeriesType   `json:"seriesType,omitempty"`
	QualityProfileID *string             `json:"qualityProfileId,omitempty"`
	RootFolder       *string             `json:"rootFolder,omitempty"`
	Monitored        *bool               `json:"monitored,omitempty"`
	Overview         *string             `json:"overview,omitempty"`
	Tags             *[]string           `json:"tags,omitempty"`
	PosterURL        *string             `json:"posterUrl,omitempty"`
	PosterKey        *string             `json:"posterKey,omitempty"`
	BackdropURL      *string             `json:"backdropUrl,omitempty"`
	AccentHue        *string             `json:"accentHue,omitempty"`
	Rating           *float64            `json:"rating,omitempty"`
	DoubanRating     *float64            `json:"doubanRating,omitempty"`
	TmdbID           *int                `json:"tmdbId,omitempty"`
	DoubanID         *string             `json:"doubanId,omitempty"`
	ImdbID           *string             `json:"imdbId,omitempty"`
	BangumiID        *int                `json:"bangumiId,omitempty"`
	AniListID        *int                `json:"anilistId,omitempty"`
	MangaDexID       *string             `json:"mangadexId,omitempty"`
	MalID            *int                `json:"malId,omitempty"`
	Authors          *[]string           `json:"authors,omitempty"`
	Publisher        *string             `json:"publisher,omitempty"`
	Demographic      *string             `json:"demographic,omitempty"`
	ISBN             *string             `json:"isbn,omitempty"`
	VolumesCount     *int                `json:"volumesCount,omitempty"`
	ChaptersCount    *int                `json:"chaptersCount,omitempty"`
	ReleaseDate      *string             `json:"releaseDate,omitempty"`
	Tagline          *string             `json:"tagline,omitempty"`
	Certification    *string             `json:"certification,omitempty"`
	CollectionName   *string             `json:"collectionName,omitempty"`
}

func (s *Service) UpdateSeries(seriesID string, input UpdateSeriesInput) (model.Series, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.state.Workspace.Series {
		if s.state.Workspace.Series[i].ID != seriesID {
			continue
		}
		ser := &s.state.Workspace.Series[i]
		pathRelevantChanged := false
		if input.Title != nil && strings.TrimSpace(*input.Title) != "" {
			nextTitle := strings.TrimSpace(*input.Title)
			if ser.Title != nextTitle {
				ser.Title = nextTitle
				pathRelevantChanged = true
			}
		}
		if input.OriginalTitle != nil && strings.TrimSpace(*input.OriginalTitle) != "" {
			nextOrig := strings.TrimSpace(*input.OriginalTitle)
			if ser.OriginalTitle != nextOrig {
				ser.OriginalTitle = nextOrig
				pathRelevantChanged = true
			}
		}
		if input.Network != nil && strings.TrimSpace(*input.Network) != "" {
			ser.Network = strings.TrimSpace(*input.Network)
		}
		if input.Status != nil && *input.Status != "" {
			ser.Status = *input.Status
		}
		rssMatchRelevantChanged := pathRelevantChanged
		if input.SeriesType != nil && *input.SeriesType != "" {
			if ser.SeriesType != *input.SeriesType {
				ser.SeriesType = *input.SeriesType
				pathRelevantChanged = true
				rssMatchRelevantChanged = true
			}
		}
		if input.QualityProfileID != nil && *input.QualityProfileID != "" {
			if ser.QualityProfileID != *input.QualityProfileID {
				ser.QualityProfileID = *input.QualityProfileID
				rssMatchRelevantChanged = true
			}
		}
		if input.RootFolder != nil && *input.RootFolder != "" {
			if ser.RootFolder != *input.RootFolder {
				ser.RootFolder = *input.RootFolder
				pathRelevantChanged = true
			}
		}
		if input.Monitored != nil {
			if !ser.Monitored && *input.Monitored {
				rssMatchRelevantChanged = true
			}
			ser.Monitored = *input.Monitored
		}
		if ser.Monitored && rssMatchRelevantChanged {
			s.bumpRssLibraryMonitorVersionLocked()
		}
		if input.Overview != nil {
			ser.Overview = strings.TrimSpace(*input.Overview)
		}
		if input.Tags != nil {
			ser.Tags = cleanStringList(*input.Tags)
		}
		if input.PosterURL != nil {
			ser.PosterURL = strings.TrimSpace(*input.PosterURL)
		}
		if input.PosterKey != nil && strings.TrimSpace(*input.PosterKey) != "" {
			ser.PosterKey = strings.TrimSpace(*input.PosterKey)
		}
		if input.BackdropURL != nil {
			ser.BackdropURL = strings.TrimSpace(*input.BackdropURL)
		}
		if input.AccentHue != nil && strings.TrimSpace(*input.AccentHue) != "" {
			ser.AccentHue = strings.TrimSpace(*input.AccentHue)
		}
		if input.Rating != nil && *input.Rating >= 0 && *input.Rating <= 10 {
			ser.Rating = math.Round(*input.Rating*10) / 10
		}
		if input.DoubanRating != nil && *input.DoubanRating >= 0 && *input.DoubanRating <= 10 {
			ser.DoubanRating = math.Round(*input.DoubanRating*10) / 10
		}
		if input.TmdbID != nil && *input.TmdbID >= 0 {
			if ser.TmdbID != *input.TmdbID {
				ser.TmdbID = *input.TmdbID
				pathRelevantChanged = true
			}
		}
		if input.DoubanID != nil {
			ser.DoubanID = strings.TrimSpace(*input.DoubanID)
		}
		if input.ImdbID != nil {
			nextImdb := strings.TrimSpace(*input.ImdbID)
			if ser.ImdbID != nextImdb {
				ser.ImdbID = nextImdb
				pathRelevantChanged = true
			}
		}
		if input.BangumiID != nil && *input.BangumiID >= 0 {
			if ser.BangumiID != *input.BangumiID {
				ser.BangumiID = *input.BangumiID
				pathRelevantChanged = true
			}
		}
		if input.AniListID != nil && *input.AniListID >= 0 {
			if ser.AniListID != *input.AniListID {
				ser.AniListID = *input.AniListID
				pathRelevantChanged = true
			}
		}
		if input.MangaDexID != nil {
			ser.MangaDexID = strings.TrimSpace(*input.MangaDexID)
		}
		if input.MalID != nil && *input.MalID >= 0 {
			ser.MalID = *input.MalID
		}
		if input.Authors != nil {
			ser.Authors = cleanStringList(*input.Authors)
			pathRelevantChanged = true
		}
		if input.Publisher != nil {
			ser.Publisher = strings.TrimSpace(*input.Publisher)
		}
		if input.Demographic != nil {
			ser.Demographic = strings.TrimSpace(*input.Demographic)
		}
		if input.ISBN != nil {
			ser.ISBN = strings.TrimSpace(*input.ISBN)
		}
		if input.VolumesCount != nil && *input.VolumesCount >= 0 {
			ser.VolumesCount = *input.VolumesCount
		}
		if input.ChaptersCount != nil && *input.ChaptersCount >= 0 {
			ser.ChaptersCount = *input.ChaptersCount
		}
		if input.ReleaseDate != nil {
			ser.ReleaseDate = strings.TrimSpace(*input.ReleaseDate)
		}
		if input.Tagline != nil {
			ser.Tagline = strings.TrimSpace(*input.Tagline)
		}
		if input.Certification != nil {
			ser.Certification = strings.TrimSpace(*input.Certification)
		}
		if input.CollectionName != nil {
			ser.CollectionName = strings.TrimSpace(*input.CollectionName)
		}
		normalizeSeriesSlices(ser)
		if pathRelevantChanged && s.state.Workspace.Naming.RenameEpisodes && s.state.Workspace.Naming.AutoRenameOnUpdate {
			s.executeRenameLocked(map[string]bool{seriesID: true}, nil, nil, s.state.Workspace.Naming.AutoRenameOnScan, false, "剧集配置更新自动重命名")
		}
		s.ensureEmptySeriesFoldersLocked(map[string]bool{seriesID: true})
		if err := s.persistLocked(); err != nil {
			return model.Series{}, err
		}
		s.broadcastState("workspace_updated", map[string]any{"seriesId": seriesID})
		return s.state.Workspace.Series[i], nil
	}
	return model.Series{}, ErrNotFound
}

type MassEditSeriesInput struct {
	SeriesIDs        []string `json:"seriesIds"`
	Monitored        *bool    `json:"monitored,omitempty"`
	QualityProfileID string   `json:"qualityProfileId,omitempty"`
	RootFolder       string   `json:"rootFolder,omitempty"`
	Delete           bool     `json:"delete,omitempty"`
	DeleteFiles      *bool    `json:"deleteFiles,omitempty"`
}

func sumSeriesDownloadedSizeGB(ser model.Series) float64 {
	var total float64
	for _, sea := range ser.Seasons {
		for _, ep := range sea.Episodes {
			if ep.Status == model.EpisodeDownloaded && ep.SizeGB > 0 {
				total += ep.SizeGB
			}
		}
	}
	return total
}

func formatSeriesDeletedHistoryDetail(deleteFiles bool, stats DeleteMediaStats) string {
	if !deleteFiles {
		return "已从剧集库移除剧集记录（保留磁盘物理文件）"
	}
	if stats.DeletedFiles > 0 || stats.DeletedDirs > 0 {
		parts := make([]string, 0, 3)
		if stats.DeletedFiles > 0 {
			parts = append(parts, fmt.Sprintf("删除 %d 个视频文件", stats.DeletedFiles))
		}
		if stats.DeletedSidecars > 0 {
			parts = append(parts, fmt.Sprintf("%d 个外挂字幕/NFO", stats.DeletedSidecars))
		}
		if stats.DeletedDirs > 0 {
			parts = append(parts, fmt.Sprintf("清理 %d 个剧集/分季目录", stats.DeletedDirs))
		}
		return "已从剧集库移除并同步清理磁盘物理文件（" + strings.Join(parts, "，") + "）"
	}
	return "已从剧集库移除（磁盘无已入库物理文件）"
}

func (s *Service) MassEditSeries(input MassEditSeriesInput) (int, error) {
	affected, _, err := s.MassEditSeriesEx(input)
	return affected, err
}

func (s *Service) MassEditSeriesEx(input MassEditSeriesInput) (int, DeleteMediaStats, error) {
	s.mu.Lock()

	var stats DeleteMediaStats
	if len(input.SeriesIDs) == 0 {
		s.mu.Unlock()
		return 0, stats, fmt.Errorf("%w: 请至少选择一部剧集", ErrValidation)
	}
	idSet := make(map[string]bool, len(input.SeriesIDs))
	for _, id := range input.SeriesIDs {
		idSet[id] = true
	}

	var cleanups []*postImportClientCleanup
	affected := 0
	if input.Delete {
		deleteFiles := true
		if input.DeleteFiles != nil {
			deleteFiles = *input.DeleteFiles
		}

		deletedSeries := make([]model.Series, 0, len(input.SeriesIDs))
		nextSeries := make([]model.Series, 0, len(s.state.Workspace.Series))
		for _, ser := range s.state.Workspace.Series {
			if idSet[ser.ID] {
				deletedSeries = append(deletedSeries, ser)
				affected++
				continue
			}
			nextSeries = append(nextSeries, ser)
		}

		if deleteFiles && len(deletedSeries) > 0 {
			delStats, delErr := s.deleteSeriesPhysicalFilesLocked(deletedSeries, nextSeries)
			if delErr != nil {
				s.mu.Unlock()
				return 0, delStats, delErr
			}
			stats = delStats
		}

		nextQueue := make([]model.QueueItem, 0, len(s.state.Workspace.Queue))
		for _, q := range s.state.Workspace.Queue {
			if !idSet[q.SeriesID] {
				nextQueue = append(nextQueue, q)
				continue
			}
			if q.ExternalID != "" || q.InfoHash != "" {
				if dc, ok := resolveClientForQueueItem(s.state.Workspace.DownloadClients, q); ok && dc.Enabled {
					cleanups = append(cleanups, &postImportClientCleanup{
						client:           dc,
						externalID:       q.ExternalID,
						infoHash:         q.InfoHash,
						removeClientTask: true,
						deleteFiles:      deleteFiles || dc.RemoveFailedDownloads || q.Status != "completed",
					})
				}
			}
		}

		s.state.Workspace.Series = nextSeries
		s.state.Workspace.Queue = nextQueue

		if deleteFiles {
			for _, ser := range deletedSeries {
				reclaim := sumSeriesDownloadedSizeGB(ser)
				if reclaim <= 0 {
					continue
				}
				for rfIdx := range s.state.Workspace.RootFolders {
					if s.state.Workspace.RootFolders[rfIdx].Path == ser.RootFolder && s.state.Workspace.RootFolders[rfIdx].IsSimulated {
						s.state.Workspace.RootFolders[rfIdx].FreeSpaceGB = math.Round((s.state.Workspace.RootFolders[rfIdx].FreeSpaceGB+reclaim)*100) / 100
					}
				}
			}
		}
		for i := range s.state.Workspace.RootFolders {
			s.state.Workspace.RootFolders[i] = ProbeRootFolder(s.state.Workspace.RootFolders[i], s.state.Workspace.Series)
		}

		nowLabel := FormatLocalTimestamp(time.Now())
		detail := formatSeriesDeletedHistoryDetail(deleteFiles, stats)
		for _, ser := range deletedSeries {
			hist := model.HistoryRecord{
				ID:          security.GenerateID("hist"),
				SeriesID:    ser.ID,
				SeriesTitle: ser.Title,
				EventType:   model.HistoryDeleted,
				SourceTitle: ser.RootFolder,
				Timestamp:   nowLabel,
				Details:     detail,
			}
			s.state.Workspace.History = append([]model.HistoryRecord{hist}, s.state.Workspace.History...)
		}
	} else {
		rssBump := false
		for i := range s.state.Workspace.Series {
			if !idSet[s.state.Workspace.Series[i].ID] {
				continue
			}
			if input.Monitored != nil {
				if !s.state.Workspace.Series[i].Monitored && *input.Monitored {
					rssBump = true
				}
				s.state.Workspace.Series[i].Monitored = *input.Monitored
			}
			if input.QualityProfileID != "" {
				if s.state.Workspace.Series[i].QualityProfileID != input.QualityProfileID {
					rssBump = true
				}
				s.state.Workspace.Series[i].QualityProfileID = input.QualityProfileID
			}
			if input.RootFolder != "" {
				s.state.Workspace.Series[i].RootFolder = input.RootFolder
			}
			affected++
		}
		if rssBump {
			s.bumpRssLibraryMonitorVersionLocked()
		}
		if input.RootFolder != "" && s.state.Workspace.Naming.RenameEpisodes && s.state.Workspace.Naming.AutoRenameOnUpdate {
			s.executeRenameLocked(idSet, nil, nil, false, false, "批量变更根目录自动重命名")
		}
		s.ensureEmptySeriesFoldersLocked(idSet)
	}

	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return 0, stats, err
	}
	s.mu.Unlock()

	for _, c := range cleanups {
		c.run()
	}

	s.broadcastState("workspace_updated", map[string]any{
		"massEdit":     affected,
		"deletedFiles": stats.DeletedFiles,
	})
	return affected, stats, nil
}

func (s *Service) DeleteSeries(seriesID string) error {
	_, err := s.DeleteSeriesWithOptions(seriesID, true)
	return err
}

func (s *Service) DeleteSeriesWithOptions(seriesID string, deleteFiles bool) (DeleteMediaStats, error) {
	s.mu.Lock()

	var stats DeleteMediaStats
	var targetSer model.Series
	found := false
	next := make([]model.Series, 0, len(s.state.Workspace.Series))
	for _, ser := range s.state.Workspace.Series {
		if ser.ID == seriesID {
			found = true
			targetSer = ser
			continue
		}
		next = append(next, ser)
	}
	if !found {
		s.mu.Unlock()
		return stats, ErrNotFound
	}

	if deleteFiles {
		delStats, err := s.deleteSeriesPhysicalFilesLocked([]model.Series{targetSer}, next)
		if err != nil {
			s.mu.Unlock()
			return delStats, err
		}
		stats = delStats
	}

	var cleanups []*postImportClientCleanup
	nextQ := make([]model.QueueItem, 0, len(s.state.Workspace.Queue))
	for _, q := range s.state.Workspace.Queue {
		if q.SeriesID != seriesID {
			nextQ = append(nextQ, q)
			continue
		}
		if q.ExternalID != "" || q.InfoHash != "" {
			if dc, ok := resolveClientForQueueItem(s.state.Workspace.DownloadClients, q); ok && dc.Enabled {
				cleanups = append(cleanups, &postImportClientCleanup{
					client:           dc,
					externalID:       q.ExternalID,
					infoHash:         q.InfoHash,
					removeClientTask: true,
					deleteFiles:      deleteFiles || dc.RemoveFailedDownloads || q.Status != "completed",
				})
			}
		}
	}

	s.state.Workspace.Series = next
	s.state.Workspace.Queue = nextQ

	if deleteFiles {
		if reclaim := sumSeriesDownloadedSizeGB(targetSer); reclaim > 0 {
			for rfIdx := range s.state.Workspace.RootFolders {
				if s.state.Workspace.RootFolders[rfIdx].Path == targetSer.RootFolder && s.state.Workspace.RootFolders[rfIdx].IsSimulated {
					s.state.Workspace.RootFolders[rfIdx].FreeSpaceGB = math.Round((s.state.Workspace.RootFolders[rfIdx].FreeSpaceGB+reclaim)*100) / 100
				}
			}
		}
	}
	for i := range s.state.Workspace.RootFolders {
		s.state.Workspace.RootFolders[i] = ProbeRootFolder(s.state.Workspace.RootFolders[i], s.state.Workspace.Series)
	}

	hist := model.HistoryRecord{
		ID:          security.GenerateID("hist"),
		SeriesID:    targetSer.ID,
		SeriesTitle: targetSer.Title,
		EventType:   model.HistoryDeleted,
		SourceTitle: targetSer.RootFolder,
		Timestamp:   FormatLocalTimestamp(time.Now()),
		Details:     formatSeriesDeletedHistoryDetail(deleteFiles, stats),
	}
	s.state.Workspace.History = append([]model.HistoryRecord{hist}, s.state.Workspace.History...)

	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return stats, err
	}
	s.mu.Unlock()

	for _, c := range cleanups {
		c.run()
	}

	s.broadcastState("workspace_updated", map[string]any{
		"deletedSeriesId": seriesID,
		"deletedFiles":    stats.DeletedFiles,
	})
	return stats, nil
}

func (s *Service) ToggleSeriesMonitor(seriesID string) (model.Series, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.Workspace.Series {
		if s.state.Workspace.Series[i].ID == seriesID {
			s.state.Workspace.Series[i].Monitored = !s.state.Workspace.Series[i].Monitored
			if s.state.Workspace.Series[i].Monitored {
				s.bumpRssLibraryMonitorVersionLocked()
				s.ensureEmptySeriesFoldersLocked(map[string]bool{seriesID: true})
			}
			if err := s.persistBucketsLocked(store.BucketSeries, store.BucketRssSync); err != nil {
				return model.Series{}, err
			}
			s.broadcastState("workspace_updated", nil)
			return s.state.Workspace.Series[i], nil
		}
	}
	return model.Series{}, ErrNotFound
}

func (s *Service) ToggleSeasonMonitor(seriesID string, seasonNumber int) (model.Series, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.Workspace.Series {
		if s.state.Workspace.Series[i].ID != seriesID {
			continue
		}
		for j := range s.state.Workspace.Series[i].Seasons {
			season := &s.state.Workspace.Series[i].Seasons[j]
			if season.SeasonNumber == seasonNumber {
				next := !season.Monitored
				season.Monitored = next
				for k := range season.Episodes {
					season.Episodes[k].Monitored = next
				}
				if next {
					s.bumpRssLibraryMonitorVersionLocked()
					s.ensureEmptySeriesFoldersLocked(map[string]bool{seriesID: true})
				}
				if err := s.persistBucketsLocked(store.BucketSeries, store.BucketRssSync); err != nil {
					return model.Series{}, err
				}
				s.broadcastState("workspace_updated", nil)
				return s.state.Workspace.Series[i], nil
			}
		}
	}
	return model.Series{}, ErrNotFound
}

func (s *Service) ToggleEpisodeMonitor(seriesID, episodeID string) (model.Series, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.Workspace.Series {
		if s.state.Workspace.Series[i].ID != seriesID {
			continue
		}
		for j := range s.state.Workspace.Series[i].Seasons {
			for k := range s.state.Workspace.Series[i].Seasons[j].Episodes {
				ep := &s.state.Workspace.Series[i].Seasons[j].Episodes[k]
				if ep.ID == episodeID {
					ep.Monitored = !ep.Monitored
					if ep.Monitored {
						s.bumpRssLibraryMonitorVersionLocked()
					}
					if err := s.persistBucketsLocked(store.BucketSeries, store.BucketRssSync); err != nil {
						return model.Series{}, err
					}
					s.broadcastState("workspace_updated", nil)
					return s.state.Workspace.Series[i], nil
				}
			}
		}
	}
	return model.Series{}, ErrNotFound
}

// DeleteEpisodeFile removes the physical media file (plus matching sidecars) of an episode from disk and marks it as missing.
func (s *Service) DeleteEpisodeFile(seriesID, episodeID string) (model.Series, error) {
	ser, _, err := s.DeleteEpisodeFileEx(seriesID, episodeID)
	return ser, err
}

// DeleteEpisodeFileEx deletes the physical episode video file & sidecars on disk, prunes empty season folders, and resets episode state to missing.
func (s *Service) DeleteEpisodeFileEx(seriesID, episodeID string) (model.Series, DeleteMediaStats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var stats DeleteMediaStats

	stillReferencedFiles := make(map[string]bool)
	mountedRoots := make(map[string]bool, len(s.state.Workspace.RootFolders)+len(s.state.Workspace.Series))
	protectedRoots := make(map[string]bool, len(s.state.Workspace.RootFolders)+len(s.state.Workspace.Series))

	for _, rf := range s.state.Workspace.RootFolders {
		if clean := filepath.Clean(strings.TrimSpace(rf.Path)); clean != "" && strings.HasPrefix(clean, "/") {
			mountedRoots[clean] = true
			protectedRoots[clean] = true
		}
	}
	for _, otherSer := range s.state.Workspace.Series {
		if rawRoot := strings.TrimSpace(otherSer.RootFolder); rawRoot != "" && strings.HasPrefix(rawRoot, "/") {
			cleanRoot := filepath.Clean(rawRoot)
			mountedRoots[cleanRoot] = true
			protectedRoots[cleanRoot] = true
		}
		for _, sea := range otherSer.Seasons {
			for _, otherEp := range sea.Episodes {
				if otherSer.ID == seriesID && otherEp.ID == episodeID {
					continue
				}
				if rawFP := strings.TrimSpace(otherEp.FilePath); rawFP != "" && strings.HasPrefix(rawFP, "/") {
					stillReferencedFiles[filepath.Clean(rawFP)] = true
				}
			}
		}
	}

	for i := range s.state.Workspace.Series {
		if s.state.Workspace.Series[i].ID != seriesID {
			continue
		}
		ser := &s.state.Workspace.Series[i]
		for j := range ser.Seasons {
			for k := range ser.Seasons[j].Episodes {
				ep := &ser.Seasons[j].Episodes[k]
				if ep.ID != episodeID {
					continue
				}
				oldSize := ep.SizeGB
				oldQuality := ep.Quality
				oldPath := strings.TrimSpace(ep.FilePath)

				delStats, sharedWithOther, fileExisted, delErr := s.deleteSingleEpisodePhysicalFileLocked(
					oldPath,
					ser.RootFolder,
					stillReferencedFiles,
					protectedRoots,
					mountedRoots,
				)
				if delErr != nil {
					return model.Series{}, delStats, delErr
				}
				stats = delStats

				nowLabel := FormatLocalTimestamp(time.Now())
				ep.Status = model.EpisodeMissing
				ep.Quality = ""
				ep.SizeGB = 0
				ep.ReleaseGroup = ""
				ep.FilePath = ""
				ep.ManualInPlace = false
				ser.LastRefreshedAt = nowLabel
				if ser.Monitored && ep.Monitored {
					s.bumpRssLibraryMonitorVersionLocked()
				}

				// Reclaim simulated root folder disk space if virtual, and refresh real Statfs disk capacity
				if !sharedWithOther && oldSize > 0 {
					for rfIdx := range s.state.Workspace.RootFolders {
						if s.state.Workspace.RootFolders[rfIdx].Path == ser.RootFolder && s.state.Workspace.RootFolders[rfIdx].IsSimulated {
							s.state.Workspace.RootFolders[rfIdx].FreeSpaceGB = math.Round((s.state.Workspace.RootFolders[rfIdx].FreeSpaceGB+oldSize)*100) / 100
						}
					}
				}
				for rfIdx := range s.state.Workspace.RootFolders {
					s.state.Workspace.RootFolders[rfIdx] = ProbeRootFolder(s.state.Workspace.RootFolders[rfIdx], s.state.Workspace.Series)
				}

				details := "已移除分集入库记录，状态重置为缺失"
				switch {
				case stats.DeletedFiles > 0 && stats.DeletedSidecars > 0:
					details = fmt.Sprintf("已从磁盘删除分集物理视频文件（同步删除 %d 个外挂字幕/NFO），状态重置为缺失", stats.DeletedSidecars)
				case stats.DeletedFiles > 0:
					details = "已从磁盘删除分集物理视频文件，状态重置为缺失"
				case sharedWithOther:
					details = "该物理视频文件仍被其他分集共用，已解除本集关联并重置为缺失"
				case !fileExisted && oldPath != "":
					details = "原磁盘物理文件已不存在，已清理入库记录并重置为缺失"
				}

				hist := model.HistoryRecord{
					ID:            security.GenerateID("hist"),
					SeriesID:      ser.ID,
					SeriesTitle:   ser.Title,
					SeasonNumber:  ep.SeasonNumber,
					EpisodeNumber: ep.EpisodeNumber,
					EpisodeTitle:  ep.Title,
					EventType:     model.HistoryDeleted,
					Quality:       oldQuality,
					SourceTitle:   oldPath,
					Timestamp:     nowLabel,
					Details:       details,
				}
				s.state.Workspace.History = append([]model.HistoryRecord{hist}, s.state.Workspace.History...)

				if err := s.persistLocked(); err != nil {
					return model.Series{}, stats, err
				}
				s.broadcastState("workspace_updated", map[string]any{
					"deletedEpisodeFile": episodeID,
					"deletedFiles":       stats.DeletedFiles,
				})
				return *ser, stats, nil
			}
		}
	}
	return model.Series{}, stats, ErrNotFound
}

type linkedSeriesHydrateTarget struct {
	seriesID string
	seed     model.CatalogSeriesItem
}

// hydrateLinkedSeriesBatch fetches live TMDB/Douban metadata outside s.mu.Lock() for either a specific seriesID
// or all monitored non-ended series linked to an enabled external metadata provider.
func (s *Service) hydrateLinkedSeriesBatch(seriesID string) map[string]model.CatalogSeriesItem {
	if s.meta == nil {
		return nil
	}
	s.mu.RLock()
	cfg := store.NormalizeMetadataConfig(s.state.Workspace.Metadata)
	tmdbReady := cfg.TmdbEnabled && strings.TrimSpace(cfg.TmdbAPIKey) != ""
	doubanReady := cfg.DoubanEnabled
	omdbReady := cfg.OmdbEnabled && strings.TrimSpace(cfg.OmdbAPIKey) != ""
	bangumiReady := cfg.BangumiEnabled
	anilistReady := cfg.AniListEnabled
	mangadexReady := cfg.MangaDexEnabled
	var targets []linkedSeriesHydrateTarget
	for _, ser := range s.state.Workspace.Series {
		if seriesID != "" {
			if ser.ID != seriesID {
				continue
			}
		} else if !ser.Monitored || ser.Status == model.SeriesEnded {
			continue
		}
		canHydrateTMDB := ser.TmdbID > 0 && tmdbReady
		canHydrateDouban := strings.TrimSpace(ser.DoubanID) != "" && doubanReady
		canHydrateOMDb := strings.TrimSpace(ser.ImdbID) != "" && omdbReady
		canHydrateBangumi := ser.BangumiID > 0 && bangumiReady
		canHydrateAniList := ser.AniListID > 0 && anilistReady
		canHydrateMangaDex := strings.TrimSpace(ser.MangaDexID) != "" && mangadexReady
		if !canHydrateTMDB && !canHydrateDouban && !canHydrateOMDb && !canHydrateBangumi && !canHydrateAniList && !canHydrateMangaDex {
			continue
		}
		targets = append(targets, linkedSeriesHydrateTarget{
			seriesID: ser.ID,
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
	s.mu.RUnlock()

	if len(targets) == 0 {
		return nil
	}

	perTimeout := 10 * time.Second
	if len(targets) == 1 {
		perTimeout = 15 * time.Second
	}
	results := make(map[string]model.CatalogSeriesItem, len(targets))
	var resMu sync.Mutex
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup
	for _, t := range targets {
		wg.Add(1)
		go func(target linkedSeriesHydrateTarget) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			ctx, cancel := context.WithTimeout(context.Background(), perTimeout)
			if seriesID != "" {
				// Explicit per-series refresh always bypasses read cache to pull latest air dates/episodes
				ctx = metadata.WithBypassCache(ctx)
			}
			defer cancel()
			if hydrated, hErr := s.meta.HydrateDetail(ctx, cfg, target.seed); hErr == nil && hydrated.Title != "" {
				resMu.Lock()
				results[target.seriesID] = hydrated
				resMu.Unlock()
			}
		}(t)
	}
	wg.Wait()
	return results
}

// RefreshSeriesMetadata syncs external TMDB/Douban metadata when linked, flips aired upcoming episodes to missing,
// reconciles on-disk episode files (resetting missing files without fabricating fake local paths), and updates timestamps.
func (s *Service) RefreshSeriesMetadata(seriesID string) (updatedEpisodes int, err error) {
	hydratedMap := s.hydrateLinkedSeriesBatch(seriesID)

	s.mu.Lock()
	defer s.mu.Unlock()

	loc, canonicalTZ := s.primaryLocationLocked()
	nowInTZ := time.Now().In(loc)
	today := FormatTodayISO(nowInTZ)
	nowLabel := FormatLocalTimestamp(nowInTZ)
	found := false
	var scope map[string]bool
	if seriesID != "" {
		scope = map[string]bool{seriesID: true}
	}

	rssBump := false
	for i := range s.state.Workspace.Series {
		if seriesID != "" && s.state.Workspace.Series[i].ID != seriesID {
			continue
		}
		found = true
		ser := &s.state.Workspace.Series[i]
		if hydrated, ok := hydratedMap[ser.ID]; ok {
			mergedCnt := mergeExternalMetadataIntoSeries(ser, hydrated, today, false)
			updatedEpisodes += mergedCnt
			if mergedCnt > 0 && ser.Monitored {
				rssBump = true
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
						updatedEpisodes++
						if ser.Monitored && ser.Seasons[j].Monitored && ep.Monitored {
							rssBump = true
						}
					}
				}
			}
		}
	}
	if seriesID != "" && !found {
		return 0, ErrNotFound
	}
	if rssBump {
		s.bumpRssLibraryMonitorVersionLocked()
	}
	missingReset, sizeUpdated := s.reconcileSeriesDiskFilesLocked(scope, today, canonicalTZ)
	updatedEpisodes += missingReset + sizeUpdated

	if s.state.Workspace.Naming.RenameEpisodes && (s.state.Workspace.Naming.AutoRenameOnUpdate || s.state.Workspace.Naming.AutoRenameOnScan) {
		renameRes := s.executeRenameLocked(scope, nil, nil, s.state.Workspace.Naming.AutoRenameOnScan, false, "同步排期与磁盘自动重命名")
		updatedEpisodes += renameRes.RenamedCount + renameRes.ImportedCount
	}
	s.ensureEmptySeriesFoldersLocked(scope)
	if s.state.Workspace.Naming.AutoWriteMetadataFiles {
		for i := range s.state.Workspace.Series {
			if len(scope) == 0 || scope[s.state.Workspace.Series[i].ID] {
				s.writeSeriesMetadataSidecarsLocked(s.state.Workspace.Series[i])
			}
		}
	}
	for i := range s.state.Workspace.RootFolders {
		s.state.Workspace.RootFolders[i] = ProbeRootFolder(s.state.Workspace.RootFolders[i], s.state.Workspace.Series)
	}
	if err := s.persistLocked(); err != nil {
		return 0, err
	}
	s.broadcastState("workspace_updated", nil)
	return updatedEpisodes, nil
}
