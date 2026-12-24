// Package admin implements the handlers of the administration API (sprint 1.3, section 5.12):
// authentication and authorization hooks, the problem writer and one method per operation.
package admin

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/account"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/idem"
	"github.com/pandokos/pandokos/internal/kernel/oidc"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/password"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/session"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/requestid"
)

const maxBodyBytes = 1048576

// Options configure the handler.
type Options struct {
	// Base is the kit the handlers share: the logger, the admin pool, the clock, the pin of a silo cell, the
	// default currency and the zones (required). The parts of the modules are built over the same Base.
	Base *Base
	// Parts are the administration parts of the modules, in the order of the list of modules: the routes
	// of their operations and their hooks. Every operation of the document must have a route in the kernel's
	// or in one part: admin.New refuses to start otherwise.
	Parts         []Part
	Authenticator *authn.Authenticator // required: the admin authenticator
	// Sealer seals the secrets of the kernel's own domain (the webhook secrets of event destinations) and
	// creates the data keys of tenants (required).
	Sealer *vault.Sealer
	// Keyring creates the key-encryption keys of organizations and says whether the upgrade to organizations is
	// complete (required).
	Keyring *vault.Keyring
	// Sessions, Accounts, OIDC and Idempotency are the services of sprint 4.2; Origin and Auth
	// are the settings of section 5.15 that the handlers read. OIDC is nil when the identity
	// provider is off. Part B declares them; step C3 reads them.
	Sessions    *session.Store
	Accounts    *account.Service
	OIDC        *oidc.Provider
	Idempotency *idem.Store
	Origin      OriginOptions
	Auth        AuthOptions
	// OrganizationOIDC are the settings of the sign-in providers of organizations (sprint 13.4); the zero value is off.
	OrganizationOIDC OrganizationOIDCOptions
	// TenantDeletionGrace is tenant_deletion.grace_period: the time between a request for the
	// deletion of a tenant and its start; 168 hours when nil.
	TenantDeletionGrace *time.Duration
	// Support is the configuration of support actions (sprint 4.3): support.enabled and
	// support.max_duration.
	Support struct {
		Enabled     bool
		MaxDuration time.Duration
	}
	// Events are the settings of the event operations (sprint 6.4): events.source, which the
	// exports put in the source of every document, and events.webhook.private_hosts, the hosts for
	// which an http URL and a private address are valid. Part B declares them; step C6 reads them.
	Events struct {
		Source       string
		PrivateHosts []string
		// Types are the event types a destination can subscribe to: the types the modules declare
		// (outbox.Types of their event types); with none, a destination can subscribe to nothing.
		Types []string
	}
}

// OriginOptions say which origin the administration listener is reached at (section 5.7): Public
// is auth.public_origin, TLS says that the listener terminates TLS, Loopback that it listens on a
// loopback address, and TrustedProxies are listeners.admin.trusted_proxies.
type OriginOptions struct {
	Public         string
	TLS, Loopback  bool
	TrustedProxies []netip.Prefix
}

// AuthOptions are the sign-in settings of section 5.15 that the handlers use.
type AuthOptions struct {
	LocalEnabled    bool        // auth.local.enabled
	OIDCDisplayName string      // auth.oidc.display_name
	PostSignInPath  string      // auth.oidc.post_sign_in_path; "/" when empty
	GroupRules      []oidc.Rule // auth.oidc.group_mappings, parsed
	AutoProvision   bool        // auth.oidc.auto_provision
}

type server struct {
	*Base
	auth    *authn.Authenticator
	limiter *failureLimiter
	sealer  *vault.Sealer
	keys    *vault.Keyring
	// The services and settings of sprint 4.2; each may be nil or zero when the listener has no
	// sign-in (a session is then never accepted).
	sessions    *session.Store
	accounts    *account.Service
	oidc        *oidc.Provider
	idempotency *idem.Store
	origin      OriginOptions
	authOpts    AuthOptions
	orgOIDC     OrganizationOIDCOptions
	orgRP       *signinRelyingParties

	// deletionGrace is Options.TenantDeletionGrace.
	deletionGrace time.Duration
	// events is Options.Events.
	events struct {
		source       string
		privateHosts []string
		types        []string
	}
	// support is Options.Support.
	support struct {
		enabled     bool
		maxDuration time.Duration
	}
	// hooks are the hooks of the parts, in the order of the list.
	hooks []Hooks
}

// reqState is the state of one request, shared by the outer handler and the hooks.
type reqState struct {
	id        string
	operation string
	principal *authz.Principal
	errCode   adminapi.ProblemCode
	// header holds the headers and cookies that a handler or the hook adds; the status recorder
	// copies them into the response before the status line.
	header http.Header
	// session and user are those of a request that carries a session cookie, once it is accepted.
	session *session.Session
	user    *account.User
	// source is the address the request is counted against (section 5.5); presented is the session
	// cookie of a sign-in, which the sign-in ends so that no session is fixed.
	source    netip.Addr
	presented string
	// seed is the binding cookie of a sign-in through the identity provider, read for the callback only.
	seed secret.Secret
	// claimed is the context that carries the idempotency claim of the request, and capture the
	// response body kept for it (section 5.11); both are nil without an Idempotency-Key.
	claimed         context.Context
	capture         *bytes.Buffer
	captureOverflow bool
}

