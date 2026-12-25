// Package api implements the Komga-compatible HTTP API, OPDS feeds and serves the web UI.
package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"nook/internal/model"
	"nook/internal/scanner"
	"nook/internal/store"
	"nook/internal/web"
)

type Config struct {
	DataDir    string
	ServerName string
	Version    string
	// ScanInterval, when > 0, triggers a background rescan of every library.
	ScanInterval time.Duration
}

type Server struct {
	cfg        Config
	store      *store.Store
	scanner    *scanner.Scanner
	thumbDir   string
	scanEvery  time.Duration
	httpClient *http.Client
	thumbMu    sync.Mutex
	// thumbLocks serialises thumbnail generation per book while letting
	// different covers render in parallel. thumbSem bounds how many full-size
	// pages are being decoded at once so memory stays predictable.
	thumbLocks sync.Map
	thumbSem   chan struct{}
	gcMu       sync.Mutex
	gcTimer    *time.Timer
}

func New(st *store.Store, sc *scanner.Scanner, cfg Config) *Server {
	thumbDir := filepath.Join(cfg.DataDir, "thumbnails")
	_ = os.MkdirAll(thumbDir, 0o755)
	if cfg.Version == "" {
		cfg.Version = "0.1.0"
	}
	if cfg.ServerName == "" {
		cfg.ServerName = "Nook"
	}
	return &Server{cfg: cfg, store: st, scanner: sc, thumbDir: thumbDir, scanEvery: cfg.ScanInterval, thumbSem: make(chan struct{}, 2)}
}

// scheduleMemoryRelease returns decoded-image garbage to the OS shortly after
// a burst of thumbnail work finishes, instead of holding it until the next GC.
func (s *Server) scheduleMemoryRelease() {
	s.gcMu.Lock()
	defer s.gcMu.Unlock()
	if s.gcTimer != nil {
		s.gcTimer.Stop()
	}
	s.gcTimer = time.AfterFunc(3*time.Second, func() {
		debug.FreeOSMemory()
	})
}

type ctxKey int

const userKey ctxKey = 1

func userFrom(r *http.Request) *model.User {
	u, _ := r.Context().Value(userKey).(*model.User)
	return u
}

// RunBackgroundTasks periodically rescans libraries and purges expired sessions.
func (s *Server) RunBackgroundTasks(ctx context.Context) {
	go func() {
		t := time.NewTicker(10 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				_ = s.store.PurgeExpiredSessions()
			}
		}
	}()
	if s.scanEvery <= 0 {
		return
	}
	go func() {
		// Initial scan shortly after startup, then periodically.
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		for {
			s.scanAll(ctx)
			t := time.NewTimer(s.scanEvery)
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-t.C:
			}
		}
	}()
}

