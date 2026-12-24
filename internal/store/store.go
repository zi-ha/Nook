// Package store implements SQLite persistence for Komga Lite.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"komga-lite/internal/model"
)

var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("already exists")
	ErrInvalid  = errors.New("invalid input")
)

type Store struct {
	db *sql.DB
}

func Now() string { return time.Now().UTC().Format("2006-01-02T15:04:05Z") }

// Open opens (creating if needed) the SQLite database at path.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	dsn := "file:" + filepath.ToSlash(path) + "?_pragma=busy_timeout(8000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(8)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) DB() *sql.DB { return s.db }

const schema = `
CREATE TABLE IF NOT EXISTS users (
  id TEXT PRIMARY KEY,
  email TEXT NOT NULL UNIQUE COLLATE NOCASE,
  password_hash TEXT NOT NULL,
  roles TEXT NOT NULL DEFAULT 'USER',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS sessions (
  token TEXT PRIMARY KEY,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at TEXT NOT NULL,
  expires_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS api_keys (
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  key_hash TEXT NOT NULL UNIQUE,
  key_prefix TEXT NOT NULL,
  comment TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  last_used_at TEXT
);
CREATE TABLE IF NOT EXISTS libraries (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL UNIQUE COLLATE NOCASE,
  root TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  last_scan_at TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS series (
  id TEXT PRIMARY KEY,
  library_id TEXT NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
  path_key TEXT NOT NULL,
  name TEXT NOT NULL,
  title_sort TEXT NOT NULL,
  summary TEXT NOT NULL DEFAULT '',
  publisher TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'ONGOING',
  language TEXT NOT NULL DEFAULT '',
  reading_direction TEXT NOT NULL DEFAULT 'LEFT_TO_RIGHT',
  file_mtime INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(library_id, path_key)
);
CREATE TABLE IF NOT EXISTS books (
  id TEXT PRIMARY KEY,
  series_id TEXT NOT NULL REFERENCES series(id) ON DELETE CASCADE,
  library_id TEXT NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
  scan_key TEXT NOT NULL,
  archive_path TEXT NOT NULL,
  archive_name TEXT NOT NULL,
  chapter_path TEXT NOT NULL DEFAULT '',
  name TEXT NOT NULL,
  title TEXT NOT NULL,
  number_text TEXT NOT NULL,
  number_sort REAL NOT NULL,
  page_count INTEGER NOT NULL,
  size_bytes INTEGER NOT NULL,
  media_type TEXT NOT NULL,
  file_mtime INTEGER NOT NULL,
  file_hash TEXT NOT NULL DEFAULT '',
  deleted INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(library_id, scan_key)
);
CREATE INDEX IF NOT EXISTS idx_books_series ON books(series_id);
CREATE INDEX IF NOT EXISTS idx_books_library ON books(library_id);
CREATE INDEX IF NOT EXISTS idx_books_archive ON books(library_id, archive_path);
CREATE TABLE IF NOT EXISTS book_pages (
  book_id TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
  idx INTEGER NOT NULL,
  entry_name TEXT NOT NULL,
  file_name TEXT NOT NULL,
  media_type TEXT NOT NULL,
  width INTEGER NOT NULL DEFAULT 0,
  height INTEGER NOT NULL DEFAULT 0,
  size_bytes INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY(book_id, idx)
);
CREATE TABLE IF NOT EXISTS read_progress (
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  book_id TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
  page INTEGER NOT NULL,
  completed INTEGER NOT NULL DEFAULT 0,
  read_date TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  device_id TEXT NOT NULL DEFAULT '',
  device_name TEXT NOT NULL DEFAULT '',
  PRIMARY KEY(user_id, book_id)
);
CREATE INDEX IF NOT EXISTS idx_progress_user ON read_progress(user_id);
CREATE TABLE IF NOT EXISTS readlists (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  summary TEXT NOT NULL DEFAULT '',
  ordered INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS readlist_books (
  readlist_id TEXT NOT NULL REFERENCES readlists(id) ON DELETE CASCADE,
  book_id TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
  position INTEGER NOT NULL,
  PRIMARY KEY(readlist_id, book_id)
);
CREATE TABLE IF NOT EXISTS collections (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  ordered INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS collection_series (
  collection_id TEXT NOT NULL REFERENCES collections(id) ON DELETE CASCADE,
  series_id TEXT NOT NULL REFERENCES series(id) ON DELETE CASCADE,
  position INTEGER NOT NULL,
  PRIMARY KEY(collection_id, series_id)
);
`

func (s *Store) migrate() error {
	if _, err := s.db.Exec(schema); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return nil
}

