package psexport_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"

	"github.com/pandokos/pandokos/internal/kernel/egress"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psexport"
)

var one, two = tenant.ID{1}, tenant.ID{2}

type setting struct {
	on       bool
	endpoint string
	headers  map[string]string
}

type settings struct {
	mu    sync.Mutex
	of    map[tenant.ID]setting
	err   error
	reads int
	hang  tenant.ID // its setting is not read until the caller gives up
}

func (s *settings) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reads
}

func (s *settings) ExportSettings(ctx context.Context, t tenant.ID) (bool, string, map[string]string, error) {
	if t == s.hang && t != (tenant.ID{}) {
		s.mu.Lock()
		s.reads++
		s.mu.Unlock()
		<-ctx.Done()
		return false, "", nil, ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reads++
	x := s.of[t]
	return x.on, x.endpoint, x.headers, s.err
}

func (s *settings) set(t tenant.ID, x setting) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.of[t] = x
}

type received struct {
	path   string
	header http.Header
	spans  []*tracepb.Span
}

type destination struct {
	mu     sync.Mutex
	got    []received
	status int
	hold   chan struct{} // when not nil, an answer waits for it
	*httptest.Server
}

func newDestination(t *testing.T) *destination {
	d := &destination{status: 200}
	d.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return // the sender gave up half way
		}
		var req coltracepb.ExportTraceServiceRequest
		if err := proto.Unmarshal(body, &req); err != nil {
			t.Error(err)
		}
		var spans []*tracepb.Span
		for _, rs := range req.ResourceSpans {
			for _, ss := range rs.ScopeSpans {
				spans = append(spans, ss.Spans...)
			}
		}
		d.mu.Lock()
		d.got = append(d.got, received{r.URL.Path, r.Header.Clone(), spans})
		status, hold := d.status, d.hold
		d.mu.Unlock()
		if hold != nil {
			select {
			case <-hold:
			case <-r.Context().Done():
				// The sender gave up: an answer could still arrive before its connection is closed, and count as sent.
				panic(http.ErrAbortHandler)
			}
		}
		if status == 307 {
			w.Header().Set("Location", "/elsewhere")
		}
		w.WriteHeader(status)
		_, _ = w.Write(body) // a destination may repeat what it was sent
	}))
	t.Cleanup(d.Close)
	return d
}

func (d *destination) requests() []received {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.got
}

type counts struct {
	mu sync.Mutex
	of map[string]int
}

func (c *counts) add(lost string, n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if lost == "" {
		lost = "sent"
	}
	c.of[lost] += n
}

func (c *counts) get(k string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.of[k]
}

func (c *counts) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return fmt.Sprint(c.of)
}

type rig struct {
	*psexport.Exporter
	settings *settings
	counts   *counts
	logs     *syncBuffer
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func newRig(t *testing.T, transport http.RoundTripper, change func(*psexport.Options)) *rig {
	r := &rig{settings: &settings{of: map[tenant.ID]setting{}}, counts: &counts{of: map[string]int{}}, logs: &syncBuffer{}}
	o := psexport.Options{Settings: r.settings, Transport: transport, Logger: slog.New(slog.NewTextHandler(r.logs, nil)),
		Counted: r.counts.add, Timeout: 5 * time.Second}
	if change != nil {
		change(&o)
	}
	r.Exporter = psexport.New(o)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		r.Close(ctx)
		if t.Failed() {
			t.Log("lost and sent:", r.counts.String(), "\n"+r.logs.String()) // why a text was lost
		}
	})
	return r
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("never: " + what)
		}
	}
}

func call(id tenant.ID, text string) psexport.Call {
	return psexport.Call{Tenant: id, Operation: "chat", Provider: "openai", Model: "m-1", Start: time.Unix(10, 0), End: time.Unix(11, 0),
		Request: []psexport.Text{{Role: "user", Value: text}}, Answer: []psexport.Text{{Role: "assistant", Value: "re " + text}}}
}