func (s *Server) scanAll(ctx context.Context) {
	libs, err := s.store.ListLibraries()
	if err != nil {
		return
	}
	for _, l := range libs {
		if ctx.Err() != nil {
			return
		}
		res, err := s.scanner.ScanLibrary(ctx, l)
		if err != nil {
			log.Printf("scan %q failed: %v", l.Name, err)
		} else {
			log.Printf("scan %q: %d series, %d books (%d new, %d removed) in %.1fs", l.Name, res.Series, res.Books, res.NewBooks, res.Removed, res.DurationSec)
		}
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	s.routes(mux)
	var h http.Handler = mux
	h = gzipMiddleware(h)
	h = s.authMiddleware(h)
	h = s.corsMiddleware(h)
	h = s.recoverMiddleware(h)
	h = s.logMiddleware(h)
	return h
}

func (s *Server) routes(mux *http.ServeMux) {
	// Static web UI.
	ui := web.Handler()
	mux.Handle("GET /assets/", ui)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		web.ServeIndex(w, r)
	})
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		web.ServeIcon(w, r)
	})

	// Public API.
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("GET /api/v1/server/info", s.handleServerInfo)
	mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/v1/auth/setup", s.handleSetup)
	mux.HandleFunc("POST /api/v1/auth/logout", s.handleLogout)
	mux.HandleFunc("POST /api/v1/auth/password", s.handleChangeOwnPassword)
	mux.HandleFunc("POST /login", s.handleFormLogin)

	// Users & account.
	mux.HandleFunc("GET /api/v2/users/me", s.handleMe)
	mux.HandleFunc("GET /api/v1/users/me", s.handleMe)
	mux.HandleFunc("PATCH /api/v2/users/me/password", s.handleResetOwnPassword)
	mux.HandleFunc("GET /api/v2/users/me/api-keys", s.handleListAPIKeys)
	mux.HandleFunc("POST /api/v2/users/me/api-keys", s.handleCreateAPIKey)
	mux.HandleFunc("DELETE /api/v2/users/me/api-keys/{keyId}", s.handleDeleteAPIKey)
	mux.HandleFunc("GET /api/v2/users", s.handleListUsers)
	mux.HandleFunc("POST /api/v2/users", s.handleCreateUser)
	mux.HandleFunc("PATCH /api/v2/users/{id}", s.handleUpdateUser)
	mux.HandleFunc("DELETE /api/v2/users/{id}", s.handleDeleteUser)
	mux.HandleFunc("PATCH /api/v2/users/{id}/password", s.handleAdminResetPassword)

	// Server-side directory browser for the library folder picker (admin only).
	mux.HandleFunc("GET /api/v1/filesystem", s.handleBrowseFilesystem)

	// Libraries.
	mux.HandleFunc("GET /api/v1/libraries", s.handleListLibraries)
	mux.HandleFunc("POST /api/v1/libraries", s.handleCreateLibrary)
	mux.HandleFunc("GET /api/v1/libraries/{id}", s.handleGetLibrary)
	mux.HandleFunc("PATCH /api/v1/libraries/{id}", s.handleUpdateLibrary)
	mux.HandleFunc("PUT /api/v1/libraries/{id}", s.handleUpdateLibrary)
	mux.HandleFunc("DELETE /api/v1/libraries/{id}", s.handleDeleteLibrary)
	mux.HandleFunc("POST /api/v1/libraries/{id}/scan", s.handleScanLibrary)
	mux.HandleFunc("POST /api/v1/libraries/{id}/analyze", s.handleAnalyzeLibrary)
	mux.HandleFunc("POST /api/v1/libraries/{id}/metadata/refresh", s.handleRefreshLibraryMetadata)
	mux.HandleFunc("POST /api/v1/libraries/{id}/empty-trash", s.handleEmptyTrash)

	// Series.
	mux.HandleFunc("GET /api/v1/series", s.handleListSeries)
	mux.HandleFunc("POST /api/v1/series/list", s.handleListSeriesPost)
	mux.HandleFunc("GET /api/v1/series/latest", s.handleLatestSeries)
	mux.HandleFunc("GET /api/v1/series/new", s.handleLatestSeries)
	mux.HandleFunc("GET /api/v1/series/updated", s.handleLatestSeries)
	mux.HandleFunc("GET /api/v1/series/{id}", s.handleGetSeries)
	mux.HandleFunc("GET /api/v1/series/{id}/thumbnail", s.handleSeriesThumbnail)
	mux.HandleFunc("GET /api/v1/series/{id}/books", s.handleSeriesBooks)
	mux.HandleFunc("POST /api/v1/series/{id}/read-progress", s.handleSeriesMarkRead)
	mux.HandleFunc("DELETE /api/v1/series/{id}/read-progress", s.handleSeriesMarkUnread)
	mux.HandleFunc("GET /api/v2/series/{id}/read-progress/tachiyomi", s.handleSeriesProgressTachiyomi)
	mux.HandleFunc("PUT /api/v2/series/{id}/read-progress/tachiyomi", s.handleSeriesProgressTachiyomiUpdate)
	mux.HandleFunc("GET /api/v1/series/{id}/read-progress/tachiyomi", s.handleSeriesProgressTachiyomiV1)
	mux.HandleFunc("PUT /api/v1/series/{id}/read-progress/tachiyomi", s.handleSeriesProgressTachiyomiV1Update)
	mux.HandleFunc("GET /api/v1/series/{id}/collections", s.handleSeriesCollections)
	mux.HandleFunc("GET /api/v1/series/{id}/metadata", s.handleGetSeriesMetadata)
	mux.HandleFunc("PATCH /api/v1/series/{id}/metadata", s.handlePatchSeriesMetadata)
	mux.HandleFunc("POST /api/v1/series/{id}/analyze", s.handleAnalyzeSeries)
	mux.HandleFunc("POST /api/v1/series/{id}/metadata/refresh", s.handleRefreshSeriesMetadata)

	// Books.
	mux.HandleFunc("GET /api/v1/books", s.handleListBooks)
	mux.HandleFunc("POST /api/v1/books/list", s.handleListBooksPost)
	mux.HandleFunc("GET /api/v1/books/latest", s.handleLatestBooks)
	mux.HandleFunc("GET /api/v1/books/ondeck", s.handleOnDeckBooks)
	mux.HandleFunc("GET /api/v1/books/{id}", s.handleGetBook)
	mux.HandleFunc("GET /api/v1/books/{id}/previous", s.handlePreviousBook)
	mux.HandleFunc("GET /api/v1/books/{id}/next", s.handleNextBook)
	mux.HandleFunc("GET /api/v1/books/{id}/thumbnail", s.handleBookThumbnail)
	mux.HandleFunc("GET /api/v1/books/{id}/thumbnails", s.handleBookThumbnails)
	mux.HandleFunc("GET /api/v1/books/{id}/chapters", s.handleBookChapters)
	mux.HandleFunc("GET /api/v1/books/{id}/manifest", s.handleBookManifest)
	mux.HandleFunc("GET /api/v1/books/{id}/manifest/divina", s.handleBookManifestDivina)
	mux.HandleFunc("GET /api/v1/books/{id}/manifest/epub", s.handleBookManifestEpub)
	mux.HandleFunc("GET /api/v1/books/{id}/manifest/pdf", s.handleBookManifestPdf)
	mux.HandleFunc("GET /api/v1/books/{id}/pages", s.handleBookPages)
	mux.HandleFunc("GET /api/v1/books/{id}/pages/{pageNumber}", s.handleBookPage)
	mux.HandleFunc("GET /api/v1/books/{id}/pages/{pageNumber}/thumbnail", s.handleBookPage)
	mux.HandleFunc("GET /api/v1/books/{id}/file", s.handleBookFile)
	mux.HandleFunc("GET /api/v1/books/{id}/file/{name...}", s.handleBookFile)
	mux.HandleFunc("GET /api/v1/books/{id}/read-progress", s.handleGetBookProgress)
	mux.HandleFunc("PATCH /api/v1/books/{id}/read-progress", s.handleSetBookProgress)
	mux.HandleFunc("DELETE /api/v1/books/{id}/read-progress", s.handleDeleteBookProgress)
	mux.HandleFunc("GET /api/v1/books/{id}/metadata", s.handleGetBookMetadata)
	mux.HandleFunc("PATCH /api/v1/books/{id}/metadata", s.handlePatchBookMetadata)
	mux.HandleFunc("POST /api/v1/books/{id}/analyze", s.handleAnalyzeBook)
	mux.HandleFunc("POST /api/v1/books/{id}/metadata/refresh", s.handleRefreshBookMetadata)

	// Read lists.
	mux.HandleFunc("GET /api/v1/readlists", s.handleListReadLists)
	mux.HandleFunc("POST /api/v1/readlists", s.handleCreateReadList)
	mux.HandleFunc("GET /api/v1/readlists/{id}", s.handleGetReadList)
	mux.HandleFunc("PATCH /api/v1/readlists/{id}", s.handleUpdateReadList)
	mux.HandleFunc("DELETE /api/v1/readlists/{id}", s.handleDeleteReadList)
	mux.HandleFunc("GET /api/v1/readlists/{id}/books", s.handleReadListBooks)
	mux.HandleFunc("GET /api/v1/readlists/{id}/read-progress/tachiyomi", s.handleReadListProgressTachiyomi)
	mux.HandleFunc("PUT /api/v1/readlists/{id}/read-progress/tachiyomi", s.handleReadListProgressTachiyomiUpdate)

	// Collections.
	mux.HandleFunc("GET /api/v1/collections", s.handleListCollections)
	mux.HandleFunc("POST /api/v1/collections", s.handleCreateCollection)
	mux.HandleFunc("GET /api/v1/collections/{id}", s.handleGetCollection)
	mux.HandleFunc("PATCH /api/v1/collections/{id}", s.handleUpdateCollection)
	mux.HandleFunc("DELETE /api/v1/collections/{id}", s.handleDeleteCollection)
	mux.HandleFunc("GET /api/v1/collections/{id}/series", s.handleCollectionSeries)

	// OPDS 1.2.
	mux.HandleFunc("GET /opds", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/opds/v1.2/catalog", http.StatusFound)
	})
	mux.HandleFunc("GET /opds/v1.2/catalog", s.handleOPDSCatalog)
	mux.HandleFunc("GET /opds/v1.2/search", s.handleOPDSSearchDescription)
	mux.HandleFunc("GET /opds/v1.2/series", s.handleOPDSSeries)
	mux.HandleFunc("GET /opds/v1.2/series/latest", s.handleOPDSSeries)
	mux.HandleFunc("GET /opds/v1.2/series/{id}", s.handleOPDSSeriesBooks)
	mux.HandleFunc("GET /opds/v1.2/libraries", s.handleOPDSLibraries)
	mux.HandleFunc("GET /opds/v1.2/libraries/{id}", s.handleOPDSLibrary)
	mux.HandleFunc("GET /opds/v1.2/books/latest", s.handleOPDSLatestBooks)
	mux.HandleFunc("GET /opds/v1.2/books/{id}", s.handleOPDSBook)
	mux.HandleFunc("GET /opds/v1.2/books/{id}/pages/{page}", s.handleOPDSPage)
	mux.HandleFunc("GET /opds/v1.2/keep-reading", s.handleOPDSInProgress)
	mux.HandleFunc("GET /opds/v1.2/readlists", s.handleOPDSReadLists)
	mux.HandleFunc("GET /opds/v1.2/readlists/{id}", s.handleOPDSReadList)
}

