package main

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/instance"
)

// TestMigratePrintsARefusal is T-2111: what migrate prints for a database error that carries a detail and a hint,
// and what the upgrade commands print. No migration of the tree raises such an error yet: an event trigger of the
// test refuses a table that the synthetic next migration creates (make next-binary).
func TestMigratePrintsARefusal(t *testing.T) {
	t.Parallel()

	t.Run("the detail and the hint of a database error", func(t *testing.T) {
		t.Parallel()
		next := instance.Next(t)
		d := dbtest.NewMigrated(t)
		for _, statement := range []string{
			`CREATE FUNCTION public.refuse_next_probe() RETURNS event_trigger LANGUAGE plpgsql AS $$
			BEGIN
				IF EXISTS (SELECT 1 FROM pg_catalog.pg_event_trigger_ddl_commands() c WHERE c.object_identity = 'pandokos.next_probe') THEN
					RAISE EXCEPTION 'this installation is not ready: 2 item(s) are left'
						USING ERRCODE = 'object_not_in_prerequisite_state',
						      DETAIL = E'first item of the refusal\nsecond item of the refusal',
						      HINT = 'Nothing was changed.';
				END IF;
			END $$`,
			`CREATE EVENT TRIGGER refuse_next_probe ON ddl_command_end EXECUTE FUNCTION public.refuse_next_probe()`,
		} {
			if _, err := d.Super(t).Exec(t.Context(), statement); err != nil {
				t.Fatal(err)
			}
		}
		before := ledgerRows(t, d)
		code, out, errs := next.Run(t, d.Env(t), "migrate")
		if code != 1 {
			t.Fatalf("exit %d, want 1\n%s%s", code, out, errs)
		}
		if got := ledgerRows(t, d); got != before {
			t.Errorf("the ledger has %d rows, want %d: nothing is applied", got, before)
		}
		if !strings.Contains(errs, "this installation is not ready: 2 item(s) are left") {
			t.Fatalf("the refusal is not the one of the test:\n%s", errs)
		}
		want := "\n  first item of the refusal\n  second item of the refusal\nhint: Nothing was changed.\n"
		if !strings.Contains(errs, want) {
			t.Errorf("migrate does not print the detail indented and the hint:\n%s\nwant it to hold %q", errs, want)
		}
	})

	t.Run("upgrade status", func(t *testing.T) {
		t.Skip("part C5")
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
		t.Skip("part C6")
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
