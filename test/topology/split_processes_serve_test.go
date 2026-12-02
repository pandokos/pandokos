package topology

import (
	"net/http"
	"testing"

	"github.com/pandokos/pandokos/test/fixture"
)

// TestSplitProcessesServe is T-1244: in a gateway, an admin and a worker process each logs its roles, has the
// listeners of its roles (section 5.1) and a health listener, and /readyz answers 200 on every one of them.
func TestSplitProcessesServe(t *testing.T) {
	t.Parallel()
	w := New(t)
	adm := w.Start("admin")
	w.Catalogue()
	wk := w.Start("worker")
	gw := w.Start("gateway")
	check := func(name, roles string, inference, admin bool, health, inf, adm string, stdout string) {
		t.Helper()
		starts := fixture.CompleteLines(stdout, "starting")
		if len(starts) != 1 || starts[0]["roles"] != roles {
			t.Errorf("%s: the line starting is %v, want one with roles %q", name, starts, roles)
		}
		seen := map[string]bool{}
		for _, l := range fixture.CompleteLines(stdout, "listening") {
			s, _ := l["listener"].(string)
			seen[s] = true
		}
		if seen["inference"] != inference || seen["admin"] != admin || !seen["health"] {
			t.Errorf("%s: listeners %v, want inference %v, admin %v and health", name, seen, inference, admin)
		}
		if health == "" || (inference && inf == "") || (admin && adm == "") || (!inference && inf != "") || (!admin && adm != "") {
			t.Errorf("%s: addresses health %q inference %q admin %q do not match the roles", name, health, inf, adm)
		}
		for _, addr := range []string{health, inf, adm} {
			if addr == "" {
				continue
			}
			for _, path := range []string{"/readyz", "/healthz"} {
				if r := mustGet(t, "http://"+addr+path, ""); r.Status != http.StatusOK {
					t.Errorf("%s: GET %s%s = %d, want 200", name, addr, path, r.Status)
				}
			}
		}
	}
	check("gateway", "gateway", true, false, gw.Health, gw.Inference, gw.Admin, gw.Stdout.String())
	check("admin", "admin", false, true, adm.Health, adm.Inference, adm.Admin, adm.Stdout.String())
	check("worker", "worker", false, false, wk.Health, wk.Inference, wk.Admin, wk.Stdout.String())
}
