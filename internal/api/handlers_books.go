package api

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"nook/internal/archive"
	"nook/internal/model"
	"nook/internal/store"
)

func boolPtr(b bool) *bool { return &b }

type bookFilter struct {
	search     string
	libraryIDs []string
	readStatus []string
	seriesID   string
	cond       *searchNode
}

func queryList(r *http.Request, keys ...string) []string {
	var out []string
	for _, k := range keys {
		out = append(out, multiQuery(r, k)...)
	}
	return out
}

func queryFirst(r *http.Request, keys ...string) string {
	for _, k := range keys {
		if v := r.URL.Query().Get(k); v != "" {
			return v
		}
	}
	return ""
}

func (s *Server) runBookFilter(userID string, f bookFilter) ([]*model.Book, map[string]*model.Progress, error) {
	books, err := s.store.ListBooks("", "", "", boolPtr(false))
	if err != nil {
		return nil, nil, err
	}
	progress, err := s.store.ListProgress(userID)
	if err != nil {
		return nil, nil, err
	}
	out := make([]*model.Book, 0, len(books))
	for _, b := range books {
		if len(f.libraryIDs) > 0 && !containsFold(f.libraryIDs, b.LibraryID) {
			continue
		}
		if f.seriesID != "" && b.SeriesID != f.seriesID {
			continue
		}
		if f.search != "" && !matchesSearch(f.search, b.Name, b.Title, b.ArchiveName, b.ArchivePath, b.SeriesTitle) {
			continue
		}
		if !matchBookCondition(f.cond, b, progress[b.ID]) {
			continue
		}
		out = append(out, b)
	}
	out = filterBooksByReadStatus(out, progress, f.readStatus)
	return out, progress, nil
}

func (s *Server) filterBooks(r *http.Request, searchOverride string) ([]*model.Book, map[string]*model.Progress, error) {
	u := userFrom(r)
	f := bookFilter{
		search:     queryFirst(r, "search"),
		libraryIDs: queryList(r, "library_id", "libraryId"),
		readStatus: queryList(r, "read_status", "readStatus"),
		seriesID:   queryFirst(r, "series_id", "seriesId"),
	}
	if searchOverride != "" {
		f.search = searchOverride
	}
	return s.runBookFilter(u.ID, f)
}

func (s *Server) handleListBooks(w http.ResponseWriter, r *http.Request) {
	books, progress, err := s.filterBooks(r, "")
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not load books")
		return
	}
	field, desc := parseSort(r, "metadata.numberSort", "asc")
	if r.URL.Query().Get("sort") == "" {
		field, desc = "name", false
	}
	sortBooks(books, progress, field, desc)
	page, size, unpaged := pageParams(r)
	items := make([]bookDTO, 0, len(books))
	for _, b := range books {
		items = append(items, bookToDTO(b, progress[b.ID]))
	}
	writeJSON(w, http.StatusOK, paginate(items, page, size, unpaged))
}

func (s *Server) handleListBooksPost(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	search, cond, f := parseBookListBody(r)
	f.search = search
	f.cond = cond
	// Also accept query-parameter filters (used by older clients that mix both).
	if f.search == "" {
		f.search = queryFirst(r, "search")
	}
	if f.seriesID == "" {
		f.seriesID = queryFirst(r, "series_id", "seriesId")
	}
	if len(f.libraryIDs) == 0 {
		f.libraryIDs = queryList(r, "library_id", "libraryId")
	}
	if len(f.readStatus) == 0 {
		f.readStatus = queryList(r, "read_status", "readStatus")
	}
	books, progress, err := s.runBookFilter(u.ID, f)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not load books")
		return
	}
	field, desc := parseSort(r, "metadata.numberSort", "asc")
	if r.URL.Query().Get("sort") == "" {
		field, desc = "metadata.numberSort", false
	}
	sortBooks(books, progress, field, desc)
	page, size, unpaged := pageParams(r)
	items := make([]bookDTO, 0, len(books))
	for _, b := range books {
		items = append(items, bookToDTO(b, progress[b.ID]))
	}
	writeJSON(w, http.StatusOK, paginate(items, page, size, unpaged))
}

