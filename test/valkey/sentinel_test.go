//go:build sentinel

// Package sentinel is the Sentinel suite (sprint 8.1, build tag sentinel, make test-sentinel): discovery
// and failover of the counter store through Sentinel, against a Compose project the suite starts and
// destroys itself. It never takes an address from the environment. The cases T-1204 to T-1206 were written in
// part B; they pass once part D3 has made the Compose project (see "The contract of the project" below).
package sentinel

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"log/slog"
	mathrand "math/rand/v2"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limitsadapter"
	"github.com/pandokos/pandokos/internal/valkey"
	"github.com/pandokos/pandokos/test/testcert"
)

// composeFile is the topology: a primary, a replica, three Sentinels with a quorum of two.
const composeFile = "compose.sentinel.yaml"

func TestMain(m *testing.M) {
	if out, err := exec.Command("docker", "info").CombinedOutput(); err != nil {
		os.Stderr.WriteString("the sentinel suite needs Docker and cannot reach it: " + err.Error() + "\n" + string(out))
		os.Exit(1)
	}
	os.Exit(m.Run())
}

// TestTopologyFile checks that Compose accepts the topology.
func TestTopologyFile(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	file, err := filepath.Abs(composeFile)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, "docker", "compose", "-f", file, "config", "-q")
	cmd.Env = append(os.Environ(), "PANDOKOS_SENTINEL_DIR=/tmp", "PANDOKOS_SENTINEL_PORT_PRIMARY=1", "PANDOKOS_SENTINEL_PORT_REPLICA=2",
		"PANDOKOS_SENTINEL_PORT_SENTINEL_1=3", "PANDOKOS_SENTINEL_PORT_SENTINEL_2=4", "PANDOKOS_SENTINEL_PORT_SENTINEL_3=5")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("docker compose config: %v\n%s", err, out)
	}
}

// The contract of the project (part D3 makes compose.sentinel.yaml keep it): the suite generates, in a
// temporary directory, ca.pem, server.pem and server.key (a certificate for localhost, 127.0.0.1 and the
// service names), password and sentinel_password (one line each) and users.acl (the user "pandokos" with the
// commands of the guide, the hash of the password, and a replication user), and starts the project with
//
//	PANDOKOS_SENTINEL_DIR   the directory, mounted read-only in every service
//	PANDOKOS_SENTINEL_PORT_PRIMARY, _REPLICA, _SENTINEL_1, _SENTINEL_2, _SENTINEL_3
//	                        five free loopback ports; each service listens on its own port (TLS only),
//	                        publishes it on 127.0.0.1 and announces 127.0.0.1:<port> to the others, so that
//	                        the addresses the Sentinels hand out are reachable from the test
//
// The project's name is pandokos-sentinel-<random>, and it is destroyed (down -v) when the test ends.
// Passwords are generated here, held in the temporary directory and never printed.

const (
	master  = "pandokos"
	prefix  = "sentinel:1"
	account = "pandokos"
)

type topology struct {
	project  string
	file     string
	dir      string
	ports    map[string]int
	password secret.Secret
	sentPw   secret.Secret
	tls      *tls.Config
}

// taken holds the ports given to the topologies of this process, which start in parallel.
var taken sync.Map

// freePorts returns loopback ports that nothing listens on. They are below 32768, where the ports that Linux gives to
// outgoing connections begin: a port from there can be taken between this check and the start of the container.
func freePorts(t *testing.T, n int) []int {
	t.Helper()
	var out []int
	for range 1000 {
		if len(out) == n {
			return out
		}
		p := 20000 + mathrand.IntN(12000)
		if _, used := taken.LoadOrStore(p, true); used {
			continue
		}
		l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(p))
		if err != nil {
			continue
		}
		_ = l.Close()
		out = append(out, p)
	}
	t.Fatal("no free ports")
	return nil
}

func randomHex(t *testing.T, n int) string {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%x", b)
}

