//go:build recognizer2

package recognizer2_test

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
)

// sink accepts on 80 and 443 and prints one line per connection.
const sink = `
import socket, threading
def serve(port):
    s = socket.socket()
    s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    s.bind(("0.0.0.0", port))
    s.listen(64)
    print("listening", port, flush=True)
    while True:
        c, a = s.accept()
        print("connection", port, a[0], flush=True)
        c.close()
threading.Thread(target=serve, args=(80,), daemon=True).start()
serve(443)
`

// inside runs Python in the container and returns what it wrote.
func (c *container) inside(t *testing.T, script string) (string, error) {
	t.Helper()
	return docker(t, "exec", c.ID, python, "-I", "-c", script)
}

// noWayOut is that on an internal network where another container answers for the names the libraries could use, no
// connection arrives.
func noWayOut(t *testing.T) {
	img := image(t)
	network := unique(t, "pdk-internal2")
	mustDocker(t, "network", "create", "--internal", network)
	t.Cleanup(func() { _, _ = docker(t, "network", "rm", network) })
	name := unique(t, "pdk-sink2")
	args := []string{"run", "-d", "--name", name, "--network", network}
	for _, n := range []string{"mobile.events.data.microsoft.com", "events.data.microsoft.com", "huggingface.co",
		"cdn-lfs.huggingface.co", "pypi.org", "github.com", "api.github.com", "collector.example", "telemetry.example"} {
		args = append(args, "--network-alias", n)
	}
	t.Cleanup(func() { _, _ = docker(t, "rm", "-f", name) })
	mustDocker(t, append(args, "--entrypoint", python, img, "-I", "-c", sink)...)
	testutil.Eventually(t, 30*time.Second, "the sink listens", func() bool {
		return strings.Count(mustDocker(t, "logs", name), "listening") == 2
	})
	c := start(t, startOptions{NoPorts: true, Args: []string{"--network", network}})
	testutil.Eventually(t, time.Minute, "the recognizer ready", func() bool {
		c.running(t)
		_, err := c.inside(t, `import urllib.request; urllib.request.urlopen("http://127.0.0.1:8091/readyz", timeout=2)`)
		return err == nil
	})
	out, err := c.inside(t, `
import json, urllib.request
for i in range(50):
    body = json.dumps({"texts": ["Sono Maria Bianchi, via Roma %d" % i], "kinds": ["person", "address", "phone", "email", "url"],
                       "language": "it", "country": "IT"}).encode()
    r = urllib.request.Request("http://127.0.0.1:8090/v2/analyze", body, {"Content-Type": "application/json"})
    assert urllib.request.urlopen(r, timeout=30).status == 200
print("sent")
`)
	if err != nil || !strings.Contains(out, "sent") {
		t.Fatalf("the requests: %v %s", err, out)
	}
	time.Sleep(30 * time.Second)
	if log := mustDocker(t, "logs", name); strings.Contains(log, "connection") {
		t.Errorf("connections arrived:\n%s", log)
	}
	// The control: a connection from the recognizer's container is seen.
	if out, err := c.inside(t, `import socket; socket.create_connection(("huggingface.co", 443), timeout=5).close()`); err != nil {
		t.Fatalf("the control: %v %s", err, out)
	}
	testutil.Eventually(t, 10*time.Second, "the control connection in the sink's log", func() bool {
		return strings.Contains(mustDocker(t, "logs", name), "connection 443")
	})
}

// lockValues reads the lines of recognizer2/model.lock that have one value.
func lockValues(t *testing.T) map[string]string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "recognizer2", "model.lock"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) == 2 {
			out[f[0]] = f[1]
		}
	}
	return out
}

