package tenantmove_test

import (
	"context"
	"sort"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/tenantmove"
	"github.com/pandokos/pandokos/test/dbtest"
)

// The excluded tables of section 5.5: they stay with the cell.
var excluded = []string{"idempotency_key", "user_session", "signin_throttle", "oidc_login", "platform_role_assignment",
	"tenant_deletion", "tenant_closed", "price_version", "price_rate", "price_import", "platform_key", "kek_version"}

// scoped returns the tables of the schema that hold a tenant_id column or have a foreign key that leads, step
// by step, to such a table, and the tables of the schema.
func scoped(t *testing.T, d *dbtest.Database) (scoped, all []string) {
	t.Helper()
	ctx := context.Background()
	c := d.Super(t)
	rows, err := c.Query(ctx, `SELECT c.relname, EXISTS (SELECT 1 FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attname = 'tenant_id' AND a.attnum > 0 AND NOT a.attisdropped)
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = 'pandokos' AND c.relkind IN ('r','p') AND NOT c.relispartition ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	has := map[string]bool{}
	for rows.Next() {
		var name string
		var b bool
		if err := rows.Scan(&name, &b); err != nil {
			t.Fatal(err)
		}
		all = append(all, name)
		has[name] = b
	}
	rows.Close()
	fk := map[string][]string{}
	rows, err = c.Query(ctx, `SELECT cl.relname, rf.relname FROM pg_constraint k JOIN pg_class cl ON cl.oid = k.conrelid JOIN pg_class rf ON rf.oid = k.confrelid
		JOIN pg_namespace n ON n.oid = cl.relnamespace WHERE k.contype = 'f' AND n.nspname = 'pandokos'`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var from, to string
		if err := rows.Scan(&from, &to); err != nil {
			t.Fatal(err)
		}
		fk[from] = append(fk[from], to)
	}
	rows.Close()
	// A table leads to a tenant when it has the column, or a foreign key to a table that does (the tenant
	// table itself is the target of every one of them).
	lead := map[string]bool{"tenant": true}
	for n, b := range has {
		if b {
			lead[n] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for from, tos := range fk {
			if lead[from] {
				continue
			}
			for _, to := range tos {
				if lead[to] && to != "tenant" || has[to] {
					lead[from], changed = true, true
				}
			}
		}
	}
	for n := range lead {
		// The link to an organization (sprint 13.1), the people of an organization and the identity mappings
		// (sprint 13.2) are not in the inventory of v0.4; nor are the identities of those people (sprint 13.4).
		if n == "organization_tenant" || n == "identity_mapping" || n == "organization_user" || n == "organization_local_account" ||
			n == "organization_user_identity" || n == "organization_outbox_event" || n == "organization_limit_rule" {
			continue
		}
		scoped = append(scoped, n)
	}
	sort.Strings(scoped)
	return scoped, all
}

// TestInventoryCoversSchema is T-1296: every table of the schema that has a tenant_id column, or a foreign key
// path to one, is in exactly one class of the inventory; the inventory names no table the schema lacks; its
// statements are constants of the shape the guide describes; and the fixture holds a row in every table that
// moves.
func TestInventoryCoversSchema(t *testing.T) {
	d := dbtest.NewMigrated(t)
	id := d.PopulatedTenant(t)
	if len(tenantmove.Inventory(moveParts())) == 0 {
		t.Fatal("the inventory is empty")
	}
	byName := map[string]tenantmove.Table{}
	for _, tb := range tenantmove.Inventory(moveParts()) {
		if _, dup := byName[tb.Name]; dup {
			t.Errorf("table %s is in the inventory twice", tb.Name)
		}
		byName[tb.Name] = tb
		switch tb.Class {
		case tenantmove.ClassRecord, tenantmove.ClassState, tenantmove.ClassDependency, tenantmove.ClassRebuilt, tenantmove.ClassExcluded:
		default:
			t.Errorf("table %s has the class %q", tb.Name, tb.Class)
		}
	}
	sc, all := scoped(t, d)
	for _, n := range sc {
		if _, ok := byName[n]; !ok {
			t.Errorf("table %s leads to a tenant and is in no class", n)
		}
	}
	for n := range byName {
		found := false
		for _, a := range all {
			found = found || a == n
		}
		if !found {
			t.Errorf("the inventory names %s, which the schema does not have", n)
		}
	}
	for _, n := range excluded {
		if tb, ok := byName[n]; !ok || tb.Class != tenantmove.ClassExcluded {
			t.Errorf("table %s must be excluded: %+v", n, tb)
		}
	}
	for _, tb := range tenantmove.Inventory(moveParts()) {
		moves := tb.Class == tenantmove.ClassRecord || tb.Class == tenantmove.ClassState || tb.Class == tenantmove.ClassDependency
		if moves && (tb.Export == "" || tb.Import == "") {
			t.Errorf("table %s moves and has no export or import statement", tb.Name)
		}
		if moves && tb.Class != tenantmove.ClassDependency && (tb.Delete == "" || tb.Count == "") {
			t.Errorf("table %s moves and has no delete or count statement", tb.Name)
		}
		if tb.Export != "" && !strings.HasPrefix(strings.TrimSpace(tb.Export), "COPY (") {
			t.Errorf("table %s: the export is not a COPY (SELECT ...) TO STDOUT: %q", tb.Name, tb.Export)
		}
		if tb.Import != "" && !strings.HasPrefix(strings.TrimSpace(tb.Import), "COPY pandokos."+tb.Name) {
			t.Errorf("table %s: the import is not a COPY pandokos.%s FROM STDIN: %q", tb.Name, tb.Name, tb.Import)
		}
		if tb.Class == tenantmove.ClassExcluded && (tb.Export != "" || tb.Import != "") {
			t.Errorf("the excluded table %s has a statement that moves it", tb.Name)
		}
	}
	// The fixture holds a row of the tenant in every table that moves: the count statement says how many.
	ctx := context.Background()
	for _, tb := range tenantmove.Inventory(moveParts()) {
		if tb.Class == tenantmove.ClassRebuilt || tb.Class == tenantmove.ClassExcluded || tb.Count == "" {
			continue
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
