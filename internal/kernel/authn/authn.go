package authn

import (
	"context"
	"crypto/subtle"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// Failure says why a credential was refused. It wraps authz.ErrUnauthenticated. The reason goes
// to the log and to the audit record, never to the response.
type Failure struct {
	Reason   string    // malformed, kind_not_accepted, unknown_key, wrong_secret, revoked, expired, service_account_disabled, service_account_not_valid
	KeyID    string    // when the key parsed
	TenantID tenant.ID // when the key ID belongs to a tenant
	// IssuerID and IssuerScope ("organization", "platform") name the registration of a token, once one
	// was selected; Subject is the verified subject, set only for failures after the signature
	// was verified. All are empty for a key.
	IssuerID, IssuerScope, Subject string
	// OrganizationID is the organization of an organization key that exists, or of an organization's registration; zero
	// for everything else.
	OrganizationID organization.ID
}

// FailureDetail is what a failure tells the log and the audit record. It is an alias of an
// unnamed struct so that the gateway, which does not import this package, can read it through an
// interface of its own.
type FailureDetail = struct{ Reason, KeyID, TenantID, IssuerID, IssuerScope, Subject, OrganizationID string }

// Error returns "authn: " and the reason.
func (f *Failure) Error() string { return "authn: " + f.Reason }

// Unwrap returns authz.ErrUnauthenticated.
func (f *Failure) Unwrap() error { return authz.ErrUnauthenticated }

// Detail returns the members of f for the log and the audit record; the tenant ID is empty when
// unknown.
func (f *Failure) Detail() FailureDetail {
	d := FailureDetail{Reason: f.Reason, KeyID: f.KeyID, IssuerID: f.IssuerID, IssuerScope: f.IssuerScope, Subject: f.Subject}
	if !f.TenantID.IsZero() {
		d.TenantID = f.TenantID.String()
	}
	if !f.OrganizationID.IsZero() {
		d.OrganizationID = f.OrganizationID.String()
	}
	return d
}

// Whose returns whom a failure is about, for the share it has among the rows of the audit logs: the organization of the
// issuer or of the key, or the tenant, or else the platform's issuer or key itself. It is empty when the credential names
// nobody: it is malformed, or its key does not exist, or it is a token of the platform's issuer without a verified subject.
func (f *Failure) Whose() string {
	d := f.Detail()
	switch {
	case d.IssuerID != "" && !authz.FailureAuditable(d.TenantID, d.IssuerID, d.IssuerScope, d.Subject):
		return ""
	case d.OrganizationID != "":
		return d.OrganizationID
	case d.TenantID != "":
		return d.TenantID
	case d.IssuerID != "":
		return d.IssuerID
	}
	switch f.Reason {
	case ReasonMalformed, ReasonKindNotAccepted, ReasonUnknownKey:
		return ""
	}
	return d.KeyID
}

// Options configure an Authenticator.
type Options struct {
	DB       *store.DB // the pool of the role that authenticates
	Logger   *slog.Logger
	Kinds    []Kind        // kinds this authenticator accepts
	CacheTTL time.Duration // 0: no cache
	Now      func() time.Time
	Tokens   TokenOptions // used when Kinds has KindToken
	// Pin is what a silo cell serves; the zero value is a pool cell (sprint 8.3, section 5.1; sprint 13.4). A principal
	// of another tenant or organization is refused as ReasonTenantNotPinned.
	Pin tenant.Pin
	// OnPinRefusal, when set, is called with the guard ("authn") each time the pin refuses a principal.
	OnPinRefusal func(guard string)
}

// Authenticator turns a presented key into a principal.
type Authenticator struct {
	db    *store.DB
	kinds map[Kind]bool
	now   func() time.Time
	cache *cache
	reads *lookup.Shared[keyReadKey, keyRead] // the reads of keys that are not cached; a pointer, as attempts is
	tok   TokenOptions                        // the validation of tokens; set when KindToken is accepted
	// The caches of the token path (section 5.6); nil without a cache lifetime.
	regs       *lookupCache[registration]
	principals *lookupCache[principalEntry]

	pin          tenant.Pin
	onPinRefusal func(guard string)

	attempts *sync.Map // Attempt -> *atomic.Int64; a pointer, the Authenticator is copied by some callers
}

// New validates o.
func New(o Options) (*Authenticator, error) {
	switch {
	case o.DB == nil:
		return nil, errors.New("authn: DB is required")
	case o.Logger == nil:
		return nil, errors.New("authn: Logger is required")
	case len(o.Kinds) == 0:
		return nil, errors.New("authn: at least one kind is required")
	}
	a := &Authenticator{db: o.DB, kinds: map[Kind]bool{}, now: o.Now, attempts: new(sync.Map), reads: new(lookup.Shared[keyReadKey, keyRead]), pin: o.Pin, onPinRefusal: o.OnPinRefusal}
	if a.now == nil {
		a.now = time.Now
	}
	for _, k := range o.Kinds {
		if k == KindPlatform && o.DB.Role() != store.RoleAdmin {
			return nil, errors.New("authn: platform keys need the pool of the admin role")
		}
		if k == KindOrganization && o.DB.Role() != store.RoleAdmin {
			return nil, errors.New("authn: organization keys need the pool of the admin role")
		}
		if k == KindToken {
			if err := checkTokens(o); err != nil {
				return nil, err
			}
			a.tok = o.Tokens
		}
		a.kinds[k] = true
	}
	if o.CacheTTL > 0 {
		a.cache = newCache(a.now, o.CacheTTL, o.Logger)
		if a.kinds[KindToken] {
			a.regs = newLookupCache[registration]("registration", a.now, o.CacheTTL, o.Logger)
			a.principals = newLookupCache[principalEntry]("token principal", a.now, o.CacheTTL, o.Logger)
		}
	}
	return a, nil
}

// notPinned is the refusal of a principal of a tenant this cell is not pinned to: a Failure with no tenant, so
// that the failure recorder writes nothing in that tenant's audit log. It counts the refusal.
func (a *Authenticator) notPinned() error {
	if a.onPinRefusal != nil {
		a.onPinRefusal("authn")
	}
	return &Failure{Reason: ReasonTenantNotPinned}
}

// allows reports whether the pin lets the tenant id through; a refusal is the error to return, and a pin that
// cannot be checked is the database being unavailable.
func (a *Authenticator) allows(ctx context.Context, id tenant.ID) error {
	ok, err := a.pinAllows(ctx, id)
	if err != nil {
		return unavailable(err)
	}
	if !ok {
		return a.notPinned()
	}
	return nil
}

func (a *Authenticator) pinAllows(ctx context.Context, id tenant.ID) (bool, error) {
	ctx, done := lookup.Bound(ctx)
	defer done()
	return a.db.PinAllowsTenantFor(ctx, a.pin, id)
}

// The reads of an authentication, each in the stage of the call that asks (lookup.Bound): on the request path they
// share lookup.Timeout with what else is read before the call is admitted, and the end of it is a database
// that cannot answer. The administration has no stage.
func (a *Authenticator) unscopedStatement(ctx context.Context, fn func(context.Context, store.Statement) error) error {
	ctx, done := lookup.Bound(ctx)
	defer done()
	return a.db.UnscopedStatement(ctx, fn)
}

func (a *Authenticator) platformScope(ctx context.Context, fn func(context.Context, store.Tx) error) error {
	ctx, done := lookup.Bound(ctx)
	defer done()
	return a.db.Platform(ctx, fn)
}

func (a *Authenticator) platformStatement(ctx context.Context, fn func(context.Context, store.Statement) error) error {
	ctx, done := lookup.Bound(ctx)
	defer done()
	return a.db.PlatformStatement(ctx, fn)
}

func (a *Authenticator) tenantStatement(ctx context.Context, id tenant.ID, fn func(context.Context, store.Statement) error) error {
	ctx, done := lookup.Bound(ctx)
	defer done()
	return a.db.TenantStatement(ctx, id, fn)
}

func (a *Authenticator) withOrganization(ctx context.Context, id organization.ID, fn func(context.Context, store.Tx) error) error {
	ctx, done := lookup.Bound(ctx)
	defer done()
	return a.db.WithOrganization(ctx, id, fn)
}

func unavailable(err error) error {
	return fmt.Errorf("%w: %s", authz.ErrUnavailable, store.SQLState(err))
}

// Authenticate verifies presented and returns the principal. A refusal is a *Failure; a database
// that cannot answer is authz.ErrUnavailable. Each call is counted once, by kind, result and reason.
func (a *Authenticator) Authenticate(ctx context.Context, presented string) (authz.Principal, error) {
	return a.AuthenticateOn(ctx, presented, nil)
}

// AuthenticateOn is Authenticate for a request that arrived on a TLS connection whose client certificates, leaf
// first and unverified, are peer (nil without TLS or without a certificate; sprint 8.4, section 5.5). Only a
// token reads it: a virtual key ignores it.
func (a *Authenticator) AuthenticateOn(ctx context.Context, presented string, peer []*x509.Certificate) (authz.Principal, error) {
	p, kind, err := a.authenticate(ctx, presented, peer)
	if err == nil && !p.TenantID.IsZero() {
		if perr := a.allows(ctx, p.TenantID); perr != nil {
			p, err = authz.Principal{}, perr
		}
	}
	a.count(kind, p, err)
	return p, err
}

func (a *Authenticator) authenticate(ctx context.Context, presented string, peer []*x509.Certificate) (authz.Principal, string, error) {
	// A value that starts with pdk_ is a key and never a token; any other value of the shape of a
	// compact JWT is a token when tokens are accepted (section 5.2).
	if a.kinds[KindToken] && looksLikeToken(presented, a.tok.MaxBytes) {
		p, err := a.token(ctx, presented, peer)
		return p, "token", err
	}
	keyID, kind, hash, err := Parse(presented)
	if err != nil {
		return authz.Principal{}, "unknown", &Failure{Reason: ReasonMalformed}
	}
	if !a.kinds[kind] {
		return authz.Principal{}, "key", &Failure{Reason: ReasonKindNotAccepted, KeyID: keyID}
	}
	if kind == KindPlatform {
		p, err := a.platform(ctx, keyID, hash)
		return p, "key", err
	}
	if kind == KindOrganization {
		p, err := a.organization(ctx, keyID, hash)
		return p, "key", err
	}
	p, err := a.virtual(ctx, keyID, hash)
	return p, "key", err
}

// organization verifies an organization key: the organization of the key ID is looked up without a scope, then
// the key and the organization are read in that organization's scope. An organization that is deleted is as
// unknown as the key.
func (a *Authenticator) organization(ctx context.Context, keyID string, hash [32]byte) (authz.Principal, error) {
	var text string
	err := a.unscopedStatement(ctx, func(ctx context.Context, q store.Statement) error {
		var err error
		text, err = queries.New(q).LookupOrganizationKey(ctx, keyID)
		return err
	})
	if err != nil {
		return authz.Principal{}, unavailable(err)
	}
	oid, perr := organization.ParseID(text)
	if text == "" || perr != nil {
		return authz.Principal{}, &Failure{Reason: ReasonUnknownKey, KeyID: keyID}
	}
	var (
		key  queries.GetOrganizationKeyByKeyIDRow
		acct queries.GetOrganizationAccountPrincipalRow
		org  queries.PandokosOrganization
	)
	if !a.pin.AllowsOrganization(oid) {
		return authz.Principal{}, a.notPinned()
	}
	err = a.withOrganization(ctx, oid, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		var err error
		if key, err = q.GetOrganizationKeyByKeyID(ctx, keyID); err != nil {
			return err
		}
		if acct, err = q.GetOrganizationAccountPrincipal(ctx, key.ServiceAccountID); err != nil {
			return err
		}
		org, err = q.GetOrganization(ctx, oid.String())
		return err
	})
	switch {
	case errors.Is(err, store.ErrNoRows):
		return authz.Principal{}, &Failure{Reason: ReasonUnknownKey, KeyID: keyID}
	case errors.Is(err, store.ErrTenantNotPinned):
		return authz.Principal{}, a.notPinned()
	case err != nil:
		return authz.Principal{}, unavailable(err)
	}
	now := a.now()
	switch {
	case organization.State(org.State) == organization.StateDeleted:
		return authz.Principal{}, &Failure{Reason: ReasonUnknownKey, KeyID: keyID}
	case subtle.ConstantTimeCompare(key.SecretHash, hash[:]) != 1:
		return authz.Principal{}, &Failure{Reason: ReasonWrongSecret, KeyID: keyID, OrganizationID: oid}
	case key.RevokedAt != nil:
		return authz.Principal{}, &Failure{Reason: ReasonRevoked, KeyID: keyID, OrganizationID: oid}
	case key.ExpiresAt != nil && !key.ExpiresAt.After(now):
		return authz.Principal{}, &Failure{Reason: ReasonExpired, KeyID: keyID, OrganizationID: oid}
	case acct.ServiceAccountState != "active":
		return authz.Principal{}, &Failure{Reason: ReasonServiceAccountDisabled, KeyID: keyID, OrganizationID: oid}
	}
	return authz.Principal{
		Kind: authz.KindServiceAccount, ID: acct.ServiceAccountID, ServiceAccountID: acct.ServiceAccountID, Name: acct.ServiceAccountName,
		KeyID: keyID, Roles: append([]string{}, acct.Roles...),
		OrganizationID: oid, OrganizationName: org.Name, OrganizationState: organization.State(org.State),
	}, nil
}

