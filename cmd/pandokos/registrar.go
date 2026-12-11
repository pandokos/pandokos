package main

import (
	"context"
	"fmt"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/module"
)

// registrar is the module.Registrar that serve gives to Register: it collects the administration parts and
// starts the jobs of the modules through process.run, with the role of the contract mapped to the job role.
type registrar struct {
	p       *process
	adm     []admin.Part
	pending []queuedJob // jobs registered before the process bound its context: Register runs before the jobs start
}

type queuedJob struct {
	role jobRole
	name string
	run  func(context.Context)
}

func newRegistrar(p *process) *registrar { return &registrar{p: p} }

// Admin collects the part; admin.New takes them in the order of registration.
func (r *registrar) Admin(p admin.Part) { r.adm = append(r.adm, p) }

// Job starts the job when the process has the role (a process without it starts nothing), as soon as the
// process has bound its context; before that the job waits for start. A role that is not one of the three is a
// defect of the module.
func (r *registrar) Job(role module.Role, name string, run func(context.Context)) {
	var jr jobRole
	switch role {
	case module.RoleGateway:
		jr = jobGateway
	case module.RoleAdmin:
		jr = jobAdmin
	case module.RoleWorker:
		jr = jobWorker
	default:
		panic(fmt.Sprintf("registrar.Job: job %q has the unknown role %q", name, role))
	}
	if r.p.isBound() {
		r.p.run(jr, name, run)
		return
	}
	r.pending = append(r.pending, queuedJob{jr, name, run})
}

// start runs the jobs that were registered before the context was bound.
func (r *registrar) start() {
	for _, j := range r.pending {
		r.p.run(j.role, j.name, j.run)
	}
	r.pending = nil
}

// parts returns the administration parts, in the order of registration.
func (r *registrar) parts() []admin.Part { return r.adm }
