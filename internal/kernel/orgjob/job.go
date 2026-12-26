package orgjob

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// warnEvery limits the line "organization job failing".
const warnEvery = time.Minute

// Job is the job "organizations" of the worker role. Every statement it runs is a function of the database that
// is safe on several workers at once: the adoption and the erasure lock what they change, and the retention
// removes rows that are already gone for the other worker without harm.
type Job struct {
	DB          *store.DB // the worker pool
	AuditMonths int       // retention.audit_months
	Interval    time.Duration
	Logger      *slog.Logger
	Now         func() time.Time // the clock of the process; nil is time.Now
	// Invalidate, when set, is called with an organization whose keys this pass destroyed (its erasure): the
	// process forgets what it cached of them. The other processes learn it from the notification
	// organization:<id> or, where none listens, from the lifetime of their cache.
	Invalidate func(organization.ID)
	// AfterErasures, when set, is called at the end of each pass, after the erasures: the destruction of the transit
	// keys of the organizations erased (sprint 13.4). Its error counts as a failure of the pass.
	AfterErasures func(ctx context.Context) error

	mu         sync.Mutex
	failures   int64
	lastWarned time.Time
}

func (j *Job) logger() *slog.Logger {
	if j.Logger != nil {
		return j.Logger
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

// Pass runs one pass: the retention of the audit log of each organization, the adoption of the federated users of
// the active ones and the erasure of those that are being deleted. A step that fails is counted and logged and
// the others go on; the error returned says that something failed, never what.
func (j *Job) Pass(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var errs []error
	var orgs []queries.ListOrganizationStatesRow
	err := j.DB.Platform(ctx, func(c context.Context, tx store.Tx) error {
		var err error
		orgs, err = queries.New(tx).ListOrganizationStates(c)
		return err
	})
	if err != nil {
		errs = append(errs, err)
	}
	// The function cuts by the clock of the database: while it and the process's clock are too far apart, no log is
	// cut and the rest of the pass goes on. The retention job of the same worker logs it.
	auditMonths := j.AuditMonths
	if auditMonths > 0 {
		if err := j.DB.CheckClock(ctx, j.Now); err != nil {
			auditMonths = 0
			if !errors.Is(err, store.ErrClockDiffers) {
				errs = append(errs, err)
			}
		}
	}
	for _, o := range orgs {
		if err := ctx.Err(); err != nil {
			return err
		}
		id, err := organization.ParseID(o.ID)
		if err != nil {
			continue
		}
		if err := j.DB.WithOrganization(ctx, id, func(c context.Context, tx store.Tx) error {
			_, err := queries.New(tx).OrganizationRetention(c, int32(auditMonths)) //nolint:gosec // retention.audit_months is a small configured number
			return err
		}); err != nil {
			errs = append(errs, err)
		}
		if o.State == string(organization.StateActive) {
			if _, err := j.DB.OrganizationAdoptFederated(ctx, id); err != nil {
				errs = append(errs, err)
			}
		}
		if o.State != string(organization.StateDeleting) {
			continue
		}
		var res string
		if err := j.DB.Platform(ctx, func(c context.Context, tx store.Tx) error {
			var err error
			res, err = queries.New(tx).EraseOrganization(c, o.ID)
			return err
		}); err != nil {
			errs = append(errs, err)
		} else if res == "erased" && j.Invalidate != nil {
			j.Invalidate(id)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if j.AfterErasures != nil {
		if err := j.AfterErasures(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return j.fail(errs[0], len(errs))
	}
	j.mu.Lock()
	j.failures = 0
	j.mu.Unlock()
	return nil
}

// fail counts a failed pass and logs it at most once a minute, with the class of the first error only.
func (j *Job) fail(err error, steps int) error {
	class := "other"
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		class = "timeout"
	case store.IsUnavailable(err):
		class = "unavailable"
	case store.SQLState(err) != "":
		class = "database"
	}
	j.mu.Lock()
	j.failures++
	count := j.failures
	due := time.Since(j.lastWarned) >= warnEvery
	if due {
		j.lastWarned = time.Now()
	}
	j.mu.Unlock()
	if due {
		j.logger().Warn("organization job failing", "error_class", class, "steps", steps, "failures", count)
	}
	return fmt.Errorf("orgjob: %d steps of the pass failed", steps)
}
