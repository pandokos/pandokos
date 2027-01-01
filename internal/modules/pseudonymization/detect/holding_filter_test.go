package detect

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// TestLettersOfEveryCharacter: whatever way a value or a text is folded to compare them, its letters are the same.
func TestLettersOfEveryCharacter(t *testing.T) {
	for r := rune(1); r <= unicode.MaxRune; r++ {
		if !utf8.ValidRune(r) {
			continue
		}
		c := string(r)
		if none := (filter{}); none.hold(c) {
			continue // it is searched whatever it holds
		}
		want := lettersOf(c)
		for name, folded := range map[string]string{"NFC": canon.NFC(c), "lower": canon.Lower(c), "plain": canon.Plain(c),
			"upper": strings.ToUpper(canon.NFC(c))} {
			if got := lettersOf(folded); got != want {
				t.Fatalf("%U %s: %q, want %q", r, name, got, want)
			}
		}
	}
}

// TestFilterSkipsNothingHeld is T-2796: no text in which the search finds a value is left out before it, for values and texts of
// every kind and in both modes.
func TestFilterSkipsNothingHeld(t *testing.T) {
	const seed = 20
	r := rand.New(rand.NewPCG(seed, seed)) //nolint:gosec // a test
	pick := func(from []string) string { return from[r.IntN(len(from))] }
	values := []string{"+39 395 123 4567", "0039395 1234567", "06/1234567", "Stra\u00dfe 5, K\u00f6ln", "\u0130zmir", "\u0131\u015f\u0131k", "D\u2019Amico", "D' Amico",
		"Mar\u00eca", "Mari\u0301a", "\u1e9eein", "\u017fanto", "RSSMRA80A01H501U", "rssmra80a01h501u", "IT60 X054 2811 1010 0000 0123 456", "4111-1111-1111-1111",
		"anna.rossi@example.com", "ANNA+x@example.com", "\u041c\u0430\u0440\u0438\u044f", "\u0660\u0661\u0662\u0663\u0664\u0665\u0666", "\ud55c\uae00", "\u1112\u1161\u11ab", "\u738b", "--", "'", "a", "7",
		"\u03a3\u03bf\u03c6\u03cc\u03c2", "Via Roma 1", "\u212aelvin", "\u1fb3\u03b4", "\u03b1\u0345\u03b4", "\ufb01rma"}
	parts := append([]string{" ", "_", ":", "+", "%20", "%2B", "\\u0041", "\\n", "-", ".", ",", "/", "\n", "\u02bc", "\u00a0", "x", "39", "00", "\u0301", "\u2019", "'", "("}, values...)
	change := []func(string) string{strings.ToUpper, strings.ToLower, canon.Plain, canon.NFC, func(s string) string { return strings.ReplaceAll(s, " ", "") },
		func(s string) string { return strings.ReplaceAll(s, " ", ".") },
		func(s string) string { return strings.ReplaceAll(s, "'", "\u02bc") },
		func(s string) string { return strings.ReplaceAll(s, " ", " / ") }, func(s string) string { return s }}
	held := 0
	for range 60_000 {
		mode := canon.Mode(r.IntN(2)) //nolint:gosec // 0 or 1
		var known scope.Known
		known.Mode = mode
		written := ""
		for range 1 + r.IntN(3) {
			v := change[r.IntN(len(change))](pick(values))
			written = v
			name, kept := r.IntN(4) == 0, r.IntN(3) == 0
			key := canon.Form(v)
			if mode == canon.Exact {
				key = canon.NFC(v)
			} else if kept {
				key = canon.Written(v)
			}
			switch {
			case key == "":
			case name:
				known.Names = append(known.Names, key)
			default:
				known.Values = append(known.Values, scope.KnownValue{Ref: scope.Ref{Kind: scope.KindOther}, Key: key, AsWritten: kept})
			}
		}
		text := "<"
		if r.IntN(2) == 0 {
			text += change[r.IntN(len(change))](written) + " "
		}
		for range 1 + r.IntN(5) {
			text += change[r.IntN(len(change))](pick(parts))
		}
		text += ">"
		all := everyValue(newSearch(known), text)
		if len(all) > 0 {
			held++
		}
		if got := Holding(known)(text); !slices.Equal(got, all) && !sameSet(got, all) {
			t.Fatalf("mode %d, %+v in %q: %q, want %q", mode, known, text, got, all)
		}
	}
	if held < 5_000 {
		t.Errorf("only %d texts held a value: the test says little", held)
	}
}

func sameSet(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

// TestFilterSkips: a text without the letters of any value, or with them inside a longer word or number, is not searched.
func TestFilterSkips(t *testing.T) {
	f := filterOf(scope.Known{Names: []string{"rossi", "al"}, Values: []scope.KnownValue{{Ref: scope.Ref{Kind: scope.KindPhone}, Key: "3951234567"}}})
	for text, may := range map[string]bool{"<telefono 3337654321>": false, "<nome 5 Bianchi>": false, "<telefono 395 123 4567>": true,
		"<nome Rossini>": false, "<nome R\u00f3ssini>": true, "<telefono 39512345678>": false,
		"<telefono +393951234567>": false, "<telefono +39 3951234567>": true, "<name Alto>": false, "<nome5Rossi>": true, "<x%20Rossini>": true,
		"<name Al>": true, `<nome \u0052>`: true} {
		if f.hold(text) != may {
			t.Errorf("%q: %t", text, !may)
		}
	}
}
