package canon_test

import (
	"reflect"
	"slices"
	"strconv"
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

// TestKeys is T-1907: the key of identity and the text to restore of each kind; exact keeps every character.
func TestKeys(t *testing.T) {
	for i, c := range []struct {
		kind, written, key, shown string
	}{
		{"name", "Mario", "mario", "Mario"},
		{"name", "MARIO", "mario", "Mario"},
		{"name", composed, "nicol\u00f2", composed},
		{"name", decomposed, "nicol\u00f2", composed},
		{"name", "Nicolo", "nicolo", "Nicolo"}, // accents count
		{"name", "D'Angelo", "d'angelo", "D'Angelo"},
		{"name", "D\u2019Angelo", "d'angelo", "D'Angelo"},
		{"name", "d' angelo", "d'angelo", "D'Angelo"},
		{"name", "D\u2019 ANGELO", "d'angelo", "D'Angelo"},
		{"name", "de Luca", "de luca", "De Luca"},
		{"name", "DE   LUCA", "de luca", "De Luca"},
		{"name", "McDonald", "mcdonald", "Mcdonald"},
		{"phone", "+39 333 123 4567", "3331234567", "+39 333 123 4567"},
		{"phone", "0039 333.123.4567", "3331234567", "0039 333.123.4567"},
		{"phone", "333-123-4567", "3331234567", "333-123-4567"},
		{"phone", "(06) 1234/5678", "0612345678", "(06) 1234/5678"},
		{"phone", "+39 06 1234 5678", "0612345678", "+39 06 1234 5678"},
		{"phone", "393 123 4567", "3931234567", "393 123 4567"},            // no + or 00: 39 is part of the number
		{"phone", "+39 333 5550 1427", "33355501427", "+39 333 5550 1427"}, // a national number of eleven digits
		{"phone", "0039 333 5550 1427", "33355501427", "0039 333 5550 1427"},
		{"phone", "333 5550 1427", "33355501427", "333 5550 1427"},
		{"phone", "+39 123456789012", "39123456789012", "+39 123456789012"}, // twelve are no national number
		{"phone", "+44 20 7946 0958", "442079460958", "+44 20 7946 0958"},
		{"phone", "  +39  333 123 4567  ", "3331234567", "+39 333 123 4567"},
		{"email", "Mario.Rossi@Example.COM", "mario.rossi@example.com", "Mario.Rossi@Example.COM"},
		{"tax_code", "vrd gli 85m41 f205x", "VRDGLI85M41F205X", "vrd gli 85m41 f205x"},
		{"iban", "it60 x054.2811-1010 0000 0123 456", "IT60X0542811101000000123456", "it60 x054.2811-1010 0000 0123 456"},
		{"card", "4111-1111-1111-1111", "4111111111111111", "4111-1111-1111-1111"},
		{"vat", "it 012.345.678-90", "IT01234567890", "it 012.345.678-90"},
		{"address", "Via Roma, 12", "via roma 12", "Via Roma, 12"},
		{"address", "VIA  ROMA ; 12", "via roma 12", "VIA ROMA ; 12"},
		{"address", "via Roma. 12", "via roma 12", "via Roma. 12"},
		{"other", "Ab-12/x", "Ab-12/x", "Ab-12/x"},
		{"text", "<NAME_1>", "<NAME_1>", "<NAME_1>"},
	} {
		k := canon.Kind(c.kind)
		if got := canon.Key(k, canon.Normalized, c.written); got != c.key {
			t.Errorf("case %d (%s): the key has %d bytes, want %d", i, c.kind, len(got), len(c.key))
		}
		if got := canon.Shown(k, canon.Normalized, c.written); got != c.shown {
			t.Errorf("case %d (%s): the restored text has %d bytes, want %d", i, c.kind, len(got), len(c.shown))
		}
		if got := canon.Shown(k, canon.Exact, c.written); got != c.written {
			t.Errorf("case %d (%s): exact does not restore the characters written", i, c.kind)
		}
		if got := canon.Key(k, canon.Exact, c.written); got != c.written && got != canon.NFC(c.written) {
			t.Errorf("case %d (%s): the exact key is not the characters written", i, c.kind)
		}
	}
	// Exact tells apart what normalized joins.
	for i, c := range [][2]string{{"Mario", "mario"}, {"D'Angelo", "D\u2019Angelo"}, {"de Luca", "de  Luca"}, {"333 123", "333123"}} {
		for _, kind := range []canon.Kind{"name", "phone"} {
			if canon.Key(kind, canon.Exact, c[0]) == canon.Key(kind, canon.Exact, c[1]) {
				t.Errorf("case %d (%s): two written forms have one exact key", i, kind)
			}
		}
	}
	if got := canon.Key("name", canon.Exact, decomposed); got != composed {
		t.Error("the exact key of a name is not in NFC")
	}
	if got := canon.Shown("name", canon.Exact, decomposed); got != decomposed {
		t.Error("exact does not keep a decomposed accent")
	}
}

// TestWords is T-1908: the words of a name; a particle or a part ending in an apostrophe belongs to what follows.
func TestWords(t *testing.T) {
	for i, c := range []struct {
		name string
		keys []string
	}{
		{"Mario Rossi", []string{"mario", "rossi"}},
		{"Anna Maria De Luca", []string{"anna", "maria", "de", "luca"}},
		{"Nicol\u00f2 D'Angelo", []string{"nicol\u00f2", "d'angelo"}},
		{"Nicol\u00f2 D\u2019 Angelo", []string{"nicol\u00f2", "d'angelo"}},
		{"Giulia Dalla Costa", []string{"giulia", "dalla", "costa"}},
		{"Rossi D'", []string{"rossi", "d'"}},
		{"Rossi", []string{"rossi"}},
		{"", nil},
	} {
		var got []string
		for _, w := range canon.Words(c.name) {
			got = append(got, canon.Key("name", canon.Normalized, w))
		}
		if !slices.Equal(got, c.keys) {
			t.Errorf("case %d: %d words, want %d, or other words", i, len(got), len(c.keys))
		}
	}
}

// TestCandidates is T-1908: how a known value is found when it is written differently.
func TestCandidates(t *testing.T) {
	type c = canon.Candidate
	for i, x := range []struct {
		kind, text string
		want       []c
	}{
		{"phone", "chiama +39 333 123 4567 domani", []c{{7, 23, "3331234567"}}},
		{"phone", "al 333.123.4567, o 333-123-4568.", []c{{3, 15, "3331234567"}, {19, 31, "3331234568"}}},
		{"phone", "fisso 06/1234567", []c{{6, 16, "061234567"}}},
		{"phone", "333  1234567", []c{{5, 12, "1234567"}}}, // two spaces part two runs, and three digits are none
		{"phone", "solo 12345 e 1234567890123456", nil},    // under 6 and over 15 digits
		{"phone", "codice AB1234567 e 1234567x", nil},      // next to a letter
		{"phone", "è 123456", []c{{3, 9, "123456"}}},
		{"iban", "IBAN: IT60 X054 2811 1010 0000 0123 456, grazie", nil},
		{"iban", "(it60x0542811101000000123456)", []c{{1, 28, "IT60X0542811101000000123456"}}},
		{"tax_code", "cf: VRDGLI85M41F205X.", []c{{4, 20, "VRDGLI85M41F205X"}}},
	} {
		got := canon.Candidates(canon.Kind(x.kind), canon.Normalized, x.text)
		switch {
		case i == 7:
			// An IBAN in groups, parted from the words around it by punctuation: the whole run is a candidate, and
			// so is each group.
			for _, want := range []c{{6, 39, "IT60X0542811101000000123456"}, {6, 10, "IT60"}, {36, 39, "456"}} {
				if !slices.Contains(got, want) {
					t.Errorf("case %d: no candidate at %d to %d among %d", i, want.Start, want.End, len(got))
				}
			}
		case x.want != nil:
			// The run, and the shorter runs of its groups, which may be the value beside another number.
			for _, want := range x.want {
				if !slices.Contains(got, want) {
					t.Errorf("case %d: no candidate at %d to %d among %d", i, want.Start, want.End, len(got))
				}
			}
		default:
			if !reflect.DeepEqual(got, x.want) && (len(got) != 0 || len(x.want) != 0) {
				t.Errorf("case %d: candidates %v, want %v", i, spans(got), spans(x.want))
			}
		}
	}
}

// TestShorterRuns is T-1908: a phone beside another number is a candidate by itself, a run of digits without a
// separator is never cut, and a percent escape or a letter of another alphabet ends a number.
func TestShorterRuns(t *testing.T) {
	for i, x := range []struct {
		kind, text, key string
		found           bool
	}{
		{"phone", "al 3331234567 12 volte", "3331234567", true},
		{"phone", "al +39 333 5550 1427 oggi", "33355501427", true},
		{"phone", "al 0039 333 5550 1427 oggi", "33355501427", true},
		{"phone", "n. 12 333 123 4567", "3331234567", true},
		{"phone", "interno 45-3331234567-7", "3331234567", true},
		{"phone", "q=333+123+4567&x=1", "3331234567", true},
		{"phone", "tel=%2B393331234567", "3331234567", true},
		{"phone", "\u7535\u8bdd3331234567", "3331234567", true},
		{"phone", "\u0442\u0435\u043b3331234567", "3331234567", true},
		{"phone", "n. 13331234567890", "3331234567", false},
		{"phone", "n. 333123456712", "3331234567", false},
		{"card", "\u53614111111111111111", "4111111111111111", true},
		{"card", "4111111111111111 123", "4111111111111111", true},
		{"card", "94111111111111111", "4111111111111111", false},
	} {
		text, err := strconv.Unquote(`"` + x.text + `"`)
		if err != nil {
			t.Fatal(err)
		}
		found := slices.ContainsFunc(canon.Candidates(canon.Kind(x.kind), canon.Normalized, text),
			func(c canon.Candidate) bool { return c.Key == x.key })
		if found != x.found {
			t.Errorf("case %d: found %v, want %v", i, found, x.found)
		}
	}
}

func spans(c []canon.Candidate) (out [][2]int) {
	for _, x := range c {
		out = append(out, [2]int{x.Start, x.End})
	}
	return out
}

// TestKeyOfTheKindsOfTheRecognizer: a value of a kind that has no rule of its own is one value whatever its
// capitals and white space, and a bank account is read as an IBAN is.
func TestKeyOfTheKindsOfTheRecognizer(t *testing.T) {
	for i, c := range []struct {
		kind     canon.Kind
		mode     canon.Mode
		in, want string
	}{
		{"place", canon.Normalized, "  Borgo   San  Invento ", "borgo san invento"},
		{"organization", canon.Normalized, "ACME\nInventata", "acme inventata"},
		{"url", canon.Normalized, "HTTPS://Example.Test/A.B", "https://example.test/a.b"},
		{"date", canon.Normalized, "3 Marzo 1980", "3 marzo 1980"},
		{"bank_account", canon.Normalized, "xx00 12-34.56", "XX00123456"},
		{"secret", canon.Exact, "Aa  Bb", "Aa  Bb"},
	} {
		if got := canon.Key(c.kind, c.mode, c.in); got != c.want {
			t.Errorf("case %d: another key", i)
		}
	}
}
