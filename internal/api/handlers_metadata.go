package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"nook/internal/model"
	"nook/internal/store"
)

// --- metadata: books ---

type bookMetadataPatch struct {
	Title           *string      `json:"title"`
	TitleLock       *bool        `json:"titleLock"`
	Summary         *string      `json:"summary"`
	SummaryLock     *bool        `json:"summaryLock"`
	Number          *string      `json:"number"`
	NumberLock      *bool        `json:"numberLock"`
	NumberSort      *float64     `json:"numberSort"`
	NumberSortLock  *bool        `json:"numberSortLock"`
	ReleaseDate     *string      `json:"releaseDate"`
	ReleaseDateLock *bool        `json:"releaseDateLock"`
	Authors         *[]authorDTO `json:"authors"`
	AuthorsLock     *bool        `json:"authorsLock"`
	Tags            *[]string    `json:"tags"`
	TagsLock        *bool        `json:"tagsLock"`
	Publisher       *string      `json:"publisher"`
	PublisherLock   *bool        `json:"publisherLock"`
	Language        *string      `json:"language"`
	LanguageLock    *bool        `json:"languageLock"`
	AgeRating       *int         `json:"ageRating"`
	AgeRatingLock   *bool        `json:"ageRatingLock"`
}

func applyLock(locks map[string]bool, key string, v *bool) {
	if v != nil {
		locks[key] = *v
	}
}

