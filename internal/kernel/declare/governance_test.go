package declare_test

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/declare"
)

// T-1577 is the documents of governance: the platform document has model_grants and platform_limits that name organizations and
// organization_limit_time_zones, and rejects a member tenant with its path; the organization document has model_grants (model to
// tenants), limits and an event_webhook with an address and no secret; the tenant document is unchanged.
func TestGovernanceDocuments(t *testing.T) {
	const (
		org      = "pandokos: v1\nkind: organization\n"
		tenant   = "pandokos: v1\nkind: tenant\n"
		platform = "pandokos: v1\nkind: platform\n"
	)
	check := func(t *testing.T, head, body string, target declare.Target) error {
		t.Helper()
		doc, err := decl.Parse([]byte(head + body))
		if err != nil {
			return err
		}
		return doc.Validate(target)
	}
	accepted := func(t *testing.T, head, body string, target declare.Target) {
		t.Helper()
		if err := check(t, head, body, target); err != nil {
			t.Errorf("refused: %v", err)
		}
	}
	refused := func(t *testing.T, head, body string, target declare.Target, pointer string) {
		t.Helper()
		if err := check(t, head, body, target); err == nil || !strings.Contains(err.Error(), pointer) {
			t.Errorf("want a refusal that says %q, got %v", pointer, err)
		}
	}
	t.Run("platform", func(t *testing.T) {
		accepted(t, platform, `model_grants:
  - model: gpt-test
    organizations: [acme]
platform_limits:
  - organization: acme
    metric: tokens_per_day
    limit: 1000
organization_limit_time_zones:
  - organization: acme
    time_zone: Europe/Rome
`, declare.Target{Platform: true})
		refused(t, platform, "platform_limits:\n  - tenant: acme-a\n    metric: tokens_per_day\n    limit: 1\n", declare.Target{Platform: true}, "platform_limits[0].tenant")
		refused(t, platform, "model_grants:\n  - model: gpt-test\n    tenants: [acme-a]\n", declare.Target{Platform: true}, "model_grants[0].tenants")
	})
	t.Run("organization", func(t *testing.T) {
		accepted(t, org, `model_grants:
  - model: gpt-test
    tenants: [acme-a]
limits:
  - tenant: acme-a
    metric: requests_per_day
    limit: 50
  - metric: requests_per_day
    limit: 500
event_webhook:
  url: https://hooks.example.test/in
  enabled: true
`, declare.Target{Organization: orgA})
		refused(t, org, "event_webhook:\n  url: https://hooks.example.test/in\n  secret: anything\n", declare.Target{Organization: orgA}, "secret")
		refused(t, org, "limits:\n  - metric: nothing\n    limit: 1\n", declare.Target{Organization: orgA}, "metric")
	})
	t.Run("tenant", func(t *testing.T) {
		refused(t, tenant, "model_grants:\n  - model: gpt-test\n    tenants: [acme-a]\n", declare.Target{Tenant: "acme"}, "model_grants")
		refused(t, tenant, "event_webhook:\n  url: https://hooks.example.test/in\n", declare.Target{Tenant: "acme"}, "event_webhook")
	})
}
