package metadata

import (
	"fmt"
	"strings"
	"time"

	"jumai/internal/model"
)

// NormalizeMediaType normalizes media type aliases ("comic" -> "manga").
func NormalizeMediaType(mt string) string {
	switch strings.ToLower(strings.TrimSpace(mt)) {
	case "movie":
		return "movie"
	case "tv", "series":
		return "tv"
	case "manga", "comic", "comics":
		return "manga"
	case "all":
		return "all"
	default:
		return strings.ToLower(strings.TrimSpace(mt))
	}
}

func buildMangaFallbackSeasons(title string, volumesCount, chaptersCount int, releaseDate string, status model.SeriesStatus) []model.Season {
	today := time.Now().Format("2006-01-02")
	epStatus := model.EpisodeMissing
	if status == model.SeriesUpcoming || (releaseDate != "" && releaseDate > today) {
		epStatus = model.EpisodeUpcoming
	}

	const maxSlots = 100
	if volumesCount > 0 {
		count := minIntLocal(volumesCount, maxSlots)
		eps := make([]model.Episode, 0, count)
		for v := 1; v <= count; v++ {
			eps = append(eps, model.Episode{
				SeasonNumber:  1,
				EpisodeNumber: v,
				Title:         fmt.Sprintf("第 %d 卷", v),
				AirDate:       releaseDate,
				Monitored:     true,
				Status:        epStatus,
			})
		}
		return []model.Season{
			{
				SeasonNumber: 1,
				Title:        "单行本",
				AirDate:      releaseDate,
				Monitored:    true,
				Episodes:     eps,
			},
		}
	}

	count := chaptersCount
	if count <= 0 {
		count = 1
	}
	if count > maxSlots {
		count = maxSlots
	}
	eps := make([]model.Episode, 0, count)
	for c := 1; c <= count; c++ {
		epTitle := fmt.Sprintf("第 %d 话", c)
		if count == 1 && title != "" {
			epTitle = title + " (单行本/第 1 话)"
		}
		eps = append(eps, model.Episode{
			SeasonNumber:  1,
			EpisodeNumber: c,
			Title:         epTitle,
			AirDate:       releaseDate,
			Monitored:     true,
			Status:        epStatus,
		})
	}
	return []model.Season{
		{
			SeasonNumber: 1,
			Title:        "连载章节",
			AirDate:      releaseDate,
			Monitored:    true,
			Episodes:     eps,
		},
	}
}