// platform verifies a platform key, then the account behind it. The roles are the account's: a key without an account
// is refused, as one that is not known.
func (a *Authenticator) platform(ctx context.Context, keyID string, hash [32]byte) (authz.Principal, error) {
	var (
		row     queries.GetPlatformKeyRow
		acct    queries.GetPlatformKeyAccountRow
		hasAcct bool
	)
	err := a.platformScope(ctx, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		var err error
		if row, err = q.GetPlatformKey(ctx, keyID); err != nil {
			return err
		}
		acct, err = q.GetPlatformKeyAccount(ctx, keyID)
		hasAcct = err == nil
		if errors.Is(err, store.ErrNoRows) {
			err = nil
		}
		return err
	})
	switch {
	case errors.Is(err, store.ErrNoRows):
		return authz.Principal{}, &Failure{Reason: ReasonUnknownKey, KeyID: keyID}
	case err != nil:
		return authz.Principal{}, unavailable(err)
	}
	now := a.now()
	switch {
	case subtle.ConstantTimeCompare(row.SecretHash, hash[:]) != 1:
		return authz.Principal{}, &Failure{Reason: ReasonWrongSecret, KeyID: keyID}
	case row.RevokedAt != nil:
		return authz.Principal{}, &Failure{Reason: ReasonRevoked, KeyID: keyID}
	case row.ExpiresAt != nil && !row.ExpiresAt.After(now):
		return authz.Principal{}, &Failure{Reason: ReasonExpired, KeyID: keyID}
	case !hasAcct:
		return authz.Principal{}, &Failure{Reason: ReasonUnknownKey, KeyID: keyID}
	case acct.ServiceAccountState != "active":
		return authz.Principal{}, &Failure{Reason: ReasonServiceAccountDisabled, KeyID: keyID}
	}
	return authz.Principal{
		Kind: authz.KindPlatform, ID: acct.ServiceAccountID, ServiceAccountID: acct.ServiceAccountID, Name: acct.ServiceAccountName,
		KeyID: keyID, Bootstrap: row.Bootstrap, Roles: append([]string{}, acct.Roles...),
	}, nil
}

