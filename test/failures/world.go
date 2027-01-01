//go:build failures

// Package failures is the failure suite: the built binary, each dependency behind a proxy that can misbehave,
// and the same scenario for every case: calls at work before the failure, the failure, calls while it lasts, the
// end of it, calls after. A case asserts that nothing is forwarded that could not be verified, that every call
// ends with the answer of the failure reference within its bound, and that the installation recovers without a
// restart.
package failures

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/valkeytest"
)

// clientTimeout is the patience of a caller of the suite. Its expiry is a failure of the test: no case of a
// failed dependency may leave a call waiting for its client.
const clientTimeout = 30 * time.Second

// shortLifetimes are the lifetimes of every cache of the request path, so that a failure is felt in seconds.
var shortLifetimes = []string{
	"PANDOKOS_CACHE_PRINCIPAL_TTL=1s", // the applied policy too
	"PANDOKOS_CACHE_CREDENTIAL_TTL=1s",
	"PANDOKOS_CACHE_DATA_KEY_TTL=1s",
	"PANDOKOS_CACHE_CATALOG_TTL=1s",
	"PANDOKOS_CACHE_LIMITS_TTL=1s",
}

// world is one installation whose database is reached through a proxy.
type world struct {
	tb       testing.TB
	db       *dbtest.Database
	postgres *valkeytest.Proxy
	provider *fakeprovider.Server
	inst     *instance.Installation
	tenants  *fixture.Tenants
	admin    *instance.Process // serves the setup and the administration

	first, second *fixture.Tenant
	// protected is the inference key of a second account of the first tenant, to which a policy applies.
	protected string
	// metricsToken is the bearer token of GET /metrics on the health listener, which reads no database.
	metricsToken string
}

// newWorld makes a migrated database behind a proxy, a fake provider and an installation with two tenants (each
// with its organization), a model the calls name, a high limit on the first tenant and a second account with a
// policy. The extra variables are of the installation, for the setup and every process. The process that made it
// is stopped: each case starts its own.
func newWorld(tb testing.TB, extra ...string) *world {
	tb.Helper()
	bin := instance.Build(tb)
	// NewMigrated activates the version of a key file, which a host that wraps with a key service has not.
	transit := slices.Contains(extra, "PANDOKOS_VAULT_KEK_PROVIDER=transit")
	newDatabase := dbtest.NewMigrated
	if transit {
		newDatabase = dbtest.New
	}
	w := &world{tb: tb, db: newDatabase(tb), provider: fakeprovider.New(tb)}
	w.postgres = valkeytest.NewProxy(tb, net.JoinHostPort(w.db.Host, strconv.Itoa(w.db.Port)))
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		tb.Fatal(err)
	}
	w.metricsToken = hex.EncodeToString(random)
	token := testutil.WriteSecret(tb, "metrics", w.metricsToken)
	env := w.db.EnvWith(tb, map[string]string{
		"PANDOKOS_DATABASE_ADDRESS":                    w.postgres.Addr(),
		"PANDOKOS_LISTENERS_HEALTH_ADDRESS":            "127.0.0.1:0",
		"PANDOKOS_LISTENERS_HEALTH_METRICS_TOKEN_FILE": token,
		"PANDOKOS_TELEMETRY_METRICS_PROMETHEUS":        "true",
	})
	// Nor does it configure the file.
	if transit {
		env = slices.DeleteFunc(env, func(e string) bool { return strings.HasPrefix(e, "PANDOKOS_VAULT_KEK_LOCAL_KEY_FILE=") })
	}
	w.inst = instance.NewInstallation(bin, append(env, extra...))
	if transit {
		if code, out, errs := w.inst.Run(tb, nil, "migrate"); code != 0 {
			tb.Fatalf("migrate: exit %d\n%s%s", code, out, errs)
		}
	}
	w.db.CompleteUpgrade(tb) // a policy needs it
	w.inst.Init(tb)
	w.admin = w.start(tb)
	w.tenants = &fixture.Tenants{TB: tb, Prefix: "failures-", Canaries: w.inst.Canaries, Provider: w.provider,
		PlatformKey: func() string { return w.inst.PlatformKey }, CLI: w.cli}
	w.cli(w.inst.PlatformKey, "endpoint", "update", "--base-url", w.provider.URL(), "--private", "openai", "default")
	w.cli(w.inst.PlatformKey, "model", "create", "--availability", "all", "openai/"+fakeprovider.ModelBasic)
	w.first = w.tenants.Add("a")
	w.second = w.tenants.Add("b")
	w.tenants.SetLimit(w.first, "requests_per_day", 1_000_000)
	w.withPolicy()
	return w
}

