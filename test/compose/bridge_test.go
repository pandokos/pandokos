//go:build compose

package compose

// The bridge reference of sprint 8.3 (T-1295): deploy/compose/bridge/{haproxy.cfg, hosts.map}. The contract of the
// files, which part D2 keeps: haproxy.cfg has a frontend named https that ends TLS (one bind with crt, one
// map_str lookup of the Host header in hosts.map with the backend named pool as its default) and a frontend named
// passthrough in TCP mode that routes by SNI without ending TLS; every backend has a server line of the form
// "server NAME HOST:PORT"; the server lines of the backends of https re-encrypt to the cell ("ssl verify required
// ca-file PATH ... sni ..."), and each backend of passthrough (the suffix -tls) names a port of the cell that is not
// the port of its twin (finding F-31 of the threat model review of December 2026); hosts.map has one "host
// backend" pair a line (the map of a bridge, comments with #). The HAProxy image is the one already pinned in
// deploy/compose/replicas/compose.haproxy.yaml: no second pin.

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
)

var (
	reHAProxyImage = regexp.MustCompile(`(?m)^\s*image:\s*(haproxy:\S+)\s*$`)
	reCrt          = regexp.MustCompile(`\bcrt\s+(\S+)`)
	reCAFile       = regexp.MustCompile(`\bca-file\s+(\S+)`)
	reMapPath      = regexp.MustCompile(`map_str\(([^)]+)\)`)
	reSection      = regexp.MustCompile(`^(global|defaults|resolvers|frontend|backend|crt-store)\b\s*(\S*)`)
	reServer       = regexp.MustCompile(`(?m)^(\s*server\s+\S+\s+)(\S+):(\d+)`)
	reBind         = regexp.MustCompile(`(?m)^(\s*bind\s+\S*?):(\d+)`)
)

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// bridgeServer is a server line of a backend of the reference.
type bridgeServer struct{ host, port, line string }

// bridgeBackends returns the server lines of each backend of cfg, and the names of the backends in their order.
func bridgeBackends(cfg string) (map[string][]bridgeServer, []string) {
	out := map[string][]bridgeServer{}
	var order []string
	current := ""
	for _, line := range strings.Split(cfg, "\n") {
		if s := reSection.FindStringSubmatch(line); s != nil {
			current = ""
			if s[1] == "backend" {
				current = s[2]
				order = append(order, current)
				out[current] = nil
			}
			continue
		}
		if current == "" {
			continue
		}
		if m := reServer.FindStringSubmatch(line); m != nil {
			out[current] = append(out[current], bridgeServer{host: m[2], port: m[3], line: line})
		}
	}
	return out, order
}

// bridgeStub is a server of the test that stands for a cell: it serves TLS with the certificate it holds (which
// the test can swap), asks for a client certificate without requiring one, and answers every request with the
// name of its backend and whether a client certificate came with the connection.
type bridgeStub struct {
	port string
	cert atomic.Pointer[tls.Certificate]
	hits atomic.Int64 // requests to /bridge-test, the path of the test's requests (not the checks')
}

func newBridgeStub(t *testing.T, name string, cert tls.Certificate) *bridgeStub {
	t.Helper()
	s := &bridgeStub{}
	s.cert.Store(&cert)
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bridge-test" {
			s.hits.Add(1)
		}
		client := "no"
		if r.TLS != nil && len(r.TLS.PeerCertificates) > 0 {
			client = "yes"
		}
		w.Header().Set("X-Test-Client-Certificate", client)
		_, _ = io.WriteString(w, name)
	})
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s.port = fmt.Sprint(l.Addr().(*net.TCPAddr).Port)
	tl := tls.NewListener(l, &tls.Config{
		MinVersion:     tls.VersionTLS12,
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return s.cert.Load(), nil },
		ClientAuth:     tls.RequestClientCert,
		// Every connection is a full handshake with the certificate held now: no session is resumed and no
		// connection is kept, so a swapped certificate is the one the next connection sees.
		SessionTicketsDisabled: true,
	})
	// The handshakes the edge refuses (a certificate of another authority) are expected: not logged.
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, ErrorLog: log.New(io.Discard, "", 0)}
	srv.SetKeepAlivesEnabled(false)
	go func() { _ = srv.Serve(tl) }()
	t.Cleanup(func() { _ = srv.Close() })
	return s
}

