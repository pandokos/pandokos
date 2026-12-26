package queries_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
	"github.com/pandokos/pandokos/test/dbtest"
)

// TestUsageSumsWithoutJIT: on a database that compiles every statement, the report and the load of the counters
// compile when nothing says otherwise, and not after store.WithoutJIT; the setting ends with the transaction.
func TestUsageSumsWithoutJIT(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	d.CompileEverything(t)
	tid := d.SeedTenant(t, "jit")
	c := planContext(t)
	now := time.Now().UTC()
	from, to := now.Add(-3*time.Hour).Truncate(time.Hour), now.Truncate(time.Hour)
	d.SeedUsage(t, tid, dbtest.UsageRow{StartedAt: from.Add(time.Minute), InputTokens: 10})

	for name, s := range map[string]struct {
		role store.Role
		run  func(ctx context.Context, q *queries.Queries) error
	}{
		"the report": {store.RoleAdmin, func(ctx context.Context, q *queries.Queries) error {
			_, err := q.UsageReport(ctx, queries.UsageReportParams{ByModel: true, MaxRows: 1000, Bounds: []time.Time{from, to}})
			return err
		}},
		"the counters": {store.RoleWorker, func(ctx context.Context, q *queries.Queries) error {
			_, err := q.AggregateUsageForLimits(ctx, queries.AggregateUsageForLimitsParams{FromTime: from, LiveFrom: to, ToTime: now})
			return err
		}},
	} {
		t.Run(name, func(t *testing.T) {
			db := d.OpenSized(t, s.role, 1) // one connection: the setting would reach the next transaction
			compiles := func(without bool) bool {
				t.Helper()
				var out []byte
				err := db.WithTenant(c, tid, func(ctx context.Context, tx store.Tx) error {
					if without {
						if err := store.WithoutJIT(ctx, tx); err != nil {
							return err
						}
					}
					return s.run(ctx, queries.New(explainingTx{tx, false, &out}))
				})
				if err != errPlanTaken { //nolint:errorlint // WithTenant returns the error of the function
					t.Fatal(err)
				}
				var plans []map[string]json.RawMessage
				if err := json.Unmarshal(out, &plans); err != nil || len(plans) != 1 || plans[0]["Plan"] == nil {
					t.Fatalf("plan: %v\n%s", err, out)
				}
				return plans[0]["JIT"] != nil
			}
			if !compiles(false) {
				t.Fatal("the statement does not compile on its own: the test proves nothing")
			}
			if compiles(true) {
				t.Error("the statement compiles after store.WithoutJIT")
			}
			if err := db.WithTenant(c, tid, store.WithoutJIT); err != nil { // one that commits
				t.Fatal(err)
			}
			if !compiles(false) {
				t.Error("the setting outlives the transaction")
			}
		})
	}
}
