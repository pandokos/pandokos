package limits

import (
	"context"
	"errors"
	"log/slog"

	"github.com/pandokos/pandokos/internal/tenant"
)

// The errors of a load that goes through the counter store to a worker (sprint 8.2, section 5.6). The resolver
// treats each as a failure of the store for the request: 503 under refuse, unverified under allow.
var (
	// ErrNoWorker: no live worker is known to this instance.
	ErrNoWorker = errors.New("limits: no worker is running")
	// ErrLoadTimeout: the worker did not install the counters within the bound of a load.
	ErrLoadTimeout = errors.New("limits: the counters were not loaded in time")
	// ErrLoadQueueFull: the queue of load requests is full.
	ErrLoadQueueFull = errors.New("limits: the load queue is full")
)

// errRemoteNotImplemented marks the declarations that part C of sprint 8.2 fills in.
var errRemoteNotImplemented = errors.New("limits: not implemented")

// RemoteOptions configure a Remote.
type RemoteOptions struct {
	Store  *Shared // required
	Logger *slog.Logger
}

// Remote is the Ensurer of a process without the worker role: it asks a worker, through the counter store,
// to load the period counters from the ledger.
type Remote struct{}

// NewRemote returns a Remote.
func NewRemote(RemoteOptions) (*Remote, error) { return nil, errRemoteNotImplemented }

// Ensure makes sure the period counters of ls are loaded, by asking a worker.
func (r *Remote) Ensure(_ context.Context, _ tenant.ID, _ []Limit) error {
	return errRemoteNotImplemented
}
