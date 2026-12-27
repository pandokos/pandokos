package dbtest

import (
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// SeedOrganizationServiceAccount inserts an active service account of the organization with the roles
// (organization-admin when none) through Super and returns its ID.
func (d *Database) SeedOrganizationServiceAccount(tb testing.TB, org organization.ID, name string, roles ...string) string {
	tb.Helper()
	if len(roles) == 0 {
		roles = []string{"organization-admin"}
	}
	return d.seedScalar(tb, "seed organization service account", `INSERT INTO pandokos.organization_service_account (organization_id, name, roles)
		VALUES ($1::uuid, $2, $3::text[]) RETURNING id::text`, org.String(), name, roles)
}

// OrganizationIssuerSeed is an issuer of an organization written by SeedOrganizationIssuer.
type OrganizationIssuerSeed struct {
	ID       string
	Name     string
	Issuer   string
	Audience string
}

// SeedOrganizationIssuer inserts an enabled issuer of the organization, with an issuer URL and an audience that
// are unique in the process, through Super.
func (d *Database) SeedOrganizationIssuer(tb testing.TB, org organization.ID) OrganizationIssuerSeed {
	tb.Helper()
	s := seedSuffix(tb)
	o := OrganizationIssuerSeed{Name: "org-idp-" + s, Issuer: "https://org-idp-" + s + ".example.test", Audience: "org-aud-" + s}
	o.ID = d.seedScalar(tb, "seed organization issuer", `INSERT INTO pandokos.organization_issuer (organization_id, name, issuer, audience)
		VALUES ($1::uuid, $2, $3, $4) RETURNING id::text`, org.String(), o.Name, o.Issuer, o.Audience)
	return o
}

// SeedTenantIdentityMapping maps the subject of the organization issuer onto the service account of the tenant
// (the tenant's own mapping) through Super and returns its ID.
func (d *Database) SeedTenantIdentityMapping(tb testing.TB, org organization.ID, issuerID string, tid tenant.ID, serviceAccountID, subject string) string {
	tb.Helper()
	return d.seedScalar(tb, "seed tenant identity mapping", `INSERT INTO pandokos.identity_mapping (organization_id, issuer_id, subject, tenant_id, service_account_id)
		SELECT $1::uuid, $2::uuid, $3, $4::uuid, $5::uuid FROM set_config('app.tenant_id', $4::text, true) RETURNING id::text`, org.String(), issuerID, subject, tid.String(), serviceAccountID)
}

// SeedOrganizationIdentityMapping maps the subject of the organization issuer onto a service account of the
// organization itself through Super and returns its ID.
func (d *Database) SeedOrganizationIdentityMapping(tb testing.TB, org organization.ID, issuerID, organizationServiceAccountID, subject string) string {
	tb.Helper()
	return d.seedScalar(tb, "seed organization identity mapping", `INSERT INTO pandokos.identity_mapping (organization_id, issuer_id, subject, organization_service_account_id)
		SELECT $1::uuid, $2::uuid, $3, $4::uuid FROM set_config('app.scope', 'organization', true) s, set_config('app.organization_id', $1::text, true) o
		RETURNING id::text`, org.String(), issuerID, subject, organizationServiceAccountID)
}

// SeedPlatformServiceAccount inserts an active service account of the platform with the roles (platform-admin when
// none) through Super and returns its ID.
func (d *Database) SeedPlatformServiceAccount(tb testing.TB, name string, roles ...string) string {
	tb.Helper()
	if len(roles) == 0 {
		roles = []string{"platform-admin"}
	}
	return d.seedScalar(tb, "seed platform service account", `INSERT INTO pandokos.platform_service_account (name, roles)
		VALUES ($1, $2::text[]) RETURNING id::text`, name, roles)
}

// SeedOrganizationUser inserts an active user of the organization with a local account, holding the roles
// (organization-auditor when none), through Super; the password is made for the call and returned with the user.
func (d *Database) SeedOrganizationUser(tb testing.TB, org organization.ID, username string, roles ...string) Person {
	tb.Helper()
	if len(roles) == 0 {
		roles = []string{"organization-auditor"}
	}
	pw := NewPassword(tb)
	ctx, cancel := ctx30()
	defer cancel()
	phc, err := floor(tb).Hash(ctx, secret.New(pw))
	if err != nil {
		tb.Fatalf("seed organization user: hash: %v", err)
	}
	id := d.seedScalar(tb, "seed organization user", `WITH u AS (INSERT INTO pandokos.app_user (sign_in) VALUES ('local') RETURNING id),
		o AS (INSERT INTO pandokos.organization_user (organization_id, user_id, roles) SELECT $1::uuid, u.id, $3::text[] FROM u RETURNING user_id)
		INSERT INTO pandokos.organization_local_account (organization_id, user_id, username, password_hash, must_change)
		SELECT $1::uuid, o.user_id, $2, $4, false FROM o RETURNING user_id::text`, org.String(), username, roles, phc)
	return Person{ID: id, Username: username, Password: pw}
}