func (s *Server) handleGetBookMetadata(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	b, err := s.getLiveBook(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	p, _ := s.store.GetProgress(u.ID, b.ID)
	writeJSON(w, http.StatusOK, bookToDTO(b, p).Metadata)
}

func (s *Server) handlePatchBookMetadata(w http.ResponseWriter, r *http.Request) {
	u := s.requireAdmin(w, r)
	if u == nil {
		return
	}
	b, err := s.getLiveBook(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	var req bookMetadataPatch
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	if b.Locks == nil {
		b.Locks = map[string]bool{}
	}
	if req.Title != nil {
		b.Title = strings.TrimSpace(*req.Title)
	}
	applyLock(b.Locks, "title", req.TitleLock)
	if req.Summary != nil {
		b.Summary = strings.TrimSpace(*req.Summary)
	}
	applyLock(b.Locks, "summary", req.SummaryLock)
	if req.Number != nil {
		b.NumberText = strings.TrimSpace(*req.Number)
	}
	applyLock(b.Locks, "number", req.NumberLock)
	if req.NumberSort != nil {
		b.NumberSort = *req.NumberSort
	}
	applyLock(b.Locks, "numberSort", req.NumberSortLock)
	if req.ReleaseDate != nil {
		rd := strings.TrimSpace(*req.ReleaseDate)
		if rd != "" {
			if _, err := time.Parse("2006-01-02", rd); err != nil {
				writeError(w, r, http.StatusBadRequest, "releaseDate must be YYYY-MM-DD")
				return
			}
		}
		b.ReleaseDate = rd
	}
	applyLock(b.Locks, "releaseDate", req.ReleaseDateLock)
	if req.Authors != nil {
		authors := make([]model.Author, 0, len(*req.Authors))
		for _, a := range *req.Authors {
			if strings.TrimSpace(a.Name) != "" {
				authors = append(authors, model.Author{Name: strings.TrimSpace(a.Name), Role: strings.TrimSpace(a.Role)})
			}
		}
		b.Authors = authors
	}
	applyLock(b.Locks, "authors", req.AuthorsLock)
	if req.Tags != nil {
		b.Tags = normalizeTagList(*req.Tags)
	}
	applyLock(b.Locks, "tags", req.TagsLock)
	if req.Publisher != nil {
		b.Publisher = strings.TrimSpace(*req.Publisher)
	}
	applyLock(b.Locks, "publisher", req.PublisherLock)
	if req.Language != nil {
		b.Language = strings.TrimSpace(*req.Language)
	}
	applyLock(b.Locks, "language", req.LanguageLock)
	if req.AgeRating != nil {
		ar := *req.AgeRating
		if ar < 0 {
			writeError(w, r, http.StatusBadRequest, "ageRating must be >= 0")
			return
		}
		b.AgeRating = &ar
	}
	applyLock(b.Locks, "ageRating", req.AgeRatingLock)
	if err := s.store.SaveBookMetadata(b); err != nil {
		writeStoreError(w, r, err)
		return
	}
	fresh, err := s.store.GetBook(b.ID)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	p, _ := s.store.GetProgress(u.ID, fresh.ID)
	writeJSON(w, http.StatusOK, bookToDTO(fresh, p))
}

// --- metadata: series ---

type seriesMetadataPatch struct {
	Status               *string   `json:"status"`
	StatusLock           *bool     `json:"statusLock"`
	Title                *string   `json:"title"`
	TitleLock            *bool     `json:"titleLock"`
	TitleSort            *string   `json:"titleSort"`
	TitleSortLock        *bool     `json:"titleSortLock"`
	Summary              *string   `json:"summary"`
	SummaryLock          *bool     `json:"summaryLock"`
	ReadingDirection     *string   `json:"readingDirection"`
	ReadingDirectionLock *bool     `json:"readingDirectionLock"`
	Publisher            *string   `json:"publisher"`
	PublisherLock        *bool     `json:"publisherLock"`
	AgeRating            *int      `json:"ageRating"`
	AgeRatingLock        *bool     `json:"ageRatingLock"`
	Language             *string   `json:"language"`
	LanguageLock         *bool     `json:"languageLock"`
	Genres               *[]string `json:"genres"`
	GenresLock           *bool     `json:"genresLock"`
	Tags                 *[]string `json:"tags"`
	TagsLock             *bool     `json:"tagsLock"`
}

func (s *Server) handleGetSeriesMetadata(w http.ResponseWriter, r *http.Request) {
	if _, err := s.store.GetSeries(r.PathValue("id")); err != nil {
		writeStoreError(w, r, err)
		return
	}
	u := userFrom(r)
	sv, _, _, err := s.loadSeriesView(u.ID, r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, seriesToDTO(sv, sv.FileMtime).Metadata)
}

func (s *Server) handlePatchSeriesMetadata(w http.ResponseWriter, r *http.Request) {
	u := s.requireAdmin(w, r)
	if u == nil {
		return
	}
	x, err := s.store.GetSeries(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	var req seriesMetadataPatch
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	if x.Locks == nil {
		x.Locks = map[string]bool{}
	}
	if req.Status != nil {
		st := strings.ToUpper(strings.TrimSpace(*req.Status))
		switch st {
		case "ONGOING", "ENDED", "HIATUS", "ABANDONED":
			x.Status = st
		default:
			writeError(w, r, http.StatusBadRequest, "status must be ONGOING, ENDED, HIATUS or ABANDONED")
			return
		}
	}
	applyLock(x.Locks, "status", req.StatusLock)
	if req.Title != nil {
		x.Name = strings.TrimSpace(*req.Title)
	}
	applyLock(x.Locks, "title", req.TitleLock)
	if req.TitleSort != nil {
		x.TitleSort = strings.TrimSpace(*req.TitleSort)
	} else if req.Title != nil && !x.Locks["titleSort"] {
		x.TitleSort = strings.ToLower(strings.TrimSpace(x.Name))
	}
	applyLock(x.Locks, "titleSort", req.TitleSortLock)
	if req.Summary != nil {
		x.Summary = strings.TrimSpace(*req.Summary)
	}
	applyLock(x.Locks, "summary", req.SummaryLock)
	if req.ReadingDirection != nil {
		rd := strings.ToUpper(strings.TrimSpace(*req.ReadingDirection))
		switch rd {
		case "LEFT_TO_RIGHT", "RIGHT_TO_LEFT", "WEBTOON", "VERTICAL":
			x.ReadingDirection = rd
		default:
			writeError(w, r, http.StatusBadRequest, "readingDirection must be LEFT_TO_RIGHT, RIGHT_TO_LEFT, WEBTOON or VERTICAL")
			return
		}
	}
	applyLock(x.Locks, "readingDirection", req.ReadingDirectionLock)
	if req.Publisher != nil {
		x.Publisher = strings.TrimSpace(*req.Publisher)
	}
	applyLock(x.Locks, "publisher", req.PublisherLock)
	if req.AgeRating != nil {
		ar := *req.AgeRating
		if ar < 0 {
			writeError(w, r, http.StatusBadRequest, "ageRating must be >= 0")
			return
		}
		x.AgeRating = &ar
	}
	applyLock(x.Locks, "ageRating", req.AgeRatingLock)
	if req.Language != nil {
		x.Language = strings.TrimSpace(*req.Language)
	}
	applyLock(x.Locks, "language", req.LanguageLock)
	if req.Genres != nil {
		x.Genres = normalizeTagList(*req.Genres)
	}
	applyLock(x.Locks, "genres", req.GenresLock)
	if req.Tags != nil {
		x.Tags = normalizeTagList(*req.Tags)
	}
	applyLock(x.Locks, "tags", req.TagsLock)
	if err := s.store.SaveSeriesMetadata(x); err != nil {
		writeStoreError(w, r, err)
		return
	}
	sv, _, _, err := s.loadSeriesView(u.ID, x.ID)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, seriesToDTO(sv, sv.FileMtime))
}

func normalizeTagList(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" || seen[strings.ToLower(v)] {
			continue
		}
		seen[strings.ToLower(v)] = true
		out = append(out, v)
	}
	return out
}