// setCookie adds a Set-Cookie header to the response of the request.
func setCookie(ctx context.Context, c *http.Cookie) {
	st := stateOf(ctx)
	if st.header == nil {
		st.header = http.Header{}
	}
	st.header.Add("Set-Cookie", c.String())
}

type stateKey struct{}

func stateOf(ctx context.Context) *reqState {
	st, _ := ctx.Value(stateKey{}).(*reqState)
	if st == nil {
		return &reqState{}
	}
	return st
}

// New returns the handler of the administration API: adminapi.NewHandler with the hooks below,
// inside the handler that sets the request ID and writes the log line.
func New(o Options) (*Handler, error) {
	switch {
	case o.Base == nil:
		return nil, errors.New("admin: Base is required")
	case o.Authenticator == nil:
		return nil, errors.New("admin: Authenticator is required")
	case o.Sealer == nil:
		return nil, errors.New("admin: Sealer is required")
	case o.Keyring == nil:
		return nil, errors.New("admin: Keyring is required")
	}
	if err := checkGroupRules(o); err != nil {
		return nil, err
	}
	s := &server{Base: o.Base, auth: o.Authenticator, sealer: o.Sealer, keys: o.Keyring,
		sessions: o.Sessions, accounts: o.Accounts, oidc: o.OIDC, idempotency: o.Idempotency, origin: o.Origin, authOpts: o.Auth, orgOIDC: o.OrganizationOIDC}
	var err error
	if s.orgRP, err = newSigninRelyingParties(o.OrganizationOIDC, s); err != nil {
		return nil, err
	}
	s.support.enabled, s.support.maxDuration = o.Support.Enabled, o.Support.MaxDuration
	s.events.source, s.events.privateHosts = o.Events.Source, slices.Clone(o.Events.PrivateHosts)
	s.events.types = slices.Clone(o.Events.Types)
	if s.deletionGrace = defaultDeletionGrace; o.TenantDeletionGrace != nil {
		s.deletionGrace = *o.TenantDeletionGrace
	}
	s.limiter = newFailureLimiter(s.now)
	routes := []adminapi.Routes{adminapi.KernelRoutes(s)}
	for _, p := range o.Parts {
		routes = append(routes, p.Routes)
		s.hooks = append(s.hooks, p.Hooks)
	}
	api, err := newRouter(adminapi.Hooks{Before: s.before, Error: s.fail, MaxBodyBytes: maxBodyBytes}, routes)
	if err != nil {
		return nil, err
	}
	return &Handler{s: s, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		st := &reqState{id: requestid.New(), operation: "unmatched"}
		if op, _ := adminapi.Match(r.Method, r.URL.Path); op != nil {
			st.operation = op.ID
		}
		w.Header().Set(requestid.Header, st.id)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		rec := &statusRecorder{ResponseWriter: w, state: st}
		start := time.Now()
		defer func() {
			if p := recover(); p != nil {
				if err, ok := p.(error); ok && errors.Is(err, http.ErrAbortHandler) {
					// A streamed answer that failed after its first byte: the server closes
					// the connection without the chunk terminator.
					s.finishIdempotent(st, rec.status)
					s.logRequest(r, st, rec.status, time.Since(start))
					panic(p)
				}
				s.log.Error("panic recovered", "request_id", st.id, "panic_type", fmt.Sprintf("%T", p), "stack", string(debug.Stack()))
				if rec.status == 0 {
					st.errCode = adminapi.ProblemCodeInternal
					writeProblem(rec, st.id, adminapi.ProblemCodeInternal, nil, "")
				}
			}
			s.finishIdempotent(st, rec.status)
			s.logRequest(r, st, rec.status, time.Since(start))
		}()
		api.ServeHTTP(rec, r.WithContext(context.WithValue(r.Context(), stateKey{}, st)))
	})}, nil
}

// newRouter composes the routes of the kernel and of the parts into the one router of the document. The API
// is one document and a binary serves all of it: NewRouter panics when an operation has no route or two, and
// the panic is the error that stops the start.
func newRouter(h adminapi.Hooks, routes []adminapi.Routes) (api http.Handler, err error) {
	defer func() {
		if r := recover(); r != nil {
			api, err = nil, fmt.Errorf("admin: the parts do not serve the document: %v", r)
		}
	}()
	return adminapi.NewRouter(h, routes...), nil
}

func logMethod(m string) string {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions:
		return m
	}
	return "OTHER"
}

func (s *server) logRequest(r *http.Request, st *reqState, status int, d time.Duration) {
	attrs := []any{"request_id", st.id, "method", logMethod(r.Method), "operation", st.operation, "status", status, "duration_ms", d.Milliseconds()}
	if st.errCode != "" {
		attrs = append(attrs, "error_code", string(st.errCode))
	}
	// A principal of the platform is named: its activity is the platform's. A tenant's principal
	// is not, nor its tenant (ADR 0055).
	if p := st.principal; p != nil {
		attrs = append(attrs, "principal_type", string(p.Kind))
		// A support principal is logged as the platform principal it is, and says so; the line
		// names neither its tenant nor its action.
		support := p.SupportActionID != ""
		if support {
			attrs = append(attrs, "support", true)
		}
		if support || p.Kind == authz.KindPlatform || (p.Kind == authz.KindUser && p.TenantID.IsZero()) {
			attrs = append(attrs, "principal_id", p.ID)
			if p.Kind == authz.KindPlatform {
				attrs = append(attrs, "key_id", p.KeyID)
			}
		}
	}
	s.log.Info("admin request", attrs...)
}

