package engine

import (
	"fmt"
	"strings"
	"time"

	"jumai/internal/model"
)

// SupportedLocales lists canonical UI/feed locales supported by Jumai.
const (
	LocaleZhCN = "zh-CN"
	LocaleZhTW = "zh-TW"
	LocaleEnUS = "en-US"
)

var fallbackFixedZoneOffsets = map[string]int{
	"UTC":                 0,
	"Asia/Shanghai":       8 * 3600,
	"Asia/Hong_Kong":      8 * 3600,
	"Asia/Taipei":         8 * 3600,
	"Asia/Singapore":      8 * 3600,
	"Asia/Tokyo":          9 * 3600,
	"Asia/Seoul":          9 * 3600,
	"Europe/London":       0,
	"Europe/Paris":        1 * 3600,
	"Europe/Berlin":       1 * 3600,
	"America/New_York":    -5 * 3600,
	"America/Chicago":     -6 * 3600,
	"America/Denver":      -7 * 3600,
	"America/Los_Angeles": -8 * 3600,
	"Australia/Sydney":    10 * 3600,
}

var canonicalTimezoneNames = map[string]string{
	"utc":                 "UTC",
	"etc/utc":             "UTC",
	"gmt":                 "UTC",
	"etc/gmt":             "UTC",
	"asia/shanghai":       "Asia/Shanghai",
	"asia/chongqing":      "Asia/Shanghai",
	"asia/beijing":        "Asia/Shanghai",
	"prc":                 "Asia/Shanghai",
	"asia/hong_kong":      "Asia/Hong_Kong",
	"asia/taipei":         "Asia/Taipei",
	"asia/singapore":      "Asia/Singapore",
	"asia/tokyo":          "Asia/Tokyo",
	"asia/seoul":          "Asia/Seoul",
	"europe/london":       "Europe/London",
	"europe/paris":        "Europe/Paris",
	"europe/berlin":       "Europe/Berlin",
	"america/new_york":    "America/New_York",
	"america/chicago":     "America/Chicago",
	"america/denver":      "America/Denver",
	"america/los_angeles": "America/Los_Angeles",
	"australia/sydney":    "Australia/Sydney",
}

// NormalizeLocale validates and canonicalizes a language code into zh-CN, zh-TW, or en-US.
func NormalizeLocale(raw string) (string, error) {
	clean := strings.ToLower(strings.TrimSpace(raw))
	switch clean {
	case "", "zh", "zh-cn", "zh_cn", "zh-hans", "zh-sg", "cn":
		return LocaleZhCN, nil
	case "zh-tw", "zh_tw", "zh-hk", "zh_hk", "zh-mo", "zh-hant", "tw", "hk":
		return LocaleZhTW, nil
	case "en", "en-us", "en_us", "en-gb", "en_gb", "en-au", "en-ca":
		return LocaleEnUS, nil
	default:
		return "", fmt.Errorf("%w: 不支持的语言代码 %s", ErrValidation, strings.TrimSpace(raw))
	}
}

// ResolveTimezoneLocation validates an IANA timezone name and returns its *time.Location and canonical identifier.
func ResolveTimezoneLocation(raw string) (*time.Location, string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		trimmed = "Asia/Shanghai"
	}
	if mapped, ok := canonicalTimezoneNames[strings.ToLower(trimmed)]; ok {
		trimmed = mapped
	}
	if trimmed == "UTC" {
		return time.UTC, "UTC", nil
	}
	if strings.Contains(trimmed, "..") || strings.HasPrefix(trimmed, "/") {
		return nil, "", fmt.Errorf("%w: 不支持的时区标识 %s", ErrValidation, raw)
	}
	if loc, err := time.LoadLocation(trimmed); err == nil && loc != nil {
		return loc, trimmed, nil
	}
	if offset, ok := fallbackFixedZoneOffsets[trimmed]; ok {
		return time.FixedZone(trimmed, offset), trimmed, nil
	}
	return nil, "", fmt.Errorf("%w: 不支持的时区标识 %s", ErrValidation, raw)
}

func containsCountryToken(originCountry string, targets ...string) bool {
	if strings.TrimSpace(originCountry) == "" {
		return false
	}
	parts := strings.FieldsFunc(originCountry, func(r rune) bool {
		return r == '/' || r == ',' || r == ';' || r == '|' || r == ' '
	})
	for _, p := range parts {
		clean := strings.ToUpper(strings.TrimSpace(p))
		for _, t := range targets {
			if clean == strings.ToUpper(t) {
				return true
			}
		}
	}
	return false
}

