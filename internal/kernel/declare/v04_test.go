package declare_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gwdeclare"
)

// fixtureDir holds what v0.4 shows, written once from the code of v0.4 with -update and never again
// (test/fixtures/v0.4/README.md).
const fixtureDir = "../../../test/fixtures/v0.4/declare"

// fixture compares got with the file, or writes the file when -update is given.
func fixture(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join(fixtureDir, name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the fixture is missing (run with -update on the code of v0.4): %v", err)
	}
	want = movedSection(name, want)
	if got != string(want) {
		t.Errorf("%s differs from the fixture of v0.4:\n%s\nwant:\n%s", name, got, want)
	}
}

// movedSection is what differs from v0.4 in these files, all of it documented: the section tenants moved from the
// platform document to the organization document (sprint 13.1, D-22), so the platform export has no `tenants:`
// member (the top-level one) and a platform plan has no line on a tenant; and identity by level (sprint 13.2) moved
// the token issuers to the organization document and removed the tenants a platform issuer lists, so the tenant export
// has no `token_issuers:` member, the platform export no `tenants:` member of an issuer, and a plan has no line on a
// token issuer of a tenant or on a tenant of a platform issuer; v1.0.0 removed the tenant claim of a platform issuer and
// the mappings of a tenant to a platform issuer; governance (sprint 13.3) made the grants and the
// ceilings of the platform name organizations, which the lines of the platform fixture are rewritten to. The fixtures are not rewritten; the lines are left out
// of what they are compared with.
func movedSection(name string, want []byte) []byte {
	if name == "platform.yaml" {
		// Governance (sprint 13.3): the grants and the ceilings of the platform name organizations, the default ceiling
		// has no organization.
		want = []byte(strings.NewReplacer(
			"    model: gpt-4o\n    tenant: acme\n", "    model: gpt-4o\n    organizations:\n      - acme\n",
			"  - tenant: acme\n", "  - organization: acme\n",
			"  - tenant: default\n    metric:", "  - metric:",
			"    tenant_claim: org\n", "").Replace(string(want)))
	}
	if name == "tenant.yaml" {
		// v1.0.0: a tenant maps identities of an issuer of its organization only.
		want = []byte(strings.Replace(string(want), "  - issuer:\n      scope: platform\n      name: shared-idp\n    subject: svc-reports\n    service_account: reports\n", "", 1))
	}
	var out []string
	drop := ""   // the member that begins the skipped lines
	indent := "" // the indentation of that member
	for _, l := range strings.SplitAfter(string(want), "\n") {
		if drop != "" {
			if strings.HasPrefix(l, indent+" ") || (indent == "" && strings.HasPrefix(l, " ")) {
				continue
			}
			drop = ""
		}
		switch {
		case name == "platform.yaml" && (l == "tenants:\n" || l == "    tenants:\n"):
			drop, indent = l, l[:len(l)-len(strings.TrimLeft(l, " "))]
			continue
		case name == "tenant.yaml" && l == "token_issuers:\n":
			drop, indent = l, ""
			continue
		case strings.HasPrefix(name, "plan-") && strings.Contains(name, "platform") && (strings.HasPrefix(l, "update tenant ") || strings.HasPrefix(l, "conflict tenant ")):
			continue
		case strings.HasPrefix(name, "plan-") && (strings.Contains(l, " token_issuer ") && strings.HasPrefix(l, "create ") ||
			strings.HasPrefix(l, "update token_issuer ") || strings.HasPrefix(l, "not in document token_issuer ") || strings.Contains(l, "platform_issuer_tenant ") || strings.Contains(l, " subject_mapping platform ")):
			continue
		}
		out = append(out, l)
	}
	return []byte(strings.Join(out, ""))
}

// planLines is the lines of the dry run of a plan, one per line.
func planLines(t *testing.T, f *fakeAPI, target declare.Target, doc *tdoc) string {
	t.Helper()
	p := diff(t, f, target, doc)
	if n := len(f.writeCalls()); n != 0 {
		t.Fatalf("planning made %d write calls", n)
	}
	var b strings.Builder
	for _, l := range p.Preview().Lines {
		b.WriteString(l + "\n")
	}
	return b.String()
}

// emptyTenantState is tenant acme with nothing in it: a document creates everything.
func emptyTenantState() map[string]any {
	st := tenantStateFull()
	base := "/v1/tenants/" + tidAcme
	// The token issuers stay: they are the organization's, and a tenant's mappings name them (sprint 13.2).
	for _, p := range []string{"/roles", "/service-accounts", "/limits", "/prices", "/platform-issuers", "/subject-mappings", "/event-destinations", "/credentials", "/members", "/virtual-keys", "/usage-records"} {
		delete(st, base+p)
	}
	st[base+"/metadata-keys"] = map[string]any{"restricted": false, "keys": []string{}}
	st[base+"/model-restriction"] = map[string]any{"restricted": false, "models": []string{}}
	return st
}

// emptyPlatformState is a platform with the two tenants and nothing else.
func emptyPlatformState() map[string]any {
	return map[string]any{"/v1/tenants": platformStateFull()["/v1/tenants"]}
}

