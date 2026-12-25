// Package instance is a small process harness for the suites that drive a built binary by its path:
// the restore drill (test/drill) and the upgrade suite (test/upgrade). It builds this tree once per
// test binary, finds the previous release built by "make previous-binary", runs commands to
// completion, starts and stops a server process, runs the command line against it, and passes every
// output it collected to a set of canaries (planted secrets that no output may hold).
//
// It exists because the helpers of test/e2e are private to that package. It takes the binary's
// path, so it drives the previous release too. It touches no database or address of its own: the
// caller gives the environment.
package instance

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testutil"
)

// BrokerEnv turns the entry of brokered calls on and lets private connections reach loopback, where the external
// APIs of a test listen (sprint 15.2).
func BrokerEnv() []string {
	return []string{"PANDOKOS_CREDENTIAL_BROKER_CALL_ENABLED=true", "PANDOKOS_CREDENTIAL_BROKER_PRIVATE_NETWORKS=127.0.0.0/8"}
}

// Binary is a built pandokos executable. Canaries, when set, receives every output of every Run,
// Serve and CLI made through the value.
type Binary struct {
	Path, Version string
	Canaries      *Canaries
}

var built struct {
	once sync.Once
	b    Binary
	err  error
}

// TryBuild builds this tree's cmd/pandokos once per test binary and returns it. A TestMain calls it
// to fail early with a clear message.
func TryBuild() (Binary, error) {
	built.once.Do(func() {
		root, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}").Output()
		if err != nil {
			built.err = fmt.Errorf("go list: %w", err)
			return
		}
		dir, err := os.MkdirTemp("", "pandokos-instance-")
		if err != nil {
			built.err = err
			return
		}
		path := filepath.Join(dir, "pandokos")
		cmd := exec.Command("go", "build", "-o", path, "github.com/pandokos/pandokos/cmd/pandokos")
		cmd.Dir = strings.TrimSpace(string(root))
		if out, err := cmd.CombinedOutput(); err != nil {
			built.err = fmt.Errorf("go build: %w\n%s", err, out)
			return
		}
		built.b = Binary{Path: path, Version: "dev"}
	})
	return built.b, built.err
}

// Build is TryBuild that fails the test.
func Build(tb testing.TB) Binary {
	tb.Helper()
	b, err := TryBuild()
	if err != nil {
		tb.Fatal(err)
	}
	return b
}

// Previous returns the previous release built by "make previous-binary" (local/previous/pandokos).
// It fails, never skips, when the file is absent.
func Previous(tb testing.TB) Binary {
	tb.Helper()
	path := filepath.Join(testutil.RepoRoot(tb), "local", "previous", "pandokos")
	if _, err := os.Stat(path); err != nil {
		tb.Fatalf("the previous release is not built (%v): run make previous-binary", err)
	}
	b := Binary{Path: path}
	code, out, errs := b.Run(tb, nil, "version")
	if code != 0 {
		tb.Fatalf("the previous binary's version command exited %d: %s", code, errs)
	}
	if m := reVersion.FindStringSubmatch(out); m != nil {
		b.Version = m[1]
	}
	return b
}

// Next returns the next-schema build of this tree made by "make next-binary" (local/next/pandokos): the same
// code with one more, compatible migration. It fails, never skips, when the file is absent.
func Next(tb testing.TB) Binary {
	tb.Helper()
	return built2(tb, "next", "make next-binary")
}

// NextIncompatible returns the build made by "make next-binary NEXT=incompatible"
// (local/next-incompatible/pandokos): one more migration that declares no compatibility with this tree.
func NextIncompatible(tb testing.TB) Binary {
	tb.Helper()
	return built2(tb, "next-incompatible", "make next-binary NEXT=incompatible")
}

// NextModule returns the build made by "make next-binary NEXT=module" (local/next-module/pandokos): the same
// code with one more, compatible migration, which is in the gateway's directory of migrations and not in the
// kernel's.
func NextModule(tb testing.TB) Binary {
	tb.Helper()
	return built2(tb, "next-module", "make next-binary NEXT=module")
}

var nextBuild sync.Mutex

