//go:build upgrade

package upgrade

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/valkeytest"
)

// governanceModel is the model of the grants of the test: availability selected, so that only the tenants that
// hold a grant reach it.
const governanceModel = fakeprovider.ModelDetails

// zoneOfTenantD is the time zone of the tenant that has one of its own.
const zoneOfTenantD = "Etc/GMT-5"

// ids is the identifiers of a query of one column, sorted.
func (w *world) ids(query string, args ...any) []string {
	w.t.Helper()
	var out []string
	w.db.WithSuper(w.t, func(ctx context.Context, c *pgx.Conn) {
		rows, err := c.Query(ctx, query, args...)
		if err != nil {
			w.t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				w.t.Fatal(err)
			}
			out = append(out, s)
		}
		if err := rows.Err(); err != nil {
			w.t.Fatal(err)
		}
	})
	slices.Sort(out)
	return out
}

// ceilings reads what a binary of v0.4.1 enforces on tenants (the table it writes) and what a binary of v0.5
// enforces on organizations (the table the mirror fills): identifier and value of each rule, sorted.
func (w *world) ceilings(table string) []string {
	w.t.Helper()
	return w.ids(`SELECT id::text || '=' || limit_value::text FROM pandokos.` + table)
}

// grantedTenants reads the grants of the table of v0.4.1 (which both binaries write) and grantedOrganizations those
// of the organizations, each as "model/tenant" (an organization's grant for each of its tenants).
func (w *world) grantedTenants() []string {
	w.t.Helper()
	return w.ids(`SELECT model_id::text || '/' || tenant_id::text FROM pandokos.model_tenant_grant`)
}

func (w *world) grantedOrganizations() []string {
	w.t.Helper()
	return w.ids(`SELECT g.model_id::text || '/' || l.tenant_id::text FROM pandokos.model_organization_grant g
		JOIN pandokos.organization_tenant l ON l.organization_id = g.organization_id`)
}

// callModel makes one completion of the tenant on the process.
func (w *world) callModel(p *instance.Process, tenant, model string) int {
	w.t.Helper()
	status, _ := p.Call(w.t, w.tenants[tenant].InferenceKey, model)
	return status
}

// upgradeStatus is the output of `upgrade status` of this tree.
func upgradeStatus(t *testing.T, w *world) string {
	t.Helper()
	code, out, errs := instance.Build(t).Run(t, w.env, "upgrade", "status")
	if code != 0 {
		t.Fatalf("upgrade status: exit %d\n%s%s", code, out, errs)
	}
	return out
}