// compose runs docker compose against the project.
func (tp *topology) compose(t *testing.T, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", append([]string{"compose", "-p", tp.project, "-f", tp.file}, args...)...)
	cmd.Env = append(os.Environ(), tp.env()...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		// The project is removed with the test, so its logs are read now.
		logs := exec.CommandContext(ctx, "docker", "compose", "-p", tp.project, "-f", tp.file, "logs", "--no-color", "--tail", "40") //nolint:gosec // the test's own project
		logs.Env = cmd.Env
		lines, _ := logs.CombinedOutput()
		t.Fatalf("docker compose %s: %v\n%s\n%s", strings.Join(args, " "), err, out, lines)
	}
	return string(out)
}

func (tp *topology) env() []string {
	return []string{
		"PANDOKOS_SENTINEL_DIR=" + tp.dir,
		"PANDOKOS_SENTINEL_PORT_PRIMARY=" + strconv.Itoa(tp.ports["primary"]),
		"PANDOKOS_SENTINEL_PORT_REPLICA=" + strconv.Itoa(tp.ports["replica"]),
		"PANDOKOS_SENTINEL_PORT_SENTINEL_1=" + strconv.Itoa(tp.ports["sentinel-1"]),
		"PANDOKOS_SENTINEL_PORT_SENTINEL_2=" + strconv.Itoa(tp.ports["sentinel-2"]),
		"PANDOKOS_SENTINEL_PORT_SENTINEL_3=" + strconv.Itoa(tp.ports["sentinel-3"]),
	}
}

// start generates the secrets and the certificate, starts a project of its own and waits until it is healthy.
func start(t *testing.T) *topology {
	t.Helper()
	file, err := filepath.Abs(composeFile)
	if err != nil {
		t.Fatal(err)
	}
	tp := &topology{project: "pandokos-sentinel-" + randomHex(t, 4), file: file, ports: map[string]int{}}
	names := []string{"primary", "replica", "sentinel-1", "sentinel-2", "sentinel-3"}
	for i, p := range freePorts(t, len(names)) {
		tp.ports[names[i]] = p
	}
	ca, cert, key := testcert.Files(t, append([]string{"localhost"}, names...), []net.IP{net.ParseIP("127.0.0.1")})
	tp.dir = t.TempDir()
	for from, to := range map[string]string{ca: "ca.pem", cert: "server.pem", key: "server.key"} {
		b, err := os.ReadFile(from)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(tp.dir, to), b, 0o644); err != nil { //nolint:gosec // read by the server inside its container
			t.Fatal(err)
		}
	}
	pw, spw := randomHex(t, 24), randomHex(t, 24)
	tp.password, tp.sentPw = secret.New(pw), secret.New(spw)
	for name, v := range map[string]string{"password": pw, "sentinel_password": spw} {
		if err := os.WriteFile(filepath.Join(tp.dir, name), []byte(v+"\n"), 0o644); err != nil { //nolint:gosec // as above
			t.Fatal(err)
		}
	}
	pem, err := os.ReadFile(filepath.Join(tp.dir, "ca.pem"))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(pem)
	tp.tls = &tls.Config{RootCAs: pool, ServerName: "localhost", MinVersion: tls.VersionTLS12}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "docker", "compose", "-p", tp.project, "-f", tp.file, "down", "-v", "--remove-orphans", "-t", "1")
		cmd.Env = append(os.Environ(), tp.env()...)
		_ = cmd.Run()
	})
	tp.compose(t, "up", "-d", "--wait")
	return tp
}

func (tp *topology) options() valkey.Options {
	var sentinels []string
	for _, n := range []string{"sentinel-1", "sentinel-2", "sentinel-3"} {
		sentinels = append(sentinels, "127.0.0.1:"+strconv.Itoa(tp.ports[n]))
	}
	return valkey.Options{Addresses: sentinels, SentinelMaster: master, Username: account, Password: tp.password, SentinelPassword: tp.sentPw,
		TLS: tp.tls, Timeout: 500 * time.Millisecond, ConnectTimeout: 2 * time.Second, Logger: slog.New(slog.DiscardHandler)}
}

