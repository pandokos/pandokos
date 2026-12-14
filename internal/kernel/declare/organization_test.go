package declare_test

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/declare"
)

// T-1461 is the organization document: export and apply of tenants; an unknown or foreign tenant name is
// refused as unknown and nothing is created.
func TestOrganizationDocument(t *testing.T) {
	f := newFake(t, organizationState())
	target := declare.Target{Organization: orgA}
	doc, err := exportT(ctx(t), f.client(), target)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if doc.Kind != declare.KindOrganization || len(doc.Tenants) != 2 {
		t.Fatalf("the export: %s %+v, want the two tenants that have a reference (initech has none)", doc.Kind, doc.Tenants)
	}

	// A changed reference is one update, through the organization's route, of the tenant by ID.
	want := *doc
	want.Tenants = []declare.OrganizationTenant{{Name: "acme", ExternalReference: "crm-9999"}, {Name: "initech", ExternalReference: "crm-1"}}
	p, err := diffT(ctx(t), f.client(), target, &want)
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if got := actions(p); len(got) != 2 || !has(got, "update tenant acme") || !has(got, "update tenant initech") {
		t.Fatalf("the plan: %v", got)
	}
	if res, err := p.Apply(ctx(t), f.client()); err != nil || res.Changes != 2 {
		t.Fatalf("apply: %+v %v", res, err)
	}
	paths := writePaths(f)
	if len(paths) != 2 || !strings.Contains(paths[0], "/v1/organizations/"+orgA+"/tenants/"+tidAcme) || !strings.Contains(paths[1], "/tenants/"+tidInitech) {
		t.Errorf("the writes: %v", paths)
	}

	// A name the organization does not have, or one of another organization, is unknown; nothing is created.
	for _, name := range []string{"unknown", "foreign-tenant-of-b"} {
		g := newFake(t, organizationState())
		bad := *doc
		bad.Tenants = []declare.OrganizationTenant{{Name: name, ExternalReference: "x"}}
		p, err := diffT(ctx(t), g.client(), target, &bad)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := actions(p); len(got) != 1 || !strings.HasPrefix(got[0], "conflict tenant "+name) || !strings.Contains(p.Changes[0].Detail, "unknown") {
			t.Errorf("%s: %v %+v", name, got, p.Changes)
		}
		if res, err := p.Apply(ctx(t), g.client()); err != nil || res.Conflicts != 1 || len(g.writeCalls()) != 0 {
			t.Errorf("%s: %+v %v, %d writes", name, res, err, len(g.writeCalls()))
		}
	}
}

// T-1462 is the platform document: it has organizations; a document that holds tenants is refused with the
// pointer to the organization kind.
func TestPlatformDocumentHasOrganizations(t *testing.T) {
	const head = "pandokos: v1\nkind: platform\n"
	doc, err := parseT([]byte(head + "organizations:\n  - name: acme\n    display_name: Acme\n    max_tenants: 5\n"))
	if err != nil || len(doc.Organizations) != 1 {
		t.Fatalf("a platform document with organizations: %+v %v", doc, err)
	}
	if err := doc.Validate(declare.Target{Platform: true}); err != nil {
		t.Errorf("validate: %v", err)
	}

	doc, err = parseT([]byte(head + "organizations:\n  - name: acme\ntenants:\n  - name: old\n    external_reference: x\n"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	err = doc.Validate(declare.Target{Platform: true})
	if err == nil || !strings.Contains(err.Error(), "kind organization") {
		t.Errorf("a platform document with tenants: %v, want the pointer to the organization kind", err)
	}

	// The platform changes the organizations that exist and never creates one.
	f := newFake(t, map[string]any{
		"/v1/organizations": items(adminOrganization("acme", "Acme", 5, "EUR")),
	})
	want := &tdoc{Pandokos: declare.Version, Kind: declare.KindPlatform, Organizations: []declare.PlatformOrganization{
		{Name: "acme", DisplayName: "Acme Inc", MaxTenants: 5, BillingCurrency: "USD"}, {Name: "ghost", DisplayName: "x"}}}
	p := diff(t, f, declare.Target{Platform: true}, want)
	if got := actions(p); len(got) != 2 || !has(got, "update organization acme") || !has(got, "conflict organization ghost") {
		t.Fatalf("the plan: %v", got)
	}
	if p.Changes[0].Detail != "display_name, billing_currency" {
		t.Errorf("the changes: %q", p.Changes[0].Detail)
	}
}