// bearer extracts the key from an Authorization header: the scheme Bearer in any case, one space.
func bearer(h string) (string, bool) {
	const scheme = "bearer "
	if len(h) <= len(scheme) || !strings.EqualFold(h[:len(scheme)], scheme) {
		return "", false
	}
	return h[len(scheme):], true
}

// before is the hook that authenticates and authorizes (sections 5.1 and 5.3): the first row that
// applies wins. A public operation reads no credential; a request with an Authorization header is
// a key (the cookie is ignored); a request with the session cookie is a session; otherwise 401.
func (s *server) before(ctx context.Context, r *http.Request, op *adminapi.Operation, params map[string]string) (context.Context, error) {
	ctx, err := s.authenticate(ctx, r, op, params)
	if err != nil {
		return ctx, err
	}
	return s.beginIdempotent(ctx, r, op, params)
}

// authenticate is the credential half of the hook.
func (s *server) authenticate(ctx context.Context, r *http.Request, op *adminapi.Operation, params map[string]string) (context.Context, error) {
	st := stateOf(ctx)
	st.source = sourceAddr(r, s.origin)
	if op.Public {
		if c, err := r.Cookie(session.CookieName); err == nil {
			st.presented = c.Value
		}
		if c, err := r.Cookie(oidc.SeedCookieName); err == nil && op.ID == "completeOidcSignIn" {
			st.seed = secret.New(c.Value)
		}
		return s.beforePublic(ctx, r, op)
	}
	if _, ok := r.Header["Authorization"]; !ok {
		if c, err := r.Cookie(session.CookieName); err == nil {
			return s.beforeSession(ctx, r, op, params, c.Value)
		}
	}
	return s.beforeKey(ctx, r, op, params)
}

// beforePublic applies the origin rule to a public operation, and the checks of section 5.7 to
// signIn. No credential is read.
func (s *server) beforePublic(ctx context.Context, r *http.Request, op *adminapi.Operation) (context.Context, error) {
	origin, ok := expectedOrigin(r, s.origin)
	if !ok {
		return ctx, errSignInDisabled
	}
	if op.ID == "signIn" && !sameSite(r, origin) {
		return ctx, errCSRF
	}
	return ctx, nil
}

// sameSite applies the three checks of section 5.7: the header, the Origin and Sec-Fetch-Site.
func sameSite(r *http.Request, expected string) bool {
	if r.Header.Get("X-Pandokos-Csrf") != "1" {
		return false
	}
	if o := r.Header.Values("Origin"); len(o) != 1 || o[0] != expected {
		return false
	}
	if f := r.Header.Values("Sec-Fetch-Site"); len(f) > 0 && (len(f) != 1 || f[0] != "same-origin") {
		return false
	}
	return true
}

// beforeKey is the path of a key: no cookie is read and no CSRF check is made, because no browser
// attaches an Authorization header by itself.
func (s *server) beforeKey(ctx context.Context, r *http.Request, op *adminapi.Operation, params map[string]string) (context.Context, error) {
	st := stateOf(ctx)
	var p authz.Principal
	var err error
	if key, ok := bearer(r.Header.Get("Authorization")); ok {
		var peer []*x509.Certificate
		if r.TLS != nil {
			peer = r.TLS.PeerCertificates // as the gateway: possession is proved by the handshake, the chain is the issuer's
		}
		p, err = s.auth.AuthenticateOn(ctx, key, peer)
	} else {
		err = &authn.Failure{Reason: "malformed"}
	}
	if err != nil {
		var f *authn.Failure
		if errors.As(err, &f) {
			s.authFailed(ctx, st, f)
			return ctx, errUnauthenticated
		}
		return ctx, err
	}
	if away, err := s.pinnedAway(ctx, params); err != nil {
		return ctx, err
	} else if away {
		return ctx, ErrNotFound
	}
	if perm, ok := authz.Lookup(op.Permission); ok && perm.Scope == authz.ScopeTenant && (p.Kind == authz.KindPlatform || !p.OrganizationID.IsZero()) {
		// The one place where a platform key, or an organization's principal, has nothing to do in a tenant: unless it
		// has an open support action there (section 5.6; for an organization, the one that the header names). A path
		// that names no tenant keeps its old answer.
		if tid, perr := tenant.ParseID(params["tenant"]); perr == nil {
			var sp authz.Principal
			var ok bool
			var err error
			if p.Kind == authz.KindPlatform {
				sp, ok, err = s.supportPrincipal(ctx, p, tid)
			} else {
				sp, ok, err = s.organizationSupportPrincipal(ctx, p, tid, r.Header.Get(supportActionHeader))
			}
			if err != nil {
				return ctx, err
			}
			if ok {
				p = sp
			}
		}
	}
	st.principal = &p
	return s.decide(ctx, p, op, params)
}

