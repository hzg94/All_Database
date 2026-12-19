package metadata

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"jumai/internal/model"
)

const bangumiUserAgent = "Jumai/2.5 (https://github.com/hzg94/all_database)"

func bangumiDoJSON(ctx context.Context, client *http.Client, cfg model.MetadataConfig, method, relPath string, bodyObj any, dst any) error {
	base := strings.TrimRight(strings.TrimSpace(cfg.BangumiBaseURL), "/")
	if base == "" {
		base = "https://api.bgm.tv"
	}
	if !strings.HasPrefix(relPath, "/") {
		relPath = "/" + relPath
	}

	var reader io.Reader
	if bodyObj != nil {
		raw, err := json.Marshal(bodyObj)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, base+relPath, reader)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", bangumiUserAgent)
	req.Header.Set("Accept", "application/json")
	if bodyObj != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token := strings.TrimSpace(cfg.BangumiAccessToken); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("连接 Bangumi 失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return ErrMetadataNotFound
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return fmt.Errorf("Bangumi Access Token 无效 (401)")
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return fmt.Errorf("Bangumi 请求触发频率限制 (429)")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("Bangumi 响应异常 (%d): %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(dst)
}

type bangumiInfoboxItem struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
}

type bangumiSubject struct {
	ID      int    `json:"id"`
	Type    int    `json:"type"`
	Name    string `json:"name"`
	NameCN  string `json:"name_cn"`
	Summary string `json:"summary"`
	Date    string `json:"date"`
	Images  struct {
		Large  string `json:"large"`
		Common string `json:"common"`
		Medium string `json:"medium"`
	} `json:"images"`
	Rating struct {
		Score float64 `json:"score"`
		Total int     `json:"total"`
	} `json:"rating"`
	Tags []struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
	} `json:"tags"`
	Infobox []bangumiInfoboxItem `json:"infobox"`
}

func extractBangumiInfoboxValues(raw json.RawMessage) []string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err == nil {
			s = strings.TrimSpace(s)
			if s != "" {
				return []string{s}
			}
		}
		return nil
	}
	if trimmed[0] == '[' {
		var list []struct {
			K string `json:"k"`
			V string `json:"v"`
		}
		if err := json.Unmarshal(trimmed, &list); err == nil {
			out := make([]string, 0, len(list))
			for _, it := range list {
				if v := strings.TrimSpace(it.V); v != "" {
					out = append(out, v)
				}
			}
			return out
		}
	}
	return nil
}

func parseBangumiInfobox(items []bangumiInfoboxItem) (authors []string, publisher string, isbn string, volumes int, chapters int, status model.SeriesStatus) {
	status = model.SeriesContinuing
	seenAuthor := make(map[string]bool)
	addAuthor := func(val string) {
		for _, part := range strings.FieldsFunc(val, func(r rune) bool { return r == '、' || r == '/' || r == ',' || r == '，' }) {
			name := strings.TrimSpace(part)
			if name == "" || seenAuthor[name] {
				continue
			}
			seenAuthor[name] = true
			authors = append(authors, name)
		}
	}
	for _, it := range items {
		k := strings.TrimSpace(it.Key)
		vals := extractBangumiInfoboxValues(it.Value)
		if len(vals) == 0 {
			continue
		}
		joined := strings.Join(vals, " / ")
		switch k {
		case "作者", "原作", "作画", "漫画":
			for _, v := range vals {
				addAuthor(v)
			}
		case "出版社", "连载杂志", "连载网站":
			if publisher == "" {
				publisher = strings.TrimSpace(vals[0])
			}
		case "ISBN":
			if isbn == "" {
				isbn = strings.TrimSpace(vals[0])
			}
		case "册数", "单行本":
			if volumes == 0 {
				volumes = extractFirstInt(joined)
			}
		case "话数":
			if chapters == 0 {
				chapters = extractFirstInt(joined)
			}
		case "连载状态", "结束":
			if strings.Contains(joined, "完结") || strings.Contains(joined, "结束") || k == "结束" {
				status = model.SeriesEnded
			}
		}
	}
	return authors, publisher, isbn, volumes, chapters, status
}