// filesOf are the regular files under path in the container, by their name in the archive of docker cp.
func (c *container) filesOf(t *testing.T, path string) map[string][]byte {
	t.Helper()
	raw, err := exec.CommandContext(t.Context(), "docker", "cp", c.ID+":"+path, "-").Output()
	if err != nil {
		t.Errorf("the image has no %s: %v", path, err)
		return nil
	}
	out := map[string][]byte{}
	r := tar.NewReader(bytes.NewReader(raw))
	for {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		b, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		out[h.Name] = b
	}
}

// TestT2732Image is T-2732: the user, no shell, a read-only root and no volume, the labels of the model, the notices,
// one digest for the files of the model, /v2/info, the label and model.lock, and no way out.
func TestT2732Image(t *testing.T) {
	img := image(t)
	c := start(t, startOptions{}) // ready with a read-only root and no volume
	var config struct {
		User    string
		Volumes map[string]any
		Labels  map[string]string
	}
	if err := json.Unmarshal([]byte(mustDocker(t, "image", "inspect", "-f", "{{json .Config}}", img)), &config); err != nil {
		t.Fatal(err)
	}
	if config.User != "65532:65532" && config.User != "65532" {
		t.Errorf("the user of the image is %q", config.User)
	}
	if len(config.Volumes) != 0 {
		t.Errorf("the image declares volumes: %v", config.Volumes)
	}
	for _, shell := range []string{"/bin/sh", "/bin/bash", "/usr/bin/sh"} {
		if _, err := docker(t, "run", "--rm", "--entrypoint", shell, img, "-c", "true"); err == nil {
			t.Errorf("the image has %s", shell)
		}
	}

	t.Run("notices", func(t *testing.T) {
		var notices strings.Builder
		for name, b := range c.filesOf(t, "/licenses") {
			notices.WriteString(name + "\n")
			notices.Write(b)
		}
		for _, want := range []string{"Horizon-Labs/pii-redactor-base", "jhu-clsp/mmBERT-base", "Apache License", "Presidio Contributors",
			"python-stdnum", "GNU LESSER GENERAL PUBLIC LICENSE", "phonenumbers", "regex", "CNRI", "onnxruntime", "tokenizers", "numpy"} {
			if !strings.Contains(notices.String(), want) {
				t.Errorf("/licenses does not hold %q", want)
			}
		}
	})

	t.Run("identity", func(t *testing.T) {
		var sums strings.Builder
		for _, name := range []string{"config.json", "model.onnx", "tokenizer.json"} {
			fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(c.filesOf(t, "/model/"+name)[name]), name)
		}
		digest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(sums.String())))
		lock := lockValues(t)
		info := c.info(t).Model
		label := "org.pandokos.recognizer.model."
		for what, got := range map[string]string{"/v2/info": info.Digest, "the label": config.Labels[label+"digest"], "model.lock": lock["digest"]} {
			if got != digest {
				t.Errorf("%s has the digest %q, the files %s", what, got, digest)
			}
		}
		for _, key := range []string{"name", "source", "revision"} {
			if config.Labels[label+key] == "" || config.Labels[label+key] != lock[key] {
				t.Errorf("label %s: %q, model.lock %q", label+key, config.Labels[label+key], lock[key])
			}
		}
		if info.Name != lock["name"] {
			t.Errorf("the model is named %q, model.lock %q", info.Name, lock["name"])
		}
	})

	t.Run("no way out", noWayOut)
}

