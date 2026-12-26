//go:build failures

package failures

import (
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/examples/webhook-receiver/receiver"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/valkeytest"
)

// eventStore keeps each event once, in the order of its first arrival.
type eventStore struct {
	mu     sync.Mutex
	events []receiver.Event
}

func (s *eventStore) Put(id string, e receiver.Event) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.ContainsFunc(s.events, func(x receiver.Event) bool { return x.ID == id }) {
		return false, nil
	}
	s.events = append(s.events, e)
	return true, nil
}

// has reports whether an event of the request arrived, for each of the requests.
func (s *eventStore) has(requests []string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range requests {
		if !slices.ContainsFunc(s.events, func(e receiver.Event) bool { return e.Subject == id }) {
			return false
		}
	}
	return true
}

func (s *eventStore) snapshot() []receiver.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.events)
}

var signingValue = regexp.MustCompile(`whsec_[A-Za-z0-9+/]{43}=`)

// TestEventReceiverSilent: the destination of events accepts and never answers. Every call is served at its
// first try, and the events arrive, none lost and in the order of the log but for those sent together, when the
// destination answers again.
func TestEventReceiverSilent(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	store := &eventStore{}
	handler := &receiver.Handler{Store: store}
	var mu sync.RWMutex
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		mu.RLock()
		defer mu.RUnlock()
		handler.ServeHTTP(rw, r)
	}))
	t.Cleanup(srv.Close)
	proxy := valkeytest.NewProxy(t, hostOf(t, srv.URL))
	p := w.serve("PANDOKOS_EVENTS_WEBHOOK_PRIVATE_HOSTS=localhost", "PANDOKOS_EVENTS_RELAY_INTERVAL=100ms",
		"PANDOKOS_EVENTS_DELIVERY_TIMEOUT=1s", "PANDOKOS_EVENTS_DELIVERY_BACKOFF_MAX=5s", "PANDOKOS_EVENTS_DELIVERY_MAX_ATTEMPTS=100")
	defer p.Stop(t)
	_, port, err := net.SplitHostPort(proxy.Addr())
	if err != nil {
		t.Fatal(err)
	}
	out := cliOn(t, p, w.first.Admin, "event-destination", "create", "--tenant", w.first.ID, "--url", "http://localhost:"+port+"/hook", "billing")
	value := signingValue.FindString(out)
	if value == "" {
		t.Fatal("event-destination create printed no signing value")
	}
	w.inst.Canaries.Add(value)
	mu.Lock()
	handler.Secrets = []string{value}
	mu.Unlock()

	client := newClient()
	before := len(w.provider.Requests())
	var served []string
	calls := func(what string, n int) {
		t.Helper()
		for range n {
			a := call(client, p, "plain", w.first.Key)
			expect(t, what, a, http.StatusOK, "", "", 3*time.Second)
			served = append(served, a.requestID)
		}
	}
	calls("before the failure", 5)
	testutil.Eventually(t, 30*time.Second, "the events before the failure", func() bool { return store.has(served) })
	delivered := len(store.snapshot())

	proxy.Set(valkeytest.Stall)
	defer proxy.Set(valkeytest.Pass)
	calls("while the destination is silent", 30)
	requireLog(t, p, "event deliveries failing")
	if n := len(store.snapshot()); n != delivered {
		t.Errorf("%d events arrived while the destination was silent", n-delivered)
	}
	w.forwardedAsServed(t, before, served)

	proxy.Set(valkeytest.Pass)
	testutil.Eventually(t, 60*time.Second, "every event", func() bool { return store.has(served) })
	// The relay sends up to four requests at a time to a destination and moves on when they are settled: an
	// event may arrive before the three that precede it, never before an earlier one.
	const atOnce = 4
	highest := int64(0)
	for _, e := range store.snapshot() {
		n, err := strconv.ParseInt(e.Sequence, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		if n <= highest-atOnce {
			t.Errorf("event %d arrived after event %d", n, highest)
		}
		highest = max(highest, n)
	}
	if w.counter(p, "pandokos_events_deliveries_total") == 0 {
		t.Error("no delivery is counted")
	}
}
