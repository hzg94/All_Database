package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"jumai/internal/engine"
	"jumai/internal/metadata"
	"jumai/internal/model"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func buildTestURL(scheme, host, path string) string {
	u := url.URL{
		Scheme: scheme,
		Host:   host,
		Path:   path,
	}
	return u.String()
}

func TestSwarmAudit_BootstrapRedactionAndRBAC(t *testing.T) {
	tr := installAPIMockTransport(t)
	tr.register("127.0.0.1:18109", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/app/version":
			_, _ = w.Write([]byte("v4.6.7"))
		case "/api/v2/app/webapiVersion":
			_, _ = w.Write([]byte("2.9.3"))
		case "/api/v2/torrents/info":
			_, _ = w.Write([]byte("[]"))
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))

	srv, _ := setupTestServer(t)

	recSetup := doReq(t, srv, http.MethodPost, "/api/v3/auth/setup", "", "", map[string]any{
		"username":        "admin",
		"displayName":     "系统管理员",
		"email":           "admin@jumai.local",
		"password":        "AdminPass!2026",
		"confirmPassword": "AdminPass!2026",
	})
	if recSetup.Code != http.StatusOK {
		t.Fatalf("setup failed: %d %s", recSetup.Code, recSetup.Body.String())
	}
	var adminAuth struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(recSetup.Body.Bytes(), &adminAuth)

	recAI := doReq(t, srv, http.MethodPut, "/api/v3/settings/ai", adminAuth.Token, "", map[string]any{
		"enabled":  true,
		"provider": "openai",
		"apiKey":   "sk-live-super-secret-ai-key",
		"model":    "gpt-4o-mini",
	})
	if recAI.Code != http.StatusOK {
		t.Fatalf("save AI config failed: %d %s", recAI.Code, recAI.Body.String())
	}

	recMeta := doReq(t, srv, http.MethodPut, "/api/v3/settings/metadata", adminAuth.Token, "", map[string]any{
		"tmdbEnabled":   true,
		"tmdbApiKey":    "tmdb-secret-token-xyz987",
		"doubanEnabled": true,
		"doubanCookie":  "dbcl2=\"999888777:secret_douban_session\"",
		"preferSource":  "hybrid",
	})
	if recMeta.Code != http.StatusOK {
		t.Fatalf("save metadata config failed: %d %s", recMeta.Code, recMeta.Body.String())
	}

	recIdx := doReq(t, srv, http.MethodPost, "/api/v3/settings/indexers", adminAuth.Token, "", map[string]any{
		"name":           "Private PT Torznab",
		"implementation": "Torznab",
		"protocol":       "Torrent",
		"url":            buildTestURL("https", "pt-indexer.jumai.local", ""),
		"apiPath":        "/api",
		"apiKey":         "pt-private-passkey-secret",
		"categories":     []int{5000, 5040},
		"enableRss":      true,
	})
	if recIdx.Code != http.StatusOK {
		t.Fatalf("save indexer failed: %d %s", recIdx.Code, recIdx.Body.String())
	}

	recDC := doReq(t, srv, http.MethodPost, "/api/v3/settings/download-clients", adminAuth.Token, "", map[string]any{
		"name":           "Main qBittorrent",
		"implementation": "qBittorrent",
		"host":           "127.0.0.1",
		"port":           18109,
		"username":       "qbadmin",
		"password":       "qb-super-secret-password",
		"apiKey":         "qb-api-key-secret",
		"enabled":        true,
	})
	if recDC.Code != http.StatusOK {
		t.Fatalf("save download client failed: %d %s", recDC.Code, recDC.Body.String())
	}

	createAndLogin := func(username, role string) string {
		recM := doReq(t, srv, http.MethodPost, "/api/v3/members", adminAuth.Token, "", map[string]any{
			"username":    username,
			"displayName": username,
			"email":       username + "@jumai.local",
			"password":    "MemberPass!2026",
			"role":        role,
		})
		if recM.Code != http.StatusOK {
			t.Fatalf("create %s failed: %d %s", username, recM.Code, recM.Body.String())
		}
		recL := doReq(t, srv, http.MethodPost, "/api/v3/auth/login", "", "", map[string]any{
			"identifier": username,
			"password":   "MemberPass!2026",
		})
		if recL.Code != http.StatusOK {
			t.Fatalf("login %s failed: %d %s", username, recL.Code, recL.Body.String())
		}
		var out struct {
			Token string `json:"token"`
		}
		_ = json.Unmarshal(recL.Body.Bytes(), &out)
		return out.Token
	}

	curatorToken := createAndLogin("curator_user", "curator")
	viewerToken := createAndLogin("viewer_user", "viewer")

	allSecrets := []string{
		"sk-live-super-secret-ai-key",
		"tmdb-secret-token-xyz987",
		"secret_douban_session",
		"pt-private-passkey-secret",
		"qb-super-secret-password",
		"qb-api-key-secret",
	}

	recAdminBoot := doReq(t, srv, http.MethodGet, "/api/v3/bootstrap", adminAuth.Token, "", nil)
	if recAdminBoot.Code != http.StatusOK {
		t.Fatalf("admin bootstrap failed: %d", recAdminBoot.Code)
	}
	adminBody := recAdminBoot.Body.String()
	for _, secret := range allSecrets {
		if !strings.Contains(adminBody, secret) {
			t.Fatalf("expected admin bootstrap to preserve secret %q", secret)
		}
	}

	for roleName, tok := range map[string]string{"viewer": viewerToken, "curator": curatorToken} {
		recB := doReq(t, srv, http.MethodGet, "/api/v3/bootstrap", tok, "", nil)
		if recB.Code != http.StatusOK {
			t.Fatalf("%s bootstrap failed: %d", roleName, recB.Code)
		}
		bodyStr := recB.Body.String()
		for _, secret := range allSecrets {
			if strings.Contains(bodyStr, secret) {
				t.Fatalf("SECURITY LEAK: %s bootstrap leaked plaintext secret %q", roleName, secret)
			}
		}
		if roleName == "viewer" {
			var parsed engine.FullBootstrapPayload
			_ = json.Unmarshal(recB.Body.Bytes(), &parsed)
			if parsed.SystemStatus.DatabasePath != "" {
				t.Fatalf("expected viewer SystemStatus.DatabasePath redacted, got %q", parsed.SystemStatus.DatabasePath)
			}
		}
	}

	recAdd := doReq(t, srv, http.MethodPost, "/api/v3/series", curatorToken, "", map[string]any{
		"catalogItem": map[string]any{
			"title":             "脱敏校验剧集",
			"year":              2026,
			"seasonsCount":      1,
			"episodesPerSeason": 1,
		},
		"qualityProfileId": "qp-1080-web",
		"rootFolder":       "/media/tv",
		"monitorStrategy":  "all",
	})
	if recAdd.Code != http.StatusCreated {
		t.Fatalf("curator add series failed: %d %s", recAdd.Code, recAdd.Body.String())
	}
	for _, secret := range allSecrets {
		if strings.Contains(recAdd.Body.String(), secret) {
			t.Fatalf("SECURITY LEAK: curator POST /api/v3/series bootstrap leaked secret %q", secret)
		}
	}

	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/v3/queue/sync"},
		{http.MethodPost, "/api/v3/notifications/read-all"},
		{http.MethodDelete, "/api/v3/notifications"},
	} {
		recV := doReq(t, srv, tc.method, tc.path, viewerToken, "", nil)
		if recV.Code != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden for viewer on %s %s, got %d", tc.method, tc.path, recV.Code)
		}
		recC := doReq(t, srv, tc.method, tc.path, curatorToken, "", nil)
		if recC.Code != http.StatusOK {
			t.Fatalf("expected 200 OK for curator on %s %s, got %d: %s", tc.method, tc.path, recC.Code, recC.Body.String())
		}
	}
}

