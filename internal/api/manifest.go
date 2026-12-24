package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"nook/internal/model"
	"nook/internal/store"
)

// Readium Web Publication (DiViNa) profile constants, matching the manifests
// Komga produces for image-based books.
const (
	profileDivina = "https://readium.org/webpub-manifest/profiles/divina"
	mediaDivina   = "application/divina+json"
	mediaWebPub   = "application/webpub+json"
	wpContext     = "https://readium.org/webpub-manifest/context.jsonld"
)

type wpLinkDTO struct {
	Href       string         `json:"href"`
	Type       string         `json:"type,omitempty"`
	Title      string         `json:"title,omitempty"`
	Rel        string         `json:"rel,omitempty"`
	Width      *int           `json:"width,omitempty"`
	Height     *int           `json:"height,omitempty"`
	Templated  bool           `json:"templated,omitempty"`
	Properties map[string]any `json:"properties,omitempty"`
	Alternate  []wpLinkDTO    `json:"alternate,omitempty"`
}

// wpTocLinkDTO always includes a children array, like Komga's EPUB toc items.
type wpTocLinkDTO struct {
	wpLinkDTO
	Children []wpLinkDTO `json:"children"`
}

type wpContributorDTO struct {
	Name     string      `json:"name"`
	Position float64     `json:"position,omitempty"`
	Links    []wpLinkDTO `json:"links"`
}

type wpBelongsToDTO struct {
	Series     []wpContributorDTO `json:"series,omitempty"`
	Collection []wpContributorDTO `json:"collection,omitempty"`
}

type wpMetadataDTO struct {
	Title              string          `json:"title"`
	Subtitle           string          `json:"subtitle,omitempty"`
	Description        string          `json:"description,omitempty"`
	NumberOfPages      int             `json:"numberOfPages"`
	Modified           string          `json:"modified,omitempty"`
	Published          string          `json:"published,omitempty"`
	Subject            []string        `json:"subject,omitempty"`
	Identifier         string          `json:"identifier,omitempty"`
	BelongsTo          *wpBelongsToDTO `json:"belongsTo,omitempty"`
	Author             []string        `json:"author,omitempty"`
	Translator         []string        `json:"translator,omitempty"`
	Editor             []string        `json:"editor,omitempty"`
	Artist             []string        `json:"artist,omitempty"`
	Illustrator        []string        `json:"illustrator,omitempty"`
	Letterer           []string        `json:"letterer,omitempty"`
	Penciler           []string        `json:"penciler,omitempty"`
	Colorist           []string        `json:"colorist,omitempty"`
	Inker              []string        `json:"inker,omitempty"`
	Contributor        []string        `json:"contributor,omitempty"`
	Language           string          `json:"language,omitempty"`
	ReadingProgression string          `json:"readingProgression,omitempty"`
	ConformsTo         string          `json:"conformsTo"`
	Rendition          map[string]any  `json:"rendition,omitempty"`
}

type wpPublicationDTO struct {
	Context      string         `json:"@context"`
	Metadata     wpMetadataDTO  `json:"metadata"`
	Links        []wpLinkDTO    `json:"links"`
	ReadingOrder []wpLinkDTO    `json:"readingOrder"`
	Resources    []wpLinkDTO    `json:"resources"`
	Toc          []wpTocLinkDTO `json:"toc"`
	PageList     []wpLinkDTO    `json:"pageList"`
	Images       []wpLinkDTO    `json:"images"`
	Landmarks    []wpLinkDTO    `json:"landmarks"`
}

