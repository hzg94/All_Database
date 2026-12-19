package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"jumai/internal/model"
)

var tmdbGenreMap = map[int]string{
	10759: "动作冒险",
	16:    "动画",
	35:    "喜剧",
	80:    "犯罪",
	99:    "纪录",
	18:    "剧情",
	10751: "家庭",
	10762: "儿童",
	9648:  "悬疑",
	10763: "新闻",
	10764: "真人秀",
	10765: "科幻奇幻",
	10766: "肥皂剧",
	10767: "脱口秀",
	10768: "战争政治",
	37:    "西部",
	28:    "动作",
	12:    "冒险",
	14:    "奇幻",
	36:    "历史",
	27:    "恐怖",
	10402: "音乐",
	10749: "爱情",
	878:   "科幻",
	10770: "电视电影",
	53:    "惊悚",
	10752: "战争",
}

func isTMDBBearerToken(raw string) bool {
	k := strings.TrimSpace(raw)
	if strings.HasPrefix(strings.ToLower(k), "bearer ") {
		return true
	}
	return strings.HasPrefix(k, "eyJ") || len(k) > 64
}

func buildTMDBImageURL(baseURL, imgPath, sizeOverride string) string {
	cleanPath := strings.TrimSpace(imgPath)
	if cleanPath == "" {
		return ""
	}
	if strings.HasPrefix(cleanPath, "http://") || strings.HasPrefix(cleanPath, "https://") {
		return cleanPath
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = "https://image.tmdb.org/t/p/w500"
	}
	if sizeOverride != "" {
		// Replace trailing /w500 or /original if base ends with a size segment
		for _, seg := range []string{"/w500", "/w342", "/w780", "/w1280", "/original"} {
			if strings.HasSuffix(base, seg) {
				base = strings.TrimSuffix(base, seg) + "/" + sizeOverride
				break
			}
		}
	}
	if !strings.HasPrefix(cleanPath, "/") {
		cleanPath = "/" + cleanPath
	}
	return base + cleanPath
}

