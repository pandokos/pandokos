package move_test

import (
	"context"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/test/dbtest"
)

// leading returns the tables of the schema that have a tenant_id or an organization_id column, or a foreign key that
// leads, step by step, to such a table; and the tables of the schema.
func leading(t *testing.T, d *dbtest.Database) (leads, all []string) {
	t.Helper()
	ctx := context.Background()
	c := d.Super(t)
	rows, err := c.Query(ctx, `SELECT c.relname, EXISTS (SELECT 1 FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attname IN ('tenant_id', 'organization_id') AND a.attnum > 0 AND NOT a.attisdropped)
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
	lead := map[string]bool{"tenant": true, "organization": true}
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
				if lead[to] && to != "tenant" && to != "organization" || has[to] {
					lead[from], changed = true, true
				}
			}
		}
	}
	for n := range lead {
		leads = append(leads, n)
	}
	sort.Strings(leads)
	return leads, all
}

// classed is the names of the tables of both inventories with their classes.
func classed(parts []move.Part) (tenantSide, organizationSide map[string]move.Table) {
	tenantSide, organizationSide = map[string]move.Table{}, map[string]move.Table{}
	for _, tb := range move.Inventory(parts) {
		tenantSide[tb.Name] = tb
	}
	for _, tb := range move.OrganizationInventory(parts) {
		organizationSide[tb.Name] = tb
	}
	return tenantSide, organizationSide
}

// unclassed is the tables that lead to a tenant or to an organization and are in neither inventory.
func unclassed(t *testing.T, d *dbtest.Database, parts []move.Part) []string {
	t.Helper()
	leads, _ := leading(t, d)
	ts, os := classed(parts)
	var out []string
	for _, n := range leads {
		_, a := ts[n]
		_, b := os[n]
		// The tables of v0.4 have no row in a move any more. They leave the schema with migrations 0045 and 0046, and
		// this list with them.
		leaving := n == "trusted_issuer" || n == "platform_issuer_tenant" || n == "subject_mapping" || n == "platform_limit_rule"
		if !a && !b && !leaving {
			out = append(out, n)
		}
	}
	return out
}

// TestOrganizationInventoryCoversSchema is T-1593 (it replaces T-1296): every table with a tenant_id or an
// organization_id column, or a foreign key leading to one, is classed in the inventory of tenants or the one of
// organizations; no table is in both but app_user (the tenant's users and the organization's); the orders are unique
// and those of the organization come after the tenant's; every statement is a constant of its shape.
func TestOrganizationInventoryCoversSchema(t *testing.T) {
	d := dbtest.NewMigrated(t)
	parts := moveParts()
	ts, os := classed(parts)
	if n := unclassed(t, d, parts); len(n) != 0 {
		t.Errorf("these tables lead to a tenant or an organization and are in no class: %v", n)
	}
	_, all := leading(t, d)
	for n := range ts {
		if !slices.Contains(all, n) {
			t.Errorf("the inventory of tenants names %s, which the schema does not have", n)
		}
	}
	for n, tb := range os {
		if !slices.Contains(all, n) {
			t.Errorf("the inventory of organizations names %s, which the schema does not have", n)
		}
		if _, both := ts[n]; both && n != "app_user" {
			t.Errorf("table %s is in both inventories", n)
		}
		switch tb.Class {
		case move.ClassRecord, move.ClassState, move.ClassDependency, move.ClassRebuilt, move.ClassExcluded:
		default:
			t.Errorf("table %s has the class %q", n, tb.Class)
		}
	}

	maxTenant, minOrganization := 0, 1<<30
	seen := map[int]string{}
	for _, tb := range move.Inventory(parts) {
		maxTenant = max(maxTenant, tb.Order)
	}
	for _, tb := range move.OrganizationInventory(parts) {
		minOrganization = min(minOrganization, tb.Order)
		if other, dup := seen[tb.Order]; dup {
			t.Errorf("tables %s and %s have the order %d", other, tb.Name, tb.Order)
		}
		seen[tb.Order] = tb.Name
		moves := tb.Class == move.ClassRecord || tb.Class == move.ClassState || tb.Class == move.ClassDependency
		switch {
		case moves && (!strings.HasPrefix(strings.TrimSpace(tb.Export), "COPY (SELECT") || !strings.HasSuffix(strings.TrimSpace(tb.Export), "TO STDOUT")):
			t.Errorf("table %s: the export is not a COPY (SELECT ...) TO STDOUT: %q", tb.Name, tb.Export)
		case moves && !strings.HasPrefix(strings.TrimSpace(tb.Import), "COPY pandokos."+tb.Name+" "):
			t.Errorf("table %s: the import is not a COPY pandokos.%s FROM STDIN: %q", tb.Name, tb.Name, tb.Import)
		case moves && tb.Class != move.ClassDependency && (tb.Delete == "" || tb.Count == ""):
			t.Errorf("table %s moves and has no delete or count statement", tb.Name)
		case tb.Class == move.ClassExcluded && (tb.Export != "" || tb.Import != ""):
			t.Errorf("the excluded table %s has a statement that moves it", tb.Name)
		}
	}
	if minOrganization <= maxTenant || minOrganization < 600 {
		t.Errorf("the organization's tables start at %d, the tenant's end at %d: want 600 and above the tenant's", minOrganization, maxTenant)
	}
	for _, tb := range move.OrganizationInventory(parts) {
		if tb.Name == "organization" && !strings.Contains(tb.Export, move.ByOrganizationID) {
			t.Errorf("the organization's own row is exported by %q, want the filter %q", tb.Export, move.ByOrganizationID)
		}
	}

	// What the plan says travels, and what stays with the cell.
	for _, n := range []string{"organization", "organization_kek", "organization_tenant", "organization_service_account", "organization_key",
		"organization_issuer", "identity_mapping", "app_user", "organization_user", "organization_local_account", "organization_user_identity",
		"organization_signin_provider", "organization_audit_event", "organization_audit_chain", "organization_outbox_event"} {
		if tb, ok := os[n]; !ok || tb.Class != move.ClassRecord {
			t.Errorf("%s is %+v in the inventory of organizations, want a record", n, tb.Class)
		}
	}
	for _, n := range []string{"organization_outbox_stream", "organization_event_webhook"} {
		if tb, ok := os[n]; !ok || tb.Class != move.ClassState {
			t.Errorf("%s is %q in the inventory of organizations, want state", n, tb.Class)
		}
	}
	for _, n := range []string{"organization_transit_key", "oidc_login", "idempotency_key", "user_session", "signin_throttle"} {
		a, aok := ts[n]
		b, bok := os[n]
		if (!aok || a.Class != move.ClassExcluded) && (!bok || b.Class != move.ClassExcluded) {
			t.Errorf("%s must be excluded: it stays with the cell", n)
		}
	}
	for _, n := range []string{"tenant_deletion", "tenant_closed"} {
		if tb := ts[n]; tb.Class != move.ClassRecord || tb.Export == "" || tb.Import == "" || tb.Delete == "" || tb.Count == "" {
			t.Errorf("%s is %+v, want a record with its four statements: the kept records of a deleted tenant travel (O-8)", n, tb)
		}
	}
}

// TestUnclassedModuleTableFails is the second half of T-1610: without the gateway's part the four organization tables
// of the gateway lead to an organization and are in no class, which is what T-1593 reports.
func TestUnclassedModuleTableFails(t *testing.T) {
	d := dbtest.NewMigrated(t)
	got := unclassed(t, d, nil)
	for _, want := range []string{"model_organization_grant", "platform_organization_limit", "organization_limit_setting", "organization_limit_rule"} {
		if !slices.Contains(got, want) {
			t.Errorf("%s is unclassed without the gateway's part, but is not reported: %v", want, got)
		}
	}
	if n := unclassed(t, d, moveParts()); len(n) != 0 {
		t.Errorf("with the gateway's part these are unclassed: %v", n)
	}
}

// TestGatewayPartOfOrganizations is T-1610: the gateway's organization tables and their dependencies as a union; what
// ADR 0085 point 5 dropped is not dropped any more.
func TestGatewayPartOfOrganizations(t *testing.T) {
	t.Parallel()
	var gw move.Part // the organization tables and dependencies of every module of the binary
	for _, part := range moveParts() {
		gw.OrganizationTables = append(gw.OrganizationTables, part.OrganizationTables...)
		gw.OrganizationDependencies = append(gw.OrganizationDependencies, part.OrganizationDependencies...)
	}
	names := map[string]move.Class{}
	for _, tb := range gw.OrganizationTables {
		names[tb.Name] = tb.Class
		if !strings.Contains(tb.Export, "organization") || !strings.Contains(tb.Delete, "organization") {
			t.Errorf("%s: the statements %q %q do not reach the organization's rows", tb.Name, tb.Export, tb.Delete)
		}
	}
	for _, want := range []string{"model_organization_grant", "platform_organization_limit", "organization_limit_setting", "organization_limit_rule"} {
		if names[want] != move.ClassRecord {
			t.Errorf("%s is %q among the gateway's organization tables, want a record", want, names[want])
		}
	}
	if len(gw.OrganizationTables) != 6 { // the gateway's four, the broker's OAuth applications and the destination of the text export
		t.Errorf("the modules have %d organization tables, want 6", len(gw.OrganizationTables))
	}
	deps := map[string]bool{}
	for _, tb := range gw.OrganizationDependencies {
		deps[tb.Name] = true
		if tb.Class != move.ClassDependency {
			t.Errorf("%s is %q, want a dependency", tb.Name, tb.Class)
		}
	}
	for _, want := range []string{"provider", "provider_endpoint", "model"} {
		if !deps[want] {
			t.Errorf("the gateway's dependencies of an organization lack %s: %v", want, deps)
		}
	}
	if len(gw.Released) != 0 || gw.ExportWarnings != nil {
		t.Errorf("the gateway still releases %d tables apart and warns of what the bundle does not carry: a grant or a ceiling is no longer dropped", len(gw.Released))
	}
	// The union: the same names are in the inventory of organizations, in the order of their tables.
	byName := map[string]move.Table{}
	for _, tb := range move.OrganizationInventory([]move.Part{gw}) {
		byName[tb.Name] = tb
	}
	for n := range names {
		if byName[n].Name == "" {
			t.Errorf("%s is in the part and not in the inventory of organizations", n)
		}
	}
	if !slices.Equal(inventoryNames(move.OrganizationInventory([]move.Part{{}, gw})), inventoryNames(move.OrganizationInventory([]move.Part{gw, {}}))) {
		t.Error("the order of the parts changed the inventory of organizations")
	}
}

func inventoryNames(tables []move.Table) []string {
	var out []string
	for _, tb := range tables {
		out = append(out, tb.Name)
	}
	return out
}