func (s *Server) handleLatestBooks(w http.ResponseWriter, r *http.Request) {
	books, progress, err := s.filterBooks(r, "")
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not load books")
		return
	}
	field, desc := parseSort(r, "createdDate", "desc")
	sortBooks(books, progress, field, desc)
	page, size, unpaged := pageParams(r)
	items := make([]bookDTO, 0, len(books))
	for _, b := range books {
		items = append(items, bookToDTO(b, progress[b.ID]))
	}
	writeJSON(w, http.StatusOK, paginate(items, page, size, unpaged))
}

// handleOnDeckBooks returns in-progress books (most recently read first), which
// is also what the web UI shows as "continue reading".
func (s *Server) handleOnDeckBooks(w http.ResponseWriter, r *http.Request) {
	books, progress, err := s.filterBooks(r, "")
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not load books")
		return
	}
	var inProgress []*model.Book
	for _, b := range books {
		if p := progress[b.ID]; p != nil && !p.Completed {
			inProgress = append(inProgress, b)
		}
	}
	sortBooks(inProgress, progress, "readProgress.readDate", true)
	page, size, unpaged := pageParams(r)
	items := make([]bookDTO, 0, len(inProgress))
	for _, b := range inProgress {
		items = append(items, bookToDTO(b, progress[b.ID]))
	}
	writeJSON(w, http.StatusOK, paginate(items, page, size, unpaged))
}

func (s *Server) getLiveBook(id string) (*model.Book, error) {
	b, err := s.store.GetBook(id)
	if err != nil {
		return nil, err
	}
	if b.Deleted {
		return nil, store.ErrNotFound
	}
	return b, nil
}

func (s *Server) handleGetBook(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	b, err := s.getLiveBook(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	p, _ := s.store.GetProgress(u.ID, b.ID)
	writeJSON(w, http.StatusOK, bookToDTO(b, p))
}

func (s *Server) handleAdjacentBook(w http.ResponseWriter, r *http.Request, offset int) {
	u := userFrom(r)
	b, err := s.getLiveBook(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	all, err := s.store.ListBooks("", b.SeriesID, "", boolPtr(false))
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not load books")
		return
	}
	idx := -1
	for i, x := range all {
		if x.ID == b.ID {
			idx = i
			break
		}
	}
	j := idx + offset
	if idx < 0 || j < 0 || j >= len(all) {
		writeError(w, r, http.StatusNotFound, "No adjacent book")
		return
	}
	p, _ := s.store.GetProgress(u.ID, all[j].ID)
	writeJSON(w, http.StatusOK, bookToDTO(all[j], p))
}

func (s *Server) handlePreviousBook(w http.ResponseWriter, r *http.Request) {
	s.handleAdjacentBook(w, r, -1)
}

func (s *Server) handleNextBook(w http.ResponseWriter, r *http.Request) {
	s.handleAdjacentBook(w, r, 1)
}

// handleBookChapters returns the navigable chapters derived from folders inside
// one archive. The archive remains a single book for Komga clients; Nook's own
// reader uses this extension endpoint to let readers jump between sections.
func (s *Server) handleBookChapters(w http.ResponseWriter, r *http.Request) {
	b, err := s.getLiveBook(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	chapters := b.Chapters
	if chapters == nil {
		chapters = []model.Chapter{}
	}
	writeJSON(w, http.StatusOK, chapters)
}

func (s *Server) handleBookPages(w http.ResponseWriter, r *http.Request) {
	b, err := s.getLiveBook(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	pages, err := s.store.GetBookPages(b.ID)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not load pages")
		return
	}
	writeJSON(w, http.StatusOK, pagesToDTO(pages))
}

func (s *Server) handleBookPage(w http.ResponseWriter, r *http.Request) {
	num, err := strconv.Atoi(r.PathValue("pageNumber"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "Invalid page number")
		return
	}
	zeroBased := queryBool(r, "zero_based")
	if zeroBased {
		num++
	}
	s.serveBookPage(w, r, r.PathValue("id"), num)
}

// serveBookPage streams a single page; shared by the REST and OPDS handlers.
func (s *Server) serveBookPage(w http.ResponseWriter, r *http.Request, bookID string, num int) {
	b, err := s.getLiveBook(bookID)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	if num < 1 || num > b.PageCount {
		writeError(w, r, http.StatusBadRequest, "Page number does not exist")
		return
	}
	pg, err := s.store.GetBookPage(b.ID, num-1)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "Page not found")
		return
	}
	lib, err := s.store.GetLibrary(b.LibraryID)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "Library not found")
		return
	}
	etag := fmt.Sprintf(`"%s-%d-%d"`, b.ID, num, b.FileMtime)
	w.Header().Set("ETag", etag)
	if inm := r.Header.Get("If-None-Match"); inm != "" && strings.Contains(inm, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	abs := filepath.Join(lib.Root, filepath.FromSlash(b.ArchivePath))
	a, err := archive.Open(abs)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "Archive is not readable")
		return
	}
	defer a.Close()
	rc, err := a.Open(pg.EntryName)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "Page entry is missing from archive")
		return
	}
	defer rc.Close()
	w.Header().Set("Content-Type", pg.MediaType)
	if pg.SizeBytes > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(pg.SizeBytes, 10))
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("Content-Disposition", "inline; filename*=UTF-8''"+url.PathEscape(pg.FileName))
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = io.Copy(w, rc)
}