// pinnedAway reports whether a request names, in its path, a tenant or an organization that the pin of a silo cell
// does not allow, and counts the refusal (guard "admin"). It is asked before anything is looked up there, for
// every kind of principal: the answer is the one for a tenant or an organization that does not exist. An error
// is a pin the database could not check.
func (s *server) pinnedAway(ctx context.Context, params map[string]string) (bool, error) {
	if !s.pin.Pinned() {
		return false, nil
	}
	away := false
	if id, err := tenant.ParseID(params["tenant"]); err == nil {
		ok, err := s.db.PinAllowsTenantFor(ctx, s.pin, id)
		if err != nil {
			return false, err
		}
		away = !ok
	}
	if id, err := organization.ParseID(params["organization"]); err == nil {
		if ok, decided := s.pin.AllowsOrganization(id); decided && !ok {
			away = true
		}
	}
	if away && s.onPinRefusal != nil {
		s.onPinRefusal("admin")
	}
	return away, nil
}

// decide applies authz.Decide to a principal for the operation.
func (s *server) decide(ctx context.Context, p authz.Principal, op *adminapi.Operation, params map[string]string) (context.Context, error) {
	target := authz.Target{}
	if perm, ok := authz.Lookup(op.Permission); ok {
		switch perm.Scope {
		case authz.ScopeTenant:
			if id, perr := tenant.ParseID(params["tenant"]); perr == nil {
				target.TenantID = id
			}
		case authz.ScopeOrganization:
			id, own := organizationTarget(p, op, params)
			if !own && !p.OrganizationID.IsZero() {
				return ctx, ErrNotFound
			}
			target.OrganizationID = id
		}
	}
	switch authz.Decide(p, op.Permission, target) {
	case authz.Allow:
		if s.pin.Pinned() && (op.ID == "createOrganization" || op.ID == "createOrganizationTenant" && s.pin.Kind() != tenant.PinOrganization) {
			// The pin comes before the validation of the body: a silo creates no organization, and a cell pinned
			// to a tenant no tenant, whatever is asked.
			if s.onPinRefusal != nil {
				s.onPinRefusal("create")
			}
			return ctx, errCellPinned
		}
	case authz.DenyNotFound:
		return ctx, ErrNotFound
	case authz.DenyTenantState:
		return ctx, errTenantState
	case authz.DenyOrganizationState:
		return ctx, errOrganizationState
	default:
		return ctx, errForbidden
	}
	if !p.SupportOrganizationID.IsZero() {
		// An organization under its support action does its work in the organization's transaction with the tenant
		// bound, and reads the action again there (section 5.8): every tenant session of the request is that one.
		actor := audit.ActorOf(p)
		ctx = store.WithSupportAction(ctx, store.SupportAction{ID: p.SupportActionID, OrganizationID: p.SupportOrganizationID,
			TenantID: p.TenantID, ActorType: string(actor.Type), ActorID: actor.ID})
		if f := afterSupportBinding.Load(); f != nil {
			(*f)(ctx)
		}
	}
	return authz.WithPrincipal(ctx, p), nil
}

// afterSupportBinding is a test seam: it runs once the support action of a request is bound and before the handler's
// work transaction, which is where an action can end between the authorization and the work. Nothing but a test
// sets it (export_test.go).
var afterSupportBinding atomic.Pointer[func(ctx context.Context)]

// organizationTarget is the organization an operation of the organization scope acts on: the one that its path
// names, by ID or by name; getOwnOrganization names none and acts on the caller's own. own is false for any
// other organization, and for a route that is not an organization's; the ID is then the one the path names, or zero.
func organizationTarget(p authz.Principal, op *adminapi.Operation, params map[string]string) (id organization.ID, own bool) {
	named, ok := params["organization"]
	if !ok {
		return p.OrganizationID, op.ID == "getOwnOrganization"
	}
	if oid, err := organization.ParseID(named); err == nil {
		return oid, oid == p.OrganizationID
	}
	if !p.OrganizationID.IsZero() && named == p.OrganizationName {
		return p.OrganizationID, true
	}
	return organization.ID{}, false
}

// mustChangeAllowed are the operations that a session whose account must change its password may call.
var mustChangeAllowed = map[string]bool{"getMe": true, "changePassword": true, "signOut": true}

