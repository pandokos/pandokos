package migrations_test

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
)

// The rows that a v0.4 instance writes for issuers, mappings and platform users, for the tests of the migrations
// that find them. They are written as the owner of the database, so that the triggers fire.

func insertReturning(tb testing.TB, d *dbtest.Database, sql string, args ...any) string {
	tb.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var id string
	var err error
	d.WithSuper(tb, func(_ context.Context, c *dbtest.SuperConn) { err = c.QueryRow(ctx, sql, args...).Scan(&id) })
	if err != nil {
		tb.Fatalf("seed: %v\n%s", err, sql)
	}
	return id
}

func execSeed(tb testing.TB, d *dbtest.Database, sql string, args ...any) {
	tb.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var err error
	d.WithSuper(tb, func(_ context.Context, c *dbtest.SuperConn) { _, err = c.Exec(ctx, sql, args...) })
	if err != nil {
		tb.Fatalf("seed: %v\n%s", err, sql)
	}
}

// legacySeeds numbers the names; parallel subtests take them at once.
var legacySeeds atomic.Int64

func legacyName(tb testing.TB) string {
	tb.Helper()
	return fmt.Sprintf("legacy-%d", legacySeeds.Add(1))
}

// seedTrustedIssuer writes an issuer of one tenant and returns its ID.
func seedTrustedIssuer(tb testing.TB, d *dbtest.Database, id tenant.ID, name string) string {
	tb.Helper()
	return insertReturning(tb, d, `INSERT INTO pandokos.trusted_issuer (tenant_id, name, issuer, audience)
		VALUES ($1::uuid, $2::text, 'https://' || $3::text || '.example.test', $3::text) RETURNING id::text`, id.String(), name, legacyName(tb))
}

// seedListingIssuer writes a platform issuer with the tenant claim that lists the tenants and returns its ID.
func seedListingIssuer(tb testing.TB, d *dbtest.Database, name string, tenants ...tenant.ID) string {
	tb.Helper()
	pid := insertReturning(tb, d, `INSERT INTO pandokos.platform_issuer (name, issuer, audience, tenant_claim)
		VALUES ($1::text, 'https://' || $2::text || '.example.test', $2::text, 'org') RETURNING id::text`, name, legacyName(tb))
	for _, t := range tenants {
		execSeed(tb, d, `INSERT INTO pandokos.platform_issuer_tenant (issuer_id, tenant_id, claim_value)
			VALUES ($1::uuid, $2::uuid, $2::text)`, pid, t.String())
	}
	return pid
}

// seedSubjectMapping writes a mapping of a subject of an issuer of the tenant (or, when platform is true, of a
// platform issuer) onto the service account and returns its ID.
func seedSubjectMapping(tb testing.TB, d *dbtest.Database, id tenant.ID, issuerID string, platform bool, serviceAccountID, subject string) string {
	tb.Helper()
	col := "trusted_issuer_id"
	if platform {
		col = "platform_issuer_id"
	}
	return insertReturning(tb, d, `INSERT INTO pandokos.subject_mapping (tenant_id, `+col+`, subject, service_account_id)
		VALUES ($1::uuid, $2::uuid, $3, $4::uuid) RETURNING id::text`, id.String(), issuerID, subject, serviceAccountID)
}

// legacyWorld is the identity data that a v0.4 instance leaves: two organizations and their tenants, a trusted
// issuer, four platform issuers of the shapes the conversion tells apart, and platform-managed users of each kind.
type legacyWorld struct {
	orgA         organization.ID
	a1           tenant.ID
	tenantIssuer string // of a1, with the mapping "tenant-subject"
}

func seedLegacyWorld(tb testing.TB, d *dbtest.Database) legacyWorld {
	tb.Helper()
	orgA, orgB := dbtest.NewOrganization(tb, d), dbtest.NewOrganization(tb, d)
	a1, a2 := d.SeedOrganizationTenant(tb, orgA, "legacy-a1"), d.SeedOrganizationTenant(tb, orgA, "legacy-a2")
	b1 := d.SeedOrganizationTenant(tb, orgB, "legacy-b1")
	sa := map[tenant.ID]string{}
	for _, t := range []tenant.ID{a1, a2, b1} {
		sa[t] = d.SeedServiceAccount(tb, t, "workload")
	}
	w := legacyWorld{orgA: orgA, a1: a1, tenantIssuer: seedTrustedIssuer(tb, d, a1, "legacy-tenant")}
	seedSubjectMapping(tb, d, a1, w.tenantIssuer, false, sa[a1], "tenant-subject")
	listing := func(subjects map[tenant.ID]string, tenants ...tenant.ID) {
		pid := seedListingIssuer(tb, d, legacyName(tb), tenants...)
		for _, t := range tenants {
			if s, ok := subjects[t]; ok {
				seedSubjectMapping(tb, d, t, pid, true, sa[t], s)
			}
		}
	}
	listing(map[tenant.ID]string{a1: "one-subject"}, a1)
	listing(map[tenant.ID]string{a1: "two-orgs-a", b1: "two-orgs-b"}, a1, b1)
	listing(map[tenant.ID]string{a1: "shared", a2: "shared"}, a1, a2)
	listing(nil, a1)

	user := func(username, kind string, managing *string, memberships map[tenant.ID]string) string {
		var id string
		if kind == "oidc" {
			id = insertReturning(tb, d, `INSERT INTO pandokos.app_user (sign_in) VALUES ('oidc') RETURNING id::text`)
			execSeed(tb, d, `INSERT INTO pandokos.user_identity (user_id, issuer, subject) VALUES ($1::uuid, 'https://platform-idp.example', $2)`, id, legacyName(tb))
		} else {
			id = insertReturning(tb, d, `INSERT INTO pandokos.app_user (sign_in, tenant_id) VALUES ('local', $1::uuid) RETURNING id::text`, managing)
			execSeed(tb, d, `INSERT INTO pandokos.local_account (user_id, username, password_hash, must_change)
				VALUES ($1::uuid, $2, '$argon2id$v=19$m=19456,t=2,p=1$' || repeat('A', 22) || '$' || repeat('A', 43), false)`, id, username)
		}
		for t, role := range memberships {
			execSeed(tb, d, `INSERT INTO pandokos.membership (tenant_id, user_id) VALUES ($1::uuid, $2::uuid)`, t.String(), id)
			execSeed(tb, d, `INSERT INTO pandokos.membership_role (tenant_id, user_id, role) VALUES ($1::uuid, $2::uuid, $3)`, t.String(), id, role)
		}
		return id
	}
	managedBy := a1.String()
	user("split-one", "local", nil, map[tenant.ID]string{a1: "tenant-admin", a2: "inference"})
	user("split-two", "local", nil, map[tenant.ID]string{a1: "tenant-admin", b1: "tenant-admin"})
	operator := user("operator", "local", nil, map[tenant.ID]string{a1: "tenant-admin"})
	execSeed(tb, d, `INSERT INTO pandokos.platform_role_assignment (user_id, role) VALUES ($1::uuid, 'platform-admin')`, operator)
	user("", "oidc", nil, map[tenant.ID]string{a1: "tenant-admin"})
	user("tenant-managed", "local", &managedBy, map[tenant.ID]string{a1: "tenant-admin"})
	return w
}
