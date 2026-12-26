package reports_test

import (
	"errors"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/reports"
)

// A pass removes nothing while the clock of the database and the worker's are more than a day apart, whichever is
// ahead, and says so once an hour at most; it removes what is old when they agree again.
func TestRetentionWithClocksThatDiffer(t *testing.T) {
	c := ctx(t)
	w := newRetentionWorld(t)
	logs := &logBuffer{}
	var off time.Duration
	job := &reports.Retention{DB: w.d.Open(t, store.RoleWorker), UsageMonths: 2, AuditMonths: 1, Logger: jsonLogger(logs),
		Now: func() time.Time { return time.Now().Add(off) }}
	left := func() [4]int {
		return [4]int{
			w.count(t, `SELECT count(*) FROM pandokos.usage_record`),
			w.count(t, `SELECT count(*) FROM pandokos.audit_event WHERE action = 'old.row'`),
			w.count(t, `SELECT count(*) FROM pandokos.platform_audit_event WHERE action = 'old.row'`),
			w.count(t, `SELECT count(*) FROM pg_class WHERE relname = $1`, w.oldPart),
		}
	}
	before := left()
	for _, off = range []time.Duration{-25 * time.Hour, 25 * time.Hour, -30 * 30 * 24 * time.Hour} {
		if err := job.Pass(c); !errors.Is(err, store.ErrClockDiffers) {
			t.Errorf("%v apart: Pass = %v", off, err)
		}
		if got := left(); got != before {
			t.Fatalf("%v apart: %v rows are left of %v", off, got, before)
		}
	}
	lines := logs.lines(t, "retention failing")
	if len(lines) != 1 || lines[0]["level"] != "WARN" || lines[0]["error_class"] != "clock" {
		t.Errorf("the lines: %v", lines)
	}
	if st := job.Stats(); st.Runs != 3 || st.Failed != 3 {
		t.Errorf("Stats %+v", st)
	}
	off = -23 * time.Hour
	if err := job.Pass(c); err != nil {
		t.Fatal(err)
	}
	if got := left(); got != [4]int{2, 2, 1, 0} {
		t.Errorf("the clocks agree: %v rows are left", got)
	}
}