// TestDeclareOfV04 is T-1390: the exported YAML of a platform and of a tenant that hold at least
// one item of every member, and the lines of four plans of each kind (empty target, equal target,
// differing target, conflicting target), equal the files written from the code of v0.4.
func TestDeclareOfV04(t *testing.T) {
	platform, tenant := declare.Target{Platform: true}, declare.Target{Tenant: tidAcme}

	export := func(t *testing.T, target declare.Target, state map[string]any) *tdoc {
		t.Helper()
		doc, err := exportT(ctx(t), newFake(t, state).client(), target)
		if err != nil {
			t.Fatalf("Export: %v", err)
		}
		return doc
	}

	t.Run("export", func(t *testing.T) {
		fixture(t, "platform.yaml", string(marshal(t, export(t, platform, platformStateFull()))))
		fixture(t, "tenant.yaml", string(marshal(t, export(t, tenant, tenantStateFull()))))
	})

	t.Run("plans of a platform", func(t *testing.T) {
		fixture(t, "plan-empty-platform.txt", planLines(t, newFake(t, emptyPlatformState()), platform, wantPlatformFull()))

		equal := export(t, platform, platformStateFull())
		fixture(t, "plan-equal-platform.txt", planLines(t, newFake(t, platformStateFull()), platform, equal))

		differing := wantPlatformFull()
		differing.Providers[0].DisplayName = "OpenAI Platform"
		differing.Providers[0].Endpoints = append(differing.Providers[0].Endpoints, gwdeclare.Endpoint{Name: "eu", BaseURL: "https://eu.api.openai.com"})
		differing.Providers = append(differing.Providers, gwdeclare.Provider{Name: "anthropic", APIFamily: "anthropic", DisplayName: "Anthropic"})
		differing.Models[0].DisplayName = "GPT-4o (2024-11)"
		differing.Models = differing.Models[:1]
		differing.Models = append(differing.Models, gwdeclare.Model{Provider: "anthropic", Name: "claude-3-haiku", UpstreamID: "claude-3-haiku", Status: "active", Availability: "all", Capabilities: []string{"chat"}, ContextWindow: 200000, MaxOutputTokens: 4096})
		differing.ModelGrants = nil
		differing.PriceOverrides = append(differing.PriceOverrides, gwdeclare.PriceVersion{Provider: "openai", Model: "gpt-4o", ValidFrom: "2099-01-01T00:00:00Z", Note: "renewal", Currency: "USD",
			Rates: []gwdeclare.Rate{{Category: "input", Threshold: 0, Rate: "1.90"}, {Category: "output", Threshold: 0, Rate: "7.50"}}})
		differing.PlatformLimits[0].Limit = 6000000
		differing.PlatformLimits = append(differing.PlatformLimits, gwdeclare.Limit{Organization: "globex", Metric: "requests_per_minute", Limit: 120, Enforce: true})
		differing.PlatformIssuers[0].Description = "Another description"
		fixture(t, "plan-differing-platform.txt", planLines(t, newFake(t, platformStateFull()), platform, differing))

		conflicting := wantPlatformFull()
		conflicting.Providers[0].APIFamily = "anthropic"
		conflicting.PriceOverrides[0].Rates[0].Rate = "9.99"
		fixture(t, "plan-conflicting-platform.txt", planLines(t, newFake(t, platformStateFull()), platform, conflicting))
	})

	t.Run("plans of a tenant", func(t *testing.T) {
		fixture(t, "plan-empty-tenant.txt", planLines(t, newFake(t, emptyTenantState()), tenant, wantTenantFull()))

		equal := export(t, tenant, tenantStateFull())
		fixture(t, "plan-equal-tenant.txt", planLines(t, newFake(t, tenantStateFull()), tenant, equal))

		differing := wantTenantFull()
		differing.Settings.TimeZone = "Europe/Berlin"
		differing.Settings.ActiveCurrency = "USD"
		differing.Settings.MetadataKeys = &[]string{"project", "team", "cost-centre"}
		differing.ModelRestriction.Models = []string{"openai/gpt-4o", "openai/gpt-4o-mini"}
		differing.Roles[0].Description = "Reads usage, limits and prices"
		differing.Roles = append(differing.Roles, declare.Role{Name: "auditors-plus", Permissions: []string{"audit:read"}})
		differing.ServiceAccounts = append(differing.ServiceAccounts[:1:1], declare.ServiceAccount{Name: "new-sa", Roles: []string{"inference"}})
		differing.Limits[2].Limit = 2000
		differing.Limits = append(differing.Limits, gwdeclare.Limit{Subject: "service_account: new-sa", Metric: "requests_per_day", Limit: 10})
		differing.PriceLists[0].Versions = append(differing.PriceLists[0].Versions, gwdeclare.PriceVersion{Provider: "openai", Model: "gpt-4o", ValidFrom: "2099-01-01T00:00:00Z",
			Rates: []gwdeclare.Rate{{Category: "input", Threshold: 0, Rate: "3.00"}, {Category: "output", Threshold: 0, Rate: "12.00"}}})
		differing.SubjectMappings = nil
		differing.EventDestinations[0].Enabled = ptr(true)
		differing.EventDestinations = append(differing.EventDestinations, declare.EventDestination{Name: "new-sink", URL: "https://new.example.test/events", EventTypes: ptr([]string{}), Enabled: ptr(true)})
		fixture(t, "plan-differing-tenant.txt", planLines(t, newFake(t, tenantStateFull()), tenant, differing))

		conflicting := wantTenantFull()
		conflicting.SubjectMappings[0].ServiceAccount = "reports"
		conflicting.SubjectMappings[0].Description = "changed after creation"
		conflicting.PriceLists[0].Versions[0].Rates[0].Rate = "9.99"
		conflicting.Limits[2].Subject = "service_account: ghost"
		fixture(t, "plan-conflicting-tenant.txt", planLines(t, newFake(t, tenantStateFull()), tenant, conflicting))
	})
}