func TestWhatIsSent(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_HEADERS", "x-operator=operator-secret")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "https://operator.example")
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "operator=operator-secret")
	d := newDestination(t)
	r := newRig(t, d.Client().Transport, nil)
	r.settings.set(one, setting{true, d.URL + "/base", map[string]string{"X-Api-Key": "k-1", "Content-Type": "text/plain"}})
	c := call(one, "say <NAME_1>")
	c.TraceID, c.ParentSpanID, c.Cut = [16]byte{7}, [8]byte{9}, true
	r.Export(c)
	until(t, "sent", func() bool { return r.counts.get("sent") == 1 })
	got := d.requests()[0]
	if got.path != "/base/v1/traces" || got.header.Get("X-Api-Key") != "k-1" || got.header.Get("X-Operator") != "" ||
		got.header.Get("Content-Type") != "application/x-protobuf" {
		t.Fatalf("%s %v", got.path, got.header)
	}
	span := got.spans[0]
	if span.TraceId[0] != 7 || span.ParentSpanId[0] != 9 || len(span.Events) != 2 {
		t.Fatalf("%v", span)
	}
	in, out := span.Events[0].Attributes[0].Value.GetStringValue(), span.Events[1].Attributes[0].Value.GetStringValue()
	if !strings.Contains(in, "say <NAME_1>") || !strings.Contains(out, "re say <NAME_1>") || strings.Contains(span.String(), "operator") {
		t.Fatalf("%s %s", in, out)
	}
	// A call with no trace of its caller starts one.
	r.Export(call(one, "x"))
	until(t, "sent", func() bool { return r.counts.get("sent") == 2 })
	if s := d.requests()[1].spans[0]; len(s.TraceId) != 16 || s.ParentSpanId != nil {
		t.Fatalf("%v", s)
	}
}

func TestAnEndpointThatNamesThePath(t *testing.T) {
	d := newDestination(t)
	r := newRig(t, d.Client().Transport, nil)
	for i, path := range []string{"/v1/traces", "/", ""} {
		r.settings.set(one, setting{true, d.URL + path, nil})
		r.Export(call(one, "a"))
		until(t, "sent", func() bool { return r.counts.get("sent") == i+1 })
		if got := d.requests()[i].path; got != "/v1/traces" {
			t.Fatalf("%q: %s", path, got)
		}
	}
}

func TestEachTenantToItsOwn(t *testing.T) {
	a, b := newDestination(t), newDestination(t)
	transport := a.Client().Transport // the two servers hold the same certificate
	r := newRig(t, transport, nil)
	r.settings.set(one, setting{true, a.URL, map[string]string{"X-Key": "of-one"}})
	r.settings.set(two, setting{true, b.URL, map[string]string{"X-Key": "of-two"}})
	var wg sync.WaitGroup
	for _, c := range []struct {
		id   tenant.ID
		text string
	}{{one, "text-of-one"}, {two, "text-of-two"}} {
		for range 40 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if r.Wants(c.id) {
					r.Export(call(c.id, c.text))
				}
				r.Invalidate("pseudonymization:" + c.id.String())
			}()
		}
	}
	wg.Wait()
	until(t, "all sent", func() bool { return r.counts.get("sent") == 80 })
	for name, d := range map[string]*destination{"of-one": a, "of-two": b} {
		spans := 0
		for _, req := range d.requests() {
			other := map[string]string{"of-one": "text-of-two", "of-two": "text-of-one"}[name]
			for _, s := range req.spans {
				spans++
				if strings.Contains(s.String(), other) || req.header.Get("X-Key") != name {
					t.Fatal("one tenant's text or header reached the other's destination")
				}
			}
		}
		if spans != 40 {
			t.Fatal(name, spans)
		}
	}
}

func TestTurnedOff(t *testing.T) {
	d := newDestination(t)
	now := time.Unix(100, 0)
	var mu sync.Mutex
	r := newRig(t, d.Client().Transport, func(o *psexport.Options) {
		o.Now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	})
	r.settings.set(one, setting{true, d.URL, nil})
	r.Export(call(one, "a"))
	until(t, "sent", func() bool { return r.counts.get("sent") == 1 })
	r.settings.set(one, setting{})
	r.Export(call(one, "b"))
	until(t, "off", func() bool { return !r.Wants(one) })
	if len(d.requests()) != 1 || r.counts.get("destination")+r.counts.get("settings") != 0 {
		t.Fatal("a setting turned off went on exporting, or counted a loss")
	}
	if !r.Wants(two) {
		t.Fatal("the other tenant")
	}
	r.Invalidate("pseudonymization:" + one.String())
	if !r.Wants(one) {
		t.Fatal("the change was told")
	}
	r.Export(call(one, "c"))
	until(t, "off again", func() bool { return !r.Wants(one) })
	mu.Lock()
	now = now.Add(time.Minute)
	mu.Unlock()
	if !r.Wants(one) {
		t.Fatal("off for ever")
	}
}

