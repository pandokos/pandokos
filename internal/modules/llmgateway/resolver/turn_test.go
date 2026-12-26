package resolver_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/test/limitstest"
)

// heldEnsurer is a load of counters that lasts until it is let go.
type heldEnsurer struct {
	began chan struct{}
	end   chan struct{}
}

func (h *heldEnsurer) Ensure(ctx context.Context, _ tenant.ID, _ []limits.Limit) error {
	close(h.began)
	select {
	case <-h.end:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// A call that waits for the load of its counters holds no place among the calls that read the database: a worker
// that is slow for one tenant holds back no call of another.
func TestACallThatWaitsForItsCountersHoldsNoPlace(t *testing.T) {
	t.Parallel()
	ens := &heldEnsurer{began: make(chan struct{}), end: make(chan struct{})}
	l, _ := periodAdapter(t, []limits.Rule{periodRule("q", limits.RequestsPerDay, 5, "", "", "")}, &fakeStore{}, ens, "", "")
	gate := lookup.NewGate(1)
	start := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	est := gateway.LimitEstimate{RequestID: "req-1", Provider: "openai", Model: "gpt-4o", ProviderID: "openai", ModelID: "gpt-4o", Start: start}

	ctx, leave := gate.Enter(lookup.Start(context.Background()))
	defer leave()
	done := make(chan error, 1)
	go func() {
		// The rules are not cached: the call takes the place to read them.
		_, _, _, err := l.Reserve(ctx, limitPrincipal(limitTenantID(7), "sa-1", "key-1", ""), est)
		done <- err
	}()
	<-ens.began

	other, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	other, otherLeave := gate.Enter(other)
	if err := lookup.Take(other); err != nil {
		t.Fatalf("another call got no place while the first waited for its counters: %v", err)
	}
	otherLeave()

	close(ens.end)
	if err := <-done; err != nil {
		t.Fatalf("Reserve = %v", err)
	}
}

// turnLedger reads the usage as the store does: in the turn of the call, when the call has one.
type turnLedger struct{ reading chan struct{} }

func (l *turnLedger) Usage(ctx context.Context, _ tenant.ID, _, _, _ time.Time) ([]limits.UsageGroup, error) {
	select {
	case <-l.reading:
	default:
		close(l.reading)
	}
	return nil, lookup.Take(ctx)
}

// Two calls of a tenant whose counters are not loaded: one holds the lock of the tenant and no place, the other the
// only place and waits for the lock. Neither waits for the other.
func TestTheLoadOfCountersWaitsForNoPlace(t *testing.T) {
	t.Parallel()
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	cal, err := limits.NewCalendar(time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	cache, err := limits.NewRuleCacheFunc(func(_ context.Context, tn tenant.ID) (limits.RuleSet, error) {
		rs := limits.NewScopedRuleSet(tn, nil, nil, []limits.Rule{periodRule("q", limits.RequestsPerDay, 5, "", "", "")})
		rs.Calendar = limits.TenantCalendar{Current: cal}
		return rs, nil
	}, limits.RuleCacheOptions{Logger: quiet, TTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	led := &turnLedger{reading: make(chan struct{})}
	l := limitstest.NewWith(t, limitstest.Options{Cache: cache, Ledger: led}).Limits
	tn := limitTenantID(8)
	if _, err := cache.Rules(context.Background(), tn); err != nil { // the rules are cached: reading them takes no place
		t.Fatal(err)
	}
	gate := lookup.NewGate(1)
	p := limitPrincipal(tn, "sa-1", "key-1", "")
	est := func(id string) gateway.LimitEstimate {
		return gateway.LimitEstimate{RequestID: id, Provider: "openai", Model: "gpt-4o", ProviderID: "openai", ModelID: "gpt-4o", Start: time.Now()}
	}
	call := func() (context.Context, func()) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		ctx, leave := gate.Enter(lookup.Start(ctx))
		return ctx, func() { leave(); cancel() }
	}

	// The second call has the only place, from what it read before.
	second, endSecond := call()
	defer endSecond()
	if err := lookup.Take(second); err != nil {
		t.Fatal(err)
	}
	first, endFirst := call()
	defer endFirst()
	firstDone := make(chan error, 1)
	go func() {
		_, _, _, err := l.Reserve(first, p, est("req-1"))
		firstDone <- err
	}()
	<-led.reading // the first call has the lock of the tenant and reads the ledger
	if _, _, _, err := l.Reserve(second, p, est("req-2")); err != nil {
		t.Errorf("the call that held the place: %v", err)
	}
	if err := <-firstDone; err != nil {
		t.Errorf("the call that held the lock: %v", err)
	}
}
