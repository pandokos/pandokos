package dbtest

import (
	"fmt"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// OrganizationDigests is TableDigests for an organization: for every table of the schema a digest of the rows in a fixed
// order, each as row_to_json: the rows of the organization for a table with an organization column, the rows of its
// tenants for a table with a tenant column, its own row, the rows of its tenants and of its users in the tables
// of those, and the whole table for the others. It is read as the superuser; a test takes it of an organization
// that must not change and compares.
func (d *Database) OrganizationDigests(tb testing.TB, org organization.ID, tenants []tenant.ID) map[string]string {
	tb.Helper()
	ctx, cancel := ctx30()
	defer cancel()
	super := d.Super(tb)
	ids := make([]string, 0, len(tenants))
	for _, t := range tenants {
		ids = append(ids, t.String())
	}
	rows, err := super.Query(ctx, `SELECT c.relname,
			EXISTS (SELECT 1 FROM pg_catalog.pg_attribute a WHERE a.attrelid = c.oid AND a.attname = 'organization_id' AND NOT a.attisdropped AND a.attnum > 0),
			EXISTS (SELECT 1 FROM pg_catalog.pg_attribute a WHERE a.attrelid = c.oid AND a.attname = 'tenant_id' AND NOT a.attisdropped AND a.attnum > 0)
		FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'pandokos' AND c.relkind IN ('r', 'p') AND NOT c.relispartition ORDER BY 1`)
	if err != nil {
		tb.Fatal(err)
	}
	type tab struct {
		name        string
		byOrg, byTn bool
	}
	var tabs []tab
	for rows.Next() {
		var t tab
		if err := rows.Scan(&t.name, &t.byOrg, &t.byTn); err != nil {
			tb.Fatal(err)
		}
		tabs = append(tabs, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		tb.Fatal(err)
	}
	out := map[string]string{}
	for _, t := range tabs {
		q := fmt.Sprintf(`SELECT COALESCE(md5(string_agg(row_to_json(x)::text, E'\n' ORDER BY row_to_json(x)::text)), '') FROM pandokos.%s x`, t.name)
		var args []any
		switch {
		case t.name == "organization":
			q += ` WHERE x.id = $1::uuid`
			args = append(args, org.String())
		case t.name == "tenant":
			q += ` WHERE x.id = ANY($1::uuid[])`
			args = append(args, ids)
		case t.name == "app_user":
			q += ` WHERE x.tenant_id = ANY($1::uuid[]) OR x.id IN (SELECT ou.user_id FROM pandokos.organization_user ou WHERE ou.organization_id = $2::uuid)`
			args = append(args, ids, org.String())
		case t.byOrg:
			q += ` WHERE x.organization_id = $1::uuid`
			args = append(args, org.String())
		case t.byTn:
			q += ` WHERE x.tenant_id = ANY($1::uuid[])`
			args = append(args, ids)
		}
		var dg string
		if err := super.QueryRow(ctx, q, args...).Scan(&dg); err != nil {
			tb.Fatalf("digest of %s: %v", t.name, err)
		}
		out[t.name] = dg
	}
	return out
}
