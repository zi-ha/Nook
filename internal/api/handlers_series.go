package api

import (
	"net/http"
	"strings"

	"nook/internal/model"
	"nook/internal/store"
)

func matchesSearch(search string, fields ...string) bool {
	search = strings.ToLower(strings.TrimSpace(search))
	if search == "" {
		return true
	}
	joined := strings.ToLower(strings.Join(fields, " "))
	for _, tok := range strings.Fields(search) {
		if !strings.Contains(joined, tok) {
			return false
		}
	}
	return true
}

// loadSeriesViews returns every series with progress counters, all live books, and the progress map.
func (s *Server) loadSeriesViews(userID string) ([]*model.SeriesView, []*model.Book, map[string]*model.Progress, error) {
	all, err := s.store.ListBooks("", "", "", boolPtr(false))
	if err != nil {
		return nil, nil, nil, err
	}
	progress, err := s.store.ListProgress(userID)
	if err != nil {
		return nil, nil, nil, err
	}
	rawSeries, err := s.store.ListSeries("")
	if err != nil {
		return nil, nil, nil, err
	}
	return seriesViews(rawSeries, all, progress), all, progress, nil
}

type seriesFilter struct {
	search     string
	libraryIDs []string
	readStatus []string
	statuses   []string
	cond       *searchNode
}

func parseSeriesFilter(r *http.Request, searchOverride string) seriesFilter {
	f := seriesFilter{
		search:     queryFirst(r, "search"),
		libraryIDs: queryList(r, "library_id", "libraryId"),
		readStatus: queryList(r, "read_status", "readStatus", "series_read_status"),
		statuses:   queryList(r, "status", "series_status", "seriesStatus"),
	}
	if searchOverride != "" {
		f.search = searchOverride
	}
	return f
}

func (f seriesFilter) apply(views []*model.SeriesView, books []*model.Book) []*model.SeriesView {
	bySeries := map[string][]*model.Book{}
	for _, b := range books {
		bySeries[b.SeriesID] = append(bySeries[b.SeriesID], b)
	}
	out := make([]*model.SeriesView, 0, len(views))
	for _, sv := range views {
		if len(f.libraryIDs) > 0 && !containsFold(f.libraryIDs, sv.LibraryID) {
			continue
		}
		if len(f.statuses) > 0 && !containsFold(f.statuses, sv.Status) {
			continue
		}
		if !f.matchReadStatus(sv) {
			continue
		}
		if !matchSeriesCondition(f.cond, sv) {
			continue
		}
		if f.search != "" {
			fields := []string{sv.Name, sv.Summary, sv.Publisher}
			for _, b := range bySeries[sv.ID] {
				fields = append(fields, b.Name, b.Title, b.ArchiveName, b.ArchivePath)
			}
			if !matchesSearch(f.search, fields...) {
				continue
			}
		}
		out = append(out, sv)
	}
	return out
}

func (f seriesFilter) matchReadStatus(sv *model.SeriesView) bool {
	if len(f.readStatus) == 0 {
		return true
	}
	for _, rs := range f.readStatus {
		switch strings.ToUpper(rs) {
		case "READ":
			if sv.BooksCount > 0 && sv.BooksReadCount == sv.BooksCount {
				return true
			}
		case "IN_PROGRESS":
			if sv.BooksInProgressCount > 0 {
				return true
			}
		case "UNREAD":
			if sv.BooksUnreadCount > 0 || sv.BooksCount == 0 {
				return true
			}
		}
	}
	return false
}

func (s *Server) handleListSeries(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	views, books, _, err := s.loadSeriesViews(u.ID)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not load series")
		return
	}
	filtered := parseSeriesFilter(r, "").apply(views, books)
	field, desc := parseSort(r, "metadata.titleSort", "asc")
	sortSeriesViews(filtered, field, desc)
	page, size, unpaged := pageParams(r)
	items := make([]seriesDTO, 0, len(filtered))
	for _, sv := range filtered {
		items = append(items, seriesToDTO(sv, sv.FileMtime))
	}
	writeJSON(w, http.StatusOK, paginate(items, page, size, unpaged))
}

