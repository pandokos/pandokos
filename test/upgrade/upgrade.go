//go:build upgrade

// Package upgrade is the upgrade suite (sprint 12.3, build tag upgrade, make test-upgrade): it
// starts the previous release, built from the commit pinned in PREVIOUS by make previous-binary, puts
// traffic on it, upgrades it to this tree with the procedure of the upgrade guide and asserts what
// happened to every request. This file is the scaffolding the tests share: the pin, a traffic
// generator with its outcome record, and the upgrade procedure as named steps.
package upgrade

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
)

// Pin is the content of test/upgrade/PREVIOUS: the previous release, by version, by commit (what
// make previous-binary builds) and by image digest (what the container suite runs).
type Pin struct{ Version, Commit, Image string }

// ReadPin reads PREVIOUS.
func ReadPin(tb testing.TB) Pin {
	tb.Helper()
	b, err := os.ReadFile(filepath.Join(testutil.RepoRoot(tb), "test", "upgrade", "PREVIOUS"))
	if err != nil {
		tb.Fatal(err)
	}
	var p Pin
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		k, v, _ := strings.Cut(line, "=")
		switch k {
		case "version":
			p.Version = v
		case "commit":
			p.Commit = v
		case "image":
			p.Image = v
		}
	}
	return p
}

// ---- the report

// WriteReport adds a member to the JSON report named by PANDOKOS_UPGRADE_REPORT, when it is set. A
// report holds the figures of a run (the interval without service) and nothing else.
var reportMu sync.Mutex

// WriteReport records v under key.
func WriteReport(tb testing.TB, key string, v any) {
	tb.Helper()
	path := os.Getenv("PANDOKOS_UPGRADE_REPORT")
	if path == "" {
		return
	}
	reportMu.Lock()
	defer reportMu.Unlock()
	doc := map[string]any{}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &doc)
	}
	doc[key] = v
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		tb.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		tb.Fatal(err)
	}
}

// ---- the procedure

// Procedure is the upgrade of an installation as the guide gives it, in named steps: check, prepare,
// backup, stop, migrate, start, complete. Old is the binary that serves now, New the one it is upgraded to.
type Procedure struct {
	Old, New instance.Binary
	DB       *dbtest.Database
	Env      []string // the configuration, as environment: the same for both versions
	Canaries *instance.Canaries

	// OnStop, when set, runs in its own goroutine at the moment the signal goes to the old process.
	OnStop func()

	Steps     []StepRecord
	StopSent  time.Time // when SIGTERM went to the old process
	NewReady  time.Time // when the new process was ready
	OldExited int
}

// StepRecord is one step of the procedure with its time.
type StepRecord struct {
	Name       string
	Start, End time.Time
}

func (p *Procedure) step(name string, fn func()) {
	s := StepRecord{Name: name, Start: time.Now()}
	fn()
	s.End = time.Now()
	p.Steps = append(p.Steps, s)
}

// Check is "pandokos config check" with the NEW binary against the CURRENT configuration; it must
// exit 0.
func (p *Procedure) Check(tb testing.TB) {
	tb.Helper()
	p.step("check", func() {
		code, out, errs := p.New.WithCanaries(p.Canaries).Run(tb, p.Env, "config", "check")
		if code != 0 {
			tb.Fatalf("config check with the new binary exited %d\nstdout: %s\nstderr: %s", code, out, errs)
		}
	})
}

// Prepare is what the guide asks of the previous release before it is stopped: its own upgrade recorded as
// complete with "pandokos upgrade complete" and, on v0.7 (schema 44), "pandokos upgrade status" with nothing
// left of v0.4 (the section "Before v1.0.0"). The migration that removes v0.4 refuses anything else.
func (p *Procedure) Prepare(tb testing.TB) {
	tb.Helper()
	p.step("prepare", func() {
		old := p.Old.WithCanaries(p.Canaries)
		if code, out, errs := old.Run(tb, p.Env, "upgrade", "complete"); code != 0 {
			tb.Fatalf("upgrade complete of the previous release exited %d\nstdout: %s\nstderr: %s", code, out, errs)
		}
		if neededVersion(tb, p.Old) != 44 {
			return // the lines below are those of v0.7
		}
		code, out, errs := old.Run(tb, p.Env, "upgrade", "status")
		if code != 0 {
			tb.Fatalf("upgrade status of the previous release exited %d\nstdout: %s\nstderr: %s", code, out, errs)
		}
		for _, line := range []string{
			"completed upgrade: schema version 44", "tenants without an organization: 0", "0 mirrored issuers",
			"0 legacy platform issuers", "0 identities in several tenants", "0 federated members", "0 users to split",
		} {
			if !strings.Contains("\n"+out, "\n"+line+"\n") {
				tb.Errorf("upgrade status of the previous release has no line %q:\n%s", line, out)
			}
		}
	})
}

