package telemetry_test

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/telemetry"
)

// T-1528 (the metrics half) is M80 (pandokos_identity_legacy{kind}, the gauge of what stays legacy): catalogued,
// with the closed list of kinds.
func TestIdentityMetrics(t *testing.T) {
	r := newRig(t, nil)
	if _, found := r.collect().Series["pandokos.identity.legacy"]; found {
		t.Error("M80 is exported before the process said anything")
	}
	r.m.IdentityLegacy("platform_issuer", 2)
	r.m.IdentityLegacy("identity", 1)
	r.m.IdentityLegacy("federated_users", 4)
	snap := r.collect()
	expectValue(t, snap, "pandokos.identity.legacy", 2, "kind", "platform_issuer")
	expectValue(t, snap, "pandokos.identity.legacy", 1, "kind", "identity")
	expectValue(t, snap, "pandokos.identity.legacy", 4, "kind", "federated_users")
	r.m.IdentityLegacy("platform_issuer", 0)
	expectValue(t, r.collect(), "pandokos.identity.legacy", 0, "kind", "platform_issuer")

	m := scrapeMetrics(t, telemetry.Sources{})
	m.IdentityLegacy("platform_issuer", 2)
	text := scrape(t, m, "GET").Body.String()
	for _, want := range []string{`pandokos_identity_legacy{kind="platform_issuer"} 2`} {
		if !strings.Contains(text, want) {
			t.Errorf("%q not in the scrape:\n%s", want, text)
		}
	}
	// A kind outside the closed list is not exported: the label has no unbounded value.
	m.IdentityLegacy("someone@example.test", 1)
	if strings.Contains(scrape(t, m, "GET").Body.String(), "someone@example.test") {
		t.Error("a kind outside the list was exported")
	}
}
