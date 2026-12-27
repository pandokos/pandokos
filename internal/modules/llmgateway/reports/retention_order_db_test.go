package reports_test

import (
	"slices"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/reports"
	"github.com/pandokos/pandokos/test/dbtest"
)

// TestRetentionStopsAtTheFirstRowToKeep: a pass removes the rows of a log before the first one that is not old, in the
// log of the platform, of a tenant and of a deleted tenant. A row that has the time of a clock that was years behind
// takes no other with it: it stays until every row before it is old. One of a clock that was ahead stops the removal.
func TestRetentionStopsAtTheFirstRowToKeep(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	at := func(back int) time.Time {
		return time.Date(now.Year(), now.Month()-time.Month(back), 1, 0, 0, 0, 0, time.UTC)
	}
	for name, c := range map[string]struct {
		rows []int // how many months old each row is, in the order of the chain
		left []int // the ones that a retention of 24 months leaves
		then []int // and one of 2 months after it
	}{
		"in order":             {[]int{40, 30, 5, 0}, []int{5, 0}, []int{0}},
		"a clock years behind": {[]int{40, 30, 5, 36, 0}, []int{5, 36, 0}, []int{0}},
		"a clock years ahead":  {[]int{40, -36, 30, 0}, []int{-36, 30, 0}, []int{-36, 30, 0}},
		"nothing old before":   {[]int{0, 36, 0}, []int{0, 36, 0}, []int{0, 36, 0}},
		"all old":              {[]int{40, 30, 36}, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := dbtest.NewMigrated(t)
			living, deleted := d.SeedTenant(t, "order-living"), d.SeedTenant(t, "order-deleted")
			d.AgeAuditLogs(t, at(48))
			for _, back := range c.rows {
				d.SealedPlatformRow(t, at(back), "a.row")
				d.SealedRow(t, living, at(back), "a.row")
				d.SealedRow(t, deleted, at(back), "a.row")
			}
			d.CompleteDeletion(t, deleted)
			worker := d.Open(t, store.RoleWorker)
			for _, pass := range []struct {
				months int
				want   []int
			}{{24, c.left}, {24, c.left}, {2, c.then}} {
				job := &reports.Retention{DB: worker, AuditMonths: pass.months, Logger: jsonLogger(&logBuffer{})}
				if err := job.Pass(ctx(t)); err != nil {
					t.Fatal(err)
				}
				for log, from := range map[string]string{
					"platform": `pandokos.platform_audit_event WHERE action = 'a.row'`,
					"tenant":   `pandokos.audit_event WHERE action = 'a.row' AND tenant_id = '` + living.String() + `'`,
					"deleted":  `pandokos.audit_event WHERE action = 'a.row' AND tenant_id = '` + deleted.String() + `'`,
				} {
					want := []time.Time{}
					for _, back := range pass.want {
						want = append(want, at(back))
					}
					got := []time.Time{}
					rows, err := d.Super(t).Query(ctx(t), `SELECT occurred_at FROM `+from+` ORDER BY seq`)
					if err != nil {
						t.Fatal(err)
					}
					for rows.Next() {
						var when time.Time
						if err := rows.Scan(&when); err != nil {
							t.Fatal(err)
						}
						got = append(got, when)
					}
					if err := rows.Err(); err != nil {
						t.Fatal(err)
					}
					if !slices.EqualFunc(got, want, time.Time.Equal) {
						t.Errorf("the log of the %s after %d months has the rows of %v, want %v", log, pass.months, got, want)
					}
				}
			}
			for log, broken := range map[string]string{
				"audit_event":          `SELECT count(*)::int FROM pandokos.audit_chain c WHERE EXISTS (SELECT 1 FROM pandokos.audit_event e WHERE e.tenant_id = c.tenant_id AND e.seq < c.anchor_seq) OR EXISTS (SELECT 1 FROM pandokos.audit_event e WHERE e.tenant_id = c.tenant_id AND e.seq = c.anchor_seq AND e.prev_hash IS DISTINCT FROM c.anchor_hash)`,
				"platform_audit_event": `SELECT count(*)::int FROM pandokos.platform_audit_chain c WHERE NOT EXISTS (SELECT 1 FROM pandokos.platform_audit_event e WHERE e.seq = c.anchor_seq AND e.prev_hash = c.anchor_hash)`,
			} {
				if n := d.Count(t, broken); n != 0 {
					t.Errorf("%s: %d chains do not start at their anchor", log, n)
				}
			}
		})
	}
}