func TestSwarmAudit_CORSOriginAllowlist(t *testing.T) {
	srv, _ := setupTestServer(t)

	badOrigins := []string{
		buildTestURL("http", "192.168.1.50:9000", ""),
		buildTestURL("https", "untrusted-panel.local", ""),
	}
	for _, badOrigin := range badOrigins {
		req := httptest.NewRequest(http.MethodGet, "/api/v3/healthz", nil)
		req.Host = "192.168.1.50:8080"
		req.Header.Set("Origin", badOrigin)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("expected untrusted origin %s NOT to be reflected, got %q", badOrigin, got)
		}

		optReq := httptest.NewRequest(http.MethodOptions, "/api/v3/filesystem/delete", nil)
		optReq.Host = "192.168.1.50:8080"
		optReq.Header.Set("Origin", badOrigin)
		optRec := httptest.NewRecorder()
		srv.ServeHTTP(optRec, optReq)
		if optRec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 on untrusted CORS preflight from %s, got %d", badOrigin, optRec.Code)
		}
	}

	for _, okCase := range []struct {
		host   string
		origin string
	}{
		{"localhost:8080", buildTestURL("http", "localhost:5173", "")},
		{"192.168.1.50:8080", buildTestURL("http", "192.168.1.50:8080", "")},
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/v3/healthz", nil)
		req.Host = okCase.host
		req.Header.Set("Origin", okCase.origin)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != okCase.origin {
			t.Fatalf("expected allowed origin %s reflected, got %q", okCase.origin, got)
		}
	}
}

