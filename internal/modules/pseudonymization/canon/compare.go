package canon

import (
	"strings"
	"unicode"
)

// apostrophes are the ways a keyboard writes one, made the plain one.
var apostrophes = strings.NewReplacer("\u2019", "'", "\u02bc", "'")

// Written is a value as it is compared when nobody said what it is: in NFC, lower case letter by letter, every
// apostrophe the plain one, each run of white space one space, none at the ends.
func Written(s string) string {
	// Composed again: some letters and marks compose only in lower case.
	return apostrophes.Replace(strings.Join(strings.Fields(NFC(Lower(s))), " "))
}

// Form is a value as it is compared when somebody gave it: Written, and, when that holds a digit, its letters and
// numbers alone, each with its marks: "1½" is not "1". A value with neither a letter nor a digit keeps its Written, and
// so does one with a percent escape, which parts a value in a text.
func Form(s string) string {
	written := Written(s)
	if !Loose(written) {
		return written
	}
	kept := false // what a mark is written over is kept
	// Composed again: letters that a sign parted can compose.
	return NFC(strings.Map(func(r rune) rune {
		if !unicode.IsMark(r) {
			kept = unicode.IsLetter(r) || unicode.IsNumber(r)
		}
		if kept {
			return r
		}
		return -1
	}, written))
}

// Loose reports whether a value is compared by its letters and numbers alone: it holds a digit and no percent escape.
func Loose(s string) bool {
	for i := range s {
		if EscapeAt(s, i) {
			return false
		}
	}
	return strings.ContainsFunc(s, unicode.IsDigit)
}
