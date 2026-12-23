package vault

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

const (
	// rewrapEvery is the tick of the re-wrap job (§5.9).
	rewrapEvery = time.Minute
	// rewrapWarnEvery limits the line "key rewrap failing".
	rewrapWarnEvery = time.Minute
)

// RewrapStats is what the re-wrap job counts. Nothing in it names a tenant.
type RewrapStats struct {
	OK, Failed      int64
	Versions        map[string]int64 // key-encryption key versions by state
	ErasuresPending int64
}

// Rewrapper re-wraps the data keys of every tenant under the active version and retires the
// versions that wrap none (§5.9). It runs in the worker role; each tenant's keys are handled in
// that tenant's session, in one transaction. It reads and writes no credential: a credential's
// associated data name the data key version, not the key-encryption key (ADR 0033).
type Rewrapper struct {
	DB      *store.DB
	Keyring *Keyring
	Logger  *slog.Logger
	// StopAfter, when positive, ends the pass (it counts no failure) once it has moved that many data keys into
	// the organization form or under another version of an organization key: an interruption between two steps,
	// for the tests of the resumption. Zero in production.
	StopAfter int
	// OnInstallationKeys, when set, is called at the end of a pass that ran after the upgrade was complete with
	// the number of data keys that are not yet wrapped by an organization key (M79).
	OnInstallationKeys func(n int64)
	// OnOrganizationKeysPending, when set, is called at the end of a pass that ran after the upgrade was complete
	// with the number of live organization keys that are not in the configured form (M83).
	OnOrganizationKeysPending func(n int64)

	mu         sync.Mutex
	stats      RewrapStats
	rewrapped  map[string]int64 // data keys and organization keys this process re-wrapped, by the version they had
	failures   int64
	lastWarned time.Time
	moved      int // the data keys moved into the organization form in the running pass; for StopAfter
}

func (r *Rewrapper) logger() *slog.Logger {
	if r.Logger != nil {
		return r.Logger
	}
	return slog.New(slog.DiscardHandler)
}

