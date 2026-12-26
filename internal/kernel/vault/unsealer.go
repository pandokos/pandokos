package vault

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// MaxDataKeys is the bound of the Unsealer's cache: a full map is emptied.
const MaxDataKeys = 10000

// DataKeyRow is a stored data key of a tenant as the Unsealer reads it.
type DataKeyRow struct {
	Version    int32
	KEKVersion string
	Wrapped    []byte
}

// DataKeySource reads the data key of a tenant in that tenant's session. A row that does not exist is
// store.ErrNoRows.
type DataKeySource interface {
	DataKey(ctx context.Context, id tenant.ID, version int32) (DataKeyRow, error)
}

// UnsealerOptions are the arguments of NewUnsealer.
type UnsealerOptions struct {
	Domain     Domain           // the key domain the unsealer opens; required
	DB         *store.DB        // the pool the data keys are read on
	Source     DataKeySource    // instead of DB, for the tests of the packages that use an Unsealer; exactly one of the two
	Keyring    *Keyring         // unwraps the data keys
	Logger     *slog.Logger     // the debug line "vault cache flushed" (reason "full")
	Now        func() time.Time // time.Now when nil
	DataKeyTTL time.Duration    // 1 s to 15 m
}

// Unsealer opens the values a Sealer sealed. It reads the data key of the tenant, unwraps it with the keyring, and keeps the derived key in a bounded cache; concurrent first calls of a tenant share one load.
// A caller never receives a key. Every formatting path prints the redaction marker.
type Unsealer struct {
	kr     *Keyring
	d      Domain
	src    DataKeySource
	log    *slog.Logger
	now    func() time.Time
	dekTTL time.Duration

	mu    sync.Mutex
	deks  map[tenant.ID]map[int32]dekEntry
	nDeks int
	epoch uint64 // bumped by every invalidation, so a read that raced one is not cached

	fmu        sync.Mutex // guards dekFlights and the refs of its flights; never held with mu
	dekFlights map[dekFlightKey]*dekFlight
	loads      sync.WaitGroup // the goroutines of the flights, which outlive their removal from dekFlights; tests wait on it
}

// The bounds of the configurable lifetime of a data key (sprint 2.1, section 5.9).
const (
	minCacheTTL   = time.Second
	maxDataKeyTTL = 15 * time.Minute
)

type dekEntry struct {
	key        *DataKey
	kekVersion string
	expires    time.Time
}

// dekFlightKey names the load of one data key. The epoch is part of it: a load that started
// before an invalidation is never joined by a call that starts after it.
type dekFlightKey struct {
	tid     tenant.ID
	version int32
	epoch   uint64
}

// dekResult is what dataKey returns, kept as one value so that every waiter of a flight gets
// the same answer. The key is derived material shared read-only, as the cache shares it; no
// copy is made, and nothing here holds the raw data key.
type dekResult struct {
	dk         *DataKey
	kek, cause string
	err        error
}

// dekFlight is the load of a data key in progress and the callers that wait for it.
type dekFlight struct {
	done   chan struct{}
	cancel context.CancelFunc
	refs   int // the callers that wait for the answer; guarded by Unsealer.fmu
	res    dekResult
}

// dbKeys reads the data keys in the tenant's session of the pool.
type dbKeys struct{ db *store.DB }

func (s dbKeys) DataKey(ctx context.Context, id tenant.ID, version int32) (DataKeyRow, error) {
	var row queries.GetDataKeyRow
	err := s.db.TenantStatement(ctx, id, func(ctx context.Context, q store.Statement) error {
		var err error
		row, err = queries.New(q).GetDataKey(ctx, version)
		return err
	})
	if err != nil {
		return DataKeyRow{}, err
	}
	return DataKeyRow{Version: row.Version, KEKVersion: row.KekVersion, Wrapped: row.WrappedKey}, nil
}

// NewUnsealer returns an Unsealer. It refuses neither or both of DB and Source, a nil provider, a nil
// logger and a lifetime outside 1 s to 15 m.
func NewUnsealer(o UnsealerOptions) (*Unsealer, error) {
	src := o.Source
	switch {
	case o.Domain.zero():
		return nil, errNoDomain
	case (o.DB == nil) == (o.Source == nil):
		return nil, errors.New("vault: an unsealer needs a database or a source, not both")
	case o.Keyring == nil:
		return nil, errors.New("vault: an unsealer needs a keyring")
	case o.Logger == nil:
		return nil, errors.New("vault: an unsealer needs a logger")
	case o.DataKeyTTL < minCacheTTL || o.DataKeyTTL > maxDataKeyTTL:
		return nil, errors.New("vault: the data key lifetime must be between 1s and 15m")
	}
	if src == nil {
		src = dbKeys{db: o.DB}
	}
	now := o.Now
	if now == nil {
		now = time.Now
	}
	return &Unsealer{kr: o.Keyring, d: o.Domain, src: src, log: o.Logger, now: now, dekTTL: o.DataKeyTTL,
		deks: map[tenant.ID]map[int32]dekEntry{}, dekFlights: map[dekFlightKey]*dekFlight{}}, nil
}

