package pseudonymization_test

// The export of the text of protected calls, from the write of the setting to the span at the collector, all
// through the binary.

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/protobuf/proto"

	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
)

// collector is an OTLP endpoint on this machine, reached by the name localhost, which the operator may list.
type collector struct {
	mu  sync.Mutex
	got []string // each request: the header, the path and the spans
	at  string
}

func newCollector(t *testing.T) *collector {
	t.Helper()
	c := &collector{}
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req coltracepb.ExportTraceServiceRequest
		if err := proto.Unmarshal(body, &req); err != nil {
			t.Error(err)
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		c.got = append(c.got, r.Header.Get("Authorization")+" "+r.URL.Path+" "+req.String())
	}))
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })
	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	c.at = "http://localhost:" + port
	return c
}

func (c *collector) requests() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.got...)
}

func (c *collector) holds(word string) bool {
	return strings.Contains(strings.Join(c.requests(), "\n"), word)
}

// overBinary sends a request to the administration API that the process serves.
func (g *gw) overBinary(t *testing.T, p *instance.Process, method, path string, body any) (int, string) {
	t.Helper()
	var in io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		in = strings.NewReader(string(b))
	}
	req, err := http.NewRequestWithContext(ctxFor(t), method, p.Scheme+"://"+p.Admin+"/v1/tenants/"+g.tid+"/pseudonymization"+path, in)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+g.owner)
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.Client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(out)
}

// T-2070, T-2072 and T-2073: the setting written by the API of the binary, a protected call, the span at the
// collector; the setting off, nothing; the headers sealed and never shown; a private host is reached only where
// the operator lists it, at the write and at the connection alike.
func TestExportProof(t *testing.T) {
	t.Parallel()
	c := newCollector(t)
	const list = "PANDOKOS_EVENTS_WEBHOOK_PRIVATE_HOSTS=localhost"
	g := newGateway(t, list)
	a := g.bound(t, withNames())
	g.ai.people("Zelmira Quantobelli")
	header := headerValue("proof")
	shown := func(where, text string) {
		t.Helper()
		if strings.Contains(text, header) {
			t.Errorf("%s shows the value of the header", where)
		}
	}
	write := func(body obj) {
		t.Helper()
		status, out := g.overBinary(t, g.proc, http.MethodPatch, "/settings", body)
		if status != http.StatusOK {
			t.Fatalf("PATCH settings: %d %s", status, out)
		}
		shown("the answer of a change", out)
	}
	call := func(word string) {
		t.Helper()
		g.served(t, "a call", g.call(t, a, chatPath, bodyFor(chatPath, word+" Zelmira Quantobelli", false), scopeHeader, "one"),
			"Zelmira Quantobelli")
	}
	arrives := func(word string) {
		t.Helper()
		testutil.Eventually(t, 45*time.Second, "the text at the collector", func() bool {
			call(word)
			time.Sleep(200 * time.Millisecond)
			return c.holds(word)
		})
	}

	// An inner address that the list does not name is refused at the write.
	for _, at := range []string{"https://127.0.0.1:4318", "https://10.0.0.1", "http://collector.example.com"} {
		if status, out := g.overBinary(t, g.proc, http.MethodPatch, "/settings", obj{"export_endpoint": at}); status != http.StatusBadRequest {
			t.Errorf("%s: %d %s", at, status, out)
		}
	}
	// Before anything is written a protected call exports nothing.
	call("beforeword")

	write(obj{"export_enabled": true, "export_endpoint": c.at, "export_headers": obj{"Authorization": header}})
	arrives("onword")
	for _, got := range c.requests() {
		if !strings.HasPrefix(got, header+" /v1/traces ") || !strings.Contains(got, "NAME_") ||
			strings.Contains(got, "Zelmira") || strings.Contains(got, "Quantobelli") {
			t.Fatalf("a request of the export: %s", strings.ReplaceAll(got, header, "(the header)"))
		}
	}
	if c.holds("beforeword") {
		t.Error("a call made before the export was on is exported")
	}

	// Off: the call is served and nothing of it goes; on again, to show that the collector still takes.
	write(obj{"export_enabled": false})
	call("offword")
	time.Sleep(time.Second)
	write(obj{"export_enabled": true})
	arrives("againword")
	if c.holds("offword") {
		t.Error("a call made while the export was off is exported")
	}

	// The headers: sealed in the database, in no answer, audit row or log.
	var stored, audit string
	super := g.d.Super(t)
	if err := super.QueryRow(ctxFor(t), `SELECT encode(export_headers, 'escape') FROM pandokos.pseudonymization_settings
		WHERE tenant_id = $1::uuid`, g.tid).Scan(&stored); err != nil || stored == "" || strings.Contains(stored, "collector-proof") {
		t.Errorf("the stored headers: %d bytes, %v", len(stored), err)
	}
	if err := super.QueryRow(ctxFor(t), `SELECT string_agg(to_jsonb(a)::text, ' ') FROM pandokos.audit_event a`).Scan(&audit); err != nil {
		t.Fatal(err)
	}
	shown("the audit log", audit)
	status, out := g.overBinary(t, g.proc, http.MethodGet, "/settings", nil)
	if status != http.StatusOK || !strings.Contains(out, `"export_headers_set":true`) {
		t.Errorf("GET settings: %d %s", status, out)
	}
	shown("the settings", out)
	shown("the log of the process", g.proc.Stdout.String()+g.proc.Stderr.String())

	// The same setting, read by a gateway whose operator lists no host: the connection is refused.
	g.proc.Stop(t)
	g.proc = g.start(t)
	before := len(c.requests())
	testutil.Eventually(t, 45*time.Second, "the line of a blocked export", func() bool {
		call("unlistedword")
		return strings.Contains(g.proc.Stdout.String()+g.proc.Stderr.String(), `"reason":"blocked_`)
	})
	if len(c.requests()) != before || c.holds("unlistedword") {
		t.Error("a gateway with no list reached a private address")
	}
	shown("the log of the second process", g.proc.Stdout.String()+g.proc.Stderr.String())
}
