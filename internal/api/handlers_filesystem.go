package api

import (
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

type dirEntryDTO struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// handleBrowseFilesystem lists subdirectories of a server-side directory so the
// web UI can offer a folder picker instead of requiring a typed path.
// Admin only, because it exposes the server's directory layout.
func (s *Server) handleBrowseFilesystem(w http.ResponseWriter, r *http.Request) {
	if s.requireAdmin(w, r) == nil {
		return
	}
	raw := strings.TrimSpace(r.URL.Query().Get("path"))
	if raw == "" {
		// Windows: an empty path lists the available drives. Unix: start at "/".
		if runtime.GOOS == "windows" {
			dirs := []dirEntryDTO{}
			for c := byte('A'); c <= 'Z'; c++ {
				p := string(c) + ":\\"
				if fi, err := os.Stat(p); err == nil && fi.IsDir() {
					dirs = append(dirs, dirEntryDTO{Name: string(c) + ":", Path: p})
				}
			}
			writeJSON(w, http.StatusOK, map[string]any{"path": "", "parent": "", "directories": dirs})
			return
		}
		raw = "/"
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "Invalid directory path")
		return
	}
	fi, err := os.Stat(abs)
	if err != nil || !fi.IsDir() {
		writeError(w, r, http.StatusNotFound, "Directory does not exist or is not accessible: "+abs)
		return
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		writeError(w, r, http.StatusForbidden, "Cannot read directory: "+abs)
		return
	}
	dirs := make([]dirEntryDTO, 0, len(entries))
	for _, ent := range entries {
		name := ent.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(abs, name)
		if ent.IsDir() {
			dirs = append(dirs, dirEntryDTO{Name: name, Path: full})
			continue
		}
		if ent.Type()&os.ModeSymlink != 0 {
			if st, err := os.Stat(full); err == nil && st.IsDir() {
				dirs = append(dirs, dirEntryDTO{Name: name, Path: full})
			}
		}
	}
	sort.Slice(dirs, func(i, j int) bool {
		a, b := strings.ToLower(dirs[i].Name), strings.ToLower(dirs[j].Name)
		if a == b {
			return dirs[i].Name < dirs[j].Name
		}
		return a < b
	})
	parent := filepath.Dir(abs)
	if parent == abs || parent == "." {
		parent = ""
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": abs, "parent": parent, "directories": dirs})
}
