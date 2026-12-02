package topology

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestMetricsByRole is T-1253 (section 5.8): each process exports the series of its roles only, with the roles
// attribute; the scrape with the token works on each health listener and is refused without it; the admin
// listener's scrape is unchanged; M72 to M75 are there.
func TestMetricsByRole(t *testing.T) {
	t.Parallel()
	path, token := tokenFile(t, "metrics")
	env := []string{tokenEnv(path), "PANDOKOS_EVENTS_RETENTION_INTERVAL=10s", "PANDOKOS_REPORTS_ROLLUP_INTERVAL=10s"}
	w := New(t)
	adm := w.Start("admin", env...)
	w.Catalogue()
	wk := w.Start("worker", env...)
	gw := w.Start("gateway", env...)
	tn := w.AddTenant("metrics")
	w.SetLimit(tn, "requests_per_day", 100) // a load through the worker
	for range 3 {
		if r := mustDo(t, gw, tn, fakeprovider.ModelBasic); r.Status != http.StatusOK {
			t.Fatalf("status %d: %s", r.Status, r.Body)
		}
	}
	var gwText, admText, wkText string
	testutil.Eventually(t, 30*time.Second, "the series of the three roles", func() bool {
		gwText, admText, wkText = metrics(t, gw, token), metrics(t, adm, token), metrics(t, wk, token)
		return strings.Contains(gwText, "pandokos_limits_load_duration") && strings.Contains(wkText, "pandokos_limits_load_served") &&
			strings.Contains(wkText, "pandokos_events_relay_passes")
	})

	t.Run("the series of a role are in the process of the role", func(t *testing.T) {
		for _, c := range []struct {
			series         string
			gateway, admin bool
			worker         bool
		}{
			{"pandokos_gateway_requests", true, false, false},
			{"pandokos_sessions_open", false, true, false},
			{"pandokos_events_relay_passes", false, false, true},
			{"pandokos_reports_rollups", false, false, true},
			{"pandokos_limits_load_duration", true, false, false},         // M72: a gateway without a worker
			{"pandokos_limits_load_served", false, false, true},           // M73
			{"pandokos_limits_workers", true, false, true},                // M74: every member
			{"pandokos_database_schema_versions_ahead", true, true, true}, // M75: every role
		} {
			for name, got := range map[string]bool{"gateway": strings.Contains(gwText, c.series), "admin": strings.Contains(admText, c.series), "worker": strings.Contains(wkText, c.series)} {
				want := map[string]bool{"gateway": c.gateway, "admin": c.admin, "worker": c.worker}[name]
				if got != want {
					t.Errorf("%s in the %s process: present %v, want %v", c.series, name, got, want)
				}
			}
		}
	})

	t.Run("every series carries the roles", func(t *testing.T) {
		for name, text := range map[string]string{"gateway": gwText, "admin": admText, "worker": wkText} {
			if !strings.Contains(text, `pandokos_process_roles="`+name+`"`) {
				t.Errorf("the %s process does not export pandokos_process_roles=%q", name, name)
			}
		}
	})

	t.Run("M75 reads 0 on a database that is not ahead", func(t *testing.T) {
		for name, text := range map[string]string{"gateway": gwText, "admin": admText, "worker": wkText} {
			if v, ok := gauge(text, "pandokos_database_schema_versions_ahead"); !ok || v != 0 {
				t.Errorf("%s: versions ahead = %v (present %v), want 0", name, v, ok)
			}
		}
	})

	t.Run("the scrape needs the token", func(t *testing.T) {
		for name, p := range map[string]string{"gateway": gw.Health, "admin": adm.Health, "worker": wk.Health} {
			r := mustGet(t, "http://"+p+"/metrics", "")
			if r.Status != http.StatusUnauthorized || !strings.HasPrefix(r.Header.Get("Www-Authenticate"), "Bearer") {
				t.Errorf("%s: /metrics without the token: %d %v, want 401 with a Bearer challenge", name, r.Status, r.Header)
			}
			if r := mustGet(t, "http://"+p+"/metrics", "not-the-token"); r.Status != http.StatusUnauthorized {
				t.Errorf("%s: /metrics with a wrong token: %d, want 401", name, r.Status)
			}
		}
	})

	t.Run("the admin listener's scrape is unchanged", func(t *testing.T) {
		r := mustGet(t, "http://"+adm.Admin+"/metrics", fixture.ReadTrim(w.Inst.PlatformKey))
		if r.Status != http.StatusOK {
			t.Fatalf("/metrics on the admin listener: %d", r.Status)
		}
		if !strings.Contains(r.Body, "pandokos_sessions_open") || strings.Contains(r.Body, "pandokos_gateway_requests") {
			t.Errorf("the scrape of the admin listener does not hold the series of the admin role alone")
		}
	})
}