func writeTypedJSON(w http.ResponseWriter, status int, contentType string, v any) {
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func wpReadingProgression(direction string) string {
	switch direction {
	case "RIGHT_TO_LEFT":
		return "rtl"
	case "WEBTOON", "VERTICAL":
		return "ttb"
	default:
		return "ltr"
	}
}

func wpAuthors(authors []model.Author) wpMetadataDTO {
	var out wpMetadataDTO
	known := map[string]bool{
		"author": true, "translator": true, "editor": true, "artist": true,
		"illustrator": true, "letterer": true, "penciler": true, "penciller": true,
		"colorist": true, "inker": true,
	}
	for _, a := range authors {
		role := a.Role
		if role == "" {
			role = "writer"
		}
		switch role {
		case "author", "writer":
			out.Author = append(out.Author, a.Name)
		case "translator":
			out.Translator = append(out.Translator, a.Name)
		case "editor":
			out.Editor = append(out.Editor, a.Name)
		case "artist":
			out.Artist = append(out.Artist, a.Name)
		case "illustrator":
			out.Illustrator = append(out.Illustrator, a.Name)
		case "letterer":
			out.Letterer = append(out.Letterer, a.Name)
		case "penciler", "penciller":
			out.Penciler = append(out.Penciler, a.Name)
		case "colorist":
			out.Colorist = append(out.Colorist, a.Name)
		case "inker":
			out.Inker = append(out.Inker, a.Name)
		default:
			if !known[role] {
				out.Contributor = append(out.Contributor, a.Name)
			}
		}
	}
	return out
}

// buildDivinaManifest builds a Readium DiViNa manifest in the same shape as
// Komga's /api/v1/books/{id}/manifest/divina response. Just like a Komga EPUB
// book, one archive stays a single book, while its internal folders are
// exposed as a table of contents (toc) pointing at the first page of each
// chapter.
func (s *Server) buildDivinaManifest(r *http.Request, b *model.Book) (*wpPublicationDTO, error) {
	pages, err := s.store.GetBookPages(b.ID)
	if err != nil {
		return nil, err
	}
	base := baseURL(r)
	bookURL := base + "/api/v1/books/" + url.PathEscape(b.ID)

	var series *model.Series
	if sv, err := s.store.GetSeries(b.SeriesID); err == nil {
		series = sv
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}

	seriesTitle := b.SeriesTitle
	language := b.Language
	readingDirection := ""
	if series != nil {
		if seriesTitle == "" {
			seriesTitle = series.Name
		}
		if language == "" {
			language = series.Language
		}
		readingDirection = series.ReadingDirection
	}

	readingOrder := make([]wpLinkDTO, 0, len(pages))
	for _, pg := range pages {
		link := wpLinkDTO{
			Href: bookURL + "/pages/" + strconv.Itoa(pg.Index+1) + "?contentNegotiation=false",
			Type: pg.MediaType,
		}
		if pg.Width > 0 {
			wd := pg.Width
			link.Width = &wd
		}
		if pg.Height > 0 {
			ht := pg.Height
			link.Height = &ht
		}
		readingOrder = append(readingOrder, link)
	}

	toc := make([]wpTocLinkDTO, 0, len(b.Chapters))
	for _, ch := range b.Chapters {
		start := ch.StartPage
		if start < 1 {
			start = 1
		}
		if start > len(pages) && len(pages) > 0 {
			start = len(pages)
		}
		typ := "image/jpeg"
		if start-1 < len(pages) && pages[start-1].MediaType != "" {
			typ = pages[start-1].MediaType
		}
		toc = append(toc, wpTocLinkDTO{
			wpLinkDTO: wpLinkDTO{
				Title: ch.Title,
				Href:  bookURL + "/pages/" + strconv.Itoa(start) + "?contentNegotiation=false",
				Type:  typ,
			},
			Children: []wpLinkDTO{},
		})
	}

	meta := wpMetadataDTO{
		Title:              b.Title,
		Description:        b.Summary,
		NumberOfPages:      b.PageCount,
		Modified:           b.UpdatedAt,
		Published:          b.ReleaseDate,
		Subject:            b.Tags,
		Language:           language,
		ReadingProgression: wpReadingProgression(readingDirection),
		ConformsTo:         profileDivina,
		BelongsTo:          nil,
	}
	if meta.Title == "" {
		meta.Title = b.Name
	}
	auth := wpAuthors(b.Authors)
	meta.Author, meta.Translator, meta.Editor = auth.Author, auth.Translator, auth.Editor
	meta.Artist, meta.Illustrator, meta.Letterer = auth.Artist, auth.Illustrator, auth.Letterer
	meta.Penciler, meta.Colorist, meta.Inker = auth.Penciler, auth.Colorist, auth.Inker
	meta.Contributor = auth.Contributor
	if seriesTitle != "" {
		meta.BelongsTo = &wpBelongsToDTO{
			Series: []wpContributorDTO{{
				Name:     seriesTitle,
				Position: b.NumberSort,
				Links:    []wpLinkDTO{},
			}},
		}
	}

	fileType := b.MediaType
	if fileType == "" {
		fileType = "application/zip"
	}

	return &wpPublicationDTO{
		Context:  wpContext,
		Metadata: meta,
		Links: []wpLinkDTO{
			{Rel: "self", Href: bookURL + "/manifest", Type: mediaDivina},
			{Rel: "http://opds-spec.org/acquisition", Href: bookURL + "/file", Type: fileType},
		},
		ReadingOrder: readingOrder,
		Resources: []wpLinkDTO{
			{Href: bookURL + "/thumbnail", Type: "image/jpeg"},
		},
		Toc:       toc,
		PageList:  []wpLinkDTO{},
		Images:    []wpLinkDTO{},
		Landmarks: []wpLinkDTO{},
	}, nil
}

func (s *Server) serveDivinaManifest(w http.ResponseWriter, r *http.Request) {
	b, err := s.getLiveBook(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	m, err := s.buildDivinaManifest(r, b)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not build book manifest")
		return
	}
	writeTypedJSON(w, http.StatusOK, mediaDivina, m)
}

// handleBookManifest is the generic Komga-compatible manifest endpoint.
// Nook's books are image archives (DiViNa profile), so it always returns the
// DiViNa manifest, including a toc built from the archive's folder layout.
func (s *Server) handleBookManifest(w http.ResponseWriter, r *http.Request) {
	s.serveDivinaManifest(w, r)
}

func (s *Server) handleBookManifestDivina(w http.ResponseWriter, r *http.Request) {
	s.serveDivinaManifest(w, r)
}

func (s *Server) rejectUnsupportedManifest(w http.ResponseWriter, r *http.Request, profile string) {
	b, err := s.getLiveBook(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeError(w, r, http.StatusBadRequest,
		"Book media type '"+b.MediaType+"' not compatible with requested profile '"+profile+"'")
}

func (s *Server) handleBookManifestEpub(w http.ResponseWriter, r *http.Request) {
	s.rejectUnsupportedManifest(w, r, "EPUB")
}

func (s *Server) handleBookManifestPdf(w http.ResponseWriter, r *http.Request) {
	s.rejectUnsupportedManifest(w, r, "PDF")
}

// keep the webpub constant referenced for future EPUB support and to mirror
// Komga's media type vocabulary.
var _ = mediaWebPub
