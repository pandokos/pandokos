package main

import (
	"context"

	"github.com/pandokos/pandokos/internal/config"
)

// jobRole is the role a job belongs to: one of the three, or every process (sprint 8.2, section 5.5).
type jobRole string

// The roles of a job.
const (
	jobGateway jobRole = "gateway"
	jobAdmin   jobRole = "admin"
	jobWorker  jobRole = "worker"
	jobEvery   jobRole = "every"
)

// process is what one run of serve holds for its roles. Part C of sprint 8.2 fills it in: run is the only
// place a goroutine starts, and a job whose role the process does not have is not started.
type process struct{}

// newProcess returns the process of the given roles (the zero value is all three).
func newProcess(config.Roles) *process { return &process{} }

// run starts fn as the job name of the role, if the process has that role, and records it.
func (p *process) run(jobRole, string, func(ctx context.Context)) {}

// started returns the names of the jobs started, in the order of registration.
func (p *process) started() []string { return nil }

// wait returns when every started job has returned.
func (p *process) wait() {}

var _ = newProcess
