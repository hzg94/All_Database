package engine

import (
	"archive/zip"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"jumai/internal/model"
)

const maxComicInfoBytes = 64 * 1024

var (
	reComicWebBangumi  = regexp.MustCompile(`(?i)(?:bgm|bangumi)\.tv/subject/(\d+)`)
	reComicWebAniList  = regexp.MustCompile(`(?i)anilist\.co/manga/(\d+)`)
	reComicWebMangaDex = regexp.MustCompile(`(?i)mangadex\.org/title/([0-9a-fA-F-]{8,})`)
)

type comicInfoXMLDoc struct {
	XMLName         xml.Name `xml:"ComicInfo"`
	Title           string   `xml:"Title,omitempty"`
	Series          string   `xml:"Series,omitempty"`
	LocalizedSeries string   `xml:"LocalizedSeries,omitempty"`
	Number          string   `xml:"Number,omitempty"`
	Count           int      `xml:"Count,omitempty"`
	Volume          int      `xml:"Volume,omitempty"`
	Summary         string   `xml:"Summary,omitempty"`
	Year            int      `xml:"Year,omitempty"`
	Writer          string   `xml:"Writer,omitempty"`
	Penciller       string   `xml:"Penciller,omitempty"`
	Publisher       string   `xml:"Publisher,omitempty"`
	Genre           string   `xml:"Genre,omitempty"`
	Web             string   `xml:"Web,omitempty"`
	CommunityRating float64  `xml:"CommunityRating,omitempty"`
	Manga           string   `xml:"Manga,omitempty"`
	AgeRating       string   `xml:"AgeRating,omitempty"`
}

func parseComicInfoXMLBytes(raw []byte) (hint string, bangumiID int, anilistID int, mangadexID string) {
	var doc comicInfoXMLDoc
	if err := xml.Unmarshal(raw, &doc); err != nil {
		return "", 0, 0, ""
	}
	var parts []string
	if v := strings.TrimSpace(doc.Series); v != "" {
		parts = append(parts, "series="+v)
	}
	if v := strings.TrimSpace(doc.LocalizedSeries); v != "" && !strings.EqualFold(v, strings.TrimSpace(doc.Series)) {
		parts = append(parts, "localized="+v)
	}
	if v := strings.TrimSpace(doc.Title); v != "" {
		parts = append(parts, "title="+v)
	}
	if doc.Volume > 0 {
		parts = append(parts, fmt.Sprintf("vol=%d", doc.Volume))
	}
	if v := strings.TrimSpace(doc.Number); v != "" {
		parts = append(parts, "ch="+v)
	}
	if doc.Year > 0 {
		parts = append(parts, fmt.Sprintf("year=%d", doc.Year))
	}
	if v := strings.TrimSpace(doc.Writer); v != "" {
		parts = append(parts, "writer="+v)
	}
	if v := strings.TrimSpace(doc.Penciller); v != "" && !strings.EqualFold(v, strings.TrimSpace(doc.Writer)) {
		parts = append(parts, "penciller="+v)
	}
	if v := strings.TrimSpace(doc.Publisher); v != "" {
		parts = append(parts, "publisher="+v)
	}
	if web := strings.TrimSpace(doc.Web); web != "" {
		if m := reComicWebBangumi.FindStringSubmatch(web); len(m) == 2 {
			if id, err := strconv.Atoi(m[1]); err == nil && id > 0 {
				bangumiID = id
				parts = append(parts, "bangumi="+m[1])
			}
		}
		if m := reComicWebAniList.FindStringSubmatch(web); len(m) == 2 {
			if id, err := strconv.Atoi(m[1]); err == nil && id > 0 {
				anilistID = id
				parts = append(parts, "anilist="+m[1])
			}
		}
		if m := reComicWebMangaDex.FindStringSubmatch(web); len(m) == 2 {
			mangadexID = strings.ToLower(m[1])
			parts = append(parts, "mangadex="+mangadexID)
		}
	}
	if v := strings.TrimSpace(doc.Summary); v != "" {
		runes := []rune(strings.ReplaceAll(v, "\n", " "))
		if len(runes) > 120 {
			runes = runes[:120]
		}
		parts = append(parts, "summary="+string(runes))
	}
	return strings.Join(parts, "; "), bangumiID, anilistID, mangadexID
}

func readComicInfoFromCBZ(cbzPath string) ([]byte, bool) {
	zr, err := zip.OpenReader(cbzPath)
	if err != nil {
		return nil, false
	}
	defer zr.Close()

	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		base := path.Base(strings.ReplaceAll(f.Name, "\\", "/"))
		if !strings.EqualFold(base, "ComicInfo.xml") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, false
		}
		data, err := io.ReadAll(io.LimitReader(rc, maxComicInfoBytes))
		_ = rc.Close()
		if err != nil || len(data) == 0 {
			return nil, false
		}
		return data, true
	}
	return nil, false
}