func containsAnyKeyword(haystack string, keywords ...string) bool {
	if haystack == "" {
		return false
	}
	lower := strings.ToLower(haystack)
	for _, kw := range keywords {
		if strings.Contains(lower, strings.ToLower(kw)) {
			return true
		}
	}
	return false
}

// ResolveSeriesOriginBroadcastSlot infers a series' primary broadcast timezone and local airing clock (hour, minute)
// from its origin country, network/platform, and series type.
func ResolveSeriesOriginBroadcastSlot(series model.Series) (originTZ string, hour int, minute int) {
	net := strings.TrimSpace(series.Network)
	oc := strings.TrimSpace(series.OriginCountry)

	// 1. Japan
	if containsCountryToken(oc, "JP", "JPN", "日本") ||
		containsAnyKeyword(net, "tokyo mx", "tv tokyo", "mbs", "tbs", "fuji tv", "at-x", "nhk", "bs11", "tv asahi", "nippon tv", "abema", "wowow") {
		if series.SeriesType == model.SeriesAnime {
			return "Asia/Tokyo", 23, 30
		}
		return "Asia/Tokyo", 22, 0
	}

	// 2. South Korea
	if containsCountryToken(oc, "KR", "KOR", "韩国", "韓國") ||
		containsAnyKeyword(net, "tvn", "jtbc", "sbs", "kbs", "mbc", "ena", "tving", "coupang", "wavve", "ocn") {
		return "Asia/Seoul", 21, 30
	}

	// 3. United Kingdom
	if containsCountryToken(oc, "GB", "UK", "GBR", "英国", "英國") ||
		containsAnyKeyword(net, "bbc", "itv", "channel 4", "channel 5", "sky atlantic", "sky one", "sky max") {
		return "Europe/London", 21, 0
	}

	// 4. North America (US / Canada)
	if containsCountryToken(oc, "US", "USA", "CA", "CAN", "美国", "美國", "加拿大") ||
		containsAnyKeyword(net, "hbo", "max", "apple tv", "netflix", "amc", "fx", "hulu", "disney+", "amazon", "prime video", "cbs", "nbc", "abc", "showtime", "starz", "paramount", "peacock", "the cw", "syfy", "usa network", "adult swim") {
		return "America/New_York", 21, 0
	}

	// 5. Hong Kong
	if containsCountryToken(oc, "HK", "HKG", "中国香港", "香港") ||
		containsAnyKeyword(net, "tvb", "viutv", "翡翠台", "myTV") {
		return "Asia/Hong_Kong", 20, 30
	}

	// 6. Taiwan
	if containsCountryToken(oc, "TW", "TWN", "中国台湾", "台灣", "台湾") ||
		containsAnyKeyword(net, "pts", "公视", "公視", "台视", "台視", "华视", "華視", "八大", "三立") {
		return "Asia/Taipei", 21, 0
	}

	// 7. Mainland China
	if containsCountryToken(oc, "CN", "CHN", "中国", "中國", "中国大陆") ||
		containsAnyKeyword(net, "腾讯", "爱奇艺", "优酷", "芒果", "bilibili", "哔哩哔哩", "cctv", "卫视", "豆瓣") {
		return "Asia/Shanghai", 20, 0
	}

	// 8. Anime fallback
	if series.SeriesType == model.SeriesAnime {
		return "Asia/Tokyo", 23, 30
	}

	return "Asia/Shanghai", 20, 0
}

// EpisodeAirSlot represents an episode's broadcast instant projected into a user's selected timezone.
type EpisodeAirSlot struct {
	LocalDateISO string
	LocalTimeHM  string
	OriginTZ     string
	OriginTimeHM string
	TargetTZ     string
	StartTime    time.Time
	EndTime      time.Time
	DayShift     int
}

