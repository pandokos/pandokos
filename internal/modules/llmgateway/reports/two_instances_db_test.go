package reports_test

import (
	"fmt"
	"io"
	"log/slog"
	"reflect"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/reports"
	"github.com/pandokos/pandokos/test/testutil"
)

// retentionTables is what a retention pass changes: the rows of the ledger by tenant (in the order the world
// made them), the audit rows by action, the platform's, and the partitions that exist.
func retentionTables(t *testing.T, w *retentionWorld) map[string]int {
	t.Helper()
	out := map[string]int{}
	for i, tid := range []tenant.ID{w.a, w.b} {
		out[fmt.Sprintf("usage_record/%d", i)] = w.count(t, `SELECT count(*) FROM pandokos.usage_record WHERE tenant_id = $1::uuid`, tid.String())
		for _, action := range []string{"old.row", "audit.retention", "usage.retention"} {
			out[fmt.Sprintf("audit_event/%d/%s", i, action)] = w.count(t, `SELECT count(*) FROM pandokos.audit_event WHERE tenant_id = $1::uuid AND action = $2`, tid.String(), action)
		}
	}
	for _, action := range []string{"old.row", "audit.retention", "usage.retention"} {
		out["platform_audit_event/"+action] = w.count(t, `SELECT count(*) FROM pandokos.platform_audit_event WHERE action = $1`, action)
	}
	out["old partition"] = w.count(t, `SELECT count(*) FROM pg_class WHERE relname = $1`, w.oldPart)
	return out
}

// TestRetentionTwoInstances is T-1196: two retention jobs on one database, 20 concurrent passes each, give
// the result of one instance, both audit chains verify, and no pass fails.
func TestRetentionTwoInstances(t *testing.T) {
	t.Parallel()
	c := ctx(t)
	one, two := newRetentionWorld(t), newRetentionWorld(t)
	quiet := slog.New(slog.NewJSONHandler(io.Discard, nil))
	job := func(w *retentionWorld) *reports.Retention {
		return &reports.Retention{DB: w.d.Open(t, store.RoleWorker), UsageMonths: 2, AuditMonths: 1, Logger: quiet}
	}
	single := job(one)
	if errs := testutil.Concurrently(t, 20, func(int) error { return single.Pass(c) }); len(errs) != 0 {
		t.Fatalf("one instance: %v", errs)
	}
	a, b := job(two), job(two)
	errs := testutil.Concurrently(t, 20, func(int) error { return a.Pass(c) }, func(int) error { return b.Pass(c) })
	if len(errs) != 0 {
		t.Errorf("%d passes of two instances failed, the first: %v", len(errs), errs[0])
	}
	if want, got := retentionTables(t, one), retentionTables(t, two); !reflect.DeepEqual(want, got) {
		t.Errorf("two instances left\n  %v\nwhere one instance leaves\n  %v", got, want)
	}
	for _, w := range []*retentionWorld{one, two} {
		for _, scope := range []string{"platform", "tenant:" + w.a.String(), "tenant:" + w.b.String()} {
			if res, _ := w.d.VerifyAuditChain(t, scope); len(res.Breaks) != 0 {
				t.Errorf("the chain %s breaks: %v", scope, res.Breaks)
			}
		}
	}
}
