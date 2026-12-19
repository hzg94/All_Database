package metadata

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"jumai/internal/model"
)

var htmlTagStripRegex = regexp.MustCompile(`<[^>]+>`)

const anilistMediaFields = `
  id
  idMal
  title { romaji english native }
  synonyms
  status
  description(asHtml: false)
  startDate { year month day }
  chapters
  volumes
  countryOfOrigin
  genres
  averageScore
  popularity
  coverImage { extraLarge large }
  bannerImage
  staff(perPage: 6, sort: RELEVANCE) {
    edges {
      role
      node { name { full native } }
    }
  }
`

type anilistMedia struct {
	ID    int `json:"id"`
	IDMal int `json:"idMal"`
	Title struct {
		Romaji  string `json:"romaji"`
		English string `json:"english"`
		Native  string `json:"native"`
	} `json:"title"`
	Synonyms    []string `json:"synonyms"`
	Status      string   `json:"status"`
	Description string   `json:"description"`
	StartDate   struct {
		Year  int `json:"year"`
		Month int `json:"month"`
		Day   int `json:"day"`
	} `json:"startDate"`
	Chapters        int      `json:"chapters"`
	Volumes         int      `json:"volumes"`
	CountryOfOrigin string   `json:"countryOfOrigin"`
	Genres          []string `json:"genres"`
	AverageScore    int      `json:"averageScore"`
	Popularity      int      `json:"popularity"`
	CoverImage      struct {
		ExtraLarge string `json:"extraLarge"`
		Large      string `json:"large"`
	} `json:"coverImage"`
	BannerImage string `json:"bannerImage"`
	Staff       struct {
		Edges []struct {
			Role string `json:"role"`
			Node struct {
				Name struct {
					Full   string `json:"full"`
					Native string `json:"native"`
				} `json:"name"`
			} `json:"node"`
		} `json:"edges"`
	} `json:"staff"`
}

