package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"jumai/internal/engine"
	"jumai/internal/model"
)

func (s *Server) registerAIScanRoutes() {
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

}