// keyReadKey names the read of a virtual key. The key ID belongs to one tenant at most, which the read finds.
type keyReadKey struct {
	keyID string
	epoch uint64 // of the cache
}

// keyRead is what the database says of a key ID, before any secret is compared: callers share it.
type keyRead struct {
	e         *entry // nil when the key ID belongs to nobody
	notPinned bool   // it belongs to a tenant that this cell does not serve
}

// virtual verifies a virtual key. Callers that present the same key ID at once, with whatever secret, share the read
// of its row; the secret of each is compared with the row for that caller alone.
func (a *Authenticator) virtual(ctx context.Context, keyID string, hash [32]byte) (authz.Principal, error) {
	r, err := a.keyRow(ctx, keyID)
	switch {
	case err != nil:
		return authz.Principal{}, unavailable(err)
	case r.notPinned:
		return authz.Principal{}, a.notPinned()
	case r.e == nil:
		return authz.Principal{}, &Failure{Reason: ReasonUnknownKey, KeyID: keyID}
	}
	return a.check(r.e, keyID, hash)
}

// keyRow is the row of a key ID, from the cache or from a read. Without a cache nothing is shared: nothing would tell
// a caller that comes after a revocation from one that came before it.
func (a *Authenticator) keyRow(ctx context.Context, keyID string) (keyRead, error) {
	if a.cache == nil {
		return a.readKey(ctx, keyID)
	}
	epoch, start := a.cache.epochNow(), a.now() // the lifetime of what is cached counts from here, before the reads
	cached := func() (r keyRead, ok bool) {
		if a.cache.negative(keyID) {
			return r, true
		}
		r.e, ok = a.cache.get(keyID)
		return r, ok
	}
	if r, ok := cached(); ok {
		return r, nil
	}
	return a.reads.Do(ctx, keyReadKey{keyID: keyID, epoch: epoch}, func(ctx context.Context) (keyRead, error) {
		if r, ok := cached(); ok {
			return r, nil
		}
		r, err := a.readKey(ctx, keyID)
		if err == nil && !r.notPinned && ctx.Err() == nil {
			a.cache.keep(keyID, r.e, epoch, start)
		}
		return r, err
	})
}

