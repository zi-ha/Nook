package api_test

import (
	"errors"
	"image/color"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"nook/internal/api"
	"nook/internal/scanner"
	"nook/internal/store"
)

// setupComicInfoEnv creates one library with a single archive that embeds ComicInfo.xml.
func setupComicInfoEnv(t *testing.T) (*testEnv, string, map[string][]byte) {
	t.Helper()
	root := t.TempDir()
	comics := filepath.Join(root, "comics")
	st, err := store.Open(filepath.Join(root, "data", "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	hash, _ := bcrypt.GenerateFromPassword([]byte("admin-pass"), bcrypt.MinCost)
	if _, err := st.CreateUser("admin@example.com", string(hash), []string{"ADMIN"}); err != nil {
		t.Fatal(err)
	}
	hash2, _ := bcrypt.GenerateFromPassword([]byte("reader-pass"), bcrypt.MinCost)
	if _, err := st.CreateUser("reader@example.com", string(hash2), []string{"USER"}); err != nil {
		t.Fatal(err)
	}

	red := pngData(40, 60, color.RGBA{220, 40, 40, 255})
	blue := pngData(40, 60, color.RGBA{40, 40, 220, 255})
	comicInfo := `<ComicInfo>
  <Title>初遇</Title>
  <Series>海贼王</Series>
  <Number>1</Number>
  <Summary>路飞出海。</Summary>
  <Publisher>集英社</Publisher>
  <Year>2024</Year>
  <Month>3</Month>
  <Day>15</Day>
  <Writer>尾田荣一郎</Writer>
  <Penciller>尾田荣一郎</Penciller>
  <Genre>冒险, 热血</Genre>
  <Tags>少年</Tags>
  <LanguageISO>zh</LanguageISO>
  <Manga>YesAndRightToLeft</Manga>
</ComicInfo>`
	files := map[string][]byte{
		"ComicInfo.xml": []byte(comicInfo),
		"001.png":       red,
		"002.png":       blue,
	}
	zipFile(t, filepath.Join(comics, "海贼王", "v01.cbz"), files)

	sc := scanner.New(st)
	s := api.New(st, sc, api.Config{DataDir: filepath.Join(root, "data"), Version: "test"})
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	env := &testEnv{t: t, srv: ts, st: st, admin: basicClient("admin@example.com", "admin-pass"), alice: basicClient("reader@example.com", "reader-pass")}

	status, body, _ := env.do(env.admin, "POST", "/api/v1/libraries", map[string]any{"name": "主库", "root": comics})
	if status != 200 {
		t.Fatalf("create library: %d %s", status, body)
	}
	var lib struct {
		ID string `json:"id"`
	}
	checkJSON(t, body, &lib)
	status, body, _ = env.do(env.admin, "POST", "/api/v1/libraries/"+lib.ID+"/scan", nil)
	if status != 200 {
		t.Fatalf("scan: %d %s", status, body)
	}
	return env, lib.ID, files
}

func TestComicInfoImportAndMetadataEditing(t *testing.T) {
	e, libID, files := setupComicInfoEnv(t)
	seriesList := getSeries(e, e.admin)
	if len(seriesList) != 1 {
		t.Fatalf("want 1 series, got %+v", seriesList)
	}
	s := seriesList[0]
	if s.Name != "海贼王" || s.Metadata.Title != "海贼王" {
		t.Fatalf("unexpected series: %+v", s.Metadata)
	}
	// Series inherits summary/publisher/language from first chapter and reading direction from Manga=YesAndRightToLeft.
	metaResp := mustReq(t, e, e.admin, "GET", "/api/v1/series/"+s.ID)
	var sm struct {
		Metadata struct {
			Summary          string   `json:"summary"`
			Publisher        string   `json:"publisher"`
			Language         string   `json:"language"`
			ReadingDirection string   `json:"readingDirection"`
			Genres           []string `json:"genres"`
		} `json:"metadata"`
	}
	checkJSON(t, []byte(metaResp), &sm)
	if sm.Metadata.Summary != "路飞出海。" || sm.Metadata.Publisher != "集英社" || sm.Metadata.Language != "zh" || sm.Metadata.ReadingDirection != "RIGHT_TO_LEFT" || len(sm.Metadata.Genres) != 0 {
		t.Fatalf("series metadata from ComicInfo: %+v", sm.Metadata)
	}

	books := getBooks(e, e.admin, s.ID)
	if len(books) != 1 {
		t.Fatalf("want 1 book, got %d", len(books))
	}
	bID := books[0].ID
	// Book DTO from the test helper does not include all fields; fetch raw JSON.
	var rawBook struct {
		Name     string `json:"name"`
		Metadata struct {
			Title       string   `json:"title"`
			Summary     string   `json:"summary"`
			Publisher   string   `json:"publisher"`
			Language    string   `json:"language"`
			Tags        []string `json:"tags"`
			ReleaseDate *string  `json:"releaseDate"`
			Authors     []struct {
				Name string `json:"name"`
				Role string `json:"role"`
			} `json:"authors"`
		} `json:"metadata"`
	}
	checkJSON(t, []byte(mustReq(t, e, e.admin, "GET", "/api/v1/books/"+bID)), &rawBook)
	if rawBook.Metadata.Title != "初遇" || rawBook.Metadata.Summary != "路飞出海。" || rawBook.Metadata.Publisher != "集英社" || rawBook.Metadata.Language != "zh" {
		t.Fatalf("book metadata not imported: %+v", rawBook.Metadata)
	}
	if rawBook.Metadata.ReleaseDate == nil || *rawBook.Metadata.ReleaseDate != "2024-03-15" {
		t.Fatalf("release date: %+v", rawBook.Metadata.ReleaseDate)
	}
	if len(rawBook.Metadata.Tags) != 3 { // 少年 + 冒险 + 热血
		t.Fatalf("tags = %v", rawBook.Metadata.Tags)
	}
	if len(rawBook.Metadata.Authors) != 2 {
		t.Fatalf("authors = %+v", rawBook.Metadata.Authors)
	}

	// --- permissions: regular user cannot edit metadata ---
	status, _, _ := e.do(e.alice, "PATCH", "/api/v1/books/"+bID+"/metadata", map[string]any{"title": "x"})
	if status != 403 {
		t.Fatalf("non-admin metadata edit should be 403, got %d", status)
	}

	// --- edit book metadata with locks ---
	status, body, _ := e.do(e.admin, "PATCH", "/api/v1/books/"+bID+"/metadata", map[string]any{
		"title": "自定义标题", "titleLock": true,
		"tags": []string{"收藏", "精读"}, "tagsLock": true,
		"numberSort": 5, "numberSortLock": true,
	})
	if status != 200 {
		t.Fatalf("patch book metadata: %d %s", status, body)
	}
	var patched struct {
		Metadata struct {
			Title      string   `json:"title"`
			TitleLock  bool     `json:"titleLock"`
			Tags       []string `json:"tags"`
			NumberSort float64  `json:"numberSort"`
			Summary    string   `json:"summary"`
		} `json:"metadata"`
	}
	checkJSON(t, body, &patched)
	if patched.Metadata.Title != "自定义标题" || !patched.Metadata.TitleLock || len(patched.Metadata.Tags) != 2 || patched.Metadata.NumberSort != 5 {
		t.Fatalf("patched metadata = %+v", patched.Metadata)
	}

	// --- rewrite archive ComicInfo and refresh metadata: locked fields stay, unlocked update ---
	updated := []byte(`<ComicInfo><Title>新的标题</Title><Summary>新的简介。</Summary><Tags>新标签</Tags><Manga>No</Manga></ComicInfo>`)
	files2 := map[string][]byte{"ComicInfo.xml": updated, "001.png": files["001.png"], "002.png": files["002.png"]}
	comicsRoot := getLibraryRoot(t, e, libID)
	zipFile(t, filepath.Join(comicsRoot, "海贼王", "v01.cbz"), files2)

	status, _, _ = e.do(e.admin, "POST", "/api/v1/books/"+bID+"/metadata/refresh", nil)
	if status != 202 {
		t.Fatalf("refresh book metadata: %d", status)
	}
	checkJSON(t, []byte(mustReq(t, e, e.admin, "GET", "/api/v1/books/"+bID)), &rawBook)
	if rawBook.Metadata.Title != "自定义标题" {
		t.Fatalf("locked title overwritten: %q", rawBook.Metadata.Title)
	}
	if rawBook.Metadata.Summary != "新的简介。" {
		t.Fatalf("unlocked summary not refreshed: %q", rawBook.Metadata.Summary)
	}
	if len(rawBook.Metadata.Tags) != 2 || rawBook.Metadata.Tags[0] != "收藏" {
		t.Fatalf("locked tags overwritten: %v", rawBook.Metadata.Tags)
	}

	// --- edit series metadata with locks, then rescan and confirm preservation ---
	status, body, _ = e.do(e.admin, "PATCH", "/api/v1/series/"+s.ID+"/metadata", map[string]any{
		"title": "我的航海王", "titleLock": true,
		"status": "ENDED", "statusLock": true,
		"summary": "原创简介", "summaryLock": true,
		"genres": []string{"冒险", "奇幻"}, "genresLock": true,
		"tags":      []string{"神作"},
		"ageRating": 12, "ageRatingLock": true,
	})
	if status != 200 {
		t.Fatalf("patch series metadata: %d %s", status, body)
	}
	var seriesPatched struct {
		Name     string `json:"name"`
		Metadata struct {
			Title     string   `json:"title"`
			Status    string   `json:"status"`
			Summary   string   `json:"summary"`
			Genres    []string `json:"genres"`
			AgeRating *int     `json:"ageRating"`
			TitleLock bool     `json:"titleLock"`
		} `json:"metadata"`
	}
	checkJSON(t, body, &seriesPatched)
	if seriesPatched.Metadata.Title != "我的航海王" || seriesPatched.Metadata.Status != "ENDED" || seriesPatched.Metadata.Summary != "原创简介" || len(seriesPatched.Metadata.Genres) != 2 || seriesPatched.Metadata.AgeRating == nil || *seriesPatched.Metadata.AgeRating != 12 || !seriesPatched.Metadata.TitleLock {
		t.Fatalf("series patch not applied: %+v", seriesPatched.Metadata)
	}
	status, _, _ = e.do(e.admin, "POST", "/api/v1/libraries/"+libID+"/scan", nil)
	if status != 200 {
		t.Fatalf("rescan failed: %d", status)
	}
	all := getSeries(e, e.admin)
	if len(all) != 1 || all[0].Name != "我的航海王" || all[0].Metadata.Status != "ENDED" || all[0].Metadata.Summary != "原创简介" {
		t.Fatalf("locked series metadata lost after rescan: %+v", all)
	}
	// Invalid series status is rejected.
	status, _, _ = e.do(e.admin, "PATCH", "/api/v1/series/"+s.ID+"/metadata", map[string]any{"status": "BOGUS"})
	if status != 400 {
		t.Fatalf("invalid series status should be 400, got %d", status)
	}

	// --- real analyze endpoints ---
	for _, path := range []string{"/api/v1/books/" + bID + "/analyze", "/api/v1/series/" + s.ID + "/analyze", "/api/v1/libraries/" + libID + "/analyze", "/api/v1/libraries/" + libID + "/metadata/refresh"} {
		status, body, _ = e.do(e.admin, "POST", path, nil)
		if status != 202 {
			t.Fatalf("POST %s = %d %s", path, status, body)
		}
	}
	// pages survive analyze and still carry dimensions
	status, body, _ = e.do(e.admin, "GET", "/api/v1/books/"+bID+"/pages", nil)
	var pages []struct {
		Width  *int `json:"width"`
		Height *int `json:"height"`
	}
	checkJSON(t, body, &pages)
	if status != 200 || len(pages) != 2 || pages[0].Width == nil || *pages[0].Width != 40 || *pages[0].Height != 60 {
		t.Fatalf("pages after analyze: %d %s", status, body)
	}
}

func getLibraryRoot(t *testing.T, e *testEnv, libID string) string {
	t.Helper()
	var lib struct {
		Root string `json:"root"`
	}
	checkJSON(t, []byte(mustReq(t, e, e.admin, "GET", "/api/v1/libraries/"+libID)), &lib)
	if lib.Root == "" {
		t.Fatalf("library root missing")
	}
	return lib.Root
}

func TestTrashAndAnalysisLifecycle(t *testing.T) {
	e, libID, files := setupComicInfoEnv(t)
	seriesList := getSeries(e, e.admin)
	sID := seriesList[0].ID
	books := getBooks(e, e.admin, sID)
	bID := books[0].ID
	// active read progress
	status, _, _ := e.do(e.admin, "PATCH", "/api/v1/books/"+bID+"/read-progress", map[string]any{"page": 1})
	if status != 204 {
		t.Fatalf("set progress: %d", status)
	}

	// delete archive on disk -> scan soft-deletes the book but keeps the row/progress
	comicsRoot := getLibraryRoot(t, e, libID)
	archivePath := filepath.Join(comicsRoot, "海贼王", "v01.cbz")
	if err := os.Remove(archivePath); err != nil {
		t.Fatal(err)
	}
	status, body, _ := e.do(e.admin, "POST", "/api/v1/libraries/"+libID+"/scan", nil)
	if status != 200 || !strings.Contains(string(body), `"removedBooks":1`) {
		t.Fatalf("scan after delete: %d %s", status, body)
	}
	if status, _, _ := e.do(e.admin, "GET", "/api/v1/books/"+bID, nil); status != 404 {
		t.Fatalf("soft-deleted book should be 404 via API, got %d", status)
	}
	if _, err := e.st.GetBook(bID); err != nil {
		t.Fatalf("soft-deleted row should still exist in DB: %v", err)
	}
	if _, err := e.st.GetProgress(getUserID(t, e.st, "admin@example.com"), bID); err != nil {
		t.Fatalf("soft-deleted book should keep progress: %v", err)
	}

	// restore archive -> same book ID and progress come back
	zipFile(t, archivePath, files)
	status, _, _ = e.do(e.admin, "POST", "/api/v1/libraries/"+libID+"/scan", nil)
	if status != 200 {
		t.Fatalf("rescan restore: %d", status)
	}
	books = getBooks(e, e.admin, sID)
	if len(books) != 1 || books[0].ID != bID || books[0].ReadProgress == nil {
		t.Fatalf("restored book lost id/progress: %+v", books)
	}

	// delete again and empty trash permanently removes the book/series records
	if err := os.Remove(archivePath); err != nil {
		t.Fatal(err)
	}
	if status, _, _ := e.do(e.admin, "POST", "/api/v1/libraries/"+libID+"/scan", nil); status != 200 {
		t.Fatalf("scan 2 failed")
	}
	status, body, _ = e.do(e.admin, "POST", "/api/v1/libraries/"+libID+"/empty-trash", nil)
	if status != 202 {
		t.Fatalf("empty trash: %d %s", status, body)
	}
	if _, err := e.st.GetBook(bID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("book should be purged after empty-trash, got %v", err)
	}
	if _, err := e.st.GetSeries(sID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("series without books should be purged after empty-trash, got %v", err)
	}
}

func getUserID(t *testing.T, st *store.Store, email string) string {
	t.Helper()
	u, err := st.GetUserByEmail(email)
	if err != nil {
		t.Fatal(err)
	}
	return u.ID
}
