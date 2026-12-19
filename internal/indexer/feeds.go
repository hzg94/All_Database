package indexer

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"jumai/internal/model"
)

type xmlRSSFeed struct {
	Channel struct {
		Title string       `xml:"title"`
		Items []xmlRSSItem `xml:"item"`
	} `xml:"channel"`
}

type xmlAtomFeed struct {
	XMLName xml.Name `xml:"feed"`
	Entries []struct {
		Title   string `xml:"title"`
		ID      string `xml:"id"`
		Updated string `xml:"updated"`
		Summary string `xml:"summary"`
		Links   []struct {
			Href   string `xml:"href,attr"`
			Rel    string `xml:"rel,attr"`
			Type   string `xml:"type,attr"`
			Length string `xml:"length,attr"`
		} `xml:"link"`
	} `xml:"entry"`
}

type xmlRSSItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	Comments    string `xml:"comments"`
	PubDate     string `xml:"pubDate"`
	Description string `xml:"description"`
	Size        string `xml:"size"`
	RawTitle    string `xml:"raw_title"`
	TVInfoHash  string `xml:"info_hash"`

	Enclosure struct {
		URL    string `xml:"url,attr"`
		Length string `xml:"length,attr"`
		Type   string `xml:"type,attr"`
	} `xml:"enclosure"`

	// Matches <torznab:attr name="..." value="..."/> AND <newznab:attr name="..." value="..."/>
	Attrs []struct {
		Name  string `xml:"name,attr"`
		Value string `xml:"value,attr"`
	} `xml:"attr"`

	// Nyaa namespace fields (<nyaa:seeders>, <nyaa:leechers>, <nyaa:infoHash>, <nyaa:size>)
	NyaaSeeders  string `xml:"https://nyaa.si/xmlns/nyaa seeders"`
	NyaaLeechers string `xml:"https://nyaa.si/xmlns/nyaa leechers"`
	NyaaInfoHash string `xml:"https://nyaa.si/xmlns/nyaa infoHash"`
	NyaaSize     string `xml:"https://nyaa.si/xmlns/nyaa size"`

	// Mikan & Torrent RSS <torrent> block
	TorrentBlock struct {
		Link          string `xml:"link"`
		ContentLength string `xml:"contentLength"`
		PubDate       string `xml:"pubDate"`
		InfoHash      string `xml:"infoHash"`
		MagnetURI     string `xml:"magnetURI"`
		Seeds         string `xml:"seeds"`
		Peers         string `xml:"peers"`
	} `xml:"torrent"`

	TorrentSeeds         string `xml:"seeds"`
	TorrentPeers         string `xml:"peers"`
	TorrentInfoHash      string `xml:"infoHash"`
	TorrentMagnetURI     string `xml:"magnetURI"`
	TorrentContentLength string `xml:"contentLength"`
}

