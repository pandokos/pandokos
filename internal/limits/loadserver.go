package limits

import (
	"context"
	"log/slog"
	"time"
)

// BlockingPopper is what LoadServer needs of the counter store's connection beyond Scripter: a pop that waits.
// The adapter of cmd/pandokos returns a Scripter that also implements it; internal/limits imports neither
// the client library nor internal/valkey.
type BlockingPopper interface {
	// BlockingPop removes and returns the head of the list at key, waiting up to wait for one.
	BlockingPop(ctx context.Context, key string, wait time.Duration) (value string, ok bool, err error)
}

// LoadServerOptions configure a LoadServer.
type LoadServerOptions struct {
	Store      *Shared        // required
	Queue      BlockingPopper // required: the connection the pop waits on
	Reconciler Ensurer        // required: the code of today that reads the ledger and installs
	Logger     *slog.Logger
	Now        func() time.Time
}

// LoadServer is the worker's side of the load: it takes requests from the queue and serves them.
type LoadServer struct{}

// NewLoadServer returns a LoadServer.
func NewLoadServer(LoadServerOptions) (*LoadServer, error) { return nil, errRemoteNotImplemented }

// Run serves requests until ctx ends.
func (s *LoadServer) Run(_ context.Context) {}
