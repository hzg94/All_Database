package indexer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"jumai/internal/model"
)

// flexInt64 unmarshals JSON integers or quoted integer strings (common in EZTV / Apibay / Archive.org JSON APIs).
type flexInt64 int64

func (f *flexInt64) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*f = 0
		return nil
	}
	trimmed = strings.Trim(trimmed, `"`)
	if trimmed == "" {
		*f = 0
		return nil
	}
	if n, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
		*f = flexInt64(n)
		return nil
	}
	if fl, err := strconv.ParseFloat(trimmed, 64); err == nil {
		*f = flexInt64(fl)
		return nil
	}
	*f = 0
	return nil
}

type flexInt int

func (f *flexInt) UnmarshalJSON(data []byte) error {
	var v flexInt64
	if err := v.UnmarshalJSON(data); err != nil {
		return err
	}
	*f = flexInt(v)
	return nil
}

// ============================================================================
// 5. EZTV Live-Action TV JSON API (/api/get-torrents)
// ============================================================================

type eztvResponse struct {
	TorrentsCount flexInt   `json:"torrents_count"`
	Torrents      []eztvRow `json:"torrents"`
}

type eztvRow struct {
	ID               flexInt64 `json:"id"`
	Hash             string    `json:"hash"`
	Filename         string    `json:"filename"`
	EpisodeURL       string    `json:"episode_url"`
	TorrentURL       string    `json:"torrent_url"`
	MagnetURL        string    `json:"magnet_url"`
	Title            string    `json:"title"`
	ImdbID           string    `json:"imdb_id"`
	Season           string    `json:"season"`
	Episode          string    `json:"episode"`
	Seeds            flexInt   `json:"seeds"`
	Peers            flexInt   `json:"peers"`
	DateReleasedUnix flexInt64 `json:"date_released_unix"`
	SizeBytes        flexInt64 `json:"size_bytes"`
}

func extractNumericImdbID(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.TrimPrefix(s, "tt")
	if s == "" || !isPureDigits(s) {
		return ""
	}
	return s
}

func searchEZTV(ctx context.Context, client *http.Client, idx model.Indexer, req SearchRequest) ([]model.ReleaseCandidate, string, error) {
	base := strings.TrimSpace(idx.URL)
	u, err := url.Parse(base)
	if err != nil {
		return nil, base, err
	}
	if u.Path == "" || u.Path == "/" || u.Path == "/api" {
		u.Path = "/api/get-torrents"
	}

	limit := req.Limit
	if limit <= 0 || limit > 100 {
		limit = 60
	}
	if strings.TrimSpace(req.Query) != "" && limit < 100 {
		limit = 100
	}

	imdbDigits := extractNumericImdbID(req.ImdbID)
	if imdbDigits == "" {
		for _, part := range strings.Fields(req.Query) {
			if strings.HasPrefix(strings.ToLower(part), "tt") {
				if d := extractNumericImdbID(part); d != "" {
					imdbDigits = d
					break
				}
			}
		}
	}

	q := u.Query()
	q.Set("limit", strconv.Itoa(limit))
	q.Set("page", "1")
	if imdbDigits != "" {
		q.Set("imdb_id", imdbDigits)
	}
	u.RawQuery = q.Encode()
	target := u.String()

	body, _, _, err := doGET(ctx, client, target)
	if err != nil {
		return nil, target, err
	}

	var parsed eztvResponse
	if err := json.Unmarshal(bytes.TrimSpace(body), &parsed); err != nil {
		return nil, target, fmt.Errorf("EZTV JSON 解析失败: %w", err)
	}

	out := make([]model.ReleaseCandidate, 0, len(parsed.Torrents))
	for _, r := range parsed.Torrents {
		title := strings.TrimSpace(r.Title)
		if title == "" {
			title = strings.TrimSpace(r.Filename)
		}
		if title == "" {
			continue
		}
		infoHash := strings.ToLower(strings.TrimSpace(r.Hash))
		magnet := strings.TrimSpace(r.MagnetURL)
		if infoHash == "" && magnet != "" {
			infoHash = ExtractInfoHashFromMagnet(magnet)
		}
		if magnet == "" && infoHash != "" {
			magnet = BuildMagnetURI(infoHash, title)
		}

		var pubTime time.Time
		pubOK := false
		if r.DateReleasedUnix > 0 {
			pubTime = time.Unix(int64(r.DateReleasedUnix), 0)
			pubOK = true
		}
		ageHours, pubLabel := computeAgeAndPubLabel(pubTime, pubOK)

		out = append(out, model.ReleaseCandidate{
			ID:            makeCandidateID(idx.ID, title, infoHash),
			GUID:          strconv.FormatInt(int64(r.ID), 10),
			Title:         title,
			Indexer:       idx.Name,
			Protocol:      "Torrent",
			Quality:       ParseQuality(title),
			SizeGB:        BytesToGB(int64(r.SizeBytes)),
			Seeders:       int(r.Seeds),
			Leechers:      int(r.Peers),
			SeedersKnown:  true,
			Freeleech:     detectTitleFreeleech(title),
			AgeHours:      ageHours,
			PublishedAt:   pubLabel,
			PublishedUnix: computePubUnix(pubTime, pubOK),
			Language:      ParseLanguage(title),
			ReleaseGroup:  ExtractReleaseGroup(title),
			DownloadURL:   strings.TrimSpace(r.TorrentURL),
			MagnetURL:     magnet,
			InfoHash:      infoHash,
			PageURL:       strings.TrimSpace(r.EpisodeURL),
			Rejections:    []string{},
		})
	}

	if strings.TrimSpace(req.Query) != "" {
		if imdbDigits != "" && req.Season > 0 && req.Episode > 0 {
			epToken := fmt.Sprintf("S%02dE%02d", req.Season, req.Episode)
			narrowed := filterCandidatesByQuery(out, epToken)
			if len(narrowed) > 0 {
				out = narrowed
			}
		} else {
			out = filterCandidatesByQuery(out, req.Query)
		}
	}
	return out, target, nil
}

