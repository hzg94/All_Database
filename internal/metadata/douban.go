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
	"sync"
	"time"

	"jumai/internal/model"
)

var doubanSeasonNameRegex = regexp.MustCompile(`第([一二三四五六七八九十\d]+)季`)

func fetchJSONEndpoint(ctx context.Context, client *http.Client, endpoint string, originBase string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.Header.Set("User-Agent", defaultBrowserUA)
	if originBase != "" {
		req.Header.Set("Referer", strings.TrimRight(originBase, "/")+"/")
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return ErrMetadataNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("豆瓣接口响应异常 (%d)", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(dst)
}

func normalizeDoubanPoster(raw string) string {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return ""
	}
	return strings.ReplaceAll(clean, "/s_ratio_poster/", "/l_ratio_poster/")
}

func parseDoubanSeasonNumber(title string) int {
	m := doubanSeasonNameRegex.FindStringSubmatch(title)
	if len(m) < 2 {
		return 1
	}
	raw := m[1]
	if n, err := strconv.Atoi(raw); err == nil && n > 0 {
		return n
	}
	cnNums := map[string]int{
		"一": 1, "二": 2, "三": 3, "四": 4, "五": 5,
		"六": 6, "七": 7, "八": 8, "九": 9, "十": 10,
	}
	if n, ok := cnNums[raw]; ok {
		return n
	}
	return 1
}

type doubanSuggestItem struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	SubTitle string `json:"sub_title"`
	Img      string `json:"img"`
	Year     string `json:"year"`
	Type     string `json:"type"`
	Episode  string `json:"episode"`
	URL      string `json:"url"`
}

func mapDoubanSuggestItem(item doubanSuggestItem) (model.CatalogSeriesItem, bool) {
	id := strings.TrimSpace(item.ID)
	title := strings.TrimSpace(item.Title)
	if id == "" || title == "" {
		return model.CatalogSeriesItem{}, false
	}
	if strings.EqualFold(item.Type, "celebrity") || strings.Contains(item.URL, "/celebrity/") {
		return model.CatalogSeriesItem{}, false
	}

	epsCount := 0
	if epStr := strings.TrimSpace(item.Episode); epStr != "" {
		epsCount, _ = strconv.Atoi(epStr)
	}
	mType := "movie"
	if epsCount > 1 || strings.EqualFold(item.Type, "tv") || doubanSeasonNameRegex.MatchString(title) {
		mType = "tv"
	}

	year, _ := strconv.Atoi(strings.TrimSpace(item.Year))
	if year <= 0 {
		year = time.Now().Year()
	}
	origTitle := strings.TrimSpace(item.SubTitle)
	if origTitle == "" {
		origTitle = title
	}

	sType := model.SeriesStandard
	runtime := 45
	genres := []string{"剧情"}
	if mType == "movie" {
		runtime = 115
		genres = []string{"电影"}
		epsCount = 1
	} else if epsCount <= 0 {
		epsCount = 12
	}

	network := "豆瓣电影"
	if mType == "tv" {
		network = "豆瓣剧集"
	}

	return model.CatalogSeriesItem{
		CatalogID:         "douban-" + id,
		Title:             title,
		OriginalTitle:     origTitle,
		Year:              year,
		MediaType:         mType,
		Source:            model.MetadataSourceDouban,
		DoubanID:          id,
		PosterURL:         normalizeDoubanPoster(item.Img),
		Network:           network,
		Status:            model.SeriesContinuing,
		SeriesType:        sType,
		RuntimeMinutes:    runtime,
		Genres:            genres,
		Overview:          fmt.Sprintf("豆瓣词条 #%s（%s），入库时自动同步评分、演职员与剧情简介。", id, origTitle),
		AccentHue:         pickAccentHue(sType, genres),
		SeasonsCount:      maxInt(1, parseDoubanSeasonNumber(title)),
		EpisodesPerSeason: minIntLocal(maxInt(1, epsCount), 36),
	}, true
}

func (p *Provider) SearchDouban(ctx context.Context, cfg model.MetadataConfig, query string, mediaType string) ([]model.CatalogSeriesItem, error) {
	items, _, err := p.searchDoubanWithHit(ctx, cfg, query, mediaType)
	return items, err
}

