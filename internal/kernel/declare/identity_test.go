package declare_test

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/declare"
)

// T-1521 is the documents of identity by level: the organization document has the sections service_accounts,
// token_issuers and subject_mappings; the tenant document's subject_mappings name an issuer of the organization and its
// token_issuers are refused with the pointer to the organization document; the platform document has service_accounts
// and subject_mappings and refuses a platform issuer with a list of tenants with the pointer.
func TestIdentityDocuments(t *testing.T) {
	const (
		org      = "pandokos: v1\nkind: organization\n"
		tenant   = "pandokos: v1\nkind: tenant\n"
		platform = "pandokos: v1\nkind: platform\n"
	)
	accepted := func(t *testing.T, head, body string, target declare.Target) {
		t.Helper()
		doc, err := decl.Parse([]byte(head + body))
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		if err := doc.Validate(target); err != nil {
			t.Errorf("validate: %v", err)
		}
	}
	refused := func(t *testing.T, head, body string, target declare.Target, pointer string) {
		t.Helper()
		doc, err := decl.Parse([]byte(head + body))
		if err == nil {
			err = doc.Validate(target)
		}
		if err == nil || !strings.Contains(err.Error(), pointer) {
			t.Errorf("want a refusal that says %q, got %v", pointer, err)
		}
	}
	orgTarget := declare.Target{Organization: orgA}
	t.Run("organization", func(t *testing.T) {
		accepted(t, org, `service_accounts:
  - name: ops
    description: operations
    roles: [organization-auditor]
token_issuers:
  - name: idp
    issuer: https://idp.example.test
    audience: pandokos-acme
subject_mappings:
  - issuer: idp
    subject: ops-subject
    service_account: ops
`, orgTarget)
		refused(t, org, "service_accounts:\n  - name: ops\n    roles: [tenant-admin]\n", orgTarget, "roles")
		refused(t, org, "subject_mappings:\n  - issuer: idp\n    subject: s\n", orgTarget, "service_account")
		refused(t, org, "token_issuers:\n  - name: idp\n    issuer: https://idp.example.test\n", orgTarget, "audience")
	})
	t.Run("tenant", func(t *testing.T) {
		accepted(t, tenant, "subject_mappings:\n  - issuer: idp\n    subject: s\n    service_account: bot\n", declare.Target{Tenant: "acme"})
		refused(t, tenant, "token_issuers:\n  - name: idp\n    issuer: https://idp.example.test\n    audience: a\n", declare.Target{Tenant: "acme"}, "kind organization")
	})
	t.Run("platform", func(t *testing.T) {
		accepted(t, platform, `service_accounts:
  - name: ops
    roles: [platform-auditor]
platform_issuers:
  - name: shared
    issuer: https://idp.example.test
    audience: pandokos
subject_mappings:
  - issuer: shared
    subject: ops-subject
    service_account: ops
`, declare.Target{Platform: true})
		refused(t, platform, `platform_issuers:
  - name: shared
    issuer: https://idp.example.test
    audience: pandokos
    tenants:
      - name: acme
        claim_value: acme
`, declare.Target{Platform: true}, "kind organization")
	})
	t.Run("apply never creates a key", func(t *testing.T) {
		for _, head := range []string{org, platform} {
			doc, err := decl.Parse([]byte(head + "service_accounts:\n  - name: ops\n    roles: [" + map[string]string{org: "organization-auditor", platform: "platform-auditor"}[head] + "]\n    key: true\n"))
			if err == nil {
				err = doc.Validate(declare.Target{Platform: head == platform, Organization: orgA})
			}
			if err == nil {
				t.Errorf("a document with a key to create was accepted:\n%s", head)
			}
		}
	})
}