func tmdbGetJSON(ctx context.Context, client *http.Client, cfg model.MetadataConfig, relPath string, params url.Values, dst any) error {
	key := strings.TrimSpace(cfg.TmdbAPIKey)
	if key == "" {
		return ErrAPIKeyMissing
	}

	base := strings.TrimRight(strings.TrimSpace(cfg.TmdbBaseURL), "/")
	if base == "" {
		base = "https://api.themoviedb.org/3"
	}
	if !strings.HasPrefix(relPath, "/") {
		relPath = "/" + relPath
	}

	q := url.Values{}
	for k, vals := range params {
		for _, v := range vals {
			q.Add(k, v)
		}
	}
	if q.Get("language") == "" {
		lang := strings.TrimSpace(cfg.TmdbLanguage)
		if lang == "" {
			lang = "zh-CN"
		}
		q.Set("language", lang)
	}

	useBearer := isTMDBBearerToken(key)
	if !useBearer {
		q.Set("api_key", key)
	}

	fullURL := base + relPath
	if encoded := q.Encode(); encoded != "" {
		fullURL += "?" + encoded
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", defaultBrowserUA)
	if useBearer {
		token := key
		if strings.HasPrefix(strings.ToLower(token), "bearer ") {
			token = strings.TrimSpace(token[7:])
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("连接 TMDB 失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusUnauthorized {
		return fmt.Errorf("TMDB API Key 或 Read Access Token 鉴权未通过 (401)")
	}
	if resp.StatusCode == http.StatusNotFound {
		return ErrMetadataNotFound
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return fmt.Errorf("TMDB 请求触发频率限制 (429)，请稍后重试")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("TMDB 响应异常 (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(dst)
}

type tmdbSearchEntry struct {
	ID               int      `json:"id"`
	MediaType        string   `json:"media_type"`
	Name             string   `json:"name"`
	OriginalName     string   `json:"original_name"`
	Title            string   `json:"title"`
	OriginalTitle    string   `json:"original_title"`
	Overview         string   `json:"overview"`
	PosterPath       string   `json:"poster_path"`
	BackdropPath     string   `json:"backdrop_path"`
	FirstAirDate     string   `json:"first_air_date"`
	ReleaseDate      string   `json:"release_date"`
	GenreIDs         []int    `json:"genre_ids"`
	OriginCountry    []string `json:"origin_country"`
	OriginalLanguage string   `json:"original_language"`
	VoteAverage      float64  `json:"vote_average"`
	VoteCount        int      `json:"vote_count"`
}

func mapTMDBSearchEntry(e tmdbSearchEntry, fallbackMediaType string, cfg model.MetadataConfig) (model.CatalogSeriesItem, bool) {
	mType := strings.ToLower(strings.TrimSpace(e.MediaType))
	if mType == "" {
		mType = fallbackMediaType
	}
	if mType != "tv" && mType != "movie" {
		if e.Name != "" || e.FirstAirDate != "" {
			mType = "tv"
		} else if e.Title != "" || e.ReleaseDate != "" {
			mType = "movie"
		} else {
			return model.CatalogSeriesItem{}, false
		}
	}

	title := strings.TrimSpace(e.Name)
	origTitle := strings.TrimSpace(e.OriginalName)
	dateStr := e.FirstAirDate
	if mType == "movie" {
		if title == "" {
			title = strings.TrimSpace(e.Title)
		}
		if origTitle == "" {
			origTitle = strings.TrimSpace(e.OriginalTitle)
		}
		if dateStr == "" {
			dateStr = e.ReleaseDate
		}
	} else {
		if title == "" {
			title = strings.TrimSpace(e.Title)
		}
		if origTitle == "" {
			origTitle = strings.TrimSpace(e.OriginalTitle)
		}
	}
	if title == "" {
		title = origTitle
	}
	if title == "" || e.ID <= 0 {
		return model.CatalogSeriesItem{}, false
	}
	if origTitle == "" {
		origTitle = title
	}

	year := parseYearPrefix(dateStr)
	if year == 0 {
		year = time.Now().Year()
	}

	genres := make([]string, 0, len(e.GenreIDs))
	isAnimation := false
	for _, gid := range e.GenreIDs {
		if gid == 16 {
			isAnimation = true
		}
		if name, ok := tmdbGenreMap[gid]; ok {
			genres = append(genres, name)
		}
	}
	if len(genres) == 0 {
		if mType == "movie" {
			genres = []string{"电影"}
		} else {
			genres = []string{"剧情"}
		}
	}

	isJP := strings.EqualFold(e.OriginalLanguage, "ja")
	originCountry := ""
	if len(e.OriginCountry) > 0 {
		originCountry = strings.Join(e.OriginCountry, "/")
		for _, c := range e.OriginCountry {
			if strings.EqualFold(c, "JP") {
				isJP = true
			}
		}
	}

	sType := model.SeriesStandard
	runtime := 48
	epsPerSeason := 8
	if isAnimation && (isJP || mType == "tv") {
		sType = model.SeriesAnime
		runtime = 24
		epsPerSeason = 12
	}
	if mType == "movie" {
		runtime = 115
		epsPerSeason = 1
	}

	network := "TMDB"
	if mType == "movie" {
		network = "院线电影"
	} else if originCountry != "" {
		network = "TMDB · " + originCountry
	}

	status := model.SeriesContinuing
	if mType == "movie" {
		if dateStr != "" && dateStr > time.Now().Format("2006-01-02") {
			status = model.SeriesUpcoming
		} else {
			status = model.SeriesEnded
		}
	}

	rating := math.Round(e.VoteAverage*10) / 10
	overview := strings.TrimSpace(e.Overview)
	if overview == "" {
		overview = "来自 TMDB 影视资料库，入库时将自动同步完整分季与分集排期。"
	}

	return model.CatalogSeriesItem{
		CatalogID:         fmt.Sprintf("tmdb-%s-%d", mType, e.ID),
		Title:             title,
		OriginalTitle:     origTitle,
		Year:              year,
		MediaType:         mType,
		Source:            model.MetadataSourceTMDB,
		TmdbID:            e.ID,
		PosterURL:         buildTMDBImageURL(cfg.TmdbImageBaseURL, e.PosterPath, ""),
		BackdropURL:       buildTMDBImageURL(cfg.TmdbImageBaseURL, e.BackdropPath, "w1280"),
		Rating:            rating,
		VoteCount:         e.VoteCount,
		OriginCountry:     originCountry,
		Network:           network,
		Status:            status,
		SeriesType:        sType,
		RuntimeMinutes:    runtime,
		Genres:            genres,
		Overview:          overview,
		AccentHue:         pickAccentHue(sType, genres),
		SeasonsCount:      1,
		EpisodesPerSeason: epsPerSeason,
	}, true
}

func (p *Provider) SearchTMDB(ctx context.Context, cfg model.MetadataConfig, query string, mediaType string) ([]model.CatalogSeriesItem, error) {
	items, _, err := p.searchTMDBWithHit(ctx, cfg, query, mediaType)
	return items, err
}

func (p *Provider) searchTMDBWithHit(ctx context.Context, cfg model.MetadataConfig, query string, mediaType string) ([]model.CatalogSeriesItem, bool, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return []model.CatalogSeriesItem{}, false, nil
	}

	mType := strings.ToLower(strings.TrimSpace(mediaType))
	if mType != "tv" && mType != "movie" {
		mType = "all"
	}

	cacheKey := fmt.Sprintf("tmdb:search:%s:%s:%s:%s:%s", cfg.TmdbBaseURL, cfg.TmdbImageBaseURL, cfg.TmdbLanguage, mType, strings.ToLower(q))
	return cachedFetch(ctx, p, cfg, cacheKey, dataFetchMeta{
		Category: "search",
		Source:   "tmdb",
		Label:    "TMDB 检索 · " + q,
	}, cacheSearchTTL(cfg), p.listFlights, func(runCtx context.Context) ([]model.CatalogSeriesItem, error) {
		client := buildHTTPClient(cfg, 10*time.Second)

		endpoint := "/search/multi"
		fallbackType := ""
		if mType == "tv" {
			endpoint = "/search/tv"
			fallbackType = "tv"
		} else if mType == "movie" {
			endpoint = "/search/movie"
			fallbackType = "movie"
		}

		params := url.Values{}
		params.Set("query", q)
		params.Set("include_adult", "false")
		params.Set("page", "1")

		var payload struct {
			Results []tmdbSearchEntry `json:"results"`
		}
		if err := tmdbGetJSON(runCtx, client, cfg, endpoint, params, &payload); err != nil {
			return nil, err
		}

		items := make([]model.CatalogSeriesItem, 0, len(payload.Results))
		for _, r := range payload.Results {
			if item, ok := mapTMDBSearchEntry(r, fallbackType, cfg); ok {
				items = append(items, item)
			}
			if len(items) >= 20 {
				break
			}
		}
		return items, nil
	})
}

func (p *Provider) TrendingTMDB(ctx context.Context, cfg model.MetadataConfig, mediaType string) ([]model.CatalogSeriesItem, error) {
	items, _, err := p.trendingTMDBWithHit(ctx, cfg, mediaType)
	return items, err
}

func (p *Provider) trendingTMDBWithHit(ctx context.Context, cfg model.MetadataConfig, mediaType string) ([]model.CatalogSeriesItem, bool, error) {
	mType := strings.ToLower(strings.TrimSpace(mediaType))
	if mType != "tv" && mType != "movie" && mType != "all" {
		mType = "tv"
	}

	cacheKey := fmt.Sprintf("tmdb:trending:%s:%s:%s:%s", cfg.TmdbBaseURL, cfg.TmdbImageBaseURL, cfg.TmdbLanguage, mType)
	return cachedFetch(ctx, p, cfg, cacheKey, dataFetchMeta{
		Category: "trending",
		Source:   "tmdb",
		Label:    "TMDB 趋势 · " + mType,
	}, cacheTrendingTTL(cfg), p.listFlights, func(runCtx context.Context) ([]model.CatalogSeriesItem, error) {
		client := buildHTTPClient(cfg, 10*time.Second)
		endpoint := fmt.Sprintf("/trending/%s/week", mType)

		var payload struct {
			Results []tmdbSearchEntry `json:"results"`
		}
		if err := tmdbGetJSON(runCtx, client, cfg, endpoint, url.Values{}, &payload); err != nil {
			return nil, err
		}

		items := make([]model.CatalogSeriesItem, 0, len(payload.Results))
		for _, r := range payload.Results {
			if item, ok := mapTMDBSearchEntry(r, mType, cfg); ok {
				items = append(items, item)
			}
			if len(items) >= 18 {
				break
			}
		}
		return items, nil
	})
}

func (p *Provider) FindTMDBByIMDb(ctx context.Context, cfg model.MetadataConfig, imdbID string) (model.CatalogSeriesItem, error) {
	item, _, err := p.findTMDBByIMDbWithHit(ctx, cfg, imdbID)
	return item, err
}

func (p *Provider) findTMDBByIMDbWithHit(ctx context.Context, cfg model.MetadataConfig, imdbID string) (model.CatalogSeriesItem, bool, error) {
	cleanIMDb := strings.TrimSpace(imdbID)
	if cleanIMDb == "" {
		return model.CatalogSeriesItem{}, false, ErrMetadataNotFound
	}

	cacheKey := fmt.Sprintf("tmdb:imdb:%s:%s:%s:%s", cfg.TmdbBaseURL, cfg.TmdbImageBaseURL, cfg.TmdbLanguage, cleanIMDb)
	return cachedFetch(ctx, p, cfg, cacheKey, dataFetchMeta{
		Category: "imdb",
		Source:   "tmdb",
		Label:    "IMDb · " + cleanIMDb,
	}, cacheDetailTTL(cfg), p.detailFlights, func(runCtx context.Context) (model.CatalogSeriesItem, error) {
		client := buildHTTPClient(cfg, 10*time.Second)
		params := url.Values{}
		params.Set("external_source", "imdb_id")

		var resp struct {
			TVResults    []tmdbSearchEntry `json:"tv_results"`
			MovieResults []tmdbSearchEntry `json:"movie_results"`
		}
		if err := tmdbGetJSON(runCtx, client, cfg, "/find/"+url.PathEscape(cleanIMDb), params, &resp); err != nil {
			return model.CatalogSeriesItem{}, err
		}

		if len(resp.TVResults) > 0 {
			if item, ok := mapTMDBSearchEntry(resp.TVResults[0], "tv", cfg); ok {
				item.ImdbID = cleanIMDb
				return item, nil
			}
		}
		if len(resp.MovieResults) > 0 {
			if item, ok := mapTMDBSearchEntry(resp.MovieResults[0], "movie", cfg); ok {
				item.ImdbID = cleanIMDb
				return item, nil
			}
		}

		return model.CatalogSeriesItem{}, ErrMetadataNotFound
	})
}

func mapTMDBStatus(raw string, firstAirDate string) model.SeriesStatus {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "ended", "canceled", "cancelled", "released":
		return model.SeriesEnded
	case "planned", "in production", "post production", "rumored":
		if firstAirDate != "" && firstAirDate <= time.Now().Format("2006-01-02") {
			return model.SeriesContinuing
		}
		return model.SeriesUpcoming
	default:
		return model.SeriesContinuing
	}
}

// GetTMDBDetail retrieves full series or movie metadata including cast, external IDs, and real episode schedules.
func (p *Provider) GetTMDBDetail(ctx context.Context, cfg model.MetadataConfig, mediaType string, tmdbID int) (model.CatalogSeriesItem, error) {
	item, _, err := p.getTMDBDetailWithHit(ctx, cfg, mediaType, tmdbID)
	return item, err
}

func (p *Provider) getTMDBDetailWithHit(ctx context.Context, cfg model.MetadataConfig, mediaType string, tmdbID int) (model.CatalogSeriesItem, bool, error) {
	if tmdbID <= 0 {
		return model.CatalogSeriesItem{}, false, ErrMetadataNotFound
	}
	mType := strings.ToLower(strings.TrimSpace(mediaType))
	if mType != "movie" {
		mType = "tv"
	}

	cacheKey := fmt.Sprintf("tmdb:detail:%s:%s:%s:%s:%d", cfg.TmdbBaseURL, cfg.TmdbImageBaseURL, cfg.TmdbLanguage, mType, tmdbID)
	return cachedFetch(ctx, p, cfg, cacheKey, dataFetchMeta{
		Category: "detail",
		Source:   "tmdb",
		Label:    fmt.Sprintf("TMDB %s #%d", mType, tmdbID),
	}, cacheDetailTTL(cfg), p.detailFlights, func(runCtx context.Context) (model.CatalogSeriesItem, error) {
		client := buildHTTPClient(cfg, 12*time.Second)

		if mType == "movie" {
			return p.fetchTMDBMovieDetail(runCtx, client, cfg, tmdbID)
		}

		item, err := p.fetchTMDBTVDetail(runCtx, client, cfg, tmdbID)
		if err != nil {
			// Fallback to movie if caller didn't know whether tmdbID was tv or movie
			if errors.Is(err, ErrMetadataNotFound) && strings.TrimSpace(mediaType) == "" {
				if mv, mvErr := p.fetchTMDBMovieDetail(runCtx, client, cfg, tmdbID); mvErr == nil {
					return mv, nil
				}
			}
			return model.CatalogSeriesItem{}, err
		}
		return item, nil
	})
}

func (p *Provider) fetchTMDBTVDetail(ctx context.Context, client *http.Client, cfg model.MetadataConfig, tmdbID int) (model.CatalogSeriesItem, error) {
	params := url.Values{}
	params.Set("append_to_response", "external_ids,credits")

	var detail struct {
		ID               int      `json:"id"`
		Name             string   `json:"name"`
		OriginalName     string   `json:"original_name"`
		Overview         string   `json:"overview"`
		Status           string   `json:"status"`
		FirstAirDate     string   `json:"first_air_date"`
		PosterPath       string   `json:"poster_path"`
		BackdropPath     string   `json:"backdrop_path"`
		VoteAverage      float64  `json:"vote_average"`
		VoteCount        int      `json:"vote_count"`
		EpisodeRunTime   []int    `json:"episode_run_time"`
		OriginCountry    []string `json:"origin_country"`
		OriginalLanguage string   `json:"original_language"`
		NumberOfSeasons  int      `json:"number_of_seasons"`
		NumberOfEpisodes int      `json:"number_of_episodes"`
		Genres           []struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		} `json:"genres"`
		Networks []struct {
			Name string `json:"name"`
		} `json:"networks"`
		CreatedBy []struct {
			Name string `json:"name"`
		} `json:"created_by"`
		LastEpisodeToAir *struct {
			Runtime int `json:"runtime"`
		} `json:"last_episode_to_air"`
		ExternalIDs struct {
			ImdbID string `json:"imdb_id"`
		} `json:"external_ids"`
		Credits struct {
			Cast []struct {
				Name string `json:"name"`
			} `json:"cast"`
			Crew []struct {
				Name string `json:"name"`
				Job  string `json:"job"`
			} `json:"crew"`
		} `json:"credits"`
		Seasons []struct {
			SeasonNumber int    `json:"season_number"`
			EpisodeCount int    `json:"episode_count"`
			Name         string `json:"name"`
			Overview     string `json:"overview"`
			PosterPath   string `json:"poster_path"`
			AirDate      string `json:"air_date"`
		} `json:"seasons"`
	}

	if err := tmdbGetJSON(ctx, client, cfg, fmt.Sprintf("/tv/%d", tmdbID), params, &detail); err != nil {
		return model.CatalogSeriesItem{}, err
	}

	title := strings.TrimSpace(detail.Name)
	origTitle := strings.TrimSpace(detail.OriginalName)
	if title == "" {
		title = origTitle
	}
	if origTitle == "" {
		origTitle = title
	}

	year := parseYearPrefix(detail.FirstAirDate)
	if year == 0 {
		year = time.Now().Year()
	}

	genres := make([]string, 0, len(detail.Genres))
	isAnimation := false
	for _, g := range detail.Genres {
		if g.ID == 16 || strings.Contains(g.Name, "动画") || strings.EqualFold(g.Name, "Animation") {
			isAnimation = true
		}
		if mapped, ok := tmdbGenreMap[g.ID]; ok {
			genres = append(genres, mapped)
		} else if strings.TrimSpace(g.Name) != "" {
			genres = append(genres, strings.TrimSpace(g.Name))
		}
	}
	if len(genres) == 0 {
		genres = []string{"剧情"}
	}

	isJP := strings.EqualFold(detail.OriginalLanguage, "ja")
	for _, c := range detail.OriginCountry {
		if strings.EqualFold(c, "JP") {
			isJP = true
		}
	}
	sType := model.SeriesStandard
	if isAnimation && isJP {
		sType = model.SeriesAnime
	} else if isAnimation {
		sType = model.SeriesAnime
	}

	runtime := 48
	if len(detail.EpisodeRunTime) > 0 && detail.EpisodeRunTime[0] > 0 {
		runtime = detail.EpisodeRunTime[0]
	} else if detail.LastEpisodeToAir != nil && detail.LastEpisodeToAir.Runtime > 0 {
		runtime = detail.LastEpisodeToAir.Runtime
	} else if sType == model.SeriesAnime {
		runtime = 24
	}

	network := "Streaming"
	if len(detail.Networks) > 0 && strings.TrimSpace(detail.Networks[0].Name) != "" {
		network = strings.TrimSpace(detail.Networks[0].Name)
	} else if len(detail.OriginCountry) > 0 {
		network = "TMDB · " + strings.Join(detail.OriginCountry, "/")
	}

	cast := make([]string, 0, 6)
	for _, c := range detail.Credits.Cast {
		if strings.TrimSpace(c.Name) != "" {
			cast = append(cast, strings.TrimSpace(c.Name))
		}
		if len(cast) >= 6 {
			break
		}
	}

	directors := make([]string, 0, 3)
	seenDir := map[string]bool{}
	for _, cb := range detail.CreatedBy {
		n := strings.TrimSpace(cb.Name)
		if n != "" && !seenDir[n] {
			seenDir[n] = true
			directors = append(directors, n)
		}
	}
	for _, cr := range detail.Credits.Crew {
		job := strings.ToLower(cr.Job)
		if job == "director" || job == "series director" {
			n := strings.TrimSpace(cr.Name)
			if n != "" && !seenDir[n] {
				seenDir[n] = true
				directors = append(directors, n)
			}
		}
		if len(directors) >= 3 {
			break
		}
	}

	// Collect regular seasons (season_number >= 1, up to 12 seasons)
	var seasonNums []int
	for _, s := range detail.Seasons {
		if s.SeasonNumber >= 1 && s.EpisodeCount > 0 {
			seasonNums = append(seasonNums, s.SeasonNumber)
		}
	}
	sort.Ints(seasonNums)
	if len(seasonNums) > 12 {
		seasonNums = seasonNums[:12]
	}

	seasons := p.fetchTMDBSeasonsConcurrently(ctx, client, cfg, tmdbID, seasonNums)
	seasonsCount := len(seasons)
	if seasonsCount == 0 {
		seasonsCount = maxInt(1, minIntLocal(detail.NumberOfSeasons, 12))
	}
	epsPerSeason := 6
	if len(seasons) > 0 && len(seasons[0].Episodes) > 0 {
		total := 0
		for _, sn := range seasons {
			total += len(sn.Episodes)
		}
		epsPerSeason = maxInt(1, total/len(seasons))
	} else if detail.NumberOfEpisodes > 0 && seasonsCount > 0 {
		epsPerSeason = maxInt(1, detail.NumberOfEpisodes/seasonsCount)
	}

	return model.CatalogSeriesItem{
		CatalogID:         fmt.Sprintf("tmdb-tv-%d", detail.ID),
		Title:             title,
		OriginalTitle:     origTitle,
		Year:              year,
		MediaType:         "tv",
		Source:            model.MetadataSourceTMDB,
		TmdbID:            detail.ID,
		ImdbID:            strings.TrimSpace(detail.ExternalIDs.ImdbID),
		PosterURL:         buildTMDBImageURL(cfg.TmdbImageBaseURL, detail.PosterPath, ""),
		BackdropURL:       buildTMDBImageURL(cfg.TmdbImageBaseURL, detail.BackdropPath, "w1280"),
		Rating:            math.Round(detail.VoteAverage*10) / 10,
		VoteCount:         detail.VoteCount,
		Cast:              cast,
		Directors:         directors,
		OriginCountry:     strings.Join(detail.OriginCountry, "/"),
		Network:           network,
		Status:            mapTMDBStatus(detail.Status, detail.FirstAirDate),
		SeriesType:        sType,
		RuntimeMinutes:    runtime,
		Genres:            genres,
		Overview:          strings.TrimSpace(detail.Overview),
		AccentHue:         pickAccentHue(sType, genres),
		SeasonsCount:      seasonsCount,
		EpisodesPerSeason: epsPerSeason,
		Seasons:           seasons,
	}, nil
}

func (p *Provider) fetchTMDBSeasonsConcurrently(
	ctx context.Context,
	client *http.Client,
	cfg model.MetadataConfig,
	tmdbID int,
	seasonNums []int,
) []model.Season {
	if len(seasonNums) == 0 {
		return nil
	}

	type seasonResult struct {
		season model.Season
		ok     bool
	}

	results := make([]seasonResult, len(seasonNums))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	today := time.Now().Format("2006-01-02")

	for idx, sn := range seasonNums {
		wg.Add(1)
		go func(pos int, seasonNum int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			var sResp struct {
				SeasonNumber int    `json:"season_number"`
				Name         string `json:"name"`
				Overview     string `json:"overview"`
				PosterPath   string `json:"poster_path"`
				AirDate      string `json:"air_date"`
				Episodes     []struct {
					EpisodeNumber int     `json:"episode_number"`
					Name          string  `json:"name"`
					Overview      string  `json:"overview"`
					AirDate       string  `json:"air_date"`
					StillPath     string  `json:"still_path"`
					VoteAverage   float64 `json:"vote_average"`
				} `json:"episodes"`
			}

			path := fmt.Sprintf("/tv/%d/season/%d", tmdbID, seasonNum)
			if err := tmdbGetJSON(ctx, client, cfg, path, url.Values{}, &sResp); err != nil || len(sResp.Episodes) == 0 {
				return
			}

			eps := make([]model.Episode, 0, len(sResp.Episodes))
			for _, ep := range sResp.Episodes {
				if ep.EpisodeNumber <= 0 {
					continue
				}
				epTitle := strings.TrimSpace(ep.Name)
				if epTitle == "" {
					epTitle = fmt.Sprintf("第 %d 集", ep.EpisodeNumber)
				}
				airDate := strings.TrimSpace(ep.AirDate)
				status := model.EpisodeMissing
				if airDate == "" || airDate > today {
					status = model.EpisodeUpcoming
				}
				eps = append(eps, model.Episode{
					SeasonNumber:  seasonNum,
					EpisodeNumber: ep.EpisodeNumber,
					Title:         epTitle,
					AirDate:       airDate,
					Overview:      strings.TrimSpace(ep.Overview),
					StillURL:      buildTMDBImageURL(cfg.TmdbImageBaseURL, ep.StillPath, "w342"),
					Rating:        math.Round(ep.VoteAverage*10) / 10,
					Monitored:     true,
					Status:        status,
				})
			}
			if len(eps) == 0 {
				return
			}

			results[pos] = seasonResult{
				ok: true,
				season: model.Season{
					SeasonNumber: seasonNum,
					Title:        strings.TrimSpace(sResp.Name),
					Overview:     strings.TrimSpace(sResp.Overview),
					PosterURL:    buildTMDBImageURL(cfg.TmdbImageBaseURL, sResp.PosterPath, ""),
					AirDate:      strings.TrimSpace(sResp.AirDate),
					Monitored:    true,
					Episodes:     eps,
				},
			}
		}(idx, sn)
	}

	wg.Wait()

	out := make([]model.Season, 0, len(seasonNums))
	for _, r := range results {
		if r.ok {
			out = append(out, r.season)
		}
	}
	return out
}

func (p *Provider) fetchTMDBMovieDetail(ctx context.Context, client *http.Client, cfg model.MetadataConfig, tmdbID int) (model.CatalogSeriesItem, error) {
	params := url.Values{}
	params.Set("append_to_response", "external_ids,credits,release_dates")

	var detail struct {
		ID               int      `json:"id"`
		ImdbID           string   `json:"imdb_id"`
		Title            string   `json:"title"`
		OriginalTitle    string   `json:"original_title"`
		Tagline          string   `json:"tagline"`
		Overview         string   `json:"overview"`
		Status           string   `json:"status"`
		ReleaseDate      string   `json:"release_date"`
		Runtime          int      `json:"runtime"`
		Budget           int64    `json:"budget"`
		Revenue          int64    `json:"revenue"`
		PosterPath       string   `json:"poster_path"`
		BackdropPath     string   `json:"backdrop_path"`
		VoteAverage      float64  `json:"vote_average"`
		VoteCount        int      `json:"vote_count"`
		OriginalLanguage string   `json:"original_language"`
		OriginCountry    []string `json:"origin_country"`
		ProductionCountries []struct {
			ISO3166_1 string `json:"iso_3166_1"`
			Name      string `json:"name"`
		} `json:"production_countries"`
		BelongsToCollection *struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		} `json:"belongs_to_collection"`
		Genres []struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		} `json:"genres"`
		ProductionCompanies []struct {
			Name string `json:"name"`
		} `json:"production_companies"`
		ExternalIDs struct {
			ImdbID string `json:"imdb_id"`
		} `json:"external_ids"`
		ReleaseDates struct {
			Results []struct {
				ISO3166_1    string `json:"iso_3166_1"`
				ReleaseDates []struct {
					Certification string `json:"certification"`
				} `json:"release_dates"`
			} `json:"results"`
		} `json:"release_dates"`
		Credits struct {
			Cast []struct {
				Name string `json:"name"`
			} `json:"cast"`
			Crew []struct {
				Name       string `json:"name"`
				Job        string `json:"job"`
				Department string `json:"department"`
			} `json:"crew"`
		} `json:"credits"`
	}

	if err := tmdbGetJSON(ctx, client, cfg, fmt.Sprintf("/movie/%d", tmdbID), params, &detail); err != nil {
		return model.CatalogSeriesItem{}, err
	}

	title := strings.TrimSpace(detail.Title)
	origTitle := strings.TrimSpace(detail.OriginalTitle)
	if title == "" {
		title = origTitle
	}
	if origTitle == "" {
		origTitle = title
	}
	year := parseYearPrefix(detail.ReleaseDate)
	if year == 0 {
		year = time.Now().Year()
	}

	genres := make([]string, 0, len(detail.Genres))
	isAnimation := false
	for _, g := range detail.Genres {
		if g.ID == 16 || strings.Contains(g.Name, "动画") {
			isAnimation = true
		}
		if mapped, ok := tmdbGenreMap[g.ID]; ok {
			genres = append(genres, mapped)
		} else if strings.TrimSpace(g.Name) != "" {
			genres = append(genres, strings.TrimSpace(g.Name))
		}
	}
	if len(genres) == 0 {
		genres = []string{"电影"}
	}

	sType := model.SeriesStandard
	if isAnimation && strings.EqualFold(detail.OriginalLanguage, "ja") {
		sType = model.SeriesAnime
	}

	runtime := detail.Runtime
	if runtime <= 0 {
		runtime = 115
	}

	studio := "院线电影"
	if len(detail.ProductionCompanies) > 0 && strings.TrimSpace(detail.ProductionCompanies[0].Name) != "" {
		studio = strings.TrimSpace(detail.ProductionCompanies[0].Name)
	}

	imdbID := strings.TrimSpace(detail.ImdbID)
	if imdbID == "" {
		imdbID = strings.TrimSpace(detail.ExternalIDs.ImdbID)
	}

	cast := make([]string, 0, 6)
	for _, c := range detail.Credits.Cast {
		if strings.TrimSpace(c.Name) != "" {
			cast = append(cast, strings.TrimSpace(c.Name))
		}
		if len(cast) >= 6 {
			break
		}
	}

	directors := make([]string, 0, 3)
	writers := make([]string, 0, 4)
	seenWriter := map[string]bool{}
	for _, cr := range detail.Credits.Crew {
		name := strings.TrimSpace(cr.Name)
		if name == "" {
			continue
		}
		job := strings.ToLower(strings.TrimSpace(cr.Job))
		dept := strings.ToLower(strings.TrimSpace(cr.Department))
		if job == "director" && len(directors) < 3 {
			directors = append(directors, name)
		}
		if (dept == "writing" || job == "screenplay" || job == "writer" || job == "story") && !seenWriter[name] && len(writers) < 4 {
			seenWriter[name] = true
			writers = append(writers, name)
		}
	}

	originCountries := detail.OriginCountry
	if len(originCountries) == 0 && len(detail.ProductionCountries) > 0 {
		originCountries = make([]string, 0, len(detail.ProductionCountries))
		for _, pc := range detail.ProductionCountries {
			if code := strings.TrimSpace(pc.ISO3166_1); code != "" {
				originCountries = append(originCountries, code)
			}
		}
	}

	cert := pickTMDBMovieCertification(detail.ReleaseDates.Results)
	collectionName := ""
	if detail.BelongsToCollection != nil {
		collectionName = strings.TrimSpace(detail.BelongsToCollection.Name)
	}

	today := time.Now().Format("2006-01-02")
	epStatus := model.EpisodeMissing
	serStatus := model.SeriesEnded
	if detail.ReleaseDate != "" && detail.ReleaseDate > today {
		epStatus = model.EpisodeUpcoming
		serStatus = model.SeriesUpcoming
	}

	seasons := []model.Season{
		{
			SeasonNumber: 1,
			Title:        "正片",
			AirDate:      detail.ReleaseDate,
			Monitored:    true,
			Episodes: []model.Episode{
				{
					SeasonNumber:  1,
					EpisodeNumber: 1,
					Title:         title + " (正片)",
					AirDate:       detail.ReleaseDate,
					Overview:      strings.TrimSpace(detail.Overview),
					StillURL:      buildTMDBImageURL(cfg.TmdbImageBaseURL, detail.BackdropPath, "w342"),
					Rating:        math.Round(detail.VoteAverage*10) / 10,
					Monitored:     true,
					Status:        epStatus,
				},
			},
		},
	}

	return model.CatalogSeriesItem{
		CatalogID:         fmt.Sprintf("tmdb-movie-%d", detail.ID),
		Title:             title,
		OriginalTitle:     origTitle,
		Year:              year,
		MediaType:         "movie",
		Source:            model.MetadataSourceTMDB,
		TmdbID:            detail.ID,
		ImdbID:            imdbID,
		PosterURL:         buildTMDBImageURL(cfg.TmdbImageBaseURL, detail.PosterPath, ""),
		BackdropURL:       buildTMDBImageURL(cfg.TmdbImageBaseURL, detail.BackdropPath, "w1280"),
		Rating:            math.Round(detail.VoteAverage*10) / 10,
		VoteCount:         detail.VoteCount,
		ReleaseDate:       strings.TrimSpace(detail.ReleaseDate),
		Tagline:           strings.TrimSpace(detail.Tagline),
		Certification:     cert,
		CollectionName:    collectionName,
		Budget:            detail.Budget,
		Revenue:           detail.Revenue,
		Writers:           writers,
		Cast:              cast,
		Directors:         directors,
		OriginCountry:     strings.Join(originCountries, "/"),
		Network:           studio,
		Status:            serStatus,
		SeriesType:        sType,
		RuntimeMinutes:    runtime,
		Genres:            genres,
		Overview:          strings.TrimSpace(detail.Overview),
		AccentHue:         pickAccentHue(sType, genres),
		SeasonsCount:      1,
		EpisodesPerSeason: 1,
		Seasons:           seasons,
	}, nil
}

