package store_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
)

// TestMembershipGuard is T-1485: a user of an organization is a member of tenants of its organization only: a tenant
// of another organization is refused, its own accepted.
func TestMembershipGuard(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	orgA, orgB := dbtest.NewOrganization(t, d), dbtest.NewOrganization(t, d)
	own, other := d.SeedOrganizationTenant(t, orgA, "guard-own"), d.SeedOrganizationTenant(t, orgB, "guard-other")
	u := d.SeedOrganizationUser(t, orgA, "guarded")
	super := d.Super(t)
	if _, err := super.Exec(ctx(t), `INSERT INTO pandokos.membership (tenant_id, user_id) VALUES ($1::uuid, $2::uuid)`, other.String(), u.ID); err == nil {
		t.Error("a user of organization A became a member of a tenant of B")
	} else if kind, _, _ := store.ConstraintViolation(err); kind == "" && store.SQLState(err) != "23514" {
		t.Errorf("the refusal: %v, want a check violation", err)
	}
	if _, err := super.Exec(ctx(t), `INSERT INTO pandokos.membership (tenant_id, user_id) VALUES ($1::uuid, $2::uuid)`, own.String(), u.ID); err != nil {
		t.Errorf("a membership in its own organization: %v", err)
	}
	// A user of the platform is of no organization and of no tenant, so it is a member of none.
	p := d.PlatformUser(t, "unrestricted", nil)
	_, err := super.Exec(ctx(t), `INSERT INTO pandokos.membership (tenant_id, user_id) VALUES ($1::uuid, $2::uuid)`, other.String(), p.ID)
	if _, constraint, _ := store.ConstraintViolation(err); store.SQLState(err) != "23514" && constraint != "membership_user_of_the_organization" {
		t.Errorf("a platform user in a tenant: %v, want a check violation", err)
	}
}

