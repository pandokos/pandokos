//go:build load

package load_test

// The runner of the measured experiments. It builds Pandokos and the load program, puts Pandokos on CPUs 0 and 1 and
// everything else on 2 and 3, makes an installation for an experiment on the database of make load-up, drives it, and
// prints the tables of the reports. test/load/README.md says how to run it and how to add an experiment.

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/load/drive"
	"github.com/pandokos/pandokos/test/testutil"
)

const (
	model = "load-model"
	// The CPUs of Pandokos and of everything else, on a machine of four or more.
	productCPUs, otherCPUs = "0,1", "2,3"
	// runsPerSetup is how many times each setup is run; their histograms are merged.
	runsPerSetup = 3
	firstEvent   = 300 * time.Millisecond
	// afterPlateau is how much longer than ramp and plateau the mock goes on sending the events of a stream.
	afterPlateau = 5 * time.Second
)

// suite is what the experiments of one run of "make load" share.
type suite struct {
	root, out, program string
	product            instance.Binary // the built binary, behind taskset when the machine has the CPUs
	versions           map[string]string
	short, force       bool
	profile            bool
}

func newSuite(t *testing.T) *suite {
	t.Helper()
	s := &suite{root: testutil.RepoRoot(t), short: os.Getenv("SHORT") == "1", force: os.Getenv("FORCE") == "1", profile: os.Getenv("PROFILE") == "1"}
	if os.Getenv(dbtest.EnvDatabaseURL) == "" {
		t.Fatal("no database: make load-up, then make load")
	}
	s.out = filepath.Join(s.root, "local", "load", time.Now().UTC().Format("20060102T150405"))
	if err := os.MkdirAll(s.out, 0o750); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	s.program = filepath.Join(dir, "load")
	s.command(t, "go", "build", "-o", s.program, "./test/load/cmd/load")
	// The binary of "make build": what is measured is built as what is released.
	s.command(t, "make", "-s", "build")
	binary := filepath.Join(s.root, "bin", "pandokos")
	if s.profile {
		binary = filepath.Join(dir, "pandokos-profile")
		s.command(t, "env", "CGO_ENABLED=0", "go", "build", "-trimpath", "-tags", "profile", "-o", binary, "./cmd/pandokos")
		if err := os.Mkdir(filepath.Join(s.out, "profiles"), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := exec.LookPath("taskset"); err == nil && runtime.NumCPU() >= 4 {
		// The runner, and so the mock, the driver and the stand-ins it starts, leave Pandokos its CPUs.
		s.command(t, "taskset", "-a", "-p", "-c", otherCPUs, strconv.Itoa(os.Getpid()))
		wrapper := filepath.Join(dir, "pandokos")
		script := fmt.Sprintf("#!/bin/sh\nexec taskset -c %s '%s' \"$@\"\n", productCPUs, binary)
		if err := os.WriteFile(wrapper, []byte(script), 0o700); err != nil { //nolint:gosec // a script to run
			t.Fatal(err)
		}
		binary = wrapper
	} else {
		t.Log("nothing is pinned: taskset and four CPUs are needed")
	}
	s.product = instance.Binary{Path: binary, Version: "dev"}
	s.versions = map[string]string{"go": runtime.Version()}
	compose, err := os.ReadFile(filepath.Join(s.root, "test", "load", "compose.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile(`image: (?:[a-z]+/)?([a-z]+):([^@\s]+)@`).FindAllStringSubmatch(string(compose), -1) {
		s.versions[m[1]] = m[2]
	}
	return s
}

// command runs a command in the root of the repository and fails the test with its output.
func (s *suite) command(t *testing.T, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...) //nolint:gosec // fixed commands of the runner
	cmd.Dir = s.root
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
	}
	return string(out)
}

// shape is the load of one run: calls with whole answers at a rate, or, with streams, a number of streams.
type shape struct {
	rate             float64
	duration, warmup time.Duration
	streams          int
	ramp, plateau    time.Duration
}

func calls(rate float64, duration time.Duration) shape {
	return shape{rate: rate, duration: duration, warmup: 10 * time.Second}
}

func held(streams int, ramp, plateau time.Duration) shape {
	return shape{streams: streams, ramp: ramp, plateau: plateau}
}

// scaled is the shape as it is run: the short form proves that an experiment runs and is not a figure.
func (s *suite) scaled(sh shape) shape {
	if s.short {
		sh.duration, sh.warmup = 5*time.Second, min(sh.warmup, time.Second)
		sh.streams = min(sh.streams, 200)
		sh.ramp, sh.plateau = min(sh.ramp, 2*time.Second), min(sh.plateau, 5*time.Second)
	}
	return sh
}

// events is how many events the mock must send so that no stream of the shape ends before the plateau does.
func (s *suite) events(sh shape, period time.Duration) int {
	sh = s.scaled(sh)
	return int((sh.ramp+sh.plateau+afterPlateau)/period) + 1
}

// world is one installation that is measured: the mock and, unless it is left out, Pandokos on a fresh database, with
// the mock as the provider "openai".
type world struct {
	*suite
	experiment string
	mockURL    string
	mockPID    int

	db      *dbtest.Database
	inst    *instance.Installation
	proc    *instance.Process
	tenants *fixture.Tenants
	files   *[]string // the reports of the experiment
	// more are the processes of the installation beside proc.
	more []*instance.Process
	// quietWait is how long a run waits for a machine that does nothing else: 3 minutes when 0.
	quietWait time.Duration
}

type worldOptions struct {
	mock      []string // flags of the mock
	env       []string // environment of Pandokos beside that of the installation
	noProduct bool     // the mock alone
	noKeyFile bool     // the installation is given no local key file: its keys are wrapped by a key service
}

// experiment is one experiment while it runs: its name and the reports it has written.
type experiment struct {
	*suite
	name    string
	reports []string
}

func (e *experiment) world(t *testing.T, o worldOptions) *world {
	t.Helper()
	w := &world{suite: e.suite, experiment: e.name, files: &e.reports}
	w.startMock(t, o.mock)
	if o.noProduct {
		return w
	}
	// An empty database that "pandokos migrate" fills, as for a new installation.
	w.db = dbtest.New(t)
	var version string
	w.db.WithSuper(t, func(ctx context.Context, c *dbtest.SuperConn) {
		if err := c.QueryRow(ctx, "SHOW server_version").Scan(&version); err != nil {
			t.Fatal(err)
		}
	})
	w.versions["postgres"], _, _ = strings.Cut(version, " ")
	env := append(w.db.Env(t), "GOMAXPROCS=2")
	if o.noKeyFile {
		env = slices.DeleteFunc(env, func(v string) bool { return strings.HasPrefix(v, "PANDOKOS_VAULT_KEK_LOCAL_KEY_FILE=") })
	}
	if w.profile {
		env = append(env, "LOAD_PROFILE_DIR="+filepath.Join(w.out, "profiles"))
	}
	w.inst = instance.NewInstallation(w.product, append(env, o.env...))
	// The logs of a measured process are large and are not searched for secrets: other suites do that.
	w.inst.Bin.Canaries, w.inst.Canaries = nil, nil
	if code, out, errs := w.inst.Run(t, nil, "migrate"); code != 0 {
		t.Fatalf("migrate: exit %d\n%s%s", code, out, errs)
	}
	w.inst.Init(t)
	w.serve(t)
	w.cli(t, w.inst.PlatformKey, "endpoint", "update", "--base-url", w.mockURL, "--private", "openai", "default")
	w.cli(t, w.inst.PlatformKey, "model", "create", "--availability", "all", "openai/"+model)
	w.tenants = &fixture.Tenants{TB: t, Prefix: "load-", Provider: fakeprovider.New(t),
		PlatformKey: func() string { return w.inst.PlatformKey },
		CLI:         func(keyFile string, args ...string) string { return w.cli(t, keyFile, args...) }}
	return w
}

func (w *world) startMock(t *testing.T, flags []string) {
	t.Helper()
	cmd := exec.Command(w.program, append([]string{"mock"}, flags...)...) //nolint:gosec // the program built by the runner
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
	w.mockURL, w.mockPID = "http://"+address, cmd.Process.Pid
}

func (w *world) serve(t *testing.T) {
	t.Helper()
	w.proc = w.inst.Serve(t)
	w.proc.Ready(t)
}

// restart gives a new Pandokos, whose memory is that of an idle process. Its addresses change.
func (w *world) restart(t *testing.T) {
	t.Helper()
	w.proc.Stop(t)
	w.serve(t)
}

func (w *world) cli(t *testing.T, keyFile string, args ...string) string {
	t.Helper()
	code, out, errs := w.proc.CLI(t, keyFile, args...)
	if code != 0 {
		t.Fatalf("%s: exit %d\n%s%s", strings.Join(args, " "), code, out, errs)
	}
	return out
}

// The addresses of the chat operation: of the mock without Pandokos, and through it. Through changes with a restart.
func (w *world) direct() string { return w.mockURL + "/v1/chat/completions" }
func (w *world) through() string {
	return w.proc.Scheme + "://" + w.proc.Inference + "/openai/v1/chat/completions"
}

// chat is a body of the chat operation with this text.
func chat(text string, stream bool) string {
	m := map[string]any{"model": model, "messages": []any{map[string]string{"role": "user", "content": text}}}
	if stream {
		m["stream"] = true
	}
	b, err := json.Marshal(m)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// text2KB is the text of the calls of the experiments that look at nothing in it.
var text2KB = strings.Repeat("the quick brown fox jumps over the lazy dog ", 47)[:2048]

// caller is a POST of JSON with the key.
func caller(url, key, body string) drive.Caller {
	return drive.Caller{URL: url, Body: body, Headers: map[string]string{"Authorization": "Bearer " + key, "Content-Type": "application/json"}}
}

// callers is one caller for each key, with one body. The address is read when the callers are made.
func callers(url string, body string, keys ...string) []drive.Caller {
	out := make([]drive.Caller, len(keys))
	for i, k := range keys {
		out[i] = caller(url, k, body)
	}
	return out
}

// awaitStatus waits until a POST with the key to the address is answered with 200. headers are pairs of a name and a
// value.
func (w *world) awaitStatus(t *testing.T, url, key string, headers ...string) {
	t.Helper()
	testutil.Eventually(t, 30*time.Second, "a call to be served", func() bool {
		req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(chat("ready", false)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header = http.Header{"Authorization": {"Bearer " + key}, "Content-Type": {"application/json"}}
		for i := 0; i+1 < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		resp, err := w.proc.Client.Do(req)
		if err != nil {
			return false
		}
		_ = resp.Body.Close()
		return resp.StatusCode == http.StatusOK
	})
}

// ready waits until a chat call with each key is served: the catalogue, the key and the rules are in effect and cached.
func (w *world) ready(t *testing.T, keys ...string) {
	t.Helper()
	for _, key := range keys {
		w.awaitStatus(t, w.through(), key)
	}
}

// setup is one of the things an experiment compares at one load.
type setup struct {
	variant string
	// callers makes the callers of one run (run counts from 0), after before.
	callers func(run int) []drive.Caller
	before  func()
	config  map[string]string // of the configuration, what is not the default
	// beside are calls at their own rate that are made and measured at the same time (with calls only).
	beside *beside
	// expect is the kinds of failure that the setup expects, by their start: they do not fail the experiment.
	expect []string
	// driver is more flags of "load drive".
	driver []string
	// after is given the reports of the run when it has ended.
	after func(run int, reports []string)
}

type beside struct {
	variant string
	rate    float64
	callers []drive.Caller
}

// same is the callers of a setup that are the same in every run.
func same(c []drive.Caller) func(int) []drive.Caller { return func(int) []drive.Caller { return c } }

// measure runs the setups at one load, one after the other, and again until each has its runs.
func (w *world) measure(t *testing.T, sh shape, setups ...setup) {
	t.Helper()
	sh = w.scaled(sh)
	runs := runsPerSetup
	if w.short || w.profile {
		runs = 1
	}
	for run := range runs {
		for _, s := range setups {
			if s.before != nil {
				s.before()
			}
			w.run(t, sh, s, run)
		}
	}
}

// run makes one run of a setup and keeps its report.
func (w *world) run(t *testing.T, sh shape, s setup, run int) {
	t.Helper()
	busy := w.quiet(t)
	had := len(*w.files)
	variant := s.variant
	profiled := w.profile && w.proc != nil && !strings.HasPrefix(s.variant, "direct")
	if w.profile {
		variant += ", profile build"
	}
	done := make(chan struct{})
	start := func(variant string, sh shape, c []drive.Caller) {
		file := w.drive(t, variant, sh, c, s, run, busy)
		go func() {
			defer func() { done <- struct{}{} }()
			w.finish(t, file)
		}()
	}
	start(variant, sh, s.callers(run))
	n := 1
	if s.beside != nil {
		other := sh
		other.rate = s.beside.rate
		start(s.beside.variant, other, s.beside.callers)
		n++
	}
	var signalled time.Time
	if profiled {
		after := sh.warmup
		if sh.streams > 0 {
			after = sh.ramp
		}
		time.Sleep(after + time.Second)
		if err := syscall.Kill(w.proc.Pid(), syscall.SIGUSR2); err != nil {
			t.Error(err)
		}
		signalled = time.Now()
	}
	for range n {
		<-done
	}
	if profiled {
		time.Sleep(time.Until(signalled.Add(22 * time.Second))) // the profile of 20 s, and the heap after it
	}
	if s.after != nil {
		s.after(run, (*w.files)[had:])
	}
	if t.Failed() {
		t.Logf("the standard error of Pandokos:\n%s", tail(w.proc))
	}
}

func tail(p *instance.Process) string {
	if p == nil {
		return ""
	}
	s := p.Stderr.String() + p.Stdout.String()
	return s[max(0, len(s)-4000):]
}

// driver is a "load drive" that was started.
type driver struct {
	cmd    *exec.Cmd
	out    *strings.Builder
	cancel context.CancelFunc
}

// drive starts the driver on the callers. Their file holds keys: it is in a directory of the test.
func (w *world) drive(t *testing.T, variant string, sh shape, c []drive.Caller, s setup, run int, busy float64) driver {
	t.Helper()
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	targets, err := os.CreateTemp(t.TempDir(), "targets-*.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := targets.Write(b); err != nil {
		t.Fatal(err)
	}
	if err := targets.Close(); err != nil {
		t.Fatal(err)
	}
	mode, length := "calls", sh.warmup+sh.duration
	flags := []string{"-rate", fmt.Sprint(sh.rate), "-duration", sh.duration.String(), "-warmup", sh.warmup.String()}
	if sh.streams > 0 {
		mode, length = "streams", sh.ramp+sh.plateau
		flags = []string{"-streams", strconv.Itoa(sh.streams), "-ramp", sh.ramp.String(), "-plateau", sh.plateau.String()}
	}
	args := append([]string{"drive", mode, "-targets", targets.Name(), "-experiment", w.experiment, "-variant", variant, "-out", w.out,
		"-seed", strconv.Itoa(run + 1), "-busy-before", fmt.Sprintf("%.2f", busy), "-pid", "mock=" + strconv.Itoa(w.mockPID),
		"-config", "gomaxprocs=2"}, flags...)
	if w.proc != nil {
		args = append(args, "-pid", "pandokos="+strconv.Itoa(w.proc.Pid()))
	}
	for i, p := range w.more {
		args = append(args, "-pid", fmt.Sprintf("pandokos-%d=%d", i+2, p.Pid()))
	}
	for _, kind := range s.expect {
		args = append(args, "-expect", kind)
	}
	args = append(args, s.driver...)
	config := s.config
	if w.short {
		args = append(args, "-short")
	}
	for _, name := range slices.Sorted(maps.Keys(w.versions)) {
		args = append(args, "-version", name+"="+w.versions[name])
	}
	for _, name := range slices.Sorted(maps.Keys(config)) {
		args = append(args, "-config", name+"="+config[name])
	}
	ctx, cancel := context.WithTimeout(context.Background(), length+10*time.Minute)
	d := driver{cmd: exec.CommandContext(ctx, w.program, args...), out: &strings.Builder{}, cancel: cancel} //nolint:gosec // the program built by the runner
	d.cmd.Dir, d.cmd.Stdout, d.cmd.Stderr = w.root, d.out, d.out
	t.Logf("%s: %s, %v", variant, mode, flags)
	if err := d.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return d
}

// finish waits for a driver. A run with failures is kept and fails the experiment: it is reported, not hidden.
func (w *world) finish(t *testing.T, d driver) {
	defer d.cancel()
	err := d.cmd.Wait()
	_, file, written := strings.Cut(strings.TrimSpace(d.out.String()), "\nreport ")
	if written {
		file, _, _ = strings.Cut(file, "\n")
		w.keep(file)
	}
	switch {
	case !written:
		t.Errorf("no report: %v\n%s", err, d.out)
	case err != nil:
		t.Errorf("%v\n%s", err, d.out)
	}
}

// quiet waits until the machine does nothing else and returns the number of CPUs at work. The load of the last minute
// cannot say it between two runs, as it holds what the earlier run did. With FORCE=1 nothing is waited for.
func (w *world) quiet(t *testing.T) float64 {
	t.Helper()
	deadline := time.Now().Add(cmp.Or(w.quietWait, 3*time.Minute))
	for {
		busy := busyCPUs(t, time.Second)
		if busy <= 0.5 || w.force {
			return busy
		}
		if time.Now().After(deadline) {
			t.Fatalf("%.2f CPUs are at work: the machine is not free and nothing more is run (FORCE=1 runs anyway and the reports say so)", busy)
		}
	}
}

// busyCPUs is how many CPUs of the machine were at work over the time, from /proc/stat.
func busyCPUs(t *testing.T, over time.Duration) float64 {
	t.Helper()
	read := func() (busy, total float64, cpus int) {
		b, err := os.ReadFile("/proc/stat")
		if err != nil {
			t.Fatal(err)
		}
		for line := range strings.Lines(string(b)) {
			f := strings.Fields(line)
			switch {
			case len(f) > 8 && f[0] == "cpu":
				for i, v := range f[1:9] {
					n, _ := strconv.ParseFloat(v, 64)
					total += n
					if i != 3 && i != 4 { // idle and waiting for the disk
						busy += n
					}
				}
			case len(f) > 0 && strings.HasPrefix(f[0], "cpu"):
				cpus++
			}
		}
		return busy, total, cpus
	}
	busy0, total0, _ := read()
	time.Sleep(over)
	busy1, total1, cpus := read()
	if total1 <= total0 {
		return 0
	}
	return float64(cpus) * (busy1 - busy0) / (total1 - total0)
}

// keep adds a report to those of the experiment.
func (w *world) keep(file string) {
	reportsMu.Lock()
	defer reportsMu.Unlock()
	*w.files = append(*w.files, file)
}

// summarize prints the tables of the reports of the experiment and writes them beside the reports.
func (e *experiment) summarize(t *testing.T) {
	t.Helper()
	if len(e.reports) == 0 {
		return
	}
	cmd := exec.Command(e.program, append([]string{"report"}, e.reports...)...) //nolint:gosec // the program built by the runner
	out, err := cmd.Output()
	file := filepath.Join(e.out, e.name+".md")
	if werr := os.WriteFile(file, out, 0o600); werr != nil {
		t.Error(werr)
	}
	t.Logf("\n%s\ntables in %s", out, file)
	if err != nil {
		t.Errorf("load report: %v", err)
	}
}
