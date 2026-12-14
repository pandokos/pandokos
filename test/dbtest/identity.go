package dbtest

import (
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// Kinds of legacy issuer that SeedLegacyIssuer writes: the registrations of v0.4 that sprint 13.2 mirrors or keeps.
const (
	LegacyTenantIssuer   = "tenant"   // a trusted_issuer of one tenant
	LegacyPlatformIssuer = "platform" // a platform_issuer that lists the tenants, with the tenant claim
)

// LegacyIssuer is a registration as v0.4 writes it.
type LegacyIssuer struct {
	Kind     string
	ID       string
	Name     string
	Issuer   string
	Audience string
	Tenants  []tenant.ID
}

// SeedLegacyIssuer writes the rows that a v0.4 instance writes for an issuer, through Super (the owner of the
// database, so that the same triggers fire): kind LegacyTenantIssuer writes a trusted_issuer of the one tenant
// given; kind LegacyPlatformIssuer writes a platform_issuer, with the tenant claim "org", and one
// platform_issuer_tenant row for each tenant given. SeedLegacyMapping adds a subject_mapping.
func (d *Database) SeedLegacyIssuer(tb testing.TB, kind string, tenants ...tenant.ID) LegacyIssuer {
	tb.Helper()
	li := LegacyIssuer{Kind: kind, Name: "legacy-" + seedSuffix(tb), Tenants: tenants}
	switch kind {
	case LegacyTenantIssuer:
		if len(tenants) != 1 {
			tb.Fatalf("SeedLegacyIssuer: a tenant issuer belongs to one tenant, %d given", len(tenants))
		}
		li.ID = d.SeedTrustedIssuer(tb, tenants[0], li.Name)
		d.SuperQueryRow(tb, `SELECT issuer FROM pandokos.trusted_issuer WHERE id = $1::uuid`, &li.Issuer, li.ID)
		d.SuperQueryRow(tb, `SELECT audience FROM pandokos.trusted_issuer WHERE id = $1::uuid`, &li.Audience, li.ID)
	case LegacyPlatformIssuer:
		li.ID = d.SeedPlatformIssuer(tb, li.Name, tenants...)
		d.SuperQueryRow(tb, `SELECT issuer FROM pandokos.platform_issuer WHERE id = $1::uuid`, &li.Issuer, li.ID)
		d.SuperQueryRow(tb, `SELECT audience FROM pandokos.platform_issuer WHERE id = $1::uuid`, &li.Audience, li.ID)
	default:
		tb.Fatalf("SeedLegacyIssuer: unknown kind %q", kind)
	}
	return li
}

// SeedLegacyMapping writes a subject_mapping of the legacy issuer for the service account of the tenant (as v0.4
// does) and returns its ID.
func (d *Database) SeedLegacyMapping(tb testing.TB, li LegacyIssuer, tid tenant.ID, serviceAccountID, subject string) string {
	tb.Helper()
	return d.SeedSubjectMapping(tb, tid, li.ID, li.Kind == LegacyPlatformIssuer, serviceAccountID, subject)
}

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
		VALUES ($1::uuid, $2::uuid, $3, $4::uuid, $5::uuid) RETURNING id::text`, org.String(), issuerID, subject, tid.String(), serviceAccountID)
}

// SeedOrganizationIdentityMapping maps the subject of the organization issuer onto a service account of the
// organization itself through Super and returns its ID.
func (d *Database) SeedOrganizationIdentityMapping(tb testing.TB, org organization.ID, issuerID, organizationServiceAccountID, subject string) string {
	tb.Helper()
	return d.seedScalar(tb, "seed organization identity mapping", `INSERT INTO pandokos.identity_mapping (organization_id, issuer_id, subject, organization_service_account_id)
		VALUES ($1::uuid, $2::uuid, $3, $4::uuid) RETURNING id::text`, org.String(), issuerID, subject, organizationServiceAccountID)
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
