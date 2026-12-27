package credentialbroker

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/queries"
)

// The period of the worker's hygiene of consents.
const hygieneEvery = 5 * time.Minute

// hygiene deletes, on the worker's pool, what no other process is left to delete: the queued revocations that no
// sender took in time, the grants whose application changed and the started consents past their time, which it does not
// count.
type hygiene struct {
	db  *store.DB
	log *slog.Logger
}

// run makes a pass when it starts and every five minutes until ctx ends.
func (h hygiene) run(ctx context.Context) {
	tick := time.NewTicker(hygieneEvery)
	defer tick.Stop()
	for {
		h.pass(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (h hygiene) pass(ctx context.Context) {
	defer func() {
		if rec := recover(); rec != nil {
			h.log.Error("panic recovered", "panic_type", fmt.Sprintf("%T", rec), "stack", string(debug.Stack()))
		}
	}()
	var done queries.ConnectionHygieneRow
	err := h.db.Unscoped(ctx, func(ctx context.Context, tx store.Tx) (err error) {
		done, err = queries.New(tx).ConnectionHygiene(ctx)
		return err
	})
	switch {
	case err != nil:
		if ctx.Err() == nil {
			h.log.Warn("connection hygiene failed", "error", err.Error())
		}
	case done.Revocations > 0 || done.Grants > 0:
		h.log.Info("connection hygiene", "revocations", done.Revocations, "voided_grants", done.Grants)
	}
}
