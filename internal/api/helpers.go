package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"nook/internal/model"
	"nook/internal/store"
)

// --- JSON helpers ---

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json;charset=UTF-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, r *http.Request, status int, message string) {
	writeJSON(w, status, map[string]any{
		"timestamp": nowISO(),
		"status":    status,
		"error":     http.StatusText(status),
		"message":   message,
		"path":      r.URL.Path,
	})
}

func writeStoreError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, r, http.StatusNotFound, "Not found")
	case errors.Is(err, store.ErrConflict):
		writeError(w, r, http.StatusBadRequest, err.Error())
	case errors.Is(err, store.ErrInvalid):
		writeError(w, r, http.StatusBadRequest, err.Error())
	default:
		writeError(w, r, http.StatusInternalServerError, "Internal server error")
	}
}

func decodeJSON(r *http.Request, dst any) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return errors.New("empty body")
	}
	return json.Unmarshal(body, dst)
}

func nowISO() string { return store.Now() }

func fileTime(unix int64) string {
	if unix <= 0 {
		return "1970-01-01T00:00:00Z"
	}
	return time.Unix(unix, 0).UTC().Format("2006-01-02T15:04:05Z")
}

// --- query helpers ---

func multiQuery(r *http.Request, key string) []string {
	var out []string
	for _, v := range r.URL.Query()[key] {
		for _, p := range strings.Split(v, ",") {
			p = strings.TrimSpace(p)
			if p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

func queryOne(r *http.Request, key, def string) string {
	v := r.URL.Query().Get(key)
	if v == "" {
		return def
	}
	return v
}

func queryBool(r *http.Request, key string) bool {
	v := strings.ToLower(r.URL.Query().Get(key))
	return v == "true" || v == "1" || v == "yes"
}

func parseSort(r *http.Request, defField, defDir string) (string, bool) {
	raw := r.URL.Query().Get("sort")
	if raw == "" {
		return defField, defDir == "desc"
	}
	parts := strings.Split(raw, ",")
	field := strings.TrimSpace(parts[0])
	desc := false
	if len(parts) > 1 {
		desc = strings.EqualFold(strings.TrimSpace(parts[1]), "desc")
	}
	return field, desc
}

func containsFold(list []string, v string) bool {
	for _, x := range list {
		if strings.EqualFold(x, v) {
			return true
		}
	}
	return false
}

// --- pagination ---

type sortDTO struct {
	Empty    bool `json:"empty"`
	Sorted   bool `json:"sorted"`
	Unsorted bool `json:"unsorted"`
}

type pageableDTO struct {
	PageNumber int     `json:"pageNumber"`
	PageSize   int     `json:"pageSize"`
	Sort       sortDTO `json:"sort"`
	Offset     int     `json:"offset"`
	Paged      bool    `json:"paged"`
	Unpaged    bool    `json:"unpaged"`
}

type Page[T any] struct {
	Content          []T         `json:"content"`
	Pageable         pageableDTO `json:"pageable"`
	TotalElements    int         `json:"totalElements"`
	TotalPages       int         `json:"totalPages"`
	Last             bool        `json:"last"`
	Size             int         `json:"size"`
	Number           int         `json:"number"`
	NumberOfElements int         `json:"numberOfElements"`
	Sort             sortDTO     `json:"sort"`
	First            bool        `json:"first"`
	Empty            bool        `json:"empty"`
}

func paginate[T any](items []T, page, size int, unpaged bool) Page[T] {
	if unpaged {
		if items == nil {
			items = []T{}
		}
		n := len(items)
		return Page[T]{
			Content:          items,
			Pageable:         pageableDTO{PageNumber: 0, PageSize: n, Sort: sortDTO{Unsorted: true}, Offset: 0, Paged: false, Unpaged: true},
			TotalElements:    n,
			TotalPages:       1,
			Last:             true,
			Size:             n,
			Number:           0,
			NumberOfElements: n,
			Sort:             sortDTO{Unsorted: true},
			First:            true,
			Empty:            n == 0,
		}
	}
	if size <= 0 {
		size = 20
	}
	if size > 500 {
		size = 500
	}
	if page < 0 {
		page = 0
	}
	total := len(items)
	totalPages := int(math.Ceil(float64(total) / float64(size)))
	if totalPages == 0 {
		totalPages = 0
	}
	start := page * size
	if start > total {
		start = total
	}
	end := start + size
	if end > total {
		end = total
	}
	content := make([]T, 0, end-start)
	content = append(content, items[start:end]...)
	return Page[T]{
		Content:          content,
		Pageable:         pageableDTO{PageNumber: page, PageSize: size, Sort: sortDTO{Unsorted: true}, Offset: start, Paged: true, Unpaged: false},
		TotalElements:    total,
		TotalPages:       totalPages,
		Last:             page+1 >= totalPages,
		Size:             size,
		Number:           page,
		NumberOfElements: len(content),
		Sort:             sortDTO{Unsorted: true},
		First:            page == 0,
		Empty:            len(content) == 0,
	}
}

func pageParams(r *http.Request) (page, size int, unpaged bool) {
	page, _ = strconv.Atoi(queryOne(r, "page", "0"))
	size, _ = strconv.Atoi(queryOne(r, "size", "20"))
	unpaged = queryBool(r, "unpaged")
	return
}

// --- DTO builders ---

type progressDTO struct {
	Page         int    `json:"page"`
	Completed    bool   `json:"completed"`
	ReadDate     string `json:"readDate"`
	Created      string `json:"created"`
	LastModified string `json:"lastModified"`
	DeviceID     string `json:"deviceId"`
	DeviceName   string `json:"deviceName"`
}

func progressToDTO(p *model.Progress) *progressDTO {
	if p == nil {
		return nil
	}
	return &progressDTO{Page: p.Page, Completed: p.Completed, ReadDate: p.ReadDate, Created: p.CreatedAt, LastModified: p.UpdatedAt, DeviceID: p.DeviceID, DeviceName: p.DeviceName}
}

type mediaDTO struct {
	Status               string `json:"status"`
	MediaType            string `json:"mediaType"`
	PagesCount           int    `json:"pagesCount"`
	Comment              string `json:"comment"`
	EpubDivinaCompatible bool   `json:"epubDivinaCompatible"`
	EpubIsKepub          bool   `json:"epubIsKepub"`
	MediaProfile         string `json:"mediaProfile"`
}

type authorDTO struct {
	Name string `json:"name"`
	Role string `json:"role"`
}

type webLinkDTO struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

type bookMetadataDTO struct {
	Title               string       `json:"title"`
	TitleLock           bool         `json:"titleLock"`
	Summary             string       `json:"summary"`
	SummaryLock         bool         `json:"summaryLock"`
	Number              string       `json:"number"`
	NumberLock          bool         `json:"numberLock"`
	NumberSort          float64      `json:"numberSort"`
	NumberSortLock      bool         `json:"numberSortLock"`
	ReleaseDate         *string      `json:"releaseDate"`
	ReleaseDateLock     bool         `json:"releaseDateLock"`
	Authors             []authorDTO  `json:"authors"`
	AuthorsLock         bool         `json:"authorsLock"`
	NotableEntities     []any        `json:"notableEntities"`
	NotableEntitiesLock bool         `json:"notableEntitiesLock"`
	Tags                []string     `json:"tags"`
	TagsLock            bool         `json:"tagsLock"`
	ISBN                string       `json:"isbn"`
	ISBNLock            bool         `json:"isbnLock"`
	Links               []webLinkDTO `json:"links"`
	LinksLock           bool         `json:"linksLock"`
	Publisher           string       `json:"publisher,omitempty"`
	PublisherLock       bool         `json:"publisherLock,omitempty"`
	Language            string       `json:"language,omitempty"`
	LanguageLock        bool         `json:"languageLock,omitempty"`
	AgeRating           *int         `json:"ageRating,omitempty"`
	AgeRatingLock       bool         `json:"ageRatingLock,omitempty"`
	Created             string       `json:"created"`
	LastModified        string       `json:"lastModified"`
}

type bookDTO struct {
	ID               string          `json:"id"`
	SeriesID         string          `json:"seriesId"`
	SeriesTitle      string          `json:"seriesTitle"`
	LibraryID        string          `json:"libraryId"`
	Name             string          `json:"name"`
	URL              string          `json:"url"`
	FileName         string          `json:"fileName"`
	Number           int             `json:"number"`
	Created          string          `json:"created"`
	LastModified     string          `json:"lastModified"`
	FileLastModified string          `json:"fileLastModified"`
	SizeBytes        int64           `json:"sizeBytes"`
	Size             string          `json:"size"`
	Media            mediaDTO        `json:"media"`
	Metadata         bookMetadataDTO `json:"metadata"`
	ReadProgress     *progressDTO    `json:"readProgress"`
	Deleted          bool            `json:"deleted"`
	FileHash         string          `json:"fileHash"`
	Oneshot          bool            `json:"oneshot"`
}

func lockFlag(locks map[string]bool, key string) bool {
	return locks != nil && locks[key]
}

func authorsToDTO(in []model.Author) []authorDTO {
	out := make([]authorDTO, 0, len(in))
	for _, a := range in {
		out = append(out, authorDTO{Name: a.Name, Role: a.Role})
	}
	return out
}

func nonNilStrings2(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func bookToDTO(b *model.Book, p *model.Progress) bookDTO {
	var release *string
	if b.ReleaseDate != "" {
		r := b.ReleaseDate
		release = &r
	}
	return bookDTO{
		ID: b.ID, SeriesID: b.SeriesID, SeriesTitle: b.SeriesTitle, LibraryID: b.LibraryID,
		Name: b.Name, URL: "/api/v1/books/" + url.PathEscape(b.ID), FileName: path.Base(b.ArchivePath),
		Number:  int(math.Round(b.NumberSort)),
		Created: b.CreatedAt, LastModified: b.UpdatedAt, FileLastModified: fileTime(b.FileMtime),
		SizeBytes: b.SizeBytes, Size: formatBytes(b.SizeBytes),
		Media: mediaDTO{Status: "READY", MediaType: b.MediaType, PagesCount: b.PageCount, Comment: "", MediaProfile: "DIVINA"},
		Metadata: bookMetadataDTO{
			Title: b.Title, TitleLock: lockFlag(b.Locks, "title"),
			Summary: b.Summary, SummaryLock: lockFlag(b.Locks, "summary"),
			Number: b.NumberText, NumberLock: lockFlag(b.Locks, "number"),
			NumberSort: b.NumberSort, NumberSortLock: lockFlag(b.Locks, "numberSort"),
			ReleaseDate: release, ReleaseDateLock: lockFlag(b.Locks, "releaseDate"),
			Authors: authorsToDTO(b.Authors), AuthorsLock: lockFlag(b.Locks, "authors"),
			NotableEntities: []any{}, Tags: nonNilStrings2(b.Tags), TagsLock: lockFlag(b.Locks, "tags"),
			ISBN: "", Links: []webLinkDTO{},
			Publisher: b.Publisher, PublisherLock: lockFlag(b.Locks, "publisher"),
			Language: b.Language, LanguageLock: lockFlag(b.Locks, "language"),
			AgeRating: b.AgeRating, AgeRatingLock: lockFlag(b.Locks, "ageRating"),
			Created: b.CreatedAt, LastModified: b.UpdatedAt,
		},
		ReadProgress: progressToDTO(p), Deleted: b.Deleted, FileHash: b.FileHash, Oneshot: false,
	}
}

type seriesMetadataDTO struct {
	Status               string       `json:"status"`
	StatusLock           bool         `json:"statusLock"`
	Title                string       `json:"title"`
	TitleLock            bool         `json:"titleLock"`
	TitleSort            string       `json:"titleSort"`
	TitleSortLock        bool         `json:"titleSortLock"`
	Summary              string       `json:"summary"`
	SummaryLock          bool         `json:"summaryLock"`
	ReadingDirection     string       `json:"readingDirection"`
	ReadingDirectionLock bool         `json:"readingDirectionLock"`
	Publisher            string       `json:"publisher"`
	PublisherLock        bool         `json:"publisherLock"`
	AgeRating            *int         `json:"ageRating"`
	AgeRatingLock        bool         `json:"ageRatingLock"`
	Language             string       `json:"language"`
	LanguageLock         bool         `json:"languageLock"`
	Genres               []string     `json:"genres"`
	GenresLock           bool         `json:"genresLock"`
	Tags                 []string     `json:"tags"`
	TagsLock             bool         `json:"tagsLock"`
	TotalBookCount       *int         `json:"totalBookCount"`
	TotalBookCountLock   bool         `json:"totalBookCountLock"`
	SharingLabels        []string     `json:"sharingLabels"`
	SharingLabelsLock    bool         `json:"sharingLabelsLock"`
	Links                []webLinkDTO `json:"links"`
	LinksLock            bool         `json:"linksLock"`
	AlternateTitles      []any        `json:"alternateTitles"`
	AlternateTitlesLock  bool         `json:"alternateTitlesLock"`
	Created              string       `json:"created"`
	LastModified         string       `json:"lastModified"`
}

type booksMetadataAggDTO struct {
	Authors         []authorDTO `json:"authors"`
	NotableEntities []any       `json:"notableEntities"`
	Tags            []string    `json:"tags"`
	ReleaseDate     *string     `json:"releaseDate"`
	Summary         string      `json:"summary"`
	SummaryNumber   string      `json:"summaryNumber"`
	Created         string      `json:"created"`
	LastModified    string      `json:"lastModified"`
}

type seriesDTO struct {
	ID                   string              `json:"id"`
	LibraryID            string              `json:"libraryId"`
	Name                 string              `json:"name"`
	URL                  string              `json:"url"`
	Created              string              `json:"created"`
	LastModified         string              `json:"lastModified"`
	FileLastModified     string              `json:"fileLastModified"`
	BooksCount           int                 `json:"booksCount"`
	BooksReadCount       int                 `json:"booksReadCount"`
	BooksUnreadCount     int                 `json:"booksUnreadCount"`
	BooksInProgressCount int                 `json:"booksInProgressCount"`
	Metadata             seriesMetadataDTO   `json:"metadata"`
	BooksMetadata        booksMetadataAggDTO `json:"booksMetadata"`
	Deleted              bool                `json:"deleted"`
	Oneshot              bool                `json:"oneshot"`
}

func seriesToDTO(sv *model.SeriesView, lastMod int64) seriesDTO {
	total := sv.BooksCount
	title := sv.Name
	locks := sv.Locks
	if locks != nil && locks["title"] {
		title = sv.Name
	}
	return seriesDTO{
		ID: sv.ID, LibraryID: sv.LibraryID, Name: sv.Name, URL: "",
		Created: sv.CreatedAt, LastModified: sv.UpdatedAt, FileLastModified: fileTime(lastMod),
		BooksCount: sv.BooksCount, BooksReadCount: sv.BooksReadCount, BooksUnreadCount: sv.BooksUnreadCount, BooksInProgressCount: sv.BooksInProgressCount,
		Metadata: seriesMetadataDTO{
			Status: sv.Status, StatusLock: lockFlag(locks, "status"),
			Title: title, TitleLock: lockFlag(locks, "title"),
			TitleSort: sv.TitleSort, TitleSortLock: lockFlag(locks, "titleSort"),
			Summary: sv.Summary, SummaryLock: lockFlag(locks, "summary"),
			ReadingDirection: sv.ReadingDirection, ReadingDirectionLock: lockFlag(locks, "readingDirection"),
			Publisher: sv.Publisher, PublisherLock: lockFlag(locks, "publisher"),
			AgeRating: sv.AgeRating, AgeRatingLock: lockFlag(locks, "ageRating"),
			Language: sv.Language, LanguageLock: lockFlag(locks, "language"),
			Genres: nonNilStrings2(sv.Genres), GenresLock: lockFlag(locks, "genres"),
			Tags: nonNilStrings2(sv.Tags), TagsLock: lockFlag(locks, "tags"),
			TotalBookCount: &total, TotalBookCountLock: lockFlag(locks, "totalBookCount"),
			SharingLabels: []string{}, SharingLabelsLock: lockFlag(locks, "sharingLabels"),
			Links: []webLinkDTO{}, LinksLock: lockFlag(locks, "links"),
			AlternateTitles: []any{}, AlternateTitlesLock: lockFlag(locks, "alternateTitles"),
			Created: sv.CreatedAt, LastModified: sv.UpdatedAt,
		},
		BooksMetadata: booksMetadataAggDTO{Authors: []authorDTO{}, NotableEntities: []any{}, Tags: []string{}, ReleaseDate: nil, Summary: "", SummaryNumber: "", Created: sv.CreatedAt, LastModified: sv.UpdatedAt},
		Deleted:       false, Oneshot: false,
	}
}

type pageItemDTO struct {
	Number    int    `json:"number"`
	FileName  string `json:"fileName"`
	MediaType string `json:"mediaType"`
	Width     *int   `json:"width"`
	Height    *int   `json:"height"`
	SizeBytes *int64 `json:"sizeBytes"`
	Size      string `json:"size"`
}

func pagesToDTO(pages []model.Page) []pageItemDTO {
	out := make([]pageItemDTO, 0, len(pages))
	for _, p := range pages {
		d := pageItemDTO{Number: p.Index + 1, FileName: p.FileName, MediaType: p.MediaType}
		if p.Width > 0 {
			w := p.Width
			d.Width = &w
		}
		if p.Height > 0 {
			h := p.Height
			d.Height = &h
		}
		sz := p.SizeBytes
		d.SizeBytes = &sz
		d.Size = formatBytes(sz)
		out = append(out, d)
	}
	return out
}

type libraryDTO struct {
	ID                                string   `json:"id"`
	Name                              string   `json:"name"`
	Root                              string   `json:"root"`
	ImportComicInfoBook               bool     `json:"importComicInfoBook"`
	ImportComicInfoSeries             bool     `json:"importComicInfoSeries"`
	ImportComicInfoCollection         bool     `json:"importComicInfoCollection"`
	ImportComicInfoReadList           bool     `json:"importComicInfoReadList"`
	ImportComicInfoSeriesAppendVolume bool     `json:"importComicInfoSeriesAppendVolume"`
	ImportEpubBook                    bool     `json:"importEpubBook"`
	ImportEpubSeries                  bool     `json:"importEpubSeries"`
	ImportMylarSeries                 bool     `json:"importMylarSeries"`
	ImportLocalArtwork                bool     `json:"importLocalArtwork"`
	ImportBarcodeIsbn                 bool     `json:"importBarcodeIsbn"`
	ScanForceModifiedTime             bool     `json:"scanForceModifiedTime"`
	ScanInterval                      string   `json:"scanInterval"`
	ScanOnStartup                     bool     `json:"scanOnStartup"`
	ScanCbx                           bool     `json:"scanCbx"`
	ScanPdf                           bool     `json:"scanPdf"`
	ScanEpub                          bool     `json:"scanEpub"`
	ScanDirectoryExclusions           []string `json:"scanDirectoryExclusions"`
	RepairExtensions                  bool     `json:"repairExtensions"`
	ConvertToCbz                      bool     `json:"convertToCbz"`
	EmptyTrashAfterScan               bool     `json:"emptyTrashAfterScan"`
	SeriesCover                       string   `json:"seriesCover"`
	HashFiles                         bool     `json:"hashFiles"`
	HashPages                         bool     `json:"hashPages"`
	HashKoreader                      bool     `json:"hashKoreader"`
	AnalyzeDimensions                 bool     `json:"analyzeDimensions"`
	OneshotsDirectory                 *string  `json:"oneshotsDirectory"`
	Unavailable                       bool     `json:"unavailable"`
	LastScanAt                        string   `json:"lastScanAt,omitempty"`
}

func libraryToDTO(l *model.Library, includeRoot bool) libraryDTO {
	root := ""
	if includeRoot {
		root = l.Root
	}
	return libraryDTO{
		ID: l.ID, Name: l.Name, Root: root,
		ImportComicInfoBook: false, ImportComicInfoSeries: false, ImportComicInfoCollection: false, ImportComicInfoReadList: false,
		ImportComicInfoSeriesAppendVolume: false, ImportEpubBook: false, ImportEpubSeries: false, ImportMylarSeries: false,
		ImportLocalArtwork: false, ImportBarcodeIsbn: false, ScanForceModifiedTime: false, ScanInterval: "DISABLED",
		ScanOnStartup: false, ScanCbx: true, ScanPdf: false, ScanEpub: false,
		ScanDirectoryExclusions: []string{"#recycle", "@Recycle", "@eaDir"},
		RepairExtensions:        false, ConvertToCbz: false, EmptyTrashAfterScan: false, SeriesCover: "FIRST_UNREAD_OR_FIRST",
		HashFiles: true, HashPages: false, HashKoreader: false, AnalyzeDimensions: true, OneshotsDirectory: nil, Unavailable: false,
		LastScanAt: l.LastScanAt,
	}
}

func formatBytes(n int64) string {
	if n < 0 {
		n = 0
	}
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KiB", "MiB", "GiB", "TiB"}
	v := float64(n)
	i := -1
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}

// --- aggregate helpers ---

// seriesViews assembles series with per-user progress counters from raw books.
func seriesViews(all []*model.Series, books []*model.Book, progress map[string]*model.Progress) []*model.SeriesView {
	bySeries := map[string][]*model.Book{}
	for _, b := range books {
		if b.Deleted {
			continue
		}
		bySeries[b.SeriesID] = append(bySeries[b.SeriesID], b)
	}
	out := make([]*model.SeriesView, 0, len(all))
	for _, s := range all {
		sv := &model.SeriesView{Series: *s}
		for _, b := range bySeries[s.ID] {
			sv.BooksCount++
			if p := progress[b.ID]; p != nil {
				if p.Completed {
					sv.BooksReadCount++
				} else {
					sv.BooksInProgressCount++
				}
			}
			if b.FileMtime > sv.FileMtime {
				sv.FileMtime = b.FileMtime
			}
		}
		sv.BooksUnreadCount = sv.BooksCount - sv.BooksReadCount - sv.BooksInProgressCount
		if sv.BooksUnreadCount < 0 {
			sv.BooksUnreadCount = 0
		}
		if sv.BooksCount == 0 {
			continue // series whose files all vanished stay in the DB (for progress) but are hidden
		}
		out = append(out, sv)
	}
	return out
}

func sortSeriesViews(list []*model.SeriesView, field string, desc bool) {
	less := func(a, b *model.SeriesView) bool { return strings.ToLower(a.Name) < strings.ToLower(b.Name) }
	switch field {
	case "createdDate", "created":
		less = func(a, b *model.SeriesView) bool { return a.CreatedAt < b.CreatedAt }
	case "lastModifiedDate", "lastModified":
		less = func(a, b *model.SeriesView) bool { return a.UpdatedAt < b.UpdatedAt }
	case "fileLastModified":
		less = func(a, b *model.SeriesView) bool { return a.FileMtime < b.FileMtime }
	case "booksCount":
		less = func(a, b *model.SeriesView) bool { return a.BooksCount < b.BooksCount }
	case "metadata.titleSort", "titleSort", "name", "title":
		// default
	}
	sort.SliceStable(list, func(i, j int) bool {
		if less(list[i], list[j]) == less(list[j], list[i]) {
			return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
		}
		if desc {
			return less(list[j], list[i])
		}
		return less(list[i], list[j])
	})
}

func sortBooks(list []*model.Book, progress map[string]*model.Progress, field string, desc bool) {
	less := func(a, b *model.Book) bool {
		if a.NumberSort != b.NumberSort {
			return a.NumberSort < b.NumberSort
		}
		return a.Name < b.Name
	}
	switch field {
	case "name":
		less = func(a, b *model.Book) bool { return strings.ToLower(a.Name) < strings.ToLower(b.Name) }
	case "createdDate", "created":
		less = func(a, b *model.Book) bool { return a.CreatedAt < b.CreatedAt }
	case "lastModifiedDate", "lastModified":
		less = func(a, b *model.Book) bool { return a.UpdatedAt < b.UpdatedAt }
	case "fileLastModified":
		less = func(a, b *model.Book) bool { return a.FileMtime < b.FileMtime }
	case "metadata.title":
		less = func(a, b *model.Book) bool { return strings.ToLower(a.Title) < strings.ToLower(b.Title) }
	case "readProgress.readDate":
		less = func(a, b *model.Book) bool {
			pa, pb := progress[a.ID], progress[b.ID]
			sa, sb := "", ""
			if pa != nil {
				sa = pa.ReadDate
			}
			if pb != nil {
				sb = pb.ReadDate
			}
			if sa == sb {
				return a.NumberSort < b.NumberSort
			}
			return sa < sb
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		if desc {
			return less(list[j], list[i])
		}
		return less(list[i], list[j])
	})
}

func urlPathEscape(s string) string { return url.PathEscape(s) }
