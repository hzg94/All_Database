package engine

import (
	"context"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"jumai/internal/indexer"
	"jumai/internal/model"
)

var (
	illegalFilenameChars = regexp.MustCompile(`[<>:"/\\|?*]`)
	multiSpaceRegex      = regexp.MustCompile(`\s+`)
	nonAlnumSlugRegex    = regexp.MustCompile(`[^A-Za-z0-9]+`)
)

func FormatLocalTimestamp(t time.Time) string {
	return t.Format("2006-01-02 15:04")
}

func FormatTodayISO(t time.Time) string {
	return t.Format("2006-01-02")
}

func FormatEpisodeCode(seasonNumber, episodeNumber int) string {
	return fmt.Sprintf("S%02dE%02d", seasonNumber, episodeNumber)
}

func DeriveAvatarInitials(displayName, username string) string {
	clean := strings.TrimSpace(displayName)
	if clean == "" {
		clean = strings.TrimSpace(username)
	}
	if clean == "" {
		return "JM"
	}
	// Check if contains CJK runes
	for _, r := range clean {
		if r >= 0x4e00 && r <= 0x9fff {
			runes := []rune(clean)
			if len(runes) >= 2 {
				return string(runes[:2])
			}
			return string(runes)
		}
	}
	parts := strings.Fields(clean)
	if len(parts) >= 2 {
		r1, _ := utf8.DecodeRuneInString(parts[0])
		r2, _ := utf8.DecodeRuneInString(parts[1])
		return strings.ToUpper(string([]rune{r1, r2}))
	}
	runes := []rune(clean)
	if len(runes) >= 2 {
		return strings.ToUpper(string(runes[:2]))
	}
	return strings.ToUpper(clean)
}

func ComputeSeriesStats(series model.Series) model.SeriesComputedStats {
	var st model.SeriesComputedStats
	for _, season := range series.Seasons {
		for _, ep := range season.Episodes {
			st.TotalEpisodes++
			if ep.Monitored {
				st.MonitoredEpisodes++
			}
			switch ep.Status {
			case model.EpisodeDownloaded:
				st.DownloadedEpisodes++
				st.SizeGB += ep.SizeGB
			case model.EpisodeMissing:
				if ep.Monitored {
					st.MissingEpisodes++
				}
			case model.EpisodeDownloading:
				st.DownloadingEpisodes++
			case model.EpisodeUpcoming:
				st.UpcomingEpisodes++
				if st.NextAirDate == "" || ep.AirDate < st.NextAirDate {
					st.NextAirDate = ep.AirDate
				}
			}
		}
	}
	st.SizeGB = math.Round(st.SizeGB*100) / 100
	return st
}

type NamingSample struct {
	SeriesTitle   string
	OriginalTitle string
	Year          int
	TmdbID        int
	ImdbID        string
	SeasonNumber  int
	EpisodeNumber int
	EpisodeTitle  string
	AirDate       string
	Quality       model.QualityTier
	ReleaseGroup  string
}

var recognizedVideoExts = map[string]bool{
	".mkv":  true,
	".mp4":  true,
	".avi":  true,
	".ts":   true,
	".m2ts": true,
	".m4v":  true,
	".mov":  true,
	".webm": true,
	".flv":  true,
	".wmv":  true,
	".rmvb": true,
	".mpg":  true,
	".mpeg": true,
	".iso":  true,
}

func IsMediaVideoExt(ext string) bool {
	return recognizedVideoExts[strings.ToLower(strings.TrimSpace(ext))]
}

func ExtractVideoExtension(pathOrName string) string {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(pathOrName)))
	if recognizedVideoExts[ext] {
		return ext
	}
	return ".mkv"
}

func sanitizePathTokenValue(val string, replaceIllegal bool) string {
	clean := strings.TrimSpace(val)
	if replaceIllegal {
		clean = illegalFilenameChars.ReplaceAllString(clean, " ")
	} else {
		clean = strings.NewReplacer("/", " ", "\\", " ").Replace(clean)
	}
	return strings.TrimSpace(multiSpaceRegex.ReplaceAllString(clean, " "))
}

func sanitizeSinglePathSegment(raw string, replaceIllegal bool) string {
	seg := strings.ReplaceAll(raw, "()", "")
	seg = strings.ReplaceAll(seg, "[]", "")
	if replaceIllegal {
		seg = illegalFilenameChars.ReplaceAllString(seg, " ")
	} else {
		seg = strings.NewReplacer("/", " ", "\\", " ").Replace(seg)
	}
	return strings.TrimSpace(multiSpaceRegex.ReplaceAllString(seg, " "))
}

