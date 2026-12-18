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
	// Invalidate, when set, is called with an organization whose keys this pass destroyed (its erasure): the
	// process forgets what it cached of them. The other processes learn it from the notification
	// organization:<id> or, where none listens, from the lifetime of their cache.
	Invalidate func(organization.ID)
	// OnLegacy, when set, is called after each pass that read the list of what stays in the model of v0.4, once
	// for each kind with the number of entries (0 included): the gauge M80.
	OnLegacy func(kind string, n int64)
	// AfterErasures, when set, is called at the end of each pass, after the erasures: the destruction of the transit
	// keys of the organizations erased (sprint 13.4). Its error counts as a failure of the pass.
	AfterErasures func(ctx context.Context) error

	mu         sync.Mutex
	failures   int64
	lastWarned time.Time
	// lastLegacy holds the counts of the last warning line about what stays legacy (nil before the first pass), so
	// that the line is written on the first pass and when a count changes, not on every pass.
	lastLegacy *legacyCounts
	lastSkip   time.Time
}

// legacyCounts are the numbers of the warning line about what stays legacy.
type legacyCounts struct {
	platformIssuers, tenantIssuers, identities, users, federatedUsers int64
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

// AdoptTenants gives every tenant that has no organization one of its own and returns the number of organizations
// created (the admin and the worker role both may call it, in platform scope).
func AdoptTenants(ctx context.Context, db *store.DB) (int, error) {
	var n int32
	err := db.Platform(ctx, func(c context.Context, tx store.Tx) error {
		var err error
		n, err = queries.New(tx).AdoptTenants(c)
		return err
	})
	return int(n), err
}

// legacyKinds are the kinds of what the database lists as legacy (the closed list of M80).
var legacyKinds = []string{"platform_issuer", "identity", "tenant_issuer", "user", "federated_users"}

// Pass runs one pass: the adoption of the tenants without an organization and of the platform keys without an
// account, the conversion of identity, the count of what stays legacy, the retention of the audit log of
// each organization and the erasure of those that are being deleted. A step that fails is counted and logged and
// the others go on; the error returned says that something failed, never what.
func (j *Job) Pass(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var errs []error
	if _, err := AdoptTenants(ctx, j.DB); err != nil {
		errs = append(errs, err)
	}
	if _, err := j.DB.AdoptPlatformKeys(ctx); err != nil {
		errs = append(errs, err)
	}
	if conv, err := j.DB.ConvertIdentity(ctx); err != nil {
		errs = append(errs, err)
	} else {
		if conv.TenantIssuers+conv.PlatformIssuers+conv.Users > 0 {
			j.logger().Info("identity converted", "complete", conv.Complete, "tenant_issuers", conv.TenantIssuers,
				"platform_issuers", conv.PlatformIssuers, "users", conv.Users)
		}
		if conv.FailedTenants > 0 {
			j.warnSkipped(conv.FailedTenants)
		}
	}
	if err := j.reportLegacy(ctx); err != nil {
		errs = append(errs, err)
	}
	var orgs []queries.ListOrganizationStatesRow
	err := j.DB.Platform(ctx, func(c context.Context, tx store.Tx) error {
		var err error
		orgs, err = queries.New(tx).ListOrganizationStates(c)
		return err
	})
	if err != nil {
		errs = append(errs, err)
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
			_, err := queries.New(tx).OrganizationRetention(c, int32(j.AuditMonths)) //nolint:gosec // retention.audit_months is a small configured number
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

// reportLegacy sets the gauge M80 from the list of what stays in the model of v0.4 and, when anything stays, writes
// one line for the pass.
func (j *Job) reportLegacy(ctx context.Context) error {
	var rows []queries.ListLegacyIdentitiesRow
	if err := j.DB.Platform(ctx, func(c context.Context, tx store.Tx) error {
		var err error
		rows, err = queries.New(tx).ListLegacyIdentities(c)
		return err
	}); err != nil {
		return err
	}
	// Each entry counts one, except the line of the federated users, whose single row carries the number of users.
	counts := map[string]int64{}
	for _, r := range rows {
		if r.Kind == "federated_users" {
			counts[r.Kind] += r.Tenants
			continue
		}
		counts[r.Kind]++
	}
	if j.OnLegacy != nil {
		for _, k := range legacyKinds {
			j.OnLegacy(k, counts[k])
		}
	}
	now := legacyCounts{platformIssuers: counts["platform_issuer"], tenantIssuers: counts["tenant_issuer"],
		identities: counts["identity"], users: counts["user"], federatedUsers: counts["federated_users"]}
	j.mu.Lock()
	changed := j.lastLegacy == nil || *j.lastLegacy != now
	j.lastLegacy = &now
	j.mu.Unlock()
	if len(rows) > 0 && changed {
		j.logger().Warn("legacy identity remains", "platform_issuers", now.platformIssuers, "tenant_issuers", now.tenantIssuers,
			"identities", now.identities, "users", now.users, "federated_users", now.federatedUsers)
	}
	return nil
}

// warnSkipped logs, at most once a minute, that the conversion of some tenants raised and was rolled back.
func (j *Job) warnSkipped(n int) {
	j.mu.Lock()
	due := time.Since(j.lastSkip) >= warnEvery
	if due {
		j.lastSkip = time.Now()
	}
	j.mu.Unlock()
	if due {
		j.logger().Warn("identity conversion skipped tenants", "tenants", n)
	}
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
