//go:build upgrade

package upgrade

import (
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/topology"
)

// pair is an older and a newer build of the product, as the rolling upgrade tests take them (sprint 8.2,
// section 5.9, "Two pairs of binaries"): old runs the installation, new is what it is upgraded to.
type pair struct {
	name     string
	old, new func(testing.TB) instance.Binary
}

var reHeader = regexp.MustCompile(`^-- pandokos:compatible-from (\d+)$`)

// compatibleFrom is the K of the header of the migration file with the id, 0 when it has none.
func compatibleFrom(tb testing.TB, id string) int {
	tb.Helper()
	var b []byte
	for _, dir := range migrationDirs(tb) {
		var err error
		if b, err = os.ReadFile(filepath.Join(dir, id+".sql")); err == nil {
			break
		}
		if !errors.Is(err, fs.ErrNotExist) {
			tb.Fatal(err)
		}
	}
	if b == nil {
		tb.Fatalf("the migration %s is in no directory of the tree", id)
	}
	first, _, _ := strings.Cut(string(b), "\n")
	if m := reHeader.FindStringSubmatch(first); m != nil {
		k, _ := strconv.Atoi(m[1])
		return k
	}
	return 0
}

// pairs selects the pairs the compatibility and rolling tests run on: always this tree against its next-schema
// build, and the release pinned in PREVIOUS against this tree when the pinned binary needs schema 18 or later
// (it has the mechanism) and every migration of the tree above its version declares a K it satisfies. With the
// v0.7 pin the second pair is absent, because the upgrade to v1.0.0 does not roll (TestRealPairDoesNotRoll),
// and the test says so.
func pairs(tb testing.TB) []pair {
	tb.Helper()
	ps := []pair{{name: "synthetic", old: func(tb testing.TB) instance.Binary { return instance.Build(tb) }, new: instance.Next}}
	prev := neededVersion(tb, instance.Previous(tb))
	rolls := prev >= 18
	for _, id := range treeMigrations(tb) {
		if v := migrationVersion(tb, id); v > prev && (compatibleFrom(tb, id) == 0 || compatibleFrom(tb, id) > prev) {
			rolls = false
		}
	}
	if !rolls {
		tb.Logf("no real pair: the pinned release needs schema %d, or a migration above it does not declare it", prev)
		return ps
	}
	return append(ps, pair{name: "real", old: instance.Previous, new: func(tb testing.TB) instance.Binary { return instance.Build(tb) }})
}

// jobEnv shortens the intervals of the jobs so that each runs within a test.
// The shortest the configuration accepts is 10s for each of the three jobs, and the event relay has an
// interval of its own; there is no interval for the retention of events.
var jobEnv = []string{"PANDOKOS_REPORTS_ROLLUP_INTERVAL=10s", "PANDOKOS_TENANT_DELETION_INTERVAL=10s", "PANDOKOS_EVENTS_RELAY_INTERVAL=100ms",
	"PANDOKOS_LIMITS_RECONCILE_INTERVAL=10s"}

// hook starts a destination of events and returns its URL and how many events it received.
func hook(tb testing.TB) (url string, received func() int) {
	tb.Helper()
	var n atomic.Int64
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		n.Add(1)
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
	return "http://localhost:" + port + "/hook", func() int { return int(n.Load()) }
}

// call sends one completion, plain or streamed, to base and returns the status and whether the answer is whole.
func call(base, key, model string, stream bool) (status int, whole bool, err error) {
	body := `{"model":"` + model + `","messages":[{"role":"user","content":"call"}]`
	if stream {
		body += `,"stream":true`
	}
	req, err := http.NewRequest(http.MethodPost, base+"/openai/v1/chat/completions", strings.NewReader(body+"}"))
	if err != nil {
		return 0, false, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 40 * time.Second}).Do(req)
	if err != nil {
		return 0, false, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, false, err
	}
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, true, nil
	}
	if stream {
		return resp.StatusCode, strings.Contains(string(b), "data: [DONE]"), nil
	}
	return resp.StatusCode, strings.Contains(string(b), `"choices"`), nil
}

// readiness polls /readyz of the listeners each 200 ms until stopped and counts the answers that are not 200.
type readiness struct {
	stop    chan struct{}
	wg      sync.WaitGroup
	mu      sync.Mutex
	notOK   []string
	checked int
}

