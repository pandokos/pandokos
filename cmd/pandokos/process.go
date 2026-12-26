package main

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/egress"
	"github.com/pandokos/pandokos/internal/kernel/jwks"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/internal/server"
	"github.com/pandokos/pandokos/internal/telemetry"
)

// processSignals is what the process records with.
type processSignals struct {
	metrics *telemetry.Metrics
	tracer  trace.TracerProvider
}

// telemetry gives a module the meter and the tracer provider; nils before they exist.
func (p *process) telemetry() (*telemetry.Metrics, trace.TracerProvider) {
	if s := p.signals.Load(); s != nil {
		return s.metrics, s.tracer
	}
	return nil, nil
}

// jobRole is the role a job belongs to: one of the three, or every process (sprint 8.2, section 5.5).
type jobRole string

// The roles of a job.
const (
	jobGateway jobRole = "gateway"
	jobAdmin   jobRole = "admin"
	jobWorker  jobRole = "worker"
	jobEvery   jobRole = "every"
)

// job is one goroutine the process started.
type job struct {
	name   string
	cancel context.CancelFunc
	done   chan struct{}
}

// process is what one run of serve holds of its jobs. run is the only place in cmd/pandokos where a goroutine
// starts: a job whose role the process does not have is not started, and each started job is recorded. A job
// that must outlive the signal (the ledger writer, the writer of limit events, the recorder of unlimited
// traffic) is declared with survives before it is run; it is stopped by stop, after the flush has used it.
type process struct {
	roles config.Roles

	// What every role of serve shares (sprint 8.2, section 5.4); the parts of a role the process does not have
	// are nil: its pool, its components (gw, adm, wk), and what only it would use.
	cfg                          *config.Config
	cell                         *cellPin
	logger                       *slog.Logger
	environ                      []string
	gatewayDB, adminDB, workerDB *store.DB
	pools                        []*store.DB // the pools opened, in the order gateway, admin, worker
	guard                        *egress.Guard
	kp                           vault.KeyProvider
	keys                         *vault.Keyring // on kp: what seals, unseals and rewraps data keys
	onUpgradeComplete            func()         // M78 goes to 0 when a keyring first sees the upgrade complete
	tp                           *vault.TransitProvider
	zones                        *limits.Zones
	horizon                      time.Duration
	fetchPrices                  func(ctx context.Context, url string) ([]byte, error)
	keyCache                     *jwks.Cache // the issuer keys of the roles that authenticate tokens
	recognizer                   *recognizerParts
	protection                   *gatewayProtection // of the gateway role
	tokens                       authn.TokenOptions
	resource                     *telemetry.Resource
	sources                      telemetry.Sources
	eventSink                    limits.EventSink // the gateway's writer of limit events; nil without that role
	pending                      func() (time.Time, bool)
	memory                       *limits.Memory // the in-process counters; nil with the shared store or without gateway and worker
	counters                     *counterStore  // the shared store; nil with kind memory or without gateway and worker
	limitsStore                  limits.Store   // what the gateway reserves against
	reconciler                   *limits.Reconciler
	gw                           *gatewayParts
	adm                          *adminParts
	wk                           *workerParts

	modules []module.Module // the modules of the binary, checked by serve
	reg     *registrar      // what the modules registered
	// signals are the meter and the traces, stored once both exist: after the modules are registered.
	signals atomic.Pointer[processSignals]
	// server is stored once it exists, after the metrics whose sources read it.
	server atomic.Pointer[server.Server]
	base   *admin.Base // the kit of the administration API; nil without the admin role

	mu       sync.Mutex
	bound    bool            // bind was called
	ctx      context.Context // the context of the jobs that the signal ends
	survive  context.Context // the context of the jobs that outlive it: never cancelled, only by stop
	names    []string
	jobs     map[string]*job
	survives map[string]bool
	wg       sync.WaitGroup // the jobs the signal ends
}

// newProcess returns the process of the given roles (the zero value is all three). Its jobs run under the
// background context until bind gives it another.
func newProcess(roles config.Roles) *process {
	return &process{
		roles: roles, ctx: context.Background(), survive: context.Background(),
		jobs: map[string]*job{}, survives: map[string]bool{},
	}
}

// bind sets the context the jobs run under: ctx is ended by stopping them (background), survive is not.
func (p *process) bind(ctx, survive context.Context) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ctx, p.survive = ctx, survive
	p.bound = true
}

// isBound reports whether bind was called: from then on a job starts under the process's context.
func (p *process) isBound() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.bound
}

// survives declares jobs that the signal does not end.
func (p *process) survivesSignal(names ...string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, n := range names {
		p.survives[n] = true
	}
}

// has reports whether a job of role r is started by this process.
func (p *process) has(r jobRole) bool {
	return r == jobEvery || p.roles.Has(config.Role(r))
}

// run starts fn as the job name of the role, if the process has that role, and records it.
func (p *process) run(role jobRole, name string, fn func(ctx context.Context)) {
	switch role {
	case jobGateway, jobAdmin, jobWorker, jobEvery:
	default:
		panic(fmt.Sprintf("process.run: job %q has the unknown role %q", name, role))
	}
	if name == "" {
		panic("process.run: a job needs a name")
	}
	if !p.has(role) {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	parent, own := p.ctx, p.survives[name]
	if own {
		parent = p.survive
	}
	ctx, cancel := context.WithCancel(parent)
	j := &job{name: name, cancel: cancel, done: make(chan struct{})}
	p.names = append(p.names, name)
	p.jobs[name] = j
	if !own {
		p.wg.Add(1)
	}
	go func() {
		defer close(j.done)
		if !own {
			defer p.wg.Done()
		}
		fn(ctx)
	}()
}

// started returns the names of the jobs started, in the order of registration.
func (p *process) started() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.names)
}

// wait returns when every started job has returned.
func (p *process) wait() {
	p.mu.Lock()
	all := make([]*job, 0, len(p.jobs))
	for _, n := range p.names {
		all = append(all, p.jobs[n])
	}
	p.mu.Unlock()
	for _, j := range all {
		<-j.done
	}
}

// waitJobs returns when every job the signal ends has returned.
func (p *process) waitJobs() { p.wg.Wait() }

// waitFor is wait for the jobs the signal ends, bounded: false when some job had not returned in d.
func (p *process) waitFor(d time.Duration) bool {
	done := make(chan struct{})
	go func() { p.wg.Wait(); close(done) }()
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-done:
		return true
	case <-t.C:
		return false
	}
}

// stop ends the job name, which survived the signal, and waits for it. A job that was not started is a no-op.
func (p *process) stop(name string) {
	p.mu.Lock()
	j := p.jobs[name]
	p.mu.Unlock()
	if j == nil {
		return
	}
	j.cancel()
	<-j.done
}

// parallel runs the steps at the same time and returns when all have returned: the flush at the end of serve.
func (p *process) parallel(steps ...func()) {
	var wg sync.WaitGroup
	for _, s := range steps {
		wg.Add(1)
		go func() { defer wg.Done(); s() }()
	}
	wg.Wait()
}
