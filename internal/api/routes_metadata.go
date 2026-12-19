package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"jumai/internal/metadata"
	"jumai/internal/model"
)

func (s *Server) registerMetadataRoutes() {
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
		bangumiID, _ := strconv.Atoi(q.Get("bangumiId"))
		anilistID, _ := strconv.Atoi(q.Get("anilistId"))
		item, err := s.svc.GetMetadataDetail(
			ctx,
			q.Get("source"),
			q.Get("mediaType"),
			tmdbID,
			q.Get("doubanId"),
			bangumiID,
			anilistID,
			q.Get("mangadexId"),
			q.Get("imdbId"),
		)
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

}
