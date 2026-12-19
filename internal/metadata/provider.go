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
	Items           []model.CatalogSeriesItem `json:"items"`
	Source          string                    `json:"source"`
	TmdbConfigured  bool                      `json:"tmdbConfigured"`
	DoubanEnabled   bool                      `json:"doubanEnabled"`
	OmdbConfigured  bool                      `json:"omdbConfigured,omitempty"`
	BangumiEnabled  bool                      `json:"bangumiEnabled,omitempty"`
	AniListEnabled  bool                      `json:"anilistEnabled,omitempty"`
	MangaDexEnabled bool                      `json:"mangadexEnabled,omitempty"`
	CacheHit        bool                      `json:"cacheHit,omitempty"`
	Warnings        []string                  `json:"warnings,omitempty"`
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

	// Preserve enriched movie fields from whichever item carries them
	if base.ReleaseDate == "" && doubanItem.ReleaseDate != "" {
		base.ReleaseDate = doubanItem.ReleaseDate
	}
	if base.Tagline == "" && doubanItem.Tagline != "" {
		base.Tagline = doubanItem.Tagline
	}
	if base.Certification == "" && doubanItem.Certification != "" {
		base.Certification = doubanItem.Certification
	}
	if base.CollectionName == "" && doubanItem.CollectionName != "" {
		base.CollectionName = doubanItem.CollectionName
	}
	if base.Budget == 0 && doubanItem.Budget > 0 {
		base.Budget = doubanItem.Budget
	}
	if base.Revenue == 0 && doubanItem.Revenue > 0 {
		base.Revenue = doubanItem.Revenue
	}
	if base.BoxOffice == "" && doubanItem.BoxOffice != "" {
		base.BoxOffice = doubanItem.BoxOffice
	}
	if base.Awards == "" && doubanItem.Awards != "" {
		base.Awards = doubanItem.Awards
	}
	if base.ImdbRating == 0 && doubanItem.ImdbRating > 0 {
		base.ImdbRating = doubanItem.ImdbRating
	}
	if base.RottenTomatoesRating == 0 && doubanItem.RottenTomatoesRating > 0 {
		base.RottenTomatoesRating = doubanItem.RottenTomatoesRating
	}
	if base.MetacriticScore == 0 && doubanItem.MetacriticScore > 0 {
		base.MetacriticScore = doubanItem.MetacriticScore
	}
	if len(base.Writers) == 0 && len(doubanItem.Writers) > 0 {
		base.Writers = doubanItem.Writers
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

func (p *Provider) newSearchResponse(cfg model.MetadataConfig, src string) SearchResponse {
	return SearchResponse{
		Items:           []model.CatalogSeriesItem{},
		Source:          src,
		TmdbConfigured:  cfg.TmdbEnabled && strings.TrimSpace(cfg.TmdbAPIKey) != "",
		DoubanEnabled:   cfg.DoubanEnabled,
		OmdbConfigured:  cfg.OmdbEnabled && strings.TrimSpace(cfg.OmdbAPIKey) != "",
		BangumiEnabled:  cfg.BangumiEnabled,
		AniListEnabled:  cfg.AniListEnabled,
		MangaDexEnabled: cfg.MangaDexEnabled,
	}
}

func (p *Provider) Search(ctx context.Context, cfg model.MetadataConfig, query string, source string, mediaType string) (SearchResponse, error) {
	q := strings.TrimSpace(query)
	mType := NormalizeMediaType(mediaType)
	src := strings.ToLower(strings.TrimSpace(source))

	tmdbReady := cfg.TmdbEnabled && strings.TrimSpace(cfg.TmdbAPIKey) != ""
	doubanReady := cfg.DoubanEnabled
	omdbReady := cfg.OmdbEnabled && strings.TrimSpace(cfg.OmdbAPIKey) != ""

	isMangaSource := src == "bangumi" || src == "anilist" || src == "mangadex"
	if src == "" || src == "all" {
		if mType == "manga" {
			src = string(cfg.PreferMangaSource)
		} else {
			src = string(cfg.PreferSource)
		}
		if src == "" {
			src = string(model.MetadataSourceHybrid)
		}
		isMangaSource = src == "bangumi" || src == "anilist" || src == "mangadex"
	}

	resp := p.newSearchResponse(cfg, src)
	if q == "" {
		return resp, nil
	}

	// 1. Direct ID / URL shortcuts
	if bgmID, ok := parseBangumiShortcut(q); ok && cfg.BangumiEnabled {
		item, hit1, err := p.getBangumiDetailWithHit(ctx, cfg, bgmID)
		if err != nil {
			return resp, err
		}
		hydrated, hit2, _ := p.hydrateDetailWithHit(ctx, cfg, item)
		resp.Items = []model.CatalogSeriesItem{hydrated}
		resp.CacheHit = hit1 && hit2
		return resp, nil
	}
	if alID, ok := parseAniListShortcut(q); ok && cfg.AniListEnabled {
		item, hit1, err := p.getAniListDetailWithHit(ctx, cfg, alID)
		if err != nil {
			return resp, err
		}
		hydrated, hit2, _ := p.hydrateDetailWithHit(ctx, cfg, item)
		resp.Items = []model.CatalogSeriesItem{hydrated}
		resp.CacheHit = hit1 && hit2
		return resp, nil
	}
	if mdID, ok := parseMangaDexShortcut(q); ok && cfg.MangaDexEnabled {
		item, hit1, err := p.getMangaDexDetailWithHit(ctx, cfg, mdID)
		if err != nil {
			return resp, err
		}
		hydrated, hit2, _ := p.hydrateDetailWithHit(ctx, cfg, item)
		resp.Items = []model.CatalogSeriesItem{hydrated}
		resp.CacheHit = hit1 && hit2
		return resp, nil
	}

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

	if imdbIDPattern.MatchString(q) {
		if tmdbReady {
			if item, hit1, err := p.findTMDBByIMDbWithHit(ctx, cfg, q); err == nil {
				hydrated, hit2, _ := p.hydrateDetailWithHit(ctx, cfg, item)
				resp.Items = []model.CatalogSeriesItem{hydrated}
				resp.CacheHit = hit1 && hit2
				return resp, nil
			}
		}
		if omdbReady {
			item, hit1, err := p.getOMDbDetailByIMDbWithHit(ctx, cfg, q)
			if err == nil {
				hydrated, hit2, _ := p.hydrateDetailWithHit(ctx, cfg, item)
				resp.Items = []model.CatalogSeriesItem{hydrated}
				resp.CacheHit = hit1 && hit2
				return resp, nil
			}
		}
	}

	// 2. Manga search routing
	if mType == "manga" || isMangaSource {
		return p.searchManga(ctx, cfg, q, src, resp)
	}

	// 3. Dedicated OMDb search
	if src == "omdb" {
		if !omdbReady {
			resp.Warnings = append(resp.Warnings, "尚未配置 OMDb API Key，请在「系统设置 → 影视元数据」中填入密钥并启用 OMDb。")
			return resp, nil
		}
		items, hit, err := p.searchOMDbWithHit(ctx, cfg, q, mType)
		if err != nil {
			resp.Warnings = append(resp.Warnings, "OMDb 检索异常: "+err.Error())
			return resp, nil
		}
		resp.Items = items
		resp.CacheHit = hit
		return resp, nil
	}

	// 4. Single-source or Hybrid concurrent TMDB + Douban search (with OMDb movie fallback)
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
	if !runTMDB && !runDouban && omdbReady && (mType == "movie" || mType == "all" || mType == "") {
		items, hit, err := p.searchOMDbWithHit(ctx, cfg, q, mType)
		if err != nil {
			resp.Warnings = append(resp.Warnings, "OMDb 检索异常: "+err.Error())
			return resp, nil
		}
		resp.Items = items
		resp.CacheHit = hit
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
			tmdbItems, tmdbHit, tmdbErr = p.searchTMDBWithHit(ctx, cfg, q, mType)
		}()
	}
	if runDouban {
		wg.Add(1)
		go func() {
			defer wg.Done()
			doubanItems, doubanHit, doubanErr = p.searchDoubanWithHit(ctx, cfg, q, mType)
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

func (p *Provider) searchManga(ctx context.Context, cfg model.MetadataConfig, q string, src string, resp SearchResponse) (SearchResponse, error) {
	runBGM := (src == "bangumi" || src == "hybrid") && cfg.BangumiEnabled
	runAL := (src == "anilist" || src == "hybrid") && cfg.AniListEnabled
	runMD := (src == "mangadex" || src == "hybrid") && cfg.MangaDexEnabled

	if src == "bangumi" && !cfg.BangumiEnabled {
		resp.Warnings = append(resp.Warnings, "Bangumi 漫画源当前已停用，请在「系统设置 → 影视元数据」中开启。")
		return resp, nil
	}
	if src == "anilist" && !cfg.AniListEnabled {
		resp.Warnings = append(resp.Warnings, "AniList 漫画源当前已停用，请在「系统设置 → 影视元数据」中开启。")
		return resp, nil
	}
	if src == "mangadex" && !cfg.MangaDexEnabled {
		resp.Warnings = append(resp.Warnings, "MangaDex 漫画源当前已停用，请在「系统设置 → 影视元数据」中开启。")
		return resp, nil
	}
	if !runBGM && !runAL && !runMD {
		resp.Warnings = append(resp.Warnings, "所有漫画元数据源均已停用，请在「系统设置 → 影视元数据」中启用至少一个源。")
		return resp, nil
	}

	var (
		bgmItems, alItems, mdItems []model.CatalogSeriesItem
		bgmHit, alHit, mdHit       bool
		bgmErr, alErr, mdErr       error
		wg                         sync.WaitGroup
	)
	if runBGM {
		wg.Add(1)
		go func() {
			defer wg.Done()
			bgmItems, bgmHit, bgmErr = p.searchBangumiWithHit(ctx, cfg, q)
		}()
	}
	if runAL {
		wg.Add(1)
		go func() {
			defer wg.Done()
			alItems, alHit, alErr = p.searchAniListWithHit(ctx, cfg, q)
		}()
	}
	if runMD {
		wg.Add(1)
		go func() {
			defer wg.Done()
			mdItems, mdHit, mdErr = p.searchMangaDexWithHit(ctx, cfg, q)
		}()
	}
	wg.Wait()

	if bgmErr != nil {
		resp.Warnings = append(resp.Warnings, "Bangumi 检索异常: "+bgmErr.Error())
	}
	if alErr != nil {
		resp.Warnings = append(resp.Warnings, "AniList 检索异常: "+alErr.Error())
	}
	if mdErr != nil {
		resp.Warnings = append(resp.Warnings, "MangaDex 检索异常: "+mdErr.Error())
	}

	switch src {
	case "bangumi":
		resp.Items = bgmItems
		resp.CacheHit = bgmErr == nil && bgmHit
		return resp, nil
	case "anilist":
		resp.Items = alItems
		resp.CacheHit = alErr == nil && alHit
		return resp, nil
	case "mangadex":
		resp.Items = mdItems
		resp.CacheHit = mdErr == nil && mdHit
		return resp, nil
	}

	// Hybrid merge across Bangumi, AniList, and MangaDex
	clusters := make([][]model.CatalogSeriesItem, 0, len(bgmItems)+len(alItems)+len(mdItems))
	addToClusters := func(list []model.CatalogSeriesItem) {
		for _, it := range list {
			matched := -1
			for ci := range clusters {
				for _, existing := range clusters[ci] {
					if mangaItemsMatch(existing, it) {
						matched = ci
						break
					}
				}
				if matched >= 0 {
					break
				}
			}
			if matched >= 0 {
				clusters[matched] = append(clusters[matched], it)
			} else {
				clusters = append(clusters, []model.CatalogSeriesItem{it})
			}
		}
	}
	addToClusters(bgmItems)
	addToClusters(alItems)
	addToClusters(mdItems)

	prefer := cfg.PreferMangaSource
	if prefer == "" {
		prefer = model.MetadataSourceHybrid
	}
	merged := make([]model.CatalogSeriesItem, 0, len(clusters))
	for _, cl := range clusters {
		merged = append(merged, MergeMangaItems(cl, prefer))
		if len(merged) >= 24 {
			break
		}
	}
	resp.Items = merged
	resp.CacheHit = (!runBGM || (bgmErr == nil && bgmHit)) &&
		(!runAL || (alErr == nil && alHit)) &&
		(!runMD || (mdErr == nil && mdHit))
	return resp, nil
}

func (p *Provider) Trending(ctx context.Context, cfg model.MetadataConfig, source string, mediaType string, tag string) (SearchResponse, error) {
	tmdbReady := cfg.TmdbEnabled && strings.TrimSpace(cfg.TmdbAPIKey) != ""
	doubanReady := cfg.DoubanEnabled
	mType := NormalizeMediaType(mediaType)
	src := strings.ToLower(strings.TrimSpace(source))

	if mType == "manga" || src == "bangumi" || src == "anilist" || src == "mangadex" {
		if src == "" || src == "hybrid" {
			switch {
			case cfg.PreferMangaSource == model.MetadataSourceAniList && cfg.AniListEnabled:
				src = "anilist"
			case cfg.PreferMangaSource == model.MetadataSourceMangaDex && cfg.MangaDexEnabled:
				src = "mangadex"
			case cfg.BangumiEnabled:
				src = "bangumi"
			case cfg.AniListEnabled:
				src = "anilist"
			case cfg.MangaDexEnabled:
				src = "mangadex"
			}
		}
		resp := p.newSearchResponse(cfg, src)
		var (
			items []model.CatalogSeriesItem
			hit   bool
			err   error
		)
		switch src {
		case "anilist":
			if !cfg.AniListEnabled {
				return resp, nil
			}
			items, hit, err = p.trendingAniListWithHit(ctx, cfg, tag)
		case "mangadex":
			if !cfg.MangaDexEnabled {
				return resp, nil
			}
			items, hit, err = p.trendingMangaDexWithHit(ctx, cfg, tag)
		default:
			if !cfg.BangumiEnabled {
				return resp, nil
			}
			items, hit, err = p.trendingBangumiWithHit(ctx, cfg, tag)
		}
		if err != nil {
			resp.Warnings = append(resp.Warnings, err.Error())
			return resp, nil
		}
		resp.Items = items
		resp.CacheHit = hit
		return resp, nil
	}

	if src == "" || src == "hybrid" {
		if src == "" && tmdbReady && cfg.PreferSource == model.MetadataSourceTMDB {
			src = "tmdb"
		} else if doubanReady {
			src = "douban"
		} else if tmdbReady {
			src = "tmdb"
		}
	}

	resp := p.newSearchResponse(cfg, src)

	if src == "tmdb" {
		if !tmdbReady {
			resp.Warnings = append(resp.Warnings, "配置 TMDB API Key 后即可查看 TMDB 全球趋势榜单。")
			return resp, nil
		}
		items, hit, err := p.trendingTMDBWithHit(ctx, cfg, mType)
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
	items, hit, err := p.trendingDoubanWithHit(ctx, cfg, mType, tag)
	if err != nil {
		resp.Warnings = append(resp.Warnings, err.Error())
		return resp, nil
	}
	resp.Items = items
	resp.CacheHit = hit
	return resp, nil
}

// HydrateDetail enriches a candidate item with full TMDB seasons/episodes, Douban Chinese metadata, OMDb movie ratings,
// or fused Bangumi/AniList/MangaDex manga metadata.
func (p *Provider) HydrateDetail(ctx context.Context, cfg model.MetadataConfig, seed model.CatalogSeriesItem) (model.CatalogSeriesItem, error) {
	item, _, err := p.hydrateDetailWithHit(ctx, cfg, seed)
	return item, err
}

func isMangaSeed(seed model.CatalogSeriesItem) bool {
	return NormalizeMediaType(seed.MediaType) == "manga" ||
		seed.SeriesType == model.SeriesManga ||
		seed.BangumiID > 0 ||
		seed.AniListID > 0 ||
		strings.TrimSpace(seed.MangaDexID) != ""
}

func (p *Provider) hydrateDetailWithHit(ctx context.Context, cfg model.MetadataConfig, seed model.CatalogSeriesItem) (model.CatalogSeriesItem, bool, error) {
	tmdbReady := cfg.TmdbEnabled && strings.TrimSpace(cfg.TmdbAPIKey) != ""
	doubanReady := cfg.DoubanEnabled
	omdbReady := cfg.OmdbEnabled && strings.TrimSpace(cfg.OmdbAPIKey) != ""
	cleanDoubanID := strings.TrimSpace(seed.DoubanID)
	cleanImdbID := strings.TrimSpace(seed.ImdbID)
	cleanMDID := strings.TrimSpace(seed.MangaDexID)
	manga := isMangaSeed(seed)

	hasExternalID := seed.TmdbID > 0 || cleanDoubanID != "" || cleanImdbID != "" ||
		seed.BangumiID > 0 || seed.AniListID > 0 || cleanMDID != ""

	if hasExternalID {
		cacheKey := fmt.Sprintf(
			"hydrate:%s:%s:%s:tmdb=%t(%s,%s):db=%t(%s,%s):omdb=%t(%s):bgm=%t(%s):al=%t(%s):md=%t(%s,%s):mt=%s:tid=%d:did=%s:iid=%s:bid=%d:aid=%d:mid=%s",
			cfg.PreferSource,
			cfg.PreferMangaSource,
			cfg.TmdbLanguage,
			tmdbReady,
			cfg.TmdbBaseURL,
			cfg.TmdbImageBaseURL,
			doubanReady,
			cfg.DoubanBaseURL,
			cfg.DoubanMobileURL,
			omdbReady,
			cfg.OmdbBaseURL,
			cfg.BangumiEnabled,
			cfg.BangumiBaseURL,
			cfg.AniListEnabled,
			cfg.AniListBaseURL,
			cfg.MangaDexEnabled,
			cfg.MangaDexBaseURL,
			cfg.MangaDexCoverBaseURL,
			NormalizeMediaType(seed.MediaType),
			seed.TmdbID,
			cleanDoubanID,
			cleanImdbID,
			seed.BangumiID,
			seed.AniListID,
			cleanMDID,
		)
		label := strings.TrimSpace(seed.Title)
		if label == "" {
			switch {
			case seed.BangumiID > 0:
				label = fmt.Sprintf("Bangumi #%d", seed.BangumiID)
			case seed.AniListID > 0:
				label = fmt.Sprintf("AniList #%d", seed.AniListID)
			case cleanMDID != "":
				label = "MangaDex #" + cleanMDID
			case seed.TmdbID > 0:
				label = fmt.Sprintf("TMDB #%d", seed.TmdbID)
			case cleanDoubanID != "":
				label = "豆瓣 #" + cleanDoubanID
			default:
				label = "IMDb " + cleanImdbID
			}
		}
		metaSource := string(cfg.PreferSource)
		if manga {
			metaSource = string(cfg.PreferMangaSource)
			if metaSource == "" {
				metaSource = string(model.MetadataSourceHybrid)
			}
		}
		item, hit, err := cachedFetch(ctx, p, cfg, cacheKey, dataFetchMeta{
			Category: "hydrate",
			Source:   metaSource,
			Label:    label,
		}, cacheDetailTTL(cfg), p.detailFlights, func(runCtx context.Context) (model.CatalogSeriesItem, error) {
			var (
				hydrated model.CatalogSeriesItem
				fetched  bool
				hErr     error
			)
			if manga {
				hydrated, fetched, hErr = p.hydrateMangaDetailUncached(runCtx, cfg, seed)
			} else {
				hydrated, fetched, hErr = p.hydrateDetailUncached(runCtx, cfg, seed, tmdbReady, doubanReady, omdbReady)
			}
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

	if manga {
		hydrated, _, err := p.hydrateMangaDetailUncached(ctx, cfg, seed)
		return hydrated, false, err
	}
	hydrated, _, err := p.hydrateDetailUncached(ctx, cfg, seed, tmdbReady, doubanReady, omdbReady)
	return hydrated, false, err
}

func (p *Provider) hydrateMangaDetailUncached(ctx context.Context, cfg model.MetadataConfig, seed model.CatalogSeriesItem) (model.CatalogSeriesItem, bool, error) {
	var collected []model.CatalogSeriesItem
	var hasBGM, hasAL, hasMD bool

	// Step 1: Fetch any direct IDs present on seed
	if seed.BangumiID > 0 && cfg.BangumiEnabled {
		if b, err := p.GetBangumiDetail(ctx, cfg, seed.BangumiID); err == nil && b.Title != "" {
			collected = append(collected, b)
			hasBGM = true
		}
	}
	if seed.AniListID > 0 && cfg.AniListEnabled {
		if a, err := p.GetAniListDetail(ctx, cfg, seed.AniListID); err == nil && a.Title != "" {
			collected = append(collected, a)
			hasAL = true
		}
	}
	if strings.TrimSpace(seed.MangaDexID) != "" && cfg.MangaDexEnabled {
		if m, err := p.GetMangaDexDetail(ctx, cfg, seed.MangaDexID); err == nil && m.Title != "" {
			collected = append(collected, m)
			hasMD = true
			if seed.AniListID == 0 && m.AniListID > 0 {
				seed.AniListID = m.AniListID
				if cfg.AniListEnabled && !hasAL {
					if a, err2 := p.GetAniListDetail(ctx, cfg, m.AniListID); err2 == nil && a.Title != "" {
						collected = append(collected, a)
						hasAL = true
					}
				}
			}
		}
	}

	// Build reference item for cross-source matching
	var ref model.CatalogSeriesItem
	if len(collected) > 0 {
		ref = collected[0]
	} else {
		ref = seed
	}
	lookupQueries := func() []string {
		seen := map[string]bool{}
		var qs []string
		for _, q := range []string{ref.Title, ref.OriginalTitle, seed.Title, seed.OriginalTitle} {
			clean := strings.TrimSpace(q)
			if clean == "" {
				continue
			}
			k := strings.ToLower(clean)
			if !seen[k] {
				seen[k] = true
				qs = append(qs, clean)
			}
		}
		return qs
	}()

	// Step 2: Cross-match missing manga providers when we have a reference title
	if len(collected) > 0 && len(lookupQueries) > 0 {
		if !hasBGM && cfg.BangumiEnabled {
			for _, q := range lookupQueries {
				if list, err := p.SearchBangumi(ctx, cfg, q); err == nil {
					matched := false
					for _, cand := range list {
						if mangaItemsMatch(ref, cand) {
							if full, err2 := p.GetBangumiDetail(ctx, cfg, cand.BangumiID); err2 == nil && full.Title != "" {
								collected = append(collected, full)
							} else {
								collected = append(collected, cand)
							}
							hasBGM = true
							matched = true
							break
						}
					}
					if matched {
						break
					}
				}
			}
		}
		if !hasAL && cfg.AniListEnabled {
			for _, q := range lookupQueries {
				if list, err := p.SearchAniList(ctx, cfg, q); err == nil {
					matched := false
					for _, cand := range list {
						if mangaItemsMatch(ref, cand) {
							if full, err2 := p.GetAniListDetail(ctx, cfg, cand.AniListID); err2 == nil && full.Title != "" {
								collected = append(collected, full)
							} else {
								collected = append(collected, cand)
							}
							hasAL = true
							matched = true
							break
						}
					}
					if matched {
						break
					}
				}
			}
		}
		if !hasMD && cfg.MangaDexEnabled {
			for _, q := range lookupQueries {
				if list, err := p.SearchMangaDex(ctx, cfg, q); err == nil {
					matched := false
					for _, cand := range list {
						if mangaItemsMatch(ref, cand) {
							if full, err2 := p.GetMangaDexDetail(ctx, cfg, cand.MangaDexID); err2 == nil && full.Title != "" {
								collected = append(collected, full)
							} else {
								collected = append(collected, cand)
							}
							hasMD = true
							matched = true
							break
						}
					}
					if matched {
						break
					}
				}
			}
		}
	}

	if len(collected) == 0 {
		return seed, false, nil
	}
	prefer := cfg.PreferMangaSource
	if prefer == "" {
		prefer = model.MetadataSourceHybrid
	}
	return MergeMangaItems(collected, prefer), true, nil
}

func (p *Provider) hydrateDetailUncached(ctx context.Context, cfg model.MetadataConfig, seed model.CatalogSeriesItem, tmdbReady bool, doubanReady bool, omdbReady bool) (model.CatalogSeriesItem, bool, error) {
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
	targetMediaType := NormalizeMediaType(seed.MediaType)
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

	// Step 3: Fetch full TMDB detail (including seasons & real episode titles/airDates or rich movie info)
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

	var result model.CatalogSeriesItem
	var fetched bool
	switch {
	case hasTMDB && hasDouban:
		result = MergeMetadataItems(tmdbDetail, doubanDetail, cfg.PreferSource)
		fetched = true
	case hasTMDB:
		result = tmdbDetail
		fetched = true
	case hasDouban:
		result = doubanDetail
		fetched = doubanFetched
	default:
		result = seed
		fetched = false
	}

	// Step 5: Enrich movies (or IMDb-linked entries) with OMDb ratings, certification, box office, awards & writers
	if omdbReady {
		targetIMDb := strings.TrimSpace(result.ImdbID)
		if targetIMDb == "" {
			targetIMDb = strings.TrimSpace(seed.ImdbID)
		}
		var (
			omdbItem model.CatalogSeriesItem
			omdbErr  error
			tried    bool
		)
		if targetIMDb != "" {
			tried = true
			omdbItem, omdbErr = p.GetOMDbDetailByIMDb(ctx, cfg, targetIMDb)
		} else if NormalizeMediaType(result.MediaType) == "movie" || NormalizeMediaType(seed.MediaType) == "movie" {
			lookupTitle := strings.TrimSpace(result.OriginalTitle)
			if lookupTitle == "" || containsCJK(lookupTitle) {
				if strings.TrimSpace(result.Title) != "" && !containsCJK(result.Title) {
					lookupTitle = strings.TrimSpace(result.Title)
				}
			}
			if lookupTitle == "" {
				lookupTitle = strings.TrimSpace(result.Title)
			}
			if lookupTitle != "" {
				tried = true
				omdbItem, omdbErr = p.GetOMDbDetailByTitle(ctx, cfg, lookupTitle, result.Year)
			}
		}
		if tried && omdbErr == nil && omdbItem.Title != "" {
			if !fetched {
				result = omdbItem
			} else {
				result = MergeOMDbMetadata(result, omdbItem)
			}
			fetched = true
		}
	}

	return result, fetched, nil
}
