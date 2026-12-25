//go:build load

package load_test

// The experiments on large data sets, "make load-data". The data are made in SQL (test/load/seed) or by the code of
// the product, and each experiment has a limit of time: over it, it stops and its figure says "more than".

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/test/load/hist"
	"github.com/pandokos/pandokos/test/load/report"
	"github.com/pandokos/pandokos/test/testutil"
)

// dataExperiments are the experiments of "make load-data", in the order they run. A new one is a line here, a function
// that takes the experiment, and a row in test/load/README.md.
var dataExperiments = []struct {
	name string
	run  func(*testing.T, *experiment)
}{
	{"one-tenant-writers", oneTenantWriters},
	{"event-relay", eventRelay},
	{"audit-chain", auditChain},
	{"year-of-usage", yearOfUsage}, // the largest data set last
}

// TestLoadData runs the experiments that X names (all without it). It asserts no time.
func TestLoadData(t *testing.T) {
	var known, chosen []string
	for _, e := range dataExperiments {
		known = append(known, e.name)
	}
	for name := range strings.SplitSeq(os.Getenv("X"), ",") {
		if name = strings.TrimSpace(name); name == "" {
			continue
		}
		if !slices.Contains(known, name) {
			t.Fatalf("no experiment %q: there are %s", name, strings.Join(known, ", "))
		}
		chosen = append(chosen, name)
	}
	s := newSuite(t)
	for _, e := range dataExperiments {
		if len(chosen) > 0 && !slices.Contains(chosen, e.name) {
			continue
		}
		t.Run(e.name, func(t *testing.T) {
			x := &experiment{suite: s, name: e.name}
			defer x.summarize(t)
			e.run(t, x)
		})
	}
	t.Logf("reports in %s", s.out)
}

// shortRows is the size of a data set of the short form, which proves that an experiment runs and is not a figure.
const shortRows = 100_000

// rows is the size of a data set: def, or the value of ROWS; the short form takes at most shortRows.
func (e *experiment) rows(t *testing.T, def int) int {
	t.Helper()
	n := def
	if v := os.Getenv("ROWS"); v != "" {
		var err error
		if n, err = strconv.Atoi(v); err != nil || n < 1 {
			t.Fatalf("ROWS=%q is not a number of rows", v)
		}
	}
	if e.short {
		n = min(n, shortRows)
	}
	return n
}

// limit is the time an experiment may take.
func limit(t *testing.T, d time.Duration) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	t.Cleanup(cancel)
	return ctx
}

// record is the report of one setup of a data experiment while it is filled.
type record struct {
	e     *experiment
	r     *report.Report
	begun time.Time
	stop  func() ([]report.Process, report.MachineLoad)
	busy  float64
}

// record starts the report of a setup: it waits for a quiet machine and watches the runner and the given processes.
func (e *experiment) record(t *testing.T, variant, size string, config map[string]string, processes ...report.Named) *record {
	t.Helper()
	busy := (&world{suite: e.suite}).quiet(t)
	commit := strings.TrimSpace(e.command(t, "git", "rev-parse", "HEAD"))
	r := &report.Report{Experiment: e.name, Variant: variant, Mode: report.ModeData, Size: size, Commit: commit,
		Clean: e.command(t, "git", "status", "--porcelain") == "", Started: time.Now().UTC().Format(time.RFC3339),
		Machine: report.ReadMachine(), Forced: e.force, Short: e.short, Versions: e.versions, Config: config,
		Histograms: map[string]*hist.Hist{}, Failures: map[string]int64{}}
	stop := report.Watch(append([]report.Named{{Name: "runner", PID: os.Getpid()}}, processes...))
	t.Logf("%s: %s, %s", e.name, variant, size)
	return &record{e: e, r: r, begun: time.Now(), stop: stop, busy: busy}
}

func (rec *record) figure(name string, value float64, unit string) {
	rec.r.Figures = append(rec.r.Figures, report.Figure{Name: name, Value: value, Unit: unit})
}

func (rec *record) latency(name string, h *hist.Hist) { rec.r.Histograms[name] = h }

func (rec *record) note(format string, args ...any) {
	rec.r.Notes = append(rec.r.Notes, fmt.Sprintf(format, args...))
}

// check ends the work of a setup: err is nil; or the limit of time passed, which is a figure; or the test fails. It
// says whether the work was done.
func (rec *record) check(ctx context.Context, t *testing.T, what string, after time.Duration, err error) bool {
	t.Helper()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		rec.r.Figures = append(rec.r.Figures, report.Figure{Name: what, Value: after.Minutes(), Unit: "min", MoreThan: true})
		return false
	}
	if err != nil {
		rec.done(t)
		t.Fatalf("%s: %v", what, err)
	}
	return true
}

