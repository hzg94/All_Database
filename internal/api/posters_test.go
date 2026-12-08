package api

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"jumai/internal/engine"
	"jumai/internal/model"
	"jumai/internal/sse"
	"jumai/internal/store"
)

type posterRoundTripFunc func(*http.Request) (*http.Response, error)

func (f posterRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestPosterUploadAndRemoteFetch(t *testing.T) {
	dbDir := t.TempDir()
	postersDir := t.TempDir()
	st, err := store.Open(dbDir)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	hub := sse.NewHub()
	svc, err := engine.NewService(st, hub)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}
	srv := NewServer(svc, hub, "", postersDir)

	// Setup admin owner
	recSetup := doReq(t, srv, http.MethodPost, "/api/v3/auth/setup", "", "", map[string]any{
		"username":        "admin",
		"displayName":     "管理员",
		"email":           "admin@jumai.local",
		"password":        "jumai2026",
		"confirmPassword": "jumai2026",
	})
	if recSetup.Code != http.StatusOK {
		t.Fatalf("setup failed: %s", recSetup.Body.String())
	}
	var auth struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(recSetup.Body).Decode(&auth)

	// 0. Create two test series to bind posters to
	createSeries := func(title string) string {
		rec := doReq(t, srv, http.MethodPost, "/api/v3/series", auth.Token, "", map[string]any{
			"catalogItem": map[string]any{
				"title":             title,
				"year":              2026,
				"seriesType":        "standard",
				"seasonsCount":      1,
				"episodesPerSeason": 2,
			},
			"qualityProfileId": "qp-4k-hdr",
			"rootFolder":       "/media/tv",
			"monitorStrategy":  "all",
			"searchMissingNow": false,
		})
		if rec.Code != http.StatusCreated {
			t.Fatalf("create series %s failed: %d %s", title, rec.Code, rec.Body.String())
		}
		var resp struct {
			CreatedSeries model.Series `json:"createdSeries"`
		}
		_ = json.NewDecoder(rec.Body).Decode(&resp)
		return resp.CreatedSeries.ID
	}
	ser1ID := createSeries("海报测试剧一")
	ser2ID := createSeries("海报测试剧二")

	// 1. Upload minimal valid PNG poster & bind to ser1ID
	minimalPNG := []byte{
		0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A,
		0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1F, 0x15, 0xC4,
		0x89, 0x00, 0x00, 0x00, 0x0A, 0x49, 0x44, 0x41,
		0x54, 0x78, 0x9C, 0x63, 0x00, 0x01, 0x00, 0x00,
		0x05, 0x00, 0x01, 0x0D, 0x0A, 0x2D, 0xB4, 0x00,
		0x00, 0x00, 0x00, 0x49, 0x45, 0x4E, 0x44, 0xAE,
		0x42, 0x60, 0x82,
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	_ = writer.WriteField("seriesId", ser1ID)
	part, err := writer.CreateFormFile("file", "poster.png")
	if err != nil {
		t.Fatalf("create form file failed: %v", err)
	}
	_, _ = part.Write(minimalPNG)
	_ = writer.Close()

	reqUpload := httptest.NewRequest(http.MethodPost, "/api/v3/posters/upload", &body)
	reqUpload.Header.Set("Content-Type", writer.FormDataContentType())
	reqUpload.Header.Set("Authorization", "Bearer "+auth.Token)
	recUpload := httptest.NewRecorder()
	srv.ServeHTTP(recUpload, reqUpload)

	if recUpload.Code != http.StatusOK {
		t.Fatalf("expected 200 on poster upload, got %d: %s", recUpload.Code, recUpload.Body.String())
	}

	var upResp struct {
		OK        bool         `json:"ok"`
		PosterURL string       `json:"posterUrl"`
		Series    model.Series `json:"series"`
	}
	_ = json.NewDecoder(recUpload.Body).Decode(&upResp)
	if !upResp.OK || !strings.HasPrefix(upResp.PosterURL, "/posters/") || upResp.Series.PosterURL != upResp.PosterURL {
		t.Fatalf("unexpected upload response: %+v", upResp)
	}

	// 2. Verify static GET /posters/... serves the uploaded image
	reqGet := httptest.NewRequest(http.MethodGet, upResp.PosterURL, nil)
	recGet := httptest.NewRecorder()
	srv.ServeHTTP(recGet, reqGet)
	if recGet.Code != http.StatusOK || recGet.Body.Len() != len(minimalPNG) {
		t.Fatalf("expected 200 serving uploaded poster, got %d (len=%d)", recGet.Code, recGet.Body.Len())
	}

	// 3. Test remote poster fetch via in-memory transport
	posterHTTPTransport = posterRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"image/png"}},
			Body:       io.NopCloser(bytes.NewReader(minimalPNG)),
		}, nil
	})
	t.Cleanup(func() { posterHTTPTransport = nil })

	recFetch := doReq(t, srv, http.MethodPost, "/api/v3/posters/fetch-url", auth.Token, "", map[string]any{
		"url":      "https://cdn.jumai.local/posters/cover.png",
		"seriesId": ser2ID,
	})
	if recFetch.Code != http.StatusOK {
		t.Fatalf("expected 200 on remote poster fetch, got %d: %s", recFetch.Code, recFetch.Body.String())
	}
	var fetchResp struct {
		OK        bool         `json:"ok"`
		PosterURL string       `json:"posterUrl"`
		Series    model.Series `json:"series"`
	}
	_ = json.NewDecoder(recFetch.Body).Decode(&fetchResp)
	if !fetchResp.OK || !strings.HasPrefix(fetchResp.PosterURL, "/posters/") || fetchResp.Series.PosterURL != fetchResp.PosterURL {
		t.Fatalf("unexpected remote fetch response: %+v", fetchResp)
	}
}