// Run passes at once and then at every tick until ctx ends.
func (r *Rewrapper) Run(ctx context.Context) {
	t := time.NewTicker(rewrapEvery)
	defer t.Stop()
	for {
		_ = r.Pass(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Pass runs one pass. It reads the installation's key versions. Before the upgrade to organizations is complete
// (D-4) it does what it did in v0.4: while a version is retiring it re-wraps the data keys of every tenant that
// are not under the active one. After it, for every organization that is not deleted, it creates the missing
// active organization key, wraps the organization keys again under the active installation version, moves the
// data keys of the organization's tenants under the active organization key (from the v0.4 form, from an older
// version, or only the label) and retires the organization key versions that wrap none; a tenant that has no
// organization yet is handled as before. Then it retires the installation versions that wrap nothing. A tenant
// or an organization that fails is counted and logged and the others go on; only a pass without a failure
// retires versions. The error returned says that something failed, never what key was involved.
func (r *Rewrapper) Pass(ctx context.Context) error {
	versions, err := r.versions(ctx)
	if err != nil {
		return r.fail(err, false)
	}
	r.publish(ctx, versions)
	active, retiring := "", false
	for _, v := range versions {
		switch v.State {
		case stateActive:
			active = v.ID
		case stateRetiring:
			retiring = true
		}
	}
	complete, err := r.Keyring.UpgradeComplete(ctx)
	if err != nil {
		return r.fail(err, false)
	}
	if !retiring && !complete {
		r.succeeded()
		return nil
	}
	if active == "" {
		return r.fail(errors.New("vault: no key-encryption key version is active"), false)
	}
	r.mu.Lock()
	r.moved = 0
	r.mu.Unlock()

	failed := 0
	if complete {
		n, err := r.organizations(ctx, active, retiring)
		if err != nil {
			return err
		}
		failed += n
	}
	if retiring {
		// Every tenant before the completion, and after it the tenants that no organization has adopted yet.
		n, err := r.installation(ctx, active, complete)
		if err != nil {
			return err
		}
		failed += n
	}
	if failed > 0 {
		return fmt.Errorf("vault: %d data keys were not re-wrapped", failed)
	}

	var retired int32
	err = r.DB.Platform(ctx, func(c context.Context, tx store.Tx) error {
		var err error
		retired, err = queries.New(tx).RetireKEKVersions(c)
		return err
	})
	if err != nil {
		return r.fail(err, false)
	}
	after, err := r.versions(ctx)
	if err != nil {
		return r.fail(err, false)
	}
	r.publish(ctx, after)
	if retired > 0 {
		now := map[string]string{}
		for _, v := range after {
			now[v.ID] = v.State
		}
		for _, v := range versions {
			if v.State == stateRetiring && now[v.ID] == stateRetired {
				r.mu.Lock()
				n := r.rewrapped[v.ID]
				r.mu.Unlock()
				r.logger().Info("key rotation complete", "kek_version", v.ID, "rewrapped", n)
			}
		}
	}
	r.succeeded()
	return nil
}

// installation re-wraps the data keys that are not under the active installation version, in the session of
// each tenant, of every tenant or (unlinkedOnly) of those that no organization has adopted yet. It returns the
// number of tenants that failed; the error is the end of the pass.
func (r *Rewrapper) installation(ctx context.Context, active string, unlinkedOnly bool) (int, error) {
	var ids []string
	err := r.DB.Platform(ctx, func(c context.Context, tx store.Tx) error {
		var err error
		if unlinkedOnly {
			ids, err = queries.New(tx).ListUnlinkedTenantsForRewrap(c)
		} else {
			ids, err = queries.New(tx).ListTenantsForRewrap(c)
		}
		return err
	})
	if err != nil {
		return 0, r.fail(err, false)
	}
	failed := 0
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return failed, err
		}
		tid, err := tenant.ParseID(id)
		if err != nil {
			continue
		}
		if err := r.rewrapTenant(ctx, tid, active); err != nil {
			if ctx.Err() != nil {
				return failed, ctx.Err()
			}
			var stop *stopError
			if errors.As(err, &stop) { // the provider's key is not the active one: no tenant can be re-wrapped
				return failed, r.fail(stop.err, true)
			}
			failed++
			_ = r.fail(err, true)
		}
	}
	return failed, nil
}

// stopError ends a pass: the provider wraps under a version that is not the active one.
type stopError struct{ err error }

func (e *stopError) Error() string { return e.err.Error() }
func (e *stopError) Unwrap() error { return e.err }

const stateRetiring = "retiring"

// versions reads the key-encryption key versions in platform scope.
func (r *Rewrapper) versions(ctx context.Context) ([]queries.ListKEKVersionsRow, error) {
	var rows []queries.ListKEKVersionsRow
	err := r.DB.Platform(ctx, func(c context.Context, tx store.Tx) error {
		var err error
		rows, err = queries.New(tx).ListKEKVersions(c)
		return err
	})
	return rows, err
}

// publish refreshes the gauges (M50 and M51): the versions by state and the completed deletions
// whose key versions are not all retired. A failure to count leaves the earlier value.
func (r *Rewrapper) publish(ctx context.Context, versions []queries.ListKEKVersionsRow) {
	by := map[string]int64{stateActive: 0, stateRetiring: 0, stateRetired: 0}
	for _, v := range versions {
		by[v.State]++
	}
	var pending int64
	err := r.DB.Platform(ctx, func(c context.Context, tx store.Tx) error {
		var err error
		pending, err = queries.New(tx).CountPendingErasures(c)
		return err
	})
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stats.Versions = by
	if err == nil {
		r.stats.ErasuresPending = pending
	}
}

// rewrapTenant re-wraps the data keys of one tenant that are not under the active version, in the
// session of the tenant, in one transaction: either every key is under the active version or none
// changed. The plaintext keys are cleared when the function returns.
func (r *Rewrapper) rewrapTenant(ctx context.Context, tid tenant.ID, active string) error {
	counted := map[string]int64{}
	err := r.DB.WithTenant(ctx, tid, func(c context.Context, tx store.Tx) error {
		clear(counted)
		q := queries.New(tx)
		rows, err := q.LockDataKeysForRewrap(c, active)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if IsOrganizationForm(row.WrappedKey) { // an organization key wraps it: the organization pass moves it
				continue
			}
			if err := r.rewrapKey(c, q, tid, active, row); err != nil {
				return err
			}
			counted[row.KekVersion]++
		}
		return nil
	})
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.rewrapped == nil {
		r.rewrapped = map[string]int64{}
	}
	for v, n := range counted {
		r.rewrapped[v] += n
		r.stats.OK += n
	}
	return nil
}