func joinRoles(roles []string) string {
	if len(roles) == 0 {
		return "USER"
	}
	return strings.Join(roles, ",")
}

func splitRoles(s string) []string {
	var out []string
	for _, r := range strings.Split(s, ",") {
		r = strings.TrimSpace(strings.ToUpper(r))
		if r != "" {
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		out = []string{"USER"}
	}
	return out
}

func scanUser(sc interface{ Scan(...any) error }) (*model.User, error) {
	var u model.User
	var roles string
	if err := sc.Scan(&u.ID, &u.Email, &u.PasswordHash, &roles, &u.CreatedAt, &u.UpdatedAt); err != nil {
		return nil, err
	}
	u.Roles = splitRoles(roles)
	return &u, nil
}

const userCols = `id, email, password_hash, roles, created_at, updated_at`

func (s *Store) CountUsers() (int, error) {
	var n int
	return n, s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
}

func (s *Store) CreateUser(email, passwordHash string, roles []string) (*model.User, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || !strings.Contains(email, "@") {
		return nil, fmt.Errorf("%w: invalid email", ErrInvalid)
	}
	now := Now()
	u := &model.User{ID: model.NewID(), Email: email, PasswordHash: passwordHash, Roles: normalizeRoles(roles), CreatedAt: now, UpdatedAt: now}
	_, err := s.db.Exec(`INSERT INTO users (id,email,password_hash,roles,created_at,updated_at) VALUES (?,?,?,?,?,?)`,
		u.ID, u.Email, u.PasswordHash, joinRoles(u.Roles), u.CreatedAt, u.UpdatedAt)
	if err != nil {
		if isUniqueErr(err) {
			return nil, fmt.Errorf("%w: a user with this email already exists", ErrConflict)
		}
		return nil, err
	}
	return u, nil
}

func normalizeRoles(roles []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, r := range roles {
		r = strings.ToUpper(strings.TrimSpace(r))
		if r == "" {
			continue
		}
		if r != "ADMIN" && r != "USER" {
			continue
		}
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		out = []string{"USER"}
	}
	return out
}

func isUniqueErr(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "unique constraint")
}