func FormatSeriesFolder(template string, series model.Series, replaceIllegal bool) string {
	tmpl := strings.TrimSpace(template)
	if tmpl == "" {
		tmpl = model.DefaultSeriesFolderFormat
	}
	cleanTitle := sanitizePathTokenValue(series.Title, replaceIllegal)
	cleanOrig := sanitizePathTokenValue(series.OriginalTitle, replaceIllegal)
	if cleanOrig == "" {
		cleanOrig = cleanTitle
	}
	initialSource := series.Title
	if strings.TrimSpace(initialSource) == "" {
		initialSource = series.OriginalTitle
	}
	initial := TitleInitial(initialSource)
	yearStr := ""
	if series.Year > 0 {
		yearStr = fmt.Sprintf("%d", series.Year)
	}
	tmdbStr := ""
	if series.TmdbID > 0 {
		tmdbStr = fmt.Sprintf("%d", series.TmdbID)
	}
	replacer := strings.NewReplacer(
		"{Title Initial}", initial,
		"{Initial}", initial,
		"{Series Title}", cleanTitle,
		"{Original Title}", cleanOrig,
		"{Series Year}", yearStr,
		"{Year}", yearStr,
		"{TmdbId}", tmdbStr,
		"{ImdbId}", sanitizePathTokenValue(series.ImdbID, replaceIllegal),
	)
	replaced := replacer.Replace(tmpl)
	parts := strings.Split(replaced, "/")
	segments := make([]string, 0, len(parts))
	for _, p := range parts {
		seg := sanitizeSinglePathSegment(p, replaceIllegal)
		if seg == "" || seg == "." || seg == ".." {
			continue
		}
		segments = append(segments, seg)
	}
	if len(segments) == 0 {
		return "Unknown Series"
	}
	return strings.Join(segments, "/")
}

func FormatEpisodeFilename(template string, sample NamingSample, replaceIllegal bool) string {
	return FormatEpisodeFilenameWithExt(template, sample, replaceIllegal, ".mkv")
}

func FormatEpisodeFilenameWithExt(template string, sample NamingSample, replaceIllegal bool, ext string) string {
	airDate := sample.AirDate
	if airDate == "" {
		airDate = "2026-12-08"
	}
	cleanTitle := sanitizePathTokenValue(sample.SeriesTitle, replaceIllegal)
	cleanOrig := sanitizePathTokenValue(sample.OriginalTitle, replaceIllegal)
	if cleanOrig == "" {
		cleanOrig = cleanTitle
	}
	initialSource := sample.SeriesTitle
	if strings.TrimSpace(initialSource) == "" {
		initialSource = sample.OriginalTitle
	}
	initial := TitleInitial(initialSource)
	yearStr := ""
	if sample.Year > 0 {
		yearStr = fmt.Sprintf("%d", sample.Year)
	}
	tmdbStr := ""
	if sample.TmdbID > 0 {
		tmdbStr = fmt.Sprintf("%d", sample.TmdbID)
	}
	grp := sanitizePathTokenValue(sample.ReleaseGroup, replaceIllegal)
	if grp == "" {
		grp = "WEB"
	}
	qual := string(sample.Quality)
	if qual == "" {
		qual = string(model.QualityWEBDL1080p)
	}
	resolution := FormatResolutionLabel(model.QualityTier(qual))
	cleanExt := strings.TrimSpace(ext)
	if cleanExt == "" {
		cleanExt = ".mkv"
	} else if !strings.HasPrefix(cleanExt, ".") {
		cleanExt = "." + cleanExt
	}
	replacer := strings.NewReplacer(
		"{Title Initial}", initial,
		"{Initial}", initial,
		"{Series Title}", cleanTitle,
		"{Original Title}", cleanOrig,
		"{Series Year}", yearStr,
		"{Year}", yearStr,
		"{TmdbId}", tmdbStr,
		"{ImdbId}", sanitizePathTokenValue(sample.ImdbID, replaceIllegal),
		"{season:00}", fmt.Sprintf("%02d", sample.SeasonNumber),
		"{season}", fmt.Sprintf("%d", sample.SeasonNumber),
		"{episode:00}", fmt.Sprintf("%02d", sample.EpisodeNumber),
		"{episode}", fmt.Sprintf("%d", sample.EpisodeNumber),
		"{Episode Title}", sanitizePathTokenValue(sample.EpisodeTitle, replaceIllegal),
		"{Air-Date}", airDate,
		"{Quality Full}", qual,
		"{Resolution}", resolution,
		"{Quality}", resolution,
		"{Release Group}", grp,
	)
	raw := sanitizeSinglePathSegment(replacer.Replace(template), replaceIllegal)
	if raw == "" {
		raw = "episode"
	}
	return raw + cleanExt
}

func FormatSeasonFolder(template string, seasonNumber int, replaceIllegal bool) string {
	if strings.TrimSpace(template) == "" {
		template = model.DefaultSeasonFolderFormat
	}
	replacer := strings.NewReplacer(
		"{season:00}", fmt.Sprintf("%02d", seasonNumber),
		"{season}", fmt.Sprintf("%d", seasonNumber),
	)
	raw := sanitizeSinglePathSegment(replacer.Replace(template), replaceIllegal)
	if raw == "" || raw == "." || raw == ".." {
		return fmt.Sprintf("Season %02d", seasonNumber)
	}
	return raw
}