// built2 returns the build of local/<dir>; when it is absent it makes it (target, one process at a time), so
// that no job has to remember to: the build is this tree plus one migration and takes a few seconds.
func built2(tb testing.TB, dir, target string) Binary {
	tb.Helper()
	root := testutil.RepoRoot(tb)
	path := filepath.Join(root, "local", dir, "pandokos")
	// One builder at a time across the test processes of "go test ./...": the others wait and find it made.
	nextBuild.Lock()
	defer nextBuild.Unlock()
	_ = os.MkdirAll(filepath.Join(root, "local"), 0o750)
	if lock, lerr := os.OpenFile(filepath.Join(root, "local", ".next-build.lock"), os.O_CREATE|os.O_RDWR, 0o600); lerr == nil {
		defer lock.Close()
		if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX) == nil {
			defer func() { _ = syscall.Flock(int(lock.Fd()), syscall.LOCK_UN) }()
		}
	}
	if _, err := os.Stat(path); err != nil {
		cmd := exec.Command("sh", "-c", target)
		cmd.Dir = root
		if out, berr := cmd.CombinedOutput(); berr != nil {
			tb.Fatalf("the %s build is not made (%v) and %s failed: %v\n%s", dir, err, target, berr, out)
		}
	}
	if _, err := os.Stat(path); err != nil {
		tb.Fatalf("the %s build is not made (%v): run %s", dir, err, target)
	}
	b := Binary{Path: path}
	code, out, errs := b.Run(tb, nil, "version")
	if code != 0 {
		tb.Fatalf("the %s binary's version command exited %d: %s", dir, code, errs)
	}
	if m := reVersion.FindStringSubmatch(out); m != nil {
		b.Version = m[1]
	}
	return b
}

var reNeeds = regexp.MustCompile(`this binary needs version (\d+)`)

// NeededSchema is the schema version the binary says it needs: "migrate status" on an empty database (the one
// env points at) exits 1 and says "this binary needs version N". Moved here from test/upgrade so that the
// repository tests can ask it too (sprint 8.2, T-R114).
func NeededSchema(tb testing.TB, bin Binary, env []string) int {
	tb.Helper()
	code, out, errs := bin.Run(tb, env, "migrate", "status")
	m := reNeeds.FindStringSubmatch(out + errs)
	if code == 0 || m == nil {
		tb.Fatalf("migrate status on an empty database exits %d and does not say which version the binary needs:\n%s%s", code, out, errs)
	}
	v, _ := strconv.Atoi(m[1])
	return v
}

var reVersion = regexp.MustCompile(`^pandokos (\S+) \(commit `)

// WithCanaries returns the binary with its outputs scanned by c.
func (b Binary) WithCanaries(c *Canaries) Binary {
	b.Canaries = c
	return b
}

// Run runs the binary to completion with exactly the environment env (PATH is added) and a 60 s
// deadline, and returns its exit code and outputs.
func (b Binary) Run(tb testing.TB, env []string, args ...string) (code int, stdout, stderr string) {
	tb.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, b.Path, args...)
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH")}, env...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	var ee *exec.ExitError
	switch {
	case ctx.Err() != nil:
		tb.Fatalf("pandokos %s did not exit within 60 s", firstWord(args))
	case errors.As(err, &ee):
		code = ee.ExitCode()
	case err != nil:
		tb.Fatal(err)
	}
	b.Canaries.Scan(tb, "output of pandokos "+firstWord(args), out.Bytes(), errb.Bytes())
	return code, out.String(), errb.String()
}

