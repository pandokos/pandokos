// Package governance holds the job of the worker that keeps the gateway's governance of organizations: it removes
// the grants, ceilings and settings of organizations that are deleted (sprint 13.3, ADR 0092).
package governance

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
)

// Job is the job "governance" of the worker role: every pass it purges the grants, ceilings and settings of
// organizations that are deleted. The statement is safe on several workers.
type Job struct {
	DB       *store.DB // the worker pool
	Interval time.Duration
	Log      *slog.Logger
}

func (j *Job) logger() *slog.Logger {
	if j.Log != nil {
		return j.Log
	}
	return slog.New(slog.DiscardHandler)
}

// Run passes at once and then at every interval until ctx ends.
func (j *Job) Run(ctx context.Context) {
	interval := j.Interval
	if interval <= 0 {
		interval = time.Minute
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		_ = j.Pass(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Pass runs one pass. A failure is logged with its class and returned.
func (j *Job) Pass(ctx context.Context) error {
	err := j.pass(ctx)
	if err != nil && ctx.Err() == nil {
		class := "other"
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			class = "timeout"
		case store.IsUnavailable(err):
			class = "unavailable"
		case store.SQLState(err) != "":
			class = "database"
		}
		j.logger().Warn("governance job failing", "error_class", class)
	}
	return err
}

func (j *Job) pass(ctx context.Context) error {
	return j.DB.Platform(ctx, func(c context.Context, tx store.Tx) error {
		_, err := queries.New(tx).PurgeGovernance(c)
		return err
	})
}
