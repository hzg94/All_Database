package indexer

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"jumai/internal/model"
)

var (
	sizeTokenRegex   = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*(tib|tb|gib|gb|mib|mb|kib|kb)\b`)
	btihRegex        = regexp.MustCompile(`(?i)xt=urn:btih:([a-zA-Z0-9]{32,40})`)
	trailingHashRe   = regexp.MustCompile(`\[[0-9A-Fa-f]{6,10}\]$`)
	wordSplitRe      = regexp.MustCompile(`[^\p{L}\p{N}]+`)
	openTrackersList = []string{
		"udp://tracker.opentrackr.org:1337/announce",
		"udp://open.stealth.si:80/announce",
		"udp://tracker.torrent.eu.org:451/announce",
		"udp://exodus.desync.com:6969/announce",
	}
)

// ParseQuality extracts the video quality tier from a real torrent/NZB release title.
func ParseQuality(title string) model.QualityTier {
	lower := strings.ToLower(title)

	isRemux := strings.Contains(lower, "remux")
	isBluray := strings.Contains(lower, "bluray") ||
		strings.Contains(lower, "blu-ray") ||
		strings.Contains(lower, "bdrip") ||
		strings.Contains(lower, "bdmv") ||
		strings.Contains(lower, "[bd]") ||
		strings.Contains(lower, "[bd ") ||
		strings.Contains(lower, " bd ") ||
		strings.Contains(lower, "(bd ") ||
		strings.Contains(lower, "(bd)")

	is2160 := strings.Contains(lower, "2160p") ||
		strings.Contains(lower, "3840x2160") ||
		strings.Contains(lower, " 4k ") ||
		strings.Contains(lower, "[4k]") ||
		strings.Contains(lower, ".4k.") ||
		strings.Contains(lower, "uhd")

	is1080 := strings.Contains(lower, "1080p") ||
		strings.Contains(lower, "1080i") ||
		strings.Contains(lower, "1920x1080") ||
		strings.Contains(lower, "fhd")

	is720 := strings.Contains(lower, "720p") ||
		strings.Contains(lower, "1280x720")

	switch {
	case is2160 && isRemux:
		return model.QualityRemux2160p
	case is2160:
		return model.QualityWEBDL2160p
	case is1080 && (isBluray || isRemux):
		return model.QualityBluray1080p
	case is1080:
		return model.QualityWEBDL1080p
	case is720 && isBluray:
		return model.QualityBluray720p
	case is720:
		return model.QualityWEBDL720p
	default:
		return model.QualitySDTV
	}
}

// ParseLanguage detects subtitle and audio language hints from a real release title.
func ParseLanguage(title string) string {
	lower := strings.ToLower(title)
	hasCHS := strings.Contains(lower, "chs") ||
		strings.Contains(lower, "简体") ||
		strings.Contains(lower, "简中") ||
		strings.Contains(lower, "简日") ||
		strings.Contains(lower, "[gb]") ||
		strings.Contains(lower, "_gb")
	hasCHT := strings.Contains(lower, "cht") ||
		strings.Contains(lower, "繁体") ||
		strings.Contains(lower, "繁中") ||
		strings.Contains(lower, "繁日") ||
		strings.Contains(lower, "big5")

	switch {
	case strings.Contains(lower, "简繁") || (hasCHS && hasCHT):
		return "简繁双语"
	case hasCHS:
		return "简中字幕"
	case hasCHT:
		return "繁中字幕"
	case strings.Contains(lower, "multi") ||
		strings.Contains(lower, "dual") ||
		strings.Contains(lower, "subsplease") ||
		strings.Contains(lower, "erai-raws"):
		return "多语字幕"
	case strings.Contains(lower, "chinese") || strings.Contains(lower, "中字") || strings.Contains(lower, "中英"):
		return "中文字幕"
	case strings.Contains(lower, "jpn") || strings.Contains(lower, "jap") || strings.Contains(lower, "-raws") || strings.Contains(lower, " raw "):
		return "日语原音"
	default:
		return "原音"
	}
}

// ExtractReleaseGroup parses the release group or fansub tag from a real release title.
func ExtractReleaseGroup(releaseTitle string) string {
	clean := strings.TrimSpace(releaseTitle)
	for _, ext := range []string{".mkv", ".mp4", ".avi", ".ts", ".torrent", ".nzb"} {
		if strings.HasSuffix(strings.ToLower(clean), ext) {
			clean = strings.TrimSpace(clean[:len(clean)-len(ext)])
		}
	}
	clean = strings.TrimSpace(trailingHashRe.ReplaceAllString(clean, ""))

	if strings.HasPrefix(clean, "[") {
		if idx := strings.Index(clean, "]"); idx > 1 && idx <= 40 {
			grp := strings.TrimSpace(clean[1:idx])
			if grp != "" {
				return grp
			}
		}
	}
	if strings.HasPrefix(clean, "【") {
		if idx := strings.Index(clean, "】"); idx > len("【") && idx <= 48 {
			grp := strings.TrimSpace(clean[len("【"):idx])
			if grp != "" {
				return grp
			}
		}
	}

	// Strip trailing bracket suffixes like [rartv] or [eztv.re] before checking -GROUP
	for strings.HasSuffix(clean, "]") || strings.HasSuffix(clean, ")") {
		if strings.HasSuffix(clean, "]") {
			if idx := strings.LastIndex(clean, "["); idx > 0 {
				tag := strings.ToLower(clean[idx+1 : len(clean)-1])
				if strings.Contains(tag, "eztv") || strings.Contains(tag, "rartv") || strings.Contains(tag, "tgx") || len(tag) <= 12 {
					clean = strings.TrimSpace(clean[:idx])
					continue
				}
			}
		}
		if strings.HasSuffix(clean, ")") {
			if idx := strings.LastIndex(clean, "("); idx > 0 && len(clean)-idx <= 14 {
				clean = strings.TrimSpace(clean[:idx])
				continue
			}
		}
		break
	}

	if idx := strings.LastIndex(clean, "-"); idx != -1 && idx < len(clean)-1 {
		grp := strings.TrimSpace(clean[idx+1:])
		if spaceIdx := strings.IndexAny(grp, " []()"); spaceIdx > 0 {
			grp = strings.TrimSpace(grp[:spaceIdx])
		}
		if len(grp) >= 2 && len(grp) <= 24 && !isPureDigits(grp) {
			return grp
		}
	}
	return "WEB"
}

func isPureDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// BytesToGB converts byte count to rounded GB (base 1024 GiB).
func BytesToGB(b int64) float64 {
	if b <= 0 {
		return 0
	}
	gb := float64(b) / (1024 * 1024 * 1024)
	return math.Round(gb*100) / 100
}

// ParseSizeGB parses either raw byte counts ("1460985071") or human size strings ("1.4 GiB", "[418.5 MB]").
func ParseSizeGB(raw string) float64 {
	clean := strings.TrimSpace(strings.ReplaceAll(raw, ",", ""))
	if clean == "" {
		return 0
	}
	if n, err := strconv.ParseInt(clean, 10, 64); err == nil && n > 0 {
		// Values > 10,000 are bytes
		if n > 10000 {
			return BytesToGB(n)
		}
		return float64(n)
	}
	m := sizeTokenRegex.FindStringSubmatch(clean)
	if len(m) == 3 {
		val, err := strconv.ParseFloat(m[1], 64)
		if err != nil || val <= 0 {
			return 0
		}
		unit := strings.ToLower(m[2])
		var gb float64
		switch unit {
		case "tib", "tb":
			gb = val * 1024
		case "gib", "gb":
			gb = val
		case "mib", "mb":
			gb = val / 1024
		case "kib", "kb":
			gb = val / (1024 * 1024)
		}
		if gb > 0 && gb < 0.01 {
			return 0.01
		}
		return math.Round(gb*100) / 100
	}
	return 0
}

// ParsePubDate parses common RSS / Atom / ISO / Unix timestamp formats.
func ParsePubDate(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	if unixSec, err := strconv.ParseInt(s, 10, 64); err == nil && unixSec > 946684800 {
		return time.Unix(unixSec, 0), true
	}
	layouts := []string{
		time.RFC1123Z,
		time.RFC1123,
		time.RFC3339Nano,
		time.RFC3339,
		time.RFC822Z,
		time.RFC822,
		"Mon, 2 Jan 2006 15:04:05 -0700",
		"Mon, 2 Jan 2006 15:04:05 MST",
		"2006-01-02T15:04:05.999999999",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05 -0700",
		"2006-01-02 15:04:05",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// ExtractInfoHashFromMagnet pulls the 32/40-char BTIH hash out of a magnet URI.
func ExtractInfoHashFromMagnet(magnet string) string {
	m := btihRegex.FindStringSubmatch(magnet)
	if len(m) == 2 {
		return strings.ToLower(m[1])
	}
	return ""
}

// BuildMagnetURI constructs a standard BitTorrent magnet link from an infoHash and display title.
func BuildMagnetURI(infoHash, title string) string {
	h := strings.TrimSpace(infoHash)
	if h == "" || h == "0000000000000000000000000000000000000000" {
		return ""
	}
	var b strings.Builder
	b.WriteString("magnet:?xt=urn:btih:")
	b.WriteString(strings.ToLower(h))
	if strings.TrimSpace(title) != "" {
		b.WriteString("&dn=")
		b.WriteString(url.QueryEscape(strings.TrimSpace(title)))
	}
	for _, tr := range openTrackersList {
		b.WriteString("&tr=")
		b.WriteString(url.QueryEscape(tr))
	}
	return b.String()
}

func containsCJK(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

var releaseYearTokenRe = regexp.MustCompile(`\b(19\d{2}|20\d{2})\b`)

// BuildEpisodeQuery constructs the primary search string for a given series/movie, episode, and indexer locale preference.
func BuildEpisodeQuery(series model.Series, ep model.Episode, preferCJK bool) string {
	baseTitle := strings.TrimSpace(series.OriginalTitle)
	if preferCJK && strings.TrimSpace(series.Title) != "" {
		baseTitle = strings.TrimSpace(series.Title)
	} else if baseTitle == "" {
		baseTitle = strings.TrimSpace(series.Title)
	}

	if strings.EqualFold(strings.TrimSpace(series.MediaType), "movie") {
		if series.Year > 0 {
			return fmt.Sprintf("%s %d", baseTitle, series.Year)
		}
		return baseTitle
	}

	switch series.SeriesType {
	case model.SeriesAnime:
		if preferCJK {
			return fmt.Sprintf("%s %02d", baseTitle, ep.EpisodeNumber)
		}
		if ep.SeasonNumber > 1 {
			return fmt.Sprintf("%s S%02dE%02d", baseTitle, ep.SeasonNumber, ep.EpisodeNumber)
		}
		return fmt.Sprintf("%s %02d", baseTitle, ep.EpisodeNumber)
	case model.SeriesDaily:
		if ep.AirDate != "" {
			return fmt.Sprintf("%s %s", baseTitle, strings.ReplaceAll(ep.AirDate, "-", " "))
		}
		return fmt.Sprintf("%s S%02dE%02d", baseTitle, ep.SeasonNumber, ep.EpisodeNumber)
	default:
		return fmt.Sprintf("%s S%02dE%02d", baseTitle, ep.SeasonNumber, ep.EpisodeNumber)
	}
}

// MatchesEpisode checks whether a real release title plausibly corresponds to the target series/movie & episode.
func MatchesEpisode(releaseTitle string, series model.Series, ep model.Episode) bool {
	lower := strings.ToLower(releaseTitle)

	// 1. Check series/movie title token overlap (either OriginalTitle or Title)
	if !matchesAnySeriesTitle(lower, series.OriginalTitle, series.Title) {
		return false
	}

	// Movie entries are stored as 1-season 1-episode items; match by title (+ optional year within ±1)
	if strings.EqualFold(strings.TrimSpace(series.MediaType), "movie") {
		if series.Year > 0 {
			matches := releaseYearTokenRe.FindAllString(lower, -1)
			if len(matches) > 0 {
				yearMatched := false
				for _, ym := range matches {
					if y, err := strconv.Atoi(ym); err == nil {
						diff := y - series.Year
						if diff >= -1 && diff <= 1 {
							yearMatched = true
							break
						}
					}
				}
				if !yearMatched {
					return false
				}
			}
		}
		return true
	}

	// 2. Check episode number pattern
	sCode := fmt.Sprintf("s%02de%02d", ep.SeasonNumber, ep.EpisodeNumber)
	xCode := fmt.Sprintf("%dx%02d", ep.SeasonNumber, ep.EpisodeNumber)
	if strings.Contains(lower, sCode) || strings.Contains(lower, xCode) {
		return true
	}

	if series.SeriesType == model.SeriesDaily && ep.AirDate != "" {
		dotDate := strings.ReplaceAll(ep.AirDate, "-", ".")
		spaceDate := strings.ReplaceAll(ep.AirDate, "-", " ")
		if strings.Contains(lower, ep.AirDate) || strings.Contains(lower, dotDate) || strings.Contains(lower, spaceDate) {
			return true
		}
	}

	if series.SeriesType == model.SeriesAnime {
		ep2 := fmt.Sprintf("%02d", ep.EpisodeNumber)
		animePatterns := []string{
			fmt.Sprintf("- %s ", ep2),
			fmt.Sprintf("- %s[", ep2),
			fmt.Sprintf("- %s(", ep2),
			fmt.Sprintf("-%s[", ep2),
			fmt.Sprintf("[%s]", ep2),
			fmt.Sprintf(" %s [", ep2),
			fmt.Sprintf(" %s (", ep2),
			fmt.Sprintf("e%s", ep2),
			fmt.Sprintf("ep%s", ep2),
			fmt.Sprintf("第%s集", ep2),
			fmt.Sprintf("第%s话", ep2),
			fmt.Sprintf("第%d集", ep.EpisodeNumber),
			fmt.Sprintf("第%d话", ep.EpisodeNumber),
		}
		for _, pat := range animePatterns {
			if strings.Contains(lower, pat) {
				return true
			}
		}
	}

	return false
}

func matchesAnySeriesTitle(lowerRelease string, titles ...string) bool {
	for _, t := range titles {
		clean := strings.TrimSpace(t)
		if clean == "" {
			continue
		}
		if containsCJK(clean) {
			// Match contiguous CJK core substring (at least 2 chars)
			cjkClean := strings.Map(func(r rune) rune {
				if unicode.Is(unicode.Han, r) || unicode.IsDigit(r) {
					return r
				}
				return -1
			}, clean)
			if len([]rune(cjkClean)) >= 2 && strings.Contains(lowerRelease, strings.ToLower(cjkClean)) {
				return true
			}
			continue
		}
		tokens := significantTokens(clean)
		if len(tokens) == 0 {
			continue
		}
		matched := 0
		for _, tok := range tokens {
			if strings.Contains(lowerRelease, tok) {
				matched++
			}
		}
		if matched == len(tokens) || (len(tokens) >= 3 && matched >= len(tokens)-1) {
			return true
		}
	}
	return false
}

func significantTokens(s string) []string {
	parts := wordSplitRe.Split(strings.ToLower(s), -1)
	stop := map[string]bool{"the": true, "a": true, "an": true, "of": true, "and": true, "no": true}
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p == "" {
			continue
		}
		if len(parts) > 1 && stop[p] {
			continue
		}
		out = append(out, p)
	}
	return out
}
