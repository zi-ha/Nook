package model

import (
	"crypto/rand"
	"crypto/sha1"
	"encoding/base32"
	"strings"
)

var idEncoding = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

// NewID returns a random 26-character lowercase base32 identifier, resembling Komga's nanoid IDs.
func NewID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return idEncoding.EncodeToString(b)[:26]
}

// DeterministicID derives a stable identifier from the supplied parts.
// The same library, archive path and internal chapter path always yields the same ID,
// so read progress survives rescans.
func DeterministicID(parts ...string) string {
	// Keep the legacy salt: changing it would change IDs and orphan existing read progress.
	h := sha1.Sum([]byte("komga-lite\x00" + strings.Join(parts, "\x01")))
	return idEncoding.EncodeToString(h[:16])[:26]
}

// SeriesID is deterministic for a library + series path key.
func SeriesID(libraryID, pathKey string) string {
	return DeterministicID("series", libraryID, pathKey)
}

// BookID is deterministic for a library + archive relative path + internal chapter path.
func BookID(libraryID, archiveRel, chapterPath string) string {
	return DeterministicID("book", libraryID, archiveRel, chapterPath)
}
