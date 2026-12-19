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
	"strings"

	"jumai/internal/engine"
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
	s.registerAuthRoutes()
	s.registerSystemRoutes()
	s.registerSeriesRoutes()
	s.registerMetadataRoutes()
	s.registerActivityRoutes()
	s.registerSettingsRoutes()
	s.registerFilesystemRoutes()
	s.registerAIScanRoutes()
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
