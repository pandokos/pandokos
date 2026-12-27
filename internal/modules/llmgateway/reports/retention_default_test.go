package reports_test

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/orgjob"
	"github.com/pandokos/pandokos/internal/kernel/outbox"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/reports"
	"github.com/pandokos/pandokos/test/dbtest"
)

// The line about the default names the keys that nobody set, once, and is not written when both were set.
func TestRetentionSaysThatTheDefaultIsInForce(t *testing.T) {
	const msg = "retention default in force"
	for _, c := range []struct {
		name  string
		unset []string
		usage int
		audit int
		hint  string
	}{
		{"both", []string{"retention.audit_months", "retention.usage_months"}, 24, 24,
			"not set: retention.audit_months, retention.usage_months; older rows are removed for good; set a key to 0 to keep everything"},
		{"one, the other keeps everything", []string{"retention.audit_months"}, 0, 24,
			"not set: retention.audit_months; older rows are removed for good; set a key to 0 to keep everything"},
		{"none, default values written", nil, 24, 24, ""},
		{"none, zeros written", nil, 0, 0, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			logs := &logBuffer{}
			job := &reports.Retention{UsageMonths: c.usage, AuditMonths: c.audit, Unset: c.unset, Logger: jsonLogger(logs)}
			done, cancel := context.WithCancel(context.Background())
			cancel()
			if c.usage != 0 || c.audit != 0 {
				job.DB = dbtest.NewMigrated(t).Open(t, store.RoleWorker)
			}
			job.Run(done)
			got := logs.lines(t, msg)
			if c.hint == "" {
				if len(got) != 0 {
					t.Fatalf("the line was written: %v", got)
				}
				return
			}
			if len(got) != 1 || got[0]["level"] != "WARN" || got[0]["hint"] != c.hint ||
				got[0]["usage_months"] != float64(c.usage) || got[0]["audit_months"] != float64(c.audit) {
				t.Errorf("the line: %v", got)
			}
		})
	}
}

