package credentials

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/perm"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
)

// The bound of the cache of opened credentials. A full map is emptied, as the principal cache of
// the gateway authenticator is. The cache of data keys is the unsealer's.
const maxCredentialEntries = 10000

// The bounds of the configurable lifetimes (sprint 2.1, section 5.9). The data key lifetime is
// checked here for the order of the checks; the unsealer holds it.
const (
	minCacheTTL      = time.Second
	maxCredentialTTL = 60 * time.Second
	maxDataKeyTTL    = 15 * time.Minute
)

// The errors of Open. 3.1 maps them to the codes of ADR 0020.
var (
	// ErrDenied is returned when the principal may not have its calls authenticated with a
	// credential of its tenant.
	ErrDenied = errors.New("vault: the principal may not use a credential")
	// ErrNoCredential is returned when no credential resolves: no default, or the pinned
	// credential is not visible in the tenant. The two cases are not told apart.
	ErrNoCredential = errors.New("vault: no credential to use")
)

// NotUsableError is returned when the credential that resolves is not active.
type NotUsableError struct {
	// State is "disabled" or "revoked".
	State string
}

// Error describes the state; it names no credential.
func (e *NotUsableError) Error() string {
	return "vault: the credential is " + e.State
}

// OpenerOptions are the arguments of NewOpener.
type OpenerOptions struct {
	// DB is the gateway pool.
	DB *store.DB
	// Keyring unwraps the data keys.
	Keyring *vault.Keyring
	// Logger receives the lines of section 5.10.
	Logger *slog.Logger
	// Now is the clock; time.Now when nil.
	Now func() time.Time
	// CredentialTTL is cache.credential_ttl: 1 s to 60 s.
	CredentialTTL time.Duration
	// DataKeyTTL is cache.data_key_ttl: 1 s to 15 m.
	DataKeyTTL time.Duration
}

// Use is what a call to Open is made for.
type Use struct {
	// Principal is the authenticated caller.
	Principal authz.Principal
	// RequestID is the ID of the request; required.
	RequestID string
	// Provider is the provider of the call, e.g. "openai"; required.
	Provider string
}

// Opened is a credential ready for use. Secret prints as the redaction marker everywhere.
type Opened struct {
	// ID, Provider, Label and Fingerprint identify the credential.
	ID, Provider, Label, Fingerprint string
	// Pinned reports whether the credential was chosen by the pin of the key in use.
	Pinned bool
	// Secret is the credential to present to the provider.
	Secret secret.Secret
}

// source is where the Opener reads. Production reads in a tenant transaction of the gateway
// role; the unit test injects a fake. A row that does not exist is store.ErrNoRows.
type source interface {
	credentialByID(ctx context.Context, id tenant.ID, credentialID string) (queries.GetCredentialForUseRow, error)
	defaultCredential(ctx context.Context, id tenant.ID, provider string) (queries.GetDefaultCredentialForUseRow, error)
}

type dbSource struct{ db *store.DB }

func (s dbSource) credentialByID(ctx context.Context, id tenant.ID, credentialID string) (row queries.GetCredentialForUseRow, err error) {
	err = s.db.TenantStatement(ctx, id, func(ctx context.Context, q store.Statement) error {
		var err error
		row, err = queries.New(q).GetCredentialForUse(ctx, credentialID)
		return err
	})
	return row, err
}

func (s dbSource) defaultCredential(ctx context.Context, id tenant.ID, provider string) (row queries.GetDefaultCredentialForUseRow, err error) {
	err = s.db.TenantStatement(ctx, id, func(ctx context.Context, q store.Statement) error {
		var err error
		row, err = queries.New(q).GetDefaultCredentialForUse(ctx, provider)
		return err
	})
	return row, err
}

// credRow is what both credential queries return.
type credRow struct {
	id, provider, label, state, fingerprint string
	keyVersion                              int32
	sealed                                  []byte
}

type credEntry struct {
	opened  Opened // Pinned is always false here; Open sets it per call
	expires time.Time
	alias   string // the provider this entry is the default of, when it was reached as one
}