func anilistPostGraphQL(ctx context.Context, client *http.Client, cfg model.MetadataConfig, query string, variables map[string]any, dst any) error {
	endpoint := strings.TrimSpace(cfg.AniListBaseURL)
	if endpoint == "" {
		endpoint = "https://graphql.anilist.co"
	}
	payload := map[string]any{
		"query":     query,
		"variables": variables,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", bangumiUserAgent)

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("连接 AniList 失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return ErrMetadataNotFound
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return fmt.Errorf("AniList 请求触发频率限制 (429)")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("AniList 响应异常 (%d): %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(dst)
}

func stripHTMLTags(raw string) string {
	cleaned := htmlTagStripRegex.ReplaceAllString(raw, " ")
	cleaned = strings.ReplaceAll(cleaned, "&quot;", `"`)
	cleaned = strings.ReplaceAll(cleaned, "&amp;", "&")
	cleaned = strings.ReplaceAll(cleaned, "&#039;", "'")
	cleaned = strings.ReplaceAll(cleaned, "&lt;", "<")
	cleaned = strings.ReplaceAll(cleaned, "&gt;", ">")
	return strings.TrimSpace(cleaned)
}

func mapAniListMedia(m anilistMedia, includeSeasons bool) (model.CatalogSeriesItem, bool) {
	if m.ID <= 0 {
		return model.CatalogSeriesItem{}, false
	}
	title := strings.TrimSpace(m.Title.Native)
	if title == "" {
		title = strings.TrimSpace(m.Title.English)
	}
	if title == "" {
		title = strings.TrimSpace(m.Title.Romaji)
	}
	origTitle := strings.TrimSpace(m.Title.Native)
	if origTitle == "" {
		origTitle = strings.TrimSpace(m.Title.Romaji)
	}
	if strings.TrimSpace(m.Title.English) != "" && title == origTitle && !containsCJK(title) {
		title = strings.TrimSpace(m.Title.English)
	}
	if title == "" {
		return model.CatalogSeriesItem{}, false
	}
	if origTitle == "" {
		origTitle = title
	}

	releaseDate := ""
	year := m.StartDate.Year
	if m.StartDate.Year > 0 && m.StartDate.Month > 0 && m.StartDate.Day > 0 {
		releaseDate = fmt.Sprintf("%04d-%02d-%02d", m.StartDate.Year, m.StartDate.Month, m.StartDate.Day)
	}
	if year == 0 {
		year = time.Now().Year()
	}

	status := model.SeriesContinuing
	switch strings.ToUpper(strings.TrimSpace(m.Status)) {
	case "FINISHED", "CANCELLED":
		status = model.SeriesEnded
	case "NOT_YET_RELEASED":
		status = model.SeriesUpcoming
	}

	authors := make([]string, 0, 4)
	seenAuthor := map[string]bool{}
	for _, edge := range m.Staff.Edges {
		role := strings.ToLower(edge.Role)
		if !strings.Contains(role, "story") && !strings.Contains(role, "art") && !strings.Contains(role, "original") && !strings.Contains(role, "author") {
			continue
		}
		name := strings.TrimSpace(edge.Node.Name.Native)
		if name == "" {
			name = strings.TrimSpace(edge.Node.Name.Full)
		}
		if name != "" && !seenAuthor[name] {
			seenAuthor[name] = true
			authors = append(authors, name)
		}
		if len(authors) >= 4 {
			break
		}
	}

	poster := strings.TrimSpace(m.CoverImage.ExtraLarge)
	if poster == "" {
		poster = strings.TrimSpace(m.CoverImage.Large)
	}
	rating := 0.0
	if m.AverageScore > 0 {
		rating = math.Round(float64(m.AverageScore)) / 10.0
	}
	genres := append([]string{"漫画"}, m.Genres...)

	item := model.CatalogSeriesItem{
		CatalogID:         fmt.Sprintf("anilist-%d", m.ID),
		Title:             title,
		OriginalTitle:     origTitle,
		Year:              year,
		MediaType:         "manga",
		Source:            model.MetadataSourceAniList,
		AniListID:         m.ID,
		MalID:             m.IDMal,
		PosterURL:         poster,
		BackdropURL:       strings.TrimSpace(m.BannerImage),
		Rating:            rating,
		AniListRating:     rating,
		VoteCount:         m.Popularity,
		ReleaseDate:       releaseDate,
		Authors:           authors,
		VolumesCount:      m.Volumes,
		ChaptersCount:     m.Chapters,
		OriginCountry:     strings.TrimSpace(m.CountryOfOrigin),
		Network:           "AniList 漫画",
		Status:            status,
		SeriesType:        model.SeriesManga,
		Genres:            genres,
		Overview:          stripHTMLTags(m.Description),
		AccentHue:         pickAccentHue(model.SeriesManga, genres),
		SeasonsCount:      maxInt(1, m.Volumes),
		EpisodesPerSeason: maxInt(1, m.Chapters),
	}
	if includeSeasons {
		item.Seasons = buildMangaFallbackSeasons(title, m.Volumes, m.Chapters, releaseDate, status)
		if len(item.Seasons) > 0 {
			item.SeasonsCount = len(item.Seasons)
		}
	}
	return item, true
}

func (p *Provider) SearchAniList(ctx context.Context, cfg model.MetadataConfig, query string) ([]model.CatalogSeriesItem, error) {
	items, _, err := p.searchAniListWithHit(ctx, cfg, query)
	return items, err
}

func (p *Provider) searchAniListWithHit(ctx context.Context, cfg model.MetadataConfig, query string) ([]model.CatalogSeriesItem, bool, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return []model.CatalogSeriesItem{}, false, nil
	}
	cacheKey := fmt.Sprintf("anilist:search:%s:%s", cfg.AniListBaseURL, strings.ToLower(q))
	return cachedFetch(ctx, p, cfg, cacheKey, dataFetchMeta{
		Category: "search",
		Source:   "anilist",
		Label:    "AniList 漫画检索 · " + q,
	}, cacheSearchTTL(cfg), p.listFlights, func(runCtx context.Context) ([]model.CatalogSeriesItem, error) {
		client := buildHTTPClient(cfg, 10*time.Second)
		gql := `query ($search: String, $perPage: Int) {
  Page(page: 1, perPage: $perPage) {
    media(search: $search, type: MANGA, sort: [SEARCH_MATCH, POPULARITY_DESC]) {` + anilistMediaFields + `}
  }
}`
		var resp struct {
			Data struct {
				Page struct {
					Media []anilistMedia `json:"media"`
				} `json:"Page"`
			} `json:"data"`
			Errors []struct {
				Message string `json:"message"`
			} `json:"errors"`
		}
		if err := anilistPostGraphQL(runCtx, client, cfg, gql, map[string]any{"search": q, "perPage": 20}, &resp); err != nil {
			return nil, err
		}
		if len(resp.Data.Page.Media) == 0 && len(resp.Errors) > 0 {
			return nil, fmt.Errorf("AniList: %s", resp.Errors[0].Message)
		}
		out := make([]model.CatalogSeriesItem, 0, len(resp.Data.Page.Media))
		for _, m := range resp.Data.Page.Media {
			if mapped, ok := mapAniListMedia(m, false); ok {
				out = append(out, mapped)
			}
		}
		return out, nil
	})
}

func (p *Provider) TrendingAniList(ctx context.Context, cfg model.MetadataConfig, tag string) ([]model.CatalogSeriesItem, error) {
	items, _, err := p.trendingAniListWithHit(ctx, cfg, tag)
	return items, err
}

func (p *Provider) trendingAniListWithHit(ctx context.Context, cfg model.MetadataConfig, tag string) ([]model.CatalogSeriesItem, bool, error) {
	cleanTag := strings.TrimSpace(tag)
	if cleanTag == "" {
		cleanTag = "TRENDING_DESC"
	}
	sortEnum := "TRENDING_DESC"
	switch strings.ToLower(cleanTag) {
	case "高分", "score", "score_desc":
		sortEnum = "SCORE_DESC"
	case "人气", "popular", "popularity_desc":
		sortEnum = "POPULARITY_DESC"
	}
	cacheKey := fmt.Sprintf("anilist:trending:%s:%s", cfg.AniListBaseURL, sortEnum)
	return cachedFetch(ctx, p, cfg, cacheKey, dataFetchMeta{
		Category: "trending",
		Source:   "anilist",
		Label:    "AniList 漫画榜单 · " + sortEnum,
	}, cacheTrendingTTL(cfg), p.listFlights, func(runCtx context.Context) ([]model.CatalogSeriesItem, error) {
		client := buildHTTPClient(cfg, 10*time.Second)
		gql := `query ($perPage: Int, $sort: [MediaSort]) {
  Page(page: 1, perPage: $perPage) {
    media(type: MANGA, sort: $sort) {` + anilistMediaFields + `}
  }
}`
		var resp struct {
			Data struct {
				Page struct {
					Media []anilistMedia `json:"media"`
				} `json:"Page"`
			} `json:"data"`
			Errors []struct {
				Message string `json:"message"`
			} `json:"errors"`
		}
		if err := anilistPostGraphQL(runCtx, client, cfg, gql, map[string]any{"perPage": 18, "sort": []string{sortEnum}}, &resp); err != nil {
			return nil, err
		}
		if len(resp.Data.Page.Media) == 0 && len(resp.Errors) > 0 {
			return nil, fmt.Errorf("AniList: %s", resp.Errors[0].Message)
		}
		out := make([]model.CatalogSeriesItem, 0, len(resp.Data.Page.Media))
		for _, m := range resp.Data.Page.Media {
			if mapped, ok := mapAniListMedia(m, false); ok {
				out = append(out, mapped)
			}
		}
		return out, nil
	})
}

func (p *Provider) GetAniListDetail(ctx context.Context, cfg model.MetadataConfig, anilistID int) (model.CatalogSeriesItem, error) {
	item, _, err := p.getAniListDetailWithHit(ctx, cfg, anilistID)
	return item, err
}

func (p *Provider) getAniListDetailWithHit(ctx context.Context, cfg model.MetadataConfig, anilistID int) (model.CatalogSeriesItem, bool, error) {
	if anilistID <= 0 {
		return model.CatalogSeriesItem{}, false, ErrMetadataNotFound
	}
	cacheKey := fmt.Sprintf("anilist:detail:%s:%d", cfg.AniListBaseURL, anilistID)
	return cachedFetch(ctx, p, cfg, cacheKey, dataFetchMeta{
		Category: "detail",
		Source:   "anilist",
		Label:    fmt.Sprintf("AniList #%d", anilistID),
	}, cacheDetailTTL(cfg), p.detailFlights, func(runCtx context.Context) (model.CatalogSeriesItem, error) {
		client := buildHTTPClient(cfg, 10*time.Second)
		gql := `query ($id: Int) {
  Media(id: $id, type: MANGA) {` + anilistMediaFields + `}
}`
		var resp struct {
			Data struct {
				Media *anilistMedia `json:"Media"`
			} `json:"data"`
			Errors []struct {
				Message string `json:"message"`
			} `json:"errors"`
		}
		if err := anilistPostGraphQL(runCtx, client, cfg, gql, map[string]any{"id": anilistID}, &resp); err != nil {
			return model.CatalogSeriesItem{}, err
		}
		if resp.Data.Media == nil || resp.Data.Media.ID <= 0 {
			if len(resp.Errors) > 0 {
				return model.CatalogSeriesItem{}, fmt.Errorf("AniList: %s", resp.Errors[0].Message)
			}
			return model.CatalogSeriesItem{}, ErrMetadataNotFound
		}
		mapped, ok := mapAniListMedia(*resp.Data.Media, true)
		if !ok {
			return model.CatalogSeriesItem{}, ErrMetadataNotFound
		}
		return mapped, nil
	})
}

func parseAniListShortcut(q string) (anilistID int, ok bool) {
	clean := strings.TrimSpace(q)
	lower := strings.ToLower(clean)
	for _, prefix := range []string{"anilist:", "al:"} {
		if strings.HasPrefix(lower, prefix) {
			digits := takeLeadingDigits(strings.TrimSpace(clean[len(prefix):]))
			if id, err := strconv.Atoi(digits); err == nil && id > 0 {
				return id, true
			}
		}
	}
	if strings.Contains(lower, "anilist.co/manga/") {
		marker := "/manga/"
		if idx := strings.Index(lower, marker); idx != -1 {
			digits := takeLeadingDigits(lower[idx+len(marker):])
			if id, err := strconv.Atoi(digits); err == nil && id > 0 {
				return id, true
			}
		}
	}
	return 0, false
}

func (p *Provider) TestAniList(ctx context.Context, cfg model.MetadataConfig) (bool, int, string) {
	start := time.Now()
	client := buildHTTPClient(cfg, 8*time.Second)
	gql := `query { Page(page: 1, perPage: 1) { media(type: MANGA, sort: TRENDING_DESC) { id title { romaji } } } }`
	var resp struct {
		Data struct {
			Page struct {
				Media []struct {
					ID int `json:"id"`
				} `json:"media"`
			} `json:"Page"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := anilistPostGraphQL(ctx, client, cfg, gql, nil, &resp); err != nil {
		return false, 0, err.Error()
	}
	if len(resp.Errors) > 0 && len(resp.Data.Page.Media) == 0 {
		return false, 0, resp.Errors[0].Message
	}
	ms := maxInt(1, int(time.Since(start).Milliseconds()))
	return true, ms, fmt.Sprintf("AniList GraphQL 接口连通正常 (返回 %d 条验证词条 · %d ms)", len(resp.Data.Page.Media), ms)
}
