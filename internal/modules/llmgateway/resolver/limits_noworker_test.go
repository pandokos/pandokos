package resolver_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
)

// missingPeriods is a store that does not hold the counters of the period limits, as a counter store whose
// load no worker answers: it says which limits it cannot serve.
type missingPeriods struct{ *fakeStore }

func (missingPeriods) Missing(ls []limits.Limit) []limits.Limit {
	var out []limits.Limit
	for _, l := range ls {
		if _, ok := l.Metric.Period(); ok {
			out = append(out, l)
		}
	}
	return out
}

// TestLimitsWithoutWorker is T-1242: with no worker running, a request that needs a load meets the error of the
// load. `refuse` (the default) gives the error that becomes 503; `allow` admits it unverified, the period
// limits left out and the rate limit still enforced, and the sampled warning has the class of the error.
func TestLimitsWithoutWorker(t *testing.T) {
	t.Parallel()
	a := limitTenantID(42)
	p := limitPrincipal(a, "sa-1", "key-1", "")
	est := gateway.LimitEstimate{RequestID: "req-42", InputTokens: 10, OutputTokens: 10, Start: time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)}
	rate := periodRule("r-rate", limits.RequestsPerMinute, 100, "", "", "")
	day := periodRule("r-day", limits.RequestsPerDay, 100, "", "", "")

	for _, cause := range []error{limits.ErrNoWorker, limits.ErrLoadTimeout, limits.ErrLoadQueueFull} {
		cause := cause
		t.Run("refuse: "+cause.Error(), func(t *testing.T) {
			t.Parallel()
			for _, setting := range []string{"", "refuse"} {
				st := &fakeStore{}
				l, _ := periodAdapter(t, []limits.Rule{rate, day}, missingPeriods{st}, &fakeEnsurer{err: fmt.Errorf("load: %w", cause)}, "", setting)
				res, ref, state, err := l.Reserve(context.Background(), p, est)
				if !errors.Is(err, cause) {
					t.Fatalf("on_store_failure %q: err = %v, want %v, which the gateway answers with 503", setting, err, cause)
				}
				if res != nil || ref != nil || state != gateway.LimitStateUnverified {
					t.Fatalf("on_store_failure %q: %v %v state %v, want nothing admitted and state unverified", setting, res, ref, state)
				}
				if n := len(st.reserves); n != 0 {
					t.Fatalf("on_store_failure %q: the store was asked %d times, want 0", setting, n)
				}
			}
		})
	}

	t.Run("allow: unverified, the period limits left out, the rate enforced, the warning has the class", func(t *testing.T) {
		t.Parallel()
		st := &fakeStore{}
		l, sink := periodAdapter(t, []limits.Rule{rate, day}, missingPeriods{st}, &fakeEnsurer{err: fmt.Errorf("load: %w", limits.ErrNoWorker)}, "", "allow")
		res, ref, state, err := l.Reserve(context.Background(), p, est)
		if err != nil || ref != nil || res == nil {
			t.Fatalf("Reserve = %v %v %v, want an admission", res, ref, err)
		}
		if state != gateway.LimitStateUnverified {
			t.Fatalf("state = %v, want unverified: a limit was left out", state)
		}
		if m, ok := res.(unverifiedMark); !ok || !m.Unverified() {
			t.Fatalf("the reservation does not say it is unverified")
		}
		if len(st.reserves) != 1 {
			t.Fatalf("the store was asked %d times, want once for what it holds", len(st.reserves))
		}
		for _, x := range st.reserves[0].Limits {
			if _, ok := x.Metric.Period(); ok {
				t.Errorf("the period limit %v was reserved without its counter", x.Metric)
			}
		}
		if len(st.reserves[0].Limits) != 1 || st.reserves[0].Limits[0].Metric != limits.RequestsPerMinute {
			t.Errorf("limits reserved = %v, want the rate limit alone", st.reserves[0].Limits)
		}
		logs := sink.String()
		if !strings.Contains(logs, "limit counters unavailable") || !strings.Contains(logs, `"error_class":"no_worker"`) {
			t.Errorf("the warning lacks the class no_worker: %s", logs)
		}
		if strings.Contains(logs, "no worker is running") {
			t.Errorf("the line of the heartbeat is the store's to write, not the adapter's: %s", logs)
		}
	})

	t.Run("allow: the class of each cause", func(t *testing.T) {
		t.Parallel()
		for cause, class := range map[error]string{limits.ErrLoadTimeout: "load_timeout", limits.ErrLoadQueueFull: "load_queue_full"} {
			l, sink := periodAdapter(t, []limits.Rule{day}, missingPeriods{&fakeStore{}}, &fakeEnsurer{err: cause}, "", "allow")
			if _, _, _, err := l.Reserve(context.Background(), p, est); err != nil {
				t.Fatalf("%v: %v", cause, err)
			}
			if !strings.Contains(sink.String(), `"error_class":"`+class+`"`) {
				t.Errorf("%v: the warning lacks the class %s: %s", cause, class, sink.String())
			}
		}
	})
}
