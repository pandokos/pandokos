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
	row     queries.GetIdentityPrincipalRow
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
	f, err := a.regs.find(ctx, key, func(ctx context.Context) (found[registration], error) { return a.readRegistration(ctx, iss, auds) })
	switch {
	case err != nil:
		return registration{}, unavailable(err)
	case f.reason != "":
		return registration{}, &Failure{Reason: f.reason}
	}
	return f.v, nil
}

// readRegistration reads the registration that an issuer and audiences select.
func (a *Authenticator) readRegistration(ctx context.Context, iss string, auds []string) (found[registration], error) {
	var rows []queries.ResolveIssuersRow
	err := a.unscopedStatement(ctx, func(ctx context.Context, q store.Statement) error {
		var err error
		rows, err = queries.New(q).ResolveIssuers(ctx, queries.ResolveIssuersParams{Issuer: iss, Audiences: auds})
		return err
	})
	switch {
	case err != nil:
		return found[registration]{}, err
	case len(rows) == 0:
		return found[registration]{reason: ReasonUnknownIssuer}, nil
	case len(rows) > 1:
		return found[registration]{reason: ReasonAmbiguousAudience}, nil
	}
	r, err := a.loadRegistration(ctx, rows[0])
	if errors.Is(err, store.ErrNoRows) { // deleted since it was resolved
		return found[registration]{reason: ReasonUnknownIssuer, passing: true}, nil
	}
	f := found[registration]{v: r}
	if r.Scope == "organization" {
		f.organizationID = r.OrganizationID.String()
	}
	return f, err
}

// loadRegistration reads the row the resolution pointed at: of an organization's issuer through the function that
// gives its public metadata, of a platform issuer in its own table; neither needs a session.
// store.ErrNoRows says that there is none any more.
func (a *Authenticator) loadRegistration(ctx context.Context, d queries.ResolveIssuersRow) (registration, error) {
	var r registration
	var claims, bundle string
	switch d.Scope {
	case "organization":
		oid, err := organization.ParseID(d.OrganizationID)
		if err != nil {
			return registration{}, err
		}
		var row queries.GetOrganizationIssuerRegistrationRow
		err = a.unscopedStatement(ctx, func(ctx context.Context, q store.Statement) error {
			var err error
			row, err = queries.New(q).GetOrganizationIssuerRegistration(ctx, d.IssuerID)
			return err
		})
		if err != nil {
			return registration{}, err
		}
		r = registration{Scope: "organization", ID: row.ID, OrganizationID: oid, Issuer: row.Issuer, Audience: row.Audience, JWKSURI: row.JwksUri,
			Algorithms: row.Algorithms, SubjectClaim: row.SubjectClaim, Enabled: row.Enabled, RequireBinding: row.RequireCertificateBinding}
		bundle = row.ClientCertificateAuthorities
		claims = row.RequiredClaims
	case "platform":
		var row queries.GetPlatformIssuerForAuthRow
		err := a.unscopedStatement(ctx, func(ctx context.Context, q store.Statement) error {
			var err error
			row, err = queries.New(q).GetPlatformIssuerForAuth(ctx, d.IssuerID)
			return err
		})
		if err != nil {
			return registration{}, err
		}
		r = registration{Scope: "platform", ID: row.ID, Issuer: row.Issuer, Audience: row.Audience, JWKSURI: row.JwksUri,
			Algorithms: row.Algorithms, SubjectClaim: row.SubjectClaim, Enabled: row.Enabled, RequireBinding: row.RequireCertificateBinding}
		bundle = row.ClientCertificateAuthorities
		claims = row.RequiredClaims
	default:
		return registration{}, errors.New("unknown registration scope")
	}
	if err := json.Unmarshal([]byte(claims), &r.RequiredClaims); err != nil {
		return registration{}, err
	}
	// The pool of the registration's client certificate authorities. A stored bundle that does not parse cannot
	// come through the API: the registration is unavailable, for bound and unbound tokens alike, and the pool is
	// nil for an empty bundle (never the system's).
	certs, err := LoadAuthorities(bundle)
	if err != nil {
		return registration{}, errors.New("stored client certificate authorities do not parse")
	}
	if len(certs) > 0 {
		r.authorities = x509.NewCertPool()
		for _, c := range certs {
			r.authorities.AddCert(c)
		}
	}
	return r, nil
}

// tokenPrincipal is the identity of a verified token and the principal of the account it is (section 5.5). An
// organization's issuer maps the identity onto an account of a tenant or of the organization; a platform issuer maps
// it onto an account of the platform and nothing else: no claim of a token names a tenant. The accounts of the
// organization and of the platform are for the administration listener: the inference listener refuses them. Every
// failure from here on names the registration and the subject.
func (a *Authenticator) tokenPrincipal(ctx context.Context, r registration, v verified) (authz.Principal, error) {
	fail := func(reason string, tid tenant.ID) error {
		return &Failure{Reason: reason, IssuerID: r.ID, IssuerScope: r.Scope, OrganizationID: r.OrganizationID, TenantID: tid, Subject: v.Subject}
	}
	key := r.ID + "\x00" + v.Subject
	f, err := a.principals.find(ctx, key, func(ctx context.Context) (found[principalEntry], error) { return a.loadPrincipal(ctx, r, v.Subject) })
	switch {
	case err != nil:
		return authz.Principal{}, unavailable(err)
	case f.reason == ReasonTenantNotPinned:
		return authz.Principal{}, a.notPinned()
	case f.reason != "":
		tid, _ := tenant.ParseID(f.tenantID)
		return authz.Principal{}, fail(f.reason, tid)
	}
	e := f.v
	if e.program != nil {
		return a.programPrincipal(r, v, *e.program, fail)
	}
	return a.tenantPrincipal(r, v, e.row, fail)
}