func (p *Provider) searchDoubanWithHit(ctx context.Context, cfg model.MetadataConfig, query string, mediaType string) ([]model.CatalogSeriesItem, bool, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return []model.CatalogSeriesItem{}, false, nil
	}

	mType := strings.ToLower(strings.TrimSpace(mediaType))
	if mType != "tv" && mType != "movie" {
		mType = "all"
	}

	cacheKey := fmt.Sprintf("douban:search:%s:%s:%s:%s", cfg.DoubanBaseURL, cfg.DoubanMobileURL, mType, strings.ToLower(q))
	return cachedFetch(ctx, p, cfg, cacheKey, dataFetchMeta{
		Category: "search",
		Source:   "douban",
		Label:    "豆瓣检索 · " + q,
	}, cacheSearchTTL(cfg), p.listFlights, func(runCtx context.Context) ([]model.CatalogSeriesItem, error) {
		client := buildHTTPClient(cfg, 10*time.Second)

		var (
			mobileItems  []model.CatalogSeriesItem
			suggestItems []model.CatalogSeriesItem
			mobileErr    error
			suggestErr   error
			wg           sync.WaitGroup
		)

		wg.Add(2)
		go func() {
			defer wg.Done()
			mobileItems, mobileErr = p.searchDoubanMobile(runCtx, client, cfg, q)
		}()
		go func() {
			defer wg.Done()
			suggestItems, suggestErr = p.searchDoubanSuggest(runCtx, client, cfg, q)
		}()
		wg.Wait()

		if len(mobileItems) == 0 && len(suggestItems) == 0 {
			if suggestErr != nil {
				return nil, suggestErr
			}
			if mobileErr != nil {
				return nil, mobileErr
			}
			return []model.CatalogSeriesItem{}, nil
		}

		byID := make(map[string]model.CatalogSeriesItem)
		orderedIDs := make([]string, 0, len(mobileItems)+len(suggestItems))

		addOrMerge := func(it model.CatalogSeriesItem) {
			if it.DoubanID == "" {
				return
			}
			if existing, ok := byID[it.DoubanID]; ok {
				if existing.DoubanRating == 0 && it.DoubanRating > 0 {
					existing.DoubanRating = it.DoubanRating
					existing.Rating = it.DoubanRating
				}
				if existing.PosterURL == "" && it.PosterURL != "" {
					existing.PosterURL = it.PosterURL
				}
				if (existing.OriginalTitle == "" || existing.OriginalTitle == existing.Title) && it.OriginalTitle != "" {
					existing.OriginalTitle = it.OriginalTitle
				}
				if it.EpisodesPerSeason > existing.EpisodesPerSeason && it.MediaType == "tv" {
					existing.EpisodesPerSeason = it.EpisodesPerSeason
					existing.MediaType = "tv"
				}
				if existing.SeriesType != model.SeriesAnime && it.SeriesType == model.SeriesAnime {
					existing.SeriesType = model.SeriesAnime
				}
				if len(it.Genres) > len(existing.Genres) {
					existing.Genres = it.Genres
				}
				if len(it.Overview) > len(existing.Overview) && !strings.HasPrefix(it.Overview, "豆瓣词条 #") {
					existing.Overview = it.Overview
				}
				byID[it.DoubanID] = existing
				return
			}
			byID[it.DoubanID] = it
			orderedIDs = append(orderedIDs, it.DoubanID)
		}

		for _, it := range mobileItems {
			addOrMerge(it)
		}
		for _, it := range suggestItems {
			addOrMerge(it)
		}

		out := make([]model.CatalogSeriesItem, 0, len(orderedIDs))
		for _, id := range orderedIDs {
			it := byID[id]
			if mType == "tv" && it.MediaType == "movie" {
				continue
			}
			if mType == "movie" && it.MediaType == "tv" {
				continue
			}
			out = append(out, it)
			if len(out) >= 20 {
				break
			}
		}

		if len(out) == 0 && len(orderedIDs) > 0 {
			for _, id := range orderedIDs {
				out = append(out, byID[id])
				if len(out) >= 15 {
					break
				}
			}
		}

		return out, nil
	})
}

func (p *Provider) searchDoubanSuggest(ctx context.Context, client *http.Client, cfg model.MetadataConfig, query string) ([]model.CatalogSeriesItem, error) {
	base := strings.TrimRight(strings.TrimSpace(cfg.DoubanBaseURL), "/")
	if base == "" {
		return nil, fmt.Errorf("未配置豆瓣服务地址")
	}
	endpoint := fmt.Sprintf("%s/j/subject_suggest?q=%s", base, url.QueryEscape(query))

	var raw []doubanSuggestItem
	if err := fetchJSONEndpoint(ctx, client, endpoint, base, &raw); err != nil {
		return nil, err
	}

	items := make([]model.CatalogSeriesItem, 0, len(raw))
	for _, r := range raw {
		if mapped, ok := mapDoubanSuggestItem(r); ok {
			items = append(items, mapped)
		}
	}
	return items, nil
}