func parseRSSOrAtomItems(body []byte, idx model.Indexer) ([]model.ReleaseCandidate, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("索引器返回空响应")
	}

	var rss xmlRSSFeed
	if err := xml.Unmarshal(trimmed, &rss); err == nil && (len(rss.Channel.Items) > 0 || bytes.Contains(trimmed, []byte("<channel"))) {
		out := make([]model.ReleaseCandidate, 0, len(rss.Channel.Items))
		proto := idx.Protocol
		if proto == "" {
			proto = "Torrent"
		}
		for _, it := range rss.Channel.Items {
			title := strings.TrimSpace(it.RawTitle)
			if title == "" {
				title = strings.TrimSpace(it.Title)
			}
			if title == "" {
				continue
			}

			var (
				sizeGB       float64
				seeders      int
				leechers     int
				seedersKnown bool
				freeleech    = detectTitleFreeleech(title)
				downloadURL  string
				magnetURL    string
				infoHash     string
				pageURL      string
			)

			// 1. Torznab / Newznab extended attributes
			var peers int
			var peersKnown bool
			for _, a := range it.Attrs {
				k := strings.ToLower(strings.TrimSpace(a.Name))
				v := strings.TrimSpace(a.Value)
				switch k {
				case "seeders":
					if n, err := strconv.Atoi(v); err == nil {
						seeders = n
						seedersKnown = true
					}
				case "leechers":
					if n, err := strconv.Atoi(v); err == nil {
						leechers = n
					}
				case "peers":
					if n, err := strconv.Atoi(v); err == nil {
						peers = n
						peersKnown = true
					}
				case "size":
					if g := ParseSizeGB(v); g > 0 {
						sizeGB = g
					}
				case "infohash":
					infoHash = strings.ToLower(v)
				case "magneturl":
					if strings.HasPrefix(strings.ToLower(v), "magnet:") {
						magnetURL = v
					}
				case "downloadvolumefactor":
					if fv, err := strconv.ParseFloat(v, 64); err == nil && fv == 0 {
						freeleech = true
					}
				}
			}
			if seedersKnown && leechers == 0 && peersKnown && peers > seeders {
				leechers = peers - seeders
			}

			// 2. Nyaa fields
			if it.NyaaSeeders != "" {
				if n, err := strconv.Atoi(strings.TrimSpace(it.NyaaSeeders)); err == nil {
					seeders = n
					seedersKnown = true
				}
			}
			if it.NyaaLeechers != "" {
				if n, err := strconv.Atoi(strings.TrimSpace(it.NyaaLeechers)); err == nil {
					leechers = n
				}
			}
			if it.NyaaInfoHash != "" && infoHash == "" {
				infoHash = strings.ToLower(strings.TrimSpace(it.NyaaInfoHash))
			}
			if it.NyaaSize != "" && sizeGB == 0 {
				sizeGB = ParseSizeGB(it.NyaaSize)
			}

			// 3. ShowRSS / Mikan / Torrent namespace fields
			if infoHash == "" && it.TVInfoHash != "" {
				infoHash = strings.ToLower(strings.TrimSpace(it.TVInfoHash))
			}
			if !seedersKnown && (it.TorrentSeeds != "" || it.TorrentBlock.Seeds != "") {
				rawS := it.TorrentSeeds
				if rawS == "" {
					rawS = it.TorrentBlock.Seeds
				}
				if n, err := strconv.Atoi(strings.TrimSpace(rawS)); err == nil {
					seeders = n
					seedersKnown = true
				}
			}
			if leechers == 0 && (it.TorrentPeers != "" || it.TorrentBlock.Peers != "") {
				rawP := it.TorrentPeers
				if rawP == "" {
					rawP = it.TorrentBlock.Peers
				}
				if n, err := strconv.Atoi(strings.TrimSpace(rawP)); err == nil && n >= seeders {
					leechers = n - seeders
				}
			}
			if infoHash == "" {
				if it.TorrentInfoHash != "" {
					infoHash = strings.ToLower(strings.TrimSpace(it.TorrentInfoHash))
				} else if it.TorrentBlock.InfoHash != "" {
					infoHash = strings.ToLower(strings.TrimSpace(it.TorrentBlock.InfoHash))
				}
			}
			if magnetURL == "" {
				if strings.HasPrefix(strings.ToLower(it.TorrentMagnetURI), "magnet:") {
					magnetURL = strings.TrimSpace(it.TorrentMagnetURI)
				} else if strings.HasPrefix(strings.ToLower(it.TorrentBlock.MagnetURI), "magnet:") {
					magnetURL = strings.TrimSpace(it.TorrentBlock.MagnetURI)
				}
			}

			// 4. Enclosure & Links
			encURL := strings.TrimSpace(it.Enclosure.URL)
			if strings.HasPrefix(strings.ToLower(encURL), "magnet:") {
				if magnetURL == "" {
					magnetURL = encURL
				}
			} else if encURL != "" {
				downloadURL = encURL
			}

			linkStr := strings.TrimSpace(it.Link)
			guidStr := strings.TrimSpace(it.GUID)
			commentsStr := strings.TrimSpace(it.Comments)

			if strings.HasPrefix(strings.ToLower(linkStr), "magnet:") {
				if magnetURL == "" {
					magnetURL = linkStr
				}
			} else if strings.HasSuffix(strings.ToLower(linkStr), ".torrent") || strings.Contains(strings.ToLower(linkStr), "/download/") {
				if downloadURL == "" {
					downloadURL = linkStr
				}
			} else if strings.HasPrefix(linkStr, "http") {
				pageURL = linkStr
			}

			if pageURL == "" {
				if strings.HasPrefix(commentsStr, "http") {
					pageURL = commentsStr
				} else if strings.HasPrefix(guidStr, "http") {
					pageURL = guidStr
				} else if strings.HasPrefix(it.TorrentBlock.Link, "http") {
					pageURL = strings.TrimSpace(it.TorrentBlock.Link)
				}
			}

			if infoHash == "" && magnetURL != "" {
				infoHash = ExtractInfoHashFromMagnet(magnetURL)
			}
			if magnetURL == "" && infoHash != "" && proto == "Torrent" {
				magnetURL = BuildMagnetURI(infoHash, title)
			}

			// 5. Size
			if sizeGB == 0 {
				for _, candidateSize := range []string{
					it.Size,
					it.TorrentBlock.ContentLength,
					it.TorrentContentLength,
					it.Enclosure.Length,
					it.Description,
					title,
				} {
					if g := ParseSizeGB(candidateSize); g > 0 {
						sizeGB = g
						break
					}
				}
			}

			// 6. Publish Date
			pubRaw := it.PubDate
			if pubRaw == "" {
				pubRaw = it.TorrentBlock.PubDate
			}
			pubTime, pubOK := ParsePubDate(pubRaw)
			ageHours, pubLabel := computeAgeAndPubLabel(pubTime, pubOK)

			uniq := infoHash
			if uniq == "" {
				uniq = guidStr + "|" + downloadURL + "|" + linkStr
			}

			out = append(out, model.ReleaseCandidate{
				ID:            makeCandidateID(idx.ID, title, uniq),
				GUID:          guidStr,
				Title:         title,
				Indexer:       idx.Name,
				Protocol:      proto,
				Quality:       ParseQuality(title),
				SizeGB:        sizeGB,
				Seeders:       seeders,
				Leechers:      leechers,
				SeedersKnown:  seedersKnown,
				Freeleech:     freeleech,
				AgeHours:      ageHours,
				PublishedAt:   pubLabel,
				PublishedUnix: computePubUnix(pubTime, pubOK),
				Language:      ParseLanguage(title),
				ReleaseGroup:  ExtractReleaseGroup(title),
				DownloadURL:   downloadURL,
				MagnetURL:     magnetURL,
				InfoHash:      infoHash,
				PageURL:       pageURL,
				Rejections:    []string{},
			})
		}
		return out, nil
	}

	// Atom 1.0 feed fallback
	var atom xmlAtomFeed
	if err := xml.Unmarshal(trimmed, &atom); err == nil && atom.XMLName.Local == "feed" {
		out := make([]model.ReleaseCandidate, 0, len(atom.Entries))
		proto := idx.Protocol
		if proto == "" {
			proto = "Torrent"
		}
		for _, ent := range atom.Entries {
			title := strings.TrimSpace(ent.Title)
			if title == "" {
				continue
			}
			var downloadURL, magnetURL, pageURL string
			var sizeGB float64
			for _, ln := range ent.Links {
				href := strings.TrimSpace(ln.Href)
				if strings.HasPrefix(strings.ToLower(href), "magnet:") {
					magnetURL = href
				} else if ln.Rel == "enclosure" || strings.HasSuffix(strings.ToLower(href), ".torrent") || strings.Contains(ln.Type, "bittorrent") {
					downloadURL = href
					if sizeGB == 0 {
						sizeGB = ParseSizeGB(ln.Length)
					}
				} else if pageURL == "" && strings.HasPrefix(href, "http") {
					pageURL = href
				}
			}
			if sizeGB == 0 {
				sizeGB = ParseSizeGB(ent.Summary)
			}
			infoHash := ExtractInfoHashFromMagnet(magnetURL)
			pubTime, pubOK := ParsePubDate(ent.Updated)
			ageHours, pubLabel := computeAgeAndPubLabel(pubTime, pubOK)
			out = append(out, model.ReleaseCandidate{
				ID:            makeCandidateID(idx.ID, title, ent.ID),
				GUID:          strings.TrimSpace(ent.ID),
				Title:         title,
				Indexer:       idx.Name,
				Protocol:      proto,
				Quality:       ParseQuality(title),
				SizeGB:        sizeGB,
				SeedersKnown:  false,
				Freeleech:     detectTitleFreeleech(title),
				AgeHours:      ageHours,
				PublishedAt:   pubLabel,
				PublishedUnix: computePubUnix(pubTime, pubOK),
				Language:      ParseLanguage(title),
				ReleaseGroup:  ExtractReleaseGroup(title),
				DownloadURL:   downloadURL,
				MagnetURL:     magnetURL,
				InfoHash:      infoHash,
				PageURL:       pageURL,
				Rejections:    []string{},
			})
		}
		return out, nil
	}

	return nil, fmt.Errorf("无法解析 XML 索引源（非标准 Torznab / RSS 2.0 / Atom 格式）")
}