// readKey reads the row of a key ID: its tenant without a scope, then the row in the session of that tenant.
func (a *Authenticator) readKey(ctx context.Context, keyID string) (keyRead, error) {
	var tenantText string
	err := a.unscopedStatement(ctx, func(ctx context.Context, q store.Statement) error {
		var err error
		tenantText, err = queries.New(q).LookupVirtualKeyTenant(ctx, keyID)
		return err
	})
	if err != nil {
		return keyRead{}, err
	}
	tid, perr := tenant.ParseID(tenantText)
	if tenantText == "" || perr != nil {
		return keyRead{}, nil //nolint:nilerr // it names no tenant: the key is unknown
	}
	if ok, err := a.pinAllows(ctx, tid); err != nil || !ok {
		return keyRead{notPinned: err == nil}, err
	}
	var row queries.GetKeyPrincipalRow
	err = a.tenantStatement(ctx, tid, func(ctx context.Context, q store.Statement) error {
		var err error
		row, err = queries.New(q).GetKeyPrincipal(ctx, keyID)
		return err
	})
	switch {
	case errors.Is(err, store.ErrNoRows):
		return keyRead{}, nil
	case err != nil:
		return keyRead{}, err
	}
	return keyRead{e: &entry{row: row}}, nil
}

func (a *Authenticator) check(e *entry, keyID string, hash [32]byte) (authz.Principal, error) {
	row := e.row
	tid, err := tenant.ParseID(row.TenantID)
	if err != nil {
		return authz.Principal{}, unavailable(err)
	}
	fail := func(reason string) (authz.Principal, error) {
		return authz.Principal{}, &Failure{Reason: reason, KeyID: keyID, TenantID: tid}
	}
	now := a.now()
	switch {
	case subtle.ConstantTimeCompare(row.SecretHash, hash[:]) != 1:
		return fail(ReasonWrongSecret)
	case row.RevokedAt != nil:
		return fail(ReasonRevoked)
	case row.ExpiresAt != nil && !row.ExpiresAt.After(now):
		return fail(ReasonExpired)
	}
	if reason := serviceAccountRefusal(row.ServiceAccountState, row.ValidFrom, row.ValidUntil, now); reason != "" {
		return fail(reason)
	}
	p := authz.Principal{
		Kind: authz.KindServiceAccount, ID: row.ServiceAccountID, Name: row.ServiceAccountName, KeyID: keyID,
		TenantID: tid, TenantName: row.TenantName, TenantState: tenant.State(row.TenantState),
		Roles: append([]string{}, row.Roles...), Granted: append([]string{}, row.Granted...),
	}
	if row.Scoped {
		p.Scopes = append([]string{}, row.Scopes...)
	}
	if row.ModelsRestricted {
		p.Models = append([]string{}, row.Models...)
	}
	if row.CredentialID != nil {
		p.CredentialID = *row.CredentialID
	}
	return p, nil
}

// serviceAccountRefusal is the reason a service account does not authenticate at now, or "": the
// check that keys and tokens share.
func serviceAccountRefusal(state string, validFrom, validUntil *time.Time, now time.Time) string {
	switch {
	case state != "active":
		return ReasonServiceAccountDisabled
	case validFrom != nil && now.Before(*validFrom), validUntil != nil && !now.Before(*validUntil):
		return ReasonServiceAccountNotValid
	}
	return ""
}

// Invalidate applies a notification payload to the caches (section 5.8): the principals of keys,
// and those of the token path.
func (a *Authenticator) Invalidate(payload string) {
	if a.cache != nil {
		a.cache.invalidate(payload)
	}
	a.regs.invalidate(payload)
	a.principals.invalidate(payload)
}

// Flush empties the caches.
func (a *Authenticator) Flush() {
	if a.cache != nil {
		a.cache.flush("reset")
	}
	a.regs.flush("reset")
	a.principals.flush("reset")
}
