package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/instance"
)

// ledgerRows returns how many migrations the database has applied.
func ledgerRows(t *testing.T, d *dbtest.Database) int {
	t.Helper()
	var n int
	if err := d.Super(t).QueryRow(t.Context(), `SELECT count(*) FROM pandokos.schema_migration`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestRollingOnly is T-1257 (section 5.9): "migrate --rolling-only" applies when every pending migration allows
// the database's schema version, and otherwise applies nothing, logs "migration refused" for the first one and
// exits 3; an absent schema is migrated; without the flag the command behaves as it did. It runs the built
// binaries: the exit code is part of the contract.
func TestRollingOnly(t *testing.T) {
	t.Parallel()
	tree := instance.Build(t)
	ms, err := loadMigrations() // the kernel's and the modules', as the binary under test merges them
	if err != nil {
		t.Fatal(err)
	}
	n := len(ms)

	t.Run("an absent schema is migrated", func(t *testing.T) {
		t.Parallel()
		d := dbtest.New(t)
		code, out, errs := tree.Run(t, d.Env(t), "migrate", "--rolling-only")
		if code != 0 {
			t.Fatalf("exit %d\n%s%s", code, out, errs)
		}
		if got := ledgerRows(t, d); got != n {
			t.Errorf("%d migrations applied, want %d", got, n)
		}
	})

	t.Run("a pending migration that needs this schema version is refused", func(t *testing.T) {
		t.Parallel()
		d := dbtest.New(t)
		d.MigrateTo(t, 17) // 0018 declares compatible-from 18: only binaries that embed it
		code, out, errs := tree.Run(t, d.Env(t), "migrate", "--rolling-only")
		if code != 3 {
			t.Fatalf("exit %d, want 3\n%s%s", code, out, errs)
		}
		lines := fixture.CompleteLines(out+"\n"+errs, "migration refused")
		if len(lines) != 1 || lines[0]["migration"] != "0018_schema_compatibility" || lines[0]["level"] != "ERROR" {
			t.Errorf("the line migration refused is %v, want one at level error naming 0018_schema_compatibility", lines)
		}
		if got := ledgerRows(t, d); got != 17 {
			t.Errorf("the ledger has %d rows, want 17: nothing is applied", got)
		}
		// Without the flag the command behaves as it did.
		if code, out, errs := tree.Run(t, d.Env(t), "migrate"); code != 0 {
			t.Errorf("migrate without the flag: exit %d\n%s%s", code, out, errs)
		}
		if got := ledgerRows(t, d); got != n {
			t.Errorf("%d migrations applied by the plain migrate, want %d", got, n)
		}
	})

	t.Run("a pending migration that allows the schema version is applied", func(t *testing.T) {
		t.Parallel()
		d := dbtest.NewMigrated(t)
		next := instance.Next(t)
		code, out, errs := next.Run(t, d.Env(t), "migrate", "--rolling-only")
		if code != 0 {
			t.Fatalf("exit %d\n%s%s", code, out, errs)
		}
		if got := ledgerRows(t, d); got != n+1 {
			t.Errorf("%d migrations applied, want %d: the probe rolls", got, n+1)
		}
	})

	t.Run("a pending migration that does not allow it is refused", func(t *testing.T) {
		t.Parallel()
		d := dbtest.NewMigrated(t)
		bad := instance.NextIncompatible(t)
		code, out, errs := bad.Run(t, d.Env(t), "migrate", "--rolling-only")
		if code != 3 {
			t.Fatalf("exit %d, want 3\n%s%s", code, out, errs)
		}
		lines := fixture.CompleteLines(out+"\n"+errs, "migration refused")
		want := fmt.Sprintf("%04d_next_probe", n+1)
		if len(lines) != 1 || lines[0]["migration"] != want || fmt.Sprint(lines[0]["compatible_from"]) != fmt.Sprint(n+1) || fmt.Sprint(lines[0]["schema_version"]) != fmt.Sprint(n) {
			t.Errorf("the line migration refused is %v, want %s with compatible_from %d at schema %d", lines, want, n+1, n)
		}
		if strings.Contains(out+errs, "applied") {
			t.Errorf("the command reports an applied migration: %s%s", out, errs)
		}
		if got := ledgerRows(t, d); got != n {
			t.Errorf("the ledger has %d rows, want %d: nothing is applied", got, n)
		}
	})
}

// TestMigrateRecordsCompletion is the second half of T-1424: "pandokos migrate" on an empty database records the
// upgrade as complete (a new installation has no binary of the previous release to wait for), on a database that
// was at schema 20 it does not (that release may still run), and a second run of migrate changes nothing.
func TestMigrateRecordsCompletion(t *testing.T) {
	t.Parallel()
	tree := instance.Build(t)
	completed := func(t *testing.T, d *dbtest.Database) string {
		t.Helper()
		var s string
		if err := d.Super(t).QueryRow(t.Context(), `SELECT COALESCE(string_agg(schema_version::text, ',' ORDER BY schema_version), '') FROM pandokos.upgrade_completed`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	t.Run("an empty database", func(t *testing.T) {
		t.Parallel()
		d := dbtest.New(t)
		if code, out, errs := tree.Run(t, d.Env(t), "migrate"); code != 0 {
			t.Fatalf("exit %d\n%s%s", code, out, errs)
		}
		n := fmt.Sprint(ledgerRows(t, d))
		if got := completed(t, d); got != n {
			t.Errorf("completion %q, want %s", got, n)
		}
		var rows int
		if err := d.Super(t).QueryRow(t.Context(), `SELECT count(*) FROM pandokos.platform_audit_event WHERE action = 'upgrade.complete' AND actor_name = 'migrate'`).Scan(&rows); err != nil || rows != 1 {
			t.Errorf("%d rows of upgrade.complete by migrate, %v, want 1", rows, err)
		}
		if code, out, errs := tree.Run(t, d.Env(t), "migrate"); code != 0 {
			t.Fatalf("second run: exit %d\n%s%s", code, out, errs)
		}
		if got := completed(t, d); got != n {
			t.Errorf("completion %q after a second run, want %s", got, n)
		}
	})
	t.Run("a database at schema 20", func(t *testing.T) {
		t.Parallel()
		d := dbtest.New(t)
		d.MigrateTo(t, 20)
		if code, out, errs := tree.Run(t, d.Env(t), "migrate"); code != 0 {
			t.Fatalf("exit %d\n%s%s", code, out, errs)
		}
		if got := completed(t, d); got != "" {
			t.Errorf("completion %q after the upgrade of a schema at 20, want none", got)
		}
	})
}
