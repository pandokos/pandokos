package cells

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/topology"
)

const openaiPath = "/openai/v1/chat/completions"

// chat sends a chat completion with the key through the edge to host and returns the status and the body.
func chat(t *testing.T, p *Pair, host, key string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, p.Edge.URL+openaiPath, bytes.NewBufferString(
		`{"model":"`+topology.Models[0]+`","messages":[{"role":"user","content":"hello"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = host
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// api sends an administration call through the edge with the bearer value and returns the status and body.
func api(t *testing.T, p *Pair, host, method, path, bearer string, body any) (int, []byte) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, p.Edge.URL+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = host
	req.Header.Set("Authorization", "Bearer "+bearer)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

func secret(path string) string { return fixture.ReadTrim(path) }

// parseScript reads the script of T-1243 (test/topology/testdata/contract.script) as its own test does.
func parseScript(tb testing.TB, vars map[string]string) (segs []topology.Script, waits []time.Duration) {
	tb.Helper()
	b, err := os.ReadFile("../topology/testdata/contract.script")
	if err != nil {
		tb.Fatal(err)
	}
	waits = []time.Duration{0}
	var cur topology.Script
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		for k, v := range vars {
			line = strings.ReplaceAll(line, "{"+k+"}", v)
		}
		if strings.HasPrefix(line, "WAIT ") {
			d, err := time.ParseDuration(strings.TrimSpace(strings.TrimPrefix(line, "WAIT ")))
			if err != nil {
				tb.Fatal(err)
			}
			segs, cur = append(segs, cur), nil
			waits = append(waits, d)
			continue
		}
		f := strings.SplitN(line, " ", 4)
		c := topology.Call{Method: f[0], Path: f[1], Key: f[2]}
		if c.Key == "-" {
			c.Key = ""
		}
		if len(f) == 4 {
			var body any
			if err := json.Unmarshal([]byte(f[3]), &body); err != nil {
				tb.Fatal(err)
			}
			c.Body = body
		}
		cur = append(cur, c)
	}
	return append(segs, cur), waits
}

// webhook starts a destination of events and returns its URL and the bodies it received.
func webhook(tb testing.TB) (url string, received func() int) {
	tb.Helper()
	var mu sync.Mutex
	n := 0
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		mu.Lock()
		n++
		mu.Unlock()
		rw.WriteHeader(http.StatusNoContent)
	}))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		tb.Fatal(err)
	}
	srv.Listener = ln
	srv.Start()
	tb.Cleanup(srv.Close)
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	return "http://localhost:" + port + "/hook", func() int { mu.Lock(); defer mu.Unlock(); return n }
}

// jobEnv shortens the jobs of the worker and the lifetime of the principal cache, as T-1243 does.
var jobEnv = []string{"PANDOKOS_CACHE_PRINCIPAL_TTL=2s", "PANDOKOS_REPORTS_ROLLUP_INTERVAL=10s",
	"PANDOKOS_TENANT_DELETION_INTERVAL=10s", "PANDOKOS_TENANT_DELETION_GRACE_PERIOD=0s", "PANDOKOS_EVENTS_RETENTION_INTERVAL=10s"}

func toJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

// bundleFiles reads every file under dir.
func bundleFiles(tb testing.TB, dir string) [][]byte {
	tb.Helper()
	var out [][]byte
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		out = append(out, b)
		return err
	})
	if err != nil {
		tb.Fatal(err)
	}
	return out
}

// accept gives the shared provider the credentials of the tenants of both cells: each World's tenants set
// the provider's accepted credentials to their own, and the cells share one provider.
func (p *Pair) accept(ts ...*topology.Tenant) {
	var creds []string
	for _, t := range ts {
		creds = append(creds, t.Credential)
	}
	p.Provider.Accept(creds...)
}
