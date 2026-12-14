package dbtest

import (
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/secret"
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

// SeedLegacyPlatformIssuerAt writes a platform_issuer of v0.4 for an issuer that a test serves (its URL and audience
// are given), with the tenant claim and without tenants, through Super. SeedLegacyPlatformTenant lists one.
func (d *Database) SeedLegacyPlatformIssuerAt(tb testing.TB, name, issuer, audience, tenantClaim string) string {
	tb.Helper()
	return d.seedScalar(tb, "seed legacy platform issuer", `INSERT INTO pandokos.platform_issuer (name, issuer, audience, tenant_claim)
		VALUES ($1, $2, $3, $4) RETURNING id::text`, name, issuer, audience, tenantClaim)
}

// SeedLegacyPlatformTenant lists the tenant under the claim value for the platform issuer, as v0.4 does.
func (d *Database) SeedLegacyPlatformTenant(tb testing.TB, issuerID string, tid tenant.ID, claimValue string) {
	tb.Helper()
	d.seedExec(tb, "seed legacy platform issuer tenant", `INSERT INTO pandokos.platform_issuer_tenant (issuer_id, tenant_id, claim_value)
		VALUES ($1::uuid, $2::uuid, $3)`, issuerID, tid.String(), claimValue)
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

// LegacyWorld is the identity data that a v0.4 instance leaves, seeded through Super as v0.4 writes it (the same
// rows exist at schema 21 and at 22): two organizations and their tenants, a trusted issuer, four platform issuers
// of each of the shapes the conversion tells apart, and platform-managed users of each kind.
type LegacyWorld struct {
	OrgA, OrgB     organization.ID
	A1, A2, B1     tenant.ID
	SA             map[tenant.ID]string // a service account in each tenant
	TenantIssuer   LegacyIssuer         // of A1, with the mapping "tenant-subject"
	OneTenant      LegacyIssuer         // lists A1 only, mapping "one-subject": converts
	TwoOrgs        LegacyIssuer         // lists A1 and B1: several organizations
	SameIdentity   LegacyIssuer         // lists A1 and A2, the subject "shared" mapped in both: identity in several tenants
	WithPlatformID LegacyIssuer         // lists A1, and the test adds a platform mapping: has_platform_mappings
	Split          Person               // member of A1 and A2: one user in OrgA
	SplitTwo       Person               // member of A1 and B1: one user in each organization
	Operator       Person               // holds a platform role and is a member of A1: stays
	Federated      Person               // member of A1 through the platform provider: stays, counted
	TenantManaged  Person               // managed by A1: stays
}

// SeedLegacyWorld writes the LegacyWorld.
func (d *Database) SeedLegacyWorld(tb testing.TB) LegacyWorld {
	tb.Helper()
	w := LegacyWorld{OrgA: NewOrganization(tb, d), OrgB: NewOrganization(tb, d), SA: map[tenant.ID]string{}}
	w.A1, w.A2 = d.SeedOrganizationTenant(tb, w.OrgA, "legacy-a1"), d.SeedOrganizationTenant(tb, w.OrgA, "legacy-a2")
	w.B1 = d.SeedOrganizationTenant(tb, w.OrgB, "legacy-b1")
	for _, t := range []tenant.ID{w.A1, w.A2, w.B1} {
		w.SA[t] = d.SeedServiceAccount(tb, t, "workload")
	}
	w.TenantIssuer = d.SeedLegacyIssuer(tb, LegacyTenantIssuer, w.A1)
	d.SeedLegacyMapping(tb, w.TenantIssuer, w.A1, w.SA[w.A1], "tenant-subject")
	w.OneTenant = d.SeedLegacyIssuer(tb, LegacyPlatformIssuer, w.A1)
	d.SeedLegacyMapping(tb, w.OneTenant, w.A1, w.SA[w.A1], "one-subject")
	w.TwoOrgs = d.SeedLegacyIssuer(tb, LegacyPlatformIssuer, w.A1, w.B1)
	d.SeedLegacyMapping(tb, w.TwoOrgs, w.A1, w.SA[w.A1], "two-orgs-a")
	d.SeedLegacyMapping(tb, w.TwoOrgs, w.B1, w.SA[w.B1], "two-orgs-b")
	w.SameIdentity = d.SeedLegacyIssuer(tb, LegacyPlatformIssuer, w.A1, w.A2)
	d.SeedLegacyMapping(tb, w.SameIdentity, w.A1, w.SA[w.A1], "shared")
	d.SeedLegacyMapping(tb, w.SameIdentity, w.A2, w.SA[w.A2], "shared")
	w.WithPlatformID = d.SeedLegacyIssuer(tb, LegacyPlatformIssuer, w.A1)

	w.Split = d.seedLegacyUser(tb, "split-one", nil, map[tenant.ID]string{w.A1: "tenant-admin", w.A2: "inference"})
	w.SplitTwo = d.seedLegacyUser(tb, "split-two", nil, map[tenant.ID]string{w.A1: "tenant-admin", w.B1: "tenant-admin"})
	w.Operator = d.seedLegacyUser(tb, "operator", nil, map[tenant.ID]string{w.A1: "tenant-admin"})
	d.seedExec(tb, "platform role", `INSERT INTO pandokos.platform_role_assignment (user_id, role) VALUES ($1::uuid, 'platform-admin')`, w.Operator.ID)
	w.Federated = d.seedLegacyUser(tb, "", func() *string { s := "oidc"; return &s }(), map[tenant.ID]string{w.A1: "tenant-admin"})
	w.TenantManaged = d.seedLegacyUser(tb, "tenant-managed", func() *string { s := w.A1.String(); return &s }(), map[tenant.ID]string{w.A1: "tenant-admin"})
	return w
}

// seedLegacyUser inserts a user and its memberships. kind nil: a platform-managed local user; "oidc": a federated
// one; another value: a local user that the tenant of that ID manages.
func (d *Database) seedLegacyUser(tb testing.TB, username string, kind *string, memberships map[tenant.ID]string) Person {
	tb.Helper()
	p := Person{Username: username}
	switch {
	case kind != nil && *kind == "oidc":
		p.ID = d.seedScalar(tb, "seed federated user", `INSERT INTO pandokos.app_user (sign_in) VALUES ('oidc') RETURNING id::text`)
		d.seedExec(tb, "seed identity", `INSERT INTO pandokos.user_identity (user_id, issuer, subject) VALUES ($1::uuid, 'https://platform-idp.example', $2)`, p.ID, "fed-"+seedSuffix(tb))
	default:
		var managing *string
		if kind != nil {
			managing = kind
		}
		p.ID = d.seedScalar(tb, "seed user", `INSERT INTO pandokos.app_user (sign_in, tenant_id) VALUES ('local', $1::uuid) RETURNING id::text`, managing)
		d.seedExec(tb, "seed local account", `INSERT INTO pandokos.local_account (user_id, username, password_hash, must_change)
			VALUES ($1::uuid, $2, '$argon2id$v=19$m=19456,t=2,p=1$' || repeat('A', 22) || '$' || repeat('A', 43), false)`, p.ID, username)
	}
	for tid, role := range memberships {
		d.seedExec(tb, "seed membership", `INSERT INTO pandokos.membership (tenant_id, user_id) VALUES ($1::uuid, $2::uuid)`, tid.String(), p.ID)
		d.seedExec(tb, "seed membership role", `INSERT INTO pandokos.membership_role (tenant_id, user_id, role) VALUES ($1::uuid, $2::uuid, $3)`, tid.String(), p.ID, role)
	}
	return p
}