// beforeSession is the path of a session cookie (sections 5.3, 5.6 and 5.7): the origin and the
// forgery checks first, before any credential is looked at; then the session; the principal built for
// the scope of the operation; the must-change gate; the decision; the touch.
func (s *server) beforeSession(ctx context.Context, r *http.Request, op *adminapi.Operation, params map[string]string, token string) (context.Context, error) {
	st := stateOf(ctx)
	origin, ok := expectedOrigin(r, s.origin)
	if !ok {
		return ctx, errSignInDisabled
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && !sameSite(r, origin) {
		return ctx, errCSRF
	}
	if s.sessions == nil {
		return ctx, errUnauthenticated
	}
	sess, user, err := s.sessions.Lookup(ctx, token)
	if errors.Is(err, session.ErrNoSession) {
		setCookie(ctx, session.ClearCookie())
		s.log.Warn("authentication failed", "listener", "admin", "request_id", st.id, "reason", "session", "audited", false)
		return ctx, errUnauthenticated
	}
	if err != nil {
		return ctx, err
	}
	if user.MustChange && !mustChangeAllowed[op.ID] {
		return ctx, errMustChange
	}
	if away, err := s.pinnedAway(ctx, params); err != nil {
		return ctx, err
	} else if away {
		return ctx, ErrNotFound
	}
	p := authz.Principal{Kind: authz.KindUser, ID: user.ID, Name: user.Username, SessionID: sess.ID, MustChangePassword: user.MustChange}
	if p.Name == "" {
		p.Name = user.DisplayName
	}
	ofOrganization := !user.OrganizationID.IsZero()
	perm, known := authz.Lookup(op.Permission)
	switch {
	case known && perm.Scope == authz.ScopeTenant:
		tid, perr := tenant.ParseID(params["tenant"])
		if perr != nil {
			return ctx, ErrNotFound
		}
		mp, err := s.memberPrincipal(ctx, user, sess, tid)
		if err == nil && ofOrganization {
			// The database keeps the memberships of such a user inside its organization; the request asks again.
			if err = s.organizationOwns(ctx, user.OrganizationID, tid); err != nil {
				return ctx, err
			}
		}
		if errors.Is(err, ErrNotFound) {
			base := p
			var ok bool
			var serr error
			if ofOrganization {
				// Not a member: the organization support action that the header names, in a tenant of the organization.
				base.OrganizationID, base.OrganizationName, base.OrganizationState, base.Roles = user.OrganizationID, user.OrganizationName, user.OrganizationState, user.OrganizationRoles
				mp, ok, serr = s.organizationSupportPrincipal(ctx, base, tid, r.Header.Get(supportActionHeader))
				if serr == nil && !ok {
					serr = s.organizationOwns(ctx, user.OrganizationID, tid)
					if serr == nil {
						serr = errForbidden // a tenant of its own organization, without a membership
					}
				}
			} else {
				// Not a member: the platform user's support action in this tenant, if it has one.
				base.Roles = user.PlatformRoles
				mp, ok, serr = s.supportPrincipal(ctx, base, tid)
			}
			if serr != nil {
				return ctx, serr
			}
			if ok {
				err = nil
			}
		}
		if err != nil {
			return ctx, err
		}
		p = mp
	case ofOrganization:
		p.OrganizationID, p.OrganizationName, p.OrganizationState, p.Roles = user.OrganizationID, user.OrganizationName, user.OrganizationState, user.OrganizationRoles
	default:
		p.Roles = user.PlatformRoles
	}
	st.principal, st.session, st.user = &p, &sess, &user
	ctx, err = s.decide(ctx, p, op, params)
	if err != nil {
		return ctx, err
	}
	if err := s.sessions.Touch(ctx, sess.ID); err != nil {
		s.log.Debug("session use not recorded", "request_id", st.id, "error", err.Error())
	}
	return ctx, nil
}

// organizationOwns is nil when the tenant is one of the organization, and ErrNotFound for any other tenant, which
// the answer does not tell from one that does not exist.
func (s *server) organizationOwns(ctx context.Context, id organization.ID, tid tenant.ID) error {
	err := s.db.WithOrganization(ctx, id, func(ctx context.Context, tx store.Tx) error {
		return store.BindOrganizationTenant(ctx, tx, tid)
	})
	if errors.Is(err, store.ErrNotInOrganization) {
		return ErrNotFound
	}
	return err
}

// authFailed logs a failed authentication and records it in the audit log, within the cap.
func (s *server) authFailed(ctx context.Context, st *reqState, f *authn.Failure) {
	d := f.Detail()
	audited := false
	if s.limiter.allow() {
		audited = s.recordFailure(ctx, st, f) == nil
		if !audited {
			s.log.Debug("authentication failure not recorded", "request_id", st.id)
		}
	}
	// The line says why, never who: the key and the tenant go to the audit log only (ADR 0055).
	attrs := []any{"listener", "admin", "request_id", st.id, "reason", d.Reason, "audited", audited}
	s.log.Warn("authentication failed", attrs...)
}

// errNoAuditLog says that a failure names no log to be written to.
var errNoAuditLog = errors.New("admin: failure names no audit log")

func (s *server) recordFailure(ctx context.Context, st *reqState, f *authn.Failure) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	d := f.Detail()
	resource := "credential"
	switch {
	case strings.HasPrefix(f.KeyID, "t"):
		resource = "virtual_key"
	case strings.HasPrefix(f.KeyID, "p"):
		resource = "platform_key"
	case strings.HasPrefix(f.KeyID, "o"):
		resource = "organization_key"
	}
	e := audit.Event{
		Actor:  audit.Actor{Type: audit.ActorAnonymous, KeyID: f.KeyID},
		Action: "auth.failure", ResourceType: resource, ResourceID: f.KeyID, Outcome: "failure", RequestID: st.id,
		Detail: map[string]any{"reason": f.Reason, "listener": "admin"},
	}
	if f.IssuerID != "" {
		// The rule of the gateway: a token of a platform issuer is audited for a verified subject only.
		if !authz.FailureAuditable(d.TenantID, d.IssuerID, d.IssuerScope, d.Subject, d.Reason) {
			return errNoAuditLog
		}
		// A refused token names the registration; the subject only when its signature was verified.
		e.ResourceType, e.ResourceID = "token_issuer", f.IssuerID
		e.Detail["issuer_scope"] = f.IssuerScope
		if f.Subject != "" {
			e.Detail["subject"] = f.Subject
		}
		if f.TenantID.IsZero() && f.IssuerScope == "organization" {
			// The identity is no tenant's: the log of the issuer's organization.
			var recorded bool
			err := s.db.Unscoped(ctx, func(ctx context.Context, tx store.Tx) error {
				var err error
				recorded, err = audit.RecordIssuerTokenFailure(ctx, tx, f.IssuerID, f.Reason, f.Subject, "admin", st.id)
				return err
			})
			if err == nil && !recorded {
				err = errNoAuditLog
			}
			return err
		}
	}
	if strings.HasPrefix(f.KeyID, "o") {
		// The log of the organization that owns the key; a key ID that no organization owns (or whose organization
		// is deleted) is an unknown key, in the platform log as for the other kinds.
		var recorded bool
		err := s.db.Unscoped(ctx, func(ctx context.Context, tx store.Tx) error {
			var err error
			recorded, err = queries.New(tx).RecordOrganizationAuthFailure(ctx, queries.RecordOrganizationAuthFailureParams{
				KeyID: f.KeyID, Reason: f.Reason, RequestID: st.id,
			})
			return err
		})
		if err != nil || recorded {
			return err
		}
	}
	if !f.TenantID.IsZero() {
		return s.db.WithTenant(ctx, f.TenantID, func(ctx context.Context, tx store.Tx) error {
			return audit.RecordTenant(ctx, tx, f.TenantID, e)
		})
	}
	return s.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error { return audit.RecordPlatform(ctx, tx, e) })
}

