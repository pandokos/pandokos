//go:build compose

package compose

// The bridge reference of sprint 8.3 (T-1295): deploy/compose/bridge/{haproxy.cfg, hosts.map}. The contract of the
// files, which part D2 keeps: haproxy.cfg has a frontend named https that ends TLS (one bind with crt, one
// map_str lookup of the Host header in hosts.map with the backend named pool as its default) and a frontend named
// passthrough in TCP mode that routes by SNI without ending TLS; every backend has a server line of the form
// "server NAME HOST:PORT"; hosts.map has one "host backend" pair a line (the map of a bridge, comments with #).
// The HAProxy image is the one already pinned in deploy/compose/replicas/compose.haproxy.yaml: no second pin.

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
)

var (
	reHAProxyImage = regexp.MustCompile(`(?m)^\s*image:\s*(haproxy:\S+)\s*$`)
	reCrt          = regexp.MustCompile(`\bcrt\s+(\S+)`)
	reMapPath      = regexp.MustCompile(`map_str\(([^)]+)\)`)
	reBackend      = regexp.MustCompile(`(?m)^backend\s+(\S+)`)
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

// TestBridgeEdgeConfig is T-1295: the pinned HAProxy accepts the reference (haproxy -c), and, run with its
// backends replaced by servers of the test, a host of the map goes to its backend and any other host, and a
// request without a host that matches, goes to the pool.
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

	// The certificate of the TLS-terminating frontend: haproxy reads the certificate and its key from one file.
	hosts := map[string]string{} // host -> backend, from the map
	for _, line := range strings.Split(string(mapBytes), "\n") {
		if f := strings.Fields(strings.SplitN(line, "#", 2)[0]); len(f) == 2 {
			hosts[f[0]] = f[1]
		}
	}
	if len(hosts) == 0 {
		t.Fatal("hosts.map maps no host")
	}
	var dns []string
	for h := range hosts {
		dns = append(dns, h)
	}
	dns = append(dns, "other.llm.example.test", "llm.example.test")
	caFile, certFile, keyFile := testcert.Files(t, dns, []net.IP{net.IPv4(127, 0, 0, 1)})
	cert, _ := os.ReadFile(certFile)
	key, _ := os.ReadFile(keyFile)
	pemFile := filepath.Join(t.TempDir(), "edge.pem")
	if err := os.WriteFile(pemFile, append(cert, key...), 0o644); err != nil { // #nosec G306 -- a key made for this test; the image runs as an unprivileged user that must read it
		t.Fatal(err)
	}

	mounts := func(cfgPath, mapPath string) []string {
		args := []string{"-v", cfgPath + ":/usr/local/etc/haproxy/haproxy.cfg:ro", "-v", mapPath + ":/usr/local/etc/haproxy/hosts.map:ro"}
		for _, c := range reCrt.FindAllSubmatch(cfgBytes, -1) {
			args = append(args, "-v", pemFile+":"+string(c[1])+":ro")
		}
		for _, mp := range reMapPath.FindAllSubmatch(cfgBytes, -1) {
			if string(mp[1]) != "/usr/local/etc/haproxy/hosts.map" {
				args = append(args, "-v", filepath.Join(bridge, "hosts.map")+":"+string(mp[1])+":ro")
			}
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

	t.Run("a host of the map goes to its backend, the others to the pool", func(t *testing.T) {
		// Each backend becomes a server of the test that says its name; the binds become free ports.
		cfg := string(cfgBytes)
		backends := map[string]string{}
		for _, b := range reBackend.FindAllSubmatch(cfgBytes, -1) {
			name := string(b[1])
			mux := http.NewServeMux()
			mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, name) })
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
			go func() { _ = srv.Serve(l) }()
			t.Cleanup(func() { _ = srv.Close() })
			backends[name] = fmt.Sprint(l.Addr().(*net.TCPAddr).Port)
		}
		if backends["pool"] == "" {
			t.Fatal("haproxy.cfg has no backend named pool")
		}
		// A server line belongs to the backend section it follows.
		var out []string
		current := ""
		for _, line := range strings.Split(cfg, "\n") {
			if b := reBackend.FindStringSubmatch(line); b != nil {
				current = b[1]
			} else if strings.HasPrefix(line, "frontend") || strings.HasPrefix(line, "defaults") || strings.HasPrefix(line, "global") {
				current = ""
			}
			if current != "" {
				line = reServer.ReplaceAllString(line, "${1}127.0.0.1:"+backends[current])
			}
			out = append(out, line)
		}
		cfg = strings.Join(out, "\n")
		httpsPort := freePort(t)
		first := true
		cfg = reBind.ReplaceAllStringFunc(cfg, func(s string) string {
			p := reBind.FindStringSubmatch(s)
			port := httpsPort
			if !first {
				port = freePort(t)
			}
			first = false
			return p[1] + ":" + fmt.Sprint(port)
		})
		dir := t.TempDir()
		cfgFile := filepath.Join(dir, "haproxy.cfg")
		if err := os.WriteFile(cfgFile, []byte(cfg), 0o644); err != nil { // #nosec G306 -- the unprivileged user of the image reads it
			t.Fatal(err)
		}
		name := "pandokos-bridge-" + fmt.Sprint(time.Now().UnixNano())
		args := append([]string{"run", "-d", "--rm", "--name", name, "--network", "host"}, mounts(cfgFile, filepath.Join(bridge, "hosts.map"))...)
		args = append(args, image, "haproxy", "-f", "/usr/local/etc/haproxy/haproxy.cfg")
		if out, errs, err := run(t, ".", "", 2*time.Minute, "docker", args...); err != nil {
			t.Fatalf("docker run haproxy: %v\n%s\n%s", err, out, errs)
		}
		t.Cleanup(func() { _, _, _ = run(t, ".", "", time.Minute, "docker", "rm", "-f", name) })

		pem, _ := os.ReadFile(caFile)
		roots := x509.NewCertPool()
		roots.AppendCertsFromPEM(pem)
		get := func(host string) string {
			t.Helper()
			cl := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
				TLSClientConfig: &tls.Config{RootCAs: roots, ServerName: host},
				DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
					return (&net.Dialer{}).DialContext(ctx, network, fmt.Sprintf("127.0.0.1:%d", httpsPort))
				}}}
			var body string
			testutil.Eventually(t, 30*time.Second, "an answer of the edge for "+host, func() bool {
				resp, err := cl.Get("https://" + host + "/readyz")
				if err != nil {
					return false
				}
				defer resp.Body.Close()
				b, _ := io.ReadAll(resp.Body)
				body = string(b)
				return resp.StatusCode == http.StatusOK
			})
			return body
		}
		for host, backend := range hosts {
			if got := get(host); got != backend {
				t.Errorf("%s was answered by %q, want the backend %q of the map", host, got, backend)
			}
		}
		for _, host := range []string{"llm.example.test", "other.llm.example.test"} {
			if _, listed := hosts[host]; listed {
				continue
			}
			if got := get(host); got != "pool" {
				t.Errorf("%s (not in the map) was answered by %q, want the pool", host, got)
			}
		}
	})
}