func (s *Server) handleListSeriesPost(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	search, cond, libs, readStatuses := parseSeriesListBody(r)
	if search == "" {
		search = queryFirst(r, "search")
	}
	views, books, _, err := s.loadSeriesViews(u.ID)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not load series")
		return
	}
	f := parseSeriesFilter(r, search)
	f.cond = cond
	f.libraryIDs = append(f.libraryIDs, libs...)
	f.readStatus = append(f.readStatus, readStatuses...)
	filtered := f.apply(views, books)
	field, desc := parseSort(r, "metadata.titleSort", "asc")
	sortSeriesViews(filtered, field, desc)
	page, size, unpaged := pageParams(r)
	items := make([]seriesDTO, 0, len(filtered))
	for _, sv := range filtered {
		items = append(items, seriesToDTO(sv, sv.FileMtime))
	}
	writeJSON(w, http.StatusOK, paginate(items, page, size, unpaged))
}

func (s *Server) handleLatestSeries(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	views, books, _, err := s.loadSeriesViews(u.ID)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not load series")
		return
	}
	filtered := parseSeriesFilter(r, "").apply(views, books)
	field, desc := parseSort(r, "createdDate", "desc")
	sortSeriesViews(filtered, field, desc)
	page, size, unpaged := pageParams(r)
	items := make([]seriesDTO, 0, len(filtered))
	for _, sv := range filtered {
		items = append(items, seriesToDTO(sv, sv.FileMtime))
	}
	writeJSON(w, http.StatusOK, paginate(items, page, size, unpaged))
}

// loadSeriesView loads only the requested series, its live books and the
// user's progress for those books. The old version loaded every series, every
// book and every progress row in the whole database just to open one series.
func (s *Server) loadSeriesView(userID, seriesID string) (*model.SeriesView, []*model.Book, map[string]*model.Progress, error) {
	series, err := s.store.GetSeries(seriesID)
	if err != nil {
		return nil, nil, nil, err
	}
	books, err := s.store.ListBooks("", seriesID, "", boolPtr(false))
	if err != nil {
		return nil, nil, nil, err
	}
	progress, err := s.store.ListProgressBySeries(userID, seriesID)
	if err != nil {
		return nil, nil, nil, err
	}
	views := seriesViews([]*model.Series{series}, books, progress)
	if len(views) == 0 {
		return nil, nil, nil, store.ErrNotFound
	}
	return views[0], books, progress, nil
}

func (s *Server) handleGetSeries(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	sv, _, _, err := s.loadSeriesView(u.ID, r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, seriesToDTO(sv, sv.FileMtime))
}

func filterBooksByReadStatus(books []*model.Book, progress map[string]*model.Progress, statuses []string) []*model.Book {
	if len(statuses) == 0 {
		return books
	}
	out := make([]*model.Book, 0, len(books))
	for _, b := range books {
		p := progress[b.ID]
		for _, rs := range statuses {
			switch strings.ToUpper(rs) {
			case "READ":
				if p != nil && p.Completed {
					out = append(out, b)
					goto next
				}
			case "IN_PROGRESS":
				if p != nil && !p.Completed {
					out = append(out, b)
					goto next
				}
			case "UNREAD":
				if p == nil {
					out = append(out, b)
					goto next
				}
			}
		}
	next:
	}
	return out
}