// fail is the Error hook: the one place where an error becomes a response.
func (s *server) fail(w http.ResponseWriter, r *http.Request, _ *adminapi.Operation, err error) {
	st := stateOf(r.Context())
	code := adminapi.ProblemCodeInternal
	var fields []adminapi.FieldError
	var successor string
	var re *adminapi.RequestError
	var ie *invalidError
	var st2 *stateError
	var rt *retryError
	var refusal *account.Refusal
	var pe *account.PolicyError
	var rp *replayError
	if errors.As(err, &rp) {
		writeReplay(w, rp)
		return
	}
	switch {
	case errors.As(err, &re):
		code, fields, successor = re.Code, re.Fields, re.Successor
		if code == adminapi.ProblemCodeScopeBusy {
			w.Header().Set("Retry-After", "1")
		}
	case errors.As(err, &ie):
		code, fields = adminapi.ProblemCodeInvalidRequest, ie.fields
	case errors.As(err, &st2):
		code, fields = adminapi.ProblemCodeInvalidState, st2.fields
	case errors.As(err, &rt):
		code = rt.code
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter(rt.after)))
	case errors.As(err, &refusal):
		// A refused sign-in is a 401 whatever the reason; a delayed one is a 429 that says when.
		code = adminapi.ProblemCodeUnauthenticated
		if refusal.RetryAfter > 0 {
			code = adminapi.ProblemCodeTooManyAttempts
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter(refusal.RetryAfter)))
		}
	case errors.As(err, &pe):
		code, fields = adminapi.ProblemCodeInvalidRequest, []adminapi.FieldError{{Field: pe.Field, Message: pe.Violation}}
	case errors.Is(err, password.ErrBusy):
		code = adminapi.ProblemCodeUnavailable
		w.Header().Set("Retry-After", "1")
	case errors.Is(err, idem.ErrKeyReused):
		code = adminapi.ProblemCodeIdempotencyKeyReused
	case errors.Is(err, idem.ErrInProgress):
		code = adminapi.ProblemCodeIdempotencyInProgress
		w.Header().Set("Retry-After", "1")
	case errors.Is(err, idem.ErrResponseLost):
		code = adminapi.ProblemCodeIdempotencyResponseLost
	case errors.Is(err, errCSRF):
		code = adminapi.ProblemCodeCsrfRejected
	case errors.Is(err, errSignInDisabled):
		code = adminapi.ProblemCodeSignInDisabled
	case errors.Is(err, errMustChange):
		code = adminapi.ProblemCodePasswordChangeRequired
	case errors.Is(err, errUnauthenticated):
		code = adminapi.ProblemCodeUnauthenticated
	case errors.Is(err, errForbidden):
		code = adminapi.ProblemCodeForbidden
	case errors.Is(err, errTenantState):
		code = adminapi.ProblemCodeTenantSuspended
	case errors.Is(err, errOrganizationState):
		code = adminapi.ProblemCodeOrganizationSuspended
	case errors.Is(err, errOrganizationDeleting):
		code = adminapi.ProblemCodeOrganizationState
	case errors.Is(err, errUpgradePending):
		code = adminapi.ProblemCodeUpgradePending
	case errors.Is(err, errIssuerInUse):
		code = adminapi.ProblemCodeIssuerInUse
	case errors.Is(err, store.ErrNotInOrganization):
		code = adminapi.ProblemCodeNotFound
	case errors.Is(err, store.ErrSupportActionGone):
		// The action that the request ran under ended before its work transaction: the answer of a request that holds
		// no support action.
		code = adminapi.ProblemCodeForbidden
	case errors.Is(err, store.ErrNoOrganization):
		code = adminapi.ProblemCodeForbidden
	case errors.Is(err, errEscalation):
		code = adminapi.ProblemCodeEscalationRefused
	case errors.Is(err, errSupportDisabled):
		code = adminapi.ProblemCodeSupportDisabled
	case errors.Is(err, errRoleInUse):
		code = adminapi.ProblemCodeRoleInUse
	case errors.Is(err, errCellPinned):
		code = adminapi.ProblemCodeCellPinned
	case errors.Is(err, ErrNotFound):
		code = adminapi.ProblemCodeNotFound
	case errors.Is(err, ErrIdentityMapped):
		code = adminapi.ProblemCodeIdentityAlreadyMapped
	case errors.Is(err, ErrConflict):
		code = adminapi.ProblemCodeConflict
	case errors.Is(err, ErrInvalidState):
		code = adminapi.ProblemCodeInvalidState
	case errors.Is(err, vault.ErrUnavailable):
		// A key-encryption key version that is not available, or a data key that does not
		// unwrap. Nothing of the error is logged but its class and identifiers: provider errors
		// can carry paths. The write-time counterpart of the line of section 5.10.
		code = adminapi.ProblemCodeUnavailable
		attrs := []any{"request_id", st.id, "operation", st.operation, "cause", "kek_unavailable"}
		var se *vault.SealError
		if errors.As(err, &se) {
			attrs = []any{"request_id", st.id, "operation", st.operation}
			if se.DataKeyVersion != 0 {
				attrs = append(attrs, "data_key_version", se.DataKeyVersion)
			}
			if se.KEKVersion != "" {
				attrs = append(attrs, "kek_version", se.KEKVersion)
			}
			attrs = append(attrs, "cause", se.Cause)
		}
		s.log.Error("credential cannot be sealed", attrs...)
	case errors.Is(err, authz.ErrUnavailable) || store.IsUnavailable(err):
		code = adminapi.ProblemCodeUnavailable
	case store.IsDeadlock(err):
		// Nothing was written and the caller can repeat the request. The line stays: transactions that lock in
		// different orders are a defect to correct.
		code = adminapi.ProblemCodeUnavailable
		s.log.Error("transaction ended by a deadlock", "request_id", st.id, "operation", st.operation, "sqlstate", store.SQLState(err))
	case constraintProblem(err, &code, &fields):
	default:
		attrs := []any{"request_id", st.id, "operation", st.operation}
		if sqlstate := store.SQLState(err); sqlstate != "" {
			attrs = append(attrs, "sqlstate", sqlstate)
		} else {
			attrs = append(attrs, "error", err.Error())
		}
		s.log.Error("internal error", attrs...)
	}
	st.errCode = code
	writeProblem(w, st.id, code, fields, successor)
}