func (s *Server) recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic serving %s %s: %v", r.Method, r.URL.Path, rec)
				writeError(w, r, http.StatusInternalServerError, "internal server error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (s *Server) logMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: 200}
		next.ServeHTTP(sw, r)
		// Skip noisy static asset logs.
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			return
		}
		if d := time.Since(start); d > 1500*time.Millisecond || sw.status >= 400 {
			log.Printf("%s %s -> %d (%s)", r.Method, r.URL.RequestURI(), sw.status, d.Round(time.Millisecond))
		}
	})
}

func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/opds") {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-API-Key, X-Auth-Token, Accept, If-None-Match")
			w.Header().Set("Access-Control-Expose-Headers", "Content-Length, Content-Type, ETag")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isPublicPath(p string) bool {
	switch p {
	case "/api/v1/health", "/api/v1/server/info", "/api/v1/auth/login", "/api/v1/auth/setup", "/api/v1/auth/logout", "/api/v1/auth/password", "/login":
		return true
	}
	return false
}

func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := s.authenticate(r)
		if u != nil {
			r = r.WithContext(context.WithValue(r.Context(), userKey, u))
		}
		protected := strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/opds")
		if protected && !isPublicPath(r.URL.Path) && u == nil {
			w.Header().Set("WWW-Authenticate", `Basic realm="Komga", charset="UTF-8"`)
			writeError(w, r, http.StatusUnauthorized, "Authentication required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// authenticate resolves Basic auth, session bearer tokens, API keys and the
// session cookie, in that order. It returns nil when nothing matches.
func (s *Server) authenticate(r *http.Request) *model.User {
	if email, password, ok := r.BasicAuth(); ok {
		u, err := s.store.GetUserByEmail(email)
		if err != nil {
			return nil
		}
		if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
			return nil
		}
		return u
	}
	if key := r.Header.Get("X-API-Key"); key != "" {
		h := sha256.Sum256([]byte(key))
		if u, err := s.store.GetUserByAPIKeyHash(hex.EncodeToString(h[:])); err == nil {
			return u
		}
		return nil
	}
	token := ""
	if auth := r.Header.Get("Authorization"); len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		token = strings.TrimSpace(auth[7:])
	} else if t := r.Header.Get("X-Auth-Token"); t != "" {
		token = t
	}
	if token == "" {
		if c, err := r.Cookie(sessionCookieName); err == nil {
			token = c.Value
		}
	}
	if token != "" {
		if u, err := s.store.GetSessionUser(token); err == nil {
			return u
		}
	}
	return nil
}