func TestBounds(t *testing.T) {
	d := newDestination(t)
	d.hold = make(chan struct{})
	r := newRig(t, d.Client().Transport, nil)
	for i := range 20 {
		r.settings.set(tenant.ID{byte(i)}, setting{true, d.URL, nil})
	}
	big := strings.Repeat("x", 450<<10) // twice in a call: sent and answered
	// The first is taken by the worker, which waits; its room is held until it is gone.
	r.Export(call(tenant.ID{0}, big))
	until(t, "taken", func() bool { return len(d.requests()) == 1 })
	start := time.Now()
	r.Export(call(tenant.ID{0}, big))
	r.Export(call(tenant.ID{0}, big))
	if r.counts.get("full") != 1 {
		t.Fatal("the bound of a tenant", r.counts.get("full"))
	}
	for i := 1; i < 20; i++ {
		r.Export(call(tenant.ID{byte(i)}, big))
		r.Export(call(tenant.ID{byte(i)}, big))
	}
	// 16 MiB hold 18 calls of 900 KiB: of the 41, 23 are lost.
	if got := r.counts.get("full"); got != 23 {
		t.Fatal("the bound of the process", got)
	}
	if time.Since(start) > time.Second {
		t.Fatal("a call waited")
	}
	close(d.hold)
	until(t, "drained", func() bool { return r.counts.get("sent") == 18 })
	r.Export(call(tenant.ID{0}, big))
	until(t, "room again", func() bool { return r.counts.get("sent") == 19 })
}

func TestDestinationThatFails(t *testing.T) {
	const secret = "canary-text"
	for _, status := range []int{500, 307, 401} {
		d := newDestination(t)
		d.status = status
		r := newRig(t, d.Client().Transport, nil)
		r.settings.set(one, setting{true, d.URL, map[string]string{"X-Key": "canary-header"}})
		r.Export(call(one, secret))
		until(t, "lost", func() bool { return r.counts.get("destination") == 1 })
		// It is left alone for a while: the next call costs no request.
		r.Export(call(one, secret))
		until(t, "lost", func() bool { return r.counts.get("destination") == 2 })
		if n := len(d.requests()); n != 1 {
			t.Fatal(status, "requests", n) // a redirect is not followed
		}
		log := r.logs.String()
		if !strings.Contains(log, "reason=status") || strings.Contains(log, "canary") || strings.Contains(log, d.URL) {
			t.Fatal(log)
		}
	}
}

