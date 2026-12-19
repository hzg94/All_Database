package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"jumai/internal/model"
)

func cleanOMDbValue(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || strings.EqualFold(s, "N/A") {
		return ""
	}
	return s
}

func splitOMDbList(raw string, limit int) []string {
	clean := cleanOMDbValue(raw)
	if clean == "" {
		return nil
	}
	parts := strings.Split(clean, ",")
	out := make([]string, 0, len(parts))
	seen := make(map[string]bool)
	for _, p := range parts {
		v := strings.TrimSpace(p)
		if v == "" || strings.EqualFold(v, "N/A") {
			continue
		}
		key := strings.ToLower(v)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, v)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

func parseOMDbReleasedDate(raw string) string {
	clean := cleanOMDbValue(raw)
	if clean == "" {
		return ""
	}
	for _, layout := range []string{"02 Jan 2006", "2 Jan 2006", "2006-01-02"} {
		if t, err := time.Parse(layout, clean); err == nil {
			return t.Format("2006-01-02")
		}
	}
	return ""
}

func parseOMDbBoxOfficeUSD(raw string) int64 {
	clean := cleanOMDbValue(raw)
	if clean == "" {
		return 0
	}
	var digits strings.Builder
	for _, r := range clean {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	if digits.Len() == 0 {
		return 0
	}
	n, _ := strconv.ParseInt(digits.String(), 10, 64)
	return n
}

func parseOMDbVotes(raw string) int {
	clean := cleanOMDbValue(raw)
	if clean == "" {
		return 0
	}
	clean = strings.ReplaceAll(clean, ",", "")
	n, _ := strconv.Atoi(clean)
	return n
}

func parseOMDbRuntime(raw string) int {
	clean := cleanOMDbValue(raw)
	if clean == "" {
		return 0
	}
	return extractFirstInt(clean)
}

func parseOMDbRatings(entries []struct {
	Source string `json:"Source"`
	Value  string `json:"Value"`
}, metascoreRaw string) (rt int, mc int) {
	for _, r := range entries {
		src := strings.ToLower(strings.TrimSpace(r.Source))
		val := strings.TrimSpace(r.Value)
		switch {
		case strings.Contains(src, "rotten tomatoes"):
			if strings.HasSuffix(val, "%") {
				if n, err := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(val, "%"))); err == nil && n >= 0 && n <= 100 {
					rt = n
				}
			}
		case strings.Contains(src, "metacritic"):
			parts := strings.Split(val, "/")
			if len(parts) >= 1 {
				if n, err := strconv.Atoi(strings.TrimSpace(parts[0])); err == nil && n >= 0 && n <= 100 {
					mc = n
				}
			}
		}
	}
	if mc == 0 {
		if msClean := cleanOMDbValue(metascoreRaw); msClean != "" {
			if n, err := strconv.Atoi(msClean); err == nil && n >= 0 && n <= 100 {
				mc = n
			}
		}
	}
	return rt, mc
}