// retryAfter rounds a delay up to whole seconds, at least one.
func retryAfter(d time.Duration) int {
	n := int((d + time.Second - 1) / time.Second)
	if n < 1 {
		return 1
	}
	return n
}

// roleNameFormat is the format of a role name (the RoleName schema of the API).
var roleNameFormat = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)

// ruleRole says what a group rule's role is: a built-in role that a person can hold in the scope of
// the rule (ok, not custom), a name that only a tenant's database can vouch for (ok, custom) or
// neither. A custom role is known to the database, not to the configuration, so for a tenant target
// only the format is checked here.
func ruleRole(r oidc.Rule) (ok, custom bool) {
	scope := authz.ScopeTenant
	if r.Platform {
		scope = authz.ScopePlatform
	}
	if def, found := authz.RoleByName(r.Role); found {
		return def.Scope == scope && def.Members, false
	}
	return !r.Platform && roleNameFormat.MatchString(r.Role), true
}

// customRolesOf reads the state of the custom roles of the tenant that have one of the names, by
// name, in the tenant's session.
func customRolesOf(ctx context.Context, db *store.DB, tid tenant.ID, names []string) (map[string]string, error) {
	var out map[string]string
	err := db.WithTenant(ctx, tid, func(ctx context.Context, tx store.Tx) error {
		var err error
		out, err = lockCustomRoles(ctx, queries.New(tx), names)
		return err
	})
	return out, err
}

// lockCustomRoles reads, FOR SHARE, the state of the custom roles of the session's tenant that have
// one of the names, by name: a deletion waits for the transaction, or the role is not found.
func lockCustomRoles(ctx context.Context, q *queries.Queries, names []string) (map[string]string, error) {
	out := map[string]string{}
	if len(names) == 0 {
		return out, nil
	}
	rows, err := q.LockTenantRolesForAssignment(ctx, names)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.Name] = r.State
	}
	return out, nil
}