// ExtractComicInfoHint reads ComicInfo.xml from a sidecar file or embedded inside a .cbz archive.
func ExtractComicInfoHint(filePath, scanRoot string) (hint string, bangumiID int, anilistID int, mangadexID string) {
	if strings.EqualFold(filepath.Ext(filePath), ".cbz") {
		if raw, ok := readComicInfoFromCBZ(filePath); ok {
			if h, bID, aID, mID := parseComicInfoXMLBytes(raw); h != "" || bID > 0 || aID > 0 || mID != "" {
				return h, bID, aID, mID
			}
		}
	}

	dir := filepath.Dir(filePath)
	candidates := []string{
		filepath.Join(dir, "ComicInfo.xml"),
	}
	parentDir := filepath.Dir(dir)
	cleanScanRoot := filepath.Clean(scanRoot)
	if scanRoot != "" && parentDir != dir && (parentDir == cleanScanRoot || strings.HasPrefix(parentDir, cleanScanRoot+string(os.PathSeparator))) {
		candidates = append(candidates, filepath.Join(parentDir, "ComicInfo.xml"))
	}

	for _, p := range candidates {
		info, err := os.Stat(p)
		if err != nil || info.IsDir() || info.Size() == 0 || info.Size() > maxComicInfoBytes {
			continue
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if h, bID, aID, mID := parseComicInfoXMLBytes(raw); h != "" || bID > 0 || aID > 0 || mID != "" {
			return h, bID, aID, mID
		}
	}
	return "", 0, 0, ""
}

type nfoUniqueID struct {
	Type    string `xml:"type,attr"`
	Default bool   `xml:"default,attr,omitempty"`
	Value   string `xml:",chardata"`
}

type nfoActor struct {
	Name string `xml:"name"`
}

type nfoMovieSet struct {
	Name string `xml:"name"`
}

type movieNFODoc struct {
	XMLName       xml.Name      `xml:"movie"`
	Title         string        `xml:"title"`
	OriginalTitle string        `xml:"originaltitle,omitempty"`
	Year          int           `xml:"year,omitempty"`
	Premiered     string        `xml:"premiered,omitempty"`
	ReleaseDate   string        `xml:"releasedate,omitempty"`
	Tagline       string        `xml:"tagline,omitempty"`
	MPAA          string        `xml:"mpaa,omitempty"`
	Plot          string        `xml:"plot,omitempty"`
	Runtime       int           `xml:"runtime,omitempty"`
	Rating        float64       `xml:"rating,omitempty"`
	DoubanRating  float64       `xml:"doubanrating,omitempty"`
	IMDbRating    float64       `xml:"imdbrating,omitempty"`
	TmdbID        int           `xml:"tmdbid,omitempty"`
	ImdbID        string        `xml:"imdbid,omitempty"`
	DoubanID      string        `xml:"doubanid,omitempty"`
	UniqueIDs     []nfoUniqueID `xml:"uniqueid,omitempty"`
	Genres        []string      `xml:"genre,omitempty"`
	Country       string        `xml:"country,omitempty"`
	Studio        string        `xml:"studio,omitempty"`
	Set           *nfoMovieSet  `xml:"set,omitempty"`
	Directors     []string      `xml:"director,omitempty"`
	Credits       []string      `xml:"credits,omitempty"`
	Actors        []nfoActor    `xml:"actor,omitempty"`
	BoxOffice     string        `xml:"boxoffice,omitempty"`
	Awards        string        `xml:"awards,omitempty"`
}

type tvshowNFODoc struct {
	XMLName       xml.Name      `xml:"tvshow"`
	Title         string        `xml:"title"`
	OriginalTitle string        `xml:"originaltitle,omitempty"`
	Year          int           `xml:"year,omitempty"`
	Plot          string        `xml:"plot,omitempty"`
	Runtime       int           `xml:"runtime,omitempty"`
	Rating        float64       `xml:"rating,omitempty"`
	DoubanRating  float64       `xml:"doubanrating,omitempty"`
	TmdbID        int           `xml:"tmdbid,omitempty"`
	ImdbID        string        `xml:"imdbid,omitempty"`
	DoubanID      string        `xml:"doubanid,omitempty"`
	UniqueIDs     []nfoUniqueID `xml:"uniqueid,omitempty"`
	Genres        []string      `xml:"genre,omitempty"`
	Country       string        `xml:"country,omitempty"`
	Studio        string        `xml:"studio,omitempty"`
	Status        string        `xml:"status,omitempty"`
	Directors     []string      `xml:"director,omitempty"`
	Actors        []nfoActor    `xml:"actor,omitempty"`
}

func marshalXMLWithHeader(v any) []byte {
	body, err := xml.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil
	}
	return append([]byte(xml.Header), append(body, '\n')...)
}

