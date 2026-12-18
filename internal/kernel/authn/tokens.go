package authn

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// checkTokens validates the options of an authenticator that accepts KindToken: it needs a key
// source and the pool of the gateway role, or of the admin role when the administration listener
// accepts tokens (tokens.admin_listener).
func checkTokens(o Options) error {
	switch {
	case o.Tokens.Keys == nil:
		return errors.New("authn: tokens need Tokens.Keys")
	case o.DB.Role() != store.RoleGateway && o.DB.Role() != store.RoleAdmin:
		return errors.New("authn: tokens need the pool of the gateway or the admin role")
	case o.Tokens.Listener != "" && o.Tokens.Listener != ListenerInference && o.Tokens.Listener != ListenerAdmin:
		return errors.New("authn: Tokens.Listener is inference or admin")
	case o.Tokens.Listener == ListenerAdmin && o.DB.Role() != store.RoleAdmin:
		return errors.New("authn: tokens on the administration listener need the pool of the admin role")
	}
	return nil
}

// principalEntry is what the principal cache holds for an identity: the account of a tenant that a mapping names, or
// the account of an organization or of the platform.
type principalEntry struct {
	row     queries.GetTokenPrincipalRow
	program *programAccount
}

// programAccount is the account of an organization or of the platform that an identity is, read in the session
// that owns it. Organization is zero for the platform.
type programAccount struct {
	MappingID, AccountID, Name, State string
	Roles                             []string
	Organization                      organization.ID
	OrganizationName                  string
	OrganizationState                 organization.State
}

// token authenticates a credential of the shape of a JWT (section 5.5): the registration is selected by the
// unverified issuer and audiences, the token is validated against it, and only then the identity and the account
// it is are read.
func (a *Authenticator) token(ctx context.Context, presented string, peer []*x509.Certificate) (authz.Principal, error) {
	alg, kid, iss, aud, err := peek(presented)
	if err != nil {
		return authz.Principal{}, err
	}
	reg, err := a.selectRegistration(ctx, iss, aud)
	if err != nil {
		return authz.Principal{}, err
	}
	v, err := a.validate(ctx, presented, alg, kid, reg)
	if err != nil {
		return authz.Principal{}, err
	}
	p, err := a.tokenPrincipal(ctx, reg, v)
	if err != nil {
		return authz.Principal{}, err
	}
	// 15: the binding of the token to the certificate of the connection, last (section 5.5).
	if p.CertificateBound, err = a.binding(reg, v, peer, p.TenantID); err != nil {
		return authz.Principal{}, err
	}
	if reg.Scope == "platform" && reg.Legacy {
		a.legacyTokens.Add(1) // M81: a token of the v0.4 path that was served
		if a.onLegacy != nil {
			a.onLegacy()
		}
	}
	return p, nil
}

