package api

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"komga-lite/internal/model"
	"komga-lite/internal/store"
)

func (s *Server) handleListLibraries(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	libs, err := s.store.ListLibraries()
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not list libraries")
		return
	}
	out := make([]libraryDTO, 0, len(libs))
	for _, l := range libs {
		out = append(out, libraryToDTO(l, u.IsAdmin()))
	}
	writeJSON(w, http.StatusOK, out)
}

func validateLibraryRoot(root string) (string, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return "", errors.New("library root path is required")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", errors.New("invalid library root path")
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return "", errors.New("root path does not exist or is not accessible: " + abs)
	}
	if !fi.IsDir() {
		return "", errors.New("root path is not a directory: " + abs)
	}
	return abs, nil
}

func (s *Server) handleCreateLibrary(w http.ResponseWriter, r *http.Request) {
	u := s.requireAdmin(w, r)
	if u == nil {
		return
	}
	var req struct {
		Name string `json:"name"`
		Root string `json:"root"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	abs, err := validateLibraryRoot(req.Root)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	lib, err := s.store.CreateLibrary(req.Name, abs)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, libraryToDTO(lib, true))
}

func (s *Server) handleGetLibrary(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	lib, err := s.store.GetLibrary(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, libraryToDTO(lib, u.IsAdmin()))
}

func (s *Server) handleUpdateLibrary(w http.ResponseWriter, r *http.Request) {
	u := s.requireAdmin(w, r)
	if u == nil {
		return
	}
	id := r.PathValue("id")
	cur, err := s.store.GetLibrary(id)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	var req struct {
		Name string `json:"name"`
		Root string `json:"root"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	root := cur.Root
	if strings.TrimSpace(req.Root) != "" {
		abs, err := validateLibraryRoot(req.Root)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, err.Error())
			return
		}
		root = abs
	}
	if err := s.store.UpdateLibrary(id, req.Name, root); err != nil {
		writeStoreError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteLibrary(w http.ResponseWriter, r *http.Request) {
	if s.requireAdmin(w, r) == nil {
		return
	}
	if err := s.store.DeleteLibrary(r.PathValue("id")); err != nil {
		writeStoreError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleScanLibrary(w http.ResponseWriter, r *http.Request) {
	if s.requireAdmin(w, r) == nil {
		return
	}
	lib, err := s.store.GetLibrary(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	res, err := s.scanner.ScanLibrary(r.Context(), lib)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "Scan failed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// AutoCreateLibrary ensures a library exists for the given root (used at startup in Docker).
func (s *Server) AutoCreateLibrary(name, root string) (*model.Library, error) {
	abs, err := validateLibraryRoot(root)
	if err != nil {
		return nil, err
	}
	libs, err := s.store.ListLibraries()
	if err != nil {
		return nil, err
	}
	for _, l := range libs {
		if filepath.Clean(l.Root) == filepath.Clean(abs) {
			return l, nil
		}
	}
	if strings.TrimSpace(name) == "" {
		name = filepath.Base(abs)
	}
	lib, err := s.store.CreateLibrary(name, abs)
	if errors.Is(err, store.ErrConflict) {
		// A library with this name already points elsewhere; reuse it rather than failing startup.
		for _, l := range libs {
			if strings.EqualFold(l.Name, name) {
				return l, nil
			}
		}
	}
	return lib, err
}