// done writes the report.
func (rec *record) done(t *testing.T) {
	t.Helper()
	rec.r.Processes, rec.r.Load = rec.stop()
	rec.r.Load.BusyBefore = &rec.busy
	rec.r.Seconds = map[string]float64{"wall": time.Since(rec.begun).Seconds()}
	rec.r.SetPinned()
	path, err := rec.r.Write(rec.e.out)
	if err != nil {
		t.Fatal(err)
	}
	(&world{suite: rec.e.suite, files: &rec.e.reports}).keep(path)
}

// seed runs a statement of test/load/seed for the numbers 1 to n, in chunks. Its first parameters are before, then
// the first and the last number of the chunk, then after.
func (e *experiment) seed(ctx context.Context, t *testing.T, conn *pgx.Conn, file string, n, chunk int, before []any, after ...any) error {
	t.Helper()
	sql, err := os.ReadFile(filepath.Join(e.root, "test", "load", "seed", file))
	if err != nil {
		t.Fatal(err)
	}
	for from := 1; from <= n; from += chunk {
		args := append(append(slices.Clone(before), from, min(from+chunk-1, n)), after...)
		if _, err := conn.Exec(ctx, string(sql), args...); err != nil {
			return fmt.Errorf("%s from %d: %w", file, from, err)
		}
	}
	return nil
}

// triggersOff turns the triggers and the foreign keys off for the session, to make a data set whose events are not
// measured.
func triggersOff(ctx context.Context, t *testing.T, conn *pgx.Conn) {
	t.Helper()
	if _, err := conn.Exec(ctx, "SET session_replication_role = replica"); err != nil {
		t.Fatal(err)
	}
}

// number is the one number that a query gives.
func number(ctx context.Context, conn *pgx.Conn, query string, args ...any) (float64, error) {
	var n float64
	err := conn.QueryRow(ctx, "SELECT ("+query+")::double precision", args...).Scan(&n)
	return n, err
}

// plainTenant is a tenant with its administrator's key file and nothing else.
type plainTenant struct{ id, name, keyFile string }

// plainTenants makes n tenants of one organization.
func (w *world) plainTenants(t *testing.T, organization string, n int) []plainTenant {
	t.Helper()
	dir := t.TempDir()
	orgKey := filepath.Join(dir, "organization.key")
	w.cli(t, w.inst.PlatformKey, "organization", "create", "--max-tenants", strconv.Itoa(n), "--administrator-key-out", orgKey, organization)
	out := make([]plainTenant, n)
	for i := range out {
		name := fmt.Sprintf("%s-%d", organization, i)
		key := filepath.Join(dir, name+".key")
		created := w.cli(t, orgKey, "tenant", "create", "--organization", organization, "--admin-key-out", key, name)
		_, id, ok := strings.Cut("\n"+created, "\nid: ")
		if !ok {
			t.Fatalf("no ID in:\n%s", created)
		}
		out[i] = plainTenant{id: id[:36], name: name, keyFile: key}
	}
	return out
}

// send makes a request of the administration or of the gateway with a key and gives the status and the body.
func (w *world) send(ctx context.Context, method, url, key, body string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, strings.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header = http.Header{"Authorization": {"Bearer " + key}, "Content-Type": {"application/json"}}
	resp, err := w.proc.Client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close() //nolint:errcheck // the body is read
	b, err := io.ReadAll(resp.Body)
	return resp.StatusCode, b, err
}

// sleep waits, or ends with the context.
func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// deletion asks for the deletion of a tenant, which the worker then runs.
func (w *world) deletion(t *testing.T, id, name string) {
	t.Helper()
	w.cli(t, w.inst.PlatformKey, "tenant", "suspend", id, "--reason", "load experiment")
	w.cli(t, w.inst.PlatformKey, "tenant", "delete", id, "--reason", "load experiment", "--confirm-name", name)
}

// The settings of an installation whose deletions start at once.
func deletionEnv() []string {
	return []string{"PANDOKOS_TENANT_DELETION_GRACE_PERIOD=0s", "PANDOKOS_TENANT_DELETION_INTERVAL=10s"}
}

// deletionStep is the step the deletion of a tenant is at, "done" at the end.
func deletionStep(ctx context.Context, conn *pgx.Conn, tenant string) (string, error) {
	var step string
	err := conn.QueryRow(ctx, "SELECT step FROM pandokos.tenant_deletion WHERE tenant_id = $1::uuid", tenant).Scan(&step)
	return step, err
}

// freeBytes is what is free on the disk that holds the database.
func (e *experiment) freeBytes(t *testing.T) int64 {
	t.Helper()
	out := e.command(t, "docker", "compose", "-f", filepath.Join(testutil.RepoRoot(t), "test", "load", "compose.yaml"),
		"exec", "-T", "postgres", "df", "-Pk", "/var/lib/postgresql/data")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	f := strings.Fields(lines[len(lines)-1])
	if len(f) < 6 {
		t.Fatalf("df of the database's disk:\n%s", out)
	}
	n, err := strconv.ParseInt(f[3], 10, 64)
	if err != nil {
		t.Fatalf("df of the database's disk:\n%s", out)
	}
	return n * 1024
}