// selectionKey is the key of the registration cache for an issuer and a sorted list of audiences.
// It is a digest of what the token claims, not of the token: the claims are unverified and as long
// as the sender likes, and only their digest is kept.
func selectionKey(iss string, auds []string) string {
	h := sha256.New()
	h.Write([]byte(iss))
	for _, a := range auds {
		h.Write([]byte{0})
		h.Write([]byte(a))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// selectRegistration finds the one registration whose issuer is iss and whose audience is one of aud: of an
// organization or of the platform. None is unknown_issuer, more than one is ambiguous_audience; the tenant is never
// chosen among candidates.
func (a *Authenticator) selectRegistration(ctx context.Context, iss string, aud []string) (registration, error) {
	auds := slices.Clone(aud)
	slices.Sort(auds)
	auds = slices.Compact(auds)
	auds = slices.DeleteFunc(auds, func(s string) bool { return s == "" })
	// PostgreSQL text cannot hold NUL; such a value names no registration.
	if iss == "" || len(auds) == 0 || strings.ContainsRune(iss, 0) || slices.ContainsFunc(auds, func(s string) bool { return strings.ContainsRune(s, 0) }) {
		return registration{}, &Failure{Reason: ReasonUnknownIssuer}
	}
	key := selectionKey(iss, auds)
	if reason, _, ok := a.regs.negative(key); ok {
		return registration{}, &Failure{Reason: reason}
	}
	if r, ok := a.regs.get(key); ok {
		return r, nil
	}
	start := a.now() // the lifetime of what is cached counts from here, before the reads
	var rows []queries.ResolveIssuersRow
	err := a.db.Unscoped(ctx, func(ctx context.Context, tx store.Tx) error {
		var err error
		rows, err = queries.New(tx).ResolveIssuers(ctx, queries.ResolveIssuersParams{Issuer: iss, Audiences: auds})
		return err
	})
	switch {
	case err != nil:
		return registration{}, unavailable(err)
	case len(rows) == 0:
		a.regs.putNegativeAt(key, ReasonUnknownIssuer, "", start)
		return registration{}, &Failure{Reason: ReasonUnknownIssuer}
	case len(rows) > 1:
		a.regs.putNegativeAt(key, ReasonAmbiguousAudience, "", start)
		return registration{}, &Failure{Reason: ReasonAmbiguousAudience}
	}
	r, err := a.loadRegistration(ctx, rows[0])
	if err != nil {
		return registration{}, err
	}
	a.regs.putAt(key, "", r, start)
	return r, nil
}

// loadRegistration reads the row the resolution pointed at: of an organization's issuer through the function that
// gives its public metadata, of a platform issuer in its own table; neither needs a session.
func (a *Authenticator) loadRegistration(ctx context.Context, d queries.ResolveIssuersRow) (registration, error) {
	gone := &Failure{Reason: ReasonUnknownIssuer}
	var r registration
	var claims, bundle string
	switch d.Scope {
	case "organization":
		oid, err := organization.ParseID(d.OrganizationID)
		if err != nil {
			return registration{}, unavailable(err)
		}
		var row queries.GetOrganizationIssuerRegistrationRow
		err = a.db.Unscoped(ctx, func(ctx context.Context, tx store.Tx) error {
			var err error
			row, err = queries.New(tx).GetOrganizationIssuerRegistration(ctx, d.IssuerID)
			return err
		})
		switch {
		case errors.Is(err, store.ErrNoRows):
			return registration{}, gone
		case err != nil:
			return registration{}, unavailable(err)
		}
		r = registration{Scope: "organization", ID: row.ID, OrganizationID: oid, Issuer: row.Issuer, Audience: row.Audience, JWKSURI: row.JwksUri,
			Algorithms: row.Algorithms, SubjectClaim: row.SubjectClaim, Enabled: row.Enabled, RequireBinding: row.RequireCertificateBinding}
		bundle = row.ClientCertificateAuthorities
		claims = row.RequiredClaims
	case "platform":
		var row queries.GetPlatformIssuerForAuthRow
		err := a.db.Unscoped(ctx, func(ctx context.Context, tx store.Tx) error {
			var err error
			row, err = queries.New(tx).GetPlatformIssuerForAuth(ctx, d.IssuerID)
			return err
		})
		switch {
		case errors.Is(err, store.ErrNoRows):
			return registration{}, gone
		case err != nil:
			return registration{}, unavailable(err)
		}
		r = registration{Scope: "platform", ID: row.ID, Legacy: d.Legacy, Issuer: row.Issuer, Audience: row.Audience, JWKSURI: row.JwksUri,
			Algorithms: row.Algorithms, SubjectClaim: row.SubjectClaim, TenantClaim: row.TenantClaim, Enabled: row.Enabled, RequireBinding: row.RequireCertificateBinding}
		bundle = row.ClientCertificateAuthorities
		claims = row.RequiredClaims
	default:
		return registration{}, unavailable(errors.New("unknown registration scope"))
	}
	if err := json.Unmarshal([]byte(claims), &r.RequiredClaims); err != nil {
		return registration{}, unavailable(err)
	}
	// The pool of the registration's client certificate authorities. A stored bundle that does not parse cannot
	// come through the API: the registration is unavailable, for bound and unbound tokens alike, and the pool is
	// nil for an empty bundle (never the system's).
	certs, err := LoadAuthorities(bundle)
	if err != nil {
		return registration{}, unavailable(errors.New("stored client certificate authorities do not parse"))
	}
	if len(certs) > 0 {
		r.authorities = x509.NewCertPool()
		for _, c := range certs {
			r.authorities.AddCert(c)
		}
	}
	return r, nil
}

// tokenPrincipal is the identity of a verified token and the principal of the account it is (section 5.5). A
// platform issuer that lists tenants is the v0.4 path; an organization's issuer maps the identity onto an account of
// a tenant or of the organization; a platform issuer maps it onto an account of the platform. The accounts of the
// organization and of the platform are for the administration listener: the inference listener refuses them. Every
// failure from here on names the registration and the subject.
func (a *Authenticator) tokenPrincipal(ctx context.Context, r registration, v verified) (authz.Principal, error) {
	if r.Scope == "platform" && r.Legacy {
		return a.legacyPrincipal(ctx, r, v)
	}
	fail := func(reason string, tid tenant.ID) error {
		return &Failure{Reason: reason, IssuerID: r.ID, IssuerScope: r.Scope, TenantID: tid, Subject: v.Subject}
	}
	key := r.ID + "\x00" + v.Subject
	if reason, detail, ok := a.principals.negative(key); ok {
		tid, _ := tenant.ParseID(detail)
		return authz.Principal{}, fail(reason, tid)
	}
	e, ok := a.principals.get(key)
	if !ok {
		start := a.now() // the lifetime of what is cached counts from here, before the reads
		var reason string
		var tid tenant.ID
		var err error
		if e, tid, reason, err = a.loadPrincipal(ctx, r, v.Subject); err != nil {
			return authz.Principal{}, err
		}
		if reason != "" {
			a.principals.putNegativeAt(key, reason, tid.String(), start)
			return authz.Principal{}, fail(reason, tid)
		}
		a.principals.putAt(key, e.row.TenantID, e, start)
	}
	if e.program != nil {
		return a.programPrincipal(r, v, *e.program, fail)
	}
	return a.tenantPrincipal(r, v, e.row, fail)
}

// loadPrincipal reads what the identity is. A reason, with the tenant when the identity names one, says that it is
// not an account that authenticates; an error says that the database cannot tell.
func (a *Authenticator) loadPrincipal(ctx context.Context, r registration, subject string) (e principalEntry, tid tenant.ID, reason string, err error) {
	if r.Scope == "platform" {
		if a.tok.Listener != ListenerAdmin {
			return e, tid, ReasonAccountNotForInference, nil
		}
		var row queries.GetPlatformAccountPrincipalRow
		err = a.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
			var err error
			row, err = queries.New(tx).GetPlatformAccountPrincipal(ctx, queries.GetPlatformAccountPrincipalParams{IssuerID: r.ID, Subject: subject})
			return err
		})
		switch {
		case errors.Is(err, store.ErrNoRows):
			return e, tid, ReasonSubjectNotMapped, nil
		case err != nil:
			return e, tid, "", unavailable(err)
		}
		e.program = &programAccount{MappingID: row.MappingID, AccountID: row.ServiceAccountID, Name: row.ServiceAccountName, State: row.ServiceAccountState, Roles: row.Roles}
		return e, tid, "", nil
	}
	var id queries.LookupIdentityRow
	err = a.db.Unscoped(ctx, func(ctx context.Context, tx store.Tx) error {
		var err error
		id, err = queries.New(tx).LookupIdentity(ctx, queries.LookupIdentityParams{IssuerID: r.ID, Subject: subject})
		return err
	})
	switch {
	case errors.Is(err, store.ErrNoRows):
		return e, tid, ReasonSubjectNotMapped, nil
	case err != nil:
		return e, tid, "", unavailable(err)
	}
	if id.OrganizationID != r.OrganizationID.String() {
		return e, tid, ReasonSubjectNotMapped, nil
	}
	if id.TenantID == "" {
		if a.tok.Listener != ListenerAdmin {
			return e, tid, ReasonAccountNotForInference, nil
		}
		e, reason, err = a.loadOrganizationAccount(ctx, r, id.MappingID)
		return e, tid, reason, err
	}
	if tid, err = tenant.ParseID(id.TenantID); err != nil {
		return e, tid, "", unavailable(err)
	}
	if err = a.allows(ctx, tid); err != nil {
		return e, tid, "", err
	}
	var row queries.GetIdentityPrincipalRow
	err = a.db.WithTenant(ctx, tid, func(ctx context.Context, tx store.Tx) error {
		var err error
		row, err = queries.New(tx).GetIdentityPrincipal(ctx, queries.GetIdentityPrincipalParams{IssuerID: r.ID, Subject: subject})
		return err
	})
	switch {
	case errors.Is(err, store.ErrNoRows):
		return e, tid, ReasonSubjectNotMapped, nil
	case err != nil:
		return e, tid, "", unavailable(err)
	}
	e.row = queries.GetTokenPrincipalRow(row)
	return e, tid, "", nil
}

