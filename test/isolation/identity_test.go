package isolation

import (
	"context"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/test/dbtest"
)

// identityTable is a table that 0022 adds, with what each runtime role may do with it in each scope (section 5.3 to
// 5.6 of the sprint). The expectations are written here and not read from the harness, so that the two check each
// other. A cell is a string of S (select), I (insert), U (update), D (delete) for the rows the scope may touch:
// every row in the platform scope of a global table, the rows of the organization in an organization scope.
type identityTable struct {
	table  string
	key    string // the column that identifies a fixture row; id when empty
	insert string // inserts one row for the organization $1 (platform tables ignore it) and returns the key
	// insertAs is what a runtime role inserts when the fixture needs rows it may not write (empty: insert), and
	// spare prepares those rows for the organization $1.
	insertAs string
	spare    string
	update   string // a change that the grants let an updater make
	access   map[string]string
	global   bool // a table without an organization: every row belongs to the platform scope
}

func identityTables() []identityTable {
	const name = `'fx-' || substr(md5(random()::text), 1, 12)`
	return []identityTable{
		{
			table:  "platform_service_account",
			insert: `INSERT INTO pandokos.platform_service_account (name, roles) VALUES (` + name + `, ARRAY['platform-auditor']) RETURNING id::text`,
			update: `description = 'changed'`,
			access: map[string]string{"admin/platform": "SIU"},
			global: true,
		},
		{
			table: "platform_key_account",
			key:   "key_id",
			insert: `WITH k AS (INSERT INTO pandokos.platform_key (key_id, description, role, secret_hash)
	VALUES ('p' || translate(substr(md5(random()::text), 1, 16), '0189', 'ghij'), 'fx', 'platform-admin', sha256(random()::text::bytea)) RETURNING id),
 a AS (INSERT INTO pandokos.platform_service_account (name, roles) VALUES (` + name + `, ARRAY['platform-admin']) RETURNING id)
INSERT INTO pandokos.platform_key_account (key_id, service_account_id) SELECT k.id, a.id FROM k, a RETURNING key_id::text`,
			update: `created_at = now()`,
			access: map[string]string{"admin/platform": "SI"},
			global: true,
		},
		{
			table: "platform_subject_mapping",
			insert: `WITH i AS (INSERT INTO pandokos.platform_issuer (name, issuer, audience, tenant_claim)
	VALUES (` + name + `, 'https://fx-' || substr(md5(random()::text), 1, 12) || '.example', 'fx', 'org') RETURNING id),
 a AS (INSERT INTO pandokos.platform_service_account (name, roles) VALUES (` + name + `, ARRAY['platform-admin']) RETURNING id)
INSERT INTO pandokos.platform_subject_mapping (issuer_id, subject, service_account_id) SELECT i.id, 'fx', a.id FROM i, a RETURNING id::text`,
			update: `description = 'changed'`,
			access: map[string]string{"admin/platform": "SID"},
			global: true,
		},
		{
			table: "organization_service_account",
			insert: `INSERT INTO pandokos.organization_service_account (organization_id, name, roles)
VALUES ($1::uuid, ` + name + `, ARRAY['organization-auditor']) RETURNING id::text`,
			update: `description = 'changed'`,
			access: map[string]string{"admin/platform": "SI", "admin/organization": "SIU"},
		},
		{
			table: "organization_issuer",
			insert: `INSERT INTO pandokos.organization_issuer (organization_id, name, issuer, audience)
VALUES ($1::uuid, ` + name + `, 'https://fx-' || substr(md5(random()::text), 1, 12) || '.example', 'fixture') RETURNING id::text`,
			update: `description = 'changed'`,
			access: map[string]string{"admin/organization": "SIUD"},
		},
		{
			table: "identity_mapping",
			insert: `WITH i AS (INSERT INTO pandokos.organization_issuer (organization_id, name, issuer, audience)
    VALUES ($1::uuid, ` + name + `, 'https://fx-' || substr(md5(random()::text), 1, 12) || '.example', 'fixture') RETURNING id),
 a AS (INSERT INTO pandokos.organization_service_account (organization_id, name, roles)
    VALUES ($1::uuid, ` + name + `, ARRAY['organization-auditor']) RETURNING id)
INSERT INTO pandokos.identity_mapping (organization_id, issuer_id, subject, organization_service_account_id)
SELECT $1::uuid, i.id, ` + name + `, a.id FROM i, a RETURNING id::text`,
			update: `description = 'changed'`,
			access: map[string]string{"admin/organization": "SIUD"},
		},
		{
			table: "organization_user",
			key:   "user_id",
			insert: `WITH u AS (INSERT INTO pandokos.app_user (sign_in) VALUES ('local') RETURNING id)
INSERT INTO pandokos.organization_user (organization_id, user_id) SELECT $1::uuid, u.id FROM u RETURNING user_id::text`,
			update: `roles = ARRAY['organization-auditor']`,
			access: map[string]string{"admin/platform": "S", "admin/organization": "SU"},
		},
		{
			table: "organization_local_account",
			key:   "user_id",
			insert: `WITH u AS (INSERT INTO pandokos.app_user (sign_in) VALUES ('local') RETURNING id),
 o AS (INSERT INTO pandokos.organization_user (organization_id, user_id) SELECT $1::uuid, u.id FROM u RETURNING user_id)
INSERT INTO pandokos.organization_local_account (organization_id, user_id, username, password_hash)
SELECT $1::uuid, o.user_id, ` + name + `, '$argon2id$v=19$m=19456,t=2,p=1$' || repeat('A', 22) || '$' || repeat('A', 43) FROM o RETURNING user_id::text`,
			spare: `WITH u AS (INSERT INTO pandokos.app_user (sign_in) VALUES ('local') RETURNING id)
INSERT INTO pandokos.organization_user (organization_id, user_id) SELECT $1::uuid, u.id FROM u`,
			insertAs: `INSERT INTO pandokos.organization_local_account (organization_id, user_id, username, password_hash)
SELECT ou.organization_id, ou.user_id, ` + name + `, '$argon2id$v=19$m=19456,t=2,p=1$' || repeat('A', 22) || '$' || repeat('A', 43)
  FROM pandokos.organization_user ou WHERE ou.organization_id = $1::uuid
   AND NOT EXISTS (SELECT 1 FROM pandokos.organization_local_account a WHERE a.user_id = ou.user_id) LIMIT 1`,
			update: `must_change = false`,
			access: map[string]string{"admin/platform": "SIU", "admin/organization": "SIU"},
		},
	}
}

