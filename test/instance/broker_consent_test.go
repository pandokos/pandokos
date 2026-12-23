package instance_test

// An application of an organization and the consent of a person on the composed binary (sprint 15.3, second half):
// T-1801 to T-1805.

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/otlptest"
	"github.com/pandokos/pandokos/test/testutil"
)

const publicOrigin = "https://broker.example.test"

// consentBench is a bench whose installation reaches the provider and the API through a proxy, as the addresses of
// an application are public and the fakes are on loopback.
type consentBench struct {
	*bench
	apiURL string
	extra  []string
	// proxied lists the requests the proxy received.
	proxied func() []*http.Request
}

// connects counts the tunnels the proxy was asked for towards the host of address.
func (b *consentBench) connects(address string) (n int) {
	b.t.Helper()
	u, err := url.Parse(address)
	if err != nil {
		b.t.Fatal(err)
	}
	for _, r := range b.proxied() {
		if r.Method == http.MethodConnect && r.Host == u.Host {
			n++
		}
	}
	return n
}

func newConsentBench(t *testing.T, extra ...string) *consentBench {
	t.Helper()
	proxy, proxied := testutil.ConnectProxy(t)
	b := newBench(t, extra...)
	cert, key, err := b.ca.Issue([]string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")}, time.Now().Add(-time.Minute), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	pair, err := tls.X509KeyPair(cert, key)
	if err != nil {
		t.Fatal(err)
	}
	tlsAPI := httptest.NewUnstartedServer(b.api.srv.Config.Handler)
	tlsAPI.TLS = &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}
	tlsAPI.StartTLS()
	t.Cleanup(tlsAPI.Close)
	ca, err := os.ReadFile(b.idp.CAFile())
	if err != nil {
		t.Fatal(err)
	}
	ca = append(ca, b.ca.CertPEM()...)
	// The proxy dials the name, so the addresses name "localhost".
	c := &consentBench{bench: b, proxied: proxied, apiURL: strings.Replace(tlsAPI.URL, "127.0.0.1", "localhost", 1)}
	c.extra = append([]string{"PANDOKOS_CREDENTIAL_BROKER_OAUTH_PUBLIC_ORIGIN=" + publicOrigin, "PANDOKOS_UPSTREAM_PROXY_URL=" + proxy.String(),
		"PANDOKOS_UPSTREAM_TLS_CA_FILE=" + writeFile(t, "upstream.pem", ca)}, extra...)
	b.idp.RegisterRedirectURI(publicOrigin + "/-/oauth/callback")
	b.proc.Stop(t)
	b.proc = b.serve(c.extra...)
	return c
}

// application registers an application of the organization at the fake provider.
func (b *consentBench) application(o organization, name, clientID, scope string) {
	b.t.Helper()
	b.cli(o.orgKey, "organization", "oauth-application", "set", "--base-url", b.apiURL, "--authorization-url", b.idp.AuthorizeURL(),
		"--token-url", b.idp.TokenURL(), "--revocation-url", b.idp.RevocationURL(), "--client-id", clientID, "--scope", scope,
		"--client-secret-file", writeFile(b.t, "client", []byte(b.idp.ClientSecret())), o.name, name)
}

func (b *consentBench) connect(o organization, name, application string) {
	b.t.Helper()
	b.connection(o, name, "", "--scheme", "oauth2_authorization_code", "--application", application, "--all-service-accounts")
}

// start starts a consent and returns the address the person is sent to.
func (b *consentBench) start(o organization, name string, flags ...string) string {
	b.t.Helper()
	out := b.cli(o.admin, append(append([]string{"connection", "consent", "--tenant", o.tenant, "-o", "json"}, flags...), name)...)
	var s struct {
		AuthorizationURL string `json:"authorization_url"`
	}
	if err := json.Unmarshal([]byte(out), &s); err != nil || s.AuthorizationURL == "" {
		b.t.Fatalf("%v\n%s", err, out)
	}
	return s.AuthorizationURL
}

