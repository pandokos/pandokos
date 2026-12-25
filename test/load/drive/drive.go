// Package drive is the driver of the load harness. Arrivals are open loop: they are drawn before the run, a call is
// sent when it is due whether earlier ones have ended or not, and its time counts from when it was due, so that a slow
// server cannot hide its queue by slowing the load. It reads from the answers of the mock (package mock) how long the
// mock kept a call and when it sent each event, and never compares two clocks for a whole answer.
package drive

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Caller is how one caller calls: the address, the headers (its credential among them) and the body. It is never
// printed and never in a report.
type Caller struct {
	URL     string            `json:"url"`
	Method  string            `json:"method,omitempty"` // POST when empty
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
	// Untimed is a call that the mock does not answer, so its answer does not say how long it was kept: its waiting
	// is the whole time (calls only).
	Untimed bool `json:"untimed,omitempty"`
}

// ReadTargets reads the callers from a file: a JSON array of Caller. An error never quotes the content.
func ReadTargets(path string) ([]Caller, error) {
	b, err := os.ReadFile(path) //nolint:gosec // the file the operator names
	if err != nil {
		return nil, err
	}
	var c []Caller
	if json.Unmarshal(b, &c) != nil || len(c) == 0 {
		return nil, errors.New("the targets file is not a JSON array of at least one caller")
	}
	for i := range c {
		if c[i].URL == "" {
			return nil, fmt.Errorf("caller %d of the targets file has no url", i)
		}
	}
	return c, nil
}

// lateAfter is how much after it was due a call may start before it counts as started late.
const lateAfter = time.Millisecond

// Arrivals are the times, from the start, at which calls are due: exponential gaps with rate calls a second, all drawn
// before the run, the same for the same seed.
func Arrivals(rate float64, duration time.Duration, seed uint64) []time.Duration {
	if rate <= 0 || duration <= 0 {
		return nil
	}
	r := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)) //nolint:gosec // arrivals must repeat
	var out []time.Duration
	for t := r.ExpFloat64() / rate; t < duration.Seconds(); t += r.ExpFloat64() / rate {
		out = append(out, time.Duration(t*float64(time.Second)))
	}
	return out
}

// rampArrivals are n arrivals spread over ramp with exponential gaps, so that they do not come in one burst.
func rampArrivals(n int, ramp time.Duration, seed uint64) []time.Duration {
	r := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)) //nolint:gosec // arrivals must repeat
	sums := make([]float64, n+1)
	for i := 1; i <= n; i++ {
		sums[i] = sums[i-1] + r.ExpFloat64()
	}
	out := make([]time.Duration, n)
	for i := range out {
		out[i] = time.Duration(sums[i] / sums[n] * float64(ramp))
	}
	return out
}

// sleepUntil waits for the time: it sleeps until 1 ms before it and then yields, as the timer of the system alone costs
// most of a millisecond. False when ctx ended first.
func sleepUntil(ctx context.Context, t time.Time) bool {
	if d := time.Until(t) - time.Millisecond; d > 0 {
		timer := time.NewTimer(d)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return false
		case <-timer.C:
		}
	}
	for time.Now().Before(t) {
		runtime.Gosched()
	}
	return ctx.Err() == nil
}

// NewClient returns the client of the driver: HTTP/1.1, no proxy, no compression, no limit of connections, and idle
// ones kept up to peak.
func NewClient(peak int) *http.Client {
	protocols := &http.Protocols{}
	protocols.SetHTTP1(true)
	return &http.Client{Transport: &http.Transport{Protocols: protocols, DisableCompression: true,
		MaxIdleConns: 0, MaxIdleConnsPerHost: max(peak, 100), IdleConnTimeout: 90 * time.Second}}
}

// NewTLSClient is NewClient that trusts config and presents its certificate. With newConnections, every call has its
// own connection and so its own handshake.
func NewTLSClient(peak int, config *tls.Config, newConnections bool) *http.Client {
	c := NewClient(peak)
	t, _ := c.Transport.(*http.Transport)
	t.TLSClientConfig, t.DisableKeepAlives = config, newConnections
	return c
}

// FileLimit is an error that names the limit of open files the process needs when it has less than need.
func FileLimit(need int) error {
	var l syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &l); err != nil {
		return fmt.Errorf("the limit of open files: %w", err)
	}
	if l.Cur < uint64(need) { //nolint:gosec // need is positive
		return fmt.Errorf("this run needs a limit of %d open files and the process has %d (ulimit -n)", need, l.Cur)
	}
	return nil
}

// failures counts the calls that failed, by kind.
type failures struct {
	mu   sync.Mutex
	kind map[string]int64
}

func (f *failures) add(kind string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.kind == nil {
		f.kind = map[string]int64{}
	}
	f.kind[kind]++
}

func (f *failures) counts() map[string]int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return maps.Clone(f.kind)
}

// The kinds of failure of a call; a refusal is "status <n>" with the code of Pandokos when there is one.
const (
	failConnection = "connection" // no answer came
	failCut        = "cut"        // the answer broke, or a stream ended without its end marker
	failTimeout    = "timeout"
	failNoTiming   = "answer without the times of the mock"
	failEarly      = "stream that ended before the end of the plateau"
)

// send makes the call; the failure is "" for a 200.
func send(ctx context.Context, client *http.Client, c Caller) (*http.Response, string) {
	req, err := http.NewRequestWithContext(ctx, cmp.Or(c.Method, http.MethodPost), c.URL, strings.NewReader(c.Body))
	if err != nil {
		return nil, failConnection
	}
	for k, v := range c.Headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req) //nolint:bodyclose // the caller closes the body of a 200; a refusal is closed here
	if err != nil {
		return nil, transport(err, failConnection)
	}
	if resp.StatusCode != http.StatusOK {
		kind := "status " + strconv.Itoa(resp.StatusCode)
		if code := resp.Header.Get("X-Pandokos-Error"); code != "" {
			kind += " " + code
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		return nil, kind
	}
	return resp, ""
}

func transport(err error, otherwise string) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return failTimeout
	}
	return otherwise
}

// number is the integer that follows the mark in b.
func number(b []byte, mark string) (int64, bool) {
	i := bytes.Index(b, []byte(mark))
	if i < 0 {
		return 0, false
	}
	b = b[i+len(mark):]
	var n int64
	j := 0
	for ; j < len(b) && b[j] >= '0' && b[j] <= '9'; j++ {
		n = n*10 + int64(b[j]-'0')
	}
	return n, j > 0
}
