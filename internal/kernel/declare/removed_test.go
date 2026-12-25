package declare_test

import (
	"os"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/declare"
)

// TestRemovedMembersOfADocument is T-2109: a document that worked on the previous release and holds a member that
// is removed is refused by Validate, before any call, with a text that says what to use.
func TestRemovedMembersOfADocument(t *testing.T) {
	t.Parallel()
	const platformHead = "pandokos: v1\nkind: platform\nplatform_issuers:\n  - name: corp\n    issuer: https://idp.example.test\n    audience: pandokos\n"
	const tenantHead = "pandokos: v1\nkind: tenant\nsubject_mappings:\n"
	for _, tc := range []struct {
		name, doc string
		want      []string
	}{
		{"tenant_claim on a platform issuer", platformHead + "    tenant_claim: org\n", []string{
			"platform issuer corp: tenant_claim was removed in v1.0.0: a platform issuer authenticates service accounts of the " +
				"platform; an organization registers the issuers of its tenants (token_issuers of a document of kind organization)"}},
		{"tenants on a platform issuer", platformHead + "    tenants: [{tenant: acme}]\n", []string{
			"platform issuer corp lists tenants", "removed in v1.0.0"}},
		{"a mapping of a platform issuer in a tenant document", tenantHead +
			"  - issuer: {scope: platform, name: corp}\n    subject: build-agent\n    service_account: bot\n", []string{
			"subject mapping build-agent: a tenant maps identities of an issuer of its organization"}},
		{"a limit on a mapping of a platform issuer in a tenant document", "pandokos: v1\nkind: tenant\nlimits:\n" +
			"  - subject: {mapping: {scope: platform, issuer: corp, subject: build-agent}}\n    metric: requests_per_day\n    limit: 1\n", []string{
			"limit subject build-agent: a tenant maps identities of an issuer of its organization"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc, err := decl.Parse([]byte(tc.doc))
			if err != nil {
				t.Fatalf("the document must decode, so that Validate says why it is refused: %v", err)
			}
			err = doc.Validate(declare.Target{Platform: doc.Kind == declare.KindPlatform})
			if err == nil {
				t.Fatalf("Validate accepts the document")
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("Validate says %q, want it to hold %q", err, w)
				}
			}
		})
	}
	t.Run("the golden export holds no removed member", func(t *testing.T) {
		t.Parallel()
		golden, err := os.ReadFile("testdata/platform.golden.yaml")
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(golden), "\n") {
			if strings.Contains(line, "tenant_claim") {
				t.Errorf("testdata/platform.golden.yaml line %d: %s", i+1, strings.TrimSpace(line))
			}
		}
	})
}