// loadOrganizationAccount reads, in the organization's session, the account that a mapping without a tenant names.
func (a *Authenticator) loadOrganizationAccount(ctx context.Context, r registration, mapping string) (e principalEntry, reason string, err error) {
	var (
		m    queries.GetOrganizationIdentityMappingRow
		acct queries.GetOrganizationAccountPrincipalRow
		org  queries.PandokosOrganization
	)
	err = a.db.WithOrganization(ctx, r.OrganizationID, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		var err error
		if m, err = q.GetOrganizationIdentityMapping(ctx, mapping); err != nil {
			return err
		}
		if m.ServiceAccountID == nil {
			return store.ErrNoRows
		}
		if acct, err = q.GetOrganizationAccountPrincipal(ctx, *m.ServiceAccountID); err != nil {
			return err
		}
		org, err = q.GetOrganization(ctx, r.OrganizationID.String())
		return err
	})
	switch {
	case errors.Is(err, store.ErrNoRows):
		return e, ReasonSubjectNotMapped, nil
	case errors.Is(err, store.ErrTenantNotPinned):
		return e, "", a.notPinned()
	case err != nil:
		return e, "", unavailable(err)
	}
	if organization.State(org.State) == organization.StateDeleted {
		return e, ReasonUnknownIssuer, nil
	}
	e.program = &programAccount{
		MappingID: m.ID, AccountID: acct.ServiceAccountID, Name: acct.ServiceAccountName, State: acct.ServiceAccountState, Roles: acct.Roles,
		Organization: r.OrganizationID, OrganizationName: org.Name, OrganizationState: organization.State(org.State),
	}
	return e, "", nil
}