// ============================================================================
// 6. YTS Movies Official JSON API (/api/v2/list_movies.json)
// ============================================================================

type ytsResponse struct {
	Status        string `json:"status"`
	StatusMessage string `json:"status_message"`
	Data          struct {
		MovieCount flexInt    `json:"movie_count"`
		Movies     []ytsMovie `json:"movies"`
	} `json:"data"`
}

type ytsMovie struct {
	ID        flexInt64    `json:"id"`
	URL       string       `json:"url"`
	ImdbCode  string       `json:"imdb_code"`
	Title     string       `json:"title"`
	TitleLong string       `json:"title_long"`
	Year      flexInt      `json:"year"`
	Language  string       `json:"language"`
	Torrents  []ytsTorrent `json:"torrents"`
}

type ytsTorrent struct {
	URL              string    `json:"url"`
	Hash             string    `json:"hash"`
	Quality          string    `json:"quality"`
	Type             string    `json:"type"`
	VideoCodec       string    `json:"video_codec"`
	Seeds            flexInt   `json:"seeds"`
	Peers            flexInt   `json:"peers"`
	Size             string    `json:"size"`
	SizeBytes        flexInt64 `json:"size_bytes"`
	DateUploaded     string    `json:"date_uploaded"`
	DateUploadedUnix flexInt64 `json:"date_uploaded_unix"`
}

func stripEpisodeCodeTokens(query string) string {
	parts := strings.Fields(query)
	kept := make([]string, 0, len(parts))
	for _, p := range parts {
		lp := strings.ToLower(p)
		if len(lp) >= 6 && lp[0] == 's' && strings.Contains(lp, "e") {
			eIdx := strings.IndexByte(lp, 'e')
			if eIdx > 1 && isPureDigits(lp[1:eIdx]) && isPureDigits(lp[eIdx+1:]) {
				continue
			}
		}
		kept = append(kept, p)
	}
	return strings.TrimSpace(strings.Join(kept, " "))
}

