package api

import (
	"net/http"
	"strconv"
	"strings"

	"jumai/internal/engine"
	"jumai/internal/model"
)

func (s *Server) registerSeriesRoutes() {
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

	s.mux.HandleFunc("POST /api/v3/series/{id}/export-metadata", s.requireRole(model.RoleCurator, func(w http.ResponseWriter, r *http.Request) {
		res, err := s.svc.ExportSeriesMetadataFiles(r.PathValue("id"))
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"result": res,
		})
	}))

}
