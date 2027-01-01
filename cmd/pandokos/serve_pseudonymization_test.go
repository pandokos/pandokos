package main

import (
	"crypto/rand"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
)

const probedModel = "rizzo-pii-0.3b-it-q8"

var (
	probedDigest = "sha256:" + strings.Repeat("ab", 32)
	otherDigest  = "sha256:" + strings.Repeat("cd", 32)
)

// probedRecognizer answers /v2/info and nothing else: not ready until it is brought up.
type probedRecognizer struct {
	*httptest.Server
	mu               sync.Mutex
	up               bool
	contract, digest string
	paths            []string
}

func newProbedRecognizer(t *testing.T, up bool, contract string) *probedRecognizer {
	t.Helper()
	p := &probedRecognizer{up: up, contract: contract, digest: probedDigest}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.paths = append(p.paths, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path != "/v2/info":
			w.WriteHeader(http.StatusNotFound)
		case !p.up:
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, `{"error":{"code":"not_ready","message":"starting"}}`)
		default:
			_, _ = io.WriteString(w, `{"contract":"`+p.contract+`","engine":{"name":"pandokos-recognizer","version":"1.0.0"},`+
				`"digest":"`+p.digest+`","model":{"name":"`+probedModel+`","digest":"`+probedDigest+`"},`+
				`"languages":{"it":{"roles":true,"similar":true}},"countries":["IT"],`+
				`"kinds":{"person":{"level":"measured","measured":["it-IT"]},"tax_code":{"level":"declared","countries":["IT"]}},`+
				`"limits":{"max_body_bytes":1048576,"max_texts":256,"max_text_chars":20000,"max_total_chars":60000,"max_candidates":1000}}`)
		}
	}))
	t.Cleanup(p.Close)
	return p
}

func (p *probedRecognizer) bringUp() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.up = true
}

// replace is the recognizer after another one took its place at the same address.
func (p *probedRecognizer) replace(digest string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.digest = digest
}

func (p *probedRecognizer) requests() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.paths)
}

// recognizerServe starts serve with a metrics endpoint and the extra environment; it returns the process, the
// health address and the reader of the metrics text.
func recognizerServe(t *testing.T, roles string, extra ...string) (*roleProc, string, func() string) {
	t.Helper()
	return metricsServe(t, dbtest.NewMigrated(t), roles, extra...)
}

// metricsServe is recognizerServe on a database of the caller.
func metricsServe(t *testing.T, d *dbtest.Database, roles string, extra ...string) (*roleProc, string, func() string) {
	t.Helper()
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	bearer := hex.EncodeToString(b)
	env := append(roleEnv(t, d, nil),
		"PANDOKOS_TELEMETRY_METRICS_PROMETHEUS=true",
		"PANDOKOS_LISTENERS_HEALTH_METRICS_TOKEN_FILE="+testutil.WriteSecret(t, "scrape", bearer))
	p := serveRole(t, append(env, extra...), roles)
	health := p.listening(t, "health")["health"]
	metrics := func() string {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+health+"/metrics", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+bearer)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("/metrics: %d %v", resp.StatusCode, err)
		}
		return string(out)
	}
	return p, health, metrics
}

// upMetric is the value of M90 in the metrics text, or "" when it is not there.
func upMetric(text string) string {
	for _, l := range strings.Split(text, "\n") {
		if rest, ok := strings.CutPrefix(l, "pandokos_recognizer_up"); ok && rest != "" && (rest[0] == ' ' || rest[0] == '{') {
			return rest[strings.LastIndex(rest, " ")+1:]
		}
	}
	return ""
}

func probeGoroutines() int {
	buf := make([]byte, 8<<20)
	n := runtime.Stack(buf, true)
	count := 0
	for _, g := range strings.Split(string(buf[:n]), "\n\n") {
		if strings.Contains(g, "cmd/pandokos/serve_pseudonymization.go") {
			count++
		}
	}
	return count
}

var recognizerLines = []string{"recognizer available", "recognizer unavailable", "recognizer changed", "recognizer request failed"}

