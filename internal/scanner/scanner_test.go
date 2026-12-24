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
	"testing"
	"time"

	"komga-lite/internal/model"
	"komga-lite/internal/store"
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

func TestScanNestedChaptersAndRescan(t *testing.T) {
	root := t.TempDir()
	libRoot := filepath.Join(root, "comics")
	storeDir := filepath.Join(root, "data")
	st, err := store.Open(filepath.Join(storeDir, "test.db"))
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

	// A normal archive in a series folder.
	writeZip(t, filepath.Join(libRoot, "海贼王", "vol1.cbz"), map[string][]byte{
		"001.png": red, "002.png": blue,
	})
	// An archive whose sub-folders are chapters; junk entries must be ignored.
	writeZip(t, filepath.Join(libRoot, "海贼王", "合集.cbz"), map[string][]byte{
		"第1话/001.png":            red,
		"第1话/002.png":            blue,
		"第2话/001.png":            green,
		"第3话/上/001.png":          red,
		"第3话/下/001.png":          blue,
		"第10话/001.png":           green,
		"__MACOSX/第1话/._001.png": red,
		"第1话/._001.png":          red,
		"说明.txt":                 []byte("not an image"),
	})
	// Root-level archive: one series per archive.
	writeZip(t, filepath.Join(libRoot, "独立短篇.cbz"), map[string][]byte{
		"Ch1/001.png": red, "Ch2/001.png": blue,
	})

	sc := New(st)
	res, err := sc.ScanLibrary(context.Background(), lib)
	if err != nil {
		t.Fatal(err)
	}
	if res.Warnings == nil {
		t.Log("no warnings")
	}
	if res.Series != 2 {
		t.Fatalf("series=%d want 2 (warnings=%v)", res.Series, res.Warnings)
	}
	if res.Books != 8 {
		t.Fatalf("books=%d want 8 (warnings=%v)", res.Books, res.Warnings)
	}

	books, err := st.ListBooks(lib.ID, "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	// 海贼王: vol1 + 5 chapters from 合集.
	var onePiece []*model.Book
	for _, b := range books {
		if b.SeriesTitle == "海贼王" {
			onePiece = append(onePiece, b)
		}
	}
	if len(onePiece) != 6 {
		t.Fatalf("海贼王 books=%d want 6: %+v", len(onePiece), onePiece)
	}
	// Ordering is numberSort; multi-chapter archive forces a stable 1..N sequence.
	for i, b := range onePiece {
		if b.NumberSort != float64(i+1) {
			t.Errorf("book %d (%s) numberSort=%v want %d", i, b.Title, b.NumberSort, i+1)
		}
	}
	titles := make([]string, len(onePiece))
	for i, b := range onePiece {
		titles[i] = b.Title
	}
	// Find and check chapter page counts.
	counts := map[string]int{}
	for _, b := range onePiece {
		counts[b.Title] = b.PageCount
	}
	if counts["vol1"] != 2 || counts["第1话"] != 2 || counts["第3话 / 上"] != 1 {
		t.Errorf("unexpected page counts: %v (titles=%v)", counts, titles)
	}
	// The two pages of 第1话 are sorted and dimensions were read.
	var ch1 *model.Book
	for _, b := range onePiece {
		if b.Title == "第1话" {
			ch1 = b
		}
	}
	if ch1 == nil || ch1.ChapterPath != "第1话" || ch1.Name != "合集 - 第1话" {
		t.Fatalf("chapter metadata wrong: %+v", ch1)
	}
	pages, err := st.GetBookPages(ch1.ID)
	if err != nil || len(pages) != 2 {
		t.Fatalf("pages: %v %v", pages, err)
	}
	if pages[0].FileName != "001.png" || pages[1].FileName != "002.png" || pages[0].Width != 32 || pages[0].Height != 48 {
		t.Errorf("unexpected pages: %+v", pages)
	}

	// Rescan without changes: counts, IDs and numberSort must remain stable.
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
			t.Errorf("unchanged book %s updated_at changed: %s -> %s", b.Title, before[b.ID], b.UpdatedAt)
		}
	}

	// Set progress on 第1话, then rewrite 合集 adding 第4话: 第1话 ID stays, progress survives.
	// Create a real user for progress persistence test.
	u, err := st.CreateUser("reader@example.com", "hash", []string{"USER"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetProgress(u.ID, ch1.ID, 1, false, "", ""); err != nil {
		t.Fatal(err)
	}
	writeZip(t, filepath.Join(libRoot, "海贼王", "合集.cbz"), map[string][]byte{
		"第1话/001.png": red,
		"第1话/002.png": blue,
		"第4话/001.png": green,
	})
	res3, err := sc.ScanLibrary(context.Background(), lib)
	if err != nil {
		t.Fatal(err)
	}
	if res3.Removed != 4 {
		t.Errorf("res3 removed=%d want 4 (%+v)", res3.Removed, res3)
	}
	ch1b, err := st.GetBook(ch1.ID)
	if err != nil || ch1b.Deleted || ch1b.Title != "第1话" {
		t.Fatalf("第1话 should be stable and live: %+v err=%v", ch1b, err)
	}
	p, err := st.GetProgress(u.ID, ch1.ID)
	if err != nil || p.Page != 1 {
		t.Fatalf("progress lost after rescan: %+v err=%v", p, err)
	}
	all, _ := st.ListBooks(lib.ID, "", "", nil)
	var live, deleted int
	for _, b := range all {
		if b.Deleted {
			deleted++
		} else {
			live++
		}
	}
	if live != 5 { // vol1, 第1话, 第4话, 独立短篇 Ch1, Ch2
		t.Errorf("live=%d want 5, deleted=%d", live, deleted)
	}
	if deleted != 4 {
		t.Errorf("deleted=%d want 4 (第2话, 第3话/上, 第3话/下, 第10话)", deleted)
	}
}