func (s *Server) handleSeriesBooks(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	seriesID := r.PathValue("id")
	sv, books, progress, err := s.loadSeriesView(u.ID, seriesID)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	_ = sv
	books = filterBooksByReadStatus(books, progress, multiQuery(r, "read_status"))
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

func (s *Server) handleSeriesMarkRead(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	seriesID := r.PathValue("id")
	_, books, _, err := s.loadSeriesView(u.ID, seriesID)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	for _, b := range books {
		if err := s.store.MarkCompleted(u.ID, b.ID); err != nil {
			writeError(w, r, http.StatusInternalServerError, "Could not update read progress")
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSeriesMarkUnread(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	seriesID := r.PathValue("id")
	if _, err := s.store.GetSeries(seriesID); err != nil {
		writeStoreError(w, r, err)
		return
	}
	if err := s.store.DeleteSeriesProgress(u.ID, seriesID); err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not update read progress")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func seriesProgressStats(books []*model.Book, progress map[string]*model.Progress) (total, read, inProgress, unread, continuous int, lastNumber, maxNumber float64) {
	total = len(books)
	maxNumber = 0
	stillContinuous := true
	for _, b := range books {
		if b.NumberSort > maxNumber {
			maxNumber = b.NumberSort
		}
		p := progress[b.ID]
		if p == nil {
			unread++
			stillContinuous = false
			continue
		}
		if p.Completed {
			read++
			if stillContinuous {
				continuous++
				lastNumber = b.NumberSort
			}
		} else {
			inProgress++
			stillContinuous = false
		}
	}
	return
}

func (s *Server) handleSeriesProgressTachiyomi(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	_, books, progress, err := s.loadSeriesView(u.ID, r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	sortBooks(books, progress, "metadata.numberSort", false)
	total, read, inProg, unread, _, lastNum, maxNum := seriesProgressStats(books, progress)
	writeJSON(w, http.StatusOK, map[string]any{
		"booksCount": total, "booksReadCount": read, "booksUnreadCount": unread, "booksInProgressCount": inProg,
		"lastReadContinuousNumberSort": lastNum, "maxNumberSort": maxNum,
	})
}

func (s *Server) handleSeriesProgressTachiyomiUpdate(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	seriesID := r.PathValue("id")
	var body struct {
		LastBookNumberSortRead float64 `json:"lastBookNumberSortRead"`
		LastBookRead           *int    `json:"lastBookRead"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, r, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	_, books, progress, err := s.loadSeriesView(u.ID, seriesID)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	sortBooks(books, progress, "metadata.numberSort", false)
	if body.LastBookRead != nil && body.LastBookNumberSortRead == 0 {
		n := *body.LastBookRead
		if n < 0 {
			n = 0
		}
		for i, b := range books {
			if i >= n {
				break
			}
			if p := progress[b.ID]; p == nil || !p.Completed {
				if err := s.store.MarkCompleted(u.ID, b.ID); err != nil {
					writeError(w, r, http.StatusInternalServerError, "Could not update progress")
					return
				}
			}
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	for _, b := range books {
		if b.NumberSort <= body.LastBookNumberSortRead {
			if p := progress[b.ID]; p == nil || !p.Completed {
				if err := s.store.MarkCompleted(u.ID, b.ID); err != nil {
					writeError(w, r, http.StatusInternalServerError, "Could not update progress")
					return
				}
			}
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSeriesProgressTachiyomiV1(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	_, books, progress, err := s.loadSeriesView(u.ID, r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	sortBooks(books, progress, "metadata.numberSort", false)
	total, read, inProg, unread, continuous, _, _ := seriesProgressStats(books, progress)
	writeJSON(w, http.StatusOK, map[string]any{
		"booksCount": total, "booksReadCount": read, "booksUnreadCount": unread, "booksInProgressCount": inProg,
		"lastReadContinuousIndex": continuous,
	})
}

func (s *Server) handleSeriesProgressTachiyomiV1Update(w http.ResponseWriter, r *http.Request) {
	s.handleSeriesProgressTachiyomiUpdate(w, r)
}

func (s *Server) handleSeriesCollections(w http.ResponseWriter, r *http.Request) {
	seriesID := r.PathValue("id")
	if _, err := s.store.GetSeries(seriesID); err != nil {
		writeStoreError(w, r, err)
		return
	}
	cols, err := s.store.ListCollections()
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not load collections")
		return
	}
	out := make([]map[string]any, 0)
	for _, c := range cols {
		for _, sid := range c.SeriesIDs {
			if sid == seriesID {
				out = append(out, collectionToDTO(c))
				break
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}
