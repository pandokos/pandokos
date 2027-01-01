package canon_test

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
)

// TestWritten is T-2777: capitals, normal form, apostrophes and white space do not count.
func TestWritten(t *testing.T) {
	for i, c := range []struct{ in, want string }{
		{"", ""},
		{"  \t\n ", ""},
		{"Mario", "mario"},
		{"NICOL\u00d2", "nicol\u00f2"},
		{decomposed, "nicol\u00f2"},
		{"Nicolo", "nicolo"}, // accents count
		{"D'Amico", "d'amico"},
		{"D\u2019Amico", "d'amico"},
		{"D\u02bcAmico", "d'amico"},
		{"d' amico", "d' amico"},
		{" De \t Luca\n", "de luca"},
		{"De\u00a0\u2003Luca", "de luca"},
		{"P. IVA", "p. iva"},
		{"+39 342-000.1234", "+39 342-000.1234"},
		{"Stra\u00dfe", "stra\u00dfe"}, // no full case folding
		{"J\u030c", "\u01f0"},          // a letter and a mark that compose only in lower case
	} {
		if got := canon.Written(c.in); got != c.want {
			t.Errorf("case %d: %q, want %q", i, got, c.want)
		}
	}
}

// TestForm is T-2777: a value that holds a digit is its letters and digits, in any writing system; one without keeps
// its words.
func TestForm(t *testing.T) {
	for i, c := range []struct{ in, want string }{
		{"", ""},
		{"+39 342 000 1234", "393420001234"},
		{"(342) 000/1234", "3420001234"},
		{"IT60 X054 2811 1010 0000 0123 456", "it60x0542811101000000123456"},
		{"sofi_85", "sofi85"},
		{"SOFI-85", "sofi85"},
		{"ORD 2024", "ord2024"},
		{"Via Roma, 1\u00bd", "viaroma1\u00bd"}, // a number that is no digit is part of the value
		// No digit: the words and the signs stay.
		{"De Luca", "de luca"},
		{"per la", "per la"},
		{"P. IVA", "p. iva"},
		{"C++", "c++"},
		// Neither a letter nor a digit.
		{"+ - /", "+ - /"},
		{"\u02bc", "'"},
		// Digits and letters of any writing system, each mark with its letter.
		{"\u0663\u0664\u0662-\u0660\u0660\u0660", "\u0663\u0664\u0662\u0660\u0660\u0660"},
		{"\u0915\u0940 - \u0967\u0968", "\u0915\u0940\u0967\u0968"},
		{"q\u0303-1", "q\u03031"},
		{"1 -\u0303 2", "12"}, // a mark over a sign goes with the sign
		// Letters that compose once the sign between them is gone.
		{"\u1100-\u1161 1", "\uac001"},
	} {
		if got := canon.Form(c.in); got != c.want {
			t.Errorf("case %d: %q, want %q", i, got, c.want)
		}
	}
	for _, other := range [][2]string{{"per la", "Perla"}, {"P. IVA", "Piva"}, {"Nicol\u00f2 1", "Nicolo 1"}} {
		if canon.Form(other[0]) == canon.Form(other[1]) {
			t.Errorf("%q and %q are one", other[0], other[1])
		}
	}
}

// FuzzForm is T-2777: no input panics, each function gives back what it gave, and neither adds to what it was given:
// a value is no longer compared than it is in lower case.
func FuzzForm(f *testing.F) {
	for _, s := range []string{
		"", "Mario Rossi", "+39 342 000 1234", "sofi_85", "D\u2019 Amico", "J\u030c1", "\u1100-\u1161 1", "\u0958 1",
		"\u023a\u023e", "1\u0303 - \u0303", "\xff\xfe 1", "\u0130\u02bc\u00a0",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		written, form := canon.Written(s), canon.Form(s)
		if canon.Written(written) != written {
			t.Errorf("Written of %q is not stable", s)
		}
		if canon.Form(form) != form {
			t.Errorf("Form of %q is not stable", s)
		}
		if len(written) > len(canon.NFC(canon.Lower(s))) {
			t.Errorf("Written of %q is longer than its lower case", s)
		}
		if len(form) > len(written) {
			t.Errorf("Form of %q is longer than Written", s)
		}
		if written != strings.TrimSpace(written) || strings.Contains(written, "  ") {
			t.Errorf("Written of %q keeps white space", s)
		}
	})
}
