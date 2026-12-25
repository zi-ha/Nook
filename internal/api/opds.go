package api

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"nook/internal/model"
)

const (
	atomNS = "http://www.w3.org/2005/Atom"
	opdsNS = "http://opds-spec.org/2010/catalog"
	pseNS  = "http://vaemendis.net/opds-pse/ns"
	dcNS   = "http://purl.org/dc/terms/"
)

func xmlEsc(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func baseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := r.Host
	if fh := r.Header.Get("X-Forwarded-Host"); fh != "" {
		host = strings.Split(fh, ",")[0]
	}
	return scheme + "://" + strings.TrimSpace(host)
}

func opdsFeed(w http.ResponseWriter, id, title, self string, links, entries []string) {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(fmt.Sprintf(`<feed xmlns="%s" xmlns:opds="%s" xmlns:pse="%s" xmlns:dc="%s">`, atomNS, opdsNS, pseNS, dcNS))
	b.WriteString("<id>" + xmlEsc(id) + "</id>")
	b.WriteString("<title>" + xmlEsc(title) + "</title>")
	b.WriteString("<updated>" + nowISO() + "</updated>")
	for _, e := range entries {
		b.WriteString(e)
	}
	for _, l := range links {
		b.WriteString(l)
	}
	if self != "" {
		b.WriteString(fmt.Sprintf(`<link rel="self" href="%s" type="application/atom+xml;profile=opds-catalog;kind=navigation"/>`, xmlEsc(self)))
	}
	b.WriteString("</feed>")
	w.Header().Set("Content-Type", "application/atom+xml;charset=UTF-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(b.String()))
}

func opdsLink(rel, href, typ, title string) string {
	s := `<link rel="` + xmlEsc(rel) + `" href="` + xmlEsc(href) + `"`
	if typ != "" {
		s += ` type="` + xmlEsc(typ) + `"`
	}
	if title != "" {
		s += ` title="` + xmlEsc(title) + `"`
	}
	return s + "/>"
}

func opdsNavigationEntry(id, title, summary, href, typ string) string {
	var b strings.Builder
	b.WriteString("<entry>")
	b.WriteString("<id>" + xmlEsc(id) + "</id>")
	b.WriteString("<title>" + xmlEsc(title) + "</title>")
	b.WriteString("<updated>" + nowISO() + "</updated>")
	if summary != "" {
		b.WriteString(`<content type="text">` + xmlEsc(summary) + "</content>")
	}
	b.WriteString(opdsLink("subsection", href, typ, title))
	b.WriteString("</entry>")
	return b.String()
}

func (s *Server) opdsSeriesEntry(r *http.Request, sv *model.SeriesView) string {
	base := baseURL(r)
	href := base + "/opds/v1.2/series/" + url.PathEscape(sv.ID)
	var b strings.Builder
	b.WriteString("<entry>")
	b.WriteString("<id>urn:komga:series:" + xmlEsc(sv.ID) + "</id>")
	b.WriteString("<title>" + xmlEsc(sv.Name) + "</title>")
	b.WriteString("<updated>" + xmlEsc(sv.UpdatedAt) + "</updated>")
	if sv.Summary != "" {
		b.WriteString(`<summary type="text">` + xmlEsc(sv.Summary) + "</summary>")
	}
	b.WriteString(opdsLink("http://opds-spec.org/image", base+"/api/v1/series/"+url.PathEscape(sv.ID)+"/thumbnail", "image/jpeg", sv.Name))
	b.WriteString(opdsLink("http://opds-spec.org/image/thumbnail", base+"/api/v1/series/"+url.PathEscape(sv.ID)+"/thumbnail", "image/jpeg", sv.Name))
	b.WriteString(opdsLink("subsection", href, "application/atom+xml;profile=opds-catalog;kind=acquisition", sv.Name))
	b.WriteString("</entry>")
	return b.String()
}

func (s *Server) opdsBookEntry(r *http.Request, b *model.Book) string {
	base := baseURL(r)
	title := b.Title
	if title == "" {
		title = b.Name
	}
	if b.Title != "" && b.ArchiveName != "" && !strings.Contains(b.Title, b.ArchiveName) {
		title = b.Title + " · " + b.ArchiveName
	}
	pageURL := base + "/opds/v1.2/books/" + url.PathEscape(b.ID) + "/pages/{pageNumber}"
	// OPDS-PSE expects literal braces in the href template.
	pseHref := strings.ReplaceAll(xmlEsc(pageURL), "%7B", "{")
	pseHref = strings.ReplaceAll(pseHref, "%7D", "}")
	var sb strings.Builder
	sb.WriteString("<entry>")
	sb.WriteString("<id>urn:komga:book:" + xmlEsc(b.ID) + "</id>")
	sb.WriteString("<title>" + xmlEsc(title) + "</title>")
	sb.WriteString("<updated>" + xmlEsc(b.UpdatedAt) + "</updated>")
	sb.WriteString("<dc:language>zh</dc:language>")
	sb.WriteString(fmt.Sprintf(`<link rel="http://opds-spec.org/acquisition" href="%s" type="%s" title="Download %s"/>`,
		xmlEsc(base+"/api/v1/books/"+url.PathEscape(b.ID)+"/file"), xmlEsc(b.MediaType), xmlEsc(b.ArchiveName)))
	sb.WriteString(fmt.Sprintf(`<link rel="http://opds-spec.org/image/thumbnail" href="%s" type="image/jpeg"/>`,
		xmlEsc(base+"/api/v1/books/"+url.PathEscape(b.ID)+"/thumbnail")))
	sb.WriteString(fmt.Sprintf(`<link rel="http://vaemendis.net/opds-pse/stream" href="%s" type="image/*" pse:count="%d" title="Stream pages"/>`,
		pseHref, b.PageCount))
	sb.WriteString("</entry>")
	return sb.String()
}

func (s *Server) handleOPDSCatalog(w http.ResponseWriter, r *http.Request) {
	base := baseURL(r)
	typ := "application/atom+xml;profile=opds-catalog;kind=navigation"
	entries := []string{
		opdsNavigationEntry("urn:komga:feed:keep-reading", "继续阅读", "最近在读的章节", base+"/opds/v1.2/keep-reading", "application/atom+xml;profile=opds-catalog;kind=acquisition"),
		opdsNavigationEntry("urn:komga:feed:series", "全部系列", "按系列浏览漫画", base+"/opds/v1.2/series", typ),
		opdsNavigationEntry("urn:komga:feed:libraries", "资料库", "按资料库浏览", base+"/opds/v1.2/libraries", typ),
		opdsNavigationEntry("urn:komga:feed:readlists", "书单", "阅读列表", base+"/opds/v1.2/readlists", typ),
	}
	links := []string{
		opdsLink("self", base+"/opds/v1.2/catalog", "application/atom+xml;profile=opds-catalog;kind=navigation", ""),
		opdsLink("start", base+"/opds/v1.2/catalog", "application/atom+xml;profile=opds-catalog;kind=navigation", "Home"),
		opdsLink("search", base+"/opds/v1.2/search", "application/opensearchdescription+xml", "Search"),
	}
	opdsFeed(w, "urn:komga:catalog", "Nook · 漫画库", base+"/opds/v1.2/catalog", links, entries)
}

func (s *Server) handleOPDSSearchDescription(w http.ResponseWriter, r *http.Request) {
	base := baseURL(r)
	w.Header().Set("Content-Type", "application/opensearchdescription+xml;charset=UTF-8")
	fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<OpenSearchDescription xmlns="http://a9.com/-/spec/opensearch/1.1/">
<ShortName>Nook</ShortName>
<Description>Search series</Description>
<InputEncoding>UTF-8</InputEncoding>
<Url type="application/atom+xml;profile=opds-catalog;kind=navigation" template="%s/opds/v1.2/series?search={searchTerms}"/>
</OpenSearchDescription>`, xmlEsc(base))
}

func (s *Server) handleOPDSSeries(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	views, books, _, err := s.loadSeriesViews(u.ID)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not load series")
		return
	}
	filtered := parseSeriesFilter(r, "").apply(views, books)
	sortSeriesViews(filtered, "metadata.titleSort", false)
	page, _ := strconv.Atoi(queryOne(r, "page", "1"))
	if page < 1 {
		page = 1
	}
	size := 50
	start := (page - 1) * size
	end := start + size
	if start > len(filtered) {
		start = len(filtered)
	}
	if end > len(filtered) {
		end = len(filtered)
	}
	base := baseURL(r)
	var entries []string
	for _, sv := range filtered[start:end] {
		entries = append(entries, s.opdsSeriesEntry(r, sv))
	}
	links := []string{
		opdsLink("self", base+r.URL.RequestURI(), "application/atom+xml;profile=opds-catalog;kind=navigation", ""),
		opdsLink("start", base+"/opds/v1.2/catalog", "application/atom+xml;profile=opds-catalog;kind=navigation", "Home"),
	}
	if end < len(filtered) {
		q := r.URL.Query()
		q.Set("page", strconv.Itoa(page+1))
		links = append(links, opdsLink("next", base+r.URL.Path+"?"+q.Encode(), "application/atom+xml;profile=opds-catalog;kind=navigation", "Next"))
	}
	title := "全部系列"
	if s := queryOne(r, "search", ""); s != "" {
		title = "搜索：" + s
	}
	opdsFeed(w, "urn:komga:series", title, base+r.URL.RequestURI(), links, entries)
}

func (s *Server) handleOPDSSeriesBooks(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	seriesID := r.PathValue("id")
	sv, books, progress, err := s.loadSeriesView(u.ID, seriesID)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	sortBooks(books, progress, "metadata.numberSort", false)
	base := baseURL(r)
	entries := make([]string, 0, len(books))
	for _, b := range books {
		entries = append(entries, s.opdsBookEntry(r, b))
	}
	links := []string{
		opdsLink("self", base+r.URL.RequestURI(), "application/atom+xml;profile=opds-catalog;kind=acquisition", ""),
		opdsLink("start", base+"/opds/v1.2/catalog", "application/atom+xml;profile=opds-catalog;kind=navigation", "Home"),
		opdsLink("up", base+"/opds/v1.2/series", "application/atom+xml;profile=opds-catalog;kind=navigation", "全部系列"),
		opdsLink("http://opds-spec.org/image", base+"/api/v1/series/"+url.PathEscape(sv.ID)+"/thumbnail", "image/jpeg", sv.Name),
	}
	opdsFeed(w, "urn:komga:series:"+seriesID, sv.Name, base+r.URL.RequestURI(), links, entries)
}

// handleOPDSBook serves the single-book OPDS entry (/opds/v1.2/books/{id}).
// Third-party Komga clients probe this page to discover the original archive
// download link, which lets them open the CBZ directly instead of falling
// back to the page-by-page API (and losing folder/chapter structure).
func (s *Server) handleOPDSBook(w http.ResponseWriter, r *http.Request) {
	b, err := s.getLiveBook(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	base := baseURL(r)
	title := b.Title
	if title == "" {
		title = b.Name
	}
	self := base + "/opds/v1.2/books/" + url.PathEscape(b.ID)
	links := []string{
		opdsLink("self", self, "application/atom+xml;profile=opds-catalog;kind=acquisition", ""),
		opdsLink("start", base+"/opds/v1.2/catalog", "application/atom+xml;profile=opds-catalog;kind=navigation", "Home"),
		opdsLink("up", base+"/opds/v1.2/series/"+url.PathEscape(b.SeriesID), "application/atom+xml;profile=opds-catalog;kind=acquisition", ""),
	}
	opdsFeed(w, "urn:komga:book:"+b.ID, title, self, links, []string{s.opdsBookEntry(r, b)})
}

func (s *Server) handleOPDSLibraries(w http.ResponseWriter, r *http.Request) {
	libs, err := s.store.ListLibraries()
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not load libraries")
		return
	}
	base := baseURL(r)
	entries := make([]string, 0, len(libs))
	for _, l := range libs {
		entries = append(entries, opdsNavigationEntry("urn:komga:library:"+l.ID, l.Name, "共 "+strconv.Itoa(0)+" 个系列",
			base+"/opds/v1.2/libraries/"+url.PathEscape(l.ID), "application/atom+xml;profile=opds-catalog;kind=navigation"))
	}
	links := []string{
		opdsLink("self", base+"/opds/v1.2/libraries", "application/atom+xml;profile=opds-catalog;kind=navigation", ""),
		opdsLink("start", base+"/opds/v1.2/catalog", "application/atom+xml;profile=opds-catalog;kind=navigation", "Home"),
	}
	opdsFeed(w, "urn:komga:libraries", "资料库", base+"/opds/v1.2/libraries", links, entries)
}

func (s *Server) handleOPDSLibrary(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	lib, err := s.store.GetLibrary(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	views, books, _, err := s.loadSeriesViews(u.ID)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not load series")
		return
	}
	filtered := seriesFilter{libraryIDs: []string{lib.ID}}.apply(views, books)
	sortSeriesViews(filtered, "metadata.titleSort", false)
	base := baseURL(r)
	entries := make([]string, 0, len(filtered))
	for _, sv := range filtered {
		entries = append(entries, s.opdsSeriesEntry(r, sv))
	}
	links := []string{
		opdsLink("self", base+r.URL.RequestURI(), "application/atom+xml;profile=opds-catalog;kind=navigation", ""),
		opdsLink("start", base+"/opds/v1.2/catalog", "application/atom+xml;profile=opds-catalog;kind=navigation", "Home"),
		opdsLink("up", base+"/opds/v1.2/libraries", "application/atom+xml;profile=opds-catalog;kind=navigation", "资料库"),
	}
	opdsFeed(w, "urn:komga:library:"+lib.ID, lib.Name, base+r.URL.RequestURI(), links, entries)
}

func (s *Server) handleOPDSLatestBooks(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	books, err := s.store.ListBooks("", "", "", boolPtr(false))
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not load books")
		return
	}
	progress, _ := s.store.ListProgress(u.ID)
	sortBooks(books, progress, "createdDate", true)
	if len(books) > 50 {
		books = books[:50]
	}
	base := baseURL(r)
	entries := make([]string, 0, len(books))
	for _, b := range books {
		entries = append(entries, s.opdsBookEntry(r, b))
	}
	links := []string{
		opdsLink("self", base+"/opds/v1.2/books/latest", "application/atom+xml;profile=opds-catalog;kind=acquisition", ""),
		opdsLink("start", base+"/opds/v1.2/catalog", "application/atom+xml;profile=opds-catalog;kind=navigation", "Home"),
	}
	opdsFeed(w, "urn:komga:books:latest", "最近添加的章节", base+"/opds/v1.2/books/latest", links, entries)
}

func (s *Server) handleOPDSInProgress(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	books, err := s.store.ListBooks("", "", "", boolPtr(false))
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not load books")
		return
	}
	progress, _ := s.store.ListProgress(u.ID)
	var inProg []*model.Book
	for _, b := range books {
		if p := progress[b.ID]; p != nil && !p.Completed {
			inProg = append(inProg, b)
		}
	}
	sortBooks(inProg, progress, "readProgress.readDate", true)
	base := baseURL(r)
	entries := make([]string, 0, len(inProg))
	for _, b := range inProg {
		entries = append(entries, s.opdsBookEntry(r, b))
	}
	links := []string{
		opdsLink("self", base+"/opds/v1.2/keep-reading", "application/atom+xml;profile=opds-catalog;kind=acquisition", ""),
		opdsLink("start", base+"/opds/v1.2/catalog", "application/atom+xml;profile=opds-catalog;kind=navigation", "Home"),
	}
	opdsFeed(w, "urn:komga:keep-reading", "继续阅读", base+"/opds/v1.2/keep-reading", links, entries)
}

func (s *Server) handleOPDSReadLists(w http.ResponseWriter, r *http.Request) {
	lists, err := s.store.ListReadLists()
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Could not load read lists")
		return
	}
	base := baseURL(r)
	entries := make([]string, 0, len(lists))
	for _, rl := range lists {
		entries = append(entries, opdsNavigationEntry("urn:komga:readlist:"+rl.ID, rl.Name, rl.Summary,
			base+"/opds/v1.2/readlists/"+url.PathEscape(rl.ID), "application/atom+xml;profile=opds-catalog;kind=acquisition"))
	}
	links := []string{
		opdsLink("self", base+"/opds/v1.2/readlists", "application/atom+xml;profile=opds-catalog;kind=navigation", ""),
		opdsLink("start", base+"/opds/v1.2/catalog", "application/atom+xml;profile=opds-catalog;kind=navigation", "Home"),
	}
	opdsFeed(w, "urn:komga:readlists", "书单", base+"/opds/v1.2/readlists", links, entries)
}

func (s *Server) handleOPDSReadList(w http.ResponseWriter, r *http.Request) {
	rl, err := s.store.GetReadList(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	base := baseURL(r)
	entries := make([]string, 0, len(rl.BookIDs))
	for _, bid := range rl.BookIDs {
		if b, err := s.getLiveBook(bid); err == nil {
			entries = append(entries, s.opdsBookEntry(r, b))
		}
	}
	links := []string{
		opdsLink("self", base+r.URL.RequestURI(), "application/atom+xml;profile=opds-catalog;kind=acquisition", ""),
		opdsLink("start", base+"/opds/v1.2/catalog", "application/atom+xml;profile=opds-catalog;kind=navigation", "Home"),
		opdsLink("up", base+"/opds/v1.2/readlists", "application/atom+xml;profile=opds-catalog;kind=navigation", "书单"),
	}
	opdsFeed(w, "urn:komga:readlist:"+rl.ID, rl.Name, base+r.URL.RequestURI(), links, entries)
}

func (s *Server) handleOPDSPage(w http.ResponseWriter, r *http.Request) {
	num, err := strconv.Atoi(r.PathValue("page"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "Invalid page number")
		return
	}
	s.serveBookPage(w, r, r.PathValue("id"), num)
}
