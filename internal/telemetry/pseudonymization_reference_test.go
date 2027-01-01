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

// TestPseudonymizationInTheReferences is T-1960: M93 to M98 are in the metrics reference with the closed values of
// their attributes, and the five lines of the module are in the log reference with their level and fields; no
// attribute of these metrics names a tenant.
func TestPseudonymizationInTheReferences(t *testing.T) {
	rows := metricsRows(t)
	for name, want := range map[string][2]string{
		"pandokos.pseudonymization.requests": {"M93", "C"}, "pandokos.pseudonymization.duration": {"M94", "H"},
		"pandokos.pseudonymization.values": {"M95", "C"}, "pandokos.pseudonymization.tokens": {"M96", "C"},
		"pandokos.pseudonymization.lock.wait": {"M97", "H"}, "pandokos.pseudonymization.retention.entries": {"M98", "C"},
	} {
		row := rows[name]
		if len(row) < 3 || row[1] != want[0] || row[2] != want[1] {
			t.Errorf("docs/reference/metrics.md: no row of %s as %s %s: %v", name, want[0], want[1], row)
			continue
		}
		if strings.Contains(strings.Join(row, " "), "tenant") {
			t.Errorf("%s: its row names a tenant", name)
		}
	}
	read := func(name string) string {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "docs", "reference", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	metrics := read("metrics.md")
	for attribute, values := range map[string][]string{
		"pandokos.pseudonymization.operation": {"protect", "restore", "check", "register", "remove", "erase", "retire"},
		"pandokos.pseudonymization.outcome":   {"ok", "invalid", "refused", "busy", "limit", "error"},
		"pandokos.pseudonymization.kind":      {"name", "text"},
		"pandokos.pseudonymization.value":     {"known", "new"},
		"pandokos.pseudonymization.token":     {"restored", "unknown", "incomplete", "near", "nested"},
	} {
		passage := ""
		for _, line := range strings.Split(metrics, "\n") {
			if strings.Contains(line, "`"+attribute+"`") {
				passage += line + "\n"
			}
		}
		for _, v := range values {
			if !strings.Contains(passage, "`"+v+"`") {
				t.Errorf("docs/reference/metrics.md does not list %q as a value of %s", v, attribute)
			}
		}
	}

	logs := read("logs.md")
	for message, want := range map[string]struct {
		level  string
		fields []string
	}{
		"pseudonymization refused":           {"warn", []string{"request_id", "operation", "code", "recognizer_outcome"}},
		"pseudonymization write repeated":    {"warn", []string{"request_id", "constraint"}},
		"pseudonymization entry unreadable":  {"error", []string{"request_id", "cause"}},
		"pseudonymization retention applied": {"info", []string{"entries", "scopes", "tenants"}},
		"pseudonymization retention failing": {"warn", []string{"error_class", "sqlstate", "failures"}},
	} {
		at := regexp.MustCompile("(?m)^### `" + regexp.QuoteMeta(message) + "`\\s*$").FindStringIndex(logs)
		if at == nil {
			t.Errorf("docs/reference/logs.md has no row of %q", message)
			continue
		}
		section := logs[at[1]:]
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

// TestPseudonymizationPoliciesInTheReferences is T-2010: M99 is in the metrics reference with the closed values of its
// attribute and names no tenant, and the two lines of the policies are in the log reference with their level and
// fields.
func TestPseudonymizationPoliciesInTheReferences(t *testing.T) {
	row := metricsRows(t)["pandokos.pseudonymization.findings"]
	if len(row) < 3 || row[1] != "M99" || row[2] != "C" || strings.Contains(strings.Join(row, " "), "tenant") {
		t.Errorf("docs/reference/metrics.md: the row of the findings is %v", row)
	}
	read := func(name string) string {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "docs", "reference", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	passage := ""
	for _, line := range strings.Split(read("metrics.md"), "\n") {
		if strings.HasPrefix(line, "| `pandokos.pseudonymization.stage`") {
			passage = line
		}
	}
	if slices.Contains(telemetry.PseudonymizationStages, "ordinary_left") {
		t.Error("no stage counts the ordinary words left: nothing leaves a known word for being ordinary")
	}
	for _, v := range []string{"known", "custom", "term", "recognizer", "allowed"} {
		if !strings.Contains(passage, "`"+v+"`") {
			t.Errorf("docs/reference/metrics.md does not list %q as a stage", v)
		}
	}
	logs := read("logs.md")
	for message, want := range map[string]struct {
		level  string
		fields []string
	}{
		"pseudonymization policy unusable": {"error", []string{"request_id", "cause"}},
		"pseudonymization policy weakened": {"info", []string{"request_id", "operation", "weakened"}},
	} {
		at := regexp.MustCompile("(?m)^### `" + regexp.QuoteMeta(message) + "`\\s*$").FindStringIndex(logs)
		if at == nil {
			t.Errorf("docs/reference/logs.md has no row of %q", message)
			continue
		}
		section := logs[at[1]:]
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

// Every reason the gateway refuses a call with is a value of the metric: none is counted as another. The five of a
// policy that cannot be used are those of policy.Usable, the two of a header those of the gateway.
func TestPseudonymizationReasonsOfTheGateway(t *testing.T) {
	for _, reason := range []string{"label_reserved", "recognizer_not_configured", "recognizer_unavailable", "kind_unknown",
		"country_required", "language", "country"} {
		if !slices.Contains(telemetry.PseudonymizationReasons, reason) {
			t.Errorf("the reason %q is counted as another", reason)
		}
	}
}
