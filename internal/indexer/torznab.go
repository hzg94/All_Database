package indexer

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"jumai/internal/model"
)

func resolveTorznabEndpoint(idx model.Indexer) string {
	base := strings.TrimSpace(idx.URL)
	if strings.Contains(base, "?") {
		return base
	}
	base = strings.TrimRight(base, "/")
	apiPath := strings.TrimSpace(idx.APIPath)
	if apiPath == "" {
		apiPath = "/api"
	} else if !strings.HasPrefix(apiPath, "/") {
		apiPath = "/" + apiPath
	}
	apiPath = strings.TrimRight(apiPath, "/")
	if strings.HasSuffix(strings.ToLower(base), strings.ToLower(apiPath)) {
		return base
	}
	lowerBase := strings.ToLower(base)
	for _, known := range []string{"/torznab", "/nabapi", "/rss", "/rss2"} {
		if strings.HasSuffix(lowerBase, known) && (apiPath == "/api" || apiPath == "") {
			return base
		}
	}
	return base + apiPath
}

func effectiveTorznabAPIKey(endpoint string, idx model.Indexer) string {
	key := strings.TrimSpace(idx.APIKey)
	if key == "" && strings.Contains(strings.ToLower(endpoint), "animetosho.org") {
		return "0"
	}
	return key
}

func buildTorznabCapsURL(endpoint string, idx model.Indexer) string {
	u, err := url.Parse(endpoint)
	if err != nil {
		return endpoint
	}
	q := u.Query()
	q.Set("t", "caps")
	if key := effectiveTorznabAPIKey(endpoint, idx); key != "" {
		q.Set("apikey", key)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func buildTorznabSearchURL(endpoint string, idx model.Indexer, query string, limit int, includeCats bool) string {
	u, err := url.Parse(endpoint)
	if err != nil {
		return endpoint
	}
	q := u.Query()
	q.Set("t", "search")
	if strings.TrimSpace(query) != "" {
		q.Set("q", strings.TrimSpace(query))
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if key := effectiveTorznabAPIKey(endpoint, idx); key != "" {
		q.Set("apikey", key)
	}
	if includeCats {
		cats := append([]int{}, idx.Categories...)
		cats = append(cats, idx.AnimeCategories...)
		if len(cats) > 0 {
			seen := map[int]bool{}
			strs := make([]string, 0, len(cats))
			for _, c := range cats {
				if c > 0 && !seen[c] {
					seen[c] = true
					strs = append(strs, strconv.Itoa(c))
				}
			}
			if len(strs) > 0 {
				q.Set("cat", strings.Join(strs, ","))
			}
		}
	}
	u.RawQuery = q.Encode()
	if extra := strings.TrimLeft(strings.TrimSpace(idx.AdditionalParameters), "&?"); extra != "" {
		if u.RawQuery != "" {
			u.RawQuery += "&" + extra
		} else {
			u.RawQuery = extra
		}
	}
	return u.String()
}

func searchTorznab(ctx context.Context, client *http.Client, idx model.Indexer, req SearchRequest) ([]model.ReleaseCandidate, string, error) {
	endpoint := resolveTorznabEndpoint(idx)
	targetURL := buildTorznabSearchURL(endpoint, idx, req.Query, req.Limit, true)
	body, _, _, err := doGET(ctx, client, targetURL)
	if err != nil {
		return nil, targetURL, err
	}
	if apiErr := checkNewznabXMLError(body); apiErr != "" {
		return nil, targetURL, fmt.Errorf("Torznab 错误: %s", apiErr)
	}
	items, err := parseRSSOrAtomItems(body, idx)
	if err != nil {
		return nil, targetURL, err
	}
	if len(items) == 0 && (len(idx.Categories) > 0 || len(idx.AnimeCategories) > 0) {
		retryURL := buildTorznabSearchURL(endpoint, idx, req.Query, req.Limit, false)
		if retryURL != targetURL {
			if body2, _, _, err2 := doGET(ctx, client, retryURL); err2 == nil && checkNewznabXMLError(body2) == "" {
				if items2, errParse := parseRSSOrAtomItems(body2, idx); errParse == nil && len(items2) > 0 {
					return items2, retryURL, nil
				}
			}
		}
	}
	return items, targetURL, nil
}

type xmlNewznabError struct {
	XMLName     xml.Name `xml:"error"`
	Code        string   `xml:"code,attr"`
	Description string   `xml:"description,attr"`
}

func checkNewznabXMLError(body []byte) string {
	trimmed := bytes.TrimSpace(body)
	if !bytes.Contains(trimmed, []byte("<error")) {
		return ""
	}
	var e xmlNewznabError
	if err := xml.Unmarshal(trimmed, &e); err == nil && e.XMLName.Local == "error" && (e.Code != "" || e.Description != "") {
		if e.Description != "" {
			return fmt.Sprintf("%s (code %s)", e.Description, e.Code)
		}
		return "error code " + e.Code
	}
	return ""
}

type xmlTorznabCaps struct {
	XMLName xml.Name `xml:"caps"`
	Server  struct {
		Title   string `xml:"title,attr"`
		Version string `xml:"version,attr"`
	} `xml:"server"`
	Searching struct {
		Search struct {
			Available string `xml:"available,attr"`
		} `xml:"search"`
		TVSearch struct {
			Available string `xml:"available,attr"`
		} `xml:"tv-search"`
		MovieSearch struct {
			Available string `xml:"available,attr"`
		} `xml:"movie-search"`
	} `xml:"searching"`
}

func parseTorznabCaps(body []byte) (string, []string, bool) {
	var c xmlTorznabCaps
	if err := xml.Unmarshal(bytes.TrimSpace(body), &c); err != nil || c.XMLName.Local != "caps" {
		return "", nil, false
	}
	caps := []string{"caps"}
	if strings.EqualFold(c.Searching.Search.Available, "yes") {
		caps = append(caps, "search")
	}
	if strings.EqualFold(c.Searching.TVSearch.Available, "yes") {
		caps = append(caps, "tv-search")
	}
	if len(caps) == 1 {
		caps = append(caps, "rss-feed")
	}
	return strings.TrimSpace(c.Server.Title), caps, true
}

// ============================================================================
// 2. Universal RSS 2.0 & Atom 1.0 Parser
// ============================================================================
