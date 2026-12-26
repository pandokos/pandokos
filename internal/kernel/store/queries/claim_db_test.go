package queries_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
)

const claimReceiver = "https://hooks.example.test/in"

// tenantDestinations is how many destinations a tenant may have.
const tenantDestinations = 8

// beginClaim claims up to limit destinations in a transaction that is left open.
func beginClaim(t *testing.T, conn *pgx.Conn, limit int) (pgx.Tx, []string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.scope', 'platform', true)`); err != nil {
		t.Fatal(err)
	}
	rows, err := tx.Query(ctx, `SELECT c.destination_id::text FROM pandokos.outbox_relay_claim(pandokos.uuid_v7(), 60, $1::integer) c`, limit)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return tx, ids
}

func seedDestinations(t *testing.T, d *dbtest.Database, name string, n int) (tid tenant.ID, ids []string) {
	t.Helper()
	tid = d.SeedTenant(t, name)
	for i := range n {
		id, _ := d.SeedEventDestinationNamed(t, tid, fmt.Sprintf("d%d", i), claimReceiver)
		ids = append(ids, id)
	}
	return tid, ids
}

// A claim that finds nothing visits every tenant with a destination. What it reads grows with the tenants, not with the
// destinations that each of them has.
func TestClaimReadsATenantOnce(t *testing.T) {
	reads := func(perTenant int) (n int64) {
		d := dbtest.NewMigrated(t)
		for i := range 3 {
			seedDestinations(t, d, fmt.Sprintf("reads-%d", i), perTenant)
		}
		tx, ids := beginClaim(t, d.Connect(t, "worker"), 4)
		if len(ids) != 0 {
			t.Fatalf("claimed %v, want nothing: no destination has an event to receive", ids)
		}
		if err := tx.QueryRow(context.Background(), `SELECT seq_scan + idx_scan FROM pg_catalog.pg_stat_xact_all_tables
			WHERE relid = 'pandokos.event_destination'::pg_catalog.regclass`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	one, many := reads(1), reads(tenantDestinations)
	if one < 3 {
		t.Fatalf("%d reads for three tenants: the count does not see them", one)
	}
	if many != one {
		t.Errorf("three tenants with %d destinations each cost %d reads of their destinations, want the %d of one destination each", tenantDestinations, many, one)
	}
}

// Destinations that always have work are claimed in turn, whatever tenant they are of: with n of them and claims of
// limit, each is in one of any n/limit claims in a row, rounded up. Neither a tenant with many destinations nor idle
// destinations beside them change that.
func TestClaimGivesEveryDestinationItsTurn(t *testing.T) {
	d := dbtest.NewMigrated(t)
	super, worker := d.Super(t), d.Connect(t, "worker")
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	var due []string
	for i, layout := range []struct{ due, idle int }{{tenantDestinations, 0}, {1, tenantDestinations - 1}, {1, 0}, {3, 2}, {1, 0}, {0, 2}} {
		tid, ids := seedDestinations(t, d, fmt.Sprintf("turn-%d", i), layout.due+layout.idle)
		d.SeedUsageRecords(t, tid, 1)
		// The idle ones have received everything; they were never claimed, so every claim looks at them first.
		if _, err := super.Exec(ctx, `UPDATE pandokos.event_destination SET cursor_seq = 1 WHERE id = ANY($1::uuid[])`, ids[layout.due:]); err != nil {
			t.Fatal(err)
		}
		due = append(due, ids[:layout.due]...)
	}
	const limit = 3
	most := (len(due) + limit - 1) / limit
	last := map[string]int{}
	for n := 1; n <= 5*most; n++ {
		tx, ids := beginClaim(t, worker, limit)
		if len(ids) != limit {
			t.Fatalf("claim %d gave %d destinations, want %d", n, len(ids), limit)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		// Settled at once with work left: due again.
		if _, err := super.Exec(ctx, `UPDATE pandokos.event_destination SET lease_token = NULL, lease_until = NULL WHERE id = ANY($1::uuid[])`, ids); err != nil {
			t.Fatal(err)
		}
		for _, id := range ids {
			if !slices.Contains(due, id) {
				t.Fatalf("claim %d gave a destination that has nothing to receive", n)
			}
			last[id] = n
		}
		for _, id := range due {
			if n-last[id] >= most {
				t.Fatalf("a destination with work was in none of the claims %d to %d, want one of any %d", last[id]+1, n, most)
			}
		}
	}
}

// A claim beside one that is still open takes other destinations of the same tenant, as many as it asked for.
func TestClaimPassesOverWhatAnotherWorkerClaims(t *testing.T) {
	d := dbtest.NewMigrated(t)
	tid, _ := seedDestinations(t, d, "beside", tenantDestinations)
	d.SeedUsageRecords(t, tid, 1)
	const limit = tenantDestinations / 2
	_, first := beginClaim(t, d.Connect(t, "worker"), limit)
	_, second := beginClaim(t, d.Connect(t, "worker"), limit)
	if len(first) != limit || len(second) != limit {
		t.Fatalf("the claims gave %d and %d destinations, want %d each", len(first), len(second), limit)
	}
	for _, id := range second {
		if slices.Contains(first, id) {
			t.Errorf("both claims gave %s", id)
		}
	}
}

// A test request and a dead letter to replay are work by themselves: for a tenant that has nothing else, beside others of
// its destinations that have none.
func TestClaimFindsTheOnlyWorkOfATenant(t *testing.T) {
	d := dbtest.NewMigrated(t)
	super := d.Super(t)
	ctx := context.Background()
	var want []string
	for name, change := range map[string]string{
		"test": `UPDATE pandokos.event_destination SET enabled = false, test_requested_at = now(), test_event_id = pandokos.uuid_v7() WHERE id = $1::uuid`,
		"replay": `INSERT INTO pandokos.outbox_dead_letter (tenant_id, destination_id, seq, event_id, type, state, attempts, reason)
			SELECT y.tenant_id, y.id, 1, pandokos.uuid_v7(), 'io.pandokos.usage.recorded.v1', 'replay', 10, 'status' FROM pandokos.event_destination y WHERE y.id = $1::uuid`,
	} {
		_, ids := seedDestinations(t, d, "only-"+name, 3)
		if _, err := super.Exec(ctx, change, ids[1]); err != nil {
			t.Fatal(err)
		}
		want = append(want, ids[1])
	}
	_, got := beginClaim(t, d.Connect(t, "worker"), 10)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("claimed %v, want %v", got, want)
	}
}
