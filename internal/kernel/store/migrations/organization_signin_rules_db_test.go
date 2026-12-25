package migrations_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/test/dbtest"
)

// TestOrganizationSigninRules covers, on the schema of the tree, what the sign-in functions of migration 0027 refuse and keep:
// the adoption of federated users (T-1623), the user of a sign-in (T-1621), the identities (T-1620), the count of a cell
// outside its organization (T-1587), the erasure (T-1622) and the statements of v0.4.1 (T-1584).
func TestOrganizationSigninRules(t *testing.T) {
	d := dbtest.New(t)
	d.MigrateTo(t, 44) // the last schema that still has identity_legacy, which the adoption rules below read
	super := d.Super(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	scalar := func(q string, args ...any) string {
		t.Helper()
		var s string
		if err := super.QueryRow(ctx, q, args...).Scan(&s); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
		return s
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := super.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	as := func(role, scope, org, q string, args ...any) (string, error) {
		var s string
		err := pgx.BeginFunc(ctx, super, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SET LOCAL ROLE `+role); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.scope', $1, true), pg_catalog.set_config('app.organization_id', $2, true)`, scope, org); err != nil {
				return err
			}
			return tx.QueryRow(ctx, q, args...).Scan(&s)
		})
		return s, err
	}

	const issuer = "https://signin.rules.example"
	a, b := dbtest.NewOrganization(t, d), dbtest.NewOrganization(t, d)
	ta, tb := d.SeedOrganizationTenant(t, a, "rules-a"), d.SeedOrganizationTenant(t, b, "rules-b")
	d.ActivateKEK(t, d.KEKVersion(t))
	d.SeedOrganizationKEK(t, a)
	d.SeedOrganizationKEK(t, b)
	d.CompleteUpgrade(t)
	provider := func(org string) {
		exec(`INSERT INTO pandokos.organization_signin_provider (organization_id, issuer, client_id, client_secret, client_secret_key_version, auto_provision)
			VALUES ($1::uuid, $2, 'client', decode(repeat('ab', 40), 'hex'), 1, true)`, org, issuer)
	}
	provider(a.String())
	federated := func(subject, iss string, tenants ...string) string {
		u := scalar(`INSERT INTO pandokos.app_user (sign_in, display_name) VALUES ('oidc', $1) RETURNING id::text`, subject)
		exec(`INSERT INTO pandokos.user_identity (user_id, issuer, subject) VALUES ($1::uuid, $2, $3)`, u, iss, subject)
		for _, tn := range tenants {
			exec(`INSERT INTO pandokos.membership (tenant_id, user_id) VALUES ($1::uuid, $2::uuid)`, tn, u)
		}
		return u
	}
	legacy := func() string {
		s, err := as("pandokos_admin", "platform", "", `SELECT coalesce((SELECT tenants::text FROM pandokos.identity_legacy() WHERE kind = 'federated_users'), '0')`)
		if err != nil {
			t.Fatalf("identity_legacy: %v", err)
		}
		return s
	}

	t.Run("the adoption takes only the users that are the organization's own (T-1623)", func(t *testing.T) {
		own := federated("own", issuer, ta.String())
		two := federated("two-organizations", issuer, ta.String(), tb.String())
		admin := federated("platform-role", issuer, ta.String())
		exec(`INSERT INTO pandokos.platform_role_assignment (user_id, role) VALUES ($1::uuid, 'platform-admin')`, admin)
		other := federated("other-issuer", "https://other.rules.example", ta.String())
		federated("no-membership", issuer)
		if got := legacy(); got != "4" {
			t.Fatalf("%s legacy federated users before, want 4", got)
		}
		adopt := func(role, scope, org string) (string, error) {
			return as(role, scope, org, `SELECT pandokos.organization_signin_adopt_users($1::uuid)::text`, a.String())
		}
		if _, err := adopt("pandokos_admin", "organization", b.String()); err == nil {
			t.Error("the session of another organization adopted for A")
		}
		if _, err := adopt("pandokos_admin", "tenant", ""); err == nil {
			t.Error("a session without organization scope adopted")
		}
		if got, err := adopt("pandokos_admin", "organization", a.String()); err != nil || got != "1" {
			t.Fatalf("adopted %q (%v), want 1", got, err)
		}
		for name, u := range map[string]string{"two organizations": two, "platform role": admin, "other issuer": other} {
			if got := scalar(`SELECT count(*)::text FROM pandokos.organization_user WHERE user_id = $1::uuid`, u); got != "0" {
				t.Errorf("the user with %s was adopted", name)
			}
		}
		if got := scalar(`SELECT count(*)::text FROM pandokos.organization_user WHERE user_id = $1::uuid AND organization_id = $2::uuid`, own, a.String()); got != "1" {
			t.Errorf("the user of the organization was not adopted")
		}
		if got := legacy(); got != "3" {
			t.Errorf("%s legacy federated users after the adoption, want 3", got)
		}
	})

	signin := func(role, scope, org, subject string, provision, reconcile bool, roles string) (string, error) {
		return as(role, scope, org, `SELECT o_state || ':' || o_created::text FROM pandokos.organization_signin_user($1, $2, 'Renamed', NULL, `+roles+`, $3, $4)`, issuer, subject, provision, reconcile)
	}

	t.Run("the user of a sign-in (T-1621)", func(t *testing.T) {
		got, err := signin("pandokos_admin", "organization", a.String(), "disabled-one", true, false, `ARRAY['organization-auditor']`)
		if err != nil || got != "active:true" {
			t.Fatalf("provision: %q %v", got, err)
		}
		exec(`UPDATE pandokos.app_user SET state = 'disabled', display_name = 'Original' WHERE id = (SELECT user_id FROM pandokos.organization_user_identity WHERE subject = 'disabled-one')`)
		got, err = signin("pandokos_admin", "organization", a.String(), "disabled-one", false, false, `ARRAY['organization-admin']`)
		if err != nil || got != "disabled:false" {
			t.Errorf("a disabled user: %q %v, want it returned as disabled", got, err)
		}
		got, err = signin("pandokos_admin", "organization", a.String(), "disabled-one", false, true, `ARRAY['organization-admin']`)
		if err != nil || got != "disabled:false" {
			t.Errorf("a disabled user with reconcile: %q %v", got, err)
		}
		if got := scalar(`SELECT u.display_name || ':' || ou.roles::text FROM pandokos.organization_user_identity i JOIN pandokos.app_user u ON u.id = i.user_id
			JOIN pandokos.organization_user ou ON ou.user_id = i.user_id WHERE i.subject = 'disabled-one'`); got != "Original:{organization-auditor}" {
			t.Errorf("a disabled user was changed: %q", got)
		}
		if _, err := signin("pandokos_admin", "platform", "", "disabled-one", false, false, `NULL`); err == nil {
			t.Error("the platform scope signed a user in")
		}
		if _, err := signin("pandokos_worker", "organization", a.String(), "disabled-one", false, false, `NULL`); err == nil {
			t.Error("the worker role signed a user in")
		}
		if got := scalar(`SELECT has_function_privilege('pandokos_worker', 'pandokos.organization_signin_user(text, text, text, text, text[], boolean, boolean)', 'EXECUTE')::text`); got != "false" {
			t.Errorf("the worker role may execute organization_signin_user")
		}
		exec(`UPDATE pandokos.organization SET state = 'suspended' WHERE id = $1::uuid`, a.String())
		if _, err := signin("pandokos_admin", "organization", a.String(), "disabled-one", false, false, `NULL`); err == nil {
			t.Error("a user signed in to an organization that is not active")
		}
		exec(`UPDATE pandokos.organization SET state = 'active' WHERE id = $1::uuid`, a.String())
	})

	t.Run("two sign-ins of a new subject make one user (concurrent first sign-in)", func(t *testing.T) {
		const subject = "concurrent"
		tx1, err := super.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx1.Rollback(ctx) //nolint:errcheck
		call := func(tx pgx.Tx) (string, error) {
			if _, err := tx.Exec(ctx, `SET LOCAL ROLE pandokos_admin`); err != nil {
				return "", err
			}
			if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.scope', 'organization', true), pg_catalog.set_config('app.organization_id', $1, true)`, a.String()); err != nil {
				return "", err
			}
			var s string
			err := tx.QueryRow(ctx, `SELECT o_created::text FROM pandokos.organization_signin_user($1, $2, NULL, NULL, '{}', true, false)`, issuer, subject).Scan(&s)
			return s, err
		}
		if got, err := call(tx1); err != nil || got != "true" {
			t.Fatalf("the first sign-in: %q %v", got, err)
		}
		second := d.Super(t) // a connection of its own: a pgx connection is not for two goroutines
		var wg sync.WaitGroup
		var got2 string
		var err2 error
		wg.Add(1)
		go func() {
			defer wg.Done()
			err2 = pgx.BeginFunc(ctx, second, func(tx pgx.Tx) error {
				var err error
				got2, err = call(tx)
				return err
			})
		}()
		time.Sleep(500 * time.Millisecond)
		if err := tx1.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		wg.Wait()
		if err2 != nil || got2 != "false" {
			t.Errorf("the second sign-in: %q %v, want the user of the first", got2, err2)
		}
		if got := scalar(`SELECT count(*)::text FROM pandokos.organization_user_identity WHERE subject = $1`, subject); got != "1" {
			t.Errorf("%s identities, want 1", got)
		}
	})

	t.Run("the identities of an organization (T-1620)", func(t *testing.T) {
		newUser := func(org string) string {
			u := scalar(`INSERT INTO pandokos.app_user (sign_in) VALUES ('oidc') RETURNING id::text`)
			exec(`INSERT INTO pandokos.organization_user (organization_id, user_id) VALUES ($1::uuid, $2::uuid)`, org, u)
			return u
		}
		identify := func(org, user, subject string) error {
			_, err := super.Exec(ctx, `INSERT INTO pandokos.organization_user_identity (organization_id, user_id, issuer, subject) VALUES ($1::uuid, $2::uuid, $3, $4)`, org, user, issuer, subject)
			return err
		}
		ua, ub, ua2 := newUser(a.String()), newUser(b.String()), newUser(a.String())
		if err := identify(a.String(), ua, "same-subject"); err != nil {
			t.Fatal(err)
		}
		if err := identify(b.String(), ub, "same-subject"); err != nil {
			t.Errorf("the same issuer and subject in another organization: %v", err)
		}
		if err := identify(a.String(), ua2, "same-subject"); err == nil {
			t.Error("the same issuer and subject twice in one organization")
		}
		if _, err := super.Exec(ctx, `DELETE FROM pandokos.organization_user WHERE user_id = $1::uuid`, ua); err != nil {
			t.Fatal(err)
		}
		if got := scalar(`SELECT count(*)::text FROM pandokos.organization_user_identity WHERE user_id = $1::uuid`, ua); got != "0" {
			t.Errorf("the identity stays when its organization user goes")
		}
	})

	t.Run("a cell counts what is outside its organization in any state (T-1587)", func(t *testing.T) {
		count := func() string {
			s, err := as("pandokos_gateway", "", "", `SELECT pandokos.cell_outside_organization($1::uuid)::text`, a.String())
			if err != nil {
				t.Fatal(err)
			}
			return s
		}
		before := count()
		d.SuperExecReplica(t, "the tenant is deleted", `UPDATE pandokos.tenant SET state = 'deleted' WHERE id = $1::uuid`, tb.String())
		d.SuperExecReplica(t, "the organization is deleted", `UPDATE pandokos.organization SET state = 'deleted' WHERE id = $1::uuid`, b.String())
		if after := count(); after != before || before == "0" {
			t.Errorf("outside the organization: %s before, %s after deleting another organization and its tenant", before, after)
		}
	})

	t.Run("the erasure removes the identity and leaves the organization user (T-1622)", func(t *testing.T) {
		c := dbtest.NewOrganization(t, d)
		d.SeedOrganizationKEK(t, c)
		provider(c.String())
		if got, err := as("pandokos_admin", "organization", c.String(), `SELECT o_user_id::text FROM pandokos.organization_signin_user($1, 'erased', NULL, NULL, '{}', true, false)`, issuer); err != nil || got == "" {
			t.Fatalf("provision: %q %v", got, err)
		}
		exec(`UPDATE pandokos.organization SET state = 'deleting' WHERE id = $1::uuid`, c.String())
		if got, err := as("pandokos_worker", "platform", "", `SELECT pandokos.organization_erase($1::uuid)`, c.String()); err != nil || got != "erased" {
			t.Fatalf("the erasure: %q %v", got, err)
		}
		if got := scalar(`SELECT (SELECT count(*) FROM pandokos.organization_user_identity WHERE organization_id = $1::uuid)::text || ':' ||
			(SELECT count(*) FROM pandokos.organization_user WHERE organization_id = $1::uuid)::text`, c.String()); got != "0:1" {
			t.Errorf("identities and organization users after the erasure: %s, want 0:1", got)
		}
	})

	t.Run("the user and sign-in statements of v0.4.1 still run on this schema (T-1584)", func(t *testing.T) {
		state := scalar(`SELECT encode(decode(repeat('7a', 32), 'hex'), 'hex')`)
		if _, err := as("pandokos_admin", "platform", "", `WITH i AS (INSERT INTO pandokos.oidc_login (state_hash, expires_at) VALUES (decode($1, 'hex'), now() + interval '5 minutes') RETURNING 1) SELECT count(*)::text FROM i`, state); err != nil {
			t.Errorf("the insert of a sign-in transaction: %v", err)
		}
		if got, err := as("pandokos_admin", "platform", "", `WITH t AS (DELETE FROM pandokos.oidc_login WHERE state_hash = decode($1, 'hex') AND expires_at > now() RETURNING 1) SELECT count(*)::text FROM t`, state); err != nil || got != "1" {
			t.Errorf("the take of a sign-in transaction: %q %v, want 1", got, err)
		}
		if got, err := as("pandokos_admin", "platform", "", `WITH u AS (INSERT INTO pandokos.app_user (sign_in, tenant_id, display_name, email) VALUES ('oidc', NULL, 'Old', 'old@rules.example') RETURNING id) SELECT count(*)::text FROM u`); err != nil || got != "1" {
			t.Errorf("the creation of a user: %q %v", got, err)
		}
	})
}
