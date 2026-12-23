package call_test

// The pipeline with a renewing connection (sprint 15.3): T-1789, T-1790 and T-1791.

import (
	"context"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
)

// T-1789: the API receives the access token as a bearer and never the caller's credential, an echo of it is
// removed; a renewal that failed is 502 renewal_failed with Retry-After, with no record and nothing forwarded.
func TestCallWithRenewableToken(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	b := newBroker(t, api)
	r := b.conns.conns["crm"].resolved
	r.GrantID, r.Renewable = "0192f0f0-0000-7000-8000-0000000000d1", true
	b.conns.set("crm", conn{resolved: r})
	api.script(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Echo", r.Header.Get("Authorization"))
		_, _ = io.WriteString(w, "ok")
	})
	a := b.get(t, "/x")
	apiAnswer(t, "a call", a, 200)
	if got := api.last(t).Header.Values("Authorization"); len(got) != 1 || got[0] != "Bearer "+b.secret {
		t.Error("the API did not receive the token alone as the bearer")
	}
	if a.Header.Get("X-Echo") != "" {
		t.Error("the header that echoes the token reached the caller")
	}

	for _, c := range []struct {
		left time.Duration
		want float64
	}{{0, 1}, {200 * time.Millisecond, 1}, {1500 * time.Millisecond, 2}, {4 * time.Second, 4}, {10 * time.Minute, 300}} {
		b.conns.set("crm", conn{err: &call.RenewalError{Class: "invalid_client", RetryAfter: c.left}})
		b.logs.Reset()
		forwarded, records := api.count(), len(b.rec.records())
		a := b.get(t, "/x")
		ownAnswer(t, "a renewal that failed", a, 502, call.CodeRenewalFailed)
		got, err := strconv.ParseFloat(a.Header.Get("Retry-After"), 64)
		if err != nil || math.Abs(got-c.want) > 0 {
			t.Errorf("with %v left: Retry-After %q, want %v", c.left, a.Header.Get("Retry-After"), c.want)
		}
		if a.Status != 502 {
			continue
		}
		if p := a.problem(t); p["status"] != float64(502) || p["title"] == nil || p["code"] != call.CodeRenewalFailed || strings.Contains(string(a.Body), "invalid_client") {
			t.Errorf("the problem %s", a.Body)
		}
		if api.count() != forwarded || len(b.rec.records()) != records {
			t.Error("a call without a token was recorded or forwarded")
		}
		if l := b.line(t); l["error_code"] != call.CodeRenewalFailed {
			t.Errorf("the line %v", l)
		}
	}
}