func buildUniqueIDs(ser model.Series) []nfoUniqueID {
	var ids []nfoUniqueID
	if ser.TmdbID > 0 {
		ids = append(ids, nfoUniqueID{Type: "tmdb", Default: true, Value: strconv.Itoa(ser.TmdbID)})
	}
	if strings.TrimSpace(ser.ImdbID) != "" {
		ids = append(ids, nfoUniqueID{Type: "imdb", Default: ser.TmdbID == 0, Value: strings.TrimSpace(ser.ImdbID)})
	}
	if strings.TrimSpace(ser.DoubanID) != "" {
		ids = append(ids, nfoUniqueID{Type: "douban", Value: strings.TrimSpace(ser.DoubanID)})
	}
	return ids
}

func buildNFOActors(cast []string) []nfoActor {
	if len(cast) == 0 {
		return nil
	}
	actors := make([]nfoActor, 0, len(cast))
	for _, name := range cast {
		clean := strings.TrimSpace(name)
		if clean != "" {
			actors = append(actors, nfoActor{Name: clean})
		}
	}
	return actors
}

// GenerateMovieNFO builds a Kodi/Jellyfin/Emby-compatible movie.nfo document.
func GenerateMovieNFO(ser model.Series) []byte {
	doc := movieNFODoc{
		Title:         strings.TrimSpace(ser.Title),
		OriginalTitle: strings.TrimSpace(ser.OriginalTitle),
		Year:          ser.Year,
		Premiered:     strings.TrimSpace(ser.ReleaseDate),
		ReleaseDate:   strings.TrimSpace(ser.ReleaseDate),
		Tagline:       strings.TrimSpace(ser.Tagline),
		MPAA:          strings.TrimSpace(ser.Certification),
		Plot:          strings.TrimSpace(ser.Overview),
		Runtime:       ser.RuntimeMinutes,
		Rating:        ser.Rating,
		DoubanRating:  ser.DoubanRating,
		IMDbRating:    ser.ImdbRating,
		TmdbID:        ser.TmdbID,
		ImdbID:        strings.TrimSpace(ser.ImdbID),
		DoubanID:      strings.TrimSpace(ser.DoubanID),
		UniqueIDs:     buildUniqueIDs(ser),
		Genres:        cleanStringList(ser.Genres),
		Country:       strings.TrimSpace(ser.OriginCountry),
		Studio:        strings.TrimSpace(ser.Network),
		Directors:     cleanStringList(ser.Directors),
		Credits:       cleanStringList(ser.Writers),
		Actors:        buildNFOActors(ser.Cast),
		BoxOffice:     strings.TrimSpace(ser.BoxOffice),
		Awards:        strings.TrimSpace(ser.Awards),
	}
	if strings.TrimSpace(ser.CollectionName) != "" {
		doc.Set = &nfoMovieSet{Name: strings.TrimSpace(ser.CollectionName)}
	}
	return marshalXMLWithHeader(doc)
}

// GenerateTVShowNFO builds a Kodi/Jellyfin/Emby-compatible tvshow.nfo document.
func GenerateTVShowNFO(ser model.Series) []byte {
	doc := tvshowNFODoc{
		Title:         strings.TrimSpace(ser.Title),
		OriginalTitle: strings.TrimSpace(ser.OriginalTitle),
		Year:          ser.Year,
		Plot:          strings.TrimSpace(ser.Overview),
		Runtime:       ser.RuntimeMinutes,
		Rating:        ser.Rating,
		DoubanRating:  ser.DoubanRating,
		TmdbID:        ser.TmdbID,
		ImdbID:        strings.TrimSpace(ser.ImdbID),
		DoubanID:      strings.TrimSpace(ser.DoubanID),
		UniqueIDs:     buildUniqueIDs(ser),
		Genres:        cleanStringList(ser.Genres),
		Country:       strings.TrimSpace(ser.OriginCountry),
		Studio:        strings.TrimSpace(ser.Network),
		Status:        string(ser.Status),
		Directors:     cleanStringList(ser.Directors),
		Actors:        buildNFOActors(ser.Cast),
	}
	return marshalXMLWithHeader(doc)
}

