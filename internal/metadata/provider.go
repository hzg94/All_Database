package metadata

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"sync"

	"jumai/internal/model"
)

var (
	imdbIDPattern       = regexp.MustCompile(`(?i)^tt\d{6,10}$`)
	titleNormalizeRegex = regexp.MustCompile(`[\s·:：\-—_!！?？,，.。'’"“”()（）\[\]【】]+`)
	errHydrateUnfetched = errors.New("hydrate fetched no upstream metadata")
)

type SearchResponse struct {
	Items          []model.CatalogSeriesItem `json:"items"`
	Source         string                    `json:"source"`
	TmdbConfigured bool                      `json:"tmdbConfigured"`
	DoubanEnabled  bool                      `json:"doubanEnabled"`
	CacheHit       bool                      `json:"cacheHit,omitempty"`
	Warnings       []string                  `json:"warnings,omitempty"`
}

func normalizeMatchTitle(s string) string {
	clean := strings.ToLower(strings.TrimSpace(s))
	// Strip season suffix like "第1季" / "第一季" / "season 1" for cross-source matching
	clean = doubanSeasonNameRegex.ReplaceAllString(clean, "")
	return titleNormalizeRegex.ReplaceAllString(clean, "")
}

// IsAnimeCatalogItem reports whether a catalog item is categorized as animation/anime.
func IsAnimeCatalogItem(it model.CatalogSeriesItem) bool {
	if it.SeriesType == model.SeriesAnime {
		return true
	}
	for _, g := range it.Genres {
		if strings.Contains(g, "动画") || strings.EqualFold(strings.TrimSpace(g), "Animation") {
			return true
		}
	}
	return false
}

// HasDefinitiveGenreInfo reports whether a catalog item carries real genre/type classification
// (as opposed to a minimal Douban subject_suggest placeholder that lacks genre fields).
func HasDefinitiveGenreInfo(it model.CatalogSeriesItem) bool {
	if IsAnimeCatalogItem(it) {
		return true
	}
	if it.TmdbID > 0 || it.Source == model.MetadataSourceTMDB || it.Source == model.MetadataSourceHybrid {
		return true
	}
	if strings.HasPrefix(strings.TrimSpace(it.Overview), "豆瓣词条 #") {
		return false
	}
	return len(it.Genres) > 0
}

func hasExplicitLaterSeasonTitle(it model.CatalogSeriesItem) bool {
	return doubanSeasonNameRegex.MatchString(it.Title) && parseDoubanSeasonNumber(it.Title) > 1
}

func titlesMatch(a, b model.CatalogSeriesItem) bool {
	if a.ImdbID != "" && b.ImdbID != "" && strings.EqualFold(a.ImdbID, b.ImdbID) {
		return true
	}
	if a.MediaType != "" && b.MediaType != "" && a.MediaType != b.MediaType {
		return false
	}
	if HasDefinitiveGenreInfo(a) && HasDefinitiveGenreInfo(b) && IsAnimeCatalogItem(a) != IsAnimeCatalogItem(b) {
		return false
	}
	if a.Year > 0 && b.Year > 0 {
		diff := int(math.Abs(float64(a.Year - b.Year)))
		if diff > 1 {
			// Allow Douban per-season entries (e.g. "全职高手 第二季", 2020) to match TMDB multi-season entries anchored at Season 1's premiere year (e.g. 2017)
			aLaterSeasonOfB := hasExplicitLaterSeasonTitle(a) && b.Year < a.Year && diff <= 15
			bLaterSeasonOfA := hasExplicitLaterSeasonTitle(b) && a.Year < b.Year && diff <= 15
			if !aLaterSeasonOfB && !bLaterSeasonOfA {
				return false
			}
		}
	}
	keysA := []string{normalizeMatchTitle(a.Title), normalizeMatchTitle(a.OriginalTitle)}
	keysB := []string{normalizeMatchTitle(b.Title), normalizeMatchTitle(b.OriginalTitle)}
	for _, ka := range keysA {
		if ka == "" {
			continue
		}
		for _, kb := range keysB {
			if kb != "" && ka == kb {
				return true
			}
		}
	}
	return false
}