func firstWord(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

// Process is a running "pandokos serve".
type Process struct {
	Bin              Binary
	Inference, Admin string // listen addresses, read from the log
	Health           string // the address of the health listener, read from its listening line; "" when it has none
	Scheme           string // "http" unless the caller sets "https" and Client
	Client           *http.Client
	CAFile           string // given to the command line as PANDOKOS_CLI_CA_FILE when set

	Stdout, Stderr testutil.LogBuffer
	roles          roleSet // what the arguments asked for
	health         bool    // the environment gives the process a health listener
	cmd            *exec.Cmd
	exited         chan struct{}
	code           int
}

// Serve starts "pandokos serve" with listeners on 127.0.0.1:0 (the environment may override them)
// and exactly the environment env. The process is killed when the test ends if it still runs.
func (b Binary) Serve(tb testing.TB, env []string, args ...string) *Process {
	tb.Helper()
	p := &Process{Bin: b, Scheme: "http", Client: &http.Client{Timeout: 10 * time.Second}, exited: make(chan struct{}),
		roles: rolesOf(args)}
	full := append([]string{"PANDOKOS_LISTENERS_INFERENCE_ADDRESS=127.0.0.1:0", "PANDOKOS_LISTENERS_ADMIN_ADDRESS=127.0.0.1:0"}, env...)
	p.cmd = exec.Command(b.Path, append([]string{"serve"}, args...)...)
	p.cmd.Env = append([]string{"PATH=" + os.Getenv("PATH")}, full...)
	for _, e := range full {
		if v, ok := strings.CutPrefix(e, "PANDOKOS_LISTENERS_HEALTH_ADDRESS="); ok {
			p.health = v != ""
		}
	}
	p.cmd.Stdout, p.cmd.Stderr = &p.Stdout, &p.Stderr
	if err := p.cmd.Start(); err != nil {
		tb.Fatal(err)
	}
	go func() {
		err := p.cmd.Wait()
		var ee *exec.ExitError
		switch {
		case errors.As(err, &ee):
			p.code = ee.ExitCode()
		case err != nil:
			p.code = -1
		}
		close(p.exited)
	}()
	tb.Cleanup(func() {
		select {
		case <-p.exited:
		default:
			_ = p.cmd.Process.Kill()
			<-p.exited
		}
		p.scan(tb)
	})
	return p
}

// Quit sends SIGQUIT: the Go runtime writes the stack of every goroutine to standard error and the process exits.
func (p *Process) Quit(tb testing.TB) {
	tb.Helper()
	if err := p.cmd.Process.Signal(syscall.SIGQUIT); err != nil {
		tb.Fatal(err)
	}
	select {
	case <-p.exited:
	case <-time.After(30 * time.Second):
		tb.Fatal("the process did not exit within 30 s of SIGQUIT")
	}
	p.scan(tb)
}

func (p *Process) scan(tb testing.TB) {
	tb.Helper()
	p.Bin.Canaries.Scan(tb, "log of pandokos serve", []byte(p.Stdout.String()), []byte(p.Stderr.String()))
}

// Ready waits, for 30 s at most, for the listening line of each listener the process has (inference with
// the gateway role, admin with the admin role, health when the environment gives it an address) and for
// /readyz of each of them to answer 200. A complete line is read: a trailing fragment is never parsed.
func (p *Process) Ready(tb testing.TB) {
	tb.Helper()
	testutil.Eventually(tb, 30*time.Second, "the listening log lines", func() bool {
		for _, l := range completeLines(p.Stdout.String(), "listening") {
			addr, _ := l["address"].(string)
			switch l["listener"] {
			case "inference":
				p.Inference = addr
			case "admin":
				p.Admin = addr
			case "health":
				p.Health = addr
			}
		}
		return (!p.roles.gateway || p.Inference != "") && (!p.roles.admin || p.Admin != "") && (!p.health || p.Health != "")
	})
	for _, addr := range []string{p.Inference, p.Admin, p.Health} {
		if addr == "" {
			continue
		}
		testutil.Eventually(tb, 30*time.Second, "readiness of "+addr, func() bool {
			resp, err := p.Client.Get(p.Scheme + "://" + addr + "/readyz")
			if err != nil {
				return false
			}
			resp.Body.Close()
			return resp.StatusCode == http.StatusOK
		})
	}
}

// roleSet is the roles asked for by the arguments of serve.
type roleSet struct{ gateway, admin, worker bool }

// rolesOf reads every --role of args (a comma-separated list, repeated or not); without one, all three.
func rolesOf(args []string) roleSet {
	var vals []string
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--role" && i+1 < len(args):
			vals = append(vals, args[i+1])
			i++
		case strings.HasPrefix(args[i], "--role="):
			vals = append(vals, strings.TrimPrefix(args[i], "--role="))
		}
	}
	if len(vals) == 0 {
		return roleSet{true, true, true}
	}
	var r roleSet
	for _, v := range vals {
		for _, name := range strings.Split(v, ",") {
			switch strings.TrimSpace(name) {
			case "gateway":
				r.gateway = true
			case "admin":
				r.admin = true
			case "worker":
				r.worker = true
			}
		}
	}
	return r
}

// Exited is closed when the process has exited.
func (p *Process) Exited() <-chan struct{} { return p.exited }

