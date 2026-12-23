package credentialbroker

// The worker's removal of the records of calls that are older than the configured retention.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	kqueries "github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/queries"
)

const (
	retentionEvery   = time.Hour        // the time between two passes
	retentionBatch   = 5000             // the records of one deletion
	retentionTenant  = 30 * time.Second // the time one tenant may take in one pass
	retentionLineGap = time.Hour        // "connection call retention failing" at most this often
)

// callRetention removes the records of calls older than keep, tenant by tenant.
type callRetention struct {
	db   *store.DB
	log  *slog.Logger
	keep time.Duration

	failures     int
	lastFailLine time.Time
}

// Run makes a pass when it starts and every hour until ctx ends.
func (c *callRetention) Run(ctx context.Context) {
	// Without a retention of a whole hour nothing is removed: a cut-off of now would remove every record.
	if c.keep < time.Hour {
		return
	}
	tick := time.NewTicker(retentionEvery)
	defer tick.Stop()
	for {
		c.report(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// report makes a pass and writes its lines.
func (c *callRetention) report(ctx context.Context) {
	defer func() {
		if rec := recover(); rec != nil {
			c.log.Error("panic recovered", "panic_type", fmt.Sprintf("%T", rec), "stack", string(debug.Stack()))
		}
	}()
	removed, err := c.pass(ctx)
	if removed > 0 {
		c.log.Info("connection call retention applied", "records", removed)
	}
	if ctx.Err() != nil {
		return
	}
	if err == nil {
		c.failures = 0
		return
	}
	c.failures++
	if c.lastFailLine.IsZero() || time.Since(c.lastFailLine) >= retentionLineGap {
		c.lastFailLine = time.Now()
		c.log.Warn("connection call retention failing", "error_class", errorClass(err), "sqlstate", store.SQLState(err), "failures", c.failures)
	}
}

// pass removes what is due of every tenant that is active or suspended, and returns how many records it removed. A
// tenant that fails does not stop the others; the error is the first failure.
func (c *callRetention) pass(ctx context.Context) (removed int64, err error) {
	var ids []string
	if err := c.db.Platform(ctx, func(ctx context.Context, tx store.Tx) (err error) {
		ids, err = kqueries.New(tx).ListTenantsForWorker(ctx)
		return err
	}); err != nil {
		return 0, err
	}
	for _, s := range ids {
		if ctx.Err() != nil {
			return removed, ctx.Err()
		}
		id, perr := tenant.ParseID(s)
		if perr != nil {
			continue
		}
		n, terr := c.tenant(ctx, id)
		removed += n
		if terr != nil && err == nil {
			err = terr
		}
	}
	return removed, err
}

// tenant removes the due records of one tenant, batch by batch, until a batch is not full or its time is over.
func (c *callRetention) tenant(ctx context.Context, id tenant.ID) (removed int64, err error) {
	hours := int32(c.keep / time.Hour) //nolint:gosec // 24 to 87600 by the configuration
	deadline := time.Now().Add(retentionTenant)
	for {
		var n int64
		if err := c.db.WithTenant(ctx, id, func(ctx context.Context, tx store.Tx) (err error) {
			n, err = queries.New(tx).DeleteConnectionCallsBefore(ctx, queries.DeleteConnectionCallsBeforeParams{Hours: hours, Batch: retentionBatch})
			return err
		}); err != nil {
			return removed, err
		}
		removed += n
		if n < retentionBatch || time.Now().After(deadline) {
			return removed, nil
		}
		if err := ctx.Err(); err != nil {
			return removed, err
		}
	}
}

// errorClass is the kind of a failure of a pass, as the log lines of the other jobs name it.
func errorClass(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case store.IsUnavailable(err):
		return "unavailable"
	case store.SQLState(err) != "":
		return "database"
	default:
		return "other"
	}
}
