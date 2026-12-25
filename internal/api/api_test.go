package api_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/cookiejar"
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

type testEnv struct {
	t     *testing.T
	srv   *httptest.Server
	st    *store.Store
	admin *http.Client // basic-auth client for admin@example.com
	alice *http.Client // basic-auth client for reader@example.com
}

func pngData(w, h int, c color.RGBA) []byte {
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

func zipFile(t *testing.T, path string, files map[string][]byte) {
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
		_, _ = w.Write(data)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func basicClient(email, password string) *http.Client {
	c := &http.Client{}
	c.Transport = &basicTransport{base: http.DefaultTransport, user: email, pass: password}
	return c
}

type basicTransport struct {
	base       http.RoundTripper
	user, pass string
}

func (t *basicTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r2 := r.Clone(r.Context())
	r2.SetBasicAuth(t.user, t.pass)
	return t.base.RoundTrip(r2)
}

func setup(t *testing.T) *testEnv {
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
	green := pngData(40, 60, color.RGBA{40, 200, 80, 255})
	// Series 1: four archives in one folder; each archive is one book, even
	// when its pages live in nested folders.
	zipFile(t, filepath.Join(comics, "测试漫画", "v01.cbz"), map[string][]byte{
		"第1话/001.png": red,
		"第1话/002.png": blue,
		"第2话/001.png": green,
		"第3话/001.png": red,
	})
	zipFile(t, filepath.Join(comics, "测试漫画", "v02.cbz"), map[string][]byte{"001.png": blue})
	zipFile(t, filepath.Join(comics, "测试漫画", "v03.cbz"), map[string][]byte{"001.png": green})
	zipFile(t, filepath.Join(comics, "测试漫画", "v04.cbz"), map[string][]byte{"001.png": red})
	// Series 2: root-level archive with nested image folders = one book.
	zipFile(t, filepath.Join(comics, "另一部.cbz"), map[string][]byte{
		"Ch1/001.png": red,
		"Ch2/001.png": blue,
	})
	// Junk that must be ignored.
	if err := os.MkdirAll(filepath.Join(comics, ".hidden"), 0o755); err != nil {
		t.Fatal(err)
	}
	zipFile(t, filepath.Join(comics, ".hidden", "x.cbz"), map[string][]byte{"001.png": red})

	sc := scanner.New(st)
	s := api.New(st, sc, api.Config{DataDir: filepath.Join(root, "data"), Version: "test"})
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)

	env := &testEnv{t: t, srv: ts, st: st, admin: basicClient("admin@example.com", "admin-pass"), alice: basicClient("reader@example.com", "reader-pass")}
	// Create library + scan through the API.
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
	var scanRes struct {
		Series int `json:"series"`
		Books  int `json:"books"`
	}
	checkJSON(t, body, &scanRes)
	if scanRes.Series != 2 || scanRes.Books != 5 {
		t.Fatalf("scan result = %+v, want 2 series / 5 books", scanRes)
	}
	return env
}

func checkJSON(t *testing.T, data []byte, v any) {
	t.Helper()
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, string(data))
	}
}

func (e *testEnv) do(client *http.Client, method, path string, body any) (int, []byte, http.Header) {
	e.t.Helper()
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.srv.URL+path, rdr)
	if err != nil {
		e.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, data, resp.Header
}

type pageT[T any] struct {
	Content          []T  `json:"content"`
	TotalElements    int  `json:"totalElements"`
	TotalPages       int  `json:"totalPages"`
	Last             bool `json:"last"`
	First            bool `json:"first"`
	Number           int  `json:"number"`
	Size             int  `json:"size"`
	NumberOfElements int  `json:"numberOfElements"`
	Empty            bool `json:"empty"`
}

type seriesT struct {
	ID                   string `json:"id"`
	Name                 string `json:"name"`
	BooksCount           int    `json:"booksCount"`
	BooksReadCount       int    `json:"booksReadCount"`
	BooksUnreadCount     int    `json:"booksUnreadCount"`
	BooksInProgressCount int    `json:"booksInProgressCount"`
	FileLastModified     string `json:"fileLastModified"`
	Metadata             struct {
		Title            string   `json:"title"`
		TitleSort        string   `json:"titleSort"`
		TitleLock        bool     `json:"titleLock"`
		Status           string   `json:"status"`
		Summary          string   `json:"summary"`
		Publisher        string   `json:"publisher"`
		Language         string   `json:"language"`
		ReadingDirection string   `json:"readingDirection"`
		Genres           []string `json:"genres"`
		Tags             []string `json:"tags"`
		AgeRating        *int     `json:"ageRating"`
		TotalBookCount   *int     `json:"totalBookCount"`
	} `json:"metadata"`
	BooksMetadata struct {
		Created      string `json:"created"`
		LastModified string `json:"lastModified"`
	} `json:"booksMetadata"`
}

type bookT struct {
	ID               string `json:"id"`
	SeriesID         string `json:"seriesId"`
	Name             string `json:"name"`
	URL              string `json:"url"`
	FileName         string `json:"fileName"`
	Number           int    `json:"number"`
	Size             string `json:"size"`
	FileHash         string `json:"fileHash"`
	FileLastModified string `json:"fileLastModified"`
	Media            struct {
		Status     string `json:"status"`
		MediaType  string `json:"mediaType"`
		PagesCount int    `json:"pagesCount"`
	} `json:"media"`
	Metadata struct {
		Title      string  `json:"title"`
		Number     string  `json:"number"`
		NumberSort float64 `json:"numberSort"`
	} `json:"metadata"`
	ReadProgress *struct {
		Page      int    `json:"page"`
		Completed bool   `json:"completed"`
		ReadDate  string `json:"readDate"`
	} `json:"readProgress"`
}

func getSeries(e *testEnv, client *http.Client) []seriesT {
	status, body, _ := e.do(client, "GET", "/api/v1/series?page=0&size=20&deleted=false&sort=metadata.titleSort,asc", nil)
	if status != 200 {
		e.t.Fatalf("list series: %d %s", status, body)
	}
	var pg pageT[seriesT]
	checkJSON(e.t, body, &pg)
	return pg.Content
}

func getBooks(e *testEnv, client *http.Client, seriesID string) []bookT {
	status, body, _ := e.do(client, "GET", "/api/v1/series/"+seriesID+"/books?unpaged=true&media_status=READY&deleted=false", nil)
	if status != 200 {
		e.t.Fatalf("series books: %d %s", status, body)
	}
	var pg pageT[bookT]
	checkJSON(e.t, body, &pg)
	return pg.Content
}

