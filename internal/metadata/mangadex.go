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
	"sort"
	"strconv"
	"strings"
	"time"

	"jumai/internal/model"
)

var mangadexUUIDRegex = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func mangadexGetJSON(ctx context.Context, client *http.Client, cfg model.MetadataConfig, relPath string, params url.Values, dst any) error {
	base := strings.TrimRight(strings.TrimSpace(cfg.MangaDexBaseURL), "/")
	if base == "" {
		base = "https://api.mangadex.org"
	}
	if !strings.HasPrefix(relPath, "/") {
		relPath = "/" + relPath
	}
	fullURL := base + relPath
	if encoded := params.Encode(); encoded != "" {
		fullURL += "?" + encoded
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", bangumiUserAgent)

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("连接 MangaDex 失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return ErrMetadataNotFound
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return fmt.Errorf("MangaDex 请求触发频率限制 (429)")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("MangaDex 响应异常 (%d): %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(dst)
}

type mangadexMangaEntry struct {
	ID         string `json:"id"`
	Type       string `json:"type"`
	Attributes struct {
		Title                  map[string]string   `json:"title"`
		AltTitles              []map[string]string `json:"altTitles"`
		Description            map[string]string   `json:"description"`
		Links                  map[string]string   `json:"links"`
		OriginalLanguage       string              `json:"originalLanguage"`
		PublicationDemographic string              `json:"publicationDemographic"`
		Status                 string              `json:"status"`
		Year                   *int                `json:"year"`
		LastVolume             string              `json:"lastVolume"`
		LastChapter            string              `json:"lastChapter"`
		Tags                   []struct {
			Attributes struct {
				Name map[string]string `json:"name"`
			} `json:"attributes"`
		} `json:"tags"`
	} `json:"attributes"`
	Relationships []struct {
		ID         string `json:"id"`
		Type       string `json:"type"`
		Attributes struct {
			FileName string `json:"fileName"`
			Name     string `json:"name"`
		} `json:"attributes"`
	} `json:"relationships"`
}

func pickMangaDexTitle(titles map[string]string, altTitles []map[string]string, origLang string) (title string, origTitle string) {
	findLang := func(langs ...string) string {
		for _, l := range langs {
			if v := strings.TrimSpace(titles[l]); v != "" {
				return v
			}
			for _, alt := range altTitles {
				if v := strings.TrimSpace(alt[l]); v != "" {
					return v
				}
			}
		}
		return ""
	}
	title = findLang("zh", "zh-hk", "zh-ro")
	if title == "" {
		title = findLang("en", "ja-ro")
	}
	if title == "" {
		for _, v := range titles {
			if clean := strings.TrimSpace(v); clean != "" {
				title = clean
				break
			}
		}
	}
	if origLang != "" {
		origTitle = findLang(origLang)
	}
	if origTitle == "" {
		origTitle = findLang("ja", "ko", "zh")
	}
	if origTitle == "" {
		origTitle = title
	}
	return title, origTitle
}

func mapMangaDexDemographic(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "shounen":
		return "少年"
	case "seinen":
		return "青年"
	case "shoujo":
		return "少女"
	case "josei":
		return "女性"
	default:
		return strings.TrimSpace(raw)
	}
}

func mapMangaDexEntry(e mangadexMangaEntry, cfg model.MetadataConfig) (model.CatalogSeriesItem, bool) {
	id := strings.TrimSpace(e.ID)
	if id == "" {
		return model.CatalogSeriesItem{}, false
	}
	title, origTitle := pickMangaDexTitle(e.Attributes.Title, e.Attributes.AltTitles, e.Attributes.OriginalLanguage)
	if title == "" {
		return model.CatalogSeriesItem{}, false
	}

	year := 0
	if e.Attributes.Year != nil && *e.Attributes.Year > 1900 {
		year = *e.Attributes.Year
	}
	if year == 0 {
		year = time.Now().Year()
	}

	overview := strings.TrimSpace(e.Attributes.Description["zh"])
	if overview == "" {
		overview = strings.TrimSpace(e.Attributes.Description["zh-hk"])
	}
	if overview == "" {
		overview = strings.TrimSpace(e.Attributes.Description["en"])
	}
	if overview == "" {
		for _, v := range e.Attributes.Description {
			if strings.TrimSpace(v) != "" {
				overview = strings.TrimSpace(v)
				break
			}
		}
	}

	var coverFile string
	authors := make([]string, 0, 4)
	seenAuthor := map[string]bool{}
	for _, rel := range e.Relationships {
		switch rel.Type {
		case "cover_art":
			if coverFile == "" && strings.TrimSpace(rel.Attributes.FileName) != "" {
				coverFile = strings.TrimSpace(rel.Attributes.FileName)
			}
		case "author", "artist":
			n := strings.TrimSpace(rel.Attributes.Name)
			if n != "" && !seenAuthor[n] && len(authors) < 4 {
				seenAuthor[n] = true
				authors = append(authors, n)
			}
		}
	}

	coverBase := strings.TrimRight(strings.TrimSpace(cfg.MangaDexCoverBaseURL), "/")
	if coverBase == "" {
		coverBase = "https://uploads.mangadex.org"
	}
	posterURL := ""
	if coverFile != "" {
		posterURL = fmt.Sprintf("%s/covers/%s/%s.512.jpg", coverBase, id, coverFile)
	}

	status := model.SeriesContinuing
	switch strings.ToLower(strings.TrimSpace(e.Attributes.Status)) {
	case "completed", "cancelled":
		status = model.SeriesEnded
	}

	genres := make([]string, 0, 5)
	genres = append(genres, "漫画")
	for _, t := range e.Attributes.Tags {
		name := strings.TrimSpace(t.Attributes.Name["zh"])
		if name == "" {
			name = strings.TrimSpace(t.Attributes.Name["en"])
		}
		if name != "" && len(genres) < 5 {
			genres = append(genres, name)
		}
	}

	alID := 0
	malID := 0
	if e.Attributes.Links != nil {
		if rawAL := strings.TrimSpace(e.Attributes.Links["al"]); rawAL != "" {
			alID, _ = strconv.Atoi(takeLeadingDigits(rawAL))
		}
		if rawMAL := strings.TrimSpace(e.Attributes.Links["mal"]); rawMAL != "" {
			malID, _ = strconv.Atoi(takeLeadingDigits(rawMAL))
		}
	}

	vols := extractFirstInt(e.Attributes.LastVolume)
	chaps := extractFirstInt(e.Attributes.LastChapter)

	return model.CatalogSeriesItem{
		CatalogID:         "md-" + id,
		Title:             title,
		OriginalTitle:     origTitle,
		Year:              year,
		MediaType:         "manga",
		Source:            model.MetadataSourceMangaDex,
		MangaDexID:        id,
		AniListID:         alID,
		MalID:             malID,
		PosterURL:         posterURL,
		Authors:           authors,
		Demographic:       mapMangaDexDemographic(e.Attributes.PublicationDemographic),
		VolumesCount:      vols,
		ChaptersCount:     chaps,
		OriginCountry:     strings.ToUpper(strings.TrimSpace(e.Attributes.OriginalLanguage)),
		Network:           "MangaDex",
		Status:            status,
		SeriesType:        model.SeriesManga,
		Genres:            genres,
		Overview:          overview,
		AccentHue:         pickAccentHue(model.SeriesManga, genres),
		SeasonsCount:      maxInt(1, vols),
		EpisodesPerSeason: maxInt(1, chaps),
	}, true
}

func buildMangaDexAggregateSeasons(volumes map[string]struct {
	Volume   string `json:"volume"`
	Chapters map[string]struct {
		Chapter string `json:"chapter"`
	} `json:"chapters"`
}) (seasons []model.Season, volumesCount int, chaptersCount int) {
	if len(volumes) == 0 {
		return nil, 0, 0
	}
	type volEntry struct {
		num   int
		label string
		chaps []int
	}
	var parsedVols []volEntry
	for k, v := range volumes {
		vLabel := strings.TrimSpace(v.Volume)
		if vLabel == "" {
			vLabel = strings.TrimSpace(k)
		}
		vNum := 0
		if !strings.EqualFold(vLabel, "none") {
			vNum = extractFirstInt(vLabel)
		}
		if vNum <= 0 {
			vNum = 1
		}
		seenChap := map[int]bool{}
		var chaps []int
		for ck, cv := range v.Chapters {
			cLabel := strings.TrimSpace(cv.Chapter)
			if cLabel == "" {
				cLabel = strings.TrimSpace(ck)
			}
			f, err := strconv.ParseFloat(cLabel, 64)
			if err != nil {
				continue
			}
			cn := int(math.Floor(f))
			if cn <= 0 || seenChap[cn] {
				continue
			}
			seenChap[cn] = true
			chaps = append(chaps, cn)
		}
		sort.Ints(chaps)
		chaptersCount += len(chaps)
		parsedVols = append(parsedVols, volEntry{num: vNum, label: vLabel, chaps: chaps})
	}
	sort.Slice(parsedVols, func(i, j int) bool {
		return parsedVols[i].num < parsedVols[j].num
	})

	// Merge duplicate volume numbers caused by "none" mapping to volume 1
	mergedVols := make(map[int][]int)
	var volOrder []int
	for _, pv := range parsedVols {
		if _, exists := mergedVols[pv.num]; !exists {
			volOrder = append(volOrder, pv.num)
		}
		mergedVols[pv.num] = append(mergedVols[pv.num], pv.chaps...)
	}
	sort.Ints(volOrder)
	volumesCount = len(volOrder)

	const maxVolumes = 50
	const maxTotalChapters = 300
	emitted := 0
	for _, vNum := range volOrder {
		if len(seasons) >= maxVolumes || emitted >= maxTotalChapters {
			break
		}
		rawChaps := mergedVols[vNum]
		sort.Ints(rawChaps)
		seen := map[int]bool{}
		var eps []model.Episode
		for _, cn := range rawChaps {
			if seen[cn] {
				continue
			}
			seen[cn] = true
			if emitted >= maxTotalChapters {
				break
			}
			eps = append(eps, model.Episode{
				SeasonNumber:  vNum,
				EpisodeNumber: cn,
				Title:         fmt.Sprintf("第 %d 话", cn),
				Monitored:     true,
				Status:        model.EpisodeMissing,
			})
			emitted++
		}
		if len(eps) == 0 {
			continue
		}
		seasons = append(seasons, model.Season{
			SeasonNumber: vNum,
			Title:        fmt.Sprintf("第 %d 卷", vNum),
			Monitored:    true,
			Episodes:     eps,
		})
	}
	return seasons, volumesCount, chaptersCount
}

func (p *Provider) SearchMangaDex(ctx context.Context, cfg model.MetadataConfig, query string) ([]model.CatalogSeriesItem, error) {
	items, _, err := p.searchMangaDexWithHit(ctx, cfg, query)
	return items, err
}

func (p *Provider) searchMangaDexWithHit(ctx context.Context, cfg model.MetadataConfig, query string) ([]model.CatalogSeriesItem, bool, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return []model.CatalogSeriesItem{}, false, nil
	}
	cacheKey := fmt.Sprintf("mangadex:search:%s:%s", cfg.MangaDexBaseURL, strings.ToLower(q))
	return cachedFetch(ctx, p, cfg, cacheKey, dataFetchMeta{
		Category: "search",
		Source:   "mangadex",
		Label:    "MangaDex 漫画检索 · " + q,
	}, cacheSearchTTL(cfg), p.listFlights, func(runCtx context.Context) ([]model.CatalogSeriesItem, error) {
		client := buildHTTPClient(cfg, 10*time.Second)
		params := url.Values{}
		params.Set("title", q)
		params.Set("limit", "20")
		params.Add("includes[]", "cover_art")
		params.Add("includes[]", "author")
		params.Add("includes[]", "artist")
		params.Add("contentRating[]", "safe")
		params.Add("contentRating[]", "suggestive")
		params.Set("order[relevance]", "desc")

		var resp struct {
			Data []mangadexMangaEntry `json:"data"`
		}
		if err := mangadexGetJSON(runCtx, client, cfg, "/manga", params, &resp); err != nil {
			return nil, err
		}
		out := make([]model.CatalogSeriesItem, 0, len(resp.Data))
		for _, e := range resp.Data {
			if mapped, ok := mapMangaDexEntry(e, cfg); ok {
				out = append(out, mapped)
			}
		}
		return out, nil
	})
}

func (p *Provider) TrendingMangaDex(ctx context.Context, cfg model.MetadataConfig, tag string) ([]model.CatalogSeriesItem, error) {
	items, _, err := p.trendingMangaDexWithHit(ctx, cfg, tag)
	return items, err
}

func (p *Provider) trendingMangaDexWithHit(ctx context.Context, cfg model.MetadataConfig, tag string) ([]model.CatalogSeriesItem, bool, error) {
	cleanTag := strings.TrimSpace(tag)
	orderParam := "order[followedCount]"
	if strings.Contains(cleanTag, "高分") || strings.EqualFold(cleanTag, "rating") {
		orderParam = "order[rating]"
	}
	cacheKey := fmt.Sprintf("mangadex:trending:%s:%s", cfg.MangaDexBaseURL, orderParam)
	return cachedFetch(ctx, p, cfg, cacheKey, dataFetchMeta{
		Category: "trending",
		Source:   "mangadex",
		Label:    "MangaDex 漫画榜单",
	}, cacheTrendingTTL(cfg), p.listFlights, func(runCtx context.Context) ([]model.CatalogSeriesItem, error) {
		client := buildHTTPClient(cfg, 10*time.Second)
		params := url.Values{}
		params.Set("limit", "18")
		params.Add("includes[]", "cover_art")
		params.Add("includes[]", "author")
		params.Add("includes[]", "artist")
		params.Add("contentRating[]", "safe")
		params.Add("contentRating[]", "suggestive")
		params.Set(orderParam, "desc")

		var resp struct {
			Data []mangadexMangaEntry `json:"data"`
		}
		if err := mangadexGetJSON(runCtx, client, cfg, "/manga", params, &resp); err != nil {
			return nil, err
		}
		out := make([]model.CatalogSeriesItem, 0, len(resp.Data))
		for _, e := range resp.Data {
			if mapped, ok := mapMangaDexEntry(e, cfg); ok {
				out = append(out, mapped)
			}
		}
		return out, nil
	})
}

func (p *Provider) GetMangaDexDetail(ctx context.Context, cfg model.MetadataConfig, mangaDexID string) (model.CatalogSeriesItem, error) {
	item, _, err := p.getMangaDexDetailWithHit(ctx, cfg, mangaDexID)
	return item, err
}

func (p *Provider) getMangaDexDetailWithHit(ctx context.Context, cfg model.MetadataConfig, mangaDexID string) (model.CatalogSeriesItem, bool, error) {
	cleanID := strings.TrimSpace(mangaDexID)
	if !mangadexUUIDRegex.MatchString(cleanID) {
		return model.CatalogSeriesItem{}, false, ErrMetadataNotFound
	}
	cacheKey := fmt.Sprintf("mangadex:detail:%s:%s", cfg.MangaDexBaseURL, strings.ToLower(cleanID))
	return cachedFetch(ctx, p, cfg, cacheKey, dataFetchMeta{
		Category: "detail",
		Source:   "mangadex",
		Label:    "MangaDex #" + cleanID[:8],
	}, cacheDetailTTL(cfg), p.detailFlights, func(runCtx context.Context) (model.CatalogSeriesItem, error) {
		client := buildHTTPClient(cfg, 10*time.Second)
		params := url.Values{}
		params.Add("includes[]", "cover_art")
		params.Add("includes[]", "author")
		params.Add("includes[]", "artist")

		var detailResp struct {
			Data mangadexMangaEntry `json:"data"`
		}
		if err := mangadexGetJSON(runCtx, client, cfg, "/manga/"+url.PathEscape(cleanID), params, &detailResp); err != nil {
			return model.CatalogSeriesItem{}, err
		}
		item, ok := mapMangaDexEntry(detailResp.Data, cfg)
		if !ok {
			return model.CatalogSeriesItem{}, ErrMetadataNotFound
		}

		// Fetch aggregate volumes/chapters best-effort
		var aggResp struct {
			Volumes map[string]struct {
				Volume   string `json:"volume"`
				Chapters map[string]struct {
					Chapter string `json:"chapter"`
				} `json:"chapters"`
			} `json:"volumes"`
		}
		if err := mangadexGetJSON(runCtx, client, cfg, "/manga/"+url.PathEscape(cleanID)+"/aggregate", url.Values{}, &aggResp); err == nil {
			seasons, vc, cc := buildMangaDexAggregateSeasons(aggResp.Volumes)
			if len(seasons) > 0 {
				item.Seasons = seasons
				item.SeasonsCount = len(seasons)
			}
			if vc > item.VolumesCount {
				item.VolumesCount = vc
			}
			if cc > item.ChaptersCount {
				item.ChaptersCount = cc
			}
		}
		if len(item.Seasons) == 0 {
			item.Seasons = buildMangaFallbackSeasons(item.Title, item.VolumesCount, item.ChaptersCount, item.ReleaseDate, item.Status)
		}
		return item, nil
	})
}

func parseMangaDexShortcut(q string) (uuid string, ok bool) {
	clean := strings.TrimSpace(q)
	lower := strings.ToLower(clean)
	for _, prefix := range []string{"mangadex:", "md:"} {
		if strings.HasPrefix(lower, prefix) {
			cand := strings.TrimSpace(clean[len(prefix):])
			if mangadexUUIDRegex.MatchString(cand) {
				return strings.ToLower(cand), true
			}
		}
	}
	if strings.Contains(lower, "mangadex.org/title/") {
		marker := "/title/"
		if idx := strings.Index(lower, marker); idx != -1 {
			rest := lower[idx+len(marker):]
			if len(rest) >= 36 && mangadexUUIDRegex.MatchString(rest[:36]) {
				return rest[:36], true
			}
		}
	}
	return "", false
}

func (p *Provider) TestMangaDex(ctx context.Context, cfg model.MetadataConfig) (bool, int, string) {
	start := time.Now()
	client := buildHTTPClient(cfg, 8*time.Second)
	params := url.Values{}
	params.Set("limit", "1")
	var resp struct {
		Data []mangadexMangaEntry `json:"data"`
	}
	if err := mangadexGetJSON(ctx, client, cfg, "/manga", params, &resp); err != nil {
		return false, 0, err.Error()
	}
	ms := maxInt(1, int(time.Since(start).Milliseconds()))
	return true, ms, fmt.Sprintf("MangaDex 接口连通正常 (返回 %d 条验证词条 · %d ms)", len(resp.Data), ms)
}
