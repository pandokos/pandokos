//go:build recognizer2

package recognizer2_test

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/pandokos/pandokos/test/recognizer2/score"
)

var wordForm = regexp.MustCompile(`[\p{L}\p{N}]+`)

// ordinary are the uses, outside every value, of the words that are a name of a person elsewhere in the same texts and
// are also ordinary words, as known candidates.
func ordinary(rows []score.Row) [][]candidate {
	names := map[string]bool{}
	for _, r := range rows {
		text := []rune(r.Text)
		for _, e := range r.Entities {
			if e.Label != "person" || !slices.Contains(e.Tags, "word") && !slices.Contains(e.Tags, "surname-word") {
				continue
			}
			for _, p := range e.Parts {
				names[strings.ToLower(string(text[p.Start:p.End]))] = true
			}
		}
	}
	out := make([][]candidate, len(rows))
	for i, r := range rows {
		out[i] = []candidate{}
		for _, m := range wordForm.FindAllStringIndex(r.Text, -1) {
			if !names[strings.ToLower(r.Text[m[0]:m[1]])] {
				continue
			}
			a := len([]rune(r.Text[:m[0]]))
			b := a + len([]rune(r.Text[m[0]:m[1]]))
			if !slices.ContainsFunc(r.Entities, func(e score.Entity) bool { return e.Start < b && a < e.End }) {
				out[i] = append(out[i], candidate{a, b, "known"})
			}
		}
	}
	return out
}

// everyPart are the parts of the names of the texts, as known candidates.
func everyPart(rows []score.Row) [][]candidate {
	out := make([][]candidate, len(rows))
	for i, r := range rows {
		text := []rune(r.Text)
		out[i] = []candidate{}
		var parts []score.Part
		for _, e := range r.Entities {
			if e.Label == "person" {
				parts = append(parts, e.Parts...)
			}
		}
		slices.SortFunc(parts, func(a, b score.Part) int { return cmp.Compare(a.Start, b.Start) })
		past := 0
		for _, p := range parts {
			if p.Start >= past && slices.ContainsFunc(text[p.Start:p.End], unicode.IsLetter) {
				out[i] = append(out[i], candidate{p.Start, p.End, "known"})
				past = p.End
			}
		}
	}
	return out
}

// TestT2740Verdicts is T-2740: every part of a name as a known word is judged a name 99 times in 100 or more, in each
// language; and the share of ordinary uses of such words that are released. The log holds counts alone.
func TestT2740Verdicts(t *testing.T) {
	c := start(t, startOptions{})
	type count struct{ asked, said int }
	kept, released := map[string]*count{}, map[string]*count{}
	for _, language := range languageCodes {
		kept[language], released[language] = &count{}, &count{}
	}
	for _, pair := range pairs {
		language, country, _ := strings.Cut(pair, "-")
		rows := texts(t, pair+"-measure.jsonl")
		for _, x := range []struct {
			into       *count
			candidates [][]candidate
			verdict    string
		}{{kept[language], everyPart(rows), "name"}, {released[language], ordinary(rows), "not_a_name"}} {
			pointed, candidates := holding(rows, func(i int) []candidate { return x.candidates[i] })
			for i, r := range c.detailed(t, pointed, []string{"person"}, language, country, candidates) {
				if r.Verdicts == nil || len(*r.Verdicts) != len(candidates[i]) {
					t.Fatalf("%s: not a verdict for each candidate of text %d", pair, i)
				}
				for _, v := range *r.Verdicts {
					x.into.asked++
					if v == x.verdict {
						x.into.said++
					}
				}
			}
		}
	}
	c.running(t)
	var text strings.Builder
	data := map[string]map[string]float64{}
	for _, language := range languageCodes {
		k, r := kept[language], released[language]
		data[language] = map[string]float64{"kept": score.Percent(k.said, k.asked), "released": score.Percent(r.said, r.asked)}
		fmt.Fprintf(&text, "%s: %d names, %.2f kept; %d ordinary uses, %.1f released\n", language, k.asked, data[language]["kept"],
			r.asked, data[language]["released"])
		if k.asked == 0 || r.asked == 0 || 100*k.said < 99*k.asked {
			t.Errorf("%s: %d of %d names kept, %d ordinary uses", language, k.said, k.asked, r.asked)
		}
	}
	report(t, "T2740", text.String(), data)
	holdFloors(t, "verdicts", data)
}