func TestKomgaProtocolFlow(t *testing.T) {
	e := setup(t)

	// --- unauthenticated / bad credentials ---
	status, _, hdr := e.do(http.DefaultClient, "GET", "/api/v1/libraries", nil)
	if status != 401 || !strings.Contains(hdr.Get("WWW-Authenticate"), "Basic") {
		t.Fatalf("expected 401 with Basic challenge, got %d %q", status, hdr.Get("WWW-Authenticate"))
	}
	status, _, _ = e.do(basicClient("admin@example.com", "wrong"), "GET", "/api/v1/libraries", nil)
	if status != 401 {
		t.Fatalf("wrong password should yield 401, got %d", status)
	}
	status, _, _ = e.do(http.DefaultClient, "GET", "/opds/v1.2/catalog", nil)
	if status != 401 {
		t.Fatalf("OPDS without auth should be 401, got %d", status)
	}

	// --- public endpoints ---
	status, body, _ := e.do(http.DefaultClient, "GET", "/api/v1/health", nil)
	if status != 200 || !strings.Contains(string(body), "UP") {
		t.Fatalf("health: %d %s", status, body)
	}

	// --- current user ---
	status, body, _ = e.do(e.admin, "GET", "/api/v2/users/me", nil)
	if status != 200 {
		t.Fatalf("me: %d %s", status, body)
	}
	var me struct {
		Email string   `json:"email"`
		Roles []string `json:"roles"`
	}
	checkJSON(t, body, &me)
	if me.Email != "admin@example.com" || len(me.Roles) != 2 {
		t.Fatalf("unexpected me: %+v", me)
	}

	// --- libraries ---
	status, body, _ = e.do(e.admin, "GET", "/api/v1/libraries", nil)
	var libs []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Root string `json:"root"`
	}
	checkJSON(t, body, &libs)
	if status != 200 || len(libs) != 1 || libs[0].Root == "" || libs[0].Name != "主库" {
		t.Fatalf("libraries admin: %d %+v", status, libs)
	}
	status, body, _ = e.do(e.alice, "GET", "/api/v1/libraries", nil)
	checkJSON(t, body, &libs)
	if len(libs) != 1 || libs[0].Root != "" {
		t.Fatalf("library root must be hidden from non-admin: %+v", libs)
	}
	status, _, _ = e.do(e.alice, "POST", "/api/v1/libraries", map[string]any{"name": "x", "root": "/tmp"})
	if status != 403 {
		t.Fatalf("non-admin create library should be 403, got %d", status)
	}

	// --- series listing (Mihon style) ---
	all := getSeries(e, e.admin)
	if len(all) != 2 {
		t.Fatalf("want 2 series, got %+v", all)
	}
	var main seriesT
	for _, s := range all {
		if s.Name == "测试漫画" {
			main = s
		}
	}
	if main.ID == "" || main.BooksCount != 4 || main.BooksUnreadCount != 4 || main.Metadata.TotalBookCount == nil || *main.Metadata.TotalBookCount != 4 {
		t.Fatalf("bad series DTO: %+v", main)
	}
	if main.BooksMetadata.Created == "" || main.FileLastModified == "" {
		t.Fatalf("missing aggregate fields: %+v", main)
	}

	// Search and read-status filters.
	status, body, _ = e.do(e.admin, "GET", "/api/v1/series?search=测试&deleted=false", nil)
	var searchPg pageT[seriesT]
	checkJSON(t, body, &searchPg)
	if status != 200 || len(searchPg.Content) != 1 || searchPg.Content[0].Name != "测试漫画" {
		t.Fatalf("search failed: %d %s", status, body)
	}
	status, body, _ = e.do(e.admin, "GET", "/api/v1/series?read_status=READ&deleted=false", nil)
	checkJSON(t, body, &searchPg)
	if len(searchPg.Content) != 0 {
		t.Fatalf("no series should be READ yet: %s", body)
	}

	// --- books in a series: one archive = one book ---
	books := getBooks(e, e.admin, main.ID)
	if len(books) != 4 {
		t.Fatalf("want 4 books, got %d: %+v", len(books), books)
	}
	wantTitles := []string{"v01", "v02", "v03", "v04"}
	for i, b := range books {
		if b.Metadata.Title != wantTitles[i] || b.Name != wantTitles[i] {
			t.Errorf("book[%d] title=%q name=%q want %q", i, b.Metadata.Title, b.Name, wantTitles[i])
		}
		if b.Metadata.NumberSort != float64(i+1) || b.Metadata.Number != strings.TrimSpace(string(rune('0'+i+1))) {
			t.Errorf("book[%d] numbering: number=%q numberSort=%v", i, b.Metadata.Number, b.Metadata.NumberSort)
		}
		if b.Media.PagesCount <= 0 || b.Media.Status != "READY" || b.Media.MediaType != "application/zip" {
			t.Errorf("book[%d] media wrong: %+v", i, b.Media)
		}
		if b.ReadProgress != nil {
			t.Errorf("fresh book should have nil readProgress")
		}
	}
	if books[0].Media.PagesCount != 4 || books[3].Name != "v04" {
		t.Errorf("unexpected book details: %+v / %+v", books[0], books[3])
	}

	// --- pages ---
	b1, b2, b3, b4 := books[0], books[1], books[2], books[3]
	status, body, _ = e.do(e.admin, "GET", "/api/v1/books/"+b1.ID+"/pages", nil)
	if status != 200 {
		t.Fatalf("pages: %d %s", status, body)
	}
	var pages []struct {
		Number    int    `json:"number"`
		FileName  string `json:"fileName"`
		MediaType string `json:"mediaType"`
		Width     *int   `json:"width"`
		Height    *int   `json:"height"`
	}
	checkJSON(t, body, &pages)
	if len(pages) != 4 || pages[0].Number != 1 || pages[0].FileName != "001.png" || pages[0].MediaType != "image/png" || pages[0].Width == nil || *pages[0].Width != 40 {
		t.Fatalf("unexpected pages DTO: %+v", pages)
	}
	status, page1, hdr := e.do(e.admin, "GET", "/api/v1/books/"+b1.ID+"/pages/1", nil)
	if status != 200 || hdr.Get("Content-Type") != "image/png" || len(page1) < 50 {
		t.Fatalf("page 1: %d type=%s len=%d", status, hdr.Get("Content-Type"), len(page1))
	}
	// zero_based support
	status, page0, _ := e.do(e.admin, "GET", "/api/v1/books/"+b1.ID+"/pages/0?zero_based=true", nil)
	if status != 200 || !bytes.Equal(page0, page1) {
		t.Fatalf("zero_based page mismatch: %d len=%d", status, len(page0))
	}
	status, _, _ = e.do(e.admin, "GET", "/api/v1/books/"+b1.ID+"/pages/5", nil)
	if status != 400 {
		t.Fatalf("out-of-range page should be 400, got %d", status)
	}
	status, body, hdr = e.do(e.admin, "GET", "/api/v1/books/"+b1.ID+"/thumbnail", nil)
	if status != 200 || hdr.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("book thumbnail: %d %s", status, hdr.Get("Content-Type"))
	}
	if _, err := jpeg.Decode(bytes.NewReader(body)); err != nil {
		t.Fatalf("thumbnail is not valid JPEG: %v", err)
	}
	status, body, hdr = e.do(e.admin, "GET", "/api/v1/series/"+main.ID+"/thumbnail", nil)
	if status != 200 || hdr.Get("Content-Type") != "image/jpeg" || len(body) < 100 {
		t.Fatalf("series thumbnail: %d %s len=%d", status, hdr.Get("Content-Type"), len(body))
	}
	status, body, _ = e.do(e.admin, "GET", "/api/v1/books/"+b2.ID+"/file", nil)
	if status != 200 || len(body) == 0 {
		t.Fatalf("book file download failed: %d len=%d", status, len(body))
	}

	// --- reading progress ---
	status, body, _ = e.do(e.admin, "PATCH", "/api/v1/books/"+b1.ID+"/read-progress", map[string]any{"page": 1, "completed": false})
	if status != 204 {
		t.Fatalf("patch progress: %d %s", status, body)
	}
	status, body, _ = e.do(e.admin, "GET", "/api/v1/books/"+b1.ID, nil)
	var gotBook bookT
	checkJSON(t, body, &gotBook)
	if gotBook.ReadProgress == nil || gotBook.ReadProgress.Page != 1 || gotBook.ReadProgress.Completed || gotBook.ReadProgress.ReadDate == "" {
		t.Fatalf("bad read progress: %+v", gotBook.ReadProgress)
	}
	// invalid payloads
	status, _, _ = e.do(e.admin, "PATCH", "/api/v1/books/"+b1.ID+"/read-progress", map[string]any{"completed": false})
	if status != 400 {
		t.Fatalf("missing page should be 400, got %d", status)
	}
	status, _, _ = e.do(e.admin, "PATCH", "/api/v1/books/"+b1.ID+"/read-progress", map[string]any{"page": 99})
	if status != 400 {
		t.Fatalf("out-of-range page should be 400, got %d", status)
	}

	// series counters
	all = getSeries(e, e.admin)
	for _, s := range all {
		if s.ID == main.ID {
			if s.BooksInProgressCount != 1 || s.BooksUnreadCount != 3 || s.BooksReadCount != 0 {
				t.Fatalf("series counters after partial read: %+v", s)
			}
		}
	}
	// keep-reading list for the web UI
	status, body, _ = e.do(e.admin, "GET", "/api/v1/books?read_status=IN_PROGRESS&sort=readProgress.readDate,desc&size=10", nil)
	var inProg pageT[bookT]
	checkJSON(t, body, &inProg)
	if status != 200 || len(inProg.Content) != 1 || inProg.Content[0].ID != b1.ID {
		t.Fatalf("in-progress books: %d %s", status, body)
	}

	// Tachiyomi v2 progress: initially nothing continuous.
	status, body, _ = e.do(e.admin, "GET", "/api/v2/series/"+main.ID+"/read-progress/tachiyomi", nil)
	var tp struct {
		BooksCount                   int     `json:"booksCount"`
		BooksReadCount               int     `json:"booksReadCount"`
		BooksUnreadCount             int     `json:"booksUnreadCount"`
		BooksInProgressCount         int     `json:"booksInProgressCount"`
		LastReadContinuousNumberSort float64 `json:"lastReadContinuousNumberSort"`
		MaxNumberSort                float64 `json:"maxNumberSort"`
	}
	checkJSON(t, body, &tp)
	if status != 200 || tp.BooksCount != 4 || tp.BooksInProgressCount != 1 || tp.LastReadContinuousNumberSort != 0 || tp.MaxNumberSort != 4 {
		t.Fatalf("tachiyomi progress initial: %d %+v", status, tp)
	}
	// Mark up to chapter 2 as read via Mihon endpoint.
	status, body, _ = e.do(e.admin, "PUT", "/api/v2/series/"+main.ID+"/read-progress/tachiyomi", map[string]any{"lastBookNumberSortRead": 2})
	if status != 204 {
		t.Fatalf("put tachiyomi progress: %d %s", status, body)
	}
	checkJSON(t, []byte(mustReq(t, e, e.admin, "GET", "/api/v2/series/"+main.ID+"/read-progress/tachiyomi")), &tp)
	if tp.BooksReadCount != 2 || tp.BooksUnreadCount != 2 || tp.BooksInProgressCount != 0 || tp.LastReadContinuousNumberSort != 2 {
		t.Fatalf("tachiyomi progress after update: %+v", tp)
	}
	// Series v1 endpoint exists too.
	status, body, _ = e.do(e.admin, "GET", "/api/v1/series/"+main.ID+"/read-progress/tachiyomi", nil)
	if status != 200 || !strings.Contains(string(body), "lastReadContinuousIndex") {
		t.Fatalf("v1 tachiyomi progress: %d %s", status, body)
	}

	// completed=true special case (page omitted)
	status, _, _ = e.do(e.admin, "PATCH", "/api/v1/books/"+b3.ID+"/read-progress", map[string]any{"completed": true})
	if status != 204 {
		t.Fatalf("complete b3: %d", status)
	}
	// Mark whole series read / unread.
	status, _, _ = e.do(e.admin, "POST", "/api/v1/series/"+main.ID+"/read-progress", nil)
	if status != 204 {
		t.Fatalf("mark series read: %d", status)
	}
	_, body, _ = e.do(e.admin, "GET", "/api/v1/series/"+main.ID, nil)
	var mainAfter seriesT
	checkJSON(t, body, &mainAfter)
	if mainAfter.BooksReadCount != 4 || mainAfter.BooksUnreadCount != 0 || mainAfter.BooksInProgressCount != 0 {
		t.Fatalf("series not fully read: %+v", mainAfter)
	}
	// read_status=READ filter now finds it.
	status, body, _ = e.do(e.admin, "GET", "/api/v1/series?read_status=READ&deleted=false", nil)
	checkJSON(t, body, &searchPg)
	if len(searchPg.Content) != 1 || searchPg.Content[0].ID != main.ID {
		t.Fatalf("READ filter: %s", body)
	}
	status, _, _ = e.do(e.admin, "DELETE", "/api/v1/series/"+main.ID+"/read-progress", nil)
	if status != 204 {
		t.Fatalf("mark series unread: %d", status)
	}
	checkJSON(t, []byte(mustReq(t, e, e.admin, "GET", "/api/v2/series/"+main.ID+"/read-progress/tachiyomi")), &tp)
	if tp.BooksReadCount != 0 || tp.BooksUnreadCount != 4 {
		t.Fatalf("series progress not cleared: %+v", tp)
	}

	// Progress is per user: reader sees nothing, reader's update doesn't affect admin.
	aliceView := getBooks(e, e.alice, main.ID)
	for _, b := range aliceView {
		if b.ReadProgress != nil {
			t.Fatalf("reader should not see admin progress: %+v", b)
		}
	}
	status, _, _ = e.do(e.alice, "PATCH", "/api/v1/books/"+b4.ID+"/read-progress", map[string]any{"page": 1})
	if status != 204 {
		t.Fatalf("reader patch progress: %d", status)
	}
	// b4 has 1 page, so page 1 implies completed.
	_, body, _ = e.do(e.admin, "GET", "/api/v1/books/"+b4.ID, nil)
	checkJSON(t, body, &gotBook)
	if gotBook.ReadProgress != nil {
		t.Fatalf("admin should not see reader progress: %+v", gotBook.ReadProgress)
	}
	_, body, _ = e.do(e.alice, "GET", "/api/v1/books/"+b4.ID, nil)
	checkJSON(t, body, &gotBook)
	if gotBook.ReadProgress == nil || !gotBook.ReadProgress.Completed {
		t.Fatalf("single-page book should auto-complete: %+v", gotBook.ReadProgress)
	}

	// --- login / bearer / cookie / logout ---
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar}
	status, body, _ = e.do(browser, "POST", "/api/v1/auth/login", map[string]any{"email": "admin@example.com", "password": "admin-pass"})
	if status != 200 {
		t.Fatalf("login: %d %s", status, body)
	}
	var login struct {
		Token string `json:"token"`
	}
	checkJSON(t, body, &login)
	if login.Token == "" {
		t.Fatal("login returned empty token")
	}
	// cookie session works
	status, body, _ = e.do(browser, "GET", "/api/v2/users/me", nil)
	if status != 200 || !strings.Contains(string(body), "admin@example.com") {
		t.Fatalf("cookie session failed: %d %s", status, body)
	}
	// bearer token works without cookie
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/v2/users/me", nil)
	req.Header.Set("Authorization", "Bearer "+login.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("bearer auth failed: %d", resp.StatusCode)
	}
	// logout invalidates cookie + token
	status, _, _ = e.do(browser, "POST", "/api/v1/auth/logout", nil)
	if status != 204 {
		t.Fatalf("logout: %d", status)
	}
	status, _, _ = e.do(browser, "GET", "/api/v2/users/me", nil)
	if status != 401 {
		t.Fatalf("cookie should be invalid after logout, got %d", status)
	}
	req, _ = http.NewRequest("GET", e.srv.URL+"/api/v2/users/me", nil)
	req.Header.Set("Authorization", "Bearer "+login.Token)
	resp, _ = http.DefaultClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("bearer token should be invalid after logout, got %d", resp.StatusCode)
	}

	// --- API keys ---
	status, body, _ = e.do(e.admin, "POST", "/api/v2/users/me/api-keys", map[string]any{"comment": "Mihon"})
	if status != 200 {
		t.Fatalf("create api key: %d %s", status, body)
	}
	var keyResp struct {
		ID  string `json:"id"`
		Key string `json:"key"`
	}
	checkJSON(t, body, &keyResp)
	if !strings.HasPrefix(keyResp.Key, "kmg_") {
		t.Fatalf("unexpected api key: %q", keyResp.Key)
	}
	req, _ = http.NewRequest("GET", e.srv.URL+"/api/v1/series?deleted=false", nil)
	req.Header.Set("X-API-Key", keyResp.Key)
	resp, _ = http.DefaultClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("X-API-Key auth failed: %d", resp.StatusCode)
	}
	_, body, _ = e.do(e.admin, "GET", "/api/v2/users/me/api-keys", nil)
	if !strings.Contains(string(body), `"key":"******"`) || strings.Contains(string(body), keyResp.Key) {
		t.Fatalf("api keys must be redacted in list: %s", body)
	}
	status, _, _ = e.do(e.admin, "DELETE", "/api/v2/users/me/api-keys/"+keyResp.ID, nil)
	if status != 204 {
		t.Fatalf("delete api key: %d", status)
	}
	req, _ = http.NewRequest("GET", e.srv.URL+"/api/v1/series", nil)
	req.Header.Set("X-API-Key", keyResp.Key)
	resp, _ = http.DefaultClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("deleted API key should fail: %d", resp.StatusCode)
	}

	// --- user management ---
	status, body, _ = e.do(e.admin, "POST", "/api/v2/users", map[string]any{"email": "new@example.com", "password": "secret123", "roles": []string{"USER"}})
	if status != 201 {
		t.Fatalf("create user: %d %s", status, body)
	}
	var newUser struct {
		ID string `json:"id"`
	}
	checkJSON(t, body, &newUser)
	status, _, _ = e.do(e.admin, "DELETE", "/api/v2/users/"+newUser.ID, nil)
	if status != 204 {
		t.Fatalf("delete user: %d", status)
	}

	// --- read lists ---
	status, body, _ = e.do(e.alice, "POST", "/api/v1/readlists", map[string]any{"name": "周末书单", "summary": "两话", "ordered": true, "bookIds": []string{b1.ID, b2.ID, b3.ID}})
	if status != 200 {
		t.Fatalf("create readlist: %d %s", status, body)
	}
	var rl struct {
		ID      string   `json:"id"`
		BookIDs []string `json:"bookIds"`
	}
	checkJSON(t, body, &rl)
	if len(rl.BookIDs) != 3 || rl.BookIDs[0] != b1.ID {
		t.Fatalf("readlist ids: %+v", rl)
	}
	status, body, _ = e.do(e.alice, "GET", "/api/v1/readlists/"+rl.ID+"/books", nil)
	var rlBooks pageT[bookT]
	checkJSON(t, body, &rlBooks)
	if status != 200 || len(rlBooks.Content) != 3 || rlBooks.Content[1].ID != b2.ID {
		t.Fatalf("readlist books: %d %s", status, body)
	}
	status, _, _ = e.do(e.alice, "PUT", "/api/v1/readlists/"+rl.ID+"/read-progress/tachiyomi", map[string]any{"lastBookRead": 1})
	if status != 204 {
		t.Fatalf("readlist progress update: %d", status)
	}
	status, body, _ = e.do(e.alice, "GET", "/api/v1/readlists/"+rl.ID+"/read-progress/tachiyomi", nil)
	var rlp struct {
		BooksCount              int `json:"booksCount"`
		BooksReadCount          int `json:"booksReadCount"`
		LastReadContinuousIndex int `json:"lastReadContinuousIndex"`
	}
	checkJSON(t, body, &rlp)
	if status != 200 || rlp.BooksCount != 3 || rlp.BooksReadCount != 1 || rlp.LastReadContinuousIndex != 1 {
		t.Fatalf("readlist progress: %d %+v", status, rlp)
	}
	// readlists page listing (used by Mihon search type "readlists")
	status, body, _ = e.do(e.alice, "GET", "/api/v1/readlists?search=周末&deleted=false", nil)
	var rlPg pageT[map[string]any]
	checkJSON(t, body, &rlPg)
	if status != 200 || len(rlPg.Content) != 1 {
		t.Fatalf("readlists listing: %d %s", status, body)
	}
	status, _, _ = e.do(e.alice, "DELETE", "/api/v1/readlists/"+rl.ID, nil)
	if status != 204 {
		t.Fatalf("delete readlist: %d", status)
	}

	// --- collections ---
	status, body, _ = e.do(e.admin, "POST", "/api/v1/collections", map[string]any{"name": "精选", "ordered": false, "seriesIds": []string{main.ID}})
	if status != 200 {
		t.Fatalf("create collection: %d %s", status, body)
	}
	var col struct {
		ID string `json:"id"`
	}
	checkJSON(t, body, &col)
	status, body, _ = e.do(e.admin, "GET", "/api/v1/collections/"+col.ID+"/series?unpaged=true", nil)
	var colSeries pageT[seriesT]
	checkJSON(t, body, &colSeries)
	if status != 200 || len(colSeries.Content) != 1 || colSeries.Content[0].ID != main.ID {
		t.Fatalf("collection series: %d %s", status, body)
	}

	// --- OPDS ---
	status, body, hdr = e.do(e.admin, "GET", "/opds/v1.2/catalog", nil)
	if status != 200 || !strings.HasPrefix(hdr.Get("Content-Type"), "application/atom+xml") || !strings.Contains(string(body), "继续阅读") || !strings.Contains(string(body), `rel="search"`) {
		t.Fatalf("OPDS catalog: %d %s %s", status, hdr.Get("Content-Type"), body)
	}
	status, body, _ = e.do(e.admin, "GET", "/opds/v1.2/series", nil)
	if status != 200 || !strings.Contains(string(body), "测试漫画") || !strings.Contains(string(body), "/opds/v1.2/series/"+main.ID) {
		t.Fatalf("OPDS series: %d %s", status, body)
	}
	status, body, _ = e.do(e.admin, "GET", "/opds/v1.2/series/"+main.ID, nil)
	if status != 200 || !strings.Contains(string(body), "/opds/v1.2/books/"+b1.ID+`/pages/{pageNumber}`) || !strings.Contains(string(body), `pse:count="4"`) {
		t.Fatalf("OPDS series books: %d %s", status, body)
	}
	status, pageData, hdr := e.do(e.admin, "GET", "/opds/v1.2/books/"+b1.ID+"/pages/1", nil)
	if status != 200 || hdr.Get("Content-Type") != "image/png" || len(pageData) < 50 {
		t.Fatalf("OPDS page streaming: %d %s", status, hdr.Get("Content-Type"))
	}
	status, body, _ = e.do(e.admin, "GET", "/opds/v1.2/keep-reading", nil)
	if status != 200 || !strings.Contains(string(body), "<feed") {
		t.Fatalf("OPDS keep-reading: %d %s", status, body)
	}

	// --- user password change ---
	status, body, _ = e.do(e.alice, "POST", "/api/v1/auth/password", map[string]any{"currentPassword": "reader-pass", "newPassword": "newpass123"})
	if status != 200 {
		t.Fatalf("change password: %d %s", status, body)
	}
	aliceNew := basicClient("reader@example.com", "newpass123")
	status, _, _ = e.do(aliceNew, "GET", "/api/v2/users/me", nil)
	if status != 200 {
		t.Fatalf("new password should work: %d", status)
	}
	status, _, _ = e.do(e.alice, "GET", "/api/v2/users/me", nil)
	if status != 401 {
		t.Fatalf("old password should fail: %d", status)
	}
}

