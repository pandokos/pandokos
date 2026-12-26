package canon

import (
	"testing"
	"unicode"
)

// alphabetReference is alphabet as it was before the short way for ASCII.
func alphabetReference(r rune) int {
	for _, t := range unspaced {
		if unicode.Is(t, r) {
			return -1
		}
	}
	for i, t := range alphabets {
		if unicode.Is(t, r) {
			return i + 1
		}
	}
	return 0
}

// TestAlphabet: every character, and every number that is none, has the alphabet that the tables give.
func TestAlphabet(t *testing.T) {
	for r := rune(-256); r <= unicode.MaxRune+256; r++ {
		if got, want := alphabet(r), alphabetReference(r); got != want {
			t.Fatalf("%U: %d, not %d", r, got, want)
		}
	}
}
