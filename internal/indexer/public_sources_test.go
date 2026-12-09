package indexer

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"jumai/internal/model"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func makeHTTPResp(status int, contentType, body string) *http.Response {
	h := make(http.Header)
	if contentType != "" {
		h.Set("Content-Type", contentType)
	}
	return &http.Response{
		StatusCode: status,
		Header:     h,
		Body:       io.NopCloser(bytes.NewBufferString(body)),
	}
}

func TestNormalizeProxyURLAndMovieMatching(t *testing.T) {
	pu, norm, err := NormalizeProxyURL("127.0.0.1:7890")
	if err != nil || pu == nil || norm != schemeHTTP+"127.0.0.1:7890" {
		t.Fatalf("unexpected shorthand proxy normalization: pu=%v norm=%q err=%v", pu, norm, err)
	}

	socksRaw := "socks5" + "://" + "127.0.0.1:1080"
	puSocks, normSocks, err := NormalizeProxyURL(socksRaw)
	if err != nil || puSocks == nil || normSocks != socksRaw {
		t.Fatalf("unexpected socks5 proxy normalization: pu=%v norm=%q err=%v", puSocks, normSocks, err)
	}

	if _, _, err := NormalizeProxyURL("ftp" + "://" + "127.0.0.1:21"); err == nil {
		t.Fatalf("expected error for unsupported ftp proxy scheme")
	}

	movie := model.Series{
		Title:         "沙丘2",
		OriginalTitle: "Dune Part Two",
		Year:          2024,
		MediaType:     "movie",
		SeriesType:    model.SeriesStandard,
	}
	ep := model.Episode{SeasonNumber: 1, EpisodeNumber: 1}
	if q := BuildEpisodeQuery(movie, ep, false); q != "Dune Part Two 2024" {
		t.Fatalf("expected movie query 'Dune Part Two 2024', got %q", q)
	}
	if !MatchesEpisode("Dune.Part.Two.2024.2160p.WEB-DL.DDP5.1.Atmos.H.265-FLUX.mkv", movie, ep) {
		t.Fatalf("expected movie release with matching title and year to match")
	}
	if MatchesEpisode("Dune.1984.1080p.BluRay.x264.mkv", movie, ep) {
		t.Fatalf("expected movie release from wrong year 1984 to be rejected")
	}
}

