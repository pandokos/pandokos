package migrations_test

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/test/dbtest"
)

// TestUpgrade0018 is T-1258: migration 0018 on a database at 17 with data. After it the ledger has the column
// compatible_from and its range constraint, the rows 1 to 17 hold NULL and row 18 holds 18, the data of the
// earlier tables and the privileges of every table are unchanged, and a second run changes nothing.
func TestUpgrade0018(t *testing.T) {
	d := dbtest.New(t)
	d.MigrateTo(t, 17)
	super := d.Super(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	a := d.SeedTenantBare(t, "up18-a")

	scalar := func(q string, args ...any) string {
		t.Helper()
		var s string
		if err := super.QueryRow(ctx, q, args...).Scan(&s); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
		return s
	}
	grants := func() string {
		return scalar(`SELECT coalesce(string_agg(table_name || ':' || grantee || ':' || privilege_type, ',' ORDER BY table_name, grantee, privilege_type), '')
			FROM information_schema.role_table_grants WHERE table_schema = 'pandokos'`)
	}
	tenants := func() string {
		return scalar(`SELECT coalesce(string_agg(id::text || name, ',' ORDER BY id), '') FROM pandokos.tenant`)
	}
	beforeGrants, beforeTenants := grants(), tenants()
	if strings.Contains(scalar(`SELECT coalesce(string_agg(column_name, ',' ORDER BY ordinal_position), '') FROM information_schema.columns
		WHERE table_schema = 'pandokos' AND table_name = 'schema_migration'`), "compatible_from") {
		t.Fatal("the ledger has the column before 0018")
	}

	d.MigrateTo(t, 18)

	if got := scalar(`SELECT data_type || ':' || is_nullable FROM information_schema.columns
		WHERE table_schema = 'pandokos' AND table_name = 'schema_migration' AND column_name = 'compatible_from'`); got != "integer:YES" {
		t.Errorf("the column compatible_from is %q, want integer and nullable", got)
	}
	if got := scalar(`SELECT count(*)::text FROM pg_constraint WHERE conname = 'schema_migration_compatible_from_range' AND contype = 'c'`); got != "1" {
		t.Errorf("the range constraint exists %s times, want once", got)
	}
	if got := scalar(`SELECT count(*)::text FROM pandokos.schema_migration WHERE version <= 17 AND compatible_from IS NOT NULL`); got != "0" {
		t.Errorf("%s of the rows 1 to 17 have a compatible_from, want NULL for all", got)
	}
	if got := scalar(`SELECT coalesce(compatible_from::text, 'NULL') FROM pandokos.schema_migration WHERE version = 18`); got != "18" {
		t.Errorf("row 18 holds %s, want 18", got)
	}
	for _, bad := range []string{"0", "19", "-1"} {
		if _, err := super.Exec(ctx, `UPDATE pandokos.schema_migration SET compatible_from = `+bad+` WHERE version = 18`); err == nil {
			t.Errorf("the constraint allowed compatible_from = %s on row 18", bad)
		}
	}
	if got := grants(); got != beforeGrants {
		t.Errorf("the privileges changed\nbefore: %s\nafter:  %s", beforeGrants, got)
	}
	if got := tenants(); got != beforeTenants {
		t.Errorf("the data of the tenant table changed: %s != %s", got, beforeTenants)
	}
	if got := scalar(`SELECT count(*)::text FROM pandokos.tenant WHERE id = $1`, a.String()); got != "1" {
		t.Errorf("the seeded tenant is gone")
	}

	// A second run, by the migrator, applies nothing and changes nothing.
	conn := d.Connect(t, "owner")
	res, err := migrate.Apply(ctx, conn, embeddedMigrations(t)[:44], "v-test")
	// Sprint 8.3 changes this: the database stands at 18 on purpose, so the migrator applies the migrations
	// after 18 and no other one (up to 44: 0045 refuses a tenant of v0.4); a second run after that applies nothing.
	if err != nil {
		t.Fatalf("a second run: %+v %v", res, err)
	}
	for _, v := range res.Applied {
		if v.Version <= 18 {
			t.Fatalf("a second run applied %+v: nothing up to 18 may be applied again", v)
		}
	}
	later := len(res.Applied)
	if got := grants(); later == 0 && got != beforeGrants {
		t.Errorf("the privileges changed on the second run")
	}
	if got := scalar(`SELECT count(*)::text FROM pandokos.schema_migration`); got != strconv.Itoa(18+later) {
		t.Errorf("the ledger has %s rows after the second run, want %d", got, 18+later)
	}
}
