package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"jumai/internal/model"
)

var doubanFullDateRegex = regexp.MustCompile(`(\d{4})[-./](0?[1-9]|1[0-2])[-./](0?[1-9]|[12]\d|3[01])`)

func (p *Provider) TrendingDouban(ctx context.Context, cfg model.MetadataConfig, mediaType string, tag string) ([]model.CatalogSeriesItem, error) {
	items, _, err := p.trendingDoubanWithHit(ctx, cfg, mediaType, tag)
	return items, err
}

func (p *Provider) trendingDoubanWithHit(ctx context.Context, cfg model.MetadataConfig, mediaType string, tag string) ([]model.CatalogSeriesItem, bool, error) {
	mType := strings.ToLower(strings.TrimSpace(mediaType))
	if mType != "movie" {
		mType = "tv"
	}
	cleanTag := strings.TrimSpace(tag)
	if cleanTag == "" {
		cleanTag = "热门"
	}

	cacheKey := fmt.Sprintf("douban:trending:%s:%s:%s", cfg.DoubanBaseURL, mType, cleanTag)
	return cachedFetch(ctx, p, cfg, cacheKey, dataFetchMeta{
		Category: "trending",
		Source:   "douban",
		Label:    fmt.Sprintf("豆瓣榜单 · %s (%s)", cleanTag, mType),
	}, cacheTrendingTTL(cfg), p.listFlights, func(runCtx context.Context) ([]model.CatalogSeriesItem, error) {
		base := strings.TrimRight(strings.TrimSpace(cfg.DoubanBaseURL), "/")
		if base == "" {
			return nil, fmt.Errorf("未配置豆瓣服务地址")
		}

		client := buildHTTPClient(cfg, 10*time.Second)
		endpoint := fmt.Sprintf(
			"%s/j/search_subjects?type=%s&tag=%s&sort=recommend&page_limit=18&page_start=0",
			base,
			url.QueryEscape(mType),
			url.QueryEscape(cleanTag),
		)

		var payload struct {
			Subjects []struct {
				ID           string `json:"id"`
				Title        string `json:"title"`
				Rate         string `json:"rate"`
				Cover        string `json:"cover"`
				EpisodesInfo string `json:"episodes_info"`
				IsNew        bool   `json:"is_new"`
			} `json:"subjects"`
		}
		if err := fetchJSONEndpoint(runCtx, client, endpoint, base, &payload); err != nil {
			return nil, err
		}

		isAnimeTag := strings.Contains(cleanTag, "动画") || strings.Contains(cleanTag, "番")
		items := make([]model.CatalogSeriesItem, 0, len(payload.Subjects))
		nowYear := time.Now().Year()

		for _, sub := range payload.Subjects {
			id := strings.TrimSpace(sub.ID)
			title := strings.TrimSpace(sub.Title)
			if id == "" || title == "" {
				continue
			}
			rate, _ := strconv.ParseFloat(strings.TrimSpace(sub.Rate), 64)
			rate = math.Round(rate*10) / 10

			sType := model.SeriesStandard
			runtime := 45
			genres := []string{cleanTag}
			if isAnimeTag {
				sType = model.SeriesAnime
				runtime = 24
				genres = []string{"动画", cleanTag}
			} else if mType == "movie" {
				runtime = 115
				genres = []string{"电影", cleanTag}
			}

			epsPerSeason := 12
			if mType == "movie" {
				epsPerSeason = 1
			} else if digits := takeLeadingDigits(sub.EpisodesInfo); digits != "" {
				if n, err := strconv.Atoi(digits); err == nil && n > 0 {
					epsPerSeason = minIntLocal(n, 200)
				}
			}

			overview := fmt.Sprintf("豆瓣「%s」榜单推荐作品", cleanTag)
			if sub.EpisodesInfo != "" {
				overview += " · " + sub.EpisodesInfo
			}
			if rate > 0 {
				overview += fmt.Sprintf(" · 豆瓣评分 %.1f", rate)
			}

			items = append(items, model.CatalogSeriesItem{
				CatalogID:         "douban-" + id,
				Title:             title,
				OriginalTitle:     title,
				Year:              nowYear,
				MediaType:         mType,
				Source:            model.MetadataSourceDouban,
				DoubanID:          id,
				PosterURL:         normalizeDoubanPoster(sub.Cover),
				Rating:            rate,
				DoubanRating:      rate,
				Network:           "豆瓣 · " + cleanTag,
				Status:            model.SeriesContinuing,
				SeriesType:        sType,
				RuntimeMinutes:    runtime,
				Genres:            genres,
				Overview:          overview,
				AccentHue:         pickAccentHue(sType, genres),
				SeasonsCount:      maxInt(1, parseDoubanSeasonNumber(title)),
				EpisodesPerSeason: epsPerSeason,
			})
		}

		return items, nil
	})
}