// Unseal opens the sealed value of credentialID of tenant id, sealed under the data key keyVersion.
// When the key material is at fault the error is an *UnsealError; when the database is out of reach or
// ctx ends it is an ErrUnavailable that is not an *UnsealError.
func (u *Unsealer) Unseal(ctx context.Context, id tenant.ID, credentialID string, keyVersion int32, sealed []byte) (secret.Secret, error) {
	epoch, start := u.epochNow(), u.now()
	dk, kek, cause, err := u.dataKey(ctx, id, keyVersion, epoch, start)
	if err != nil {
		if cause == "" { // the database, or the caller's context
			return secret.Secret{}, err
		}
		return secret.Secret{}, &UnsealError{Cause: cause, KEKVersion: kek, Err: err}
	}
	plain, err := dk.Open(credentialID, sealed)
	if err != nil {
		return secret.Secret{}, &UnsealError{Cause: "authentication", KEKVersion: kek, Err: ErrUndecryptable}
	}
	defer clear(plain)
	return secret.New(string(plain)), nil
}

// Fingerprint returns the keyed fingerprint of value in the domain of the unsealer for the data key keyVersion
// of tenant id: what Sealed.Fingerprint holds for the same value. The data key comes from the same cache and
// flight as Unseal's, and its failures are those of Unseal. A domain without a fingerprint is an error.
func (u *Unsealer) Fingerprint(ctx context.Context, id tenant.ID, keyVersion int32, value secret.Secret) (string, error) {
	epoch, start := u.epochNow(), u.now()
	dk, kek, cause, err := u.dataKey(ctx, id, keyVersion, epoch, start)
	if err != nil {
		if cause == "" {
			return "", err
		}
		return "", &UnsealError{Cause: cause, KEKVersion: kek, Err: err}
	}
	plain := []byte(value.Reveal())
	defer clear(plain)
	return dk.Fingerprint(plain)
}

// dataKey returns the derived data key of a tenant, from the cache or from the database. cause
// is set, and err is one of the errors of Unseal, when the key material is at fault; it is empty
// when the database is out of reach.
//
// Concurrent calls for the same tenant, data key version and cache epoch share one load: the
// read of the row, the unwrap and the caching. The flight outlives the caller that started it
// and is cancelled when no caller waits for it; a caller whose context ends leaves with
// ErrUnavailable and does not stop the others.
func (u *Unsealer) dataKey(ctx context.Context, tid tenant.ID, version int32, epoch uint64, start time.Time) (dk *DataKey, kek, cause string, err error) {
	if e, ok := u.cachedDataKey(tid, version); ok {
		return e.key, e.kekVersion, "", nil
	}
	key := dekFlightKey{tid: tid, version: version, epoch: epoch}
	u.fmu.Lock()
	f := u.dekFlights[key]
	if f == nil {
		// The load has a bound of its own on its reads of the database, never the one of the caller that starts it.
		// It holds for every user of the Unsealer, the administration included, whose other reads have none.
		fctx, cancel := context.WithCancel(lookup.Start(lookup.WithoutPlace(context.WithoutCancel(ctx))))
		f = &dekFlight{done: make(chan struct{}), cancel: cancel}
		u.dekFlights[key] = f
		u.loads.Add(1)
		go func() {
			defer u.loads.Done()
			defer cancel()
			res := u.loadDataKey(fctx, tid, version, epoch, start)
			u.fmu.Lock()
			f.res = res
			close(f.done)
			if u.dekFlights[key] == f {
				delete(u.dekFlights, key)
			}
			u.fmu.Unlock()
		}()
	}
	f.refs++
	u.fmu.Unlock()

	select {
	case <-f.done:
		return f.res.dk, f.res.kek, f.res.cause, f.res.err
	case <-ctx.Done():
		u.fmu.Lock()
		defer u.fmu.Unlock()
		f.refs--
		if f.refs == 0 {
			select {
			case <-f.done:
			default:
				// Nobody waits for it any more: no caller can join a flight that is being ended.
				if u.dekFlights[key] == f {
					delete(u.dekFlights, key)
				}
				f.cancel()
			}
		}
		return nil, "", "", fmt.Errorf("%w: %w", ErrUnavailable, ctx.Err())
	}
}

// loadDataKey is the work of a flight. It looks in the cache again: the flight that put the
// key may have ended after the caller's first look.
func (u *Unsealer) loadDataKey(ctx context.Context, tid tenant.ID, version int32, epoch uint64, start time.Time) dekResult {
	if e, ok := u.cachedDataKey(tid, version); ok {
		return dekResult{dk: e.key, kek: e.kekVersion}
	}
	dk, kek, cause, err := u.readDataKey(ctx, tid, version, epoch, start)
	return dekResult{dk: dk, kek: kek, cause: cause, err: err}
}