// T-1790: a 401 of the API reaches the caller unchanged and Refused is called once with the grant used; no other
// status calls it, nor a 401 for a token that cannot be renewed; a streamed body is unaffected.
func TestRefusedByTheAPI(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	b := newBroker(t, api)
	static := b.conns.conns["crm"].resolved
	renewable := static
	renewable.GrantID, renewable.Renewable = "0192f0f0-0000-7000-8000-0000000000d1", true

	b.conns.set("crm", conn{resolved: renewable})
	const challenge, text = `Bearer error="invalid_token"`, "the token has ended"
	api.reply(401, http.Header{"Www-Authenticate": {challenge}}, text)
	a := b.get(t, "/x")
	apiAnswer(t, "a 401", a, 401)
	if a.Header.Get("Www-Authenticate") != challenge || string(a.Body) != text {
		t.Errorf("the answer was changed: %q %q", a.Header.Get("Www-Authenticate"), a.Body)
	}
	marks := b.conns.refused()
	if len(marks) != 1 || marks[0].GrantID != renewable.GrantID || marks[0].ID != renewable.ID {
		t.Fatalf("Refused was called %d times", len(marks))
	}
	for _, status := range []int{200, 204, 400, 403, 404, 500, 503} {
		api.reply(status, nil, "")
		apiAnswer(t, strconv.Itoa(status), b.get(t, "/x"), status)
	}
	if n := len(b.conns.refused()); n != 1 {
		t.Errorf("another status called Refused: %d calls", n)
	}

	more := make(chan struct{})
	api.script(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(401)
		_, _ = io.WriteString(w, "first ")
		w.(http.Flusher).Flush()
		<-more
		_, _ = io.WriteString(w, "second")
	})
	resp, err := client.Do(b.request(context.Background(), t, "GET", "/-/connections/crm/x", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	first := make([]byte, 6)
	if _, err := io.ReadFull(resp.Body, first); err != nil || string(first) != "first " {
		t.Fatalf("the first part: %q %v", first, err)
	}
	close(more)
	if rest, err := io.ReadAll(resp.Body); err != nil || string(rest) != "second" {
		t.Errorf("the rest: %q %v", rest, err)
	}
	b.finished(t, 1)
	if n := len(b.conns.refused()); n != 2 {
		t.Errorf("a streamed 401: %d calls of Refused, want 2", n)
	}

	b.conns.set("crm", conn{resolved: static})
	api.reply(401, nil, "")
	apiAnswer(t, "a static credential", b.get(t, "/x"), 401)
	if n := len(b.conns.refused()); n != 2 {
		t.Errorf("a token that cannot be renewed was marked: %d calls", n)
	}
}

// T-1791: calls that arrive while the first token is obtained are served after it with one request; when it fails
// all get 502; a caller that leaves frees its place.
func TestCallsWaitingForAToken(t *testing.T) {
	t.Parallel()
	w := newRenewWorld(t)
	api := newAPI(t)
	w.base = api.srv.URL + "/base"
	w.connection(t, "crm", "", true)
	w.connection(t, "broken", "", true)
	const places = 3
	b := newBroker(t, api, func(o *call.Options) {
		o.Connections = w.renewing(t, func(o *call.ResolverOptions) { o.Logger = slog.New(slog.NewTextHandler(io.Discard, nil)) })
		o.MaxConcurrent = places
	})
	b.auth.set(b.key, principalOf(w.tid, w.caller))
	send := func(ctx context.Context, name string) <-chan answer {
		ch := make(chan answer, 1)
		req := b.request(ctx, t, "GET", "/-/connections/"+name+"/x", nil)
		go func() {
			resp, err := client.Do(req)
			if err != nil {
				ch <- answer{Err: err}
				return
			}
			ch <- read(resp)
		}()
		return ch
	}
	// full waits until every place is taken: a further call is turned away.
	full := func() {
		t.Helper()
		time.Sleep(300 * time.Millisecond)
		a := b.do(t, "GET", "/-/connections/crm/x", "")
		ownAnswer(t, "no place left", a, 503, call.CodeUnavailable)
	}

	arrived, release := w.idp.HoldTokens()
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	leaving := send(ctx, "crm")
	await(t, arrived, "the token request")
	waiting := []<-chan answer{send(context.Background(), "crm"), send(context.Background(), "crm")}
	full()
	leave()
	await(t, leaving, "the caller that left")
	b.finished(t, 1) // its handler returns while the provider is still held
	waiting = append(waiting, send(context.Background(), "crm"))
	full()
	release()
	for _, ch := range waiting {
		apiAnswer(t, "a waiting call", await(t, ch, "a waiting call"), 200)
	}
	b.finished(t, len(waiting))
	w.requests(t, "calls that waited", 1)
	if api.count() != len(waiting) {
		t.Errorf("the API received %d calls, want %d", api.count(), len(waiting))
	}

	w.idp.SetTokenError(503, "")
	arrived, release = w.idp.HoldTokens()
	failing := []<-chan answer{send(context.Background(), "broken")}
	await(t, arrived, "the failing request")
	failing = append(failing, send(context.Background(), "broken"), send(context.Background(), "broken"))
	full()
	release()
	for _, ch := range failing {
		ownAnswer(t, "a call that waited for a failure", await(t, ch, "a failing call"), 502, call.CodeRenewalFailed)
	}
	b.finished(t, len(failing))
	w.requests(t, "a failure", 2)
}

// T-1789, second half: a connection that needs a consent is 409 consent_required, with nothing recorded or
// forwarded.
func TestCallNeedingConsent(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	b := newBroker(t, api)
	b.conns.set("crm", conn{err: call.ErrConsentRequired})
	a := b.get(t, "/x")
	ownAnswer(t, "a connection without a consent", a, 409, call.CodeConsentRequired)
	if a.Header.Get("Retry-After") != "" {
		t.Error("a consent is not waited for")
	}
	if a.Status == 409 {
		if p := a.problem(t); p["title"] == nil || p["code"] != call.CodeConsentRequired {
			t.Errorf("the problem %s", a.Body)
		}
	}
	if api.count() != 0 || len(b.rec.records()) != 0 {
		t.Error("a call without a consent was recorded or forwarded")
	}
}