func searchYTS(ctx context.Context, client *http.Client, idx model.Indexer, req SearchRequest) ([]model.ReleaseCandidate, string, error) {
	base := strings.TrimSpace(idx.URL)
	u, err := url.Parse(base)
	if err != nil {
		return nil, base, err
	}
	if u.Path == "" || u.Path == "/" || u.Path == "/api" {
		u.Path = "/api/v2/list_movies.json"
	}

	q := u.Query()
	limit := 20
	if req.Limit > 0 && req.Limit < 20 {
		limit = req.Limit
	}
	q.Set("limit", strconv.Itoa(limit))

	queryTerm := strings.TrimSpace(req.ImdbID)
	if queryTerm == "" {
		queryTerm = stripEpisodeCodeTokens(strings.TrimSpace(req.Query))
	}
	if queryTerm != "" {
		q.Set("query_term", queryTerm)
	} else {
		q.Set("sort_by", "date_added")
	}
	u.RawQuery = q.Encode()
	target := u.String()

	body, _, _, err := doGET(ctx, client, target)
	if err != nil {
		return nil, target, err
	}

	var parsed ytsResponse
	if err := json.Unmarshal(bytes.TrimSpace(body), &parsed); err != nil {
		return nil, target, fmt.Errorf("YTS JSON 解析失败: %w", err)
	}
	if parsed.Status != "" && !strings.EqualFold(parsed.Status, "ok") {
		return nil, target, fmt.Errorf("YTS 接口状态异常: %s (%s)", parsed.Status, parsed.StatusMessage)
	}

	out := make([]model.ReleaseCandidate, 0, len(parsed.Data.Movies)*2)
	for _, m := range parsed.Data.Movies {
		movieTitle := strings.TrimSpace(m.Title)
		if movieTitle == "" {
			movieTitle = strings.TrimSpace(m.TitleLong)
		}
		if movieTitle == "" {
			continue
		}
		for _, tor := range m.Torrents {
			srcTag := "WEB-DL"
			if strings.Contains(strings.ToLower(tor.Type), "bluray") {
				srcTag = "BluRay"
			}
			codec := strings.TrimSpace(tor.VideoCodec)
			if codec == "" {
				codec = "x264"
			}
			qualLabel := strings.TrimSpace(tor.Quality)
			if qualLabel == "" {
				qualLabel = "1080p"
			}

			var relTitle string
			if m.Year > 0 {
				relTitle = fmt.Sprintf("%s (%d) %s %s %s-YTS", movieTitle, int(m.Year), qualLabel, srcTag, codec)
			} else {
				relTitle = fmt.Sprintf("%s %s %s %s-YTS", movieTitle, qualLabel, srcTag, codec)
			}

			infoHash := strings.ToLower(strings.TrimSpace(tor.Hash))
			magnet := ""
			if infoHash != "" {
				magnet = BuildMagnetURI(infoHash, relTitle)
			}
			sizeGB := BytesToGB(int64(tor.SizeBytes))
			if sizeGB == 0 {
				sizeGB = ParseSizeGB(tor.Size)
			}

			var pubTime time.Time
			pubOK := false
			if tor.DateUploadedUnix > 0 {
				pubTime = time.Unix(int64(tor.DateUploadedUnix), 0)
				pubOK = true
			} else if tor.DateUploaded != "" {
				pubTime, pubOK = ParsePubDate(tor.DateUploaded)
			}
			ageHours, pubLabel := computeAgeAndPubLabel(pubTime, pubOK)

			out = append(out, model.ReleaseCandidate{
				ID:            makeCandidateID(idx.ID, relTitle, infoHash),
				GUID:          infoHash,
				Title:         relTitle,
				Indexer:       idx.Name,
				Protocol:      "Torrent",
				Quality:       ParseQuality(relTitle),
				SizeGB:        sizeGB,
				Seeders:       int(tor.Seeds),
				Leechers:      int(tor.Peers),
				SeedersKnown:  true,
				Freeleech:     true,
				AgeHours:      ageHours,
				PublishedAt:   pubLabel,
				PublishedUnix: computePubUnix(pubTime, pubOK),
				Language:      ParseLanguage(relTitle),
				ReleaseGroup:  "YTS",
				DownloadURL:   strings.TrimSpace(tor.URL),
				MagnetURL:     magnet,
				InfoHash:      infoHash,
				PageURL:       strings.TrimSpace(m.URL),
				Rejections:    []string{},
			})
		}
	}
	return out, target, nil
}