const sessionCookieName = "komga_session"

func newSessionToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func (s *Server) requireAdmin(w http.ResponseWriter, r *http.Request) *model.User {
	u := userFrom(r)
	if u == nil {
		writeError(w, r, http.StatusUnauthorized, "Authentication required")
		return nil
	}
	if !u.IsAdmin() {
		writeError(w, r, http.StatusForbidden, "Admin role required")
		return nil
	}
	return u
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "UP"})
}

func (s *Server) handleServerInfo(w http.ResponseWriter, r *http.Request) {
	n, _ := s.store.CountUsers()
	writeJSON(w, http.StatusOK, map[string]any{
		"name":       s.cfg.ServerName,
		"version":    s.cfg.Version,
		"hasAdmin":   n > 0,
		"apiVersion": "v1",
	})
}

func (s *Server) handleNoContentAccepted(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusAccepted)
}

// --- login / sessions ---

// handleSetup creates the first administrator account from the web UI. It is
// available only on a fresh instance; once any user exists it returns 409 so
// it can never be used to register additional accounts.
func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	req.Email = strings.TrimSpace(req.Email)
	if !strings.Contains(req.Email, "@") {
		writeError(w, r, http.StatusBadRequest, "Please enter a valid email address")
		return
	}
	if len(req.Password) < 6 {
		writeError(w, r, http.StatusBadRequest, "Password must be at least 6 characters")
		return
	}
	if n, err := s.store.CountUsers(); err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not inspect users")
		return
	} else if n > 0 {
		writeError(w, r, http.StatusConflict, "Nook is already initialized; please sign in instead")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not hash password")
		return
	}
	u, err := s.store.CreateInitialAdmin(req.Email, string(hash))
	if err != nil {
		if errors.Is(err, store.ErrAlreadyInitialized) {
			writeError(w, r, http.StatusConflict, "Nook is already initialized; please sign in instead")
			return
		}
		writeStoreError(w, r, err)
		return
	}
	token := newSessionToken()
	expires := time.Now().UTC().Add(30 * 24 * time.Hour)
	if err := s.store.CreateSession(u.ID, token, expires.Format("2006-01-02T15:04:05Z")); err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not create session")
		return
	}
	s.setSessionCookie(w, r, token)
	writeJSON(w, http.StatusCreated, map[string]any{"token": token, "user": userDTO(u)})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	u, err := s.store.GetUserByEmail(req.Email)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(req.Password)) != nil {
		writeError(w, r, http.StatusUnauthorized, "Invalid email or password")
		return
	}
	token := newSessionToken()
	expires := time.Now().UTC().Add(30 * 24 * time.Hour)
	if err := s.store.CreateSession(u.ID, token, expires.Format("2006-01-02T15:04:05Z")); err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not create session")
		return
	}
	s.setSessionCookie(w, r, token)
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "user": userDTO(u)})
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   30 * 24 * 3600,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"),
	})
}

