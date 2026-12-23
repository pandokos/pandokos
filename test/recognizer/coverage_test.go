//go:build recognizer

package recognizer_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	client "github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/rules"
	"github.com/pandokos/pandokos/test/recognizer/coverage"
)

// live asks the recognizer for every text of rows with the product's client, and returns the spans of each in
// code points.
func (c *container) live(t *testing.T, rows []coverage.Row) map[string][]coverage.Span {
	t.Helper()
	u, err := url.Parse("http://" + c.API)
	if err != nil {
		t.Fatal(err)
	}
	cl := client.New(client.Options{Transport: http.DefaultTransport, Address: u, RequestTimeout: 2 * time.Minute, MaxRequestBytes: 1 << 20})
	out := map[string][]coverage.Span{}
	for from := 0; from < len(rows); {
		to, chars := from, 0
		for to < len(rows) && to-from < 64 && (to == from || chars+len([]rune(rows[to].Text)) <= 30000) {
			chars += len([]rune(rows[to].Text))
			to++
		}
		texts := make([]string, 0, to-from)
		for _, r := range rows[from:to] {
			texts = append(texts, r.Text)
		}
		a, err := cl.Analyze(context.Background(), texts)
		if err != nil {
			t.Fatalf("Analyze: %v", err)
		}
		for i, r := range a.Results {
			row := rows[from+i]
			spans := []coverage.Span{}
			for _, s := range r.Spans {
				start, end := coverage.CodePoints(row.Text, s.Start, s.End)
				spans = append(spans, coverage.Span{Start: start, End: end, Kind: string(s.Kind), Score: s.Score})
			}
			out[row.ID] = spans
		}
		from = to
	}
	return out
}

// found is what the Go rules find in each row, from the spans of the recognizer, in code points with score 1.
func found(rows []coverage.Row, answers map[string][]coverage.Span) map[string][]coverage.Span {
	lists := names.Load()
	out := map[string][]coverage.Span{}
	for _, row := range rows {
		var spans []client.Span
		for _, s := range answers[row.ID] {
			start, end := coverage.Bytes(row.Text, s.Start, s.End)
			spans = append(spans, client.Span{Start: start, End: end, Kind: client.Kind(s.Kind), Score: s.Score})
		}
		for _, f := range rules.Find(row.Text, spans, lists) {
			start, end := coverage.CodePoints(row.Text, f.Start, f.End)
			out[row.ID] = append(out[row.ID], coverage.Span{Start: start, End: end, Kind: string(f.Kind), Score: 1})
		}
	}
	return out
}

func byClass(t coverage.Table) string {
	keys := make([]string, 0, len(t.ByClass))
	for k := range t.ByClass {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		c := t.ByClass[k]
		fmt.Fprintf(&b, "  %-30s %d of %d, at least %.1f%%\n", k, c.Covered, c.Total, 100*coverage.Low(c.Covered, c.Total))
	}
	return b.String()
}

// parts is the key of the report for the parameters of the container.
func (c *container) parts(t *testing.T) (size, overlap int) {
	t.Helper()
	status, _, body, err := call(http.DefaultClient, "GET", "http://"+c.API+"/v1/info", nil, nil)
	if err != nil || status != 200 {
		t.Fatalf("/v1/info: %d %v", status, err)
	}
	var info struct {
		Parameters struct {
			PartChars   int `json:"part_chars"`
			PartOverlap int `json:"part_overlap"`
		} `json:"parameters"`
	}
	mustJSON(t, body, &info)
	return info.Parameters.PartChars, info.Parameters.PartOverlap
}

// TestT1895Holdout is T-1895: the coverage of the holdout from the live answers and the Go rules is within the
// floors, and the drift from the recorded answers is reported.
func TestT1895Holdout(t *testing.T) {
	image(t)
	rows := coverage.Corpus(t, "holdout", "C2")
	expected := coverage.ReadExpected(t)
	recorded := coverage.Spans(t, filepath.Join(coverage.Recorded(t), "holdout.jsonl.gz"), "C2")
	c := start(t, startOptions{})
	answers := c.live(t, rows)
	got := coverage.Score(rows, found(rows, answers))
	alone := coverage.Score(rows, answers)
	drift := 0
	for _, r := range rows {
		same := slices.EqualFunc(answers[r.ID], recorded[r.ID], func(a, b coverage.Span) bool {
			return a.Start == b.Start && a.End == b.End && a.Kind == b.Kind
		})
		if !same {
			drift++
		}
	}
	size, overlap := c.parts(t)
	report(t, fmt.Sprintf("holdout, parts %d/%d", size, overlap),
		fmt.Sprintf("with the rules\n%s%salone\n%stexts whose spans differ from the recorded ones: %d of %d", got, byClass(got), alone, drift, len(rows)),
		map[string]any{"rules": got, "alone": alone, "drift": drift})
	if got.Names.Covered < expected.Names.Covered-3 || got.Addresses.Covered < expected.Addresses.Covered-3 || got.Harmless > expected.Harmless+10 {
		t.Errorf("below the floors: %swant at least %d names, %d addresses and at most %d harmless words",
			got, expected.Names.Covered-3, expected.Addresses.Covered-3, expected.Harmless+10)
	}
}

// TestT1896Final is T-1896: the table of the final set and the verdict of the gate on the names. The target is a
// lower end of 95%; over 90% is accepted. After the verdict, the counts stay within the floors of those measured.
func TestT1896Final(t *testing.T) {
	image(t)
	rows := coverage.Corpus(t, "final", "F1")
	c := start(t, startOptions{})
	got := coverage.Score(rows, found(rows, c.live(t, rows)))
	if got.Names.Total < 1000 || got.Addresses.Total < 1000 {
		t.Errorf("the final set has %d names and %d addresses, want at least 1,000 of each", got.Names.Total, got.Addresses.Total)
	}
	low := coverage.Low(got.Names.Covered, got.Names.Total)
	verdict := "below 90%: the gate is missed"
	switch {
	case low >= .95:
		verdict = "the target of 95% is met"
	case low > .90:
		verdict = "over 90%: accepted"
	}
	size, overlap := c.parts(t)
	report(t, fmt.Sprintf("final set, parts %d/%d", size, overlap),
		fmt.Sprintf("%s%slower end of the names %.1f%%: %s", got, byClass(got), 100*low, verdict),
		map[string]any{"table": got, "lower_end_names": low, "verdict": verdict})
	// The floors come from the counts measured at the closing of the sprint, with the margins of T-1895.
	measured := coverage.ReadExpected(t).Final
	if measured == nil {
		t.Fatal("expected.json has no counts of the final set")
	}
	if got.Names.Covered < measured.Names.Covered-3 || got.Addresses.Covered < measured.Addresses.Covered-3 || got.Harmless > measured.Harmless+10 {
		t.Errorf("below the floors: %swant at least %d names, %d addresses and at most %d harmless words",
			got, measured.Names.Covered-3, measured.Addresses.Covered-3, measured.Harmless+10)
	}
}
