package isolation

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
)

// orgSession is the organization scope of org: the two settings that store.DB.WithOrganization makes.
func orgSession(org organization.ID) []setting {
	return []setting{{"app.scope", "organization"}, {"app.organization_id", org.String()}}
}

// setting is one set_config of a session.
type setting struct{ name, value string }

// attempt runs one statement in a transaction that sets the settings, and always rolls back, so that a
// statement that succeeds leaves nothing behind. It returns the rows (first column, as text) it returned, the
// rows it affected and its error.
func attempt(t *testing.T, conn *pgx.Conn, settings []setting, sql string, args ...any) (rows []string, affected int64, err error) {
	t.Helper()
	c := ctx(t)
	tx, berr := conn.Begin(c)
	if berr != nil {
		t.Fatalf("begin: %v", berr)
	}
	defer func() { _ = tx.Rollback(c) }()
	for _, s := range settings {
		if _, serr := tx.Exec(c, "SELECT pg_catalog.set_config($1, $2, true)", s.name, s.value); serr != nil {
			t.Fatalf("set %s: %v", s.name, serr)
		}
	}
	if strings.HasPrefix(strings.TrimSpace(strings.ToUpper(sql)), "SELECT") || strings.Contains(strings.ToUpper(sql), "RETURNING") {
		r, qerr := tx.Query(c, sql, args...)
		if qerr != nil {
			return nil, 0, qerr
		}
		for r.Next() {
			vals, verr := r.Values()
			if verr != nil {
				r.Close()
				return nil, 0, verr
			}
			rows = append(rows, fmt.Sprint(vals[0]))
		}
		r.Close()
		return rows, r.CommandTag().RowsAffected(), r.Err()
	}
	tag, xerr := tx.Exec(c, sql, args...)
	return nil, tag.RowsAffected(), xerr
}

// matrixScope is one of the scopes of T-1405: none, the session of a tenant, the platform, organization A and
// organization B.
type matrixScope struct {
	name     string // the scope of the Access key: platform, organization, tenant or "" for none
	label    string
	settings []setting
	org      string // "A" or "B" for an organization session
}

