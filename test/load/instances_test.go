//go:build load

package load_test

// Three processes of Pandokos that share one Valkey and reach PostgreSQL through PgBouncer, with a driver that goes
// round them. One has every role and two have the gateway role, which serves inference. It measures whether a limit holds exactly across them, what 1,000 calls a second take of each, and what the counters
// of an active tenant weigh in Valkey.

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/valkey"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/load/drive"
	"github.com/pandokos/pandokos/test/load/report"
	"github.com/pandokos/pandokos/test/valkeytest"
)

const (
	// The rule of the tenants whose admitted calls are counted: more calls than this are sent.
	exactLimit = 200
	// The rule of thumb of docs/operations/replicas.md for the bytes of one active tenant: 500, and 130 a rate window,
	// 800 a period counter and 660 a reservation in flight.
	baseBytes, windowBytes, periodBytes = 500, 130, 800
)

// nineCounters are a limit on the requests in flight, two rate windows and six period counters.
func nineCounters() (rules []ruleSpec, windows, periods int) {
	const many = 1_000_000_000
	rules = []ruleSpec{{"tenant", "concurrent_requests", manyInFlight}, {"tenant", "requests_per_minute", many}, {"tenant", "tokens_per_minute", manyTokens},
		{"tenant", "requests_per_day", many}, {"tenant", "requests_per_month", many}, {"tenant", "tokens_per_day", manyTokens},
		{"tenant", "tokens_per_month", manyTokens}, {"key", "requests_per_day", many}, {"key", "requests_per_month", many}}
	return rules, 2, 6
}

// poolSize is default_pool_size of the PgBouncer of the bench, from its configuration file.
func poolSize(t *testing.T, root string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, "test", "load", "pgbouncer.ini"))
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(b)) {
		if name, value, ok := strings.Cut(line, "="); ok && strings.TrimSpace(name) == "default_pool_size" {
			return strings.TrimSpace(value)
		}
	}
	t.Fatal("the configuration of PgBouncer has no default_pool_size")
	return ""
}

// ruleSpec is one limit rule to give to every tenant: on the tenant, its service account or its key.
type ruleSpec struct {
	subject, metric string
	value           int64
}