// ============================================================================
// 7. Apibay Multi-Category Video (TV + Movies) JSON API (/q.php)
// ============================================================================

type apibayRow struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	InfoHash string    `json:"info_hash"`
	Leechers flexInt   `json:"leechers"`
	Seeders  flexInt   `json:"seeders"`
	Size     flexInt64 `json:"size"`
	Added    flexInt64 `json:"added"`
	Category string    `json:"category"`
}

func searchApibay(ctx context.Context, client *http.Client, idx model.Indexer, req SearchRequest) ([]model.ReleaseCandidate, string, error) {
	base := strings.TrimSpace(idx.URL)
	u, err := url.Parse(base)
	if err != nil {
		return nil, base, err
	}
	if u.Path == "" || u.Path == "/" || u.Path == "/api" {
		u.Path = "/q.php"
	}

	qStr := strings.TrimSpace(req.Query)
	if qStr == "" {
		qStr = "1080p"
	}
	cat := "200"
	if strings.EqualFold(req.MediaType, "movie") {
		cat = "201,207"
	}

	q := u.Query()
	q.Set("q", qStr)
	if q.Get("cat") == "" {
		q.Set("cat", cat)
	}
	u.RawQuery = q.Encode()
	target := u.String()

	body, _, _, err := doGET(ctx, client, target)
	if err != nil {
		return nil, target, err
	}

	var rows []apibayRow
	if err := json.Unmarshal(bytes.TrimSpace(body), &rows); err != nil {
		return nil, target, fmt.Errorf("Apibay JSON 解析失败: %w", err)
	}

	out := make([]model.ReleaseCandidate, 0, len(rows))
	for _, r := range rows {
		title := strings.TrimSpace(r.Name)
		infoHash := strings.ToLower(strings.TrimSpace(r.InfoHash))
		if r.ID == "0" || title == "" || strings.EqualFold(title, "No results returned") ||
			infoHash == "" || strings.Trim(infoHash, "0") == "" {
			continue
		}
		magnet := BuildMagnetURI(infoHash, title)
		var pubTime time.Time
		pubOK := false
		if r.Added > 0 {
			pubTime = time.Unix(int64(r.Added), 0)
			pubOK = true
		}
		ageHours, pubLabel := computeAgeAndPubLabel(pubTime, pubOK)

		out = append(out, model.ReleaseCandidate{
			ID:            makeCandidateID(idx.ID, title, infoHash),
			GUID:          strings.TrimSpace(r.ID),
			Title:         title,
			Indexer:       idx.Name,
			Protocol:      "Torrent",
			Quality:       ParseQuality(title),
			SizeGB:        BytesToGB(int64(r.Size)),
			Seeders:       int(r.Seeders),
			Leechers:      int(r.Leechers),
			SeedersKnown:  true,
			Freeleech:     detectTitleFreeleech(title),
			AgeHours:      ageHours,
			PublishedAt:   pubLabel,
			PublishedUnix: computePubUnix(pubTime, pubOK),
			Language:      ParseLanguage(title),
			ReleaseGroup:  ExtractReleaseGroup(title),
			MagnetURL:     magnet,
			InfoHash:      infoHash,
			Rejections:    []string{},
		})
	}
	return out, target, nil
}

// ============================================================================
// 8. Internet Archive Feature Films & Documentaries JSON API
// ============================================================================

type archiveSearchResp struct {
	Response struct {
		NumFound flexInt `json:"numFound"`
		Docs     []struct {
			Identifier string    `json:"identifier"`
			Title      string    `json:"title"`
			ItemSize   flexInt64 `json:"item_size"`
			PublicDate string    `json:"publicdate"`
			Year       any       `json:"year"`
		} `json:"docs"`
	} `json:"response"`
}