// tenantCache is everything the Opener caches for one tenant.
type tenantCache struct {
	creds   map[string]credEntry // by credential ID
	aliases map[string]string    // provider -> credential ID of the default
}

// Opener is the gateway side of the vault: it resolves the credential a call is made with,
// reads it in the tenant's session, has it opened by the vault's unsealer and keeps the result
// in a bounded cache.
type Opener struct {
	src     source
	keys    *vault.Unsealer
	log     *slog.Logger
	now     func() time.Time
	credTTL time.Duration

	mu      sync.Mutex
	tenants map[tenant.ID]*tenantCache
	nCreds  int
	epoch   uint64 // bumped by every invalidation, so a read that raced one is not cached
}

// domain is the key domain of the provider credentials: the one the gateway's credentials were sealed in
// since v0.4.
var domain = func() vault.Domain {
	d, err := vault.NewDomain("llm-gateway", "provider-credentials")
	if err != nil {
		panic(err)
	}
	return d
}()

// NewOpener returns an Opener that reads through o.DB. It refuses a nil database, provider or
// logger and lifetimes outside the bounds of section 5.9.
func NewOpener(o OpenerOptions) (*Opener, error) {
	if o.DB == nil {
		return nil, errors.New("vault: an opener needs a database")
	}
	if err := check(o); err != nil {
		return nil, err
	}
	u, err := vault.NewUnsealer(vault.UnsealerOptions{Domain: domain, DB: o.DB, Keyring: o.Keyring, Logger: o.Logger, Now: o.Now, DataKeyTTL: o.DataKeyTTL})
	if err != nil {
		return nil, err
	}
	return build(o, dbSource{db: o.DB}, u), nil
}

// newOpener is the seam of the tests: the credentials and the data keys come from the fakes.
func newOpener(o OpenerOptions, src source, keys vault.DataKeySource) (*Opener, error) {
	if err := check(o); err != nil {
		return nil, err
	}
	u, err := vault.NewUnsealer(vault.UnsealerOptions{Domain: domain, Source: keys, Keyring: o.Keyring, Logger: o.Logger, Now: o.Now, DataKeyTTL: o.DataKeyTTL})
	if err != nil {
		return nil, err
	}
	return build(o, src, u), nil
}

// check refuses the options the opener refuses, in the order of the vault before the split.
func check(o OpenerOptions) error {
	switch {
	case o.Keyring == nil:
		return errors.New("vault: an opener needs a keyring")
	case o.Logger == nil:
		return errors.New("vault: an opener needs a logger")
	case o.CredentialTTL < minCacheTTL || o.CredentialTTL > maxCredentialTTL:
		return errors.New("vault: the credential lifetime must be between 1s and 60s")
	case o.DataKeyTTL < minCacheTTL || o.DataKeyTTL > maxDataKeyTTL:
		return errors.New("vault: the data key lifetime must be between 1s and 15m")
	}
	return nil
}

func build(o OpenerOptions, src source, u *vault.Unsealer) *Opener {
	now := o.Now
	if now == nil {
		now = time.Now
	}
	return &Opener{src: src, keys: u, log: o.Logger, now: now, credTTL: o.CredentialTTL,
		tenants: map[tenant.ID]*tenantCache{}}
}