// seedRules writes the rules with the triggers off: they are read at the first call of a tenant, so the processes must
// not have served the tenants before.
func (w *world) seedRules(t *testing.T, tenants []seededTenant, rules ...ruleSpec) {
	t.Helper()
	ctx := context.Background()
	tids, accounts, keys := make([]string, len(tenants)), make([]string, len(tenants)), make([]string, len(tenants))
	for i, s := range tenants {
		tids[i], accounts[i], keys[i] = s.id.String(), s.sa, s.keyRow
	}
	tx, err := w.db.Super(t).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL session_replication_role = replica"); err != nil {
		t.Fatal(err)
	}
	for _, r := range rules {
		if _, err := tx.Exec(ctx, `INSERT INTO pandokos.limit_rule (tenant_id, subject_kind, service_account_id, virtual_key_id, metric, limit_value)
			SELECT u.t, $4::text, CASE WHEN $4::text = 'service_account' THEN u.a END, CASE WHEN $4::text = 'key' THEN u.k END, $5::text, $6::bigint
			  FROM unnest($1::uuid[], $2::uuid[], $3::uuid[]) AS u(t, a, k)`, tids, accounts, keys, r.subject, r.metric, r.value); err != nil {
			t.Fatalf("rule %s of the %s: %v", r.metric, r.subject, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func threeInstances(t *testing.T, x *experiment) {
	small, large := 1000, 10000
	if x.short {
		small, large = 100, 200
	}
	store := valkeytest.New(t)
	w := x.world(t, worldOptions{env: store.Env(store.Addr())})
	exactDay, exactMinute := 3, 3
	if x.short {
		exactDay, exactMinute = 1, 1
	}
	// The first sweep of the worker over the active tenants takes longer than the wait of the other experiments.
	w.quietWait = 10 * time.Minute
	tenants := w.seed(t, exactDay+exactMinute+1+large, w.localKeys(t))
	exact, warm, active := tenants[:exactDay+exactMinute], tenants[exactDay+exactMinute], tenants[exactDay+exactMinute+1:]
	rules, windows, periods := nineCounters()
	w.seedRules(t, active, rules...)
	w.seedRules(t, exact[:exactDay], ruleSpec{"tenant", "requests_per_day", exactLimit})
	w.seedRules(t, exact[exactDay:], ruleSpec{"tenant", "requests_per_minute", exactLimit})

	pooler := os.Getenv(dbtest.EnvPoolerAddr)
	if pooler == "" {
		t.Fatal("no PgBouncer: make load-up")
	}
	// Behind a pooler in transaction mode the listener of notifications needs the server itself.
	// The rollup of usage is run at the longest interval it may have: it is not part of this measure.
	w.inst.Env = append(w.inst.Env, "PANDOKOS_REPORTS_ROLLUP_INTERVAL=1h", "PANDOKOS_DATABASE_ADDRESS="+pooler,
		"PANDOKOS_DATABASE_DIRECT_ADDRESS="+net.JoinHostPort(w.db.Host, strconv.Itoa(w.db.Port)))
	w.restart(t)
	processes := []string{w.through()}
	for range 2 {
		p := w.inst.Serve(t, "--role", "gateway")
		p.Ready(t)
		w.more = append(w.more, p)
		processes = append(processes, p.Scheme+"://"+p.Inference+"/openai/v1/chat/completions")
	}
	body := chat(text2KB, false)
	for _, address := range processes {
		w.awaitStatus(t, address, warm.key)
	}
	config := map[string]string{"limits.store.kind": "valkey",
		"instances":               "3: one with every role (gateway, admin, worker), two with --role gateway",
		"reports.rollup_interval": "1h",
		"pooler":                  "PgBouncer, transactions, default_pool_size " + poolSize(t, x.root)}

	// The calls that a rule admits, over the three processes. The rate is over a sliding minute, and the run is shorter.
	sh := calls(100, 5*time.Second)
	sh.warmup = 0
	sh = w.scaled(sh)
	for i, tn := range exact {
		metric := "requests_per_day"
		if i >= exactDay {
			metric = "requests_per_minute"
		}
		var c []drive.Caller
		for _, address := range processes {
			c = append(c, caller(address, tn.key, body))
		}
		w.run(t, sh, setup{variant: fmt.Sprintf("a rule of %d %s", exactLimit, metric), config: config, expect: []string{"status 429"},
			callers: same(c), after: func(_ int, reports []string) { exactness(t, x, metric, reports) }}, i)
	}

	info := func(section, field string) float64 { return valkeyInfo(t, store, section, field) }
	memory := info("memory", "used_memory")
	dataset := info("memory", "used_memory_dataset")
	header := []string{"Active tenants", "Calls a second offered", "Run", "Calls a second that succeeded", "Failed", "CPU of Valkey (s of CPU a second)",
		"used_memory without active tenants", "used_memory", "Bytes of used_memory for each active tenant", "of used_memory_dataset",
		"Bytes of its keys for each active tenant", "Formula (w, p, r)", "used_memory over formula", "Keys over formula",
		"Refused at once, before the limits", "Refused after a wait, before the limits", "Refused at the limits, no answer of the counter store"}
	// With no call in flight there is no reservation.
	formula := baseBytes + windowBytes*windows + periodBytes*periods
	// A process keeps what it read of a tenant for 30 seconds. With the larger number of tenants and three processes, a
	// tenant comes back to a process later than that at every rate here: each call reads everything again.
	rates := map[int][]float64{small: {200, 500, 1000}, large: {100, 200, 400}}
	for _, size := range []int{small, large} {
		// Each tenant at each process in turn: three times the tenants, as their number is not a multiple of three.
		c := make([]drive.Caller, 3*size)
		for i := range c {
			c[i] = caller(processes[i%3], active[i%size].key, body)
		}
		if r := burst(t, nil, c[:size], 32); r.failed() > 0 {
			t.Errorf("the first call of each of %d tenants: %v", size, r.failures)
		}
		for _, rate := range rates[size] {
			setups := []setup{{variant: fmt.Sprintf("through three instances, %d active tenants", size), config: config}}
			if size == small {
				direct := seededCallers(body, active[:size], w.direct())
				setups = append([]setup{{variant: "direct", callers: same(direct)}}, setups...)
			}
			load := calls(rate, 30*time.Second)
			var sampled func() []report.Reading
			s := &setups[len(setups)-1]
			s.callers = same(c)
			var logged []int
			s.before = func() {
				logged = logged[:0]
				for _, p := range append([]*instance.Process{w.proc}, w.more...) {
					logged = append(logged, len(p.Stderr.String()))
				}
				sampled = sampleValkeyCPU(t, store)
			}
			duration := w.scaled(load).duration
			s.after = func(run int, reports []string) {
				used, data := info("memory", "used_memory"), info("memory", "used_memory_dataset")
				readings := sampled()
				if len(reports) != 1 {
					return
				}
				r, err := report.Read(reports[0])
				if err != nil {
					t.Fatal(err)
				}
				from, to, err := r.LoadWindow()
				if err != nil {
					t.Fatal(err)
				}
				busy := report.PerSecond(readings, from, to)
				each := (used - memory) / float64(size)
				// What only the keys of this installation weigh: nothing of the connections or of other users of the server.
				keys := float64(valkeyKeyBytes(t, store)) / float64(size)
				var why refusals
				for i, p := range append([]*instance.Process{w.proc}, w.more...) {
					why.add(p.Stderr.String()[logged[i]:])
				}
				x.table(t, "memory", header, []string{strconv.Itoa(size), strconv.FormatFloat(rate, 'f', 0, 64), strconv.Itoa(run + 1),
					fmt.Sprintf("%.0f", float64(r.Calls.Measured-r.Calls.Failed)/duration.Seconds()), strconv.FormatInt(r.Calls.Failed, 10),
					fmt.Sprintf("%.3f", busy), fmt.Sprintf("%.0f", memory), fmt.Sprintf("%.0f", used), fmt.Sprintf("%.0f", each),
					fmt.Sprintf("%.0f", (data-dataset)/float64(size)), fmt.Sprintf("%.0f", keys), fmt.Sprintf("%d (%d, %d, 0)", formula, windows, periods),
					fmt.Sprintf("%.2f", each/float64(formula)), fmt.Sprintf("%.2f", keys/float64(formula)),
					strconv.Itoa(why.atOnce), strconv.Itoa(why.waited), strconv.Itoa(why.store)})
			}
			w.measure(t, load, setups...)
		}
	}
}

// refusals counts the calls that a process answered 503, by where they stopped, from the lines of its log. Before
// the limits a call is refused at once when more first calls arrived than the database serves, or after it waited
// for its turn or for its reads. At the limits it is refused when the counter store does not answer.
type refusals struct{ atOnce, waited, store int }

// A call refused at once took less than this.
const refusedAtOnce = 100 // ms

var loggedDuration = regexp.MustCompile(`"duration_ms":(\d+)`)

func (r *refusals) add(log string) {
	for line := range strings.SplitSeq(log, "\n") {
		if !strings.Contains(line, `"msg":"request"`) || !strings.Contains(line, `"status":503`) {
			continue
		}
		ms := 0
		if m := loggedDuration.FindStringSubmatch(line); m != nil {
			ms, _ = strconv.Atoi(m[1])
		}
		switch {
		case strings.Contains(line, `"limit_state":"unverified"`):
			r.store++
		case ms < refusedAtOnce:
			r.atOnce++
		default:
			r.waited++
		}
	}
}

// exactness holds the calls that were admitted against the rule. A call admitted over the limit fails the experiment.
func exactness(t *testing.T, x *experiment, metric string, reports []string) {
	t.Helper()
	if len(reports) != 1 {
		return
	}
	r, err := report.Read(reports[0])
	if err != nil {
		t.Fatal(err)
	}
	var refused, other int64
	for kind, n := range r.Failures {
		if strings.HasPrefix(kind, "status 429") {
			refused += n
		} else {
			other += n
		}
	}
	admitted := r.Calls.Sent - refused - other
	x.table(t, "limits", []string{"Metric", "Rule", "Sent", "Admitted", "Refused (429)", "Other failures"},
		[]string{metric, strconv.Itoa(exactLimit), strconv.FormatInt(r.Calls.Sent, 10), strconv.FormatInt(admitted, 10),
			strconv.FormatInt(refused, 10), strconv.FormatInt(other, 10)})
	switch {
	case admitted > exactLimit:
		t.Errorf("A LIMIT WAS PASSED: %d calls admitted over three processes under a rule of %d %s", admitted, exactLimit, metric)
	case other == 0 && r.Calls.Sent > exactLimit && admitted != exactLimit:
		t.Errorf("%d calls admitted under a rule of %d %s: the sum is not the rule", admitted, exactLimit, metric)
	}
}

// valkeyInfo is one numeric field of INFO of the server, which holds the keys of every user of it.
func valkeyInfo(t *testing.T, store *valkeytest.Server, section, field string) float64 {
	t.Helper()
	n, err := infoField(store.Admin(t), section, field)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func infoField(c *valkey.Client, section, field string) (float64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	r, err := c.Do(ctx, "INFO", section)
	if err != nil {
		return 0, err
	}
	for line := range strings.Lines(r.Str) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), field+":"); ok {
			return strconv.ParseFloat(v, 64)
		}
	}
	return 0, fmt.Errorf("INFO %s has no %s", section, field)
}

// sampleValkeyCPU reads the CPU time of the server each second until the returned function is called.
func sampleValkeyCPU(t *testing.T, store *valkeytest.Server) func() []report.Reading {
	t.Helper()
	c := store.Admin(t)
	stop, done := make(chan struct{}), make(chan struct{})
	var readings []report.Reading
	go func() {
		defer close(done)
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			sys, errSys := infoField(c, "cpu", "used_cpu_sys")
			user, errUser := infoField(c, "cpu", "used_cpu_user")
			if errSys == nil && errUser == nil {
				readings = append(readings, report.Reading{At: time.Now(), Value: sys + user})
			}
			select {
			case <-stop:
				return
			case <-tick.C:
			}
		}
	}()
	return func() []report.Reading {
		close(stop)
		<-done
		return readings
	}
}

// valkeyKeyBytes adds MEMORY USAGE of every key of the installation.
func valkeyKeyBytes(t *testing.T, store *valkeytest.Server) (bytes int64) {
	t.Helper()
	c := store.Admin(t)
	do := func(args ...string) valkey.Reply {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		r, err := c.Do(ctx, args...)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	for cursor := "0"; ; {
		r := do("SCAN", cursor, "MATCH", store.Prefix()+":*", "COUNT", "1000")
		if len(r.Array) != 2 {
			t.Fatal("unexpected answer of SCAN")
		}
		for _, k := range r.Array[1].Array {
			// A key that has expired since the scan answers nothing and counts 0.
			bytes += do("MEMORY", "USAGE", k.Str, "SAMPLES", "0").Int
		}
		if cursor = r.Array[0].Str; cursor == "0" {
			return bytes
		}
	}
}
