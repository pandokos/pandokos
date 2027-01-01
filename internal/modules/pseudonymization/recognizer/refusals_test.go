package recognizer_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/egress"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/test/testutil"
)

// checkRefusal asks once and compares the error, its status, the outcome and what was observed.
func checkRefusal(t *testing.T, c *recognizer.Client, seen *observed, want error, outcome string, status int) {
	t.Helper()
	got, err := c.Ask(context.Background(), question([]string{"person"}, "ok"))
	if !errors.Is(err, want) || got.Results != nil {
		t.Fatalf("%v with %+v, want %v", err, got.Results, want)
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

// TestAskStatuses is T-2747: every status and code of the contract gives its outcome, and nothing is retried.
func TestAskStatuses(t *testing.T) {
	for _, c := range []struct {
		status  int
		code    string
		want    error
		outcome string
	}{
		{400, "unknown_kind", recognizer.ErrRefused, "refused"},
		{400, "unknown_language", recognizer.ErrRefused, "refused"},
		{400, "unknown_country", recognizer.ErrRefused, "refused"},
		{400, "country_required", recognizer.ErrRefused, "refused"},
		{400, "similar_unavailable", recognizer.ErrRefused, "refused"},
		{400, "invalid_request", recognizer.ErrRefused, "refused"},
		{400, "another", recognizer.ErrInvalidResponse, "invalid_response"},
		{400, "", recognizer.ErrInvalidResponse, "invalid_response"},
		{404, "not_found", recognizer.ErrContract, "contract_mismatch"},
		{405, "method_not_allowed", recognizer.ErrInvalidResponse, "invalid_response"},
		{413, "too_large", recognizer.ErrTooLarge, "too_large"},
		{415, "unsupported_media_type", recognizer.ErrInvalidResponse, "invalid_response"},
		{503, "not_ready", recognizer.ErrUnavailable, "unavailable"},
		{503, "overloaded", recognizer.ErrOverloaded, "overloaded"},
		{504, "timeout", recognizer.ErrTimeout, "timeout"},
		{500, "internal", recognizer.ErrUnavailable, "unavailable"},
		{502, "", recognizer.ErrUnavailable, "unavailable"},
	} {
		t.Run(http.StatusText(c.status)+" "+c.code, func(t *testing.T) {
			f := newStub(t)
			f.set(func(r *stub) {
				r.status, r.answer = c.status, errorBody(c.code)
				if c.code == "" {
					r.answer = "<html>no JSON here</html>"
				}
			})
			client, logs, seen := client(t, f.URL)
			checkRefusal(t, client, seen, c.want, c.outcome, c.status)
			if _, n := f.counts(); n != 1 {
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
		checkRefusal(t, c, seen, recognizer.ErrUnavailable, "unavailable", 0)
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
		checkRefusal(t, c, seen, recognizer.ErrUnavailable, "unavailable", 0)
	})
	t.Run("TLS failure", func(t *testing.T) {
		f := answering(t, 200, replyOf(digestA, found())) // speaks plain HTTP
		c, _, seen := client(t, "https://"+f.Listener.Addr().String())
		checkRefusal(t, c, seen, recognizer.ErrUnavailable, "unavailable", 0)
	})
	t.Run("the egress guard refuses", func(t *testing.T) {
		c, _, seen := client(t, "http://192.0.2.1:8090", func(o *recognizer.Options) {
			o.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
				return nil, &egress.BlockedError{Reason: egress.BlockNetworkNotAllowed, Addr: netip.MustParseAddr("192.0.2.1")}
			})
		})
		checkRefusal(t, c, seen, recognizer.ErrBlocked, "blocked", 0)
	})
	t.Run("a recognizer that does not answer", func(t *testing.T) {
		release := make(chan struct{})
		t.Cleanup(func() { close(release) })
		f := newFake(t, func(_ http.ResponseWriter, r *http.Request, _ []byte) {
			select {
			case <-release:
			case <-r.Context().Done():
			}
		})
		c, _, seen := client(t, f.URL, func(o *recognizer.Options) { o.RequestTimeout = 300 * time.Millisecond })
		checkRefusal(t, c, seen, recognizer.ErrTimeout, "timeout", 0)
	})
}

// TestRefusedDropsCatalogue is T-2747: a refusal drops the catalogue held and reads it again.
func TestRefusedDropsCatalogue(t *testing.T) {
	ctx := context.Background()
	f := newStub(t)
	c, _, _ := client(t, f.URL)
	if _, err := c.Info(ctx); err != nil {
		t.Fatal(err)
	}
	f.set(func(r *stub) {
		r.status, r.answer, r.info = 400, errorBody("unknown_kind"), catalogueOf("2.0", digestB)
	})
	if _, err := c.Ask(ctx, question([]string{"person"}, "ok")); !errors.Is(err, recognizer.ErrRefused) {
		t.Fatal(err)
	}
	if got, ok := c.Catalogue(); !ok || got.Digest != digestB {
		t.Errorf("the catalogue after a refusal: %v %+v", ok, got.Digest)
	}
	f.set(func(r *stub) { r.infoStatus, r.info = 503, errorBody("not_ready") })
	if _, err := c.Ask(ctx, question([]string{"person"}, "ok")); !errors.Is(err, recognizer.ErrRefused) {
		t.Fatalf("%v: the error of the question, not that of the catalogue", err)
	}
	if _, ok := c.Catalogue(); ok {
		t.Error("the catalogue is still held, and it could not be read again")
	}
}

// TestAskCanary is T-2747: no text, no value or message of an error, and no canonical form reaches an error or a
// log line, whatever the recognizer answers.
func TestAskCanary(t *testing.T) {
	values, search := canaries(t)
	text := "Sono " + values[0] + " " + values[1] + ", " + values[2] + ", " + values[3] + ", " + values[4] + " " + values[5]
	all := strings.Join(values, " | ")
	quoted := strconv.Quote(all)
	canonical := finding(0, 4, "phone", `,"canonical":`+quoted)
	for name, c := range map[string]struct {
		status int
		body   string
		want   error
	}{
		"the value of a refusal": {400, `{"error":{"code":"unknown_kind","message":` + quoted + `,"value":` + quoted + `}}`, recognizer.ErrRefused},
		"a code":                 {400, `{"error":{"code":` + quoted + `}}`, recognizer.ErrInvalidResponse},
		"a canonical form":       {200, replyOf(digestA, found(canonical, canonical)), recognizer.ErrInvalidResponse},
		"a kind":                 {200, replyOf(digestA, found(finding(0, 4, values[5], ""))), recognizer.ErrInvalidResponse},
		"a role":                 {200, replyOf(digestA, found(finding(0, 4, "person", `,"parts":[{"start":0,"end":4,"role":`+quoted+`}]`))), recognizer.ErrInvalidResponse},
		"a verdict":              {200, replyOf(digestA, `{"findings":[],"verdicts":[`+quoted+`]}`), recognizer.ErrInvalidResponse},
		"a digest":               {200, replyOf(all, found()), recognizer.ErrInvalidResponse},
		"a wrong type":           {200, `{"results":` + quoted + `}`, recognizer.ErrInvalidResponse},
	} {
		t.Run(name, func(t *testing.T) {
			f := newStub(t)
			f.set(func(r *stub) {
				r.status, r.answer, r.info = c.status, c.body, strings.Replace(r.info, `"2.0"`, quoted, 1)
			})
			client, logs, _ := client(t, f.URL)
			q := question([]string{"person", "phone"}, text)
			q.Candidates = [][]recognizer.Candidate{{{Start: 0, End: 4}}}
			_, err := client.Ask(context.Background(), q)
			if !errors.Is(err, c.want) {
				t.Fatalf("the error is not %v", c.want)
			}
			_, infoErr := client.Info(context.Background())
			outputs := map[string]string{"the log": logs.String()}
			for _, err := range []error{err, infoErr} {
				for e := err; e != nil; e = errors.Unwrap(e) {
					outputs["an error"] += e.Error() + fmt.Sprintf(" %+v %#v", e, e)
				}
			}
			for where, out := range outputs {
				testutil.AssertAbsent(t, where, out, search...)
			}
		})
	}
}
