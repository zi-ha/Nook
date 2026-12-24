// Package scanner walks comic libraries and turns archives into series and books.
//
// The model follows Komga: every archive file is one book (like an EPUB, which
// stays a single book even though it contains an internal chapter structure),
// and every directory that directly contains archives is one series. Images
// inside an archive may live in nested sub-folders; they are all pages of the
// same book, ordered naturally by their full path inside the archive. Internal
// folders never become separate books.
package scanner

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "golang.org/x/image/webp"

	"nook/internal/archive"
	"nook/internal/comicinfo"
	"nook/internal/model"
	"nook/internal/store"
)

type Scanner struct {
	store *store.Store
	mu    sync.Mutex // scans are serialized; SQLite writes stay predictable
}

func New(st *store.Store) *Scanner { return &Scanner{store: st} }

func isArchiveFile(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".cbz", ".zip", ".cbr", ".rar":
		return true
	}
	return false
}

func isIgnoredDir(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch strings.ToLower(name) {
	case "@eadir", "#recycle", "@recycle", "$recycle.bin", "system volume information", "__macosx", "lost+found":
		return true
	}
	return false
}

// scanConcurrency bounds parallel archive parsing. Dimension probing reads only
// image headers, so a handful of workers keeps CPU busy without large memory use.
func scanConcurrency() int {
	n := runtime.NumCPU()
	if n > 4 {
		n = 4
	}
	if n < 1 {
		n = 1
	}
	return n
}

// ScanLibrary scans one library incrementally. It is safe to call concurrently:
// scans are queued behind a mutex.
func (s *Scanner) ScanLibrary(ctx context.Context, lib *model.Library) (model.ScanResult, error) {
	return s.scanLibrary(ctx, lib, false)
}

// AnalyzeLibrary forces a full re-parse of every archive in the library.
func (s *Scanner) AnalyzeLibrary(ctx context.Context, lib *model.Library) (model.ScanResult, error) {
	return s.scanLibrary(ctx, lib, true)
}

type archiveFile struct {
	rel string
	abs string
	mod int64
	sz  int64
}

