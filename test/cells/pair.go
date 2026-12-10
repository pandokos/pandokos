package cells

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/pandokos/pandokos/internal/tenant"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/topology"
)

// The host names of the test edge.
const (
	PoolHost = "pool.test"
	SiloHost = "silo.test"
)

// Pair is two cells of one platform: a pool that already serves and a silo that does not serve until
// StartSilo. Each has its own database, its own key-encryption key file and its own counter-store prefix;
// they share one fake provider. Edge routes by Host (PoolHost to the pool, SiloHost to the silo).
type Pair struct {
	Pool, Silo *topology.World
	Provider   *fakeprovider.Server
	// Edge is a test edge in the manner of section 5.3: it reads the Host header of a request, never a
	// credential, and forwards the inference paths to a gateway process of the cell and every other path to
	// its administration listener. SetRoute changes where a host goes, which is the cut-over of a move.
	Edge *httptest.Server

	tb     testing.TB
	mu     sync.Mutex
	routes map[string]*topology.World
	roots  map[*topology.World]*x509.CertPool // cells whose inference listener has TLS: the edge speaks https to them
}

// NewPair builds the binary once, makes the two worlds (migrated and initialised, nothing running), starts
// one process with every role in the pool and makes the pool's catalogue (the fake provider's models).
// The silo's catalogue is not made: a move brings the models its tenant can see, and a catalogue of the
// silo's own with the same names and other identifiers would conflict with them. The key-encryption key of
// each cell is a canary of the other's outputs.
func NewPair(tb testing.TB) *Pair {
	tb.Helper()
	provider := fakeprovider.New(tb)
	bin := instance.Build(tb)
	p := &Pair{tb: tb, Provider: provider, routes: map[string]*topology.World{}, roots: map[*topology.World]*x509.CertPool{}}
	p.Pool = topology.NewSharing(tb, bin, provider)
	p.Silo = topology.NewSharing(tb, bin, provider)
	p.Pool.Inst.Canaries.Add(fixture.ReadTrim(p.Silo.DB.KEKFile(tb)))
	p.Silo.Inst.Canaries.Add(fixture.ReadTrim(p.Pool.DB.KEKFile(tb)))
	p.routes[PoolHost], p.routes[SiloHost] = p.Pool, p.Silo
	p.Edge = httptest.NewServer(http.HandlerFunc(p.serveEdge))
	tb.Cleanup(p.Edge.Close)
	p.Pool.Start("gateway,admin,worker")
	p.Pool.Catalogue()
	return p
}

// ShareCatalogue gives the silo the pool's catalogue with its identifiers: the endpoint of the provider and
// the models. The cells of a pair share the identifiers of the platform's catalogue (a dependency of a bundle
// is inserted when it is absent and refused when the cell has the same name under another identifier), so a
// test that needs models at the silo before a move copies them instead of making them again.
func (p *Pair) ShareCatalogue() { p.tb.Helper(); p.shareCatalogue(true) }

// shareCatalogue copies the pool's default endpoint (the silo's own would call the provider on the internet)
// and, with models, the pool's models to the silo's database, by identifier.
func (p *Pair) shareCatalogue(models bool) {
	p.tb.Helper()
	docs := func(table string) []string {
		rows, err := p.Pool.DB.Super(p.tb).Query(context.Background(), `SELECT to_jsonb(x)::text FROM pandokos.`+table+` x`)
		if err != nil {
			p.tb.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var d string
			if err := rows.Scan(&d); err != nil {
				p.tb.Fatal(err)
			}
			out = append(out, d)
		}
		return out
	}
	for _, d := range docs("provider_endpoint") {
		p.Silo.DB.SuperExecReplica(p.tb, "share the endpoint", `INSERT INTO pandokos.provider_endpoint SELECT * FROM jsonb_populate_record(NULL::pandokos.provider_endpoint, $1::jsonb)
			ON CONFLICT (id) DO UPDATE SET base_url = EXCLUDED.base_url, private = EXCLUDED.private`, d)
	}
	if !models {
		return
	}
	for _, d := range docs("model") {
		p.Silo.DB.SuperExecReplica(p.tb, "share the models", `INSERT INTO pandokos.model SELECT * FROM jsonb_populate_record(NULL::pandokos.model, $1::jsonb) ON CONFLICT (id) DO NOTHING`, d)
	}
}