// MergeMetadataItems fuses a TMDB item and a Douban item into a single enriched hybrid item.
func MergeMetadataItems(tmdbItem, doubanItem model.CatalogSeriesItem, preferSource model.MetadataSource) model.CatalogSeriesItem {
	base := tmdbItem
	if base.Title == "" {
		base = doubanItem
	}

	base.Source = model.MetadataSourceHybrid
	base.TmdbID = maxInt(tmdbItem.TmdbID, doubanItem.TmdbID)
	if doubanItem.DoubanID != "" {
		base.DoubanID = doubanItem.DoubanID
	}
	if base.ImdbID == "" && doubanItem.ImdbID != "" {
		base.ImdbID = doubanItem.ImdbID
	}
	if doubanItem.DoubanRating > 0 {
		base.DoubanRating = doubanItem.DoubanRating
	}
	if tmdbItem.Rating > 0 {
		base.Rating = tmdbItem.Rating
	} else if doubanItem.DoubanRating > 0 {
		base.Rating = doubanItem.DoubanRating
	}

	// Prefer Chinese localized title & overview when available
	if (!containsCJK(base.Title) || preferSource == model.MetadataSourceDouban) && containsCJK(doubanItem.Title) {
		base.Title = doubanItem.Title
	}
	if (base.OriginalTitle == "" || base.OriginalTitle == base.Title) && doubanItem.OriginalTitle != "" && doubanItem.OriginalTitle != doubanItem.Title {
		base.OriginalTitle = doubanItem.OriginalTitle
	}

	doubanHasRichOverview := doubanItem.Overview != "" && !strings.HasPrefix(doubanItem.Overview, "豆瓣词条 #")
	tmdbHasRichOverview := tmdbItem.Overview != "" && !strings.HasPrefix(tmdbItem.Overview, "来自 TMDB")
	if (!tmdbHasRichOverview || !containsCJK(tmdbItem.Overview) || preferSource == model.MetadataSourceDouban) && doubanHasRichOverview {
		base.Overview = doubanItem.Overview
	}

	if base.PosterURL == "" && doubanItem.PosterURL != "" {
		base.PosterURL = doubanItem.PosterURL
	} else if preferSource == model.MetadataSourceDouban && doubanItem.PosterURL != "" {
		base.PosterURL = doubanItem.PosterURL
	}
	if base.BackdropURL == "" && doubanItem.BackdropURL != "" {
		base.BackdropURL = doubanItem.BackdropURL
	}

	if len(base.Cast) == 0 && len(doubanItem.Cast) > 0 {
		base.Cast = doubanItem.Cast
	} else if preferSource == model.MetadataSourceDouban && len(doubanItem.Cast) > 0 {
		base.Cast = doubanItem.Cast
	}
	if len(base.Directors) == 0 && len(doubanItem.Directors) > 0 {
		base.Directors = doubanItem.Directors
	}
	if len(tmdbItem.Seasons) > 0 {
		base.Seasons = tmdbItem.Seasons
		base.SeasonsCount = len(tmdbItem.Seasons)
	}
	base.CatalogID = fmt.Sprintf("hybrid-tmdb%d-db%s", base.TmdbID, base.DoubanID)
	return base
}