// checkGroupRules refuses at start a group rule that names a role that a user cannot hold in its scope
// or a tenant that does not exist (section 5.9). An installation without any tenant cannot name one
// yet, so nothing is refused there; a tenant created later is found at each sign-in. A rule that names
// a custom role that its tenant does not have is not refused: a tenant that deletes a role would stop
// the installation. It is skipped, as at sign-in, with a warning that gives its position only.
func checkGroupRules(o Options) error {
	var names []string
	for i, r := range o.Auth.GroupRules {
		if ok, _ := ruleRole(r); !ok {
			return fmt.Errorf("admin: group rule %d names a role that a user cannot hold in that scope", i+1)
		}
		if !r.Platform {
			names = append(names, r.Tenant)
		}
	}
	if len(names) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var rows []queries.TenantIDsByNameRow
	var existing []queries.PandokosTenant
	err := o.Base.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
		var err error
		if rows, err = queries.New(tx).TenantIDsByName(ctx, names); err != nil {
			return err
		}
		existing, err = queries.New(tx).ListTenants(ctx, queries.ListTenantsParams{Sort: "created_at", AfterID: "00000000-0000-0000-0000-000000000000", PageSize: 1})
		return err
	})
	if err != nil {
		return fmt.Errorf("admin: group rules: tenants cannot be read: %w", err)
	}
	if len(existing) == 0 {
		return nil // a new installation: its tenants are made through this very API, and the rules are skipped until they exist
	}
	found := map[string]string{}
	for _, r := range rows {
		found[r.Name] = r.ID
	}
	customOf := map[string][]string{}
	for i, r := range o.Auth.GroupRules {
		if r.Platform {
			continue
		}
		if _, ok := found[r.Tenant]; !ok {
			return fmt.Errorf("admin: group rule %d names a tenant that does not exist", i+1)
		}
		if _, custom := ruleRole(r); custom {
			customOf[r.Tenant] = append(customOf[r.Tenant], r.Role)
		}
	}
	for i, r := range o.Auth.GroupRules {
		if r.Platform {
			continue
		}
		if _, custom := ruleRole(r); !custom {
			continue
		}
		tid, err := tenant.ParseID(found[r.Tenant])
		if err != nil {
			return fmt.Errorf("admin: group rules: %w", err)
		}
		have, err := customRolesOf(ctx, o.Base.db, tid, customOf[r.Tenant])
		if err != nil {
			return fmt.Errorf("admin: group rules: custom roles cannot be read: %w", err)
		}
		if _, ok := have[r.Role]; !ok {
			ruleSkipped(o.Base.log, i+1, "")
		}
	}
	return nil
}

// memberPrincipal builds the principal of a user that is a member of the tenant: its roles and the
// permissions of its active custom roles, read in the tenant's session. ErrNotFound: the user is
// not a member. No other code builds a member's principal.
func (s *server) memberPrincipal(ctx context.Context, u account.User, sess session.Session, tid tenant.ID) (authz.Principal, error) {
	var row queries.GetMemberPrincipalRow
	err := s.db.WithTenant(ctx, tid, func(ctx context.Context, tx store.Tx) error {
		var err error
		row, err = queries.New(tx).GetMemberPrincipal(ctx, u.ID)
		return err
	})
	if errors.Is(err, store.ErrNoRows) {
		return authz.Principal{}, ErrNotFound
	}
	if err != nil {
		return authz.Principal{}, err
	}
	p := authz.Principal{Kind: authz.KindUser, ID: u.ID, Name: u.Username, SessionID: sess.ID, MustChangePassword: u.MustChange,
		TenantID: tid, TenantName: row.TenantName, TenantState: tenant.State(row.TenantState), Roles: row.Roles, Granted: row.Granted}
	if p.Name == "" {
		p.Name = u.DisplayName
	}
	return p, nil
}

// constraintProblem maps the refusals of the functions and triggers of migrations 0016 (§5.16) and 0021: a
// write for a tenant that is being deleted or is deleted, a reactivation held by a requested
// deletion, a request that raced a reactivation, and the refusals of an organization's functions. It reports
// whether err is one of them.
func constraintProblem(err error, code *adminapi.ProblemCode, fields *[]adminapi.FieldError) bool {
	switch store.ErrorConstraint(err) {
	case "tenant_open":
		*code = adminapi.ProblemCodeInvalidState
		*fields = []adminapi.FieldError{{Field: "tenant", Message: "the tenant is being deleted or is deleted"}}
	case "tenant_deletion_holds":
		*code = adminapi.ProblemCodeInvalidState
		*fields = []adminapi.FieldError{{Field: "state", Message: "the deletion of the tenant is requested; cancel it first"}}
	case "tenant_deletion_suspended":
		*code = adminapi.ProblemCodeInvalidState
	case "organization_active":
		*code = adminapi.ProblemCodeOrganizationSuspended
	case "organization_unknown", "organization_tenant_unknown", "organization_user_unknown":
		*code = adminapi.ProblemCodeNotFound
	case "organization_max_tenants":
		*code = adminapi.ProblemCodeTenantLimitReached
	case "tenant_suspended_by_platform":
		*code = adminapi.ProblemCodeSuspendedByPlatform
	case "organization_tenant_state":
		*code = adminapi.ProblemCodeInvalidState
	case "organization_state":
		*code = adminapi.ProblemCodeOrganizationState
	case "organization_has_tenants":
		*code = adminapi.ProblemCodeOrganizationHasTenants
	default:
		return false
	}
	return true
}
