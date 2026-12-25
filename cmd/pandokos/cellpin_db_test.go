package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/topology"
)

const pinnedLine = "pinned cell holds other tenants"

// pinEnv pins a process to the organization of the tenant.
func pinEnv(t *testing.T, w *topology.World, id tenant.ID) []string {
	return orgPinEnv(w.DB.OrganizationOf(t, id))
}

// lines returns the complete JSON lines of both outputs whose msg is msg.
func lines(msg string, outs ...string) []map[string]any {
	var all []map[string]any
	for _, o := range outs {
		all = append(all, fixture.CompleteLines(o, msg)...)
	}
	return all
}

// stateOf brings a tenant to a state of the table of T-1290.
var otherStates = map[string]func(t *testing.T, d *dbtest.Database, id tenant.ID){
	"active": func(*testing.T, *dbtest.Database, tenant.ID) {},
	"suspended": func(t *testing.T, d *dbtest.Database, id tenant.ID) {
		d.SuperExecReplica(t, "suspend", "UPDATE pandokos.tenant SET state = 'suspended' WHERE id = $1::uuid", id.String())
	},
	"deleting":                 func(t *testing.T, d *dbtest.Database, id tenant.ID) { d.BeginDeletion(t, id) },
	"closed with kept records": func(t *testing.T, d *dbtest.Database, id tenant.ID) { d.CompleteDeletion(t, id) },
}

func scrape(t *testing.T, p *instance.Process, token string) string {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, p.Scheme+"://"+p.Health+"/metrics", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var b strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return b.String()
}

func sample(text, prefix string) (float64, bool) {
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(l, prefix) {
			f := strings.Fields(l)
			var v float64
			if _, err := fmt.Sscan(f[len(f)-1], &v); err == nil {
				return v, true
			}
		}
	}
	return 0, false
}

// TestPinnedStartRefusesOtherTenants is T-1290, the exit criterion that a silo cell rejects another
// tenant's data at start: every role exits 1 with the line when the database holds another tenant in any
// state (active, suspended, deleting, closed with kept records), and starts when it holds none or only
// the pinned one. The line names no tenant.
func TestPinnedStartRefusesOtherTenants(t *testing.T) {
	t.Parallel()
	roles := []string{"gateway", "admin", "worker", "gateway,admin,worker"}

	t.Run("it starts with the pinned tenant only, and with none", func(t *testing.T) {
		w := topology.New(t)
		a := w.DB.SeedTenant(t, "pinned")
		for _, r := range roles {
			if r == "gateway" {
				// A gateway alone is not ready, pinned or not: it waits for a worker to load period counters
				// (sprint 8.2). The worker of the cell runs beside it.
				wk := w.Start("worker", pinEnv(t, w, a)...)
				defer w.Stop(wk)
			}
			p := w.Start(r, pinEnv(t, w, a)...)
			tier := lines("cell tier", p.Stdout.String())
			if len(tier) != 1 || tier[0]["tier"] != "silo" || tier[0]["cell"] != "silo" || tier[0]["level"] != "INFO" {
				t.Errorf("%s: the line cell tier: %v", r, tier)
			}
			if code := w.Stop(p); code != 0 {
				t.Errorf("%s: exit %d after a normal stop", r, code)
			}
		}
		empty := topology.New(t)
		p := empty.Start("gateway,admin,worker", orgPinEnv(organization.ID{0x01, 0x94, 0xd3, 0xc6, 0x9a, 0x52, 0x7c, 0x3e, 0x8f, 0x4b, 0x2d, 0x9a, 0x5c, 0x1e, 0x7b, 0x60})...)
		if code := empty.Stop(p); code != 0 {
			t.Errorf("an empty silo: exit %d", code)
		}
	})

	t.Run("a pool cell starts with any tenants, and says so", func(t *testing.T) {
		w := topology.New(t)
		w.DB.SeedTenant(t, "one")
		w.DB.SeedTenant(t, "two")
		p := w.Start("gateway,admin,worker")
		if tier := lines("cell tier", p.Stdout.String()); len(tier) != 1 || tier[0]["tier"] != "pool" {
			t.Errorf("the line cell tier: %v", tier)
		}
		if code := w.Stop(p); code != 0 {
			t.Errorf("exit %d", code)
		}
	})

	for state, bring := range otherStates {
		t.Run("another tenant, "+state, func(t *testing.T) {
			w := topology.New(t)
			a := w.DB.SeedTenant(t, "pinned")
			b := w.DB.SeedTenant(t, "someone-else")
			bring(t, w.DB, b)
			for _, r := range roles {
				got := w.StartRefused(r, pinEnv(t, w, a)...)
				if !got.Exited {
					t.Errorf("%s: the process kept running with another tenant in the database", r)
					continue
				}
				if got.Code != 1 {
					t.Errorf("%s: exit %d, want 1\n%s%s", r, got.Code, got.Stdout, got.Stderr)
				}
				ls := lines(pinnedLine, got.Stdout, got.Stderr)
				if len(ls) != 1 || ls[0]["level"] != "ERROR" {
					t.Errorf("%s: the line %q: %v", r, pinnedLine, ls)
				} else if n, _ := ls[0]["other_tenants"].(float64); n != 2 { // the tenant and its organization
					t.Errorf("%s: other_tenants = %v, want 2", r, ls[0]["other_tenants"])
				}
				if l := lines("listening", got.Stdout, got.Stderr); len(l) != 0 {
					t.Errorf("%s: a listener was opened before the refusal: %v", r, l)
				}
				for _, secret := range []string{b.String(), "someone-else"} {
					if strings.Contains(got.Stdout+got.Stderr, secret) {
						t.Errorf("%s: the output names the other tenant (%s)", r, secret)
					}
				}
			}
		})
	}
}

