//go:build sprint132c6

// Part C6 removes the tag: the methods below are the ones that part adds to telemetry.Metrics.

package telemetry_test

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/telemetry"
)

// T-1528 (the metrics half) is M80 (pandokos_identity_legacy{kind}, the gauge of what stays legacy) and M81
// (pandokos_authn_legacy_tokens_total, the tokens served by the v0.4 path): catalogued, with the closed list of kinds.
func TestIdentityMetrics(t *testing.T) {
	r := newRig(t, nil)
	if _, found := r.collect().Series["pandokos.identity.legacy"]; found {
		t.Error("M80 is exported before the process said anything")
	}
	r.m.IdentityLegacy("platform_issuer", 2)
	r.m.IdentityLegacy("identity", 1)
	r.m.IdentityLegacy("federated_users", 4)
	r.m.LegacyToken()
	r.m.LegacyToken()
	snap := r.collect()
	expectValue(t, snap, "pandokos.identity.legacy", 2, "kind", "platform_issuer")
	expectValue(t, snap, "pandokos.identity.legacy", 1, "kind", "identity")
	expectValue(t, snap, "pandokos.identity.legacy", 4, "kind", "federated_users")
	expectValue(t, snap, "pandokos.authn.legacy_tokens", 2)
	r.m.IdentityLegacy("platform_issuer", 0)
	expectValue(t, r.collect(), "pandokos.identity.legacy", 0, "kind", "platform_issuer")

	m := scrapeMetrics(t, telemetry.Sources{})
	m.IdentityLegacy("platform_issuer", 2)
	m.LegacyToken()
	text := scrape(t, m, "GET").Body.String()
	for _, want := range []string{`pandokos_identity_legacy{kind="platform_issuer"} 2`, "pandokos_authn_legacy_tokens_total 1"} {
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
