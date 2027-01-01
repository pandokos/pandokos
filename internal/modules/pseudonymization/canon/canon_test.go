package canon_test

import (
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
)

// Two ways to write the same accented letter: one code point, or the letter and a combining accent.
const (
	composed   = "Nicol\u00f2"
	decomposed = "Nicolo\u0300"
)

// TestNormalForms is T-1907: nfc, lower and plain.
func TestNormalForms(t *testing.T) {
	for i, c := range []struct{ in, nfc, lower, plain string }{
		{"Mario", "Mario", "mario", "mario"},
		{composed, composed, "nicol\u00f2", "nicolo"},
		{decomposed, composed, "nicol\u00f2", "nicolo"},
		{"NICOL\u00d2", "NICOL\u00d2", "nicol\u00f2", "nicolo"},
		{"Stra\u00dfe", "Stra\u00dfe", "stra\u00dfe", "stra\u00dfe"}, // no full case folding
		{"\u0130lker", "\u0130lker", "ilker", "ilker"},               // capital I with a dot: letter by letter
		{"Jos\u00e9 \u00c7elik", "Jos\u00e9 \u00c7elik", "jos\u00e9 \u00e7elik", "jose celik"},
		{"", "", "", ""},
	} {
		if got := canon.NFC(c.in); got != c.nfc {
			t.Errorf("case %d: NFC gives %d bytes, want %d", i, len(got), len(c.nfc))
		}
		if got := canon.Lower(c.in); got != c.lower {
			t.Errorf("case %d: Lower gives %d bytes, want %d, or other bytes", i, len(got), len(c.lower))
		}
		if got := canon.Plain(c.in); got != c.plain {
			t.Errorf("case %d: Plain gives %d bytes, want %d, or other bytes", i, len(got), len(c.plain))
		}
	}
}
