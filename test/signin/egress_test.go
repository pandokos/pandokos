package signin

import (
	"fmt"
	"strings"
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
		// The provider is shared: the cases that follow need its own address back, not an empty one.
		t.Cleanup(func() { idp.SetDiscoveryJWKSURI(idp.JWKSURI()) })
		if ok, _ := sign(w, name); ok {
			t.Error("the key set at 127.0.0.1 was read although only localhost is listed")
		}
	})

	t.Run("the token endpoint is on an address that is not listed", func(t *testing.T) {
		w := NewWorld(t, Config{}, idp)
		name := register(w)
		idp.SetDiscoveryTokenURL(strings.Replace(idp.TokenURL(), idp.Host(), "127.0.0.1:"+portOf(idp), 1))
		t.Cleanup(func() { idp.SetDiscoveryTokenURL(idp.TokenURL()) })
		before := idp.TokenRequests()
		ok, _ := sign(w, name)
		if n := idp.TokenRequests() - before; ok || n != 0 {
			t.Errorf("signed in %v; the token endpoint at 127.0.0.1 saw %d requests although only localhost is listed", ok, n)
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

		// A new world: the one above may keep the refused metadata, and then no sign-in reaches the token endpoint.
		w = NewWorld(t, Config{}, idp, elsewhere)
		name = register(w)
		idp.TokenRedirect(elsewhere.TokenURL())
		t0, own := elsewhere.TokenRequests(), idp.TokenRequests()
		ok, _ = sign(w, name)
		// Without this the next check passes for a sign-in that stopped before the token endpoint.
		if n := idp.TokenRequests() - own; n != 1 {
			t.Errorf("the token endpoint of the provider saw %d requests, want 1", n)
		}
		idp.TokenRedirect("")
		if n := elsewhere.TokenRequests() - t0; ok || n != 0 {
			t.Errorf("signed in %v; the target of a redirect of the token endpoint saw %d requests", ok, n)
		}
	})
}