// withPolicy adds an account of the first tenant to which a policy applies. The policy finds mail addresses by an
// expression of its own, so that it needs no recognizer.
func (w *world) withPolicy() {
	tb := w.tb
	tb.Helper()
	policy := testutil.WriteSecret(tb, "policy", `{"name":"mail","kinds":[],"scope_required":false,`+
		`"patterns":[{"label":"MAILBOX","expression":"[a-z0-9]{1,32}@esempio\\.test"}]}`)
	w.cli(w.first.Admin, "pseudonymization", "policy", "apply", "--tenant", w.first.ID, "--file", policy)
	out := w.cli(w.first.Admin, "service-account", "create", "--tenant", w.first.ID, "--role", "inference", "protected")
	account := fixture.IDOf(tb, out)
	w.cli(w.first.Admin, "pseudonymization", "account", "bind", "--tenant", w.first.ID, "--policy", "mail", account)
	keyFile := tb.TempDir() + "/protected.key"
	w.cli(w.first.Admin, "key", "create", "--tenant", w.first.ID, "--service-account", account, "--key-out", keyFile)
	w.protected = fixture.ReadTrim(keyFile)
	w.inst.Canaries.Add(w.protected)
}

func (w *world) cli(keyFile string, args ...string) string {
	w.tb.Helper()
	code, out, errs := w.admin.CLI(w.tb, keyFile, args...)
	if code != 0 {
		w.tb.Fatalf("%s: exit %d\nstdout: %s\nstderr: %s", strings.Join(args, " "), code, out, errs)
	}
	return out
}

// serve stops the process of the setup, if it runs, and starts one with the lifetimes and the extra variables.
func (w *world) serve(extra ...string) *instance.Process {
	w.tb.Helper()
	if w.admin != nil {
		w.admin.Stop(w.tb)
		w.admin = nil
	}
	return w.start(w.tb, extra...)
}

// start starts a process and waits until it is ready; a failed test shows the errors of its log.
func (w *world) start(tb testing.TB, extra ...string) *instance.Process {
	tb.Helper()
	return w.ready(tb, w.inst.Serve(tb, extra...))
}

// startRole is start for a process that has one role.
func (w *world) startRole(tb testing.TB, role string, extra ...string) *instance.Process {
	tb.Helper()
	return w.ready(tb, w.inst.Bin.Serve(tb, append(slices.Clone(w.inst.Env), extra...), "--role", role))
}

func (w *world) ready(tb testing.TB, p *instance.Process) *instance.Process {
	tb.Helper()
	tb.Cleanup(func() {
		if !tb.Failed() {
			return
		}
		lines := strings.Split(p.Stdout.String()+p.Stderr.String(), "\n")
		var bad []string
		for _, l := range lines {
			if strings.Contains(l, `"level":"ERROR"`) || !strings.HasPrefix(l, "{") && l != "" {
				bad = append(bad, l)
			}
		}
		tb.Logf("errors of the log of the process:\n%s", strings.Join(bad[max(0, len(bad)-20):], "\n"))
	})
	p.Ready(tb)
	return p
}

// answer is what one call of a caller got.
type answer struct {
	account          string // the name of the caller's account
	start            time.Time
	took             time.Duration
	status           int
	code, retryAfter string
	requestID        string
	header           http.Header
	body             string
	err              error
}

// chat is the body of a chat completion of the basic model with one message.
func chat(content string, stream bool) string {
	b, err := json.Marshal(map[string]any{"model": fakeprovider.ModelBasic, "stream": stream,
		"messages": []any{map[string]any{"role": "user", "content": content}}})
	if err != nil {
		panic(err)
	}
	return string(b)
}

// call makes one chat completion of the account with key.
func call(client *http.Client, p *instance.Process, account, key string) answer {
	return send(client, p, account, key, chatPath, chat("call", false))
}

const chatPath = "/openai/v1/chat/completions"