// rewrapKey unwraps one data key with its version, wraps it with the active one under the same
// associated data, checks that the new value unwraps to the same bytes and replaces the row.
func (r *Rewrapper) rewrapKey(ctx context.Context, q *queries.Queries, tid tenant.ID, active string, row queries.LockDataKeysForRewrapRow) error {
	aad := DataAAD(tid, row.Version)
	plain, err := r.Keyring.p.Unwrap(ctx, row.KekVersion, row.WrappedKey, aad)
	if err != nil {
		return &rewrapError{cause: sealCause(err), err: err}
	}
	defer clear(plain)
	version, wrapped, err := r.Keyring.p.Wrap(ctx, plain, aad)
	if err != nil {
		return &rewrapError{cause: sealCause(err), err: err}
	}
	if version != active {
		return &stopError{err: &rewrapError{cause: "kek_replaced", err: ErrKeyReplaced}}
	}
	back, err := r.Keyring.p.Unwrap(ctx, version, wrapped, aad)
	if err != nil {
		return &rewrapError{cause: sealCause(err), err: err}
	}
	defer clear(back)
	if subtle.ConstantTimeCompare(plain, back) != 1 {
		return &rewrapError{cause: "data_key_unwrap", err: ErrUnwrap}
	}
	n, err := q.RewrapDataKey(ctx, queries.RewrapDataKeyParams{
		KekVersion: version, WrappedKey: wrapped, Version: row.Version, OldKekVersion: row.KekVersion,
	})
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("vault: a data key was not updated")
	}
	return nil
}

// rewrapError is a failure of the key material for one data key. Its text is a class; the
// provider's error is kept for errors.Is only.
type rewrapError struct {
	cause string
	err   error
}

func (e *rewrapError) Error() string { return "vault: a data key cannot be re-wrapped: " + e.cause }
func (e *rewrapError) Unwrap() error { return e.err }

// fail counts a failure and logs it at most once a minute; key says that the failure is one of a
// data key (M49 counts keys, not passes). It returns err.
func (r *Rewrapper) fail(err error, key bool) error {
	cause, class := "database", errorClass(err)
	var re *rewrapError
	if errors.As(err, &re) {
		cause, class = re.cause, "key"
	}
	r.mu.Lock()
	if key {
		r.stats.Failed++
	}
	r.failures++
	count := r.failures
	due := time.Since(r.lastWarned) >= rewrapWarnEvery
	if due {
		r.lastWarned = time.Now()
	}
	r.mu.Unlock()
	if due {
		r.logger().Warn("key rewrap failing", "cause", cause, "error_class", class, "failures", count)
	}
	return err
}

func (r *Rewrapper) succeeded() {
	r.mu.Lock()
	r.failures = 0
	r.mu.Unlock()
}

// errorClass is the class of an error that is not about key material.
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

// Stats returns the counters.
func (r *Rewrapper) Stats() RewrapStats {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.stats
	out.Versions = make(map[string]int64, len(r.stats.Versions))
	for k, v := range r.stats.Versions {
		out.Versions[k] = v
	}
	return out
}

// errStopAfter ends a pass that Rewrapper.StopAfter limits.
var errStopAfter = errors.New("vault: the pass was stopped by the test")

