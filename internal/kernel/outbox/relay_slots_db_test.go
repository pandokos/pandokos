package outbox

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
)

// guard bounds a wait of these tests: it ends one that would never end and proves nothing.
const guard = 60 * time.Second

// gate is a receiver that announces every request and answers when the test lets it.
type gate struct {
	*httptest.Server
	arrived chan struct{}
	answer  chan struct{} // one receive for each answer; closed: every request is answered at once
	open    sync.Once
}

func newGate(t *testing.T) *gate {
	t.Helper()
	g := &gate{arrived: make(chan struct{}, 10000), answer: make(chan struct{})}
	g.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		g.arrived <- struct{}{}
		select {
		case <-g.answer:
		case <-r.Context().Done():
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(func() { g.release(); g.Close() })
	return g
}

func (g *gate) release() { g.open.Do(func() { close(g.answer) }) }

func (g *gate) url() string { return strings.Replace(g.URL, "127.0.0.1", "localhost", 1) + "/slow" }

// wait receives n values, or ends the test.
func wait[T any](t *testing.T, what string, ch <-chan T, n int) {
	t.Helper()
	after := time.After(guard)
	for i := range n {
		select {
		case <-ch:
		case <-after:
			t.Fatalf("%s: %d of %d", what, i, n)
		}
	}
}

// startRun runs the relay until the function it returns is called, which waits for its end.
func startRun(t *testing.T, run func(context.Context)) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { run(ctx); close(done) }()
	stop = func() {
		cancel()
		wait(t, "the relay did not stop", done, 1)
	}
	t.Cleanup(stop)
	return stop
}

func patient(r *Relay) { r.Deliverer.Timeout = 100 * time.Second }

// While the round of one slow receiver is open, the others get what was there at the claim and what is
// recorded after it.
func TestRelaySlowReceiverHoldsItsSlotOnly(t *testing.T) {
	d := dbtest.NewMigrated(t)
	slow := newGate(t)
	st := d.SeedTenant(t, "slots-slow")
	slowDest, _ := d.SeedEventDestination(t, st, slow.url())
	d.SeedUsageRecords(t, st, 4)
	got := make(chan struct{}, 1000)
	fast := newSink(t, func(delivery, int) int { got <- struct{}{}; return 204 })
	const others = 6
	var tenants []tenant.ID
	for i := range others {
		tid := d.SeedTenant(t, fmt.Sprintf("slots-fast-%d", i))
		d.SeedEventDestination(t, tid, fast.url(fmt.Sprintf("/%d", i)))
		tenants = append(tenants, tid)
	}
	r := newRig(t, d, patient)
	stop := startRun(t, r.relay.Run)
	wait(t, "requests to the slow receiver", slow.arrived, 4)
	for range 3 {
		for _, tid := range tenants {
			d.SeedUsageRecords(t, tid, 2)
		}
		wait(t, "events delivered to the fast receivers while the slow round is open", got, 2*others)
	}
	if row := readDest(t, d, slowDest); row.Cursor != 0 || !row.Leased {
		t.Errorf("the slow destination is %+v, want its round still open", row)
	}
	slow.release()
	stop()
}

// With a slow receiver in every slot the others wait for the share of a round and not for half a lease. The clock of
// the relay is the test's: it moves five seconds for each group of four requests.
func TestRelaySlowReceiversInEverySlot(t *testing.T) {
	d := dbtest.NewMigrated(t)
	slow := newGate(t)
	const slots = 4
	for i := range slots {
		tid := d.SeedTenant(t, fmt.Sprintf("rotate-slow-%d", i))
		d.SeedEventDestination(t, tid, slow.url())
		d.SeedUsageRecords(t, tid, 90)
	}
	clock := &stepClock{t: time.Now()}
	r := newRig(t, d, func(rl *Relay) { rl.Workers, rl.Now, rl.Deliverer.Timeout = slots, clock.now, 20*time.Second })
	start := clock.now()
	startRun(t, r.relay.Run)
	wait(t, "the first requests to the slow receivers", slow.arrived, slots*replayWidth)

	got := make(chan struct{}, 100)
	fast := newSink(t, func(delivery, int) int { got <- struct{}{}; return 204 })
	tid := d.SeedTenant(t, "rotate-fast")
	d.SeedEventDestination(t, tid, fast.url("/fast"))
	d.SeedUsageRecords(t, tid, 1)

	for {
		clock.advance(5 * time.Second)
		for range slots * replayWidth {
			slow.answer <- struct{}{}
		}
		arrived := 0
		for arrived < slots*replayWidth {
			select {
			case <-slow.arrived:
				arrived++
				continue
			case <-got:
				if waited := clock.now().Sub(start); waited > 15*time.Second {
					t.Errorf("the fast receiver waited %s for a slot, want the share of a round and the requests in flight", waited)
				}
				return
			case <-time.After(guard):
				t.Fatal("neither a slow nor the fast receiver got a request")
			}
		}
	}
}