// tenantPrincipal is the principal of the service account of a tenant that a token is.
func (a *Authenticator) tenantPrincipal(r registration, v verified, row queries.GetTokenPrincipalRow, fail func(string, tenant.ID) error) (authz.Principal, error) {
	tid, err := tenant.ParseID(row.TenantID)
	if err != nil {
		return authz.Principal{}, unavailable(err)
	}
	if reason := serviceAccountRefusal(row.ServiceAccountState, row.ValidFrom, row.ValidUntil, a.now()); reason != "" {
		return authz.Principal{}, fail(reason, tid)
	}
	return authz.Principal{
		Kind: authz.KindServiceAccount, ID: row.ServiceAccountID, Name: row.ServiceAccountName, KeyID: row.MappingID,
		IssuerID: r.ID, Subject: v.Subject,
		TenantID: tid, TenantName: row.TenantName, TenantState: tenant.State(row.TenantState),
		Roles: append([]string{}, row.Roles...), Granted: append([]string{}, row.Granted...),
	}, nil
}

// programPrincipal is the principal of the account of an organization or of the platform that a token is: the one
// its key would give, with the mapping, the issuer and the subject in place of the key (D-5).
func (a *Authenticator) programPrincipal(r registration, v verified, acct programAccount, fail func(string, tenant.ID) error) (authz.Principal, error) {
	if acct.State != "active" {
		return authz.Principal{}, fail(ReasonServiceAccountDisabled, tenant.ID{})
	}
	p := authz.Principal{
		Kind: authz.KindPlatform, ID: acct.AccountID, ServiceAccountID: acct.AccountID, Name: acct.Name, KeyID: acct.MappingID,
		IssuerID: r.ID, Subject: v.Subject, Roles: append([]string{}, acct.Roles...),
	}
	if !acct.Organization.IsZero() {
		p.Kind = authz.KindServiceAccount
		p.OrganizationID, p.OrganizationName, p.OrganizationState = acct.Organization, acct.OrganizationName, acct.OrganizationState
	}
	return p, nil
}