// organizations is the part of a pass that follows the completion of the upgrade: it visits every organization
// that is not deleted. It returns the number of failures; the error is the end of the pass.
func (r *Rewrapper) organizations(ctx context.Context, active string, retiring bool) (int, error) {
	var orgs []queries.ListOrganizationStatesRow
	err := r.DB.Platform(ctx, func(c context.Context, tx store.Tx) error {
		var err error
		orgs, err = queries.New(tx).ListOrganizationStates(c)
		return err
	})
	if err != nil {
		return 0, r.fail(err, false)
	}
	failed := 0
	var installationKeys int64
	for _, o := range orgs {
		if err := ctx.Err(); err != nil {
			return failed, err
		}
		if o.State == string(organization.StateDeleted) {
			continue
		}
		org, err := organization.ParseID(o.ID)
		if err != nil {
			continue
		}
		left, err := r.rewrapOrganization(ctx, org, active, retiring)
		installationKeys += left
		if err != nil {
			if ctx.Err() != nil {
				return failed, ctx.Err()
			}
			if errors.Is(err, errStopAfter) { // the test ends the pass: not a failure
				return failed, err
			}
			var stop *stopError
			if errors.As(err, &stop) {
				return failed, r.fail(stop.err, true)
			}
			failed++
			_ = r.fail(err, true)
		}
	}
	if left, err := r.unlinkedInstallationKeys(ctx); err == nil {
		installationKeys += left
	} else {
		return failed, r.fail(err, false)
	}
	if failed == 0 && r.OnInstallationKeys != nil {
		r.OnInstallationKeys(installationKeys)
	}
	if failed == 0 && r.OnOrganizationKeysPending != nil {
		if n, err := r.organizationKeysPending(ctx); err == nil {
			r.OnOrganizationKeysPending(n)
		}
	}
	return failed, nil
}

// organizationKeysPending counts the live organization keys whose form is not the configured one (M83).
func (r *Rewrapper) organizationKeysPending(ctx context.Context) (int64, error) {
	var n int64
	form := int32(r.Keyring.organizationKeyForm())
	err := r.DB.Platform(ctx, func(c context.Context, tx store.Tx) error {
		rows, err := queries.New(tx).CountOrganizationKEKsByForm(c)
		for _, row := range rows {
			if row.Form != form {
				n += row.Versions
			}
		}
		return err
	})
	return n, err
}

// unlinkedInstallationKeys counts the data keys of the tenants that no organization has adopted yet: all of them
// are in the installation form. It counts and locks nothing.
func (r *Rewrapper) unlinkedInstallationKeys(ctx context.Context) (int64, error) {
	var ids []string
	err := r.DB.Platform(ctx, func(c context.Context, tx store.Tx) error {
		var err error
		ids, err = queries.New(tx).ListUnlinkedTenantsForRewrap(c)
		return err
	})
	if err != nil {
		return 0, err
	}
	var n int64
	for _, id := range ids {
		tid, err := tenant.ParseID(id)
		if err != nil {
			continue
		}
		err = r.DB.WithTenant(ctx, tid, func(c context.Context, tx store.Tx) error {
			count, err := queries.New(tx).CountInstallationDataKeys(c)
			n += count
			return err
		})
		if err != nil {
			return 0, err
		}
	}
	return n, nil
}

