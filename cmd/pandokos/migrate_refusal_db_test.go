package main

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/instance"
)

// TestMigratePrintsARefusal is T-2111: what migrate prints when the check before the removal of v0.4 refuses, and
// what the upgrade commands print.
func TestMigratePrintsARefusal(t *testing.T) {
	t.Parallel()

	t.Run("the items of the refusal and the hint", func(t *testing.T) {
		t.Parallel()
		tree := instance.Build(t)
		d := dbtest.New(t)
		d.MigrateTo(t, 44)
		id := d.SeedTenantBare(t, "left-over")
		before := ledgerRows(t, d)
		code, out, errs := tree.Run(t, d.Env(t), "migrate")
		if code != 1 {
			t.Fatalf("exit %d, want 1\n%s%s", code, out, errs)
		}
		if got := ledgerRows(t, d); got != before {
			t.Errorf("the ledger has %d rows, want %d: nothing is applied", got, before)
		}
		if !strings.Contains(errs, "this installation is not ready for v1.0.0: 2 item(s) of v0.4 are left") {
			t.Fatalf("the refusal is not the one of the check:\n%s", errs)
		}
		want := "\n  the upgrade to v0.7 is not complete: \"pandokos upgrade complete\" of v0.7 is not recorded (schema version 44)\n" +
			"  tenant left-over (" + id.String() + ") has no organization\n" +
			"hint: Nothing was changed. Start v0.7 again, resolve each item (docs/operations/upgrade.md, \"Before v1.0.0\"), " +
			"run \"pandokos upgrade complete\", then migrate.\n"
		if !strings.Contains(errs, want) {
			t.Errorf("migrate does not print the items indented and the hint:\n%s\nwant it to hold %q", errs, want)
		}
	})

	t.Run("a database from nothing", func(t *testing.T) {
		t.Parallel()
		tree := instance.Build(t)
		d := dbtest.New(t)
		ms, err := loadMigrations()
		if err != nil {
			t.Fatal(err)
		}
		code, out, errs := tree.Run(t, d.Env(t), "migrate")
		if code != 0 {
			t.Fatalf("exit %d\n%s%s", code, out, errs)
		}
		if !strings.Contains(out, "\nschema is at version "+strconv.Itoa(len(ms))+"\n") {
			t.Errorf("migrate does not end at version %d:\n%s", len(ms), out)
		}
		code, out, errs = tree.Run(t, d.Env(t), "upgrade", "status")
		if code != 0 || !strings.Contains(out, "\ncompleted upgrade: schema version "+strconv.Itoa(len(ms))+"\n") {
			t.Errorf("exit %d, the completion of version %d is not recorded:\n%s%s", code, len(ms), out, errs)
		}
	})

	t.Run("upgrade status", func(t *testing.T) {
		t.Parallel()
		tree := instance.Build(t)
		d := dbtest.NewMigrated(t)
		ms, err := loadMigrations()
		if err != nil {
			t.Fatal(err)
		}
		code, out, errs := tree.Run(t, d.Env(t), "upgrade", "status")
		if code != 0 {
			t.Fatalf("exit %d\n%s%s", code, out, errs)
		}
		want := regexp.MustCompile(`\Aschema version: ` + strconv.Itoa(len(ms)) + "\n" +
			"completed upgrade: none\n" +
			"data keys in the installation form: 0\n" +
			"custom roles with the name of a built-in role: 0\n" + `\z`)
		if !want.MatchString(out) {
			t.Errorf("upgrade status prints:\n%s\nwant the four lines %s", out, want)
		}
	})

	t.Run("upgrade complete", func(t *testing.T) {
		t.Parallel()
		tree := instance.Build(t)
		d := dbtest.NewMigrated(t)
		ms, err := loadMigrations()
		if err != nil {
			t.Fatal(err)
		}
		code, out, errs := tree.Run(t, d.Env(t), "upgrade", "complete")
		if code != 0 {
			t.Fatalf("exit %d\n%s%s", code, out, errs)
		}
		if want := regexp.MustCompile(`\Aupgrade \S+: schema version ` + strconv.Itoa(len(ms)) + "\n" + `\z`); !want.MatchString(out) {
			t.Errorf("upgrade complete prints more than the record:\n%s", out)
		}
	})
}
