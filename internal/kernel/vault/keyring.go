package vault

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// organizationSchema is the schema version that holds the organization key (migration 0021): the upgrade
// that is complete when a row of upgrade_completed names this version or a later one.
const organizationSchema int32 = 21

// defaultOrganizationKeyTTL is the lifetime of a cached organization key when KeyringOptions.TTL is zero:
// the default of cache.data_key_ttl.
const defaultOrganizationKeyTTL = 5 * time.Minute

// Keyring wraps and unwraps the data keys of tenants (ADR 0090). A data key is wrapped by the key of the
// tenant's organization once the upgrade to organizations is complete (D-4); the organization key is wrapped
// by the installation's key provider and kept in memory for a short time, zeroed when it leaves. Before that,
// and for every data key written by v0.4, the form is the one of the provider (0x01, 0x02), which stays
// readable for ever. A Keyring never returns, logs or prints key bytes.
type Keyring struct {
	p   KeyProvider
	db  *store.DB // nil for InstallationKeyring
	ttl time.Duration
	now func() time.Time
	log *slog.Logger

	orgKeys OrganizationKeyService // the transit key of each organization; nil when the setting is off

	complete   atomic.Bool // the upgrade is complete: once true, it stays
	onComplete func()      // called once, when this keyring first sees the upgrade complete

	mu        sync.Mutex
	keys      map[orgKeyID]*orgKeyEntry
	epoch     uint64 // bumped by every invalidation, so a read that raced one is not cached
	nextSweep time.Time
}

type orgKeyID struct {
	org     organization.ID
	version int32
}

type orgKeyEntry struct {
	key     []byte
	expires time.Time
}

// KeyringOptions are the arguments of NewKeyring.
type KeyringOptions struct {
	Provider KeyProvider      // wraps and unwraps; required
	DB       *store.DB        // any role's pool: the keyring reads the key of the tenant's organization; required
	TTL      time.Duration    // 1 s to 15 m; 5 m when zero (cache.data_key_ttl)
	Now      func() time.Time // time.Now when nil
	Logger   *slog.Logger     // the debug line "vault cache flushed" (reason "full"); discarded when nil
	// OrganizationKeys, when set, wraps the key of each organization with a transit key of its own (the form 0x05,
	// sprint 13.4); nil keeps them wrapped by the installation's provider. It is the provider's OrganizationKeys().
	OrganizationKeys OrganizationKeyService
	// OnUpgradeComplete, when set, is called once, the first time the keyring sees the upgrade complete (it is
	// where M78 goes to 0 in a process that does not run the re-wrap).
	OnUpgradeComplete func()
}

// NewKeyring returns a Keyring on the installation's provider and the database.
func NewKeyring(o KeyringOptions) (*Keyring, error) {
	ttl := o.TTL
	switch {
	case o.Provider == nil:
		return nil, errors.New("vault: a keyring needs a key provider")
	case o.DB == nil:
		return nil, errors.New("vault: a keyring needs a database")
	case ttl == 0:
		ttl = defaultOrganizationKeyTTL
	case ttl < minCacheTTL || ttl > maxDataKeyTTL:
		return nil, errors.New("vault: the organization key lifetime must be between 1s and 15m")
	}
	k := newKeyring(o.Provider, o.DB, ttl, o.Now, o.Logger)
	k.onComplete = o.OnUpgradeComplete
	k.orgKeys = o.OrganizationKeys
	return k, nil
}

// InstallationKeyring returns a Keyring that knows no organization: it writes and reads the v0.4 forms only. It is
// for the tools that work offline and for the tests of the packages that do not use organizations.
func InstallationKeyring(p KeyProvider) *Keyring {
	return newKeyring(p, nil, defaultOrganizationKeyTTL, nil, nil)
}

