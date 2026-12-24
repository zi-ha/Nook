// Package comicinfo parses ComicInfo.xml metadata embedded in comic archives.
package comicinfo

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strings"

	"nook/internal/model"
)

// Info is the subset of the ComicInfo.xml schema that matters for a library.
type Info struct {
	Title       string
	Series      string
	Number      string
	Summary     string
	Publisher   string
	LanguageISO string
	ReleaseDate string
	Genres      []string
	Tags        []string
	Authors     []model.Author
	Manga       string // raw <Manga> value, e.g. YesAndRightToLeft / Yes / No
	Year        int
	Month       int
	Day         int
}

type xmlInfo struct {
	XMLName     xml.Name `xml:"ComicInfo"`
	Title       string   `xml:"Title"`
	Series      string   `xml:"Series"`
	Number      string   `xml:"Number"`
	Summary     string   `xml:"Summary"`
	Publisher   string   `xml:"Publisher"`
	LanguageISO string   `xml:"LanguageISO"`
	Genre       string   `xml:"Genre"`
	Tags        string   `xml:"Tags"`
	Year        int      `xml:"Year"`
	Month       int      `xml:"Month"`
	Day         int      `xml:"Day"`
	Manga       string   `xml:"Manga"`
	Writer      string   `xml:"Writer"`
	Penciller   string   `xml:"Penciller"`
	Inker       string   `xml:"Inker"`
	Colorist    string   `xml:"Colorist"`
	Letterer    string   `xml:"Letterer"`
	CoverArtist string   `xml:"CoverArtist"`
	Editor      string   `xml:"Editor"`
	Translator  string   `xml:"Translator"`
}

// Parse decodes a ComicInfo.xml document.
func Parse(r io.Reader) (*Info, error) {
	raw, err := io.ReadAll(io.LimitReader(r, 2<<20))
	if err != nil {
		return nil, err
	}
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil, fmt.Errorf("empty ComicInfo.xml")
	}
	var xi xmlInfo
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.Strict = false
	if err := dec.Decode(&xi); err != nil {
		return nil, err
	}
	info := &Info{
		Title:       strings.TrimSpace(xi.Title),
		Series:      strings.TrimSpace(xi.Series),
		Number:      strings.TrimSpace(xi.Number),
		Summary:     strings.TrimSpace(xi.Summary),
		Publisher:   strings.TrimSpace(xi.Publisher),
		LanguageISO: strings.TrimSpace(xi.LanguageISO),
		Genres:      splitList(xi.Genre),
		Tags:        splitList(xi.Tags),
		Manga:       strings.TrimSpace(xi.Manga),
		Year:        xi.Year,
		Month:       xi.Month,
		Day:         xi.Day,
	}
	addAuthors := func(value, role string) {
		for _, name := range splitList(value) {
			info.Authors = appendUniqueAuthor(info.Authors, model.Author{Name: name, Role: role})
		}
	}
	addAuthors(xi.Writer, "writer")
	addAuthors(xi.Penciller, "penciller")
	addAuthors(xi.Inker, "inker")
	addAuthors(xi.Colorist, "colorist")
	addAuthors(xi.Letterer, "letterer")
	addAuthors(xi.CoverArtist, "cover")
	addAuthors(xi.Editor, "editor")
	addAuthors(xi.Translator, "translator")
	if xi.Year > 0 {
		m, d := xi.Month, xi.Day
		if m < 1 || m > 12 {
			m = 1
		}
		if d < 1 || d > 31 {
			d = 1
		}
		info.ReleaseDate = fmt.Sprintf("%04d-%02d-%02d", xi.Year, m, d)
	}
	return info, nil
}

func splitList(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" || seen[strings.ToLower(part)] {
			continue
		}
		seen[strings.ToLower(part)] = true
		out = append(out, part)
	}
	return out
}

func appendUniqueAuthor(list []model.Author, a model.Author) []model.Author {
	if a.Name == "" {
		return list
	}
	for _, x := range list {
		if strings.EqualFold(x.Name, a.Name) && strings.EqualFold(x.Role, a.Role) {
			return list
		}
	}
	return append(list, a)
}

// ReadingDirection maps <Manga> to the Komga readingDirection enum.
func (i *Info) ReadingDirection() string {
	switch strings.ToLower(i.Manga) {
	case "yes", "yesandrighttoleft", "righttoleft", "rtl":
		return "RIGHT_TO_LEFT"
	case "no", "lefttoright", "ltr":
		return "LEFT_TO_RIGHT"
	case "webtoon", "vertical":
		return "WEBTOON"
	default:
		return ""
	}
}

// AllTags returns genres and tags merged without duplicates.
func (i *Info) AllTags() []string {
	var out []string
	seen := map[string]bool{}
	for _, v := range append(append([]string{}, i.Tags...), i.Genres...) {
		k := strings.ToLower(strings.TrimSpace(v))
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, v)
	}
	return out
}
