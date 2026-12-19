package api

import (
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"jumai/internal/engine"
	"jumai/internal/model"
)

func (s *Server) registerFilesystemRoutes() {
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

}