func omdbGetJSON(ctx context.Context, client *http.Client, cfg model.MetadataConfig, params url.Values, dst any) error {
	key := strings.TrimSpace(cfg.OmdbAPIKey)
	if key == "" {
		return ErrAPIKeyMissing
	}
	base := strings.TrimRight(strings.TrimSpace(cfg.OmdbBaseURL), "/")
	if base == "" {
		base = "https://www.omdbapi.com"
	}
	q := url.Values{}
	for k, vals := range params {
		for _, v := range vals {
			q.Add(k, v)
		}
	}
	q.Set("apikey", key)

	fullURL := base
	if !strings.Contains(fullURL, "?") {
		fullURL += "/?" + q.Encode()
	} else {
		fullURL += "&" + q.Encode()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", defaultBrowserUA)

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("连接 OMDb 失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusUnauthorized {
		return fmt.Errorf("OMDb API Key 鉴权未通过 (401)")
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return fmt.Errorf("OMDb 请求触发频率限制 (429)，请稍后重试")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("OMDb 响应异常 (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(dst)
}

type omdbDetailPayload struct {
	Response   string `json:"Response"`
	Error      string `json:"Error"`
	Title      string `json:"Title"`
	Year       string `json:"Year"`
	Rated      string `json:"Rated"`
	Released   string `json:"Released"`
	Runtime    string `json:"Runtime"`
	Genre      string `json:"Genre"`
	Director   string `json:"Director"`
	Writer     string `json:"Writer"`
	Actors     string `json:"Actors"`
	Plot       string `json:"Plot"`
	Country    string `json:"Country"`
	Awards     string `json:"Awards"`
	Poster     string `json:"Poster"`
	Metascore  string `json:"Metascore"`
	ImdbRating string `json:"imdbRating"`
	ImdbVotes  string `json:"imdbVotes"`
	ImdbID     string `json:"imdbID"`
	Type       string `json:"Type"`
	BoxOffice  string `json:"BoxOffice"`
	Production string `json:"Production"`
	Ratings    []struct {
		Source string `json:"Source"`
		Value  string `json:"Value"`
	} `json:"Ratings"`
}

func mapOMDbDetail(d omdbDetailPayload) model.CatalogSeriesItem {
	mType := "movie"
	if strings.EqualFold(strings.TrimSpace(d.Type), "series") {
		mType = "tv"
	}
	title := cleanOMDbValue(d.Title)
	year := parseYearPrefix(d.Year)
	if year == 0 {
		year = time.Now().Year()
	}
	releaseDate := parseOMDbReleasedDate(d.Released)
	imdbRating, _ := strconv.ParseFloat(cleanOMDbValue(d.ImdbRating), 64)
	imdbRating = math.Round(imdbRating*10) / 10
	rt, mc := parseOMDbRatings(d.Ratings, d.Metascore)
	runtime := parseOMDbRuntime(d.Runtime)
	if runtime <= 0 {
		if mType == "movie" {
			runtime = 115
		} else {
			runtime = 45
		}
	}
	genres := splitOMDbList(d.Genre, 5)
	if len(genres) == 0 {
		if mType == "movie" {
			genres = []string{"电影"}
		} else {
			genres = []string{"剧情"}
		}
	}
	boxOffice := cleanOMDbValue(d.BoxOffice)
	revenue := parseOMDbBoxOfficeUSD(boxOffice)
	network := cleanOMDbValue(d.Production)
	if network == "" {
		if mType == "movie" {
			network = "OMDb 电影"
		} else {
			network = "OMDb 剧集"
		}
	}
	status := model.SeriesEnded
	if mType == "tv" {
		status = model.SeriesContinuing
	} else if releaseDate != "" && releaseDate > time.Now().Format("2006-01-02") {
		status = model.SeriesUpcoming
	}

	imdbID := cleanOMDbValue(d.ImdbID)
	epStatus := model.EpisodeMissing
	if releaseDate != "" && releaseDate > time.Now().Format("2006-01-02") {
		epStatus = model.EpisodeUpcoming
	}
	var seasons []model.Season
	if mType == "movie" {
		seasons = []model.Season{
			{
				SeasonNumber: 1,
				Title:        "正片",
				AirDate:      releaseDate,
				Monitored:    true,
				Episodes: []model.Episode{
					{
						SeasonNumber:  1,
						EpisodeNumber: 1,
						Title:         title + " (正片)",
						AirDate:       releaseDate,
						Overview:      cleanOMDbValue(d.Plot),
						Rating:        imdbRating,
						Monitored:     true,
						Status:        epStatus,
					},
				},
			},
		}
	}

	return model.CatalogSeriesItem{
		CatalogID:            "omdb-" + imdbID,
		Title:                title,
		OriginalTitle:        title,
		Year:                 year,
		MediaType:            mType,
		Source:               model.MetadataSourceOMDb,
		ImdbID:               imdbID,
		PosterURL:            cleanOMDbValue(d.Poster),
		Rating:               imdbRating,
		ImdbRating:           imdbRating,
		RottenTomatoesRating: rt,
		MetacriticScore:      mc,
		VoteCount:            parseOMDbVotes(d.ImdbVotes),
		ReleaseDate:          releaseDate,
		Certification:        cleanOMDbValue(d.Rated),
		BoxOffice:            boxOffice,
		Revenue:              revenue,
		Awards:               cleanOMDbValue(d.Awards),
		Writers:              splitOMDbList(d.Writer, 4),
		Directors:            splitOMDbList(d.Director, 3),
		Cast:                 splitOMDbList(d.Actors, 6),
		OriginCountry:        cleanOMDbValue(d.Country),
		Network:              network,
		Status:               status,
		SeriesType:           model.SeriesStandard,
		RuntimeMinutes:       runtime,
		Genres:               genres,
		Overview:             cleanOMDbValue(d.Plot),
		AccentHue:            pickAccentHue(model.SeriesStandard, genres),
		SeasonsCount:         1,
		EpisodesPerSeason:    1,
		Seasons:              seasons,
	}
}

func (p *Provider) SearchOMDb(ctx context.Context, cfg model.MetadataConfig, query string, mediaType string) ([]model.CatalogSeriesItem, error) {
	items, _, err := p.searchOMDbWithHit(ctx, cfg, query, mediaType)
	return items, err
}

func (p *Provider) searchOMDbWithHit(ctx context.Context, cfg model.MetadataConfig, query string, mediaType string) ([]model.CatalogSeriesItem, bool, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return []model.CatalogSeriesItem{}, false, nil
	}
	if strings.TrimSpace(cfg.OmdbAPIKey) == "" {
		return []model.CatalogSeriesItem{}, false, ErrAPIKeyMissing
	}
	mType := strings.ToLower(strings.TrimSpace(mediaType))
	omdbType := ""
	switch mType {
	case "movie":
		omdbType = "movie"
	case "tv":
		omdbType = "series"
	}

	cacheKey := fmt.Sprintf("omdb:search:%s:%s:%s", cfg.OmdbBaseURL, mType, strings.ToLower(q))
	return cachedFetch(ctx, p, cfg, cacheKey, dataFetchMeta{
		Category: "search",
		Source:   "omdb",
		Label:    "OMDb 检索 · " + q,
	}, cacheSearchTTL(cfg), p.listFlights, func(runCtx context.Context) ([]model.CatalogSeriesItem, error) {
		client := buildHTTPClient(cfg, 10*time.Second)
		params := url.Values{}
		params.Set("s", q)
		if omdbType != "" {
			params.Set("type", omdbType)
		}
		var payload struct {
			Response string `json:"Response"`
			Error    string `json:"Error"`
			Search   []struct {
				Title  string `json:"Title"`
				Year   string `json:"Year"`
				ImdbID string `json:"imdbID"`
				Type   string `json:"Type"`
				Poster string `json:"Poster"`
			} `json:"Search"`
		}
		if err := omdbGetJSON(runCtx, client, cfg, params, &payload); err != nil {
			return nil, err
		}
		if strings.EqualFold(payload.Response, "False") {
			if strings.Contains(strings.ToLower(payload.Error), "not found") {
				return []model.CatalogSeriesItem{}, nil
			}
			return nil, fmt.Errorf("OMDb: %s", payload.Error)
		}
		out := make([]model.CatalogSeriesItem, 0, len(payload.Search))
		for _, s := range payload.Search {
			imdbID := cleanOMDbValue(s.ImdbID)
			title := cleanOMDbValue(s.Title)
			if imdbID == "" || title == "" {
				continue
			}
			itemMT := "movie"
			if strings.EqualFold(s.Type, "series") {
				itemMT = "tv"
			} else if !strings.EqualFold(s.Type, "movie") && omdbType == "" {
				continue
			}
			genres := []string{"电影"}
			runtime := 115
			network := "OMDb 电影"
			status := model.SeriesEnded
			if itemMT == "tv" {
				genres = []string{"剧情"}
				runtime = 45
				network = "OMDb 剧集"
				status = model.SeriesContinuing
			}
			out = append(out, model.CatalogSeriesItem{
				CatalogID:         "omdb-" + imdbID,
				Title:             title,
				OriginalTitle:     title,
				Year:              parseYearPrefix(s.Year),
				MediaType:         itemMT,
				Source:            model.MetadataSourceOMDb,
				ImdbID:            imdbID,
				PosterURL:         cleanOMDbValue(s.Poster),
				Network:           network,
				Status:            status,
				SeriesType:        model.SeriesStandard,
				RuntimeMinutes:    runtime,
				Genres:            genres,
				Overview:          fmt.Sprintf("OMDb 词条 (%s)，入库或匹配时自动同步 IMDb/烂番茄/Metacritic 评分与票房奖项。", imdbID),
				AccentHue:         pickAccentHue(model.SeriesStandard, genres),
				SeasonsCount:      1,
				EpisodesPerSeason: 1,
			})
		}
		return out, nil
	})
}

func (p *Provider) GetOMDbDetailByIMDb(ctx context.Context, cfg model.MetadataConfig, imdbID string) (model.CatalogSeriesItem, error) {
	item, _, err := p.getOMDbDetailByIMDbWithHit(ctx, cfg, imdbID)
	return item, err
}

func (p *Provider) getOMDbDetailByIMDbWithHit(ctx context.Context, cfg model.MetadataConfig, imdbID string) (model.CatalogSeriesItem, bool, error) {
	cleanID := strings.TrimSpace(imdbID)
	if cleanID == "" {
		return model.CatalogSeriesItem{}, false, ErrMetadataNotFound
	}
	cacheKey := fmt.Sprintf("omdb:detail:%s:%s", cfg.OmdbBaseURL, strings.ToLower(cleanID))
	return cachedFetch(ctx, p, cfg, cacheKey, dataFetchMeta{
		Category: "detail",
		Source:   "omdb",
		Label:    "OMDb · " + cleanID,
	}, cacheDetailTTL(cfg), p.detailFlights, func(runCtx context.Context) (model.CatalogSeriesItem, error) {
		client := buildHTTPClient(cfg, 10*time.Second)
		params := url.Values{}
		params.Set("i", cleanID)
		params.Set("plot", "full")
		var payload omdbDetailPayload
		if err := omdbGetJSON(runCtx, client, cfg, params, &payload); err != nil {
			return model.CatalogSeriesItem{}, err
		}
		if strings.EqualFold(payload.Response, "False") || cleanOMDbValue(payload.Title) == "" {
			if payload.Error != "" && !strings.Contains(strings.ToLower(payload.Error), "not found") && !strings.Contains(strings.ToLower(payload.Error), "incorrect imdb") {
				return model.CatalogSeriesItem{}, fmt.Errorf("OMDb: %s", payload.Error)
			}
			return model.CatalogSeriesItem{}, ErrMetadataNotFound
		}
		return mapOMDbDetail(payload), nil
	})
}

func (p *Provider) GetOMDbDetailByTitle(ctx context.Context, cfg model.MetadataConfig, title string, year int) (model.CatalogSeriesItem, error) {
	cleanTitle := strings.TrimSpace(title)
	if cleanTitle == "" {
		return model.CatalogSeriesItem{}, ErrMetadataNotFound
	}
	cacheKey := fmt.Sprintf("omdb:title:%s:%s:%d", cfg.OmdbBaseURL, strings.ToLower(cleanTitle), year)
	item, _, err := cachedFetch(ctx, p, cfg, cacheKey, dataFetchMeta{
		Category: "detail",
		Source:   "omdb",
		Label:    fmt.Sprintf("OMDb 电影 · %s", cleanTitle),
	}, cacheDetailTTL(cfg), p.detailFlights, func(runCtx context.Context) (model.CatalogSeriesItem, error) {
		client := buildHTTPClient(cfg, 10*time.Second)
		params := url.Values{}
		params.Set("t", cleanTitle)
		params.Set("type", "movie")
		params.Set("plot", "full")
		if year > 1900 {
			params.Set("y", strconv.Itoa(year))
		}
		var payload omdbDetailPayload
		if err := omdbGetJSON(runCtx, client, cfg, params, &payload); err != nil {
			return model.CatalogSeriesItem{}, err
		}
		if strings.EqualFold(payload.Response, "False") || cleanOMDbValue(payload.Title) == "" {
			return model.CatalogSeriesItem{}, ErrMetadataNotFound
		}
		return mapOMDbDetail(payload), nil
	})
	return item, err
}

// MergeOMDbMetadata enriches an existing TMDB/Douban/Hybrid catalog item with OMDb ratings, certification, box office, awards, and writers
// without overwriting localized Chinese title or overview.
func MergeOMDbMetadata(base, omdb model.CatalogSeriesItem) model.CatalogSeriesItem {
	if base.Title == "" {
		return omdb
	}
	if base.ImdbID == "" && omdb.ImdbID != "" {
		base.ImdbID = omdb.ImdbID
	}
	if omdb.ImdbRating > 0 {
		base.ImdbRating = omdb.ImdbRating
	}
	if omdb.RottenTomatoesRating > 0 {
		base.RottenTomatoesRating = omdb.RottenTomatoesRating
	}
	if omdb.MetacriticScore > 0 {
		base.MetacriticScore = omdb.MetacriticScore
	}
	if base.Certification == "" && omdb.Certification != "" {
		base.Certification = omdb.Certification
	}
	if omdb.Awards != "" {
		base.Awards = omdb.Awards
	}
	if omdb.BoxOffice != "" {
		base.BoxOffice = omdb.BoxOffice
	}
	if base.Revenue == 0 && omdb.Revenue > 0 {
		base.Revenue = omdb.Revenue
	}
	if len(base.Writers) == 0 && len(omdb.Writers) > 0 {
		base.Writers = omdb.Writers
	}
	if base.ReleaseDate == "" && omdb.ReleaseDate != "" {
		base.ReleaseDate = omdb.ReleaseDate
	}
	if base.PosterURL == "" && omdb.PosterURL != "" {
		base.PosterURL = omdb.PosterURL
	}
	if strings.TrimSpace(base.Overview) == "" && omdb.Overview != "" {
		base.Overview = omdb.Overview
	}
	if len(base.Directors) == 0 && len(omdb.Directors) > 0 {
		base.Directors = omdb.Directors
	}
	if len(base.Cast) == 0 && len(omdb.Cast) > 0 {
		base.Cast = omdb.Cast
	}
	if base.RuntimeMinutes <= 0 && omdb.RuntimeMinutes > 0 {
		base.RuntimeMinutes = omdb.RuntimeMinutes
	}
	if base.Rating == 0 && omdb.ImdbRating > 0 {
		base.Rating = omdb.ImdbRating
	}
	if base.Source == model.MetadataSourceTMDB || base.Source == model.MetadataSourceDouban {
		base.Source = model.MetadataSourceHybrid
	}
	return base
}

// TestOMDb validates OMDb API connectivity and key validity using Interstellar (tt0816692).
func (p *Provider) TestOMDb(ctx context.Context, cfg model.MetadataConfig) (bool, int, string) {
	if strings.TrimSpace(cfg.OmdbAPIKey) == "" {
		return false, 0, "请先填写 OMDb API Key"
	}
	start := time.Now()
	client := buildHTTPClient(cfg, 8*time.Second)
	params := url.Values{}
	params.Set("i", "tt0816692")
	var payload omdbDetailPayload
	if err := omdbGetJSON(ctx, client, cfg, params, &payload); err != nil {
		return false, 0, err.Error()
	}
	if strings.EqualFold(payload.Response, "False") {
		return false, 0, fmt.Sprintf("OMDb 校验失败: %s", payload.Error)
	}
	ms := maxInt(1, int(time.Since(start).Milliseconds()))
	return true, ms, fmt.Sprintf("OMDb 鉴权与连通正常 (验证词条 %s · IMDb %s · %d ms)", payload.Title, payload.ImdbRating, ms)
}