func newKeyring(p KeyProvider, db *store.DB, ttl time.Duration, now func() time.Time, log *slog.Logger) *Keyring {
	if now == nil {
		now = time.Now
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Keyring{p: p, db: db, ttl: ttl, now: now, log: log, keys: map[orgKeyID]*orgKeyEntry{}}
}

// Name returns the name of the installation's provider.
func (k *Keyring) Name() string { return k.p.Name() }

// Available reports whether the provider wraps and unwraps now: the round trip of a probe.
func (k *Keyring) Available(ctx context.Context) error {
	_, err := Probe(ctx, k.p)
	return err
}

// KeyringError is a failure of the organization key of a data key. Its text names the organization, the version
// and the step, and nothing else: the cause is kept for errors.Is only.
type KeyringError struct {
	Organization organization.ID
	Version      int32  // 0 when the version is not known yet
	Step         string // load, unwrap, open, wrap, create or rewrap
	err          error
}

// Error names the organization, the version and the step.
func (e *KeyringError) Error() string {
	return fmt.Sprintf("vault: organization key %s version %d: %s failed", e.Organization, e.Version, e.Step)
}

// Unwrap returns the cause, for errors.Is.
func (e *KeyringError) Unwrap() error { return e.err }

// orgKEK is a row of the key of an organization as the keyring reads it: the key, wrapped by the
// installation's version kekVersion. wrapped is empty for a retired version.
type orgKEK struct {
	org        organization.ID
	version    int32
	state      string
	kekVersion string
	wrapped    []byte
}

func orgKEKOf(r queries.TenantOrganizationKEKRow) (orgKEK, error) {
	org, err := organization.ParseID(r.OrganizationID)
	if err != nil {
		return orgKEK{}, err
	}
	return orgKEK{org: org, version: r.Version, state: r.State, kekVersion: r.KekVersion, wrapped: r.WrappedKey}, nil
}

// tenantKEK reads one version of the key of the tenant's organization (the active one when version is nil) in
// the session of the tenant. found is false when the organization has no such version.
func tenantKEK(ctx context.Context, q store.Statement, version *int32) (row orgKEK, found bool, err error) {
	rows, err := queries.New(q).TenantOrganizationKEK(ctx, version)
	if err != nil {
		return orgKEK{}, false, err
	}
	if len(rows) != 1 {
		return orgKEK{}, false, nil
	}
	row, err = orgKEKOf(rows[0])
	return row, err == nil, err
}

// UpgradeComplete reports whether the operator declared the upgrade to organizations complete (D-4). Once true
// it is not asked again. A keyring without a database says false.
func (k *Keyring) UpgradeComplete(ctx context.Context) (bool, error) {
	if k.complete.Load() {
		return true, nil
	}
	if k.db == nil {
		return false, nil
	}
	var done bool
	err := k.db.Unscoped(ctx, func(c context.Context, tx store.Tx) error {
		var err error
		done, err = k.completeIn(c, tx)
		return err
	})
	return done, err
}

// completeIn is UpgradeComplete on a transaction that the caller holds, so that a wrap inside a session opens no
// second connection.
func (k *Keyring) completeIn(ctx context.Context, tx store.Tx) (bool, error) {
	if k.complete.Load() {
		return true, nil
	}
	if k.db == nil {
		return false, nil
	}
	done, err := queries.New(tx).UpgradeCompleted(ctx)
	if err != nil {
		return false, fmt.Errorf("vault: cannot read whether the upgrade is complete: %w", err)
	}
	if done < organizationSchema {
		return false, nil
	}
	if k.complete.CompareAndSwap(false, true) && k.onComplete != nil {
		k.onComplete()
	}
	return true, nil
}

// WrapDataKey wraps the data key of tenant t in version. tx is the session of the tenant. The form is the
// organization's, under its active key version, when the upgrade is complete and the tenant's organization has
// an active key that the installation's active key version wraps; else the provider's (v0.4). The second
// condition is the rotation window: after the activation of a new installation version and before the re-wrap
// pass has wrapped the organization keys again, the data key is written in the v0.4 form and the pass moves it.
// kekVersion is what tenant_data_key.kek_version records: the installation version that wraps the organization
// key, or the one that wraps the data key itself.
func (k *Keyring) WrapDataKey(ctx context.Context, tx store.Tx, t tenant.ID, version int32, dataKey []byte) (kekVersion string, wrapped []byte, err error) {
	if len(dataKey) != dataKeyLen {
		return "", nil, errors.New("vault: a data key is 32 bytes")
	}
	done, err := k.completeIn(ctx, tx)
	if err != nil {
		return "", nil, err
	}
	if done {
		row, found, err := tenantKEK(ctx, tx, nil)
		if err != nil {
			return "", nil, err
		}
		if found {
			active, err := queries.New(tx).ActiveKEKVersionID(ctx)
			if err != nil && !errors.Is(err, store.ErrNoRows) {
				return "", nil, err
			}
			found = err == nil && row.kekVersion == active
		}
		if found {
			key, err := k.organizationKey(ctx, row)
			if err != nil {
				return "", nil, err
			}
			defer clear(key)
			wrapped, err = sealOrganizationForm(key, row.version, dataKey, OrganizationDataAAD(row.org, t, version))
			if err != nil {
				return "", nil, &KeyringError{Organization: row.org, Version: row.version, Step: "wrap", err: err}
			}
			return row.kekVersion, wrapped, nil
		}
	}
	return k.p.Wrap(ctx, dataKey, DataAAD(t, version))
}

// UnwrapDataKey opens a stored data key of tenant t. A data key in the organization form is opened with the key
// version it names, read in the session tx of the tenant (so only the tenant's own organization answers); the
// others go to the provider as they always did. The result is the caller's to clear.
func (k *Keyring) UnwrapDataKey(ctx context.Context, tx store.Tx, t tenant.ID, version int32, kekVersion string, wrapped []byte) ([]byte, error) {
	if !IsOrganizationForm(wrapped) {
		return k.p.Unwrap(ctx, kekVersion, wrapped, DataAAD(t, version))
	}
	ov, err := organizationFormVersion(wrapped)
	if err != nil {
		return nil, ErrUnwrap
	}
	if tx == nil {
		return nil, fmt.Errorf("%w: a data key of an organization needs the session of its tenant", ErrUnwrap)
	}
	row, found, err := tenantKEK(ctx, tx, &ov)
	if err != nil {
		return nil, fmt.Errorf("vault: cannot read the organization key of a tenant: %w", err)
	}
	if !found {
		return nil, fmt.Errorf("%w: the organization key version does not exist", ErrKeyVersionUnknown)
	}
	return k.openWith(ctx, row, t, version, wrapped)
}

// errOrganizationKeyNotRead marks a read of the organization key that the database could not answer: the fault
// is not in the key material.
var errOrganizationKeyNotRead = errors.New("vault: cannot read the organization key of a tenant")

// unwrapOutsideTx is UnwrapDataKey for a caller that holds no transaction: the organization key is read in a
// short session of the tenant, and the provider is asked after it ended. It is what the Unsealer uses.
func (k *Keyring) unwrapOutsideTx(ctx context.Context, t tenant.ID, version int32, kekVersion string, wrapped []byte) ([]byte, error) {
	if !IsOrganizationForm(wrapped) {
		return k.p.Unwrap(ctx, kekVersion, wrapped, DataAAD(t, version))
	}
	ov, err := organizationFormVersion(wrapped)
	if err != nil {
		return nil, ErrUnwrap
	}
	if k.db == nil {
		return nil, fmt.Errorf("%w: a data key of an organization needs a database", ErrUnwrap)
	}
	var row orgKEK
	var found bool
	lctx, done := lookup.Bound(ctx)
	err = k.db.TenantStatement(lctx, t, func(c context.Context, q store.Statement) error {
		var err error
		row, found, err = tenantKEK(c, q, &ov)
		return err
	})
	done()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errOrganizationKeyNotRead, err)
	}
	if !found {
		return nil, fmt.Errorf("%w: the organization key version does not exist", ErrKeyVersionUnknown)
	}
	return k.openWith(ctx, row, t, version, wrapped)
}

