package drive

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/load/hist"
	"github.com/pandokos/pandokos/test/load/mock"
)

// stopping is a server that answers at once, but stops for a second from a moment on: what comes in that second waits.
func stopping(from time.Duration) (*httptest.Server, func()) {
	var start time.Time
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if since := time.Since(start); since >= from && since < from+time.Second {
			time.Sleep(from + time.Second - since)
		}
		_, _ = w.Write([]byte(`{"text":"kept=0 "}`))
	}))
	return srv, func() { start = time.Now() }
}

func TestTimeCountsFromWhenACallWasDue(t *testing.T) {
	srv, begin := stopping(time.Second)
	defer srv.Close()
	begin()
	r, err := Calls(t.Context(), CallsOptions{Callers: []Caller{{URL: srv.URL}}, Rate: 100, Duration: 4 * time.Second, Seed: 7})
	if err != nil || r.Failed != 0 {
		t.Fatalf("%v %+v", err, r.Failures)
	}
	if p99 := r.Waiting.Quantile(0.99); p99 < 800*time.Millisecond {
		t.Errorf("open loop p99 %v: the second the server stopped for is not in it", p99)
	}
	// A closed loop with one caller waits for its answer, so only one of its calls meets the second.
	begin()
	closed := &hist.Hist{}
	client := NewClient(1)
	for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		at := time.Now()
		resp, failure := send(context.Background(), client, Caller{URL: srv.URL})
		if failure != "" {
			t.Fatal(failure)
		}
		_ = resp.Body.Close()
		closed.Record(time.Since(at))
	}
	if p99 := closed.Quantile(0.99); p99 > 500*time.Millisecond {
		t.Errorf("closed loop p99 %v: the test shows nothing", p99)
	}
}

func TestArrivalsRepeatForASeed(t *testing.T) {
	a, b := Arrivals(500, 2*time.Second, 1), Arrivals(500, 2*time.Second, 1)
	if !slices.Equal(a, b) || slices.Equal(a, Arrivals(500, 2*time.Second, 2)) {
		t.Fatal("arrivals do not follow the seed")
	}
	if len(a) < 850 || len(a) > 1150 || !slices.IsSorted(a) || a[len(a)-1] >= 2*time.Second {
		t.Errorf("%d arrivals in 2 s at 500 a second", len(a))
	}
	if Arrivals(0, time.Second, 1) != nil {
		t.Error("a rate of 0 has no arrivals")
	}
	ramp := rampArrivals(1000, time.Second, 3)
	if !slices.IsSorted(ramp) || ramp[999] > time.Second || ramp[99] < 30*time.Millisecond {
		t.Errorf("ramp: %v %v", ramp[99], ramp[999])
	}
}