// TestIdentityErasure is T-1486: the erasure of a tenant removes its identity_mapping rows and leaves no residue,
// and organization_erase removes the mappings, issuers, keys, accounts and local accounts of the organization and
// leaves its users disabled and emptied.
func TestIdentityErasure(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	org := dbtest.NewOrganization(t, d)
	gone, kept := d.SeedOrganizationTenant(t, org, "erase-gone"), d.SeedOrganizationTenant(t, org, "erase-kept")
	iss := d.SeedOrganizationIssuer(t, org)
	d.SeedTenantIdentityMapping(t, org, iss.ID, gone, d.SeedServiceAccount(t, gone, "a"), "gone-subject")
	d.SeedTenantIdentityMapping(t, org, iss.ID, kept, d.SeedServiceAccount(t, kept, "b"), "kept-subject")
	account := d.SeedOrganizationServiceAccount(t, org, "operator")
	d.SeedOrganizationIdentityMapping(t, org, iss.ID, account, "operator-subject")
	d.CompleteDeletion(t, gone)
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.identity_mapping WHERE tenant_id = $1::uuid`, gone.String()); n != 0 {
		t.Errorf("%d mappings of the erased tenant are left", n)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.identity_mapping WHERE organization_id = $1::uuid`, org.String()); n != 2 {
		t.Errorf("%d mappings of the organization, want the kept tenant's and the organization's own", n)
	}

	d.CompleteDeletion(t, kept)
	u := d.SeedOrganizationUser(t, org, "leaving")
	d.SeedOrganizationKey(t, org)
	if _, err := d.Super(t).Exec(ctx(t), `UPDATE pandokos.app_user SET display_name = 'Leaving Person', email = 'leaving@example.test' WHERE id = $1::uuid`, u.ID); err != nil {
		t.Fatal(err)
	}
	d.EraseOrganization(t, org)
	for what, q := range map[string]string{
		"mappings":       `SELECT count(*)::int FROM pandokos.identity_mapping WHERE organization_id = $1::uuid`,
		"issuers":        `SELECT count(*)::int FROM pandokos.organization_issuer WHERE organization_id = $1::uuid`,
		"keys":           `SELECT count(*)::int FROM pandokos.organization_key WHERE organization_id = $1::uuid`,
		"accounts":       `SELECT count(*)::int FROM pandokos.organization_service_account WHERE organization_id = $1::uuid`,
		"local accounts": `SELECT count(*)::int FROM pandokos.organization_local_account WHERE organization_id = $1::uuid`,
		"directory rows": `SELECT count(*)::int FROM pandokos.issuer_directory WHERE issuer_id IN (SELECT $1::uuid)`,
	} {
		if n := d.Count(t, q, org.String()); n != 0 {
			t.Errorf("%s of the erased organization: %d left", what, n)
		}
	}
	var state, name, email string
	d.SuperQueryRow(t, `SELECT state FROM pandokos.app_user WHERE id = $1::uuid`, &state, u.ID)
	d.SuperQueryRow(t, `SELECT display_name FROM pandokos.app_user WHERE id = $1::uuid`, &name, u.ID)
	d.SuperQueryRow(t, `SELECT email FROM pandokos.app_user WHERE id = $1::uuid`, &email, u.ID)
	if state != "disabled" || name != "" || email != "" {
		t.Errorf("the user of the erased organization: %q %q %q, want disabled and emptied", state, name, email)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.issuer_directory WHERE issuer = $1`, iss.Issuer); n != 0 {
		t.Errorf("%d directory rows of the issuer of the erased organization", n)
	}
}

// TestSupportOpenAndTokenFailure is T-1487: organization_support_open opens an action in a tenant of the
// organization only, the row names the organization and is read and closed in the tenant's session; and
// record_organization_token_failure writes one row in the log of the issuer's organization and none for an unknown
// issuer.
func TestSupportOpenAndTokenFailure(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	orgA, orgB := e.d.NewOrganization(t), e.d.NewOrganization(t)
	tenantA, tenantB := e.d.SeedOrganizationTenant(t, orgA, "support-a"), e.d.SeedOrganizationTenant(t, orgB, "support-b")
	open := func(tid tenant.ID) (string, error) {
		var id string
		err := e.inOrg(e.admin, orgA, func(c context.Context, _ store.Tx, q *queries.Queries) error {
			var err error
			id, err = q.OpenOrganizationSupportAction(c, queries.OpenOrganizationSupportActionParams{
				TenantID: tid.String(), ActorType: "service_account", ActorID: "0192f0f0-0000-7000-8000-000000000001", ActorName: "operator",
				Reason: "a customer asked", Permissions: []string{"member:read"}, RequestID: "0123456789abcdef0123456789abcdef", ExpiresAt: time.Now().Add(time.Hour),
			})
			return err
		})
		return id, err
	}
	id, err := open(tenantA)
	if err != nil {
		t.Fatalf("open in the organization's own tenant: %v", err)
	}
	if _, err := open(tenantB); err == nil {
		t.Error("an organization opened an action in a tenant of another organization")
	}
	if got := e.d.Count(t, `SELECT count(*)::int FROM pandokos.support_action WHERE organization_id = $1::uuid AND tenant_id = $2::uuid AND id = $3::uuid`, orgA.String(), tenantA.String(), id); got != 1 {
		t.Errorf("the row names the organization: %d rows", got)
	}
	if got := e.d.Count(t, `SELECT count(*)::int FROM pandokos.support_action WHERE tenant_id = $1::uuid`, tenantB.String()); got != 0 {
		t.Errorf("%d rows for the other organization's tenant", got)
	}
	err = e.admin.WithTenant(ctx(t), tenantA, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		a, err := q.GetSupportAction(c, queries.GetSupportActionParams{ID: id, TenantID: tenantA.String()})
		if err != nil {
			return fmt.Errorf("read in the tenant's session: %w", err)
		}
		if a.OrganizationID == nil || *a.OrganizationID != orgA.String() {
			t.Errorf("the tenant reads organization %v", a.OrganizationID)
		}
		n, err := q.CloseSupportAction(c, queries.CloseSupportActionParams{ClosedBy: "tenant", ClosedByID: "0192f0f0-0000-7000-8000-000000000002", ID: id})
		if err != nil || n != 1 {
			return fmt.Errorf("close in the tenant's session: %d %w", n, err)
		}
		return nil
	})
	if err != nil {
		t.Error(err)
	}

	iss := e.d.SeedOrganizationIssuer(t, orgA)
	record := func(issuer, reason string) bool {
		var ok bool
		err := e.admin.Unscoped(ctx(t), func(c context.Context, tx store.Tx) error {
			var err error
			ok, err = queries.New(tx).RecordOrganizationTokenFailure(c, queries.RecordOrganizationTokenFailureParams{
				IssuerID: issuer, Reason: reason, Subject: "someone", Listener: "inference", RequestID: "fedcba9876543210fedcba9876543210"})
			return err
		})
		if err != nil {
			t.Fatalf("RecordOrganizationTokenFailure: %v", err)
		}
		return ok
	}
	if !record(iss.ID, "subject_not_mapped") {
		t.Error("a failure of an organization's issuer was not recorded")
	}
	if record("0192f0f0-0000-7000-8000-0000000000aa", "subject_not_mapped") {
		t.Error("a failure of an unknown issuer was recorded")
	}
	if got := e.d.Count(t, `SELECT count(*)::int FROM pandokos.organization_audit_event WHERE organization_id = $1::uuid AND action = 'auth.failure' AND resource_id = $2`, orgA.String(), iss.ID); got != 1 {
		t.Errorf("%d rows in the organization's log, want 1", got)
	}
	if got := e.d.Count(t, `SELECT count(*)::int FROM pandokos.organization_audit_event WHERE organization_id = $1::uuid AND action = 'auth.failure'`, orgB.String()); got != 0 {
		t.Errorf("%d rows in another organization's log", got)
	}
}