func (s *Scanner) scanLibrary(ctx context.Context, lib *model.Library, force bool) (model.ScanResult, error) {
	start := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	// Return decoded-page/scan garbage to the OS once a scan is done instead of
	// keeping it in Go's heap until the next GC cycle.
	defer func() {
		runtime.GC()
		debug.FreeOSMemory()
	}()

	var res model.ScanResult
	rootAbs, err := filepath.Abs(lib.Root)
	if err != nil {
		return res, fmt.Errorf("invalid library path: %w", err)
	}
	info, err := os.Stat(rootAbs)
	if err != nil {
		return res, fmt.Errorf("library path is not accessible: %w", err)
	}
	if !info.IsDir() {
		return res, fmt.Errorf("library path is not a directory: %s", rootAbs)
	}

	// State of the previous scan, used for incremental rescans.
	liveBooks, err := s.store.ListBooks(lib.ID, "", "", boolPtr(false))
	if err != nil {
		return res, err
	}
	prevByArchive := map[string][]*model.Book{}
	for _, b := range liveBooks {
		prevByArchive[b.ArchivePath] = append(prevByArchive[b.ArchivePath], b)
	}

	var files []archiveFile
	walkErr := filepath.WalkDir(rootAbs, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil {
			if p == rootAbs {
				return werr
			}
			res.Warnings = appendWarning(res.Warnings, fmt.Sprintf("%s: %v", p, werr))
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			if p != rootAbs && isIgnoredDir(d.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || !isArchiveFile(d.Name()) {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			res.Warnings = appendWarning(res.Warnings, fmt.Sprintf("%s: %v", p, err))
			return nil
		}
		rel, err := filepath.Rel(rootAbs, p)
		if err != nil {
			return nil
		}
		files = append(files, archiveFile{rel: filepath.ToSlash(rel), abs: p, mod: fi.ModTime().Unix(), sz: fi.Size()})
		return nil
	})
	if walkErr != nil {
		return res, walkErr
	}
	sort.Slice(files, func(i, j int) bool { return archive.NaturalLess(files[i].rel, files[j].rel) })

	// Reuse unchanged single-book archives; parse the rest in a bounded pool.
	results := make([]*model.ScannedBook, len(files))
	var todo []int
	for i, f := range files {
		prev := prevByArchive[f.rel]
		// Only the current model's shape is reusable: exactly one root book
		// whose content hash was produced by the current scanner model (older
		// rows without internal chapters are re-parsed once).
		if len(prev) == 1 && prev[0].ChapterPath == "" && prev[0].FileMtime == f.mod &&
			prev[0].SizeBytes == f.sz && prev[0].PageCount > 0 && !force &&
			prev[0].FileHash == bookFileHash(f.rel, f.sz, f.mod) {
			b := reuseBook(prev[0])
			results[i] = &b
			continue
		}
		todo = append(todo, i)
	}

	if len(todo) > 0 {
		workers := scanConcurrency()
		if workers > len(todo) {
			workers = len(todo)
		}
		jobs := make(chan int)
		var mu sync.Mutex
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for idx := range jobs {
					if ctx.Err() != nil {
						continue
					}
					f := files[idx]
					book, warn := scanArchive(lib.ID, f.rel, f.abs, f.mod, f.sz)
					if warn != "" {
						mu.Lock()
						res.Warnings = appendWarning(res.Warnings, warn)
						mu.Unlock()
					}
					if book != nil {
						results[idx] = book
					}
				}
			}()
		}
		for _, idx := range todo {
			if err := ctx.Err(); err != nil {
				close(jobs)
				wg.Wait()
				return res, err
			}
			jobs <- idx
		}
		close(jobs)
		wg.Wait()
		if err := ctx.Err(); err != nil {
			return res, err
		}
	}

	groups := map[string]*model.ScannedSeries{}
	for i, f := range files {
		b := results[i]
		if b == nil {
			continue
		}
		seriesKey, seriesName := seriesIdentity(f.rel)
		grp := groups[seriesKey]
		if grp == nil {
			grp = &model.ScannedSeries{
				ID:      model.SeriesID(lib.ID, seriesKey),
				PathKey: seriesKey,
				Name:    seriesName,
				Status:  "ONGOING",
			}
			groups[seriesKey] = grp
		}
		if f.mod > grp.FileMtime {
			grp.FileMtime = f.mod
		}
		grp.Books = append(grp.Books, *b)
	}
	// Keep groups with no readable archives out of the scan result; their
	// previous rows will be soft-deleted by ApplyScan.
	scanned := make([]model.ScannedSeries, 0, len(groups))
	for _, grp := range groups {
		if len(grp.Books) == 0 {
			continue
		}
		orderSeriesBooks(grp)
		scanned = append(scanned, *grp)
	}
	sort.Slice(scanned, func(i, j int) bool { return archive.NaturalLess(scanned[i].Name, scanned[j].Name) })

	out, err := s.store.ApplyScan(lib.ID, scanned, res.Warnings)
	if err != nil {
		return out, err
	}
	_ = s.store.TouchLibraryScan(lib.ID)
	out.DurationSec = time.Since(start).Seconds()
	if out.Warnings == nil {
		out.Warnings = res.Warnings
	}
	return out, nil
}

func appendWarning(list []string, w string) []string {
	if len(list) >= 50 {
		return list
	}
	return append(list, w)
}

func boolPtr(b bool) *bool { return &b }

// seriesIdentity maps an archive path to its series grouping, matching Komga:
// - Archive directly in the library root: one series per archive, named after the archive.
// - Archive inside a folder: all archives directly in that folder belong to one series named after the folder.
func seriesIdentity(rel string) (key, name string) {
	dir := archive.EntryDir(rel)
	base := strings.TrimSuffix(filepath.Base(rel), filepath.Ext(rel))
	if dir == "" {
		return "file:" + base, base
	}
	return "dir:" + dir, pathBase(dir)
}

