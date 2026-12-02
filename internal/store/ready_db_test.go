package store_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/store"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestReadyOnNewerSchema is T-1259 (section 5.9): a pool stays ready, and its check passes, when a migration
// that declares compatibility with this binary is applied under it, and turns not ready (the message of today)
// when one that does not is applied; ready again when the ledger is as the binary expects. The line "schema
// ahead of this binary" and the gauge M75 are asserted with the processes (T-1253, T-1263): the store has
// neither a logger nor an instrument.
func TestReadyOnNewerSchema(t *testing.T) {
	t.Parallel()
	for _, role := range []store.Role{store.RoleGateway, store.RoleAdmin, store.RoleWorker} {
		t.Run(string(role), func(t *testing.T) {
			t.Parallel()
			d := dbtest.NewMigrated(t)
			db := d.Open(t, role)
			n := len(realSet(t))
			if n < 18 {
				t.Fatalf("the tree has %d migrations: 0018 is missing", n)
			}
			if err := db.Ready(ctx(t)); err != nil {
				t.Fatal(err)
			}
			super := d.Super(t)
			insert := func(version int, k string) {
				t.Helper()
				q := fmt.Sprintf(`INSERT INTO pandokos.schema_migration (version, name, checksum, pandokos_version, compatible_from)
					VALUES (%d, 'later%d', repeat('%d', 64), 'next', %s)`, version, version, version%10, k)
				if _, err := super.Exec(ctx(t), q); err != nil {
					t.Fatal(err)
				}
			}

			insert(n+1, fmt.Sprint(n)) // a migration every binary of schema n may run on
			if err := db.Ready(ctx(t)); err != nil {
				t.Errorf("Ready after a compatible migration was applied under the pool: %v", err)
			}
			if err := db.Check(ctx(t)); err != nil {
				t.Errorf("Check after a compatible migration: %v", err)
			}

			insert(n+2, "NULL") // one that only its own binaries may run on
			err := db.Ready(ctx(t))
			if err == nil {
				t.Fatal("Ready after an incompatible migration was applied under the pool")
			}
			if !strings.Contains(err.Error(), "the schema changed") {
				t.Errorf("the refusal is %q, want the message of today (the schema changed)", err)
			}
			if err := db.Check(ctx(t)); err == nil {
				t.Error("Check accepts a schema that has an incompatible migration beyond the binary's")
			}

			if _, err := super.Exec(ctx(t), fmt.Sprintf("DELETE FROM pandokos.schema_migration WHERE version > %d", n)); err != nil {
				t.Fatal(err)
			}
			testutil.Eventually(t, 10*time.Second, "Ready after the ledger is as the binary expects", func() bool { return db.Ready(ctx(t)) == nil })
		})
	}
}
