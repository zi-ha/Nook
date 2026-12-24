package scanner

import (
	"archive/zip"
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"nook/internal/archive"
	"nook/internal/model"
	"nook/internal/store"
)

func pngBytes(w, h int, c color.RGBA) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func writeZip(t *testing.T, path string, files map[string][]byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestArchiveIsSingleBook verifies the Komga-like model: one archive is always
// one book (all nested images sorted naturally inside it), and directories
// containing archives become series.
func TestArchiveIsSingleBook(t *testing.T) {
	root := t.TempDir()
	libRoot := filepath.Join(root, "comics")
	st, err := store.Open(filepath.Join(root, "data", "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, err := st.CreateLibrary("测试库", libRoot)
	if err != nil {
		t.Fatal(err)
	}

	red := pngBytes(32, 48, color.RGBA{200, 30, 30, 255})
	blue := pngBytes(32, 48, color.RGBA{30, 30, 200, 255})
	green := pngBytes(32, 48, color.RGBA{30, 200, 30, 255})

	writeZip(t, filepath.Join(libRoot, "海贼王", "vol1.cbz"), map[string][]byte{
		"001.png": red, "002.png": blue,
	})
	// Nested folders are pages of ONE book, not separate books. Junk is ignored.
	nested := map[string][]byte{
		"Ch1/001.png":            red,
		"Ch1/002.png":            blue,
		"Ch2/001.png":            green,
		"Ch10/001.png":           red,
		"__MACOSX/Ch1/._001.png": red,
		"Ch1/._001.png":          red,
		"说明.txt":                 []byte("not an image"),
	}
	writeZip(t, filepath.Join(libRoot, "海贼王", "合集.cbz"), nested)
	// Root-level archive: one series per archive.
	writeZip(t, filepath.Join(libRoot, "独立短篇.cbz"), map[string][]byte{
		"Ch1/001.png": red, "Ch2/001.png": blue,
	})

	sc := New(st)
	res, err := sc.ScanLibrary(context.Background(), lib)
	if err != nil {
		t.Fatal(err)
	}
	if res.Series != 2 {
		t.Fatalf("series=%d want 2 (warnings=%v)", res.Series, res.Warnings)
	}
	if res.Books != 3 {
		t.Fatalf("books=%d want 3 (warnings=%v)", res.Books, res.Warnings)
	}

	books, err := st.ListBooks(lib.ID, "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	var onePiece []*model.Book
	for _, b := range books {
		if b.SeriesTitle == "海贼王" {
			onePiece = append(onePiece, b)
		}
		if b.ChapterPath != "" {
			t.Errorf("book %q still uses virtual chapter path %q", b.Name, b.ChapterPath)
		}
	}
	if len(onePiece) != 2 {
		t.Fatalf("海贼王 books=%d want 2: %+v", len(onePiece), onePiece)
	}
	if onePiece[0].Title != "vol1" || onePiece[0].NumberSort != 1 || onePiece[0].PageCount != 2 {
		t.Errorf("vol1 metadata wrong: %+v", onePiece[0])
	}
	if onePiece[1].Title != "合集" || onePiece[1].NumberSort != 2 || onePiece[1].PageCount != 4 {
		t.Errorf("合集 should be one 4-page book: %+v", onePiece[1])
	}
	if onePiece[1].ID != model.BookID(lib.ID, "海贼王/合集.cbz", "") {
		t.Errorf("book ID should be derived from archive only")
	}

	pages, err := st.GetBookPages(onePiece[1].ID)
	if err != nil || len(pages) != 4 {
		t.Fatalf("pages: %v %v", pages, err)
	}
	wantEntries := []string{"Ch1/001.png", "Ch1/002.png", "Ch2/001.png", "Ch10/001.png"}
	for i, want := range wantEntries {
		if pages[i].EntryName != want {
			t.Errorf("page[%d] entry=%q want %q", i, pages[i].EntryName, want)
		}
	}
	if pages[0].Width != 32 || pages[0].Height != 48 {
		t.Errorf("dimensions not read: %+v", pages[0])
	}
	// The archive stays one book but exposes its folders as navigable chapters.
	wantChapters := []model.Chapter{
		{Index: 0, Title: "Ch1", Path: "Ch1", StartPage: 1, PageCount: 2},
		{Index: 1, Title: "Ch2", Path: "Ch2", StartPage: 3, PageCount: 1},
		{Index: 2, Title: "Ch10", Path: "Ch10", StartPage: 4, PageCount: 1},
	}
	if len(onePiece[1].Chapters) != len(wantChapters) {
		t.Fatalf("合集 chapters=%+v want %+v", onePiece[1].Chapters, wantChapters)
	}
	for i, want := range wantChapters {
		if onePiece[1].Chapters[i] != want {
			t.Errorf("chapter[%d]=%+v want %+v", i, onePiece[1].Chapters[i], want)
		}
	}
	if len(onePiece[0].Chapters) != 0 {
		t.Errorf("root-only archive should have no internal chapters: %+v", onePiece[0].Chapters)
	}

	seriesList, err := st.ListSeries(lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	var rootSeries *model.Series
	for _, s := range seriesList {
		if s.Name == "独立短篇" {
			rootSeries = s
		}
	}
	if rootSeries == nil {
		t.Fatalf("root archive series missing: %+v", seriesList)
	}
	rootBooks, _ := st.ListBooks(lib.ID, rootSeries.ID, "", nil)
	if len(rootBooks) != 1 || rootBooks[0].PageCount != 2 || rootBooks[0].Title != "独立短篇" {
		t.Fatalf("root archive should be one 2-page book: %+v", rootBooks)
	}

	// Rescan without changes: counts, IDs and timestamps must remain stable.
	before := map[string]string{}
	for _, b := range books {
		before[b.ID] = b.UpdatedAt
	}
	time.Sleep(1100 * time.Millisecond)
	res2, err := sc.ScanLibrary(context.Background(), lib)
	if err != nil {
		t.Fatal(err)
	}
	if res2.NewBooks != 0 || res2.Removed != 0 || res2.NewSeries != 0 {
		t.Errorf("rescan should be a no-op, got %+v", res2)
	}
	books2, _ := st.ListBooks(lib.ID, "", "", nil)
	if len(books2) != len(books) {
		t.Fatalf("rescan changed book count: %d -> %d", len(books), len(books2))
	}
	for _, b := range books2 {
		if b.UpdatedAt != before[b.ID] {
			t.Errorf("unchanged book %s updated_at changed: %s -> %s", b.Name, before[b.ID], b.UpdatedAt)
		}
	}

	// Progress survives rewriting the archive (same archive path = same book ID).
	u, err := st.CreateUser("reader@example.com", "hash", []string{"USER"})
	if err != nil {
		t.Fatal(err)
	}
	target := onePiece[1]
	if err := st.SetProgress(u.ID, target.ID, 2, false, "", ""); err != nil {
		t.Fatal(err)
	}
	nested["Ch3/001.png"] = green
	writeZip(t, filepath.Join(libRoot, "海贼王", "合集.cbz"), nested)
	res3, err := sc.ScanLibrary(context.Background(), lib)
	if err != nil {
		t.Fatal(err)
	}
	if res3.NewBooks != 0 || res3.Removed != 0 {
		t.Errorf("changed archive should keep its book ID: %+v", res3)
	}
	b, err := st.GetBook(target.ID)
	if err != nil || b.Deleted || b.PageCount != 5 {
		t.Fatalf("book should be updated in place: %+v err=%v", b, err)
	}
	p, err := st.GetProgress(u.ID, target.ID)
	if err != nil || p.Page != 2 {
		t.Fatalf("progress lost after archive update: %+v err=%v", p, err)
	}

	// Deleting an archive soft-deletes its single book and keeps progress.
	if err := os.Remove(filepath.Join(libRoot, "海贼王", "vol1.cbz")); err != nil {
		t.Fatal(err)
	}
	res4, err := sc.ScanLibrary(context.Background(), lib)
	if err != nil {
		t.Fatal(err)
	}
	if res4.Removed != 1 {
		t.Errorf("removed=%d want 1", res4.Removed)
	}
}

// TestGroupIntoChapters covers the folder-to-chapter mapping used for in-book
// navigation while keeping one archive = one book.
func TestGroupIntoChapters(t *testing.T) {
	mk := func(names ...string) []model.ScannedPage {
		out := make([]model.ScannedPage, 0, len(names))
		for _, n := range names {
			out = append(out, model.ScannedPage{EntryName: n, FileName: pathBase(n), MediaType: "image/jpeg"})
		}
		sort.SliceStable(out, func(i, j int) bool { return archive.NaturalLess(out[i].EntryName, out[j].EntryName) })
		return out
	}

	// Shared wrapper folder is stripped from chapter titles; root image = 卷首.
	pages, chapters := groupIntoChapters(mk(
		"封面.jpg", "作品/第1话/001.jpg", "作品/第1话/002.jpg", "作品/第2话/001.jpg",
	))
	wantTitles := []string{"卷首", "第1话", "第2话"}
	wantStarts := []int{1, 2, 4}
	wantCounts := []int{1, 2, 1}
	if len(chapters) != len(wantTitles) {
		t.Fatalf("chapters=%+v want %v", chapters, wantTitles)
	}
	for i, c := range chapters {
		if c.Title != wantTitles[i] || c.StartPage != wantStarts[i] || c.PageCount != wantCounts[i] {
			t.Errorf("chapter[%d]=%+v want title=%q start=%d pages=%d", i, c, wantTitles[i], wantStarts[i], wantCounts[i])
		}
	}
	wantOrder := []string{"封面.jpg", "作品/第1话/001.jpg", "作品/第1话/002.jpg", "作品/第2话/001.jpg"}
	for i, p := range pages {
		if p.EntryName != wantOrder[i] {
			t.Errorf("page[%d]=%q want %q", i, p.EntryName, wantOrder[i])
		}
	}

	// A single wrapper containing every image is still one plain book.
	pages, chapters = groupIntoChapters(mk("作品/001.jpg", "作品/002.jpg"))
	if len(chapters) != 0 || len(pages) != 2 || pages[0].EntryName != "作品/001.jpg" {
		t.Errorf("single wrapper should have no chapters: pages=%+v chapters=%+v", pages, chapters)
	}

	// Nested parts keep their full relative folder path as title.
	_, chapters = groupIntoChapters(mk("第3话/上/001.jpg", "第3话/下/001.jpg", "第4话/001.jpg"))
	if len(chapters) != 3 || chapters[0].Title != "第3话 / 上" || chapters[1].Title != "第3话 / 下" || chapters[2].Title != "第4话" {
		t.Errorf("nested chapter titles wrong: %+v", chapters)
	}
}
