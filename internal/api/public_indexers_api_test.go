package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"jumai/internal/engine"
	"jumai/internal/indexer"
	"jumai/internal/model"
	"jumai/internal/sse"
	"jumai/internal/store"
)

type mockIndexerRoundTripper func(*http.Request) (*http.Response, error)

func (f mockIndexerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func mockResp(status int, ct, body string) *http.Response {
	h := make(http.Header)
	h.Set("Content-Type", ct)
	return &http.Response{
		StatusCode: status,
		Header:     h,
		Body:       io.NopCloser(bytes.NewBufferString(body)),
	}
}

func TestPublicIndexerPresetsProbeLoadAndNoForcedRefill(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatalf("open store failed: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	hub := sse.NewHub()
	svc, err := engine.NewService(st, hub)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	srv := NewServer(svc, hub, "", "")

	recSetup := doReq(t, srv, http.MethodPost, "/api/v3/auth/setup", "", "", map[string]any{
		"username":        "admin",
		"displayName":     "管理员",
		"email":           "admin@jumai.local",
		"password":        "JumaiTest!2026",
		"confirmPassword": "JumaiTest!2026",
		"rememberMe":      true,
	})
	if recSetup.Code != http.StatusOK {
		t.Fatalf("setup failed: %d %s", recSetup.Code, recSetup.Body.String())
	}
	var auth struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(recSetup.Body.Bytes(), &auth)

	// 1. Fresh instance must NOT have fake pre-stuffed indexers
	if got := len(svc.GetBootstrapPayload().Workspace.Indexers); got != 0 {
		t.Fatalf("expected 0 pre-stuffed indexers on fresh setup, got %d", got)
	}

	// 2. GET /api/v3/settings/indexers/public-presets returns 13 presets across tv/movie/all/anime with unverified status
	recPresets := doReq(t, srv, http.MethodGet, "/api/v3/settings/indexers/public-presets", auth.Token, "", nil)
	if recPresets.Code != http.StatusOK {
		t.Fatalf("GET public-presets failed: %d %s", recPresets.Code, recPresets.Body.String())
	}
	var presetsResp struct {
		OK      bool                        `json:"ok"`
		Presets []model.PublicIndexerPreset `json:"presets"`
	}
	_ = json.Unmarshal(recPresets.Body.Bytes(), &presetsResp)
	if !presetsResp.OK || len(presetsResp.Presets) < 13 {
		t.Fatalf("expected >= 13 public presets, got %d", len(presetsResp.Presets))
	}
	catSeen := map[string]bool{}
	for _, p := range presetsResp.Presets {
		catSeen[p.Category] = true
		if p.Indexer.Status != "unverified" {
			t.Fatalf("expected preset %s status=unverified, got %s", p.ID, p.Indexer.Status)
		}
	}
	for _, wantCat := range []string{"tv", "movie", "all", "anime"} {
		if !catSeen[wantCat] {
			t.Fatalf("missing preset category %s in %+v", wantCat, catSeen)
		}
	}

	// Install deterministic HTTP transport simulating EZTV & Mikan online, YTS offline (HTTP 503)
	prevTr := indexer.CustomTransport
	t.Cleanup(func() { indexer.CustomTransport = prevTr })

	sampleHash := "d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5"
	indexer.CustomTransport = mockIndexerRoundTripper(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Host {
		case "eztvx.to":
			return mockResp(200, "application/json", `{"torrents_count":1,"torrents":[{"id":1,"hash":"`+sampleHash+`","title":"Shogun S01E01 2160p WEB-DL","season":"1","episode":"1","seeds":420,"peers":31,"size_bytes":"4294967296","date_released_unix":1730000000}]}`), nil
		case "mikanani.me":
			return mockResp(200, "application/rss+xml", `<?xml version="1.0" encoding="utf-8"?><rss version="2.0"><channel><title>Mikan</title><item><guid>mk-1</guid><title>[LoliHouse] 测试新番 - 01 [WebRip 1080p]</title></item></channel></rss>`), nil
		default:
			return mockResp(503, "text/plain", "service temporarily unavailable"), nil
		}
	})

	// 3. POST /api/v3/settings/indexers/public-presets/probe (non-persisting pre-check)
	recProbe := doReq(t, srv, http.MethodPost, "/api/v3/settings/indexers/public-presets/probe", auth.Token, "", map[string]any{
		"presetIds":  []string{"idx-eztv", "idx-yts", "idx-mikan"},
		"httpProxy":  "127.0.0.1:7890",
		"proxyScope": "recommended",
	})
	if recProbe.Code != http.StatusOK {
		t.Fatalf("POST public-presets/probe failed: %d %s", recProbe.Code, recProbe.Body.String())
	}
	var probeResp struct {
		OK          bool                              `json:"ok"`
		OnlineCount int                               `json:"onlineCount"`
		TotalCount  int                               `json:"totalCount"`
		Outcomes    []model.PublicIndexerProbeOutcome `json:"outcomes"`
	}
	_ = json.Unmarshal(recProbe.Body.Bytes(), &probeResp)
	if !probeResp.OK || probeResp.TotalCount != 3 || probeResp.OnlineCount != 2 {
		t.Fatalf("expected 2/3 online in probe, got %+v", probeResp)
	}
	if len(svc.GetBootstrapPayload().Workspace.Indexers) != 0 {
		t.Fatalf("expected non-persisting probe to leave workspace indexers empty")
	}

	// 4. POST /api/v3/settings/indexers/public-presets/load imports selected sources with real live status & smart proxy assignment
	recLoad := doReq(t, srv, http.MethodPost, "/api/v3/settings/indexers/public-presets/load", auth.Token, "", map[string]any{
		"presetIds":  []string{"idx-eztv", "idx-yts", "idx-mikan"},
		"httpProxy":  "127.0.0.1:7890",
		"proxyScope": "recommended",
		"probeLive":  true,
	})
	if recLoad.Code != http.StatusOK {
		t.Fatalf("POST public-presets/load failed: %d %s", recLoad.Code, recLoad.Body.String())
	}
	var loadResp struct {
		OK           bool                              `json:"ok"`
		AddedCount   int                               `json:"addedCount"`
		UpdatedCount int                               `json:"updatedCount"`
		OnlineCount  int                               `json:"onlineCount"`
		Outcomes     []model.PublicIndexerProbeOutcome `json:"outcomes"`
		Bootstrap    struct {
			Workspace model.WorkspaceSnapshot `json:"workspace"`
		} `json:"bootstrap"`
	}
	_ = json.Unmarshal(recLoad.Body.Bytes(), &loadResp)
	if loadResp.AddedCount != 3 || loadResp.UpdatedCount != 0 || loadResp.OnlineCount != 2 {
		t.Fatalf("expected added=3 updated=0 online=2, got added=%d updated=%d online=%d", loadResp.AddedCount, loadResp.UpdatedCount, loadResp.OnlineCount)
	}

	byID := map[string]model.Indexer{}
	for _, ix := range loadResp.Bootstrap.Workspace.Indexers {
		byID[ix.ID] = ix
	}
	if byID["idx-eztv"].Status != "online" || byID["idx-eztv"].HttpProxy == "" || byID["idx-eztv"].LastCheckedAt == "" {
		t.Fatalf("expected idx-eztv online with smart proxy and LastCheckedAt, got %+v", byID["idx-eztv"])
	}
	if byID["idx-yts"].Status != "offline" || byID["idx-yts"].HttpProxy == "" {
		t.Fatalf("expected unreachable idx-yts to be persisted as offline (never fake online), got %+v", byID["idx-yts"])
	}
	if byID["idx-mikan"].Status != "online" || byID["idx-mikan"].HttpProxy != "" {
		t.Fatalf("expected domestic idx-mikan online without proxy under recommended scope, got %+v", byID["idx-mikan"])
	}

	// 5. Re-importing an existing preset updates proxyScope="none" and increments updatedCount
	recReload := doReq(t, srv, http.MethodPost, "/api/v3/settings/indexers/public-presets/load", auth.Token, "", map[string]any{
		"presetIds":  []string{"idx-eztv"},
		"httpProxy":  "",
		"proxyScope": "none",
		"probeLive":  true,
	})
	if recReload.Code != http.StatusOK {
		t.Fatalf("re-import failed: %d %s", recReload.Code, recReload.Body.String())
	}
	var reloadResp struct {
		AddedCount   int `json:"addedCount"`
		UpdatedCount int `json:"updatedCount"`
		Bootstrap    struct {
			Workspace model.WorkspaceSnapshot `json:"workspace"`
		} `json:"bootstrap"`
	}
	_ = json.Unmarshal(recReload.Body.Bytes(), &reloadResp)
	if reloadResp.AddedCount != 0 || reloadResp.UpdatedCount != 1 {
		t.Fatalf("expected added=0 updated=1 on re-import, got added=%d updated=%d", reloadResp.AddedCount, reloadResp.UpdatedCount)
	}
	for _, ix := range reloadResp.Bootstrap.Workspace.Indexers {
		if ix.ID == "idx-eztv" && ix.HttpProxy != "" {
			t.Fatalf("expected idx-eztv proxy cleared under proxyScope=none, got %q", ix.HttpProxy)
		}
	}
}
