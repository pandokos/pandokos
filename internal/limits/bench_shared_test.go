package limits

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/valkey"
	"github.com/pandokos/pandokos/test/valkeytest"
)

// BenchmarkSharedReserveSettle is the cost of a reserve and a settle with nine limits on the shared store,
// sequential and parallel, on one tenant and on many: a round trip each. No threshold (sprint 8.1, section 5.22).
func BenchmarkSharedReserveSettle(b *testing.B) {
	srv := valkeytest.New(b)
	c, err := valkey.New(srv.Options())
	if err != nil {
		b.Fatalf("cannot make a client of the test Valkey: %v", err)
	}
	b.Cleanup(c.Close)
	l, _ := newLogger()
	s, err := NewShared(SharedOptions{Conn: scripterOf(c), Prefix: srv.Prefix() + ":1", Instance: "bench", Logger: l, Horizon: testHorizon, Timeout: 5 * time.Second})
	if err != nil {
		b.Fatal(err)
	}
	ctx := context.Background()
	// The generation lives 15 s and only a heartbeat renews it: without one, a run longer than that loses every
	// reservation in flight at the change ("not outstanding").
	if err := s.Beat(ctx); err != nil {
		b.Fatal(err)
	}
	runCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); s.Run(runCtx) }()
	b.Cleanup(func() { stop(); <-done })

	run := func(b *testing.B, tenants int, parallel bool) {
		sets := make([][]Limit, tenants)
		for i := range sets {
			sets[i] = nineLimits(tid(byte(i+1)), 1<<30, 1<<40, 1<<40)
		}
		one := func(i int) {
			res, ref, err := s.Reserve(ctx, request("bench", time.Hour, 100, sets[i%tenants]...))
			if err != nil || ref != nil {
				b.Errorf("reserve: %v %v", err, ref)
				return
			}
			if err := s.Settle(ctx, res, Amounts{Tokens: 90}); err != nil {
				b.Error(err)
			}
		}
		b.ReportAllocs()
		b.ResetTimer()
		if !parallel {
			for i := 0; i < b.N; i++ {
				one(i)
			}
			return
		}
		b.RunParallel(func(pb *testing.PB) {
			i := 0
			for pb.Next() {
				one(i)
				i++
			}
		})
	}
	// The period case (sprint 5.2): nine limits of which six are period limits, one of them a budget.
	period := func(b *testing.B, parallel bool) {
		now := time.Now()
		tn := tid(200)
		day := Period{Start: now.Truncate(24 * time.Hour), End: now.Truncate(24 * time.Hour).Add(24 * time.Hour)}
		mon := Period{Start: time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC), End: time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, time.UTC)}
		ls := []Limit{
			lim(tn, SubjectTenant, "", ConcurrentRequests, 1<<30), lim(tn, SubjectTenant, "", RequestsPerMinute, 1<<40), lim(tn, SubjectTenant, "", TokensPerMinute, 1<<40),
			perLimit(tn, SubjectTenant, "", RequestsPerDay, 1<<40, day), perLimit(tn, SubjectTenant, "", TokensPerDay, 1<<40, day),
			perLimit(tn, SubjectKey, "k", RequestsPerMonth, 1<<40, mon), perLimit(tn, SubjectKey, "k", TokensPerMonth, 1<<40, mon),
			costLimit(tn, CostPerDay, "USD", 1<<50, day), costLimit(tn, CostPerMonth, "USD", 1<<50, mon),
		}
		loads := []PeriodLoad{{Period: day, Limits: ls}, {Period: mon, Limits: ls}}
		if err := s.Install(ctx, tn, now.Add(-time.Hour).Truncate(time.Minute), loads); err != nil {
			b.Fatal(err)
		}
		est := known("USD", micro(1000))
		one := func() {
			res, ref, err := s.Reserve(ctx, periodReq("bench", time.Now(), time.Hour, 100, est, ls...))
			if err != nil || ref != nil {
				b.Errorf("reserve: %v %v", err, ref)
				return
			}
			if err := s.Settle(ctx, res, Amounts{Tokens: 90, Cost: est}); err != nil {
				b.Error(err)
			}
		}
		b.ReportAllocs()
		b.ResetTimer()
		if !parallel {
			for i := 0; i < b.N; i++ {
				one()
			}
			return
		}
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				one()
			}
		})
	}
	b.Run("period-sequential", func(b *testing.B) { period(b, false) })
	b.Run("period-parallel", func(b *testing.B) { period(b, true) })
	b.Run("sequential", func(b *testing.B) { run(b, 1, false) })
	b.Run("parallel-one-tenant", func(b *testing.B) { run(b, 1, true) })
	b.Run("parallel-many-tenants", func(b *testing.B) { run(b, 64, true) })
}