// ============================================================================
// 3. Nyaa.si, Mikan Project, DMHY, ACG.RIP & Generic RSS Search Builders
// ============================================================================

func searchNyaa(ctx context.Context, client *http.Client, idx model.Indexer, req SearchRequest) ([]model.ReleaseCandidate, string, error) {
	base := strings.TrimSpace(idx.URL)
	u, err := url.Parse(base)
	if err != nil {
		return nil, base, err
	}
	if u.Path == "/api/torznab" || u.Path == "/api" || u.Path == "/torznab" {
		u.Path = "/"
	}
	q := u.Query()
	q.Set("page", "rss")
	if q.Get("c") == "" {
		q.Set("c", "1_0")
	}
	if strings.TrimSpace(req.Query) != "" {
		q.Set("q", strings.TrimSpace(req.Query))
		if req.SeriesType == model.SeriesStandard && !strings.Contains(strings.ToLower(idx.URL), "c=") {
			q.Set("c", "0_0")
		}
	}
	u.RawQuery = q.Encode()
	target := u.String()

	body, _, _, err := doGET(ctx, client, target)
	if err != nil {
		return nil, target, err
	}
	items, err := parseRSSOrAtomItems(body, idx)
	return items, target, err
}

func searchMikan(ctx context.Context, client *http.Client, idx model.Indexer, req SearchRequest) ([]model.ReleaseCandidate, string, error) {
	base := strings.TrimSpace(idx.URL)
	u, err := url.Parse(base)
	if err != nil {
		return nil, base, err
	}
	if strings.TrimSpace(req.Query) != "" {
		u.Path = "/RSS/Search"
		q := url.Values{}
		q.Set("searchstr", strings.TrimSpace(req.Query))
		u.RawQuery = q.Encode()
	} else if u.Path == "" || u.Path == "/" || u.Path == "/api" {
		u.Path = "/RSS/Classic"
		u.RawQuery = ""
	}
	target := u.String()

	body, _, _, err := doGET(ctx, client, target)
	if err != nil {
		return nil, target, err
	}
	items, err := parseRSSOrAtomItems(body, idx)
	return items, target, err
}

