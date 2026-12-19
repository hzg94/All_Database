package api

import (
	"net/http"

	"jumai/internal/model"
)

func (s *Server) registerSettingsRoutes() {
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
			"ok":         diag.OK,
			"releases":   releases,
			"diagnostic": diag,
			"bootstrap":  s.bootstrapForRequest(r),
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

}
