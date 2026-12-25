//go:build load

package load_test

// The first call of a tenant with a monthly budget, whose counter is not in Valkey and is loaded from the usage
// ledger. In a process of every role the gateway loads it itself; a gateway alone asks the worker, through a list in
// Valkey. One more tenant has spent its budget: its first call must be refused, which shows that the counter that
// decides is the one of the ledger.

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/load/drive"
	"github.com/pandokos/pandokos/test/valkeytest"
)

func counterLoad(t *testing.T, x *experiment) {
	n, each := 500, 200
	if x.short {
		n, each = 20, 20
	}
	store := valkeytest.New(t)
	w := x.world(t, worldOptions{env: store.Env(store.Addr())})
	// A call under a budget is refused when its model has no price.
	w.cli(t, w.inst.PlatformKey, "price", "override", "--currency", "USD", "--rate", "input=3", "--rate", "output=6", "openai/"+model)
	tenants := w.seed(t, n+2, w.localKeys(t))
	spent, warm, tenants := tenants[n], tenants[n+1], tenants[:n]
	w.seedBudgets(t, append([]seededTenant{warm}, tenants...), 1_000_000_000_000)
	w.seedBudgets(t, []seededTenant{spent}, 1)
	w.seedRecords(t, tenants, each, "0.001")
	w.seedRecords(t, []seededTenant{spent}, each, "10")
	// The rollup takes the records that are a minute old, at the start of the worker and then each minute.
	time.Sleep(65 * time.Second)
	w.restart(t)
	w.rolledUp(t, (n+1)*each)

	body := chat(text2KB, false)
	for _, split := range []bool{false, true} {
		roles := "every role in one process"
		w.proc.Stop(t)
		store.Wipe(t)
		var worker *instance.Process
		if split {
			roles = "a gateway and a worker apart"
			p := w.inst.Serve(t, "--role", "worker")
			p.Ready(t)
			worker = p
			w.proc = w.inst.Serve(t, "--role", "gateway")
			w.proc.Ready(t)
		} else {
			w.serve(t)
		}
		// The catalogue is loaded by the call of another tenant.
		w.awaitStatus(t, w.through(), warm.key)
		client := &http.Client{Timeout: time.Minute, Transport: &http.Transport{MaxIdleConnsPerHost: 100}}
		if status := post(client, caller(w.through(), spent.key, body)); !strings.HasPrefix(status, "status 429") {
			t.Errorf("A LIMIT WAS PASSED or could not be verified: with %s, the first call of a tenant over its budget got %q", roles, status)
		}
		first := seededCallers(body, tenants, w.through())
		for _, phase := range []struct {
			name     string
			callers  []drive.Caller
			parallel int
		}{
			{"first call, one at a time", first[:n/10], 1},
			{"first call, all the others at once", first[n/10:], 0},
			{"again, the counter is there", first, 16},
		} {
			r := burst(t, client, phase.callers, phase.parallel)
			x.table(t, "calls", []string{"Processes", "Phase", "Records a tenant this month", "Calls", "Failed", "p50 (ms)", "p99 (ms)", "Highest (ms)", "Kinds of failure"},
				[]string{roles, phase.name, strconv.Itoa(each), strconv.Itoa(len(phase.callers)), strconv.FormatInt(r.failed(), 10),
					msText(r.times.Quantile(0.5)), msText(r.times.Quantile(0.99)), msText(r.times.Max()), kindsText(r.failures)})
		}
		client.CloseIdleConnections()
		if worker != nil {
			worker.Stop(t)
		}
	}
}

// seedBudgets gives each tenant a monthly budget of this value.
func (w *world) seedBudgets(t *testing.T, tenants []seededTenant, value int64) {
	t.Helper()
	ids := make([]string, len(tenants))
	for i, s := range tenants {
		ids[i] = s.id.String()
	}
	w.db.WithSuper(t, func(ctx context.Context, c *dbtest.SuperConn) {
		tx, err := c.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		for _, statement := range []struct {
			sql  string
			args []any
		}{
			{"SET LOCAL session_replication_role = replica", nil},
			{`INSERT INTO pandokos.limit_rule (tenant_id, subject_kind, metric, limit_value, currency)
				SELECT t, 'tenant', 'cost_per_month', $2, 'USD' FROM unnest($1::uuid[]) AS t`, []any{ids, value}},
		} {
			if _, err := tx.Exec(ctx, statement.sql, statement.args...); err != nil {
				t.Fatal(err)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	})
}

// seedRecords writes usage records of the current month for each tenant, each of this cost.
func (w *world) seedRecords(t *testing.T, tenants []seededTenant, each int, cost string) {
	t.Helper()
	ids, accounts := make([]string, len(tenants)), make([]string, len(tenants))
	for i, s := range tenants {
		ids[i], accounts[i] = s.id.String(), s.sa
	}
	w.db.WithSuper(t, func(ctx context.Context, c *dbtest.SuperConn) {
		if _, err := c.Exec(ctx, `INSERT INTO pandokos.usage_record (tenant_id, id, started_at, request_id, principal_kind, principal_id,
				provider, api_family, operation, outcome, duration_ms, input_source, output_source, cost_status, cost, currency,
				price_version_id, credential_id)
			SELECT u.t, pandokos.uuid_v7(), date_trunc('month', now(), 'UTC') + random() * (now() - date_trunc('month', now(), 'UTC')),
				md5(random()::text), 'service_account', u.a::text, 'openai', 'openai', 'chat', 'ok', 10, 'none', 'none',
				'known', $3::numeric, 'USD', gen_random_uuid(), gen_random_uuid()
			  FROM unnest($1::uuid[], $2::uuid[]) AS u(t, a), generate_series(1, $4::int)`, ids, accounts, cost, each); err != nil {
			t.Fatal(err)
		}
	})
}

// rolledUp waits until the rollup holds this many requests.
func (w *world) rolledUp(t *testing.T, requests int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Minute)
	for {
		var held int
		w.db.WithSuper(t, func(ctx context.Context, c *dbtest.SuperConn) {
			if err := c.QueryRow(ctx, "SELECT COALESCE(sum(requests), 0) FROM pandokos.usage_rollup WHERE credential").Scan(&held); err != nil {
				t.Fatal(err)
			}
		})
		if held >= requests {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the rollup holds %d requests of %d after 5 minutes", held, requests)
		}
		time.Sleep(time.Second)
	}
}
