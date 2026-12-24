// Package scanner walks comic libraries and turns archives into series and books.
//
// The key extension over stock Komga: when an archive contains image files in
// several sub-directories, every directory that directly contains images
// becomes its own virtual book (i.e. a chapter the reader can select), instead
// of flattening the whole archive into one book.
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

// ScanLibrary scans one library incrementally. It is safe to call concurrently:
// scans are queued behind a mutex.
func (s *Scanner) ScanLibrary(ctx context.Context, lib *model.Library) (model.ScanResult, error) {
	return s.scanLibrary(ctx, lib, false)
}

// AnalyzeLibrary forces a full re-parse of every archive in the library.
func (s *Scanner) AnalyzeLibrary(ctx context.Context, lib *model.Library) (model.ScanResult, error) {
	return s.scanLibrary(ctx, lib, true)
}

func (s *Scanner) scanLibrary(ctx context.Context, lib *model.Library, force bool) (model.ScanResult, error) {
	start := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()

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

	type archiveFile struct {
		rel string
		abs string
		mod int64
		sz  int64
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

	groups := map[string]*model.ScannedSeries{}
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return res, err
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

		prev := prevByArchive[f.rel]
		unchanged := len(prev) > 0 && !force
		for _, b := range prev {
			if b.FileMtime != f.mod || b.SizeBytes != f.sz || b.PageCount <= 0 {
				unchanged = false
				break
			}
		}
		if unchanged {
			grp.Books = append(grp.Books, reuseBooks(prev)...)
			continue
		}

		books, warn := scanArchive(lib.ID, f.rel, f.abs, f.mod, f.sz)
		if warn != "" {
			res.Warnings = appendWarning(res.Warnings, warn)
		}
		grp.Books = append(grp.Books, books...)
	}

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

// seriesIdentity maps an archive path to its series grouping.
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

// reuseBooks converts already-indexed books into scan candidates without reopening the archive.
func reuseBooks(prev []*model.Book) []model.ScannedBook {
	out := make([]model.ScannedBook, 0, len(prev))
	multi := len(prev) > 1
	for i, b := range prev {
		if b.ChapterPath != "" {
			multi = true
		}
		out = append(out, model.ScannedBook{
			ID:          b.ID,
			ScanKey:     b.ScanKey,
			ArchivePath: b.ArchivePath,
			ArchiveName: b.ArchiveName,
			ChapterPath: b.ChapterPath,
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
			Multi:       multi,
			ArchiveRel:  b.ArchivePath,
			ChapterIdx:  i,
		})
	}
	return out
}

type imageGroup struct {
	dir   string
	pages []model.ScannedPage
}

// scanArchive opens one archive and produces one virtual book per image-bearing directory.
func scanArchive(libraryID, rel, abs string, mod, sz int64) ([]model.ScannedBook, string) {
	a, err := archive.Open(abs)
	if err != nil {
		return nil, fmt.Sprintf("%s: %v", rel, err)
	}
	defer a.Close()

	groupMap := map[string]*imageGroup{}
	for _, ent := range a.Entries() {
		if archive.IsIgnoredEntry(ent.Name) {
			continue
		}
		mt, ok := archive.MediaTypeForName(ent.Name)
		if !ok {
			continue
		}
		dir := archive.EntryDir(ent.Name)
		g := groupMap[dir]
		if g == nil {
			g = &imageGroup{dir: dir}
			groupMap[dir] = g
		}
		// Only determine dimensions for formats the standard decoders understand.
		w, h := imageDimensions(a, ent.Name, mt)
		g.pages = append(g.pages, model.ScannedPage{
			EntryName: ent.Name,
			FileName:  pathBase(ent.Name),
			MediaType: mt,
			Width:     w,
			Height:    h,
			SizeBytes: ent.Size,
		})
	}
	if len(groupMap) == 0 {
		return nil, ""
	}

	dirs := make([]string, 0, len(groupMap))
	for d := range groupMap {
		dirs = append(dirs, d)
	}
	sort.Slice(dirs, func(i, j int) bool { return archive.NaturalLess(dirs[i], dirs[j]) })

	// Locate ComicInfo.xml files (archive root and per-chapter directories).
	infoEntries := map[string]string{}
	for _, ent := range a.Entries() {
		if strings.EqualFold(pathBase(ent.Name), "comicinfo.xml") {
			dir := archive.EntryDir(ent.Name)
			if _, ok := infoEntries[dir]; !ok {
				infoEntries[dir] = ent.Name
			}
		}
	}
	infoCache := map[string]*comicinfo.Info{}
	loadInfo := func(dir string) *comicinfo.Info {
		if ci, ok := infoCache[dir]; ok {
			return ci
		}
		var ci *comicinfo.Info
		if name := infoEntries[dir]; name != "" {
			if rc, err := a.Open(name); err == nil {
				if parsed, perr := comicinfo.Parse(rc); perr == nil {
					ci = parsed
				}
				_ = rc.Close()
			}
		}
		infoCache[dir] = ci
		return ci
	}
	chapterInfo := func(dir string) *comicinfo.Info {
		if ci := loadInfo(dir); ci != nil {
			return ci
		}
		if dir != "" {
			return loadInfo("")
		}
		return nil
	}

	archiveBase := strings.TrimSuffix(pathBase(rel), filepath.Ext(rel))
	multi := !(len(dirs) == 1 && dirs[0] == "")
	mediaType := archiveMediaType(rel)
	fileHash := quickHash(rel, fmt.Sprint(sz), fmt.Sprint(mod))

	books := make([]model.ScannedBook, 0, len(dirs))
	for idx, d := range dirs {
		g := groupMap[d]
		sort.SliceStable(g.pages, func(i, j int) bool { return archive.NaturalLess(g.pages[i].EntryName, g.pages[j].EntryName) })
		title := archiveBase
		if d != "" {
			title = strings.ReplaceAll(d, "/", " / ")
		}
		numSort := 1.0
		numText := "1"
		if !multi {
			if v, txt, ok := archive.ExtractNumber(archiveBase); ok {
				numSort, numText = v, txt
			}
		} else {
			leaf := d
			if leaf == "" {
				leaf = archiveBase
			} else if i := strings.LastIndex(leaf, "/"); i >= 0 {
				leaf = leaf[i+1:]
			}
			if v, txt, ok := archive.ExtractNumber(leaf); ok {
				numSort, numText = v, txt
			} else {
				numSort, numText = float64(idx+1), fmt.Sprint(idx+1)
			}
		}
		var ci *comicinfo.Info
		if infoEntries[d] != "" || d != "" {
			ci = chapterInfo(d)
		}
		if ci != nil {
			if ci.Title != "" {
				title = ci.Title
			}
			if !multi && ci.Number != "" {
				if f, err := strconv.ParseFloat(strings.TrimSpace(ci.Number), 64); err == nil {
					numSort, numText = f, strings.TrimSpace(ci.Number)
				}
			}
		}
		name := archiveBase
		if multi {
			if d != "" {
				name = archiveBase + " - " + title
			}
		}
		chapterPath := d
		var summary, publisher, language, releaseDate, mangaDir string
		var tags []string
		var authors []model.Author
		if ci != nil {
			summary = ci.Summary
			publisher = ci.Publisher
			language = ci.LanguageISO
			releaseDate = ci.ReleaseDate
			tags = ci.AllTags()
			authors = append([]model.Author{}, ci.Authors...)
			mangaDir = ci.ReadingDirection()
		}
		books = append(books, model.ScannedBook{
			ID:          model.BookID(libraryID, rel, chapterPath),
			ScanKey:     rel + "\x00" + chapterPath,
			ArchivePath: rel,
			ArchiveName: archiveBase,
			ChapterPath: chapterPath,
			Name:        name,
			Title:       title,
			NumberText:  numText,
			NumberSort:  numSort,
			PageCount:   len(g.pages),
			SizeBytes:   sz,
			MediaType:   mediaType,
			FileMtime:   mod,
			FileHash:    fileHash,
			Summary:     summary,
			Publisher:   publisher,
			Language:    language,
			ReleaseDate: releaseDate,
			Tags:        tags,
			Authors:     authors,
			MangaDir:    mangaDir,
			Pages:       g.pages,
			Multi:       multi,
			ArchiveRel:  rel,
			ChapterIdx:  idx,
		})
	}
	return books, ""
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
// When a series contains multi-chapter archives, numberSort becomes the
// 1-based position in natural archive/chapter order so that Tachiyomi/Mihon's
// chapter numbering and progress endpoint line up with what users see.
func orderSeriesBooks(grp *model.ScannedSeries) {
	hasMulti := false
	for _, b := range grp.Books {
		if b.Multi {
			hasMulti = true
			break
		}
	}
	sort.SliceStable(grp.Books, func(i, j int) bool {
		a, b := grp.Books[i], grp.Books[j]
		if a.ArchiveRel != b.ArchiveRel {
			return archive.NaturalLess(a.ArchiveRel, b.ArchiveRel)
		}
		if a.ChapterIdx != b.ChapterIdx {
			return a.ChapterIdx < b.ChapterIdx
		}
		return archive.NaturalLess(a.Title, b.Title)
	})
	if hasMulti {
		for i := range grp.Books {
			grp.Books[i].NumberSort = float64(i + 1)
			grp.Books[i].NumberText = fmt.Sprint(i + 1)
		}
		return
	}
	sort.SliceStable(grp.Books, func(i, j int) bool {
		a, b := grp.Books[i], grp.Books[j]
		if a.NumberSort != b.NumberSort {
			return a.NumberSort < b.NumberSort
		}
		return archive.NaturalLess(a.ArchiveRel, b.ArchiveRel)
	})
}

// --- analysis & metadata refresh ---

// AnalyzeBook re-parses the archive containing the book, refreshing pages and
// file-derived metadata for every chapter in that archive.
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
	books, warn := scanArchive(libraryID, rel, abs, fi.ModTime().Unix(), fi.Size())
	if len(books) == 0 {
		if warn != "" {
			return fmt.Errorf("%s", warn)
		}
		return fmt.Errorf("no readable pages in %s", rel)
	}
	return s.store.SaveBookAnalysis(libraryID, seriesID, rel, books)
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
	infoEntries := map[string]string{}
	for _, ent := range a.Entries() {
		if strings.EqualFold(pathBase(ent.Name), "comicinfo.xml") {
			dir := archive.EntryDir(ent.Name)
			if _, ok := infoEntries[dir]; !ok {
				infoEntries[dir] = ent.Name
			}
		}
	}
	if len(infoEntries) == 0 {
		return nil
	}
	for _, b := range books {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := infoEntries[b.ChapterPath]
		if name == "" && b.ChapterPath != "" {
			name = infoEntries[""]
		}
		if name == "" {
			continue
		}
		rc, err := a.Open(name)
		if err != nil {
			continue
		}
		ci, perr := comicinfo.Parse(rc)
		_ = rc.Close()
		if perr != nil || ci == nil {
			continue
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
