// Package replicas is the harness of the suites that run three instances of the built binary on one
// PostgreSQL and one Valkey (sprint 8.1, section 7): a World that builds the binary once, creates a
// migrated database, takes a Valkey prefix, starts a fake provider and gives each replica a proxy to the
// counter store, so that one replica can be cut off while the others are not.
//
// No build tag: the suite runs in make test. It is a helper for tests under test/ only.
package replicas

import (
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limitsadapter"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/valkeytest"
)

var rePassword = regexp.MustCompile(`(?m)^password: ([a-z2-7]{24})$`)

// Count is the number of replicas of a World.
const Count = 3

// World is one installation with Count replicas that share a database and a counter store.
type World struct {
	tb testing.TB
	// AdminUser and AdminPassword are the local account init made: its sessions are what the tests of the
	// administration listener use.
	AdminUser, AdminPassword string

	DB       *dbtest.Database
	Valkey   *valkeytest.Server
	Provider *fakeprovider.Server
	Inst     *instance.Installation

	mu      sync.Mutex // guards procs for the tests that read them while another goroutine restarts a replica
	tenants *fixture.Tenants
	proxies [Count]*valkeytest.Proxy
	procs   [Count]*instance.Process
	client  *http.Client
}

// New builds the binary (once per test binary), creates a migrated database and a fake provider, takes a
// key prefix of the test Valkey and starts a proxy per replica. The installation is initialised: its
// platform key is in w.Inst.PlatformKey. No replica runs yet.
func New(tb testing.TB) *World {
	tb.Helper()
	bin := instance.Build(tb)
	w := &World{tb: tb, client: &http.Client{Timeout: 30 * time.Second}}
	w.DB = dbtest.NewMigrated(tb)
	w.Valkey = valkeytest.New(tb)
	w.Provider = fakeprovider.New(tb)
	for i := range w.proxies {
		w.proxies[i] = valkeytest.NewProxy(tb, w.Valkey.Addr())
	}
	w.Inst = instance.NewInstallation(bin, w.env(w.DB, 0))
	w.tenants = &fixture.Tenants{TB: tb, Prefix: "replicas-", Canaries: w.Inst.Canaries, Provider: w.Provider,
		PlatformKey: func() string { return w.Inst.PlatformKey },
		CLI:         func(keyFile string, args ...string) string { return w.CLI(0, keyFile, args...) }}
	w.AdminUser = "replicas.admin"
	keyFile := filepath.Join(tb.TempDir(), "platform.key")
	code, out, errs := w.Inst.Run(tb, nil, "init", "--admin-username", w.AdminUser, "--key-out", keyFile)
	if code != 0 {
		tb.Fatalf("init exited %d\nstdout: %s\nstderr: %s", code, out, errs)
	}
	w.Inst.PlatformKey = keyFile
	if m := rePassword.FindStringSubmatch(out); m != nil {
		w.AdminPassword = m[1]
		w.Inst.Canaries.Add(w.AdminPassword)
	}
	return w
}

// env is the configuration of replica i: the same for the three but for the address of its proxy.
func (w *World) env(db *dbtest.Database, i int) []string {
	env := db.Env(w.tb)
	env = append(env, w.Valkey.Env(w.proxies[i].Addr())...)
	return env
}

// Start starts replica i, with extra environment variables (KEY=value) after the common ones, and waits
// until it is ready. A replica that runs is stopped first.
func (w *World) Start(i int, extra ...string) *instance.Process {
	w.tb.Helper()
	return w.start(i, w.DB, extra)
}

// StartDeaf starts replica i "deaf": the database through the pooler and no direct address, so that it
// receives no notification and has only its caches' lifetimes to rely on.
func (w *World) StartDeaf(i int, extra ...string) *instance.Process {
	w.tb.Helper()
	return w.start(i, w.DB.Pooled(w.tb), extra)
}

func (w *World) start(i int, db *dbtest.Database, extra []string) *instance.Process {
	w.tb.Helper()
	if w.procAt(i) != nil {
		w.Stop(i)
	}
	env := append(w.env(db, i), extra...)
	p := w.Inst.Bin.Serve(w.tb, env)
	p.Ready(w.tb)
	w.mu.Lock()
	w.procs[i] = p
	w.mu.Unlock()
	return p
}

