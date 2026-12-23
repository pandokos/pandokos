package recognizer_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/egress"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func errorBody(code string) string {
	return `{"error":{"code":"` + code + `","message":"a fixed text"}}`
}

// checkFailure calls Analyze once and compares the error, its status, the outcome and what was observed.
func checkFailure(t *testing.T, c *recognizer.Client, seen *observed, want error, outcome string, status int) {
	t.Helper()
	_, err := c.Analyze(context.Background(), []string{"ok"})
	if !errors.Is(err, want) {
		t.Fatalf("%v, want %v", err, want)
	}
	if got := recognizer.Outcome(err); got != outcome {
		t.Errorf("outcome %q, want %q", got, outcome)
	}
	var e *recognizer.Error
	if !errors.As(err, &e) || e.Status != status {
		t.Errorf("the error holds the status of %+v, want %d", e, status)
	}
	if got := seen.all(); !slices.Equal(got, []string{outcome}) {
		t.Errorf("observed %v, want %s once", got, outcome)
	}
}

// TestErrors is T-1876: every status and code of the contract gives its error and outcome, and nothing is retried.
func TestErrors(t *testing.T) {
	if got := recognizer.Outcome(nil); got != "ok" {
		t.Errorf("the outcome of no error is %q", got)
	}
	for _, c := range []struct {
		status  int
		code    string
		want    error
		outcome string
	}{
		{400, "invalid_request", recognizer.ErrInvalidResponse, "invalid_response"},
		{404, "not_found", recognizer.ErrInvalidResponse, "invalid_response"},
		{405, "method_not_allowed", recognizer.ErrInvalidResponse, "invalid_response"},
		{413, "too_large", recognizer.ErrTooLarge, "too_large"},
		{415, "unsupported_media_type", recognizer.ErrInvalidResponse, "invalid_response"},
		{503, "not_ready", recognizer.ErrUnavailable, "unavailable"},
		{503, "overloaded", recognizer.ErrOverloaded, "overloaded"},
		{504, "timeout", recognizer.ErrTimeout, "timeout"},
		{500, "internal", recognizer.ErrUnavailable, "unavailable"},
		{502, "", recognizer.ErrUnavailable, "unavailable"},
		{503, "", recognizer.ErrUnavailable, "unavailable"},
		{599, "", recognizer.ErrUnavailable, "unavailable"},
	} {
		t.Run(http.StatusText(c.status)+" "+c.code, func(t *testing.T) {
			body := errorBody(c.code)
			if c.code == "" {
				body = "<html>no JSON here</html>"
			}
			f := newFake(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
				w.Header().Set("Retry-After", "0")
				reply(w, c.status, body)
			})
			client, logs, seen := client(t, f.URL)
			checkFailure(t, client, seen, c.want, c.outcome, c.status)
			if n := f.count.Load(); n != 1 {
				t.Errorf("%d requests, want one: nothing is retried", n)
			}
			lines := logs.Find(t, "recognizer request failed")
			if len(lines) != 1 || lines[0]["level"] != "WARN" || lines[0]["outcome"] != c.outcome || lines[0]["status"] != float64(c.status) {
				t.Errorf("the lines: %v", lines)
			}
		})
	}
	t.Run("connection refused", func(t *testing.T) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		address := "http://" + l.Addr().String()
		_ = l.Close()
		c, _, seen := client(t, address)
		checkFailure(t, c, seen, recognizer.ErrUnavailable, "unavailable", 0)
	})
	t.Run("connection reset", func(t *testing.T) {
		f := newFake(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				_ = conn.(*net.TCPConn).SetLinger(0)
				_ = conn.Close()
			}
		})
		c, _, seen := client(t, f.URL)
		checkFailure(t, c, seen, recognizer.ErrUnavailable, "unavailable", 0)
	})
	t.Run("TLS failure", func(t *testing.T) {
		f := answering(t, 200, answerOf(digestA, "")) // speaks plain HTTP
		c, _, seen := client(t, "https://"+f.Listener.Addr().String())
		checkFailure(t, c, seen, recognizer.ErrUnavailable, "unavailable", 0)
	})
	t.Run("the egress guard refuses", func(t *testing.T) {
		c, _, seen := client(t, "http://192.0.2.1:8090", func(o *recognizer.Options) {
			o.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
				return nil, &egress.BlockedError{Reason: egress.BlockNetworkNotAllowed, Addr: netip.MustParseAddr("192.0.2.1")}
			})
		})
		checkFailure(t, c, seen, recognizer.ErrBlocked, "blocked", 0)
	})
}
