//go:build loadsmoke

package load_test

// The smoke test of the load harness: the program's mock and driver as processes of their own, the built binary, a few
// calls and streams through it and direct. It asserts counts and the members of the report, and no time.

import (
	"bufio"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/load/drive"
	"github.com/pandokos/pandokos/test/load/mock"
	"github.com/pandokos/pandokos/test/load/report"
	"github.com/pandokos/pandokos/test/testutil"
)

const (
	rate         = 20
	duration     = 10 * time.Second
	streams      = 50
	model        = "load-model"
	streamEvents = 27 // at 200 ms, longer than the ramp and the plateau together
)

// startMock runs "load mock" and returns its base URL and process ID.
func startMock(t *testing.T, program string) (string, int) {
	t.Helper()
	cmd := exec.Command(program, "mock", "-first-event", "300ms", "-period", "200ms", "-events", strconv.Itoa(streamEvents)) //nolint:gosec // the program built by this test
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	line, err := bufio.NewReader(out).ReadString('\n')
	address, ok := strings.CutPrefix(strings.TrimSpace(line), "listening ")
	if err != nil || !ok {
		t.Fatalf("the mock did not say where it listens: %q %v", line, err)
	}
	return "http://" + address, cmd.Process.Pid
}

func targets(t *testing.T, url, key string, stream bool) string {
	t.Helper()
	body := `{"model":"` + model + `","messages":[{"role":"user","content":"call"}]}`
	if stream {
		body = `{"model":"` + model + `","stream":true,"messages":[{"role":"user","content":"call"}]}`
	}
	b, err := json.Marshal([]drive.Caller{{URL: url, Body: body, Headers: map[string]string{"Authorization": "Bearer " + key, "Content-Type": "application/json"}}})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "targets.json")
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestLoadSmoke(t *testing.T) {
	root := testutil.RepoRoot(t)
	program := filepath.Join(t.TempDir(), "load")
	build := exec.Command("go", "build", "-o", program, "./test/load/cmd/load") //nolint:gosec // a fixed command
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	mockURL, mockPID := startMock(t, program)

	db := dbtest.NewMigrated(t)
	in := instance.NewInstallation(instance.Build(t), db.Env(t))
	in.Init(t)
	p := in.Serve(t)
	p.Ready(t)
	cli := func(keyFile string, args ...string) string {
		t.Helper()
		code, out, errs := p.CLI(t, keyFile, args...)
		if code != 0 {
			t.Fatalf("%v: %d %s%s", args, code, out, errs)
		}
		return out
	}
	cli(in.PlatformKey, "endpoint", "update", "--base-url", mockURL, "--private", "openai", "default")
	cli(in.PlatformKey, "model", "create", "--availability", "all", "openai/"+model)
	tenants := &fixture.Tenants{TB: t, CLI: cli, Prefix: "load-", Canaries: in.Canaries, Provider: fakeprovider.New(t),
		PlatformKey: func() string { return in.PlatformKey }}
	tenant := tenants.Add("smoke")
	through := "http://" + p.Inference + "/openai/v1/chat/completions"
	testutil.Eventually(t, 20*time.Second, "the catalogue and the key to be in effect", func() bool {
		status, _ := p.Call(t, tenant.Key, model)
		return status == http.StatusOK
	})
	ledger := func() int { return db.Count(t, "SELECT count(*) FROM pandokos.usage_record") }
	stats := func() (s mock.Stats) {
		t.Helper()
		resp, err := http.Get(mockURL + "/stats") //nolint:noctx // a test
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if err := json.NewDecoder(resp.Body).Decode(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	// What the wait above sent is not of the harness.
	testutil.Eventually(t, 20*time.Second, "the ledger of the first calls", func() bool { return ledger() == int(stats().Requests) })
	before, rowsBefore := stats(), ledger()

	dir := t.TempDir()
	var files []string
	var reports = map[string]*report.Report{}
	run := func(mode, variant, targetsFile string, flags ...string) {
		t.Helper()
		args := append([]string{"drive", mode, "-targets", targetsFile, "-experiment", "smoke", "-variant", variant, "-out", dir,
			"-pid", "pandokos=" + strconv.Itoa(p.Pid()), "-pid", "mock=" + strconv.Itoa(mockPID),
			"-version", "pandokos=" + in.Bin.Version, "-config", "installation=defaults"}, flags...)
		cmd := exec.Command(program, args...) //nolint:gosec // the program built by this test
		// The smoke test asserts no time, so it runs on a machine at work too; the reports say that it was forced.
		cmd.Env = append(os.Environ(), "FORCE=1")
		out, err := cmd.CombinedOutput()
		t.Logf("load %s %s: %s", mode, variant, out)
		if err != nil {
			t.Fatalf("load drive %s %s: %v", mode, variant, err)
		}
		_, file, ok := strings.Cut(strings.TrimSpace(string(out)), "\nreport ")
		if !ok || !strings.HasPrefix(string(out), "no call failed") {
			t.Fatalf("load drive %s %s: %s", mode, variant, out)
		}
		r, err := report.Read(file)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, file)
		reports[mode+" "+variant] = r
	}
	calls := []string{"-rate", strconv.Itoa(rate), "-duration", duration.String(), "-warmup", "0s"}
	held := []string{"-streams", strconv.Itoa(streams), "-ramp", "1s", "-plateau", "4s"}
	run("calls", "direct", targets(t, mockURL+"/v1/chat/completions", tenant.Key, false), calls...)
	run("calls", "through", targets(t, through, tenant.Key, false), calls...)
	run("streams", "direct", targets(t, mockURL+"/v1/chat/completions", tenant.Key, true), held...)
	run("streams", "through", targets(t, through, tenant.Key, true), held...)

	// The counts of the driver, the mock and the ledger agree.
	due := int64(len(drive.Arrivals(rate, duration, 1)))
	for name, r := range reports {
		want := report.Counts{Sent: due, Measured: due, LateStarts: r.Calls.LateStarts}
		if r.Mode == "streams" {
			want = report.Counts{Sent: streams, Measured: streams, LateStarts: r.Calls.LateStarts, Events: streams * streamEvents, PeakOpen: r.Calls.PeakOpen}
		}
		if r.Calls != want || len(r.Failures) != 0 {
			t.Errorf("%s: %+v %v, want %+v", name, r.Calls, r.Failures, want)
		}
	}
	after := stats()
	if got, want := after.Requests-before.Requests, 2*due+2*streams; got != want {
		t.Errorf("the mock received %d calls, the driver sent %d", got, want)
	}
	if got := after.Events - before.Events; got != 2*streams*streamEvents {
		t.Errorf("the mock sent %d events", got)
	}
	testutil.Eventually(t, 30*time.Second, "a row of the ledger for each call through", func() bool {
		return ledger()-rowsBefore >= int(due)+streams
	})
	if got := ledger() - rowsBefore; got != int(due)+streams {
		t.Errorf("%d rows of the ledger for %d calls through", got, int(due)+streams)
	}

	// The reports have their members and nothing of the installation.
	in.Canaries.Add(tenant.Name)
	for _, file := range files {
		b, err := os.ReadFile(file) //nolint:gosec // a report of this test
		if err != nil {
			t.Fatal(err)
		}
		var members map[string]any
		if err := json.Unmarshal(b, &members); err != nil {
			t.Fatal(err)
		}
		for _, m := range []string{"experiment", "variant", "commit", "clean_tree", "started", "machine", "pinned", "forced", "load",
			"versions", "configuration", "mode", "rate", "streams", "durations_seconds", "calls", "histograms", "failures",
			"expected_failures", "processes", "short"} {
			if _, ok := members[m]; !ok {
				t.Errorf("%s: no member %s", filepath.Base(file), m)
			}
		}
		in.Canaries.Scan(t, "a report of the harness", b)
		for _, s := range []string{"://", "127.0.0.1", "Bearer", tenant.ID} {
			if strings.Contains(string(b), s) {
				t.Errorf("%s holds %q", filepath.Base(file), s)
			}
		}
	}
	for name, r := range reports {
		histogram := "waiting"
		if r.Mode == "streams" {
			histogram = "delay of an event"
		}
		if h := r.Histograms[histogram]; h == nil || h.Count() == 0 || r.Machine.CPUs == 0 || r.Commit == "" || len(r.Processes) != 3 {
			t.Errorf("%s: an incomplete report", name)
		}
		for _, proc := range r.Processes {
			if proc.PeakBytes == 0 || proc.CPUs == 0 {
				t.Errorf("%s: nothing measured of %s", name, proc.Name)
			}
		}
	}
	out, err := exec.Command(program, append([]string{"report"}, files...)...).Output() //nolint:gosec // the program built by this test
	if err != nil || !strings.HasPrefix(string(out), "No call failed.") {
		t.Errorf("load report: %v\n%s", err, out)
	}
	t.Log(string(out))
}
