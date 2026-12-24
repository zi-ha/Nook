package api

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"komga-lite/internal/imageutil"
	"komga-lite/internal/model"
)

// ensureBookThumb returns the cached 400x600 cover JPEG for a book, generating it on demand.
func (s *Server) ensureBookThumb(b *model.Book) ([]byte, error) {
	dir := filepath.Join(s.thumbDir, "books")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	dst := filepath.Join(dir, b.ID+".jpg")
	s.thumbMu.Lock()
	defer s.thumbMu.Unlock()
	if fi, err := os.Stat(dst); err == nil && fi.Size() > 0 && fi.ModTime().Unix() >= b.FileMtime {
		if data, err := os.ReadFile(dst); err == nil {
			return data, nil
		}
	}
	var data []byte
	lib, err := s.store.GetLibrary(b.LibraryID)
	if err == nil {
		pages, _ := s.store.GetBookPages(b.ID)
		if len(pages) > 0 {
			abs := filepath.Join(lib.Root, filepath.FromSlash(b.ArchivePath))
			data, _ = imageutil.ThumbnailFromArchive(abs, pages[0].EntryName)
		}
	}
	if len(data) == 0 {
		data = imageutil.Placeholder(b.Name)
	}
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err == nil {
		_ = os.Remove(dst)
		_ = os.Rename(tmp, dst)
	}
	return data, nil
}

func (s *Server) serveJPEG(w http.ResponseWriter, r *http.Request, data []byte, etag string) {
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("ETag", etag)
	http.ServeContent(w, r, "thumbnail.jpg", time.Unix(0, 0), bytes.NewReader(data))
}

func (s *Server) handleBookThumbnail(w http.ResponseWriter, r *http.Request) {
	b, err := s.getLiveBook(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	data, err := s.ensureBookThumb(b)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not create thumbnail")
		return
	}
	s.serveJPEG(w, r, data, `"bt-`+b.ID+`"`)
}

func (s *Server) handleBookThumbnails(w http.ResponseWriter, r *http.Request) {
	b, err := s.getLiveBook(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	data, err := s.ensureBookThumb(b)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not create thumbnail")
		return
	}
	writeJSON(w, http.StatusOK, []map[string]any{{
		"id": "cover", "bookId": b.ID, "type": "GENERATED", "selected": true,
		"mediaType": "image/jpeg", "fileSize": len(data), "width": imageutil.ThumbW, "height": imageutil.ThumbH,
	}})
}

func (s *Server) handleSeriesThumbnail(w http.ResponseWriter, r *http.Request) {
	seriesID := r.PathValue("id")
	if _, err := s.store.GetSeries(seriesID); err != nil {
		writeStoreError(w, r, err)
		return
	}
	books, err := s.store.ListBooks("", seriesID, "", boolPtr(false))
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not load series")
		return
	}
	if len(books) == 0 {
		data := imageutil.Placeholder("")
		s.serveJPEG(w, r, data, `"st-`+seriesID+`"`)
		return
	}
	data, err := s.ensureBookThumb(books[0])
	if err != nil {
		data = imageutil.Placeholder(books[0].Name)
	}
	// Series cover changes when the first book changes; include its mtime.
	s.serveJPEG(w, r, data, `"st-`+seriesID+`-`+fileTime(books[0].FileMtime)+`"`)
}
