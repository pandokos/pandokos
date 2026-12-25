package migrations_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/test/dbtest"
)

// TestUpgrade0019 is T-1318: migration 0019 on a database at 18 with data. After it the two tables of the
// certificates exist with their guards, the functions the gateway role executes and the two the pinned cell and
// the import need exist, the ledger row 19 says compatible_from 18, the data of the earlier tables and the
// privileges of every earlier table are unchanged, the earlier binary's functions answer as before, and a second
// run changes nothing. That the previous binary runs on schema 19 is held by the compatibility pairs of
// test/upgrade, which pick this migration up from its header; the lint of migrations (L-24) runs over the file.
func TestUpgrade0019(t *testing.T) {
	d := dbtest.New(t)
	d.MigrateTo(t, 18)
	super := d.Super(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	// PopulatedTenant reads through a store pool, which checks the schema against this binary's (19): a database
	// that stands at 18 on purpose is filled by the superuser seeds that do not.
	a := d.SeedTenantBare(t, "up19-a")
	sa := d.SeedServiceAccount(t, a, "up19-sa")
	d.SeedVirtualKey(t, a, sa)
	ti := seedTrustedIssuer(t, d, a, "up19-ti")
	seedSubjectMapping(t, d, a, ti, false, sa, "up19-subject")
	b := d.SeedTenantBare(t, "up19-b")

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
			FROM information_schema.role_table_grants WHERE table_schema = 'pandokos' AND table_name NOT IN ('certificate_scope', 'certificate_mapping')`)
	}
	digests := d.TableDigests(t, a)
	beforeGrants := grants()
	if got := scalar(`SELECT count(*)::text FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'pandokos' AND c.relname IN ('certificate_scope', 'certificate_mapping')`); got != "0" {
		t.Fatal("the tables exist before 0019")
	}

	d.MigrateTo(t, 19)

	for _, table := range []string{"certificate_scope", "certificate_mapping"} {
		if got := scalar(`SELECT count(*)::text FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = 'pandokos' AND c.relname = $1 AND c.relrowsecurity`, table); got != "1" {
			t.Errorf("%s does not enforce row security (or is missing)", table)
		}
	}
	for _, fn := range []string{"certificate_pattern_covers", "cell_other_tenants", "ensure_usage_partitions_range"} {
		if got := scalar(`SELECT count(*)::text FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname = 'pandokos' AND p.proname = $1`, fn); got == "0" {
			t.Errorf("the function %s is missing", fn)
		}
	}
	if got := scalar(`SELECT count(*)::text FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
		WHERE n.nspname = 'pandokos' AND p.proname LIKE '%certificate%' AND p.proname <> 'certificate_pattern_covers' AND p.prosecdef`); got == "0" {
		t.Error("no SECURITY DEFINER function of the certificates (the lookup and the audit function)")
	}
	if got := scalar(`SELECT coalesce(compatible_from::text, 'NULL') FROM pandokos.schema_migration WHERE version = 19`); got != "18" {
		t.Errorf("row 19 holds compatible_from %s, want 18", got)
	}
	if got := scalar(`SELECT name FROM pandokos.schema_migration WHERE version = 19`); got != "cells_mutual_tls" {
		t.Errorf("row 19 is %q", got)
	}
	for table, dg := range d.TableDigests(t, a) {
		if table == "schema_migration" || strings.HasPrefix(table, "certificate_") {
			continue
		}
		if digests[table] != dg {
			t.Errorf("the rows of %s changed", table)
		}
	}
	if got := grants(); got != beforeGrants {
		t.Errorf("the privileges of the earlier tables changed\nbefore: %s\nafter:  %s", beforeGrants, got)
	}
	// The only pinned-cell count: another tenant is one.
	if got := scalar(`SELECT pandokos.cell_other_tenants($1::uuid)::text`, a.String()); got == "0" {
		t.Errorf("cell_other_tenants of %s counts no other tenant, but %s exists", a, b)
	}
	if got := scalar(`SELECT pandokos.cell_other_tenants($1::uuid)::text`, b.String()); got == "0" {
		t.Error("cell_other_tenants counts nothing for B, with A there")
	}

	conn := d.Connect(t, "owner")
	// Only migrations up to 19: 0020 (which drops these tables) is embedded now and is tested by TestUpgrade0020.
	var upTo19 []migrate.Migration
	for _, m := range embeddedMigrations(t) {
		if m.Version <= 19 {
			upTo19 = append(upTo19, m)
		}
	}
	res, err := migrate.Apply(ctx, conn, upTo19, "v-test")
	if err != nil || len(res.Applied) != 0 {
		t.Fatalf("a second run: %+v %v, want nothing applied", res, err)
	}
	if got := scalar(`SELECT count(*)::text FROM pandokos.schema_migration`); got != "19" {
		t.Errorf("the ledger has %s rows, want 19", got)
	}
}
