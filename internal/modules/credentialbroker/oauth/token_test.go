package oauth

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/egress"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/test/fakeidp"
	"github.com/pandokos/pandokos/test/testutil"
)

type observation struct {
	grant, outcome string
	status         int
}

type observed struct {
	mu   sync.Mutex
	seen []observation
}

func (o *observed) observe(_ context.Context, grant, outcome string, status int, d time.Duration) Report {
	o.mu.Lock()
	defer o.mu.Unlock()
	if d < 0 {
		outcome = "negative duration"
	}
	o.seen = append(o.seen, observation{grant, outcome, status})
	return nil
}

func (o *observed) last() (observation, int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.seen) == 0 {
		return observation{}, 0
	}
	return o.seen[len(o.seen)-1], len(o.seen)
}

// newClient is a client over the guard as serve builds it: public connections through the guard, private ones
// bounded to loopback.
func newClient(t *testing.T, timeout time.Duration, o *observed, roots *x509.CertPool) *Client {
	t.Helper()
	g := testutil.TestGuard(t, func(e *egress.Options) { e.RootCAs = roots })
	return NewClient(g.Transport(false), g.Within([]netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}), timeout, o.observe)
}

// received is one request a stub endpoint got.
type received struct {
	method, path string
	header       http.Header
	form         url.Values
	raw          string
}

type stub struct {
	url  string
	mu   sync.Mutex
	got  []received
	next http.HandlerFunc
}

func newStub(t *testing.T) *stub {
	t.Helper()
	s := &stub{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(body))
		s.mu.Lock()
		s.got = append(s.got, received{r.Method, r.URL.Path, r.Header.Clone(), form, string(body)})
		next := s.next
		s.mu.Unlock()
		next(w, r)
	}))
	t.Cleanup(srv.Close)
	s.url = srv.URL + "/token"
	return s
}