// openWith opens a data key in the organization form with the key of row.
func (k *Keyring) openWith(ctx context.Context, row orgKEK, t tenant.ID, version int32, wrapped []byte) ([]byte, error) {
	key, err := k.organizationKey(ctx, row)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	plain, err := openOrganizationForm(key, wrapped, OrganizationDataAAD(row.org, t, version))
	if err != nil {
		return nil, &KeyringError{Organization: row.org, Version: row.version, Step: "open", err: err}
	}
	return plain, nil
}

// organizationKey returns a copy of the plaintext organization key of row, from the cache or from the provider.
// A retired version has no key. The copy is the caller's to clear.
func (k *Keyring) organizationKey(ctx context.Context, row orgKEK) ([]byte, error) {
	if row.state == stateRetired || len(row.wrapped) == 0 {
		return nil, &KeyringError{Organization: row.org, Version: row.version, Step: "load", err: ErrKeyVersionUnknown}
	}
	id := orgKeyID{org: row.org, version: row.version}
	k.mu.Lock()
	if e, ok := k.keys[id]; ok {
		if k.now().Before(e.expires) {
			out := bytes.Clone(e.key)
			k.mu.Unlock()
			return out, nil
		}
		clear(e.key)
		delete(k.keys, id)
	}
	epoch := k.epoch
	k.mu.Unlock()

	var key []byte
	var err error
	if IsOrganizationTransitForm(row.wrapped) {
		// Only a keyring that has the service opens the form 0x05: with the setting off the rewrap pass converts
		// the rows back first.
		if k.orgKeys == nil {
			return nil, &KeyringError{Organization: row.org, Version: row.version, Step: "unwrap", err: ErrKeyVersionUnknown}
		}
		key, err = k.orgKeys.UnwrapWith(ctx, k.orgKeys.KeyName(row.org), row.wrapped, OrganizationKeyAAD(row.org, row.version))
	} else {
		key, err = k.p.Unwrap(ctx, row.kekVersion, row.wrapped, OrganizationKeyAAD(row.org, row.version))
	}
	if err != nil {
		return nil, &KeyringError{Organization: row.org, Version: row.version, Step: "unwrap", err: err}
	}
	if len(key) != organizationKeyLen {
		clear(key)
		return nil, &KeyringError{Organization: row.org, Version: row.version, Step: "unwrap", err: ErrUnwrap}
	}
	out := bytes.Clone(key)
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.epoch != epoch { // an invalidation ran meanwhile: use the key, do not keep it
		clear(key)
		return out, nil
	}
	k.sweep()
	if old, ok := k.keys[id]; ok {
		clear(old.key)
	} else if len(k.keys) >= MaxDataKeys {
		k.zeroAll()
		k.log.Debug("vault cache flushed", "reason", "full")
	}
	k.keys[id] = &orgKeyEntry{key: key, expires: k.now().Add(k.ttl)}
	return out, nil
}