func searchDMHY(ctx context.Context, client *http.Client, idx model.Indexer, req SearchRequest) ([]model.ReleaseCandidate, string, error) {
	base := strings.TrimSpace(idx.URL)
	u, err := url.Parse(base)
	if err != nil {
		return nil, base, err
	}
	if u.Path == "" || u.Path == "/" || u.Path == "/api" {
		u.Path = "/topics/rss/rss.xml"
	}
	q := u.Query()
	if strings.TrimSpace(req.Query) != "" {
		q.Set("keyword", strings.TrimSpace(req.Query))
	}
	u.RawQuery = q.Encode()
	target := u.String()

	body, _, _, err := doGET(ctx, client, target)
	if err != nil {
		return nil, target, err
	}
	items, err := parseRSSOrAtomItems(body, idx)
	return items, target, err
}

func searchACGRip(ctx context.Context, client *http.Client, idx model.Indexer, req SearchRequest) ([]model.ReleaseCandidate, string, error) {
	base := strings.TrimSpace(idx.URL)
	u, err := url.Parse(base)
	if err != nil {
		return nil, base, err
	}
	if !strings.HasSuffix(u.Path, ".xml") {
		u.Path = "/.xml"
	}
	q := u.Query()
	if strings.TrimSpace(req.Query) != "" {
		q.Set("term", strings.TrimSpace(req.Query))
	}
	u.RawQuery = q.Encode()
	target := u.String()

	body, _, _, err := doGET(ctx, client, target)
	if err != nil {
		return nil, target, err
	}
	items, err := parseRSSOrAtomItems(body, idx)
	return items, target, err
}

func searchGenericRSS(ctx context.Context, client *http.Client, idx model.Indexer, req SearchRequest) ([]model.ReleaseCandidate, string, error) {
	target := strings.TrimSpace(idx.URL)
	if idx.APIPath != "" && idx.APIPath != "/api" && !strings.HasSuffix(strings.ToLower(target), strings.ToLower(idx.APIPath)) {
		target = strings.TrimRight(target, "/") + idx.APIPath
	}
	supportsQueryParam := false
	if strings.Contains(target, "{q}") {
		target = strings.ReplaceAll(target, "{q}", url.QueryEscape(strings.TrimSpace(req.Query)))
		supportsQueryParam = true
	}

	body, _, _, err := doGET(ctx, client, target)
	if err != nil {
		return nil, target, err
	}
	items, err := parseRSSOrAtomItems(body, idx)
	if err != nil {
		return nil, target, err
	}
	if !supportsQueryParam && strings.TrimSpace(req.Query) != "" {
		items = filterCandidatesByQuery(items, req.Query)
	}
	return items, target, nil
}