// The destination that was claimed longest ago comes first: one that always has work never has a second round before
// the others that wait had theirs.
func TestRelayClaimsInTurn(t *testing.T) {
	d := dbtest.NewMigrated(t)
	recv := newSink(t, nil)
	const rounds = 4
	dests := 0
	for i, n := range []int{1, 3, 1, 1} { // destinations of each tenant
		tid := d.SeedTenant(t, fmt.Sprintf("turn-%d", i))
		for j := range n {
			d.SeedEventDestinationNamed(t, tid, fmt.Sprintf("d%d", j), recv.url("/t"))
			dests++
		}
		d.SeedUsageRecords(t, tid, rounds)
	}
	var order []string
	r := newRig(t, d, func(rl *Relay) {
		rl.Workers, rl.BatchSize = 1, 1
		rl.beforeRound = func(id string) { order = append(order, id) }
	})
	r.drain()
	if len(order) < rounds*dests {
		t.Fatalf("%d rounds, want at least %d", len(order), rounds*dests)
	}
	for turn := range rounds {
		seen := map[string]bool{}
		for _, id := range order[turn*dests : (turn+1)*dests] {
			if seen[id] {
				t.Fatalf("turn %d: a destination had a second round before the others had one", turn+1)
			}
			seen[id] = true
		}
	}
}

// A destination is leased only when its round starts: there are never more leases than slots.
func TestRelayLeasesNoMoreThanItsSlots(t *testing.T) {
	d := dbtest.NewMigrated(t)
	recv := newSink(t, nil)
	const dests, slots = 9, 2
	for i := range dests {
		tid := d.SeedTenant(t, fmt.Sprintf("lease-%d", i))
		d.SeedEventDestination(t, tid, recv.url("/l"))
		d.SeedUsageRecords(t, tid, 1)
	}
	super := d.Super(t)
	var mu sync.Mutex
	highest, rounds := 0, 0
	r := newRig(t, d, func(rl *Relay) {
		rl.Workers = slots
		rl.beforeRound = func(string) {
			mu.Lock()
			defer mu.Unlock()
			var n int
			if err := super.QueryRow(context.Background(), `SELECT count(*)::int FROM pandokos.event_destination WHERE lease_token IS NOT NULL`).Scan(&n); err != nil {
				t.Error(err)
			}
			highest = max(highest, n)
			rounds++
		}
	})
	r.drain()
	mu.Lock()
	defer mu.Unlock()
	if rounds != dests || highest > slots {
		t.Errorf("%d rounds with up to %d leases at once, want %d rounds and no more than %d leases", rounds, highest, dests, slots)
	}
}

// A relay that stops with every slot busy returns when its rounds are over, settles nothing and leaves the leases to
// expire.
func TestRelayStopsWithRoundsOpen(t *testing.T) {
	d := dbtest.NewMigrated(t)
	slow := newGate(t)
	const slots = 3
	var dests []string
	for i := range slots {
		tid := d.SeedTenant(t, fmt.Sprintf("stop-%d", i))
		id, _ := d.SeedEventDestination(t, tid, slow.url())
		dests = append(dests, id)
		d.SeedUsageRecords(t, tid, 4)
	}
	var mu sync.Mutex
	begun, over := 0, 0
	count := func(n *int) func(string) {
		return func(string) { mu.Lock(); *n++; mu.Unlock() }
	}
	r := newRig(t, d, patient, func(rl *Relay) {
		rl.Workers, rl.beforeRound, rl.afterRound = slots, count(&begun), count(&over)
	})
	stop := startRun(t, r.relay.Run)
	wait(t, "requests to the slow receivers", slow.arrived, slots*replayWidth)
	stop()
	mu.Lock()
	defer mu.Unlock()
	if begun != slots || over != slots {
		t.Errorf("%d rounds begun and %d over when Run returned, want %d and %d", begun, over, slots, slots)
	}
	for _, id := range dests {
		if row := readDest(t, d, id); row.Cursor != 0 || row.Failures != 0 || !row.Leased {
			t.Errorf("after the stop: %+v, want nothing settled and the lease held", row)
		}
	}
	if st := r.relay.Stats(); st.PassesFailed != 0 {
		t.Errorf("a stop counted %d failed passes", st.PassesFailed)
	}
}