// rewrapOrganization brings one organization in order: it creates the active key when there is none, wraps its
// keys again under the active installation version, moves the data keys of its tenants and retires the key
// versions that wrap none. It does nothing while the organization is in order. It returns the number of data keys
// of its tenants that are still not wrapped by an organization key.
func (r *Rewrapper) rewrapOrganization(ctx context.Context, org organization.ID, active string, retiring bool) (int64, error) {
	var keys []queries.PandokosOrganizationKek
	var usage []queries.OrganizationKEKUsageRow
	id := org.String()
	err := r.DB.Platform(ctx, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		var err error
		if keys, err = q.ListOrganizationKEKs(c, &id); err != nil {
			return err
		}
		usage, err = q.OrganizationKEKUsage(c, id)
		return err
	})
	if err != nil {
		return 0, err
	}
	var inInstallationForm int64
	activeVersion, need := int32(0), false
	form := r.Keyring.organizationKeyForm()
	inForm := func(k queries.PandokosOrganizationKek) bool { return len(k.WrappedKey) > 0 && k.WrappedKey[0] == form }
	for _, k := range keys {
		switch {
		case k.State == stateActive:
			activeVersion = k.Version
			// Stale: not under the active installation version, or not in the configured form (the setting was
			// turned on or off): the pass converts it.
			need = need || k.KekVersion == nil || *k.KekVersion != active || !inForm(k)
		case k.State != stateRetired:
			need = true // retiring: its data keys move, then it is retired
		}
	}
	need = need || activeVersion == 0
	for _, u := range usage {
		if u.Version == 0 {
			inInstallationForm = u.DataKeys
		}
		need = need || u.Version == 0 || (u.Version != activeVersion && u.DataKeys > 0)
	}
	if !need && retiring && activeVersion != 0 {
		// The keys are under the active installation version: the data keys may still carry another label, when
		// an earlier pass ended between the two steps.
		var stale int64
		err := r.DB.Platform(ctx, func(c context.Context, tx store.Tx) error {
			var err error
			stale, err = queries.New(tx).OrganizationKEKStale(c, queries.OrganizationKEKStaleParams{
				Organization: id, Version: activeVersion, KekVersion: active,
			})
			return err
		})
		if err != nil {
			return inInstallationForm, err
		}
		need = stale > 0
	}
	if !need {
		return inInstallationForm, nil
	}

	if activeVersion == 0 {
		err := r.DB.Platform(ctx, func(c context.Context, tx store.Tx) error {
			_, err := r.Keyring.CreateOrganizationKey(c, tx, org)
			return err
		})
		if isOrganizationClosed(err) { // erased or being erased since the listing: no key, nothing to do
			return 0, nil
		}
		if err != nil && !isKeyCreationRace(err) {
			return inInstallationForm, replacedOr(err)
		}
		// Another worker may have created it: read the versions again.
		if err := r.DB.Platform(ctx, func(c context.Context, tx store.Tx) error {
			var err error
			keys, err = queries.New(tx).ListOrganizationKEKs(c, &id)
			return err
		}); err != nil {
			return inInstallationForm, err
		}
	}
	for _, k := range keys {
		if k.State == stateRetired || (k.KekVersion != nil && *k.KekVersion == active && inForm(k)) {
			continue
		}
		from := ""
		if k.KekVersion != nil {
			from = *k.KekVersion
		}
		err := r.DB.Platform(ctx, func(c context.Context, tx store.Tx) error {
			return r.Keyring.RewrapOrganizationKey(c, tx, org, k.Version)
		})
		if err != nil {
			return inInstallationForm, replacedOr(err)
		}
		r.count(map[string]int64{from: 1})
	}

	// A secret that cannot be sealed again does not hold the tenants back: the database does not retire the version that
	// still seals it, and the failure is reported when the organization is done.
	resealErr := errors.Join(r.resealWebhook(ctx, org), r.resealSigninProvider(ctx, org), r.resealRecords(ctx, org))
	if resealErr != nil && ctx.Err() != nil {
		return inInstallationForm, resealErr
	}

	var tenants []string
	err = r.DB.Platform(ctx, func(c context.Context, tx store.Tx) error {
		var err error
		tenants, err = queries.New(tx).ListOrganizationTenantsForRewrap(c, id)
		return err
	})
	if err != nil {
		return inInstallationForm, err
	}
	var retired int32
	failed := 0
	for _, t := range tenants {
		if err := ctx.Err(); err != nil {
			return inInstallationForm, err
		}
		tid, err := tenant.ParseID(t)
		if err != nil {
			continue
		}
		converted, err := r.moveTenant(ctx, tid)
		inInstallationForm -= converted
		if err != nil {
			var stop *stopError
			if ctx.Err() != nil || errors.Is(err, errStopAfter) || errors.As(err, &stop) {
				return inInstallationForm, err
			}
			failed++
			_ = r.fail(err, true)
		}
	}
	if failed > 0 {
		return inInstallationForm, fmt.Errorf("vault: %d data keys of an organization were not moved", failed)
	}
	err = r.DB.Platform(ctx, func(c context.Context, tx store.Tx) error {
		n, err := queries.New(tx).RetireOrganizationKEKs(c, id)
		retired = n
		return err
	})
	if retired > 0 {
		r.Keyring.Invalidate(org) // this process forgets the keys that were destroyed
	}
	if err == nil {
		err = resealErr
	}
	return max(inInstallationForm, 0), err
}