// TestBridgeEdgeConfig is T-1295: the pinned HAProxy accepts the reference (haproxy -c), and, run with its
// backends replaced by servers of the test that serve TLS, a host of the map goes to its backend and any other
// host, and a request without a host that matches, goes to the pool, in both halves: the https frontend
// re-encrypts to the cell and verifies its certificate with the cells' authority (a cell that presents a
// certificate of another authority is refused), and the passthrough frontend reaches the cell's own port with the
// caller's handshake, client certificate included.
func TestBridgeEdgeConfig(t *testing.T) {
	root := testutil.RepoRoot(t)
	bridge := filepath.Join(root, "deploy", "compose", "bridge")
	cfgBytes, err := os.ReadFile(filepath.Join(bridge, "haproxy.cfg"))
	if err != nil {
		t.Fatalf("the bridge reference has no haproxy.cfg: %v", err)
	}
	mapBytes, err := os.ReadFile(filepath.Join(bridge, "hosts.map"))
	if err != nil {
		t.Fatalf("the bridge reference has no hosts.map: %v", err)
	}
	compose, err := os.ReadFile(filepath.Join(root, "deploy", "compose", "replicas", "compose.haproxy.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	m := reHAProxyImage.FindSubmatch(compose)
	if m == nil {
		t.Fatal("deploy/compose/replicas/compose.haproxy.yaml names no haproxy image")
	}
	image := string(m[1])
	if _, errs, err := run(t, ".", "", 30*time.Second, "docker", "version"); err != nil {
		t.Fatalf("docker is required: %v %s", err, errs)
	}
	backends, order := bridgeBackends(string(cfgBytes))
	if _, ok := backends["pool"]; !ok {
		t.Fatal("haproxy.cfg has no backend named pool")
	}

	hosts := map[string]string{} // host -> backend, from the map
	for _, line := range strings.Split(string(mapBytes), "\n") {
		if f := strings.Fields(strings.SplitN(line, "#", 2)[0]); len(f) == 2 {
			hosts[f[0]] = f[1]
		}
	}
	if len(hosts) == 0 {
		t.Fatal("hosts.map maps no host")
	}

	// One test authority signs the edge's certificate, the cells' certificates (the names of the server lines,
	// which the edge verifies) and a caller's client certificate; another authority signs a cell certificate
	// that the edge must refuse.
	var dns []string
	for h := range hosts {
		dns = append(dns, h)
	}
	dns = append(dns, "other.llm.example.test", "llm.example.test")
	for _, servers := range backends {
		for _, s := range servers {
			dns = append(dns, s.host)
		}
	}
	ips := []net.IP{net.IPv4(127, 0, 0, 1)}
	ca, err := testcert.NewCA(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	certPEM, keyPEM, err := ca.Issue(dns, ips, now.Add(-time.Minute), now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	cellCert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	otherCA, err := testcert.NewCA(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	otherPEM, otherKeyPEM, err := otherCA.Issue(dns, ips, now.Add(-time.Minute), now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	otherCert, err := tls.X509KeyPair(otherPEM, otherKeyPEM)
	if err != nil {
		t.Fatal(err)
	}
	clientPEM, clientKeyPEM, err := ca.IssueClient(nil, []string{"workload.example.test"})
	if err != nil {
		t.Fatal(err)
	}
	clientCert, err := tls.X509KeyPair(clientPEM, clientKeyPEM)
	if err != nil {
		t.Fatal(err)
	}
	certs := t.TempDir()
	pemFile := filepath.Join(certs, "edge.pem")
	if err := os.WriteFile(pemFile, append(certPEM, keyPEM...), 0o644); err != nil { // #nosec G306 -- a key made for this test; the image runs as an unprivileged user that must read it
		t.Fatal(err)
	}
	caFile := filepath.Join(certs, "cells-ca.pem")
	if err := os.WriteFile(caFile, ca.CertPEM(), 0o644); err != nil { // #nosec G306 -- a certificate; the unprivileged user of the image reads it
		t.Fatal(err)
	}

	// The paths the configuration names, read from its lines and not from its comments.
	var code []string
	for _, line := range strings.Split(string(cfgBytes), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "#") {
			code = append(code, line)
		}
	}
	cfgCode := []byte(strings.Join(code, "\n"))
	mounts := func(cfgPath, mapPath string) []string {
		args := []string{"-v", cfgPath + ":/usr/local/etc/haproxy/haproxy.cfg:ro", "-v", mapPath + ":/usr/local/etc/haproxy/hosts.map:ro"}
		seen := map[string]bool{"/usr/local/etc/haproxy/haproxy.cfg": true, "/usr/local/etc/haproxy/hosts.map": true}
		mount := func(src, dst string) {
			if !seen[dst] {
				seen[dst] = true
				args = append(args, "-v", src+":"+dst+":ro")
			}
		}
		for _, c := range reCrt.FindAllSubmatch(cfgCode, -1) {
			mount(pemFile, string(c[1]))
		}
		for _, c := range reCAFile.FindAllSubmatch(cfgCode, -1) {
			mount(caFile, string(c[1]))
		}
		for _, mp := range reMapPath.FindAllSubmatch(cfgCode, -1) {
			mount(filepath.Join(bridge, "hosts.map"), string(mp[1]))
		}
		return args
	}

	t.Run("haproxy -c accepts the reference as it is", func(t *testing.T) {
		args := append([]string{"run", "--rm"}, mounts(filepath.Join(bridge, "haproxy.cfg"), filepath.Join(bridge, "hosts.map"))...)
		args = append(args, image, "haproxy", "-c", "-V", "-f", "/usr/local/etc/haproxy/haproxy.cfg")
		out, errs, err := run(t, ".", "", 2*time.Minute, "docker", args...)
		if err != nil || !strings.Contains(out+errs, "Configuration file is valid") {
			t.Fatalf("haproxy -c: %v\n%s\n%s", err, out, errs)
		}
		for _, frontend := range []string{"frontend https", "frontend passthrough"} {
			if !strings.Contains(string(cfgBytes), frontend) {
				t.Errorf("haproxy.cfg has no %q", frontend)
			}
		}
		if !strings.Contains(string(cfgBytes), "mode tcp") {
			t.Error("haproxy.cfg has no frontend in TCP mode: the passthrough does not end TLS")
		}
	})

	t.Run("the https backends re-encrypt, the passthrough backends have a port of their own", func(t *testing.T) {
		for _, name := range order {
			servers := backends[name]
			if len(servers) == 0 {
				t.Errorf("backend %s has no server line", name)
			}
			for _, s := range servers {
				fields := " " + strings.Join(strings.Fields(s.line), " ") + " "
				if base, passthrough := strings.CutSuffix(name, "-tls"); passthrough {
					if strings.Contains(fields, " ssl ") {
						t.Errorf("backend %s ends TLS at the edge (ssl): a passthrough backend sends the connection untouched", name)
					}
					for _, twin := range backends[base] {
						if twin.host == s.host && twin.port == s.port {
							t.Errorf("backend %s names %s:%s, the port of %s: the passthrough needs the cell's own port", name, s.host, s.port, base)
						}
					}
					continue
				}
				for _, want := range []string{" ssl ", " verify required ", " ca-file ", " sni ", " check-ssl "} {
					if !strings.Contains(fields, want) {
						t.Errorf("backend %s: the server line lacks %q: the hop to the cell must be TLS, verified\n%s", name, strings.TrimSpace(want), s.line)
					}
				}
			}
		}
		for _, backend := range hosts {
			if _, ok := backends[backend]; !ok {
				t.Errorf("hosts.map names %s, which is not a backend of haproxy.cfg", backend)
			}
			if _, ok := backends[backend+"-tls"]; !ok {
				t.Errorf("hosts.map names %s, which has no passthrough twin %s-tls", backend, backend)
			}
		}
	})

	t.Run("each half reaches its backend over TLS, the others go to the pool", func(t *testing.T) {
		// Each backend becomes a server of the test that serves TLS and says its name; the binds become free ports.
		stubs := map[string]*bridgeStub{}
		for _, name := range order {
			stubs[name] = newBridgeStub(t, name, cellCert)
		}
		ports := map[string]int{} // frontend -> port
		var out []string
		section, current := "", ""
		for _, line := range strings.Split(string(cfgBytes), "\n") {
			if s := reSection.FindStringSubmatch(line); s != nil {
				section, current = s[1], s[2]
			}
			switch section {
			case "backend":
				line = reServer.ReplaceAllString(line, "${1}127.0.0.1:"+stubs[current].port)
			case "frontend":
				line = reBind.ReplaceAllStringFunc(line, func(b string) string {
					p := freePort(t)
					ports[current] = p
					return reBind.FindStringSubmatch(b)[1] + ":" + fmt.Sprint(p)
				})
			}
			out = append(out, line)
		}
		if ports["https"] == 0 || ports["passthrough"] == 0 {
			t.Fatalf("haproxy.cfg has no bind in the frontends https and passthrough: %v", ports)
		}
		dir := t.TempDir()
		cfgFile := filepath.Join(dir, "haproxy.cfg")
		if err := os.WriteFile(cfgFile, []byte(strings.Join(out, "\n")), 0o644); err != nil { // #nosec G306 -- the unprivileged user of the image reads it
			t.Fatal(err)
		}
		name := "pandokos-bridge-" + fmt.Sprint(time.Now().UnixNano())
		args := append([]string{"run", "-d", "--rm", "--name", name, "--network", "host"}, mounts(cfgFile, filepath.Join(bridge, "hosts.map"))...)
		args = append(args, image, "haproxy", "-f", "/usr/local/etc/haproxy/haproxy.cfg")
		if out, errs, err := run(t, ".", "", 2*time.Minute, "docker", args...); err != nil {
			t.Fatalf("docker run haproxy: %v\n%s\n%s", err, out, errs)
		}
		t.Cleanup(func() {
			if t.Failed() {
				logs, errs, _ := run(t, ".", "", time.Minute, "docker", "logs", name)
				t.Logf("haproxy logs:\n%s%s", logs, errs)
			}
			_, _, _ = run(t, ".", "", time.Minute, "docker", "rm", "-f", name)
		})

		roots := x509.NewCertPool()
		roots.AppendCertsFromPEM(ca.CertPEM())
		// request sends one request to the given frontend for host, with a client certificate, and returns the
		// status, the body and whether the backend saw the client certificate.
		request := func(frontend, host string) (int, string, string, error) {
			cl := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
				DisableKeepAlives: true,
				TLSClientConfig:   &tls.Config{RootCAs: roots, ServerName: host, Certificates: []tls.Certificate{clientCert}, MinVersion: tls.VersionTLS12},
				DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
					return (&net.Dialer{}).DialContext(ctx, network, fmt.Sprintf("127.0.0.1:%d", ports[frontend]))
				}}}
			resp, err := cl.Get("https://" + host + "/bridge-test")
			if err != nil {
				return 0, "", "", err
			}
			defer resp.Body.Close()
			b, _ := io.ReadAll(resp.Body)
			return resp.StatusCode, string(b), resp.Header.Get("X-Test-Client-Certificate"), nil
		}
		get := func(frontend, host string) (string, string) {
			t.Helper()
			var body, client string
			testutil.Eventually(t, 30*time.Second, "an answer of the edge's "+frontend+" frontend for "+host, func() bool {
				status, b, c, err := request(frontend, host)
				body, client = b, c
				return err == nil && status == http.StatusOK
			})
			return body, client
		}
		check := func(host, backend string) {
			t.Helper()
			// https: the edge ends the caller's TLS and opens its own, verified, to the cell; the caller's client
			// certificate stays at the edge.
			if got, client := get("https", host); got != backend {
				t.Errorf("https: %s was answered by %q, want the backend %q", host, got, backend)
			} else if client != "no" {
				t.Errorf("https: the backend %s saw a client certificate (%q): the edge ends TLS, none can pass it", backend, client)
			}
			// passthrough: the caller's handshake is the cell's, on the port of the -tls backend.
			if got, client := get("passthrough", host); got != backend+"-tls" {
				t.Errorf("passthrough: %s was answered by %q, want the backend %q", host, got, backend+"-tls")
			} else if client != "yes" {
				t.Errorf("passthrough: the backend %s-tls saw no client certificate (%q): the handshake must reach the cell", backend, client)
			}
		}
		for host, backend := range hosts {
			check(host, backend)
		}
		for _, host := range []string{"llm.example.test", "other.llm.example.test"} {
			if _, listed := hosts[host]; !listed {
				check(host, "pool")
			}
		}

		// A cell whose certificate is from another authority is refused: no request reaches it.
		var host, backend string
		var listed []string
		for h := range hosts {
			listed = append(listed, h)
		}
		sort.Strings(listed)
		for _, h := range listed {
			if hosts[h] != "pool" {
				host, backend = h, hosts[h]
				break
			}
		}
		if backend == "" {
			host, backend = "llm.example.test", "pool"
		}
		stub := stubs[backend]
		stub.cert.Store(&otherCert)
		before := stub.hits.Load()
		for range 3 {
			status, body, _, err := request("https", host)
			if err == nil && status == http.StatusOK {
				t.Errorf("https: %s was answered by %q (200) while its cell presents a certificate of another authority", host, body)
			}
		}
		if got := stub.hits.Load(); got != before {
			t.Errorf("the backend %s served %d requests with a certificate of another authority, want none", backend, got-before)
		}
	})
}