// ConvertEpisodeAirSlot converts an episode's airDate from the series' origin broadcast timezone
// into targetTZ, returning the projected local calendar date, HH:mm air time, and calendar day shift.
func ConvertEpisodeAirSlot(series model.Series, ep model.Episode, targetTZ string) (EpisodeAirSlot, bool) {
	cleanDate := strings.TrimSpace(ep.AirDate)
	if len(cleanDate) < 10 {
		return EpisodeAirSlot{}, false
	}
	cleanDate = cleanDate[:10]
	parsedDate, err := time.Parse("2006-01-02", cleanDate)
	if err != nil {
		return EpisodeAirSlot{}, false
	}

	if strings.EqualFold(strings.TrimSpace(series.MediaType), "movie") {
		targetLoc, canonicalTargetTZ, tzErr := ResolveTimezoneLocation(targetTZ)
		if tzErr != nil || targetLoc == nil {
			targetLoc = time.FixedZone("Asia/Shanghai", 8*3600)
			canonicalTargetTZ = "Asia/Shanghai"
		}
		runtime := series.RuntimeMinutes
		if runtime <= 0 {
			runtime = 115
		}
		movieStart := time.Date(parsedDate.Year(), parsedDate.Month(), parsedDate.Day(), 0, 0, 0, 0, targetLoc)
		return EpisodeAirSlot{
			LocalDateISO: cleanDate,
			LocalTimeHM:  "00:00",
			OriginTZ:     canonicalTargetTZ,
			OriginTimeHM: "00:00",
			TargetTZ:     canonicalTargetTZ,
			StartTime:    movieStart,
			EndTime:      movieStart.Add(time.Duration(runtime) * time.Minute),
			DayShift:     0,
		}, true
	}

	originTZ, hour, minute := ResolveSeriesOriginBroadcastSlot(series)
	originLoc, canonicalOriginTZ, err := ResolveTimezoneLocation(originTZ)
	if err != nil {
		originLoc = time.FixedZone("Asia/Shanghai", 8*3600)
		canonicalOriginTZ = "Asia/Shanghai"
	}
	targetLoc, canonicalTargetTZ, err := ResolveTimezoneLocation(targetTZ)
	if err != nil {
		targetLoc = originLoc
		canonicalTargetTZ = canonicalOriginTZ
	}

	originStart := time.Date(
		parsedDate.Year(),
		parsedDate.Month(),
		parsedDate.Day(),
		hour,
		minute,
		0,
		0,
		originLoc,
	)
	targetStart := originStart.In(targetLoc)
	runtime := series.RuntimeMinutes
	if runtime <= 0 {
		if series.SeriesType == model.SeriesAnime {
			runtime = 24
		} else {
			runtime = 45
		}
	}
	targetEnd := targetStart.Add(time.Duration(runtime) * time.Minute)

	origDayUTC := time.Date(parsedDate.Year(), parsedDate.Month(), parsedDate.Day(), 0, 0, 0, 0, time.UTC)
	projDayUTC := time.Date(targetStart.Year(), targetStart.Month(), targetStart.Day(), 0, 0, 0, 0, time.UTC)
	dayShift := int(projDayUTC.Sub(origDayUTC) / (24 * time.Hour))

	return EpisodeAirSlot{
		LocalDateISO: targetStart.Format("2006-01-02"),
		LocalTimeHM:  targetStart.Format("15:04"),
		OriginTZ:     canonicalOriginTZ,
		OriginTimeHM: fmt.Sprintf("%02d:%02d", hour, minute),
		TargetTZ:     canonicalTargetTZ,
		StartTime:    targetStart,
		EndTime:      targetEnd,
		DayShift:     dayShift,
	}, true
}

func localizedEpisodeStatusICS(status model.EpisodeStatus, locale string) string {
	switch locale {
	case LocaleEnUS:
		switch status {
		case model.EpisodeDownloaded:
			return "Downloaded"
		case model.EpisodeMissing:
			return "Missing"
		case model.EpisodeDownloading:
			return "Downloading"
		case model.EpisodeUpcoming:
			return "Upcoming"
		default:
			return string(status)
		}
	case LocaleZhTW:
		switch status {
		case model.EpisodeDownloaded:
			return "已入庫"
		case model.EpisodeMissing:
			return "缺失"
		case model.EpisodeDownloading:
			return "下載中"
		case model.EpisodeUpcoming:
			return "即將播出"
		default:
			return string(status)
		}
	default:
		switch status {
		case model.EpisodeDownloaded:
			return "已入库"
		case model.EpisodeMissing:
			return "缺失"
		case model.EpisodeDownloading:
			return "下载中"
		case model.EpisodeUpcoming:
			return "即将播出"
		default:
			return string(status)
		}
	}
}

