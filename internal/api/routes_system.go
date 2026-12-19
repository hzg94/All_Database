package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"jumai/internal/engine"
	"jumai/internal/model"
)

func (s *Server) registerSystemRoutes() {
	// Public Health & Auth Endpoints
	s.mux.HandleFunc("GET /api/v3/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "service": "jumai"})
	})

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
}