func mustReq(t *testing.T, e *testEnv, client *http.Client, method, path string) string {
	t.Helper()
	status, body, _ := e.do(client, method, path, nil)
	if status != 200 {
		t.Fatalf("%s %s: %d %s", method, path, status, body)
	}
	return string(body)
}

// TestArchiveSingleBookModel verifies nested image folders stay inside one
// book (sorted naturally as pages) instead of becoming virtual chapters.
func TestArchiveSingleBookModel(t *testing.T) {
	e := setup(t)
	all := getSeries(e, e.admin)
	var other seriesT
	for _, s := range all {
		if s.Name == "另一部" {
			other = s
		}
	}
	if other.ID == "" || other.BooksCount != 1 {
		t.Fatalf("另一部 should have exactly one book: %+v", other)
	}
	bs := getBooks(e, e.admin, other.ID)
	if len(bs) != 1 || bs[0].Name != "另一部" || bs[0].Metadata.Title != "另一部" || bs[0].Media.PagesCount != 2 {
		t.Fatalf("unexpected book: %+v", bs)
	}
	status, body, _ := e.do(e.admin, "GET", "/api/v1/books/"+bs[0].ID+"/pages", nil)
	if status != 200 {
		t.Fatalf("pages: %d %s", status, body)
	}
	var pages []struct {
		Number    int    `json:"number"`
		FileName  string `json:"fileName"`
		MediaType string `json:"mediaType"`
	}
	checkJSON(t, body, &pages)
	if len(pages) != 2 || pages[0].Number != 1 || pages[0].FileName != "001.png" || pages[1].Number != 2 {
		t.Fatalf("pages of nested archive should belong to the same book in order: %+v", pages)
	}

	// Nook's reader extension exposes the archive's folders as navigable
	// chapters while the book itself (and Komga clients) still see one book.
	status, body, _ = e.do(e.admin, "GET", "/api/v1/books/"+bs[0].ID+"/chapters", nil)
	if status != 200 {
		t.Fatalf("chapters: %d %s", status, body)
	}
	var chapters []struct {
		Index     int    `json:"index"`
		Title     string `json:"title"`
		Path      string `json:"path"`
		StartPage int    `json:"startPage"`
		PageCount int    `json:"pageCount"`
	}
	checkJSON(t, body, &chapters)
	if len(chapters) != 2 || chapters[0].Title != "Ch1" || chapters[0].StartPage != 1 || chapters[0].PageCount != 1 ||
		chapters[1].Title != "Ch2" || chapters[1].StartPage != 2 || chapters[1].PageCount != 1 {
		t.Fatalf("unexpected chapters of 另一部: %+v", chapters)
	}
	// v01.cbz has nested folders: still one 4-page book, but its folders are
	// exposed as navigable chapters through Nook's extension endpoint.
	var mainSeries seriesT
	for _, s := range all {
		if s.Name == "测试漫画" {
			mainSeries = s
		}
	}
	ms := getBooks(e, e.admin, mainSeries.ID)
	if len(ms) != 4 {
		t.Fatalf("测试漫画 books=%d want 4: %+v", len(ms), ms)
	}
	status, body, _ = e.do(e.admin, "GET", "/api/v1/books/"+ms[0].ID+"/chapters", nil)
	if status != 200 {
		t.Fatalf("chapters of v01: %d %s", status, body)
	}
	var v01Chapters []struct {
		Title     string `json:"title"`
		StartPage int    `json:"startPage"`
		PageCount int    `json:"pageCount"`
	}
	checkJSON(t, body, &v01Chapters)
	if len(v01Chapters) != 3 || v01Chapters[0].Title != "第1话" || v01Chapters[0].StartPage != 1 || v01Chapters[0].PageCount != 2 ||
		v01Chapters[1].Title != "第2话" || v01Chapters[1].StartPage != 3 || v01Chapters[2].Title != "第3话" || v01Chapters[2].StartPage != 4 {
		t.Fatalf("unexpected chapters of v01: %+v", v01Chapters)
	}
	// A book whose images all live at the archive root has no internal chapters.
	status, body, _ = e.do(e.admin, "GET", "/api/v1/books/"+ms[1].ID+"/chapters", nil)
	if status != 200 {
		t.Fatalf("chapters of v02: %d %s", status, body)
	}
	var noChapters []struct {
		Title string `json:"title"`
	}
	checkJSON(t, body, &noChapters)
	if len(noChapters) != 0 {
		t.Fatalf("root-only book should have no internal chapters: %+v", noChapters)
	}
}

