package call

// The connection of a call (sprint 15.2, section 5.8): read in the session of the caller's tenant, its credential
// opened only for an admitted account, and kept for cache.credential_ttl. A change of a connection, of its credential
// or of its access notifies "vault:<tenant>", which drops what is kept of the tenant.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/oauth"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/queries"
)

// Connections returns the connection a call is made through.
type Connections interface {
	Resolve(ctx context.Context, p authz.Principal, requestID, name string) (Resolved, error)
	// Refused marks the access token of a connection as refused by the API: the next call renews it.
	Refused(ctx context.Context, tid tenant.ID, requestID string, v Resolved)
}

// Resolved is a connection ready for a call. Base is shared between calls and is not changed.
type Resolved struct {
	ID, Name string
	Base     *url.URL
	Private  bool
	Scheme   connection.Scheme
	Secret   secret.Secret

	GrantID   string // the record of the access token in Secret, for a renewing scheme
	Renewable bool   // the broker can obtain another access token
}

// The errors of Resolve; anything else wraps vault.ErrUnavailable.
var (
	ErrNotFound     = errors.New("call: no such connection") // also: the account is not admitted
	ErrDisabled     = errors.New("call: the connection is disabled")
	ErrNoCredential = errors.New("call: the connection has no credential")
)

// ErrConsentRequired is a connection of an application that holds nothing to present and nothing to renew with.
var ErrConsentRequired = errors.New("call: the connection needs a consent")

// ErrNotAdmitted is ErrNotFound for a connection that exists and does not admit the account: the caller is told
// the same, the operator's line tells them apart.
var ErrNotAdmitted = fmt.Errorf("%w: the account is not admitted", ErrNotFound)

// NotAdmitted reports whether err is ErrNotAdmitted.
func NotAdmitted(err error) bool { return errors.Is(err, ErrNotAdmitted) }

// maxCacheEntries bounds the cache of a resolver; a full one is emptied.
const maxCacheEntries = 10000

// The bounds of cache.credential_ttl.
const (
	minCredentialTTL = time.Second
	maxCredentialTTL = 60 * time.Second
)

// ResolverOptions are the arguments of NewResolver.
type ResolverOptions struct {
	DB            *store.DB // the gateway pool
	Keyring       *vault.Keyring
	Logger        *slog.Logger
	Now           func() time.Time // time.Now when nil
	CredentialTTL time.Duration    // cache.credential_ttl: 1 s to 60 s
	DataKeyTTL    time.Duration    // cache.data_key_ttl

	OAuth        *oauth.Client // the token requests
	Sealer       Sealer        // what the requests obtain
	TokenTimeout time.Duration // credential-broker.oauth.token_timeout

	Applications Applications // the secrets of the organizations' applications; needed to renew their grants
}

// entry is a ready connection with the access to it.
type entry struct {
	resolved Resolved
	all      bool
	accounts map[string]struct{}
	expires  time.Time
	// application is the organization whose application the connection names; "" for one that names none.
	application string
}

func (e entry) admits(account string) bool {
	_, listed := e.accounts[account]
	return e.all || listed
}

// Resolver reads the connection of a call in the session of the principal's tenant, opens its credential and keeps
// the result in a bounded cache.
type Resolver struct {
	db   *store.DB
	keys *vault.Unsealer
	log  *slog.Logger
	now  func() time.Time
	ttl  time.Duration

	oauth        *oauth.Client
	sealer       Sealer
	tokenTimeout time.Duration
	apps         Applications

	mu         sync.Mutex
	maxEntries int // maxCacheEntries
	tenants    map[tenant.ID]map[string]entry
	n          int
	epoch      uint64 // bumped by every invalidation, so a read that raced one is not kept
	flights    map[flightKey]*flight
}

var _ Connections = (*Resolver)(nil)