// TestIdentityTableMatrix is T-1472: for each of the eight tables of 0022, every runtime role in every scope (none,
// a tenant, the platform, organization A, organization B) selects, inserts, updates and deletes what sections 5.3
// to 5.6 say, in its own organization and nowhere else, and the rows of a tenant's mappings are the tenant's.
func TestIdentityTableMatrix(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	super := d.Super(t)
	orgA, orgB, orgC := dbtest.NewOrganization(t, d), dbtest.NewOrganization(t, d), dbtest.NewOrganization(t, d)
	tenantA := d.SeedOrganizationTenant(t, orgA, "identity-matrix-a")
	scopes := []matrixScope{
		{name: "", label: "none"},
		{name: "tenant", label: "tenant", settings: []setting{{"app.tenant_id", tenantA.String()}}},
		{name: "platform", label: "platform", settings: []setting{{"app.scope", "platform"}}},
		{name: "organization", label: "organization-a", settings: orgSession(orgA), org: "A"},
		{name: "organization", label: "organization-b", settings: orgSession(orgB), org: "B"},
	}
	for _, tb := range identityTables() {
		t.Run(tb.table, func(t *testing.T) {
			key := tb.key
			if key == "" {
				key = "id"
			}
			col := pgx.Identifier{key}.Sanitize()
			tbl := table(tb.table)
			insertAs := tb.insertAs
			if insertAs == "" {
				insertAs = tb.insert
			}
			fixture := func(org organization.ID) string {
				t.Helper()
				var k string
				args := []any{org.String()}[:countArgs(tb.insert)]
				if err := super.QueryRow(ctx(t), tb.insert, args...).Scan(&k); err != nil {
					t.Fatalf("fixture: %v", err)
				}
				return k
			}
			keyA, keyB := fixture(orgA), fixture(orgB)
			if tb.spare != "" {
				for _, o := range []organization.ID{orgA, orgB, orgC} {
					if _, err := super.Exec(ctx(t), tb.spare, o.String()); err != nil {
						t.Fatalf("spare row: %v", err)
					}
				}
			}
			keys := []string{keyA, keyB}
			for _, role := range runtimeRoles {
				conn := d.Connect(t, role)
				for _, sc := range scopes {
					allowed := tb.access[role+"/"+sc.name]
					id := role + "/" + sc.label
					own := map[string]bool{}
					switch {
					case sc.label == "platform" && (tb.global || strings.Contains(allowed, "S")):
						own[keyA], own[keyB] = true, true
					case sc.label == "organization-a" && !tb.global:
						own[keyA] = true
					case sc.label == "organization-b" && !tb.global:
						own[keyB] = true
					}
					rows, _, err := attempt(t, conn, sc.settings, `SELECT `+col+`::text FROM `+tbl+` WHERE `+col+`::text = ANY($1)`, keys)
					if err != nil && sqlstate(err) != insufficientPrivilege {
						t.Errorf("%s: select: %v", id, err)
					}
					var want []string
					if strings.Contains(allowed, "S") {
						for _, k := range keys {
							if own[k] {
								want = append(want, k)
							}
						}
						if err != nil {
							t.Errorf("%s: select refused: %v", id, err)
						}
					}
					sort.Strings(rows)
					sort.Strings(want)
					if err == nil && !slices.Equal(rows, want) {
						t.Errorf("%s: select returned %v, want %v", id, rows, want)
					}
					target := orgA
					switch sc.label {
					case "organization-b":
						target = orgB
					case "platform":
						target = orgC
					}
					_, n, err := attempt(t, conn, sc.settings, withoutReturning(insertAs), []any{target.String()}[:countArgs(insertAs)]...)
					switch {
					case strings.Contains(allowed, "I") && (err != nil || n != 1):
						t.Errorf("%s: insert refused: %d rows, %v", id, n, err)
					case !strings.Contains(allowed, "I") && err == nil && n > 0:
						t.Errorf("%s: insert accepted, want it refused", id)
					}
					if sc.name == "organization" && !tb.global {
						other := orgB
						if sc.label == "organization-b" {
							other = orgA
						}
						if _, n, err := attempt(t, conn, sc.settings, withoutReturning(insertAs), []any{other.String()}[:countArgs(insertAs)]...); err == nil && n > 0 {
							t.Errorf("%s: insert for another organization accepted", id)
						}
					}
					for i, k := range keys {
						_, n, err := attempt(t, conn, sc.settings, `UPDATE `+tbl+` SET `+tb.update+` WHERE `+col+`::text = $1`, k)
						if err != nil && sqlstate(err) != insufficientPrivilege {
							t.Errorf("%s: update of row %d: %v", id, i, err)
							continue
						}
						if strings.Contains(allowed, "U") && own[k] {
							if err != nil || n != 1 {
								t.Errorf("%s: update of own row %d: %d rows, %v, want 1", id, i, n, err)
							}
						} else if err == nil && n != 0 {
							t.Errorf("%s: update of row %d changed %d rows, want none", id, i, n)
						}
					}
					for i, k := range keys {
						_, n, err := attempt(t, conn, sc.settings, `DELETE FROM `+tbl+` WHERE `+col+`::text = $1`, k)
						if err != nil && sqlstate(err) != insufficientPrivilege {
							t.Errorf("%s: delete of row %d: %v", id, i, err)
							continue
						}
						if strings.Contains(allowed, "D") && own[k] {
							if err != nil || n != 1 {
								t.Errorf("%s: delete of own row %d: %d rows, %v, want 1", id, i, n, err)
							}
						} else if err == nil && n != 0 {
							t.Errorf("%s: delete of row %d removed %d rows", id, i, n)
						}
					}
				}
			}
			var left int
			if err := super.QueryRow(ctx(t), `SELECT count(*) FROM `+tbl+` WHERE `+col+`::text = ANY($1)`, keys).Scan(&left); err != nil || left != 2 {
				t.Errorf("%d fixture rows left, %v, want 2", left, err)
			}
		})
	}

	t.Run("identity_mapping: the rows of a tenant are the tenant's", func(t *testing.T) {
		tenantB := d.SeedOrganizationTenant(t, orgA, "identity-matrix-b") // the same organization, another tenant
		iss := d.SeedOrganizationIssuer(t, orgA)
		saA, saB := d.SeedServiceAccount(t, tenantA, "sa-a"), d.SeedServiceAccount(t, tenantB, "sa-b")
		mA := d.SeedTenantIdentityMapping(t, orgA, iss.ID, tenantA, saA, "subject-a")
		mB := d.SeedTenantIdentityMapping(t, orgA, iss.ID, tenantB, saB, "subject-b")
		sessionA := []setting{{"app.tenant_id", tenantA.String()}}
		rows := func(role string, settings []setting) []string {
			t.Helper()
			r, _, err := attempt(t, d.Connect(t, role), settings, `SELECT id::text FROM pandokos.identity_mapping WHERE id = ANY($1)`, []string{mA, mB})
			if err != nil {
				t.Fatalf("%s: %v", role, err)
			}
			return r
		}
		for _, role := range []string{"admin", "gateway"} {
			if got := rows(role, sessionA); !slices.Equal(got, []string{mA}) {
				t.Errorf("%s in the session of tenant A reads %v, want only A's mapping", role, got)
			}
			if got := rows(role, nil); len(got) != 0 {
				t.Errorf("%s without a scope reads %v", role, got)
			}
			if got := rows(role, orgSession(orgA)); len(got) != 0 {
				t.Errorf("%s in the organization scope reads %v: the organization reads no tenant's mapping", role, got)
			}
			if got := rows(role, []setting{{"app.scope", "platform"}}); len(got) != 0 {
				t.Errorf("%s in the platform scope reads %v", role, got)
			}
		}
		if _, n, err := attempt(t, d.Connect(t, "gateway"), sessionA, `DELETE FROM pandokos.identity_mapping WHERE id = $1`, mA); err == nil && n != 0 {
			t.Error("the gateway deleted a mapping")
		}
		if _, n, err := attempt(t, d.Connect(t, "admin"), sessionA, `DELETE FROM pandokos.identity_mapping WHERE id = $1`, mB); err != nil || n != 0 {
			t.Errorf("tenant A deleting B's mapping: %d rows, %v, want none", n, err)
		}
		if _, n, err := attempt(t, d.Connect(t, "admin"), sessionA, `DELETE FROM pandokos.identity_mapping WHERE id = $1`, mA); err != nil || n != 1 {
			t.Errorf("tenant A deleting its own mapping: %d rows, %v, want 1", n, err)
		}
		// A tenant inserts for its own accounts only.
		if _, _, err := attempt(t, d.Connect(t, "admin"), sessionA, `INSERT INTO pandokos.identity_mapping (organization_id, issuer_id, subject, tenant_id, service_account_id)
			VALUES ($1::uuid, $2::uuid, 'sneaky', $3::uuid, $4::uuid)`, orgA.String(), iss.ID, tenantB.String(), saB); err == nil {
			t.Error("tenant A mapped an identity onto an account of tenant B")
		}
	})
}