// request sends one request to the inference listener of the process: a POST with the body, or a GET without one.
func request(p *instance.Process, client *http.Client, key, path, body string) (*http.Response, error) {
	method := http.MethodPost
	if body == "" {
		method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(context.Background(), method, p.Scheme+"://"+p.Inference+path, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	return client.Do(req)
}

// send is request with the whole answer read.
func send(client *http.Client, p *instance.Process, account, key, path, body string) (a answer) {
	a = answer{account: account, start: time.Now()}
	defer func() { a.took = time.Since(a.start) }()
	resp, err := request(p, client, key, path, body)
	if err != nil {
		a.err = err
		return a
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	a.status, a.err, a.header, a.body = resp.StatusCode, err, resp.Header, string(b)
	a.retryAfter, a.requestID = resp.Header.Get("Retry-After"), resp.Header.Get(family.HeaderRequestID)
	var e struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
		Code string `json:"code"` // the problem of a brokered call
	}
	if json.Unmarshal(b, &e) == nil {
		a.code = cmp.Or(e.Error.Code, e.Code)
	}
	return a
}

// load is callers that work in a loop until stopped.
type load struct {
	stop    chan struct{}
	wg      sync.WaitGroup
	mu      sync.Mutex
	answers []answer
}

// startLoad starts n callers, which take turns among the accounts (name to key).
func startLoad(p *instance.Process, n int, accounts map[string]string) *load {
	l := &load{stop: make(chan struct{})}
	names := make([]string, 0, len(accounts))
	for name := range accounts {
		names = append(names, name)
	}
	slices.Sort(names)
	for i := range n {
		name := names[i%len(names)]
		l.wg.Add(1)
		go func() {
			defer l.wg.Done()
			client := &http.Client{Timeout: clientTimeout}
			for {
				select {
				case <-l.stop:
					return
				default:
				}
				a := call(client, p, name, accounts[name])
				l.mu.Lock()
				l.answers = append(l.answers, a)
				l.mu.Unlock()
				select {
				case <-l.stop:
					return
				case <-time.After(50 * time.Millisecond):
				}
			}
		}()
	}
	return l
}

// snapshot is the answers so far.
func (l *load) snapshot() []answer {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.answers)
}

// served is how many of the answers since from were 200.
func (l *load) served(from time.Time) (n int) {
	for _, a := range l.snapshot() {
		if a.status == http.StatusOK && a.start.After(from) {
			n++
		}
	}
	return n
}

// end stops the callers, waits for the calls in flight and returns every answer.
func (l *load) end() []answer {
	close(l.stop)
	l.wg.Wait()
	return l.snapshot()
}

// health sends GET path to the health listener, with the metrics token.
func (w *world) health(p *instance.Process, path string) (int, string) {
	w.tb.Helper()
	u := url.URL{Scheme: "http", Host: p.Health, Path: path}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, u.String(), nil)
	if err != nil {
		w.tb.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+w.metricsToken)
	resp, err := (&http.Client{Timeout: clientTimeout}).Do(req)
	if err != nil {
		w.tb.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// counter is the sum of the series of the metric name whose line holds every one of the labels.
func (w *world) counter(p *instance.Process, name string, labels ...string) (sum float64) {
	w.tb.Helper()
	code, body := w.health(p, "/metrics")
	if code != http.StatusOK {
		w.tb.Fatalf("GET /metrics: %d", code)
	}
	for line := range strings.SplitSeq(body, "\n") {
		if !strings.HasPrefix(line, name+"{") && !strings.HasPrefix(line, name+" ") {
			continue
		}
		if slices.ContainsFunc(labels, func(l string) bool { return !strings.Contains(line, l) }) {
			continue
		}
		fields := strings.Fields(line)
		v, err := strconv.ParseFloat(fields[len(fields)-1], 64)
		if err != nil {
			w.tb.Fatalf("metric line %q: %v", line, err)
		}
		sum += v
	}
	return sum
}

// records is the number of usage records that have one of the request IDs, and how many IDs have more than one.
func (w *world) records(ids []string) (rows, twice int) {
	w.tb.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	err := w.db.Super(w.tb).QueryRow(ctx, `SELECT count(*), count(*) - count(DISTINCT request_id) FROM pandokos.usage_record WHERE request_id = ANY($1)`, ids).Scan(&rows, &twice)
	if err != nil {
		w.tb.Fatal(err)
	}
	return rows, twice
}

// requireLog fails when the log of the process has no line with the message.
func requireLog(tb testing.TB, p *instance.Process, msg string) {
	tb.Helper()
	testutil.Eventually(tb, 30*time.Second, "the log line "+msg, func() bool {
		return strings.Contains(p.Stdout.String()+p.Stderr.String(), `"msg":"`+msg+`"`)
	})
}
