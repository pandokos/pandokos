package isolation

// The tables of the credential broker in the isolation harness (sprint 15.1, T-1656 and T-1657). The harness
// itself (T-143, T-145 and the lint) runs over every table of the spec; these tests hold that the four tables
// are in it, with the grants of section 5.2.

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/test/dbtest"
)

var brokerTables = []string{"connection", "connection_call", "connection_credential", "connection_grant", "connection_service_account"}

// brokerGrants is the matrix of section 5.2: what each role holds on each table. A role that is not listed holds
// nothing.
var brokerGrants = map[string]map[string][]string{
	"connection": {
		"pandokos_gateway": {"SELECT"},
		"pandokos_admin": {"DELETE", "INSERT(base_url,client_auth,client_id,description,enabled,header_name,name,private,scheme,scopes,tenant_id,token_url,use_all,username)", "SELECT",
			"UPDATE(base_url,client_auth,client_id,description,enabled,header_name,private,scheme,scopes,token_url,use_all,username)"},
		"pandokos_worker": {"DELETE", "SELECT"},
	},
	"connection_call": {
		"pandokos_gateway": {"INSERT(actor_id,actor_name,connection_id,connection_name,key_id,method,request_id,tenant_id)"},
		"pandokos_admin":   {"SELECT"},
		"pandokos_worker":  {"DELETE", "SELECT"},
	},
	"connection_credential": {
		"pandokos_gateway": {"SELECT"},
		"pandokos_admin": {"DELETE", "INSERT(connection_id,fingerprint,hint,id,key_version,sealed,tenant_id)",
			"SELECT(connection_id,created_at,fingerprint,hint,id,key_version,tenant_id)"},
	},
	"connection_grant": {
		"pandokos_gateway": {"DELETE", "INSERT", "SELECT", "UPDATE"},
		"pandokos_admin": {"DELETE", "SELECT(access_expires_at,access_id,access_obtained_at,connection_id,failed_at,failure,failures,key_version,lease_token,lease_until,retry_at,scope,settings_version,tenant_id,updated_at)",
			"UPDATE(failed_at,failure,failures,retry_at)"},
	},
	"connection_service_account": {
		"pandokos_gateway": {"SELECT"},
		"pandokos_admin":   {"DELETE", "INSERT(connection_id,service_account_id,tenant_id)", "SELECT"},
	},
}

// T-1656: the schema lint has no finding with the tables of the module in the spec, and their grants are the matrix of
// section 5.2.
func TestBrokerTablesLint(t *testing.T) {
	t.Parallel()
	spec := DefaultSpec()
	for _, tbl := range brokerTables {
		for role, want := range brokerGrants[tbl] {
			got := slices.Clone(spec.Grants[tbl][role])
			slices.Sort(got)
			want = slices.Clone(want)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("the spec grants %s on %s %v, want %v", role, tbl, got, want)
			}
		}
		if len(spec.Grants[tbl]) != len(brokerGrants[tbl]) {
			t.Errorf("the spec grants %s to %d roles, want %d", tbl, len(spec.Grants[tbl]), len(brokerGrants[tbl]))
		}
		if _, ok := spec.Fixtures[tbl]; !ok {
			t.Errorf("the spec has no fixture for %s", tbl)
		}
	}
	d := dbtest.NewMigrated(t)
	conn := d.Super(t)
	for _, tbl := range brokerTables {
		var exists bool
		if err := conn.QueryRow(ctx(t), `SELECT to_regclass('pandokos.' || $1) IS NOT NULL`, tbl).Scan(&exists); err != nil {
			t.Fatal(err)
		}
		if !exists {
			t.Errorf("there is no table pandokos.%s", tbl)
		}
	}
	findings, err := Lint(ctx(t), conn, spec)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range findings {
		if strings.Contains(f.Object, "connection") || strings.Contains(f.Detail, "connection") {
			t.Errorf("%s %s: %s", f.Rule, f.Object, f.Detail)
		}
	}
}

// T-1657: for each table and each runtime role, an unfiltered statement in a tenant's session sees and changes
// only that tenant's rows.
func TestBrokerTablesIsolation(t *testing.T) {
	t.Parallel()
	spec := DefaultSpec()
	d := dbtest.NewMigrated(t)
	a, b := d.SeedTenant(t, "broker-a"), d.SeedTenant(t, "broker-b")
	super := d.Super(t)
	sessA := sessions(a)[0]
	for _, tbl := range brokerTables {
		fx, ok := spec.Fixtures[tbl]
		if !ok {
			t.Errorf("the spec has no fixture for %s", tbl)
			continue
		}
		insertRow(t, super, fx, a)
		insertRow(t, super, fx, b)
		before := snapshot(t, super, tbl, b)
		for _, role := range runtimeRoles {
			conn := d.Connect(t, role)
			for _, sql := range []string{
				`SELECT tenant_id::text FROM pandokos.` + tbl,
				`DELETE FROM pandokos.` + tbl + ` RETURNING tenant_id::text`,
			} {
				var seen []string
				err := inSession(t, conn, sessA, func(c context.Context, tx pgx.Tx) error {
					rows, err := tx.Query(c, sql)
					if err != nil {
						return err
					}
					seen, err = pgx.CollectRows(rows, pgx.RowTo[string])
					if err != nil {
						return err
					}
					return errRollBack
				})
				if sqlstate(err) == insufficientPrivilege {
					continue
				}
				for _, id := range seen {
					if id != a.String() {
						t.Errorf("%s: %q in the session of tenant A returned a row of %s", role, sql, id)
					}
				}
			}
			if after := snapshot(t, super, tbl, b); after != before {
				t.Fatalf("%s: tenant B's rows of %s changed", role, tbl)
			}
		}
	}
}