func primaryMangaWebURL(ser model.Series) string {
	switch {
	case ser.BangumiID > 0:
		return fmt.Sprintf("https://bgm.tv/subject/%d", ser.BangumiID)
	case ser.AniListID > 0:
		return fmt.Sprintf("https://anilist.co/manga/%d", ser.AniListID)
	case strings.TrimSpace(ser.MangaDexID) != "":
		return fmt.Sprintf("https://mangadex.org/title/%s", strings.TrimSpace(ser.MangaDexID))
	default:
		return ""
	}
}

// GenerateComicInfoXML builds a ComicRack/Komga/Kavita-compatible ComicInfo.xml document.
func GenerateComicInfoXML(ser model.Series) []byte {
	rating := ser.Rating
	if rating <= 0 {
		if ser.BangumiRating > 0 {
			rating = ser.BangumiRating
		} else if ser.AniListRating > 0 {
			rating = ser.AniListRating
		}
	}
	count := ser.ChaptersCount
	if count <= 0 {
		count = ser.VolumesCount
	}
	authors := cleanStringList(ser.Authors)
	writer := strings.Join(authors, ", ")
	localized := ""
	if strings.TrimSpace(ser.OriginalTitle) != "" && strings.TrimSpace(ser.OriginalTitle) != strings.TrimSpace(ser.Title) {
		localized = strings.TrimSpace(ser.Title)
	}
	doc := comicInfoXMLDoc{
		Series:          strings.TrimSpace(ser.Title),
		LocalizedSeries: localized,
		Count:           count,
		Summary:         strings.TrimSpace(ser.Overview),
		Year:            ser.Year,
		Writer:          writer,
		Penciller:       writer,
		Publisher:       strings.TrimSpace(ser.Publisher),
		Genre:           strings.Join(cleanStringList(ser.Genres), ", "),
		Web:             primaryMangaWebURL(ser),
		CommunityRating: rating,
		Manga:           "Yes",
		AgeRating:       strings.TrimSpace(ser.Demographic),
	}
	return marshalXMLWithHeader(doc)
}

// GenerateMangaSeriesJSON builds a Komga/Kavita/Mylar-style series.json sidecar.
func GenerateMangaSeriesJSON(ser model.Series) []byte {
	status := "Continuing"
	if ser.Status == model.SeriesEnded {
		status = "Ended"
	}
	totalIssues := ser.ChaptersCount
	if totalIssues <= 0 {
		totalIssues = ser.VolumesCount
	}
	payload := map[string]any{
		"metadata": map[string]any{
			"type":                  "comicSeries",
			"publisher":             strings.TrimSpace(ser.Publisher),
			"name":                  strings.TrimSpace(ser.Title),
			"original_name":         strings.TrimSpace(ser.OriginalTitle),
			"year":                  ser.Year,
			"description_formatted": strings.TrimSpace(ser.Overview),
			"status":                status,
			"total_issues":          totalIssues,
			"volumes_count":         ser.VolumesCount,
			"chapters_count":        ser.ChaptersCount,
			"authors":               cleanStringList(ser.Authors),
			"genres":                cleanStringList(ser.Genres),
			"demographic":           strings.TrimSpace(ser.Demographic),
			"isbn":                  strings.TrimSpace(ser.ISBN),
			"comic_image":           strings.TrimSpace(ser.PosterURL),
			"bangumi_id":            ser.BangumiID,
			"anilist_id":            ser.AniListID,
			"mangadex_id":           strings.TrimSpace(ser.MangaDexID),
			"mal_id":                ser.MalID,
		},
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return nil
	}
	return append(data, '\n')
}

func resolveSeriesMetadataDir(ser model.Series, naming model.MediaNamingConfig) string {
	isMovie := strings.EqualFold(strings.TrimSpace(ser.MediaType), "movie")
	isManga := strings.EqualFold(strings.TrimSpace(ser.MediaType), "manga") || ser.SeriesType == model.SeriesManga

	for _, sea := range ser.Seasons {
		for _, ep := range sea.Episodes {
			fp := strings.TrimSpace(ep.FilePath)
			if fp != "" && ep.Status == model.EpisodeDownloaded {
				dir := filepath.Dir(filepath.Clean(fp))
				if isMovie || isManga {
					return dir
				}
				if _, ok := inferSeasonFromDir(dir); ok {
					return filepath.Dir(dir)
				}
				return dir
			}
		}
	}

	rawRoot := strings.TrimSpace(ser.RootFolder)
	if rawRoot == "" {
		return ""
	}
	folderTmpl := naming.SeriesFolderFormat
	if isMovie && strings.TrimSpace(naming.MovieFolderFormat) != "" {
		folderTmpl = naming.MovieFolderFormat
	} else if isManga && strings.TrimSpace(naming.MangaFolderFormat) != "" {
		folderTmpl = naming.MangaFolderFormat
	}
	rel := FormatSeriesFolder(folderTmpl, ser, naming.ReplaceIllegalCharacters)
	return filepath.Clean(filepath.Join(filepath.Clean(rawRoot), rel))
}