// handleFormLogin supports a classic form POST, handy for simple scripts/browsers.
func (s *Server) handleFormLogin(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	u, err := s.store.GetUserByEmail(r.FormValue("email"))
	if err != nil || bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(r.FormValue("password"))) != nil {
		http.Redirect(w, r, "/?login=failed", http.StatusFound)
		return
	}
	token := newSessionToken()
	expires := time.Now().UTC().Add(30 * 24 * time.Hour)
	_ = s.store.CreateSession(u.ID, token, expires.Format("2006-01-02T15:04:05Z"))
	s.setSessionCookie(w, r, token)
	http.Redirect(w, r, "/", http.StatusFound)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	// Delete whichever session token this request carried.
	for _, c := range []string{sessionTokenFromRequest(r), sessionTokenFromCookie(r)} {
		if c != "" {
			_ = s.store.DeleteSession(c)
		}
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	w.WriteHeader(http.StatusNoContent)
}

func sessionTokenFromCookie(r *http.Request) string {
	if c, err := r.Cookie(sessionCookieName); err == nil {
		return c.Value
	}
	return ""
}

func sessionTokenFromRequest(r *http.Request) string {
	auth := r.Header.Get("Authorization")
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	if t := r.Header.Get("X-Auth-Token"); t != "" {
		return t
	}
	return sessionTokenFromCookie(r)
}

