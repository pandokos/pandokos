package psgateway

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

// whole reports whether one part holds text[from:to] with something that is not a space before and after it,
// unless the text itself starts or ends there.
func whole(text string, parts []textPart, from, to int) bool {
	for _, p := range parts {
		s := text[p.start:p.end]
		if from < p.start || to > p.end {
			continue
		}
		if (p.start == 0 || strings.TrimSpace(s[:from-p.start]) != "") && (p.end == len(text) || strings.TrimSpace(s[to-p.start:]) != "") {
			return true
		}
	}
	return false
}

func TestCut(t *testing.T) {
	for name, text := range map[string]string{
		"words":                  strings.Repeat("parola breve ", 4000),
		"multi-byte words":       strings.Repeat("città però 𝔘𝔫 ", 4000),
		"no space":               strings.Repeat("漢字仮名", 9000),
		"one space at the start": " " + strings.Repeat("é", 45000),
		"only spaces":            strings.Repeat(" ", 45000),
		"invalid bytes":          strings.Repeat("\xff\xfe ", 9000),
		"long words":             strings.Repeat(strings.Repeat("a", 700)+" ", 50),
	} {
		parts := cut(text)
		if len(parts) < 2 || parts[0].start != 0 || parts[len(parts)-1].end != len(text) {
			t.Fatalf("%s: %d parts that do not cover the text", name, len(parts))
		}
		for i, p := range parts {
			if n := utf8.RuneCountInString(text[p.start:p.end]); n > batchChars || n == 0 {
				t.Errorf("%s: part %d has %d characters", name, i, n)
			}
			if utf8.ValidString(text) && !utf8.ValidString(text[p.start:p.end]) {
				t.Errorf("%s: part %d cuts a character", name, i)
			}
			if i > 0 && (p.start <= parts[i-1].start || p.start >= parts[i-1].end) {
				t.Errorf("%s: part %d does not overlap the one before", name, i)
			}
		}
		// Every run of cutOverlap characters is whole in one part, so no name is lost.
		var starts []int
		for i := range text {
			starts = append(starts, i)
		}
		starts = append(starts, len(text))
		if strings.TrimSpace(text) == "" {
			continue
		}
		for i := 0; i+cutOverlap < len(starts); i += 7 {
			from, to := starts[i], starts[i+cutOverlap]
			if name == "only spaces" || name == "one space at the start" && from == 0 {
				continue
			}
			if !whole(text, parts, from, to) {
				t.Fatalf("%s: the run at byte %d is whole in no part", name, from)
			}
		}
	}
	if p := cut("short"); len(p) != 1 || p[0] != (textPart{0, 5}) {
		t.Error("a short text is cut")
	}
	if p := cut(strings.Repeat("é", batchChars)); len(p) != 1 {
		t.Error("a text of the size of a batch is cut")
	}
}

// Parts begin at a word where the text has spaces.
func TestCutAtWhiteSpace(t *testing.T) {
	text := strings.Repeat("alfa beta gamma ", 3000)
	for _, p := range cut(text)[1:] {
		if text[p.start-1] != ' ' {
			t.Errorf("a part begins inside a word at %d", p.start)
		}
	}
}

// A long text that grows at its end is cut as before, so what is remembered of it still serves.
func TestCutIsStable(t *testing.T) {
	text := strings.Repeat("alfa beta gamma ", 3000)
	before, after := cut(text), cut(text+strings.Repeat("delta ", 2000))
	for i := range len(before) - 1 {
		if before[i] != after[i] {
			t.Errorf("part %d moved", i)
		}
	}
}

// The size of a batch: a batch of this many characters is answered in a few seconds on the cores that were measured.
func TestSizes(t *testing.T) {
	if batchChars != 3_000 || cutOverlap != 200 {
		t.Error(batchChars, cutOverlap)
	}
}

// twoParts is a text cut in two that share its middle: "aaaa bbbb " and "bbbb cccc".
const twoParts = "aaaa bbbb cccc"

var theTwo = []textPart{{0, 10}, {5, 14}}

