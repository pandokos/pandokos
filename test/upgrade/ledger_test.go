//go:build upgrade && contract

package upgrade

import (
	"fmt"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/dbtest"
)

// ledger reads every column of every row of the migration ledger, one line a row, in the order of the
// versions.
func ledger(t *testing.T, d *dbtest.Database) []string {
	t.Helper()
	rows, err := d.Super(t).Query(testCtx(), `SELECT to_jsonb(m)::text FROM pandokos.schema_migration m ORDER BY version`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		out = append(out, line)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestUpgradeKeepsTheLedger is T-1398: after the upgrade from the previous release the rows of the ledger
// are identical in every column to what they were before it, no row was added by this tree, and the schema
// check of the new binary passes (it passes for every role, since the instance it starts serves all three).
func TestUpgradeKeepsTheLedger(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	before := ledger(t, w.db)
	if len(before) == 0 {
		t.Fatal("the ledger of the previous release is empty")
	}
	p, _, proc := quietUpgrade(t, w)
	after := ledger(t, w.db)
	c := schemaCrossing(t)
	if want := len(before) + len(c.Crossed); len(after) != want {
		t.Errorf("the ledger has %d rows after the upgrade, want %d: the %d of the previous release and the %d it crosses", len(after), want, len(before), len(c.Crossed))
	}
	for i, line := range before {
		if i >= len(after) || after[i] != line {
			t.Errorf("ledger row %d changed:\nbefore %s\nafter  %v", i+1, line, after[min(i, len(after)-1)])
		}
	}
	if code, out, errs := p.New.Run(t, p.Env, "migrate", "status"); code != 0 || !strings.Contains(out, fmt.Sprintf("schema is at version %d;", len(after))) {
		t.Errorf("migrate status after the upgrade: exit %d\n%s%s", code, out, errs)
	}
	if code := proc.Stop(t); code != 0 {
		t.Errorf("the upgraded instance exited %d", code)
	}
}
