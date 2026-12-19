package api

import (
	"net/http"

	"jumai/internal/engine"
	"jumai/internal/model"
)

func (s *Server) registerAuthRoutes() {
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

}
