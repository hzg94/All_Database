package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"jumai/internal/engine"
	"jumai/internal/metadata"
	"jumai/internal/model"
	"jumai/internal/sse"
)

type ctxKey string

const (
	ctxUserKey      ctxKey = "user"
	ctxTokenHashKey ctxKey = "tokenHash"
	sessionCookie          = "jumai_session"
)

type Server struct {
	svc        *engine.Service
	hub        *sse.Hub
	webDistDir string
	postersDir string
	mux        *http.ServeMux
}

func NewServer(svc *engine.Service, hub *sse.Hub, webDistDir, postersDir string) *Server {
	s := &Server{
		svc:        svc,
		hub:        hub,
		webDistDir: webDistDir,
		postersDir: postersDir,
		mux:        http.NewServeMux(),
	}
	s.registerRoutes()
	return s
}

func isLoopbackEndpointHost(h string) bool {
	clean := strings.ToLower(strings.TrimSpace(h))
	if hostOnly, _, err := net.SplitHostPort(clean); err == nil {
		clean = hostOnly
	}
	clean = strings.Trim(clean, "[]")
	return clean == "localhost" || clean == "127.0.0.1" || clean == "::1"
}

func isAllowedCORSOrigin(origin, reqHost string) bool {
	u, err := url.Parse(strings.TrimSpace(origin))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, strings.TrimSpace(reqHost)) {
		return true
	}
	if isLoopbackEndpointHost(u.Host) && isLoopbackEndpointHost(reqHost) {
		port := u.Port()
		if port == "5173" || port == "4173" {
			return true
		}
	}
	if rawAllow := strings.TrimSpace(os.Getenv("JUMAI_CORS_ORIGINS")); rawAllow != "" {
		trimmedOrigin := strings.TrimRight(strings.TrimSpace(origin), "/")
		for _, item := range strings.Split(rawAllow, ",") {
			cand := strings.TrimRight(strings.TrimSpace(item), "/")
			if cand != "" && strings.EqualFold(cand, trimmedOrigin) {
				return true
			}
		}
	}
	return false
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin != "" {
		w.Header().Add("Vary", "Origin")
		if isAllowedCORSOrigin(origin, r.Host) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Api-Key")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		} else if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusForbidden)
			return
		}
	}
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.mux.ServeHTTP(w, r)
}

func extractToken(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		return c.Value
	}
	if t := r.URL.Query().Get("token"); t != "" {
		return t
	}
	return ""
}

func extractAPIKey(r *http.Request) string {
	if k := r.Header.Get("X-Api-Key"); k != "" {
		return k
	}
	return r.URL.Query().Get("apikey")
}

func extractClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return host
	}
	if r.RemoteAddr != "" {
		return r.RemoteAddr
	}
	return "127.0.0.1"
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	code := "INTERNAL_ERROR"
	switch {
	case errors.Is(err, engine.ErrTOTPRequired):
		status = http.StatusUnauthorized
		code = "TOTP_REQUIRED"
		writeJSON(w, status, map[string]any{
			"ok":           false,
			"code":         code,
			"totpRequired": true,
			"error":        "当前账号已开启两步验证，请输入 6 位动态口令",
		})
		return
	case errors.Is(err, engine.ErrUnauthorized):
		status = http.StatusUnauthorized
		code = "UNAUTHORIZED"
	case errors.Is(err, engine.ErrForbidden):
		status = http.StatusForbidden
		code = "FORBIDDEN"
	case errors.Is(err, engine.ErrNotFound):
		status = http.StatusNotFound
		code = "NOT_FOUND"
	case errors.Is(err, engine.ErrConflict):
		status = http.StatusConflict
		code = "CONFLICT"
	case errors.Is(err, engine.ErrValidation):
		status = http.StatusBadRequest
		code = "VALIDATION_ERROR"
	}

	msg := err.Error()
	for _, prefix := range []string{
		engine.ErrValidation.Error() + ": ",
		engine.ErrConflict.Error() + ": ",
		engine.ErrUnauthorized.Error() + ": ",
		engine.ErrForbidden.Error() + ": ",
	} {
		msg = strings.TrimPrefix(msg, prefix)
	}
	writeJSON(w, status, map[string]any{
		"ok":    false,
		"code":  code,
		"error": msg,
	})
}

func decodeOptionalJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return nil
	}
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return fmt.Errorf("%w: JSON 格式解析失败", engine.ErrValidation)
	}
	return nil
}

func parseOptionalBoolQuery(r *http.Request, key string) (*bool, error) {
	q := r.URL.Query()
	if !q.Has(key) {
		return nil, nil
	}
	raw := strings.TrimSpace(strings.ToLower(q.Get(key)))
	if raw == "" {
		return nil, nil
	}
	switch raw {
	case "true", "1", "yes":
		v := true
		return &v, nil
	case "false", "0", "no":
		v := false
		return &v, nil
	default:
		return nil, fmt.Errorf("%w: 无效的布尔参数 %s=%s", engine.ErrValidation, key, raw)
	}
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 16<<20))
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("%w: JSON 格式解析失败", engine.ErrValidation)
	}
	return nil
}

func (s *Server) requireRole(minRole model.UserRole, next http.HandlerFunc) http.HandlerFunc {
	roleWeight := map[model.UserRole]int{
		model.RoleViewer:  1,
		model.RoleCurator: 2,
		model.RoleAdmin:   3,
	}
	return func(w http.ResponseWriter, r *http.Request) {
		user, tokenHash, err := s.svc.AuthenticateRequest(extractToken(r), extractAPIKey(r))
		if err != nil {
			writeError(w, err)
			return
		}
		if roleWeight[user.Role] < roleWeight[minRole] {
			writeError(w, fmt.Errorf("%w: 需要 %s 或更高权限才能执行该操作", engine.ErrForbidden, minRole))
			return
		}
		ctx := context.WithValue(r.Context(), ctxUserKey, user)
		ctx = context.WithValue(ctx, ctxTokenHashKey, tokenHash)
		next(w, r.WithContext(ctx))
	}
}

func currentUser(r *http.Request) (*model.UserProfile, string) {
	u, _ := r.Context().Value(ctxUserKey).(*model.UserProfile)
	th, _ := r.Context().Value(ctxTokenHashKey).(string)
	return u, th
}

func (s *Server) bootstrapForRequest(r *http.Request) engine.FullBootstrapPayload {
	u, _ := currentUser(r)
	role := model.RoleViewer
	if u != nil && u.Role != "" {
		role = u.Role
	}
	return s.svc.GetBootstrapPayloadForRole(role)
}

func setSessionCookie(w http.ResponseWriter, token string, remember bool) {
	c := &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
	if remember {
		c.MaxAge = 30 * 24 * 3600
	}
	http.SetCookie(w, c)
}

func clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) registerRoutes() {
	// Public Health & Auth Endpoints
	s.mux.HandleFunc("GET /api/v3/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "service": "jumai"})
	})

	s.mux.HandleFunc("GET /api/v3/auth/status", func(w http.ResponseWriter, r *http.Request) {
		st := s.svc.GetAuthStatus(extractToken(r))
		writeJSON(w, http.StatusOK, st)
	})

	s.mux.HandleFunc("POST /api/v3/auth/setup", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			engine.SetupOwnerInput
			RememberMe bool `json:"rememberMe"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		user, token, err := s.svc.SetupOwner(req.SetupOwnerInput, r.UserAgent(), extractClientIP(r))
		if err != nil {
			writeError(w, err)
			return
		}
		setSessionCookie(w, token, req.RememberMe)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"user":  user,
			"token": token,
		})
	})

	s.mux.HandleFunc("POST /api/v3/auth/login", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			engine.LoginInput
			RememberMe bool `json:"rememberMe"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		user, token, err := s.svc.Login(req.LoginInput, r.UserAgent(), extractClientIP(r))
		if err != nil {
			writeError(w, err)
			return
		}
		setSessionCookie(w, token, req.RememberMe)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"user":  user,
			"token": token,
		})
	})

	s.mux.HandleFunc("POST /api/v3/auth/logout", s.requireRole(model.RoleViewer, func(w http.ResponseWriter, r *http.Request) {
		u, th := currentUser(r)
		_ = s.svc.Logout(u.ID, th)
		clearSessionCookie(w)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	// Profile, Security, TOTP, API Key, Sessions & Members
	s.mux.HandleFunc("PATCH /api/v3/auth/profile", s.requireRole(model.RoleViewer, func(w http.ResponseWriter, r *http.Request) {
		u, th := currentUser(r)
		var input engine.UpdateProfileInput
		if err := decodeJSON(r, &input); err != nil {
			writeError(w, err)
			return
		}
		updated, err := s.svc.UpdateProfile(u.ID, th, input)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "user": updated})
	}))

	s.mux.HandleFunc("POST /api/v3/auth/password", s.requireRole(model.RoleViewer, func(w http.ResponseWriter, r *http.Request) {
		u, th := currentUser(r)
		var req struct {
			CurrentPassword string `json:"currentPassword"`
			NewPassword     string `json:"newPassword"`
			ConfirmPassword string `json:"confirmPassword"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		if err := s.svc.ChangePassword(u.ID, req.CurrentPassword, req.NewPassword, req.ConfirmPassword, th); err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	s.mux.HandleFunc("POST /api/v3/auth/totp/setup", s.requireRole(model.RoleViewer, func(w http.ResponseWriter, r *http.Request) {
		u, _ := currentUser(r)
		payload, err := s.svc.BeginTOTPSetup(u.ID)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "setup": payload})
	}))

	s.mux.HandleFunc("POST /api/v3/auth/totp/verify", s.requireRole(model.RoleViewer, func(w http.ResponseWriter, r *http.Request) {
		u, th := currentUser(r)
		var req struct {
			Code string `json:"code"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		updated, err := s.svc.VerifyAndEnableTOTP(u.ID, th, req.Code)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "user": updated})
	}))

	s.mux.HandleFunc("POST /api/v3/auth/totp/disable", s.requireRole(model.RoleViewer, func(w http.ResponseWriter, r *http.Request) {
		u, th := currentUser(r)
		var req struct {
			Password string `json:"password"`
			Code     string `json:"code"`
		}
		if err := decodeOptionalJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		updated, err := s.svc.DisableTOTP(u.ID, th, req.Password, req.Code)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "user": updated})
	}))

	s.mux.HandleFunc("POST /api/v3/auth/apikey/rotate", s.requireRole(model.RoleViewer, func(w http.ResponseWriter, r *http.Request) {
		u, th := currentUser(r)
		updated, err := s.svc.RotateAPIKey(u.ID, th)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "user": updated})
	}))

	s.mux.HandleFunc("DELETE /api/v3/auth/sessions/{id}", s.requireRole(model.RoleViewer, func(w http.ResponseWriter, r *http.Request) {
		u, th := currentUser(r)
		updated, err := s.svc.RevokeSession(u.ID, th, r.PathValue("id"))
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "user": updated})
	}))

	s.mux.HandleFunc("POST /api/v3/auth/reset-instance", s.requireRole(model.RoleAdmin, func(w http.ResponseWriter, r *http.Request) {
		if err := s.svc.ResetInstanceAuth(); err != nil {
			writeError(w, err)
			return
		}
		clearSessionCookie(w)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	s.mux.HandleFunc("GET /api/v3/members", s.requireRole(model.RoleAdmin, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "members": s.svc.ListMembers()})
	}))

	s.mux.HandleFunc("POST /api/v3/members", s.requireRole(model.RoleAdmin, func(w http.ResponseWriter, r *http.Request) {
		var input engine.CreateMemberInput
		if err := decodeJSON(r, &input); err != nil {
			writeError(w, err)
			return
		}
		member, err := s.svc.CreateMember(input)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"member":  member,
			"members": s.svc.ListMembers(),
		})
	}))

	s.mux.HandleFunc("PATCH /api/v3/members/{id}", s.requireRole(model.RoleAdmin, func(w http.ResponseWriter, r *http.Request) {
		u, _ := currentUser(r)
		var input engine.UpdateMemberInput
		if err := decodeJSON(r, &input); err != nil {
			writeError(w, err)
			return
		}
		targetID := r.PathValue("id")
		member, err := s.svc.UpdateMember(u.ID, targetID, input)
		if err != nil {
			writeError(w, err)
			return
		}
		resp := map[string]any{
			"ok":      true,
			"member":  member,
			"members": s.svc.ListMembers(),
		}
		if u.ID == targetID {
			if st := s.svc.GetAuthStatus(extractToken(r)); st.User != nil {
				resp["currentUser"] = st.User
			}
		}
		writeJSON(w, http.StatusOK, resp)
	}))

	s.mux.HandleFunc("POST /api/v3/members/{id}/password", s.requireRole(model.RoleAdmin, func(w http.ResponseWriter, r *http.Request) {
		u, th := currentUser(r)
		var input engine.ResetMemberPasswordInput
		if err := decodeJSON(r, &input); err != nil {
			writeError(w, err)
			return
		}
		targetID := r.PathValue("id")
		member, err := s.svc.ResetMemberPassword(u.ID, th, targetID, input)
		if err != nil {
			writeError(w, err)
			return
		}
		resp := map[string]any{
			"ok":      true,
			"member":  member,
			"members": s.svc.ListMembers(),
		}
		if u.ID == targetID {
			if st := s.svc.GetAuthStatus(extractToken(r)); st.User != nil {
				resp["currentUser"] = st.User
			}
		}
		writeJSON(w, http.StatusOK, resp)
	}))

	s.mux.HandleFunc("DELETE /api/v3/members/{id}", s.requireRole(model.RoleAdmin, func(w http.ResponseWriter, r *http.Request) {
		u, _ := currentUser(r)
		if err := s.svc.DeleteMember(u.ID, r.PathValue("id")); err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "members": s.svc.ListMembers()})
	}))

	// Real-time SSE Event Stream
	s.mux.HandleFunc("GET /api/v3/events", s.requireRole(model.RoleViewer, func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")

		ch, unsub := s.hub.Subscribe()
		defer unsub()

		_, _ = fmt.Fprintf(w, "data: {\"type\":\"connected\"}\n\n")
		flusher.Flush()

		for {
			select {
			case <-r.Context().Done():
				return
			case msg, open := <-ch:
				if !open {
					return
				}
				_, _ = fmt.Fprintf(w, "data: %s\n\n", msg)
				flusher.Flush()
			}
		}
	}))

	// Bootstrap & Sonarr v3 Compatible Read Endpoints
	s.mux.HandleFunc("GET /api/v3/bootstrap", s.requireRole(model.RoleViewer, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.bootstrapForRequest(r))
	}))

	s.mux.HandleFunc("GET /api/v3/system/status", s.requireRole(model.RoleViewer, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.bootstrapForRequest(r).SystemStatus)
	}))

	s.mux.HandleFunc("GET /api/v3/series", s.requireRole(model.RoleViewer, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.bootstrapForRequest(r).Workspace.Series)
	}))

	// Series Mutations (Curator+)
	s.mux.HandleFunc("POST /api/v3/series", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var input engine.AddSeriesInput
		if err := decodeJSON(r, &input); err != nil {
			writeError(w, err)
			return
		}
		created, queued, warning, err := s.svc.AddSeriesEx(input)
		if err != nil {
			writeError(w, err)
			return
		}
		resp := map[string]any{
			"ok":            true,
			"createdSeries": created,
			"queuedCount":   queued,
			"bootstrap":     s.bootstrapForRequest(r),
		}
		if warning != "" {
			resp["warning"] = warning
		}
		writeJSON(w, http.StatusCreated, resp)
	}))

	s.mux.HandleFunc("POST /api/v3/series/mass-edit", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var input engine.MassEditSeriesInput
		if err := decodeJSON(r, &input); err != nil {
			writeError(w, err)
			return
		}
		affected, stats, err := s.svc.MassEditSeriesEx(input)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":              true,
			"affected":        affected,
			"deletedFiles":    stats.DeletedFiles,
			"deletedSidecars": stats.DeletedSidecars,
			"deletedDirs":     stats.DeletedDirs,
			"bootstrap":       s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("PATCH /api/v3/series/{id}", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var input engine.UpdateSeriesInput
		if err := decodeJSON(r, &input); err != nil {
			writeError(w, err)
			return
		}
		ser, err := s.svc.UpdateSeries(r.PathValue("id"), input)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"series":    ser,
			"bootstrap": s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("DELETE /api/v3/series/{id}", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		deleteFiles := true
		if raw := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("deleteFiles"))); raw == "false" || raw == "0" {
			deleteFiles = false
		}
		stats, err := s.svc.DeleteSeriesWithOptions(r.PathValue("id"), deleteFiles)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":              true,
			"deleteFiles":     deleteFiles,
			"deletedFiles":    stats.DeletedFiles,
			"deletedSidecars": stats.DeletedSidecars,
			"deletedDirs":     stats.DeletedDirs,
			"bootstrap":       s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("POST /api/v3/series/{id}/monitor", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		if _, err := s.svc.ToggleSeriesMonitor(r.PathValue("id")); err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bootstrap": s.bootstrapForRequest(r)})
	}))

	s.mux.HandleFunc("POST /api/v3/series/{id}/seasons/{season}/monitor", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		sn, _ := strconv.Atoi(r.PathValue("season"))
		if _, err := s.svc.ToggleSeasonMonitor(r.PathValue("id"), sn); err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bootstrap": s.bootstrapForRequest(r)})
	}))

	s.mux.HandleFunc("POST /api/v3/series/{id}/seasons/{season}/search", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		sn, _ := strconv.Atoi(r.PathValue("season"))
		cnt, err := s.svc.SearchSeasonMissing(r.PathValue("id"), sn)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"queuedCount": cnt,
			"bootstrap":   s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("POST /api/v3/series/{id}/episodes/{episodeId}/monitor", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		if _, err := s.svc.ToggleEpisodeMonitor(r.PathValue("id"), r.PathValue("episodeId")); err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bootstrap": s.bootstrapForRequest(r)})
	}))

	s.mux.HandleFunc("DELETE /api/v3/series/{id}/episodes/{episodeId}/file", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		_, stats, err := s.svc.DeleteEpisodeFileEx(r.PathValue("id"), r.PathValue("episodeId"))
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":              true,
			"deletedFiles":    stats.DeletedFiles,
			"deletedSidecars": stats.DeletedSidecars,
			"deletedDirs":     stats.DeletedDirs,
			"bootstrap":       s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("POST /api/v3/series/{id}/episodes/{episodeId}/bind", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			FilePath     string               `json:"filePath"`
			Quality      model.QualityTier    `json:"quality,omitempty"`
			ReleaseGroup string               `json:"releaseGroup,omitempty"`
			Mode         model.ManualBindMode `json:"mode,omitempty"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		res, err := s.svc.ManualBindFiles(model.ManualBindRequest{
			Mode: req.Mode,
			Items: []model.ManualBindItemInput{
				{
					FilePath:     req.FilePath,
					SeriesID:     r.PathValue("id"),
					EpisodeID:    r.PathValue("episodeId"),
					Quality:      req.Quality,
					ReleaseGroup: req.ReleaseGroup,
				},
			},
		})
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"result":    res,
			"bootstrap": s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("POST /api/v3/series/{id}/refresh", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		updated, err := s.svc.RefreshSeriesMetadata(r.PathValue("id"))
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":              true,
			"updatedEpisodes": updated,
			"bootstrap":       s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("POST /api/v3/series/{id}/match-metadata", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			CatalogItem    model.CatalogSeriesItem `json:"catalogItem"`
			OverwriteTitle bool                    `json:"overwriteTitle"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		ser, updated, err := s.svc.MatchSeriesMetadata(r.Context(), r.PathValue("id"), req.CatalogItem, req.OverwriteTitle)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":              true,
			"series":          ser,
			"updatedEpisodes": updated,
			"bootstrap":       s.bootstrapForRequest(r),
		})
	}))

	// TMDB & Douban Metadata Search, Trending, Detail, Cache Control & Allowlisted Anti-Hotlink Image Proxy
	s.mux.HandleFunc("GET /api/v3/metadata/image", func(w http.ResponseWriter, r *http.Request) {
		rawURL := strings.TrimSpace(r.URL.Query().Get("url"))
		res, err := s.svc.ProxyMetadataImageEx(r.Context(), rawURL)
		if err != nil {
			writeError(w, err)
			return
		}
		if res.ETag != "" {
			w.Header().Set("ETag", res.ETag)
		}
		if res.CacheStatus != "" {
			w.Header().Set("X-Jumai-Cache", res.CacheStatus)
		}
		cacheStats := s.svc.GetMetadataCacheStats(false)
		maxAgeSec := max(3600, cacheStats.ImageTTLDays*86400)
		w.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=%d", maxAgeSec))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if res.ETag != "" && etagMatches(r.Header.Get("If-None-Match"), res.ETag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", res.ContentType)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(res.Data)
	})

	s.mux.HandleFunc("GET /api/v3/metadata/search", s.requireRole(model.RoleViewer, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		ctx := r.Context()
		if refreshFlag, _ := parseOptionalBoolQuery(r, "refresh"); refreshFlag != nil && *refreshFlag {
			ctx = metadata.WithBypassCache(ctx)
		}
		res, err := s.svc.SearchMetadata(ctx, q.Get("q"), q.Get("source"), q.Get("mediaType"))
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"result": res,
		})
	}))

	s.mux.HandleFunc("GET /api/v3/metadata/trending", s.requireRole(model.RoleViewer, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		ctx := r.Context()
		if refreshFlag, _ := parseOptionalBoolQuery(r, "refresh"); refreshFlag != nil && *refreshFlag {
			ctx = metadata.WithBypassCache(ctx)
		}
		res, err := s.svc.TrendingMetadata(ctx, q.Get("source"), q.Get("mediaType"), q.Get("tag"))
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"result": res,
		})
	}))

	s.mux.HandleFunc("GET /api/v3/metadata/detail", s.requireRole(model.RoleViewer, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		ctx := r.Context()
		if refreshFlag, _ := parseOptionalBoolQuery(r, "refresh"); refreshFlag != nil && *refreshFlag {
			ctx = metadata.WithBypassCache(ctx)
		}
		tmdbID, _ := strconv.Atoi(q.Get("tmdbId"))
		item, err := s.svc.GetMetadataDetail(ctx, q.Get("source"), q.Get("mediaType"), tmdbID, q.Get("doubanId"))
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"item": item,
		})
	}))

	s.mux.HandleFunc("GET /api/v3/metadata/cache", s.requireRole(model.RoleViewer, func(w http.ResponseWriter, r *http.Request) {
		includeEntries := true
		if flagVal, err := parseOptionalBoolQuery(r, "entries"); err != nil {
			writeError(w, err)
			return
		} else if flagVal != nil {
			includeEntries = *flagVal
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"stats": s.svc.GetMetadataCacheStats(includeEntries),
		})
	}))

	s.mux.HandleFunc("POST /api/v3/metadata/cache/clear", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Scope string `json:"scope,omitempty"`
		}
		if err := decodeOptionalJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		res, err := s.svc.ClearMetadataCache(req.Scope)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"result":    res,
			"bootstrap": s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("POST /api/v3/metadata/cache/prune", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		res := s.svc.PruneMetadataCache()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"result":    res,
			"bootstrap": s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("POST /api/v3/metadata/cache/warm", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			IncludeStills bool `json:"includeStills,omitempty"`
		}
		if err := decodeOptionalJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		res, err := s.svc.WarmMetadataCache(r.Context(), req.IncludeStills)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"result":    res,
			"bootstrap": s.bootstrapForRequest(r),
		})
	}))

	// Releases & Search Actions
	s.mux.HandleFunc("GET /api/v3/releases", s.requireRole(model.RoleViewer, func(w http.ResponseWriter, r *http.Request) {
		seriesID := r.URL.Query().Get("seriesId")
		episodeID := r.URL.Query().Get("episodeId")
		customQuery := r.URL.Query().Get("q")
		cands, diags, effectiveQuery, err := s.svc.ListInteractiveReleasesWithQuery(seriesID, episodeID, customQuery)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"query":       effectiveQuery,
			"releases":    cands,
			"diagnostics": diags,
		})
	}))

	s.mux.HandleFunc("POST /api/v3/releases/grab", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			SeriesID  string                 `json:"seriesId"`
			EpisodeID string                 `json:"episodeId"`
			Release   model.ReleaseCandidate `json:"release"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		q, err := s.svc.GrabRelease(req.SeriesID, req.EpisodeID, req.Release)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"queueItem": q,
			"bootstrap": s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("POST /api/v3/search/episode", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			SeriesID  string `json:"seriesId"`
			EpisodeID string `json:"episodeId"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		grabbed, title, err := s.svc.AutoSearchEpisode(req.SeriesID, req.EpisodeID)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"grabbed":      grabbed,
			"releaseTitle": title,
			"bootstrap":    s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("POST /api/v3/search/series/{id}/missing", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		cnt, err := s.svc.SearchSeriesMissing(r.PathValue("id"))
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"queuedCount": cnt,
			"bootstrap":   s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("POST /api/v3/search/missing", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		cnt, err := s.svc.SearchAllMissing()
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"queuedCount": cnt,
			"bootstrap":   s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("POST /api/v3/search/cutoff", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		cnt, err := s.svc.SearchAllCutoffUnmet()
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"queuedCount": cnt,
			"bootstrap":   s.bootstrapForRequest(r),
		})
	}))

	// Queue, History & Blocklist
	s.mux.HandleFunc("POST /api/v3/queue/sync", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		synced, imported, err := s.svc.SyncDownloadQueue()
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"syncedCount":   synced,
			"importedCount": imported,
			"bootstrap":     s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("POST /api/v3/queue/{id}/pause", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		if err := s.svc.ToggleQueuePause(r.PathValue("id")); err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bootstrap": s.bootstrapForRequest(r)})
	}))

	s.mux.HandleFunc("POST /api/v3/queue/{id}/import", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		removeSource, err := parseOptionalBoolQuery(r, "removeSource")
		if err != nil {
			writeError(w, err)
			return
		}
		var req struct {
			RemoveSource *bool `json:"removeSource"`
		}
		if err := decodeOptionalJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		if req.RemoveSource != nil {
			removeSource = req.RemoveSource
		}
		if err := s.svc.CompleteQueueImportWithOptions(r.PathValue("id"), removeSource); err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bootstrap": s.bootstrapForRequest(r)})
	}))

	s.mux.HandleFunc("DELETE /api/v3/queue/{id}", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		block := r.URL.Query().Get("blocklist") == "true" || r.URL.Query().Get("blocklist") == "1"
		deleteFiles, err := parseOptionalBoolQuery(r, "deleteFiles")
		if err != nil {
			writeError(w, err)
			return
		}
		var req struct {
			Blocklist   *bool `json:"blocklist"`
			DeleteFiles *bool `json:"deleteFiles"`
		}
		if err := decodeOptionalJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		if req.Blocklist != nil {
			block = *req.Blocklist
		}
		if req.DeleteFiles != nil {
			deleteFiles = req.DeleteFiles
		}
		if err := s.svc.RemoveQueueItemWithOptions(r.PathValue("id"), block, deleteFiles); err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bootstrap": s.bootstrapForRequest(r)})
	}))

	s.mux.HandleFunc("DELETE /api/v3/history", s.requireRole(model.RoleAdmin, func(w http.ResponseWriter, r *http.Request) {
		if err := s.svc.ClearHistory(); err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bootstrap": s.bootstrapForRequest(r)})
	}))

	s.mux.HandleFunc("POST /api/v3/blocklist", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			SourceTitle string            `json:"sourceTitle"`
			Indexer     string            `json:"indexer"`
			Reason      string            `json:"reason"`
			Quality     model.QualityTier `json:"quality"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		if _, err := s.svc.AddManualBlocklistItem(req.SourceTitle, req.Indexer, req.Reason, req.Quality); err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bootstrap": s.bootstrapForRequest(r)})
	}))

	s.mux.HandleFunc("DELETE /api/v3/blocklist/{id}", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		if err := s.svc.RemoveBlocklistItem(r.PathValue("id")); err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bootstrap": s.bootstrapForRequest(r)})
	}))

	s.mux.HandleFunc("DELETE /api/v3/blocklist", s.requireRole(model.RoleAdmin, func(w http.ResponseWriter, r *http.Request) {
		if err := s.svc.ClearBlocklist(); err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bootstrap": s.bootstrapForRequest(r)})
	}))

	// System Settings CRUD (Admin)
	s.mux.HandleFunc("POST /api/v3/settings/quality-profiles", s.requireRole(model.RoleAdmin, func(w http.ResponseWriter, r *http.Request) {
		var p model.QualityProfile
		if err := decodeJSON(r, &p); err != nil {
			writeError(w, err)
			return
		}
		saved, err := s.svc.SaveQualityProfile(p)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "profile": saved, "bootstrap": s.bootstrapForRequest(r)})
	}))

	s.mux.HandleFunc("DELETE /api/v3/settings/quality-profiles/{id}", s.requireRole(model.RoleAdmin, func(w http.ResponseWriter, r *http.Request) {
		if err := s.svc.DeleteQualityProfile(r.PathValue("id")); err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bootstrap": s.bootstrapForRequest(r)})
	}))

	s.mux.HandleFunc("POST /api/v3/settings/indexers", s.requireRole(model.RoleAdmin, func(w http.ResponseWriter, r *http.Request) {
		var idx model.Indexer
		if err := decodeJSON(r, &idx); err != nil {
			writeError(w, err)
			return
		}
		saved, err := s.svc.SaveIndexer(idx)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "indexer": saved, "bootstrap": s.bootstrapForRequest(r)})
	}))

	s.mux.HandleFunc("DELETE /api/v3/settings/indexers/{id}", s.requireRole(model.RoleAdmin, func(w http.ResponseWriter, r *http.Request) {
		if err := s.svc.DeleteIndexer(r.PathValue("id")); err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bootstrap": s.bootstrapForRequest(r)})
	}))

	s.mux.HandleFunc("POST /api/v3/settings/indexers/test", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var idx model.Indexer
		if err := decodeJSON(r, &idx); err != nil {
			writeError(w, err)
			return
		}
		ok, ms, detail, resolvedURL, caps, err := s.svc.TestIndexerConfig(idx)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           ok,
			"latencyMs":    ms,
			"detail":       detail,
			"resolvedUrl":  resolvedURL,
			"capabilities": caps,
		})
	}))

	s.mux.HandleFunc("POST /api/v3/settings/indexers/test-all", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		onlineCount, totalCount, err := s.svc.TestAllIndexers()
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"onlineCount": onlineCount,
			"totalCount":  totalCount,
			"bootstrap":   s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("GET /api/v3/settings/indexers/public-presets", s.requireRole(model.RoleViewer, func(w http.ResponseWriter, r *http.Request) {
		presets := s.svc.ListPublicIndexerPresets()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"presets": presets,
		})
	}))

	s.mux.HandleFunc("POST /api/v3/settings/indexers/public-presets/probe", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			PresetIDs  []string `json:"presetIds"`
			HttpProxy  string   `json:"httpProxy"`
			ProxyScope string   `json:"proxyScope"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		outcomes, onlineCount, err := s.svc.ProbePublicIndexerPresets(req.PresetIDs, req.HttpProxy, req.ProxyScope)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"onlineCount": onlineCount,
			"totalCount":  len(outcomes),
			"outcomes":    outcomes,
		})
	}))

	s.mux.HandleFunc("POST /api/v3/settings/indexers/public-presets/load", s.requireRole(model.RoleAdmin, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			PresetIDs  []string `json:"presetIds"`
			HttpProxy  string   `json:"httpProxy"`
			ProxyScope string   `json:"proxyScope"`
			ProbeLive  *bool    `json:"probeLive"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		probeLive := true
		if req.ProbeLive != nil {
			probeLive = *req.ProbeLive
		}
		added, updated, onlineCount, outcomes, err := s.svc.LoadPublicIndexerPresets(req.PresetIDs, req.HttpProxy, req.ProxyScope, probeLive)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"addedCount":   added,
			"updatedCount": updated,
			"onlineCount":  onlineCount,
			"totalCount":   len(outcomes),
			"outcomes":     outcomes,
			"bootstrap":    s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("GET /api/v3/settings/indexers/{id}/preview", s.requireRole(model.RoleViewer, func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query().Get("q")
		releases, diag, err := s.svc.PreviewIndexer(r.PathValue("id"), query)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          diag.OK,
			"releases":    releases,
			"diagnostic":  diag,
			"bootstrap":   s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("POST /api/v3/settings/indexers/{id}/test", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		ok, ms, detail, resolvedURL, caps, err := s.svc.TestIndexer(r.PathValue("id"))
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           ok,
			"latencyMs":    ms,
			"detail":       detail,
			"resolvedUrl":  resolvedURL,
			"capabilities": caps,
			"bootstrap":    s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("POST /api/v3/settings/download-clients", s.requireRole(model.RoleAdmin, func(w http.ResponseWriter, r *http.Request) {
		var dc model.DownloadClient
		if err := decodeJSON(r, &dc); err != nil {
			writeError(w, err)
			return
		}
		saved, err := s.svc.SaveDownloadClient(dc)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "client": saved, "bootstrap": s.bootstrapForRequest(r)})
	}))

	s.mux.HandleFunc("DELETE /api/v3/settings/download-clients/{id}", s.requireRole(model.RoleAdmin, func(w http.ResponseWriter, r *http.Request) {
		if err := s.svc.DeleteDownloadClient(r.PathValue("id")); err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bootstrap": s.bootstrapForRequest(r)})
	}))

	s.mux.HandleFunc("POST /api/v3/settings/download-clients/test-config", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var dc model.DownloadClient
		if err := decodeJSON(r, &dc); err != nil {
			writeError(w, err)
			return
		}
		ok, ms, ver, detail, err := s.svc.TestDownloadClientConfig(dc)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":            ok,
			"latencyMs":     ms,
			"serverVersion": ver,
			"detail":        detail,
		})
	}))

	s.mux.HandleFunc("POST /api/v3/settings/download-clients/{id}/test", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		ok, ms, ver, detail, err := s.svc.TestDownloadClient(r.PathValue("id"))
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":            ok,
			"latencyMs":     ms,
			"serverVersion": ver,
			"detail":        detail,
			"bootstrap":     s.bootstrapForRequest(r),
		})
	}))

	// File Manager & Manual Local File Binding Endpoints
	s.mux.HandleFunc("GET /api/v3/filesystem", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		rawPath := q.Get("path")
		includeFiles := q.Get("includeFiles") == "true" || q.Get("includeFiles") == "1"
		showHidden := q.Get("showHidden") == "true" || q.Get("showHidden") == "1"
		payload := s.svc.BrowseFileSystem(rawPath, includeFiles, showHidden)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"browse": payload,
		})
	}))

	s.mux.HandleFunc("POST /api/v3/manual-bind/preview", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var req model.ManualBindPreviewRequest
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		candidates, err := s.svc.PreviewManualBind(req)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         true,
			"candidates": candidates,
		})
	}))

	s.mux.HandleFunc("POST /api/v3/manual-bind", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var req model.ManualBindRequest
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		res, err := s.svc.ManualBindFiles(req)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"result":    res,
			"bootstrap": s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("POST /api/v3/filesystem/mkdir", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ParentPath   string `json:"parentPath"`
			Name         string `json:"name"`
			Path         string `json:"path"`
			IncludeFiles bool   `json:"includeFiles"`
			ShowHidden   bool   `json:"showHidden"`
			StayInParent bool   `json:"stayInParent"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		createdPath, err := s.svc.CreateFileSystemDirectory(req.ParentPath, req.Name, req.Path)
		if err != nil {
			writeError(w, err)
			return
		}
		browseTarget := createdPath
		if req.StayInParent && strings.TrimSpace(req.ParentPath) != "" {
			browseTarget = req.ParentPath
		}
		browse := s.svc.BrowseFileSystem(browseTarget, req.IncludeFiles, req.ShowHidden)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"createdPath": createdPath,
			"browse":      browse,
		})
	}))

	s.mux.HandleFunc("POST /api/v3/filesystem/rename", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Path         string `json:"path"`
			NewName      string `json:"newName"`
			BrowsePath   string `json:"browsePath"`
			IncludeFiles bool   `json:"includeFiles"`
			ShowHidden   bool   `json:"showHidden"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		renamedPath, wsChanged, err := s.svc.RenameFileSystemEntry(req.Path, req.NewName)
		if err != nil {
			writeError(w, err)
			return
		}
		browseDir := strings.TrimSpace(req.BrowsePath)
		if browseDir == "" {
			browseDir = filepath.Dir(renamedPath)
		} else if filepath.Clean(browseDir) == filepath.Clean(req.Path) {
			browseDir = renamedPath
		}
		resp := map[string]any{
			"ok":          true,
			"renamedPath": renamedPath,
			"browse":      s.svc.BrowseFileSystem(browseDir, req.IncludeFiles, req.ShowHidden),
		}
		if wsChanged {
			resp["bootstrap"] = s.bootstrapForRequest(r)
		}
		writeJSON(w, http.StatusOK, resp)
	}))

	s.mux.HandleFunc("POST /api/v3/filesystem/transfer", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Mode         string   `json:"mode"`
			SourcePaths  []string `json:"sourcePaths"`
			DestDir      string   `json:"destDir"`
			Overwrite    bool     `json:"overwrite"`
			IncludeFiles bool     `json:"includeFiles"`
			ShowHidden   bool     `json:"showHidden"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		count, wsChanged, err := s.svc.TransferFileSystemEntries(req.Mode, req.SourcePaths, req.DestDir, req.Overwrite)
		if err != nil {
			writeError(w, err)
			return
		}
		resp := map[string]any{
			"ok":               true,
			"transferredCount": count,
			"browse":           s.svc.BrowseFileSystem(req.DestDir, req.IncludeFiles, req.ShowHidden),
		}
		if wsChanged {
			resp["bootstrap"] = s.bootstrapForRequest(r)
		}
		writeJSON(w, http.StatusOK, resp)
	}))

	s.mux.HandleFunc("POST /api/v3/filesystem/delete", s.requireRole(model.RoleAdmin, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Paths        []string `json:"paths"`
			BrowsePath   string   `json:"browsePath"`
			IncludeFiles bool     `json:"includeFiles"`
			ShowHidden   bool     `json:"showHidden"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		count, wsChanged, err := s.svc.DeleteFileSystemEntries(req.Paths)
		if err != nil {
			writeError(w, err)
			return
		}
		browseDir := strings.TrimSpace(req.BrowsePath)
		if browseDir == "" && len(req.Paths) > 0 {
			browseDir = filepath.Dir(filepath.Clean(req.Paths[0]))
		}
		resp := map[string]any{
			"ok":           true,
			"deletedCount": count,
			"browse":       s.svc.BrowseFileSystem(browseDir, req.IncludeFiles, req.ShowHidden),
		}
		if wsChanged {
			resp["bootstrap"] = s.bootstrapForRequest(r)
		}
		writeJSON(w, http.StatusOK, resp)
	}))

	s.mux.HandleFunc("POST /api/v3/filesystem/clean-folders", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			model.FolderCleanupRequest
			BrowsePath   string `json:"browsePath"`
			IncludeFiles bool   `json:"includeFiles"`
			ShowHidden   bool   `json:"showHidden"`
		}
		if err := decodeOptionalJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		res, err := s.svc.CleanRedundantFolders(req.FolderCleanupRequest)
		if err != nil {
			writeError(w, err)
			return
		}
		resp := map[string]any{
			"ok":      true,
			"result":  res,
			"summary": engine.FormatFolderCleanupSummary(res),
		}
		if browseDir := strings.TrimSpace(req.BrowsePath); browseDir != "" {
			resp["browse"] = s.svc.BrowseFileSystem(browseDir, req.IncludeFiles, req.ShowHidden)
		}
		if !req.DryRun {
			resp["bootstrap"] = s.bootstrapForRequest(r)
		}
		writeJSON(w, http.StatusOK, resp)
	}))

	s.mux.HandleFunc("POST /api/v3/settings/root-folders", s.requireRole(model.RoleAdmin, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Path            string  `json:"path"`
			TotalSpaceGB    float64 `json:"totalSpaceGB"`
			FreeSpaceGB     float64 `json:"freeSpaceGB"`
			CreateIfMissing bool    `json:"createIfMissing"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		if req.CreateIfMissing {
			if _, err := s.svc.CreateFileSystemDirectory("", "", req.Path); err != nil {
				writeError(w, err)
				return
			}
		}
		rf, err := s.svc.AddRootFolder(req.Path, req.TotalSpaceGB, req.FreeSpaceGB)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "rootFolder": rf, "bootstrap": s.bootstrapForRequest(r)})
	}))

	s.mux.HandleFunc("DELETE /api/v3/settings/root-folders/{id}", s.requireRole(model.RoleAdmin, func(w http.ResponseWriter, r *http.Request) {
		if err := s.svc.DeleteRootFolder(r.PathValue("id")); err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bootstrap": s.bootstrapForRequest(r)})
	}))

	s.mux.HandleFunc("GET /api/v3/rename", s.requireRole(model.RoleViewer, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		var seriesIDs []string
		rawIDs := strings.TrimSpace(q.Get("seriesIds"))
		if rawIDs == "" {
			rawIDs = strings.TrimSpace(q.Get("seriesId"))
		}
		if rawIDs != "" {
			for _, part := range strings.Split(rawIDs, ",") {
				if clean := strings.TrimSpace(part); clean != "" {
					seriesIDs = append(seriesIDs, clean)
				}
			}
		}
		var seasonPtr *int
		if rawSeason := strings.TrimSpace(q.Get("seasonNumber")); rawSeason != "" {
			if sn, err := strconv.Atoi(rawSeason); err == nil {
				seasonPtr = &sn
			}
		}
		scanDisk := q.Get("scanDisk") != "false" && q.Get("scanDisk") != "0"
		items := s.svc.PreviewRename(seriesIDs, seasonPtr, scanDisk)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"count": len(items),
			"items": items,
		})
	}))

	s.mux.HandleFunc("POST /api/v3/rename", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var input engine.ExecuteRenameInput
		if err := decodeJSON(r, &input); err != nil {
			writeError(w, err)
			return
		}
		res, err := s.svc.ExecuteRename(input)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"result":    res,
			"bootstrap": s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("PUT /api/v3/settings/naming", s.requireRole(model.RoleAdmin, func(w http.ResponseWriter, r *http.Request) {
		var cfg model.MediaNamingConfig
		if err := decodeJSON(r, &cfg); err != nil {
			writeError(w, err)
			return
		}
		saved, renameRes, err := s.svc.UpdateNamingConfig(cfg)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"naming":       saved,
			"renameResult": renameRes,
			"bootstrap":    s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("PUT /api/v3/settings/automation", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var cfg model.AutomationConfig
		if err := decodeJSON(r, &cfg); err != nil {
			writeError(w, err)
			return
		}
		if _, err := s.svc.UpdateAutomationConfig(cfg); err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bootstrap": s.bootstrapForRequest(r)})
	}))

	s.mux.HandleFunc("PUT /api/v3/settings/metadata", s.requireRole(model.RoleAdmin, func(w http.ResponseWriter, r *http.Request) {
		var cfg model.MetadataConfig
		if err := decodeJSON(r, &cfg); err != nil {
			writeError(w, err)
			return
		}
		saved, err := s.svc.UpdateMetadataConfig(cfg)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"metadata":  saved,
			"bootstrap": s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("POST /api/v3/settings/metadata/test", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Target string                `json:"target"`
			Config *model.MetadataConfig `json:"config,omitempty"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		ok, ms, detail := s.svc.TestMetadataProvider(r.Context(), req.Target, req.Config)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        ok,
			"latencyMs": ms,
			"detail":    detail,
		})
	}))

	// AI Recognition & Path Auto-Scan Endpoints
	s.mux.HandleFunc("PUT /api/v3/settings/ai", s.requireRole(model.RoleAdmin, func(w http.ResponseWriter, r *http.Request) {
		var cfg model.AIConfig
		if err := decodeJSON(r, &cfg); err != nil {
			writeError(w, err)
			return
		}
		saved, err := s.svc.UpdateAIConfig(cfg)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"ai":        saved,
			"bootstrap": s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("POST /api/v3/settings/ai/test", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Config *model.AIConfig `json:"config,omitempty"`
		}
		if r.Body != nil {
			_ = json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<20)).Decode(&req)
		}
		ok, ms, detail := s.svc.TestAIProvider(r.Context(), req.Config)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        ok,
			"latencyMs": ms,
			"detail":    detail,
		})
	}))

	s.mux.HandleFunc("POST /api/v3/ai/scan", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var req model.AIScanRequest
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		preview, applyRes, err := s.svc.ScanPathsWithAI(r.Context(), req)
		if err != nil {
			writeError(w, err)
			return
		}
		resp := map[string]any{
			"ok":      true,
			"preview": preview,
		}
		if applyRes != nil {
			resp["applyResult"] = applyRes
			resp["bootstrap"] = s.bootstrapForRequest(r)
		}
		writeJSON(w, http.StatusOK, resp)
	}))

	s.mux.HandleFunc("POST /api/v3/ai/scan/stream", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var req model.AIScanRequest
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		req.OneByOne = true
		if err := s.svc.ValidateAIScanRequest(req); err != nil {
			writeError(w, err)
			return
		}

		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache, no-transform")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)

		writeFrame := func(ev model.AIScanStreamEvent) {
			raw, mErr := json.Marshal(ev)
			if mErr != nil {
				return
			}
			_, _ = w.Write(raw)
			_, _ = w.Write([]byte("\n"))
			flusher.Flush()
		}

		preview, _, scanErr := s.svc.ScanPathsWithAIStream(r.Context(), req, writeFrame)
		if scanErr != nil && r.Context().Err() == nil {
			msg := scanErr.Error()
			for _, prefix := range []string{
				engine.ErrValidation.Error() + ": ",
				engine.ErrUnauthorized.Error() + ": ",
				engine.ErrForbidden.Error() + ": ",
			} {
				msg = strings.TrimPrefix(msg, prefix)
			}
			writeFrame(model.AIScanStreamEvent{
				Type:    "error",
				Phase:   "done",
				Preview: &preview,
				Error:   msg,
				Message: msg,
			})
		}
	}))

	s.mux.HandleFunc("POST /api/v3/ai/scan/apply", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var req model.AIScanApplyRequest
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		res, err := s.svc.ApplyAIScan(r.Context(), req)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"result":    res,
			"bootstrap": s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("GET /api/v3/ai/scan/background", s.requireRole(model.RoleViewer, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":  true,
			"job": s.svc.GetBackgroundAIScanJob(),
		})
	}))

	s.mux.HandleFunc("POST /api/v3/ai/scan/background", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var req model.AIScanRequest
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		job, err := s.svc.StartBackgroundAIScan(req, "background")
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{
			"ok":  true,
			"job": job,
		})
	}))

	s.mux.HandleFunc("POST /api/v3/ai/scan/background/stop", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			JobID string `json:"jobId"`
		}
		if err := decodeOptionalJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		job, err := s.svc.StopBackgroundAIScan(req.JobID)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":  true,
			"job": job,
		})
	}))

	s.mux.HandleFunc("DELETE /api/v3/ai/scan/background", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		jobID := r.URL.Query().Get("jobId")
		if err := s.svc.ClearBackgroundAIScan(jobID); err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true,
		})
	}))

	// Tasks, Real-Time Health Check, Notifications, Backup & iCal Feed
	s.mux.HandleFunc("POST /api/v3/system/health/check", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		report, err := s.svc.RunHealthCheckLive(r.Context())
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"result":    report.Summary,
			"report":    report,
			"bootstrap": s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("POST /api/v3/system/tasks/{id}/run", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		taskID := r.PathValue("id")
		if taskID == "task-health-check" {
			report, err := s.svc.RunHealthCheckLive(r.Context())
			if err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":        true,
				"result":    report.Summary,
				"report":    report,
				"bootstrap": s.bootstrapForRequest(r),
			})
			return
		}
		if taskID == "task-rss-sync" {
			full := r.URL.Query().Get("full") == "true" || r.URL.Query().Get("full") == "1"
			trigger := "manual"
			if full {
				trigger = "full_resync"
			}
			report, result, err := s.svc.RunRssSync(r.Context(), engine.RssSyncOptions{
				Trigger:         trigger,
				ForceFullResync: full,
			})
			if err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":        true,
				"result":    result,
				"rssReport": report,
				"bootstrap": s.bootstrapForRequest(r),
			})
			return
		}
		result, err := s.svc.RunScheduledTask(taskID)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"result":    result,
			"bootstrap": s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("PATCH /api/v3/system/tasks/{id}", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		taskID := r.PathValue("id")
		var req struct {
			IntervalMinutes int `json:"intervalMinutes"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		task, err := s.svc.UpdateScheduledTaskInterval(taskID, req.IntervalMinutes)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"task":      task,
			"bootstrap": s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("POST /api/v3/system/rss-sync/reset", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			RunNow *bool `json:"runNow"`
		}
		if r.Body != nil {
			_ = json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(&req)
		}
		runNow := true
		if req.RunNow != nil {
			runNow = *req.RunNow
		}
		report, result, err := s.svc.ResetRssSyncState(r.Context(), runNow)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"result":    result,
			"rssReport": report,
			"bootstrap": s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("POST /api/v3/notifications/read-all", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		_ = s.svc.MarkAllNotificationsRead()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bootstrap": s.bootstrapForRequest(r)})
	}))

	s.mux.HandleFunc("DELETE /api/v3/notifications", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		_ = s.svc.ClearNotifications()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bootstrap": s.bootstrapForRequest(r)})
	}))

	s.mux.HandleFunc("POST /api/v3/notifications/test", s.requireRole(model.RoleViewer, func(w http.ResponseWriter, r *http.Request) {
		u, th := currentUser(r)
		uid := ""
		if u != nil {
			uid = u.ID
		}
		item, wh, updatedUser, err := s.svc.SendTestNotificationForUser(uid, th)
		if err != nil {
			writeError(w, err)
			return
		}
		resp := map[string]any{
			"ok":        true,
			"item":      item,
			"webhook":   wh,
			"bootstrap": s.bootstrapForRequest(r),
		}
		if updatedUser != nil {
			resp["user"] = updatedUser
		}
		writeJSON(w, http.StatusOK, resp)
	}))

	s.mux.HandleFunc("POST /api/v3/notifications/webhook/test", s.requireRole(model.RoleViewer, func(w http.ResponseWriter, r *http.Request) {
		u, th := currentUser(r)
		var req struct {
			WebhookURL string `json:"webhookUrl"`
		}
		if r.Body != nil && r.ContentLength != 0 {
			_ = json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(&req)
		}
		wh, updatedUser, err := s.svc.TestUserWebhook(u.ID, th, req.WebhookURL)
		if err != nil {
			writeError(w, err)
			return
		}
		resp := map[string]any{
			"ok":      wh.OK,
			"webhook": wh,
		}
		if updatedUser != nil {
			resp["user"] = updatedUser
		}
		writeJSON(w, http.StatusOK, resp)
	}))

	s.mux.HandleFunc("POST /api/v3/notifications/digest/flush", s.requireRole(model.RoleViewer, func(w http.ResponseWriter, r *http.Request) {
		u, th := currentUser(r)
		outcome, updatedUser, err := s.svc.FlushAccountDigestNow(u.ID, th, time.Now())
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        !outcome.Webhook.Attempted || outcome.Webhook.OK,
			"digest":    outcome,
			"user":      updatedUser,
			"bootstrap": s.bootstrapForRequest(r),
		})
	}))

	s.mux.HandleFunc("GET /api/v3/system/backup", s.requireRole(model.RoleAdmin, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", "attachment; filename=\"jumai-backup.json\"")
		writeJSON(w, http.StatusOK, s.svc.ExportWorkspaceBackup())
	}))

	s.mux.HandleFunc("POST /api/v3/system/restore", s.requireRole(model.RoleAdmin, func(w http.ResponseWriter, r *http.Request) {
		var snapshot model.WorkspaceSnapshot
		if err := decodeJSON(r, &snapshot); err != nil {
			writeError(w, err)
			return
		}
		if err := s.svc.ImportWorkspaceBackup(snapshot); err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bootstrap": s.bootstrapForRequest(r)})
	}))

	s.mux.HandleFunc("GET /api/v3/feed/calendar.ics", s.requireRole(model.RoleViewer, func(w http.ResponseWriter, r *http.Request) {
		u, _ := currentUser(r)
		q := r.URL.Query()
		unmon := q.Get("unmonitored") == "true"
		tz := strings.TrimSpace(q.Get("tz"))
		if tz == "" && u != nil {
			tz = u.Timezone
		}
		lang := strings.TrimSpace(q.Get("lang"))
		if lang == "" && u != nil {
			lang = u.Language
		}
		ics := s.svc.GenerateICSFeedForUser(unmon, tz, lang)
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		w.Header().Set("Content-Disposition", "inline; filename=\"jumai-calendar.ics\"")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(ics))
	}))

	// Custom Poster Upload & Remote Poster Fetch (Curator+)
	s.mux.HandleFunc("POST /api/v3/posters/upload", s.requireRole(model.RoleCurator, s.handlePosterUpload))
	s.mux.HandleFunc("POST /api/v3/posters/fetch-url", s.requireRole(model.RoleCurator, s.handlePosterFetchURL))

	// Static Posters & Frontend SPA Handler
	s.mux.HandleFunc("GET /posters/", func(w http.ResponseWriter, r *http.Request) {
		dir := strings.TrimSpace(s.postersDir)
		if dir == "" {
			http.NotFound(w, r)
			return
		}
		http.StripPrefix("/posters/", http.FileServer(http.Dir(dir))).ServeHTTP(w, r)
	})
	s.mux.HandleFunc("/", s.serveSPA)
}

func (s *Server) serveSPA(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "未知的 API 路径"})
		return
	}
	if s.webDistDir == "" {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("Jumai Go API Server is running."))
		return
	}

	cleanRel := strings.TrimPrefix(filepath.Clean(r.URL.Path), "/")
	if cleanRel != "" {
		candidate := filepath.Join(s.webDistDir, cleanRel)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			http.ServeFile(w, r, candidate)
			return
		}
	}

	indexPath := filepath.Join(s.webDistDir, "index.html")
	if _, err := os.Stat(indexPath); err == nil {
		http.ServeFile(w, r, indexPath)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("Jumai Go API Server is running. Build frontend in ./web to serve UI."))
}

func etagMatches(headerVal, currentETag string) bool {
	if strings.TrimSpace(headerVal) == "" || currentETag == "" {
		return false
	}
	normCurrent := strings.TrimPrefix(strings.TrimSpace(currentETag), "W/")
	for _, part := range strings.Split(headerVal, ",") {
		cand := strings.TrimSpace(part)
		if cand == "*" {
			return true
		}
		cand = strings.TrimPrefix(cand, "W/")
		if cand == normCurrent {
			return true
		}
	}
	return false
}