func mapBangumiSubject(s bangumiSubject, includeSeasons bool) (model.CatalogSeriesItem, bool) {
	if s.ID <= 0 {
		return model.CatalogSeriesItem{}, false
	}
	title := strings.TrimSpace(s.NameCN)
	origTitle := strings.TrimSpace(s.Name)
	if title == "" {
		title = origTitle
	}
	if origTitle == "" {
		origTitle = title
	}
	if title == "" {
		return model.CatalogSeriesItem{}, false
	}

	year := parseYearPrefix(s.Date)
	if year == 0 {
		year = time.Now().Year()
	}

	authors, publisher, isbn, volumes, chapters, status := parseBangumiInfobox(s.Infobox)
	poster := strings.TrimSpace(s.Images.Large)
	if poster == "" {
		poster = strings.TrimSpace(s.Images.Common)
	}
	if poster == "" {
		poster = strings.TrimSpace(s.Images.Medium)
	}

	genres := make([]string, 0, 5)
	seenGenre := map[string]bool{}
	for _, t := range s.Tags {
		name := strings.TrimSpace(t.Name)
		if name == "" || seenGenre[name] || len([]rune(name)) > 6 {
			continue
		}
		if name == "漫画" || name == "マンガ" || name == "日本漫画" || name == "连载中" {
			continue
		}
		seenGenre[name] = true
		genres = append(genres, name)
		if len(genres) >= 4 {
			break
		}
	}
	genres = append([]string{"漫画"}, genres...)

	rating := math.Round(s.Rating.Score*10) / 10
	network := "Bangumi 漫画"
	if publisher != "" {
		network = publisher
	}

	item := model.CatalogSeriesItem{
		CatalogID:         fmt.Sprintf("bgm-%d", s.ID),
		Title:             title,
		OriginalTitle:     origTitle,
		Year:              year,
		MediaType:         "manga",
		Source:            model.MetadataSourceBangumi,
		BangumiID:         s.ID,
		PosterURL:         poster,
		Rating:            rating,
		BangumiRating:     rating,
		VoteCount:         s.Rating.Total,
		ReleaseDate:       strings.TrimSpace(s.Date),
		Authors:           authors,
		Publisher:         publisher,
		ISBN:              isbn,
		VolumesCount:      volumes,
		ChaptersCount:     chapters,
		Network:           network,
		Status:            status,
		SeriesType:        model.SeriesManga,
		Genres:            genres,
		Overview:          strings.TrimSpace(s.Summary),
		AccentHue:         pickAccentHue(model.SeriesManga, genres),
		SeasonsCount:      maxInt(1, volumes),
		EpisodesPerSeason: maxInt(1, chapters),
	}
	if includeSeasons {
		item.Seasons = buildMangaFallbackSeasons(title, volumes, chapters, strings.TrimSpace(s.Date), status)
		if len(item.Seasons) > 0 {
			item.SeasonsCount = len(item.Seasons)
		}
	}
	return item, true
}

func (p *Provider) SearchBangumi(ctx context.Context, cfg model.MetadataConfig, query string) ([]model.CatalogSeriesItem, error) {
	items, _, err := p.searchBangumiWithHit(ctx, cfg, query)
	return items, err
}

func (p *Provider) searchBangumiWithHit(ctx context.Context, cfg model.MetadataConfig, query string) ([]model.CatalogSeriesItem, bool, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return []model.CatalogSeriesItem{}, false, nil
	}
	cacheKey := fmt.Sprintf("bangumi:search:%s:%s", cfg.BangumiBaseURL, strings.ToLower(q))
	return cachedFetch(ctx, p, cfg, cacheKey, dataFetchMeta{
		Category: "search",
		Source:   "bangumi",
		Label:    "Bangumi 漫画检索 · " + q,
	}, cacheSearchTTL(cfg), p.listFlights, func(runCtx context.Context) ([]model.CatalogSeriesItem, error) {
		client := buildHTTPClient(cfg, 10*time.Second)
		body := map[string]any{
			"keyword": q,
			"sort":    "match",
			"filter": map[string]any{
				"type": []int{1},
			},
		}
		var payload struct {
			Data []bangumiSubject `json:"data"`
		}
		if err := bangumiDoJSON(runCtx, client, cfg, http.MethodPost, "/v0/search/subjects?limit=20&offset=0", body, &payload); err != nil {
			return nil, err
		}
		out := make([]model.CatalogSeriesItem, 0, len(payload.Data))
		for _, s := range payload.Data {
			if mapped, ok := mapBangumiSubject(s, false); ok {
				out = append(out, mapped)
			}
		}
		return out, nil
	})
}

func (p *Provider) TrendingBangumi(ctx context.Context, cfg model.MetadataConfig, tag string) ([]model.CatalogSeriesItem, error) {
	items, _, err := p.trendingBangumiWithHit(ctx, cfg, tag)
	return items, err
}

