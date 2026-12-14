package authn

import (
	"context"
	"errors"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// legacyPrincipal is the token path of v0.4 for a platform issuer that lists tenants and could not be converted
// into an issuer of an organization (section 5.9): the tenant is chosen by the claim, through the issuer's list,
// then the mapping and the service account are read in the tenant's session. It runs for those issuers only and
// counts each token it serves (M81).
func (a *Authenticator) legacyPrincipal(ctx context.Context, r registration, v verified) (authz.Principal, error) {
	fail := func(reason string, tid tenant.ID) error {
		return &Failure{Reason: reason, IssuerID: r.ID, IssuerScope: r.Scope, TenantID: tid, Subject: v.Subject}
	}
	key := r.ID + "\x00" + v.TenantClaimValue + "\x00" + v.Subject
	if reason, detail, ok := a.principals.negative(key); ok {
		tid, _ := tenant.ParseID(detail)
		return authz.Principal{}, fail(reason, tid)
	}
	var row queries.GetTokenPrincipalRow
	if e, ok := a.principals.get(key); ok {
		row = e.row
	} else {
		start := a.now() // the lifetime of what is cached counts from here, before the reads
		var text string
		err := a.db.Unscoped(ctx, func(ctx context.Context, tx store.Tx) error {
			var err error
			text, err = queries.New(tx).LookupPlatformIssuerTenant(ctx, queries.LookupPlatformIssuerTenantParams{IssuerID: r.ID, ClaimValue: v.TenantClaimValue})
			return err
		})
		if err != nil {
			return authz.Principal{}, unavailable(err)
		}
		tid, perr := tenant.ParseID(text)
		if text == "" || perr != nil {
			a.principals.putNegativeAt(key, ReasonTenantNotListed, "", start)
			return authz.Principal{}, fail(ReasonTenantNotListed, tenant.ID{})
		}
		if err := a.allows(tid); err != nil {
			return authz.Principal{}, err
		}
		err = a.db.WithTenant(ctx, tid, func(ctx context.Context, tx store.Tx) error {
			var err error
			row, err = queries.New(tx).GetTokenPrincipal(ctx, queries.GetTokenPrincipalParams{
				Subject: v.Subject, Scope: r.Scope, IssuerID: r.ID, ClaimValue: v.TenantClaimValue})
			return err
		})
		switch {
		case errors.Is(err, store.ErrNoRows):
			a.principals.putNegativeAt(key, ReasonSubjectNotMapped, tid.String(), start)
			return authz.Principal{}, fail(ReasonSubjectNotMapped, tid)
		case err != nil:
			return authz.Principal{}, unavailable(err)
		}
		a.principals.putAt(key, row.TenantID, principalEntry{row: row}, start)
	}
	a.legacyTokens.Add(1)
	if a.onLegacy != nil {
		a.onLegacy()
	}
	return a.tenantPrincipal(r, v, row, fail)
}
