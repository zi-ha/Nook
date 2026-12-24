// Package archive provides uniform, read-only access to comic archives (ZIP/CBZ and RAR/CBR).
package archive

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/nwaples/rardecode/v2"
	"golang.org/x/text/encoding/simplifiedchinese"
)

type Entry struct {
	Name string
	Size int64
}

type Archive interface {
	Entries() []Entry
	Open(name string) (io.ReadCloser, error)
	Close() error
}

// Open opens a .zip/.cbz or .rar/.cbr file.
func Open(filePath string) (Archive, error) {
	switch strings.ToLower(path.Ext(filePath)) {
	case ".zip", ".cbz":
		return openZip(filePath)
	case ".rar", ".cbr":
		return openRar(filePath)
	default:
		return nil, fmt.Errorf("unsupported archive type: %s", path.Ext(filePath))
	}
}

type zipArchive struct {
	rc    *zip.ReadCloser
	files map[string]*zip.File
	order []Entry
}

func openZip(filePath string) (Archive, error) {
	rc, err := zip.OpenReader(filePath)
	if err != nil {
		return nil, err
	}
	a := &zipArchive{rc: rc, files: make(map[string]*zip.File, len(rc.File))}
	for _, f := range rc.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := normalizeEntryName(decodeZipName(f))
		if name == "" {
			continue
		}
		// Last entry wins for duplicate names, matching common unzip behaviour.
		a.files[name] = f
		a.order = append(a.order, Entry{Name: name, Size: int64(f.UncompressedSize64)})
	}
	return a, nil
}

// decodeZipName repairs legacy ZIPs whose filenames are GBK/GB18030 encoded.
// Go exposes raw filename bytes when the UTF-8 flag is unset.
func decodeZipName(f *zip.File) string {
	name := f.Name
	if f.NonUTF8 && !utf8.ValidString(name) {
		if decoded, err := simplifiedchinese.GB18030.NewDecoder().String(name); err == nil {
			return decoded
		}
	}
	return name
}

func (a *zipArchive) Entries() []Entry { return a.order }

func (a *zipArchive) Open(name string) (io.ReadCloser, error) {
	f, ok := a.files[name]
	if !ok {
		return nil, fmt.Errorf("entry not found: %s", name)
	}
	return f.Open()
}

func (a *zipArchive) Close() error { return a.rc.Close() }

type rarArchive struct {
	files map[string]*rardecode.File
	order []Entry
}

func openRar(filePath string) (Archive, error) {
	files, err := rardecode.List(filePath)
	if err != nil {
		return nil, err
	}
	a := &rarArchive{files: make(map[string]*rardecode.File, len(files))}
	for _, f := range files {
		if f.IsDir {
			continue
		}
		name := normalizeEntryName(f.Name)
		if name == "" {
			continue
		}
		a.files[name] = f
		a.order = append(a.order, Entry{Name: name, Size: f.UnPackedSize})
	}
	return a, nil
}

func (a *rarArchive) Entries() []Entry { return a.order }

func (a *rarArchive) Open(name string) (io.ReadCloser, error) {
	f, ok := a.files[name]
	if !ok {
		return nil, fmt.Errorf("entry not found: %s", name)
	}
	return f.Open()
}

func (a *rarArchive) Close() error { return nil }

// normalizeEntryName converts an archive member name into a clean, relative,
// slash-separated name. It rejects absolute paths and parent traversal.
func normalizeEntryName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = strings.TrimPrefix(name, "./")
	if name == "" || strings.HasSuffix(name, "/") {
		return ""
	}
	clean := path.Clean(name)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return ""
	}
	if strings.ContainsRune(clean, 0) {
		return ""
	}
	return clean
}

// EntryDir returns the slash-separated directory of an archive member, or ""
// when the member lives at the archive root.
func EntryDir(name string) string {
	d := path.Dir(name)
	if d == "." || d == "/" {
		return ""
	}
	return strings.TrimPrefix(d, "/")
}

// IsIgnoredEntry reports macOS resource forks, hidden files and other junk
// that should never be treated as comic pages.
func IsIgnoredEntry(name string) bool {
	parts := strings.Split(name, "/")
	for _, p := range parts {
		if p == "" {
			continue
		}
		if strings.HasPrefix(p, ".") || strings.HasPrefix(p, "__MACOSX") || strings.EqualFold(p, "__MACOSX") {
			return true
		}
	}
	base := strings.ToLower(parts[len(parts)-1])
	if strings.HasPrefix(base, "._") {
		return true
	}
	switch base {
	case "thumbs.db", "desktop.ini", "icon\r":
		return true
	}
	return false
}

var ErrUnsupportedImage = errors.New("unsupported image type")

// MediaTypeForName maps a page filename to its MIME type.
func MediaTypeForName(name string) (string, bool) {
	switch strings.ToLower(path.Ext(name)) {
	case ".jpg", ".jpeg", ".jfif":
		return "image/jpeg", true
	case ".png":
		return "image/png", true
	case ".webp":
		return "image/webp", true
	case ".gif":
		return "image/gif", true
	case ".bmp":
		return "image/bmp", true
	case ".avif":
		return "image/avif", true
	case ".jxl":
		return "image/jxl", true
	case ".tif", ".tiff":
		return "image/tiff", true
	case ".heic", ".heif":
		return "image/heic", true
	default:
		return "", false
	}
}