// resealWebhook seals the secrets of the organization's event webhook again under the active key version, before a
// retiring version is retired: the database refuses to retire a version that still seals one.
func (r *Rewrapper) resealWebhook(ctx context.Context, org organization.ID) error {
	var (
		resealed bool
		version  int32
	)
	err := r.DB.WithOrganization(ctx, org, func(c context.Context, tx store.Tx) (err error) {
		resealed, version, err = r.Keyring.ResealOrganizationWebhook(c, tx, org, time.Now())
		return err
	})
	if err != nil {
		return err
	}
	if resealed {
		r.logger().Info("organization webhook secret resealed", slog.String("organization_id", org.String()), slog.Int("version", int(version)))
	}
	return nil
}

// resealSigninProvider seals the client secret of the organization's sign-in provider again under the active key
// version, for the same reason, and records it in the platform's log as it did in the organization's.
func (r *Rewrapper) resealSigninProvider(ctx context.Context, org organization.ID) error {
	var (
		resealed bool
		version  int32
	)
	err := r.DB.WithOrganization(ctx, org, func(c context.Context, tx store.Tx) (err error) {
		resealed, version, err = r.Keyring.ResealOrganizationSigninProvider(c, tx, org)
		return err
	})
	if err != nil || !resealed {
		return err
	}
	err = r.DB.Platform(ctx, func(c context.Context, tx store.Tx) error {
		return queries.New(tx).InsertPlatformAuditEvent(c, queries.InsertPlatformAuditEventParams{
			ActorType: "host", ActorName: "organization key", Action: ResealAuditAction, ResourceType: "organization_signin_provider",
			ResourceID: org.String(), Outcome: "success", Detail: resealDetail(version),
		})
	})
	r.logger().Info("organization signin secret resealed", slog.String("organization_id", org.String()), slog.Int("version", int(version)))
	return err
}

// resealRecords seals the secrets that modules own for the organization again under the active key version, for the
// same reason.
func (r *Rewrapper) resealRecords(ctx context.Context, org organization.ID) error {
	var n int
	var failed error
	err := r.DB.WithOrganization(ctx, org, func(c context.Context, tx store.Tx) error {
		n, failed = r.Keyring.ResealOrganizationSecrets(c, tx, org)
		if n > 0 {
			return nil // what was sealed again is kept; the record that failed is reported after the commit
		}
		return failed
	})
	if err == nil {
		err = failed
	}
	if n > 0 {
		r.logger().Info("organization secrets resealed", slog.String("organization_id", org.String()), slog.Int("count", n))
	}
	return err
}

// isOrganizationClosed reports whether a key was refused because the organization is deleting or deleted.
func isOrganizationClosed(err error) bool {
	_, name, ok := store.ConstraintViolation(err)
	return ok && name == "organization_kek_organization_state"
}

// replacedOr turns the refusal of a wrap under a key-encryption key version that is not the active one into the
// end of the pass (as in v0.4: the provider of this process is not the installation's active key); other errors
// pass.
func replacedOr(err error) error {
	if _, name, ok := store.ConstraintViolation(err); ok && (name == "organization_kek_kek_active" || name == "tenant_data_key_kek_active") {
		return &stopError{err: &rewrapError{cause: "kek_replaced", err: ErrKeyReplaced}}
	}
	return err
}

// isKeyCreationRace reports whether a key creation failed because another worker made the same version.
func isKeyCreationRace(err error) bool {
	_, name, ok := store.ConstraintViolation(err)
	return ok && (name == "organization_kek_version_order" || name == "organization_kek_active_key" || name == "organization_kek_pkey")
}

