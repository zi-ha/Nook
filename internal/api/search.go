package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"nook/internal/model"
)

// Komga's POST /api/v1/books/list and /api/v1/series/list accept a structured
// search document instead of query parameters:
//
//	{"condition":{"allOf":[{"seriesId":{"operator":"is","value":"..."}}]}}
//
// The condition tree is a union of allOf / anyOf nodes and leaf matchers such
// as seriesId, libraryId, readStatus, mediaStatus, deleted, tag, title...
// Several third-party clients (Long Vacation Reader, etc.) rely on this body
// filter and send no query parameters at all. Ignoring it returned every book
// in the library for every series. The parser below implements the operators
// these clients use while remaining tolerant of unknown conditions.

type searchNodeKind int

const (
	searchLeafNode searchNodeKind = iota
	searchAllNode
	searchAnyNode
)

type searchLeaf struct {
	field    string
	op       string
	value    any
	dateTime string
}

type searchNode struct {
	kind     searchNodeKind
	leaf     searchLeaf
	children []*searchNode
}

func parseSearchCondition(raw json.RawMessage) *searchNode {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &m); err != nil {
		return nil
	}
	if arrRaw, ok := m["allOf"]; ok {
		if nodes := parseConditionList(arrRaw); len(nodes) > 0 {
			return &searchNode{kind: searchAllNode, children: nodes}
		}
		return nil
	}
	if arrRaw, ok := m["anyOf"]; ok {
		if nodes := parseConditionList(arrRaw); len(nodes) > 0 {
			return &searchNode{kind: searchAnyNode, children: nodes}
		}
		return nil
	}
	var nodes []*searchNode
	for field, val := range m {
		nodes = append(nodes, parseSearchLeaf(field, val))
	}
	if len(nodes) == 0 {
		return nil
	}
	if len(nodes) == 1 {
		return nodes[0]
	}
	return &searchNode{kind: searchAllNode, children: nodes}
}

func parseConditionList(raw json.RawMessage) []*searchNode {
	var arr []json.RawMessage
	if err := json.Unmarshal(raw, &arr); err != nil {
		return nil
	}
	out := make([]*searchNode, 0, len(arr))
	for _, item := range arr {
		if n := parseSearchCondition(item); n != nil {
			out = append(out, n)
		}
	}
	return out
}

func parseSearchLeaf(field string, raw json.RawMessage) *searchNode {
	leaf := searchLeaf{field: field}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err == nil {
		if op, ok := m["operator"].(string); ok {
			leaf.op = op
			leaf.value = m["value"]
			if dt, ok := m["dateTime"].(string); ok {
				leaf.dateTime = dt
			}
		} else {
			// Tolerate clients that send a bare value ("seriesId":"abc").
			leaf.op = "is"
			leaf.value = m
		}
	} else {
		var v any
		if json.Unmarshal(raw, &v) == nil {
			leaf.op = "is"
			leaf.value = v
		}
	}
	return &searchNode{kind: searchLeafNode, leaf: leaf}
}

func (n *searchNode) match(fn func(searchLeaf) bool) bool {
	if n == nil {
		return true
	}
	switch n.kind {
	case searchAllNode:
		for _, c := range n.children {
			if !c.match(fn) {
				return false
			}
		}
		return true
	case searchAnyNode:
		if len(n.children) == 0 {
			return false
		}
		for _, c := range n.children {
			if c.match(fn) {
				return true
			}
		}
		return false
	default:
		return fn(n.leaf)
	}
}

func leafString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		if x {
			return "true"
		}
		return "false"
	case json.Number:
		return x.String()
	case int:
		return strconv.Itoa(x)
	}
	return ""
}

func leafFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(x, 64)
		return f, err == nil
	}
	return 0, false
}

func matchEquality(l searchLeaf, actual string, fold bool) bool {
	want := leafString(l.value)
	eq := actual == want
	if fold {
		eq = strings.EqualFold(actual, want)
	}
	switch l.op {
	case "is":
		return eq
	case "isNot":
		return !eq
	case "isNull":
		return actual == ""
	case "isNotNull":
		return actual != ""
	}
	return false
}

func matchStringOp(l searchLeaf, actual string, fold bool) bool {
	want := leafString(l.value)
	a, w := actual, want
	if fold {
		a, w = strings.ToLower(a), strings.ToLower(w)
	}
	switch l.op {
	case "is":
		return a == w
	case "isNot":
		return a != w
	case "contains":
		return strings.Contains(a, w)
	case "doesNotContain":
		return !strings.Contains(a, w)
	case "beginsWith":
		return strings.HasPrefix(a, w)
	case "doesNotBeginWith":
		return !strings.HasPrefix(a, w)
	case "endsWith":
		return strings.HasSuffix(a, w)
	case "doesNotEndWith":
		return !strings.HasSuffix(a, w)
	case "isNull":
		return actual == ""
	case "isNotNull":
		return actual != ""
	}
	return false
}