// sweep zeroes and drops the entries that have expired, at most once in a quarter of the lifetime. The caller
// holds k.mu.
func (k *Keyring) sweep() {
	now := k.now()
	if now.Before(k.nextSweep) {
		return
	}
	k.nextSweep = now.Add(k.ttl / 4)
	for id, e := range k.keys {
		if !now.Before(e.expires) {
			clear(e.key)
			delete(k.keys, id)
		}
	}
}

// zeroAll empties the cache. The caller holds k.mu.
func (k *Keyring) zeroAll() {
	for id, e := range k.keys {
		clear(e.key)
		delete(k.keys, id)
	}
}

// Invalidate forgets the keys of one organization: the notification organization:<id> of the database.
func (k *Keyring) Invalidate(org organization.ID) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.epoch++
	for id, e := range k.keys {
		if id.org == org {
			clear(e.key)
			delete(k.keys, id)
		}
	}
}

// Flush forgets every organization key.
func (k *Keyring) Flush() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.epoch++
	k.zeroAll()
}

// CreateOrganizationKey creates the next version of the key of org, active, wrapped by the installation's
// active key version. tx is a platform transaction. The organization has no active version: the caller made the
// previous one retiring first. It returns the version created.
//
// The insert holds the organization's row (the guard of the table): an organization that is deleting or deleted
// gets no key, and organization_erase waits for the insert. There is no single-flight: two workers that create
// a key at once end in one row and a refused insert (isKeyCreationRace), which the caller reads past.
func (k *Keyring) CreateOrganizationKey(ctx context.Context, tx store.Tx, org organization.ID) (int32, error) {
	q := queries.New(tx)
	id := org.String()
	rows, err := q.ListOrganizationKEKs(ctx, &id)
	if err != nil {
		return 0, &KeyringError{Organization: org, Step: "create", err: err}
	}
	var version int32 = 1
	for _, r := range rows {
		version = max(version, r.Version+1)
	}
	key := make([]byte, organizationKeyLen)
	defer clear(key)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return 0, &KeyringError{Organization: org, Version: version, Step: "create", err: err}
	}
	kekVersion, wrapped, err := k.wrapOrganizationKey(ctx, tx, org, key, OrganizationKeyAAD(org, version))
	if err != nil {
		return 0, &KeyringError{Organization: org, Version: version, Step: "wrap", err: err}
	}
	if _, err := q.InsertOrganizationKEK(ctx, queries.InsertOrganizationKEKParams{
		OrganizationID: id, Version: version, KekVersion: kekVersion, WrappedKey: wrapped,
	}); err != nil {
		return 0, &KeyringError{Organization: org, Version: version, Step: "create", err: err}
	}
	return version, nil
}