func watchReady(addrs func() []string) *readiness {
	r := &readiness{stop: make(chan struct{})}
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		for {
			select {
			case <-r.stop:
				return
			case <-time.After(200 * time.Millisecond):
			}
			for _, a := range addrs() {
				resp, err := http.Get("http://" + a + "/readyz")
				r.mu.Lock()
				r.checked++
				switch {
				case err != nil: // a process that is being replaced is not listening: that is for the load balancer
				case resp.StatusCode != http.StatusOK:
					r.notOK = append(r.notOK, a+" "+strconv.Itoa(resp.StatusCode))
				}
				r.mu.Unlock()
				if err == nil {
					resp.Body.Close()
				}
			}
		}
	}()
	return r
}

func (r *readiness) finish() (checked int, notOK []string) {
	close(r.stop)
	r.wg.Wait()
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.checked, append([]string(nil), r.notOK...)
}

// TestOldBinaryOnNewSchema is T-1262, the dynamic layer of section 5.9: the older binary, as gateway, admin and
// worker processes with short job intervals, runs a scenario (administration, inference plain and streamed, a
// quota reached, the rollup and an event delivery) on the schema of the newer one. No call fails, no log line
// has level error, and /readyz of the processes never answers 503. Run on the synthetic pair and, when it
// exists, the real one.
func TestOldBinaryOnNewSchema(t *testing.T) {
	for _, p := range pairs(t) {
		t.Run(p.name, func(t *testing.T) {
			w := topology.NewMigratedBy(t, p.old(t))
			w.Start("admin", jobEnv...)
			w.Catalogue()
			w.Start("worker", jobEnv...)
			w.Start("gateway", jobEnv...)
			newer := p.new(t).WithCanaries(w.Inst.Canaries)
			code, out, errs := newer.Run(t, w.Inst.Env, "migrate", "--rolling-only")
			if code != 0 {
				t.Fatalf("migrate --rolling-only by the newer binary: exit %d\n%s%s", code, out, errs)
			}
			procs := func() []string {
				var a []string
				for _, x := range append(append(w.Gateways(), w.Admin()), w.Worker(0)) {
					a = append(a, x.Health)
				}
				return a
			}
			ready := watchReady(procs)

			gw := w.Gateways()[0]
			base := "http://" + gw.Inference
			tn, quota := w.AddTenant("old-on-new"), w.AddTenant("old-on-new-quota")
			w.SetLimit(quota, "requests_per_day", 6)
			url, received := hook(t)
			w.CLI(tn.Admin, "event-destination", "create", "--tenant", tn.ID, "--url", url, "old-on-new-hook")
			for _, args := range [][]string{{"tenant", "list"}, {"key", "list", "--tenant", tn.ID}, {"limit", "list", "--tenant", tn.ID}, {"usage", "list", "--tenant", tn.ID}} {
				key := tn.Admin
				if args[0] == "tenant" {
					key = w.Inst.PlatformKey
				}
				w.CLI(key, args...)
			}
			for i := range 12 {
				st, whole, err := call(base, tn.Key, fakeprovider.ModelBasic, i%2 == 1)
				if err != nil || st != http.StatusOK || !whole {
					t.Fatalf("call %d on the newer schema: status %d whole %v err %v", i, st, whole, err)
				}
			}
			ok, refused := 0, 0
			for i := range 10 {
				st, _, err := call(base, quota.Key, fakeprovider.ModelBasic, i%2 == 1)
				switch {
				case err != nil:
					t.Fatalf("quota call %d: %v", i, err)
				case st == http.StatusOK:
					ok++
				case st == http.StatusTooManyRequests:
					refused++
				default:
					t.Fatalf("quota call %d: status %d", i, st)
				}
			}
			if ok != 6 || refused != 4 {
				t.Errorf("a quota of 6 admitted %d and refused %d of 10", ok, refused)
			}
			testutil.Eventually(t, 60*time.Second, "the rollup to equal the ledger", func() bool { return w.Requests(tn) == 12 })
			testutil.Eventually(t, 60*time.Second, "an event to be delivered", func() bool { return received() > 0 })
			if got := fixture.SumField(w.CLI(tn.Admin, "usage", "report", "--tenant", tn.ID, "--month", time.Now().UTC().Format("2006-01"), "-o", "json"), "requests_ok"); got != 12 {
				t.Errorf("the report holds %d successful requests, want 12", got)
			}

			checked, notOK := ready.finish()
			if checked == 0 {
				t.Error("readiness was never checked")
			}
			if len(notOK) > 0 {
				t.Errorf("/readyz did not answer 200: %v", notOK)
			}
			for _, x := range append(append(w.Gateways(), w.Admin()), w.Worker(0)) {
				for _, line := range strings.Split(x.Stdout.String(), "\n") {
					if strings.Contains(line, `"level":"ERROR"`) {
						t.Errorf("a line of level error on the newer schema: %.300s", line)
					}
				}
			}
		})
	}
}