func (p *Provider) Search(ctx context.Context, cfg model.MetadataConfig, query string, source string, mediaType string) (SearchResponse, error) {
	q := strings.TrimSpace(query)
	tmdbReady := cfg.TmdbEnabled && strings.TrimSpace(cfg.TmdbAPIKey) != ""
	doubanReady := cfg.DoubanEnabled

	src := strings.ToLower(strings.TrimSpace(source))
	if src == "" || src == "all" {
		src = string(cfg.PreferSource)
		if src == "" {
			src = string(model.MetadataSourceHybrid)
		}
	}

	resp := SearchResponse{
		Items:          []model.CatalogSeriesItem{},
		Source:         src,
		TmdbConfigured: tmdbReady,
		DoubanEnabled:  doubanReady,
	}
	if q == "" {
		return resp, nil
	}

	// 1. Direct ID / URL shortcuts (douban:12345, tmdb:94997, tt1234567, Douban/TMDB URLs)
	if dbID, ok := parseDoubanShortcut(q); ok && doubanReady {
		item, hit1, err := p.getDoubanDetailWithHit(ctx, cfg, dbID)
		if err != nil {
			return resp, err
		}
		hydrated, hit2, _ := p.hydrateDetailWithHit(ctx, cfg, item)
		resp.Items = []model.CatalogSeriesItem{hydrated}
		resp.CacheHit = hit1 && hit2
		return resp, nil
	}

	if mt, tmdbID, ok := parseTMDBShortcut(q); ok {
		if !tmdbReady {
			return resp, ErrAPIKeyMissing
		}
		item, hit1, err := p.getTMDBDetailWithHit(ctx, cfg, mt, tmdbID)
		if err != nil {
			return resp, err
		}
		hydrated, hit2, _ := p.hydrateDetailWithHit(ctx, cfg, item)
		resp.Items = []model.CatalogSeriesItem{hydrated}
		resp.CacheHit = hit1 && hit2
		return resp, nil
	}

	if imdbIDPattern.MatchString(q) && tmdbReady {
		if item, hit1, err := p.findTMDBByIMDbWithHit(ctx, cfg, q); err == nil {
			hydrated, hit2, _ := p.hydrateDetailWithHit(ctx, cfg, item)
			resp.Items = []model.CatalogSeriesItem{hydrated}
			resp.CacheHit = hit1 && hit2
			return resp, nil
		}
	}

	// 2. Single-source or Hybrid concurrent search
	runTMDB := (src == "tmdb" || src == "hybrid") && tmdbReady
	runDouban := (src == "douban" || src == "hybrid") && doubanReady

	if src == "tmdb" && !tmdbReady {
		resp.Warnings = append(resp.Warnings, "尚未配置 TMDB API Key，请在「系统设置 → 影视元数据」中填入密钥，或切换至豆瓣源。")
		return resp, nil
	}
	if src == "douban" && !doubanReady {
		resp.Warnings = append(resp.Warnings, "豆瓣数据源当前已停用，请在「系统设置 → 影视元数据」中开启。")
		return resp, nil
	}

	var (
		tmdbItems   []model.CatalogSeriesItem
		doubanItems []model.CatalogSeriesItem
		tmdbHit     bool
		doubanHit   bool
		tmdbErr     error
		doubanErr   error
		wg          sync.WaitGroup
	)

	if runTMDB {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tmdbItems, tmdbHit, tmdbErr = p.searchTMDBWithHit(ctx, cfg, q, mediaType)
		}()
	}
	if runDouban {
		wg.Add(1)
		go func() {
			defer wg.Done()
			doubanItems, doubanHit, doubanErr = p.searchDoubanWithHit(ctx, cfg, q, mediaType)
		}()
	}
	wg.Wait()

	if tmdbErr != nil {
		resp.Warnings = append(resp.Warnings, "TMDB 检索异常: "+tmdbErr.Error())
	}
	if doubanErr != nil {
		resp.Warnings = append(resp.Warnings, "豆瓣检索异常: "+doubanErr.Error())
	}

	if src == "tmdb" {
		resp.Items = tmdbItems
		resp.CacheHit = tmdbErr == nil && tmdbHit
		return resp, nil
	}
	if src == "douban" || !runTMDB {
		if src == "hybrid" && !tmdbReady && cfg.TmdbEnabled {
			resp.Warnings = append(resp.Warnings, "当前使用豆瓣免密钥直连检索；配置 TMDB API Key 后可解锁双源融合与精确分集标题。")
		}
		resp.Items = doubanItems
		resp.CacheHit = doubanErr == nil && doubanHit
		return resp, nil
	}

	// Hybrid merge: cross-match TMDB and Douban items
	usedDouban := make([]bool, len(doubanItems))
	merged := make([]model.CatalogSeriesItem, 0, len(tmdbItems)+len(doubanItems))

	for _, tItem := range tmdbItems {
		matchedIdx := -1
		for j, dItem := range doubanItems {
			if !usedDouban[j] && titlesMatch(tItem, dItem) {
				matchedIdx = j
				break
			}
		}
		if matchedIdx >= 0 {
			usedDouban[matchedIdx] = true
			merged = append(merged, MergeMetadataItems(tItem, doubanItems[matchedIdx], cfg.PreferSource))
		} else {
			merged = append(merged, tItem)
		}
	}

	for j, dItem := range doubanItems {
		if !usedDouban[j] {
			merged = append(merged, dItem)
		}
	}

	if len(merged) > 24 {
		merged = merged[:24]
	}
	resp.Items = merged
	resp.CacheHit = (!runTMDB || (tmdbErr == nil && tmdbHit)) && (!runDouban || (doubanErr == nil && doubanHit))
	return resp, nil
}