// loadPrincipal reads what the identity is. A reason, with the tenant when the identity names one, says that it is
// not an account that authenticates; an error says that the database cannot tell. It reads nothing of the
// registration but its ID, its scope and its organization, which never change: callers with the same ID share it.
func (a *Authenticator) loadPrincipal(ctx context.Context, r registration, subject string) (found[principalEntry], error) {
	refused := func(reason string) (found[principalEntry], error) { return found[principalEntry]{reason: reason}, nil }
	if r.Scope == "platform" {
		if a.tok.Listener != ListenerAdmin {
			return refused(ReasonAccountNotForInference)
		}
		var row queries.GetPlatformAccountPrincipalRow
		err := a.platformStatement(ctx, func(ctx context.Context, q store.Statement) error {
			var err error
			row, err = queries.New(q).GetPlatformAccountPrincipal(ctx, queries.GetPlatformAccountPrincipalParams{IssuerID: r.ID, Subject: subject})
			return err
		})
		switch {
		case errors.Is(err, store.ErrNoRows):
			return refused(ReasonSubjectNotMapped)
		case err != nil:
			return found[principalEntry]{}, err
		}
		return found[principalEntry]{v: principalEntry{program: &programAccount{MappingID: row.MappingID, AccountID: row.ServiceAccountID,
			Name: row.ServiceAccountName, State: row.ServiceAccountState, Roles: row.Roles}}}, nil
	}
	var id queries.LookupIdentityRow
	err := a.unscopedStatement(ctx, func(ctx context.Context, q store.Statement) error {
		var err error
		id, err = queries.New(q).LookupIdentity(ctx, queries.LookupIdentityParams{IssuerID: r.ID, Subject: subject})
		return err
	})
	switch {
	case errors.Is(err, store.ErrNoRows):
		return refused(ReasonSubjectNotMapped)
	case err != nil:
		return found[principalEntry]{}, err
	}
	if id.OrganizationID != r.OrganizationID.String() {
		return refused(ReasonSubjectNotMapped)
	}
	if id.TenantID == "" {
		if a.tok.Listener != ListenerAdmin {
			return refused(ReasonAccountNotForInference)
		}
		return a.loadOrganizationAccount(ctx, r, id.MappingID)
	}
	tid, err := tenant.ParseID(id.TenantID)
	if err != nil {
		return found[principalEntry]{}, err
	}
	switch ok, err := a.pinAllows(ctx, tid); {
	case err != nil:
		return found[principalEntry]{}, err
	case !ok:
		return found[principalEntry]{reason: ReasonTenantNotPinned, passing: true}, nil
	}
	var row queries.GetIdentityPrincipalRow
	err = a.tenantStatement(ctx, tid, func(ctx context.Context, q store.Statement) error {
		var err error
		row, err = queries.New(q).GetIdentityPrincipal(ctx, queries.GetIdentityPrincipalParams{IssuerID: r.ID, Subject: subject})
		return err
	})
	switch {
	case errors.Is(err, store.ErrNoRows):
		return found[principalEntry]{reason: ReasonSubjectNotMapped, tenantID: tid.String()}, nil
	case err != nil:
		return found[principalEntry]{}, err
	}
	return found[principalEntry]{v: principalEntry{row: row}, tenantID: row.TenantID}, nil
}

// loadOrganizationAccount reads, in the organization's session, the account that a mapping without a tenant names.
func (a *Authenticator) loadOrganizationAccount(ctx context.Context, r registration, mapping string) (found[principalEntry], error) {
	var (
		m    queries.GetOrganizationIdentityMappingRow
		acct queries.GetOrganizationAccountPrincipalRow
		org  queries.PandokosOrganization
	)
	err := a.withOrganization(ctx, r.OrganizationID, func(ctx context.Context, tx store.Tx) error {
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
		return found[principalEntry]{reason: ReasonSubjectNotMapped}, nil
	case errors.Is(err, store.ErrTenantNotPinned):
		return found[principalEntry]{reason: ReasonTenantNotPinned, passing: true}, nil
	case err != nil:
		return found[principalEntry]{}, err
	}
	if organization.State(org.State) == organization.StateDeleted {
		return found[principalEntry]{reason: ReasonUnknownIssuer}, nil
	}
	return found[principalEntry]{organizationID: r.OrganizationID.String(), v: principalEntry{program: &programAccount{
		MappingID: m.ID, AccountID: acct.ServiceAccountID, Name: acct.ServiceAccountName, State: acct.ServiceAccountState, Roles: acct.Roles,
		Organization: r.OrganizationID, OrganizationName: org.Name, OrganizationState: organization.State(org.State),
	}}}, nil
}

// tenantPrincipal is the principal of the service account of a tenant that a token is.
func (a *Authenticator) tenantPrincipal(r registration, v verified, row queries.GetIdentityPrincipalRow, fail func(string, tenant.ID) error) (authz.Principal, error) {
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