// TestKomgaWebPubManifest verifies the Komga-compatible WebPub/DiViNa manifest:
// an archive is still one book, but just like a Komga EPUB its table of
// contents (toc) exposes the folders inside the volume as jump targets.
func TestKomgaWebPubManifest(t *testing.T) {
	e := setup(t)
	all := getSeries(e, e.admin)
	var mainSeries seriesT
	for _, s := range all {
		if s.Name == "测试漫画" {
			mainSeries = s
		}
	}
	if mainSeries.ID == "" {
		t.Fatal("测试漫画 series missing")
	}
	var v01 bookT
	for _, b := range getBooks(e, e.admin, mainSeries.ID) {
		if b.Name == "v01" {
			v01 = b
		}
	}
	if v01.ID == "" {
		t.Fatal("v01 book missing")
	}

	status, body, hdr := e.do(e.admin, "GET", "/api/v1/books/"+v01.ID+"/manifest", nil)
	if status != 200 {
		t.Fatalf("manifest: %d %s", status, body)
	}
	if ct := hdr.Get("Content-Type"); !strings.HasPrefix(ct, "application/divina+json") {
		t.Fatalf("manifest content type=%q, want application/divina+json", ct)
	}
	var m struct {
		Context  string `json:"@context"`
		Metadata struct {
			Title              string `json:"title"`
			NumberOfPages      int    `json:"numberOfPages"`
			ConformsTo         string `json:"conformsTo"`
			ReadingProgression string `json:"readingProgression"`
			BelongsTo          struct {
				Series []struct {
					Name     string  `json:"name"`
					Position float64 `json:"position"`
				} `json:"series"`
			} `json:"belongsTo"`
		} `json:"metadata"`
		Links []struct {
			Rel  string `json:"rel"`
			Href string `json:"href"`
			Type string `json:"type"`
		} `json:"links"`
		ReadingOrder []struct {
			Href string `json:"href"`
			Type string `json:"type"`
		} `json:"readingOrder"`
		Resources []struct {
			Href string `json:"href"`
		} `json:"resources"`
		Toc []struct {
			Title    string            `json:"title"`
			Href     string            `json:"href"`
			Type     string            `json:"type"`
			Children []json.RawMessage `json:"children"`
		} `json:"toc"`
	}
	checkJSON(t, body, &m)
	if m.Context != "https://readium.org/webpub-manifest/context.jsonld" {
		t.Errorf("context=%q", m.Context)
	}
	if m.Metadata.Title != "v01" || m.Metadata.NumberOfPages != 4 {
		t.Errorf("metadata=%+v", m.Metadata)
	}
	if m.Metadata.ConformsTo != "https://readium.org/webpub-manifest/profiles/divina" {
		t.Errorf("conformsTo=%q", m.Metadata.ConformsTo)
	}
	if m.Metadata.ReadingProgression != "ltr" {
		t.Errorf("readingProgression=%q", m.Metadata.ReadingProgression)
	}
	if len(m.Metadata.BelongsTo.Series) != 1 || m.Metadata.BelongsTo.Series[0].Name != "测试漫画" {
		t.Errorf("belongsTo=%+v", m.Metadata.BelongsTo)
	}
	if len(m.Links) < 2 || m.Links[0].Rel != "self" || !strings.HasSuffix(m.Links[0].Href, "/api/v1/books/"+v01.ID+"/manifest") || m.Links[0].Type != "application/divina+json" {
		t.Errorf("links=%+v", m.Links)
	}
	if m.Links[1].Rel != "http://opds-spec.org/acquisition" || !strings.HasSuffix(m.Links[1].Href, "/api/v1/books/"+v01.ID+"/file") {
		t.Errorf("acquisition link=%+v", m.Links[1])
	}
	if len(m.ReadingOrder) != 4 ||
		!strings.HasSuffix(m.ReadingOrder[0].Href, "/api/v1/books/"+v01.ID+"/pages/1?contentNegotiation=false") ||
		!strings.HasSuffix(m.ReadingOrder[3].Href, "/api/v1/books/"+v01.ID+"/pages/4?contentNegotiation=false") ||
		m.ReadingOrder[0].Type != "image/png" {
		t.Errorf("readingOrder=%+v", m.ReadingOrder)
	}
	if len(m.Resources) != 1 || !strings.HasSuffix(m.Resources[0].Href, "/api/v1/books/"+v01.ID+"/thumbnail") {
		t.Errorf("resources=%+v", m.Resources)
	}
	// Same chapter ranges as /chapters: 第1话 p1-2, 第2话 p3, 第3话 p4.
	wantTitles := []string{"第1话", "第2话", "第3话"}
	wantPages := []string{"/pages/1?", "/pages/3?", "/pages/4?"}
	if len(m.Toc) != len(wantTitles) {
		t.Fatalf("toc=%+v", m.Toc)
	}
	for i, c := range m.Toc {
		if c.Title != wantTitles[i] || !strings.Contains(c.Href, "/api/v1/books/"+v01.ID+wantPages[i]) || c.Type != "image/png" || c.Children == nil || len(c.Children) != 0 {
			t.Errorf("toc[%d]=%+v", i, c)
		}
	}

	// Format-specific endpoint mirrors the generic manifest; a non-admin
	// reader can open it too.
	status, body, hdr = e.do(e.alice, "GET", "/api/v1/books/"+v01.ID+"/manifest/divina", nil)
	if status != 200 || !strings.HasPrefix(hdr.Get("Content-Type"), "application/divina+json") {
		t.Fatalf("manifest/divina: %d ct=%q %s", status, hdr.Get("Content-Type"), body)
	}
	var md struct {
		Toc []struct {
			Title string `json:"title"`
		} `json:"toc"`
	}
	checkJSON(t, body, &md)
	if len(md.Toc) != 3 || md.Toc[0].Title != "第1话" {
		t.Errorf("manifest/divina toc=%+v", md.Toc)
	}

	// Archives are not EPUB/PDF, so those profile endpoints answer 400 like
	// Komga does for incompatible profiles.
	for _, ep := range []string{"epub", "pdf"} {
		status, body, _ = e.do(e.admin, "GET", "/api/v1/books/"+v01.ID+"/manifest/"+ep, nil)
		if status != 400 || !strings.Contains(string(body), "not compatible with requested profile") {
			t.Errorf("manifest/%s: %d %s", ep, status, body)
		}
	}

	// A book with no internal folders has an empty (but present) toc.
	var v02 bookT
	for _, b := range getBooks(e, e.admin, mainSeries.ID) {
		if b.Name == "v02" {
			v02 = b
		}
	}
	status, body, _ = e.do(e.admin, "GET", "/api/v1/books/"+v02.ID+"/manifest", nil)
	if status != 200 {
		t.Fatalf("manifest of v02: %d %s", status, body)
	}
	var m2 struct {
		Toc []json.RawMessage `json:"toc"`
	}
	checkJSON(t, body, &m2)
	if m2.Toc == nil || len(m2.Toc) != 0 {
		t.Fatalf("v02 toc should be empty array, got %s", body)
	}
}