func writeSeriesMetadataFiles(ser model.Series, naming model.MediaNamingConfig, createDir bool) (dir string, files []string, err error) {
	dir = resolveSeriesMetadataDir(ser, naming)
	if dir == "" {
		return "", nil, fmt.Errorf("%w: 作品《%s》尚未配置根目录或绑定本地文件", ErrValidation, ser.Title)
	}
	cleanRoot := filepath.Clean(strings.TrimSpace(ser.RootFolder))
	if createDir {
		if st, sErr := os.Stat(dir); sErr != nil || !st.IsDir() {
			if cleanRoot != "" {
				if rSt, rErr := os.Stat(cleanRoot); rErr != nil || !rSt.IsDir() {
					return dir, nil, fmt.Errorf("%w: 根目录 %s 当前不存在或未挂载", ErrValidation, cleanRoot)
				}
			}
			if mkErr := os.MkdirAll(dir, 0o755); mkErr != nil {
				return dir, nil, fmt.Errorf("创建元数据目录失败: %w", mkErr)
			}
		}
	} else {
		if st, sErr := os.Stat(dir); sErr != nil || !st.IsDir() {
			return dir, nil, nil
		}
	}

	isMovie := strings.EqualFold(strings.TrimSpace(ser.MediaType), "movie")
	isManga := strings.EqualFold(strings.TrimSpace(ser.MediaType), "manga") || ser.SeriesType == model.SeriesManga

	type sidecarFile struct {
		name string
		data []byte
	}
	var targets []sidecarFile
	switch {
	case isMovie:
		targets = append(targets, sidecarFile{name: "movie.nfo", data: GenerateMovieNFO(ser)})
	case isManga:
		targets = append(targets,
			sidecarFile{name: "ComicInfo.xml", data: GenerateComicInfoXML(ser)},
			sidecarFile{name: "series.json", data: GenerateMangaSeriesJSON(ser)},
		)
	default:
		targets = append(targets, sidecarFile{name: "tvshow.nfo", data: GenerateTVShowNFO(ser)})
	}

	for _, t := range targets {
		if len(t.data) == 0 {
			continue
		}
		targetPath := filepath.Join(dir, t.name)
		if wErr := os.WriteFile(targetPath, t.data, 0o644); wErr != nil {
			return dir, files, wErr
		}
		files = append(files, targetPath)
	}
	return dir, files, nil
}

func (s *Service) writeSeriesMetadataSidecarsLocked(ser model.Series) {
	naming, _ := NormalizeNamingConfig(s.state.Workspace.Naming, false)
	if !naming.AutoWriteMetadataFiles {
		return
	}
	_, _, _ = writeSeriesMetadataFiles(ser, naming, false)
}

// ExportSeriesMetadataFiles writes movie.nfo / tvshow.nfo / ComicInfo.xml + series.json into the series directory.
func (s *Service) ExportSeriesMetadataFiles(seriesID string) (model.MetadataExportResult, error) {
	s.mu.RLock()
	var target *model.Series
	for i := range s.state.Workspace.Series {
		if s.state.Workspace.Series[i].ID == seriesID {
			cp := s.state.Workspace.Series[i]
			target = &cp
			break
		}
	}
	naming, _ := NormalizeNamingConfig(s.state.Workspace.Naming, false)
	s.mu.RUnlock()

	if target == nil {
		return model.MetadataExportResult{}, ErrNotFound
	}
	dir, files, err := writeSeriesMetadataFiles(*target, naming, true)
	if err != nil {
		if errors.Is(err, ErrValidation) {
			return model.MetadataExportResult{}, err
		}
		return model.MetadataExportResult{}, fmt.Errorf("%w: %v", ErrValidation, err)
	}
	mt := strings.TrimSpace(target.MediaType)
	if mt == "" {
		if target.SeriesType == model.SeriesManga {
			mt = "manga"
		} else {
			mt = "tv"
		}
	}
	return model.MetadataExportResult{
		SeriesID:     target.ID,
		MediaType:    mt,
		Directory:    dir,
		FilesWritten: files,
		Message:      fmt.Sprintf("已为《%s》导出 %d 个元数据文件到 %s", target.Title, len(files), dir),
	}, nil
}