func filterCandidatesByQuery(items []model.ReleaseCandidate, query string) []model.ReleaseCandidate {
	tokens := significantTokens(query)
	if len(tokens) == 0 {
		return items
	}
	filtered := make([]model.ReleaseCandidate, 0, len(items))
	for _, it := range items {
		lower := strings.ToLower(it.Title)
		ok := true
		for _, tok := range tokens {
			if !strings.Contains(lower, tok) {
				ok = false
				break
			}
		}
		if ok {
			filtered = append(filtered, it)
		}
	}
	return filtered
}

// ============================================================================
// 4. AnimeTosho JSON API (https://feed.animetosho.org/json)
// ============================================================================

type animeToshoRow struct {
	ID         int    `json:"id"`
	Title      string `json:"title"`
	Link       string `json:"link"`
	Timestamp  int64  `json:"timestamp"`
	TorrentURL string `json:"torrent_url"`
	InfoHash   string `json:"info_hash"`
	MagnetURI  string `json:"magnet_uri"`
	Seeders    *int   `json:"seeders"`
	Leechers   *int   `json:"leechers"`
	TotalSize  int64  `json:"total_size"`
}

func searchAnimeToshoJSON(ctx context.Context, client *http.Client, idx model.Indexer, req SearchRequest) ([]model.ReleaseCandidate, string, error) {
	base := strings.TrimSpace(idx.URL)
	u, err := url.Parse(base)
	if err != nil {
		return nil, base, err
	}
	if u.Path == "" || u.Path == "/" || u.Path == "/api" {
		u.Path = "/json"
	}
	q := u.Query()
	if strings.TrimSpace(req.Query) != "" {
		q.Set("q", strings.TrimSpace(req.Query))
	}
	q.Set("num", strconv.Itoa(req.Limit))
	u.RawQuery = q.Encode()
	target := u.String()

	body, _, _, err := doGET(ctx, client, target)
	if err != nil {
		return nil, target, err
	}

	var rows []animeToshoRow
	if err := json.Unmarshal(bytes.TrimSpace(body), &rows); err != nil {
		return nil, target, fmt.Errorf("AnimeTosho JSON 解析失败: %w", err)
	}

	out := make([]model.ReleaseCandidate, 0, len(rows))
	for _, r := range rows {
		title := strings.TrimSpace(r.Title)
		if title == "" {
			continue
		}
		seeders := 0
		leechers := 0
		seedersKnown := false
		if r.Seeders != nil {
			seeders = *r.Seeders
			seedersKnown = true
		}
		if r.Leechers != nil {
			leechers = *r.Leechers
		}
		infoHash := strings.ToLower(strings.TrimSpace(r.InfoHash))
		magnet := strings.TrimSpace(r.MagnetURI)
		if magnet == "" && infoHash != "" {
			magnet = BuildMagnetURI(infoHash, title)
		}
		var pubTime time.Time
		pubOK := false
		if r.Timestamp > 0 {
			pubTime = time.Unix(r.Timestamp, 0)
			pubOK = true
		}
		ageHours, pubLabel := computeAgeAndPubLabel(pubTime, pubOK)

		out = append(out, model.ReleaseCandidate{
			ID:            makeCandidateID(idx.ID, title, infoHash),
			GUID:          strconv.Itoa(r.ID),
			Title:         title,
			Indexer:       idx.Name,
			Protocol:      "Torrent",
			Quality:       ParseQuality(title),
			SizeGB:        BytesToGB(r.TotalSize),
			Seeders:       seeders,
			Leechers:      leechers,
			SeedersKnown:  seedersKnown,
			Freeleech:     detectTitleFreeleech(title),
			AgeHours:      ageHours,
			PublishedAt:   pubLabel,
			PublishedUnix: computePubUnix(pubTime, pubOK),
			Language:      ParseLanguage(title),
			ReleaseGroup:  ExtractReleaseGroup(title),
			DownloadURL:   strings.TrimSpace(r.TorrentURL),
			MagnetURL:     magnet,
			InfoHash:      infoHash,
			PageURL:       strings.TrimSpace(r.Link),
			Rejections:    []string{},
		})
	}
	return out, target, nil
}