func pathBase(p string) string {
	i := strings.LastIndex(p, "/")
	if i >= 0 {
		return p[i+1:]
	}
	return p
}

func archiveMediaType(rel string) string {
	switch strings.ToLower(filepath.Ext(rel)) {
	case ".cbr", ".rar":
		return "application/x-rar-compressed"
	default:
		return "application/zip"
	}
}

func quickHash(parts ...string) string {
	h := sha1.Sum([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(h[:])
}

// scanModelVersion is mixed into the file hash so rows produced by an older
// scanner model (before internal chapters existed) are re-parsed once.
const scanModelVersion = "book-v2-chapters"

func bookFileHash(rel string, size, mod int64) string {
	return quickHash(rel, fmt.Sprint(size), fmt.Sprint(mod), scanModelVersion)
}

// reuseBook converts an already-indexed book into a scan candidate without reopening the archive.
func reuseBook(b *model.Book) model.ScannedBook {
	return model.ScannedBook{
		ID:          b.ID,
		ScanKey:     b.ScanKey,
		ArchivePath: b.ArchivePath,
		ArchiveName: b.ArchiveName,
		ChapterPath: "",
		Name:        b.Name,
		Title:       b.Title,
		NumberText:  b.NumberText,
		NumberSort:  b.NumberSort,
		PageCount:   b.PageCount,
		SizeBytes:   b.SizeBytes,
		MediaType:   b.MediaType,
		FileMtime:   b.FileMtime,
		FileHash:    b.FileHash,
		Summary:     b.Summary,
		Publisher:   b.Publisher,
		Language:    b.Language,
		ReleaseDate: b.ReleaseDate,
		Tags:        b.Tags,
		Authors:     b.Authors,
		AgeRating:   b.AgeRating,
		Pages:       nil, // keep existing pages
		Chapters:    b.Chapters,
		ArchiveRel:  b.ArchivePath,
	}
}

// findComicInfo picks the ComicInfo.xml of an archive. The archive root is
// canonical; if it is absent and there is exactly one nested ComicInfo.xml it
// is used as a fallback for archives exported with a single top-level folder.
func findComicInfo(entries []archive.Entry) string {
	fallback := ""
	count := 0
	for _, ent := range entries {
		if !strings.EqualFold(pathBase(ent.Name), "comicinfo.xml") {
			continue
		}
		if archive.EntryDir(ent.Name) == "" {
			return ent.Name
		}
		count++
		fallback = ent.Name
	}
	if count == 1 {
		return fallback
	}
	return ""
}

// scanArchive opens one archive and produces exactly one book containing every
// readable image as a page, like Komga (and like an EPUB being a single book).
func scanArchive(libraryID, rel, abs string, mod, sz int64) (*model.ScannedBook, string) {
	a, err := archive.Open(abs)
	if err != nil {
		return nil, fmt.Sprintf("%s: %v", rel, err)
	}
	defer a.Close()
	entries := a.Entries()

	pages := make([]model.ScannedPage, 0, len(entries))
	for _, ent := range entries {
		if archive.IsIgnoredEntry(ent.Name) {
			continue
		}
		mt, ok := archive.MediaTypeForName(ent.Name)
		if !ok {
			continue
		}
		w, h := imageDimensions(a, ent.Name, mt)
		pages = append(pages, model.ScannedPage{
			EntryName: ent.Name,
			FileName:  pathBase(ent.Name),
			MediaType: mt,
			Width:     w,
			Height:    h,
			SizeBytes: ent.Size,
		})
	}
	if len(pages) == 0 {
		return nil, ""
	}
	sort.SliceStable(pages, func(i, j int) bool { return archive.NaturalLess(pages[i].EntryName, pages[j].EntryName) })
	pages, chapters := groupIntoChapters(pages)

	var ci *comicinfo.Info
	if infoName := findComicInfo(entries); infoName != "" {
		if rc, err := a.Open(infoName); err == nil {
			if parsed, perr := comicinfo.Parse(rc); perr == nil {
				ci = parsed
			}
			_ = rc.Close()
		}
	}

	archiveBase := strings.TrimSuffix(pathBase(rel), filepath.Ext(rel))
	title := archiveBase
	numSort := 0.0
	numText := ""
	if v, txt, ok := archive.ExtractNumber(archiveBase); ok {
		numSort, numText = v, txt
	}
	var summary, publisher, language, releaseDate, mangaDir string
	var tags []string
	var authors []model.Author
	if ci != nil {
		if ci.Title != "" {
			title = ci.Title
		}
		if ci.Number != "" {
			if f, err := strconv.ParseFloat(strings.TrimSpace(ci.Number), 64); err == nil {
				numSort, numText = f, strings.TrimSpace(ci.Number)
			}
		}
		summary = ci.Summary
		publisher = ci.Publisher
		language = ci.LanguageISO
		releaseDate = ci.ReleaseDate
		tags = ci.AllTags()
		authors = append([]model.Author{}, ci.Authors...)
		mangaDir = ci.ReadingDirection()
	}
	return &model.ScannedBook{
		ID:          model.BookID(libraryID, rel, ""),
		ScanKey:     rel + "\x00",
		ArchivePath: rel,
		ArchiveName: archiveBase,
		ChapterPath: "",
		Name:        archiveBase,
		Title:       title,
		NumberText:  numText,
		NumberSort:  numSort,
		PageCount:   len(pages),
		SizeBytes:   sz,
		MediaType:   archiveMediaType(rel),
		FileMtime:   mod,
		FileHash:    bookFileHash(rel, sz, mod),
		Summary:     summary,
		Publisher:   publisher,
		Language:    language,
		ReleaseDate: releaseDate,
		Tags:        tags,
		Authors:     authors,
		MangaDir:    mangaDir,
		Pages:       pages,
		Chapters:    chapters,
		ArchiveRel:  rel,
	}, ""
}

// groupIntoChapters keeps every archive as ONE book while recording the
// archive's internal folders as navigable chapters. Pages directly inside a
// folder belong to that folder's chapter; loose root-level images form a
// leading "卷首" chapter. Chapters are ordered naturally; a single wrapper
// folder containing several chapter folders is transparent in display titles.
// When the archive has no usable folder split (all pages in one place) the
// page list is returned unchanged with no chapters.
func groupIntoChapters(pages []model.ScannedPage) ([]model.ScannedPage, []model.Chapter) {
	groups := make(map[string][]model.ScannedPage)
	var keys []string
	for _, pg := range pages {
		dir := archive.EntryDir(pg.EntryName)
		if _, ok := groups[dir]; !ok {
			keys = append(keys, dir)
		}
		groups[dir] = append(groups[dir], pg)
	}
	if len(keys) < 2 {
		return pages, []model.Chapter{}
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i] == "" {
			return keys[j] != ""
		}
		if keys[j] == "" {
			return false
		}
		return archive.NaturalLess(keys[i], keys[j])
	})

	// Strip a shared wrapper folder (e.g. "作品名/第1话", "作品名/第2话")
	// from display titles only; stored paths keep the full directory.
	wrapper := ""
	allUnderWrapper := true
	wrapperCount := 0
	for _, k := range keys {
		if k == "" {
			continue
		}
		top := k
		if i := strings.IndexByte(k, '/'); i >= 0 {
			top = k[:i]
		}
		if wrapperCount == 0 {
			wrapper = top
		} else if wrapper != top {
			allUnderWrapper = false
		}
		wrapperCount++
	}
	if wrapperCount == 0 || !allUnderWrapper {
		wrapper = ""
	} else {
		for _, k := range keys {
			if k == "" {
				continue
			}
			if k == wrapper {
				wrapper = ""
				break
			}
		}
	}

	out := make([]model.ScannedPage, 0, len(pages))
	chapters := make([]model.Chapter, 0, len(keys))
	for i, k := range keys {
		ps := groups[k]
		title := "卷首"
		if k != "" {
			display := k
			if wrapper != "" && strings.HasPrefix(k, wrapper+"/") {
				display = strings.TrimPrefix(k, wrapper+"/")
			}
			title = strings.ReplaceAll(display, "/", " / ")
		}
		start := len(out) + 1
		out = append(out, ps...)
		chapters = append(chapters, model.Chapter{
			Index:     i,
			Title:     title,
			Path:      k,
			StartPage: start,
			PageCount: len(ps),
		})
	}
	return out, chapters
}

