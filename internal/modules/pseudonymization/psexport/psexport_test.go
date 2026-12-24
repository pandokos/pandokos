package psexport_test

import (
	"bytes"
	"context"
	"errors"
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
}

func (s *settings) ExportSettings(_ context.Context, t tenant.ID) (bool, string, map[string]string, error) {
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
		body, _ := io.ReadAll(r.Body)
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
	})
	return r
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(time.Millisecond) {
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
