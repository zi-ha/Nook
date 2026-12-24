// Package store implements SQLite persistence for Nook.
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"nook/internal/model"
)

var (
	ErrNotFound           = errors.New("not found")
	ErrConflict           = errors.New("already exists")
	ErrInvalid            = errors.New("invalid input")
	ErrAlreadyInitialized = errors.New("already initialized")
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
  genres TEXT NOT NULL DEFAULT '[]',
  tags TEXT NOT NULL DEFAULT '[]',
  age_rating INTEGER,
  metadata_locks TEXT NOT NULL DEFAULT '{}',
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
  summary TEXT NOT NULL DEFAULT '',
  publisher TEXT NOT NULL DEFAULT '',
  language TEXT NOT NULL DEFAULT '',
  release_date TEXT NOT NULL DEFAULT '',
  tags TEXT NOT NULL DEFAULT '[]',
  authors TEXT NOT NULL DEFAULT '[]',
  age_rating INTEGER,
  metadata_locks TEXT NOT NULL DEFAULT '{}',
  chapters TEXT NOT NULL DEFAULT '[]',
  deleted INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(library_id, scan_key)
);
CREATE INDEX IF NOT EXISTS idx_books_series ON books(series_id);
CREATE INDEX IF NOT EXISTS idx_books_library ON books(library_id);
CREATE INDEX IF NOT EXISTS idx_books_archive ON books(library_id, archive_path);
CREATE INDEX IF NOT EXISTS idx_books_series_live ON books(series_id, deleted);
CREATE INDEX IF NOT EXISTS idx_books_library_live ON books(library_id, deleted);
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
CREATE INDEX IF NOT EXISTS idx_progress_book ON read_progress(book_id);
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
	// Incremental migrations for databases created before metadata support.
	columns := []struct{ table, name, ddl string }{
		{"series", "genres", "TEXT NOT NULL DEFAULT '[]'"},
		{"series", "tags", "TEXT NOT NULL DEFAULT '[]'"},
		{"series", "age_rating", "INTEGER"},
		{"series", "metadata_locks", "TEXT NOT NULL DEFAULT '{}'"},
		{"books", "summary", "TEXT NOT NULL DEFAULT ''"},
		{"books", "publisher", "TEXT NOT NULL DEFAULT ''"},
		{"books", "language", "TEXT NOT NULL DEFAULT ''"},
		{"books", "release_date", "TEXT NOT NULL DEFAULT ''"},
		{"books", "tags", "TEXT NOT NULL DEFAULT '[]'"},
		{"books", "authors", "TEXT NOT NULL DEFAULT '[]'"},
		{"books", "age_rating", "INTEGER"},
		{"books", "metadata_locks", "TEXT NOT NULL DEFAULT '{}'"},
		{"books", "chapters", "TEXT NOT NULL DEFAULT '[]'"},
	}
	for _, c := range columns {
		exists, err := s.hasColumn(c.table, c.name)
		if err != nil {
			return fmt.Errorf("migrate %s.%s: %w", c.table, c.name, err)
		}
		if !exists {
			if _, err := s.db.Exec("ALTER TABLE " + c.table + " ADD COLUMN " + c.name + " " + c.ddl); err != nil {
				return fmt.Errorf("migrate %s.%s: %w", c.table, c.name, err)
			}
		}
	}
	return nil
}

func (s *Store) hasColumn(table, column string) (bool, error) {
	rows, err := s.db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull int
		var dflt any
		var pk int
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			return false, err
		}
		if strings.EqualFold(name, column) {
			return true, nil
		}
	}
	return false, rows.Err()
}