func (s *stub) reply(status int, body string, header ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next = func(w http.ResponseWriter, _ *http.Request) {
		for i := 0; i+1 < len(header); i += 2 {
			w.Header().Set(header[i], header[i+1])
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func (s *stub) requests() []received {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.got)
}

const okBody = `{"access_token":"the-access","token_type":"Bearer"}`

func endpoint(tokenURL, auth string) Endpoint {
	return Endpoint{TokenURL: tokenURL, ClientID: "client id:1", ClientAuth: auth, Secret: secret.New("s p:c&=+" + strings.Repeat("x", 12)), Private: true}
}

// T-1758: the request of the client-credentials grant: the members of the form exactly, the headers, basic with the
// identifier and the secret form-encoded, post in the body and never both, no redirect followed; the fake provider
// accepts both ways of authenticating.
func TestTokenRequests(t *testing.T) {
	s := newStub(t)
	s.reply(200, okBody)
	o := &observed{}
	c := newClient(t, 10*time.Second, o, nil)
	ctx := context.Background()
	calls := []struct {
		scopes []string
		form   url.Values
	}{
		{[]string{"b", "a"}, url.Values{"grant_type": {"client_credentials"}, "scope": {"b a"}}},
		{nil, url.Values{"grant_type": {"client_credentials"}}},
		{[]string{}, url.Values{"grant_type": {"client_credentials"}}},
	}
	allowed := []string{"Accept", "Accept-Encoding", "Authorization", "Content-Length", "Content-Type", "User-Agent"}
	for _, call := range calls {
		for _, auth := range []string{"basic", "post"} {
			e := endpoint(s.url, auth)
			before := len(s.requests())
			got, err := c.ClientCredentials(ctx, e, call.scopes)
			if err != nil || got.Access.Reveal() != "the-access" {
				t.Errorf("%s: %v", auth, err)
				continue
			}
			reqs := s.requests()
			if len(reqs) != before+1 {
				t.Fatalf("%d requests for one call", len(reqs)-before)
			}
			r := reqs[len(reqs)-1]
			want := url.Values{}
			for k, v := range call.form {
				want[k] = v
			}
			if auth == "post" {
				want.Set("client_id", e.ClientID)
				want.Set("client_secret", e.Secret.Reveal())
				if r.header.Get("Authorization") != "" {
					t.Error("post: an Authorization header")
				}
			} else {
				pair := url.QueryEscape(e.ClientID) + ":" + url.QueryEscape(e.Secret.Reveal())
				if h := r.header.Get("Authorization"); h != "Basic "+base64.StdEncoding.EncodeToString([]byte(pair)) {
					t.Error("basic: the header is not the form-encoded pair")
				}
			}
			if r.method != http.MethodPost || r.path != "/token" || r.form.Encode() != want.Encode() {
				t.Errorf("%s: %s %s with the form %v, want %v", auth, r.method, r.path, r.form, want)
			}
			if r.header.Get("Content-Type") != "application/x-www-form-urlencoded" || r.header.Get("Accept") != "application/json" ||
				r.header.Get("Accept-Encoding") != "identity" {
				t.Errorf("headers %v", r.header)
			}
			for name := range r.header {
				if !slices.Contains(allowed, name) {
					t.Errorf("a header %s", name)
				}
			}
			if last, _ := o.last(); last != (observation{"client_credentials", "ok", 200}) {
				t.Errorf("observed %+v", last)
			}
		}
	}

	// No redirect is followed.
	s.reply(302, "", "Location", "/elsewhere")
	before := len(s.requests())
	_, err := c.ClientCredentials(ctx, endpoint(s.url, "basic"), nil)
	wantClass(t, "a redirect", err, ClassStatus, 302)
	if got := s.requests()[before:]; len(got) != 1 || got[0].path != "/token" {
		t.Errorf("the redirect: %d requests, want one to /token and none followed", len(got))
	}

	// The fake provider accepts both ways of authenticating.
	idp := fakeidp.Start(t, fakeidp.Options{})
	pool := x509.NewCertPool()
	ca, err := os.ReadFile(idp.CAFile())
	if err != nil || !pool.AppendCertsFromPEM(ca) {
		t.Fatal("the certificate of the fake provider", err)
	}
	real := newClient(t, 10*time.Second, o, pool)
	for _, auth := range []string{"basic", "post"} {
		e := Endpoint{TokenURL: idp.LoopbackTokenURL(), ClientID: idp.ClientID(), ClientAuth: auth, Secret: secret.New(idp.ClientSecret()), Private: true}
		got, err := real.ClientCredentials(ctx, e, []string{"read"})
		if err != nil || got.Access.IsZero() || got.Scope != "read" || !got.HasScope || got.Lifetime != time.Hour {
			t.Errorf("%s at the fake provider: %+v, %v", auth, got, err)
		}
	}
}

// wantClass asserts the class of a failed request and that its text names the class and nothing else.
func wantClass(t *testing.T, what string, err error, class string, status int) {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Errorf("%s: %v, want the class %s", what, err, class)
		return
	}
	if e.Class != class || e.Status != status {
		t.Errorf("%s: class %q status %d, want %q %d", what, e.Class, e.Status, class, status)
	}
	if err.Error() != "token request: "+class {
		t.Errorf("%s: the text %q", what, err.Error())
	}
}

// T-1759: the members of an answer.
func TestParseAnswer(t *testing.T) {
	ok := func(body string) Tokens {
		t.Helper()
		got, err := parseAnswer(200, []byte(body))
		if err != nil {
			t.Errorf("%.80s: %v", body, err)
		} else if got.Access.Reveal() != "a" {
			t.Errorf("%.80s: not the access token", body)
		}
		return got
	}
	for raw, want := range map[string]time.Duration{
		`3600`: time.Hour, `"3600"`: time.Hour, `1`: time.Second, `31536000`: 31536000 * time.Second, `"31536000"`: 31536000 * time.Second,
		`31536001`: 0, `"1000000000"`: 0, `0`: 0, `-1`: 0, `3600.5`: 0, `1e3`: 0, `"-5"`: 0, `"12x"`: 0, `""`: 0, `true`: 0, `null`: 0, `{}`: 0,
	} {
		if got := ok(`{"access_token":"a","expires_in":` + raw + `}`); got.Lifetime != want {
			t.Errorf("expires_in %s: %v, want %v", raw, got.Lifetime, want)
		}
	}
	if got := ok(`{"access_token":"a","unknown":{"x":1},"refresh_token":7}`); got.Lifetime != 0 || got.HasScope || got.Scope != "" {
		t.Errorf("a bare answer: %+v", got)
	}
	for _, typ := range []string{"Bearer", "bearer", "BEARER"} {
		ok(`{"access_token":"a","token_type":"` + typ + `"}`)
	}
	if got := ok(`{"access_token":"a","scope":"read write"}`); !got.HasScope || got.Scope != "read write" {
		t.Errorf("with a scope: %+v", got)
	}
	if got := ok(`{"access_token":"a","scope":""}`); got.Scope != "" {
		t.Errorf("an empty scope: %q", got.Scope)
	}
	if got := ok(`{"access_token":"a","scope":"` + strings.Repeat("s", 16384) + `"}`); len(got.Scope) != 16384 {
		t.Errorf("a scope at the bound: %d bytes", len(got.Scope))
	}
	for _, scope := range []string{strings.Repeat("s", 16385), `a\nb`, `é`} {
		if got := ok(`{"access_token":"a","scope":"` + scope + `"}`); got.Scope != "" || got.HasScope {
			t.Errorf("a scope that cannot be kept: %.20q", got.Scope)
		}
	}
	long := strings.Repeat("t", 8193)
	for _, body := range []string{
		`{}`, `{"access_token":""}`, `{"access_token":"a","token_type":"mac"}`, `{"access_token":"a b\u0001"}`, `{"access_token":"a\nb"}`,
		`{"access_token":" a"}`, `{"access_token":"` + long + `"}`, `{"access_token":7}`, ``, `not json`, `[{"access_token":"a"}]`, `"a"`, `null`,
		`{"access_token":"a"}{}`, `{"access_token":"a"} x`, `{"access_token":"a","x":"` + strings.Repeat("p", MaxAnswer) + `"}`,
	} {
		_, err := parseAnswer(200, []byte(body))
		wantClass(t, "the body "+body[:min(len(body), 80)], err, ClassAnswer, 200)
	}
	for _, body := range []string{`{"error":"invalid_request"}`, `{"error":"something_else","error_description":"x"}`} {
		_, err := parseAnswer(200, []byte(body))
		wantClass(t, "a 200 with "+body, err, ClassRefused, 200)
	}

	// A compressed body is not read: the request says identity and the transport does not decompress.
	s := newStub(t)
	var zipped bytes.Buffer
	z := gzip.NewWriter(&zipped)
	_, _ = z.Write([]byte(okBody))
	_ = z.Close()
	s.reply(200, zipped.String(), "Content-Encoding", "gzip")
	_, err := newClient(t, 10*time.Second, &observed{}, nil).ClientCredentials(context.Background(), endpoint(s.url, "basic"), nil)
	wantClass(t, "a compressed body", err, ClassAnswer, 200)
}

// T-1760, and the redirect (above), slow body and endless body of T-1800: the classes, status by status and error by error, and no error text holds what the provider described.
func TestClasses(t *testing.T) {
	want := []string{"invalid_client", "refused", "status", "unreachable", "answer", "egress", "invalid_grant"}
	if !slices.Equal(Classes, want) {
		t.Errorf("Classes = %v, want %v", Classes, want)
	}
	s := newStub(t)
	o := &observed{}
	c := newClient(t, 10*time.Second, o, nil)
	ctx := context.Background()
	canary := "described-" + strings.Repeat("Z", 16)
	request := func(e Endpoint) error {
		_, err := c.ClientCredentials(ctx, e, nil)
		return err
	}
	for _, row := range []struct {
		status int
		error  string
		class  string
	}{
		{400, "invalid_grant", ClassRefused}, {401, "invalid_grant", ClassInvalidClient},
		{401, "", ClassInvalidClient}, {401, "something", ClassInvalidClient}, {400, "invalid_client", ClassInvalidClient},
		{400, "unauthorized_client", ClassInvalidClient},
		{400, "", ClassRefused}, {400, "invalid_scope", ClassRefused}, {403, "", ClassRefused}, {404, "", ClassRefused},
		{403, "invalid_grant", ClassRefused}, {200, "invalid_request", ClassRefused},
		{429, "", ClassStatus}, {429, "invalid_grant", ClassStatus}, {500, "", ClassStatus}, {502, "invalid_grant", ClassStatus},
		{503, "", ClassStatus}, {301, "", ClassStatus}, {201, "", ClassStatus}, {204, "", ClassStatus},
	} {
		body := `{"error":"` + row.error + `","error_description":"` + canary + `","error_uri":"https://` + canary + `.example.test"}`
		if row.status == 201 {
			body = okBody
		}
		s.reply(row.status, body)
		err := request(endpoint(s.url, "basic"))
		what := strings.TrimSpace(http.StatusText(row.status) + " " + row.error)
		wantClass(t, what, err, row.class, row.status)
		if err != nil && strings.Contains(err.Error(), canary) {
			t.Errorf("%s: the description is in the error", what)
		}
		if cause := errors.Unwrap(err); cause != nil && strings.Contains(cause.Error(), canary) {
			t.Errorf("%s: the description is in the cause of the error", what)
		}
		if last, _ := o.last(); last != (observation{"client_credentials", row.class, row.status}) {
			t.Errorf("%s: observed %+v", what, last)
		}
	}
	s.reply(200, `{"access_token":"a","pad":"`+strings.Repeat("p", MaxAnswer+100)+`"}`)
	wantClass(t, "a body over the limit", request(endpoint(s.url, "basic")), ClassAnswer, 200)

	// A body that goes on is not read to its end.
	var sent atomic.Int64
	s.mu.Lock()
	s.next = func(w http.ResponseWriter, r *http.Request) {
		piece := bytes.Repeat([]byte(" "), 64<<10)
		for r.Context().Err() == nil && sent.Load() < 256<<20 {
			n, err := w.Write(piece)
			sent.Add(int64(n))
			if err != nil {
				return
			}
		}
	}
	s.mu.Unlock()
	wantClass(t, "a body that goes on", request(endpoint(s.url, "basic")), ClassAnswer, 200)
	if n := sent.Load(); n > 32<<20 {
		t.Errorf("%d bytes of an endless body were taken", n)
	}

	// Nothing answers in time.
	release := make(chan struct{})
	s.mu.Lock()
	s.next = func(http.ResponseWriter, *http.Request) { <-release }
	s.mu.Unlock()
	t.Cleanup(func() { close(release) })
	slow := newClient(t, 200*time.Millisecond, o, nil)
	_, err := slow.ClientCredentials(ctx, endpoint(s.url, "basic"), nil)
	wantClass(t, "a timeout", err, ClassUnreachable, 0)

	// The answer starts and its body never ends.
	s.mu.Lock()
	s.next = func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"access_token":"a`)
		w.(http.Flusher).Flush()
		<-release
	}
	s.mu.Unlock()
	start := time.Now()
	_, err = slow.ClientCredentials(ctx, endpoint(s.url, "basic"), nil)
	wantClass(t, "a slow body", err, ClassUnreachable, 200)
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("a slow body ended after %v", took)
	}

	// Nothing listens.
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	free, err := testutil.ReservePort(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(free)
	wantClass(t, "a refused connection", request(endpoint("http://"+addr+"/token", "basic")), ClassUnreachable, 0)

	// A certificate nobody trusts.
	untrusted := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(untrusted.Close)
	wantClass(t, "an untrusted certificate", request(endpoint(untrusted.URL+"/token", "basic")), ClassUnreachable, 0)

	// The guard refuses: a connection that is not private never reaches loopback.
	before := len(s.requests())
	public := endpoint(s.url, "basic")
	public.Private = false
	wantClass(t, "a refusal of the guard", request(public), ClassEgress, 0)
	if len(s.requests()) != before {
		t.Error("the guarded request was sent")
	}
	if last, _ := o.last(); last != (observation{"client_credentials", ClassEgress, 0}) {
		t.Errorf("observed %+v", last)
	}
}

