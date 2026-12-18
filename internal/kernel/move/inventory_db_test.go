package move_test

import (
	"context"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/test/dbtest"
)

// The excluded tables of a tenant: they stay with the cell. The kept records of a deleted tenant are not among them
// any more (they travel with the organization).
var excluded = []string{"idempotency_key", "user_session", "signin_throttle", "oidc_login", "platform_role_assignment",
	"price_version", "price_rate", "price_import", "platform_key", "kek_version"}

// TestTenantInventoryStatements is what stays of T-1296 (T-1593 holds the coverage of the schema): the tables that
// stay with the cell are excluded, the statements of the inventory of a tenant are of the shape the guide describes,
// and the fixture holds a row in every table that moves, but the records of a deleted tenant.
func TestTenantInventoryStatements(t *testing.T) {
	d := dbtest.NewMigrated(t)
	id := d.PopulatedTenant(t)
	if len(move.Inventory(moveParts())) == 0 {
		t.Fatal("the inventory is empty")
	}
	byName := map[string]move.Table{}
	for _, tb := range move.Inventory(moveParts()) {
		if _, dup := byName[tb.Name]; dup {
			t.Errorf("table %s is in the inventory twice", tb.Name)
		}
		byName[tb.Name] = tb
		switch tb.Class {
		case move.ClassRecord, move.ClassState, move.ClassDependency, move.ClassRebuilt, move.ClassExcluded:
		default:
			t.Errorf("table %s has the class %q", tb.Name, tb.Class)
		}
	}
	for _, n := range excluded {
		if tb, ok := byName[n]; !ok || tb.Class != move.ClassExcluded {
			t.Errorf("table %s must be excluded: %+v", n, tb)
		}
	}
	for _, tb := range move.Inventory(moveParts()) {
		moves := tb.Class == move.ClassRecord || tb.Class == move.ClassState || tb.Class == move.ClassDependency
		if moves && (tb.Export == "" || tb.Import == "") {
			t.Errorf("table %s moves and has no export or import statement", tb.Name)
		}
		if moves && tb.Class != move.ClassDependency && (tb.Delete == "" || tb.Count == "") {
			t.Errorf("table %s moves and has no delete or count statement", tb.Name)
		}
		if tb.Export != "" && !strings.HasPrefix(strings.TrimSpace(tb.Export), "COPY (") {
			t.Errorf("table %s: the export is not a COPY (SELECT ...) TO STDOUT: %q", tb.Name, tb.Export)
		}
		if tb.Import != "" && !strings.HasPrefix(strings.TrimSpace(tb.Import), "COPY pandokos."+tb.Name) {
			t.Errorf("table %s: the import is not a COPY pandokos.%s FROM STDIN: %q", tb.Name, tb.Name, tb.Import)
		}
		if tb.Class == move.ClassExcluded && (tb.Export != "" || tb.Import != "") {
			t.Errorf("the excluded table %s has a statement that moves it", tb.Name)
		}
	}
	// The fixture holds a row of the tenant in every table that moves: the count statement says how many.
	ctx := context.Background()
	for _, tb := range move.Inventory(moveParts()) {
		if tb.Class == move.ClassRebuilt || tb.Class == move.ClassExcluded || tb.Count == "" {
			continue
		}
		if tb.Name == "tenant_deletion" || tb.Name == "tenant_closed" {
			continue // the records of a tenant that was deleted: the fixture's tenant was not
		}
		if tb.Name == "user_identity" {
			// A federated user has no tenant of its own (app_user_federated_is_platform): the users a tenant
			// manages are local, so no fixture can hold an identity of the tenant. The table stays in the
			// inventory, with the filter the design gives it, and holds no row.
			continue
		}
		var n int64
		tx, err := d.Super(t).Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, id.String()); err != nil {
			t.Fatal(err)
		}
		args := []any{}
		if strings.Contains(tb.Count, "$1") {
			args = append(args, id.String())
		}
		if err := tx.QueryRow(ctx, tb.Count, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", tb.Name, err)
		}
		_ = tx.Rollback(ctx)
		if n == 0 {
			t.Errorf("the fixture has no row of the tenant in %s", tb.Name)
		}
	}
}