// --- users ---

func userDTO(u *model.User) map[string]any {
	roles := []string{"USER"}
	if u.IsAdmin() {
		roles = append(roles, "ADMIN")
	}
	return map[string]any{
		"id":                 u.ID,
		"email":              u.Email,
		"roles":              roles,
		"sharedAllLibraries": true,
		"sharedLibrariesIds": []string{},
		"labelsAllow":        []string{},
		"labelsExclude":      []string{},
		"ageRestriction":     nil,
	}
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, userDTO(userFrom(r)))
}

func (s *Server) handleChangeOwnPassword(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if u == nil {
		writeError(w, r, http.StatusUnauthorized, "Authentication required")
		return
	}
	var req struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(req.CurrentPassword)) != nil {
		writeError(w, r, http.StatusBadRequest, "Current password is incorrect")
		return
	}
	if len(req.NewPassword) < 6 {
		writeError(w, r, http.StatusBadRequest, "New password must be at least 6 characters")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not hash password")
		return
	}
	if err := s.store.UpdatePassword(u.ID, string(hash)); err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not update password")
		return
	}
	// Keep the current session, invalidate all others.
	_ = s.store.DeleteSessionsForUser(u.ID, sessionTokenFromRequest(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleResetOwnPassword(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	var req struct {
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil || len(req.Password) < 6 {
		writeError(w, r, http.StatusBadRequest, "Password must be at least 6 characters")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not hash password")
		return
	}
	if err := s.store.UpdatePassword(u.ID, string(hash)); err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not update password")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	if s.requireAdmin(w, r) == nil {
		return
	}
	users, err := s.store.ListUsers()
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not list users")
		return
	}
	out := make([]map[string]any, 0, len(users))
	for _, u := range users {
		d := userDTO(u)
		d["createdDate"] = u.CreatedAt
		out = append(out, d)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	if s.requireAdmin(w, r) == nil {
		return
	}
	var req struct {
		Email    string   `json:"email"`
		Password string   `json:"password"`
		Roles    []string `json:"roles"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	if len(req.Password) < 6 {
		writeError(w, r, http.StatusBadRequest, "Password must be at least 6 characters")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not hash password")
		return
	}
	u, err := s.store.CreateUser(req.Email, string(hash), req.Roles)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, userDTO(u))
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	if s.requireAdmin(w, r) == nil {
		return
	}
	id := r.PathValue("id")
	var req struct {
		Email string   `json:"email"`
		Roles []string `json:"roles"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	if target, err := s.store.GetUserByID(id); err == nil && target.IsAdmin() && req.Roles != nil {
		stillAdmin := false
		for _, role := range req.Roles {
			if strings.EqualFold(role, "ADMIN") {
				stillAdmin = true
			}
		}
		if !stillAdmin {
			admins, _ := s.store.ListUsers()
			count := 0
			for _, a := range admins {
				if a.IsAdmin() {
					count++
				}
			}
			if count <= 1 {
				writeError(w, r, http.StatusBadRequest, "Cannot remove the last admin")
				return
			}
		}
	}
	var roles []string
	if req.Roles != nil {
		roles = req.Roles
	}
	if err := s.store.UpdateUser(id, req.Email, roles); err != nil {
		writeStoreError(w, r, err)
		return
	}
	u, _ := s.store.GetUserByID(id)
	writeJSON(w, http.StatusOK, userDTO(u))
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	admin := s.requireAdmin(w, r)
	if admin == nil {
		return
	}
	id := r.PathValue("id")
	if id == admin.ID {
		writeError(w, r, http.StatusBadRequest, "You cannot delete your own account")
		return
	}
	if target, err := s.store.GetUserByID(id); err == nil && target.IsAdmin() {
		admins, _ := s.store.ListUsers()
		count := 0
		for _, a := range admins {
			if a.IsAdmin() {
				count++
			}
		}
		if count <= 1 {
			writeError(w, r, http.StatusBadRequest, "Cannot delete the last admin")
			return
		}
	}
	if err := s.store.DeleteUser(id); err != nil {
		writeStoreError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminResetPassword(w http.ResponseWriter, r *http.Request) {
	if s.requireAdmin(w, r) == nil {
		return
	}
	id := r.PathValue("id")
	var req struct {
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil || len(req.Password) < 6 {
		writeError(w, r, http.StatusBadRequest, "Password must be at least 6 characters")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not hash password")
		return
	}
	if err := s.store.UpdatePassword(id, string(hash)); err != nil {
		writeStoreError(w, r, err)
		return
	}
	_ = s.store.DeleteSessionsForUser(id, "")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListAPIKeys(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	keys, err := s.store.ListAPIKeys(u.ID)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not list API keys")
		return
	}
	out := make([]map[string]any, 0, len(keys))
	for _, k := range keys {
		out = append(out, map[string]any{
			"id": k.ID, "userId": k.UserID, "key": "******", "comment": k.Comment,
			"createdDate": k.CreatedAt, "lastModifiedDate": k.CreatedAt, "lastUsedAt": k.LastUsedAt, "prefix": k.Key,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateAPIKey(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	var req struct {
		Comment string `json:"comment"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	req.Comment = strings.TrimSpace(req.Comment)
	if req.Comment == "" {
		req.Comment = "API Key"
	}
	raw := make([]byte, 24)
	_, _ = rand.Read(raw)
	fullKey := "kmg_" + base64.RawURLEncoding.EncodeToString(raw)
	hash := sha256.Sum256([]byte(fullKey))
	id := model.NewID()
	k, err := s.store.CreateAPIKey(u.ID, id, hex.EncodeToString(hash[:]), fullKey[:10]+"…", req.Comment)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not create API key")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": k.ID, "userId": k.UserID, "key": fullKey, "comment": k.Comment,
		"createdDate": k.CreatedAt, "lastModifiedDate": k.CreatedAt,
	})
}

func (s *Server) handleDeleteAPIKey(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if err := s.store.DeleteAPIKey(u.ID, r.PathValue("keyId")); err != nil {
		writeStoreError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
