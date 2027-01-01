package module_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/internal/kernel/store/migrations"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/probe"
	"github.com/pandokos/pandokos/test/testutil"
)

// sqlFile is a migration file of a module in an in-memory file system, at its root.
func sqlFile(name string) (string, *fstest.MapFile) {
	return name, &fstest.MapFile{Data: []byte("-- pandokos:compatible-from 20\nCREATE TABLE pandokos.zz_x (i integer);\n")}
}

func moduleWith(name string, files ...string) *fake {
	fsys := fstest.MapFS{}
	for _, f := range files {
		n, m := sqlFile(f)
		fsys[n] = m
	}
	return &fake{name: name, mig: fsys}
}

// TestMergedMigrations is T-1395: Migrations over in-memory file systems is sorted by version across
// owners; it refuses a doubled version naming both files, a gap, and a module file at 0020 or lower; a nil
// file system is no migration; the real list is the kernel's, then the gateway's (0024 and 0025 from sprints 13.2 and 13.3).
func TestMergedMigrations(t *testing.T) {
	t.Parallel()
	kernel, err := migrations.Load()
	if err != nil {
		t.Fatal(err)
	}
	// A release may number a kernel file above a module's: the kernel's own list has a gap where the gateway's
	// files are, which a stand-in for them fills, and n is the version of the kernel's last file.
	n := kernel[len(kernel)-1].Version
	file := func(v int, name string) string { return fmt.Sprintf("%04d_%s.sql", v, name) }
	// The stand-in holds the numbers of the modules' released files: the gateway's and the broker's.
	gateway := func() module.Module {
		released := []string{file(24, "g24"), file(25, "g25"), file(28, "g28")}
		if n > 30 { // below the kernel's last file, the broker's 0030 is a number of the stand-in too
			released = append(released, file(30, "g30"))
		}
		if n > 32 {
			released = append(released, file(32, "g32"))
		}
		if n > 35 {
			released = append(released, file(34, "g34"), file(35, "g35"))
		}
		if n > 38 {
			released = append(released, file(37, "g37"), file(38, "g38"))
		}
		if n > 44 {
			released = append(released, file(40, "g40"), file(41, "g41"), file(42, "g42"), file(43, "g43"), file(44, "g44"))
		}
		if n > 46 {
			released = append(released, file(46, "g46"))
		}
		return moduleWith("gateway", released...)
	}

	t.Run("sorted by version across owners", func(t *testing.T) {
		t.Parallel()
		a := moduleWith("alpha", file(n+2, "a2"), file(n+4, "a4"))
		b := moduleWith("beta", file(n+1, "b1"), file(n+3, "b3"))
		got, err := module.Migrations([]module.Module{gateway(), a, b})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != n+4 {
			t.Fatalf("%d migrations, want %d", len(got), n+4)
		}
		var names []string
		for _, m := range got[n:] {
			names = append(names, m.Name)
		}
		if strings.Join(names, " ") != "b1 a2 b3 a4" {
			t.Fatalf("the module migrations are %v, want them in the order of their numbers", names)
		}
		for i, m := range got {
			if m.Version != i+1 {
				t.Fatalf("migration %d has version %d", i+1, m.Version)
			}
		}
	})
	t.Run("a doubled version names both files", func(t *testing.T) {
		t.Parallel()
		a := moduleWith("alpha", file(n+1, "one"))
		b := moduleWith("beta", file(n+1, "two"))
		_, err := module.Migrations([]module.Module{gateway(), a, b})
		if err == nil {
			t.Fatal("a version used by two modules was accepted")
		}
		for _, want := range []string{file(n+1, "one"), file(n+1, "two"), `"alpha"`, `"beta"`} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("the error %q does not name %s", err, want)
			}
		}
	})
	t.Run("a gap", func(t *testing.T) {
		t.Parallel()
		_, err := module.Migrations([]module.Module{gateway(), moduleWith("alpha", file(n+2, "late"))})
		if err == nil || !strings.Contains(err.Error(), "gap") {
			t.Fatalf("a gap in the versions gave %v", err)
		}
	})
	t.Run("a module file at 0020 or lower", func(t *testing.T) {
		t.Parallel()
		for _, v := range []int{1, 20, n} {
			_, err := module.Migrations([]module.Module{gateway(), moduleWith("alpha", file(v, "early"))})
			if err == nil || !strings.Contains(err.Error(), file(v, "early")) || !strings.Contains(err.Error(), `"alpha"`) {
				t.Errorf("a module file numbered %d gave %v", v, err)
			}
		}
	})
	t.Run("a nil file system is no migration", func(t *testing.T) {
		t.Parallel()
		got, err := module.Migrations([]module.Module{gateway(), &fake{name: "alpha"}})
		if err != nil || len(got) != n {
			t.Fatalf("got %d migrations, err %v; want the kernel's and the gateway's %d", len(got), err, n)
		}
	})
	t.Run("files that are not migrations are left alone", func(t *testing.T) {
		t.Parallel()
		a := moduleWith("alpha", file(n+1, "one"))
		a.mig.(fstest.MapFS)["README.md"] = &fstest.MapFile{Data: []byte("# rules\n")}
		a.mig.(fstest.MapFS)["migrations.sum"] = &fstest.MapFile{Data: []byte("x\n")}
		got, err := module.Migrations([]module.Module{gateway(), a})
		if err != nil || len(got) != n+1 {
			t.Fatalf("got %d migrations, err %v", len(got), err)
		}
	})
	t.Run("the real list is the kernel's, then the modules'", func(t *testing.T) {
		t.Parallel()
		got, err := module.Migrations(composition.Declared())
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 57 || got[56].Name != "no_data_of_0x" || got[55].Name != "recognition_kinds" || got[54].Name != "restoration_tokens" || got[53].Name != "expired_consents" || got[52].Name != "revocations_by_organization" || got[51].Name != "limit_notifications" || got[50].Name != "credential_address" || got[49].Name != "audit_retention_in_order" || got[48].Name != "identity_notifications" || got[47].Name != "issuer_authority_bundles" || got[46].Name != "relay_claim_in_turn" || got[45].Name != "removal_of_platform_limit_rules" || got[27].Name != "connections" || n < 31 || got[29].Name != "connection_calls" || got[30].Name != "event_types" || got[31].Name != "renewing_credentials" || got[33].Name != "oauth_applications" || got[34].Name != "connection_lifecycle" || got[35].Name != "organization_tenants" || got[36].Name != "application_connections" || got[37].Name != "connection_call_methods" || got[38].Version != 39 || got[39].Name != "usage_protection" || got[40].Name != "pseudonymization" || got[41].Name != "pseudonymization_policies" || got[42].Name != "pseudonymization_gateway" || got[43].Name != "pseudonymization_export" || n < 36 || got[23].Version != 24 || got[23].Name != "limit_identity" || got[24].Version != 25 || got[24].Name != "governance" {
			t.Fatalf("%d migrations, the kernel's last is %d; want the gateway's 0024_limit_identity and 0025_governance between the kernel's 0023 and its next, and the broker's 0028, 0030, 0032, 0034, 0035, 0037 and 0038, and the gateway's 0040, pseudonymization's 0041 to 0044 the gateway's 0046 and the kernel's 0047 to 0050, the gateway's 0051 and 0052, the broker's 0053 and 0054 and pseudonymization's 0055 to 0057", len(got), n)
		}
		for _, w := range kernel {
			g := got[w.Version-1]
			if g.Version != w.Version || g.Name != w.Name || g.Checksum != w.Checksum {
				t.Errorf("migration %d is %s %s, the kernel's is %s %s", w.Version, g.ID(), g.Checksum, w.ID(), w.Checksum)
			}
		}
	})
}