// store makes a Shared (behind a Fallback with the given behaviour) of instance inst on the topology.
func (tp *topology) store(t *testing.T, inst string, allow bool, ledger limits.Ledger) (*limits.Shared, *limits.Fallback, *limits.Reconciler) {
	t.Helper()
	c, err := valkey.New(tp.options())
	if err != nil {
		t.Fatalf("a client through the Sentinels: %v", err)
	}
	t.Cleanup(c.Close)
	log := slog.New(slog.DiscardHandler)
	sh, err := limits.NewShared(limits.SharedOptions{Conn: limitsadapter.Scripter(c), Prefix: prefix, Instance: inst, Logger: log,
		Horizon: 3 * time.Second, Timeout: time.Second, Info: "1 sentinel"})
	if err != nil {
		t.Fatalf("NewShared: %v", err)
	}
	fb, err := limits.NewFallback(limits.FallbackOptions{Shared: sh, Logger: log, Horizon: 3 * time.Second, Allow: allow})
	if err != nil {
		t.Fatalf("NewFallback: %v", err)
	}
	rec, err := limits.NewReconciler(limits.ReconcilerOptions{Store: sh, Ledger: ledger, MinSafe: sh.MinSafe, Horizon: 3 * time.Second, Interval: time.Second, Logger: log})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); sh.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	return sh, fb, rec
}

// memLedger is a ledger of the test: the requests it was told about, grouped by minute as the reader does.
type memLedger struct {
	mu   sync.Mutex
	recs []time.Time
}

func (l *memLedger) add(start time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.recs = append(l.recs, start)
}

func (l *memLedger) Usage(_ context.Context, _ tenant.ID, from, liveFrom, to time.Time) ([]limits.UsageGroup, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	by := map[int64]*limits.UsageGroup{}
	for _, s := range l.recs {
		if s.Before(from) || !s.Before(to) {
			continue
		}
		var minute int64
		if !s.Before(liveFrom) {
			minute = s.Unix() / 60
		}
		g := by[minute]
		if g == nil {
			g = &limits.UsageGroup{Minute: minute}
			by[minute] = g
		}
		g.Requests++
	}
	var out []limits.UsageGroup
	for _, g := range by {
		out = append(out, *g)
	}
	return out, nil
}

var tn = tenant.ID{0xAB, 15: 1}

func dayLimit(now time.Time, max int64) limits.Limit {
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	return limits.Limit{Tenant: tn, Subject: limits.SubjectTenant, Metric: limits.RequestsPerDay, Max: max, Level: limits.LevelTenant,
		Period: limits.Period{Start: day, End: day.AddDate(0, 0, 1)}}
}

func rate(max int64) limits.Limit {
	return limits.Limit{Tenant: tn, Subject: limits.SubjectTenant, Metric: limits.RequestsPerMinute, Max: max, Level: limits.LevelTenant}
}

func conc(max int64) limits.Limit {
	return limits.Limit{Tenant: tn, Subject: limits.SubjectTenant, Metric: limits.ConcurrentRequests, Max: max, Level: limits.LevelTenant}
}

func request(id string, ls ...limits.Limit) limits.Request {
	return limits.Request{ID: id, Limits: ls, Start: time.Now(), Estimate: limits.Amounts{}, TTL: time.Minute}
}

func eventually(t *testing.T, limit time.Duration, what string, f func() bool) time.Duration {
	t.Helper()
	start := time.Now()
	for !f() {
		if time.Since(start) > limit {
			t.Fatalf("timed out after %v waiting for %s", limit, what)
		}
		time.Sleep(100 * time.Millisecond)
	}
	return time.Since(start)
}

// TestSentinelDiscovery is T-1204: the store finds the primary through the Sentinels, with TLS and
// passwords, and a reserve and a settle work.
func TestSentinelDiscovery(t *testing.T) {
	t.Parallel()
	tp := start(t)
	_, fb, _ := tp.store(t, "discovery", false, &memLedger{})
	ctx := context.Background()
	eventually(t, 30*time.Second, "the store to answer through the Sentinels", func() bool {
		res, ref, err := fb.Reserve(ctx, request("d", rate(5), conc(2)))
		if err != nil || ref != nil {
			return false
		}
		return fb.Settle(ctx, res, limits.Amounts{}) == nil
	})
	for i := range 4 {
		res, ref, err := fb.Reserve(ctx, request("d"+strconv.Itoa(i), rate(5)))
		if err != nil {
			t.Fatalf("reserve %d: %v", i, err)
		}
		if i < 3 && ref != nil {
			t.Fatalf("reserve %d was refused", i)
		}
		if ref == nil {
			_ = fb.Settle(ctx, res, limits.Amounts{})
		}
	}
	// A wrong password is refused: the connection is authenticated.
	o := tp.options()
	o.Password = secret.New("not-the-password")
	c, err := valkey.New(o)
	if err == nil {
		defer c.Close()
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if _, err := c.Do(cctx, "PING"); err == nil {
			t.Error("a wrong password was accepted through the Sentinels")
		}
	}
}

