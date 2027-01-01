//go:build recognizer2

package recognizer2_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/recognizer/coverage"
	"github.com/pandokos/pandokos/test/recognizer2/score"
)

// TestT2734Italian is T-2734: the two Italian sets of the recognizer of v0.7, asked for names and addresses and scored
// by its scorer. Names and addresses are within one point of v0.7; the harmless words are reported beside its own.
func TestT2734Italian(t *testing.T) {
	c := start(t, startOptions{})
	var text strings.Builder
	data := map[string]coverage.Table{}
	for _, set := range []struct {
		name string
		// The values of the set, the least covered that is within one point of v0.7, and what v0.7 covers and marks.
		names, addresses                [2]int // total, least
		v07Names, v07Addresses, v07Word int
	}{
		{"final", [2]int{1090, 1022}, [2]int{1100, 1054}, 1032, 1065, 277},
		{"holdout", [2]int{1282, 1216}, [2]int{999, 977}, 1228, 986, 132},
	} {
		rows := coverage.Corpus(t, set.name, "T-2734")
		all := make([]string, len(rows))
		for i, r := range rows {
			all[i] = r.Text
		}
		spans := map[string][]coverage.Span{}
		for i, findings := range c.findings(t, all, []string{"person", "address"}, "it", "IT") {
			spans[rows[i].ID] = covering(findings)
		}
		got := coverage.Score(rows, spans)
		data[set.name] = got
		fmt.Fprintf(&text, "%s\n%s", set.name, got)
		fmt.Fprintf(&text, "v0.7: names %d, addresses %d, harmless words %d; the gate: names %d, addresses %d\n",
			set.v07Names, set.v07Addresses, set.v07Word, set.names[1], set.addresses[1])
		for _, x := range []struct {
			what string
			got  coverage.Count
			want [2]int
		}{{"names", got.Names, set.names}, {"addresses", got.Addresses, set.addresses}} {
			if x.got.Total != x.want[0] {
				t.Errorf("%s: %d %s, the set of the gate has %d", set.name, x.got.Total, x.what, x.want[0])
			}
			if x.got.Covered < x.want[1] {
				t.Errorf("%s: %d %s covered, the gate asks for %d", set.name, x.got.Covered, x.what, x.want[1])
			}
		}
	}
	c.running(t)
	report(t, "T2734", text.String(), data)
}

// covering are the findings as spans of the scorer of v0.7, which counts those with a score of at least .5.
func covering(findings []score.Finding) []coverage.Span {
	out := []coverage.Span{}
	for _, f := range findings {
		out = append(out, coverage.Span{Start: f.Start, End: f.End, Kind: f.Kind, Score: 1})
	}
	return out
}
