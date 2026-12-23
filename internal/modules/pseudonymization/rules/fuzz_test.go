package rules

import (
	"math"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

// TestLongTexts is T-1871, first half: 100,000 characters take less than a second (longTextLimit), whatever they are, and the
// names and addresses at their end are found as those at their start.
func TestLongTexts(t *testing.T) {
	const size = 100_000
	fill := func(s string) string { return strings.Repeat(s, size/utf8.RuneCountInString(s)+1) }
	lists := names.Load()
	sentence := "Il signor Mario Rossi abita in via Roma 12, 20100 Milano. "
	for name, c := range map[string]struct {
		text  string
		least int // findings
	}{
		"sentences":                   {fill(sentence), 6 * size / utf8.RuneCountInString(sentence)},
		"street words without number": {fill("via ") + " in via Roma 12", 3},
		"street and words":            {fill("via a b c d e f g ") + " in via Roma 12", 3},
		"capitals after a street":     {"Via " + fill("Aa ") + "12", 1000},
		"titles":                      {fill("dott. sig. ") + " sig. Verdi", 1},
		"apostrophes":                 {fill("d'") + " sig. Verdi", 1},
		"one long word":               {fill("a") + " sig. Verdi", 1},
		"numbers":                     {fill("12 / ") + " via Roma 12", 3},
		"particles":                   {fill("de la ") + " sig. Verdi", 1},
	} {
		// The best of three: other work on the machine makes one measure long.
		var got []Finding
		d := time.Duration(math.MaxInt64)
		for range 3 {
			start := time.Now()
			got = Find(c.text, nil, lists)
			if d = min(d, time.Since(start)); d <= longTextLimit {
				break
			}
		}
		if d > longTextLimit {
			t.Errorf("%s: %s for %d characters", name, d, utf8.RuneCountInString(c.text))
		}
		if len(got) < c.least {
			t.Errorf("%s: %d findings, want at least %d", name, len(got), c.least)
		}
	}
}

// FuzzFind is T-1871, second half: Find never panics, returns sorted findings inside the text that do not overlap,
// and keeps every word of letters that the recognizer marked.
func FuzzFind(f *testing.F) {
	for _, s := range []string{
		"", "Sono Maria Bianchi, abito in via Roma 12, 20100 Milano (MI).", "il sig. D'Angelo e Lo Greco", "VIA DEI MILLE 3/B",
		"😀 Mario\u0301 Rossi\r\n\t20/3", "nome: \u00a0 cognome:", "c.so n. 1 bis scala 2 int. 3 2° piano", "x",
	} {
		f.Add(s, 0, len(s), 0.9)
		f.Add(s, len(s)/3, len(s)/2, 0.2)
	}
	lists := names.Load()
	letter := func(r rune) bool { return r < utf8.RuneSelf && unicode.IsLetter(r) }
	wordRune := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_' }
	f.Fuzz(func(t *testing.T, text string, from, to int, score float64) {
		if !utf8.ValidString(text) || len(text) > 4096 {
			t.Skip()
		}
		var spans []recognizer.Span
		if from >= 0 && from < to && to <= len(text) && utf8.ValidString(text[:from]) && utf8.ValidString(text[:to]) && score >= 0 && score <= 1 {
			spans = []recognizer.Span{{Start: from, End: to, Kind: recognizer.Person, Score: score}}
		}
		got := Find(text, spans, lists)
		end := 0
		for _, g := range got {
			if g.Start < end || g.End <= g.Start || g.End > len(text) {
				t.Fatalf("%q: findings %v: %d to %d is out of order or out of the text", text, got, g.Start, g.End)
			}
			if !utf8.ValidString(text[g.Start:g.End]) {
				t.Fatalf("%q: %d to %d cuts a rune", text, g.Start, g.End)
			}
			if g.Kind != Name && g.Kind != Address {
				t.Fatalf("%q: kind %q", text, g.Kind)
			}
			end = g.End
		}
		if len(spans) == 0 || score < 0.5 {
			return
		}
		// Every word of ASCII letters that the span touches is kept, whole.
		for i := 0; i < len(text); {
			r, n := utf8.DecodeRuneInString(text[i:])
			if !wordRune(r) {
				i += n
				continue
			}
			j, letters := i, true
			for j < len(text) {
				r, n := utf8.DecodeRuneInString(text[j:])
				if !wordRune(r) {
					break
				}
				letters = letters && letter(r)
				j += n
			}
			if letters && i < to && j > from {
				kept := false
				for _, g := range got {
					kept = kept || g.Start == i && g.End == j
				}
				if !kept {
					t.Fatalf("%q: the recognizer marked %q and Find does not return it: %v", text, text[i:j], got)
				}
			}
			i = j
		}
	})
}
