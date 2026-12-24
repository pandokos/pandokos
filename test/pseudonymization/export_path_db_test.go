package pseudonymization_test

import (
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/protobuf/proto"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/testutil"
)

type textDestination struct {
	mu      sync.Mutex
	got     []string // each request: the header that was sealed, then its spans
	srv     *httptest.Server
	proxy   *httptest.Server
	rootsAt string
}

// newTextDestination is an OTLP endpoint that a gateway reaches as https://example.com, through a proxy of its own:
// the egress guard lets no tenant name a destination on this machine unless the operator lists its host.
func newTextDestination(t *testing.T) *textDestination {
	t.Helper()
	d := &textDestination{}
	d.srv = httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req coltracepb.ExportTraceServiceRequest
		if err := proto.Unmarshal(body, &req); err != nil {
			t.Error(err)
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		d.got = append(d.got, r.Header.Get("Authorization")+" "+r.URL.Path+" "+req.String())
	}))
	d.proxy = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || r.Host != "example.com:443" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		to, err := net.Dial("tcp", d.srv.Listener.Addr().String())
		if err != nil {
			t.Error(err)
			return
		}
		// The connection is taken before the answer: the server may otherwise read what the client sends after it.
		from, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		if _, err := io.WriteString(from, "HTTP/1.1 200 OK\r\n\r\n"); err != nil {
			t.Error(err)
			return
		}
		go func() { _, _ = io.Copy(to, from); _ = to.Close() }()
		go func() { _, _ = io.Copy(from, to); _ = from.Close() }()
	}))
	t.Cleanup(func() { d.proxy.Close(); d.srv.CloseClientConnections(); d.srv.Close() })
	d.rootsAt = filepath.Join(t.TempDir(), "roots.pem")
	if err := os.WriteFile(d.rootsAt, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: d.srv.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	return d
}

func (d *textDestination) requests() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.got...)
}

// TestExportPath is T-2070, T-2072 and T-2074 through a whole process: the setting read from the database, the
// sealed headers, the guard and the destination.
func TestExportPath(t *testing.T) {
	t.Parallel()
	d := newTextDestination(t)
	g := newGateway(t, "PANDOKOS_UPSTREAM_TLS_CA_FILE="+d.rootsAt, "PANDOKOS_UPSTREAM_PROXY_URL="+d.proxy.URL)
	a := g.bound(t, withNames())
	g.ai.people("Zelmira Quantobelli")
	own, err := tenant.ParseID(g.tid)
	if err != nil {
		t.Fatal(err)
	}
	admin := overRole(t, g.d)(store.RoleAdmin)
	set := func(endpoint string) {
		t.Helper()
		if _, err := admin.UpdateSettings(asPlatform(t), own, exportOn(endpoint, map[string]string{"Authorization": headerValue("own")}), nil); err != nil {
			t.Fatal(err)
		}
	}
	call := func(acc account, hdr ...string) {
		t.Helper()
		g.served(t, "a call", g.call(t, acc, chatPath, bodyFor(chatPath, "call Zelmira Quantobelli", false),
			append([]string{scopeHeader, "one"}, hdr...)...), "Zelmira Quantobelli")
	}

	set("https://example.com")
	// No policy: nothing is exported. The text is not the one looked for below.
	if r := g.call(t, g.account(t), chatPath, bodyFor(chatPath, "plain words", false)); r.status != http.StatusOK {
		t.Fatal(r.status)
	}
	call(a, "traceparent", "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01")
	testutil.Eventually(t, 30*time.Second, "the text at the destination", func() bool { return len(d.requests()) > 0 })
	got := d.requests()
	if len(got) != 1 || !strings.HasPrefix(got[0], headerValue("own")+" /v1/traces ") || !strings.Contains(got[0], "NAME_") ||
		strings.Contains(got[0], "Zelmira") || strings.Contains(got[0], "Quantobelli") {
		t.Fatalf("%d requests: %v", len(got), got)
	}

	// A destination inside: the guard refuses it, the call is served as before and the loss is said, with no text.
	set("https://127.0.0.1:9")
	testutil.Eventually(t, 30*time.Second, "the line of a lost text", func() bool {
		call(a)
		return strings.Contains(g.proc.Stdout.String()+g.proc.Stderr.String(), "export of the text of calls failed")
	})
	logs := g.proc.Stdout.String() + g.proc.Stderr.String()
	if strings.Contains(logs, "Zelmira") || strings.Contains(logs, "127.0.0.1:9") || !strings.Contains(logs, "blocked_") {
		t.Error("the line of a lost text")
	}
	if len(d.requests()) != 1 {
		t.Errorf("%d requests after the destination changed", len(d.requests()))
	}
}