func (p *Provider) searchDoubanMobile(ctx context.Context, client *http.Client, cfg model.MetadataConfig, query string) ([]model.CatalogSeriesItem, error) {
	mobileBase := strings.TrimRight(strings.TrimSpace(cfg.DoubanMobileURL), "/")
	if mobileBase == "" {
		return nil, fmt.Errorf("未配置豆瓣移动接口地址")
	}
	endpoint := fmt.Sprintf("%s/search?q=%s&type=movie&count=20", mobileBase, url.QueryEscape(query))

	type mobileTarget struct {
		ID           string `json:"id"`
		Title        string `json:"title"`
		CardSubtitle string `json:"card_subtitle"`
		Year         string `json:"year"`
		CoverURL     string `json:"cover_url"`
		Type         string `json:"type"`
		Subtype      string `json:"subtype"`
		Abstract     string `json:"abstract"`
		Rating       struct {
			Value float64 `json:"value"`
			Count int     `json:"count"`
		} `json:"rating"`
	}

	type mobileEntry struct {
		TargetType string       `json:"target_type"`
		TargetID   string       `json:"target_id"`
		Target     mobileTarget `json:"target"`
	}

	var payload struct {
		Subjects struct {
			Items []mobileEntry `json:"items"`
		} `json:"subjects"`
		Items []mobileEntry `json:"items"`
	}

	if err := fetchJSONEndpoint(ctx, client, endpoint, cfg.DoubanBaseURL, &payload); err != nil {
		return nil, err
	}

	entries := payload.Subjects.Items
	if len(entries) == 0 {
		entries = payload.Items
	}

	items := make([]model.CatalogSeriesItem, 0, len(entries))
	for _, e := range entries {
		t := e.Target
		if t.ID == "" {
			t.ID = e.TargetID
		}
		if t.ID == "" || strings.TrimSpace(t.Title) == "" {
			continue
		}
		if e.TargetType != "" && e.TargetType != "movie" && e.TargetType != "tv" {
			continue
		}

		mType := "tv"
		if strings.EqualFold(t.Type, "movie") && !strings.EqualFold(t.Subtype, "tv") {
			mType = "movie"
		}
		year, _ := strconv.Atoi(strings.TrimSpace(t.Year))
		subtitleParts := parseDoubanCardSubtitle(t.CardSubtitle)
		if year <= 0 && subtitleParts.year > 0 {
			year = subtitleParts.year
		}
		if year <= 0 {
			year = time.Now().Year()
		}

		genres := subtitleParts.genres
		if len(genres) == 0 {
			if mType == "movie" {
				genres = []string{"电影"}
			} else {
				genres = []string{"剧情"}
			}
		}

		sType := model.SeriesStandard
		runtime := 45
		epsPerSeason := 12
		if subtitleParts.isAnime {
			sType = model.SeriesAnime
			runtime = 24
		}
		if mType == "movie" {
			runtime = 115
			epsPerSeason = 1
		}

		rating := math.Round(t.Rating.Value*10) / 10
		overview := strings.TrimSpace(t.CardSubtitle)
		if strings.TrimSpace(t.Abstract) != "" {
			overview = strings.TrimSpace(t.Abstract)
		}

		network := "豆瓣剧集"
		if mType == "movie" {
			network = "豆瓣电影"
		} else if subtitleParts.country != "" {
			network = "豆瓣 · " + subtitleParts.country
		}

		items = append(items, model.CatalogSeriesItem{
			CatalogID:         "douban-" + t.ID,
			Title:             strings.TrimSpace(t.Title),
			OriginalTitle:     strings.TrimSpace(t.Title),
			Year:              year,
			MediaType:         mType,
			Source:            model.MetadataSourceDouban,
			DoubanID:          t.ID,
			PosterURL:         normalizeDoubanPoster(t.CoverURL),
			Rating:            rating,
			DoubanRating:      rating,
			VoteCount:         t.Rating.Count,
			OriginCountry:     subtitleParts.country,
			Network:           network,
			Status:            model.SeriesContinuing,
			SeriesType:        sType,
			RuntimeMinutes:    runtime,
			Genres:            genres,
			Overview:          overview,
			AccentHue:         pickAccentHue(sType, genres),
			SeasonsCount:      maxInt(1, parseDoubanSeasonNumber(t.Title)),
			EpisodesPerSeason: epsPerSeason,
		})
	}
	return items, nil
}

type parsedCardSubtitle struct {
	year    int
	country string
	genres  []string
	isAnime bool
}

func parseDoubanCardSubtitle(sub string) parsedCardSubtitle {
	var res parsedCardSubtitle
	parts := strings.Split(sub, "/")
	for i, raw := range parts {
		tok := strings.TrimSpace(raw)
		if tok == "" {
			continue
		}
		if i == 0 {
			if y := parseYearPrefix(tok); y > 0 {
				res.year = y
				continue
			}
		}
		if strings.Contains(tok, "动画") {
			res.isAnime = true
		}
		if i == 1 && res.country == "" {
			res.country = tok
			continue
		}
		if i == 2 && len(res.genres) == 0 {
			for _, g := range strings.Fields(tok) {
				if g != "" {
					res.genres = append(res.genres, g)
				}
			}
		}
	}
	return res
}
