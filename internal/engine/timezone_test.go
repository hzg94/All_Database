package engine

import (
	"strings"
	"testing"

	"jumai/internal/model"
)

func TestNormalizeLocale(t *testing.T) {
	cases := []struct {
		raw     string
		want    string
		wantErr bool
	}{
		{"", LocaleZhCN, false},
		{"zh-CN", LocaleZhCN, false},
		{"zh_hans", "", true},
		{"zh-hans", LocaleZhCN, false},
		{"zh-TW", LocaleZhTW, false},
		{"zh-HK", LocaleZhTW, false},
		{"en-US", LocaleEnUS, false},
		{"en", LocaleEnUS, false},
		{"fr-FR", "", true},
	}

	for _, tc := range cases {
		got, err := NormalizeLocale(tc.raw)
		if tc.wantErr {
			if err == nil {
				t.Errorf("NormalizeLocale(%q) expected error, got %q", tc.raw, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("NormalizeLocale(%q) unexpected error: %v", tc.raw, err)
			continue
		}
		if got != tc.want {
			t.Errorf("NormalizeLocale(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestResolveTimezoneLocation(t *testing.T) {
	valid := []struct {
		raw  string
		want string
	}{
		{"", "Asia/Shanghai"},
		{"Asia/Shanghai", "Asia/Shanghai"},
		{"asia/beijing", "Asia/Shanghai"},
		{"Asia/Tokyo", "Asia/Tokyo"},
		{"Asia/Hong_Kong", "Asia/Hong_Kong"},
		{"Asia/Taipei", "Asia/Taipei"},
		{"America/New_York", "America/New_York"},
		{"UTC", "UTC"},
		{"etc/utc", "UTC"},
	}

	for _, tc := range valid {
		loc, canonical, err := ResolveTimezoneLocation(tc.raw)
		if err != nil || loc == nil {
			t.Fatalf("ResolveTimezoneLocation(%q) failed: %v", tc.raw, err)
		}
		if canonical != tc.want {
			t.Errorf("ResolveTimezoneLocation(%q) canonical = %q, want %q", tc.raw, canonical, tc.want)
		}
	}

	for _, invalid := range []string{"Invalid/Zone_XYZ", "../etc/passwd", "/etc/localtime"} {
		if _, _, err := ResolveTimezoneLocation(invalid); err == nil {
			t.Errorf("ResolveTimezoneLocation(%q) expected error, got nil", invalid)
		}
	}
}

func TestConvertEpisodeAirSlotCrossTimezone(t *testing.T) {
	usSeries := model.Series{
		ID:             "ser-us",
		Title:          "人生切割术",
		OriginalTitle:  "Severance",
		OriginCountry:  "US",
		Network:        "Apple TV+",
		SeriesType:     model.SeriesStandard,
		RuntimeMinutes: 50,
		Monitored:      true,
	}
	ep := model.Episode{
		ID:            "ep-us-1",
		SeasonNumber:  2,
		EpisodeNumber: 1,
		Title:         "Hello, Ms. Cobel",
		AirDate:       "2026-12-06",
		Monitored:     true,
		Status:        model.EpisodeUpcoming,
	}

	// US 2026-12-06 21:00 America/New_York (EST, UTC-5) -> 2026-12-07 10:00 Asia/Shanghai (+1 day)
	shSlot, ok := ConvertEpisodeAirSlot(usSeries, ep, "Asia/Shanghai")
	if !ok {
		t.Fatalf("ConvertEpisodeAirSlot returned ok=false")
	}
	if shSlot.OriginTZ != "America/New_York" || shSlot.OriginTimeHM != "21:00" {
		t.Fatalf("unexpected origin slot: %+v", shSlot)
	}
	if shSlot.LocalDateISO != "2026-12-07" || shSlot.LocalTimeHM != "10:00" || shSlot.DayShift != 1 {
		t.Errorf("Asia/Shanghai projection = (%s %s, shift=%d), want (2026-12-07 10:00, shift=1)",
			shSlot.LocalDateISO, shSlot.LocalTimeHM, shSlot.DayShift)
	}

	// Same episode in Asia/Tokyo (UTC+9) -> 2026-12-07 11:00 (+1 day)
	tkSlot, ok := ConvertEpisodeAirSlot(usSeries, ep, "Asia/Tokyo")
	if !ok {
		t.Fatalf("ConvertEpisodeAirSlot Tokyo returned ok=false")
	}
	if tkSlot.LocalDateISO != "2026-12-07" || tkSlot.LocalTimeHM != "11:00" || tkSlot.DayShift != 1 {
		t.Errorf("Asia/Tokyo projection = (%s %s, shift=%d), want (2026-12-07 11:00, shift=1)",
			tkSlot.LocalDateISO, tkSlot.LocalTimeHM, tkSlot.DayShift)
	}

	// Same episode in America/New_York -> 2026-12-06 21:00 (0 day shift)
	nySlot, ok := ConvertEpisodeAirSlot(usSeries, ep, "America/New_York")
	if !ok {
		t.Fatalf("ConvertEpisodeAirSlot NY returned ok=false")
	}
	if nySlot.LocalDateISO != "2026-12-06" || nySlot.LocalTimeHM != "21:00" || nySlot.DayShift != 0 {
		t.Errorf("America/New_York projection = (%s %s, shift=%d), want (2026-12-06 21:00, shift=0)",
			nySlot.LocalDateISO, nySlot.LocalTimeHM, nySlot.DayShift)
	}

	// Japanese late-night anime 23:30 JST -> 22:30 Asia/Shanghai (same day), 14:30 UTC (same day)
	jpAnime := model.Series{
		ID:             "ser-jp",
		Title:          "葬送的芙莉莲",
		OriginalTitle:  "Frieren: Beyond Journey's End",
		OriginCountry:  "JP",
		Network:        "Nippon TV",
		SeriesType:     model.SeriesAnime,
		RuntimeMinutes: 24,
		Monitored:      true,
	}
	jpEp := model.Episode{
		ID:            "ep-jp-1",
		SeasonNumber:  1,
		EpisodeNumber: 1,
		Title:         "冒险的终点",
		AirDate:       "2026-12-09",
		Monitored:     true,
		Status:        model.EpisodeDownloaded,
	}
	jpToCN, ok := ConvertEpisodeAirSlot(jpAnime, jpEp, "Asia/Shanghai")
	if !ok || jpToCN.LocalDateISO != "2026-12-09" || jpToCN.LocalTimeHM != "22:30" || jpToCN.DayShift != 0 {
		t.Errorf("JP anime -> Asia/Shanghai = %+v, want 2026-12-09 22:30 shift=0", jpToCN)
	}

	// Feature movie release dates must remain anchored on their exact calendar release day without +1d prime-time shift
	usMovie := model.Series{
		ID:             "ser-mv",
		Title:          "沙丘3",
		OriginalTitle:  "Dune: Messiah",
		MediaType:      "movie",
		OriginCountry:  "US",
		Network:        "Warner Bros.",
		RuntimeMinutes: 155,
		Monitored:      true,
	}
	mvEp := model.Episode{
		ID:            "ep-mv-1",
		SeasonNumber:  1,
		EpisodeNumber: 1,
		Title:         "正片",
		AirDate:       "2026-12-18",
		Monitored:     true,
		Status:        model.EpisodeUpcoming,
	}
	mvSlot, ok := ConvertEpisodeAirSlot(usMovie, mvEp, "Asia/Shanghai")
	if !ok || mvSlot.LocalDateISO != "2026-12-18" || mvSlot.DayShift != 0 {
		t.Errorf("Movie release date -> Asia/Shanghai = %+v, want 2026-12-18 shift=0", mvSlot)
	}
}

func TestBuildCalendarICSWithPrefs(t *testing.T) {
	series := []model.Series{
		{
			ID:             "ser-us",
			Title:          "人生切割术",
			OriginalTitle:  "Severance",
			OriginCountry:  "US",
			Network:        "Apple TV+",
			SeriesType:     model.SeriesStandard,
			RuntimeMinutes: 50,
			Monitored:      true,
			Seasons: []model.Season{
				{
					SeasonNumber: 2,
					Monitored:    true,
					Episodes: []model.Episode{
						{
							ID:            "ep-1",
							SeasonNumber:  2,
							EpisodeNumber: 1,
							Title:         "Episode 1",
							AirDate:       "2026-12-06",
							Monitored:     true,
							Status:        model.EpisodeUpcoming,
						},
					},
				},
			},
		},
	}

	icsEN := BuildCalendarICSWithPrefs(series, false, "Asia/Tokyo", "en-US")
	for _, needle := range []string{
		"X-WR-CALNAME:Jumai · TV Broadcast Schedule",
		"X-WR-TIMEZONE:Asia/Tokyo",
		"DTSTART;TZID=Asia/Tokyo:20261207T110000",
		"SUMMARY:Severance - S02E01 - Episode 1",
		"Status: Upcoming",
	} {
		if !strings.Contains(icsEN, needle) {
			t.Errorf("en-US Tokyo ICS missing %q:\n%s", needle, icsEN)
		}
	}

	icsUTC := BuildCalendarICSWithPrefs(series, false, "UTC", "zh-TW")
	for _, needle := range []string{
		"X-WR-CALNAME:劇脈 · 劇集播出排期",
		"X-WR-TIMEZONE:UTC",
		"DTSTART:20261207T020000Z",
		"狀態: 即將播出",
	} {
		if !strings.Contains(icsUTC, needle) {
			t.Errorf("zh-TW UTC ICS missing %q:\n%s", needle, icsUTC)
		}
	}
}
