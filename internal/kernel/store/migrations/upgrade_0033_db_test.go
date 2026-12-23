package migrations_test

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

// TestUpgrade0033 is T-1812: organization_secret, its constraints, its policy of the organization scope and its
// grants; the administration cannot select the sealed column, the gateway role reads nothing; compatible-from 27.
func TestUpgrade0033(t *testing.T) {
	found := false
	var earlier []string
	for _, m := range embeddedMigrations(t) {
		if m.Version == 33 {
			found = true
			if m.Name != "organization_secrets" || m.CompatibleFrom != 27 {
				t.Errorf("0033 is %s and declares compatible-from %d, want organization_secrets and 27", m.Name, m.CompatibleFrom)
			}
			for _, f := range isolation.LintRollingMigration(33, m.CompatibleFrom, m.SQL, earlier) {
				t.Errorf("%s %s: %s", f.Rule, f.Object, f.Detail)
			}
		}
		earlier = append(earlier, m.SQL)
	}
	if !found {
		t.Fatal("migration 0033 is not embedded")
	}

	d := dbtest.NewMigrated(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	org, other := dbtest.NewOrganization(t, d), dbtest.NewOrganization(t, d)
	d.SeedOrganizationKEK(t, org)
	d.SeedOrganizationKEK(t, other)
	sealedForm := append([]byte{4}, make([]byte, 33)...) // as long as the shortest sealed value
	const insert = `INSERT INTO pandokos.organization_secret (organization_id, id, purpose, sealed, key_version) VALUES ($1::uuid, gen_random_uuid(), $2, $3, $4)`
	if _, err := d.Super(t).Exec(ctx, insert, org.String(), "credential-broker/oauth-application", sealedForm, 1); err != nil {
		t.Fatal(err)
	}
	for what, c := range map[string]struct {
		purpose string
		sealed  []byte
		version int
	}{
		"a purpose without a module": {"purpose", sealedForm, 1},
		"an empty sealed value":      {"credential-broker/x", []byte{}, 1},
		"a version with no key":      {"credential-broker/x", sealedForm, 7},
	} {
		if _, err := d.Super(t).Exec(ctx, insert, org.String(), c.purpose, c.sealed, c.version); err == nil {
			t.Errorf("%s was accepted", what)
		}
	}
	session := func(role store.Role, sql string) (rows int64, err error) {
		name := map[store.Role]string{store.RoleAdmin: "admin", store.RoleGateway: "gateway", store.RoleWorker: "worker"}[role]
		tx, err := d.Connect(t, name).Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `SELECT set_config('app.scope', 'organization', true), set_config('app.organization_id', $1, true)`, other.String()); err != nil {
			t.Fatal(err)
		}
		tag, err := tx.Exec(ctx, sql)
		return tag.RowsAffected(), err
	}
	if n, err := session(store.RoleAdmin, `SELECT organization_id, id, purpose, key_version, set_at FROM pandokos.organization_secret`); err != nil || n != 0 {
		t.Errorf("another organization reads %d rows, %v", n, err)
	}
	for _, c := range []struct {
		role store.Role
		sql  string
	}{
		{store.RoleAdmin, `SELECT sealed FROM pandokos.organization_secret`},
		{store.RoleGateway, `SELECT id FROM pandokos.organization_secret`},
		{store.RoleGateway, `DELETE FROM pandokos.organization_secret`},
	} {
		if _, err := session(c.role, c.sql); store.SQLState(err) != "42501" {
			t.Errorf("%q: %v, want insufficient privilege", c.sql, err)
		}
	}
}