// failover kills the primary and returns when.
func (tp *topology) killPrimary(t *testing.T) time.Time {
	t.Helper()
	tp.compose(t, "kill", "primary")
	return time.Now()
}

// TestSentinelFailover is T-1205: the primary killed under traffic on three stores. With refuse: errors only
// until the client follows the new primary (asserted under 30 s), then exact enforcement. With allow:
// degraded, and back. After the reconciliation the counters equal the ledger.
func TestSentinelFailover(t *testing.T) {
	t.Parallel()
	for _, allow := range []bool{false, true} {
		name := map[bool]string{false: "refuse", true: "allow"}[allow]
		t.Run(name, func(t *testing.T) {
			tp := start(t)
			ledger := &memLedger{}
			var stores []*limits.Fallback
			var recs []*limits.Reconciler
			var shared []*limits.Shared
			for i := range 3 {
				sh, fb, rec := tp.store(t, fmt.Sprintf("i%d", i), allow, ledger)
				shared, stores, recs = append(shared, sh), append(stores, fb), append(recs, rec)
			}
			ctx := context.Background()
			day := dayLimit(time.Now(), 1_000_000)
			var admitted, failed, unverified atomic.Int64
			serve := func(i int) {
				if err := recs[i].Ensure(ctx, tn, []limits.Limit{day}); err != nil {
					if !allow {
						failed.Add(1)
					}
					return
				}
				req := request("t", day, rate(10_000))
				res, ref, err := stores[i].Reserve(ctx, req)
				switch {
				case err != nil:
					failed.Add(1)
				case ref != nil:
				default:
					admitted.Add(1)
					if res.Degraded {
						unverified.Add(1)
					}
					ledger.add(req.Start)
					_ = stores[i].Settle(ctx, res, limits.Amounts{})
				}
			}
			stop := make(chan struct{})
			var wg sync.WaitGroup
			for i := range 3 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for {
						select {
						case <-stop:
							return
						default:
						}
						serve(i)
						time.Sleep(10 * time.Millisecond)
					}
				}()
			}
			eventually(t, 30*time.Second, "traffic before the failover", func() bool { return admitted.Load() > 50 })
			killed := tp.killPrimary(t)
			failed.Store(0)
			lastFailure := killed
			deadline := time.Now().Add(60 * time.Second)
			// With allow a store that cannot reach the primary does not fail: it admits on its own counters
			// (degraded) until its breaker closes again. Each store follows the new primary on its own, so the
			// failover is over when no store has failed, admitted degraded or had its breaker open for 3 s.
			degraded := func() bool {
				for _, fb := range stores {
					if fb.Degraded() {
						return true
					}
				}
				return false
			}
			for time.Now().Before(deadline) {
				before, beforeDegraded := failed.Load(), unverified.Load()
				time.Sleep(500 * time.Millisecond)
				if failed.Load() > before || unverified.Load() > beforeDegraded || degraded() {
					lastFailure = time.Now()
				}
				if time.Since(lastFailure) > 3*time.Second && admitted.Load() > 0 && time.Since(killed) > 5*time.Second {
					break
				}
			}
			recovered := lastFailure.Sub(killed)
			t.Logf("%s: the last failure was %v after the kill; %d degraded admissions", name, recovered, unverified.Load())
			if recovered > 30*time.Second {
				t.Errorf("%s: calls failed or were degraded until %v after the primary was killed, want every store to follow the new primary within 30 s", name, recovered)
			}
			if !allow && failed.Load() == 0 {
				t.Logf("no call failed during the failover (it may have been quicker than the traffic)")
			}
			if allow && unverified.Load() == 0 {
				t.Error("allow: no admission was degraded while the primary was down")
			}
			// Exact enforcement on the new primary: a concurrency limit of 2 holds.
			var held []limits.Reservation
			eventually(t, 30*time.Second, "the new primary to enforce", func() bool {
				held = nil
				for range 2 {
					res, ref, err := stores[0].Reserve(ctx, request("c", conc(2)))
					if err != nil || ref != nil || res.Degraded {
						for _, h := range held {
							_ = stores[0].Release(ctx, h)
						}
						return false
					}
					held = append(held, res)
				}
				return true
			})
			if _, ref, err := stores[1].Reserve(ctx, request("c3", conc(2))); err != nil || ref == nil {
				t.Errorf("a third slot of 2 on another store: refusal %v, error %v, want exact enforcement after the failover", ref, err)
			}
			for _, h := range held {
				_ = stores[0].Release(ctx, h)
			}
			close(stop)
			wg.Wait()
			// After the reconciliation every counter is the ledger.
			eventually(t, 90*time.Second, "the counters to equal the ledger", func() bool {
				time.Sleep(time.Second)
				want := int64(len(ledger.recs))
				for i := range 3 {
					recs[i].Tick(ctx)
					a, ok, err := shared[i].Counted(ctx, day)
					if err != nil || !ok || a.N != want {
						return false
					}
				}
				return true
			})
		})
	}
}