func (u *Unsealer) readDataKey(ctx context.Context, tid tenant.ID, version int32, epoch uint64, start time.Time) (dk *DataKey, kek, cause string, err error) {
	lctx, done := lookup.Bound(ctx)
	row, err := u.src.DataKey(lctx, tid, version)
	done()
	switch {
	case errors.Is(err, store.ErrNoRows):
		return nil, "", "data_key_missing", fmt.Errorf("%w: the data key of the tenant is missing", ErrUndecryptable)
	case err != nil:
		return nil, "", "", fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	raw, err := u.kr.unwrapOutsideTx(ctx, tid, row.Version, row.KEKVersion, row.Wrapped)
	switch {
	case errors.Is(err, errOrganizationKeyNotRead): // the database, as for the row of the data key
		return nil, "", "", fmt.Errorf("%w: %w", ErrUnavailable, err)
	case errors.Is(err, ErrUnwrap):
		return nil, row.KEKVersion, "data_key_unwrap", fmt.Errorf("%w: the data key does not unwrap", ErrUndecryptable)
	case errors.Is(err, ErrProviderUnavailable): // a key service out of reach or refusing
		return nil, row.KEKVersion, "kek_provider_unavailable", fmt.Errorf("%w: the key provider is not available", ErrUnavailable)
	case err != nil: // an unknown version or a provider out of reach; the cause text is not kept
		return nil, row.KEKVersion, "kek_unavailable", fmt.Errorf("%w: the key-encryption key is not available", ErrUnavailable)
	}
	defer clear(raw)
	dk, err = NewDataKey(raw, u.d, tid, row.Version)
	if err != nil {
		return nil, row.KEKVersion, "data_key_unwrap", fmt.Errorf("%w: the data key is not usable", ErrUndecryptable)
	}
	// A load nobody waits for any more is cancelled and must not populate the cache, whether or
	// not the source and the provider honoured the cancellation (#98).
	if cerr := ctx.Err(); cerr != nil {
		return nil, "", "", fmt.Errorf("%w: %w", ErrUnavailable, cerr)
	}
	u.putDataKey(tid, row.Version, dekEntry{key: dk, kekVersion: row.KEKVersion}, epoch, start)
	return dk, row.KEKVersion, "", nil
}

// Invalidate forgets the data keys of one tenant. It logs nothing.
func (u *Unsealer) Invalidate(id tenant.ID) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.epoch++
	if t, ok := u.deks[id]; ok {
		u.nDeks -= len(t)
		delete(u.deks, id)
	}
}

// Flush forgets every data key. It logs nothing.
func (u *Unsealer) Flush() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.epoch++
	u.deks = map[tenant.ID]map[int32]dekEntry{}
	u.nDeks = 0
}

func (u *Unsealer) epochNow() uint64 {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.epoch
}

func (u *Unsealer) cachedDataKey(tid tenant.ID, version int32) (dekEntry, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	t := u.deks[tid]
	if t == nil {
		return dekEntry{}, false
	}
	e, ok := t[version]
	if !ok {
		return dekEntry{}, false
	}
	if !u.now().Before(e.expires) {
		delete(t, version)
		u.nDeks--
		if len(t) == 0 {
			delete(u.deks, tid)
		}
		return dekEntry{}, false
	}
	return e, true
}

func (u *Unsealer) putDataKey(tid tenant.ID, version int32, e dekEntry, epoch uint64, start time.Time) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.epoch != epoch {
		return
	}
	if t := u.deks[tid]; t != nil {
		if _, exists := t[version]; exists {
			delete(t, version)
			u.nDeks--
		}
	}
	if u.nDeks >= MaxDataKeys {
		u.deks = map[tenant.ID]map[int32]dekEntry{}
		u.nDeks = 0
		u.log.Debug("vault cache flushed", "reason", "full")
	}
	e.expires = start.Add(u.dekTTL)
	t := u.deks[tid]
	if t == nil {
		t = map[int32]dekEntry{}
		u.deks[tid] = t
	}
	t[version] = e
	u.nDeks++
}

// UnsealError is the failure of Unseal when the key material is at fault. Its text is the text of Err.
type UnsealError struct {
	Cause      string // data_key_missing, data_key_unwrap, kek_unavailable, kek_provider_unavailable, authentication
	KEKVersion string // empty when the data key row was not read
	Err        error  // what Open returned before the split: ErrUndecryptable or ErrUnavailable, wrapped as today
}

// Error returns the text of Err.
func (e *UnsealError) Error() string { return e.Err.Error() }

// Unwrap returns Err.
func (e *UnsealError) Unwrap() error { return e.Err }

// The six methods below have pointer receivers: the Unsealer holds locks and is never copied.

// String returns the redaction marker.
func (*Unsealer) String() string { return secret.Redacted }

// GoString returns the redaction marker.
func (*Unsealer) GoString() string { return secret.Redacted }

// Format writes the redaction marker for every verb.
func (*Unsealer) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, secret.Redacted) }

// LogValue returns the redaction marker as a log value.
func (*Unsealer) LogValue() slog.Value { return slog.StringValue(secret.Redacted) }

// MarshalJSON returns the redaction marker as a JSON string.
func (*Unsealer) MarshalJSON() ([]byte, error) { return []byte(`"` + secret.Redacted + `"`), nil }

// MarshalText returns the redaction marker.
func (*Unsealer) MarshalText() ([]byte, error) { return []byte(secret.Redacted), nil }