func matchBoolOp(l searchLeaf, actual bool) bool {
	switch l.op {
	case "isTrue":
		return actual
	case "isFalse":
		return !actual
	}
	return false
}

func matchNumberOp(l searchLeaf, actual float64) bool {
	want, ok := leafFloat(l.value)
	if !ok {
		return false
	}
	switch l.op {
	case "is":
		return actual == want
	case "isNot":
		return actual != want
	case "greaterThan":
		return actual > want
	case "lessThan":
		return actual < want
	case "isNull", "isNotNull":
		return true
	}
	return false
}

func matchTagOp(l searchLeaf, tags []string) bool {
	switch l.op {
	case "isNull":
		return len(tags) == 0
	case "isNotNull":
		return len(tags) > 0
	}
	want := leafString(l.value)
	found := false
	for _, t := range tags {
		if strings.EqualFold(t, want) {
			found = true
			break
		}
	}
	switch l.op {
	case "is":
		return found
	case "isNot":
		return !found
	}
	return false
}

func matchAuthorOp(l searchLeaf, authors []model.Author) bool {
	m, ok := l.value.(map[string]any)
	if !ok {
		return false
	}
	wantName, _ := m["name"].(string)
	wantRole, _ := m["role"].(string)
	found := len(authors) == 0 && wantName == "" && wantRole == ""
	for _, a := range authors {
		if wantName != "" && !strings.EqualFold(a.Name, wantName) {
			continue
		}
		if wantRole != "" && !strings.EqualFold(a.Role, wantRole) {
			continue
		}
		found = true
		break
	}
	switch l.op {
	case "is":
		return found
	case "isNot":
		return !found
	}
	return false
}

func matchDateOp(l searchLeaf, actual string) bool {
	if l.op == "isNull" {
		return actual == ""
	}
	if l.op == "isNotNull" {
		return actual != ""
	}
	dt := ""
	if len(l.dateTime) >= 10 {
		dt = l.dateTime[:10]
	}
	got := ""
	if len(actual) >= 10 {
		got = actual[:10]
	}
	switch l.op {
	case "before":
		return got != "" && dt != "" && got < dt
	case "after":
		return got != "" && dt != "" && got > dt
	}
	return true
}

// --- book condition evaluation ---

func bookReadStatus(p *model.Progress) string {
	if p == nil {
		return "UNREAD"
	}
	if p.Completed {
		return "READ"
	}
	return "IN_PROGRESS"
}

func matchReadStatusLeaf(l searchLeaf, actual string) bool {
	want := strings.ToUpper(leafString(l.value))
	eq := strings.EqualFold(actual, want)
	switch l.op {
	case "is":
		return eq
	case "isNot":
		return !eq
	}
	return false
}

func matchBookCondition(n *searchNode, b *model.Book, p *model.Progress) bool {
	if n == nil {
		return true
	}
	return n.match(func(l searchLeaf) bool { return matchBookLeaf(l, b, p) })
}

func matchBookLeaf(l searchLeaf, b *model.Book, p *model.Progress) bool {
	switch l.field {
	case "seriesId":
		return matchEquality(l, b.SeriesID, false)
	case "libraryId":
		return matchEquality(l, b.LibraryID, false)
	case "readListId", "poster", "notableEntity":
		return true
	case "deleted":
		return matchBoolOp(l, b.Deleted)
	case "oneShot", "oneshot":
		return matchBoolOp(l, false)
	case "title":
		title := b.Title
		if title == "" {
			title = b.Name
		}
		return matchStringOp(l, title, true)
	case "numberSort":
		return matchNumberOp(l, b.NumberSort)
	case "tag":
		return matchTagOp(l, b.Tags)
	case "readStatus":
		return matchReadStatusLeaf(l, bookReadStatus(p))
	case "mediaStatus":
		return matchStringOp(l, "READY", false)
	case "mediaProfile":
		return matchStringOp(l, "DIVINA", false)
	case "author":
		return matchAuthorOp(l, b.Authors)
	case "releaseDate":
		return matchDateOp(l, b.ReleaseDate)
	}
	return true
}

// --- series condition evaluation ---

