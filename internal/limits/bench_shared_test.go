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
	b.Run("sequential", func(b *testing.B) { run(b, 1, false) })
	b.Run("parallel-one-tenant", func(b *testing.B) { run(b, 1, true) })
	b.Run("parallel-many-tenants", func(b *testing.B) { run(b, 64, true) })
}