func (p *Provider) trendingBangumiWithHit(ctx context.Context, cfg model.MetadataConfig, tag string) ([]model.CatalogSeriesItem, bool, error) {
	cleanTag := strings.TrimSpace(tag)
	if cleanTag == "" {
		cleanTag = "热门"
	}
	sortKey := "heat"
	filterTags := []string{"漫画"}
	switch cleanTag {
	case "热门":
		sortKey = "heat"
	case "高分":
		sortKey = "rank"
	default:
		filterTags = append(filterTags, cleanTag)
	}

	cacheKey := fmt.Sprintf("bangumi:trending:%s:%s", cfg.BangumiBaseURL, cleanTag)
	return cachedFetch(ctx, p, cfg, cacheKey, dataFetchMeta{
		Category: "trending",
		Source:   "bangumi",
		Label:    "Bangumi 漫画榜单 · " + cleanTag,
	}, cacheTrendingTTL(cfg), p.listFlights, func(runCtx context.Context) ([]model.CatalogSeriesItem, error) {
		client := buildHTTPClient(cfg, 10*time.Second)
		body := map[string]any{
			"keyword": "",
			"sort":    sortKey,
			"filter": map[string]any{
				"type": []int{1},
				"tag":  filterTags,
			},
		}
		var payload struct {
			Data []bangumiSubject `json:"data"`
		}
		if err := bangumiDoJSON(runCtx, client, cfg, http.MethodPost, "/v0/search/subjects?limit=18&offset=0", body, &payload); err != nil {
			return nil, err
		}
		out := make([]model.CatalogSeriesItem, 0, len(payload.Data))
		for _, s := range payload.Data {
			if mapped, ok := mapBangumiSubject(s, false); ok {
				out = append(out, mapped)
			}
		}
		return out, nil
	})
}

func (p *Provider) GetBangumiDetail(ctx context.Context, cfg model.MetadataConfig, bangumiID int) (model.CatalogSeriesItem, error) {
	item, _, err := p.getBangumiDetailWithHit(ctx, cfg, bangumiID)
	return item, err
}

func (p *Provider) getBangumiDetailWithHit(ctx context.Context, cfg model.MetadataConfig, bangumiID int) (model.CatalogSeriesItem, bool, error) {
	if bangumiID <= 0 {
		return model.CatalogSeriesItem{}, false, ErrMetadataNotFound
	}
	cacheKey := fmt.Sprintf("bangumi:detail:%s:%d", cfg.BangumiBaseURL, bangumiID)
	return cachedFetch(ctx, p, cfg, cacheKey, dataFetchMeta{
		Category: "detail",
		Source:   "bangumi",
		Label:    fmt.Sprintf("Bangumi #%d", bangumiID),
	}, cacheDetailTTL(cfg), p.detailFlights, func(runCtx context.Context) (model.CatalogSeriesItem, error) {
		client := buildHTTPClient(cfg, 10*time.Second)
		var sub bangumiSubject
		if err := bangumiDoJSON(runCtx, client, cfg, http.MethodGet, fmt.Sprintf("/v0/subjects/%d", bangumiID), nil, &sub); err != nil {
			return model.CatalogSeriesItem{}, err
		}
		mapped, ok := mapBangumiSubject(sub, true)
		if !ok {
			return model.CatalogSeriesItem{}, ErrMetadataNotFound
		}
		return mapped, nil
	})
}

func parseBangumiShortcut(q string) (bangumiID int, ok bool) {
	clean := strings.TrimSpace(q)
	lower := strings.ToLower(clean)
	for _, prefix := range []string{"bgm:", "bangumi:"} {
		if strings.HasPrefix(lower, prefix) {
			digits := takeLeadingDigits(strings.TrimSpace(clean[len(prefix):]))
			if id, err := strconv.Atoi(digits); err == nil && id > 0 {
				return id, true
			}
		}
	}
	if strings.Contains(lower, "bgm.tv/subject/") || strings.Contains(lower, "bangumi.tv/subject/") {
		marker := "/subject/"
		if idx := strings.Index(lower, marker); idx != -1 {
			digits := takeLeadingDigits(lower[idx+len(marker):])
			if id, err := strconv.Atoi(digits); err == nil && id > 0 {
				return id, true
			}
		}
	}
	return 0, false
}

func (p *Provider) TestBangumi(ctx context.Context, cfg model.MetadataConfig) (bool, int, string) {
	start := time.Now()
	client := buildHTTPClient(cfg, 8*time.Second)
	var payload struct {
		Data []bangumiSubject `json:"data"`
	}
	body := map[string]any{
		"keyword": "海贼王",
		"sort":    "match",
		"filter":  map[string]any{"type": []int{1}},
	}
	if err := bangumiDoJSON(ctx, client, cfg, http.MethodPost, "/v0/search/subjects?limit=1&offset=0", body, &payload); err != nil {
		return false, 0, err.Error()
	}
	ms := maxInt(1, int(time.Since(start).Milliseconds()))
	return true, ms, fmt.Sprintf("Bangumi 漫画接口连通正常 (返回 %d 条验证词条 · %d ms)", len(payload.Data), ms)
}
