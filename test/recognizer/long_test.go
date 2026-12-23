//go:build recognizer

package recognizer_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/pandokos/pandokos/test/recognizer/coverage"
)

func mustJSON(t *testing.T, b []byte, v any) {
	t.Helper()
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

// around is a text of about length characters with name starting at the character at.
func around(name string, at, length int) string {
	const filler = "la pratica resta aperta in attesa del documento richiesto e sara chiusa entro la settimana "
	text := []rune(strings.Repeat(filler, length/len(filler)+2))
	head := string(text[:at-7]) + " Sono "
	return head + " " + name + ", " + string(text[:max(length-at-len(name), 20)])
}

// TestT1897LongTexts is T-1897: the same text gives the same answer twice, a name is found at every offset around
// a cut, for parts of 400, 800 and 1,500 characters, and the coverage of the long set is reported for each.
func TestT1897LongTexts(t *testing.T) {
	image(t)
	rows := coverage.Corpus(t, "long", "F1")
	const name = "Maria Bianchi"
	for _, p := range [][2]int{{400, 80}, {800, 100}, {1500, 100}} {
		t.Run(fmt.Sprintf("%d_%d", p[0], p[1]), func(t *testing.T) {
			c := start(t, startOptions{Env: []string{"RECOGNIZER_PART_CHARS=" + strconv.Itoa(p[0]), "RECOGNIZER_PART_OVERLAP=" + strconv.Itoa(p[1])}})
			if size, overlap := c.parts(t); size != p[0] || overlap != p[1] {
				t.Fatalf("/v1/info says parts of %d/%d", size, overlap)
			}
			var offsets []int
			// Around the first cut and around the second.
			for _, cut := range []int{p[0], 2*p[0] - p[1]} {
				for at := cut - 100; at <= cut+40; at++ {
					offsets = append(offsets, at)
				}
			}
			missed := 0
			for from := 0; from < len(offsets); from += 12 {
				batch := offsets[from:min(from+12, len(offsets))]
				var texts []string
				for _, at := range batch {
					texts = append(texts, around(name, at, 3*p[0]))
				}
				a := c.analyze(t, texts...)
				for i, at := range batch {
					// around puts a space before the name.
					first := at - 7 + len(" Sono  ")
					last := first + utf8.RuneCountInString(name)
					covered := make([]bool, utf8.RuneCountInString(texts[i]))
					for _, s := range a.Results[i].Spans {
						for k := s.Start; s.Kind == "person" && s.Score >= .5 && k < s.End; k++ {
							covered[k] = true
						}
					}
					runes := []rune(texts[i])
					if string(runes[first:last]) != name {
						t.Fatalf("the test's offsets: %q", string(runes[first:last]))
					}
					for k := first; k < last; k++ {
						if unicode.IsLetter(runes[k]) && !covered[k] {
							missed++
							t.Logf("offset %d: not found", at)
							break
						}
					}
				}
			}
			if missed != 0 {
				t.Errorf("the name is missed at %d of %d offsets", missed, len(offsets))
			}
			long := strings.Repeat("Sono Maria Bianchi e abito in via Roma 5 a Milano. ", 200)
			if one, two := c.analyze(t, long), c.analyze(t, long); !reflect.DeepEqual(one, two) {
				t.Error("two answers for one text")
			}
			got := coverage.Score(rows, found(rows, c.live(t, rows)))
			byLength := map[string][]coverage.Row{}
			for _, r := range rows {
				n := utf8.RuneCountInString(r.Text)
				key := "about 1,500"
				switch {
				case n > 10000:
					key = "about 15,000"
				case n > 3500:
					key = "about 6,000"
				}
				byLength[key] = append(byLength[key], r)
			}
			text := got.String()
			answers := found(rows, c.live(t, rows))
			for _, key := range []string{"about 1,500", "about 6,000", "about 15,000"} {
				text += key + "\n" + coverage.Score(byLength[key], answers).String()
			}
			report(t, fmt.Sprintf("long texts, parts %d/%d", p[0], p[1]), text, got)
		})
	}
	if !slices.ContainsFunc(rows, func(r coverage.Row) bool { return utf8.RuneCountInString(r.Text) > 10000 }) || len(rows) < 60 {
		t.Errorf("the long set has %d texts, want 60 of 1,500, 6,000 and 15,000 characters", len(rows))
	}
}

// TestT1898MedicalAndAlphabets is T-1898: harmless words marked on the medical set are within its floor; names in
// four other writings give positions inside the text and whole words.
func TestT1898MedicalAndAlphabets(t *testing.T) {
	image(t)
	medical := coverage.Corpus(t, "medical", "F1")
	alphabets := coverage.Corpus(t, "alphabets", "F1")
	expected := coverage.ReadExpected(t)
	if expected.MedicalHarmless == nil {
		t.Fatal("expected.json has no medical_harmless_words (step F2 writes it)")
	}
	c := start(t, startOptions{})
	m := coverage.Score(medical, found(medical, c.live(t, medical)))
	if len(medical) < 300 || m.Names.Total != 0 {
		t.Errorf("the medical set: %d sentences with %d names", len(medical), m.Names.Total)
	}
	if m.Harmless > *expected.MedicalHarmless+10 {
		t.Errorf("%d harmless words on the medical set, floor %d", m.Harmless, *expected.MedicalHarmless+10)
	}
	answers := c.live(t, alphabets)
	rows := found(alphabets, answers)
	writings := map[string]*unicode.RangeTable{"Cyrillic": unicode.Cyrillic, "Greek": unicode.Greek, "Arabic": unicode.Arabic, "Han": unicode.Han}
	seen := map[string]bool{}
	for _, r := range alphabets {
		runes := []rune(r.Text)
		for name, table := range writings {
			if slices.ContainsFunc(runes, func(c rune) bool { return unicode.Is(table, c) }) {
				seen[name] = true
			}
		}
		for _, s := range append(slices.Clone(answers[r.ID]), rows[r.ID]...) {
			if s.Start < 0 || s.End <= s.Start || s.End > len(runes) {
				t.Fatalf("%s: span %+v outside the text", r.ID, s)
			}
		}
		for _, s := range rows[r.ID] {
			inside := func(i int) bool {
				return i > 0 && i < len(runes) && (unicode.IsLetter(runes[i-1]) && unicode.IsLetter(runes[i])) && !unicode.Is(unicode.Han, runes[i])
			}
			if inside(s.Start) || inside(s.End) {
				t.Errorf("%s: a finding cuts a word: %+v", r.ID, s)
			}
		}
	}
	a := coverage.Score(alphabets, rows)
	if len(alphabets) < 200 || len(seen) != len(writings) {
		t.Errorf("the alphabets set: %d messages in %d of the four writings", len(alphabets), len(seen))
	}
	report(t, "medical and alphabets", fmt.Sprintf("medical: %d harmless words\nalphabets\n%s%s", m.Harmless, a, byClass(a)),
		map[string]any{"medical_harmless_words": m.Harmless, "alphabets": a})
}
