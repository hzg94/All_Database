package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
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

func (s *Service) GetMetadataDetail(ctx context.Context, source, mediaType string, tmdbID int, doubanID string) (model.CatalogSeriesItem, error) {
	cfg := s.getMetadataConfigSnapshot()
	if tmdbID <= 0 && strings.TrimSpace(doubanID) == "" {
		return model.CatalogSeriesItem{}, fmt.Errorf("%w: 请提供有效的 tmdbId 或 doubanId", ErrValidation)
	}
	seed := model.CatalogSeriesItem{
		Source:    model.MetadataSource(strings.ToLower(strings.TrimSpace(source))),
		MediaType: strings.ToLower(strings.TrimSpace(mediaType)),
		TmdbID:    tmdbID,
		DoubanID:  strings.TrimSpace(doubanID),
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
	cfg := s.getMetadataConfigSnapshot()
	data, ct, err := s.meta.FetchImage(ctx, cfg, rawURL)
	if err != nil {
		if errors.Is(err, metadata.ErrImageDisallowed) {
			return nil, "", fmt.Errorf("%w: %s", ErrValidation, err.Error())
		}
		return nil, "", err
	}
	return data, ct, nil
}

func (s *Service) UpdateMetadataConfig(cfg model.MetadataConfig) (model.MetadataConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	prev := store.NormalizeMetadataConfig(s.state.Workspace.Metadata)
	normalized := store.NormalizeMetadataConfig(cfg)
	// Preserve explicitly cleared APIKey/HttpProxy/DoubanCookie if user cleared them
	normalized.TmdbAPIKey = strings.TrimSpace(cfg.TmdbAPIKey)
	normalized.DoubanCookie = strings.TrimSpace(cfg.DoubanCookie)
	normalized.HttpProxy = strings.TrimSpace(cfg.HttpProxy)
	normalized.TmdbEnabled = cfg.TmdbEnabled
	normalized.DoubanEnabled = cfg.DoubanEnabled
	normalized.EnableImageProxy = cfg.EnableImageProxy

	switch normalized.PreferSource {
	case model.MetadataSourceHybrid, model.MetadataSourceTMDB, model.MetadataSourceDouban:
	default:
		normalized.PreferSource = model.MetadataSourceHybrid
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

	s.state.Workspace.Metadata = normalized
	s.meta.ClearCache()

	if err := s.persistLocked(); err != nil {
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
		cfg = store.NormalizeMetadataConfig(*draft)
		cfg.TmdbAPIKey = strings.TrimSpace(draft.TmdbAPIKey)
		if cfg.TmdbAPIKey == "" {
			cfg.TmdbAPIKey = savedKey
		}
		cfg.DoubanCookie = strings.TrimSpace(draft.DoubanCookie)
		if cfg.DoubanCookie == "" {
			cfg.DoubanCookie = savedCookie
		}
		cfg.HttpProxy = strings.TrimSpace(draft.HttpProxy)
	}

	normTarget := strings.ToLower(strings.TrimSpace(target))
	var (
		okT, okD     bool
		msT, msD     int
		msgT, msgD   string
		ranT, ranD   bool
	)
	switch normTarget {
	case "tmdb":
		okT, msT, msgT = s.meta.TestTMDB(ctx, cfg)
		ranT = true
	case "douban":
		okD, msD, msgD = s.meta.TestDouban(ctx, cfg)
		ranD = true
	default:
		okT, msT, msgT = s.meta.TestTMDB(ctx, cfg)
		okD, msD, msgD = s.meta.TestDouban(ctx, cfg)
		ranT, ranD = true, true
	}

	nowLabel := FormatLocalTimestamp(time.Now())
	s.mu.Lock()
	cur := store.NormalizeMetadataConfig(s.state.Workspace.Metadata)
	changed := false
	if ranT && cur.TmdbBaseURL == cfg.TmdbBaseURL && strings.TrimSpace(cur.TmdbAPIKey) == strings.TrimSpace(cfg.TmdbAPIKey) && cur.HttpProxy == cfg.HttpProxy {
		st := "offline"
		if okT {
			st = "online"
		}
		s.state.Workspace.Metadata.TmdbStatus = st
		s.state.Workspace.Metadata.TmdbLatencyMs = msT
		s.state.Workspace.Metadata.TmdbLastMessage = msgT
		s.state.Workspace.Metadata.TmdbLastCheckedAt = nowLabel
		changed = true
	}
	if ranD && cur.DoubanBaseURL == cfg.DoubanBaseURL && cur.HttpProxy == cfg.HttpProxy {
		st := "offline"
		if okD {
			st = "online"
		}
		s.state.Workspace.Metadata.DoubanStatus = st
		s.state.Workspace.Metadata.DoubanLatencyMs = msD
		s.state.Workspace.Metadata.DoubanLastMessage = msgD
		s.state.Workspace.Metadata.DoubanLastCheckedAt = nowLabel
		changed = true
	}
	if changed {
		_ = s.persistLocked()
	}
	s.mu.Unlock()
	if changed {
		s.broadcastState("workspace_updated", nil)
	}

	switch normTarget {
	case "tmdb":
		return okT, msT, msgT
	case "douban":
		return okD, msD, msgD
	default:
		return okT || okD, msT + msD, fmt.Sprintf("TMDB: %s | 豆瓣: %s", msgT, msgD)
	}
}

func (s *Service) hydrateCatalogItemForAdd(cat model.CatalogSeriesItem) model.CatalogSeriesItem {
	if cat.TmdbID <= 0 && strings.TrimSpace(cat.DoubanID) == "" {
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
			isFuture := rep.AirDate == "" || rep.AirDate > today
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

// mergeExternalMetadataIntoSeries non-destructively merges hydrated TMDB/Douban metadata and episodes into an existing Series.
func mergeExternalMetadataIntoSeries(ser *model.Series, hydrated model.CatalogSeriesItem, today string, overwriteTitle bool) int {
	updated := 0
	if overwriteTitle && strings.TrimSpace(hydrated.Title) != "" {
		ser.Title = strings.TrimSpace(hydrated.Title)
	}
	if strings.TrimSpace(hydrated.OriginalTitle) != "" && (overwriteTitle || ser.OriginalTitle == "" || ser.OriginalTitle == ser.Title) {
		ser.OriginalTitle = strings.TrimSpace(hydrated.OriginalTitle)
	}
	if hydrated.Year > 0 && (overwriteTitle || ser.Year == 0) {
		ser.Year = hydrated.Year
	}
	if hydrated.MediaType != "" {
		ser.MediaType = hydrated.MediaType
	}
	if hydrated.Source != "" {
		ser.Source = hydrated.Source
	}
	if hydrated.TmdbID > 0 {
		ser.TmdbID = hydrated.TmdbID
	}
	if hydrated.DoubanID != "" {
		ser.DoubanID = hydrated.DoubanID
	}
	if hydrated.ImdbID != "" {
		ser.ImdbID = hydrated.ImdbID
	}
	if hydrated.PosterURL != "" {
		ser.PosterURL = hydrated.PosterURL
	}
	if hydrated.BackdropURL != "" {
		ser.BackdropURL = hydrated.BackdropURL
	}
	if hydrated.Rating > 0 {
		ser.Rating = hydrated.Rating
	}
	if hydrated.DoubanRating > 0 {
		ser.DoubanRating = hydrated.DoubanRating
	}
	if hydrated.VoteCount > 0 {
		ser.VoteCount = hydrated.VoteCount
	}
	if len(hydrated.Cast) > 0 {
		ser.Cast = hydrated.Cast
	}
	if len(hydrated.Directors) > 0 {
		ser.Directors = hydrated.Directors
	}
	if hydrated.OriginCountry != "" {
		ser.OriginCountry = hydrated.OriginCountry
	}
	if hydrated.Network != "" && (overwriteTitle || ser.Network == "" || ser.Network == "Streaming" || strings.HasPrefix(ser.Network, "TMDB") || strings.HasPrefix(ser.Network, "豆瓣")) {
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

	// Only merge seasons/episodes when hydrated source comes from TMDB/Hybrid (real episode guide) or series currently has no seasons
	hasRealSeasons := len(hydrated.Seasons) > 0 && (hydrated.TmdbID > 0 || len(ser.Seasons) == 0)
	if !hasRealSeasons {
		return updated
	}

	existingSeasonMap := make(map[int]*model.Season, len(ser.Seasons))
	for i := range ser.Seasons {
		existingSeasonMap[ser.Seasons[i].SeasonNumber] = &ser.Seasons[i]
	}

	for _, hs := range hydrated.Seasons {
		if hs.SeasonNumber <= 0 || len(hs.Episodes) == 0 {
			continue
		}
		targetSeason, exists := existingSeasonMap[hs.SeasonNumber]
		if !exists {
			// Append brand-new season
			newEps := make([]model.Episode, 0, len(hs.Episodes))
			for _, hep := range hs.Episodes {
				isFuture := hep.AirDate == "" || hep.AirDate > today
				st := model.EpisodeMissing
				if isFuture {
					st = model.EpisodeUpcoming
				}
				newEps = append(newEps, model.Episode{
					ID:            fmt.Sprintf("ep-%s-s%de%d", ser.ID, hs.SeasonNumber, hep.EpisodeNumber),
					SeasonNumber:  hs.SeasonNumber,
					EpisodeNumber: hep.EpisodeNumber,
					Title:         hep.Title,
					AirDate:       hep.AirDate,
					Overview:      hep.Overview,
					StillURL:      hep.StillURL,
					Rating:        hep.Rating,
					Monitored:     ser.Monitored,
					Status:        st,
				})
				updated++
			}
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
		if hs.Overview != "" {
			targetSeason.Overview = hs.Overview
		}
		if hs.PosterURL != "" {
			targetSeason.PosterURL = hs.PosterURL
		}

		epMap := make(map[int]*model.Episode, len(targetSeason.Episodes))
		for k := range targetSeason.Episodes {
			epMap[targetSeason.Episodes[k].EpisodeNumber] = &targetSeason.Episodes[k]
		}

		for _, hep := range hs.Episodes {
			if existingEp, ok := epMap[hep.EpisodeNumber]; ok {
				if hep.Title != "" && existingEp.Title != hep.Title {
					existingEp.Title = hep.Title
					updated++
				}
				if hep.AirDate != "" && existingEp.AirDate != hep.AirDate {
					existingEp.AirDate = hep.AirDate
					updated++
				}
				if hep.Overview != "" {
					existingEp.Overview = hep.Overview
				}
				if hep.StillURL != "" {
					existingEp.StillURL = hep.StillURL
				}
				if hep.Rating > 0 {
					existingEp.Rating = hep.Rating
				}
				if existingEp.Status == model.EpisodeUpcoming && existingEp.AirDate != "" && existingEp.AirDate <= today {
					existingEp.Status = model.EpisodeMissing
					updated++
				}
			} else {
				isFuture := hep.AirDate == "" || hep.AirDate > today
				st := model.EpisodeMissing
				if isFuture {
					st = model.EpisodeUpcoming
				}
				targetSeason.Episodes = append(targetSeason.Episodes, model.Episode{
					ID:            fmt.Sprintf("ep-%s-s%de%d", ser.ID, hs.SeasonNumber, hep.EpisodeNumber),
					SeasonNumber:  hs.SeasonNumber,
					EpisodeNumber: hep.EpisodeNumber,
					Title:         hep.Title,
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
	}

	return updated
}

// MatchSeriesMetadata binds a library series to a TMDB/Douban entry and immediately syncs posters, ratings, cast, and episode guide.
func (s *Service) MatchSeriesMetadata(ctx context.Context, seriesID string, match model.CatalogSeriesItem, overwriteTitle bool) (model.Series, int, error) {
	s.mu.RLock()
	exists := false
	for _, ser := range s.state.Workspace.Series {
		if ser.ID == seriesID {
			exists = true
			if match.TmdbID == 0 && match.DoubanID == "" {
				match.TmdbID = ser.TmdbID
				match.DoubanID = ser.DoubanID
				match.ImdbID = ser.ImdbID
				match.MediaType = ser.MediaType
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

	today := FormatTodayISO(time.Now())
	nowLabel := FormatLocalTimestamp(time.Now())

	for i := range s.state.Workspace.Series {
		if s.state.Workspace.Series[i].ID != seriesID {
			continue
		}
		ser := &s.state.Workspace.Series[i]
		updated := mergeExternalMetadataIntoSeries(ser, hydrated, today, overwriteTitle)
		ser.LastRefreshedAt = nowLabel
		if s.state.Workspace.Naming.RenameEpisodes && s.state.Workspace.Naming.AutoRenameOnUpdate {
			rRes := s.executeRenameLocked(map[string]bool{seriesID: true}, nil, nil, s.state.Workspace.Naming.AutoRenameOnScan, false, "元数据匹配自动重命名")
			updated += rRes.RenamedCount + rRes.ImportedCount
		}
		if err := s.persistLocked(); err != nil {
			return model.Series{}, 0, err
		}
		s.broadcastState("workspace_updated", map[string]any{"seriesId": seriesID})
		return s.state.Workspace.Series[i], updated, nil
	}
	return model.Series{}, 0, ErrNotFound
}