func matchSeriesCondition(n *searchNode, sv *model.SeriesView) bool {
	if n == nil {
		return true
	}
	return n.match(func(l searchLeaf) bool { return matchSeriesLeaf(l, sv) })
}

func matchSeriesReadStatus(l searchLeaf, sv *model.SeriesView) bool {
	want := strings.ToUpper(leafString(l.value))
	var match bool
	switch want {
	case "READ":
		match = sv.BooksCount > 0 && sv.BooksReadCount == sv.BooksCount
	case "IN_PROGRESS":
		match = sv.BooksInProgressCount > 0
	case "UNREAD":
		match = sv.BooksUnreadCount > 0
	}
	switch l.op {
	case "is":
		return match
	case "isNot":
		return !match
	}
	return false
}

func matchSeriesLeaf(l searchLeaf, sv *model.SeriesView) bool {
	switch l.field {
	case "libraryId":
		return matchEquality(l, sv.LibraryID, false)
	case "collectionId", "sharingLabel", "author", "releaseDate", "notableEntity":
		return true
	case "deleted":
		return matchBoolOp(l, false)
	case "oneShot", "oneshot":
		return matchBoolOp(l, false)
	case "complete":
		return matchBoolOp(l, false)
	case "title":
		return matchStringOp(l, sv.Name, true)
	case "titleSort":
		ts := sv.TitleSort
		if ts == "" {
			ts = sv.Name
		}
		return matchStringOp(l, ts, true)
	case "readStatus":
		return matchSeriesReadStatus(l, sv)
	case "seriesStatus", "status":
		return matchStringOp(l, sv.Status, false)
	case "publisher":
		return matchStringOp(l, sv.Publisher, true)
	case "language":
		return matchStringOp(l, sv.Language, false)
	case "genre":
		return matchTagOp(l, sv.Genres)
	case "tag":
		return matchTagOp(l, sv.Tags)
	case "ageRating":
		if l.op == "isNull" {
			return sv.AgeRating == nil
		}
		if l.op == "isNotNull" {
			return sv.AgeRating != nil
		}
		if sv.AgeRating == nil {
			return l.op == "isNot"
		}
		return matchNumberOp(l, float64(*sv.AgeRating))
	}
	return true
}

// --- request body parsing ---

func readBodyMap(r *http.Request) map[string]json.RawMessage {
	if r.Body == nil {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		return nil
	}
	body = bytes.TrimSpace(body)
	if len(body) == 0 {
		return nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		return nil
	}
	return m
}

func rawString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return ""
}

func rawStrings(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if s == "" {
			return nil
		}
		return []string{s}
	}
	var arr []string
	if json.Unmarshal(raw, &arr) == nil {
		return arr
	}
	return nil
}

// parseBookListBody parses the POST /api/v1/books/list document. It supports
// both the standard Komga BookSearch (condition + fullTextSearch) and flat
// fields used by simpler clients.
func parseBookListBody(r *http.Request) (string, *searchNode, bookFilter) {
	var f bookFilter
	m := readBodyMap(r)
	if m == nil {
		return "", nil, f
	}
	var cond *searchNode
	if raw, ok := m["condition"]; ok {
		cond = parseSearchCondition(raw)
	}
	search := rawString(m["fullTextSearch"])
	if search == "" {
		search = rawString(m["search"])
	}
	for _, k := range []string{"seriesId", "series_id"} {
		if f.seriesID == "" {
			f.seriesID = rawString(m[k])
		}
	}
	for _, k := range []string{"libraryId", "library_id"} {
		f.libraryIDs = append(f.libraryIDs, rawStrings(m[k])...)
	}
	for _, k := range []string{"readStatus", "read_status"} {
		f.readStatus = append(f.readStatus, rawStrings(m[k])...)
	}
	return search, cond, f
}

func parseSeriesListBody(r *http.Request) (string, *searchNode, []string, []string) {
	m := readBodyMap(r)
	if m == nil {
		return "", nil, nil, nil
	}
	var cond *searchNode
	if raw, ok := m["condition"]; ok {
		cond = parseSearchCondition(raw)
	}
	search := rawString(m["fullTextSearch"])
	if search == "" {
		search = rawString(m["search"])
	}
	var libs, readStatuses []string
	for _, k := range []string{"libraryId", "library_id"} {
		libs = append(libs, rawStrings(m[k])...)
	}
	for _, k := range []string{"readStatus", "read_status"} {
		readStatuses = append(readStatuses, rawStrings(m[k])...)
	}
	return search, cond, libs, readStatuses
}