func imageDimensions(a archive.Archive, name, mediaType string) (int, int) {
	switch mediaType {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
	default:
		return 0, 0
	}
	rc, err := a.Open(name)
	if err != nil {
		return 0, 0
	}
	defer rc.Close()
	cfg, _, err := image.DecodeConfig(io.LimitReader(rc, 16<<20))
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

// orderSeriesBooks gives every series a deterministic reading order.
// Parsed numbers (from ComicInfo or the archive filename) are used first, with
// natural path order as tie-breaker. If numbering is missing or duplicated,
// numberSort is normalised to 1..N so Komga clients and Tachiyomi progress
// endpoints never see two books sharing a chapter number.
func orderSeriesBooks(grp *model.ScannedSeries) {
	sort.SliceStable(grp.Books, func(i, j int) bool {
		a, b := grp.Books[i], grp.Books[j]
		an, bn := a.NumberSort > 0, b.NumberSort > 0
		if an && bn && a.NumberSort != b.NumberSort {
			return a.NumberSort < b.NumberSort
		}
		if an != bn {
			return an
		}
		return archive.NaturalLess(a.ArchiveRel, b.ArchiveRel)
	})
	valid := true
	for i := range grp.Books {
		b := grp.Books[i]
		if b.NumberSort <= 0 || (i > 0 && b.NumberSort <= grp.Books[i-1].NumberSort) {
			valid = false
			break
		}
	}
	if valid {
		return
	}
	for i := range grp.Books {
		grp.Books[i].NumberSort = float64(i + 1)
		if strings.TrimSpace(grp.Books[i].NumberText) == "" || grp.Books[i].NumberText == "0" {
			grp.Books[i].NumberText = strconv.Itoa(i + 1)
		}
	}
}

// --- analysis & metadata refresh ---

// AnalyzeBook re-parses the archive containing the book, refreshing pages and
// file-derived metadata for the book.
func (s *Scanner) AnalyzeBook(ctx context.Context, bookID string) error {
	book, err := s.store.GetBook(bookID)
	if err != nil {
		return err
	}
	if book.Deleted {
		return store.ErrNotFound
	}
	return s.analyzeArchive(ctx, book.LibraryID, book.SeriesID, book.ArchivePath)
}

// AnalyzeSeries re-parses every archive belonging to a series.
func (s *Scanner) AnalyzeSeries(ctx context.Context, seriesID string) error {
	series, err := s.store.GetSeries(seriesID)
	if err != nil {
		return err
	}
	books, err := s.store.ListBooks(series.LibraryID, seriesID, "", boolPtr(false))
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, b := range books {
		if err := ctx.Err(); err != nil {
			return err
		}
		if seen[b.ArchivePath] {
			continue
		}
		seen[b.ArchivePath] = true
		if err := s.analyzeArchive(ctx, series.LibraryID, seriesID, b.ArchivePath); err != nil {
			return err
		}
	}
	return nil
}

func (s *Scanner) analyzeArchive(ctx context.Context, libraryID, seriesID, rel string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	lib, err := s.store.GetLibrary(libraryID)
	if err != nil {
		return err
	}
	abs := filepath.Join(lib.Root, filepath.FromSlash(rel))
	fi, err := os.Stat(abs)
	if err != nil {
		return fmt.Errorf("archive is not accessible: %w", err)
	}
	book, warn := scanArchive(libraryID, rel, abs, fi.ModTime().Unix(), fi.Size())
	if book == nil {
		if warn != "" {
			return fmt.Errorf("%s", warn)
		}
		return fmt.Errorf("no readable pages in %s", rel)
	}
	return s.store.SaveBookAnalysis(libraryID, seriesID, rel, []model.ScannedBook{*book})
}

// RefreshBookMetadata re-reads ComicInfo.xml for one book and updates unlocked fields.
func (s *Scanner) RefreshBookMetadata(ctx context.Context, bookID string) error {
	book, err := s.store.GetBook(bookID)
	if err != nil {
		return err
	}
	if book.Deleted {
		return store.ErrNotFound
	}
	return s.refreshArchiveMetadata(ctx, book.LibraryID, book.ArchivePath)
}

// RefreshSeriesMetadata refreshes ComicInfo metadata for every live book in a series.
func (s *Scanner) RefreshSeriesMetadata(ctx context.Context, seriesID string) error {
	series, err := s.store.GetSeries(seriesID)
	if err != nil {
		return err
	}
	books, err := s.store.ListBooks(series.LibraryID, seriesID, "", boolPtr(false))
	if err != nil {
		return err
	}
	return s.refreshBooks(ctx, books)
}

// RefreshLibraryMetadata refreshes ComicInfo metadata for every live book in a library.
func (s *Scanner) RefreshLibraryMetadata(ctx context.Context, libraryID string) error {
	books, err := s.store.ListBooks(libraryID, "", "", boolPtr(false))
	if err != nil {
		return err
	}
	return s.refreshBooks(ctx, books)
}

func (s *Scanner) refreshBooks(ctx context.Context, books []*model.Book) error {
	seen := map[string]bool{}
	for _, b := range books {
		if err := ctx.Err(); err != nil {
			return err
		}
		key := b.LibraryID + "\x00" + b.ArchivePath
		if seen[key] {
			continue
		}
		seen[key] = true
		if err := s.refreshArchiveMetadata(ctx, b.LibraryID, b.ArchivePath); err != nil {
			return err
		}
	}
	return nil
}

func (s *Scanner) refreshArchiveMetadata(ctx context.Context, libraryID, rel string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	lib, err := s.store.GetLibrary(libraryID)
	if err != nil {
		return err
	}
	books, err := s.store.ListBooks(libraryID, "", rel, boolPtr(false))
	if err != nil {
		return err
	}
	if len(books) == 0 {
		return nil
	}
	abs := filepath.Join(lib.Root, filepath.FromSlash(rel))
	a, err := archive.Open(abs)
	if err != nil {
		return err
	}
	defer a.Close()
	infoName := findComicInfo(a.Entries())
	if infoName == "" {
		return nil
	}
	rc, err := a.Open(infoName)
	if err != nil {
		return err
	}
	ci, perr := comicinfo.Parse(rc)
	_ = rc.Close()
	if perr != nil || ci == nil {
		return nil
	}
	for _, b := range books {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.applyComicInfo(b, ci); err != nil {
			return err
		}
	}
	return nil
}

func (s *Scanner) applyComicInfo(b *model.Book, ci *comicinfo.Info) error {
	locks := b.Locks
	if locks == nil {
		locks = map[string]bool{}
	}
	b.Locks = locks
	if !locks["title"] && ci.Title != "" {
		b.Title = ci.Title
	}
	if ci.Number != "" {
		if f, err := strconv.ParseFloat(strings.TrimSpace(ci.Number), 64); err == nil {
			if !locks["numberSort"] {
				b.NumberSort = f
			}
			if !locks["number"] {
				b.NumberText = strings.TrimSpace(ci.Number)
			}
		}
	}
	if !locks["summary"] && ci.Summary != "" {
		b.Summary = ci.Summary
	}
	if !locks["publisher"] && ci.Publisher != "" {
		b.Publisher = ci.Publisher
	}
	if !locks["language"] && ci.LanguageISO != "" {
		b.Language = ci.LanguageISO
	}
	if !locks["releaseDate"] && ci.ReleaseDate != "" {
		b.ReleaseDate = ci.ReleaseDate
	}
	if !locks["tags"] && len(ci.AllTags()) > 0 {
		b.Tags = ci.AllTags()
	}
	if !locks["authors"] && len(ci.Authors) > 0 {
		b.Authors = append([]model.Author{}, ci.Authors...)
	}
	return s.store.SaveBookMetadata(b)
}