func mangaItemsMatch(a, b model.CatalogSeriesItem) bool {
	if a.BangumiID > 0 && b.BangumiID > 0 && a.BangumiID == b.BangumiID {
		return true
	}
	if a.AniListID > 0 && b.AniListID > 0 && a.AniListID == b.AniListID {
		return true
	}
	if a.MangaDexID != "" && b.MangaDexID != "" && strings.EqualFold(a.MangaDexID, b.MangaDexID) {
		return true
	}
	if a.MalID > 0 && b.MalID > 0 && a.MalID == b.MalID {
		return true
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

// MergeMangaItems fuses one or more Bangumi/AniList/MangaDex items into a single enriched manga item.
func MergeMangaItems(items []model.CatalogSeriesItem, preferSource model.MetadataSource) model.CatalogSeriesItem {
	if len(items) == 0 {
		return model.CatalogSeriesItem{}
	}
	if len(items) == 1 {
		return items[0]
	}

	var bgm, al, md *model.CatalogSeriesItem
	for i := range items {
		it := &items[i]
		switch {
		case it.Source == model.MetadataSourceBangumi || (bgm == nil && it.BangumiID > 0 && it.Source != model.MetadataSourceAniList && it.Source != model.MetadataSourceMangaDex):
			bgm = it
		case it.Source == model.MetadataSourceAniList || (al == nil && it.AniListID > 0 && it.Source != model.MetadataSourceMangaDex):
			al = it
		case it.Source == model.MetadataSourceMangaDex || (md == nil && it.MangaDexID != ""):
			md = it
		}
	}

	// Choose base according to preferSource, defaulting to Bangumi > AniList > MangaDex
	var base model.CatalogSeriesItem
	switch preferSource {
	case model.MetadataSourceAniList:
		if al != nil {
			base = *al
		} else if bgm != nil {
			base = *bgm
		} else {
			base = items[0]
		}
	case model.MetadataSourceMangaDex:
		if md != nil {
			base = *md
		} else if bgm != nil {
			base = *bgm
		} else {
			base = items[0]
		}
	default:
		if bgm != nil {
			base = *bgm
		} else if al != nil {
			base = *al
		} else if md != nil {
			base = *md
		} else {
			base = items[0]
		}
	}

	base.MediaType = "manga"
	base.SeriesType = model.SeriesManga
	if len(items) > 1 {
		base.Source = model.MetadataSourceHybrid
	}

	for _, it := range items {
		if base.BangumiID == 0 && it.BangumiID > 0 {
			base.BangumiID = it.BangumiID
		}
		if base.AniListID == 0 && it.AniListID > 0 {
			base.AniListID = it.AniListID
		}
		if base.MangaDexID == "" && it.MangaDexID != "" {
			base.MangaDexID = it.MangaDexID
		}
		if base.MalID == 0 && it.MalID > 0 {
			base.MalID = it.MalID
		}
		if it.BangumiRating > 0 {
			base.BangumiRating = it.BangumiRating
		}
		if it.AniListRating > 0 {
			base.AniListRating = it.AniListRating
		}
		if (!containsCJK(base.Title) || it.Source == model.MetadataSourceBangumi) && containsCJK(it.Title) && (preferSource == model.MetadataSourceHybrid || preferSource == model.MetadataSourceBangumi || !containsCJK(base.Title)) {
			base.Title = it.Title
		}
		if (base.OriginalTitle == "" || base.OriginalTitle == base.Title) && it.OriginalTitle != "" && it.OriginalTitle != base.Title {
			base.OriginalTitle = it.OriginalTitle
		}
		if (!containsCJK(base.Overview) || strings.TrimSpace(base.Overview) == "") && strings.TrimSpace(it.Overview) != "" && (containsCJK(it.Overview) || strings.TrimSpace(base.Overview) == "") {
			base.Overview = it.Overview
		}
		if base.PosterURL == "" && it.PosterURL != "" {
			base.PosterURL = it.PosterURL
		} else if it.Source == preferSource && it.PosterURL != "" {
			base.PosterURL = it.PosterURL
		}
		if base.BackdropURL == "" && it.BackdropURL != "" {
			base.BackdropURL = it.BackdropURL
		}
		if len(base.Authors) == 0 && len(it.Authors) > 0 {
			base.Authors = it.Authors
		}
		if base.Publisher == "" && it.Publisher != "" {
			base.Publisher = it.Publisher
		}
		if base.Demographic == "" && it.Demographic != "" {
			base.Demographic = it.Demographic
		}
		if base.ISBN == "" && it.ISBN != "" {
			base.ISBN = it.ISBN
		}
		if it.VolumesCount > base.VolumesCount {
			base.VolumesCount = it.VolumesCount
		}
		if it.ChaptersCount > base.ChaptersCount {
			base.ChaptersCount = it.ChaptersCount
		}
		if base.ReleaseDate == "" && it.ReleaseDate != "" {
			base.ReleaseDate = it.ReleaseDate
		}
		if base.Year == 0 && it.Year > 0 {
			base.Year = it.Year
		}
		if base.OriginCountry == "" && it.OriginCountry != "" {
			base.OriginCountry = it.OriginCountry
		}
		if len(base.Genres) <= 1 && len(it.Genres) > len(base.Genres) {
			base.Genres = it.Genres
		}
		if it.Status == model.SeriesEnded && base.Status != model.SeriesEnded {
			base.Status = model.SeriesEnded
		}
		// Prefer MangaDex real chapter aggregate seasons over fallback volume lists
		if len(it.Seasons) > 0 && (len(base.Seasons) == 0 || it.Source == model.MetadataSourceMangaDex) {
			base.Seasons = it.Seasons
			base.SeasonsCount = len(it.Seasons)
		}
	}

	if base.BangumiRating > 0 && (base.Rating == 0 || preferSource == model.MetadataSourceBangumi || preferSource == model.MetadataSourceHybrid) {
		base.Rating = base.BangumiRating
	} else if base.AniListRating > 0 && base.Rating == 0 {
		base.Rating = base.AniListRating
	}
	if base.Publisher != "" && (base.Network == "" || strings.HasPrefix(base.Network, "Bangumi") || base.Network == "AniList 漫画" || base.Network == "MangaDex") {
		base.Network = base.Publisher
	}
	if len(base.Seasons) == 0 {
		base.Seasons = buildMangaFallbackSeasons(base.Title, base.VolumesCount, base.ChaptersCount, base.ReleaseDate, base.Status)
		if len(base.Seasons) > 0 {
			base.SeasonsCount = len(base.Seasons)
		}
	}
	if base.BangumiID > 0 || base.AniListID > 0 || base.MangaDexID != "" {
		parts := []string{"hybrid"}
		if base.BangumiID > 0 {
			parts = append(parts, fmt.Sprintf("bgm%d", base.BangumiID))
		}
		if base.AniListID > 0 {
			parts = append(parts, fmt.Sprintf("al%d", base.AniListID))
		}
		if base.MangaDexID != "" {
			short := base.MangaDexID
			if len(short) > 8 {
				short = short[:8]
			}
			parts = append(parts, "md"+short)
		}
		base.CatalogID = strings.Join(parts, "-")
	}
	return base
}