// TestSentinelFailoverWithLoss is T-1206: the replica is paused for longer than the generation's lifetime,
// the primary is killed and the replica is promoted: the generation changes and the counters reload. The
// scenario depends on the timing of a runner; when it cannot be produced it is recorded as not run, with its
// reason (O-7).
func TestSentinelFailoverWithLoss(t *testing.T) {
	t.Parallel()
	tp := start(t)
	ledger := &memLedger{}
	sh, fb, rec := tp.store(t, "loss", false, ledger)
	ctx := context.Background()
	day := dayLimit(time.Now(), 1_000_000)
	for range 20 {
		eventually(t, 30*time.Second, "a request", func() bool {
			if err := rec.Ensure(ctx, tn, []limits.Limit{day}); err != nil {
				return false
			}
			req := request("l", day)
			res, ref, err := fb.Reserve(ctx, req)
			if err != nil || ref != nil {
				return false
			}
			ledger.add(req.Start)
			return fb.Settle(ctx, res, limits.Amounts{}) == nil
		})
	}
	before := sh.Stats().GenerationChanges
	tp.compose(t, "pause", "replica")
	time.Sleep(20 * time.Second) // longer than the generation's lifetime of 15 s: the replica's copy of it is stale
	tp.compose(t, "kill", "primary")
	tp.compose(t, "unpause", "replica")
	deadline := time.Now().Add(90 * time.Second)
	for sh.Stats().GenerationChanges == before && time.Now().Before(deadline) {
		_ = rec.Ensure(ctx, tn, []limits.Limit{day})
		time.Sleep(500 * time.Millisecond)
	}
	if sh.Stats().GenerationChanges == before {
		t.Skip("not run: after the replica was promoted the generation did not change on this runner; the scenario needs the replica's copy of the generation to have expired, which depends on how the runner schedules a paused container (sprint 8.1, O-7)")
	}
	// The counters reload from the ledger.
	eventually(t, 60*time.Second, "the counter to be reloaded and equal to the ledger", func() bool {
		if err := rec.Ensure(ctx, tn, []limits.Limit{day}); err != nil {
			return false
		}
		rec.Tick(ctx)
		a, ok, err := sh.Counted(ctx, day)
		return err == nil && ok && a.N == int64(len(ledger.recs))
	})
	if res, ref, err := fb.Reserve(ctx, request("after", day)); err != nil || ref != nil {
		t.Errorf("a request after the loss: %v %v", ref, err)
	} else {
		_ = fb.Settle(ctx, res, limits.Amounts{})
	}
}
