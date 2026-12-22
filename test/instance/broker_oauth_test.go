package instance_test

// The client-credentials grant on the composed binary (sprint 15.3): T-1801, T-1804 and the part of T-1805 that
// needs the process that writes the line "token request".

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/otlptest"
	"github.com/pandokos/pandokos/test/testutil"
)

const renewalFailed = "io.pandokos.connection.renewal_failed.v1"

// sink is a destination of events that keeps what it is sent.
type sink struct {
	srv *httptest.Server
	mu  sync.Mutex
	got []string
}

func newSink(t *testing.T) *sink {
	t.Helper()
	s := &sink{}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.got = append(s.got, fmt.Sprintf("%v %s", r.Header, body))
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *sink) url() string {
	_, port, _ := net.SplitHostPort(s.srv.Listener.Addr().String())
	return "http://localhost:" + port + "/events"
}

func (s *sink) received() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.got, "\n")
}

// clientCredentials creates a connection of the type to the external API and writes its client secret.
func (b *bench) clientCredentials(o organization, name, tokenURL string, private bool, baseURL string, scope string) {
	b.t.Helper()
	flags := []string{"--base-url", baseURL, "--scheme", "oauth2_client_credentials", "--token-url", tokenURL,
		"--client-id", b.idp.ClientID(), "--scope", scope, "--all-service-accounts"}
	if private {
		flags = append(flags, "--private")
	}
	b.connection(o, name, b.idp.ClientSecret(), flags...)
}

// status is the status of a connection as the administration shows it.
func (b *bench) status(o organization, name string) (status, class string) {
	b.t.Helper()
	var c struct {
		Status string `json:"status"`
		Grant  struct {
			Failure struct {
				Class string `json:"class"`
			} `json:"failure"`
		} `json:"grant"`
	}
	out := b.cli(o.admin, "connection", "get", "--tenant", o.tenant, "-o", "json", name)
	if err := json.Unmarshal([]byte(out), &c); err != nil {
		b.t.Fatalf("%v\n%s", err, out)
	}
	return c.Status, c.Grant.Failure.Class
}

// T-1801: a call arrives with the access token, a short lifetime is renewed unnoticed, a refused client is 502 with
// the status and an event that reaches a destination naming its type.
func TestBrokerClientCredentials(t *testing.T) {
	t.Parallel()
	b := newBench(t, "PANDOKOS_EVENTS_WEBHOOK_PRIVATE_HOSTS=localhost")
	o := b.organization("a")
	_, key := b.account(o, "adapter", "connection-user")
	hooks := newSink(t)
	b.cli(o.admin, "event-destination", "create", "--tenant", o.tenant, "--url", hooks.url(), "--event-type", renewalFailed, "renewals")

	b.clientCredentials(o, "crm", b.idp.LoopbackTokenURL(), true, b.api.srv.URL+"/api", "read")
	b.idp.SetExpiresIn(4) // renewed two seconds before it expires
	expect(t, "the first call", b.get("/-/connections/crm/a", key), 200, "")
	issued := b.idp.Issued()
	if len(issued) != 1 || b.api.last(t).Get("Authorization") != "Bearer "+issued[0] {
		t.Fatalf("the call did not arrive with the token: %d issued", len(issued))
	}
	b.inst.Canaries.Add(issued[0])
	testutil.Eventually(t, 15*time.Second, "a call with a renewed token", func() bool {
		a := b.get("/-/connections/crm/a", key)
		expect(t, "a call over a renewal", a, 200, "")
		return b.api.last(t).Get("Authorization") != "Bearer "+issued[0]
	})
	if status, _ := b.status(o, "crm"); status != "ready" {
		t.Errorf("after a renewal: status %q", status)
	}

	b.idp.SetTokenError(http.StatusUnauthorized, `{"error":"invalid_client"}`)
	b.clientCredentials(o, "billing", b.idp.LoopbackTokenURL(), true, b.api.srv.URL, "read")
	before := b.api.count()
	a := b.get("/-/connections/billing/a", key)
	expect(t, "a refused client", a, 502, "renewal_failed")
	if a.header.Get("Retry-After") == "" || b.api.count() != before {
		t.Errorf("Retry-After %q, the API was called: %v", a.header.Get("Retry-After"), b.api.count() != before)
	}
	if status, class := b.status(o, "billing"); status != "renewal_failing" || class != "invalid_client" {
		t.Errorf("status %q, class %q", status, class)
	}
	testutil.Eventually(t, 30*time.Second, "the event at the destination", func() bool {
		got := strings.ReplaceAll(hooks.received(), `": "`, `":"`) // the data is the database's JSON text
		return strings.Contains(got, renewalFailed) && strings.Contains(got, `"connection_name":"billing"`) && strings.Contains(got, `"reason":"invalid_client"`)
	})
	if got := b.cli(o.admin, "event", "export", "--tenant", o.tenant); !strings.Contains(got, renewalFailed) || !strings.Contains(got, "billing") {
		t.Errorf("the export of the tenant's events: %s", got)
	}
}

