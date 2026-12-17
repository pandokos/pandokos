//go:build sprint134

package signin

import (
	"fmt"
	"testing"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeidp"
)

// TestEgress is T-1636: the provider a customer chose is reached under the egress rule of ADR 0071: an issuer, a key
// set or a token endpoint on a private or forbidden address is refused at sign-in unless the host is listed, and no
// redirect is followed.
func TestEgress(t *testing.T) {
	t.Parallel()
	idp := dbtest.FakeOrganizationIDP(t, people)
	elsewhere := dbtest.FakeOrganizationIDP(t, people)
	sign := func(w *World, org string) (bool, string) {
		br, hops := w.SignIn(t, org, idp, "ada")
		if SignedIn(br, hops) {
			return true, ""
		}
		refused, reason := Refused(br, hops)
		if !refused {
			t.Errorf("neither signed in nor refused: %+v", Last(hops))
		}
		return false, reason
	}
	register := func(w *World) string {
		org := w.Organization(t)
		w.Seed(t, org, idp, dbtest.WithAutoProvision(), dbtest.WithGroupRules(rules...))
		return org.Name
	}

	t.Run("the host is listed", func(t *testing.T) {
		w := NewWorld(t, Config{}, idp, elsewhere)
		if ok, reason := sign(w, register(w)); !ok {
			t.Errorf("the control sign-in is refused: %s", reason)
		}
	})

	t.Run("the issuer is on a private address", func(t *testing.T) {
		w := NewWorld(t, Config{PublicOnly: true}, idp)
		name := register(w)
		if ok, _ := sign(w, name); ok {
			t.Error("a person signed in through a provider on a private address")
		}
		if n := w.DB.Count(t, "SELECT count(*) FROM pandokos.organization_user_identity"); n != 0 {
			t.Errorf("%d users made", n)
		}
	})

	t.Run("the key set is on an address that is not listed", func(t *testing.T) {
		w := NewWorld(t, Config{}, idp)
		name := register(w)
		idp.SetDiscoveryJWKSURI(fmt.Sprintf("https://127.0.0.1:%s/jwks.json", portOf(idp)))
		t.Cleanup(func() { idp.SetDiscoveryJWKSURI("") })
		if ok, _ := sign(w, name); ok {
			t.Error("the key set at 127.0.0.1 was read although only localhost is listed")
		}
	})

	t.Run("no redirect is followed", func(t *testing.T) {
		w := NewWorld(t, Config{}, idp, elsewhere)
		name := register(w)
		d0, j0 := elsewhere.Requests()
		idp.SetFault(fakeidp.Redirect(elsewhere.DiscoveryURL()))
		ok, _ := sign(w, name)
		idp.SetFault(fakeidp.Fault{})
		if d1, j1 := elsewhere.Requests(); ok || d1 != d0 || j1 != j0 {
			t.Errorf("signed in %v; the target of a redirect of the metadata saw %d discovery and %d key set requests", ok, d1-d0, j1-j0)
		}

		idp.TokenRedirect(elsewhere.TokenURL())
		t0 := elsewhere.TokenRequests()
		ok, _ = sign(w, name)
		idp.TokenRedirect("")
		if n := elsewhere.TokenRequests() - t0; ok || n != 0 {
			t.Errorf("signed in %v; the target of a redirect of the token endpoint saw %d requests", ok, n)
		}
	})
}