// RewrapOrganizationKey wraps the key of org in version again under the installation's active key version: it
// unwraps it with the version that wraps it now, wraps it, unwraps the result and compares, then updates the
// row. tx is a platform transaction. The key itself does not change, so what it wrapped is untouched.
func (k *Keyring) RewrapOrganizationKey(ctx context.Context, tx store.Tx, org organization.ID, version int32) error {
	q := queries.New(tx)
	id := org.String()
	rows, err := q.ListOrganizationKEKs(ctx, &id)
	if err != nil {
		return &KeyringError{Organization: org, Version: version, Step: "load", err: err}
	}
	var row *queries.PandokosOrganizationKek
	for i := range rows {
		if rows[i].Version == version {
			row = &rows[i]
		}
	}
	if row == nil || row.State == stateRetired || row.KekVersion == nil || len(row.WrappedKey) == 0 {
		return &KeyringError{Organization: org, Version: version, Step: "load", err: ErrKeyVersionUnknown}
	}
	aad := OrganizationKeyAAD(org, version)
	key, err := k.openStoredOrganizationKey(ctx, q, org, *row.KekVersion, row.WrappedKey, aad)
	if err != nil {
		return &KeyringError{Organization: org, Version: version, Step: "unwrap", err: err}
	}
	defer clear(key)
	newVersion, wrapped, err := k.wrapOrganizationKey(ctx, tx, org, key, aad)
	if err != nil {
		return &KeyringError{Organization: org, Version: version, Step: "rewrap", err: err}
	}
	back, err := k.openStoredOrganizationKey(ctx, q, org, newVersion, wrapped, aad)
	if err != nil {
		return &KeyringError{Organization: org, Version: version, Step: "rewrap", err: err}
	}
	defer clear(back)
	if subtle.ConstantTimeCompare(key, back) != 1 {
		return &KeyringError{Organization: org, Version: version, Step: "rewrap", err: ErrUnwrap}
	}
	n, err := q.RewrapOrganizationKEK(ctx, queries.RewrapOrganizationKEKParams{
		KekVersion: newVersion, WrappedKey: wrapped, OrganizationID: id, Version: version,
	})
	if err != nil {
		return &KeyringError{Organization: org, Version: version, Step: "rewrap", err: err}
	}
	if n != 1 {
		return &KeyringError{Organization: org, Version: version, Step: "rewrap", err: errors.New("the row was not updated")}
	}
	return nil
}

// String returns the redaction marker.
func (*Keyring) String() string { return secret.Redacted }

// GoString returns the redaction marker.
func (*Keyring) GoString() string { return secret.Redacted }

// Format writes the redaction marker for every verb.
func (*Keyring) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, secret.Redacted) }

// LogValue returns the redaction marker as a log value.
func (*Keyring) LogValue() slog.Value { return slog.StringValue(secret.Redacted) }

// MarshalJSON returns the redaction marker as a JSON string.
func (*Keyring) MarshalJSON() ([]byte, error) { return []byte(`"` + secret.Redacted + `"`), nil }

// MarshalText returns the redaction marker.
func (*Keyring) MarshalText() ([]byte, error) { return []byte(secret.Redacted), nil }

// InstallationDataKeys counts the data keys that no organization key wraps yet, in every tenant that is not
// deleted: what `pandokos upgrade status` prints and what the re-wrap job drives to zero.
func InstallationDataKeys(ctx context.Context, db *store.DB) (int64, error) {
	var ids []string
	err := db.Platform(ctx, func(c context.Context, tx store.Tx) error {
		var err error
		ids, err = queries.New(tx).ListTenantsForRewrap(c)
		return err
	})
	if err != nil {
		return 0, err
	}
	var total int64
	for _, id := range ids {
		tid, err := tenant.ParseID(id)
		if err != nil {
			continue
		}
		err = db.WithTenant(ctx, tid, func(c context.Context, tx store.Tx) error {
			n, err := queries.New(tx).CountInstallationDataKeys(c)
			total += n
			return err
		})
		if err != nil {
			return 0, err
		}
	}
	return total, nil
}
