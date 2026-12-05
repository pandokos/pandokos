package authn

import (
	"context"
	"crypto/x509"
	"errors"

	"github.com/pandokos/pandokos/internal/authz"
	"github.com/pandokos/pandokos/internal/store"
	"github.com/pandokos/pandokos/internal/store/queries"
	"github.com/pandokos/pandokos/internal/tenant"
)

// KindCertificate is the kind of a credential that is a verified client certificate of the inference
// listener (sprint 8.3, section 5.10). It is accepted when listeners.inference.tls.client_ca_file is set.
const KindCertificate Kind = 'c'

// CertificatePlaceholder is the literal a caller puts where a provider SDK insists on an API key to ask
// for authentication by its client certificate.
const CertificatePlaceholder = "client-certificate"

// certificateScopeIssuer is the IssuerScope of a Failure of the certificate path: IssuerID is then the ID of
// the certificate scope and Subject the identity, which only the tenant's audit log receives.
const certificateScopeIssuer = "certificate"

// scopeEntry is what the scope cache holds for an identity: the scope that covers it and its tenant.
type scopeEntry struct{ scopeID, tenantID string }

// certificatePrincipal is what the principal cache holds for an identity: the row read in the tenant's
// session.
type certificatePrincipal struct {
	row queries.CertificatePrincipalRow
}

// AcceptsCertificates reports whether this authenticator accepts client certificates: whether
// listeners.inference.tls.client_ca_file is set. The gateway asks, so that a cell with no client authorities
// treats every credential as before.
func (a *Authenticator) AcceptsCertificates() bool { return a.kinds[KindCertificate] }

// AuthenticateCertificate turns the verified leaf certificate of a connection into a principal, by the
// steps of section 5.10: validity at the time of the request, the identity, the enabled scope that covers it
// (which names the tenant), the pin, then the mapping and its service account in that tenant. A refusal is a
// *Failure; a failure from the mapping on names the tenant, the scope and the identity for the tenant's audit
// log, and nothing else does. The caller has verified the chain at the handshake; this does not verify it again.
func (a *Authenticator) AuthenticateCertificate(ctx context.Context, leaf *x509.Certificate) (authz.Principal, error) {
	p, err := a.certificate(ctx, leaf)
	a.count("certificate", err)
	return p, err
}

func (a *Authenticator) certificate(ctx context.Context, leaf *x509.Certificate) (authz.Principal, error) {
	if !a.kinds[KindCertificate] {
		return authz.Principal{}, &Failure{Reason: ReasonKindNotAccepted}
	}
	if leaf == nil {
		return authz.Principal{}, &Failure{Reason: ReasonNoCertificate}
	}
	// Step 1: validity is checked on every request, so that a connection kept open past NotAfter stops
	// authenticating.
	now := a.now()
	if now.Before(leaf.NotBefore) || !now.Before(leaf.NotAfter) {
		return authz.Principal{}, &Failure{Reason: ReasonCertificateExpired}
	}
	if a.certMaxLifetime > 0 && leaf.NotAfter.Sub(leaf.NotBefore) > a.certMaxLifetime {
		return authz.Principal{}, &Failure{Reason: ReasonLifetimeTooLong}
	}
	// Step 2.
	kind, identity, err := CertificateIdentity(leaf)
	if err != nil {
		return authz.Principal{}, err
	}
	// Step 3: the one path from an identity to a tenant.
	scope, err := a.certificateScope(ctx, kind, identity)
	if err != nil {
		return authz.Principal{}, err
	}
	tid, err := tenant.ParseID(scope.tenantID)
	if err != nil {
		return authz.Principal{}, unavailable(err)
	}
	// Step 4: the pin, before anything is read in the tenant.
	if err := a.allows(tid); err != nil {
		return authz.Principal{}, err
	}
	fail := func(reason string) error {
		return &Failure{Reason: reason, TenantID: tid, IssuerID: scope.scopeID, IssuerScope: certificateScopeIssuer, Subject: identity}
	}
	// Step 5: the mapping, its service account and the tenant, in the tenant's session. The caches are keyed
	// by the scope and the identity; a refusal is not cached, so that a mapping made after a notification
	// is seen at once.
	key := scope.scopeID + "\x00" + identity
	var row queries.CertificatePrincipalRow
	if e, ok := a.certPrincipals.get(key); ok {
		row = e.row
	} else {
		start := a.now() // the lifetime of what is cached counts from here, before the reads
		err := a.db.WithTenant(ctx, tid, func(ctx context.Context, tx store.Tx) error {
			var err error
			row, err = queries.New(tx).CertificatePrincipal(ctx, queries.CertificatePrincipalParams{ScopeID: scope.scopeID, Identity: identity})
			return err
		})
		switch {
		case errors.Is(err, store.ErrNoRows):
			return authz.Principal{}, fail(ReasonIdentityNotMapped)
		case err != nil:
			return authz.Principal{}, unavailable(err)
		}
		a.certPrincipals.putAt(key, row.TenantID, false, certificatePrincipal{row: row}, start)
	}
	if row.TenantID != scope.tenantID {
		// The scope and the mapping are of one tenant by the foreign key; a row of another tenant is a
		// defect, never an identity.
		return authz.Principal{}, unavailable(errors.New("certificate mapping of another tenant"))
	}
	if reason := serviceAccountRefusal(row.ServiceAccountState, row.ValidFrom, row.ValidUntil, a.now()); reason != "" {
		return authz.Principal{}, fail(reason)
	}
	// The principal is the service account's with every role of the account, no scope restriction, no model
	// list and no pinned credential, as for a token; the mapping's ID is where a key's ID would be (D-25).
	return authz.Principal{
		Kind: authz.KindServiceAccount, ID: row.ServiceAccountID, Name: row.ServiceAccountName, KeyID: row.MappingID,
		TenantID: tid, TenantName: row.TenantName, TenantState: tenant.State(row.TenantState),
		Roles: append([]string{}, row.Roles...), Granted: append([]string{}, row.Granted...),
	}, nil
}

// certificateScope finds the one enabled scope that covers the identity: none is scope_unknown, and no
// tenant is known. More than one cannot happen (scopes do not overlap) and is refused the same way.
func (a *Authenticator) certificateScope(ctx context.Context, kind, identity string) (scopeEntry, error) {
	key := kind + "\x00" + identity
	if reason, _, ok := a.certScopes.negative(key); ok {
		return scopeEntry{}, &Failure{Reason: reason}
	}
	if e, ok := a.certScopes.get(key); ok {
		return e, nil
	}
	start := a.now()
	var rows []queries.CertificateScopeLookupRow
	err := a.db.Unscoped(ctx, func(ctx context.Context, tx store.Tx) error {
		var err error
		rows, err = queries.New(tx).CertificateScopeLookup(ctx, queries.CertificateScopeLookupParams{Kind: kind, Identity: identity})
		return err
	})
	switch {
	case err != nil:
		return scopeEntry{}, unavailable(err)
	case len(rows) != 1:
		a.certScopes.putNegativeAt(key, ReasonScopeUnknown, "", start)
		return scopeEntry{}, &Failure{Reason: ReasonScopeUnknown}
	}
	e := scopeEntry{scopeID: rows[0].ScopeID, tenantID: rows[0].TenantID}
	// A scope is dropped by the notification of the issuers, whatever its tenant.
	a.certScopes.putAt(key, "", true, e, start)
	return e, nil
}