// T-2751: a candidate goes to every part that holds it whole, as offsets of the part.
func TestCandidatesAreCutWithTheirText(t *testing.T) {
	candidates := []recognizer.Candidate{{Start: 0, End: 4}, {Start: 5, End: 9}, {Start: 8, End: 12}, {Start: 10, End: 14}}
	for i, want := range [][]recognizer.Candidate{
		{{Start: 0, End: 4}, {Start: 5, End: 9}},
		{{Start: 0, End: 4}, {Start: 3, End: 7}, {Start: 5, End: 9}},
	} {
		if got := within(theTwo[i], candidates); !slices.Equal(got, want) {
			t.Errorf("part %d: %v", i, got)
		}
	}
	if got := within(textPart{0, 4}, candidates[1:]); len(got) != 0 {
		t.Errorf("a part with none: %v", got)
	}
}

// T-2751: a finding at a cut comes from the part that holds it whole; two that overlap become one, with the kind
// of the longer, and of a person and another kind with the other kind, so that all of both is replaced. A canonical
// form stays only when the finding covers what the form was read from, and no more.
func TestJoinFindings(t *testing.T) {
	// "bbbb" ends the first part: the second holds it with something around it, and its finding alone is kept.
	got := join(twoParts, []textPart{{0, 9}, {2, 14}}, nil, []recognizer.Result{
		{Findings: []recognizer.Finding{{Start: 5, End: 9, Kind: "place"}}},
		{Findings: []recognizer.Finding{{Start: 3, End: 7, Kind: "address"}}},
	})
	if !reflect.DeepEqual(got, recognizer.Result{Findings: []recognizer.Finding{{Start: 5, End: 9, Kind: "address"}}}) {
		t.Errorf("at a cut: %+v", got)
	}
	part := func(start, end int) recognizer.Part {
		return recognizer.Part{Start: start, End: end, Role: recognizer.Family, Canonical: "B"}
	}
	// Each finding is given as offsets of its part; the second part starts at byte 5.
	finding := func(start, end int, kind, canonical string, parts ...recognizer.Part) recognizer.Finding {
		return recognizer.Finding{Start: start, End: end, Kind: kind, Canonical: canonical, Parts: parts}
	}
	// One that lost the form a rule verified is marked as verified.
	verifiedAt := func(f recognizer.Finding) recognizer.Finding {
		f.Verified = true
		return f
	}
	for what, x := range map[string]struct{ first, second, want recognizer.Finding }{
		"a person, the longer, and another kind": {
			finding(2, 8, "place", "SHORT"), finding(1, 9, "person", "", part(1, 4), part(5, 9)),
			verifiedAt(finding(2, 14, "place", "")),
		},
		"a person, the shorter, and another kind": {
			finding(0, 9, "address", "LONG"), finding(1, 7, "person", "", part(1, 4)),
			verifiedAt(finding(0, 12, "address", "")),
		},
		"a person that starts first, the shorter": {
			finding(4, 8, "person", "", part(4, 8)), finding(1, 9, "address", ""),
			finding(4, 14, "address", ""),
		},
		"another kind that covers the person": {
			finding(1, 9, "person", "", part(5, 9)), finding(0, 9, "place", "SHORT"),
			verifiedAt(finding(1, 14, "place", "")),
		},
		"the form of all that is covered": {
			finding(2, 10, "phone", "WHOLE"), finding(0, 4, "place", ""),
			finding(2, 10, "phone", "WHOLE"),
		},
		"the form of a part of what is covered": {
			finding(2, 8, "phone", "SHORT"), finding(1, 9, "phone", "LONG"),
			verifiedAt(finding(2, 14, "phone", "")),
		},
	} {
		got := join(twoParts, theTwo, nil, []recognizer.Result{
			{Findings: []recognizer.Finding{x.first}}, {Findings: []recognizer.Finding{x.second}},
		})
		if want := (recognizer.Result{Findings: []recognizer.Finding{x.want}}); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v", what, got)
		}
	}
	// What one part alone gives is copied.
	one := recognizer.Result{Findings: []recognizer.Finding{{Start: 0, End: 4, Kind: "person", Parts: []recognizer.Part{part(0, 4)}}},
		Verdicts: []recognizer.Verdict{recognizer.VerdictNotAName}}
	got = join("aaaa", []textPart{{0, 4}}, []recognizer.Candidate{{Start: 0, End: 4}}, []recognizer.Result{one})
	if !reflect.DeepEqual(got, one) {
		t.Errorf("one part: %+v", got)
	}
}