// TestPinCheckWhileRunning is T-1291: a tenant imported under a running silo turns every listener of it not
// ready within the interval of the check, the line is written at each run, M77 reads the count; when the
// tenant is gone the cell is ready again and M77 reads 0.
func TestPinCheckWhileRunning(t *testing.T) {
	t.Parallel()
	w := topology.New(t)
	a := w.DB.SeedTenant(t, "pinned")
	tokenPath := testutil.WriteSecret(t, "scrape-token-pin", "pin-scrape-token-9d41c7e20ab35f68")
	const token = "pin-scrape-token-9d41c7e20ab35f68"
	p := w.Start("gateway,admin,worker", append(pinEnv(t, w, a), topology.CellCheckIntervalEnv+"=1s", "PANDOKOS_LISTENERS_HEALTH_METRICS_TOKEN_FILE="+tokenPath)...)
	addrs := map[string]string{"inference": p.Inference, "admin": p.Admin, "health": p.Health}
	ready := func(want int) func() bool {
		return func() bool {
			for _, addr := range addrs {
				resp, err := http.Get("http://" + addr + "/readyz")
				if err != nil {
					return false
				}
				resp.Body.Close()
				if resp.StatusCode != want {
					return false
				}
			}
			return true
		}
	}
	if !ready(200)() {
		t.Fatal("the silo is not ready before the import")
	}
	if v, ok := sample(scrape(t, p, token), "pandokos_cell_other_tenants"); !ok || v != 0 {
		t.Errorf("M77 with no other tenant: %v (present %v), want 0", v, ok)
	}

	b := w.DB.SeedTenant(t, "imported")
	testutil.Eventually(t, 15*time.Second, "every listener turns not ready", ready(503))
	testutil.Eventually(t, 15*time.Second, "the line", func() bool { return len(lines(pinnedLine, p.Stdout.String())) >= 1 })
	if v, ok := sample(scrape(t, p, token), "pandokos_cell_other_tenants"); !ok || v != 2 { // the tenant and its organization
		t.Errorf("M77 with one other tenant: %v (present %v), want 2", v, ok)
	}
	n := len(lines(pinnedLine, p.Stdout.String()))
	testutil.Eventually(t, 10*time.Second, "the line again at the next run", func() bool { return len(lines(pinnedLine, p.Stdout.String())) > n })
	for _, l := range lines(pinnedLine, p.Stdout.String()) {
		if l["level"] != "ERROR" {
			t.Errorf("level %v", l["level"])
		}
	}
	if strings.Contains(p.Stdout.String(), b.String()) {
		t.Error("a line names the other tenant")
	}
	// The pinned tenant is refused nothing, and the process did not exit: it fails closed by being not ready.
	select {
	case <-p.Exited():
		t.Fatal("the process exited: a running cell turns not ready, it does not stop")
	default:
	}

	// The tenant is removed (as the release of a move does): the cell is ready again.
	w.DB.SuperExecReplica(t, "remove the imported organization", "DELETE FROM pandokos.organization WHERE id = (SELECT organization_id FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid)", b.String())
	w.DB.SuperExecReplica(t, "remove the link of the imported tenant", "DELETE FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid", b.String())
	w.DB.SuperExecReplica(t, "remove the imported tenant", "DELETE FROM pandokos.tenant WHERE id = $1::uuid", b.String())
	testutil.Eventually(t, 15*time.Second, "every listener is ready again", ready(200))
	testutil.Eventually(t, 15*time.Second, "M77 reads 0 again", func() bool {
		v, ok := sample(scrape(t, p, token), "pandokos_cell_other_tenants")
		return ok && v == 0
	})
	if code := w.Stop(p); code != 0 {
		t.Errorf("exit %d", code)
	}
}