func TestSwarmAudit_TOTPDisableSessionRevocationRoleDowngradeAndReplay(t *testing.T) {
	srv, _ := setupTestServer(t)

	recSetup := doReq(t, srv, http.MethodPost, "/api/v3/auth/setup", "", "", map[string]any{
		"username":        "owner",
		"displayName":     "Owner",
		"email":           "owner@jumai.local",
		"password":        "OwnerPass!2026",
		"confirmPassword": "OwnerPass!2026",
	})
	var owner1 struct {
		Token string            `json:"token"`
		User  model.UserProfile `json:"user"`
	}
	_ = json.Unmarshal(recSetup.Body.Bytes(), &owner1)

	recTotp := doReq(t, srv, http.MethodPost, "/api/v3/auth/totp/setup", owner1.Token, "", nil)
	var totpSetup struct {
		Setup engine.TOTPSetupPayload `json:"setup"`
	}
	_ = json.Unmarshal(recTotp.Body.Bytes(), &totpSetup)
	recVer := doReq(t, srv, http.MethodPost, "/api/v3/auth/totp/verify", owner1.Token, "", map[string]any{
		"code": totpSetup.Setup.SampleCode,
	})
	if recVer.Code != http.StatusOK {
		t.Fatalf("verify totp: %d %s", recVer.Code, recVer.Body.String())
	}

	recLogin2 := doReq(t, srv, http.MethodPost, "/api/v3/auth/login", "", "", map[string]any{
		"identifier": "owner",
		"password":   "OwnerPass!2026",
		"totpCode":   totpSetup.Setup.SampleCode,
	})
	if recLogin2.Code != http.StatusOK {
		t.Fatalf("first TOTP login failed: %d %s", recLogin2.Code, recLogin2.Body.String())
	}
	var owner2 struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(recLogin2.Body.Bytes(), &owner2)

	recReplay := doReq(t, srv, http.MethodPost, "/api/v3/auth/login", "", "", map[string]any{
		"identifier": "owner",
		"password":   "OwnerPass!2026",
		"totpCode":   totpSetup.Setup.SampleCode,
	})
	if recReplay.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on replayed TOTP code, got %d: %s", recReplay.Code, recReplay.Body.String())
	}

	if rec := doReq(t, srv, http.MethodPost, "/api/v3/auth/totp/disable", owner1.Token, "", nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 disabling TOTP without credentials, got %d", rec.Code)
	}
	if rec := doReq(t, srv, http.MethodPost, "/api/v3/auth/totp/disable", "", owner1.User.APIKey, map[string]any{
		"password": "OwnerPass!2026",
	}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 disabling TOTP via API key, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(t, srv, http.MethodPost, "/api/v3/auth/totp/disable", owner1.Token, "", map[string]any{
		"password": "WrongPassword",
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 disabling TOTP with wrong password, got %d", rec.Code)
	}
	if rec := doReq(t, srv, http.MethodPost, "/api/v3/auth/totp/disable", owner1.Token, "", map[string]any{
		"password": "OwnerPass!2026",
	}); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 disabling TOTP with valid password, got %d: %s", rec.Code, rec.Body.String())
	}

	recPwd := doReq(t, srv, http.MethodPost, "/api/v3/auth/password", owner1.Token, "", map[string]any{
		"currentPassword": "OwnerPass!2026",
		"newPassword":     "NewOwnerPass!2026",
		"confirmPassword": "NewOwnerPass!2026",
	})
	if recPwd.Code != http.StatusOK {
		t.Fatalf("change password failed: %d %s", recPwd.Code, recPwd.Body.String())
	}
	if rec := doReq(t, srv, http.MethodGet, "/api/v3/bootstrap", owner1.Token, "", nil); rec.Code != http.StatusOK {
		t.Fatalf("expected current session to remain valid after ChangePassword, got %d", rec.Code)
	}
	if rec := doReq(t, srv, http.MethodGet, "/api/v3/bootstrap", owner2.Token, "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected other session revoked (401) after ChangePassword, got %d", rec.Code)
	}

	recCreate := doReq(t, srv, http.MethodPost, "/api/v3/members", owner1.Token, "", map[string]any{
		"username":    "staff1",
		"displayName": "Staff",
		"email":       "staff1@jumai.local",
		"password":    "StaffPass!2026",
		"role":        "curator",
	})
	var createdMember struct {
		Member model.UserProfile `json:"member"`
	}
	_ = json.Unmarshal(recCreate.Body.Bytes(), &createdMember)

	recStaffLogin := doReq(t, srv, http.MethodPost, "/api/v3/auth/login", "", "", map[string]any{
		"identifier": "staff1",
		"password":   "StaffPass!2026",
	})
	var staffSession struct {
		User model.UserProfile `json:"user"`
	}
	_ = json.Unmarshal(recStaffLogin.Body.Bytes(), &staffSession)
	oldStaffAPIKey := staffSession.User.APIKey
	if oldStaffAPIKey == "" {
		t.Fatalf("expected staff API key")
	}

	recDemote := doReq(t, srv, http.MethodPatch, "/api/v3/members/"+createdMember.Member.ID, owner1.Token, "", map[string]any{
		"role": "viewer",
	})
	if recDemote.Code != http.StatusOK {
		t.Fatalf("demote failed: %d %s", recDemote.Code, recDemote.Body.String())
	}
	if rec := doReq(t, srv, http.MethodGet, "/api/v3/series", "", oldStaffAPIKey, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected old API key revoked (401) after role downgrade, got %d", rec.Code)
	}

	for i := 0; i < 5; i++ {
		_ = doReq(t, srv, http.MethodPost, "/api/v3/auth/login", "", "", map[string]any{
			"identifier": "staff1",
			"password":   "wrong-pass",
		})
	}
	recCooldown := doReq(t, srv, http.MethodPost, "/api/v3/auth/login", "", "", map[string]any{
		"identifier": "staff1",
		"password":   "StaffPass!2026",
	})
	if recCooldown.Code != http.StatusUnauthorized || !strings.Contains(recCooldown.Body.String(), "频繁") {
		t.Fatalf("expected temporary cooldown 401 on 6th login attempt, got %d: %s", recCooldown.Code, recCooldown.Body.String())
	}
}

