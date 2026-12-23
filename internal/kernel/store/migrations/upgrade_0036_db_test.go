package migrations_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

// TestUpgrade0036 is issue 198 on a database that is upgraded: of the deletions that were scheduled before migration
// 0036 the organization cancels those that its keys and its users requested, not the platform's; the migration declares
// compatible-from 27, the lint has no finding, and the functions it replaces keep who may execute them.
func TestUpgrade0036(t *testing.T) {
	t.Parallel()
	d := dbtest.New(t)
	d.MigrateTo(t, 35)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	super, admin := d.Super(t), d.Connect(t, "admin")
	const grants = `SELECT string_agg(p.proname || ' ' || p.prosecdef || ' ' || p.proowner::regrole || ' ' || p.proacl::text, '; ' ORDER BY p.proname)
		FROM pg_catalog.pg_proc p WHERE p.pronamespace = 'pandokos'::regnamespace
		 AND p.proname IN ('organization_tenant_create', 'organization_set_state', 'organization_tenant_cancel_deletion', 'organization_erase')`
	var before, after string
	if err := super.QueryRow(ctx, grants).Scan(&before); err != nil {
		t.Fatal(err)
	}

	org := dbtest.NewOrganization(t, d)
	person := d.SeedOrganizationUser(t, org, "up36.person")
	var platform string // PlatformUser refuses a schema older than the binary
	if err := super.QueryRow(ctx, `WITH u AS (INSERT INTO pandokos.app_user (sign_in) VALUES ('local') RETURNING id)
		INSERT INTO pandokos.platform_role_assignment (user_id, role, source) SELECT id, 'platform-admin', 'manual' FROM u RETURNING user_id::text`).Scan(&platform); err != nil {
		t.Fatal(err)
	}
	tenants := map[string]string{}
	for name, by := range map[string][2]string{"key": {"service_account", "account"}, "person": {"user", person.ID},
		"platform-user": {"user", platform}, "platform-key": {"platform", "key"}} {
		id := d.SeedOrganizationTenant(t, org, "up36-"+name).String()
		tenants[name] = id
		if _, err := super.Exec(ctx, `UPDATE pandokos.tenant SET state = 'suspended' WHERE id = $1::uuid`, id); err != nil {
			t.Fatal(err)
		}
		if _, err := super.Exec(ctx, `INSERT INTO pandokos.tenant_deletion (tenant_id, reason, requested_by_type, requested_by_id, requested_by_name, request_id, not_before)
			VALUES ($1::uuid, 'r', $2, $3, 'n', 'q', now() + interval '1 day')`, id, by[0], by[1]); err != nil {
			t.Fatal(err)
		}
	}
	undo := errors.New("undo")
	cancels := func(id string) error {
		err := pgx.BeginFunc(ctx, admin, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SELECT set_config('app.scope', 'organization', true), set_config('app.organization_id', $1, true)`, org.String()); err != nil {
				return err
			}
			var done bool
			if err := tx.QueryRow(ctx, `SELECT pandokos.organization_tenant_cancel_deletion($1::uuid)`, id).Scan(&done); err != nil {
				return err
			}
			if !done {
				return errors.New("no request")
			}
			return undo
		})
		if errors.Is(err, undo) {
			return nil
		}
		return err
	}
	check := func(when string, allowed map[string]bool) {
		t.Helper()
		for name, id := range tenants {
			err := cancels(id)
			var pg *pgconn.PgError
			switch {
			case allowed[name] && err != nil:
				t.Errorf("%s, %s: %v, want cancelled", when, name, err)
			case !allowed[name] && (!errors.As(err, &pg) || pg.ConstraintName != "tenant_suspended_by_platform"):
				t.Errorf("%s, %s: %v, want tenant_suspended_by_platform", when, name, err)
			}
		}
	}
	check("before", map[string]bool{"key": true})
	d.MigrateTo(t, 36)
	check("after", map[string]bool{"key": true, "person": true})

	if err := super.QueryRow(ctx, grants).Scan(&after); err != nil || before == "" || after != before {
		t.Errorf("the functions were %q and are %q, %v", before, after, err)
	}
	var earlier []string
	for _, m := range embeddedMigrations(t) {
		if m.Version == 36 {
			if m.Name != "organization_tenants" || m.CompatibleFrom != 27 {
				t.Errorf("0036 is %s and declares compatible-from %d, want organization_tenants and 27", m.Name, m.CompatibleFrom)
			}
			for _, f := range isolation.LintRollingMigration(36, m.CompatibleFrom, m.SQL, earlier) {
				t.Errorf("%s %s: %s", f.Rule, f.Object, f.Detail)
			}
		}
		earlier = append(earlier, m.SQL)
	}
}