// Replica returns the process of replica i; it fails the test when it was not started.
func (w *World) Replica(i int) *instance.Process {
	w.tb.Helper()
	p := w.procAt(i)
	if p == nil {
		w.tb.Fatalf("replica %d is not running", i)
	}
	return p
}

// Stop stops replica i with SIGTERM and returns its exit code.
func (w *World) Stop(i int) int {
	w.tb.Helper()
	p := w.Replica(i)
	code := p.Stop(w.tb) // the replica keeps its place until it has exited: the load balancer's check still sees it
	w.mu.Lock()
	w.procs[i] = nil
	w.mu.Unlock()
	return code
}

// Kill kills replica i with SIGKILL: a crash.
func (w *World) Kill(i int) {
	w.tb.Helper()
	p := w.Replica(i)
	p.Kill(w.tb)
	w.mu.Lock()
	w.procs[i] = nil
	w.mu.Unlock()
}

// Proxy returns the proxy between replica i and the counter store.
func (w *World) Proxy(i int) *valkeytest.Proxy { return w.proxies[i] }

// Call sends one chat completion to replica i with the inference key and returns the status and body.
func (w *World) Call(i int, key, model string) (int, string) {
	w.tb.Helper()
	return w.Replica(i).Call(w.tb, key, model)
}

// Stream sends one streaming chat completion to replica i and returns the response, whose body the
// caller reads and closes.
func (w *World) Stream(i int, key, model string) *http.Response {
	w.tb.Helper()
	p := w.Replica(i)
	body := `{"model":"` + model + `","stream":true,"stream_options":{"include_usage":true},"messages":[{"role":"user","content":"call"}]}`
	req, err := http.NewRequest(http.MethodPost, p.Scheme+"://"+p.Inference+"/openai/v1/chat/completions", strings.NewReader(body))
	if err != nil {
		w.tb.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := w.client.Do(req)
	if err != nil {
		w.tb.Fatal(err)
	}
	return resp
}

// Admin returns the base URL of the administration listener of replica i.
func (w *World) Admin(i int) string {
	w.tb.Helper()
	p := w.Replica(i)
	return p.Scheme + "://" + p.Admin
}

// Scrape returns the metrics of replica i as text (GET /metrics on its administration listener, with the
// platform key; the replica must run with PANDOKOS_TELEMETRY_METRICS_PROMETHEUS=true).
func (w *World) Scrape(i int) string {
	w.tb.Helper()
	return w.AdminGet(i, readTrim(w.Inst.PlatformKey), "/metrics")
}

// AdminGet sends GET path to the administration listener of replica i with the key (the contents of a key
// file) and returns the body of a 200; any other status fails the test.
func (w *World) AdminGet(i int, key, path string) string {
	w.tb.Helper()
	p := w.Replica(i)
	req, err := http.NewRequest(http.MethodGet, p.Scheme+"://"+p.Admin+path, nil)
	if err != nil {
		w.tb.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := w.client.Do(req)
	if err != nil {
		w.tb.Fatalf("GET %s on replica %d: %v", path, i, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		w.tb.Fatalf("GET %s on replica %d: %d %s", path, i, resp.StatusCode, b)
	}
	return string(b)
}

// Store returns a limits.Shared on the same prefix as the replicas, for assertions on counters. It reads
// and settles as an instance of its own and is closed when the test ends.
func (w *World) Store() *limits.Shared {
	w.tb.Helper()
	c := w.Valkey.Client(w.tb)
	s, err := limits.NewShared(limits.SharedOptions{
		Conn: limitsadapter.Scripter(c), Prefix: w.Valkey.Prefix() + ":1", Instance: "test-reader",
		Logger: quietLogger(),
	})
	if err != nil {
		w.tb.Fatalf("cannot make the shared store of the test: %v", err)
	}
	return s
}

// Drain reads and closes a response body.
func Drain(resp *http.Response) {
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
}