func TestCallsCountsAndFailuresByKind(t *testing.T) {
	m := mock.New(mock.Options{AnswerDelay: 5 * time.Millisecond})
	srv := httptest.NewServer(m)
	defer srv.Close()
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/refused":
			w.Header().Set("X-Pandokos-Error", "unavailable")
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/cut":
			w.Header().Set("Content-Length", "100")
			_, _ = w.Write([]byte("half"))
		case "/blank":
			_, _ = w.Write([]byte("{}"))
		case "/slow":
			<-r.Context().Done()
		}
	}))
	defer bad.Close()
	body := `{"model":"m"}`
	callers := []Caller{{URL: srv.URL + "/v1/chat/completions", Body: body}, {URL: bad.URL + "/refused"}, {URL: bad.URL + "/cut"},
		{URL: bad.URL + "/blank"}, {URL: bad.URL + "/slow"}, {URL: "http://127.0.0.1:1/nothing"}}
	r, err := Calls(t.Context(), CallsOptions{Callers: callers, Rate: 60, Duration: time.Second, Warmup: 500 * time.Millisecond,
		WarmupRate: 60, Seed: 5, Timeout: 500 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	var failed int64
	for _, k := range r.Failures {
		failed += k
	}
	for _, kind := range []string{"status 503 unavailable", failCut, failNoTiming, failTimeout, failConnection} {
		if r.Failures[kind] == 0 {
			t.Errorf("no failure %q: %v", kind, r.Failures)
		}
	}
	if r.Measured >= r.Sent || r.Waiting.Count() != r.Measured-r.Failed || failed < r.Failed {
		t.Errorf("sent %d measured %d failed %d counted %d, %v", r.Sent, r.Measured, r.Failed, r.Waiting.Count(), r.Failures)
	}
}

func TestStreams(t *testing.T) {
	// A stream lasts three seconds, much longer than the ramp: on a machine that stalls, the last one still opens before
	// the first ends, and all of them are open at once.
	const streams, events = 40, 60
	m := mock.New(mock.Options{FirstEvent: 20 * time.Millisecond, Period: 50 * time.Millisecond, Events: events, Size: 8192})
	srv := httptest.NewServer(m)
	defer srv.Close()
	callers := []Caller{{URL: srv.URL + "/v1/chat/completions", Body: `{"model":"m","stream":true}`},
		{URL: srv.URL + "/v1/messages", Body: `{"model":"m","stream":true}`}}
	o := StreamsOptions{Callers: callers, Streams: streams, Ramp: 200 * time.Millisecond, Plateau: time.Second, Seed: 1, SameHost: true}
	r, err := Streams(t.Context(), o)
	if err != nil || r.Failed != 0 {
		t.Fatalf("%v %v", err, r.Failures)
	}
	if r.Sent != streams || r.Events != streams*events || r.Events != m.Stats().Events || r.PeakOpen != streams || r.FirstEvent.Count() != streams {
		t.Errorf("%+v, mock %+v", r, m.Stats())
	}
	// Only events of the plateau: about 20 for each stream, and the few of the ramp when a stall delivers them late.
	if n := r.Delay.Count(); n < streams*5 || n > streams*25 {
		t.Errorf("%d delays of the plateau", n)
	}
	o.SameHost, o.Plateau = false, 5*time.Second
	o.Ramp = 0
	r, err = Streams(t.Context(), o)
	if err != nil || r.Delay != nil || r.Failures[failEarly] != streams {
		t.Errorf("%v %v: streams shorter than the plateau", err, r.Failures)
	}
}

func TestTargets(t *testing.T) {
	file := filepath.Join(t.TempDir(), "targets.json")
	write := func(s string) {
		if err := os.WriteFile(file, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`[{"url":"http://h/x","headers":{"a":"b"},"body":"{}"}]`)
	if c, err := ReadTargets(file); err != nil || len(c) != 1 || c[0].Headers["a"] != "b" {
		t.Fatal(c, err)
	}
	for _, s := range []string{`[]`, `[{"body":"planted"}]`, `planted`} {
		write(s)
		if _, err := ReadTargets(file); err == nil || strings.Contains(err.Error(), "planted") {
			t.Errorf("%s: %v", s, err)
		}
	}
	if err := FileLimit(1 << 30); err == nil {
		t.Error("a limit of 2^30 open files was accepted")
	}
	if err := FileLimit(10); err != nil {
		t.Error(err)
	}
}

func TestACallTheMockDoesNotAnswerIsTimedWhole(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		time.Sleep(20 * time.Millisecond)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	r, err := Calls(t.Context(), CallsOptions{Callers: []Caller{{URL: srv.URL, Method: http.MethodGet, Untimed: true}}, Rate: 50, Duration: time.Second, Seed: 1})
	if err != nil || r.Failed != 0 || r.Waiting.Count() == 0 {
		t.Fatalf("%v %+v", err, r)
	}
	if p50 := r.Waiting.Quantile(0.5); p50 < 20*time.Millisecond {
		t.Errorf("p50 %v", p50)
	}
}

func TestNewConnectionsGivesEveryCallItsOwnConnection(t *testing.T) {
	var mu sync.Mutex
	peers := map[string]bool{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		peers[r.RemoteAddr] = true
		mu.Unlock()
		_, _ = w.Write([]byte(`{"text":"kept=0 "}`))
	}))
	defer srv.Close()
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	for _, newConnections := range []bool{false, true} {
		clear(peers)
		client := NewTLSClient(1, &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}, newConnections)
		for range 3 {
			resp, err := client.Get(srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
		}
		if want := map[bool]int{false: 1, true: 3}[newConnections]; len(peers) != want {
			t.Errorf("new connections %v: %d connections for 3 calls, want %d", newConnections, len(peers), want)
		}
	}
}