// T-1804 and T-1805: the client secret, the access tokens and a description of the provider through successes and
// every failure are in no answer, log line, span, metric, event or row; the line "token request" has its keys and
// nothing that names a connection, a client, a scope or an address.
func TestBrokerRenewalCanary(t *testing.T) {
	t.Parallel()
	collector := otlptest.New(t)
	b := newBench(t, "PANDOKOS_TELEMETRY_OTLP_ENDPOINT="+collector.URL().String(), "PANDOKOS_TELEMETRY_METRICS_OTLP=true",
		"PANDOKOS_TELEMETRY_METRICS_EXPORT_INTERVAL=5s", "PANDOKOS_TELEMETRY_OTLP_TIMEOUT=2s", "PANDOKOS_CREDENTIAL_BROKER_OAUTH_TOKEN_TIMEOUT=2s",
		"PANDOKOS_EVENTS_WEBHOOK_PRIVATE_HOSTS=localhost")
	o := b.organization("a")
	_, key := b.account(o, "adapter", "connection-user")
	hooks := newSink(t)
	b.cli(o.admin, "event-destination", "create", "--tenant", o.tenant, "--url", hooks.url(), "--event-type", renewalFailed, "renewals")

	token, described, scope, name := "canary-token-"+random(), "canary-described-"+random(), "zzscope-"+random(), "zzconn-"+random()
	b.inst.Canaries.Add(token)
	b.inst.Canaries.Add(described)
	b.inst.Canaries.Add(b.idp.ClientSecret())
	values := []string{b.idp.ClientSecret(), token, described}

	var returned []string
	record := func(what string, a answer, status int, code string) {
		t.Helper()
		expect(t, what, a, status, code)
		returned = append(returned, fmt.Sprint(a.header))
		if a.header.Get("X-Pandokos-Error") != "" {
			returned = append(returned, a.body)
		}
	}

	b.idp.SetTokenValue(token)
	b.clientCredentials(o, name, b.idp.LoopbackTokenURL(), true, b.api.srv.URL, scope)
	record("a success", b.get("/-/connections/"+name+"/x", key), 200, "")
	if b.api.last(t).Get("Authorization") != "Bearer "+token {
		t.Fatal("the external API did not get the token")
	}
	record("echoed in a header", b.get("/-/connections/"+name+"/echo", key), 200, "")
	record("401 of the API", b.get("/-/connections/"+name+"/unauthorized", key), 401, "")

	failing := func(what, connection string) {
		t.Helper()
		b.clientCredentials(o, connection, b.idp.LoopbackTokenURL(), true, b.api.srv.URL, scope)
		record(what, b.get("/-/connections/"+connection, key), 502, "renewal_failed")
		record(what+", again", b.get("/-/connections/"+connection, key), 502, "renewal_failed")
	}
	hostile := `{"error":"%s","error_description":"` + described + `","error_uri":"https://example.test/` + described + `"}`
	for i, f := range []struct {
		status int
		body   string
	}{
		{401, fmt.Sprintf(hostile, "invalid_client")}, {400, fmt.Sprintf(hostile, "invalid_scope")}, {503, fmt.Sprintf(hostile, "temporarily_unavailable")},
		{200, `{"access_token":7,"error_description":"` + described + `"}`},
	} {
		b.idp.SetTokenError(f.status, f.body)
		failing(fmt.Sprintf("an answer of %d", f.status), fmt.Sprintf("%s-%d", name, i))
	}
	b.idp.SetTokenError(0, "")
	nobody, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := nobody.Addr().String()
	_ = nobody.Close()
	release, err := testutil.ReservePort(address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	b.clientCredentials(o, name+"-gone", "https://"+address+"/token", true, b.api.srv.URL, scope)
	record("unreachable", b.get("/-/connections/"+name+"-gone", key), 502, "renewal_failed")
	// A host name: a loopback literal is refused when a connection that is not private is created.
	b.clientCredentials(o, name+"-egress", strings.Replace(b.idp.LoopbackTokenURL(), "127.0.0.1", "localhost", 1), false, "https://api.example.test", scope)
	record("egress", b.get("/-/connections/"+name+"-egress", key), 502, "renewal_failed")
	testutil.Eventually(t, 30*time.Second, "the events at the destination", func() bool { return strings.Contains(hooks.received(), renewalFailed) })
	// What the administration answers after all of it.
	for _, args := range [][]string{{"connection", "list"}, {"connection", "get", name}, {"connection", "get", name + "-0"}, {"audit", "export"}, {"event", "export"}} {
		returned = append(returned, b.cli(o.admin, append([]string{args[0], args[1], "--tenant", o.tenant}, args[2:]...)...))
	}

	if code := b.proc.Stop(t); code != 0 {
		t.Errorf("serve exited %d", code)
	}
	var spans, metrics strings.Builder
	for _, s := range collector.Spans() {
		fmt.Fprintln(&spans, s.String())
	}
	for _, m := range collector.Metrics() {
		fmt.Fprintln(&metrics, m.String())
	}
	if !strings.Contains(metrics.String(), "pandokos.broker.token.duration") {
		t.Error("no metric of a token request was exported")
	}
	log := b.proc.Stdout.String() + b.proc.Stderr.String()
	for place, text := range map[string]string{
		"what the caller was given": strings.Join(returned, "\n"), "the log": log, "the spans": spans.String(), "the metrics": metrics.String(),
		"the events": hooks.received(), "the tables": b.tables(),
	} {
		for i, v := range values {
			if strings.Contains(text, v) {
				t.Errorf("%s holds the canary %d", place, i)
			}
		}
	}

	lines := b.proc.Stdout.Find(t, "token request")
	if len(lines) == 0 {
		t.Fatal("no line of a token request")
	}
	keys := []string{"time", "level", "msg", "request_id", "trace_id", "grant", "outcome", "status", "duration_ms", "settled"}
	var outcomes []string
	for _, l := range lines {
		for k := range l {
			if !slices.Contains(keys, k) {
				t.Errorf("the line has the key %s", k)
			}
		}
		for _, k := range keys[3:] {
			if _, ok := l[k]; !ok && k != "trace_id" {
				t.Errorf("the line has no %s: %v", k, l)
			}
		}
		outcome, _ := l["outcome"].(string)
		outcomes = append(outcomes, outcome)
		if l["grant"] != "client_credentials" || (outcome == "ok") != (l["level"] == "INFO") {
			t.Errorf("the line %v", l)
		}
	}
	for _, class := range []string{"ok", "invalid_client", "refused", "status", "answer", "unreachable", "egress"} {
		if !slices.Contains(outcomes, class) {
			t.Errorf("no line with the outcome %s: %v", class, outcomes)
		}
	}
	telemetry := fmt.Sprint(lines, b.proc.Stdout.Find(t, "brokered call")) + spans.String() + metrics.String()
	for what, v := range map[string]string{"the connection": name, "the client": b.idp.ClientID(), "the scope": scope, "the tenant": o.tenant,
		"the host of an API": "api.example.test"} {
		if strings.Contains(telemetry, v) {
			t.Errorf("the telemetry names %s", what)
		}
	}
	for what, v := range map[string]string{"the client": b.idp.ClientID(), "the scope": scope} {
		if strings.Contains(log, v) {
			t.Errorf("the log names %s", what)
		}
	}
}
