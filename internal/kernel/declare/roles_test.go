package declare_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/declare"
)

// The roles of a service account in a document: an empty list takes every role away from an account of a tenant, and
// a list that is left out changes nothing. An account of an organization or of the platform always has a role, so there
// an empty list is refused.
func TestEmptyRolesOfAServiceAccount(t *testing.T) {
	target := declare.Target{Tenant: tidAcme}
	t.Run("a tenant", func(t *testing.T) {
		f := newFake(t, tenantState())
		doc, err := decl.Parse([]byte("pandokos: v1\nkind: tenant\nservice_accounts:\n  - name: billing\n    roles: []\n  - name: reports\n"))
		if err == nil {
			err = doc.Validate(target)
		}
		if err != nil {
			t.Fatal(err)
		}
		p, err := decl.Diff(ctx(t), f.client(), target, doc)
		if err != nil {
			t.Fatal(err)
		}
		res, err := p.Apply(ctx(t), f.client())
		if err != nil {
			t.Fatal(err)
		}
		w := f.writeCalls()
		if !slices.Contains(res.Lines, "update service_account billing: roles") || len(w) != 1 || w[0].Path != "/v1/tenants/"+tidAcme+"/service-accounts/"+saBilling || w[0].Body != `{"roles":[]}` {
			t.Errorf("the lines %q and the writes %+v, want one update that sends an empty list", res.Lines, w)
		}
	})
	for kind, target := range map[string]declare.Target{"organization": {Organization: orgA}, "platform": {Platform: true}} {
		t.Run("the "+kind, func(t *testing.T) {
			head := "pandokos: v1\nkind: " + kind + "\nservice_accounts:\n  - name: ops\n"
			for body, refused := range map[string]bool{"    roles: []\n": true, "    description: x\n": false} {
				doc, err := decl.Parse([]byte(head + body))
				if err == nil {
					err = doc.Validate(target)
				}
				if refused != (err != nil && strings.Contains(err.Error(), "service account ops: roles must name at least one role")) || !refused && err != nil {
					t.Errorf("%q: %v", body, err)
				}
			}
		})
	}
}
