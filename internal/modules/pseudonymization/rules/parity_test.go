package rules

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/test/recognizer/coverage"
)

// found runs Find on every row, with the recorded answers when there are any, and gives the findings in code
// points, as the golden files hold them.
func found(rows []coverage.Row, answers map[string][]coverage.Span) map[string][]coverage.Span {
	lists := names.Load()
	out := map[string][]coverage.Span{}
	for _, row := range rows {
		var spans []recognizer.Span
		for _, s := range answers[row.ID] {
			from, to := coverage.Bytes(row.Text, s.Start, s.End)
			spans = append(spans, recognizer.Span{Start: from, End: to, Kind: recognizer.Kind(s.Kind), Score: s.Score})
		}
		for _, f := range Find(row.Text, spans, lists) {
			from, to := coverage.CodePoints(row.Text, f.Start, f.End)
			out[row.ID] = append(out[row.ID], coverage.Span{Start: from, End: to, Kind: string(f.Kind), Score: 1})
		}
	}
	return out
}

func golden(t *testing.T, name string) map[string][]coverage.Span {
	t.Helper()
	return coverage.Spans(t, filepath.Join("testdata", "parity", name+".golden.jsonl.gz"), "C2")
}

// compare reports how many texts differ from the golden file, and the first of them.
func compare(t *testing.T, rows []coverage.Row, got, want map[string][]coverage.Span) {
	t.Helper()
	differ := 0
	for _, row := range rows {
		if _, ok := want[row.ID]; !ok {
			t.Fatalf("the golden file has no line for %s", row.ID)
		}
		if !slices.Equal(got[row.ID], want[row.ID]) {
			if differ++; differ <= 5 {
				t.Errorf("%s %q:\n got %v\nwant %v", row.ID, row.Text, got[row.ID], want[row.ID])
			}
		}
	}
	if differ > 0 {
		t.Errorf("%d of %d texts differ from the prototype", differ, len(rows))
	}
}

// TestParity is T-1868: on the recorded answers of the recognizer, Find returns exactly what rules.find of the
// prototype returned, as the golden files hold it.
func TestParity(t *testing.T) {
	for set, atLeast := range map[string]int{"tuning": 2773, "holdout": 2767, "structured": 400, "edge": 2000} {
		t.Run(set, func(t *testing.T) {
			rows := coverage.Corpus(t, set, "C2")
			if len(rows) < atLeast {
				t.Fatalf("%d texts in the set, want at least %d", len(rows), atLeast)
			}
			answers := coverage.Spans(t, filepath.Join(coverage.Recorded(t), set+".jsonl.gz"), "C2")
			for _, row := range rows {
				if _, ok := answers[row.ID]; !ok {
					t.Fatalf("no recorded answer for %s", row.ID)
				}
			}
			compare(t, rows, found(rows, answers), golden(t, set))
		})
	}
}

// TestNoRecognizer is T-1872: with no span at all, the rules and the lists alone give on the holdout what the
// prototype gave.
func TestNoRecognizer(t *testing.T) {
	rows := coverage.Corpus(t, "holdout", "C2")
	want := golden(t, "holdout-nospans")
	got := found(rows, nil)
	compare(t, rows, got, want)
	a, b := coverage.Score(rows, got), coverage.Score(rows, want)
	if a.Names != b.Names || a.Addresses != b.Addresses || a.Harmless != b.Harmless {
		t.Errorf("counts\n%s\nthe golden file\n%s", a, b)
	}
	if a.Names.Covered == 0 || a.Addresses.Covered == 0 {
		t.Errorf("nothing covered:\n%s", a)
	}
}

// TestHoldoutCoverage is T-1873: the coverage of the holdout, from the recorded answers and the Go rules, is that of
// the prototype.
func TestHoldoutCoverage(t *testing.T) {
	rows := coverage.Corpus(t, "holdout", "C2")
	answers := coverage.Spans(t, filepath.Join(coverage.Recorded(t), "holdout.jsonl.gz"), "C2")
	got := coverage.Score(rows, found(rows, answers))
	t.Logf("holdout, recorded answers and rules:\n%s", got)
	want := coverage.Score(rows, golden(t, "holdout"))
	expected := coverage.ReadExpected(t)
	if got.Names.Total != 1282 || got.Addresses.Total != 999 {
		t.Errorf("the holdout has %d names and %d addresses, want 1282 and 999", got.Names.Total, got.Addresses.Total)
	}
	for _, w := range []coverage.Table{want, expected.Table} {
		if got.Names != w.Names || got.Addresses != w.Addresses || got.Harmless != w.Harmless {
			t.Errorf("counts\n%s\nwant\n%s", got, w)
		}
	}
}