// TestOrganizationTableMatrix is T-1405: for every organization-scoped table of the harness, every runtime
// role in every scope (none, a tenant, the platform, organization A, organization B) selects, inserts, updates
// and deletes what the table of sprint 13.1, section 5.2 says, in its own organization and nowhere else.
func TestOrganizationTableMatrix(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	super := d.Super(t)
	spec := DefaultSpec()
	if len(spec.Organization) == 0 {
		t.Fatal("the harness lists no organization-scoped table")
	}
	orgA, orgB, orgC := dbtest.NewOrganization(t, d), dbtest.NewOrganization(t, d), dbtest.NewOrganization(t, d)
	tenantA := d.SeedOrganizationTenant(t, orgA, "matrix-tenant-a")

	scopes := []matrixScope{
		{name: "", label: "none"},
		{name: "tenant", label: "tenant", settings: []setting{{"app.tenant_id", tenantA.String()}}},
		{name: "platform", label: "platform", settings: []setting{{"app.scope", "platform"}}},
		{name: "organization", label: "organization-a", settings: orgSession(orgA), org: "A"},
		{name: "organization", label: "organization-b", settings: orgSession(orgB), org: "B"},
	}
	for _, ot := range spec.Organization {
		t.Run(ot.Table, func(t *testing.T) {
			key := ot.Key
			if key == "" {
				key = "id"
			}
			tbl := table(ot.Table)
			var keyA, keyB string
			if ot.Table == "organization_tenant" {
				keyA = tenantA.String()
				if err := super.QueryRow(ctx(t), ot.Insert, orgB.String()).Scan(&keyB); err != nil {
					t.Fatalf("fixture for B: %v", err)
				}
			} else {
				if err := super.QueryRow(ctx(t), ot.Insert, orgA.String()).Scan(&keyA); err != nil {
					t.Fatalf("fixture for A: %v", err)
				}
				if err := super.QueryRow(ctx(t), ot.Insert, orgB.String()).Scan(&keyB); err != nil {
					t.Fatalf("fixture for B: %v", err)
				}
			}
			keys := []string{keyA, keyB}
			for _, role := range runtimeRoles {
				conn := d.Connect(t, role)
				for _, sc := range scopes {
					allowed := ot.Access[role+"/"+sc.name]
					if sc.name == "" {
						allowed = ""
					}
					id := role + "/" + sc.label
					// What the scope may touch: the rows of its own organization, or all of them in the platform
					// scope, or the row of its own tenant.
					own := map[string]bool{}
					switch sc.label {
					case "platform":
						own[keyA], own[keyB] = true, true
					case "organization-a", "tenant":
						own[keyA] = true
					case "organization-b":
						own[keyB] = true
					}
					// SELECT
					rows, _, err := attempt(t, conn, sc.settings, `SELECT `+pgx.Identifier{key}.Sanitize()+`::text FROM `+tbl+` WHERE `+pgx.Identifier{key}.Sanitize()+`::text = ANY($1)`, keys)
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
					}
					if strings.Contains(allowed, "S") && err != nil {
						t.Errorf("%s: select refused: %v", id, err)
					}
					sort.Strings(rows)
					sort.Strings(want)
					if err == nil && !slices.Equal(rows, want) {
						t.Errorf("%s: select returned %v, want %v", id, rows, want)
					}
					// INSERT, for the organization of the scope (the fresh organization C for the platform, which
					// writes for any).
					target := orgA
					switch sc.label {
					case "organization-b":
						target = orgB
					case "platform":
						target = orgC
					}
					_, _, err = attempt(t, conn, sc.settings, withoutReturning(ot.Insert), target.String())
					switch {
					case strings.Contains(allowed, "I") && err != nil:
						t.Errorf("%s: insert refused: %v", id, err)
					case !strings.Contains(allowed, "I") && err == nil:
						t.Errorf("%s: insert accepted, want it refused", id)
					}
					// INSERT for another organization is refused in an organization scope.
					if sc.name == "organization" {
						other := orgB
						if sc.label == "organization-b" {
							other = orgA
						}
						if _, _, err = attempt(t, conn, sc.settings, withoutReturning(ot.Insert), other.String()); err == nil {
							t.Errorf("%s: insert for another organization accepted", id)
						}
					}
					// UPDATE of each of the two rows.
					for i, k := range keys {
						_, n, err := attempt(t, conn, sc.settings, `UPDATE `+tbl+` SET `+ot.Update+` WHERE `+pgx.Identifier{key}.Sanitize()+`::text = $1`, k)
						if err != nil && sqlstate(err) != insufficientPrivilege {
							t.Errorf("%s: update of row %d: %v", id, i, err)
							continue
						}
						if wantN := int64(0); strings.Contains(allowed, "U") && own[k] {
							wantN = 1
							if err != nil || n != wantN {
								t.Errorf("%s: update of own row %d: %d rows, %v, want %d", id, i, n, err, wantN)
							}
						} else if err == nil && n != 0 {
							t.Errorf("%s: update of row %d changed %d rows, want none", id, i, n)
						}
					}
					// DELETE: where Access says D, the rows of the scope; nowhere else.
					for i, k := range keys {
						_, n, err := attempt(t, conn, sc.settings, `DELETE FROM `+tbl+` WHERE `+pgx.Identifier{key}.Sanitize()+`::text = $1`, k)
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
			// Nothing of the attempts is left.
			var left int
			if err := super.QueryRow(ctx(t), `SELECT count(*) FROM `+tbl+` WHERE `+pgx.Identifier{key}.Sanitize()+`::text = ANY($1)`, keys).Scan(&left); err != nil || left != 2 {
				t.Errorf("%d fixture rows left, %v, want 2", left, err)
			}
		})
	}
	t.Run("the harness covers every table with an organization column", func(t *testing.T) {
		rows, err := super.Query(ctx(t), `SELECT c.table_name FROM information_schema.columns c
			JOIN information_schema.tables t ON t.table_schema = c.table_schema AND t.table_name = c.table_name AND t.table_type = 'BASE TABLE'
			WHERE c.table_schema = 'pandokos' AND c.column_name = 'organization_id' ORDER BY 1`)
		if err != nil {
			t.Fatal(err)
		}
		names, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		listed := map[string]bool{"idempotency_key": true, "support_action": true, "oidc_login": true} // tables of Spec.Global with a nullable organization column (L-26)
		for _, o := range spec.Organization {
			listed[o.Table] = true
		}
		for _, n := range names {
			if !listed[n] {
				t.Errorf("table %s has a column organization_id and is in no list of the harness", n)
			}
		}
	})
}

// TestOrganizationSessionSeesNoTenantRow is T-1406: generated over every tenant-scoped table of the harness, an
// organization session that bound no tenant reads and writes no row, for every runtime role, whatever the
// organization owns.
func TestOrganizationSessionSeesNoTenantRow(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	super := d.Super(t)
	spec := DefaultSpec()
	org := dbtest.NewOrganization(t, d)
	tid := d.SeedOrganizationTenant(t, org, "bare-tenant")
	sess := orgSession(org)
	tables := tenantScopedTables(t, super, spec)
	for _, tbl := range tables {
		fx, ok := spec.Fixtures[tbl]
		if !ok {
			t.Fatalf("table %s has no fixture", tbl)
		}
		key := insertRow(t, super, fx, tid)
		t.Run(tbl, func(t *testing.T) {
			for _, role := range runtimeRoles {
				conn := d.Connect(t, role)
				id := role + "/" + tbl
				rows, _, err := attempt(t, conn, sess, `SELECT `+pgx.Identifier{keyOf(fx)}.Sanitize()+`::text FROM `+table(tbl))
				if err != nil && sqlstate(err) != insufficientPrivilege {
					t.Errorf("%s: select: %v", id, err)
				}
				if len(rows) != 0 {
					t.Errorf("%s: an organization session reads %d rows with no tenant bound", id, len(rows))
				}
				_, n, err := attempt(t, conn, sess, `UPDATE `+table(tbl)+` SET `+fx.Update)
				if err != nil && sqlstate(err) != insufficientPrivilege {
					t.Errorf("%s: update: %v", id, err)
				}
				if err == nil && n != 0 {
					t.Errorf("%s: an organization session changed %d rows", id, n)
				}
				_, n, err = attempt(t, conn, sess, `DELETE FROM `+table(tbl))
				if err != nil && sqlstate(err) != insufficientPrivilege {
					t.Errorf("%s: delete: %v", id, err)
				}
				if err == nil && n != 0 {
					t.Errorf("%s: an organization session removed %d rows", id, n)
				}
				if _, _, err = attempt(t, conn, sess, withoutReturning(fx.Insert), tid.String()); err == nil {
					t.Errorf("%s: an organization session inserted a row for a tenant it did not bind", id)
				}
			}
			var n int
			if err := super.QueryRow(ctx(t), `SELECT count(*) FROM `+table(tbl)+` WHERE `+pgx.Identifier{keyOf(fx)}.Sanitize()+`::text = $1`, key).Scan(&n); err != nil || n != 1 {
				t.Errorf("the fixture row of %s: %d rows, %v, want 1", tbl, n, err)
			}
		})
	}
}

// newDefiners are the functions of migration 0021 and what each of them returns, in the form of the catalogue.
var newDefiners = map[string]string{
	"audit_seal_organization":              "trigger",
	"organization_adopt_tenants":           "integer",
	"organization_erase":                   "text",
	"organization_kek_hold":                "void",
	"organization_kek_retire":              "integer",
	"organization_kek_open":                "void",
	"organization_kek_stale":               "bigint",
	"organization_kek_usage":               "TABLE(version integer, data_keys bigint)",
	"organization_key_lookup":              "uuid",
	"organization_retention":               "bigint",
	"organization_set_state":               "integer",
	"organization_tenant_cancel_deletion":  "boolean",
	"organization_tenant_create":           "uuid",
	"organization_tenant_request_deletion": "timestamp with time zone",
	"organization_tenant_set_state":        "text",
	"organization_tenant_update":           "void",
	"organization_tenants":                 "TABLE(id uuid, name text, display_name text, state text, external_reference text, time_zone text, created_at timestamp with time zone, updated_at timestamp with time zone, state_changed_at timestamp with time zone, suspended_by text, deletion_state text, deletion_not_before timestamp with time zone)",
	"record_organization_auth_failure":     "boolean",
	"tenant_organization_kek":              "TABLE(organization_id uuid, version integer, state text, kek_version text, wrapped_key bytea)",
	"tenant_organization_secret":           "TABLE(organization_id uuid, key_version integer, sealed bytea)",
	"upgrade_complete":                     "text",
}

// cellDefiners are the definer functions of sprint 13.4 (migrations 0026 and 0027) with what each returns.
var cellDefiners = map[string]string{
	"organization_signin_user":        "TABLE(o_user_id uuid, o_state text, o_created boolean, o_previous_roles text[])",
	"organization_signin_adopt_users": "integer",
	"cell_organization_of":            "uuid",
	"cell_organization_holds":         "boolean",
	"cell_outside_organization":       "bigint",
}

// governanceDefiners are the definer functions of sprint 13.3 (migrations 0023 and 0025) with what each returns.
var governanceDefiners = map[string]string{
	"governance_convert":         "jsonb",
	"governance_purge":           "bigint",
	"organization_ceiling_event": "boolean",
	"organization_grant_set":     "boolean",
	"organization_known":         "boolean",
	// Sprint 15.4: the connections of an organization's tenants that use one of its OAuth applications.
	"organization_oauth_application_connections": "TABLE(tenant_id uuid, connection_id uuid, connection_name text, enabled boolean, consented boolean)",
	"organization_outbox_retention":              "bigint",
	"organization_outbox_sequence":               "bigint",
	"organization_session_kek":                   "TABLE(organization_id uuid, version integer, state text, kek_version text, wrapped_key bytea)",
	"organization_tenant_event":                  "void",
	// The notification of a change of the destination of the text export of an organization.
	"pseudonymization_organization_export_changed": "trigger",
	"organization_tenant_grants":                   "TABLE(model_id uuid, tenant_id uuid, created_at timestamp with time zone)",
	"organization_tenant_outbox":                   "trigger",
	"organization_time_zones":                      "TABLE(organization_id uuid, time_zone text)",
	"organization_usage_for_limits":                "TABLE(minute bigint, provider_id text, model_id text, currency text, requests bigint, tokens numeric, cost numeric)",
	"organization_usage_report":                    "TABLE(tenant_id uuid, period_start timestamp with time zone, provider text, model text, currency text, requests bigint, input_tokens bigint, output_tokens bigint, cost numeric, unpriced_requests bigint, complete_until timestamp with time zone)",
	"organization_webhooks_due":                    "SETOF uuid",
	"platform_grant_revoke":                        "integer",
	"platform_usage_report":                        "TABLE(organization_id uuid, period_start timestamp with time zone, provider text, model text, currency text, requests bigint, input_tokens bigint, output_tokens bigint, cost numeric, unpriced_requests bigint, complete_until timestamp with time zone)",
	"tenant_is_closed":                             "boolean",
	"tenant_organization":                          "TABLE(id uuid, name text, display_name text, billing_currency text)",
}

// identityDefiners are the definer functions of migration 0022 that the organization lints reach by name, with
// what each returns. They are kept apart from newDefiners: the gateway-grant test reads that one.
var identityDefiners = map[string]string{
	"organization_issuer_directory":     "trigger",
	"organization_issuer_mapping_count": "bigint",
	"organization_issuer_registration":  "TABLE(organization_id uuid, id uuid, name text, issuer text, audience text, jwks_uri text, algorithms text[], subject_claim text, required_claims jsonb, enabled boolean, require_certificate_binding boolean, client_certificate_authorities text)",
	"organization_support_open":         "uuid",
	"organization_user_create":          "uuid",
	"organization_user_release":         "integer",
	"organization_user_tenants":         "SETOF uuid",
	"organization_user_update":          "text",
	"organization_users":                "TABLE(id uuid, display_name text, email text, state text, state_changed_at timestamp with time zone, roles text[], username text, must_change boolean, password_expires_at timestamp with time zone, split boolean, created_at timestamp with time zone, updated_at timestamp with time zone, sign_in text)",
	"record_organization_token_failure": "boolean",
	"tenant_organization_issuers":       "TABLE(id uuid, name text, description text, issuer text, audience text, subject_claim text, enabled boolean, require_certificate_binding boolean, created_at timestamp with time zone, updated_at timestamp with time zone)",
}

// TestOrganizationGatewayHoldsNothing is T-1407: the gateway role holds no privilege on any table that 0021 adds
// but the link row and the record of completed upgrades (select), and executes only tenant_organization_kek,
// tenant_organization_secret (0033)
// and the functions that policies and the key guard call.
func TestOrganizationGatewayHoldsNothing(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	super := d.Super(t)
	allowed := map[string]string{"organization_tenant": "SELECT", "upgrade_completed": "SELECT"}
	tables := []string{"organization", "organization_tenant", "organization_audit_event", "organization_audit_chain", "organization_key", "organization_kek", "upgrade_completed"}
	for _, tbl := range tables {
		for _, priv := range []string{"SELECT", "INSERT", "UPDATE", "DELETE", "TRUNCATE", "REFERENCES", "TRIGGER"} {
			var has, cols bool
			if err := super.QueryRow(ctx(t), `SELECT has_table_privilege('pandokos_gateway', $1, $2),
				EXISTS (SELECT 1 FROM information_schema.column_privileges WHERE grantee = 'pandokos_gateway' AND table_schema = 'pandokos' AND table_name = $3 AND privilege_type = $2)`,
				"pandokos."+tbl, priv, tbl).Scan(&has, &cols); err != nil {
				t.Fatal(err)
			}
			want := allowed[tbl] == priv
			if has != want || (cols && !want) {
				t.Errorf("gateway %s on %s: table-level %v column-level %v, want %v", priv, tbl, has, cols, want)
			}
		}
	}
	// Functions of 0021 that the gateway may execute.
	names := make([]string, 0, len(newDefiners))
	for n := range newDefiners {
		names = append(names, n)
	}
	names = append(names, "organization_tenant_check", "organization_tenant_create", "organization_owns_tenant", "organization_guard",
		"organization_tenant_guard", "organization_row_guard", "organization_kek_guard", "notify_organization",
		"current_organization_id", "organization_scope", "data_key_organization_version")
	rows, err := super.Query(ctx(t), `SELECT p.proname FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
		WHERE n.nspname = 'pandokos' AND p.proname = ANY($1) AND has_function_privilege('pandokos_gateway', p.oid, 'EXECUTE') ORDER BY 1`, names)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	// The two helpers of the policies and the reader of the form of a data key are callable by every role.
	want := []string{"current_organization_id", "data_key_organization_version", "organization_scope", "tenant_organization_kek", "tenant_organization_secret"}
	if !slices.Equal(got, want) {
		t.Errorf("the gateway executes %v, want %v", got, want)
	}
	// The gateway reads the link row of its own tenant only, and nothing in any other session.
	orgA, orgB := dbtest.NewOrganization(t, d), dbtest.NewOrganization(t, d)
	a, b := d.SeedOrganizationTenant(t, orgA, "gw-a"), d.SeedOrganizationTenant(t, orgB, "gw-b")
	conn := d.Connect(t, "gateway")
	rs, _, err := attempt(t, conn, []setting{{"app.tenant_id", a.String()}}, `SELECT tenant_id::text FROM pandokos.organization_tenant`)
	if err != nil || !slices.Equal(rs, []string{a.String()}) {
		t.Errorf("gateway in the session of A reads %v (%v), want only A's link", rs, err)
	}
	rs, _, err = attempt(t, conn, nil, `SELECT tenant_id::text FROM pandokos.organization_tenant`)
	if err != nil || len(rs) != 0 {
		t.Errorf("gateway without a session reads %v (%v)", rs, err)
	}
	_ = b
}

// TestOrganizationDefinerFunctions is T-1408: every definer function of 0021 is in the harness list, refuses the
// scope that is not its own, and organization_tenants returns exactly the listed columns: metadata of the tenant
// table and of its deletion request, never a row of a tenant's own tables.
func TestOrganizationDefinerFunctions(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	super := d.Super(t)
	spec := DefaultSpec()
	t.Run("every function is in the harness and returns what the harness lists", func(t *testing.T) {
		listed := map[string]string{}
		maps.Copy(listed, newDefiners)
		maps.Copy(listed, identityDefiners)
		maps.Copy(listed, governanceDefiners)
		maps.Copy(listed, cellDefiners)
		for name, result := range listed {
			if !slices.Contains(spec.SecurityDefiner, name) {
				t.Errorf("%s is not in Spec.SecurityDefiner", name)
			}
			var def bool
			var res string
			if err := super.QueryRow(ctx(t), `SELECT p.prosecdef, pg_catalog.pg_get_function_result(p.oid) FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
				WHERE n.nspname = 'pandokos' AND p.proname = $1`, name).Scan(&def, &res); err != nil {
				t.Errorf("%s: %v", name, err)
				continue
			}
			if !def {
				t.Errorf("%s is not SECURITY DEFINER", name)
			}
			if res != result {
				t.Errorf("%s returns %q, want %q", name, res, result)
			}
		}
		rows, err := super.Query(ctx(t), `SELECT p.proname FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
			WHERE n.nspname = 'pandokos' AND p.prosecdef AND (p.proname LIKE 'organization%' OR p.proname LIKE '%_organization_%' OR p.proname LIKE 'upgrade%') ORDER BY 1`)
		if err != nil {
			t.Fatal(err)
		}
		found, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range found {
			if _, ok := listed[n]; !ok {
				t.Errorf("the definer function %s of 0021 is not in the test's list: add it here and to the harness", n)
			}
		}
	})

	orgA, orgB := dbtest.NewOrganization(t, d), dbtest.NewOrganization(t, d)
	tenantA := d.SeedOrganizationTenant(t, orgA, "def-a")
	tenantB := d.SeedOrganizationTenant(t, orgB, "def-b")
	d.PopulateTenant(t, tenantA, false) // a tenant with rows in its own tables

	platform := []setting{{"app.scope", "platform"}}
	orgASession := orgSession(orgA)
	refused := []struct {
		name, role, sql string
		session         []setting
	}{
		{"organization_tenants in the platform scope", "admin", `SELECT * FROM pandokos.organization_tenants(NULL, NULL, 10)`, platform},
		{"organization_tenants without a scope", "admin", `SELECT * FROM pandokos.organization_tenants(NULL, NULL, 10)`, nil},
		{"organization_tenant_create in the platform scope", "admin", `SELECT pandokos.organization_tenant_create('x', '', 'UTC', '')`, platform},
		{"organization_tenant_update in the platform scope", "admin", `SELECT pandokos.organization_tenant_update($1::uuid, 'x', NULL, NULL)`, platform},
		{"organization_tenant_set_state in the platform scope", "admin", `SELECT pandokos.organization_tenant_set_state($1::uuid, 'suspended')`, platform},
		{"organization_tenant_request_deletion in the platform scope", "admin", `SELECT pandokos.organization_tenant_request_deletion($1::uuid, 'r', 'user', 'u', 'n', 'q', '1 day')`, platform},
		{"organization_tenant_cancel_deletion in the platform scope", "admin", `SELECT pandokos.organization_tenant_cancel_deletion($1::uuid)`, platform},
		{"organization_retention in the platform scope", "worker", `SELECT pandokos.organization_retention(0)`, platform},
		{"organization_set_state in an organization scope", "admin", `SELECT pandokos.organization_set_state($2::uuid, 'suspended')`, orgASession},
		{"organization_erase in an organization scope", "worker", `SELECT pandokos.organization_erase($2::uuid)`, orgASession},
		{"organization_adopt_tenants in an organization scope", "admin", `SELECT pandokos.organization_adopt_tenants()`, orgASession},
		{"organization_kek_stale in an organization scope", "worker", `SELECT pandokos.organization_kek_stale($2::uuid, 1, 'x')`, orgASession},
		{"organization_kek_usage in an organization scope", "admin", `SELECT * FROM pandokos.organization_kek_usage($2::uuid)`, orgASession},
		{"organization_kek_retire in an organization scope", "worker", `SELECT pandokos.organization_kek_retire($2::uuid)`, orgASession},
		{"upgrade_complete in an organization scope", "admin", `SELECT pandokos.upgrade_complete(21, 'test')`, orgASession},
		{"tenant_organization_kek in an organization scope", "admin", `SELECT * FROM pandokos.tenant_organization_kek(NULL)`, orgASession},
		{"tenant_organization_kek without a tenant", "gateway", `SELECT * FROM pandokos.tenant_organization_kek(NULL)`, nil},
		{"organization_kek_hold for another tenant", "admin", `SELECT pandokos.organization_kek_hold($1::uuid, 1, 'x')`, []setting{{"app.tenant_id", tenantB.String()}}},
	}
	for _, r := range refused {
		t.Run("refuses: "+r.name, func(t *testing.T) {
			conn := d.Connect(t, r.role)
			sql := strings.ReplaceAll(r.sql, "$2", "'"+orgA.String()+"'")
			args := []any{tenantA.String()}[:countArgs(sql)]
			if _, _, err := attempt(t, conn, r.session, sql, args...); sqlstate(err) != insufficientPrivilege {
				t.Errorf("%v, want SQLSTATE %s", err, insufficientPrivilege)
			}
		})
	}

	t.Run("organization_tenants returns the listed columns of the organization's own tenants", func(t *testing.T) {
		conn := d.Connect(t, "admin")
		for _, c := range []struct {
			org  organization.ID
			want []string
		}{{orgA, []string{tenantA.String()}}, {orgB, []string{tenantB.String()}}} {
			c := c
			err := inSessionSettings(t, conn, orgSession(c.org), func(ctx context.Context, tx pgx.Tx) error {
				rows, err := tx.Query(ctx, `SELECT * FROM pandokos.organization_tenants(NULL, NULL, 100)`)
				if err != nil {
					return err
				}
				var got []string
				for rows.Next() {
					m, err := pgx.RowToMap(rows)
					if err != nil {
						return err
					}
					cols := make([]string, 0, len(m))
					for k := range m {
						cols = append(cols, k)
					}
					sort.Strings(cols)
					wantCols := []string{"created_at", "deletion_not_before", "deletion_state", "display_name", "external_reference", "id", "name", "state", "state_changed_at", "suspended_by", "time_zone", "updated_at"}
					if !slices.Equal(cols, wantCols) {
						t.Errorf("columns %v, want %v", cols, wantCols)
					}
					id, _ := m["id"].([16]byte)
					got = append(got, tenant.ID(id).String())
				}
				rows.Close()
				if !slices.Equal(got, c.want) {
					t.Errorf("organization %s sees tenants %v, want %v", c.org, got, c.want)
				}
				return rows.Err()
			})
			if err != nil {
				t.Fatal(err)
			}
		}
	})
}

// countArgs is the number of placeholders of a statement.
func countArgs(sql string) int {
	n := 0
	for i := 1; i <= 9; i++ {
		if strings.Contains(sql, fmt.Sprintf("$%d", i)) {
			n = i
		}
	}
	return n
}

// inSessionSettings is inSession for settings.
func inSessionSettings(t *testing.T, conn *pgx.Conn, settings []setting, fn func(ctx context.Context, tx pgx.Tx) error) error {
	t.Helper()
	c := ctx(t)
	tx, err := conn.Begin(c)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(c) }()
	for _, s := range settings {
		if _, err := tx.Exec(c, "SELECT pg_catalog.set_config($1, $2, true)", s.name, s.value); err != nil {
			t.Fatal(err)
		}
	}
	return fn(c, tx)
}

// withoutReturning removes the last RETURNING clause of a fixture: a role that may insert a row and not read it
// back (the platform scope in an organization's log) runs the insert alone.
func withoutReturning(sql string) string {
	if i := strings.LastIndex(sql, "RETURNING"); i >= 0 {
		return sql[:i]
	}
	return sql
}
