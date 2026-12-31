package gateway_test

import (
	"context"
	"crypto/x509"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/test/testutil"
)

// readingAuth and readingCreds are ports that read what is not cached: each takes the turn of its call first.
type readingAuth struct{ gateway.Authenticator }

func (a readingAuth) Authenticate(ctx context.Context, presented string, peer []*x509.Certificate) (authz.Principal, error) {
	if err := lookup.Admit(ctx); err != nil {
		return authz.Principal{}, authz.ErrUnavailable
	}
	return a.Authenticator.Authenticate(ctx, presented, peer)
}

type readingCreds struct{ gateway.Credentials }

func (c readingCreds) Open(ctx context.Context, p authz.Principal, requestID, provider string) (gateway.Credential, error) {
	if err := lookup.Admit(ctx); err != nil {
		return gateway.Credential{}, err
	}
	return c.Credentials.Open(ctx, p, requestID, provider)
}

// placeIsFree reports whether another call can take a place of the gate now.
func placeIsFree(g *lookup.Gate) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ctx, leave := g.Enter(lookup.Start(ctx))
	defer leave()
	return lookup.Admit(ctx)
}

// atProtection tells whether a place is free while a call is protected.
type atProtection struct {
	gateway.Pseudonymizer
	g    *lookup.Gate
	free chan error
}

func (p atProtection) Begin(ctx context.Context, c gateway.ProtectedCall) (gateway.Protection, error) {
	p.free <- placeIsFree(p.g)
	return p.Pseudonymizer.Begin(ctx, c)
}

// A call that read what was not cached holds its place among the calls that read only while it reads what admits it:
// not while its caller sends the body, not while its texts are protected, and not while the provider answers. One
// slow caller, a slow recognizer or one long answer would otherwise keep the first calls of the other tenants out.
func TestACallHoldsNoPlaceWhileItWaitsForOthers(t *testing.T) {
	t.Parallel()
	g := lookup.NewGate(1)
	atProvider := make(chan error, 1)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atProvider <- placeIsFree(g)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"x","object":"chat.completion","model":"fake-basic","choices":[],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	}))
	t.Cleanup(ts.Close)
	base, _ := url.Parse(ts.URL)
	targets := map[string]gateway.Target{"openai/fake-basic": {Provider: "openai", Endpoint: "synthetic-endpoint", ModelID: "synthetic-model",
		Model: "fake-basic", UpstreamModel: "fake-basic", BaseURL: base, Private: true}}
	authenticated, protecting := make(chan struct{}), make(chan error, 1)
	h := build(t, targets, testutil.TestGuard(t), func(o *gateway.Options) {
		o.Gate = g
		o.Authenticator = readingAuth{onAuthenticated{o.Authenticator, authenticated}}
		o.Credentials = readingCreds{o.Credentials}
		o.Pseudonymizer = atProtection{o.Pseudonymizer, g, protecting}
	})

	body, send := io.Pipe()
	req, err := http.NewRequestWithContext(ctx5(t), http.MethodPost, h.srv.URL+route, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header = authed()
	answered := make(chan error, 1)
	go func() {
		resp, err := h.srv.Client().Do(req)
		if err == nil {
			_, err = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Errorf("status %d", resp.StatusCode)
			}
		}
		answered <- err
	}()
	<-authenticated
	if err := placeIsFree(g); err != nil {
		t.Errorf("while the caller sends the body the call holds its place: %v", err)
	}
	if _, err := send.Write(chat("fake-basic", false)); err != nil {
		t.Fatal(err)
	}
	_ = send.Close()
	// An answer can be there as soon as the call was: a call that is answered has been where it was to go, or never was.
	reached := func(place string, at <-chan error) {
		t.Helper()
		var held error
		select {
		case held = <-at:
		case err := <-answered:
			answered <- err
			select {
			case held = <-at:
			default:
				t.Fatalf("the call did not reach the %s: %v", place, err)
			}
		}
		if held != nil {
			t.Errorf("while the call is at the %s it holds its place: %v", place, held)
		}
	}
	reached("protection", protecting)
	reached("provider", atProvider)
	if err := <-answered; err != nil {
		t.Fatal(err)
	}
	if n := g.Refused(); n != 0 {
		t.Errorf("%d calls refused", n)
	}
}

// onAuthenticated tells when a call has been authenticated.
type onAuthenticated struct {
	gateway.Authenticator
	done chan struct{}
}

func (a onAuthenticated) Authenticate(ctx context.Context, presented string, peer []*x509.Certificate) (authz.Principal, error) {
	defer close(a.done)
	return a.Authenticator.Authenticate(ctx, presented, peer)
}