// TestWorkerSkipsForeignTenant is T-1292: with a foreign tenant present under a running pinned cell, no job
// of the worker writes or reads its rows (a deletion that is due is not run, its events are not relayed, its
// usage is not rolled up), and the refusal is one line per pass that names no tenant.
func TestWorkerSkipsForeignTenant(t *testing.T) {
	t.Parallel()
	w := topology.New(t)
	a := w.DB.SeedTenant(t, "pinned")
	p := w.Start("worker", append(pinEnv(t, w, a), topology.CellCheckIntervalEnv+"=1s",
		"PANDOKOS_REPORTS_ROLLUP_INTERVAL=10s", "PANDOKOS_TENANT_DELETION_INTERVAL=10s", "PANDOKOS_TENANT_DELETION_GRACE_PERIOD=0s",
		"PANDOKOS_EVENTS_RETENTION_INTERVAL=10s", "PANDOKOS_EVENTS_RELAY_INTERVAL=1s")...)

	b := w.DB.SeedTenant(t, "foreign")
	w.DB.SeedUsageRecords(t, b, 5)
	dest, _ := w.DB.SeedEventDestination(t, b, "http://localhost:9/hook")
	_ = dest
	w.DB.RequestDeletion(t, b, time.Now().Add(-time.Minute))
	before := w.DB.TableDigests(t, b)
	rowsBefore := w.DB.Count(t, `SELECT count(*)::int FROM pandokos.audit_event WHERE tenant_id = $1::uuid`, b.String())

	// Several passes of every job.
	testutil.Eventually(t, 30*time.Second, "the refusal is written", func() bool { return len(lines("tenant refused by the cell pin", p.Stdout.String())) >= 1 })
	time.Sleep(25 * time.Second)

	after := w.DB.TableDigests(t, b)
	for table, d := range before {
		if after[table] != d {
			t.Errorf("a job changed the rows of the foreign tenant in %s", table)
		}
	}
	if n := w.DB.Count(t, `SELECT count(*)::int FROM pandokos.audit_event WHERE tenant_id = $1::uuid`, b.String()); n != rowsBefore {
		t.Errorf("the foreign tenant's audit log gained %d rows", n-rowsBefore)
	}
	if n := w.DB.Count(t, `SELECT count(*)::int FROM pandokos.usage_rollup WHERE tenant_id = $1::uuid`, b.String()); n != 0 {
		t.Errorf("%d rollup rows of the foreign tenant", n)
	}
	if n := w.DB.Count(t, `SELECT count(*)::int FROM pandokos.tenant WHERE id = $1::uuid AND state = 'deleting'`, b.String()); n != 0 {
		t.Error("the deletion of the foreign tenant began")
	}
	refused := lines("tenant refused by the cell pin", p.Stdout.String())
	if len(refused) == 0 {
		t.Fatal("no line says a tenant was refused")
	}
	passes := 25/10 + 6 // generous: the jobs of the worker run every 10 s, the relay every second, one line per pass of a job
	if len(refused) > passes*8 {
		t.Errorf("%d lines in 25 s: it must be one per pass, not one per tenant per row", len(refused))
	}
	for _, l := range refused {
		if l["level"] != "WARN" || l["guard"] != "store" {
			t.Errorf("line %v: want level WARN and guard store", l)
		}
	}
	if strings.Contains(p.Stdout.String(), b.String()) || strings.Contains(p.Stdout.String(), "foreign") {
		t.Error("a line names the foreign tenant")
	}
	// The pinned tenant is served as always: the worker did not stop.
	select {
	case <-p.Exited():
		t.Fatal("the worker exited")
	default:
	}
	if code := w.Stop(p); code != 0 {
		t.Errorf("exit %d", code)
	}
}