// TestKomgaStructuredSearchList covers POST /api/v1/books/list and
// /api/v1/series/list with the structured Komga search body. Clients such as
// Long Vacation Reader use these endpoints with a `condition` tree and no
// query parameters; before the fix every series listed all books in the
// library (e.g. "647 章") instead of only its own volumes.
func TestKomgaStructuredSearchList(t *testing.T) {
	e := setup(t)

	status, body, _ := e.do(e.admin, "GET", "/api/v1/libraries", nil)
	if status != 200 {
		t.Fatalf("libraries: %d %s", status, body)
	}
	var libs []struct {
		ID string `json:"id"`
	}
	checkJSON(t, body, &libs)
	if len(libs) != 1 {
		t.Fatalf("expected 1 library, got %+v", libs)
	}
	libID := libs[0].ID

	var mainSeries, otherSeries seriesT
	for _, s := range getSeries(e, e.admin) {
		switch s.Name {
		case "测试漫画":
			mainSeries = s
		case "另一部":
			otherSeries = s
		}
	}
	if mainSeries.ID == "" || otherSeries.ID == "" {
		t.Fatalf("series missing: %+v %+v", mainSeries, otherSeries)
	}

	listBooks := func(client *http.Client, query string, payload any) []bookT {
		t.Helper()
		status, body, _ := e.do(client, "POST", "/api/v1/books/list?unpaged=true"+query, payload)
		if status != 200 {
			t.Fatalf("POST books/list%s: %d %s", query, status, body)
		}
		var pg pageT[bookT]
		checkJSON(t, body, &pg)
		for _, b := range pg.Content {
			if b.SeriesID != mainSeries.ID && b.SeriesID != otherSeries.ID {
				t.Fatalf("unexpected book series %q", b.SeriesID)
			}
		}
		return pg.Content
	}

	// Standard BookSearch exactly as sent by Long Vacation Reader:
	// allOf[seriesId is, deleted isFalse, mediaStatus is READY] with
	// ?unpaged=true&sort=numberSort,asc. Before the fix this returned every
	// book in the library for every series.
	cond := map[string]any{"condition": map[string]any{"allOf": []any{
		map[string]any{"seriesId": map[string]any{"operator": "is", "value": mainSeries.ID}},
		map[string]any{"deleted": map[string]any{"operator": "isFalse"}},
		map[string]any{"mediaStatus": map[string]any{"operator": "is", "value": "READY"}},
	}}}
	books := listBooks(e.admin, "&sort=numberSort,asc", cond)
	if len(books) != 4 {
		t.Fatalf("series condition returned %d books, want 4: %+v", len(books), books)
	}
	for i, b := range books {
		if b.SeriesID != mainSeries.ID {
			t.Errorf("book %d belongs to series %s, want %s", i, b.SeriesID, mainSeries.ID)
		}
	}
	if books[0].Name != "v01" || books[3].Name != "v04" {
		t.Errorf("books order wrong: %+v", books)
	}

	// Nested allOf + title beginsWith + mediaStatus.
	nested := map[string]any{"condition": map[string]any{"allOf": []any{
		map[string]any{"libraryId": map[string]any{"operator": "is", "value": libID}},
		map[string]any{"mediaStatus": map[string]any{"operator": "is", "value": "READY"}},
		map[string]any{"title": map[string]any{"operator": "beginsWith", "value": "v0"}},
	}}}
	if got := listBooks(e.admin, "", nested); len(got) != 4 {
		t.Fatalf("nested condition returned %d books, want 4", len(got))
	}

	// anyOf: readStatus READ or IN_PROGRESS after marking v04 completed.
	status, _, _ = e.do(e.admin, "PATCH", "/api/v1/books/"+books[3].ID+"/read-progress", map[string]any{"completed": true})
	if status != 204 {
		t.Fatalf("mark completed: %d", status)
	}
	anyCond := map[string]any{"condition": map[string]any{"allOf": []any{
		map[string]any{"seriesId": map[string]any{"operator": "is", "value": mainSeries.ID}},
		map[string]any{"anyOf": []any{
			map[string]any{"readStatus": map[string]any{"operator": "is", "value": "READ"}},
			map[string]any{"readStatus": map[string]any{"operator": "is", "value": "IN_PROGRESS"}},
		}},
	}}}
	got := listBooks(e.admin, "", anyCond)
	if len(got) != 1 || got[0].ID != books[3].ID {
		t.Fatalf("readStatus anyOf returned %+v, want only completed v04", got)
	}

	// Flat legacy body fields are accepted as a fallback.
	if got := listBooks(e.admin, "", map[string]any{"seriesId": otherSeries.ID}); len(got) != 1 || got[0].Name != "另一部" {
		t.Fatalf("flat seriesId body returned %+v", got)
	}

	// Non-admin readers can use the same endpoint.
	if got := listBooks(e.alice, "", cond); len(got) != 4 {
		t.Fatalf("reader series condition returned %d books, want 4", len(got))
	}

	// POST /series/list with the structured body filters series too.
	var seriesPage pageT[seriesT]
	// Client series/list body uses only a deleted condition plus paging/sort.
	status, body, _ = e.do(e.admin, "POST", "/api/v1/series/list?page=0&size=24&sort=metadata.titleSort,asc", map[string]any{
		"condition": map[string]any{"allOf": []any{
			map[string]any{"deleted": map[string]any{"operator": "isFalse"}},
		}},
	})
	if status != 200 {
		t.Fatalf("POST series/list deleted: %d %s", status, body)
	}
	checkJSON(t, body, &seriesPage)
	if len(seriesPage.Content) != 2 {
		t.Fatalf("series deleted condition returned %d series, want 2", len(seriesPage.Content))
	}

	status, body, _ = e.do(e.admin, "POST", "/api/v1/series/list?unpaged=true", map[string]any{
		"condition": map[string]any{"allOf": []any{
			map[string]any{"title": map[string]any{"operator": "contains", "value": "测试"}},
		}},
	})
	if status != 200 {
		t.Fatalf("POST series/list: %d %s", status, body)
	}
	checkJSON(t, body, &seriesPage)
	if len(seriesPage.Content) != 1 || seriesPage.Content[0].Name != "测试漫画" {
		t.Fatalf("series title condition returned %+v", seriesPage.Content)
	}

	status, body, _ = e.do(e.admin, "POST", "/api/v1/series/list?unpaged=true", map[string]any{
		"condition": map[string]any{"allOf": []any{
			map[string]any{"libraryId": map[string]any{"operator": "is", "value": libID}},
		}},
	})
	if status != 200 {
		t.Fatalf("POST series/list library: %d %s", status, body)
	}
	checkJSON(t, body, &seriesPage)
	if len(seriesPage.Content) != 2 {
		t.Fatalf("series library condition returned %d series, want 2", len(seriesPage.Content))
	}
}

