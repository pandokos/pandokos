package main

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/config"
)

// TestRoleFlag is T-1219: serve and config check take --role: a list, repeated; exit 2 with the message for a
// bad value.
func TestRoleFlag(t *testing.T) {
	const bad = `unknown role "x": gateway, admin or worker`

	t.Run("config check accepts a list, in any order, repeated", func(t *testing.T) {
		for _, args := range [][]string{
			{"--role", "admin"},
			{"--role", "worker"},
			{"--role", "gateway,worker"},
			{"--role", "worker,admin,gateway"},
			{"--role", "admin,admin"},
			{"--role=gateway", "--role=worker", "--role", "gateway"},
		} {
			code, out, errs := runCmd(t, secretEnv(t), append([]string{"config", "check"}, args...)...)
			if code != 0 || !strings.Contains(out, "configuration OK") {
				t.Errorf("%v: code %d, stdout %q, stderr %q", args, code, out, errs)
			}
		}
	})

	t.Run("config check validates as the process would", func(t *testing.T) {
		// A gateway without the worker role needs the shared counter store (V1).
		code, out, errs := runCmd(t, secretEnv(t), "config", "check", "--role", "gateway")
		if code != 1 || out != "" || !strings.Contains(errs, "error: limits.store.kind: a gateway without the worker role needs the shared counter store") {
			t.Errorf("gateway with the memory store: code %d, stdout %q, stderr %q", code, out, errs)
		}
		// The secrets of the roles it does not run are not read.
		env := append(secretEnv(t), "PANDOKOS_DATABASE_GATEWAY_PASSWORD_FILE=/nonexistent/gateway", "PANDOKOS_DATABASE_WORKER_PASSWORD_FILE=/nonexistent/worker")
		if code, _, errs := runCmd(t, env, "config", "check", "--role", "admin"); code != 0 {
			t.Errorf("admin with the other roles' files missing: code %d, stderr %q", code, errs)
		}
		if code, _, errs := runCmd(t, env, "config", "check"); code != 1 || !strings.Contains(errs, "database.gateway.password_file") {
			t.Errorf("no --role: code %d, stderr %q; the three roles' files are required as before", code, errs)
		}
	})

	t.Run("a bad value is a usage error, for both commands", func(t *testing.T) {
		for _, value := range []string{"x", "gateway,x", "Gateway", "", ",", "gateway,,admin"} {
			for _, cmd := range [][]string{{"config", "check"}, {"serve"}} {
				args := append(slices.Clone(cmd), "--role", value)
				code, out, errs := runCmd(t, secretEnv(t), args...)
				if code != 2 || out != "" {
					t.Errorf("%v: code %d, stdout %q", args, code, out)
				}
				if value == "x" || value == "gateway,x" {
					if !strings.Contains(errs, `unknown role "x": gateway, admin or worker`) {
						t.Errorf("%v: stderr %q, want %q", args, errs, bad)
					}
				} else if !strings.Contains(errs, "role") {
					t.Errorf("%v: stderr %q names no role", args, errs)
				}
			}
		}
		if code, _, errs := runCmd(t, secretEnv(t), "serve", "--role"); code != 2 || errs == "" {
			t.Errorf("--role without a value: code %d, stderr %q", code, errs)
		}
	})

	t.Run("serve takes the same flag before it reads the configuration", func(t *testing.T) {
		// With an invalid configuration serve exits 1 after the flags parsed: a flag it did not know is 2.
		env := append(secretEnv(t), "PANDOKOS_LOG_LEVEL=verbose")
		for _, args := range [][]string{
			{"--role", "gateway"}, {"--role", "gateway,admin"}, {"--role", "worker", "--role", "admin"}, {"--role", "worker,admin,gateway"},
		} {
			code, out, errs := runCmd(t, env, append([]string{"serve"}, args...)...)
			if code != 1 || !strings.Contains(out+errs, "log.level") {
				t.Errorf("serve %v: code %d, stdout %q, stderr %q", args, code, out, errs)
			}
		}
	})
}

// TestJobsByRole is T-1228: every job has one role or "every"; a process starts exactly the jobs of its roles.
func TestJobsByRole(t *testing.T) {
	jobs := []struct {
		role jobRole
		name string
	}{
		{jobGateway, "ledger writer"}, {jobGateway, "notification listener"},
		{jobAdmin, "purge"}, {jobAdmin, "bootstrap-key warning"},
		{jobWorker, "rollup"}, {jobWorker, "event relay"},
		{jobEvery, "key service token renewal"}, {jobEvery, "metrics export"},
	}
	for _, set := range []string{"gateway", "admin", "worker", "gateway,admin", "gateway,worker", "admin,worker", "gateway,admin,worker"} {
		t.Run(set, func(t *testing.T) {
			roles, err := config.ParseRoles(set)
			if err != nil {
				t.Fatal(err)
			}
			p := newProcess(roles)
			var mu sync.Mutex
			ran := map[string]bool{}
			for _, j := range jobs {
				p.run(j.role, j.name, func(context.Context) {
					mu.Lock()
					ran[j.name] = true
					mu.Unlock()
				})
			}
			done := make(chan struct{})
			go func() { p.wait(); close(done) }()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("the jobs did not return")
			}
			var want []string
			for _, j := range jobs {
				if j.role == jobEvery || roles.Has(config.Role(j.role)) {
					want = append(want, j.name)
				}
			}
			if got := p.started(); !slices.Equal(got, want) {
				t.Errorf("started %v, want %v", got, want)
			}
			mu.Lock()
			defer mu.Unlock()
			for _, j := range jobs {
				should := j.role == jobEvery || roles.Has(config.Role(j.role))
				if ran[j.name] != should {
					t.Errorf("job %q ran: %v, should: %v", j.name, ran[j.name], should)
				}
			}
		})
	}

	t.Run("a job of no known role is a defect", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Error("run accepted a job of an unknown role")
			}
		}()
		newProcess(config.Roles{}).run(jobRole("nobody"), "x", func(context.Context) {})
	})
	t.Run("a job without a name is a defect", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Error("run accepted a job without a name")
			}
		}()
		newProcess(config.Roles{}).run(jobEvery, "", func(context.Context) {})
	})
}
