package password

import (
	"bytes"
	"crypto/sha256"
	_ "embed" // the list of common passwords
	"sort"
	"strings"
)

const (
	commonHeader = 16 // a mark of 8 bytes, the number of entries and 4 bytes of the digest of the entries
	commonEntry  = 8
)

// commonList is the list of commonly used passwords of 8 characters or more, the shortest that a configuration
// accepts: for each, in lower case, the first 8 bytes of its SHA-256, sorted. commongen writes it, and common.source
// says from what.
//
//go:embed common.bin
var commonList []byte

// isCommon tells whether the password, in any letter case, is in the list of commonly used ones.
func isCommon(pw string) bool {
	sum := sha256.Sum256([]byte(strings.ToLower(pw)))
	entries, want := commonList[commonHeader:], sum[:commonEntry]
	n := len(entries) / commonEntry
	at := func(i int) []byte { return entries[i*commonEntry : (i+1)*commonEntry] }
	i := sort.Search(n, func(i int) bool { return bytes.Compare(at(i), want) >= 0 })
	return i < n && bytes.Equal(at(i), want)
}