// --- maintenance: analyze / metadata refresh / empty trash ---

func (s *Server) handleAnalyzeBook(w http.ResponseWriter, r *http.Request) {
	if s.requireAdmin(w, r) == nil {
		return
	}
	if _, err := s.getLiveBook(r.PathValue("id")); err != nil {
		writeStoreError(w, r, err)
		return
	}
	if err := s.scanner.AnalyzeBook(r.Context(), r.PathValue("id")); err != nil {
		s.writeScanError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) handleAnalyzeSeries(w http.ResponseWriter, r *http.Request) {
	if s.requireAdmin(w, r) == nil {
		return
	}
	if _, err := s.store.GetSeries(r.PathValue("id")); err != nil {
		writeStoreError(w, r, err)
		return
	}
	if err := s.scanner.AnalyzeSeries(r.Context(), r.PathValue("id")); err != nil {
		s.writeScanError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) handleAnalyzeLibrary(w http.ResponseWriter, r *http.Request) {
	if s.requireAdmin(w, r) == nil {
		return
	}
	lib, err := s.store.GetLibrary(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	if _, err := s.scanner.AnalyzeLibrary(r.Context(), lib); err != nil {
		s.writeScanError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) handleRefreshBookMetadata(w http.ResponseWriter, r *http.Request) {
	if s.requireAdmin(w, r) == nil {
		return
	}
	if _, err := s.getLiveBook(r.PathValue("id")); err != nil {
		writeStoreError(w, r, err)
		return
	}
	if err := s.scanner.RefreshBookMetadata(r.Context(), r.PathValue("id")); err != nil {
		s.writeScanError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) handleRefreshSeriesMetadata(w http.ResponseWriter, r *http.Request) {
	if s.requireAdmin(w, r) == nil {
		return
	}
	if _, err := s.store.GetSeries(r.PathValue("id")); err != nil {
		writeStoreError(w, r, err)
		return
	}
	if err := s.scanner.RefreshSeriesMetadata(r.Context(), r.PathValue("id")); err != nil {
		s.writeScanError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) handleRefreshLibraryMetadata(w http.ResponseWriter, r *http.Request) {
	if s.requireAdmin(w, r) == nil {
		return
	}
	if _, err := s.store.GetLibrary(r.PathValue("id")); err != nil {
		writeStoreError(w, r, err)
		return
	}
	if err := s.scanner.RefreshLibraryMetadata(r.Context(), r.PathValue("id")); err != nil {
		s.writeScanError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) handleEmptyTrash(w http.ResponseWriter, r *http.Request) {
	if s.requireAdmin(w, r) == nil {
		return
	}
	if _, err := s.store.GetLibrary(r.PathValue("id")); err != nil {
		writeStoreError(w, r, err)
		return
	}
	if _, _, err := s.store.EmptyTrash(r.PathValue("id")); err != nil {
		writeStoreError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) writeScanError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeStoreError(w, r, err)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeError(w, r, http.StatusRequestTimeout, "Operation cancelled")
	default:
		writeError(w, r, http.StatusBadRequest, "Operation failed: "+err.Error())
	}
}