func pickTMDBMovieCertification(results []struct {
	ISO3166_1    string `json:"iso_3166_1"`
	ReleaseDates []struct {
		Certification string `json:"certification"`
	} `json:"release_dates"`
}) string {
	find := func(region string) string {
		for _, r := range results {
			if !strings.EqualFold(strings.TrimSpace(r.ISO3166_1), region) {
				continue
			}
			for _, rd := range r.ReleaseDates {
				if c := strings.TrimSpace(rd.Certification); c != "" {
					return c
				}
			}
		}
		return ""
	}
	for _, pref := range []string{"US", "CN", "HK", "TW"} {
		if c := find(pref); c != "" {
			return c
		}
	}
	for _, r := range results {
		for _, rd := range r.ReleaseDates {
			if c := strings.TrimSpace(rd.Certification); c != "" {
				return c
			}
		}
	}
	return ""
}

// TestTMDB validates TMDB API connectivity and authentication credentials.
func (p *Provider) TestTMDB(ctx context.Context, cfg model.MetadataConfig) (bool, int, string) {
	if strings.TrimSpace(cfg.TmdbAPIKey) == "" {
		return false, 0, "请先填写 TMDB v3 API Key 或 v4 Read Access Token"
	}
	start := time.Now()
	client := buildHTTPClient(cfg, 8*time.Second)

	var conf struct {
		Images struct {
			SecureBaseURL string `json:"secure_base_url"`
		} `json:"images"`
	}
	if err := tmdbGetJSON(ctx, client, cfg, "/configuration", url.Values{}, &conf); err != nil {
		return false, 0, err.Error()
	}
	ms := maxInt(1, int(time.Since(start).Milliseconds()))
	authMode := "v3 API Key"
	if isTMDBBearerToken(cfg.TmdbAPIKey) {
		authMode = "v4 Bearer Token"
	}
	cdn := conf.Images.SecureBaseURL
	if cdn == "" {
		cdn = cfg.TmdbImageBaseURL
	}
	return true, ms, fmt.Sprintf("TMDB 鉴权与连通正常 (%s · 图片源 %s · %d ms)", authMode, cdn, ms)
}