// TestModuleMigration is T-1396: a database migrated with the probe module has its migration as row 58 of
// the ledger, above the binary's 0057, with its checksum; the check passes with the list that holds it; a
// binary's list without it sees a newer schema and follows the rule of sprint 8.2; a changed checksum is ErrChecksum; applying twice
// applies nothing.
func TestModuleMigration(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	list := probe.List(probe.Options{})
	all, err := module.Migrations(list)
	if err != nil {
		t.Fatal(err)
	}
	kernel, err := module.Migrations(composition.Declared()) // the list of a binary without the probe
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "test", "probe", "sql", "0058_probe.sql"))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	wantSum := hex.EncodeToString(sum[:])

	d := dbtest.NewMigrated(t, dbtest.WithModules(list...))
	conn := d.Super(t)

	t.Run("the ledger has row 58", func(t *testing.T) {
		var v int
		var name, checksum string
		var from *int
		if err := conn.QueryRow(ctx, `SELECT version, name, checksum, compatible_from FROM pandokos.schema_migration WHERE version > 57 ORDER BY version LIMIT 1`).Scan(&v, &name, &checksum, &from); err != nil {
			t.Fatal(err)
		}
		if v != 58 || name != "probe" || checksum != wantSum || from == nil || *from != 20 {
			t.Fatalf("row after 57 is %d %s %s %v; want 58 probe %s 20", v, name, checksum, from, wantSum)
		}
		var rows int
		if err := conn.QueryRow(ctx, `SELECT count(*) FROM pandokos.schema_migration`).Scan(&rows); err != nil {
			t.Fatal(err)
		}
		if rows != 58 {
			t.Fatalf("the ledger has %d rows, want 58", rows)
		}
		if all[57].Checksum != wantSum {
			t.Fatalf("module.Migrations gives checksum %s for row 58, the file has %s", all[57].Checksum, wantSum)
		}
	})
	t.Run("the check passes with the list that holds it", func(t *testing.T) {
		if ahead, err := migrate.Check(ctx, conn, all); err != nil || ahead != 0 {
			t.Fatalf("Check = %d, %v", ahead, err)
		}
	})
	t.Run("a list without it is accepted by the header", func(t *testing.T) {
		if ahead, err := migrate.Check(ctx, conn, kernel); err != nil || ahead != 1 {
			t.Fatalf("Check with the kernel's list = %d, %v; want 1, nil", ahead, err)
		}
	})
	t.Run("a header above the binary refuses", func(t *testing.T) {
		d := dbtest.NewMigrated(t, dbtest.WithModules(list...))
		c := d.Super(t)
		if _, err := c.Exec(ctx, `UPDATE pandokos.schema_migration SET compatible_from = 58 WHERE version = 58`); err != nil {
			t.Fatal(err)
		}
		if _, err := migrate.Check(ctx, c, kernel); !errors.Is(err, migrate.ErrSchemaNewer) {
			t.Fatalf("Check = %v, want ErrSchemaNewer", err)
		}
		if _, err := migrate.Check(ctx, c, all); err != nil {
			t.Fatalf("the list that holds it was refused: %v", err)
		}
	})
	t.Run("a changed checksum is refused", func(t *testing.T) {
		d := dbtest.NewMigrated(t, dbtest.WithModules(list...))
		c := d.Super(t)
		if _, err := c.Exec(ctx, `UPDATE pandokos.schema_migration SET checksum = repeat('0', 64) WHERE version = 32`); err != nil {
			t.Fatal(err)
		}
		if _, err := migrate.Check(ctx, c, all); !errors.Is(err, migrate.ErrChecksum) {
			t.Fatalf("Check = %v, want ErrChecksum", err)
		}
	})
	t.Run("applying twice applies nothing", func(t *testing.T) {
		c := d.Connect(t, "owner")
		for i := range 2 {
			res, err := migrate.Apply(ctx, c, all, "test")
			if err != nil {
				t.Fatalf("Apply %d: %v", i+1, err)
			}
			if len(res.Applied) != 0 || res.Version != 58 {
				t.Fatalf("Apply %d applied %d migrations, version %d", i+1, len(res.Applied), res.Version)
			}
		}
	})
}
