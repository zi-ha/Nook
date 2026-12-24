package api

import (
	"net/http"

	"komga-lite/internal/model"
)

func readListToDTO(r *model.ReadList) map[string]any {
	ids := r.BookIDs
	if ids == nil {
		ids = []string{}
	}
	return map[string]any{
		"id": r.ID, "name": r.Name, "summary": r.Summary, "ordered": r.Ordered, "bookIds": ids,
		"createdDate": r.CreatedAt, "lastModifiedDate": r.UpdatedAt, "filtered": false,
	}
}

func collectionToDTO(c *model.Collection) map[string]any {
	ids := c.SeriesIDs
	if ids == nil {
		ids = []string{}
	}
	return map[string]any{
		"id": c.ID, "name": c.Name, "ordered": c.Ordered, "seriesIds": ids,
		"createdDate": c.CreatedAt, "lastModifiedDate": c.UpdatedAt, "filtered": false,
	}
}

// --- read lists ---

func (s *Server) handleListReadLists(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListReadLists()
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not load read lists")
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, rl := range list {
		if search := queryOne(r, "search", ""); search != "" && !matchesSearch(search, rl.Name, rl.Summary) {
			continue
		}
		out = append(out, readListToDTO(rl))
	}
	page, size, unpaged := pageParams(r)
	writeJSON(w, http.StatusOK, paginate(out, page, size, unpaged))
}

func (s *Server) handleCreateReadList(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name    string   `json:"name"`
		Summary string   `json:"summary"`
		Ordered *bool    `json:"ordered"`
		BookIDs []string `json:"bookIds"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	ordered := true
	if req.Ordered != nil {
		ordered = *req.Ordered
	}
	rl, err := s.store.CreateReadList(req.Name, req.Summary, ordered, req.BookIDs)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, readListToDTO(rl))
}

func (s *Server) handleGetReadList(w http.ResponseWriter, r *http.Request) {
	rl, err := s.store.GetReadList(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, readListToDTO(rl))
}

func (s *Server) handleUpdateReadList(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Name    *string   `json:"name"`
		Summary *string   `json:"summary"`
		Ordered *bool     `json:"ordered"`
		BookIDs *[]string `json:"bookIds"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	name := ""
	if req.Name != nil {
		name = *req.Name
	}
	var ids []string
	if req.BookIDs != nil {
		ids = *req.BookIDs
	}
	rl, err := s.store.UpdateReadList(id, name, req.Summary, req.Ordered, ids)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, readListToDTO(rl))
}

func (s *Server) handleDeleteReadList(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteReadList(r.PathValue("id")); err != nil {
		writeStoreError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) readListBooks(r *http.Request, rl *model.ReadList, progress map[string]*model.Progress) []*model.Book {
	var out []*model.Book
	for _, bid := range rl.BookIDs {
		b, err := s.store.GetBook(bid)
		if err != nil || b.Deleted {
			continue
		}
		out = append(out, b)
	}
	return filterBooksByReadStatus(out, progress, multiQuery(r, "read_status"))
}

func (s *Server) handleReadListBooks(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	rl, err := s.store.GetReadList(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	progress, _ := s.store.ListProgress(u.ID)
	books := s.readListBooks(r, rl, progress)
	page, size, unpaged := pageParams(r)
	items := make([]bookDTO, 0, len(books))
	for _, b := range books {
		items = append(items, bookToDTO(b, progress[b.ID]))
	}
	writeJSON(w, http.StatusOK, paginate(items, page, size, unpaged))
}

func readListProgressStats(books []*model.Book, progress map[string]*model.Progress) (read, inProg, unread, continuous int) {
	still := true
	for _, b := range books {
		p := progress[b.ID]
		if p == nil {
			unread++
			still = false
			continue
		}
		if p.Completed {
			read++
			if still {
				continuous++
			}
		} else {
			inProg++
			still = false
		}
	}
	return
}

func (s *Server) handleReadListProgressTachiyomi(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	rl, err := s.store.GetReadList(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	progress, _ := s.store.ListProgress(u.ID)
	books := s.readListBooks(r, rl, progress)
	read, inProg, unread, continuous := readListProgressStats(books, progress)
	writeJSON(w, http.StatusOK, map[string]any{
		"booksCount": len(books), "booksInProgressCount": inProg, "booksReadCount": read, "booksUnreadCount": unread,
		"lastReadContinuousIndex": continuous,
	})
}

func (s *Server) handleReadListProgressTachiyomiUpdate(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	rl, err := s.store.GetReadList(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	var req struct {
		LastBookRead *int `json:"lastBookRead"`
	}
	if err := decodeJSON(r, &req); err != nil || req.LastBookRead == nil {
		writeError(w, r, http.StatusBadRequest, "lastBookRead is required")
		return
	}
	progress, _ := s.store.ListProgress(u.ID)
	books := s.readListBooks(r, rl, progress)
	n := *req.LastBookRead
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
}

// --- collections ---

func (s *Server) handleListCollections(w http.ResponseWriter, r *http.Request) {
	cols, err := s.store.ListCollections()
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not load collections")
		return
	}
	out := make([]map[string]any, 0, len(cols))
	for _, c := range cols {
		if search := queryOne(r, "search", ""); search != "" && !matchesSearch(search, c.Name) {
			continue
		}
		out = append(out, collectionToDTO(c))
	}
	page, size, unpaged := pageParams(r)
	writeJSON(w, http.StatusOK, paginate(out, page, size, unpaged))
}

func (s *Server) handleCreateCollection(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name      string   `json:"name"`
		Ordered   *bool    `json:"ordered"`
		SeriesIDs []string `json:"seriesIds"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	ordered := false
	if req.Ordered != nil {
		ordered = *req.Ordered
	}
	c, err := s.store.CreateCollection(req.Name, ordered, req.SeriesIDs)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, collectionToDTO(c))
}

func (s *Server) handleGetCollection(w http.ResponseWriter, r *http.Request) {
	c, err := s.store.GetCollection(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, collectionToDTO(c))
}

func (s *Server) handleUpdateCollection(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Name      *string   `json:"name"`
		Ordered   *bool     `json:"ordered"`
		SeriesIDs *[]string `json:"seriesIds"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	name := ""
	if req.Name != nil {
		name = *req.Name
	}
	var ids []string
	if req.SeriesIDs != nil {
		ids = *req.SeriesIDs
	}
	c, err := s.store.UpdateCollection(id, name, req.Ordered, ids)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, collectionToDTO(c))
}

func (s *Server) handleDeleteCollection(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteCollection(r.PathValue("id")); err != nil {
		writeStoreError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleCollectionSeries(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	c, err := s.store.GetCollection(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	views, _, _, err := s.loadSeriesViews(u.ID)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not load series")
		return
	}
	byID := map[string]*model.SeriesView{}
	for _, v := range views {
		byID[v.ID] = v
	}
	// Preserve the collection's order.
	var ordered []*model.SeriesView
	for _, sid := range c.SeriesIDs {
		if v := byID[sid]; v != nil {
			ordered = append(ordered, v)
		}
	}
	page, size, unpaged := pageParams(r)
	items := make([]seriesDTO, 0, len(ordered))
	for _, v := range ordered {
		items = append(items, seriesToDTO(v, v.FileMtime))
	}
	writeJSON(w, http.StatusOK, paginate(items, page, size, unpaged))
}