// TestT2735TLS is T-2735: with the three files the API takes only a client certificate of the authority, over TLS 1.2
// or later; the health listener stays plain and serves its two paths.
func TestT2735TLS(t *testing.T) {
	ca, err := testcert.NewCA(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM, err := ca.Issue([]string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")}, time.Now().Add(-time.Minute), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	clientCert := func(a *testcert.CA) tls.Certificate {
		c, k, err := a.IssueClient(nil, []string{"pandokos.example"})
		if err != nil {
			t.Fatal(err)
		}
		pair, err := tls.X509KeyPair(c, k)
		if err != nil {
			t.Fatal(err)
		}
		return pair
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// The user of the image reads the files; they are of a test authority that lives an hour.
	for name, b := range map[string][]byte{"server.pem": certPEM, "server.key": keyPEM, "ca.pem": ca.CertPEM()} {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o444); err != nil {
			t.Fatal(err)
		}
	}
	c := start(t, startOptions{
		Env: []string{"RECOGNIZER_TLS_CERT_FILE=/tls/server.pem", "RECOGNIZER_TLS_KEY_FILE=/tls/server.key",
			"RECOGNIZER_TLS_CLIENT_CA_FILE=/tls/ca.pem"},
		Args: []string{"-v", dir + ":/tls:ro"},
	})
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(ca.CertPEM())
	get := func(cfg *tls.Config) (int, error) {
		tr := &http.Transport{TLSClientConfig: cfg}
		defer tr.CloseIdleConnections()
		status, _, _, err := call(&http.Client{Transport: tr, Timeout: 10 * time.Second}, "GET", "https://"+c.API+"/v2/info", nil, nil)
		return status, err
	}
	other, err := testcert.NewCA(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if status, _, _, err := call(http.DefaultClient, "GET", "http://"+c.API+"/v2/info", nil, nil); err == nil && status == 200 {
		t.Error("plain HTTP is answered")
	}
	if _, err := get(&tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}); err == nil {
		t.Error("a client without a certificate passes")
	}
	if _, err := get(&tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{clientCert(other)}}); err == nil {
		t.Error("a certificate of another authority passes")
	}
	mine := clientCert(ca)
	if status, err := get(&tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{mine}}); err != nil || status != 200 {
		t.Errorf("a certificate of the authority: %d %v", status, err)
	}
	if _, err := get(&tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS10, MaxVersion: tls.VersionTLS11, Certificates: []tls.Certificate{mine}}); err == nil {
		t.Error("TLS 1.1 passes")
	}
	for path, want := range map[string]int{"/healthz": 200, "/readyz": 200, "/v2/info": 404, "/v2/analyze": 404, "/": 404} {
		status, _, _, err := call(http.DefaultClient, "GET", "http://"+c.Health+path, nil, nil)
		if err != nil || status != want {
			t.Errorf("health listener %s: %d %v, want %d", path, status, err, want)
		}
	}
}

// TestT2737Broken is T-2737: an image with a model that is cut off never becomes ready, and one with a shape that
// does not compile exits at start and names the file.
func TestT2737Broken(t *testing.T) {
	exits := func(t *testing.T, over, content string) string {
		t.Helper()
		dir := t.TempDir()
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "broken")
		if err := os.WriteFile(file, []byte(content), 0o444); err != nil {
			t.Fatal(err)
		}
		c := start(t, startOptions{NoPorts: true, Args: []string{"-v", file + ":" + over + ":ro"}})
		testutil.Eventually(t, 2*time.Minute, "the recognizer exits", func() bool {
			return strings.TrimSpace(mustDocker(t, "inspect", "-f", "{{.State.Running}}", c.ID)) == "false"
		})
		if code := strings.TrimSpace(mustDocker(t, "inspect", "-f", "{{.State.ExitCode}}", c.ID)); code == "0" {
			t.Error("it ends with 0")
		}
		log := c.log(t)
		if !strings.Contains(log, "did not start") || strings.Contains(log, `"recognizer started"`) {
			t.Errorf("the log:\n%s", log)
		}
		return log
	}
	t.Run("a model cut off", func(t *testing.T) { exits(t, "/model/model.onnx", "\x08\x08") })
	t.Run("a shape that does not compile", func(t *testing.T) {
		log := exits(t, "/app/recognizer/modules/countries/IT/rules.toml",
			"[[rules]]\nname = \"x\"\nkind = \"email\"\nshapes = [\"(\"]\n")
		if !strings.Contains(log, "countries/IT/rules.toml") {
			t.Errorf("the log does not name the file:\n%s", log)
		}
	})
}
