//go:build contract

package main

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/module"
)

// TestModuleJob is T-1400: a job a module registers for a role runs when the process has the role and not
// otherwise, is named in the list of jobs, and stops at shutdown with the others. The registrar is the one
// serve gives to Register: newRegistrar(p) maps module.RoleGateway, RoleAdmin and RoleWorker to jobGateway,
// jobAdmin and jobWorker, its Job starts the job through process.run, and its Admin collects the parts.
func TestModuleJob(t *testing.T) {
	roleOf := map[module.Role]config.Role{module.RoleGateway: config.RoleGateway, module.RoleAdmin: config.RoleAdmin, module.RoleWorker: config.RoleWorker}
	for _, set := range []string{"gateway", "admin", "worker", "admin,worker", "gateway,admin,worker"} {
		t.Run(set, func(t *testing.T) {
			roles, err := config.ParseRoles(set)
			if err != nil {
				t.Fatal(err)
			}
			p := newProcess(roles)
			ctx, stop := context.WithCancel(context.Background())
			p.bind(ctx, context.Background())
			r := newRegistrar(p)
			var running, stopped atomic.Int32
			var want []string
			for _, role := range []module.Role{module.RoleGateway, module.RoleAdmin, module.RoleWorker} {
				name := "probe " + string(role)
				if roles.Has(roleOf[role]) {
					want = append(want, name)
				}
				r.Job(role, name, func(ctx context.Context) {
					running.Add(1)
					<-ctx.Done()
					stopped.Add(1)
				})
			}
			// A job of the kernel, started by the process itself, ends with the module's.
			p.run(jobEvery, "kernel job", func(ctx context.Context) { <-ctx.Done() })
			want = append(want, "kernel job")

			if !moduleJobsWaitFor(func() bool { return int(running.Load()) == len(roles.List()) }) {
				t.Fatalf("%d module jobs running, want %d", running.Load(), len(roles.List()))
			}
			if got := p.started(); !slices.Equal(got, want) {
				t.Fatalf("started %v, want %v", got, want)
			}
			stop()
			done := make(chan struct{})
			go func() { p.wait(); close(done) }()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("the jobs did not stop at shutdown")
			}
			if running.Load() != stopped.Load() {
				t.Errorf("%d module jobs started, %d stopped", running.Load(), stopped.Load())
			}
		})
	}
	t.Run("a part is collected", func(t *testing.T) {
		r := newRegistrar(newProcess(config.Roles{}))
		r.Admin(admin.Part{Owner: "a"})
		r.Admin(admin.Part{Owner: "b"})
		var owners []string
		for _, p := range r.parts() {
			owners = append(owners, p.Owner)
		}
		if !slices.Equal(owners, []string{"a", "b"}) {
			t.Fatalf("parts %v, want them in the order of registration", owners)
		}
	})
	t.Run("an unknown role is a defect", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Error("Job accepted an unknown role")
			}
		}()
		newRegistrar(newProcess(config.Roles{})).Job(module.Role("nobody"), "x", func(context.Context) {})
	})
}

func moduleJobsWaitFor(ok func() bool) bool {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return ok()
}