func (p *Provider) GetDoubanDetail(ctx context.Context, cfg model.MetadataConfig, doubanID string) (model.CatalogSeriesItem, error) {
	item, _, err := p.getDoubanDetailWithHit(ctx, cfg, doubanID)
	return item, err
}

func (p *Provider) getDoubanDetailWithHit(ctx context.Context, cfg model.MetadataConfig, doubanID string) (model.CatalogSeriesItem, bool, error) {
	cleanID := takeLeadingDigits(strings.TrimSpace(doubanID))
	if cleanID == "" {
		return model.CatalogSeriesItem{}, false, ErrMetadataNotFound
	}

	cacheKey := fmt.Sprintf("douban:detail:%s:%s:%s", cfg.DoubanBaseURL, cfg.DoubanMobileURL, cleanID)
	return cachedFetch(ctx, p, cfg, cacheKey, dataFetchMeta{
		Category: "detail",
		Source:   "douban",
		Label:    "豆瓣 #" + cleanID,
	}, cacheDetailTTL(cfg), p.detailFlights, func(runCtx context.Context) (model.CatalogSeriesItem, error) {
		client := buildHTTPClient(cfg, 10*time.Second)
		mobileBase := strings.TrimRight(strings.TrimSpace(cfg.DoubanMobileURL), "/")
		base := strings.TrimRight(strings.TrimSpace(cfg.DoubanBaseURL), "/")
		if mobileBase == "" {
			return model.CatalogSeriesItem{}, fmt.Errorf("未配置豆瓣移动接口地址")
		}

		for _, kind := range []string{"tv", "movie"} {
			endpoint := fmt.Sprintf("%s/%s/%s", mobileBase, kind, cleanID)
			var d struct {
				ID            string   `json:"id"`
				Title         string   `json:"title"`
				OriginalTitle string   `json:"original_title"`
				Year          string   `json:"year"`
				Intro         string   `json:"intro"`
				Type          string   `json:"type"`
				Subtype       string   `json:"subtype"`
				Genres        []string `json:"genres"`
				Countries     []string `json:"countries"`
				Durations     []string `json:"durations"`
				Pubdate       []string `json:"pubdate"`
				EpisodesCount int      `json:"episodes_count"`
				CoverURL      string   `json:"cover_url"`
				IMDb          string   `json:"imdb"`
				Pic           struct {
					Large  string `json:"large"`
					Normal string `json:"normal"`
				} `json:"pic"`
				Rating struct {
					Value float64 `json:"value"`
					Count int     `json:"count"`
				} `json:"rating"`
				Actors []struct {
					Name string `json:"name"`
				} `json:"actors"`
				Directors []struct {
					Name string `json:"name"`
				} `json:"directors"`
			}
			if err := fetchJSONEndpoint(runCtx, client, endpoint, base, &d); err != nil || strings.TrimSpace(d.Title) == "" {
				continue
			}

			mType := kind
			if d.EpisodesCount > 1 || strings.EqualFold(d.Subtype, "tv") || strings.EqualFold(d.Type, "tv") {
				mType = "tv"
			} else if strings.EqualFold(d.Type, "movie") && d.EpisodesCount <= 1 {
				mType = "movie"
			}

			year, _ := strconv.Atoi(strings.TrimSpace(d.Year))
			if year <= 0 && len(d.Pubdate) > 0 {
				year = parseYearPrefix(d.Pubdate[0])
			}
			if year <= 0 {
				year = time.Now().Year()
			}

			origTitle := strings.TrimSpace(d.OriginalTitle)
			if origTitle == "" {
				origTitle = strings.TrimSpace(d.Title)
			}

			isAnime := false
			for _, g := range d.Genres {
				if strings.Contains(g, "动画") {
					isAnime = true
				}
			}
			sType := model.SeriesStandard
			if isAnime && mType == "tv" {
				sType = model.SeriesAnime
			}

			runtime := 45
			if mType == "movie" {
				runtime = 115
			} else if sType == model.SeriesAnime {
				runtime = 24
			}
			if len(d.Durations) > 0 {
				if mins := extractFirstInt(d.Durations[0]); mins > 0 {
					runtime = mins
				}
			}

			poster := d.Pic.Large
			if poster == "" {
				poster = d.Pic.Normal
			}
			if poster == "" {
				poster = d.CoverURL
			}

			cast := make([]string, 0, 6)
			for _, a := range d.Actors {
				if strings.TrimSpace(a.Name) != "" {
					cast = append(cast, strings.TrimSpace(a.Name))
				}
				if len(cast) >= 6 {
					break
				}
			}

			dirs := make([]string, 0, 3)
			for _, dr := range d.Directors {
				if strings.TrimSpace(dr.Name) != "" {
					dirs = append(dirs, strings.TrimSpace(dr.Name))
				}
				if len(dirs) >= 3 {
					break
				}
			}

			genres := d.Genres
			if len(genres) == 0 {
				if mType == "movie" {
					genres = []string{"电影"}
				} else {
					genres = []string{"剧情"}
				}
			}

			network := "豆瓣剧集"
			if mType == "movie" {
				network = "豆瓣电影"
			} else if len(d.Countries) > 0 {
				network = "豆瓣 · " + strings.Join(d.Countries, "/")
			}

			epsPerSeason := maxInt(1, d.EpisodesCount)
			if mType == "movie" {
				epsPerSeason = 1
			} else if epsPerSeason <= 1 {
				epsPerSeason = 12
			}

			rating := math.Round(d.Rating.Value*10) / 10
			firstAir := extractDoubanFirstAirDate(d.Pubdate, d.Countries)

			seasons := buildDoubanFallbackSeasons(mType, strings.TrimSpace(d.Title), parseDoubanSeasonNumber(d.Title), epsPerSeason, firstAir, year, d.Countries, sType)

			return model.CatalogSeriesItem{
				CatalogID:         "douban-" + cleanID,
				Title:             strings.TrimSpace(d.Title),
				OriginalTitle:     origTitle,
				Year:              year,
				MediaType:         mType,
				Source:            model.MetadataSourceDouban,
				DoubanID:          cleanID,
				ImdbID:            strings.TrimSpace(d.IMDb),
				PosterURL:         normalizeDoubanPoster(poster),
				Rating:            rating,
				DoubanRating:      rating,
				VoteCount:         d.Rating.Count,
				Cast:              cast,
				Directors:         dirs,
				OriginCountry:     strings.Join(d.Countries, "/"),
				Network:           network,
				Status:            model.SeriesContinuing,
				SeriesType:        sType,
				RuntimeMinutes:    runtime,
				Genres:            genres,
				Overview:          strings.TrimSpace(d.Intro),
				AccentHue:         pickAccentHue(sType, genres),
				SeasonsCount:      len(seasons),
				EpisodesPerSeason: minIntLocal(epsPerSeason, 200),
				Seasons:           seasons,
			}, nil
		}

		// Fallback to standard Schema.org JSON-LD embedded in subject page
		if base != "" {
			if ldItem, err := p.fetchDoubanSubjectLD(runCtx, client, base, cleanID); err == nil && ldItem.Title != "" {
				return ldItem, nil
			}
		}

		return model.CatalogSeriesItem{}, ErrMetadataNotFound
	})
}