// TestIdentityNewTablesAreAllCovered is the second half of T-1472: the eight tables are the ones 0022 creates, and a
// table it creates that the matrix does not name fails the test.
func TestIdentityNewTablesAreAllCovered(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	rows, err := d.Super(t).Query(ctx(t), `SELECT c.relname FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'pandokos' AND c.relkind = 'r' AND c.relname = ANY($1) ORDER BY 1`,
		[]string{"platform_service_account", "platform_key_account", "platform_subject_mapping", "organization_service_account",
			"organization_issuer", "identity_mapping", "organization_user", "organization_local_account"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	var covered []string
	for _, tb := range identityTables() {
		covered = append(covered, tb.table)
	}
	sort.Strings(covered)
	if len(got) != 8 || !slices.Equal(got, covered) {
		t.Errorf("tables %v, the matrix covers %v, want the same eight", got, covered)
	}
	var count int
	if err := d.Super(t).QueryRow(ctx(t), `SELECT count(*) FROM pandokos.schema_migration WHERE version = 22`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("migration 22 is not applied: %d %v", count, err)
	}
	// A table that migration 0022 created and the list above does not name.
	created, err := d.Super(t).Query(ctx(t), `SELECT c.relname FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'pandokos' AND c.relkind = 'r' AND (c.relname LIKE '%service_account' OR c.relname LIKE '%subject_mapping'
			OR c.relname LIKE 'identity_%' OR c.relname LIKE 'organization_issuer%' OR c.relname LIKE 'organization_user%'
			OR c.relname LIKE 'organization_local_%' OR c.relname LIKE 'platform_key_account%') ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	names, err := pgx.CollectRows(created, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	known := map[string]bool{"service_account": true, "subject_mapping": true, "organization_user_identity": true, // tables of v0.4 that the patterns also match, and the identities of sprint 13.4, which Spec.Organization covers
		"connection_service_account": true} // the access list of a connection of the credential broker: no identity of its own
	for _, n := range names {
		if !slices.Contains(covered, n) && !known[n] {
			t.Errorf("table %s looks like an identity table and the matrix of T-1472 does not name it", n)
		}
	}
}

// identityFunctions is every definer function that 0022 adds, with what it returns: the functions the organization
// lints reach by name (identityDefiners) and the ones of the token path, the conversion and the platform.
func identityFunctions() map[string]string {
	all := map[string]string{
		"platform_keys_adopt":       "integer",
		"platform_key_account_sync": "trigger",
		"issuer_resolve":            "TABLE(scope text, organization_id uuid, issuer_id uuid, legacy boolean)",
		"identity_lookup":           "TABLE(organization_id uuid, tenant_id uuid, mapping_id uuid)",
		"identity_mapping_guard":    "trigger",
		"platform_issuer_convert":   "text",
		"identity_convert":          "jsonb",
		"identity_legacy":           "TABLE(kind text, issuer_id uuid, issuer_name text, subject text, tenants bigint, organizations bigint, reason text)",
		"identity_split_pending":    "integer",
	}
	for name, result := range identityDefiners {
		all[name] = result
	}
	return all
}

// TestIdentityDefinerFunctions is T-1473: every definer function of 0022 is in the harness list, follows L-22 (the
// lint finds nothing), refuses the scope that is not its own, and returns exactly the columns it lists:
// organization_users never a password hash, tenant_organization_issuers and organization_issuer_registration the
// metadata of a registration only.
func TestIdentityDefinerFunctions(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	super := d.Super(t)
	spec := DefaultSpec()
	for name, result := range identityFunctions() {
		if !slices.Contains(spec.SecurityDefiner, name) {
			t.Errorf("%s is not in Spec.SecurityDefiner", name)
		}
		var def bool
		var res string
		if err := super.QueryRow(ctx(t), `SELECT p.prosecdef, pg_catalog.pg_get_function_result(p.oid) FROM pg_catalog.pg_proc p
			JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname = 'pandokos' AND p.proname = $1`, name).Scan(&def, &res); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if !def || res != result {
			t.Errorf("%s: SECURITY DEFINER %v returning %q, want true and %q", name, def, res, result)
		}
	}
	if findings, err := Lint(ctx(t), super, spec); err != nil || len(findings) != 0 {
		t.Errorf("the lint finds %+v (%v): L-22 and the other rules must hold for the functions of 0022", findings, err)
	}

	orgA, orgB := dbtest.NewOrganization(t, d), dbtest.NewOrganization(t, d)
	tenantA := d.SeedOrganizationTenant(t, orgA, "identity-def-a")
	d.SeedOrganizationTenant(t, orgB, "identity-def-b")
	platform := []setting{{"app.scope", "platform"}}
	asTenant := []setting{{"app.tenant_id", tenantA.String()}}
	zero := "'00000000-0000-0000-0000-000000000000'"
	refused := []struct {
		name, sql string
		session   []setting
	}{
		{"platform_keys_adopt without a scope", `SELECT pandokos.platform_keys_adopt()`, nil},
		{"platform_keys_adopt in a tenant", `SELECT pandokos.platform_keys_adopt()`, asTenant},
		{"platform_keys_adopt in an organization", `SELECT pandokos.platform_keys_adopt()`, orgSession(orgA)},
		{"identity_convert without a scope", `SELECT pandokos.identity_convert()`, nil},
		{"identity_convert in a tenant", `SELECT pandokos.identity_convert()`, asTenant},
		{"identity_convert in an organization", `SELECT pandokos.identity_convert()`, orgSession(orgA)},
		{"identity_legacy in a tenant", `SELECT * FROM pandokos.identity_legacy()`, asTenant},
		{"identity_legacy in an organization", `SELECT * FROM pandokos.identity_legacy()`, orgSession(orgA)},
		{"identity_split_pending in a tenant", `SELECT pandokos.identity_split_pending()`, asTenant},
		{"identity_split_pending in an organization", `SELECT pandokos.identity_split_pending()`, orgSession(orgA)},
		{"platform_issuer_convert in an organization", `SELECT pandokos.platform_issuer_convert(` + zero + `::uuid)`, orgSession(orgA)},
		{"platform_issuer_convert in a tenant", `SELECT pandokos.platform_issuer_convert(` + zero + `::uuid)`, asTenant},
		{"organization_user_create in the platform without an organization", `SELECT pandokos.organization_user_create(NULL, 'x', '', '{}')`, platform},
		{"organization_user_create in a tenant", `SELECT pandokos.organization_user_create(NULL, 'x', '', '{}')`, asTenant},
		{"organization_user_update in the platform", `SELECT pandokos.organization_user_update(` + zero + `::uuid, 'x', NULL, NULL)`, platform},
		{"organization_user_release in the platform", `SELECT pandokos.organization_user_release(` + zero + `::uuid, true, NULL)`, platform},
		{"organization_users in the platform", `SELECT * FROM pandokos.organization_users(NULL, NULL, 10)`, platform},
		{"organization_users in a tenant", `SELECT * FROM pandokos.organization_users(NULL, NULL, 10)`, asTenant},
		{"organization_user_tenants in the platform", `SELECT * FROM pandokos.organization_user_tenants(` + zero + `::uuid)`, platform},
		{"organization_support_open in the platform", `SELECT pandokos.organization_support_open(` + zero + `::uuid, 'user', 'u', 'n', '', 'r', '{}', '', now() + interval '1 hour')`, platform},
		{"organization_support_open in a tenant", `SELECT pandokos.organization_support_open(` + zero + `::uuid, 'user', 'u', 'n', '', 'r', '{}', '', now() + interval '1 hour')`, asTenant},
	}
	for _, r := range refused {
		t.Run("refuses: "+r.name, func(t *testing.T) {
			if _, _, err := attempt(t, d.Connect(t, "admin"), r.session, r.sql); sqlstate(err) != insufficientPrivilege {
				t.Errorf("%v, want SQLSTATE %s", err, insufficientPrivilege)
			}
		})
	}
	t.Run("the worker role refuses the platform functions outside the platform scope", func(t *testing.T) {
		if _, _, err := attempt(t, d.Connect(t, "worker"), asTenant, `SELECT pandokos.identity_convert()`); sqlstate(err) != insufficientPrivilege {
			t.Errorf("%v", err)
		}
	})

	t.Run("organization_users returns no hash", func(t *testing.T) {
		d.SeedOrganizationUser(t, orgA, "someone")
		err := inSessionSettings(t, d.Connect(t, "admin"), orgSession(orgA), func(c context.Context, tx pgx.Tx) error {
			rows, err := tx.Query(c, `SELECT * FROM pandokos.organization_users(NULL, NULL, 10)`)
			if err != nil {
				return err
			}
			defer rows.Close()
			var cols []string
			for _, f := range rows.FieldDescriptions() {
				cols = append(cols, f.Name)
			}
			want := []string{"id", "display_name", "email", "state", "state_changed_at", "roles", "username", "must_change", "password_expires_at", "split", "created_at", "updated_at", "sign_in"}
			if !slices.Equal(cols, want) {
				t.Errorf("columns %v, want %v", cols, want)
			}
			n := 0
			for rows.Next() {
				vals, err := rows.Values()
				if err != nil {
					return err
				}
				for _, v := range vals {
					if s, ok := v.(string); ok && strings.Contains(s, "argon2") {
						t.Errorf("a hash in %q", s)
					}
				}
				n++
			}
			if n != 1 {
				t.Errorf("%d users, want the one of the organization", n)
			}
			return rows.Err()
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("tenant_organization_issuers returns the issuers of the tenant's organization and their metadata only", func(t *testing.T) {
		issA, issB := d.SeedOrganizationIssuer(t, orgA), d.SeedOrganizationIssuer(t, orgB)
		err := inSessionSettings(t, d.Connect(t, "admin"), asTenant, func(c context.Context, tx pgx.Tx) error {
			rows, err := tx.Query(c, `SELECT * FROM pandokos.tenant_organization_issuers()`)
			if err != nil {
				return err
			}
			defer rows.Close()
			var cols []string
			for _, f := range rows.FieldDescriptions() {
				cols = append(cols, f.Name)
			}
			want := []string{"id", "name", "description", "issuer", "audience", "subject_claim", "enabled", "require_certificate_binding", "created_at", "updated_at"}
			if !slices.Equal(cols, want) {
				t.Errorf("columns %v, want %v", cols, want)
			}
			var ids []string
			for rows.Next() {
				vals, err := rows.Values()
				if err != nil {
					return err
				}
				id := vals[0].([16]byte)
				ids = append(ids, uuidText(id))
			}
			if !slices.Equal(ids, []string{issA.ID}) {
				t.Errorf("the tenant reads %v, want only %s (of its organization; %s is another's)", ids, issA.ID, issB.ID)
			}
			return rows.Err()
		})
		if err != nil {
			t.Fatal(err)
		}
		// Without a tenant the function returns nothing.
		var n int
		err = inSessionSettings(t, d.Connect(t, "admin"), nil, func(c context.Context, tx pgx.Tx) error {
			return tx.QueryRow(c, `SELECT count(*) FROM pandokos.tenant_organization_issuers()`).Scan(&n)
		})
		if err != nil || n != 0 {
			t.Errorf("without a tenant: %d rows, %v", n, err)
		}
	})
}

func uuidText(b [16]byte) string {
	const hex = "0123456789abcdef"
	out := make([]byte, 0, 36)
	for i, c := range b {
		if i == 4 || i == 6 || i == 8 || i == 10 {
			out = append(out, '-')
		}
		out = append(out, hex[c>>4], hex[c&15])
	}
	return string(out)
}

// TestIdentityOwnerPoliciesGiveNoRuntimeRoleARow is T-1474: the policies that 0022 adds for pandokos_owner (so that
// its functions can read and write tables of v0.4) name the owner alone, and each runtime role reads and writes the
// same rows of those tables before and after the migration.
func TestIdentityOwnerPoliciesGiveNoRuntimeRoleARow(t *testing.T) {
	t.Parallel()
	d := dbtest.New(t)
	d.MigrateTo(t, 21)
	super := d.Super(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := super.Exec(ctx(t), sql, args...); err != nil {
			t.Fatalf("%v\n%s", err, sql)
		}
	}
	tn := d.SeedTenant(t, "owner-policies")
	exec(`INSERT INTO pandokos.platform_key (key_id, description, role, secret_hash) VALUES ('pownerpoliciesaaa', 'k', 'platform-admin', sha256('x'))`)
	exec(`INSERT INTO pandokos.platform_issuer (name, issuer, audience, tenant_claim) VALUES ('owner-policies', 'https://owner-policies.example', 'a', 'org')`)
	exec(`INSERT INTO pandokos.app_user (sign_in, display_name) VALUES ('local', 'platform person')`)
	exec(`INSERT INTO pandokos.app_user (sign_in, tenant_id, display_name) VALUES ('local', $1::uuid, 'tenant person')`, tn.String())
	exec(`INSERT INTO pandokos.platform_audit_event (actor_type, actor_name, action, resource_type, outcome) VALUES ('host', 'x', 'test.row', 'x', 'success')`)
	exec(`INSERT INTO pandokos.support_action (tenant_id, actor_type, actor_id, actor_name, reason, permissions, expires_at)
		VALUES ($1::uuid, 'platform', 'k', 'k', 'r', '{member:read}', now() + interval '1 hour')`, tn.String())

	probes := []struct{ table, update, where string }{
		{"platform_key", "description = description", "key_id = 'pownerpoliciesaaa'"}, {"platform_issuer", "description = description", "name = 'owner-policies'"},
		{"app_user", "display_name = display_name", "display_name LIKE '% person'"}, {"platform_audit_event", "", "action = 'test.row'"}, {"support_action", "reason = reason", "reason = 'r'"},
		{"platform_role_assignment", "", ""}, {"user_session", "", ""}, {"signin_throttle", "", ""},
	}
	scopes := map[string][]setting{"none": nil, "tenant": {{"app.tenant_id", tn.String()}}, "platform": {{"app.scope", "platform"}}}
	snapshot := func() map[string]string {
		out := map[string]string{}
		for _, role := range runtimeRoles {
			conn := d.Connect(t, role)
			for sc, settings := range scopes {
				for _, p := range probes {
					cell := role + "/" + sc + "/" + p.table
					where := ""
					if p.where != "" {
						where = " WHERE " + p.where
					}
					rows, _, err := attempt(t, conn, settings, `SELECT count(*)::text FROM `+table(p.table)+where)
					res := strings.Join(rows, "") + "/" + sqlstate(err)
					_, n, err := attempt(t, conn, settings, `DELETE FROM `+table(p.table)+where)
					res += "/delete:" + sqlstate(err) + ":" + string(rune('0'+n%10))
					if p.update != "" {
						_, n, err = attempt(t, conn, settings, `UPDATE `+table(p.table)+` SET `+p.update+where)
						res += "/update:" + sqlstate(err) + ":" + string(rune('0'+n%10))
					}
					out[cell] = res
				}
			}
		}
		return out
	}
	before := snapshot()
	d.Migrate(t)
	after := snapshot()
	for cell, was := range before {
		if after[cell] != was {
			t.Errorf("%s: %s before 0022 and %s after: an owner policy reaches a runtime role", cell, was, after[cell])
		}
	}
	rows, err := super.Query(ctx(t), `SELECT tablename || '.' || policyname FROM pg_catalog.pg_policies
		WHERE schemaname = 'pandokos' AND 'pandokos_owner' = ANY (roles) AND cardinality(roles) > 1 ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	shared, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(shared) != 0 {
		t.Errorf("policies that name the owner and another role: %v %v", shared, err)
	}
}

// TestIdentityGatewayRole is T-1475: the gateway role holds SELECT on identity_mapping and nothing else of the new
// tables, executes the four functions of the token path and no other function of 0022, and reads the mappings of
// the session's tenant only.
func TestIdentityGatewayRole(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	super := d.Super(t)
	for _, tbl := range []string{"platform_service_account", "platform_key_account", "platform_subject_mapping", "organization_service_account",
		"organization_issuer", "identity_mapping", "organization_user", "organization_local_account"} {
		for _, priv := range []string{"SELECT", "INSERT", "UPDATE", "DELETE", "TRUNCATE", "REFERENCES", "TRIGGER"} {
			var has, cols bool
			if err := super.QueryRow(ctx(t), `SELECT has_table_privilege('pandokos_gateway', $1, $2),
				EXISTS (SELECT 1 FROM information_schema.column_privileges WHERE grantee = 'pandokos_gateway' AND table_schema = 'pandokos'
				AND table_name = $3 AND privilege_type = $2)`, "pandokos."+tbl, priv, tbl).Scan(&has, &cols); err != nil {
				t.Fatal(err)
			}
			want := tbl == "identity_mapping" && priv == "SELECT"
			if has != want || (cols && !want) {
				t.Errorf("gateway %s on %s: table-level %v column-level %v, want %v", priv, tbl, has, cols, want)
			}
		}
	}
	var names []string
	for name := range identityFunctions() {
		names = append(names, name)
	}
	rows, err := super.Query(ctx(t), `SELECT p.proname FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
		WHERE n.nspname = 'pandokos' AND p.proname = ANY($1) AND has_function_privilege('pandokos_gateway', p.oid, 'EXECUTE') ORDER BY 1`, names)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"identity_lookup", "issuer_resolve", "organization_issuer_registration", "record_organization_token_failure"}
	if !slices.Equal(got, want) {
		t.Errorf("the gateway executes %v among the functions of 0022, want %v", got, want)
	}

	org := dbtest.NewOrganization(t, d)
	a, b := d.SeedOrganizationTenant(t, org, "gw-id-a"), d.SeedOrganizationTenant(t, org, "gw-id-b")
	iss := d.SeedOrganizationIssuer(t, org)
	mA := d.SeedTenantIdentityMapping(t, org, iss.ID, a, d.SeedServiceAccount(t, a, "sa"), "alpha")
	mB := d.SeedTenantIdentityMapping(t, org, iss.ID, b, d.SeedServiceAccount(t, b, "sa"), "beta")
	rs, _, err := attempt(t, d.Connect(t, "gateway"), []setting{{"app.tenant_id", a.String()}}, `SELECT id::text FROM pandokos.identity_mapping`)
	if err != nil || !slices.Equal(rs, []string{mA}) {
		t.Errorf("the gateway in the session of A reads %v (%v), want %s and not %s", rs, err, mA, mB)
	}
	if rs, _, err = attempt(t, d.Connect(t, "gateway"), nil, `SELECT id::text FROM pandokos.identity_mapping`); err != nil || len(rs) != 0 {
		t.Errorf("the gateway without a session reads %v (%v)", rs, err)
	}
	// The functions of the token path answer without a scope, and answer metadata only.
	for _, sql := range []string{
		`SELECT count(*) FROM pandokos.issuer_resolve('https://nobody.example', ARRAY['x'])`,
		`SELECT count(*) FROM pandokos.organization_issuer_registration('` + iss.ID + `')`,
		`SELECT count(*) FROM pandokos.identity_lookup('` + iss.ID + `', 'alpha')`,
	} {
		if _, _, err := attempt(t, d.Connect(t, "gateway"), nil, sql); err != nil {
			t.Errorf("%s: %v", sql, err)
		}
	}
}

// TestIdentityMappingRules is T-1476: one identity twice in one tenant, in two tenants, in a tenant and in the
// organization is a unique violation each; a tenant of another organization is refused; a mapping is immutable but
// for its description; the organization scope sees and writes the rows without a tenant only.
func TestIdentityMappingRules(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	super := d.Super(t)
	orgA, orgB := dbtest.NewOrganization(t, d), dbtest.NewOrganization(t, d)
	t1, t2 := d.SeedOrganizationTenant(t, orgA, "map-1"), d.SeedOrganizationTenant(t, orgA, "map-2")
	tOther := d.SeedOrganizationTenant(t, orgB, "map-other")
	iss := d.SeedOrganizationIssuer(t, orgA)
	sa1a, sa1b, sa2 := d.SeedServiceAccount(t, t1, "one-a"), d.SeedServiceAccount(t, t1, "one-b"), d.SeedServiceAccount(t, t2, "two")
	saOther := d.SeedServiceAccount(t, tOther, "other")
	orgAccount := d.SeedOrganizationServiceAccount(t, orgA, "operator")
	first := d.SeedTenantIdentityMapping(t, orgA, iss.ID, t1, sa1a, "workload")

	insert := func(tid, sa, subject string, orgAcct bool) error {
		if orgAcct {
			_, err := super.Exec(ctx(t), `INSERT INTO pandokos.identity_mapping (organization_id, issuer_id, subject, organization_service_account_id)
				VALUES ($1::uuid, $2::uuid, $3, $4::uuid)`, orgA.String(), iss.ID, subject, sa)
			return err
		}
		_, err := super.Exec(ctx(t), `INSERT INTO pandokos.identity_mapping (organization_id, issuer_id, subject, tenant_id, service_account_id)
			VALUES ($1::uuid, $2::uuid, $3, $4::uuid, $5::uuid)`, orgA.String(), iss.ID, subject, tid, sa)
		return err
	}
	for name, err := range map[string]error{
		"in the same tenant":                  insert(t1.String(), sa1b, "workload", false),
		"in two tenants":                      insert(t2.String(), sa2, "workload", false),
		"in a tenant and in the organization": insert("", orgAccount, "workload", true),
	} {
		if sqlstate(err) != uniqueViolation {
			t.Errorf("one identity twice %s: %v, want a unique violation", name, err)
		}
	}
	// The other way round: the organization first, then a tenant.
	if err := insert("", orgAccount, "operator-identity", true); err != nil {
		t.Fatal(err)
	}
	if err := insert(t2.String(), sa2, "operator-identity", false); sqlstate(err) != uniqueViolation {
		t.Errorf("an identity of the organization mapped in a tenant: %v", err)
	}
	// The same subject under another issuer is another identity.
	other := d.SeedOrganizationIssuer(t, orgA)
	if _, err := super.Exec(ctx(t), `INSERT INTO pandokos.identity_mapping (organization_id, issuer_id, subject, tenant_id, service_account_id)
		VALUES ($1::uuid, $2::uuid, 'workload', $3::uuid, $4::uuid)`, orgA.String(), other.ID, t2.String(), sa2); err != nil {
		t.Errorf("the same subject under another issuer: %v", err)
	}
	// A tenant of another organization.
	_, err := super.Exec(ctx(t), `INSERT INTO pandokos.identity_mapping (organization_id, issuer_id, subject, tenant_id, service_account_id)
		VALUES ($1::uuid, $2::uuid, 'foreign', $3::uuid, $4::uuid)`, orgA.String(), iss.ID, tOther.String(), saOther)
	if sqlstate(err) != foreignKey {
		t.Errorf("a tenant of another organization: %v, want a foreign key violation", err)
	}
	// Immutable but for the description.
	for _, change := range []string{`subject = 'renamed'`, `issuer_id = '` + other.ID + `'`, `service_account_id = '` + sa1b + `'`, `tenant_id = '` + t2.String() + `'`} {
		if _, err := super.Exec(ctx(t), `UPDATE pandokos.identity_mapping SET `+change+` WHERE id = $1::uuid`, first); err == nil {
			t.Errorf("a mapping changed by %s", change)
		}
	}
	if _, err := super.Exec(ctx(t), `UPDATE pandokos.identity_mapping SET description = 'the one' WHERE id = $1::uuid`, first); err != nil {
		t.Errorf("the description: %v", err)
	}
	// The organization scope.
	conn := d.Connect(t, "admin")
	rows, _, err := attempt(t, conn, orgSession(orgA), `SELECT subject FROM pandokos.identity_mapping WHERE organization_id = $1::uuid ORDER BY subject`, orgA.String())
	if err != nil || !slices.Equal(rows, []string{"operator-identity"}) {
		t.Errorf("the organization reads %v (%v), want its own mapping only", rows, err)
	}
	if _, _, err := attempt(t, conn, orgSession(orgA), `INSERT INTO pandokos.identity_mapping (organization_id, issuer_id, subject, tenant_id, service_account_id)
		VALUES ($1::uuid, $2::uuid, 'sneaky', $3::uuid, $4::uuid)`, orgA.String(), iss.ID, t1.String(), sa1b); sqlstate(err) != insufficientPrivilege {
		t.Errorf("the organization maps onto an account of a tenant: %v", err)
	}
	if _, n, err := attempt(t, conn, orgSession(orgA), `DELETE FROM pandokos.identity_mapping WHERE id = $1::uuid`, first); err != nil || n != 0 {
		t.Errorf("the organization deletes a tenant's mapping: %d rows, %v", n, err)
	}
	if _, n, err := attempt(t, conn, orgSession(orgA), `INSERT INTO pandokos.identity_mapping (organization_id, issuer_id, subject, organization_service_account_id)
		VALUES ($1::uuid, $2::uuid, 'own', $3::uuid)`, orgA.String(), iss.ID, orgAccount); err != nil || n != 1 {
		t.Errorf("the organization maps onto its own account: %d rows, %v", n, err)
	}
}

// TestIdentityIssuerPairs is T-1477: the pair (issuer, audience) is unique in the installation across organization
// issuers, platform issuers and the trusted issuers of v0.4, whichever is registered first, and a mirrored issuer
// takes no second row of the directory.
func TestIdentityIssuerPairs(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	super := d.Super(t)
	orgA, orgB := dbtest.NewOrganization(t, d), dbtest.NewOrganization(t, d)
	tn := d.SeedOrganizationTenant(t, orgA, "pairs")
	insert := func(kind, pairIssuer, audience string) error {
		var err error
		switch kind {
		case "organization":
			_, err = super.Exec(ctx(t), `INSERT INTO pandokos.organization_issuer (organization_id, name, issuer, audience)
				VALUES ($1::uuid, 'n-' || substr(md5(random()::text), 1, 10), $2, $3)`, orgB.String(), pairIssuer, audience)
		case "platform":
			_, err = super.Exec(ctx(t), `INSERT INTO pandokos.platform_issuer (name, issuer, audience, tenant_claim)
				VALUES ('n-' || substr(md5(random()::text), 1, 10), $1, $2, 'org')`, pairIssuer, audience)
		case "tenant":
			_, err = super.Exec(ctx(t), `INSERT INTO pandokos.trusted_issuer (tenant_id, name, issuer, audience)
				VALUES ($1::uuid, 'n-' || substr(md5(random()::text), 1, 10), $2, $3)`, tn.String(), pairIssuer, audience)
		}
		return err
	}
	kinds := []string{"organization", "platform", "tenant"}
	for _, first := range kinds {
		for _, second := range kinds {
			issuer, audience := "https://pair-"+first+"-"+second+".example", "aud-"+first+"-"+second
			if err := insert(first, issuer, audience); err != nil {
				t.Fatalf("%s first: %v", first, err)
			}
			if err := insert(second, issuer, audience); sqlstate(err) != uniqueViolation {
				t.Errorf("a %s issuer with the pair of a %s issuer: %v, want a unique violation", second, first, err)
			}
			// The same issuer with another audience is another registration.
			if err := insert(second, issuer, audience+"-other"); err != nil {
				t.Errorf("a %s issuer with another audience: %v", second, err)
			}
		}
	}
	t.Run("a mirrored issuer does not take a second directory row", func(t *testing.T) {
		li := d.SeedLegacyIssuer(t, dbtest.LegacyTenantIssuer, tn)
		count := func() int {
			return d.Count(t, `SELECT count(*)::int FROM pandokos.issuer_directory WHERE issuer = $1 AND audience = $2`, li.Issuer, li.Audience)
		}
		if n := count(); n != 1 {
			t.Fatalf("%d directory rows for a tenant issuer, want 1", n)
		}
		inPlatformAdminCommit(t, d, `SELECT pandokos.identity_convert()`)
		if n := d.Count(t, `SELECT count(*)::int FROM pandokos.organization_issuer WHERE id = $1::uuid AND legacy_source = 'tenant'`, li.ID); n != 1 {
			t.Fatalf("the issuer is not mirrored: %d", n)
		}
		if n := count(); n != 1 {
			t.Errorf("%d directory rows once mirrored, want the tenant issuer's one", n)
		}
		if err := insert("organization", li.Issuer, li.Audience); sqlstate(err) != uniqueViolation {
			t.Errorf("an organization issuer with the pair of a mirrored one: %v", err)
		}
	})
}

// inPlatformAdminCommit runs one statement as the admin role in the platform scope and commits it.
func inPlatformAdminCommit(t *testing.T, d *dbtest.Database, sql string) {
	t.Helper()
	conn := d.Connect(t, "admin")
	c := ctx(t)
	tx, err := conn.Begin(c)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(c) }()
	if _, err := tx.Exec(c, `SELECT pg_catalog.set_config('app.scope', 'platform', true)`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(c, sql); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	if err := tx.Commit(c); err != nil {
		t.Fatal(err)
	}
}

// TestIdentityIssuerResolution is T-1478: issuer_lookup, which v0.4 instances call, never returns the scope
// organization; issuer_resolve returns the organization issuer for a mirrored pair, and legacy for a platform issuer
// that lists tenants.
func TestIdentityIssuerResolution(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	org := dbtest.NewOrganization(t, d)
	tn := d.SeedOrganizationTenant(t, org, "resolution")
	own := d.SeedOrganizationIssuer(t, org)
	mirrored := d.SeedLegacyIssuer(t, dbtest.LegacyTenantIssuer, tn)
	listed := d.SeedLegacyIssuer(t, dbtest.LegacyPlatformIssuer, tn)
	unlisted := d.SeedLegacyIssuer(t, dbtest.LegacyPlatformIssuer)
	inPlatformAdminCommit(t, d, `SELECT pandokos.identity_convert()`)

	type resolved struct {
		scope, organization, id string
		legacy                  bool
	}
	resolve := func(role, issuer, audience string) []resolved {
		t.Helper()
		var out []resolved
		err := inSessionSettings(t, d.Connect(t, role), nil, func(c context.Context, tx pgx.Tx) error {
			rows, err := tx.Query(c, `SELECT scope, COALESCE(organization_id::text, ''), issuer_id::text, legacy FROM pandokos.issuer_resolve($1, ARRAY[$2]::text[])`, issuer, audience)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var r resolved
				if err := rows.Scan(&r.scope, &r.organization, &r.id, &r.legacy); err != nil {
					return err
				}
				out = append(out, r)
			}
			return rows.Err()
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	lookup := func(issuer, audience string) []string {
		t.Helper()
		rows, _, err := attempt(t, d.Connect(t, "gateway"), nil, `SELECT scope FROM pandokos.issuer_lookup($1, ARRAY[$2]::text[])`, issuer, audience)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	for _, role := range []string{"gateway", "admin"} {
		if got := resolve(role, own.Issuer, own.Audience); len(got) != 1 || got[0] != (resolved{"organization", org.String(), own.ID, false}) {
			t.Errorf("%s resolves the organization issuer as %+v", role, got)
		}
		if got := resolve(role, mirrored.Issuer, mirrored.Audience); len(got) != 1 || got[0] != (resolved{"organization", org.String(), mirrored.ID, false}) {
			t.Errorf("%s resolves the mirrored pair as %+v, want the organization issuer with the identifier of the tenant's", role, got)
		}
		if got := resolve(role, listed.Issuer, listed.Audience); len(got) != 1 || got[0] != (resolved{"platform", "", listed.ID, true}) {
			t.Errorf("%s resolves the platform issuer that lists a tenant as %+v, want legacy", role, got)
		}
		if got := resolve(role, unlisted.Issuer, unlisted.Audience); len(got) != 1 || got[0] != (resolved{"platform", "", unlisted.ID, false}) {
			t.Errorf("%s resolves the platform issuer with no tenant as %+v, want not legacy", role, got)
		}
		if got := resolve(role, "https://nobody.example", "x"); len(got) != 0 {
			t.Errorf("%s resolves an unknown pair as %+v", role, got)
		}
	}
	if got := lookup(own.Issuer, own.Audience); len(got) != 0 {
		t.Errorf("issuer_lookup returns %v for an organization issuer: a v0.4 instance must not be told of the third scope", got)
	}
	if got := lookup(mirrored.Issuer, mirrored.Audience); !slices.Equal(got, []string{"tenant"}) {
		t.Errorf("issuer_lookup returns %v for a mirrored pair, want the tenant issuer of v0.4", got)
	}
	if got := lookup(listed.Issuer, listed.Audience); !slices.Equal(got, []string{"platform"}) {
		t.Errorf("issuer_lookup returns %v for a platform issuer", got)
	}
}