// T-1580 is the upgrade of an installation of v0.4.1 that has tenant grants and platform ceilings (per tenant
// and the default) to governance by organizations: the roll-out with a gateway of each binary on one database
// and one counter store, then `upgrade complete`. What v0.4.1 enforced is enforced by both binaries, v0.4.1
// keeps reading and writing the old tables and its writes are followed by the new ones within a worker pass,
// a worker of v0.4.1 never loads, folds or rebases the counters of an organization (ADR 0092 point 12), and after
// completion the ceilings and grants are on organizations with their identifiers and their days unchanged.
func TestGovernanceUpgrade(t *testing.T) {
	t.Parallel()
	vk := valkeytest.New(t)
	// A horizon of the reconciliation of about two minutes (1 s + 2 s + 2 min), so that a fold passes the requests of
	// the test within it.
	short := []string{"PANDOKOS_LIMITS_REQUEST_BODY_READ_TIMEOUT=1s", "PANDOKOS_LIMITS_MAX_REQUEST_DURATION=2s"}
	w := newWorld(t, append(append(vk.Env(vk.Addr()), jobEnv...), short...)...)
	a, b, c := w.tenants["a"], w.tenants["b"], w.tenants["c"]

	// The world of v0.4.1: a model that needs a grant (held by tenant a), the default ceiling of every tenant,
	// a per-day ceiling of 4 requests on tenants b and c, and a tenant of its own time zone with one.
	w.cli(w.admin, "model", "create", "--availability", "selected", "openai/"+governanceModel)
	w.cli(w.admin, "model", "grant", "--tenant", a.ID, "openai/"+governanceModel)
	w.cli(w.admin, "platform-limit", "create", "--metric", "requests_per_day", "--limit", "1000")
	ruleB := idOf(t, w.cli(w.admin, "platform-limit", "create", "--for-tenant", b.ID, "--metric", "requests_per_day", "--limit", "4"))
	idOf(t, w.cli(w.admin, "platform-limit", "create", "--for-tenant", c.ID, "--metric", "requests_per_day", "--limit", "4"))
	w.provision("d", w.cli, func(tn *tenantW) {
		tn.ID = idOf(t, w.cli(w.admin, "tenant", "create", "--time-zone", zoneOfTenantD, "--admin-key-out", tn.Admin, tn.Name))
	})
	d := w.tenants["d"]
	idOf(t, w.cli(w.admin, "platform-limit", "create", "--for-tenant", d.ID, "--metric", "requests_per_day", "--limit", "50"))

	oldRules := w.ceilings("platform_limit_rule")
	if len(oldRules) != 4 {
		t.Fatalf("the world of v0.4.1 has %d platform ceilings, want 4: %v", len(oldRules), oldRules)
	}
	oldGrants := w.grantedTenants()
	if len(oldGrants) != 1 {
		t.Fatalf("the world of v0.4.1 has %d tenant grants, want 1: %v", len(oldGrants), oldGrants)
	}
	// What a tenant of the world sees of the model, as v0.4.1 enforces it.
	grantMatrix := func(p *instance.Process) map[string]int {
		return map[string]int{"a": w.callModel(p, "a", governanceModel), "b": w.callModel(p, "b", governanceModel), "d": w.callModel(p, "d", governanceModel)}
	}
	before := grantMatrix(w.proc)
	if before["a"] != http.StatusOK || before["b"] == http.StatusOK || before["d"] == http.StatusOK {
		t.Fatalf("v0.4.1: the model of the grants answers %v, want 200 for the tenant that holds the grant only", before)
	}

	// The roll-out: migrate while v0.4.1 serves, then a gateway of v0.5 next to it.
	cur := instance.Build(t).WithCanaries(w.inst.Canaries)
	if code, out, errs := cur.Run(t, w.env, "migrate"); code != 0 {
		t.Fatalf("migrate while v0.4.1 serves: exit %d\n%s%s", code, out, errs)
	}
	old := w.proc
	fresh := cur.Serve(t, w.env)
	fresh.Ready(t)
	if got := upgradeStatus(t, w); !strings.Contains(got, "governance: mirrored") {
		t.Errorf("upgrade status before completion does not say `governance: mirrored`:\n%s", got)
	}

	// Nothing changes for what the tenants see, on either binary.
	for name, p := range map[string]*instance.Process{"v0.4.1": old, "v0.5": fresh} {
		for tenant, status := range grantMatrix(p) {
			if status != before[tenant] {
				t.Errorf("%s answers %d for tenant %s on the model of the grants, v0.4.1 answered %d before the roll-out", name, status, tenant, before[tenant])
			}
		}
	}

	// The mirror: the new tables hold what the old ones hold, with the identifiers of the rules.
	testutil.Eventually(t, 3*time.Minute, "the ceilings of v0.4.1 mirrored on organizations", func() bool {
		return slices.Equal(w.ceilings("platform_organization_limit"), oldRules)
	})
	testutil.Eventually(t, time.Minute, "the grant of v0.4.1 mirrored on the organization", func() bool {
		return slices.Equal(w.grantedOrganizations(), oldGrants)
	})
	if got := w.ids(`SELECT time_zone FROM pandokos.organization_limit_setting`); !slices.Equal(got, []string{zoneOfTenantD}) {
		t.Errorf("the organizations count their days in %v, want only the tenant's own zone %s", got, zoneOfTenantD)
	}

	// v0.5 refuses governance writes until the conversion; v0.4.1 keeps writing, and its writes are followed.
	if code, out, errs := fresh.CLI(t, w.admin, "platform-limit", "update", "--limit", "9", ruleB); code == 0 || !strings.Contains(out+errs, "upgrade_pending") {
		t.Errorf("a governance write of v0.5 before completion: exit %d, want a refusal naming upgrade_pending\n%s%s", code, out, errs)
	}
	w.cli(w.admin, "platform-limit", "update", "--limit", "3", ruleB)
	w.cli(w.admin, "model", "grant", "--tenant", d.ID, "openai/"+governanceModel)
	oldRules, oldGrants = w.ceilings("platform_limit_rule"), w.grantedTenants()
	testutil.Eventually(t, 3*time.Minute, "the write of v0.4.1 followed within a worker pass", func() bool {
		return slices.Equal(w.ceilings("platform_organization_limit"), oldRules) && slices.Equal(w.grantedOrganizations(), oldGrants)
	})
	testutil.Eventually(t, time.Minute, "the grant of v0.4.1 to d to reach both binaries", func() bool {
		return w.callModel(old, "d", governanceModel) == http.StatusOK && w.callModel(fresh, "d", governanceModel) == http.StatusOK
	})
	if status := w.callModel(fresh, "b", governanceModel); status != before["b"] {
		t.Errorf("v0.5 answers %d for the tenant without a grant, want %d", status, before["b"])
	}

	// The mixed fleet: a per-day ceiling is refused by both binaries at the same total (3 for b, 4 for c),
	// whichever binary counted first. The counters of the two binaries are rebuilt from one ledger: the
	// binary that did not count waits for the next reconciliation of the worker.
	const reconcile = 25 * time.Second // two intervals of jobEnv and a margin
	count := func(p *instance.Process, tenant string, n int) {
		t.Helper()
		for i := range n {
			if status := w.call(t, p, tenant); status != http.StatusOK {
				t.Fatalf("call %d of tenant %s within its ceiling: %d", i+1, tenant, status)
			}
		}
	}
	refused := func(name string, p *instance.Process, tenant string) {
		t.Helper()
		if status, body := p.Call(t, w.tenants[tenant].InferenceKey, fakeprovider.ModelBasic); status != http.StatusTooManyRequests || !strings.Contains(body, "quota_exceeded") {
			t.Errorf("%s admits or refuses wrongly a call of tenant %s above the platform's ceiling: %d %.200s", name, tenant, status, body)
		}
	}
	count(old, "b", 2)
	testutil.Eventually(t, 30*time.Second, "the ledger of b", func() bool { return w.usageCount(b.ID, "ok") == 2 })
	count(fresh, "b", 1) // v0.5 counts the two of v0.4.1 on the organization
	refused("v0.5", fresh, "b")
	count(fresh, "c", 4)
	refused("v0.5", fresh, "c")
	testutil.Eventually(t, 30*time.Second, "the ledger of b and c", func() bool { return w.usageCount(b.ID, "ok") == 3 && w.usageCount(c.ID, "ok") == 4 })
	time.Sleep(reconcile)
	refused("v0.4.1", old, "b")
	refused("v0.4.1", old, "c")
	if n := w.usageCount(b.ID, "ok") + w.usageCount(c.ID, "ok"); n != 7 {
		t.Errorf("the two binaries admitted %d requests of b and c in all, want 3 and 4", n)
	}

	// A worker of v0.4.1 beside a gateway of v0.5 that has no worker role: the v0.4.1 instance is the only worker.
	// It reads the ledger of a tenant for whatever identifier it is given, so if it loaded or folded the
	// organization's counters it would put nothing in place of what they count. Across its folds, past every
	// request of the test, the platform's day ceiling on the organizations stays enforced by v0.5.
	fresh.Stop(t)
	gw := cur.Serve(t, w.env, "--role", "gateway")
	gw.Ready(t)
	refused("the v0.5 gateway", gw, "b")
	refused("the v0.5 gateway", gw, "c")
	past := time.Now().Add(time.Minute).Unix()
	state := vk.Prefix() + ":1:{" + b.ID + "}:m"
	store := vk.Admin(t)
	testutil.Eventually(t, 5*time.Minute, "a fold of the v0.4.1 worker past the requests of the test", func() bool {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		r, err := store.Do(ctx, "HGET", state, "c")
		if err != nil {
			t.Fatal(err)
		}
		cut, err := strconv.ParseInt(r.Str, 10, 64)
		return err == nil && cut >= past
	})
	time.Sleep(reconcile) // the pass that folded the tenant has gone through every owner of the index it reads
	refused("the v0.5 gateway after the folds of the v0.4.1 worker", gw, "b")
	refused("the v0.5 gateway after the folds of the v0.4.1 worker", gw, "c")
	if n := w.usageCount(b.ID, "ok") + w.usageCount(c.ID, "ok"); n != 7 {
		t.Errorf("after the folds of the v0.4.1 worker the binaries admitted %d requests of b and c in all, want 3 and 4", n)
	}
	gw.Stop(t)
	fresh = cur.Serve(t, w.env)
	fresh.Ready(t)

	// Completion: v0.4.1 stops, the last mirror is made and the conversion is final.
	old.Stop(t)
	completeUpgrade(t, w)
	if got := upgradeStatus(t, w); !strings.Contains(got, "governance: converted") {
		t.Errorf("upgrade status after completion does not say `governance: converted`:\n%s", got)
	}
	if got := w.ceilings("platform_organization_limit"); !slices.Equal(got, oldRules) {
		t.Errorf("after completion the ceilings of organizations are %v, want those of v0.4.1 with their identifiers: %v", got, oldRules)
	}
	if got := w.grantedOrganizations(); !slices.Equal(got, oldGrants) {
		t.Errorf("after completion the grants of organizations are %v, want %v", got, oldGrants)
	}
	if got := w.ids(`SELECT time_zone FROM pandokos.organization_limit_setting`); !slices.Equal(got, []string{zoneOfTenantD}) {
		t.Errorf("after completion the organizations count their days in %v, want only %s", got, zoneOfTenantD)
	}
	if got := grantMatrix(fresh); got["a"] != http.StatusOK || got["b"] == http.StatusOK || got["d"] != http.StatusOK {
		t.Errorf("after completion the model of the grants answers %v, want 200 for a and d", got)
	}
	refused("v0.5", fresh, "b")
	refused("v0.5", fresh, "c")

	// Governance writes are open and are the only ones read from now on.
	w.proc = fresh
	w.cli(w.admin, "platform-limit", "update", "--limit", "2", ruleB)
	if got := w.ids(`SELECT limit_value::text FROM pandokos.platform_organization_limit WHERE id = $1::uuid`, ruleB); !slices.Equal(got, []string{"2"}) {
		t.Errorf("a governance write of v0.5 after completion left the ceiling of b at %v, want 2", got)
	}
	if got := w.ids(`SELECT limit_value::text FROM pandokos.platform_limit_rule WHERE id = $1::uuid`, ruleB); !slices.Equal(got, []string{"3"}) {
		t.Errorf("a governance write of v0.5 reached the table of v0.4.1: the ceiling is %v, want 3 as v0.4.1 left it", got)
	}
}