func (p *Provider) fetchDoubanSubjectLD(ctx context.Context, client *http.Client, base string, cleanID string) (model.CatalogSeriesItem, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/subject/%s/", base, cleanID), nil)
	if err != nil {
		return model.CatalogSeriesItem{}, err
	}
	req.Header.Set("User-Agent", defaultBrowserUA)
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")

	resp, err := client.Do(req)
	if err != nil {
		return model.CatalogSeriesItem{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return model.CatalogSeriesItem{}, fmt.Errorf("subject status %d", resp.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return model.CatalogSeriesItem{}, err
	}
	doc := string(raw)
	marker := "application/ld+json"
	idx := strings.Index(doc, marker)
	if idx == -1 {
		return model.CatalogSeriesItem{}, ErrMetadataNotFound
	}
	after := doc[idx+len(marker):]
	openIdx := strings.Index(after, "{")
	closeIdx := strings.Index(after, "</")
	if openIdx == -1 || closeIdx == -1 || closeIdx <= openIdx {
		return model.CatalogSeriesItem{}, ErrMetadataNotFound
	}
	jsonText := strings.ReplaceAll(strings.ReplaceAll(after[openIdx:closeIdx], "\n", " "), "\r", " ")

	var ld struct {
		Type          string   `json:"@type"`
		Name          string   `json:"name"`
		Image         string   `json:"image"`
		DatePublished string   `json:"datePublished"`
		Description   string   `json:"description"`
		Genre         []string `json:"genre"`
		Director      []struct {
			Name string `json:"name"`
		} `json:"director"`
		Actor []struct {
			Name string `json:"name"`
		} `json:"actor"`
		AggregateRating struct {
			RatingValue string `json:"ratingValue"`
			RatingCount string `json:"ratingCount"`
		} `json:"aggregateRating"`
	}
	if err := json.Unmarshal([]byte(jsonText), &ld); err != nil || strings.TrimSpace(ld.Name) == "" {
		return model.CatalogSeriesItem{}, ErrMetadataNotFound
	}

	title := strings.TrimSpace(ld.Name)
	origTitle := title
	if sp := strings.Index(title, " "); sp > 0 {
		first := strings.TrimSpace(title[:sp])
		rest := strings.TrimSpace(title[sp+1:])
		if rest != "" && !strings.HasPrefix(rest, "第") {
			title = first
			origTitle = rest
		}
	}

	mType := "tv"
	if strings.EqualFold(ld.Type, "Movie") {
		mType = "movie"
	}
	year := parseYearPrefix(ld.DatePublished)
	if year <= 0 {
		year = time.Now().Year()
	}
	rate, _ := strconv.ParseFloat(strings.TrimSpace(ld.AggregateRating.RatingValue), 64)
	rate = math.Round(rate*10) / 10
	votes, _ := strconv.Atoi(strings.TrimSpace(ld.AggregateRating.RatingCount))

	isAnime := false
	for _, g := range ld.Genre {
		if strings.Contains(g, "动画") {
			isAnime = true
		}
	}
	sType := model.SeriesStandard
	runtime := 45
	if isAnime && mType == "tv" {
		sType = model.SeriesAnime
		runtime = 24
	} else if mType == "movie" {
		runtime = 115
	}

	cast := make([]string, 0, 6)
	for _, a := range ld.Actor {
		n := strings.TrimSpace(a.Name)
		if containsCJK(n) {
			if sp := strings.Index(n, " "); sp > 0 {
				n = strings.TrimSpace(n[:sp])
			}
		}
		if n != "" {
			cast = append(cast, n)
		}
		if len(cast) >= 6 {
			break
		}
	}

	dirs := make([]string, 0, 3)
	for _, d := range ld.Director {
		n := strings.TrimSpace(d.Name)
		if containsCJK(n) {
			if sp := strings.Index(n, " "); sp > 0 {
				n = strings.TrimSpace(n[:sp])
			}
		}
		if n != "" {
			dirs = append(dirs, n)
		}
		if len(dirs) >= 3 {
			break
		}
	}

	genres := ld.Genre
	if len(genres) == 0 {
		genres = []string{"剧情"}
	}
	epsCount := 12
	if mType == "movie" {
		epsCount = 1
	}
	firstAir := extractDoubanFirstAirDate([]string{ld.DatePublished}, nil)
	seasons := buildDoubanFallbackSeasons(mType, title, parseDoubanSeasonNumber(title), epsCount, firstAir, year, nil, sType)

	return model.CatalogSeriesItem{
		CatalogID:         "douban-" + cleanID,
		Title:             title,
		OriginalTitle:     origTitle,
		Year:              year,
		MediaType:         mType,
		Source:            model.MetadataSourceDouban,
		DoubanID:          cleanID,
		PosterURL:         normalizeDoubanPoster(ld.Image),
		Rating:            rate,
		DoubanRating:      rate,
		VoteCount:         votes,
		Cast:              cast,
		Directors:         dirs,
		Network:           "豆瓣影视",
		Status:            model.SeriesContinuing,
		SeriesType:        sType,
		RuntimeMinutes:    runtime,
		Genres:            genres,
		Overview:          strings.TrimSpace(ld.Description),
		AccentHue:         pickAccentHue(sType, genres),
		SeasonsCount:      len(seasons),
		EpisodesPerSeason: epsCount,
		Seasons:           seasons,
	}, nil
}

func extractDoubanFirstAirDate(pubdates []string, countries []string) string {
	var best string
	var originMatched string
	for _, raw := range pubdates {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		m := doubanFullDateRegex.FindStringSubmatch(trimmed)
		if len(m) != 4 {
			continue
		}
		y, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		d, _ := strconv.Atoi(m[3])
		iso := fmt.Sprintf("%04d-%02d-%02d", y, mo, d)
		if _, err := time.Parse("2006-01-02", iso); err != nil {
			continue
		}
		if best == "" || iso < best {
			best = iso
		}
		if originMatched == "" && !strings.Contains(trimmed, "电影节") && !strings.Contains(trimmed, "影展") {
			for _, c := range countries {
				cClean := strings.TrimSpace(c)
				if cClean != "" && strings.Contains(trimmed, cClean) {
					originMatched = iso
					break
				}
			}
		}
	}
	if originMatched != "" {
		return originMatched
	}
	return best
}

func isMainlandChinaDailyDrama(countries []string, seriesType model.SeriesType, epsCount int) bool {
	if seriesType == model.SeriesAnime || epsCount < 16 {
		return false
	}
	for _, c := range countries {
		clean := strings.TrimSpace(c)
		if clean == "中国大陆" || clean == "中国" || clean == "中國大陸" || strings.EqualFold(clean, "CN") || strings.EqualFold(clean, "CHN") {
			return true
		}
	}
	return false
}

func buildDoubanFallbackSeasons(
	mediaType string,
	title string,
	targetSeason int,
	epsCount int,
	firstAir string,
	year int,
	countries []string,
	seriesType model.SeriesType,
) []model.Season {
	now := time.Now()
	today := now.Format("2006-01-02")
	cleanFirstAir := extractDoubanFirstAirDate([]string{firstAir}, countries)

	if mediaType == "movie" {
		st := model.EpisodeMissing
		if cleanFirstAir != "" && cleanFirstAir > today {
			st = model.EpisodeUpcoming
		} else if cleanFirstAir == "" && year > now.Year() {
			st = model.EpisodeUpcoming
		}
		return []model.Season{
			{
				SeasonNumber: 1,
				Title:        "正片",
				AirDate:      cleanFirstAir,
				Monitored:    true,
				Episodes: []model.Episode{
					{
						SeasonNumber:  1,
						EpisodeNumber: 1,
						Title:         title + " (正片)",
						AirDate:       cleanFirstAir,
						Monitored:     true,
						Status:        st,
					},
				},
			},
		}
	}

	if targetSeason < 1 {
		targetSeason = 1
	}
	cappedEps := minIntLocal(maxInt(1, epsCount), 200)

	var baseDate time.Time
	hasValidPremiere := false
	if cleanFirstAir != "" {
		if parsed, err := time.Parse("2006-01-02", cleanFirstAir); err == nil {
			baseDate = parsed
			hasValidPremiere = true
		}
	}

	dailyDrama := isMainlandChinaDailyDrama(countries, seriesType, cappedEps)
	eps := make([]model.Episode, 0, cappedEps)
	for en := 1; en <= cappedEps; en++ {
		air := ""
		st := model.EpisodeMissing
		if hasValidPremiere {
			var offsetDays int
			if dailyDrama {
				if cappedEps >= 24 {
					offsetDays = (en - 1) / 2
				} else {
					offsetDays = en - 1
				}
			} else {
				offsetDays = (en - 1) * 7
			}
			air = baseDate.AddDate(0, 0, offsetDays).Format("2006-01-02")
			if air > today {
				st = model.EpisodeUpcoming
			}
		} else if year > now.Year() {
			st = model.EpisodeUpcoming
		}
		eps = append(eps, model.Episode{
			SeasonNumber:  targetSeason,
			EpisodeNumber: en,
			Title:         fmt.Sprintf("第 %d 集", en),
			AirDate:       air,
			Monitored:     true,
			Status:        st,
		})
	}

	return []model.Season{
		{
			SeasonNumber: targetSeason,
			Title:        fmt.Sprintf("第 %d 季", targetSeason),
			AirDate:      cleanFirstAir,
			Monitored:    true,
			Episodes:     eps,
		},
	}
}

func extractFirstInt(s string) int {
	var b strings.Builder
	started := false
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
			started = true
		} else if started {
			break
		}
	}
	if b.Len() == 0 {
		return 0
	}
	n, _ := strconv.Atoi(b.String())
	return n
}