// BuildCalendarICSWithPrefs exports an RFC 5545 iCalendar feed localized to the user's timezone and language.
func BuildCalendarICSWithPrefs(seriesList []model.Series, includeUnmonitored bool, timezone string, language string) string {
	_, canonicalTZ, tzErr := ResolveTimezoneLocation(timezone)
	if tzErr != nil {
		canonicalTZ = "Asia/Shanghai"
	}
	locale, locErr := NormalizeLocale(language)
	if locErr != nil {
		locale = LocaleZhCN
	}

	calName := "剧脉 · 剧集播出排期"
	prodLang := "CN"
	switch locale {
	case LocaleZhTW:
		calName = "劇脈 · 劇集播出排期"
		prodLang = "TW"
	case LocaleEnUS:
		calName = "Jumai · TV Broadcast Schedule"
		prodLang = "EN"
	}

	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\n")
	b.WriteString("VERSION:2.0\r\n")
	b.WriteString(fmt.Sprintf("PRODID:-//Jumai//TV Automation Calendar//%s\r\n", prodLang))
	b.WriteString("CALSCALE:GREGORIAN\r\n")
	b.WriteString(fmt.Sprintf("X-WR-CALNAME:%s\r\n", escapeICS(calName)))
	b.WriteString(fmt.Sprintf("X-WR-TIMEZONE:%s\r\n", canonicalTZ))
	stamp := time.Now().UTC().Format("20060102T150405Z")

	for _, s := range seriesList {
		if !includeUnmonitored && !s.Monitored {
			continue
		}
		displaySeriesTitle := s.Title
		if locale == LocaleEnUS && strings.TrimSpace(s.OriginalTitle) != "" {
			displaySeriesTitle = s.OriginalTitle
		}
		for _, season := range s.Seasons {
			for _, ep := range season.Episodes {
				if !includeUnmonitored && !ep.Monitored {
					continue
				}
				slot, ok := ConvertEpisodeAirSlot(s, ep, canonicalTZ)
				if !ok {
					continue
				}
				code := FormatEpisodeCode(ep.SeasonNumber, ep.EpisodeNumber)
				summary := fmt.Sprintf("%s - %s - %s", displaySeriesTitle, code, ep.Title)
				statusText := localizedEpisodeStatusICS(ep.Status, locale)
				var desc string
				switch locale {
				case LocaleEnUS:
					desc = fmt.Sprintf("Network: %s | Status: %s | Timezone: %s (%s)", s.Network, statusText, canonicalTZ, slot.LocalTimeHM)
				case LocaleZhTW:
					desc = fmt.Sprintf("電視網: %s | 狀態: %s | 時區: %s (%s)", s.Network, statusText, canonicalTZ, slot.LocalTimeHM)
				default:
					desc = fmt.Sprintf("电视网: %s | 状态: %s | 时区: %s (%s)", s.Network, statusText, canonicalTZ, slot.LocalTimeHM)
				}

				b.WriteString("BEGIN:VEVENT\r\n")
				b.WriteString(fmt.Sprintf("UID:%s@jumai.local\r\n", ep.ID))
				b.WriteString(fmt.Sprintf("DTSTAMP:%s\r\n", stamp))
				if canonicalTZ == "UTC" {
					b.WriteString(fmt.Sprintf("DTSTART:%s\r\n", slot.StartTime.UTC().Format("20060102T150405Z")))
					b.WriteString(fmt.Sprintf("DTEND:%s\r\n", slot.EndTime.UTC().Format("20060102T150405Z")))
				} else {
					b.WriteString(fmt.Sprintf("DTSTART;TZID=%s:%s\r\n", canonicalTZ, slot.StartTime.Format("20060102T150405")))
					b.WriteString(fmt.Sprintf("DTEND;TZID=%s:%s\r\n", canonicalTZ, slot.EndTime.Format("20060102T150405")))
				}
				b.WriteString(fmt.Sprintf("SUMMARY:%s\r\n", escapeICS(summary)))
				b.WriteString(fmt.Sprintf("DESCRIPTION:%s\r\n", escapeICS(desc)))
				b.WriteString("END:VEVENT\r\n")
			}
		}
	}
	b.WriteString("END:VCALENDAR\r\n")
	return b.String()
}