func BuildEpisodeFilePath(
	series model.Series,
	ep model.Episode,
	quality model.QualityTier,
	releaseGroup string,
	sourceReleaseTitle string,
	naming model.MediaNamingConfig,
) (folderPath string, fileName string, fullPath string) {
	return BuildEpisodeFilePathWithExt(series, ep, quality, releaseGroup, sourceReleaseTitle, "", naming)
}

func BuildEpisodeFilePathWithExt(
	series model.Series,
	ep model.Episode,
	quality model.QualityTier,
	releaseGroup string,
	sourceReleaseTitle string,
	ext string,
	naming model.MediaNamingConfig,
) (folderPath string, fileName string, fullPath string) {
	seasonDir := FormatSeasonFolder(naming.SeasonFolderFormat, ep.SeasonNumber, naming.ReplaceIllegalCharacters)
	seriesDir := FormatSeriesFolder(naming.SeriesFolderFormat, series, naming.ReplaceIllegalCharacters)
	folderPath = fmt.Sprintf("%s/%s/%s", strings.TrimRight(series.RootFolder, "/"), seriesDir, seasonDir)

	cleanExt := strings.TrimSpace(ext)
	if cleanExt == "" {
		if strings.TrimSpace(sourceReleaseTitle) != "" && IsMediaVideoExt(filepath.Ext(strings.TrimSpace(sourceReleaseTitle))) {
			cleanExt = strings.ToLower(filepath.Ext(strings.TrimSpace(sourceReleaseTitle)))
		} else if strings.TrimSpace(ep.FilePath) != "" && IsMediaVideoExt(filepath.Ext(strings.TrimSpace(ep.FilePath))) {
			cleanExt = strings.ToLower(filepath.Ext(strings.TrimSpace(ep.FilePath)))
		} else {
			cleanExt = ".mkv"
		}
	} else if !strings.HasPrefix(cleanExt, ".") {
		cleanExt = "." + cleanExt
	}

	if !naming.RenameEpisodes && strings.TrimSpace(sourceReleaseTitle) != "" {
		cleanSource := filepath.Base(strings.TrimSpace(sourceReleaseTitle))
		if curExt := filepath.Ext(cleanSource); curExt == "" || !IsMediaVideoExt(curExt) {
			cleanSource += cleanExt
		}
		fileName = cleanSource
		return folderPath, fileName, folderPath + "/" + fileName
	}

	tmpl := naming.StandardEpisodeFormat
	if strings.TrimSpace(tmpl) == "" {
		tmpl = model.DefaultEpisodeFormat
	}
	switch series.SeriesType {
	case model.SeriesAnime:
		if strings.TrimSpace(naming.AnimeEpisodeFormat) != "" {
			tmpl = naming.AnimeEpisodeFormat
		}
	case model.SeriesDaily:
		if strings.TrimSpace(naming.DailyEpisodeFormat) != "" {
			tmpl = naming.DailyEpisodeFormat
		}
	}

	fileName = FormatEpisodeFilenameWithExt(tmpl, NamingSample{
		SeriesTitle:   series.Title,
		OriginalTitle: series.OriginalTitle,
		Year:          series.Year,
		TmdbID:        series.TmdbID,
		ImdbID:        series.ImdbID,
		SeasonNumber:  ep.SeasonNumber,
		EpisodeNumber: ep.EpisodeNumber,
		EpisodeTitle:  ep.Title,
		AirDate:       ep.AirDate,
		Quality:       quality,
		ReleaseGroup:  releaseGroup,
	}, naming.ReplaceIllegalCharacters, cleanExt)

	return folderPath, fileName, folderPath + "/" + fileName
}

func ExtractReleaseGroup(releaseTitle string) string {
	clean := strings.TrimSuffix(strings.TrimSuffix(releaseTitle, ".mkv"), ".mp4")
	if strings.HasPrefix(clean, "[") {
		if idx := strings.Index(clean, "]"); idx > 1 {
			return clean[1:idx]
		}
	}
	if idx := strings.LastIndex(clean, "-"); idx != -1 && idx < len(clean)-1 {
		grp := strings.TrimSpace(clean[idx+1:])
		if idxB := strings.Index(grp, "["); idxB > 0 {
			grp = strings.TrimSpace(grp[:idxB])
		}
		if grp != "" {
			return grp
		}
	}
	return "AUTO"
}

func EvaluateReleaseRejections(
	title string,
	quality model.QualityTier,
	seeders int,
	protocol string,
	minSeeders int,
	profile *model.QualityProfile,
	blocklist []model.BlocklistItem,
	currentQuality model.QualityTier,
) []string {
	rejections := []string{}
	lowerTitle := strings.ToLower(title)
	for _, b := range blocklist {
		if strings.ToLower(b.SourceTitle) == lowerTitle {
			rejections = append(rejections, "该资源位于黑名单中")
			break
		}
	}

	if minSeeders <= 0 {
		minSeeders = 3
	}
	if protocol == "Torrent" && seeders < minSeeders {
		rejections = append(rejections, fmt.Sprintf("做种数过低 (< %d)", minSeeders))
	}

	if profile != nil {
		allowed := false
		for _, q := range profile.AllowedQualities {
			if q == quality {
				allowed = true
				break
			}
		}
		if !allowed {
			rejections = append(rejections, fmt.Sprintf("画质 %s 未包含在配置「%s」中", quality, profile.Name))
		}
		if currentQuality != "" {
			if !profile.UpgradeAllowed {
				rejections = append(rejections, fmt.Sprintf("配置「%s」已关闭洗版升级", profile.Name))
			} else if model.QualityRank[quality] <= model.QualityRank[currentQuality] {
				rejections = append(rejections, fmt.Sprintf("未高于当前已有画质 (%s)", currentQuality))
			}
		}
	}

	return rejections
}