func parseTMDBShortcut(q string) (mediaType string, tmdbID int, ok bool) {
	clean := strings.TrimSpace(q)
	lower := strings.ToLower(clean)

	// Support tmdb:12345 or tmdb:tv:12345 or tmdb:movie:12345
	if strings.HasPrefix(lower, "tmdb:") {
		rest := strings.TrimSpace(clean[5:])
		parts := strings.Split(rest, ":")
		if len(parts) == 2 {
			if id, err := strconv.Atoi(strings.TrimSpace(parts[1])); err == nil && id > 0 {
				mt := strings.ToLower(strings.TrimSpace(parts[0]))
				if mt != "movie" {
					mt = "tv"
				}
				return mt, id, true
			}
		}
		if id, err := strconv.Atoi(rest); err == nil && id > 0 {
			return "", id, true
		}
	}

	// Support https://www.themoviedb.org/tv/94997-house-of-the-dragon
	if strings.Contains(lower, "themoviedb.org/") {
		for _, mt := range []string{"tv", "movie"} {
			marker := "/" + mt + "/"
			if idx := strings.Index(lower, marker); idx != -1 {
				after := lower[idx+len(marker):]
				digits := takeLeadingDigits(after)
				if id, err := strconv.Atoi(digits); err == nil && id > 0 {
					return mt, id, true
				}
			}
		}
	}
	return "", 0, false
}

func takeLeadingDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else {
			break
		}
	}
	return b.String()
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minIntLocal(a, b int) int {
	if a < b {
		return a
	}
	return b
}
