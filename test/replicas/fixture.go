package replicas

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/instance"
)

// Tenant is a tenant of a World (see test/fixture).
type Tenant = fixture.Tenant

func readTrim(path string) string                    { return fixture.ReadTrim(path) }
func sumField(out, field string) int                 { return fixture.SumField(out, field) }
func completeLines(out, msg string) []map[string]any { return fixture.CompleteLines(out, msg) }
func logReference(tb testing.TB) map[string]bool     { return fixture.LogReference(tb) }

// AddTenant creates a tenant with its administrator, a credential, an inference service account and a key,
// through replica 0.
func (w *World) AddTenant(name string) *Tenant { w.tb.Helper(); return w.tenants.Add(name) }

// SetLimit makes a limit rule of the tenant (metric as the API names it) and returns its ID.
func (w *World) SetLimit(t *Tenant, metric string, value int) string {
	w.tb.Helper()
	return w.tenants.SetLimit(t, metric, value)
}

// Models the replicas serve, all of the fake provider as the provider "openai".
var Models = []string{fakeprovider.ModelBasic, fakeprovider.ModelGatedStream, fakeprovider.ModelHang, fakeprovider.ModelTimed}

// CommonEnv is what every replica of a test gets after the installation's environment.
func CommonEnv(extra ...string) []string {
	return append([]string{
		"PANDOKOS_LOG_LEVEL=info",
		"PANDOKOS_TOKENS_PRIVATE_HOSTS=localhost",
		"PANDOKOS_SHUTDOWN_DRAIN_TIMEOUT=10s",
		"PANDOKOS_TELEMETRY_METRICS_PROMETHEUS=true",
		"PANDOKOS_LIMITS_DEFAULT_OUTPUT_TOKENS=100",
		// A reservation that waits more than this for the counter store is refused (on_store_failure refuse)
		// and answers 503: 1 s, not the 100 ms of the default, so that a host loaded by other suites does not
		// fail the tests that are not about the store; the tests that are set their own wait after this.
		"PANDOKOS_LIMITS_STORE_VALKEY_TIMEOUT=1s",
		"PANDOKOS_EVENTS_WEBHOOK_PRIVATE_HOSTS=localhost",
	}, extra...)
}

// Boot starts replicas 0, 1 and 2 with the same environment (CommonEnv(extra...)) and makes the catalogue:
// the fake provider as the endpoint of openai, with the models of Models. It registers the secrets of the
// installation with its canaries.
func (w *World) Boot(extra ...string) {
	w.tb.Helper()
	w.canaries()
	env := CommonEnv(extra...)
	w.Start(0, env...)
	w.CLI(0, w.Inst.PlatformKey, "endpoint", "update", "--base-url", w.Provider.URL(), "--private", "openai", "default")
	for _, m := range Models {
		w.CLI(0, w.Inst.PlatformKey, "model", "create", "--availability", "all", "openai/"+m)
	}
	for i := 1; i < Count; i++ {
		w.Start(i, env...)
	}
}

func (w *World) canaries() {
	c := w.Inst.Canaries
	for _, pw := range w.DB.Passwords() {
		c.Add(pw)
	}
	c.Add(readTrim(w.DB.KEKFile(w.tb)))
	c.Add(readTrim(w.Inst.PlatformKey))
	c.Add(readTrim(os.Getenv("PANDOKOS_TEST_VALKEY_PASSWORD_FILE")))
}

// CLI runs a command of the line against replica i with the key file and fails on a non-zero exit.
func (w *World) CLI(i int, keyFile string, args ...string) string {
	w.tb.Helper()
	code, out, errs := w.Replica(i).CLI(w.tb, keyFile, args...)
	if code != 0 {
		w.tb.Fatalf("%s: exit %d\nstdout: %s\nstderr: %s", strings.Join(args, " "), code, out, errs)
	}
	return out
}

// Result is what a call to a replica came back with.
type Result struct {
	Status int
	Header http.Header
	Body   string
	At     time.Time
}

// Do sends one chat completion with the tenant's key to replica i and returns the whole result; a refused
// connection is an error.
func (w *World) Do(i int, t *Tenant, model string) (Result, error) {
	w.tb.Helper()
	p := w.procAt(i)
	if p == nil {
		return Result{}, fmt.Errorf("replica %d is not running", i)
	}
	body := `{"model":"` + model + `","messages":[{"role":"user","content":"call"}]}`
	req, err := http.NewRequest(http.MethodPost, p.Scheme+"://"+p.Inference+"/openai/v1/chat/completions", strings.NewReader(body))
	if err != nil {
		w.tb.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+t.Key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := w.client.Do(req)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return Result{Status: resp.StatusCode, Header: resp.Header, Body: string(b), At: time.Now()}, nil
}

// MustDo is Do that fails the test on a transport error.
func (w *World) MustDo(i int, t *Tenant, model string) Result {
	w.tb.Helper()
	r, err := w.Do(i, t, model)
	if err != nil {
		w.tb.Fatalf("replica %d: %v", i, err)
	}
	return r
}

// Requests returns how many usage records the ledger holds for the tenant in the current month, refusals
// included, through the usage report of the administration API: the records that were served (requests) and
// those refused for a limit (rejected_limit).
func (w *World) Requests(t *Tenant) int {
	w.tb.Helper()
	out := w.CLI(0, t.Admin, "usage", "report", "--tenant", t.ID, "--month", time.Now().UTC().Format("2006-01"), "-o", "json")
	return sumField(out, "requests") + sumField(out, "rejected_limit")
}

// Gauge returns the value of the gauge whose Prometheus name starts with prefix in the metrics of replica i.
func (w *World) Gauge(i int, prefix string) (float64, bool) {
	w.tb.Helper()
	for _, line := range strings.Split(w.Scrape(i), "\n") {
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

// procAt returns replica i's process, or nil when it is not running (a stopped or restarting replica).
func (w *World) procAt(i int) *instance.Process {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.procs[i]
}