func encodeStrings(v []string) string {
	if len(v) == 0 {
		return "[]"
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func decodeStrings(s string) []string {
	var out []string
	if strings.TrimSpace(s) == "" || json.Unmarshal([]byte(s), &out) != nil {
		return []string{}
	}
	if out == nil {
		return []string{}
	}
	return out
}

func encodeAuthors(v []model.Author) string {
	if len(v) == 0 {
		return "[]"
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func decodeAuthors(s string) []model.Author {
	var out []model.Author
	if strings.TrimSpace(s) == "" || json.Unmarshal([]byte(s), &out) != nil {
		return []model.Author{}
	}
	if out == nil {
		return []model.Author{}
	}
	return out
}

func nonNilChapters(v []model.Chapter) []model.Chapter {
	if v == nil {
		return []model.Chapter{}
	}
	return v
}

func encodeChapters(v []model.Chapter) string {
	if len(v) == 0 {
		return "[]"
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func decodeChapters(s string) []model.Chapter {
	var out []model.Chapter
	if strings.TrimSpace(s) == "" || json.Unmarshal([]byte(s), &out) != nil {
		return []model.Chapter{}
	}
	if out == nil {
		return []model.Chapter{}
	}
	return out
}

func encodeLocks(v map[string]bool) string {
	if len(v) == 0 {
		return "{}"
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func decodeLocks(s string) map[string]bool {
	out := map[string]bool{}
	if strings.TrimSpace(s) == "" || json.Unmarshal([]byte(s), &out) != nil || out == nil {
		return map[string]bool{}
	}
	return out
}

func intPtrArg(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

func intPtrFromNull(n sql.NullInt64) *int {
	if !n.Valid {
		return nil
	}
	v := int(n.Int64)
	return &v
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

// CreateInitialAdmin creates the first administrator account, but only while
// the users table is empty. The check and insert share one transaction so the
// first-run setup endpoint cannot be used to create extra accounts or race
// itself into two "initial" admins.
func (s *Store) CreateInitialAdmin(email, passwordHash string) (*model.User, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || !strings.Contains(email, "@") {
		return nil, fmt.Errorf("%w: invalid email", ErrInvalid)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
		return nil, err
	}
	if n > 0 {
		return nil, ErrAlreadyInitialized
	}
	now := Now()
	u := &model.User{ID: model.NewID(), Email: email, PasswordHash: passwordHash, Roles: []string{"ADMIN"}, CreatedAt: now, UpdatedAt: now}
	if _, err := tx.Exec(`INSERT INTO users (id,email,password_hash,roles,created_at,updated_at) VALUES (?,?,?,?,?,?)`,
		u.ID, u.Email, u.PasswordHash, joinRoles(u.Roles), u.CreatedAt, u.UpdatedAt); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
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

const seriesCols = `id, library_id, path_key, name, title_sort, summary, publisher, status, language, reading_direction, genres, tags, age_rating, metadata_locks, file_mtime, created_at, updated_at`

func scanSeries(sc interface{ Scan(...any) error }) (*model.Series, error) {
	var x model.Series
	var genres, tags, locks string
	var age sql.NullInt64
	if err := sc.Scan(&x.ID, &x.LibraryID, &x.PathKey, &x.Name, &x.TitleSort, &x.Summary, &x.Publisher, &x.Status, &x.Language, &x.ReadingDirection,
		&genres, &tags, &age, &locks, &x.FileMtime, &x.CreatedAt, &x.UpdatedAt); err != nil {
		return nil, err
	}
	x.Genres = decodeStrings(genres)
	x.Tags = decodeStrings(tags)
	x.AgeRating = intPtrFromNull(age)
	x.Locks = decodeLocks(locks)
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
	b.summary, b.publisher, b.language, b.release_date, b.tags, b.authors, b.age_rating, b.metadata_locks, b.chapters,
	b.deleted, b.created_at, b.updated_at, COALESCE(s.name,'')`

func scanBook(sc interface{ Scan(...any) error }) (*model.Book, error) {
	var b model.Book
	var tags, authors, locks, chapters string
	var age sql.NullInt64
	var deleted int
	if err := sc.Scan(&b.ID, &b.SeriesID, &b.LibraryID, &b.ScanKey, &b.ArchivePath, &b.ArchiveName, &b.ChapterPath,
		&b.Name, &b.Title, &b.NumberText, &b.NumberSort, &b.PageCount, &b.SizeBytes, &b.MediaType, &b.FileMtime, &b.FileHash,
		&b.Summary, &b.Publisher, &b.Language, &b.ReleaseDate, &tags, &authors, &age, &locks, &chapters,
		&deleted, &b.CreatedAt, &b.UpdatedAt, &b.SeriesTitle); err != nil {
		return nil, err
	}
	b.Tags = decodeStrings(tags)
	b.Authors = decodeAuthors(authors)
	b.Chapters = decodeChapters(chapters)
	b.AgeRating = intPtrFromNull(age)
	b.Locks = decodeLocks(locks)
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

// GetBookPage returns a single page by zero-based index without loading every
// page row of the book. Used by page streaming/thumbnail requests.
func (s *Store) GetBookPage(bookID string, idx int) (*model.Page, error) {
	var p model.Page
	p.Index = idx
	err := s.db.QueryRow(`SELECT entry_name, file_name, media_type, width, height, size_bytes FROM book_pages WHERE book_id=? AND idx=?`, bookID, idx).
		Scan(&p.EntryName, &p.FileName, &p.MediaType, &p.Width, &p.Height, &p.SizeBytes)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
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

// ListProgressBySeries returns read progress for one user restricted to the
// books of one series, avoiding loading progress for the whole library when
// the UI opens a single series.
func (s *Store) ListProgressBySeries(userID, seriesID string) (map[string]*model.Progress, error) {
	rows, err := s.db.Query(`SELECT p.user_id, p.book_id, p.page, p.completed, p.read_date, p.created_at, p.updated_at, p.device_id, p.device_name
		FROM read_progress p JOIN books b ON b.id=p.book_id WHERE p.user_id=? AND b.series_id=?`, userID, seriesID)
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
// restored if the file returns. Locked metadata fields are never overwritten.
func (s *Store) ApplyScan(libraryID string, scanned []model.ScannedSeries, warnings []string) (model.ScanResult, error) {
	res := model.ScanResult{Warnings: warnings}
	now := Now()
	tx, err := s.db.Begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()

	// Obsolete virtual chapter rows from the old sub-folder splitting model are
	// replaced by one book per archive; remove them (and their page rows) so
	// nothing stale can resurface in Komga clients.
	if _, err := tx.Exec(`DELETE FROM books WHERE library_id=? AND chapter_path<>''`, libraryID); err != nil {
		return res, err
	}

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

	existingBooks := map[string]*model.Book{}
	rows, err = tx.Query(`SELECT `+bookCols+` FROM books b JOIN series s ON s.id=b.series_id WHERE b.library_id=?`, libraryID)
	if err != nil {
		return res, err
	}
	for rows.Next() {
		b, err := scanBook(rows)
		if err != nil {
			rows.Close()
			return res, err
		}
		existingBooks[b.ID] = b
	}
	rows.Close()

	seenSeries := map[string]bool{}
	seenBooks := map[string]bool{}
	changedSeries := map[string]bool{}

	for _, ss := range scanned {
		seenSeries[ss.ID] = true
		res.Series++
		prevS, existed := existingSeries[ss.ID]
		var first model.ScannedBook
		if len(ss.Books) > 0 {
			first = ss.Books[0]
		}
		target := mergeSeriesScan(prevS, ss, &first)
		target.ID = ss.ID
		target.LibraryID = libraryID
		target.PathKey = ss.PathKey
		if maxMtime(ss.Books) > target.FileMtime {
			target.FileMtime = maxMtime(ss.Books)
		}
		createdAt, updatedAt := now, now
		seriesChanged := !existed
		if existed {
			createdAt = prevS.CreatedAt
			updatedAt = prevS.UpdatedAt
			if seriesDiff(prevS, target) {
				seriesChanged = true
			}
		} else {
			res.NewSeries++
		}
		for _, sb := range ss.Books {
			res.Books++
			seenBooks[sb.ID] = true
			old, had := existingBooks[sb.ID]
			if !had {
				res.NewBooks++
				seriesChanged = true
				continue
			}
			merged := mergeBookScan(old, sb)
			if old.Deleted || bookDiff(old, merged) || old.SeriesID != ss.ID {
				seriesChanged = true
			}
		}
		if seriesChanged {
			if existed {
				updatedAt = now
			}
			changedSeries[ss.ID] = true
		}
		if _, err := tx.Exec(`INSERT INTO series (id,library_id,path_key,name,title_sort,summary,publisher,status,language,reading_direction,genres,tags,age_rating,metadata_locks,file_mtime,created_at,updated_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(id) DO UPDATE SET library_id=excluded.library_id, path_key=excluded.path_key, name=excluded.name,
			  title_sort=excluded.title_sort, summary=excluded.summary, publisher=excluded.publisher, status=excluded.status,
			  language=excluded.language, reading_direction=excluded.reading_direction, genres=excluded.genres, tags=excluded.tags,
			  age_rating=excluded.age_rating, metadata_locks=excluded.metadata_locks, file_mtime=excluded.file_mtime, updated_at=excluded.updated_at`,
			target.ID, libraryID, ss.PathKey, target.Name, target.TitleSort, target.Summary, target.Publisher, target.Status, target.Language,
			target.ReadingDirection, encodeStrings(target.Genres), encodeStrings(target.Tags), intPtrArg(target.AgeRating), encodeLocks(target.Locks),
			target.FileMtime, createdAt, updatedAt); err != nil {
			return res, err
		}

		for _, sb := range ss.Books {
			prevB := existingBooks[sb.ID]
			merged := mergeBookScan(prevB, sb)
			merged.ID = sb.ID
			merged.SeriesID = ss.ID
			merged.LibraryID = libraryID
			bCreated, bUpdated := now, now
			if prevB != nil {
				bCreated, bUpdated = prevB.CreatedAt, prevB.UpdatedAt
				if bookDiff(prevB, merged) || prevB.Deleted || prevB.SeriesID != ss.ID {
					bUpdated = now
				}
			}
			if err := upsertBook(tx, merged, bCreated, bUpdated); err != nil {
				return res, err
			}
			if sb.Pages != nil {
				if err := replaceBookPages(tx, sb.ID, sb.Pages); err != nil {
					return res, err
				}
			}
		}
	}

	// Soft-delete books that vanished from this scan.
	for id, old := range existingBooks {
		if !seenBooks[id] && !old.Deleted {
			if _, err := tx.Exec(`UPDATE books SET deleted=1, updated_at=? WHERE id=?`, now, id); err != nil {
				return res, err
			}
			res.Removed++
			if old.SeriesID != "" {
				changedSeries[old.SeriesID] = true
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
	// NOTE: series rows with no live books are intentionally kept until the
	// user runs "empty trash": they stay hidden while preserving progress if
	// an archive reappears.
	if err := tx.Commit(); err != nil {
		return res, err
	}
	return res, nil
}

func maxMtime(books []model.ScannedBook) int64 {
	var m int64
	for _, b := range books {
		if b.FileMtime > m {
			m = b.FileMtime
		}
	}
	return m
}

func nonNilStrings(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func nonNilAuthors(v []model.Author) []model.Author {
	if v == nil {
		return []model.Author{}
	}
	return v
}

func equalIntPtr(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// mergeBookScan merges scanner-derived values into an existing row while
// preserving fields the user has locked.
func mergeBookScan(prev *model.Book, sb model.ScannedBook) *model.Book {
	if prev == nil {
		return &model.Book{
			ID: sb.ID, ScanKey: sb.ScanKey, ArchivePath: sb.ArchivePath, ArchiveName: sb.ArchiveName, ChapterPath: sb.ChapterPath,
			Name: sb.Name, Title: sb.Title, NumberText: sb.NumberText, NumberSort: sb.NumberSort,
			PageCount: sb.PageCount, SizeBytes: sb.SizeBytes, MediaType: sb.MediaType, FileMtime: sb.FileMtime, FileHash: sb.FileHash,
			Summary: sb.Summary, Publisher: sb.Publisher, Language: sb.Language, ReleaseDate: sb.ReleaseDate,
			Tags: nonNilStrings(sb.Tags), Authors: nonNilAuthors(sb.Authors), AgeRating: sb.AgeRating, Locks: map[string]bool{},
			Chapters: nonNilChapters(sb.Chapters),
		}
	}
	out := *prev
	out.ScanKey = sb.ScanKey
	out.ArchivePath = sb.ArchivePath
	out.ArchiveName = sb.ArchiveName
	out.ChapterPath = sb.ChapterPath
	out.PageCount = sb.PageCount
	out.SizeBytes = sb.SizeBytes
	out.MediaType = sb.MediaType
	out.FileMtime = sb.FileMtime
	out.FileHash = sb.FileHash
	out.Chapters = nonNilChapters(sb.Chapters)
	out.Deleted = false
	locks := prev.Locks
	if locks == nil {
		locks = map[string]bool{}
	}
	out.Locks = locks
	if !locks["title"] {
		out.Name = sb.Name
		out.Title = sb.Title
	}
	if !locks["number"] {
		out.NumberText = sb.NumberText
	}
	if !locks["numberSort"] {
		out.NumberSort = sb.NumberSort
	}
	if !locks["summary"] {
		out.Summary = sb.Summary
	}
	if !locks["publisher"] {
		out.Publisher = sb.Publisher
	}
	if !locks["language"] {
		out.Language = sb.Language
	}
	if !locks["releaseDate"] {
		out.ReleaseDate = sb.ReleaseDate
	}
	if !locks["tags"] {
		out.Tags = nonNilStrings(sb.Tags)
	}
	if !locks["authors"] {
		out.Authors = nonNilAuthors(sb.Authors)
	}
	if !locks["ageRating"] {
		out.AgeRating = sb.AgeRating
	}
	return &out
}

// mergeSeriesScan fills series metadata from the first chapter while respecting locks.
func mergeSeriesScan(prev *model.Series, ss model.ScannedSeries, first *model.ScannedBook) *model.Series {
	var out *model.Series
	if prev == nil {
		out = &model.Series{
			Status: "ONGOING", ReadingDirection: "LEFT_TO_RIGHT",
			Genres: []string{}, Tags: []string{}, Locks: map[string]bool{},
		}
		if ss.Status != "" {
			out.Status = ss.Status
		}
	}
	if prev != nil {
		cp := *prev
		out = &cp
		if out.Locks == nil {
			out.Locks = map[string]bool{}
		}
		if out.Status == "" {
			out.Status = "ONGOING"
		}
		if out.ReadingDirection == "" {
			out.ReadingDirection = "LEFT_TO_RIGHT"
		}
	}
	locks := out.Locks
	if !locks["title"] {
		if prev == nil || ss.Name != "" {
			out.Name = ss.Name
		}
	}
	if !locks["titleSort"] {
		out.TitleSort = strings.ToLower(strings.TrimSpace(out.Name))
	}
	if !locks["summary"] && out.Summary == "" {
		out.Summary = first.Summary
	}
	if !locks["publisher"] && out.Publisher == "" {
		out.Publisher = first.Publisher
	}
	if !locks["language"] && out.Language == "" {
		out.Language = first.Language
	}
	if !locks["readingDirection"] && first.MangaDir != "" {
		switch strings.ToUpper(first.MangaDir) {
		case "RIGHT_TO_LEFT":
			out.ReadingDirection = "RIGHT_TO_LEFT"
		case "LEFT_TO_RIGHT":
			out.ReadingDirection = "LEFT_TO_RIGHT"
		case "WEBTOON", "VERTICAL":
			out.ReadingDirection = "WEBTOON"
		}
	}
	out.Genres = nonNilStrings(out.Genres)
	out.Tags = nonNilStrings(out.Tags)
	out.Locks = locks
	return out
}

func seriesDiff(a, b *model.Series) bool {
	return a.Name != b.Name || a.TitleSort != b.TitleSort || a.Summary != b.Summary || a.Publisher != b.Publisher ||
		a.Status != b.Status || a.Language != b.Language || a.ReadingDirection != b.ReadingDirection ||
		a.FileMtime != b.FileMtime || !reflect.DeepEqual(a.Genres, b.Genres) || !reflect.DeepEqual(a.Tags, b.Tags) ||
		!equalIntPtr(a.AgeRating, b.AgeRating)
}

func bookDiff(a, b *model.Book) bool {
	return a.Name != b.Name || a.Title != b.Title || a.NumberText != b.NumberText || a.NumberSort != b.NumberSort ||
		a.PageCount != b.PageCount || a.SizeBytes != b.SizeBytes || a.MediaType != b.MediaType || a.FileMtime != b.FileMtime ||
		a.FileHash != b.FileHash || a.ArchivePath != b.ArchivePath || a.ArchiveName != b.ArchiveName || a.ChapterPath != b.ChapterPath ||
		a.Summary != b.Summary || a.Publisher != b.Publisher || a.Language != b.Language || a.ReleaseDate != b.ReleaseDate ||
		!reflect.DeepEqual(nonNilStrings(a.Tags), nonNilStrings(b.Tags)) || !reflect.DeepEqual(nonNilAuthors(a.Authors), nonNilAuthors(b.Authors)) ||
		!equalIntPtr(a.AgeRating, b.AgeRating) || !reflect.DeepEqual(nonNilChapters(a.Chapters), nonNilChapters(b.Chapters))
}

func upsertBook(tx *sql.Tx, b *model.Book, createdAt, updatedAt string) error {
	_, err := tx.Exec(`INSERT INTO books (id,series_id,library_id,scan_key,archive_path,archive_name,chapter_path,name,title,number_text,number_sort,page_count,size_bytes,media_type,file_mtime,file_hash,summary,publisher,language,release_date,tags,authors,age_rating,metadata_locks,chapters,deleted,created_at,updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,0,?,?)
		ON CONFLICT(id) DO UPDATE SET series_id=excluded.series_id, scan_key=excluded.scan_key, archive_path=excluded.archive_path,
		  archive_name=excluded.archive_name, chapter_path=excluded.chapter_path, name=excluded.name, title=excluded.title,
		  number_text=excluded.number_text, number_sort=excluded.number_sort, page_count=excluded.page_count,
		  size_bytes=excluded.size_bytes, media_type=excluded.media_type, file_mtime=excluded.file_mtime, file_hash=excluded.file_hash,
		  summary=excluded.summary, publisher=excluded.publisher, language=excluded.language, release_date=excluded.release_date,
		  tags=excluded.tags, authors=excluded.authors, age_rating=excluded.age_rating, metadata_locks=excluded.metadata_locks,
		  chapters=excluded.chapters, deleted=0, updated_at=excluded.updated_at`,
		b.ID, b.SeriesID, b.LibraryID, b.ScanKey, b.ArchivePath, b.ArchiveName, b.ChapterPath, b.Name, b.Title, b.NumberText, b.NumberSort,
		b.PageCount, b.SizeBytes, b.MediaType, b.FileMtime, b.FileHash, b.Summary, b.Publisher, b.Language, b.ReleaseDate,
		encodeStrings(nonNilStrings(b.Tags)), encodeAuthors(nonNilAuthors(b.Authors)), intPtrArg(b.AgeRating), encodeLocks(b.Locks), encodeChapters(nonNilChapters(b.Chapters)),
		createdAt, updatedAt)
	return err
}

func replaceBookPages(tx *sql.Tx, bookID string, pages []model.ScannedPage) error {
	if _, err := tx.Exec(`DELETE FROM book_pages WHERE book_id=?`, bookID); err != nil {
		return err
	}
	for i, pg := range pages {
		if _, err := tx.Exec(`INSERT INTO book_pages (book_id,idx,entry_name,file_name,media_type,width,height,size_bytes) VALUES (?,?,?,?,?,?,?,?)`,
			bookID, i, pg.EntryName, pg.FileName, pg.MediaType, pg.Width, pg.Height, pg.SizeBytes); err != nil {
			return err
		}
	}
	return nil
}

// SaveSeriesMetadata persists user-edited series metadata and its lock flags.
func (s *Store) SaveSeriesMetadata(x *model.Series) error {
	now := Now()
	res, err := s.db.Exec(`UPDATE series SET name=?, title_sort=?, summary=?, publisher=?, status=?, language=?, reading_direction=?,
		genres=?, tags=?, age_rating=?, metadata_locks=?, updated_at=? WHERE id=?`,
		x.Name, x.TitleSort, x.Summary, x.Publisher, x.Status, x.Language, x.ReadingDirection,
		encodeStrings(nonNilStrings(x.Genres)), encodeStrings(nonNilStrings(x.Tags)), intPtrArg(x.AgeRating), encodeLocks(x.Locks), now, x.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	x.UpdatedAt = now
	return nil
}

// SaveBookMetadata persists user-edited book metadata and its lock flags.
func (s *Store) SaveBookMetadata(b *model.Book) error {
	now := Now()
	res, err := s.db.Exec(`UPDATE books SET name=?, title=?, number_text=?, number_sort=?, summary=?, publisher=?, language=?,
		release_date=?, tags=?, authors=?, age_rating=?, metadata_locks=?, updated_at=? WHERE id=?`,
		b.Name, b.Title, b.NumberText, b.NumberSort, b.Summary, b.Publisher, b.Language, b.ReleaseDate,
		encodeStrings(nonNilStrings(b.Tags)), encodeAuthors(nonNilAuthors(b.Authors)), intPtrArg(b.AgeRating), encodeLocks(b.Locks), now, b.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	_, _ = s.db.Exec(`UPDATE series SET updated_at=? WHERE id=(SELECT series_id FROM books WHERE id=?)`, now, b.ID)
	b.UpdatedAt = now
	return nil
}

// SaveBookAnalysis replaces the rows and pages produced from one archive while
// preserving locked metadata fields. Chapters that disappeared from the archive
// are soft-deleted.
func (s *Store) SaveBookAnalysis(libraryID, seriesID, archivePath string, analyzed []model.ScannedBook) error {
	now := Now()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM books WHERE library_id=? AND archive_path=? AND chapter_path<>''`, libraryID, archivePath); err != nil {
		return err
	}
	existing := map[string]*model.Book{}
	rows, err := tx.Query(`SELECT `+bookCols+` FROM books b JOIN series s ON s.id=b.series_id WHERE b.library_id=? AND b.archive_path=?`, libraryID, archivePath)
	if err != nil {
		return err
	}
	for rows.Next() {
		b, err := scanBook(rows)
		if err != nil {
			rows.Close()
			return err
		}
		existing[b.ID] = b
	}
	rows.Close()
	seen := map[string]bool{}
	for _, sb := range analyzed {
		seen[sb.ID] = true
		prev := existing[sb.ID]
		merged := mergeBookScan(prev, sb)
		merged.ID = sb.ID
		merged.SeriesID = seriesID
		merged.LibraryID = libraryID
		createdAt, updatedAt := now, now
		if prev != nil {
			createdAt = prev.CreatedAt
			if !bookDiff(prev, merged) && !prev.Deleted {
				updatedAt = prev.UpdatedAt
			}
		}
		if err := upsertBook(tx, merged, createdAt, updatedAt); err != nil {
			return err
		}
		if sb.Pages != nil {
			if err := replaceBookPages(tx, sb.ID, sb.Pages); err != nil {
				return err
			}
		}
	}
	for id, old := range existing {
		if !seen[id] && !old.Deleted {
			if _, err := tx.Exec(`UPDATE books SET deleted=1, updated_at=? WHERE id=?`, now, id); err != nil {
				return err
			}
		}
	}
	if seriesID != "" {
		if _, err := tx.Exec(`UPDATE series SET updated_at=? WHERE id=?`, now, seriesID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// EmptyTrash permanently removes soft-deleted books and series without books.
func (s *Store) EmptyTrash(libraryID string) (books, series int64, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()
	var res sql.Result
	if libraryID != "" {
		res, err = tx.Exec(`DELETE FROM books WHERE deleted=1 AND library_id=?`, libraryID)
	} else {
		res, err = tx.Exec(`DELETE FROM books WHERE deleted=1`)
	}
	if err != nil {
		return 0, 0, err
	}
	books, _ = res.RowsAffected()
	if libraryID != "" {
		res, err = tx.Exec(`DELETE FROM series WHERE library_id=? AND id NOT IN (SELECT DISTINCT series_id FROM books)`, libraryID)
	} else {
		res, err = tx.Exec(`DELETE FROM series WHERE id NOT IN (SELECT DISTINCT series_id FROM books)`)
	}
	if err != nil {
		return 0, 0, err
	}
	series, _ = res.RowsAffected()
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	return books, series, nil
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