// Open returns the credential a call is made with. It requires a request ID and a provider,
// then credential:use on the principal's own tenant, then resolves the credential: the pin of
// the key when it is of the provider of the call, otherwise the default of the provider.
func (o *Opener) Open(ctx context.Context, u Use) (Opened, error) {
	if u.RequestID == "" || u.Provider == "" {
		return Opened{}, errors.New("vault: a request ID and a provider are required")
	}
	p := u.Principal
	if authz.Decide(p, perm.CredentialUse, authz.Target{TenantID: p.TenantID}) != authz.Allow {
		return Opened{}, ErrDenied
	}
	tid := p.TenantID
	epoch, start := o.epochNow(), o.now()
	// The reads of the rows that open the credential share a bound of their own; the load of the data key, which
	// other calls share, has its own.
	ctx = lookup.Start(ctx)

	if p.CredentialID != "" {
		if ent, ok := o.cachedCredential(tid, p.CredentialID); ok {
			if ent.opened.Provider == u.Provider {
				return o.opened(ent.opened, true), nil
			}
			// The pin is of another provider: it is not in play for this call.
		} else {
			row, err := o.credentialByID(ctx, tid, p.CredentialID)
			switch {
			case errors.Is(err, store.ErrNoRows):
				return Opened{}, ErrNoCredential
			case err != nil:
				return Opened{}, fmt.Errorf("%w: %w", vault.ErrUnavailable, err)
			}
			if row.Provider == u.Provider {
				cr := credRow{id: row.ID, provider: row.Provider, label: row.Label, state: row.State,
					fingerprint: row.Fingerprint, keyVersion: row.KeyVersion, sealed: row.Secret}
				return o.openRow(ctx, u, cr, true, "", epoch, start)
			}
		}
	}

	if ent, ok := o.cachedDefault(tid, u.Provider); ok {
		return o.opened(ent.opened, false), nil
	}
	row, err := o.defaultCredential(ctx, tid, u.Provider)
	switch {
	case errors.Is(err, store.ErrNoRows):
		return Opened{}, ErrNoCredential
	case err != nil:
		return Opened{}, fmt.Errorf("%w: %w", vault.ErrUnavailable, err)
	}
	cr := credRow{id: row.ID, provider: row.Provider, label: row.Label, state: row.State,
		fingerprint: row.Fingerprint, keyVersion: row.KeyVersion, sealed: row.Secret}
	return o.openRow(ctx, u, cr, false, u.Provider, epoch, start)
}

func (o *Opener) credentialByID(ctx context.Context, tid tenant.ID, credentialID string) (queries.GetCredentialForUseRow, error) {
	ctx, done := lookup.Bound(ctx)
	defer done()
	return o.src.credentialByID(ctx, tid, credentialID)
}

func (o *Opener) defaultCredential(ctx context.Context, tid tenant.ID, provider string) (queries.GetDefaultCredentialForUseRow, error) {
	ctx, done := lookup.Bound(ctx)
	defer done()
	return o.src.defaultCredential(ctx, tid, provider)
}

// openRow checks the state of a credential read from the database, opens it and caches it.
func (o *Opener) openRow(ctx context.Context, u Use, r credRow, pinned bool, alias string, epoch uint64, start time.Time) (Opened, error) {
	if r.state != "active" {
		return Opened{}, &NotUsableError{State: r.state}
	}
	tid := u.Principal.TenantID
	plain, err := o.keys.Unseal(ctx, tid, r.id, r.keyVersion, r.sealed)
	if err != nil {
		var ue *vault.UnsealError
		if errors.As(err, &ue) {
			o.log.Error("credential cannot be opened", "request_id", u.RequestID,
				"data_key_version", r.keyVersion, "kek_version", ue.KEKVersion, "cause", ue.Cause)
			return Opened{}, ue.Err
		}
		return Opened{}, err
	}
	op := Opened{ID: r.id, Provider: r.provider, Label: r.label, Fingerprint: r.fingerprint, Secret: plain}
	o.putCredential(tid, op, alias, epoch, start)
	return o.opened(op, pinned), nil
}

// opened returns the result of a successful open for this call. It logs nothing: the line
// would repeat the request line with the tenant's identifiers (ADR 0055).
func (o *Opener) opened(op Opened, pinned bool) Opened {
	op.Pinned = pinned
	return op
}

