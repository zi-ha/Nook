package model

// API-facing and persistence-facing domain types.

type User struct {
	ID           string   `json:"id"`
	Email        string   `json:"email"`
	PasswordHash string   `json:"-"`
	Roles        []string `json:"roles"`
	CreatedAt    string   `json:"createdDate"`
	UpdatedAt    string   `json:"lastModifiedDate"`
}

func (u *User) IsAdmin() bool {
	for _, r := range u.Roles {
		if r == "ADMIN" {
			return true
		}
	}
	return false
}

type Library struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Root       string `json:"root"`
	CreatedAt  string `json:"createdDate"`
	UpdatedAt  string `json:"lastModifiedDate"`
	LastScanAt string `json:"-"`
}

type Author struct {
	Name string `json:"name"`
	Role string `json:"role"`
}

type Series struct {
	ID               string
	LibraryID        string
	PathKey          string
	Name             string
	TitleSort        string
	Summary          string
	Publisher        string
	Status           string
	Language         string
	ReadingDirection string
	Genres           []string
	Tags             []string
	AgeRating        *int
	Locks            map[string]bool
	FileMtime        int64
	CreatedAt        string
	UpdatedAt        string
}

// SeriesView adds the per-user progress counters Komga computes for a series.
type SeriesView struct {
	Series
	BooksCount           int
	BooksReadCount       int
	BooksInProgressCount int
	BooksUnreadCount     int
}

type Book struct {
	ID          string
	SeriesID    string
	LibraryID   string
	ScanKey     string
	ArchivePath string // relative to library root, slash separated
	ArchiveName string // basename incl. extension
	ChapterPath string // directory inside the archive; empty for root / whole archive
	Name        string
	Title       string
	NumberText  string
	NumberSort  float64
	PageCount   int
	SizeBytes   int64
	MediaType   string
	FileMtime   int64
	FileHash    string
	Summary     string
	Publisher   string
	Language    string
	ReleaseDate string
	Tags        []string
	Authors     []Author
	AgeRating   *int
	Locks       map[string]bool
	Chapters    []Chapter // navigation chapters derived from folders inside the archive
	Deleted     bool
	CreatedAt   string
	UpdatedAt   string
	SeriesTitle string
}

// Chapter describes a navigable section of a book derived from the archive's
// internal folder layout. The archive stays a single book; chapters only split
// its page range so readers can jump inside a volume.
type Chapter struct {
	Index     int    `json:"index"`
	Title     string `json:"title"`
	Path      string `json:"path"`
	StartPage int    `json:"startPage"` // 1-based inclusive
	PageCount int    `json:"pageCount"`
}

type Page struct {
	Index     int
	EntryName string // full path inside the archive
	FileName  string
	MediaType string
	Width     int
	Height    int
	SizeBytes int64
}

type Progress struct {
	UserID     string
	BookID     string
	Page       int
	Completed  bool
	ReadDate   string
	CreatedAt  string
	UpdatedAt  string
	DeviceID   string
	DeviceName string
}

type ReadList struct {
	ID        string
	Name      string
	Summary   string
	Ordered   bool
	CreatedAt string
	UpdatedAt string
	BookIDs   []string
}

type Collection struct {
	ID        string
	Name      string
	Ordered   bool
	CreatedAt string
	UpdatedAt string
	SeriesIDs []string
}

// Scan candidates produced by the scanner and persisted by the store.

type ScannedPage struct {
	EntryName string
	FileName  string
	MediaType string
	Width     int
	Height    int
	SizeBytes int64
}

type ScannedBook struct {
	ID          string
	ScanKey     string
	ArchivePath string
	ArchiveName string
	ChapterPath string
	Name        string
	Title       string
	NumberText  string
	NumberSort  float64
	PageCount   int
	SizeBytes   int64
	MediaType   string
	FileMtime   int64
	FileHash    string
	Summary     string
	Publisher   string
	Language    string
	ReleaseDate string
	Tags        []string
	Authors     []Author
	AgeRating   *int
	MangaDir    string        // reading direction hint from ComicInfo
	Pages       []ScannedPage // nil means "unchanged, keep existing pages"
	Chapters    []Chapter     // nil means "unchanged, keep existing chapters"
	Multi       bool          // chapter came from a multi-chapter archive
	ArchiveRel  string
	ChapterIdx  int
}

type ScannedSeries struct {
	ID        string
	PathKey   string
	Name      string
	Summary   string
	Publisher string
	Status    string
	Language  string
	FileMtime int64
	Books     []ScannedBook
}

type ScanResult struct {
	Series      int      `json:"series"`
	Books       int      `json:"books"`
	NewBooks    int      `json:"newBooks"`
	Removed     int      `json:"removedBooks"`
	NewSeries   int      `json:"newSeries"`
	Warnings    []string `json:"warnings,omitempty"`
	DurationSec float64  `json:"durationSeconds"`
}

type ScanState struct {
	ID          string
	ScanKey     string
	ArchivePath string
	ChapterPath string
	Name        string
	Title       string
	NumberText  string
	NumberSort  float64
	PageCount   int
	SizeBytes   int64
	MediaType   string
	FileMtime   int64
	FileHash    string
	SeriesID    string
}
