package psgateway

// The mark of a candidate through the cuts and the memory, and the count of the verdicts.

import (
	"slices"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

func TestTheMarkOfACandidate(t *testing.T) {
	similar := []recognizer.Candidate{{Start: 4, End: 7, Mark: recognizer.Similar}}
	got := within(textPart{start: 2, end: 10}, similar)
	if !slices.Equal(got, []recognizer.Candidate{{Start: 2, End: 5, Mark: recognizer.Similar}}) {
		t.Errorf("the candidate of a part: %+v", got)
	}
	// A similar place that no part holds has no verdict that makes a word.
	words := []recognizer.Candidate{{Start: 0, End: 9}, {Start: 0, End: 9, Mark: recognizer.Similar}}
	if v := joinVerdicts([]textPart{{0, 5}}, words, []recognizer.Result{{}}); !slices.Equal(v,
		[]recognizer.Verdict{recognizer.VerdictName, recognizer.VerdictNotAName}) {
		t.Errorf("verdicts of no part: %v", v)
	}

	m := newMemory(1<<20, time.Hour, time.Now)
	id := tenant.ID{1}
	q := partQuestion{text: "abcdefgh", candidates: []recognizer.Candidate{{Start: 0, End: 3}}}
	m.put(id, "d", q, recognizer.Result{Verdicts: []recognizer.Verdict{recognizer.VerdictName}})
	q.candidates = []recognizer.Candidate{{Start: 0, End: 3, Mark: recognizer.Similar}}
	if _, ok := m.get(id, "d", q); ok {
		t.Error("a question about a similar word has the answer of one about a known word")
	}
}

// T-2797: each verdict of an answer is counted with its mark, from memory too, and nothing else is told.
func TestVerdictsAreCounted(t *testing.T) {
	var counted []string
	s := &scripted{words: []string{"Ada"}, digest: "d", probed: "d"}
	r := over(s, RecognizerOptions{Judged: func(m recognizer.Mark, v recognizer.Verdict) {
		counted = append(counted, m.String()+" "+v.String())
	}})
	q := recognizer.Question{Texts: []string{"Ada e Bo"}, Candidates: [][]recognizer.Candidate{{
		{Start: 0, End: 3}, {Start: 6, End: 8, Mark: recognizer.Similar}}}}
	for range 2 {
		answered(t, r, tenant.ID{1}, q)
	}
	want := []string{"known name", "similar not_a_name", "known name", "similar not_a_name"}
	if !slices.Equal(counted, want) {
		t.Errorf("counted %q", counted)
	}
}