// TestKomgaOriginalFileChain guards the handshake third-party Komga readers
// (e.g. 悠长漫影) use to read the original archive instead of the page API:
// book detail exposes url + fileName, /file/{fileName} returns the CBZ with
// byte-range support, and the single-book OPDS entry advertises the file.
func TestKomgaOriginalFileChain(t *testing.T) {
	e := setup(t)
	all := getSeries(e, e.admin)
	var mainSeries seriesT
	for _, s := range all {
		if s.Name == "测试漫画" {
			mainSeries = s
		}
	}
	if mainSeries.ID == "" {
		t.Fatal("测试漫画 series missing")
	}
	var v01 bookT
	for _, b := range getBooks(e, e.admin, mainSeries.ID) {
		if b.Name == "v01" {
			v01 = b
		}
	}
	if v01.ID == "" {
		t.Fatal("v01 book missing")
	}

	status, body, _ := e.do(e.admin, "GET", "/api/v1/books/"+v01.ID, nil)
	if status != 200 {
		t.Fatalf("get book: %d %s", status, body)
	}
	var detail struct {
		URL      string `json:"url"`
		FileName string `json:"fileName"`
		Media    struct {
			MediaType  string `json:"mediaType"`
			PagesCount int    `json:"pagesCount"`
		} `json:"media"`
	}
	checkJSON(t, body, &detail)
	if detail.URL != "/api/v1/books/"+v01.ID {
		t.Errorf("book url=%q, want /api/v1/books/%s", detail.URL, v01.ID)
	}
	if detail.FileName != "v01.cbz" {
		t.Errorf("book fileName=%q, want v01.cbz", detail.FileName)
	}
	if detail.Media.MediaType != "application/zip" || detail.Media.PagesCount != 4 {
		t.Errorf("book media=%+v", detail.Media)
	}

	// /file/{fileName} is the first concrete endpoint clients try. The
	// returned archive keeps its folder structure, which is what lets the
	// reader show sub-folders/chapters.
	status, body, hdr := e.do(e.admin, "GET", "/api/v1/books/"+v01.ID+"/file/v01.cbz", nil)
	if status != 200 || hdr.Get("Content-Type") != "application/zip" {
		t.Fatalf("book file by name: %d ct=%q", status, hdr.Get("Content-Type"))
	}
	if !strings.Contains(hdr.Get("Content-Disposition"), "v01.cbz") {
		t.Errorf("Content-Disposition=%q", hdr.Get("Content-Disposition"))
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatalf("download is not a valid zip: %v", err)
	}
	foundChapterDir := false
	for _, f := range zr.File {
		if f.Name == "第1话/001.png" {
			foundChapterDir = true
		}
	}
	if !foundChapterDir {
		t.Error("downloaded archive lost its nested chapter folder")
	}

	// Byte ranges must work so remote zip engines can read the central
	// directory without downloading the whole file first.
	req, err := http.NewRequest("GET", e.srv.URL+"/api/v1/books/"+v01.ID+"/file", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Range", "bytes=0-3")
	resp, err := e.admin.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	rb, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || resp.Header.Get("Content-Range") == "" || string(rb) != "PK\x03\x04" {
		t.Errorf("range request: status=%d content-range=%q body=%q", resp.StatusCode, resp.Header.Get("Content-Range"), rb)
	}

	// Single-book OPDS entry. Clients parse acquisition links from this page
	// as another way to locate the original file.
	status, body, hdr = e.do(e.admin, "GET", "/opds/v1.2/books/"+v01.ID, nil)
	if status != 200 || !strings.HasPrefix(hdr.Get("Content-Type"), "application/atom+xml") {
		t.Fatalf("opds book: %d ct=%q", status, hdr.Get("Content-Type"))
	}
	s := string(body)
	if !strings.Contains(s, `rel="http://opds-spec.org/acquisition"`) || !strings.Contains(s, "/api/v1/books/"+v01.ID+"/file") {
		t.Errorf("opds book entry missing acquisition link: %s", s)
	}
}
