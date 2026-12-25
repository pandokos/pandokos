package migrations_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

// TestUpgrade0027 is the upgrade test of migration 0027 for the rolling rule: on a database at 26 that holds an
// organization, a tenant of it and a federated user of the platform's provider who is a member of that tenant, the
// migration keeps what exists (a sign-in transaction of the platform has no organization), the provider of an organization is
// written and read in its own session only, a sign-in finds or provisions the user of the organization, the adoption moves
// the federated user into the organization and ends its sessions, a key version that seals a provider is not retired, the
// erasure of the organization removes the provider and the identities, the listing of users says how each signs in, the
// ledger declares compatible-from 20, a second run changes nothing and the lint of rule L-24 accepts the file.
func TestUpgrade0027(t *testing.T) {
	d := dbtest.New(t)
	d.MigrateTo(t, 26)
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

	const issuer = "https://signin.up27.example"
	org := dbtest.NewOrganization(t, d)
	other := dbtest.NewOrganization(t, d)
	tn := d.SeedOrganizationTenant(t, org, "up27-tenant")
	fed := scalar(`INSERT INTO pandokos.app_user (sign_in, display_name, email) VALUES ('oidc', 'Fed', 'fed@up27.example') RETURNING id::text`)
	exec(`INSERT INTO pandokos.user_identity (user_id, issuer, subject) VALUES ($1::uuid, $2, 'fed-subject')`, fed, issuer)
	exec(`INSERT INTO pandokos.membership (tenant_id, user_id) VALUES ($1::uuid, $2::uuid)`, tn.String(), fed)
	exec(`INSERT INTO pandokos.user_session (user_id, token_hash, method, expires_at) SELECT $1::uuid, decode(repeat('00', 32), 'hex'), 'oidc', now() + interval '1 hour'`, fed)
	exec(`INSERT INTO pandokos.oidc_login (state_hash, expires_at) VALUES (decode(repeat('11', 32), 'hex'), now() + interval '5 minutes')`)

	res, err := migrate.Apply(ctx, d.Connect(t, "owner"), embeddedMigrations(t)[:27], "v-test")
	if err != nil || len(res.Applied) != 1 || res.Applied[0].Version != 27 {
		t.Fatalf("the upgrade: %+v %v", res, err)
	}
	// The helpers below open the store of the binary, which asks for the tree's latest schema.
	d.MigrateTo(t, 44) // the last schema that holds the v0.4 rows of this test

	d.ActivateKEK(t, d.KEKVersion(t))
	d.SeedOrganizationKEK(t, org)
	d.SeedOrganizationKEK(t, other)

	t.Run("what existed stays", func(t *testing.T) {
		if got := scalar(`SELECT count(*)::text FROM pandokos.oidc_login WHERE organization_id IS NULL`); got != "1" {
			t.Errorf("%s sign-in transactions without organization, want 1", got)
		}
		if got := scalar(`SELECT count(*)::text FROM pandokos.user_identity WHERE user_id = $1::uuid`, fed); got != "1" {
			t.Errorf("%s identities of the federated user, want 1", got)
		}
	})

	sealed := `decode(repeat('ab', 40), 'hex')`
	provider := func(orgID string) string {
		return `INSERT INTO pandokos.organization_signin_provider (organization_id, issuer, client_id, client_secret, client_secret_key_version)
			VALUES ('` + orgID + `', '` + issuer + `', 'client', ` + sealed + `, 1)`
	}

	t.Run("the provider is the organization's own", func(t *testing.T) {
		exec(provider(org.String()))
		var seen string
		err := pgx.BeginFunc(ctx, super, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SET LOCAL ROLE pandokos_admin`); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.scope', 'organization', true), pg_catalog.set_config('app.organization_id', $1, true)`, other.String()); err != nil {
				return err
			}
			return tx.QueryRow(ctx, `SELECT count(*)::text FROM pandokos.organization_signin_provider`).Scan(&seen)
		})
		if err != nil || seen != "0" {
			t.Errorf("the session of another organization sees %q providers (%v), want none", seen, err)
		}
		if _, err := super.Exec(ctx, strings.Replace(provider(other.String()), "'client', "+sealed, "'client', decode(repeat('ab', 3), 'hex')", 1)); err == nil {
			t.Error("a sealed secret of three bytes was accepted")
		}
		if got := scalar(`SELECT (client_secret_set_at IS NOT NULL AND resealed_at IS NULL AND auto_provision = false AND enabled)::text FROM pandokos.organization_signin_provider WHERE organization_id = $1::uuid`, org.String()); got != "true" {
			t.Errorf("the defaults of the provider: %q", got)
		}
	})

	t.Run("a sign-in finds or provisions the user of the organization", func(t *testing.T) {
		call := func(subject string, provision bool) (user, state string, created bool, err error) {
			err = pgx.BeginFunc(ctx, super, func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, `SET LOCAL ROLE pandokos_admin`); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.scope', 'organization', true), pg_catalog.set_config('app.organization_id', $1, true)`, org.String()); err != nil {
					return err
				}
				return tx.QueryRow(ctx, `SELECT o_user_id::text, o_state, o_created FROM pandokos.organization_signin_user($1, $2, 'Ada', 'ada@up27.example', ARRAY['organization-auditor'], $3, true)`,
					issuer, subject, provision).Scan(&user, &state, &created)
			})
			return
		}
		if _, _, _, err := call("unknown", false); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("an unknown identity that is not provisioned: %v, want no row", err)
		}
		user, state, created, err := call("ada", true)
		if err != nil || state != "active" || !created {
			t.Fatalf("a provisioned user: %q %q %v %v", user, state, created, err)
		}
		again, _, created, err := call("ada", false)
		if err != nil || again != user || created {
			t.Errorf("the same identity: %q %v %v, want the user %s again", again, created, err, user)
		}
		if got := scalar(`SELECT sign_in || ':' || coalesce(tenant_id::text, '') FROM pandokos.app_user WHERE id = $1::uuid`, user); got != "oidc:" {
			t.Errorf("the user is %q, want a federated user without tenant", got)
		}
		err = pgx.BeginFunc(ctx, super, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SET LOCAL ROLE pandokos_admin`); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.scope', 'organization', true), pg_catalog.set_config('app.organization_id', $1, true)`, other.String()); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `SELECT * FROM pandokos.organization_signin_user($1, 'ada', NULL, NULL, NULL, false, false)`, issuer)
			return err
		})
		if err == nil {
			t.Error("an organization without a provider of this issuer signed a user in")
		}
	})

	t.Run("the listing of users says how each signs in", func(t *testing.T) {
		var got []string
		err := pgx.BeginFunc(ctx, super, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SET LOCAL ROLE pandokos_admin`); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.scope', 'organization', true), pg_catalog.set_config('app.organization_id', $1, true)`, org.String()); err != nil {
				return err
			}
			rows, err := tx.Query(ctx, `SELECT sign_in FROM pandokos.organization_users(NULL, NULL, 50)`)
			if err != nil {
				return err
			}
			got, err = pgx.CollectRows(rows, pgx.RowTo[string])
			return err
		})
		if err != nil || len(got) != 1 || got[0] != "oidc" {
			t.Errorf("the listing: %v %v, want one user who signs in with oidc", got, err)
		}
	})

	t.Run("the adoption moves a federated user of the platform's provider into the organization", func(t *testing.T) {
		adopt := func() (n int, err error) {
			err = pgx.BeginFunc(ctx, super, func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, `SET LOCAL ROLE pandokos_admin`); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.scope', 'organization', true), pg_catalog.set_config('app.organization_id', $1, true)`, org.String()); err != nil {
					return err
				}
				return tx.QueryRow(ctx, `SELECT pandokos.organization_signin_adopt_users($1::uuid)`, org.String()).Scan(&n)
			})
			return
		}
		if n, err := adopt(); err != nil || n != 0 {
			t.Fatalf("before the upgrade is complete: %d %v, want 0", n, err)
		}
		d.CompleteUpgrade(t)
		if n, err := adopt(); err != nil || n != 1 {
			t.Fatalf("adopted %d (%v), want 1", n, err)
		}
		if n, err := adopt(); err != nil || n != 0 {
			t.Errorf("a second adoption: %d %v, want 0", n, err)
		}
		if got := scalar(`SELECT (SELECT count(*) FROM pandokos.organization_user_identity WHERE user_id = $1::uuid AND subject = 'fed-subject')::text || ':' ||
			(SELECT count(*) FROM pandokos.user_identity WHERE user_id = $1::uuid)::text || ':' || (SELECT count(*) FROM pandokos.user_session WHERE user_id = $1::uuid)::text || ':' ||
			(SELECT count(*) FROM pandokos.membership WHERE user_id = $1::uuid)::text`, fed); got != "1:0:0:1" {
			t.Errorf("identity moved, sessions ended, membership kept: %q, want 1:0:0:1", got)
		}
		if got := scalar(`SELECT count(*)::text FROM pandokos.platform_audit_event WHERE action = 'identity.federated_adopt'`); got != "1" {
			t.Errorf("%s audit rows of the adoption, want 1", got)
		}
	})

	t.Run("a key version that seals the provider is not retired and the erasure removes the provider", func(t *testing.T) {
		exec(`UPDATE pandokos.organization_kek SET state = 'retiring' WHERE organization_id = $1::uuid AND version = 1`, org.String())
		exec(`INSERT INTO pandokos.organization_kek (organization_id, version, kek_version, wrapped_key)
			SELECT $1::uuid, 2, v.id, decode(repeat('ab', 61), 'hex') FROM pandokos.kek_version v WHERE v.state = 'active'`, org.String())
		var retired int
		retire := func() {
			if err := pgx.BeginFunc(ctx, super, func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, `SET LOCAL ROLE pandokos_worker`); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.scope', 'platform', true)`); err != nil {
					return err
				}
				return tx.QueryRow(ctx, `SELECT pandokos.organization_kek_retire($1::uuid)`, org.String()).Scan(&retired)
			}); err != nil {
				t.Fatal(err)
			}
		}
		retire()
		if retired != 0 {
			t.Errorf("a version that seals the provider was retired")
		}
		exec(`UPDATE pandokos.organization_signin_provider SET client_secret_key_version = 2 WHERE organization_id = $1::uuid`, org.String())
		retire()
		if retired != 1 {
			t.Errorf("%d versions retired once the provider is sealed under the other, want 1", retired)
		}
		exec(provider(other.String()))
		exec(`INSERT INTO pandokos.oidc_login (state_hash, expires_at, organization_id) VALUES (decode(repeat('22', 32), 'hex'), now() + interval '5 minutes', $1::uuid)`, other.String())
		if err := pgx.BeginFunc(ctx, super, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SET LOCAL ROLE pandokos_admin`); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.scope', 'organization', true), pg_catalog.set_config('app.organization_id', $1, true)`, other.String()); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `SELECT * FROM pandokos.organization_signin_user($1, 'erased-ada', 'Ada', 'ada@up27.example', '{}', true, false)`, issuer)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		exec(`UPDATE pandokos.organization SET state = 'deleting' WHERE id = $1::uuid`, other.String())
		var state string
		if err := pgx.BeginFunc(ctx, super, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SET LOCAL ROLE pandokos_worker`); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.scope', 'platform', true)`); err != nil {
				return err
			}
			return tx.QueryRow(ctx, `SELECT pandokos.organization_erase($1::uuid)`, other.String()).Scan(&state)
		}); err != nil || state != "erased" {
			t.Fatalf("the erasure: %q %v", state, err)
		}
		if got := scalar(`SELECT (SELECT count(*) FROM pandokos.organization_signin_provider WHERE organization_id = $1::uuid)::text || ':' ||
			(SELECT count(*) FROM pandokos.organization_user_identity WHERE organization_id = $1::uuid)::text || ':' ||
			(SELECT count(*) FROM pandokos.oidc_login WHERE organization_id = $1::uuid)::text`, other.String()); got != "0:0:0" {
			t.Errorf("provider, identities and sign-in transactions left after the erasure: %q", got)
		}
	})

	t.Run("the ledger declares the upgrade as rolling and a second run changes nothing", func(t *testing.T) {
		if got := scalar(`SELECT name || ':' || compatible_from FROM pandokos.schema_migration WHERE version = 27`); got != "organization_signin:20" {
			t.Errorf("row 27 is %q, want organization_signin:20", got)
		}
		res, err := migrate.Apply(ctx, d.Connect(t, "owner"), embeddedMigrations(t)[:44], "v-test")
		if err != nil || len(res.Applied) != 0 {
			t.Fatalf("a second run: %+v %v, want nothing applied", res, err)
		}
	})

	t.Run("the lint accepts the file (L-24)", func(t *testing.T) {
		var earlier []string
		for _, m := range embeddedMigrations(t) {
			if m.Version == 27 {
				if m.CompatibleFrom != 20 {
					t.Errorf("0027 declares compatible-from %d, want 20", m.CompatibleFrom)
				}
				if fs := isolation.LintRollingMigration(m.Version, m.CompatibleFrom, m.SQL, earlier); len(fs) != 0 {
					t.Errorf("L-24 findings: %+v", fs)
				}
			}
			earlier = append(earlier, m.SQL)
		}
	})
}
