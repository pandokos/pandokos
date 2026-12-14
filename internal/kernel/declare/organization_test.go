//go:build sprint131c6

// The tests of the organization kind of the declarative document (T-1461, T-1462) need part C6 of sprint 13.1,
// which deletes the build constraint above and adapts the names it chooses.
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
	if len(doc.Tenants) != 2 {
		t.Errorf("tenants: %+v", doc.Tenants)
	}
	want := *doc
	want.Tenants = append(want.Tenants, declare.OrganizationTenant{Name: "new"})
	if _, err := declare.Apply(ctx(t), f.client(), target, &want); err != nil {
		t.Fatalf("apply: %v", err)
	}
	for _, name := range []string{"unknown", "foreign-tenant-of-b"} {
		bad := *doc
		bad.Tenants = []declare.OrganizationTenant{{Name: name, DisplayName: "x"}}
		before := f.calls()
		_, err := declare.Apply(ctx(t), f.client(), target, &bad)
		if err == nil || !strings.Contains(err.Error(), "unknown") {
			t.Errorf("%s: %v", name, err)
		}
		if f.calls() != before {
			t.Errorf("%s: something was created", name)
		}
	}
}

// T-1462 is the platform document: it has organizations; a document that holds tenants is refused with the
// pointer to the organization kind.
func TestPlatformDocumentHasOrganizations(t *testing.T) {
	doc, err := parseT(`organizations:
  - name: acme
tenants:
  - name: old
`)
	if err == nil {
		t.Fatalf("a platform document with tenants is accepted: %+v", doc)
	}
	if !strings.Contains(err.Error(), "organization") {
		t.Errorf("the refusal does not point to the organization kind: %v", err)
	}
}