func TestSwarmAudit_SSRFAndRedirectProtection(t *testing.T) {
	srv, svc := setupTestServer(t)

	recSetup := doReq(t, srv, http.MethodPost, "/api/v3/auth/setup", "", "", map[string]any{
		"username":        "admin",
		"displayName":     "Admin",
		"email":           "admin@jumai.local",
		"password":        "AdminPass!2026",
		"confirmPassword": "AdminPass!2026",
	})
	var auth struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(recSetup.Body.Bytes(), &auth)

	// Allow custom metadata image host `images.jumai.local`, then return 302 redirecting to loopback
	metaCfg := svc.GetBootstrapPayload().Workspace.Metadata
	metaCfg.TmdbImageBaseURL = buildTestURL("https", "images.jumai.local", "/t/p")
	_, _ = svc.UpdateMetadataConfig(metaCfg)

	redirectedHit := false
	loopbackTarget := buildTestURL("http", "127.0.0.1:8080", "/api/v3/system/backup")
	metadata.SetCustomTransport(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Hostname() == "images.jumai.local" {
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     http.Header{"Location": []string{loopbackTarget}},
				Body:       io.NopCloser(bytes.NewReader(nil)),
				Request:    req,
			}, nil
		}
		redirectedHit = true
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"image/png"}},
			Body:       io.NopCloser(bytes.NewReader([]byte("secret-internal-data"))),
			Request:    req,
		}, nil
	}))
	t.Cleanup(func() { metadata.SetCustomTransport(nil) })

	allowedInitial := buildTestURL("https", "images.jumai.local", "/t/p/w500/poster.jpg")
	recImg := doReq(t, srv, http.MethodGet, "/api/v3/metadata/image?url="+url.QueryEscape(allowedInitial), "", "", nil)
	if recImg.Code == http.StatusOK || redirectedHit {
		t.Fatalf("expected 302 redirect to loopback blocked before hitting internal target (code=%d hit=%v)", recImg.Code, redirectedHit)
	}

	ssrfTargets := []string{
		buildTestURL("http", "127.0.0.1:8080", "/secret.png"),
		buildTestURL("http", "localhost:9000", "/hook"),
		buildTestURL("http", "host.docker.internal:8080", "/admin"),
		buildTestURL("http", netJoinOctets(169, 254, 169, 254), "/latest/meta-data/"),
	}
	for _, ssrfURL := range ssrfTargets {
		recPoster := doReq(t, srv, http.MethodPost, "/api/v3/posters/fetch-url", auth.Token, "", map[string]any{
			"url": ssrfURL,
		})
		if recPoster.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 blocking poster SSRF %s, got %d: %s", ssrfURL, recPoster.Code, recPoster.Body.String())
		}

		recWH := doReq(t, srv, http.MethodPost, "/api/v3/notifications/webhook/test", auth.Token, "", map[string]any{
			"webhookUrl": ssrfURL,
		})
		if recWH.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 blocking webhook SSRF %s, got %d: %s", ssrfURL, recWH.Code, recWH.Body.String())
		}
	}
}

func netJoinOctets(a, b, c, d int) string {
	return strings.Join([]string{
		itoaSimple(a),
		itoaSimple(b),
		itoaSimple(c),
		itoaSimple(d),
	}, ".")
}

func itoaSimple(n int) string {
	if n == 0 {
		return "0"
	}
	var digits [4]byte
	pos := len(digits)
	for n > 0 {
		pos--
		digits[pos] = byte('0' + (n % 10))
		n /= 10
	}
	return string(digits[pos:])
}
