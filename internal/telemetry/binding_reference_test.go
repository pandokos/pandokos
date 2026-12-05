package telemetry_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestBindingInTheReference is T-1362: the five reasons of the binding and the attribute pandokos.authn.binding
// are in the metric reference (the attribute with the values certificate and none, in the row of M17); certificate
// is no kind of credential any more, and the six reasons of the certificate credential are gone; M76 and M77 stay;
// and the instrument exports the attribute for the accepted tokens only.
func TestBindingInTheReference(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "docs", "reference", "metrics.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	row := func(prefix string) string {
		t.Helper()
		for _, l := range strings.Split(text, "\n") {
			if strings.HasPrefix(l, prefix) {
				return l
			}
		}
		t.Errorf("docs/reference/metrics.md has no row that starts with %s", prefix)
		return ""
	}

	t.Run("the reasons", func(t *testing.T) {
		reasons := row("| `pandokos.authn.reason` |")
		for _, want := range []string{"certificate_binding_required", "certificate_missing", "certificate_mismatch", "certificate_expired", "certificate_untrusted"} {
			if !strings.Contains(reasons, "`"+want+"`") {
				t.Errorf("the reason %s is not in the reference", want)
			}
		}
		for _, gone := range []string{"ambiguous_identity", "identity_not_acceptable", "no_identity", "scope_unknown", "identity_not_mapped", "no_certificate"} {
			if strings.Contains(reasons, "`"+gone+"`") {
				t.Errorf("the reason %s of the certificate credential is still in the reference", gone)
			}
		}
	})
	t.Run("the kinds and the new attribute", func(t *testing.T) {
		if kinds := row("| `pandokos.authn.kind` |"); strings.Contains(kinds, "certificate") {
			t.Errorf("certificate is still a kind of credential: %s", kinds)
		}
		binding := row("| `pandokos.authn.binding` |")
		if !strings.Contains(binding, "`certificate`") || !strings.Contains(binding, "`none`") {
			t.Errorf("the attribute table has no row with the values certificate and none: %q", binding)
		}
		if m17 := row("| `pandokos.authn.attempts` |"); !strings.Contains(m17, "pandokos.authn.binding") {
			t.Errorf("the row of M17 does not name the attribute: %s", m17)
		}
	})
	t.Run("M76 and M77 stay", func(t *testing.T) {
		rows := metricsRows(t)
		for id, name := range map[string]string{"M76": "pandokos.cell.refusals", "M77": "pandokos.cell.other_tenants"} {
			if r, ok := rows[name]; !ok || len(r) < 3 || r[1] != id {
				t.Errorf("docs/reference/metrics.md has no row of %s for %s: %v", id, name, r)
			}
		}
		if !strings.Contains(text, "| `pandokos.cell.guard` | `store`, `authn`, `admin`, `create` |") {
			t.Error("the attribute table lost the row of pandokos.cell.guard")
		}
	})
	t.Run("the instrument carries the binding of accepted tokens only", func(t *testing.T) {
		r := newRig(t, func(o *telemetry.MetricsOptions) {
			o.Sources = telemetry.Sources{Authn: map[string]func() telemetry.AuthnStats{"inference": func() telemetry.AuthnStats {
				return telemetry.AuthnStats{Attempts: map[telemetry.AuthnKey]int64{
					{Kind: "token", Result: "ok", Binding: "certificate"}:                     3,
					{Kind: "token", Result: "ok", Binding: "none"}:                            2,
					{Kind: "key", Result: "ok"}:                                               5,
					{Kind: "token", Result: "failed", Reason: "certificate_missing"}:          1,
					{Kind: "token", Result: "failed", Reason: "certificate_binding_required"}: 4,
				}}
			}}}
		})
		snap := r.collect()
		expectValue(t, snap, "pandokos.authn.attempts", 3, "pandokos.authn.kind", "token", "pandokos.authn.result", "ok", "pandokos.authn.binding", "certificate")
		expectValue(t, snap, "pandokos.authn.attempts", 2, "pandokos.authn.kind", "token", "pandokos.authn.result", "ok", "pandokos.authn.binding", "none")
		for _, p := range snap.points(t, "pandokos.authn.attempts") {
			_, has := p.Attrs["pandokos.authn.binding"]
			accepted := p.Attrs["pandokos.authn.kind"] == "token" && p.Attrs["pandokos.authn.result"] == "ok"
			if has != accepted {
				t.Errorf("the attributes %v: binding present = %v, want %v (only accepted tokens carry it)", p.Attrs, has, accepted)
			}
		}
	})
}
