package detect

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// givenValues are values that somebody gave, each under its form, numbered in this order.
func givenValues(written ...string) (known scope.Known) {
	for i, w := range written {
		ref := scope.Ref{Kind: scope.KindOther, Label: "L", Number: i + 1}
		known.Values = append(known.Values, scope.KnownValue{Ref: ref, Key: canon.Form(w)})
	}
	return known
}

// asTheyAreWritten are values kept as written.
func asTheyAreWritten(written ...string) (known scope.Known) {
	for i, w := range written {
		ref := scope.Ref{Kind: scope.KindOther, Label: "L", Number: i + 1}
		known.Values = append(known.Values, scope.KnownValue{Ref: ref, Key: canon.Written(w), AsWritten: true})
	}
	return known
}

// holds compares what Holding finds in each text. A failure prints the number of the case, and places.
func holds(t *testing.T, what string, known scope.Known, cases []struct {
	text  string
	found []string
}) {
	t.Helper()
	find := Holding(known)
	for i, c := range cases {
		got := find(c.text)
		slices.Sort(got)
		got = slices.Compact(got)
		want := slices.Clone(c.found)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s, case %d: found %q, want %q", what, i, got, want)
		}
	}
}

type held = []struct {
	text  string
	found []string
}

// TestGivenWithDigits is T-2778: a value that holds a digit is found whatever stands between its letters and digits,
// up to three characters of one line, and as a whole.
func TestGivenWithDigits(t *testing.T) {
	// Each value, declared in one writing, is its groups.
	for n, groups := range [][]string{
		{"39", "342", "000", "1234"},
		{"IT60", "X054", "2811", "1010", "0000", "0123", "456"},
		{"4111", "1111", "1111", "1111"},
		{"ZX", "4471", "A"},
		{"sofi", "85"},
	} {
		find := Holding(givenValues("+" + strings.Join(groups, " ")))
		for i, between := range []string{"", " ", ".", "-", "/", " (", ") ", "+", " - ", "_", "\u00a0", "\u00ad"} {
			writing := strings.Join(groups, between)
			if got := find("ecco (" + writing + ") qui."); !slices.Equal(got, []string{writing}) {
				t.Errorf("value %d, writing %d: %d found", n, i, len(got))
			}
		}
		for i, between := range []string{"----", " -- ", "\n", " \r\n", "\u2028", "%20", "\t\v"} {
			if got := find("ecco " + strings.Join(groups, between) + " qui"); len(got) != 0 {
				t.Errorf("value %d, break %d: %d found", n, i, len(got))
			}
		}
		whole := strings.Join(groups, " ")
		if got := find("url?q%3D" + whole + "%26x"); !slices.Equal(got, []string{whole}) {
			t.Errorf("value %d: not found between percent escapes", n)
		}
	}
	holds(t, "inside a longer one", givenValues("3420001234"), held{
		{"13420001234", nil}, {"34200012345", nil}, {"x3420001234", nil}, {"3420001234y", nil},
		{"1 342 000 12345", nil}, {"n.3420001234.", []string{"3420001234"}},
		{"(342) 000-1234", []string{"342) 000-1234"}},
	})
	// A mark that is not an accent is part of its letter, as it is in the form of a value.
	holds(t, "marks", givenValues("\u0915\u093e-12"), held{
		{"n \u0915\u093e 12 x", []string{"\u0915\u093e 12"}}, {"n \u0915 12 x", nil},
	})
	holds(t, "modifier apostrophe", givenValues("AB12CD"), held{{"AB\u02bc12\u02bcCD", []string{"AB\u02bc12\u02bcCD"}}})
	// The three readings of a text with backslashes.
	holds(t, "escapes", givenValues("3420001234"), held{
		{`tel\n3420001234`, []string{"3420001234"}},
		{`342\u002e000\u002e1234`, []string{"342.000.1234"}},
		{`342\-000\-1234`, []string{`342\-000\-1234`}},
	})
}