// T-1758 and T-1760, second half: the refresh sends the token and no scope, the exchange the code, the redirect
// address and the verifier, both with the client's authentication; a revocation sends the token and its hint.
// invalid_grant of a refresh and of an exchange is its own class; of a revocation only the status is read.
func TestConsentRequests(t *testing.T) {
	s := newStub(t)
	o := &observed{}
	c := newClient(t, 10*time.Second, o, nil)
	ctx := context.Background()
	refresh, code, verifier := secret.New("rt-"+strings.Repeat("r", 12)), "the-code", secret.New(strings.Repeat("v", 43))
	redirect := "https://broker.example.test/-/oauth/callback"
	last := func() received {
		t.Helper()
		got := s.requests()
		if len(got) == 0 {
			t.Fatal("no request was sent")
		}
		return got[len(got)-1]
	}
	for _, auth := range []string{"basic", "post"} {
		e := endpoint(s.url, auth)
		check := func(what string, form url.Values) {
			t.Helper()
			r := last()
			if auth == "post" {
				form.Set("client_id", e.ClientID)
				form.Set("client_secret", e.Secret.Reveal())
			}
			if r.method != http.MethodPost || r.form.Encode() != form.Encode() || (r.header.Get("Authorization") == "") != (auth == "post") ||
				r.header.Get("Accept-Encoding") != "identity" || r.header.Get("Content-Type") != "application/x-www-form-urlencoded" {
				t.Errorf("%s with %s: the members %v, want %v", what, auth, slices.Sorted(maps.Keys(r.form)), slices.Sorted(maps.Keys(form)))
			}
		}
		s.reply(200, `{"access_token":"a","refresh_token":"the-next"}`)
		got, err := c.Refresh(ctx, e, refresh)
		if err != nil || got.Refresh.Reveal() != "the-next" || got.Access.Reveal() != "a" {
			t.Errorf("a refresh: %v", err)
		}
		check("refresh", url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh.Reveal()}})
		if seen, _ := o.last(); seen != (observation{"refresh_token", "ok", 200}) {
			t.Errorf("observed %+v", seen)
		}
		s.reply(200, okBody)
		got, err = c.Exchange(ctx, e, code, redirect, verifier)
		if err != nil || !got.Refresh.IsZero() {
			t.Errorf("an exchange without a refresh token: %v", err)
		}
		check("exchange", url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirect}, "code_verifier": {verifier.Reveal()}})
		if seen, _ := o.last(); seen != (observation{"authorization_code", "ok", 200}) {
			t.Errorf("observed %+v", seen)
		}
		for _, hint := range []struct {
			refresh bool
			name    string
		}{{true, "refresh_token"}, {false, "access_token"}} {
			s.reply(200, "not json")
			if err := c.Revoke(ctx, e, s.url, refresh, hint.refresh); err != nil {
				t.Errorf("a revocation: %v", err)
			}
			check("revocation", url.Values{"token": {refresh.Reveal()}, "token_type_hint": {hint.name}})
			if seen, _ := o.last(); seen != (observation{"revocation", "ok", 200}) {
				t.Errorf("observed %+v", seen)
			}
		}
	}

	e := endpoint(s.url, "basic")
	for _, status := range []int{400, 401} {
		s.reply(status, `{"error":"invalid_grant"}`)
		_, err := c.Refresh(ctx, e, refresh)
		wantClass(t, "a refresh answered invalid_grant", err, ClassInvalidGrant, status)
		_, err = c.Exchange(ctx, e, code, redirect, verifier)
		wantClass(t, "an exchange answered invalid_grant", err, ClassInvalidGrant, status)
	}
	s.reply(403, `{"error":"invalid_grant"}`)
	_, err := c.Refresh(ctx, e, refresh)
	wantClass(t, "403 invalid_grant", err, ClassRefused, 403)
	s.reply(400, `{"error":"invalid_client"}`)
	_, err = c.Refresh(ctx, e, refresh)
	wantClass(t, "a refused client", err, ClassInvalidClient, 400)
	for status, class := range map[int]string{400: ClassRefused, 401: ClassInvalidClient, 403: ClassRefused, 201: ClassRefused, 302: ClassRefused, 429: ClassStatus, 500: ClassStatus, 503: ClassStatus} {
		s.reply(status, `{"error":"invalid_grant"}`)
		wantClass(t, "a revocation answered "+http.StatusText(status), c.Revoke(ctx, e, s.url, refresh, true), class, status)
	}
}

// T-1759, second half: the refresh token of an answer is read with the rules of a token; absent, there is none.
func TestParseAnswerRefresh(t *testing.T) {
	got, err := parseAnswer(200, []byte(`{"access_token":"a","refresh_token":"r"}`))
	if err != nil || got.Refresh.Reveal() != "r" {
		t.Errorf("with a refresh token: %v", err)
	}
	if got, err := parseAnswer(200, []byte(`{"access_token":"a"}`)); err != nil || !got.Refresh.IsZero() {
		t.Errorf("without one: %v", err)
	}
	for _, bad := range []string{`"a
b"`, `" r"`, `"` + strings.Repeat("r", 8193) + `"`} {
		_, err := parseAnswer(200, []byte(`{"access_token":"a","refresh_token":`+bad+`}`))
		wantClass(t, "a refresh token that cannot be kept", err, ClassAnswer, 200)
	}
}