// Invalidate applies a notification payload of the channel pandokos_cache (section 5.6).
func (o *Opener) Invalidate(payload string) {
	switch {
	case payload == "platform", payload == "issuers", strings.HasPrefix(payload, "probe:"), payload == "catalog", strings.HasPrefix(payload, "catalog:"), payload == "limits", strings.HasPrefix(payload, "limits:"), strings.HasPrefix(payload, "pseudonymization:"):
		return
	case strings.HasPrefix(payload, "vault:"), strings.HasPrefix(payload, "tenant:"):
		_, id, _ := strings.Cut(payload, ":")
		if tid, err := tenant.ParseID(id); err == nil {
			o.keys.Invalidate(tid) // first: see the order of the two caches in the sprint 14.2 design
			o.dropTenant(tid)
			return
		}
	}
	o.flush("unknown_payload")
}

// Flush empties both caches (the opener's and the unsealer's); the listener calls it each time it (re)connects, because notifications may have been missed.
func (o *Opener) Flush() { o.flush("reset") }

func (o *Opener) epochNow() uint64 {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.epoch
}

func (o *Opener) dropTenant(tid tenant.ID) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.epoch++
	if t, ok := o.tenants[tid]; ok {
		o.nCreds -= len(t.creds)
		delete(o.tenants, tid)
	}
}

func (o *Opener) flush(reason string) {
	o.keys.Flush()
	o.mu.Lock()
	o.epoch++
	o.tenants = map[tenant.ID]*tenantCache{}
	o.nCreds = 0
	o.mu.Unlock()
	o.log.Debug("vault cache flushed", "reason", reason)
}

func (o *Opener) tenantLocked(tid tenant.ID) *tenantCache {
	t := o.tenants[tid]
	if t == nil {
		t = &tenantCache{creds: map[string]credEntry{}, aliases: map[string]string{}}
		o.tenants[tid] = t
	}
	return t
}

func (o *Opener) pruneLocked(tid tenant.ID) {
	if t := o.tenants[tid]; t != nil && len(t.creds) == 0 {
		delete(o.tenants, tid)
	}
}

// removeCredLocked removes one credential entry and the alias that points to it.
func (o *Opener) removeCredLocked(tid tenant.ID, id string) {
	t := o.tenants[tid]
	if t == nil {
		return
	}
	e, ok := t.creds[id]
	if !ok {
		return
	}
	delete(t.creds, id)
	o.nCreds--
	if e.alias != "" && t.aliases[e.alias] == id {
		delete(t.aliases, e.alias)
	}
	o.pruneLocked(tid)
}

func (o *Opener) cachedCredential(tid tenant.ID, id string) (credEntry, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	t := o.tenants[tid]
	if t == nil {
		return credEntry{}, false
	}
	e, ok := t.creds[id]
	if !ok {
		return credEntry{}, false
	}
	if !o.now().Before(e.expires) {
		o.removeCredLocked(tid, id)
		return credEntry{}, false
	}
	return e, true
}

func (o *Opener) cachedDefault(tid tenant.ID, provider string) (credEntry, bool) {
	o.mu.Lock()
	t := o.tenants[tid]
	var id string
	if t != nil {
		id = t.aliases[provider]
	}
	o.mu.Unlock()
	if id == "" {
		return credEntry{}, false
	}
	e, ok := o.cachedCredential(tid, id)
	if !ok || e.opened.Provider != provider {
		return credEntry{}, false
	}
	return e, true
}

// putCredential caches a successful open. A read that started before an invalidation is not
// cached: it may carry what the invalidation was sent for.
func (o *Opener) putCredential(tid tenant.ID, op Opened, alias string, epoch uint64, start time.Time) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.epoch != epoch {
		return
	}
	o.removeCredLocked(tid, op.ID)
	if o.nCreds >= maxCredentialEntries {
		for _, t := range o.tenants {
			t.creds = map[string]credEntry{}
			t.aliases = map[string]string{}
		}
		o.nCreds = 0
		clear(o.tenants)
		o.log.Debug("vault cache flushed", "reason", "full")
	}
	t := o.tenantLocked(tid)
	t.creds[op.ID] = credEntry{opened: op, expires: start.Add(o.credTTL), alias: alias}
	if alias != "" {
		t.aliases[alias] = op.ID
	}
	o.nCreds++
}
