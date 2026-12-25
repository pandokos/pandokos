// Package topology is the harness of the suites that run several processes of the built binary, each with
// its own roles, on one PostgreSQL and one Valkey (sprint 8.2, section 7): a World that builds the binary
// once, creates a migrated database, takes a Valkey prefix, starts a fake provider and starts any number of
// processes with "serve --role". A process gets a health listener, and the secret files of its roles only:
// the keys of the other roles point at paths that do not exist.
//
// No build tag: the suite runs in make test. It is a helper for tests under test/ only.
package topology

import (
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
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

// Models the processes serve, all of the fake provider as the provider "openai".
var Models = []string{fakeprovider.ModelBasic, fakeprovider.ModelGatedStream, fakeprovider.ModelHang, fakeprovider.ModelTimed}

// Tenant is a tenant of a World (see test/fixture).
type Tenant = fixture.Tenant

// CommonEnv is what every process of a test gets after the installation's environment.
func CommonEnv(extra ...string) []string {
	return append(append(instance.VerboseEnv(),
		"PANDOKOS_TOKENS_PRIVATE_HOSTS=localhost",
		"PANDOKOS_SHUTDOWN_DRAIN_TIMEOUT=10s",
		"PANDOKOS_TELEMETRY_METRICS_PROMETHEUS=true",
		"PANDOKOS_LIMITS_DEFAULT_OUTPUT_TOKENS=100",
		"PANDOKOS_EVENTS_WEBHOOK_PRIVATE_HOSTS=localhost",
	), extra...)
}

// entry is one process of the World and the roles it was started with.
type entry struct {
	roles map[string]bool
	p     *instance.Process
}

// World is one installation whose processes share a database and a counter store.
type World struct {
	tb testing.TB
	// AdminUser and AdminPassword are the local account init made.
	AdminUser, AdminPassword string

	DB       *dbtest.Database
	Valkey   *valkeytest.Server
	Provider *fakeprovider.Server
	Inst     *instance.Installation
	Tenants  *fixture.Tenants
	// Zone is the installation's time zone when a test sets PANDOKOS_LIMITS_TIME_ZONE for its processes (nil:
	// UTC); the usage and counter helpers read months and days in it.
	Zone *time.Location
	// ProcessClient, when set, is the HTTP client of the processes started after it is set (a gateway with a
	// TLS inference listener needs a client that can speak to it while it is made ready).
	ProcessClient *http.Client

	dir        string
	configFile string // made by ConfigFile
	mu         sync.Mutex
	procs      []*entry
	client     *http.Client
}

// New builds the binary (once per test binary), creates a migrated database and a fake provider and takes a
// key prefix of the test Valkey. The installation is initialised: its platform key is in w.Inst.PlatformKey.
// No process runs yet.
func New(tb testing.TB) *World {
	tb.Helper()
	return NewWith(tb, instance.Build(tb))
}

// NewWith is New for the binary bin: the suites of the rolling upgrade run an older build of the product, and
// a newer one for the migration, on one installation.
func NewWith(tb testing.TB, bin instance.Binary) *World {
	tb.Helper()
	return NewSharing(tb, bin, nil)
}

// NewMigratedBy is NewWith on a database whose schema bin itself creates: what an installation of a previous
// release is, whose schema may be older than this tree's.
func NewMigratedBy(tb testing.TB, bin instance.Binary) *World {
	tb.Helper()
	return newWorld(tb, bin, nil, Custom{Database: dbtest.New(tb)})
}

// NewSharing is NewWith for a World that uses the fake provider p, which the caller made and which another
// World may share: the cells of a pair (sprint 8.3) call one provider. A nil p makes a provider of its own.
func NewSharing(tb testing.TB, bin instance.Binary, p *fakeprovider.Server) *World {
	tb.Helper()
	return newWorld(tb, bin, p, Custom{})
}

// Custom is what a World that is not the usual one brings of its own.
type Custom struct {
	// Database is an empty database that the binary migrates, instead of a new migrated one.
	Database *dbtest.Database
	// Env is added to the installation's environment. With a key provider in it, the local key is left out.
	Env []string
}

// NewCustom is New for a World with a database or a configuration of its own.
func NewCustom(tb testing.TB, c Custom) *World {
	tb.Helper()
	return newWorld(tb, instance.Build(tb), nil, c)
}

func newWorld(tb testing.TB, bin instance.Binary, p *fakeprovider.Server, c Custom) *World {
	tb.Helper()
	w := &World{tb: tb, dir: tb.TempDir(), client: &http.Client{Timeout: 30 * time.Second}}
	if w.DB = c.Database; w.DB == nil {
		w.DB = dbtest.NewMigrated(tb)
	}
	w.Valkey = valkeytest.New(tb)
	if w.Provider = p; p == nil {
		w.Provider = fakeprovider.New(tb)
	}
	env := append(w.DB.Env(tb), w.Valkey.Env(w.Valkey.Addr())...)
	if slices.ContainsFunc(c.Env, func(e string) bool { return strings.HasPrefix(e, "PANDOKOS_VAULT_KEK_PROVIDER=") }) {
		env = slices.DeleteFunc(env, func(e string) bool { return strings.HasPrefix(e, "PANDOKOS_VAULT_KEK_LOCAL_KEY_FILE=") })
	}
	w.Inst = instance.NewInstallation(bin, append(env, c.Env...))
	if c.Database != nil {
		if code, out, errs := w.Inst.Run(tb, nil, "migrate"); code != 0 {
			tb.Fatalf("migrate exited %d\nstdout: %s\nstderr: %s", code, out, errs)
		}
	}
	w.AdminUser = "topology.admin"
	keyFile := filepath.Join(w.dir, "platform.key")
	code, out, errs := w.Inst.Run(tb, nil, "init", "--admin-username", w.AdminUser, "--key-out", keyFile)
	if code != 0 {
		tb.Fatalf("init exited %d\nstdout: %s\nstderr: %s", code, out, errs)
	}
	w.Inst.PlatformKey = keyFile
	if m := rePassword.FindStringSubmatch(out); m != nil {
		w.AdminPassword = m[1]
		w.Inst.Canaries.Add(w.AdminPassword)
	}
	// A release before the organizations (v0.4) says so in its usage text: its platform makes tenants.
	_, usage, usageErrs := bin.Run(tb, nil, "help")
	w.Tenants = &fixture.Tenants{TB: tb, Prefix: "topology-", Canaries: w.Inst.Canaries, Provider: w.Provider,
		PlatformCreates: !strings.Contains(usage+usageErrs, "organization list|"),
		PlatformKey:     func() string { return w.Inst.PlatformKey },
		CLI:             func(key string, args ...string) string { return w.CLI(key, args...) }}
	for _, pw := range w.DB.Passwords() {
		w.Inst.Canaries.Add(pw)
	}
	w.Inst.Canaries.Add(fixture.ReadTrim(w.DB.KEKFile(tb)))
	w.Inst.Canaries.Add(fixture.ReadTrim(w.Inst.PlatformKey))
	return w
}

// parseRoles reads a comma-separated list of roles (the harness does not use the product's parser: the tests
// of that parser are B's, and this must work before it exists).
func parseRoles(tb testing.TB, s string) map[string]bool {
	tb.Helper()
	out := map[string]bool{}
	for _, r := range strings.Split(s, ",") {
		r = strings.TrimSpace(r)
		switch r {
		case "gateway", "admin", "worker":
			out[r] = true
		default:
			tb.Fatalf("the harness knows the roles gateway, admin and worker, not %q", r)
		}
	}
	return out
}

// env is the environment of a process with the roles: the installation's, then the secret files of the
// roles it does not have pointed at paths that do not exist, then a health listener.
func (w *World) env(roles map[string]bool, extra []string) []string {
	absent := func(name string) string { return filepath.Join(w.dir, "absent", name) }
	var set []string // the variables this function sets: the installation's own values of them are dropped
	for _, r := range []string{"gateway", "admin", "worker"} {
		if !roles[r] {
			set = append(set, "PANDOKOS_DATABASE_"+strings.ToUpper(r)+"_PASSWORD_FILE="+absent("db_"+r))
		}
	}
	set = append(set, "PANDOKOS_DATABASE_OWNER_PASSWORD_FILE="+absent("db_owner"))
	if !roles["gateway"] && !roles["worker"] {
		set = append(set, "PANDOKOS_LIMITS_STORE_VALKEY_PASSWORD_FILE="+absent("valkey"))
	}
	if !roles["gateway"] {
		set = append(set, "PANDOKOS_LISTENERS_INFERENCE_TLS_CERT_FILE=", "PANDOKOS_LISTENERS_INFERENCE_TLS_KEY_FILE=")
	}
	set = append(set, "PANDOKOS_LISTENERS_HEALTH_ADDRESS=127.0.0.1:0")
	overridden := map[string]bool{}
	for _, e := range set {
		name, _, _ := strings.Cut(e, "=")
		overridden[name] = true
	}
	var env []string
	for _, e := range w.Inst.Env {
		if name, _, _ := strings.Cut(e, "="); !overridden[name] {
			env = append(env, e)
		}
	}
	env = append(env, set...)
	return append(env, extra...)
}

// Start starts a process with the roles (a comma-separated list: "gateway", "admin,worker", ...) and the
// extra environment variables (KEY=value) after CommonEnv, and waits until it is ready.
func (w *World) Start(roles string, extra ...string) *instance.Process {
	w.tb.Helper()
	return w.StartBin(w.Inst.Bin, roles, extra...)
}

// StartBin is Start for the binary bin: a rolling upgrade replaces the processes of an installation one by one
// with another build, on the same configuration.
func (w *World) StartBin(bin instance.Binary, roles string, extra ...string) *instance.Process {
	w.tb.Helper()
	set := parseRoles(w.tb, roles)
	p := bin.WithCanaries(w.Inst.Canaries).Serve(w.tb, w.env(set, append(CommonEnv(), extra...)), "--role", roles)
	if w.ProcessClient != nil {
		p.Client = w.ProcessClient
	}
	p.Ready(w.tb)
	w.mu.Lock()
	w.procs = append(w.procs, &entry{roles: set, p: p})
	w.mu.Unlock()
	return p
}

// with returns the processes that have the role, in the order they were started.
func (w *World) with(role string) []*instance.Process {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []*instance.Process
	for _, e := range w.procs {
		if e.roles[role] {
			out = append(out, e.p)
		}
	}
	return out
}

// Gateways returns the processes with the gateway role.
func (w *World) Gateways() []*instance.Process { return w.with("gateway") }

// Admin returns the first process with the admin role; it fails the test when there is none.
func (w *World) Admin() *instance.Process {
	w.tb.Helper()
	ps := w.with("admin")
	if len(ps) == 0 {
		w.tb.Fatal("no process with the admin role is running")
	}
	return ps[0]
}

// Worker returns the i-th process with the worker role; it fails the test when there is none.
func (w *World) Worker(i int) *instance.Process {
	w.tb.Helper()
	ps := w.with("worker")
	if i >= len(ps) {
		w.tb.Fatalf("worker %d is not running", i)
	}
	return ps[i]
}

func (w *World) forget(p *instance.Process) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for i, e := range w.procs {
		if e.p == p {
			w.procs = append(w.procs[:i], w.procs[i+1:]...)
			return
		}
	}
}

