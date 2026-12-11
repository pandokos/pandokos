package topology

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/test/fixture"
)

// zone is the installation's time zone: Zone, or UTC.
func (w *World) zone() *time.Location {
	if w.Zone != nil {
		return w.Zone
	}
	return time.UTC
}

// Requests returns the usage records of the tenant in the current month, refusals included, through the admin
// process.
func (w *World) Requests(t *Tenant) int {
	w.tb.Helper()
	out := w.CLI(t.Admin, "usage", "report", "--tenant", t.ID, "--month", time.Now().In(w.zone()).Format("2006-01"), "-o", "json")
	return fixture.SumField(out, "requests") + fixture.SumField(out, "rejected_limit")
}

// okRequests returns the successful requests of the tenant in the usage report of the current month.
func (w *World) okRequests(t *Tenant) int {
	w.tb.Helper()
	out := w.CLI(t.Admin, "usage", "report", "--tenant", t.ID, "--month", time.Now().In(w.zone()).Format("2006-01"), "-o", "json")
	return fixture.SumField(out, "requests_ok")
}

// CountersEqualLedger reports whether the counter of requests per day of the tenant, read from the store by
// the test, equals the successful requests of the ledger.
func CountersEqualLedger(tb testing.TB, w *World, t *Tenant, max int64) bool {
	tb.Helper()
	cal, err := limits.NewCalendar(w.zone())
	if err != nil {
		tb.Fatal(err)
	}
	l := limits.Limit{Tenant: t.UUID, Subject: limits.SubjectTenant, Metric: limits.RequestsPerDay, Max: max, Level: limits.LevelTenant,
		Period: cal.Of(limits.PerDay, time.Now())}
	got, ok, err := w.Store().Counted(context.Background(), l)
	if err != nil || !ok {
		return false
	}
	return got.N == int64(w.okRequests(t))
}