// NewResolver returns a resolver.
func NewResolver(o ResolverOptions) (*Resolver, error) {
	switch {
	case o.DB == nil || o.Keyring == nil || o.Logger == nil:
		return nil, errors.New("call: a resolver needs a database, a keyring and a logger")
	case o.CredentialTTL < minCredentialTTL || o.CredentialTTL > maxCredentialTTL:
		return nil, errors.New("call: the credential lifetime must be between 1s and 60s")
	case (o.OAuth != nil || o.Sealer != nil || o.TokenTimeout != 0) && (o.OAuth == nil || o.Sealer == nil || o.TokenTimeout <= 0):
		return nil, errors.New("call: renewal needs a token client, a sealer and a token timeout together")
	}
	keys, err := vault.NewUnsealer(vault.UnsealerOptions{Domain: connection.CredentialDomain(), DB: o.DB, Keyring: o.Keyring,
		Logger: o.Logger, Now: o.Now, DataKeyTTL: o.DataKeyTTL})
	if err != nil {
		return nil, err
	}
	now := o.Now
	if now == nil {
		now = time.Now
	}
	return &Resolver{db: o.DB, keys: keys, log: o.Logger, now: now, ttl: o.CredentialTTL,
		oauth: o.OAuth, sealer: o.Sealer, tokenTimeout: o.TokenTimeout, apps: o.Applications,
		maxEntries: maxCacheEntries, tenants: map[tenant.ID]map[string]entry{}, flights: map[flightKey]*flight{}}, nil
}

// Unsealer is what opens the records of the module's key domain. The other users of the gateway role share it, so
// that an invalidation of the resolver reaches the data keys that they use.
func (r *Resolver) Unsealer() *vault.Unsealer { return r.keys }

// Resolve returns the connection called name of the principal's tenant, ready for a call: the account is admitted
// (checked on every call), the connection is enabled and has a credential, in this order.
func (r *Resolver) Resolve(ctx context.Context, p authz.Principal, requestID, name string) (Resolved, error) {
	tid := p.TenantID
	e, epoch, ok := r.cached(tid, name)
	if ok {
		if !e.admits(p.ID) {
			return Resolved{}, ErrNotAdmitted
		}
		return e.resolved, nil
	}
	start := r.now()
	var row queries.GetConnectionForCallRow
	var accounts []string
	lctx, done := lookup.Bound(lookup.Start(ctx)) // the connection is what opens the credential of the call
	defer done()
	err := r.db.WithTenant(lctx, tid, func(ctx context.Context, tx store.Tx) (err error) {
		q := queries.New(tx)
		if row, err = q.GetConnectionForCall(ctx, name); err != nil || row.UseAll {
			return err
		}
		accounts, err = q.ListConnectionAccountsForCall(ctx, row.ID)
		return err
	})
	done()
	switch {
	case errors.Is(err, store.ErrNoRows):
		return Resolved{}, ErrNotFound
	case err != nil:
		return Resolved{}, fmt.Errorf("%w: %w", vault.ErrUnavailable, err)
	}
	e = entry{all: row.UseAll, accounts: make(map[string]struct{}, len(accounts)), expires: start.Add(r.ttl), application: row.ApplicationOrganizationID}
	for _, a := range accounts {
		e.accounts[a] = struct{}{}
	}
	switch {
	case !e.admits(p.ID): // before anything is opened: no credential is opened for an account that may not use it
		return Resolved{}, ErrNotAdmitted
	case !row.Enabled:
		return Resolved{}, ErrDisabled
	case !hasCredential(row):
		return Resolved{}, ErrNoCredential
	}
	if (connection.Scheme{Type: connection.SchemeType(row.Scheme)}).OAuth() {
		got, err := r.renewable(ctx, tid, requestID, row, start)
		if err != nil {
			return Resolved{}, err
		}
		e.resolved = got.resolved
		// The entry ends before the token is due: what is kept is never a token that should have been renewed.
		if !got.due.IsZero() && got.due.Before(e.expires) {
			e.expires = got.due
		}
		if !e.expires.After(r.now()) {
			return e.resolved, nil
		}
	} else if e.resolved, err = r.open(ctx, tid, requestID, row); err != nil {
		return Resolved{}, err
	}
	r.keep(tid, name, e, epoch)
	return e.resolved, nil
}

