package isolation

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/dbtest"
)

// TestCertificateTables is T-1319: the two tables of migration 0019 pass the harness: the schema lint reports
// nothing with the Spec that names them (the scope as a global table with its own policies, the mapping as a
// tenant table), the policies are the ones the migration declares, no tenant's session of any role sees or
// changes another tenant's scope or mapping, the privileges of each role are the Spec's, and the lookup
// function returns at most one row for an exact identity and cannot be made to list.
func TestCertificateTables(t *testing.T) {
	t.Parallel()
	dbtest.Need0019(t)
	d := dbtest.NewMigrated(t)
	super := d.Super(t)
	spec := DefaultSpec()

	findings, err := Lint(ctx(t), super, spec)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range findings {
		t.Errorf("lint %s %s: %s", f.Rule, f.Object, f.Detail)
	}
	if _, ok := spec.Global["certificate_scope"]; !ok {
		t.Error("certificate_scope is not in the Spec as a global table with policies of its own")
	}
	if _, ok := spec.Fixtures["certificate_mapping"]; !ok {
		t.Error("certificate_mapping has no fixture")
	}
	for _, name := range []string{"certificate_scope", "certificate_mapping"} {
		if _, ok := spec.Grants[name]; !ok {
			t.Errorf("%s has no grants in the Spec", name)
		}
	}
	for _, fn := range []string{"certificate_scope_lookup", "record_certificate_auth_failure", "cell_other_tenants"} {
		found := false
		for _, f := range spec.SecurityDefiner {
			found = found || f == fn
		}
		if !found {
			t.Errorf("the function %s is not in the Spec's SECURITY DEFINER list", fn)
		}
	}
	var scopePolicies, mappingPolicies string
	if err := super.QueryRow(ctx(t), `SELECT COALESCE(string_agg(policyname, ',' ORDER BY policyname), '') FROM pg_catalog.pg_policies WHERE schemaname = 'pandokos' AND tablename = 'certificate_scope'`).Scan(&scopePolicies); err != nil {
		t.Fatal(err)
	}
	if want := "certificate_scope_erasure,certificate_scope_owner,certificate_scope_platform_delete,certificate_scope_platform_insert,certificate_scope_platform_select,certificate_scope_platform_update,certificate_scope_self"; scopePolicies != want {
		t.Errorf("certificate_scope has the policies %q, want %q", scopePolicies, want)
	}
	if err := super.QueryRow(ctx(t), `SELECT COALESCE(string_agg(policyname, ',' ORDER BY policyname), '') FROM pg_catalog.pg_policies WHERE schemaname = 'pandokos' AND tablename = 'certificate_mapping'`).Scan(&mappingPolicies); err != nil {
		t.Fatal(err)
	}
	if mappingPolicies != "tenant_isolation" {
		t.Errorf("certificate_mapping has the policies %q, want tenant_isolation", mappingPolicies)
	}

	dbtest.EachMode(t, func(t *testing.T, d *dbtest.Database) {
		a, b := d.SeedTenant(t, "tenant-a"), d.SeedTenant(t, "tenant-b")
		super := d.Super(t)
		fx := spec.Fixtures["certificate_mapping"]
		keyA, keyB := insertRow(t, super, fx, a), insertRow(t, super, fx, b)
		sessA := sessions(a)[0]

		// Cross-tenant negatives on both tables: A's session, with every role, sees nothing of B's rows and
		// changes nothing of them.
		scopeB := scalar(t, super, `SELECT scope_id::text FROM pandokos.certificate_mapping WHERE id = $1::uuid`, keyB)
		beforeScopes := snapshot(t, super, "certificate_scope", b)
		beforeMappings := snapshot(t, super, "certificate_mapping", b)
		for _, role := range runtimeRoles {
			conn := d.Connect(t, role)
			for _, tbl := range []string{"certificate_scope", "certificate_mapping"} {
				rows, err := query(t, conn, sessA, `SELECT tenant_id::text AS tenant_id FROM pandokos.`+tbl)
				if role == "worker" {
					if sqlstate(err) != insufficientPrivilege {
						t.Errorf("%s: the worker's SELECT of %s: %v, want %s", role, tbl, err, insufficientPrivilege)
					}
					continue
				}
				if err != nil {
					t.Fatalf("%s: SELECT of %s in A's session: %v", role, tbl, err)
				}
				for _, r := range rows {
					if r["tenant_id"] != a.String() {
						t.Errorf("%s: A's session reads a row of tenant %v in %s", role, r["tenant_id"], tbl)
					}
				}
				if len(rows) == 0 {
					t.Errorf("%s: A's session reads none of its own rows in %s", role, tbl)
				}
			}
			for what, sql := range map[string]string{
				"UPDATE the scope":   `UPDATE pandokos.certificate_scope SET description = 'taken' WHERE id = $1::uuid`,
				"DELETE the scope":   `DELETE FROM pandokos.certificate_scope WHERE id = $1::uuid`,
				"DELETE the mapping": `DELETE FROM pandokos.certificate_mapping WHERE scope_id = $1::uuid`,
				"UPDATE the mapping": `UPDATE pandokos.certificate_mapping SET description = 'taken' WHERE scope_id = $1::uuid`,
			} {
				n, err := execIn(t, conn, sessA, sql, scopeB)
				if err == nil && n != 0 {
					t.Errorf("%s: %s of tenant B's row changed %d rows from A's session", role, what, n)
				}
				if err != nil && sqlstate(err) != insufficientPrivilege {
					t.Errorf("%s: %s: %v", role, what, err)
				}
			}
		}
		if got := snapshot(t, super, "certificate_scope", b); got != beforeScopes {
			t.Errorf("tenant B's scopes changed:\nbefore %s\nafter  %s", beforeScopes, got)
		}
		if got := snapshot(t, super, "certificate_mapping", b); got != beforeMappings {
			t.Errorf("tenant B's mappings changed")
		}

		// The privileges of each role.
		gw, ad, wk := d.Connect(t, "gateway"), d.Connect(t, "admin"), d.Connect(t, "worker")
		for _, sess := range sessions(a) {
			for _, sql := range []string{
				`INSERT INTO pandokos.certificate_scope (tenant_id, kind, pattern) VALUES ('` + a.String() + `', 'uri', 'spiffe://gw.example.test/x')`,
				`UPDATE pandokos.certificate_scope SET enabled = false`,
				`DELETE FROM pandokos.certificate_scope`,
				`DELETE FROM pandokos.certificate_mapping`,
			} {
				if _, err := execIn(t, gw, sess, sql); sqlstate(err) != insufficientPrivilege {
					t.Errorf("the gateway's %q in session %s: %v, want %s", sql, sess.name, err, insufficientPrivilege)
				}
			}
		}
		if _, err := execIn(t, wk, sessA, `SELECT 1 FROM pandokos.certificate_scope`); sqlstate(err) != insufficientPrivilege {
			t.Errorf("the worker's SELECT of certificate_scope: %v", err)
		}
		// The admin role: a scope is made and changed in the platform's scope only; a tenant's session reads.
		platform := sessions(a)[3]
		if _, err := execIn(t, ad, platform, `INSERT INTO pandokos.certificate_scope (tenant_id, kind, pattern) VALUES ($1::uuid, 'dns', '.a-admin.example.test')`, a.String()); err != nil {
			t.Errorf("the admin role cannot make a scope in the platform's scope: %v", err)
		}
		for _, sess := range []session{sessA, sessions(a)[1], sessions(a)[2]} {
			if _, err := execIn(t, ad, sess, `INSERT INTO pandokos.certificate_scope (tenant_id, kind, pattern) VALUES ($1::uuid, 'dns', '.tenant-made.example.test')`, a.String()); sqlstate(err) != insufficientPrivilege {
				t.Errorf("the admin role made a scope in session %s: %v, want %s", sess.name, err, insufficientPrivilege)
			}
		}
		for _, col := range []string{"kind = 'dns'", "pattern = 'x'", "tenant_id = tenant_id"} {
			if _, err := execIn(t, ad, platform, `UPDATE pandokos.certificate_scope SET `+col); sqlstate(err) != insufficientPrivilege {
				t.Errorf("the admin role's UPDATE of a scope (%s): %v, want %s", col, err, insufficientPrivilege)
			}
		}
		for _, col := range []string{"identity = 'x'", "scope_id = scope_id", "description = 'x'"} {
			if _, err := execIn(t, ad, sessA, `UPDATE pandokos.certificate_mapping SET `+col); sqlstate(err) != insufficientPrivilege {
				t.Errorf("the admin role's UPDATE of a mapping (%s): %v, want %s", col, err, insufficientPrivilege)
			}
		}
		if _, err := query(t, ad, sessA, fx.Insert, b.String()); sqlstate(err) == "" {
			t.Error("the admin role made a mapping of tenant B in A's session")
		}
		_ = keyA

		// The lookup: exact in, at most one out, and no way to list.
		pattern := scalar(t, super, `SELECT pattern FROM pandokos.certificate_scope WHERE tenant_id = $1::uuid ORDER BY created_at LIMIT 1`, a.String())
		identity := pattern + "a/sa/b"
		look := func(_ interface{}, kind, id string) []map[string]any {
			t.Helper()
			rows, err := query(t, gw, noSession, `SELECT scope_id::text AS scope_id, tenant_id::text AS tenant_id FROM pandokos.certificate_scope_lookup($1, $2)`, kind, id)
			if err != nil {
				t.Fatalf("the lookup of %q: %v", id, err)
			}
			return rows
		}
		rows := look(gw, "uri", identity)
		if len(rows) != 1 || rows[0]["tenant_id"] != a.String() {
			t.Errorf("the lookup of %q returned %v, want the one row of tenant A", identity, rows)
		}
		for _, probe := range []string{"", "%", "spiffe://", "spiffe://%", pattern[:len(pattern)-1], strings.ToUpper(identity)} {
			if got := look(gw, "uri", probe); len(got) != 0 {
				t.Errorf("the lookup of %q listed %d rows", probe, len(got))
			}
		}
		if got := look(gw, "dns", identity); len(got) != 0 {
			t.Errorf("the lookup with the wrong kind returned %d rows", len(got))
		}
		for _, role := range []*struct{ name, conn string }{{"admin", "admin"}, {"worker", "worker"}} {
			conn := d.Connect(t, role.conn)
			if _, err := query(t, conn, noSession, `SELECT * FROM pandokos.certificate_scope_lookup('uri', $1)`, identity); sqlstate(err) != insufficientPrivilege {
				t.Errorf("the %s role executed the lookup: %v, want %s", role.name, err, insufficientPrivilege)
			}
		}
		// A disabled scope selects nothing.
		if _, err := super.Exec(ctx(t), `UPDATE pandokos.certificate_scope SET enabled = false WHERE tenant_id = $1::uuid`, a.String()); err != nil {
			t.Fatal(err)
		}
		if got := look(gw, "uri", identity); len(got) != 0 {
			t.Errorf("a disabled scope was selected: %v", got)
		}
	})
}