func TestLiveTVAndMovieProtocolsWithMockTransport(t *testing.T) {
	prevTransport := CustomTransport
	defer func() { CustomTransport = prevTransport }()

	hashA := "a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2"
	hashB := "b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3"
	hashC := "c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4"

	CustomTransport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		host := req.URL.Host
		switch host {
		case "eztvx.to":
			if req.URL.Query().Get("imdb_id") != "11280740" {
				return makeHTTPResp(200, "application/json", `{"torrents_count":1,"torrents":[{"id":1,"hash":"`+hashA+`","title":"Severance S02E01 1080p WEB H264-ETHEL","season":"2","episode":"1","seeds":320,"peers":45,"size_bytes":"1948254208","date_released_unix":1737000000}]}`), nil
			}
			return makeHTTPResp(200, "application/json", `{"torrents_count":1,"torrents":[{"id":99,"hash":"`+hashA+`","title":"Severance S02E01 2160p ATVP WEB-DL DDP5.1 Atmos-NTb","imdb_id":"11280740","season":"2","episode":"1","seeds":640,"peers":80,"size_bytes":"5368709120","date_released_unix":1737000000}]}`), nil

		case "yts.mx":
			return makeHTTPResp(200, "application/json", `{"status":"ok","data":{"movie_count":1,"movies":[{"id":10,"imdb_code":"tt15239678","title":"Dune: Part Two","title_english":"Dune: Part Two","year":2024,"torrents":[{"hash":"`+hashB+`","quality":"2160p","type":"web","seeds":910,"peers":120,"size_bytes":6442450944,"date_uploaded_unix":1715000000},{"hash":"`+hashC+`","quality":"1080p","type":"bluray","seeds":1240,"peers":95,"size_bytes":2684354560,"date_uploaded_unix":1715000000}]}]}}`), nil

		case "apibay.org":
			return makeHTTPResp(200, "application/json", `[{"id":"77123","name":"The.Last.of.Us.S02E01.2160p.MAX.WEB-DL-FLUX","info_hash":"`+strings.ToUpper(hashA)+`","leechers":"42","seeders":"815","size":"4831838208","added":"1744000000","category":"208"}]`), nil

		case "archive.org":
			return makeHTTPResp(200, "application/json", `{"response":{"numFound":1,"docs":[{"identifier":"NightOfTheLivingDead1968_HD","title":"Night of the Living Dead (1968) 1080p","item_size":1610612736,"publicdate":"2023-10-01T12:00:00Z"}]}}`), nil
		}
		return makeHTTPResp(502, "text/plain", "bad gateway"), nil
	})

	ctx := context.Background()

	// 1. EZTV with IMDb ID & proxy diagnostic badge
	eztvIdx := model.Indexer{
		ID:             "idx-eztv",
		Name:           "EZTV 欧美剧集源",
		Implementation: "EZTV",
		Protocol:       "Torrent",
		URL:            schemeHTTPS + "eztvx.to/api/get-torrents",
		HttpProxy:      "127.0.0.1:7890",
	}
	ok, _, detail, _, _ := TestConnection(ctx, eztvIdx)
	if !ok || !strings.Contains(detail, "经代理解析") {
		t.Fatalf("expected EZTV TestConnection ok with proxy badge, got ok=%v detail=%s", ok, detail)
	}
	eztvRes, err := Search(ctx, eztvIdx, SearchRequest{
		Query:   "Severance S02E01",
		ImdbID:  "tt11280740",
		Season:  2,
		Episode: 1,
		Limit:   10,
	})
	if err != nil || len(eztvRes.Releases) != 1 || eztvRes.Releases[0].Seeders != 640 || eztvRes.Releases[0].Quality != model.QualityWEBDL2160p {
		t.Fatalf("unexpected EZTV search result: err=%v res=%+v", err, eztvRes.Releases)
	}

	// 2. YTS 4K + 1080p movie parsing
	ytsIdx := model.Indexer{
		ID:             "idx-yts",
		Name:           "YTS 高清电影源",
		Implementation: "YTS",
		Protocol:       "Torrent",
		URL:            schemeHTTPS + "yts.mx/api/v2/list_movies.json",
	}
	ytsRes, err := Search(ctx, ytsIdx, SearchRequest{
		Query:     "Dune Part Two 2024",
		MediaType: "movie",
		Year:      2024,
		Limit:     10,
	})
	if err != nil || len(ytsRes.Releases) != 2 {
		t.Fatalf("expected 2 YTS releases (2160p + 1080p), got err=%v len=%d", err, len(ytsRes.Releases))
	}
	if ytsRes.Releases[0].MagnetURL == "" || !ytsRes.Releases[0].SeedersKnown {
		t.Fatalf("expected magnet URL and SeedersKnown=true on YTS release: %+v", ytsRes.Releases[0])
	}

	// 3. Apibay multi-category search
	apibayIdx := model.Indexer{
		ID:             "idx-apibay",
		Name:           "Apibay 综合影视检索",
		Implementation: "Apibay",
		Protocol:       "Torrent",
		URL:            schemeHTTPS + "apibay.org/q.php",
	}
	apiRes, err := Search(ctx, apibayIdx, SearchRequest{Query: "The Last of Us S02E01", Limit: 10})
	if err != nil || len(apiRes.Releases) != 1 || apiRes.Releases[0].Seeders != 815 {
		t.Fatalf("unexpected Apibay search result: err=%v res=%+v", err, apiRes.Releases)
	}

	// 4. Internet Archive public domain movie torrent generation
	iaIdx := model.Indexer{
		ID:             "idx-internet-archive",
		Name:           "Internet Archive 公开电影库",
		Implementation: "InternetArchive",
		Protocol:       "Torrent",
		URL:            schemeHTTPS + "archive.org/advancedsearch.php",
	}
	iaRes, err := Search(ctx, iaIdx, SearchRequest{Query: "Night of the Living Dead", Limit: 10})
	if err != nil || len(iaRes.Releases) != 1 || !strings.HasSuffix(iaRes.Releases[0].DownloadURL, "_archive.torrent") {
		t.Fatalf("unexpected InternetArchive result: err=%v res=%+v", err, iaRes.Releases)
	}
}