// Pid is the process ID, for a suite that reads what the process uses.
func (p *Process) Pid() int { return p.cmd.Process.Pid }

// Code is the exit code; valid after Exited is closed.
func (p *Process) Code() int { return p.code }

// Stop sends SIGTERM, waits for the exit (30 s at most) and returns the exit code.
func (p *Process) Stop(tb testing.TB) (code int) {
	tb.Helper()
	if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		select {
		case <-p.exited:
			return p.code
		default:
			tb.Fatal(err)
		}
	}
	select {
	case <-p.exited:
	case <-time.After(30 * time.Second):
		tb.Fatal("the process did not exit within 30 s of SIGTERM")
	}
	p.scan(tb)
	return p.code
}

// Kill sends SIGKILL and waits for the exit: a crash, with nothing flushed and nothing given back. The
// process's logs are scanned for canaries as for Stop.
func (p *Process) Kill(tb testing.TB) {
	tb.Helper()
	_ = p.cmd.Process.Kill()
	select {
	case <-p.exited:
	case <-time.After(30 * time.Second):
		tb.Fatal("the process did not exit within 30 s of SIGKILL")
	}
	p.scan(tb)
}

// CLI runs an API command of the binary against the administration listener of the process with
// the key file of an administrator.
func (p *Process) CLI(tb testing.TB, keyFile string, args ...string) (int, string, string) {
	tb.Helper()
	env := []string{"PANDOKOS_CLI_SERVER=" + p.Scheme + "://" + p.Admin, "PANDOKOS_CLI_KEY_FILE=" + keyFile}
	if p.CAFile != "" {
		env = append(env, "PANDOKOS_CLI_CA_FILE="+p.CAFile)
	}
	return p.Bin.Run(tb, env, args...)
}

// completeLines decodes the complete JSON lines of text whose msg is msg.
func completeLines(text, msg string) []map[string]any {
	i := strings.LastIndexByte(text, '\n')
	if i < 0 {
		return nil
	}
	var out []map[string]any
	for _, line := range strings.Split(text[:i], "\n") {
		if m := decodeLine(line); m != nil && m["msg"] == msg {
			out = append(out, m)
		}
	}
	return out
}

// Installation is one installation as a process sees it: a binary, the environment that defines it
// (configuration, secret files), the canaries of its outputs and, once initialised, the key file of
// its first platform key.
type Installation struct {
	Bin         Binary
	Env         []string
	Canaries    *Canaries
	PlatformKey string // the key file written by Init
}

// NewInstallation returns an installation of the binary with the environment env; every output of
// its commands and processes is scanned by its Canaries.
func NewInstallation(bin Binary, env []string) *Installation {
	c := &Canaries{}
	return &Installation{Bin: bin.WithCanaries(c), Env: env, Canaries: c}
}

// Run runs a command with the installation's environment and the extra variables.
func (in *Installation) Run(tb testing.TB, extra []string, args ...string) (int, string, string) {
	tb.Helper()
	return in.Bin.Run(tb, append(append([]string(nil), in.Env...), extra...), args...)
}

// Init runs "pandokos init --key-out" and records the key file.
func (in *Installation) Init(tb testing.TB) string {
	tb.Helper()
	file := filepath.Join(tb.TempDir(), "platform.key")
	code, out, errs := in.Run(tb, nil, "init", "--key-out", file)
	if code != 0 {
		tb.Fatalf("init exited %d\nstdout: %s\nstderr: %s", code, out, errs)
	}
	in.PlatformKey = file
	return file
}

// Serve starts a server with the installation's environment and the extra variables.
func (in *Installation) Serve(tb testing.TB, extra ...string) *Process {
	tb.Helper()
	return in.Bin.Serve(tb, append(append([]string(nil), in.Env...), extra...))
}

// Call sends one chat completion with the key to the inference listener of the process and returns
// the status and the body. The scheme and client are the process's.
func (p *Process) Call(tb testing.TB, key, model string) (int, string) {
	tb.Helper()
	body := `{"model":"` + model + `","messages":[{"role":"user","content":"call"}]}`
	req, err := http.NewRequest(http.MethodPost, p.Scheme+"://"+p.Inference+"/openai/v1/chat/completions", strings.NewReader(body))
	if err != nil {
		tb.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.Client.Do(req)
	if err != nil {
		tb.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}