// With the defaults the rows of the month 24 months back stay and those of the month before it go, in the ledger,
// the rollup, the limit events and the four logs; with 0 nothing goes.
func TestRetentionDefaultsAtTheBoundary(t *testing.T) {
	defaults := config.Defaults().Retention
	if defaults.UsageMonths != 24 || defaults.AuditMonths != 24 {
		t.Fatalf("the defaults are %d and %d, want 24 and 24", defaults.UsageMonths, defaults.AuditMonths)
	}
	for _, c := range []struct {
		name         string
		usage, audit int
		oldStays     int // how many of the rows of 25 months back are left
	}{
		{"the defaults", defaults.UsageMonths, defaults.AuditMonths, 0},
		{"zero keeps everything", 0, 0, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := dbtest.NewMigrated(t)
			now := time.Now().UTC()
			month := func(back int) time.Time {
				return time.Date(now.Year(), now.Month()-time.Month(back), 15, 12, 0, 0, 0, time.UTC)
			}
			living, deleted := d.SeedTenant(t, "bound-a"), d.SeedTenant(t, "bound-b")
			org := d.NewOrganization(t)
			partitionKept, partitionOld := d.OldPartition(t, month(24)), ""
			d.AgeAuditLogs(t, month(26))
			for _, back := range []int{25, 24} {
				for _, id := range []tenant.ID{living, deleted} {
					d.SealedRow(t, id, month(back), "age."+ageName(back))
				}
				d.SealedPlatformRow(t, month(back), "age."+ageName(back))
				d.SealedOrganizationRow(t, org, month(back), "age."+ageName(back))
			}
			// The ledger rows of a month with no partition are in the default one.
			partitionOld = d.OldPartition(t, month(26))
			d.SeedUsage(t, living, dbtest.UsageRow{StartedAt: month(27)}, dbtest.UsageRow{StartedAt: month(24)})
			d.SeedUsage(t, deleted, dbtest.UsageRow{StartedAt: month(27)})
			for _, back := range []int{25, 24} {
				d.SuperExecReplica(t, "a rollup row", `INSERT INTO pandokos.usage_rollup (tenant_id, hour, principal_kind, principal_id, key_id, provider, model, model_id,
					currency, price_source, outcome, credential, requests, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, reasoning_tokens,
					estimated_input_tokens, estimated_output_tokens, cost, cost_known, cost_unknown)
					VALUES ($1::uuid, date_trunc('hour', $2::timestamptz), '', '', '', '', '', '', '', '', 'ok', true, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)`, living.String(), month(back))
				d.SuperExecReplica(t, "a limit event", `INSERT INTO pandokos.limit_event (tenant_id, kind, rule_id, rule_level, subject_kind, metric, period_start, period_end, percent, limit_value, observed, occurred_at)
					VALUES ($1::uuid, 'threshold_reached', pandokos.uuid_v7(), 'tenant', 'tenant', 'tokens_per_day', $2, $2::timestamptz + interval '1 day', 80, 10, 8, $2)`, living.String(), month(back))
			}
			d.CompleteDeletion(t, deleted)

			worker := d.OpenSized(t, store.RoleWorker, 4)
			ctx := ctx(t)
			job := &reports.Retention{DB: worker, UsageMonths: c.usage, AuditMonths: c.audit}
			if err := job.Pass(ctx); err != nil {
				t.Fatal(err)
			}
			if err := (&orgjob.Job{DB: worker, AuditMonths: c.audit}).Pass(ctx); err != nil {
				t.Fatal(err)
			}
			if err := (&outbox.Janitor{DB: worker, Retention: 168 * time.Hour, UsageMonths: c.usage}).Pass(ctx); err != nil {
				t.Fatal(err)
			}

			n := func(sql string, args ...any) int { return d.Count(t, sql, args...) }
			check := func(what string, old, kept, wantOld int) {
				t.Helper()
				if old != wantOld || kept != 1 {
					t.Errorf("%s: %d old and %d kept rows, want %d and 1", what, old, kept, wantOld)
				}
			}
			oldAction, keptAction := "age."+ageName(25), "age."+ageName(24)
			const tenantLog = `SELECT count(*)::int FROM pandokos.audit_event WHERE tenant_id = $1::uuid AND action = $2`
			for name, id := range map[string]tenant.ID{"a tenant's log": living, "a deleted tenant's log": deleted} {
				check(name, n(tenantLog, id.String(), oldAction), n(tenantLog, id.String(), keptAction), c.oldStays)
			}
			const platformLog = `SELECT count(*)::int FROM pandokos.platform_audit_event WHERE action = $1`
			check("the platform's log", n(platformLog, oldAction), n(platformLog, keptAction), c.oldStays)
			const organizationLog = `SELECT count(*)::int FROM pandokos.organization_audit_event WHERE organization_id = $1::uuid AND action = $2`
			check("an organization's log", n(organizationLog, org.String(), oldAction), n(organizationLog, org.String(), keptAction), c.oldStays)
			// Month 27 is older than the boundary, month 24 is the oldest one kept.
			const ledger = `SELECT count(*)::int FROM pandokos.usage_record WHERE tenant_id = $1::uuid AND started_at < date_trunc('month', now(), 'UTC') - interval '24 months'`
			check("the ledger", n(ledger, living.String()), n(`SELECT count(*)::int FROM pandokos.usage_record WHERE tenant_id = $1::uuid`, living.String())-n(ledger, living.String()), c.oldStays)
			if got := n(ledger, deleted.String()); got != c.oldStays {
				t.Errorf("a deleted tenant's ledger: %d old rows, want %d", got, c.oldStays)
			}
			for what, table := range map[string]string{"the rollup": "usage_rollup", "the limit events": "limit_event"} {
				column := map[string]string{"usage_rollup": "hour", "limit_event": "occurred_at"}[table]
				q := `SELECT count(*)::int FROM pandokos.` + table + ` WHERE tenant_id = $1::uuid AND ` + column + ` < date_trunc('month', now(), 'UTC') - interval '24 months'`
				old := n(q, living.String())
				check(what, old, n(`SELECT count(*)::int FROM pandokos.`+table+` WHERE tenant_id = $1::uuid`, living.String())-old, c.oldStays)
			}
			partition := func(name string) int { return n(`SELECT count(*)::int FROM pg_class WHERE relname = $1`, name) }
			if partition(partitionKept) != 1 || partition(partitionOld) != c.oldStays {
				t.Errorf("partitions: the kept month %d, the old month %d, want 1 and %d", partition(partitionKept), partition(partitionOld), c.oldStays)
			}
			for _, scope := range []string{"tenant:" + living.String(), "tenant:" + deleted.String(), "platform"} {
				if res, _ := d.VerifyAuditChain(t, scope); len(res.Breaks) != 0 {
					t.Errorf("%s: the chain breaks: %+v", scope, res.Breaks)
				}
			}
			if breaks := n(`SELECT count(*)::int FROM (SELECT prev_hash, lag(hash) OVER (ORDER BY seq) AS before FROM pandokos.organization_audit_event
				WHERE organization_id = $1::uuid) x WHERE x.before IS NOT NULL AND x.prev_hash <> x.before`, org.String()); breaks != 0 {
				t.Errorf("the organization's chain has %d breaks", breaks)
			}
		})
	}
}

func ageName(back int) string {
	if back == 25 {
		return "old"
	}
	return "kept"
}
