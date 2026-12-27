package signin

import (
	"net/http"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeidp"
)

// startsOfOneSource is how many browser sign-ins of one source can be under way.
const startsOfOneSource = 500

const startPath = "/v1/auth/oidc/start"

// from returns a browser at an address, as a trusted proxy in front of the API tells it.
func from(api *apitest.API, address string) *apitest.Browser {
	b := api.NewBrowser()
	b.Header = http.Header{"X-Forwarded-For": {address}}
	return b
}

func behindProxy(o *admin.Options) {
	o.Origin.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")}
}

// flood starts n browser sign-ins from the addresses, by turns and several at once, and returns how many were sent to the
// provider. Any other must be told to come back later.
func flood(t *testing.T, api *apitest.API, path string, n int, addresses ...string) int {
	t.Helper()
	var next, sent atomic.Int64
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for {
				i := int(next.Add(1)) - 1
				if i >= n {
					return
				}
				switch r := from(api, addresses[i%len(addresses)]).Do(t, "GET", path, nil, nil); r.Status {
				case http.StatusSeeOther:
					sent.Add(1)
				case http.StatusTooManyRequests:
					if r.Header.Get("Retry-After") == "" {
						t.Error("a refused start has no Retry-After")
					}
				default:
					t.Errorf("a start answers %d %s", r.Status, r.Body)
				}
			}
		})
	}
	wg.Wait()
	return int(sent.Load())
}

// TestStartsOfOneSource: what one source starts and does not finish is bounded, for the platform and the organizations
// together, and whoever signs in from another source does so through any of them.
func TestStartsOfOneSource(t *testing.T) {
	t.Parallel()
	idp := dbtest.FakeOrganizationIDP(t, people)
	w := NewWorld(t, Config{Admin: behindProxy}, idp)
	first, second := w.Organization(t), w.Organization(t)
	for _, org := range []*apitest.Organization{first, second} {
		w.Seed(t, org, idp, dbtest.WithAutoProvision(), dbtest.WithGroupRules(rules...))
	}
	rows := func() int { return w.DB.Count(t, "SELECT count(*) FROM pandokos.oidc_login") }
	of := func(org *apitest.Organization) string { return startPath + "?organization=" + org.Name }

	const stranger = "198.51.100.7"
	if n := flood(t, w.API, of(first), startsOfOneSource+20, stranger); n != startsOfOneSource || rows() != startsOfOneSource {
		t.Errorf("%d starts of one source were taken and %d are stored, want %d", n, rows(), startsOfOneSource)
	}
	r := from(w.API, stranger).Do(t, "GET", of(second), nil, nil)
	if r.Status != http.StatusTooManyRequests {
		t.Errorf("the source at another organization: %d, want 429", r.Status)
	}
	for _, org := range []*apitest.Organization{first, second} {
		idp.SignInAs("ada")
		b := from(w.API, "203.0.113.20")
		start := w.Start(t, b, org.Name)
		if start.Status != http.StatusSeeOther {
			t.Fatalf("a start from another source: %d %s", start.Status, start.Body)
		}
		q, _ := idp.Authorize(start.Location)
		if hops := b.Navigate(t, "/v1/auth/oidc/callback?"+q.Encode()); !SignedIn(b, hops) {
			t.Errorf("a person at another source does not sign in: %+v", Last(hops))
		}
	}

	// The transactions of the source end with their time, and it starts again.
	w.DB.Age(t, "oidc_login", "", 11*time.Minute, "created_at", "expires_at")
	w.DB.Age(t, "signin_throttle", "", 11*time.Minute, "window_started_at", "last_failure_at")
	if r := from(w.API, stranger).Do(t, "GET", of(first), nil, nil); r.Status != http.StatusSeeOther {
		t.Errorf("a start of the source after the time of its transactions: %d", r.Status)
	}
}

// TestStartsOfOneSourceAtThePlatform is the same for the provider of the platform. The addresses of one /64 are one source.
func TestStartsOfOneSourceAtThePlatform(t *testing.T) {
	t.Parallel()
	api, o := apitest.NewPeopleOIDC(t, apitest.PeopleConfig{Admin: behindProxy}, apitest.OIDCConfig{Users: map[string]fakeidp.Claims{"ada": {"name": "Ada"}}})
	if n := flood(t, api, startPath, startsOfOneSource+20, "2001:db8:1:1::a", "2001:db8:1:1:ffff::b"); n != startsOfOneSource {
		t.Errorf("%d starts of one source were taken, want %d", n, startsOfOneSource)
	}
	for _, address := range []string{"2001:db8:1:2::a", "192.0.2.4"} {
		if hop := o.Start(t, from(api, address)); hop.Status != http.StatusSeeOther {
			t.Errorf("a start from %s: %d, want 303", address, hop.Status)
		}
	}
}

// TestFinishedSignInsDoNotCount: a sign-in that came back, whatever its end, leaves its place to the next one from the same
// address: people behind one address are not held back by those who have signed in.
func TestFinishedSignInsDoNotCount(t *testing.T) {
	t.Parallel()
	idp := dbtest.FakeOrganizationIDP(t, people)
	w := NewWorld(t, Config{Admin: behindProxy}, idp)
	org := w.Organization(t)
	w.Seed(t, org, idp, dbtest.WithAutoProvision(), dbtest.WithGroupRules(rules...))
	const office = "192.0.2.77"
	under := func() int {
		return w.DB.Count(t, "SELECT coalesce(sum(failures), 0)::int FROM pandokos.signin_throttle WHERE kind = 'source'")
	}

	idp.SignInAs("ada")
	b := from(w.API, office)
	start := w.Start(t, b, org.Name)
	if n := under(); n != 1 {
		t.Errorf("%d sign-ins under way after a start, want 1", n)
	}
	q, _ := idp.Authorize(start.Location)
	if hops := b.Navigate(t, "/v1/auth/oidc/callback?"+q.Encode()); !SignedIn(b, hops) {
		t.Fatalf("the sign-in ends %+v", Last(hops))
	}
	if n := under(); n != 0 {
		t.Errorf("%d sign-ins under way after the end of the only one", n)
	}

	b = from(w.API, office)
	start = w.Start(t, b, org.Name)
	q, _ = idp.Authorize(start.Location)
	q.Set("code", "not-the-code")
	if hops := b.Navigate(t, "/v1/auth/oidc/callback?"+q.Encode()); SignedIn(b, hops) {
		t.Fatal("a sign-in with another code")
	}
	if n := under(); n != 0 {
		t.Errorf("%d sign-ins under way after a refused one", n)
	}
	// A callback that ends no transaction gives nothing back.
	b.Navigate(t, "/v1/auth/oidc/callback?"+q.Encode())
	w.Start(t, from(w.API, office), org.Name)
	if n := under(); n != 1 {
		t.Errorf("%d sign-ins under way, want 1", n)
	}
	if err := w.API.People.Accounts.Purge(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := under(); n != 1 {
		t.Errorf("the purge forgot a source whose sign-in is under way: %d", n)
	}
}
