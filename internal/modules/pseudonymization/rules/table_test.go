package rules

import (
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

// tableLists are lists small enough to read, in the format of the data files of the package names: with them the
// expected findings of the tables do not depend on the snapshot of the lists. Every expectation of these tables was
// computed with rules.find of experiments/pseudonymization and the same lists.
func tableLists(t *testing.T) *names.Lists {
	t.Helper()
	lines := func(s ...string) []byte { return []byte(strings.Join(s, "\n") + "\n") }
	l, err := names.Parse(
		lines("al\t1", "andrea\t1", "anna\t1", "bari\t1", "chiara\t1", "elena\t1", "gioia\t1", "li\t1", "luca\t1", "marco\t1", "maria\t1", "mario\t1", "rosa\t1", "sofia\t1"),
		lines("bianchi\t1", "conti\t1", "d amico\t1", "d angelo\t1", "de luca\t1", "dell olio\t1", "di stefano\t1", "ferrara\t1", "la rosa\t1", "porta\t1", "re\t1", "rossi\t1", "russo\t1", "serra\t1"),
		lines("bari", "como", "ferrara", "milano", "roma"),
		lines("amico\t900", "chiara\t350", "conti\t5000", "gioia\t2500", "luce\t50", "olio\t800", "porta\t4000", "rosa\t500", "serra\t100", "via\t9000", "villa\t400"),
	)
	if err != nil {
		t.Fatalf("names.Parse: %v (step C3 writes it)", err)
	}
	return l
}

// hinted is a span of the recognizer: the first place of sub in the text, with the score.
type hinted struct {
	sub   string
	score float64
}

// want is a finding: its text, the byte at which it starts and its kind.
type want struct {
	text  string
	start int
	kind  Kind
}

type ruleCase struct {
	text  string
	spans []hinted
	want  []want
}

func spansOf(t *testing.T, c ruleCase) []recognizer.Span {
	t.Helper()
	var out []recognizer.Span
	for _, h := range c.spans {
		i := strings.Index(c.text, h.sub)
		if i < 0 {
			t.Fatalf("%q is not in %q", h.sub, c.text)
		}
		out = append(out, recognizer.Span{Start: i, End: i + len(h.sub), Kind: recognizer.Person, Score: h.score})
	}
	return out
}

func checkCases(t *testing.T, l *names.Lists, cases []ruleCase) {
	t.Helper()
	for _, c := range cases {
		var got []want
		for _, f := range Find(c.text, spansOf(t, c), l) {
			if f.Start < 0 || f.End > len(c.text) || f.Start >= f.End {
				t.Fatalf("%q: a finding at %d to %d", c.text, f.Start, f.End)
			}
			got = append(got, want{c.text[f.Start:f.End], f.Start, f.Kind})
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("Find(%q, %v) = %v, want %v", c.text, c.spans, got, c.want)
		}
	}
}
