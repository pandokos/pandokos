package topology

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
)

// Result is what a call to a process came back with.
type Result struct {
	Status int
	Header http.Header
	Body   string
	Took   time.Duration
}

var httpClient = &http.Client{Timeout: 30 * time.Second}

// get sends a GET with an optional bearer and returns what came back; a transport error is an error.
func get(url, bearer string) (Result, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return Result{}, err
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	start := time.Now()
	resp, err := httpClient.Do(req)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return Result{Status: resp.StatusCode, Header: resp.Header, Body: string(b), Took: time.Since(start)}, nil
}

func mustGet(tb testing.TB, url, bearer string) Result {
	tb.Helper()
	r, err := get(url, bearer)
	if err != nil {
		tb.Fatalf("GET %s: %v", url, err)
	}
	return r
}

// do sends one chat completion with the tenant's key to the gateway process p.
func do(p *instance.Process, t *Tenant, model string) (Result, error) {
	body := `{"model":"` + model + `","messages":[{"role":"user","content":"call"}]}`
	req, err := http.NewRequest(http.MethodPost, p.Scheme+"://"+p.Inference+"/openai/v1/chat/completions", strings.NewReader(body))
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Authorization", "Bearer "+t.Key)
	req.Header.Set("Content-Type", "application/json")
	start := time.Now()
	resp, err := httpClient.Do(req)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return Result{Status: resp.StatusCode, Header: resp.Header, Body: string(b), Took: time.Since(start)}, nil
}

func mustDo(tb testing.TB, p *instance.Process, t *Tenant, model string) Result {
	tb.Helper()
	r, err := do(p, t, model)
	if err != nil {
		tb.Fatalf("a call to %s: %v", p.Inference, err)
	}
	return r
}

// stream opens a streamed completion and returns the open response.
func stream(tb testing.TB, p *instance.Process, key, model string) *http.Response {
	tb.Helper()
	body := `{"model":"` + model + `","stream":true,"stream_options":{"include_usage":true},"messages":[{"role":"user","content":"call"}]}`
	req, err := http.NewRequest(http.MethodPost, p.Scheme+"://"+p.Inference+"/openai/v1/chat/completions", strings.NewReader(body))
	if err != nil {
		tb.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		tb.Fatal(err)
	}
	return resp
}

func drain(resp *http.Response) {
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
}

// ready reports whether /readyz of the address answers 200.
func ready(p *instance.Process, addr string) bool {
	r, err := get(p.Scheme+"://"+addr+"/readyz", "")
	return err == nil && r.Status == http.StatusOK
}

// startUnready starts a process with the roles and waits for its listening lines only: for a process that is
// expected not to be ready yet.
func (w *World) startUnready(roles string, extra ...string) *instance.Process {
	w.tb.Helper()
	set := parseRoles(w.tb, roles)
	p := w.Inst.Bin.Serve(w.tb, w.env(set, append(CommonEnv(), extra...)), "--role", roles)
	testutil.Eventually(w.tb, 30*time.Second, "the listening lines of "+roles, func() bool {
		for _, l := range fixture.CompleteLines(p.Stdout.String(), "listening") {
			addr, _ := l["address"].(string)
			switch l["listener"] {
			case "inference":
				p.Inference = addr
			case "admin":
				p.Admin = addr
			case "health":
				p.Health = addr
			}
		}
		return (!set["gateway"] || p.Inference != "") && (!set["admin"] || p.Admin != "") && p.Health != ""
	})
	w.mu.Lock()
	w.procs = append(w.procs, &entry{roles: set, p: p})
	w.mu.Unlock()
	return p
}

// metrics returns the exposition of the process through its health listener with the token.
func metrics(tb testing.TB, p *instance.Process, token string) string {
	tb.Helper()
	r := mustGet(tb, p.Scheme+"://"+p.Health+"/metrics", token)
	if r.Status != http.StatusOK {
		tb.Fatalf("/metrics of %s: %d %s", p.Health, r.Status, r.Body)
	}
	return r.Body
}

// gauge returns the value of the sample whose name starts with prefix.
func gauge(text, prefix string) (float64, bool) {
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, prefix) {
			f := strings.Fields(line)
			var v float64
			if _, err := fmt.Sscan(f[len(f)-1], &v); err == nil {
				return v, true
			}
		}
	}
	return 0, false
}

// tokenFile writes a scrape token of 32 bytes or more and returns its path and value.
func tokenFile(tb testing.TB, name string) (path, token string) {
	tb.Helper()
	token = "topology-scrape-token-" + name + "-3f9a61c07be2d845"
	return testutil.WriteSecret(tb, "scrape-token-"+name, token), token
}

func tokenEnv(path string) string { return "PANDOKOS_LISTENERS_HEALTH_METRICS_TOKEN_FILE=" + path }