// Stop stops the process with SIGTERM and returns its exit code.
func (w *World) Stop(p *instance.Process) int {
	w.tb.Helper()
	code := p.Stop(w.tb)
	w.forget(p)
	return code
}

// Kill kills the process with SIGKILL: a crash.
func (w *World) Kill(p *instance.Process) {
	w.tb.Helper()
	p.Kill(w.tb)
	w.forget(p)
}

// Quit sends SIGQUIT to the process: it dumps its goroutines and exits.
func (w *World) Quit(p *instance.Process) {
	w.tb.Helper()
	p.Quit(w.tb)
	w.forget(p)
}

// CLI runs a command of the line against the administration listener of the admin process with the key file
// and fails on a non-zero exit.
func (w *World) CLI(keyFile string, args ...string) string {
	w.tb.Helper()
	code, out, errs := w.Admin().CLI(w.tb, keyFile, args...)
	if code != 0 {
		w.tb.Fatalf("%s: exit %d\nstdout: %s\nstderr: %s", strings.Join(args, " "), code, out, errs)
	}
	return out
}

// Catalogue makes the catalogue: the fake provider as the endpoint of openai, with the models of Models.
func (w *World) Catalogue() {
	w.tb.Helper()
	w.CLI(w.Inst.PlatformKey, "endpoint", "update", "--base-url", w.Provider.URL(), "--private", "openai", "default")
	for _, m := range Models {
		w.CLI(w.Inst.PlatformKey, "model", "create", "--availability", "all", "openai/"+m)
	}
}

// AddTenant creates a tenant with its administrator, a credential, an inference service account and a key,
// through the admin process.
func (w *World) AddTenant(name string) *Tenant { w.tb.Helper(); return w.Tenants.Add(name) }

// AddTenantIn adds a tenant to the organization of first.
func (w *World) AddTenantIn(first *Tenant, name string) *Tenant {
	w.tb.Helper()
	return w.Tenants.AddIn(first, name)
}

// SetLimit makes a limit rule of the tenant (metric as the API names it) and returns its ID.
func (w *World) SetLimit(t *Tenant, metric string, value int) string {
	w.tb.Helper()
	return w.Tenants.SetLimit(t, metric, value)
}

// Store returns a limits.Shared on the same prefix as the processes, for assertions on counters. It reads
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
