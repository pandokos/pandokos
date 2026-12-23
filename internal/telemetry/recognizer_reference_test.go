package telemetry_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestRecognizerInTheReferences is T-1885: M90 to M92 are in the metrics reference with the closed values of the
// outcome, and the four lines of the recognizer are in the log reference with their level and fields.
func TestRecognizerInTheReferences(t *testing.T) {
	if !slices.Equal(telemetry.RecognizerOutcomes, recognizerOutcomes) {
		t.Errorf("telemetry.RecognizerOutcomes = %v, want %v", telemetry.RecognizerOutcomes, recognizerOutcomes)
	}
	rows := metricsRows(t)
	var outcomes string
	for name, want := range map[string][2]string{
		"pandokos.recognizer.up": {"M90", "G"}, "pandokos.recognizer.requests": {"M91", "C"}, "pandokos.recognizer.duration": {"M92", "H"},
	} {
		row := rows[name]
		if len(row) < 3 || row[1] != want[0] || row[2] != want[1] {
			t.Errorf("docs/reference/metrics.md: no row of %s as %s %s: %v", name, want[0], want[1], row)
			continue
		}
		outcomes += strings.Join(row, " ")
	}
	raw, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "docs", "reference", "metrics.md"))
	if err != nil {
		t.Fatal(err)
	}
	// The values are listed somewhere in the reference, in a passage that names the attribute.
	passage := ""
	for _, p := range strings.Split(string(raw), "\n") {
		if strings.Contains(p, "pandokos.recognizer.outcome") {
			passage += p + "\n"
		}
	}
	for _, v := range recognizerOutcomes {
		if !strings.Contains(passage, "`"+v+"`") {
			t.Errorf("docs/reference/metrics.md does not list %q as a value of pandokos.recognizer.outcome", v)
		}
	}

	raw, err = os.ReadFile(filepath.Join(testutil.RepoRoot(t), "docs", "reference", "logs.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	for message, want := range map[string]struct {
		level  string
		fields []string
	}{
		"recognizer available":      {"info", []string{"model", "model_digest", "contract"}},
		"recognizer unavailable":    {"warn", []string{"outcome"}},
		"recognizer model changed":  {"warn", []string{"model", "model_digest"}},
		"recognizer request failed": {"warn", []string{"request_id", "outcome", "status"}},
	} {
		at := regexp.MustCompile("(?m)^### `" + regexp.QuoteMeta(message) + "`\\s*$").FindStringIndex(doc)
		if at == nil {
			t.Errorf("docs/reference/logs.md has no row of %q", message)
			continue
		}
		section := doc[at[1]:]
		if i := strings.Index(section, "\n### "); i >= 0 {
			section = section[:i]
		}
		if !strings.Contains(section, "Level: "+want.level) {
			t.Errorf("%q: not %s", message, want.level)
		}
		for _, f := range want.fields {
			if !regexp.MustCompile("(?m)^Fields:.*`" + f + "`").MatchString(section) {
				t.Errorf("%q: no field %s", message, f)
			}
		}
	}
}