func (p *Provider) Trending(ctx context.Context, cfg model.MetadataConfig, source string, mediaType string, tag string) (SearchResponse, error) {
	tmdbReady := cfg.TmdbEnabled && strings.TrimSpace(cfg.TmdbAPIKey) != ""
	doubanReady := cfg.DoubanEnabled

	src := strings.ToLower(strings.TrimSpace(source))
	if src == "" || src == "hybrid" {
		if src == "" && tmdbReady && cfg.PreferSource == model.MetadataSourceTMDB {
			src = "tmdb"
		} else if doubanReady {
			src = "douban"
		} else if tmdbReady {
			src = "tmdb"
		}
	}

	resp := SearchResponse{
		Items:          []model.CatalogSeriesItem{},
		Source:         src,
		TmdbConfigured: tmdbReady,
		DoubanEnabled:  doubanReady,
	}

	if src == "tmdb" {
		if !tmdbReady {
			resp.Warnings = append(resp.Warnings, "配置 TMDB API Key 后即可查看 TMDB 全球趋势榜单。")
			return resp, nil
		}
		items, hit, err := p.trendingTMDBWithHit(ctx, cfg, mediaType)
		if err != nil {
			resp.Warnings = append(resp.Warnings, err.Error())
			return resp, nil
		}
		resp.Items = items
		resp.CacheHit = hit
		return resp, nil
	}

	if !doubanReady {
		return resp, nil
	}
	items, hit, err := p.trendingDoubanWithHit(ctx, cfg, mediaType, tag)
	if err != nil {
		resp.Warnings = append(resp.Warnings, err.Error())
		return resp, nil
	}
	resp.Items = items
	resp.CacheHit = hit
	return resp, nil
}

// HydrateDetail enriches a candidate item with full TMDB seasons/episodes and Douban Chinese metadata/rating.
func (p *Provider) HydrateDetail(ctx context.Context, cfg model.MetadataConfig, seed model.CatalogSeriesItem) (model.CatalogSeriesItem, error) {
	item, _, err := p.hydrateDetailWithHit(ctx, cfg, seed)
	return item, err
}

func (p *Provider) hydrateDetailWithHit(ctx context.Context, cfg model.MetadataConfig, seed model.CatalogSeriesItem) (model.CatalogSeriesItem, bool, error) {
	tmdbReady := cfg.TmdbEnabled && strings.TrimSpace(cfg.TmdbAPIKey) != ""
	doubanReady := cfg.DoubanEnabled
	cleanDoubanID := strings.TrimSpace(seed.DoubanID)
	cleanImdbID := strings.TrimSpace(seed.ImdbID)

	if seed.TmdbID > 0 || cleanDoubanID != "" || cleanImdbID != "" {
		cacheKey := fmt.Sprintf(
			"hydrate:%s:%s:tmdb=%t(%s,%s):db=%t(%s,%s):mt=%s:tid=%d:did=%s:iid=%s",
			cfg.PreferSource,
			cfg.TmdbLanguage,
			tmdbReady,
			cfg.TmdbBaseURL,
			cfg.TmdbImageBaseURL,
			doubanReady,
			cfg.DoubanBaseURL,
			cfg.DoubanMobileURL,
			strings.ToLower(strings.TrimSpace(seed.MediaType)),
			seed.TmdbID,
			cleanDoubanID,
			cleanImdbID,
		)
		label := strings.TrimSpace(seed.Title)
		if label == "" {
			if seed.TmdbID > 0 {
				label = fmt.Sprintf("TMDB #%d", seed.TmdbID)
			} else if cleanDoubanID != "" {
				label = "豆瓣 #" + cleanDoubanID
			} else {
				label = "IMDb " + cleanImdbID
			}
		}
		item, hit, err := cachedFetch(ctx, p, cfg, cacheKey, dataFetchMeta{
			Category: "hydrate",
			Source:   string(cfg.PreferSource),
			Label:    label,
		}, cacheDetailTTL(cfg), p.detailFlights, func(runCtx context.Context) (model.CatalogSeriesItem, error) {
			hydrated, fetched, hErr := p.hydrateDetailUncached(runCtx, cfg, seed, tmdbReady, doubanReady)
			if hErr != nil {
				return model.CatalogSeriesItem{}, hErr
			}
			if !fetched {
				return model.CatalogSeriesItem{}, errHydrateUnfetched
			}
			return hydrated, nil
		})
		if err != nil {
			if errors.Is(err, errHydrateUnfetched) {
				return seed, false, nil
			}
			return model.CatalogSeriesItem{}, false, err
		}
		return item, hit, nil
	}

	hydrated, _, err := p.hydrateDetailUncached(ctx, cfg, seed, tmdbReady, doubanReady)
	return hydrated, false, err
}