func (s *Server) handleBookFile(w http.ResponseWriter, r *http.Request) {
	b, err := s.getLiveBook(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	lib, err := s.store.GetLibrary(b.LibraryID)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	abs := filepath.Join(lib.Root, filepath.FromSlash(b.ArchivePath))
	fi, err := os.Stat(abs)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "Archive file not found")
		return
	}
	f, err := os.Open(abs)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "Archive file not found")
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", b.MediaType)
	name := path.Base(b.ArchivePath)
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(name))
	http.ServeContent(w, r, name, fi.ModTime(), f)
}

func (s *Server) handleGetBookProgress(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	b, err := s.getLiveBook(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	p, err := s.store.GetProgress(u.ID, b.ID)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "No read progress")
		return
	}
	writeJSON(w, http.StatusOK, progressToDTO(p))
}

func (s *Server) handleSetBookProgress(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	b, err := s.getLiveBook(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	var req struct {
		Page      *int  `json:"page"`
		Completed *bool `json:"completed"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	if req.Page == nil && (req.Completed == nil || !*req.Completed) {
		writeError(w, r, http.StatusBadRequest, "page must be specified when completed is not true")
		return
	}
	devID := strings.TrimSpace(r.Header.Get("X-Device-Id"))
	devName := strings.TrimSpace(r.Header.Get("X-Device-Name"))
	if req.Completed != nil && *req.Completed {
		err = s.store.MarkCompleted(u.ID, b.ID)
	} else {
		page := *req.Page
		if page < 1 || page > b.PageCount {
			writeError(w, r, http.StatusBadRequest, fmt.Sprintf("page must be between 1 and %d", b.PageCount))
			return
		}
		err = s.store.SetProgress(u.ID, b.ID, page, false, devID, devName)
	}
	if err != nil {
		if errors.Is(err, store.ErrInvalid) {
			writeError(w, r, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, r, http.StatusInternalServerError, "Could not save read progress")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteBookProgress(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	b, err := s.getLiveBook(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	if err := s.store.DeleteProgress(u.ID, b.ID); err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not reset read progress")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