func ready(t *testing.T, health string) (int, string) {
	t.Helper()
	resp, err := http.Get("http://" + health + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

// TestRecognizerAbsent is T-1883: without an address nothing of the recognizer exists: no goroutine of a probe,
// no instrument, no line, no name list loaded, the readiness unchanged. The control shows that each of these is
// seen when there is one.
func TestRecognizerAbsent(t *testing.T) {
	t.Run("without an address", func(t *testing.T) {
		p, health, metrics := recognizerServe(t, "gateway,admin,worker")
		testutil.Eventually(t, 30*time.Second, "ready", func() bool { code, _ := ready(t, health); return code == 200 })
		time.Sleep(time.Second)
		if n := probeGoroutines(); n != 0 {
			t.Errorf("%d goroutines of the probe", n)
		}
		if strings.Contains(metrics(), "pandokos_recognizer") {
			t.Error("the metrics text has an instrument of the recognizer")
		}
		for _, line := range recognizerLines {
			if n := len(p.logs.Find(t, line)); n != 0 {
				t.Errorf("%d lines %q", n, line)
			}
		}
		if names.Loaded() {
			t.Error("the name lists were loaded")
		}
		if _, body := ready(t, health); strings.Contains(body, "recognizer") {
			t.Errorf("/readyz names the recognizer: %s", body)
		}
		if code := p.stop(t); code != 0 {
			t.Errorf("exit %d", code)
		}
	})

	t.Run("the control, with an address", func(t *testing.T) {
		f := newProbedRecognizer(t, true, "2.0")
		p, _, metrics := recognizerServe(t, "gateway,admin,worker", "PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_ADDRESS="+f.URL)
		testutil.Eventually(t, 10*time.Second, "the first probe", func() bool { return len(p.logs.Find(t, "recognizer available")) > 0 })
		if probeGoroutines() == 0 {
			t.Error("no goroutine of the probe is seen: the check of its absence proves nothing")
		}
		if upMetric(metrics()) != "1" {
			t.Errorf("M90 is %q", upMetric(metrics()))
		}
	})
}

// TestRecognizerProbe is T-1884: a recognizer that is down does not stop the process nor its readiness, and is
// reported once; when it comes up it is reported with its model; another contract and another model are reported
// with their outcome; a worker does not probe.
func TestRecognizerProbe(t *testing.T) {
	const address = "PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_ADDRESS="
	unavailable := func(t *testing.T, p *roleProc, outcome string) {
		t.Helper()
		testutil.Eventually(t, 15*time.Second, "recognizer unavailable", func() bool { return len(p.logs.Find(t, "recognizer unavailable")) > 0 })
		l := p.logs.Find(t, "recognizer unavailable")[0]
		if l["level"] != "WARN" || l["outcome"] != outcome {
			t.Errorf("the line: %v, want outcome %s", l, outcome)
		}
	}

	t.Run("down, then up", func(t *testing.T) {
		f := newProbedRecognizer(t, false, "2.0")
		// A gateway alone is not ready until it has seen a worker, whatever the recognizer does.
		p, health, metrics := recognizerServe(t, "gateway,worker", address+f.URL)
		unavailable(t, p, "unavailable")
		testutil.Eventually(t, 30*time.Second, "ready with the recognizer down", func() bool { code, _ := ready(t, health); return code == 200 })
		if got := upMetric(metrics()); got != "0" {
			t.Errorf("M90 is %q, want 0", got)
		}
		f.bringUp()
		testutil.Eventually(t, 45*time.Second, "recognizer available", func() bool { return len(p.logs.Find(t, "recognizer available")) > 0 })
		l := p.logs.Find(t, "recognizer available")[0]
		if l["level"] != "INFO" || l["model"] != probedModel || l["digest"] != probedDigest || l["contract"] != "2.0" {
			t.Errorf("the line: %v", l)
		}
		if got := upMetric(metrics()); got != "1" {
			t.Errorf("M90 is %q, want 1", got)
		}
		if n := len(p.logs.Find(t, "recognizer unavailable")); n != 1 {
			t.Errorf("recognizer unavailable %d times, want once", n)
		}
		if n := len(p.logs.Find(t, "recognizer changed")); n != 0 {
			t.Errorf("%d lines recognizer changed before it changed", n)
		}
		f.replace(otherDigest)
		testutil.Eventually(t, 45*time.Second, "recognizer changed", func() bool { return len(p.logs.Find(t, "recognizer changed")) > 0 })
		l = p.logs.Find(t, "recognizer changed")[0]
		if l["level"] != "WARN" || l["previous_digest"] != probedDigest || l["digest"] != otherDigest {
			t.Errorf("the line: %v", l)
		}
		for _, r := range f.requests() {
			if r != "GET /v2/info" {
				t.Errorf("the probe sent %s", r)
			}
		}
	})

	for name, c := range map[string]struct {
		contract, extra, outcome string
		roles                    string
	}{
		"another major":        {"3.0", "", "contract_mismatch", "admin"},
		"a contract of before": {"1.0", "", "contract_mismatch", "admin"},
		"another digest":       {"2.0", "PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_DIGEST=" + otherDigest, "digest_mismatch", "gateway,admin,worker"},
		"the same digest":      {"2.0", "PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_DIGEST=" + probedDigest, "", "gateway,admin,worker"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newProbedRecognizer(t, true, c.contract)
			extra := []string{address + f.URL}
			if c.extra != "" {
				extra = append(extra, c.extra)
			}
			p, health, metrics := recognizerServe(t, c.roles, extra...)
			want := "0"
			if c.outcome == "" {
				want = "1"
				testutil.Eventually(t, 15*time.Second, "recognizer available", func() bool { return len(p.logs.Find(t, "recognizer available")) > 0 })
			} else {
				unavailable(t, p, c.outcome)
			}
			if got := upMetric(metrics()); got != want {
				t.Errorf("M90 is %q, want %s", got, want)
			}
			testutil.Eventually(t, 30*time.Second, "ready", func() bool { code, _ := ready(t, health); return code == 200 })
		})
	}

	t.Run("a worker does not probe", func(t *testing.T) {
		f := newProbedRecognizer(t, true, "2.0")
		p, health, metrics := recognizerServe(t, "worker", address+f.URL)
		testutil.Eventually(t, 30*time.Second, "ready", func() bool { code, _ := ready(t, health); return code == 200 })
		time.Sleep(2 * time.Second)
		if n := len(f.requests()); n != 0 {
			t.Errorf("%d requests from a worker", n)
		}
		if strings.Contains(metrics(), "pandokos_recognizer") || len(p.logs.Find(t, "recognizer available")) != 0 {
			t.Error("a worker has an instrument or a line of the recognizer")
		}
	})
}
