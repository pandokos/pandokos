package replicas

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/tenant"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
)

var (
	reID    = regexp.MustCompile(`(?m)^id: ([0-9a-f-]{36})$`)
	reKeyID = regexp.MustCompile(`(?m)^(?:key )?id: (t[a-z2-7]{16})$`)
)

// Tenant is a tenant of a World: its administrator's key file, an inference service account and key, and the
// provider credential (a canary) the fake provider accepts.
type Tenant struct {
	Name, ID, Admin, SA, Key, KeyID, CredentialID, Credential string
	UUID                                                      tenant.ID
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
		"PANDOKOS_EVENTS_WEBHOOK_PRIVATE_HOSTS=localhost",
		// The default of 100 ms is a latency bound, not a property under test here: three replicas, the store
		// and the database share a loaded test machine, and a call that times out is refused with a 503.
		"PANDOKOS_LIMITS_STORE_VALKEY_TIMEOUT=2s",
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

func readTrim(path string) string {
	if path == "" {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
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

// AddTenant creates a tenant with its administrator, a credential, an inference service account and a key,
// through replica 0.
func (w *World) AddTenant(name string) *Tenant {
	w.tb.Helper()
	t := &Tenant{Name: "replicas-" + name, Credential: "synthetic-replicas-credential-" + name + "-8d1b63a7"}
	t.Admin = filepath.Join(w.tb.TempDir(), name+".key")
	t.ID = idOf(w.tb, w.CLI(0, w.Inst.PlatformKey, "tenant", "create", "--admin-key-out", t.Admin, t.Name))
	var err error
	if t.UUID, err = tenant.ParseID(t.ID); err != nil {
		w.tb.Fatal(err)
	}
	w.Inst.Canaries.Add(t.Credential)
	w.Inst.Canaries.Add(readTrim(t.Admin))
	secret := testutil.WriteSecret(w.tb, "provider-secret-"+name, t.Credential)
	t.CredentialID = idOf(w.tb, w.CLI(0, t.Admin, "credential", "create", "--tenant", t.ID, "--provider", "openai", "--secret-file", secret, "main"))
	t.SA = idOf(w.tb, w.CLI(0, t.Admin, "service-account", "create", "--tenant", t.ID, "--role", "inference", "workload"))
	keyFile := filepath.Join(w.tb.TempDir(), name+".inference.key")
	t.KeyID = keyIDOf(w.tb, w.CLI(0, t.Admin, "key", "create", "--tenant", t.ID, "--service-account", t.SA, "--key-out", keyFile))
	t.Key = readTrim(keyFile)
	w.Inst.Canaries.Add(t.Key)
	w.creds = append(w.creds, t.Credential)
	w.Provider.Accept(w.creds...) // Accept replaces the set: every credential of the installation is given again
	return t
}

// SetLimit makes a limit rule of the tenant (metric as the API names it) and returns its ID.
func (w *World) SetLimit(t *Tenant, metric string, value int) string {
	w.tb.Helper()
	return idOf(w.tb, w.CLI(0, t.Admin, "limit", "create", "--tenant", t.ID, "--metric", metric, "--limit", fmt.Sprint(value)))
}

func idOf(tb testing.TB, out string) string {
	tb.Helper()
	m := reID.FindStringSubmatch(out)
	if m == nil {
		tb.Fatalf("no ID in:\n%s", out)
	}
	return m[1]
}

func keyIDOf(tb testing.TB, out string) string {
	tb.Helper()
	m := reKeyID.FindStringSubmatch(out)
	if m == nil {
		tb.Fatalf("no key ID in:\n%s", out)
	}
	return m[1]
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

func sumField(out, field string) int {
	n := 0
	for _, m := range regexp.MustCompile(`"`+field+`":\s*(\d+)`).FindAllStringSubmatch(out, -1) {
		k, err := strconv.Atoi(m[1])
		if err != nil {
			continue // \d+ that does not fit an int: not a count of this process
		}
		n += k
	}
	return n
}

// procAt returns replica i's process, or nil when it is not running (a stopped or restarting replica).
func (w *World) procAt(i int) *instance.Process {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.procs[i]
}

// completeLines returns the JSON log lines of out whose message is msg.
func completeLines(out, msg string) []map[string]any {
	var lines []map[string]any
	for _, l := range strings.Split(out, "\n") {
		if !strings.Contains(l, `"msg":"`+msg+`"`) {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err == nil && m["msg"] == msg {
			lines = append(lines, m)
		}
	}
	return lines
}

// logReference returns the messages of the log reference (docs/reference/logs.md: a level-3 heading per
// message).
func logReference(tb testing.TB) map[string]bool {
	tb.Helper()
	b, err := os.ReadFile(filepath.Join(testutil.RepoRoot(tb), "docs", "reference", "logs.md"))
	if err != nil {
		tb.Fatalf("the log reference: %v", err)
	}
	out := map[string]bool{}
	for _, m := range regexp.MustCompile("(?m)^### `(.+)`$").FindAllStringSubmatch(string(b), -1) {
		out[m[1]] = true
	}
	if len(out) < 50 {
		tb.Fatalf("the log reference lists %d messages", len(out))
	}
	return out
}