// StartSilo starts one process with every role in the silo, pinned to the tenant (a zero ID starts the silo
// unpinned) and named "silo", and returns it. The extra variables come after the pin. Pinned, the silo
// refuses every other tenant (section 5.1).
func (p *Pair) StartSilo(pinned tenant.ID, extra ...string) *instance.Process {
	p.tb.Helper()
	id := ""
	if !pinned.IsZero() {
		id = pinned.String()
	}
	return p.Silo.Start("gateway,admin,worker", append(topology.PinEnv(id, "silo"), extra...)...)
}

// SetRoute sends the requests for host to the cell w from now on.
func (p *Pair) SetRoute(host string, w *topology.World) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.routes[host] = w
}

// UseInferenceTLS tells the pair that the inference listener of the cell w has TLS with a certificate of the
// authority in roots: the edge speaks https to it from now on, and the processes of w started after this call
// are waited for with a client that does. The edge never presents a client certificate: a test that needs one
// connects to the process itself.
func (p *Pair) UseInferenceTLS(w *topology.World, roots *x509.CertPool) {
	p.mu.Lock()
	p.roots[w] = roots
	p.mu.Unlock()
	w.ProcessClient = topology.NewSchemeClient(&tls.Config{RootCAs: roots})
}

// Route returns the cell host goes to, nil when the edge does not know the host.
func (p *Pair) Route(host string) *topology.World {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.routes[host]
}

// Run sends the calls of the script through the edge to host and returns the transcript, as World.Run does
// to one installation.
func (p *Pair) Run(host string, s topology.Script, keys map[string]string) topology.Transcript {
	p.tb.Helper()
	return p.Pool.RunVia(p.Edge.URL, host, s, keys)
}

func isInference(path string) bool {
	return strings.HasPrefix(path, "/openai/") || strings.HasPrefix(path, "/anthropic/")
}

// serveEdge forwards a request to the listener of the cell its Host names: it never reads a credential. An
// unknown host, or a cell with no process of the needed role, is 502.
func (p *Pair) serveEdge(rw http.ResponseWriter, r *http.Request) {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	w := p.Route(host)
	if w == nil {
		http.Error(rw, "no route", http.StatusBadGateway)
		return
	}
	var addr string
	if isInference(r.URL.Path) {
		gws := w.Gateways()
		if len(gws) == 0 {
			http.Error(rw, "no gateway", http.StatusBadGateway)
			return
		}
		addr = gws[0].Inference
	} else {
		adm := w.TryAdmin()
		if adm == nil {
			http.Error(rw, "no administration listener", http.StatusBadGateway)
			return
		}
		addr = adm.Admin
	}
	target := &url.URL{Scheme: "http", Host: addr}
	p.mu.Lock()
	roots := p.roots[w]
	p.mu.Unlock()
	proxy := httputil.NewSingleHostReverseProxy(target)
	if roots != nil && isInference(r.URL.Path) {
		target.Scheme = "https"
		proxy.Transport = &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}}
	}
	proxy.FlushInterval = -1 // no buffering, as ADR 0079 asks of the load balancer
	// The proxy's transport reads r.Body in its write loop, and its last read (the check that nothing
	// follows Content-Length) can come after the cell's response headers. Without full duplex the server
	// closes r.Body when the proxy writes those headers; that read then fails, the transport closes the
	// upstream connection in the middle of the copy and the client's response is cut short (an
	// intermittent unexpected EOF on the streamed chat completion). Full duplex leaves r.Body to the
	// proxy. The edge is HTTP/1, where enabling it cannot fail.
	_ = http.NewResponseController(rw).EnableFullDuplex()
	proxy.ServeHTTP(rw, r)
}