func (s *Store) GetUserByEmail(email string) (*model.User, error) {
	row := s.db.QueryRow(`SELECT `+userCols+` FROM users WHERE email = ? COLLATE NOCASE`, strings.TrimSpace(email))
	u, err := scanUser(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return u, err
}

func (s *Store) GetUserByID(id string) (*model.User, error) {
	row := s.db.QueryRow(`SELECT `+userCols+` FROM users WHERE id = ?`, id)
	u, err := scanUser(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return u, err
}

func (s *Store) ListUsers() ([]*model.User, error) {
	rows, err := s.db.Query(`SELECT ` + userCols + ` FROM users ORDER BY email COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) UpdateUser(id, email string, roles []string) error {
	u, err := s.GetUserByID(id)
	if err != nil {
		return err
	}
	if strings.TrimSpace(email) != "" {
		u.Email = strings.ToLower(strings.TrimSpace(email))
	}
	if roles != nil {
		u.Roles = normalizeRoles(roles)
	}
	_, err = s.db.Exec(`UPDATE users SET email=?, roles=?, updated_at=? WHERE id=?`, u.Email, joinRoles(u.Roles), Now(), id)
	if isUniqueErr(err) {
		return fmt.Errorf("%w: a user with this email already exists", ErrConflict)
	}
	return err
}

func (s *Store) UpdatePassword(id, passwordHash string) error {
	res, err := s.db.Exec(`UPDATE users SET password_hash=?, updated_at=? WHERE id=?`, passwordHash, Now(), id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteUser(id string) error {
	res, err := s.db.Exec(`DELETE FROM users WHERE id=?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- sessions & API keys ---

func (s *Store) CreateSession(userID, token, expiresAt string) error {
	_, err := s.db.Exec(`INSERT INTO sessions (token,user_id,created_at,expires_at) VALUES (?,?,?,?)`, token, userID, Now(), expiresAt)
	return err
}

func (s *Store) GetSessionUser(token string) (*model.User, error) {
	if token == "" {
		return nil, ErrNotFound
	}
	row := s.db.QueryRow(`SELECT u.id,u.email,u.password_hash,u.roles,u.created_at,u.updated_at
		FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.token=? AND s.expires_at > ?`, token, Now())
	u, err := scanUser(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return u, err
}

func (s *Store) DeleteSession(token string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE token=?`, token)
	return err
}

func (s *Store) DeleteSessionsForUser(userID, exceptToken string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE user_id=? AND token<>?`, userID, exceptToken)
	return err
}

func (s *Store) PurgeExpiredSessions() error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE expires_at <= ?`, Now())
	return err
}

type APIKey struct {
	ID         string `json:"id"`
	UserID     string `json:"userId"`
	Key        string `json:"key"`
	Comment    string `json:"comment"`
	CreatedAt  string `json:"createdDate"`
	LastUsedAt string `json:"-"`
}

func (s *Store) CreateAPIKey(userID, id, keyHash, keyPrefix, comment string) (*APIKey, error) {
	now := Now()
	k := &APIKey{ID: id, UserID: userID, Comment: comment, CreatedAt: now}
	_, err := s.db.Exec(`INSERT INTO api_keys (id,user_id,key_hash,key_prefix,comment,created_at) VALUES (?,?,?,?,?,?)`,
		id, userID, keyHash, keyPrefix, comment, now)
	if err != nil {
		return nil, err
	}
	return k, nil
}

func (s *Store) ListAPIKeys(userID string) ([]*APIKey, error) {
	rows, err := s.db.Query(`SELECT id,user_id,key_prefix,comment,created_at,COALESCE(last_used_at,'') FROM api_keys WHERE user_id=? ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*APIKey
	for rows.Next() {
		k := &APIKey{Key: "******"}
		if err := rows.Scan(&k.ID, &k.UserID, &k.Key, &k.Comment, &k.CreatedAt, &k.LastUsedAt); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Store) DeleteAPIKey(userID, keyID string) error {
	res, err := s.db.Exec(`DELETE FROM api_keys WHERE id=? AND user_id=?`, keyID, userID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) GetUserByAPIKeyHash(hash string) (*model.User, error) {
	row := s.db.QueryRow(`SELECT u.id,u.email,u.password_hash,u.roles,u.created_at,u.updated_at
		FROM api_keys k JOIN users u ON u.id=k.user_id WHERE k.key_hash=?`, hash)
	u, err := scanUser(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err == nil {
		_, _ = s.db.Exec(`UPDATE api_keys SET last_used_at=? WHERE key_hash=?`, Now(), hash)
	}
	return u, err
}

// --- libraries ---

func scanLibrary(sc interface{ Scan(...any) error }) (*model.Library, error) {
	var l model.Library
	if err := sc.Scan(&l.ID, &l.Name, &l.Root, &l.CreatedAt, &l.UpdatedAt, &l.LastScanAt); err != nil {
		return nil, err
	}
	return &l, nil
}

const libraryCols = `id, name, root, created_at, updated_at, last_scan_at`

func (s *Store) ListLibraries() ([]*model.Library, error) {
	rows, err := s.db.Query(`SELECT ` + libraryCols + ` FROM libraries ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.Library
	for rows.Next() {
		l, err := scanLibrary(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Store) GetLibrary(id string) (*model.Library, error) {
	l, err := scanLibrary(s.db.QueryRow(`SELECT `+libraryCols+` FROM libraries WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return l, err
}

func (s *Store) CreateLibrary(name, root string) (*model.Library, error) {
	name = strings.TrimSpace(name)
	root = strings.TrimSpace(root)
	if name == "" || root == "" {
		return nil, fmt.Errorf("%w: name and root are required", ErrInvalid)
	}
	now := Now()
	l := &model.Library{ID: model.NewID(), Name: name, Root: root, CreatedAt: now, UpdatedAt: now}
	_, err := s.db.Exec(`INSERT INTO libraries (id,name,root,created_at,updated_at) VALUES (?,?,?,?,?)`, l.ID, l.Name, l.Root, l.CreatedAt, l.UpdatedAt)
	if isUniqueErr(err) {
		return nil, fmt.Errorf("%w: a library with this name already exists", ErrConflict)
	}
	return l, err
}

func (s *Store) UpdateLibrary(id, name, root string) error {
	l, err := s.GetLibrary(id)
	if err != nil {
		return err
	}
	if strings.TrimSpace(name) != "" {
		l.Name = strings.TrimSpace(name)
	}
	if strings.TrimSpace(root) != "" {
		l.Root = strings.TrimSpace(root)
	}
	_, err = s.db.Exec(`UPDATE libraries SET name=?, root=?, updated_at=? WHERE id=?`, l.Name, l.Root, Now(), id)
	if isUniqueErr(err) {
		return fmt.Errorf("%w: a library with this name already exists", ErrConflict)
	}
	return err
}

func (s *Store) DeleteLibrary(id string) error {
	res, err := s.db.Exec(`DELETE FROM libraries WHERE id=?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) TouchLibraryScan(id string) error {
	_, err := s.db.Exec(`UPDATE libraries SET last_scan_at=? WHERE id=?`, Now(), id)
	return err
}

// --- series & books ---

const seriesCols = `id, library_id, path_key, name, title_sort, summary, publisher, status, language, reading_direction, file_mtime, created_at, updated_at`

func scanSeries(sc interface{ Scan(...any) error }) (*model.Series, error) {
	var x model.Series
	if err := sc.Scan(&x.ID, &x.LibraryID, &x.PathKey, &x.Name, &x.TitleSort, &x.Summary, &x.Publisher, &x.Status, &x.Language, &x.ReadingDirection, &x.FileMtime, &x.CreatedAt, &x.UpdatedAt); err != nil {
		return nil, err
	}
	return &x, nil
}

func (s *Store) GetSeries(id string) (*model.Series, error) {
	x, err := scanSeries(s.db.QueryRow(`SELECT `+seriesCols+` FROM series WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return x, err
}

// ListSeries returns all series, optionally restricted to one library.
func (s *Store) ListSeries(libraryID string) ([]*model.Series, error) {
	q := `SELECT ` + seriesCols + ` FROM series`
	var args []any
	if libraryID != "" {
		q += ` WHERE library_id=?`
		args = append(args, libraryID)
	}
	q += ` ORDER BY title_sort COLLATE NOCASE, name COLLATE NOCASE`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.Series
	for rows.Next() {
		x, err := scanSeries(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

const bookCols = `b.id, b.series_id, b.library_id, b.scan_key, b.archive_path, b.archive_name, b.chapter_path,
	b.name, b.title, b.number_text, b.number_sort, b.page_count, b.size_bytes, b.media_type, b.file_mtime, b.file_hash,
	b.deleted, b.created_at, b.updated_at, COALESCE(s.name,'')`

func scanBook(sc interface{ Scan(...any) error }) (*model.Book, error) {
	var b model.Book
	var deleted int
	if err := sc.Scan(&b.ID, &b.SeriesID, &b.LibraryID, &b.ScanKey, &b.ArchivePath, &b.ArchiveName, &b.ChapterPath,
		&b.Name, &b.Title, &b.NumberText, &b.NumberSort, &b.PageCount, &b.SizeBytes, &b.MediaType, &b.FileMtime, &b.FileHash,
		&deleted, &b.CreatedAt, &b.UpdatedAt, &b.SeriesTitle); err != nil {
		return nil, err
	}
	b.Deleted = deleted != 0
	return &b, nil
}

func (s *Store) GetBook(id string) (*model.Book, error) {
	q := `SELECT ` + bookCols + ` FROM books b JOIN series s ON s.id=b.series_id WHERE b.id=?`
	b, err := scanBook(s.db.QueryRow(q, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return b, err
}

// ListBooks returns books optionally filtered by library, series or archive.
// deleted == nil returns both live and deleted rows; otherwise filters by flag.
func (s *Store) ListBooks(libraryID, seriesID, archivePath string, deleted *bool) ([]*model.Book, error) {
	q := `SELECT ` + bookCols + ` FROM books b JOIN series s ON s.id=b.series_id WHERE 1=1`
	var args []any
	if libraryID != "" {
		q += ` AND b.library_id=?`
		args = append(args, libraryID)
	}
	if seriesID != "" {
		q += ` AND b.series_id=?`
		args = append(args, seriesID)
	}
	if archivePath != "" {
		q += ` AND b.archive_path=?`
		args = append(args, archivePath)
	}
	if deleted != nil {
		if *deleted {
			q += ` AND b.deleted=1`
		} else {
			q += ` AND b.deleted=0`
		}
	}
	q += ` ORDER BY b.number_sort ASC, b.name COLLATE NOCASE ASC, b.id ASC`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.Book
	for rows.Next() {
		b, err := scanBook(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *Store) GetBookPages(bookID string) ([]model.Page, error) {
	rows, err := s.db.Query(`SELECT idx, entry_name, file_name, media_type, width, height, size_bytes FROM book_pages WHERE book_id=? ORDER BY idx`, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Page
	for rows.Next() {
		var p model.Page
		if err := rows.Scan(&p.Index, &p.EntryName, &p.FileName, &p.MediaType, &p.Width, &p.Height, &p.SizeBytes); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ListProgress returns all read progress rows for a user, keyed by book ID.
func (s *Store) ListProgress(userID string) (map[string]*model.Progress, error) {
	rows, err := s.db.Query(`SELECT user_id, book_id, page, completed, read_date, created_at, updated_at, device_id, device_name FROM read_progress WHERE user_id=?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*model.Progress{}
	for rows.Next() {
		var p model.Progress
		var completed int
		if err := rows.Scan(&p.UserID, &p.BookID, &p.Page, &completed, &p.ReadDate, &p.CreatedAt, &p.UpdatedAt, &p.DeviceID, &p.DeviceName); err != nil {
			return nil, err
		}
		p.Completed = completed != 0
		out[p.BookID] = &p
	}
	return out, rows.Err()
}

func (s *Store) GetProgress(userID, bookID string) (*model.Progress, error) {
	var p model.Progress
	var completed int
	err := s.db.QueryRow(`SELECT user_id, book_id, page, completed, read_date, created_at, updated_at, device_id, device_name FROM read_progress WHERE user_id=? AND book_id=?`, userID, bookID).
		Scan(&p.UserID, &p.BookID, &p.Page, &completed, &p.ReadDate, &p.CreatedAt, &p.UpdatedAt, &p.DeviceID, &p.DeviceName)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p.Completed = completed != 0
	return &p, nil
}

// SetProgress creates or updates reading progress. page is 1-based.
func (s *Store) SetProgress(userID, bookID string, page int, completed bool, deviceID, deviceName string) error {
	book, err := s.GetBook(bookID)
	if err != nil {
		return err
	}
	if page < 1 || page > book.PageCount {
		return fmt.Errorf("%w: page must be between 1 and %d", ErrInvalid, book.PageCount)
	}
	if page >= book.PageCount {
		completed = true
	}
	now := Now()
	comp := 0
	if completed {
		comp = 1
	}
	_, err = s.db.Exec(`INSERT INTO read_progress (user_id,book_id,page,completed,read_date,created_at,updated_at,device_id,device_name)
		VALUES (?,?,?,?,?,?,?,?,?)
		ON CONFLICT(user_id,book_id) DO UPDATE SET page=excluded.page, completed=excluded.completed,
		  read_date=excluded.read_date, updated_at=excluded.updated_at, device_id=excluded.device_id, device_name=excluded.device_name`,
		userID, bookID, page, comp, now, now, now, deviceID, deviceName)
	return err
}

// MarkCompleted force-marks a book completed regardless of current page.
func (s *Store) MarkCompleted(userID, bookID string) error {
	book, err := s.GetBook(bookID)
	if err != nil {
		return err
	}
	now := Now()
	_, err = s.db.Exec(`INSERT INTO read_progress (user_id,book_id,page,completed,read_date,created_at,updated_at,device_id,device_name)
		VALUES (?,?,?,?,?,?,?,?,?)
		ON CONFLICT(user_id,book_id) DO UPDATE SET page=excluded.page, completed=1, read_date=excluded.read_date, updated_at=excluded.updated_at`,
		userID, bookID, book.PageCount, 1, now, now, now, "", "")
	return err
}

func (s *Store) DeleteProgress(userID, bookID string) error {
	_, err := s.db.Exec(`DELETE FROM read_progress WHERE user_id=? AND book_id=?`, userID, bookID)
	return err
}

func (s *Store) DeleteSeriesProgress(userID, seriesID string) error {
	_, err := s.db.Exec(`DELETE FROM read_progress WHERE user_id=? AND book_id IN (SELECT id FROM books WHERE series_id=? AND deleted=0)`, userID, seriesID)
	return err
}

// --- scanner persistence ---

// ApplyScan reconciles scan candidates with the database in a single transaction.
// Books no longer discovered are soft-deleted so their read progress can be
// restored if the file returns.
func (s *Store) ApplyScan(libraryID string, scanned []model.ScannedSeries, warnings []string) (model.ScanResult, error) {
	res := model.ScanResult{Warnings: warnings}
	now := Now()
	tx, err := s.db.Begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()

	// Existing rows.
	existingSeries := map[string]*model.Series{}
	rows, err := tx.Query(`SELECT `+seriesCols+` FROM series WHERE library_id=?`, libraryID)
	if err != nil {
		return res, err
	}
	for rows.Next() {
		x, err := scanSeries(rows)
		if err != nil {
			rows.Close()
			return res, err
		}
		existingSeries[x.ID] = x
	}
	rows.Close()

	type exBook struct {
		id, seriesID         string
		fileMtime, sizeBytes int64
		pageCount            int
		name, title, number  string
		numberSort           float64
		mediaType, fileHash  string
		archivePath, chapter string
		updatedAt            string
		deleted              bool
	}
	existingBooks := map[string]*exBook{}
	rows, err = tx.Query(`SELECT id, series_id, archive_path, chapter_path, name, title, number_text, number_sort, page_count, size_bytes, file_mtime, media_type, file_hash, deleted, updated_at FROM books WHERE library_id=?`, libraryID)
	if err != nil {
		return res, err
	}
	for rows.Next() {
		var b exBook
		var del int
		if err := rows.Scan(&b.id, &b.seriesID, &b.archivePath, &b.chapter, &b.name, &b.title, &b.number, &b.numberSort, &b.pageCount, &b.sizeBytes, &b.fileMtime, &b.mediaType, &b.fileHash, &del, &b.updatedAt); err != nil {
			rows.Close()
			return res, err
		}
		b.deleted = del != 0
		existingBooks[b.id] = &b
	}
	rows.Close()

	seenSeries := map[string]bool{}
	seenBooks := map[string]bool{}
	changedSeries := map[string]bool{}

	for _, ss := range scanned {
		seenSeries[ss.ID] = true
		res.Series++
		prev, existed := existingSeries[ss.ID]
		created := now
		updated := now
		if existed {
			created = prev.CreatedAt
			updated = prev.UpdatedAt
		} else {
			res.NewSeries++
		}
		// Any book-level change marks the series as updated.
		seriesChanged := !existed
		for _, sb := range ss.Books {
			res.Books++
			seenBooks[sb.ID] = true
			old, had := existingBooks[sb.ID]
			if !had {
				res.NewBooks++
				seriesChanged = true
				continue
			}
			if old.deleted || old.fileMtime != sb.FileMtime || old.sizeBytes != sb.SizeBytes || old.pageCount != sb.PageCount ||
				old.name != sb.Name || old.title != sb.Title || old.number != sb.NumberText || old.numberSort != sb.NumberSort ||
				old.seriesID != ss.ID || old.archivePath != sb.ArchivePath {
				seriesChanged = true
			}
		}
		if seriesChanged {
			updated = now
			changedSeries[ss.ID] = true
		}
		if _, err := tx.Exec(`INSERT INTO series (id,library_id,path_key,name,title_sort,summary,publisher,status,language,reading_direction,file_mtime,created_at,updated_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(id) DO UPDATE SET library_id=excluded.library_id, path_key=excluded.path_key, name=excluded.name,
			  title_sort=excluded.title_sort, summary=excluded.summary, publisher=excluded.publisher, status=excluded.status,
			  language=excluded.language, reading_direction=excluded.reading_direction, file_mtime=excluded.file_mtime, updated_at=excluded.updated_at`,
			ss.ID, libraryID, ss.PathKey, ss.Name, strings.ToLower(ss.Name), ss.Summary, ss.Publisher, ss.Status, ss.Language, "LEFT_TO_RIGHT", ss.FileMtime, created, updated); err != nil {
			return res, err
		}

		for _, sb := range ss.Books {
			prevB := existingBooks[sb.ID]
			bCreated, bUpdated := now, now
			changed := true
			if prevB != nil {
				bCreated, bUpdated = now, now
				// created_at is preserved by the upsert; only decide updated_at
				if !(prevB.deleted || prevB.fileMtime != sb.FileMtime || prevB.sizeBytes != sb.SizeBytes || prevB.pageCount != sb.PageCount ||
					prevB.name != sb.Name || prevB.title != sb.Title || prevB.number != sb.NumberText || prevB.numberSort != sb.NumberSort ||
					prevB.seriesID != ss.ID || prevB.archivePath != sb.ArchivePath) {
					changed = false
				}
			}
			if changed {
				bUpdated = now
			} else if prevB != nil {
				bUpdated = prevB.updatedAt
			}
			if _, err := tx.Exec(`INSERT INTO books (id,series_id,library_id,scan_key,archive_path,archive_name,chapter_path,name,title,number_text,number_sort,page_count,size_bytes,media_type,file_mtime,file_hash,deleted,created_at,updated_at)
				VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,0,?,?)
				ON CONFLICT(id) DO UPDATE SET series_id=excluded.series_id, scan_key=excluded.scan_key, archive_path=excluded.archive_path,
				  archive_name=excluded.archive_name, chapter_path=excluded.chapter_path, name=excluded.name, title=excluded.title,
				  number_text=excluded.number_text, number_sort=excluded.number_sort, page_count=excluded.page_count,
				  size_bytes=excluded.size_bytes, media_type=excluded.media_type, file_mtime=excluded.file_mtime,
				  file_hash=excluded.file_hash, deleted=0, updated_at=excluded.updated_at`,
				sb.ID, ss.ID, libraryID, sb.ScanKey, sb.ArchivePath, sb.ArchiveName, sb.ChapterPath, sb.Name, sb.Title, sb.NumberText, sb.NumberSort,
				sb.PageCount, sb.SizeBytes, sb.MediaType, sb.FileMtime, sb.FileHash, bCreated, bUpdated); err != nil {
				return res, err
			}
			if sb.Pages != nil {
				if _, err := tx.Exec(`DELETE FROM book_pages WHERE book_id=?`, sb.ID); err != nil {
					return res, err
				}
				for i, pg := range sb.Pages {
					if _, err := tx.Exec(`INSERT INTO book_pages (book_id,idx,entry_name,file_name,media_type,width,height,size_bytes) VALUES (?,?,?,?,?,?,?,?)`,
						sb.ID, i, pg.EntryName, pg.FileName, pg.MediaType, pg.Width, pg.Height, pg.SizeBytes); err != nil {
						return res, err
					}
				}
			}
		}
	}

	// Soft-delete books that vanished from this scan.
	for id, old := range existingBooks {
		if !seenBooks[id] && !old.deleted {
			if _, err := tx.Exec(`UPDATE books SET deleted=1, updated_at=? WHERE id=?`, now, id); err != nil {
				return res, err
			}
			res.Removed++
			if old.seriesID != "" {
				changedSeries[old.seriesID] = true
			}
		}
	}
	for sid := range changedSeries {
		if seenSeries[sid] {
			if _, err := tx.Exec(`UPDATE series SET updated_at=? WHERE id=?`, now, sid); err != nil {
				return res, err
			}
		}
	}
	// NOTE: series rows with no live books are intentionally kept. They are
	// hidden from listings, and keeping them means read progress survives a
	// temporarily missing archive or folder. Deleting them would cascade into
	// books and erase progress.
	if err := tx.Commit(); err != nil {
		return res, err
	}
	return res, nil
}

// --- readlists ---

func (s *Store) loadReadListBooks(id string) ([]string, error) {
	rows, err := s.db.Query(`SELECT rb.book_id FROM readlist_books rb JOIN books b ON b.id=rb.book_id WHERE rb.readlist_id=? AND b.deleted=0 ORDER BY rb.position`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var x string
		if err := rows.Scan(&x); err != nil {
			return nil, err
		}
		ids = append(ids, x)
	}
	return ids, rows.Err()
}

func (s *Store) ListReadLists() ([]*model.ReadList, error) {
	rows, err := s.db.Query(`SELECT id,name,summary,ordered,created_at,updated_at FROM readlists ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.ReadList
	for rows.Next() {
		var r model.ReadList
		var ord int
		if err := rows.Scan(&r.ID, &r.Name, &r.Summary, &ord, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		r.Ordered = ord != 0
		out = append(out, &r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, r := range out {
		ids, err := s.loadReadListBooks(r.ID)
		if err != nil {
			return nil, err
		}
		r.BookIDs = ids
	}
	return out, nil
}

func (s *Store) GetReadList(id string) (*model.ReadList, error) {
	var r model.ReadList
	var ord int
	err := s.db.QueryRow(`SELECT id,name,summary,ordered,created_at,updated_at FROM readlists WHERE id=?`, id).Scan(&r.ID, &r.Name, &r.Summary, &ord, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.Ordered = ord != 0
	r.BookIDs, err = s.loadReadListBooks(id)
	return &r, err
}

func (s *Store) CreateReadList(name, summary string, ordered bool, bookIDs []string) (*model.ReadList, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("%w: name is required", ErrInvalid)
	}
	now := Now()
	r := &model.ReadList{ID: model.NewID(), Name: name, Summary: summary, Ordered: ordered, CreatedAt: now, UpdatedAt: now}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO readlists (id,name,summary,ordered,created_at,updated_at) VALUES (?,?,?,?,?,?)`, r.ID, r.Name, r.Summary, boolInt(ordered), now, now); err != nil {
		return nil, err
	}
	pos := 0
	for _, bid := range dedupe(bookIDs) {
		var exists int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM books WHERE id=? AND deleted=0`, bid).Scan(&exists); err != nil || exists == 0 {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO readlist_books (readlist_id,book_id,position) VALUES (?,?,?)`, r.ID, bid, pos); err != nil {
			return nil, err
		}
		r.BookIDs = append(r.BookIDs, bid)
		pos++
	}
	return r, tx.Commit()
}

func (s *Store) UpdateReadList(id, name string, summary *string, ordered *bool, bookIDs []string) (*model.ReadList, error) {
	cur, err := s.GetReadList(id)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(name) != "" {
		cur.Name = strings.TrimSpace(name)
	}
	if summary != nil {
		cur.Summary = *summary
	}
	if ordered != nil {
		cur.Ordered = *ordered
	}
	now := Now()
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE readlists SET name=?, summary=?, ordered=?, updated_at=? WHERE id=?`, cur.Name, cur.Summary, boolInt(cur.Ordered), now, id); err != nil {
		return nil, err
	}
	if bookIDs != nil {
		if _, err := tx.Exec(`DELETE FROM readlist_books WHERE readlist_id=?`, id); err != nil {
			return nil, err
		}
		cur.BookIDs = nil
		pos := 0
		for _, bid := range dedupe(bookIDs) {
			var exists int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM books WHERE id=? AND deleted=0`, bid).Scan(&exists); err != nil || exists == 0 {
				continue
			}
			if _, err := tx.Exec(`INSERT INTO readlist_books (readlist_id,book_id,position) VALUES (?,?,?)`, id, bid, pos); err != nil {
				return nil, err
			}
			cur.BookIDs = append(cur.BookIDs, bid)
			pos++
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	cur.UpdatedAt = now
	return cur, nil
}

func (s *Store) DeleteReadList(id string) error {
	res, err := s.db.Exec(`DELETE FROM readlists WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- collections ---

func (s *Store) ListCollections() ([]*model.Collection, error) {
	rows, err := s.db.Query(`SELECT id,name,ordered,created_at,updated_at FROM collections ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.Collection
	for rows.Next() {
		var c model.Collection
		var ord int
		if err := rows.Scan(&c.ID, &c.Name, &ord, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, err
		}
		c.Ordered = ord != 0
		out = append(out, &c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, c := range out {
		ids, err := s.loadCollectionSeries(c.ID)
		if err != nil {
			return nil, err
		}
		c.SeriesIDs = ids
	}
	return out, nil
}

func (s *Store) loadCollectionSeries(id string) ([]string, error) {
	rows, err := s.db.Query(`SELECT series_id FROM collection_series WHERE collection_id=? ORDER BY position`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var x string
		if err := rows.Scan(&x); err != nil {
			return nil, err
		}
		ids = append(ids, x)
	}
	return ids, rows.Err()
}

func (s *Store) GetCollection(id string) (*model.Collection, error) {
	var c model.Collection
	var ord int
	err := s.db.QueryRow(`SELECT id,name,ordered,created_at,updated_at FROM collections WHERE id=?`, id).Scan(&c.ID, &c.Name, &ord, &c.CreatedAt, &c.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	c.Ordered = ord != 0
	c.SeriesIDs, err = s.loadCollectionSeries(id)
	return &c, err
}

func (s *Store) CreateCollection(name string, ordered bool, seriesIDs []string) (*model.Collection, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("%w: name is required", ErrInvalid)
	}
	now := Now()
	c := &model.Collection{ID: model.NewID(), Name: name, Ordered: ordered, CreatedAt: now, UpdatedAt: now}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO collections (id,name,ordered,created_at,updated_at) VALUES (?,?,?,?,?)`, c.ID, c.Name, boolInt(ordered), now, now); err != nil {
		return nil, err
	}
	pos := 0
	for _, sid := range dedupe(seriesIDs) {
		var exists int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM series WHERE id=?`, sid).Scan(&exists); err != nil || exists == 0 {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO collection_series (collection_id,series_id,position) VALUES (?,?,?)`, c.ID, sid, pos); err != nil {
			return nil, err
		}
		c.SeriesIDs = append(c.SeriesIDs, sid)
		pos++
	}
	return c, tx.Commit()
}

func (s *Store) UpdateCollection(id, name string, ordered *bool, seriesIDs []string) (*model.Collection, error) {
	cur, err := s.GetCollection(id)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(name) != "" {
		cur.Name = strings.TrimSpace(name)
	}
	if ordered != nil {
		cur.Ordered = *ordered
	}
	now := Now()
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE collections SET name=?, ordered=?, updated_at=? WHERE id=?`, cur.Name, boolInt(cur.Ordered), now, id); err != nil {
		return nil, err
	}
	if seriesIDs != nil {
		if _, err := tx.Exec(`DELETE FROM collection_series WHERE collection_id=?`, id); err != nil {
			return nil, err
		}
		cur.SeriesIDs = nil
		pos := 0
		for _, sid := range dedupe(seriesIDs) {
			var exists int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM series WHERE id=?`, sid).Scan(&exists); err != nil || exists == 0 {
				continue
			}
			if _, err := tx.Exec(`INSERT INTO collection_series (collection_id,series_id,position) VALUES (?,?,?)`, id, sid, pos); err != nil {
				return nil, err
			}
			cur.SeriesIDs = append(cur.SeriesIDs, sid)
			pos++
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	cur.UpdatedAt = now
	return cur, nil
}

func (s *Store) DeleteCollection(id string) error {
	res, err := s.db.Exec(`DELETE FROM collections WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range in {
		x = strings.TrimSpace(x)
		if x == "" || seen[x] {
			continue
		}
		seen[x] = true
		out = append(out, x)
	}
	return out
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
