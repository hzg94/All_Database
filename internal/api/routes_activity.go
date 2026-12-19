package api

import (
	"net/http"

	"jumai/internal/model"
)

func (s *Server) registerActivityRoutes() {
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

}
