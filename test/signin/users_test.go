//go:build sprint134

package signin

import (
	"net/http"
	"testing"

	"github.com/pandokos/pandokos/test/dbtest"
)

// TestFederatedOrganizationUsers is T-1634: how the users of a provider are listed and changed, and what deleting the
// provider does to them.
func TestFederatedOrganizationUsers(t *testing.T) {
	t.Parallel()
	idp := dbtest.FakeOrganizationIDP(t, people)
	w := NewWorld(t, Config{}, idp)
	org := w.Organization(t)
	w.Seed(t, org, idp, dbtest.WithAutoProvision(), dbtest.WithGroupRules(rules...))
	br, hops := w.SignIn(t, org.Name, idp, "bob")
	if !SignedIn(br, hops) {
		t.Fatalf("sign-in: %+v", Last(hops))
	}
	fed := federated(t, org)
	if len(fed) != 1 {
		t.Fatalf("%d federated users", len(fed))
	}
	id := fed[0]["id"].(string)
	local := apitestLocalUser(t, org)

	t.Run("sign_in and username", func(t *testing.T) {
		if fed[0]["sign_in"] != "oidc" || fed[0]["username"] != nil {
			t.Errorf("federated user %v: want sign_in oidc and no username", fed[0])
		}
		got := object(t, "get", org.Do(t, "GET", "/users/"+id, nil, nil), 200)
		if got["sign_in"] != "oidc" || got["username"] != nil {
			t.Errorf("get %v", got)
		}
		if l := users(t, org)[local]; l["sign_in"] != "local" || l["username"] == nil {
			t.Errorf("local user %v", l)
		}
	})

	t.Run("roles follow the rules", func(t *testing.T) {
		status(t, "roles of a federated user", org.Do(t, "PATCH", "/users/"+id, map[string]any{"roles": []string{"organization-admin"}}, nil), 409, "conflict")
		if got := orgRoles(t, w, id); got != "organization-auditor" {
			t.Errorf("roles %q after a refused change", got)
		}
		// The other attributes are the provider's to say at each sign-in, but a change of them is not a change of roles.
		for _, op := range []string{"reset-password"} {
			status(t, op, org.Do(t, "POST", "/users/"+id+"/"+op, map[string]any{}, nil), 409, "conflict")
		}
		// A local user's roles change as before.
		status(t, "roles of a local user", org.Do(t, "PATCH", "/users/"+local, map[string]any{"roles": []string{"organization-billing"}}, nil), 200)
	})

	t.Run("without organization rules the roles are the administrator's", func(t *testing.T) {
		r := w.Put(t, org, map[string]any{"issuer": idp.Issuer(), "client_id": idp.ClientID(), "group_rules": []string{}})
		if r.Status != http.StatusOK {
			t.Fatalf("replace without rules: %d %s", r.Status, r.Body)
		}
		status(t, "roles of a federated user", org.Do(t, "PATCH", "/users/"+id, map[string]any{"roles": []string{"organization-billing"}}, nil), 200)
		if got := orgRoles(t, w, id); got != "organization-billing" {
			t.Errorf("roles %q", got)
		}
	})

	t.Run("deleting the provider keeps the users", func(t *testing.T) {
		status(t, "delete", org.Admin.Do(t, "DELETE", Path(org), nil, nil), 200)
		got := users(t, org)[id]
		if got == nil || got["sign_in"] != "oidc" || got["state"] != "active" {
			t.Errorf("the user after the deletion: %v", got)
		}
		if b, hops := w.SignIn(t, org.Name, idp, "bob"); SignedIn(b, hops) {
			t.Error("a person signs in without a provider")
		}
		if n := w.DB.Count(t, "SELECT count(*) FROM pandokos.organization_user_identity WHERE user_id = $1::uuid", id); n != 1 {
			t.Errorf("%d identities left, want the one it had", n)
		}
		// The same issuer registered again finds the person.
		w.Seed(t, org, idp, dbtest.WithAutoProvision(), dbtest.WithGroupRules(rules...))
		if b, hops := w.SignIn(t, org.Name, idp, "bob"); !SignedIn(b, hops) {
			t.Errorf("sign-in after registering the provider again: %+v", Last(hops))
		}
		if len(federated(t, org)) != 1 {
			t.Error("another user was made for the same person")
		}
	})
}
