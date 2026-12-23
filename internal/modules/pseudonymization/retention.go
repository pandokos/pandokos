package pseudonymization

// The worker's removal of the entries that no call used for longer than their tenant keeps them. It reads no sealed
// value, writes no audit row, and its line holds counts alone.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/store"
	kqueries "github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/telemetry"
)

const (
	retentionEvery  = time.Hour        // the time between two passes
	retentionTenant = 30 * time.Second // after this long a tenant is left for the next pass
)

type retention struct {
	db      *store.DB
	store   *psstore.Store
	log     *slog.Logger
	metrics *telemetry.Metrics // nil records nothing

	failures int
}

func newRetention(k module.Kernel, db *store.DB) *retention {
	r := &retention{db: db, store: psstore.New(psstore.Options{DB: db, Logger: k.Logger}), log: k.Logger}
	if k.Telemetry != nil {
		r.metrics, _ = k.Telemetry()
	}
	return r
}

// run makes a pass when it starts and every hour until ctx ends.
func (r *retention) run(ctx context.Context) {
	tick := time.NewTicker(retentionEvery)
	defer tick.Stop()
	for {
		r.report(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// removed is what a pass deleted.
type removed struct{ entries, scopes, tenants int }

// report makes a pass and writes its lines.
func (r *retention) report(ctx context.Context) {
	defer func() {
		if rec := recover(); rec != nil {
			r.log.Error("panic recovered", "panic_type", fmt.Sprintf("%T", rec), "stack", string(debug.Stack()))
		}
	}()
	n, err := r.pass(ctx)
	if n.entries > 0 {
		r.log.Info("pseudonymization retention applied", "entries", n.entries, "scopes", n.scopes, "tenants", n.tenants)
	}
	if ctx.Err() != nil {
		return
	}
	if err == nil {
		r.failures = 0
		return
	}
	r.failures++
	r.log.Warn("pseudonymization retention failing", "error_class", errorClass(err), "sqlstate", store.SQLState(err), "failures", r.failures)
}

// pass removes what is due of every tenant that is active or suspended. A tenant or a scope that fails does not stop
// the others; the error is the first failure.
func (r *retention) pass(ctx context.Context) (n removed, err error) {
	var ids []string
	if err := r.db.Platform(ctx, func(ctx context.Context, tx store.Tx) (err error) {
		ids, err = kqueries.New(tx).ListTenantsForWorker(ctx)
		return err
	}); err != nil {
		return n, err
	}
	for _, s := range ids {
		if ctx.Err() != nil {
			return n, ctx.Err()
		}
		id, perr := tenant.ParseID(s)
		if perr != nil {
			continue
		}
		if terr := r.tenant(ctx, id, &n); terr != nil && err == nil {
			err = terr
		}
	}
	return n, err
}

// tenant removes the due entries of one tenant, scope by scope, each batch in a transaction of its own. A scope that
// is busy waits for the next pass.
func (r *retention) tenant(ctx context.Context, id tenant.ID, n *removed) (first error) {
	days, err := r.store.RetentionDays(ctx, id)
	if err != nil || days == 0 {
		return err
	}
	scopes, err := r.store.UnusedScopes(ctx, id, days)
	if err != nil {
		return err
	}
	deadline := time.Now().Add(retentionTenant)
	entries := 0
	defer func() {
		if entries > 0 {
			n.tenants++
		}
	}()
	for _, scope := range scopes {
		inScope := 0
		for ctx.Err() == nil && !time.Now().After(deadline) {
			deleted, err := r.store.Expire(ctx, id, scope, days)
			if err != nil {
				if !errors.Is(err, psstore.ErrBusy) && first == nil {
					first = err
				}
				break
			}
			inScope += deleted
			r.metrics.PseudonymizationRetention(deleted)
			if deleted < psstore.ExpireBatch { // nothing more is due in this scope
				break
			}
		}
		if inScope > 0 {
			entries += inScope
			n.entries += inScope
			n.scopes++
		}
	}
	return first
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