// moveTenant moves the data keys of one tenant under the active key of its organization, in the session of the
// tenant, in one transaction: either every key is where it belongs or none changed. It returns the number of data
// keys that left the installation form.
func (r *Rewrapper) moveTenant(ctx context.Context, tid tenant.ID) (int64, error) {
	counted := map[string]int64{}
	var converted int64
	err := r.DB.WithTenant(ctx, tid, func(c context.Context, tx store.Tx) error {
		clear(counted)
		converted = 0
		cur, found, err := tenantKEK(c, tx, nil)
		if err != nil || !found {
			return err
		}
		q := queries.New(tx)
		rows, err := q.LockDataKeysToMove(c, queries.LockDataKeysToMoveParams{OrganizationVersion: cur.version, KekVersion: cur.kekVersion})
		if err != nil {
			return err
		}
		for _, row := range rows {
			fromInstallation, moved, err := r.moveKey(c, tx, q, tid, cur, row)
			if err != nil {
				return replacedOr(err)
			}
			if moved {
				counted[row.KekVersion]++
			}
			if fromInstallation {
				converted++
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	r.count(counted)
	return converted, nil
}

// moveKey moves one data key under the active key of its organization, cur. A key that is there with the label of
// the installation version that wraps cur is left alone; one that lacks the label only gets it. Otherwise it is
// unwrapped, wrapped by the keyring, unwrapped again and compared, and the row is replaced.
func (r *Rewrapper) moveKey(ctx context.Context, tx store.Tx, q *queries.Queries, tid tenant.ID, cur orgKEK, row queries.LockDataKeysToMoveRow) (fromInstallation, moved bool, err error) {
	if IsOrganizationForm(row.WrappedKey) {
		ov, err := organizationFormVersion(row.WrappedKey)
		if err != nil {
			return false, false, &rewrapError{cause: "data_key_unwrap", err: ErrUnwrap}
		}
		if ov == cur.version {
			if row.KekVersion == cur.kekVersion {
				return false, false, nil
			}
			return false, true, r.update(ctx, q, row, cur.kekVersion, row.WrappedKey)
		}
	} else {
		fromInstallation = true
	}
	r.mu.Lock()
	stop := r.StopAfter > 0 && r.moved >= r.StopAfter
	r.mu.Unlock()
	if stop {
		return false, false, errStopAfter
	}
	plain, err := r.Keyring.UnwrapDataKey(ctx, tx, tid, row.Version, row.KekVersion, row.WrappedKey)
	if err != nil {
		return false, false, &rewrapError{cause: sealCause(err), err: err}
	}
	defer clear(plain)
	kek, wrapped, err := r.Keyring.WrapDataKey(ctx, tx, tid, row.Version, plain)
	if err != nil {
		return false, false, &rewrapError{cause: sealCause(err), err: err}
	}
	if !IsOrganizationForm(wrapped) {
		return false, false, &rewrapError{cause: "kek_unavailable", err: ErrKeyVersionUnknown}
	}
	back, err := r.Keyring.UnwrapDataKey(ctx, tx, tid, row.Version, kek, wrapped)
	if err != nil {
		return false, false, &rewrapError{cause: sealCause(err), err: err}
	}
	defer clear(back)
	if subtle.ConstantTimeCompare(plain, back) != 1 {
		return false, false, &rewrapError{cause: "data_key_unwrap", err: ErrUnwrap}
	}
	if err := r.update(ctx, q, row, kek, wrapped); err != nil {
		return false, false, err
	}
	r.mu.Lock()
	r.moved++
	r.mu.Unlock()
	return fromInstallation, true, nil
}

// update replaces a data key row that the transaction holds locked.
func (r *Rewrapper) update(ctx context.Context, q *queries.Queries, row queries.LockDataKeysToMoveRow, kekVersion string, wrapped []byte) error {
	n, err := q.RewrapDataKey(ctx, queries.RewrapDataKeyParams{
		KekVersion: kekVersion, WrappedKey: wrapped, Version: row.Version, OldKekVersion: row.KekVersion,
	})
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("vault: a data key was not updated")
	}
	return nil
}

// count adds re-wrapped keys, by the version they had, to the statistics.
func (r *Rewrapper) count(by map[string]int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.rewrapped == nil {
		r.rewrapped = map[string]int64{}
	}
	for v, n := range by {
		r.rewrapped[v] += n
		r.stats.OK += n
	}
}