// open makes the connection of a row ready. The line of a failure names no tenant.
func (r *Resolver) open(ctx context.Context, tid tenant.ID, requestID string, row queries.GetConnectionForCallRow) (Resolved, error) {
	base, err := url.Parse(row.BaseUrl)
	if err != nil { // the text of the error holds the address
		return Resolved{}, fmt.Errorf("%w: the stored address of a connection does not parse", vault.ErrUnavailable)
	}
	plain, err := r.unseal(ctx, tid, requestID, *row.CredentialID, *row.KeyVersion, row.Sealed)
	if err != nil {
		return Resolved{}, err
	}
	s := connection.Scheme{Type: connection.SchemeType(row.Scheme)}
	if row.HeaderName != nil {
		s.HeaderName = *row.HeaderName
	}
	if row.Username != nil {
		s.Username = *row.Username
	}
	return Resolved{ID: row.ID, Name: row.Name, Base: base, Private: row.Private, Scheme: s, Secret: plain}, nil
}

// unseal opens a sealed value of a tenant. The line of a failure names no tenant.
func (r *Resolver) unseal(ctx context.Context, tid tenant.ID, requestID, record string, version int32, sealed []byte) (secret.Secret, error) {
	plain, err := r.keys.Unseal(ctx, tid, record, version, sealed)
	if err != nil {
		var ue *vault.UnsealError
		if errors.As(err, &ue) {
			r.log.Error("credential cannot be opened", "request_id", requestID,
				"data_key_version", version, "kek_version", ue.KEKVersion, "cause", ue.Cause)
			err = ue.Err
		}
		return secret.Secret{}, fmt.Errorf("%w: %w", vault.ErrUnavailable, err)
	}
	return plain, nil
}

// cached returns the live entry of a connection, and the epoch a read that follows a miss is kept under.
func (r *Resolver) cached(tid tenant.ID, name string) (entry, uint64, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.tenants[tid][name]
	if ok && !r.now().Before(e.expires) {
		delete(r.tenants[tid], name)
		r.n--
		ok = false
	}
	return e, r.epoch, ok
}

// keep caches an entry, unless an invalidation arrived since the read began: it may hold what that was sent for.
func (r *Resolver) keep(tid tenant.ID, name string, e entry, epoch uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.epoch != epoch {
		return
	}
	if _, ok := r.tenants[tid][name]; !ok {
		if r.n >= r.maxEntries {
			clear(r.tenants)
			r.n = 0
		}
		r.n++
	}
	if r.tenants[tid] == nil {
		r.tenants[tid] = map[string]entry{}
	}
	r.tenants[tid][name] = e
}

// Invalidate applies a notification payload of the channel pandokos_cache: the payloads of other caches are
// ignored, "vault:" and "tenant:" drop what is kept of the tenant, "organization:" the connections of that
// organization's applications, anything else everything.
func (r *Resolver) Invalidate(payload string) {
	switch {
	case payload == "platform", payload == "issuers", strings.HasPrefix(payload, "probe:"), payload == "catalog",
		strings.HasPrefix(payload, "catalog:"), payload == "limits", strings.HasPrefix(payload, "limits:"), strings.HasPrefix(payload, "pseudonymization:"):
		return
	case strings.HasPrefix(payload, "vault:"), strings.HasPrefix(payload, "tenant:"):
		_, id, _ := strings.Cut(payload, ":")
		if tid, err := tenant.ParseID(id); err == nil {
			r.keys.Invalidate(tid) // first: a read that starts after the drop must not use an old data key
			r.mu.Lock()
			defer r.mu.Unlock()
			r.epoch++
			r.n -= len(r.tenants[tid])
			delete(r.tenants, tid)
			return
		}
	case strings.HasPrefix(payload, "organization:"):
		if org, err := organization.ParseID(strings.TrimPrefix(payload, "organization:")); err == nil {
			r.dropApplications(org.String())
			return
		}
	}
	r.Flush()
}

// dropApplications drops what is kept of the connections that name an application of the organization.
func (r *Resolver) dropApplications(org string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.epoch++
	for tid, entries := range r.tenants {
		for name, e := range entries {
			if e.application == org {
				delete(entries, name)
				r.n--
			}
		}
		if len(entries) == 0 {
			delete(r.tenants, tid)
		}
	}
}

// Flush empties the cache; the listener calls it each time it connects, because notifications may have been missed.
func (r *Resolver) Flush() {
	r.keys.Flush()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.epoch++
	r.tenants, r.n = map[tenant.ID]map[string]entry{}, 0
}