func searchInternetArchive(ctx context.Context, client *http.Client, idx model.Indexer, req SearchRequest) ([]model.ReleaseCandidate, string, error) {
	base := strings.TrimSpace(idx.URL)
	u, err := url.Parse(base)
	if err != nil {
		return nil, base, err
	}
	if u.Path == "" || u.Path == "/" || u.Path == "/api" {
		u.Path = "/advancedsearch.php"
	}

	lucene := `mediatype:(movies) AND format:("Archive BitTorrent")`
	cleanQ := stripEpisodeCodeTokens(strings.TrimSpace(req.Query))
	if cleanQ != "" {
		lucene = fmt.Sprintf(`%s AND (%s)`, lucene, cleanQ)
	}

	rows := req.Limit
	if rows <= 0 || rows > 50 {
		rows = 30
	}

	vals := url.Values{}
	vals.Set("q", lucene)
	vals.Add("fl[]", "identifier")
	vals.Add("fl[]", "title")
	vals.Add("fl[]", "item_size")
	vals.Add("fl[]", "publicdate")
	vals.Add("fl[]", "year")
	if cleanQ == "" {
		vals.Add("sort[]", "publicdate desc")
	} else {
		vals.Add("sort[]", "downloads desc")
	}
	vals.Set("rows", strconv.Itoa(rows))
	vals.Set("page", "1")
	vals.Set("output", "json")
	u.RawQuery = vals.Encode()
	target := u.String()

	body, _, _, err := doGET(ctx, client, target)
	if err != nil {
		return nil, target, err
	}

	var parsed archiveSearchResp
	if err := json.Unmarshal(bytes.TrimSpace(body), &parsed); err != nil {
		return nil, target, fmt.Errorf("Internet Archive JSON 解析失败: %w", err)
	}

	hostOrigin := u.Scheme + "://" + u.Host
	out := make([]model.ReleaseCandidate, 0, len(parsed.Response.Docs))
	for _, doc := range parsed.Response.Docs {
		ident := strings.TrimSpace(doc.Identifier)
		title := strings.TrimSpace(doc.Title)
		if ident == "" || title == "" {
			continue
		}
		yearStr := strings.TrimSpace(fmt.Sprintf("%v", doc.Year))
		if len(yearStr) == 4 && isPureDigits(yearStr) && !strings.Contains(title, yearStr) {
			title = fmt.Sprintf("%s (%s)", title, yearStr)
		}
		dlURL := fmt.Sprintf("%s/download/%s/%s_archive.torrent", hostOrigin, url.PathEscape(ident), url.PathEscape(ident))
		pageURL := fmt.Sprintf("%s/details/%s", hostOrigin, url.PathEscape(ident))
		pubTime, pubOK := ParsePubDate(doc.PublicDate)
		ageHours, pubLabel := computeAgeAndPubLabel(pubTime, pubOK)

		out = append(out, model.ReleaseCandidate{
			ID:            makeCandidateID(idx.ID, title, ident),
			GUID:          ident,
			Title:         title,
			Indexer:       idx.Name,
			Protocol:      "Torrent",
			Quality:       ParseQuality(title),
			SizeGB:        BytesToGB(int64(doc.ItemSize)),
			SeedersKnown:  false,
			Freeleech:     true,
			AgeHours:      ageHours,
			PublishedAt:   pubLabel,
			PublishedUnix: computePubUnix(pubTime, pubOK),
			Language:      ParseLanguage(title),
			ReleaseGroup:  "ArchiveOrg",
			DownloadURL:   dlURL,
			PageURL:       pageURL,
			Rejections:    []string{},
		})
	}
	return out, target, nil
}

// ============================================================================
// 9. Bangumi.moe Open Fansub Platform (RSS + JSON Search API)
// ============================================================================

type bangumiSearchResp struct {
	Torrents []struct {
		ID          string  `json:"_id"`
		Title       string  `json:"title"`
		Magnet      string  `json:"magnet"`
		InfoHash    string  `json:"infoHash"`
		Size        string  `json:"size"`
		Seeders     flexInt `json:"seeders"`
		Leechers    flexInt `json:"leechers"`
		PublishTime string  `json:"publish_time"`
	} `json:"torrents"`
}