// signIn plays the person at the provider and returns the path and query of the return.
func (b *consentBench) signIn(address string) string {
	b.t.Helper()
	b.idp.SignInAs("person")
	ca, err := os.ReadFile(b.idp.CAFile())
	if err != nil {
		b.t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(ca)
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}
	defer tr.CloseIdleConnections()
	c := &http.Client{Transport: tr, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := c.Get(address)
	if err != nil {
		b.t.Fatal(err)
	}
	defer r.Body.Close()
	_, _ = io.Copy(io.Discard, r.Body)
	u, err := url.Parse(r.Header.Get("Location"))
	if err != nil || !strings.HasPrefix(u.String(), publicOrigin+"/-/oauth/callback?") {
		b.t.Fatalf("the provider answered %d %q, %v", r.StatusCode, r.Header.Get("Location"), err)
	}
	return u.RequestURI()
}

func (b *consentBench) consent(o organization, name string) {
	b.t.Helper()
	a := b.get(b.signIn(b.start(o, name)), "")
	if a.status != 200 || !strings.Contains(a.body, `"connected"`) {
		b.t.Fatalf("the return: %d %s", a.status, a.body)
	}
}

// T-1801, second half: an application, a connection naming it, the consent through the real listeners; a grant
// revoked at the provider is 409 consent_required; a consent revoked here reaches the provider's revocation address.
func TestBrokerConsent(t *testing.T) {
	t.Parallel()
	b := newConsentBench(t)
	o := b.organization("a")
	_, key := b.account(o, "adapter", "connection-user")
	b.application(o, "crm-app", b.idp.ClientID(), "read")
	b.connect(o, "crm", "crm-app")
	expect(t, "before a consent", b.get("/-/connections/crm/a", key), 409, "consent_required")
	b.consent(o, "crm")
	expect(t, "after the consent", b.get("/-/connections/crm/a", key), 200, "")
	issued := b.idp.Issued()
	if len(issued) == 0 || b.api.last(t).Get("Authorization") != "Bearer "+issued[len(issued)-1] {
		t.Fatal("the call did not arrive with the token")
	}
	// The addresses of an application are public ones: the call to its base address and the token request are
	// tunnelled through the proxy of the installation.
	if b.connects(b.apiURL) == 0 || b.connects(b.idp.TokenURL()) == 0 {
		t.Error("the base address or the token address of the application was not reached through the proxy")
	}
	b.cli(o.admin, "connection", "revoke-consent", "--tenant", o.tenant, "crm")
	testutil.Eventually(t, 30*time.Second, "the revocation at the provider", func() bool { return len(b.idp.RevokeRequests()) == 1 })
	expect(t, "after the revocation", b.get("/-/connections/crm/a", key), 409, "consent_required")

	b.idp.SetExpiresIn(4)
	b.consent(o, "crm")
	b.idp.RevokeGrants()
	testutil.Eventually(t, 15*time.Second, "409 consent_required", func() bool {
		a := b.get("/-/connections/crm/a", key)
		return a.status == 409 && a.header.Get("X-Pandokos-Error") == "consent_required"
	})
}

// T-1802: two instances on one database, concurrent calls, a provider that replaces refresh tokens: one request per
// lifetime, no invalid_grant, and a queued revocation is sent once.
func TestBrokerTwoInstancesOneRefresh(t *testing.T) {
	t.Parallel()
	b := newConsentBench(t)
	o := b.organization("a")
	_, key := b.account(o, "adapter", "connection-user")
	b.application(o, "crm-app", b.idp.ClientID(), "read")
	b.connect(o, "crm", "crm-app")
	b.idp.SetRotateRefresh(true)
	b.idp.SetExpiresIn(8)
	b.consent(o, "crm")
	second := b.serve(b.extra...)
	requests := len(b.idp.TokenForms())
	start := time.Now()
	for time.Since(start) < 20*time.Second {
		var wg sync.WaitGroup
		for _, p := range []string{"first", "second"} {
			wg.Go(func() {
				proc := b.proc
				if p == "second" {
					proc = second
				}
				expect(t, "a call of the "+p+" instance", b.call(proc.Client, proc, http.MethodGet, "/-/connections/crm/a", key, ""), 200, "")
			})
		}
		wg.Wait()
		time.Sleep(200 * time.Millisecond)
	}
	// A token of eight seconds is renewed once it is half used: at most one request per half lifetime.
	if n := len(b.idp.TokenForms()) - requests; n < 1 || n > 6 {
		t.Errorf("%d token requests in twenty seconds", n)
	}
	for _, p := range []string{b.proc.Stdout.String() + b.proc.Stderr.String(), second.Stdout.String() + second.Stderr.String()} {
		if strings.Contains(p, `"outcome":"invalid_grant"`) {
			t.Error("a replaced refresh token was sent again")
		}
	}
	b.cli(o.admin, "connection", "revoke-consent", "--tenant", o.tenant, "crm")
	testutil.Eventually(t, 30*time.Second, "the revocation", func() bool { return len(b.idp.RevokeRequests()) > 0 })
	time.Sleep(3 * time.Second)
	if n := len(b.idp.RevokeRequests()); n != 1 {
		t.Errorf("the revocation was sent %d times", n)
	}
}

// T-1803: with call.enabled false the return is the gateway's 404 and no sender runs; with the origin empty the
// start is refused; a process without the gateway role serves no return and sends nothing.
func TestBrokerConsentSwitches(t *testing.T) {
	t.Parallel()
	b := newConsentBench(t)
	o := b.organization("a")
	b.application(o, "crm-app", b.idp.ClientID(), "read")
	b.connect(o, "crm", "crm-app")
	b.consent(o, "crm")
	restart := func(extra []string, args ...string) {
		b.proc.Stop(t)
		b.proc = b.inst.Bin.Serve(t, append(append(slices.Clone(b.inst.Env), b.extra...), extra...), args...)
		b.proc.Scheme, b.proc.Client, b.proc.CAFile = "https", b.client(), b.caFile
		b.proc.Ready(t)
	}
	silent := func(what string) {
		t.Helper()
		time.Sleep(5 * time.Second)
		if n := len(b.idp.RevokeRequests()); n != 0 {
			t.Errorf("%s: %d revocations were sent", what, n)
		}
	}
	restart([]string{"PANDOKOS_CREDENTIAL_BROKER_CALL_ENABLED=false"})
	b.cli(o.admin, "connection", "revoke-consent", "--tenant", o.tenant, "crm")
	if a := b.get("/-/oauth/callback?state=x&code=y", ""); a.status != 404 {
		t.Errorf("call.enabled false: the return is %d", a.status)
	}
	silent("call.enabled false")
	restart(nil, "--role", "admin")
	silent("the admin role alone")
	restart([]string{"PANDOKOS_CREDENTIAL_BROKER_OAUTH_PUBLIC_ORIGIN="})
	code, out, errs := b.proc.CLI(t, o.admin, "connection", "consent", "--tenant", o.tenant, "crm")
	if code == 0 || !strings.Contains(out+errs, "invalid_state") {
		t.Errorf("without an origin: exit %d %s%s", code, out, errs)
	}
}

// T-1804 and T-1805, second half: the application's secret, the refresh tokens before and after a replacement and
// when revoked, the code, the state and a hostile description are in no answer (but the state in the start's
// address), log line, span, metric or row; the telemetry names no connection, application, client, scope or return
// address.
func TestBrokerConsentCanary(t *testing.T) {
	t.Parallel()
	collector := otlptest.New(t)
	b := newConsentBench(t, "PANDOKOS_TELEMETRY_OTLP_ENDPOINT="+collector.URL().String(), "PANDOKOS_TELEMETRY_METRICS_OTLP=true",
		"PANDOKOS_TELEMETRY_METRICS_EXPORT_INTERVAL=5s", "PANDOKOS_TELEMETRY_OTLP_TIMEOUT=2s")
	o := b.organization("a")
	_, key := b.account(o, "adapter", "connection-user")
	described, scope, name, app := "canary-described-"+random(), "zzscope-"+random(), "zzconn-"+random(), "zzapp-"+random()
	back := "https://zzreturn.example.test/done-" + random()
	b.application(o, app, b.idp.ClientID(), scope)
	b.connect(o, name, app)
	b.idp.SetRotateRefresh(true)
	b.idp.SetExpiresIn(4)

	var returned []string
	record := func(a answer) answer {
		returned = append(returned, fmt.Sprint(a.header), a.body)
		return a
	}
	address := b.start(o, name, "--return-url", back)
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	state := u.Query().Get("state")
	path := b.signIn(address)
	callback, err := url.Parse(path)
	if err != nil {
		t.Fatal(err)
	}
	code := callback.Query().Get("code")
	record(b.get(path, ""))
	record(b.get(path, "")) // the state a second time
	record(b.get("/-/connections/"+name+"/x", key))
	testutil.Eventually(t, 15*time.Second, "a second refresh token", func() bool {
		record(b.get("/-/connections/"+name+"/x", key))
		return len(b.idp.IssuedRefresh()) > 1
	})
	b.idp.SetTokenError(http.StatusBadRequest, `{"error":"invalid_grant","error_description":"`+described+`"}`)
	testutil.Eventually(t, 15*time.Second, "a refused renewal", func() bool {
		return record(b.get("/-/connections/"+name+"/x", key)).status == 409
	})
	b.idp.SetTokenError(0, "")
	again := b.signIn(b.start(o, name))
	second, err := url.Parse(again)
	if err != nil {
		t.Fatal(err)
	}
	record(b.get(again, ""))
	b.cli(o.admin, "connection", "revoke-consent", "--tenant", o.tenant, name)
	testutil.Eventually(t, 30*time.Second, "the revocation", func() bool { return len(b.idp.RevokeRequests()) > 0 })
	for _, args := range [][]string{{"connection", "get", "--tenant", o.tenant, name}, {"connection", "applications", "--tenant", o.tenant},
		{"audit", "export", "--tenant", o.tenant}, {"event", "export", "--tenant", o.tenant}} {
		returned = append(returned, b.cli(o.admin, args...))
	}
	returned = append(returned, b.cli(o.orgKey, "organization", "oauth-application", "get", o.name, app))

	values := []string{b.idp.ClientSecret(), described, code, state, second.Query().Get("code"), second.Query().Get("state")}
	for _, f := range b.idp.TokenForms() {
		if v := f.Get("code_verifier"); v != "" {
			values = append(values, v)
		}
	}
	values = append(append(values, b.idp.IssuedRefresh()...), b.idp.Issued()...)
	for _, v := range values {
		if v == "" {
			t.Fatal("an empty canary")
		}
		b.inst.Canaries.Add(v)
	}
	if status := b.proc.Stop(t); status != 0 {
		t.Errorf("serve exited %d", status)
	}
	var spans, metrics strings.Builder
	for _, s := range collector.Spans() {
		fmt.Fprintln(&spans, s.String())
	}
	for _, m := range collector.Metrics() {
		fmt.Fprintln(&metrics, m.String())
	}
	log := b.proc.Stdout.String() + b.proc.Stderr.String()
	for place, text := range map[string]string{"an answer": strings.Join(returned, "\n"), "the log": log, "the spans": spans.String(),
		"the metrics": metrics.String(), "the tables": b.tables()} {
		for i, v := range values {
			if strings.Contains(text, v) {
				t.Errorf("%s holds the canary %d", place, i)
			}
		}
	}
	telemetry := log + spans.String() + metrics.String()
	for what, v := range map[string]string{"the connection": name, "the application": app, "the client": b.idp.ClientID(), "the scope": scope,
		"the return address": "zzreturn"} {
		if strings.Contains(telemetry, v) {
			t.Errorf("the telemetry names %s", what)
		}
	}
	grants := map[string]bool{}
	for line := range strings.SplitSeq(log, "\n") {
		var fields map[string]any
		if json.Unmarshal([]byte(line), &fields) != nil || fields["msg"] != "token request" {
			continue
		}
		grant, _ := fields["grant"].(string)
		grants[grant] = true
		want := []string{"duration_ms", "grant", "level", "msg", "outcome", "request_id", "settled", "status", "time"}
		if grant == "refresh_token" {
			want = append(want, "rotated")
		}
		if grant != "revocation" { // sent by no request, so by no trace
			want = append(want, "trace_id")
		}
		slices.Sort(want)
		if got := slices.Sorted(maps.Keys(fields)); !slices.Equal(got, want) {
			t.Errorf("a token request line of grant %q has the keys %v, want %v", grant, got, want)
		}
	}
	for _, grant := range []string{"authorization_code", "refresh_token", "revocation"} {
		if !grants[grant] {
			t.Errorf("no line of a %s request", grant)
		}
	}
	if !strings.Contains(metrics.String(), "pandokos.broker.consents") {
		t.Error("no metric of a consent was exported")
	}
}