// TestWordsView is T-2779: whole words, whatever the capitals, the accents, the apostrophe and the white space.
func TestWordsView(t *testing.T) {
	holds(t, "words", givenValues("Rosa", "D'Amico", "De Luca", "P. IVA", "per la"), held{
		{"Rosario e la prosa", nil},
		{"ROSA, r\u00f3sa", []string{"ROSA", "r\u00f3sa"}},
		{"D\u2019Amico e D\u02bcAmico", []string{"D\u2019Amico", "D\u02bcAmico"}},
		{"D' Amico", nil},
		{"De\n\u00a0 Luca", []string{"De\n\u00a0 Luca"}},
		{"DeLuca, De-Luca", nil},
		{"la P. IVA", []string{"P. IVA"}},
		{"Piva e P.IVA", nil},
		{"Perla", nil},
	})
	// A value that ends in a mark that the view drops is found, with the mark.
	guru, company := "\u0917\u0941\u0930\u0941", "\u0e1a\u0e49\u0e32\u0e19\u0e19\u0e31\u0e49"
	holds(t, "a mark at the end", asTheyAreWritten(guru, company), held{
		{"x " + guru + " y", []string{guru}}, {company, []string{company}},
	})
	// A writing without spaces: a word ends where another character of it stands.
	holds(t, "no spaces", givenValues("\u738b\u4f1f"), held{{"\u6211\u662f\u738b\u4f1f\u3002", []string{"\u738b\u4f1f"}}})
}

// TestKeptAsWritten is T-2780, the finding half: every sign of a value kept as written counts.
func TestKeptAsWritten(t *testing.T) {
	known := asTheyAreWritten("1.12.2026", "10.0.1.12", "j.doe1@example.com", "Via Roma, 12")
	holds(t, "as written", known, held{
		{"il 11.2.2026, 1122026, 1-12-2026, 1.12. 2026", nil},
		{"il 1.12.2026.", []string{"1.12.2026"}},
		{"host 10.0.11.2", nil},
		{"host 10.0.1.12", []string{"10.0.1.12"}},
		{"jdoe1@example.com", nil},
		{"J.Doe1@Example.COM", []string{"J.Doe1@Example.COM"}},
		{"Via Roma 12", nil},
		{"VIA  ROMA, 12", []string{"VIA  ROMA, 12"}},
		{"11.12.2026", nil},
	})
}

// TestFoundByGivenValue: what is found says whether somebody gave the value it was found by, and of two values for
// one place the one kept as written, which has every character of it, answers.
func TestFoundByGivenValue(t *testing.T) {
	known := givenValues("11.2.2026", "abc")
	known.Values = append(known.Values, scope.KnownValue{Ref: scope.Ref{Kind: scope.KindOther, Label: "W", Number: 3},
		Key: "1.12.2026", AsWritten: true})
	known.Names = []string{"mario"}
	s := newSearch(known)
	for i, c := range []struct {
		text  string
		label string
		given bool
	}{{"abc", "L", true}, {"mario", "", true}, {"11.2.2026", "L", true}, {"1.12.2026", "W", false}} {
		matches := s.matches(c.text)
		if len(matches) == 0 {
			t.Errorf("case %d: nothing found", i)
			continue
		}
		slices.SortStableFunc(matches, func(a, b piece) int { return a.rank - b.rank })
		if m := matches[0]; m.label != c.label || m.given != c.given {
			t.Errorf("case %d: label %q, given %t", i, m.label, m.given)
		}
	}
}

// TestHostileTexts is T-2795: the time of a search is in proportion to the text.
func TestHostileTexts(t *testing.T) {
	long := strings.Repeat("1", 511) + "2"
	words := strings.Repeat("a ", 255) + "b"
	known := givenValues(long, words, "ciao", "12")
	known.Names = []string{"mario"}
	s := newSearch(known)
	for name, unit := range map[string]string{
		"longest number less its last": long[:511] + " ",
		"longest words less the last":  words[:510] + "c ",
		"digits and signs":             "1-",
		"digits and long runs":         "1----",
		"marks":                        "a" + strings.Repeat("\u0301", 100) + "\u0915\u093e" + strings.Repeat("\u093e", 100),
		"percent escapes":              "1%41%",
		"one known word":               "ma ",
		"known name":                   "mario ",
	} {
		took := func(characters int) func() time.Duration {
			text := string([]rune(strings.Repeat(unit, characters/len([]rune(unit))+1))[:characters])
			return func() time.Duration {
				start := time.Now()
				s.matches(text)
				return time.Since(start)
			}
		}
		// Four times the text takes 4 times as long when the search is in proportion and 16 times when it grows with the
		// square: the bound is between the two, so that what other processes do to the machine is not taken for either.
		// The least of three runs of each, taken in turn, and of more while it is over the bound.
		short, long := took(30_000), took(120_000)
		once, fourfold := short(), long()
		tooLong := func() bool { return fourfold > 10*time.Second || fourfold > 6*once+20*time.Millisecond }
		for run := 2; run <= 3 || run <= 12 && tooLong(); run++ {
			once, fourfold = min(once, short()), min(fourfold, long())
		}
		if tooLong() {
			t.Errorf("%s: %v, and %v for four times the text", name, once, fourfold)
		}
	}
}