// T-2751: of two verdicts on one word the one that protects wins, and a word that no part judged is a name.
func TestJoinVerdicts(t *testing.T) {
	const name, misspelled, not = recognizer.VerdictName, recognizer.VerdictMisspelled, recognizer.VerdictNotAName
	candidates := []recognizer.Candidate{{Start: 0, End: 4}, {Start: 5, End: 9}, {Start: 3, End: 12}, {Start: 10, End: 14}}
	// The first part holds the candidates 0 and 1, the second 1 and 3; the candidate 2 is whole in neither.
	for _, x := range []struct {
		first, second []recognizer.Verdict
		shared        recognizer.Verdict
	}{
		{[]recognizer.Verdict{not, not}, []recognizer.Verdict{name, not}, name},
		{[]recognizer.Verdict{not, name}, []recognizer.Verdict{not, not}, name},
		{[]recognizer.Verdict{not, not}, []recognizer.Verdict{misspelled, not}, misspelled},
		{[]recognizer.Verdict{not, not}, []recognizer.Verdict{not, not}, not},
	} {
		got := join(twoParts, theTwo, candidates, []recognizer.Result{{Verdicts: x.first}, {Verdicts: x.second}})
		if want := []recognizer.Verdict{not, x.shared, name, not}; !slices.Equal(got.Verdicts, want) {
			t.Errorf("%v and %v: %v", x.first, x.second, got.Verdicts)
		}
	}
}

// Two persons that overlap at a cut become one with the words of both, so that no name that either found stays in
// the text. A word that one of them calls a title and the other a name is a name.
func TestJoinPersons(t *testing.T) {
	part := func(start, end int, role recognizer.Role) recognizer.Part {
		return recognizer.Part{Start: start, End: end, Role: role}
	}
	person := func(start, end int, parts ...recognizer.Part) recognizer.Result {
		return recognizer.Result{Findings: []recognizer.Finding{{Start: start, End: end, Kind: "person", Parts: parts}}}
	}
	got := join(twoParts, theTwo, nil, []recognizer.Result{
		person(0, 9, part(0, 4, recognizer.Given), part(5, 9, recognizer.Title)),
		person(0, 9, part(0, 4, recognizer.Family), part(5, 9, recognizer.Family)),
	})
	want := person(0, 14, part(0, 4, recognizer.Given), part(5, 9, recognizer.Family), part(10, 14, recognizer.Family))
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
}

// What overlaps a finding that a rule verified, at a cut, keeps the mark that it was verified when the canonical form
// does not cover the whole: where a text is never changed, it still refuses.
func TestJoinKeepsWhatWasVerified(t *testing.T) {
	const text = "aaaa bbbb cccc"
	verified := recognizer.Finding{Start: 2, End: 9, Kind: "phone", Canonical: "x"}
	longer := recognizer.Finding{Start: 3, End: 12, Kind: "phone"} // of the second part, which starts at 2
	for name, results := range map[string][]recognizer.Result{
		"the verified one first": {{Findings: []recognizer.Finding{verified}}, {Findings: []recognizer.Finding{longer}}},
		"the verified one second": {{Findings: []recognizer.Finding{{Start: 2, End: 9, Kind: "phone"}}},
			{Findings: []recognizer.Finding{{Start: 3, End: 12, Kind: "phone", Canonical: "x"}}}},
	} {
		got := join(text, []textPart{{0, 9}, {2, 14}}, nil, results).Findings
		if len(got) != 1 || got[0].Canonical != "" || !got[0].Verified {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