func searchBangumiMoe(ctx context.Context, client *http.Client, idx model.Indexer, req SearchRequest) ([]model.ReleaseCandidate, string, error) {
	base := strings.TrimSpace(idx.URL)
	u, err := url.Parse(base)
	if err != nil {
		return nil, base, err
	}

	if strings.TrimSpace(req.Query) == "" {
		if u.Path == "" || u.Path == "/" || u.Path == "/api" {
			u.Path = "/rss/latest"
		}
		target := u.String()
		body, _, _, err := doGET(ctx, client, target)
		if err != nil {
			return nil, target, err
		}
		items, err := parseRSSOrAtomItems(body, idx)
		return items, target, err
	}

	searchURL := u.Scheme + "://" + u.Host + "/api/torrent/search"
	payloadBytes, _ := json.Marshal(map[string]any{
		"query": strings.TrimSpace(req.Query),
		"p":     1,
	})
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, searchURL, bytes.NewReader(payloadBytes))
	if err == nil {
		httpReq.Header.Set("User-Agent", defaultUserAgent)
		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("Accept", "application/json")
		if resp, doErr := client.Do(httpReq); doErr == nil {
			body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
			_ = resp.Body.Close()
			if readErr == nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
				var parsed bangumiSearchResp
				if jsonErr := json.Unmarshal(bytes.TrimSpace(body), &parsed); jsonErr == nil && parsed.Torrents != nil {
					out := make([]model.ReleaseCandidate, 0, len(parsed.Torrents))
					hostOrigin := u.Scheme + "://" + u.Host
					for _, t := range parsed.Torrents {
						title := strings.TrimSpace(t.Title)
						if title == "" {
							continue
						}
						infoHash := strings.ToLower(strings.TrimSpace(t.InfoHash))
						magnet := strings.TrimSpace(t.Magnet)
						if infoHash == "" && magnet != "" {
							infoHash = ExtractInfoHashFromMagnet(magnet)
						}
						if magnet == "" && infoHash != "" {
							magnet = BuildMagnetURI(infoHash, title)
						}
						dlURL := ""
						pageURL := ""
						if strings.TrimSpace(t.ID) != "" {
							dlURL = fmt.Sprintf("%s/download/torrent/%s/%s.torrent", hostOrigin, url.PathEscape(t.ID), url.PathEscape(t.ID))
							pageURL = fmt.Sprintf("%s/torrent/%s", hostOrigin, url.PathEscape(t.ID))
						}
						pubTime, pubOK := ParsePubDate(t.PublishTime)
						ageHours, pubLabel := computeAgeAndPubLabel(pubTime, pubOK)

						out = append(out, model.ReleaseCandidate{
							ID:            makeCandidateID(idx.ID, title, infoHash+t.ID),
							GUID:          strings.TrimSpace(t.ID),
							Title:         title,
							Indexer:       idx.Name,
							Protocol:      "Torrent",
							Quality:       ParseQuality(title),
							SizeGB:        ParseSizeGB(t.Size),
							Seeders:       int(t.Seeders),
							Leechers:      int(t.Leechers),
							SeedersKnown:  true,
							Freeleech:     detectTitleFreeleech(title),
							AgeHours:      ageHours,
							PublishedAt:   pubLabel,
							PublishedUnix: computePubUnix(pubTime, pubOK),
							Language:      ParseLanguage(title),
							ReleaseGroup:  ExtractReleaseGroup(title),
							DownloadURL:   dlURL,
							MagnetURL:     magnet,
							InfoHash:      infoHash,
							PageURL:       pageURL,
							Rejections:    []string{},
						})
					}
					return out, searchURL, nil
				}
			}
		}
	}

	// Fallback to RSS feed + token filtering if POST API is unavailable on custom mirror
	if u.Path == "" || u.Path == "/" || u.Path == "/api" {
		u.Path = "/rss/latest"
	}
	rssTarget := u.String()
	body, _, _, err := doGET(ctx, client, rssTarget)
	if err != nil {
		return nil, rssTarget, err
	}
	items, err := parseRSSOrAtomItems(body, idx)
	if err != nil {
		return nil, rssTarget, err
	}
	return filterCandidatesByQuery(items, req.Query), rssTarget, nil
}