func TestRefusedByTheGuard(t *testing.T) {
	guard, err := egress.New(egress.Options{ConnectTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	d := newDestination(t)
	port := d.URL[strings.LastIndex(d.URL, ":"):]
	// A literal inner address, a name that resolves to one, plain HTTP, and user information.
	for i, endpoint := range []string{d.URL, "https://localhost" + port, "http://example.com", "https://u:canary@example.com", "canary", ""} {
		r := newRig(t, guard.Transport(false), nil)
		r.settings.set(one, setting{true, endpoint, nil})
		r.Export(call(one, "canary"))
		until(t, "lost", func() bool { return r.counts.get("destination") == 1 })
		if len(d.requests()) != 0 || strings.Contains(r.logs.String(), "canary") {
			t.Fatal(i, r.logs.String())
		}
	}
}

// TestOneTenantDoesNotTakeTheExport: a destination that hangs costs the others one send, and no room.
func TestOneTenantDoesNotTakeTheExport(t *testing.T) {
	t.Parallel() // it waits for the whole of a timeout
	a, b := newDestination(t), newDestination(t)
	a.hold = make(chan struct{})
	t.Cleanup(func() { close(a.hold) })
	const limit = 10 * time.Second // as in the product; it is also what a busy machine has to send the 1.8 MB of the other
	r := newRig(t, a.Client().Transport, func(o *psexport.Options) { o.Timeout = limit })
	r.settings.set(one, setting{true, a.URL, nil})
	r.settings.set(two, setting{true, b.URL, nil})
	r.Export(call(one, "a"))
	until(t, "taken", func() bool { return len(a.requests()) == 1 })
	// A fills its own room and no more: 16 MiB would hold these many times over.
	big := strings.Repeat("x", 450<<10)
	for range 40 {
		r.Export(call(one, big))
	}
	if r.counts.get("full") < 36 {
		t.Fatal("one tenant holds more than its share", r.counts.get("full"))
	}
	full := r.counts.get("full")
	start := time.Now()
	for range 2 {
		r.Export(call(two, big))
	}
	if r.counts.get("full") != full {
		t.Fatal("no room for the other tenant")
	}
	until(t, "the other tenant's text", func() bool { return r.counts.get("sent") == 2 })
	if waited := time.Since(start); waited > limit+10*time.Second {
		t.Fatal("waited", waited)
	}
	// While it rests, what it queues takes no time of the worker.
	until(t, "lost", func() bool { return r.counts.get("destination")+r.counts.get("full") == 41 })
	for i := range 5 {
		r.Export(call(one, "a"))
		r.Export(call(two, "b"))
		until(t, "sent", func() bool { return r.counts.get("sent") == 3+i })
	}
	if n := len(a.requests()); n != 1 {
		t.Fatal("requests to the destination that hangs", n)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// TestOneSendHasTenSeconds: the time that one export may take when none is set, which is how the product runs.
func TestOneSendHasTenSeconds(t *testing.T) {
	left := make(chan time.Duration, 1)
	r := newRig(t, roundTrip(func(req *http.Request) (*http.Response, error) {
		deadline, ok := req.Context().Deadline()
		if !ok {
			deadline = time.Now().Add(time.Hour)
		}
		left <- time.Until(deadline)
		return nil, errors.New("not sent")
	}), func(o *psexport.Options) { o.Timeout = 0 })
	r.settings.set(one, setting{true, "https://collector.example.com", nil})
	r.Export(call(one, "a"))
	select {
	case d := <-left:
		if d <= 8*time.Second || d > 10*time.Second {
			t.Error("a send has", d)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("never sent")
	}
}

// TestTenantsInTurn: the one with most to send does not go first again while another waits.
func TestTenantsInTurn(t *testing.T) {
	d := newDestination(t)
	d.hold = make(chan struct{})
	r := newRig(t, d.Client().Transport, nil)
	three := tenant.ID{3}
	for name, id := range map[string]tenant.ID{"one": one, "two": two, "three": three} {
		r.settings.set(id, setting{true, d.URL, map[string]string{"X-Key": name}})
	}
	r.Export(call(one, "a"))
	until(t, "taken", func() bool { return len(d.requests()) == 1 })
	for _, id := range []tenant.ID{one, one, two, one, three, two} {
		r.Export(call(id, "a"))
	}
	close(d.hold)
	until(t, "sent", func() bool { return r.counts.get("sent") == 7 })
	var order []string
	for _, req := range d.requests() {
		order = append(order, req.header.Get("X-Key"))
	}
	if got := strings.Join(order, " "); got != "one one two three" {
		t.Fatal(got)
	}
}

// TestASettingReadThatHangs is a failure like the others.
func TestASettingReadThatHangs(t *testing.T) {
	r := newRig(t, http.DefaultTransport, func(o *psexport.Options) { o.Timeout = 100 * time.Millisecond })
	r.settings.hang = one
	r.Export(call(one, "a"))
	until(t, "lost", func() bool { return r.counts.get("settings") == 1 })
	r.Export(call(one, "a"))
	until(t, "lost", func() bool { return r.counts.get("settings") == 2 })
	if n := r.settings.count(); n != 1 {
		t.Fatal("reads while it rests", n)
	}
}

func TestSettingThatCannotBeRead(t *testing.T) {
	r := newRig(t, http.DefaultTransport, nil)
	r.settings.err = errors.New("canary")
	r.Export(call(one, "a"))
	until(t, "lost", func() bool { return r.counts.get("settings") == 1 })
	if strings.Contains(r.logs.String(), "canary") || !r.Wants(one) {
		t.Fatal(r.logs.String())
	}
}

func TestClose(t *testing.T) {
	d := newDestination(t)
	d.hold = make(chan struct{})
	t.Cleanup(func() { close(d.hold) })
	r := newRig(t, d.Client().Transport, nil)
	r.settings.set(one, setting{true, d.URL, nil})
	r.settings.set(two, setting{true, d.URL, nil})
	r.Export(call(one, "a"))
	until(t, "taken", func() bool { return len(d.requests()) == 1 })
	r.Export(call(two, "b"))
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	r.Close(ctx)
	if time.Since(start) > 2*time.Second || r.counts.get("stopped") != 2 {
		t.Fatal(time.Since(start), r.counts.get("stopped"))
	}
	r.Export(call(one, "late"))
	if r.counts.get("stopped") != 3 || r.Wants(one) {
		t.Fatal("after the end")
	}
	r.Close(ctx) // again
}