func parseDoubanShortcut(q string) (doubanID string, ok bool) {
	clean := strings.TrimSpace(q)
	lower := strings.ToLower(clean)

	if strings.HasPrefix(lower, "douban:") || strings.HasPrefix(lower, "db:") {
		idx := strings.Index(clean, ":")
		digits := takeLeadingDigits(strings.TrimSpace(clean[idx+1:]))
		if digits != "" {
			return digits, true
		}
	}
	if strings.Contains(lower, "subject/") {
		marker := "subject/"
		if idx := strings.Index(lower, marker); idx != -1 {
			digits := takeLeadingDigits(lower[idx+len(marker):])
			if digits != "" {
				return digits, true
			}
		}
	}
	return "", false
}

func (p *Provider) TestDouban(ctx context.Context, cfg model.MetadataConfig) (bool, int, string) {
	start := time.Now()
	client := buildHTTPClient(cfg, 8*time.Second)
	items, err := p.searchDoubanSuggest(ctx, client, cfg, "三体")
	if err != nil {
		return false, 0, err.Error()
	}
	ms := maxInt(1, int(time.Since(start).Milliseconds()))
	return true, ms, fmt.Sprintf("豆瓣影视接口连通正常 (返回 %d 条验证词条 · %d ms)", len(items), ms)
}