// Complete is the last step of the guide: "pandokos upgrade complete" with the new binary.
func (p *Procedure) Complete(tb testing.TB) {
	tb.Helper()
	p.step("complete", func() {
		if code, out, errs := p.New.WithCanaries(p.Canaries).Run(tb, p.Env, "upgrade", "complete"); code != 0 {
			tb.Fatalf("upgrade complete exited %d\nstdout: %s\nstderr: %s", code, out, errs)
		}
	})
}

// Backup takes the dump of the database that the going-back test restores: pg_dump in the custom
// format, by a superuser, run in the test PostgreSQL container over its local socket (no password
// is on any command line), written to a file of the test. It returns the path.
func (p *Procedure) Backup(tb testing.TB) string {
	tb.Helper()
	path := filepath.Join(tb.TempDir(), "before-migrate.dump")
	p.step("backup", func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "docker", "compose", "-f", filepath.Join(testutil.RepoRoot(tb), "test", "db", "compose.yaml"),
			"exec", "-T", "postgres", "pg_dump", "-U", "postgres", "-Fc", "-d", p.DB.Name)
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		if err := cmd.Run(); err != nil {
			tb.Fatalf("pg_dump: %v\n%s", err, errb.String())
		}
		if err := os.WriteFile(path, out.Bytes(), 0o600); err != nil {
			tb.Fatal(err)
		}
	})
	return path
}

// Stop sends SIGTERM to the old process and waits for it: the instance drains.
func (p *Procedure) Stop(tb testing.TB, old *instance.Process) {
	tb.Helper()
	p.step("stop", func() {
		p.StopSent = time.Now()
		if p.OnStop != nil {
			go p.OnStop()
		}
		p.OldExited = old.Stop(tb)
	})
}

// Migrate runs "pandokos migrate" with the new binary and returns its standard output.
func (p *Procedure) Migrate(tb testing.TB) string {
	tb.Helper()
	var out string
	p.step("migrate", func() {
		code, stdout, errs := p.New.WithCanaries(p.Canaries).Run(tb, p.Env, "migrate")
		if code != 0 {
			tb.Fatalf("migrate exited %d\nstdout: %s\nstderr: %s", code, stdout, errs)
		}
		out = stdout
	})
	return out
}

// Start starts the new binary on the same configuration and waits for its readiness.
func (p *Procedure) Start(tb testing.TB) *instance.Process {
	tb.Helper()
	var proc *instance.Process
	p.step("start", func() {
		proc = p.New.WithCanaries(p.Canaries).Serve(tb, p.Env)
		proc.Ready(tb)
		p.NewReady = time.Now()
	})
	return proc
}

// Gap is the interval without service: from the signal to the old process to the readiness of the new.
func (p *Procedure) Gap() time.Duration { return p.NewReady.Sub(p.StopSent) }

// Restore restores a custom-format dump into an empty database with pg_restore as a superuser, run in
// the test PostgreSQL container over its local socket: one pg_restore of the whole archive, stopping
// at the first error. The dump is read from the file and goes to the tool's standard input.
func Restore(tb testing.TB, dump string, db *dbtest.Database) {
	tb.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	f, err := os.Open(dump) //nolint:gosec // a file the test wrote
	if err != nil {
		tb.Fatal(err)
	}
	defer f.Close()
	cmd := exec.CommandContext(ctx, "docker", "compose", "-f", filepath.Join(testutil.RepoRoot(tb), "test", "db", "compose.yaml"),
		"exec", "-T", "postgres", "pg_restore", "-U", "postgres", "-d", db.Name, "--exit-on-error")
	cmd.Stdin = f
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		tb.Fatalf("pg_restore: %v\n%s", err, out.String())
	}
}