func (p *Provider) hydrateDetailUncached(ctx context.Context, cfg model.MetadataConfig, seed model.CatalogSeriesItem, tmdbReady bool, doubanReady bool) (model.CatalogSeriesItem, bool, error) {
	var (
		doubanDetail  model.CatalogSeriesItem
		hasDouban     bool
		doubanFetched bool
		tmdbDetail    model.CatalogSeriesItem
		hasTMDB       bool
	)

	// Step 1: Hydrate Douban detail if DoubanID is present
	if seed.DoubanID != "" && doubanReady {
		if d, err := p.GetDoubanDetail(ctx, cfg, seed.DoubanID); err == nil && d.Title != "" {
			doubanDetail = d
			hasDouban = true
			doubanFetched = true
			if seed.ImdbID == "" && d.ImdbID != "" {
				seed.ImdbID = d.ImdbID
			}
			if seed.MediaType == "" {
				seed.MediaType = d.MediaType
			}
		} else {
			doubanDetail = seed
			hasDouban = true
		}
	}

	// Step 2: Resolve TmdbID if missing and TMDB is configured
	targetTmdbID := seed.TmdbID
	targetMediaType := seed.MediaType
	if targetTmdbID == 0 && tmdbReady {
		if seed.ImdbID != "" {
			if found, err := p.FindTMDBByIMDb(ctx, cfg, seed.ImdbID); err == nil && found.TmdbID > 0 {
				targetTmdbID = found.TmdbID
				if found.MediaType != "" {
					targetMediaType = found.MediaType
				}
			}
		}
		if targetTmdbID == 0 {
			lookupTitle := seed.Title
			if hasDouban && doubanDetail.Title != "" {
				lookupTitle = doubanDetail.Title
			}
			if results, err := p.SearchTMDB(ctx, cfg, lookupTitle, targetMediaType); err == nil {
				cmpBase := seed
				if hasDouban {
					cmpBase = doubanDetail
				}
				for _, cand := range results {
					if titlesMatch(cmpBase, cand) {
						targetTmdbID = cand.TmdbID
						targetMediaType = cand.MediaType
						break
					}
				}
				if targetTmdbID == 0 && len(results) > 0 && cmpBase.OriginalTitle != "" && cmpBase.OriginalTitle != lookupTitle {
					if resultsOrig, err2 := p.SearchTMDB(ctx, cfg, cmpBase.OriginalTitle, targetMediaType); err2 == nil {
						for _, cand := range resultsOrig {
							if titlesMatch(cmpBase, cand) {
								targetTmdbID = cand.TmdbID
								targetMediaType = cand.MediaType
								break
							}
						}
					}
				}
			}
		}
	}

	// Step 3: Fetch full TMDB detail (including seasons & real episode titles/airDates)
	if targetTmdbID > 0 && tmdbReady {
		if t, err := p.GetTMDBDetail(ctx, cfg, targetMediaType, targetTmdbID); err == nil && t.Title != "" {
			tmdbDetail = t
			hasTMDB = true
		}
	}

	// Step 4: If started from TMDB without DoubanID, cross-match Douban for Chinese rating & overview
	if hasTMDB && !hasDouban && doubanReady {
		q := tmdbDetail.Title
		if q == "" {
			q = tmdbDetail.OriginalTitle
		}
		if dList, err := p.SearchDouban(ctx, cfg, q, tmdbDetail.MediaType); err == nil {
			for _, cand := range dList {
				if titlesMatch(tmdbDetail, cand) {
					if fullD, err2 := p.GetDoubanDetail(ctx, cfg, cand.DoubanID); err2 == nil && fullD.Title != "" {
						doubanDetail = fullD
					} else {
						doubanDetail = cand
					}
					hasDouban = true
					doubanFetched = true
					break
				}
			}
		}
	}

	switch {
	case hasTMDB && hasDouban:
		return MergeMetadataItems(tmdbDetail, doubanDetail, cfg.PreferSource), true, nil
	case hasTMDB:
		return tmdbDetail, true, nil
	case hasDouban:
		return doubanDetail, doubanFetched, nil
	default:
		return seed, false, nil
	}
}
