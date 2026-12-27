package signin

import (
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/valkeytest"
)

// TestSignInAnswersEveryNameWithTheSameWork: the two public answers about the sign-in of an organization are the same,
// and take the same number of round trips to the database, for an organization that has no usable provider and
// for a name that no organization has. A refused start leaves one row, in the log of the organization or in the platform's.
func TestSignInAnswersEveryNameWithTheSameWork(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	proxy := valkeytest.NewProxy(t, net.JoinHostPort(d.Host, strconv.Itoa(d.Port)))
	host, port, err := net.SplitHostPort(proxy.Addr())
	if err != nil {
		t.Fatal(err)
	}
	through := *d
	through.Host = host
	if through.Port, err = strconv.Atoi(port); err != nil {
		t.Fatal(err)
	}
	w := NewWorld(t, Config{Database: &through})

	without := w.Organization(t)
	suspended := w.Organization(t)
	if r := w.API.Do(t, "POST", "/v1/organizations/"+suspended.ID+"/suspend", w.API.PlatformKey(), map[string]any{"reason": "test"}, nil); r.Status != 200 {
		t.Fatalf("suspend: %d %s", r.Status, r.Body)
	}
	names := []struct{ what, name string }{
		{"an organization without a provider", without.Name},
		{"a suspended organization", suspended.Name},
		{"a name that no organization has", apitest.UniqueName("nobody")},
	}
	questions := []struct {
		what, path string
		status     int
	}{
		{"the methods", "/v1/auth/methods?organization=", http.StatusOK},
		{"the start", "/v1/auth/oidc/start?organization=", http.StatusSeeOther},
	}
	const tries = 4 // the least of them is without what a pool does now and then
	for _, q := range questions {
		type answer struct {
			trips    int
			location string
			body     string
		}
		var first answer
		for i, n := range names {
			var a answer
			for try := range tries {
				b := w.API.NewBrowser()
				before := proxy.Bursts()
				hops := b.Navigate(t, q.path+url.QueryEscape(n.name))
				trips := proxy.Bursts() - before
				h := Last(hops)
				if h.Status != q.status {
					t.Fatalf("%s of %s: %d %s", q.what, n.what, h.Status, h.Body)
				}
				if try == 0 || trips < a.trips {
					a.trips = trips
				}
				a.location, a.body = h.Location, strings.ReplaceAll(string(h.Body), n.name, "NAME")
			}
			t.Logf("%s of %s: %d round trips", q.what, n.what, a.trips)
			if i == 0 {
				first = a
				continue
			}
			if a != first {
				t.Errorf("%s of %s: %+v, and of %s %+v", q.what, n.what, a, names[0].what, first)
			}
		}
	}

	for _, org := range []*apitest.Organization{without, suspended} {
		if rows := rowsOf(t, w, org.ID, "auth.failure"); len(rows) != tries {
			t.Errorf("%d rows of refused sign-ins in the log of %s, want %d", len(rows), org.Name, tries)
		}
	}
	var platform int
	for _, r := range w.DB.PlatformAuditRows(t) {
		if r.Action == "auth.failure" {
			platform++
		}
	}
	if platform != tries {
		t.Errorf("%d rows of refused sign-ins in the platform's log, want %d", platform, tries)
	}
}

// TestSignInAnswersOnACellOfOneOrganization: such a cell answers the name of another organization as a name that nobody
// has, and as its own organization while that has no provider.
func TestSignInAnswersOnACellOfOneOrganization(t *testing.T) {
	t.Parallel()
	all := NewWorld(t, Config{})
	own, other := all.Organization(t), all.Organization(t)
	id, err := organization.ParseID(own.ID)
	if err != nil {
		t.Fatal(err)
	}
	w := NewWorld(t, Config{Database: all.DB, Pin: tenant.PinToOrganization(id)})
	var methods, start string
	for i, name := range []string{own.Name, other.Name, apitest.UniqueName("nobody")} {
		m := Last(w.API.NewBrowser().Navigate(t, "/v1/auth/methods?organization="+url.QueryEscape(name)))
		s := w.Start(t, w.API.NewBrowser(), name)
		if m.Status != http.StatusOK || s.Status != http.StatusSeeOther {
			t.Fatalf("name %d: methods %d %s, start %d %s", i, m.Status, m.Body, s.Status, s.Body)
		}
		if i == 0 {
			methods, start = string(m.Body), s.Location
		} else if string(m.Body) != methods || s.Location != start {
			t.Errorf("name %d: methods %s, start %s; the cell's own organization has %s and %s", i, m.Body, s.Location, methods, start)
		}
	}
}