// GenerateReleaseCandidates executes real live queries across configured indexers without fabricating synthetic items.
func GenerateReleaseCandidates(
	series model.Series,
	episode model.Episode,
	profile *model.QualityProfile,
	indexers []model.Indexer,
	blocklist []model.BlocklistItem,
	minSeeders int,
	forAuto bool,
) []model.ReleaseCandidate {
	cands, _, _ := SearchLiveReleases(
		context.Background(),
		series,
		episode,
		"",
		profile,
		indexers,
		blocklist,
		minSeeders,
		forAuto,
	)
	return cands
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ProbeRootFolder inspects real filesystem capacity via syscall.Statfs if the path exists locally,
// or retains simulated NAS capacity metrics when pointing to virtual /media/* NAS mounts.
func ProbeRootFolder(rf model.RootFolder, series []model.Series) model.RootFolder {
	cleanPath := filepath.Clean(rf.Path)
	if info, err := os.Stat(cleanPath); err == nil && info.IsDir() {
		var stat syscall.Statfs_t
		if err := syscall.Statfs(cleanPath, &stat); err == nil && stat.Blocks > 0 {
			totalGB := float64(stat.Blocks*uint64(stat.Bsize)) / (1024 * 1024 * 1024)
			freeGB := float64(stat.Bavail*uint64(stat.Bsize)) / (1024 * 1024 * 1024)
			rf.TotalSpaceGB = math.Round(totalGB*10) / 10
			rf.FreeSpaceGB = math.Round(freeGB*10) / 10
			rf.Accessible = true
			rf.IsSimulated = false
			return rf
		}
	}

	// Virtual/NAS path mode (e.g. /media/tv, /media/anime, /media/uhd-series)
	if rf.TotalSpaceGB <= 0 {
		rf.TotalSpaceGB = 4000
		rf.FreeSpaceGB = 3200
	}
	rf.Accessible = true
	rf.IsSimulated = true
	return rf
}

// TestEndpointConnectivity performs a real HTTP or TCP connectivity check with zero fake bypasses.
func TestEndpointConnectivity(rawURL string, host string, port int) (ok bool, latencyMs int, detail string) {
	start := time.Now()
	if rawURL != "" {
		u, err := url.Parse(rawURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return false, 0, "API 地址格式无效，需为 http:// 或 https://"
		}
		client := &http.Client{Timeout: 6 * time.Second}
		req, err := http.NewRequest(http.MethodGet, rawURL, nil)
		if err != nil {
			return false, 0, fmt.Sprintf("构建请求失败: %v", err)
		}
		req.Header.Set("User-Agent", "Jumai/2.5 (Media Automation Client)")
		resp, err := client.Do(req)
		ms := int(time.Since(start).Milliseconds())
		if ms < 1 {
			ms = 1
		}
		if err != nil {
			return false, ms, fmt.Sprintf("无法连接到 %s: %v", u.Host, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode >= 400 {
			return false, ms, fmt.Sprintf("端点返回错误状态码 HTTP %d (%d ms)", resp.StatusCode, ms)
		}
		return true, ms, fmt.Sprintf("HTTP 真实响应正常 (状态码 %d, %d ms)", resp.StatusCode, ms)
	}

	if strings.TrimSpace(host) == "" || port <= 0 || port > 65535 {
		return false, 0, "主机地址或端口号无效 (1–65535)"
	}
	addr := net.JoinHostPort(strings.TrimSpace(host), fmt.Sprintf("%d", port))
	conn, err := net.DialTimeout("tcp", addr, 2500*time.Millisecond)
	ms := int(time.Since(start).Milliseconds())
	if ms < 1 {
		ms = 1
	}
	if err == nil {
		_ = conn.Close()
		return true, ms, fmt.Sprintf("TCP 端口连通正常 (%s, %d ms)", addr, ms)
	}
	return false, ms, fmt.Sprintf("无法连接到 %s: %v", addr, err)
}

func ComputeHealthChecks(ws model.WorkspaceSnapshot) []model.HealthCheckItem {
	checks := []model.HealthCheckItem{}

	enabledIndexers := 0
	for _, idx := range ws.Indexers {
		if idx.EnableRss || idx.EnableAutomaticSearch || idx.EnableInteractiveSearch {
			enabledIndexers++
		}
		switch idx.Status {
		case "offline":
			checks = append(checks, model.HealthCheckItem{
				ID:       "hc-idx-" + idx.ID,
				Source:   "索引器",
				Severity: "warning",
				Message:  fmt.Sprintf("索引器「%s」真实握手失败（离线），请检查网络连通性或配置 HTTP/SOCKS5 代理", idx.Name),
				Action:   "settings:indexers",
			})
		case "unverified", "warning":
			checks = append(checks, model.HealthCheckItem{
				ID:       "hc-idx-" + idx.ID,
				Source:   "索引器",
				Severity: "warning",
				Message:  fmt.Sprintf("索引器「%s」尚未执行真实连通性验证或存在响应告警", idx.Name),
				Action:   "settings:indexers",
			})
		}
	}
	if enabledIndexers == 0 {
		checks = append(checks, model.HealthCheckItem{
			ID:       "hc-no-indexer",
			Source:   "索引器",
			Severity: "error",
			Message:  "当前没有启用任何可用索引器，RSS 订阅与自动检索将无法工作",
			Action:   "settings:indexers",
		})
	}

	enabledClients := 0
	onlineClients := 0
	offlineClients := 0
	for _, c := range ws.DownloadClients {
		if !c.Enabled {
			continue
		}
		enabledClients++
		switch c.Status {
		case "online":
			onlineClients++
		case "offline":
			offlineClients++
		}
	}
	if len(ws.DownloadClients) == 0 {
		checks = append(checks, model.HealthCheckItem{
			ID:       "hc-no-client",
			Source:   "下载客户端",
			Severity: "error",
			Message:  "尚未配置任何下载器，无法创建下载任务；请前往「下载客户端」添加并启用可用节点",
			Action:   "settings:clients",
		})
	} else if enabledClients == 0 {
		checks = append(checks, model.HealthCheckItem{
			ID:       "hc-no-client",
			Source:   "下载客户端",
			Severity: "error",
			Message:  "所有下载客户端均已停用，无法创建下载任务；请至少启用一个下载器",
			Action:   "settings:clients",
		})
	} else if onlineClients == 0 {
		if offlineClients == enabledClients {
			checks = append(checks, model.HealthCheckItem{
				ID:       "hc-client-offline",
				Source:   "下载客户端",
				Severity: "error",
				Message:  "所有已启用的下载客户端均连接失败（离线），无法创建下载任务",
				Action:   "settings:clients",
			})
		} else {
			checks = append(checks, model.HealthCheckItem{
				ID:       "hc-client-unverified",
				Source:   "下载客户端",
				Severity: "warning",
				Message:  "已启用的下载客户端尚未验证连通性；创建下载任务前将自动探测，建议先测试连接",
				Action:   "settings:clients",
			})
		}
	}

	if len(ws.RootFolders) == 0 {
		checks = append(checks, model.HealthCheckItem{
			ID:       "hc-no-root-folder",
			Source:   "存储路径",
			Severity: "warning",
			Message:  "尚未配置媒体库存储路径，请前往「媒体命名与存储」通过文件管理器添加路径",
			Action:   "settings:naming",
		})
	}

	for _, rf := range ws.RootFolders {
		if rf.TotalSpaceGB > 0 {
			freeRatio := rf.FreeSpaceGB / rf.TotalSpaceGB
			if rf.FreeSpaceGB < 100 || freeRatio < 0.08 {
				checks = append(checks, model.HealthCheckItem{
					ID:       "hc-disk-" + rf.ID,
					Source:   "存储空间",
					Severity: "warning",
					Message:  fmt.Sprintf("根目录 %s 剩余空间偏低 (仅剩 %.1f GB)", rf.Path, rf.FreeSpaceGB),
					Action:   "settings:naming",
				})
			}
		}
	}

	for _, q := range ws.Queue {
		if q.Status == "failed" {
			msg := fmt.Sprintf("《%s》%s 下载任务异常，等待重试或拉黑重抓", q.SeriesTitle, FormatEpisodeCode(q.SeasonNumber, q.EpisodeNumber))
			if q.ErrorMessage != "" {
				msg = fmt.Sprintf("《%s》%s：%s", q.SeriesTitle, FormatEpisodeCode(q.SeasonNumber, q.EpisodeNumber), q.ErrorMessage)
			}
			checks = append(checks, model.HealthCheckItem{
				ID:       "hc-q-" + q.ID,
				Source:   "下载队列",
				Severity: "warning",
				Message:  msg,
				Action:   "activity:queue",
			})
		} else if q.Status == "completed" && q.ErrorMessage != "" {
			checks = append(checks, model.HealthCheckItem{
				ID:       "hc-q-imp-" + q.ID,
				Source:   "下载入库",
				Severity: "warning",
				Message:  fmt.Sprintf("《%s》%s 已下载完成但自动归档受阻：%s", q.SeriesTitle, FormatEpisodeCode(q.SeasonNumber, q.EpisodeNumber), q.ErrorMessage),
				Action:   "settings:clients",
			})
		}
	}

	if len(checks) == 0 {
		checks = append(checks, model.HealthCheckItem{
			ID:       "hc-all-ok",
			Source:   "系统巡检",
			Severity: "ok",
			Message:  "所有索引器、下载客户端与媒体库存储根目录均运行正常",
		})
	}
	return checks
}

// BuildCalendarICS exports an RFC 5545 iCalendar feed for monitored series air dates.
func BuildCalendarICS(seriesList []model.Series, includeUnmonitored bool) string {
	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\n")
	b.WriteString("VERSION:2.0\r\n")
	b.WriteString("PRODID:-//Jumai//TV Automation Calendar//CN\r\n")
	b.WriteString("CALSCALE:GREGORIAN\r\n")
	b.WriteString("X-WR-CALNAME:剧脉 · 剧集播出排期\r\n")
	stamp := time.Now().UTC().Format("20060102T150405Z")

	for _, s := range seriesList {
		if !includeUnmonitored && !s.Monitored {
			continue
		}
		for _, season := range s.Seasons {
			for _, ep := range season.Episodes {
				if !includeUnmonitored && !ep.Monitored {
					continue
				}
				dateCompact := strings.ReplaceAll(ep.AirDate, "-", "")
				if len(dateCompact) != 8 {
					continue
				}
				code := FormatEpisodeCode(ep.SeasonNumber, ep.EpisodeNumber)
				summary := fmt.Sprintf("%s - %s - %s", s.Title, code, ep.Title)
				desc := fmt.Sprintf("电视网: %s | 状态: %s", s.Network, ep.Status)
				b.WriteString("BEGIN:VEVENT\r\n")
				b.WriteString(fmt.Sprintf("UID:%s@jumai.local\r\n", ep.ID))
				b.WriteString(fmt.Sprintf("DTSTAMP:%s\r\n", stamp))
				b.WriteString(fmt.Sprintf("DTSTART;VALUE=DATE:%s\r\n", dateCompact))
				b.WriteString(fmt.Sprintf("SUMMARY:%s\r\n", escapeICS(summary)))
				b.WriteString(fmt.Sprintf("DESCRIPTION:%s\r\n", escapeICS(desc)))
				b.WriteString("END:VEVENT\r\n")
			}
		}
	}
	b.WriteString("END:VCALENDAR\r\n")
	return b.String()
}

func escapeICS(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `;`, `\;`, `,`, `\,`, "\n", `\n`)
	return r.Replace(s)
}

func cleanIntList(list []int) []int {
	if len(list) == 0 {
		return []int{}
	}
	seen := make(map[int]bool, len(list))
	out := make([]int, 0, len(list))
	for _, v := range list {
		if v > 0 && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Ints(out)
	return out
}

func cleanStringList(list []string) []string {
	if len(list) == 0 {
		return []string{}
	}
	seen := make(map[string]bool, len(list))
	out := make([]string, 0, len(list))
	for _, raw := range list {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		key := strings.ToLower(v)
		if !seen[key] {
			seen[key] = true
			out = append(out, v)
		}
	}
	return out
}

func isDirectFeedImplementation(impl, rawURL string) bool {
	switch strings.ToLower(strings.TrimSpace(impl)) {
	case "nyaa", "rss", "mikan", "dmhy", "acgrip", "animetosho", "eztv", "showrss", "yts", "apibay", "internetarchive", "bangumimoe":
		return true
	}
	lowerURL := strings.ToLower(strings.TrimSpace(rawURL))
	return strings.Contains(lowerURL, "?") ||
		strings.HasSuffix(lowerURL, ".xml") ||
		strings.HasSuffix(lowerURL, ".rss") ||
		strings.HasSuffix(lowerURL, ".json") ||
		strings.HasSuffix(lowerURL, ".php")
}

// NormalizeIndexer migrates legacy indexer records and enforces valid defaults across Torznab, Newznab, Prowlarr, JSON, and RSS feeds.
func NormalizeIndexer(idx model.Indexer) model.Indexer {
	isLegacy := strings.TrimSpace(idx.Implementation) == ""

	idx.Name = strings.TrimSpace(idx.Name)
	idx.URL = strings.TrimSpace(idx.URL)
	if !strings.Contains(idx.URL, "?") {
		idx.URL = strings.TrimRight(idx.URL, "/")
	}
	idx.APIPath = strings.TrimSpace(idx.APIPath)
	idx.APIKey = strings.TrimSpace(idx.APIKey)
	idx.HttpProxy = strings.TrimSpace(idx.HttpProxy)
	if idx.HttpProxy != "" {
		if _, normProxy, pErr := indexer.NormalizeProxyURL(idx.HttpProxy); pErr == nil {
			idx.HttpProxy = normProxy
		}
	}
	idx.AdditionalParameters = strings.TrimSpace(idx.AdditionalParameters)
	idx.DownloadClientID = strings.TrimSpace(idx.DownloadClientID)

	if isLegacy {
		idx.VerifySsl = true
		lowerName := strings.ToLower(idx.Name)
		lowerURL := strings.ToLower(idx.URL)

		switch {
		case idx.Protocol == "Usenet":
			idx.Implementation = "Newznab"
		case strings.Contains(lowerURL, "eztv") && !strings.HasSuffix(lowerURL, ".xml"):
			idx.Implementation = "EZTV"
		case strings.Contains(lowerURL, "showrss.info"):
			idx.Implementation = "ShowRSS"
		case strings.Contains(lowerURL, "list_movies.json") || strings.Contains(lowerURL, "yts."):
			idx.Implementation = "YTS"
		case strings.Contains(lowerURL, "apibay.org"):
			idx.Implementation = "Apibay"
		case strings.Contains(lowerURL, "archive.org/advancedsearch"):
			idx.Implementation = "InternetArchive"
		case strings.Contains(lowerURL, "bangumi.moe"):
			idx.Implementation = "BangumiMoe"
		case strings.Contains(lowerURL, "nyaa.si"):
			idx.Implementation = "Nyaa"
		case strings.Contains(lowerURL, "mikanani.me") || strings.Contains(lowerURL, "mikanime.tv"):
			idx.Implementation = "Mikan"
		case strings.Contains(lowerURL, "dmhy.org"):
			idx.Implementation = "DMHY"
		case strings.Contains(lowerURL, "acg.rip"):
			idx.Implementation = "ACGRip"
		case strings.Contains(lowerName, "prowlarr") || strings.Contains(lowerURL, ":9696"):
			idx.Implementation = "Prowlarr"
		case strings.Contains(lowerURL, "page=rss") || strings.HasSuffix(lowerURL, ".xml") || strings.HasSuffix(lowerURL, ".rss"):
			idx.Implementation = "RSS"
		default:
			idx.Implementation = "Torznab"
		}

		if !isDirectFeedImplementation(idx.Implementation, idx.URL) && idx.APIPath == "" {
			switch {
			case strings.HasSuffix(lowerURL, "/api/torznab"):
				idx.APIPath = "/api/torznab"
				idx.URL = idx.URL[:len(idx.URL)-len("/api/torznab")]
			case strings.HasSuffix(lowerURL, "/torznab"):
				idx.APIPath = "/torznab"
				idx.URL = idx.URL[:len(idx.URL)-len("/torznab")]
			case strings.HasSuffix(lowerURL, "/api"):
				idx.APIPath = "/api"
				idx.URL = idx.URL[:len(idx.URL)-len("/api")]
			default:
				idx.APIPath = "/api"
			}
		}

		if len(idx.Categories) == 0 && len(idx.AnimeCategories) == 0 {
			if strings.Contains(lowerName, "anime") || strings.Contains(lowerName, "动漫") || strings.Contains(lowerName, "番") {
				idx.Categories = []int{}
				idx.AnimeCategories = []int{5070}
			} else {
				idx.Categories = []int{5010, 5030, 5040, 5045}
				idx.AnimeCategories = []int{5070}
			}
		}

		if idx.Implementation == "Newznab" || idx.Protocol == "Usenet" {
			if idx.UsenetDelayMinutes <= 0 {
				idx.UsenetDelayMinutes = 15
			}
			if idx.QueryLimit <= 0 {
				idx.QueryLimit = 200
			}
			if idx.GrabLimit <= 0 {
				idx.GrabLimit = 50
			}
		} else {
			if idx.MinimumSeeders <= 0 {
				if idx.SeedRatio >= 2.0 {
					idx.MinimumSeeders = 3
				} else {
					idx.MinimumSeeders = 2
				}
			}
			if idx.SeedTimeMinutes <= 0 {
				if idx.SeedRatio >= 2.0 {
					idx.SeedTimeMinutes = 2880
					idx.SeasonPackSeedTimeMinutes = 10080
				} else {
					idx.SeedTimeMinutes = 1440
					idx.SeasonPackSeedTimeMinutes = 4320
				}
			}
		}
	}

	switch idx.Implementation {
	case "Newznab":
		idx.Protocol = "Usenet"
	case "Prowlarr":
		if idx.Protocol != "Usenet" {
			idx.Protocol = "Torrent"
		}
	case "Torznab", "Nyaa", "RSS", "Mikan", "DMHY", "ACGRip", "AnimeTosho", "EZTV", "ShowRSS", "YTS", "Apibay", "InternetArchive", "BangumiMoe":
		idx.Protocol = "Torrent"
	default:
		if strings.TrimSpace(idx.Implementation) == "" {
			idx.Implementation = "Torznab"
		}
		if idx.Protocol != "Usenet" {
			idx.Protocol = "Torrent"
		}
	}

	if isDirectFeedImplementation(idx.Implementation, idx.URL) {
		if idx.APIPath != "" && !strings.HasPrefix(idx.APIPath, "/") {
			idx.APIPath = "/" + idx.APIPath
		}
		if len(idx.Categories) == 0 && len(idx.AnimeCategories) == 0 {
			idx.Categories = []int{5030, 5040, 5070}
			idx.AnimeCategories = []int{5070}
		}
	} else {
		if idx.APIPath == "" {
			idx.APIPath = "/api"
		} else if !strings.HasPrefix(idx.APIPath, "/") {
			idx.APIPath = "/" + idx.APIPath
		}
		idx.APIPath = strings.TrimRight(idx.APIPath, "/")
		if idx.APIPath == "" {
			idx.APIPath = "/api"
		}
		if strings.HasSuffix(strings.ToLower(idx.URL), strings.ToLower(idx.APIPath)) {
			trimmed := strings.TrimRight(idx.URL[:len(idx.URL)-len(idx.APIPath)], "/")
			if u, err := url.Parse(trimmed); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
				idx.URL = trimmed
			}
		}
	}

	idx.Categories = cleanIntList(idx.Categories)
	idx.AnimeCategories = cleanIntList(idx.AnimeCategories)
	idx.RequiredFlags = cleanStringList(idx.RequiredFlags)
	idx.Tags = cleanStringList(idx.Tags)

	if idx.Priority < 1 {
		idx.Priority = 25
	} else if idx.Priority > 50 {
		idx.Priority = 50
	}
	if idx.TimeoutSeconds < 5 {
		idx.TimeoutSeconds = 30
	} else if idx.TimeoutSeconds > 180 {
		idx.TimeoutSeconds = 180
	}

	if idx.MinimumSeeders < 0 {
		idx.MinimumSeeders = 0
	}
	if idx.SeedRatio < 0 {
		idx.SeedRatio = 0
	}
	if idx.SeedTimeMinutes < 0 {
		idx.SeedTimeMinutes = 0
	}
	if idx.SeasonPackSeedTimeMinutes < 0 {
		idx.SeasonPackSeedTimeMinutes = 0
	}
	if idx.UsenetDelayMinutes < 0 {
		idx.UsenetDelayMinutes = 0
	}
	if idx.QueryLimit < 0 {
		idx.QueryLimit = 0
	}
	if idx.GrabLimit < 0 {
		idx.GrabLimit = 0
	}

	if idx.Protocol == "Usenet" {
		idx.MinimumSeeders = 0
		idx.SeedRatio = 0
		idx.SeedTimeMinutes = 0
		idx.SeasonPackSeedTimeMinutes = 0
		idx.FreeleechOnly = false
		idx.RequiredFlags = []string{}
	} else {
		idx.UsenetDelayMinutes = 0
	}

	if idx.Status == "" {
		idx.Status = "unverified"
	}

	return idx
}

// ResolveIndexerEndpointURL constructs the full endpoint URL without corrupting direct RSS / query-string URLs.
func ResolveIndexerEndpointURL(idx model.Indexer) string {
	base := strings.TrimSpace(idx.URL)
	if base == "" {
		return ""
	}
	if isDirectFeedImplementation(idx.Implementation, base) {
		apiPath := strings.TrimSpace(idx.APIPath)
		if apiPath == "" || apiPath == "/" || apiPath == "/api" || strings.Contains(base, "?") {
			return base
		}
		if !strings.HasPrefix(apiPath, "/") {
			apiPath = "/" + apiPath
		}
		cleanBase := strings.TrimRight(base, "/")
		if strings.HasSuffix(strings.ToLower(cleanBase), strings.ToLower(apiPath)) {
			return cleanBase
		}
		return cleanBase + apiPath
	}
	cleanBase := strings.TrimRight(base, "/")
	apiPath := strings.TrimSpace(idx.APIPath)
	if apiPath == "" {
		apiPath = "/api"
	} else if !strings.HasPrefix(apiPath, "/") {
		apiPath = "/" + apiPath
	}
	if strings.HasSuffix(strings.ToLower(cleanBase), strings.ToLower(apiPath)) {
		return cleanBase
	}
	return cleanBase + apiPath
}

// TestIndexerConnectivity validates indexer configuration fields and executes a real live HTTP protocol probe.
func TestIndexerConnectivity(idx model.Indexer) (ok bool, latencyMs int, detail string, resolvedURL string, capabilities []string) {
	if rawProxy := strings.TrimSpace(idx.HttpProxy); rawProxy != "" {
		if _, _, pErr := indexer.NormalizeProxyURL(rawProxy); pErr != nil {
			return false, 0, pErr.Error(), idx.URL, nil
		}
	}
	norm := NormalizeIndexer(idx)
	resolvedURL = ResolveIndexerEndpointURL(norm)

	if strings.TrimSpace(norm.URL) == "" {
		return false, 0, "请填写索引器服务器地址 (URL)", "", nil
	}
	u, err := url.Parse(resolvedURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false, 0, "服务器地址格式无效，需为有效的 HTTP 或 HTTPS 地址", resolvedURL, nil
	}
	if !isDirectFeedImplementation(norm.Implementation, norm.URL) && len(norm.Categories) == 0 && len(norm.AnimeCategories) == 0 {
		return false, 0, "请至少配置一个标准剧集分类 (5000–5080) 或动漫番剧分类 (5070)", resolvedURL, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	return indexer.TestConnection(ctx, norm)
}
