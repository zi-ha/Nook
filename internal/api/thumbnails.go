package api

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"nook/internal/imageutil"
	"nook/internal/model"
)

func cachedThumb(path string, mtime int64) ([]byte, bool) {
	fi, err := os.Stat(path)
	if err != nil || fi.Size() == 0 || fi.ModTime().Unix() < mtime {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return nil, false
	}
	return data, true
}

func (s *Server) bookThumbLock(bookID string) *sync.Mutex {
	v, _ := s.thumbLocks.LoadOrStore(bookID, &sync.Mutex{})
	return v.(*sync.Mutex)
}

// ensureBookThumb returns the cached 400x600 cover JPEG for a book, generating
// it on demand. Cache hits take no lock; concurrent requests for the same book
// wait for one generation, while different books can decode in parallel (up to
// the decode semaphore) instead of queueing behind one global mutex.
func (s *Server) ensureBookThumb(b *model.Book) ([]byte, error) {
	dir := filepath.Join(s.thumbDir, "books")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	dst := filepath.Join(dir, b.ID+".jpg")
	if data, ok := cachedThumb(dst, b.FileMtime); ok {
		return data, nil
	}
	mu := s.bookThumbLock(b.ID)
	mu.Lock()
	defer mu.Unlock()
	if data, ok := cachedThumb(dst, b.FileMtime); ok {
		return data, nil
	}

	var data []byte
	lib, err := s.store.GetLibrary(b.LibraryID)
	if err == nil {
		if pg, perr := s.store.GetBookPage(b.ID, 0); perr == nil && pg != nil {
			abs := filepath.Join(lib.Root, filepath.FromSlash(b.ArchivePath))
			s.thumbSem <- struct{}{}
			data, _ = imageutil.ThumbnailFromArchive(abs, pg.EntryName)
			<-s.thumbSem
		}
	}
	generated := len(data) > 0
	if !generated {
		data = imageutil.Placeholder(b.Name)
	}
	if tmp, err := os.CreateTemp(dir, b.ID+"-*.jpg.tmp"); err == nil {
		tmpName := tmp.Name()
		_, werr := tmp.Write(data)
		cerr := tmp.Close()
		if werr == nil && cerr == nil {
			_ = os.Remove(dst)
			_ = os.Rename(tmpName, dst)
		} else {
			_ = os.Remove(tmpName)
		}
	}
	if generated {
		s.scheduleMemoryRelease()
	}
	return data, nil
}

func (s *Server) serveJPEG(w http.ResponseWriter, r *http.Request, data []byte, etag string) {
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=86400")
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
	s.serveJPEG(w, r, data, fmt.Sprintf(`"bt-%s-%d"`, b.ID, b.FileMtime))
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
