package isolation

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
)

// query runs a statement as the role in the session, in its own transaction, and returns the rows
// as maps (an error rolls the transaction back).
func query(t *testing.T, conn *pgx.Conn, s session, sql string, args ...any) ([]map[string]any, error) {
	t.Helper()
	var out []map[string]any
	err := inSession(t, conn, s, func(c context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(c, sql, args...)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToMap)
		return err
	})
	return out, err
}

func execIn(t *testing.T, conn *pgx.Conn, s session, sql string, args ...any) (int64, error) {
	t.Helper()
	var n int64
	err := inSession(t, conn, s, func(c context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(c, sql, args...)
		n = tag.RowsAffected()
		return err
	})
	return n, err
}

func scalar(t *testing.T, super *pgx.Conn, sql string, args ...any) string {
	t.Helper()
	var s *string
	if err := super.QueryRow(ctx(t), sql, args...).Scan(&s); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	if s == nil {
		return "<null>"
	}
	return *s
}

var noSession = session{name: "none"}

// TestIssuerFunctions is T-586: what the two functions of the token path return and refuse; the worker role
// cannot execute them, and the admin role only resolves a registration.
func TestIssuerFunctions(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	super := d.Super(t)
	a, b := d.SeedTenant(t, "fn-a"), d.SeedTenant(t, "fn-b")
	orgA, orgB := d.OrganizationOf(t, a), d.OrganizationOf(t, b)
	sessA := sessions(a)[0]
	sessB := sessions(b)[0]
	const iss = "https://fn.example.test"
	ins := func(sql string, args ...any) string { return scalar(t, super, sql, args...) }
	tiA := ins(`INSERT INTO pandokos.organization_issuer (organization_id, name, issuer, audience) VALUES ($1::uuid, 'ia', $2, 'aud-a') RETURNING id::text`, orgA.String(), iss)
	tiB := ins(`INSERT INTO pandokos.organization_issuer (organization_id, name, issuer, audience) VALUES ($1::uuid, 'ib', $2, 'aud-b') RETURNING id::text`, orgB.String(), iss)
	piP := ins(`INSERT INTO pandokos.platform_issuer (name, issuer, audience) VALUES ('ip', $1, 'aud-p') RETURNING id::text`, iss)
	gw := d.Connect(t, "gateway")

	t.Run("issuer_resolve returns the exact pairs and nothing else", func(t *testing.T) {
		lookup := func(sess session, issuer any, audiences any) []map[string]any {
			t.Helper()
			rows, err := query(t, gw, sess, `SELECT scope, COALESCE(organization_id::text, '') AS organization_id, issuer_id::text AS issuer_id FROM pandokos.issuer_resolve($1::text, $2::text[])`, issuer, audiences)
			if err != nil {
				t.Fatalf("issuer_resolve(%v, %v): %v", issuer, audiences, err)
			}
			return rows
		}
		for _, sess := range []session{noSession, sessA, sessB} { // the answer does not depend on the session
			rows := lookup(sess, iss, []string{"aud-a"})
			if len(rows) != 1 || rows[0]["scope"] != "organization" || rows[0]["organization_id"] != orgA.String() || rows[0]["issuer_id"] != tiA {
				t.Errorf("session %s, A's pair: %v", sess.name, rows)
			}
		}
		if rows := lookup(noSession, iss, []string{"aud-p"}); len(rows) != 1 || rows[0]["scope"] != "platform" || rows[0]["organization_id"] != "" || rows[0]["issuer_id"] != piP {
			t.Errorf("the platform-level pair: %v", rows)
		}
		if rows := lookup(noSession, iss, []string{"nobody", "aud-b", "nobody-else"}); len(rows) != 1 || rows[0]["issuer_id"] != tiB {
			t.Errorf("one known audience among unknown ones: %v", rows)
		}
		// Two audiences that match two registrations give two rows: the caller refuses the token.
		if rows := lookup(noSession, iss, []string{"aud-a", "aud-b"}); len(rows) != 2 {
			t.Errorf("two matching audiences: %v", rows)
		}
		if rows := lookup(noSession, iss, []string{"aud-a", "aud-a"}); len(rows) != 1 {
			t.Errorf("the same audience twice: %v", rows)
		}
		// 16 audiences are allowed, 17 are not, and neither is an empty list or NULL.
		sixteen := []string{"aud-a"}
		for i := 1; i < 16; i++ {
			sixteen = append(sixteen, fmt.Sprintf("x%d", i))
		}
		if rows := lookup(noSession, iss, sixteen); len(rows) != 1 {
			t.Errorf("16 audiences: %v", rows)
		}
		if rows := lookup(noSession, iss, append(sixteen, "x16")); len(rows) != 0 {
			t.Errorf("17 audiences: %v", rows)
		}
		if rows := lookup(noSession, iss, []string{}); len(rows) != 0 {
			t.Errorf("an empty list: %v", rows)
		}
		if rows := lookup(noSession, iss, nil); len(rows) != 0 {
			t.Errorf("NULL audiences: %v", rows)
		}
		if rows := lookup(noSession, nil, []string{"aud-a"}); len(rows) != 0 {
			t.Errorf("a NULL issuer: %v", rows)
		}
		// No pattern matches: the values are compared byte for byte.
		for _, c := range []struct{ issuer, audience string }{
			{iss + "%", "aud-a"}, {"https://fn.example.test_", "aud-a"}, {"https://%.example.test", "aud-a"}, {"%", "aud-a"}, {iss, "aud-%"}, {iss, "aud_a"}, {iss, "%"},
			{iss, ".*"}, {iss, "aud-a|aud-b"}, {iss + "/", "aud-a"}, {strings.ToUpper(iss), "aud-a"}, {iss, "AUD-A"}, {iss, "aud-a "}, {" " + iss, "aud-a"}, {"", ""}, {iss, ""},
		} {
			if rows := lookup(noSession, c.issuer, []string{c.audience}); len(rows) != 0 {
				t.Errorf("issuer %q audience %q matched: %v", c.issuer, c.audience, rows)
			}
		}
		// An array element that is NULL matches nothing and does not hide the others.
		if rows, err := query(t, gw, noSession, `SELECT issuer_id::text AS issuer_id FROM pandokos.issuer_resolve($1, ARRAY['aud-a', NULL]::text[])`, iss); err != nil || len(rows) != 1 {
			t.Errorf("a NULL element: %v %v", rows, err)
		}
	})

	t.Run("record_token_auth_failure writes into the session's tenant only", func(t *testing.T) {
		const request = "0123456789abcdef0123456789abcdef"
		call := func(sess session, scope, issuer, reason, subject, req any) error {
			_, err := execIn(t, gw, sess, `SELECT pandokos.record_token_auth_failure($1::text, $2::uuid, $3::text, $4::text, $5::text)`, scope, issuer, reason, subject, req)
			return err
		}
		if err := call(sessA, "tenant", tiA, "bad_signature", "", request); err != nil {
			t.Fatal(err)
		}
		var tenantID, actor, action, resourceType, resourceID, outcome, req, detail string
		if err := super.QueryRow(ctx(t), `SELECT tenant_id::text, actor_type, action, resource_type, resource_id, outcome, request_id, detail::text FROM pandokos.audit_event WHERE request_id = $1`, request).
			Scan(&tenantID, &actor, &action, &resourceType, &resourceID, &outcome, &req, &detail); err != nil {
			t.Fatal(err)
		}
		if tenantID != a.String() || actor != "anonymous" || action != "auth.failure" || resourceType != "token_issuer" || resourceID != tiA || outcome != "failure" {
			t.Errorf("the row: %s %s %s %s %s %s", tenantID, actor, action, resourceType, resourceID, outcome)
		}
		var got map[string]any
		if err := json.Unmarshal([]byte(detail), &got); err != nil || len(got) != 3 || got["reason"] != "bad_signature" || got["listener"] != "inference" || got["issuer_scope"] != "tenant" {
			t.Errorf("detail %s: want exactly reason, listener and issuer_scope (no subject for an unverified token)", detail)
		}
		// A subject is recorded when given.
		const request2 = "fedcba9876543210fedcba9876543210"
		if err := call(sessA, "platform", piP, "subject_not_mapped", "spiffe://a/ns/ci", request2); err != nil {
			t.Fatal(err)
		}
		if err := super.QueryRow(ctx(t), `SELECT detail::text FROM pandokos.audit_event WHERE request_id = $1`, request2).Scan(&detail); err != nil {
			t.Fatal(err)
		}
		got = nil
		if err := json.Unmarshal([]byte(detail), &got); err != nil || got["subject"] != "spiffe://a/ns/ci" || got["issuer_scope"] != "platform" || len(got) != 4 {
			t.Errorf("detail %s", detail)
		}
		// Tenant B's log has nothing, whichever registration the row names.
		if n := scalar(t, super, `SELECT count(*)::text FROM pandokos.audit_event WHERE tenant_id = $1::uuid AND action = 'auth.failure'`, b.String()); n != "0" {
			t.Errorf("tenant B has %s failure rows", n)
		}
		// A registration of B named in A's session still writes into A's log: the tenant is the session's.
		const request3 = "00112233445566778899aabbccddeeff"
		if err := call(sessA, "tenant", tiB, "bad_signature", "", request3); err != nil {
			t.Fatal(err)
		}
		if tid := scalar(t, super, `SELECT tenant_id::text FROM pandokos.audit_event WHERE request_id = $1`, request3); tid != a.String() {
			t.Errorf("the row went to %s", tid)
		}
		// The platform log is untouched, and the audit_event table is not writable by the role.
		if n := scalar(t, super, `SELECT count(*)::text FROM pandokos.platform_audit_event WHERE action = 'auth.failure'`); n != "0" {
			t.Errorf("%s rows in the platform log", n)
		}
		if _, err := execIn(t, gw, sessA, `INSERT INTO pandokos.audit_event (tenant_id, actor_type, action, resource_type, outcome) VALUES ($1::uuid, 'anonymous', 'auth.failure', 'x', 'failure')`, a.String()); sqlstate(err) != insufficientPrivilege {
			t.Errorf("the gateway role inserted into audit_event: %v", err)
		}
	})

	t.Run("record_token_auth_failure refuses what is not well formed", func(t *testing.T) {
		const request = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		for name, c := range map[string][5]any{
			"another scope":            {"global", tiA, "bad_signature", "", request},
			"a NULL scope":             {nil, tiA, "bad_signature", "", request},
			"a NULL issuer":            {"tenant", nil, "bad_signature", "", request},
			"a NULL reason":            {"tenant", tiA, nil, "", request},
			"a reason in upper case":   {"tenant", tiA, "Bad_Signature", "", request},
			"a reason with a space":    {"tenant", tiA, "bad signature", "", request},
			"an empty reason":          {"tenant", tiA, "", "", request},
			"a reason of 41 letters":   {"tenant", tiA, strings.Repeat("a", 41), "", request},
			"a reason with a digit":    {"tenant", tiA, "bad1", "", request},
			"a NULL request ID":        {"tenant", tiA, "bad_signature", "", nil},
			"a short request ID":       {"tenant", tiA, "bad_signature", "", request[:31]},
			"a long request ID":        {"tenant", tiA, "bad_signature", "", request + "a"},
			"a request ID in upper":    {"tenant", tiA, "bad_signature", "", strings.ToUpper(request)},
			"a request ID not in hex":  {"tenant", tiA, "bad_signature", "", strings.Repeat("g", 32)},
			"a NULL subject":           {"tenant", tiA, "bad_signature", nil, request},
			"a subject of 256 chars":   {"tenant", tiA, "bad_signature", strings.Repeat("s", 256), request},
			"a subject with a newline": {"tenant", tiA, "bad_signature", "a\nb", request},
		} {
			_, err := execIn(t, gw, sessA, `SELECT pandokos.record_token_auth_failure($1::text, $2::uuid, $3::text, $4::text, $5::text)`, c[0], c[1], c[2], c[3], c[4])
			if err == nil {
				t.Errorf("%s: accepted", name)
			} else if code := sqlstate(err); code != checkViolation && code != "" {
				// a NULL issuer ID may also be refused by the argument handling of the function; any refusal is a refusal
				t.Logf("%s: %s", name, code)
			}
		}
		if n := scalar(t, super, `SELECT count(*)::text FROM pandokos.audit_event WHERE request_id IN ($1, $2)`, request, strings.ToUpper(request)); n != "0" {
			t.Errorf("%s rows were written by refused calls", n)
		}
		// A subject of 255 characters is fine.
		if _, err := execIn(t, gw, sessA, `SELECT pandokos.record_token_auth_failure('tenant', $1::uuid, 'bad_signature', $2, 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb')`, tiA, strings.Repeat("s", 255)); err != nil {
			t.Errorf("a subject of 255 characters: %v", err)
		}
	})

	t.Run("record_token_auth_failure fails outside a tenant session", func(t *testing.T) {
		const request = "cccccccccccccccccccccccccccccccc"
		for _, sess := range []session{noSession, {name: "empty", setting: "app.tenant_id", value: ""}, {name: "platform", setting: "app.scope", value: "platform"}} {
			if _, err := execIn(t, gw, sess, `SELECT pandokos.record_token_auth_failure('tenant', $1::uuid, 'bad_signature', '', $2)`, tiA, request); err == nil {
				t.Errorf("session %s: the failure was recorded without a tenant", sess.name)
			}
		}
		if n := scalar(t, super, `SELECT count(*)::text FROM pandokos.audit_event WHERE request_id = $1`, request); n != "0" {
			t.Errorf("%s rows without a tenant", n)
		}
	})

	t.Run("the admin and worker roles cannot execute the functions", func(t *testing.T) {
		for _, role := range []string{"admin", "worker"} {
			conn := d.Connect(t, role)
			for name, sql := range map[string]string{
				"issuer_resolve":            `SELECT * FROM pandokos.issuer_resolve('` + iss + `', ARRAY['aud-a'])`,
				"record_token_auth_failure": `SELECT pandokos.record_token_auth_failure('tenant', '` + tiA + `', 'bad_signature', '', 'dddddddddddddddddddddddddddddddd')`,
			} {
				if role == "admin" && name == "issuer_resolve" {
					continue // the administration listener looks registrations up for tokens
				}
				if _, err := query(t, conn, sessA, sql); sqlstate(err) != insufficientPrivilege {
					t.Errorf("the %s role cannot execute %s: %v, want SQLSTATE %s", role, name, err, insufficientPrivilege)
				}
			}
		}
		// And the privileges are the gateway's and, since sprint 4.2 (the administration listener), the admin role's:
		// nothing for PUBLIC.
		rows, err := super.Query(ctx(t), `SELECT p.proname, COALESCE((SELECT string_agg(r.rolname, ',' ORDER BY r.rolname) FROM pg_catalog.pg_roles r WHERE has_function_privilege(r.oid, p.oid, 'EXECUTE') AND r.rolname LIKE 'pandokos\_%'), '')
			FROM pg_catalog.pg_proc p WHERE p.pronamespace = 'pandokos'::regnamespace AND p.proname IN ('issuer_resolve', 'record_token_auth_failure')`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		n := 0
		for rows.Next() {
			var name, who string
			if err := rows.Scan(&name, &who); err != nil {
				t.Fatal(err)
			}
			n++
			if strings.Contains(who, "pandokos_worker") {
				t.Errorf("the worker role may execute %s", name)
			}
			if !strings.Contains(who, "pandokos_gateway") {
				t.Errorf("the gateway role may not execute %s (%s)", name, who)
			}
			if got, want := strings.Contains(who, "pandokos_admin"), name == "issuer_resolve"; got != want {
				t.Errorf("the admin role may execute %s: %v, want %v (%s)", name, got, want, who)
			}
		}
		if n != 2 {
			t.Errorf("%d functions found", n)
		}
	})
}

// TestPlatformIssuerVisibility is T-587: what a tenant's session sees of the global table of
// platform-level issuers, and who can write it.
func TestPlatformIssuerVisibility(t *testing.T) {
	t.Parallel()
	dbtest.EachMode(t, func(t *testing.T, d *dbtest.Database) {
		super := d.Super(t)
		a := d.SeedTenant(t, "vis-a")
		sessA := sessions(a)[0]
		platform := session{name: "platform", setting: "app.scope", value: "platform"}
		scalar(t, super, `INSERT INTO pandokos.platform_issuer (name, issuer, audience) VALUES ('vis-1', 'https://vis-1.example.test', 'aud') RETURNING id::text`)
		p2 := scalar(t, super, `INSERT INTO pandokos.platform_issuer (name, issuer, audience) VALUES ('vis-2', 'https://vis-2.example.test', 'aud') RETURNING id::text`)
		for _, role := range []string{"gateway", "admin"} {
			conn := d.Connect(t, role)
			t.Run(role+": the registrations are visible, without a tenant too", func(t *testing.T) {
				for _, sess := range []session{sessA, noSession} {
					rows, err := query(t, conn, sess, `SELECT id::text AS id FROM pandokos.platform_issuer ORDER BY name`)
					if err != nil || len(rows) != 2 {
						t.Errorf("session %s: platform_issuer: %v %v", sess.name, rows, err)
					}
				}
			})
		}
		t.Run("the platform scope of the admin role writes the registrations", func(t *testing.T) {
			ad := d.Connect(t, "admin")
			if _, err := query(t, ad, platform, `INSERT INTO pandokos.platform_issuer (name, issuer, audience) VALUES ('vis-3', 'https://vis-3.example.test', 'aud') RETURNING id::text AS id`); err != nil {
				t.Errorf("platform scope INSERT of a registration: %v", err)
			}
			if n, err := execIn(t, ad, platform, `UPDATE pandokos.platform_issuer SET description = 'changed' WHERE id = $1::uuid`, p2); err != nil || n != 1 {
				t.Errorf("platform scope UPDATE of a registration: %d %v", n, err)
			}
		})
		t.Run("outside the platform scope the admin role writes none of the global tables", func(t *testing.T) {
			ad := d.Connect(t, "admin")
			for _, sess := range []session{sessA, noSession, {name: "empty", setting: "app.tenant_id", value: ""}} {
				if _, err := execIn(t, ad, sess, `INSERT INTO pandokos.platform_issuer (name, issuer, audience) VALUES ('vis-x', 'https://vis-x.example.test', 'aud')`); sqlstate(err) != insufficientPrivilege {
					t.Errorf("session %s: INSERT platform_issuer: %v, want SQLSTATE %s", sess.name, err, insufficientPrivilege)
				}
				for what, sql := range map[string]string{
					"UPDATE platform_issuer": `UPDATE pandokos.platform_issuer SET description = 'x'`,
					"DELETE platform_issuer": `DELETE FROM pandokos.platform_issuer`,
				} {
					n, err := execIn(t, ad, sess, sql)
					if err == nil && n != 0 {
						t.Errorf("session %s: %s changed %d rows", sess.name, what, n)
					} else if err != nil && sqlstate(err) != insufficientPrivilege {
						t.Errorf("session %s: %s: %v", sess.name, what, err)
					}
				}
			}
			if n := scalar(t, super, `SELECT count(*)::text FROM pandokos.platform_issuer WHERE name IN ('vis-1', 'vis-2') AND description = ''`); n != "1" {
				// vis-2 was changed by the platform scope above; vis-1 must be as it was.
				t.Errorf("registrations changed outside the platform scope: %s untouched of 2 (want 1: vis-2 was changed on purpose)", n)
			}
		})

		t.Run("no runtime role reads or writes issuer_directory", func(t *testing.T) {
			if n := scalar(t, super, `SELECT count(*)::text FROM pandokos.issuer_directory`); n == "0" {
				t.Fatal("the directory is empty: the test would prove nothing")
			}
			for _, role := range runtimeRoles {
				conn := d.Connect(t, role)
				for _, sess := range []session{sessA, noSession, platform} {
					for what, sql := range map[string]string{
						"SELECT": `SELECT * FROM pandokos.issuer_directory`,
						"INSERT": `INSERT INTO pandokos.issuer_directory (issuer, audience, scope, issuer_id) VALUES ('https://x.example.test', 'a', 'platform', gen_random_uuid())`,
						"UPDATE": `UPDATE pandokos.issuer_directory SET audience = 'x'`,
						"DELETE": `DELETE FROM pandokos.issuer_directory`,
					} {
						if _, err := execIn(t, conn, sess, sql); sqlstate(err) != insufficientPrivilege {
							t.Errorf("%s in session %s: %s: %v, want SQLSTATE %s", role, sess.name, what, err, insufficientPrivilege)
						}
					}
					if _, err := execIn(t, conn, sess, `TRUNCATE pandokos.issuer_directory`); sqlstate(err) != insufficientPrivilege {
						t.Errorf("%s: TRUNCATE issuer_directory: %v", role, err)
					}
				}
			}
		})

		t.Run("the gateway role cannot write either table", func(t *testing.T) {
			gw := d.Connect(t, "gateway")
			for _, sess := range []session{sessA, noSession, platform} {
				for _, tbl := range []string{"platform_issuer", "issuer_directory"} {
					for what, sql := range map[string]string{
						"UPDATE":   `UPDATE ` + table(tbl) + ` SET ` + map[string]string{"platform_issuer": "description = 'x'", "issuer_directory": "audience = 'x'"}[tbl],
						"DELETE":   `DELETE FROM ` + table(tbl),
						"TRUNCATE": `TRUNCATE ` + table(tbl),
					} {
						if _, err := execIn(t, gw, sess, sql); sqlstate(err) != insufficientPrivilege {
							t.Errorf("gateway, session %s, %s %s: %v, want SQLSTATE %s", sess.name, what, tbl, err, insufficientPrivilege)
						}
					}
				}
			}
			for _, sess := range []session{sessA, platform} {
				if _, err := execIn(t, gw, sess, `INSERT INTO pandokos.platform_issuer (name, issuer, audience) VALUES ('gw', 'https://gw.example.test', 'aud')`); sqlstate(err) != insufficientPrivilege {
					t.Errorf("gateway, session %s, INSERT platform_issuer: %v, want SQLSTATE %s", sess.name, err, insufficientPrivilege)
				}
			}
		})

		t.Run("the worker role has no privilege on either table", func(t *testing.T) {
			wk := d.Connect(t, "worker")
			for _, tbl := range []string{"platform_issuer", "issuer_directory"} {
				for _, sess := range []session{sessA, platform} {
					if _, err := query(t, wk, sess, `SELECT count(*) FROM `+table(tbl)); sqlstate(err) != insufficientPrivilege {
						t.Errorf("worker, session %s, SELECT %s: %v, want SQLSTATE %s", sess.name, tbl, err, insufficientPrivilege)
					}
				}
			}
		})
	})
}

// TestIssuerAPI is T-588: each operation of sprint 4.1 with the key of another tenant, with a key
// that lacks the permission, and with a tenant key on a platform operation; what a mapping may name;
// and what a tenant sees in its own lists.
func TestIssuerAPI(t *testing.T) {
	t.Parallel()
	w := newAPIWorld(t)
	apiA, apiB := w.a, w.b
	tenantOps := map[string]bool{"listTokenIssuers": true, "getTokenIssuer": true,
		"listSubjectMappings": true, "createSubjectMapping": true, "getSubjectMapping": true, "deleteSubjectMapping": true}
	platformOps := map[string]bool{"listPlatformIssuers": true, "createPlatformIssuer": true, "getPlatformIssuer": true, "updatePlatformIssuer": true, "deletePlatformIssuer": true}
	seen := 0
	for _, op := range apiOperations() {
		if !tenantOps[op.ID] && !platformOps[op.ID] {
			continue
		}
		seen++
		scope := scopeOf(t, op)
		switch {
		case tenantOps[op.ID]:
			if scope != authz.ScopeTenant {
				t.Errorf("%s has the scope %s, want tenant", op.ID, scope)
			}
		default:
			if scope != authz.ScopePlatform {
				t.Errorf("%s has the scope %s, want platform", op.ID, scope)
			}
		}
	}
	// Sprint 13.2 removed createTokenIssuer, updateTokenIssuer, deleteTokenIssuer (an organization registers issuers)
	// and putPlatformIssuerTenant; v1.0.0 removed the lists of the tenants of a platform issuer and its removal.
	if seen != 11 {
		t.Fatalf("%d of the 11 operations of sprint 4.1 that remain are in the API", seen)
	}

	// A key that holds no role of the tenant and one that holds the inference role.
	noRole := func(s side) string {
		c := w.api.Client(s.adminKey)
		sa, err := c.CreateServiceAccount(ctx(t), adminapi.CreateServiceAccountInput{Tenant: s.tenant.ID, Body: adminapi.ServiceAccountCreate{Name: apitest.UniqueName("no-role")}})
		if err != nil {
			t.Fatal(err)
		}
		k, err := c.CreateVirtualKey(ctx(t), adminapi.CreateVirtualKeyInput{Tenant: s.tenant.ID, Body: adminapi.VirtualKeyCreate{ServiceAccountID: sa.ID}})
		if err != nil {
			t.Fatal(err)
		}
		return k.Secret
	}
	noRoleKey := noRole(apiA)

	t.Run("a key of tenant B on tenant A's path is a 404", func(t *testing.T) {
		// The registrations and mappings that the calls name are made first (w.fresh seeds rows of
		// tenant A), so that the snapshot compares what the calls with B's key did and nothing else.
		type pair struct {
			op     adminapi.Operation
			cr, cm apitest.Call
		}
		var pairs []pair
		for _, op := range apiOperations() {
			if !tenantOps[op.ID] {
				continue
			}
			real := w.fresh(t, apiA, op)
			missing := real
			missing.Tenant = randomUUID(t, w)
			pairs = append(pairs, pair{op, apitest.CallFor(t, op, real), apitest.CallFor(t, op, missing)})
		}
		before := w.api.SnapshotTenant(t, apiA.tenant.ID)
		for _, p := range pairs {
			op, cr, cm := p.op, p.cr, p.cm
			r1 := w.api.Do(t, cr.Method, cr.Path, apiB.adminKey, cr.Body, nil)
			r2 := w.api.Do(t, cm.Method, cm.Path, apiB.adminKey, cm.Body, nil)
			if r1.Status != 404 || !strings.Contains(string(r1.Body), `"code":"not_found"`) {
				t.Errorf("%s: B's key on A's path gives %d\n%s", op.ID, r1.Status, r1.Body)
			}
			if normalize(t, r1) != normalize(t, r2) {
				t.Errorf("%s: A's tenant and a tenant that does not exist answer differently to B's key:\n%s\n%s", op.ID, normalize(t, r1), normalize(t, r2))
			}
		}
		if after := w.api.SnapshotTenant(t, apiA.tenant.ID); after != before {
			t.Error("a call with B's key changed a row of tenant A")
		}
	})

	t.Run("a key without the permission is a 403", func(t *testing.T) {
		for _, op := range apiOperations() {
			if !tenantOps[op.ID] {
				continue
			}
			for name, key := range map[string]string{"no role": noRoleKey, "the inference role": apiA.inference.Secret} {
				call := apitest.CallFor(t, op, w.fresh(t, apiA, op))
				r := w.api.Do(t, call.Method, call.Path, key, call.Body, nil)
				if r.Status != 403 || !strings.Contains(string(r.Body), `"code":"forbidden"`) {
					t.Errorf("%s with a key of %s: status %d\n%s", op.ID, name, r.Status, r.Body)
				}
			}
		}
	})

	t.Run("a tenant key on a platform operation is a 403, the same for an existing and a missing resource", func(t *testing.T) {
		for _, op := range apiOperations() {
			if !platformOps[op.ID] {
				continue
			}
			real := apiA.params()
			missing := real
			missing.PlatformIssuer, missing.Tenant = randomUUID(t, w), randomUUID(t, w)
			cr, cm := apitest.CallFor(t, op, real), apitest.CallFor(t, op, missing)
			r1 := w.api.Do(t, cr.Method, cr.Path, apiA.adminKey, cr.Body, nil)
			r2 := w.api.Do(t, cm.Method, cm.Path, apiA.adminKey, cm.Body, nil)
			expect403(t, op, r1)
			expect403(t, op, r2)
			if normalize(t, r1) != normalize(t, r2) {
				t.Errorf("%s: differs for an existing and a missing resource:\n%s\n%s", op.ID, normalize(t, r1), normalize(t, r2))
			}
		}
		// A platform key on a tenant operation is no better (the existing tests cover every tenant operation; these ten are named here).
		for _, op := range apiOperations() {
			if !tenantOps[op.ID] {
				continue
			}
			call := apitest.CallFor(t, op, apiA.params())
			expect403(t, op, w.api.Do(t, call.Method, call.Path, w.api.PlatformKey(), call.Body, nil))
		}
	})

	t.Run("a mapping names a registration and a service account of the tenant only", func(t *testing.T) {
		platformOnlyB := w.api.SeedPlatformIssuer(t)
		op := adminapi.Operation{}
		for _, o := range apiOperations() {
			if o.ID == "createSubjectMapping" {
				op = o
			}
		}
		// The issuer is named by an identifier, whatever registers it (sprint 13.2); scope only says what the case is about.
		create := func(scope, issuer, sa string) *apitest.Response {
			p := apiA.params()
			p.ServiceAccount = sa
			c := apitest.CallFor(t, op, p)
			body := c.Body.(map[string]any)
			_ = scope
			body["issuer"] = issuer
			return w.api.Do(t, c.Method, c.Path, apiA.adminKey, body, nil)
		}
		before := w.api.SnapshotTenant(t, apiB.tenant.ID)
		for name, c := range map[string]struct{ real, missing *apitest.Response }{
			"a registration of tenant B":     {create("tenant", apiB.tokenIssuer, apiA.sa.ID), create("tenant", randomUUID(t, w), apiA.sa.ID)},
			"a registration of the platform": {create("platform", platformOnlyB, apiA.sa.ID), create("platform", randomUUID(t, w), apiA.sa.ID)},
			"a service account of tenant B":  {create("tenant", apiA.tokenIssuer, apiB.sa.ID), create("tenant", apiA.tokenIssuer, randomUUID(t, w))},
		} {
			if (c.real.Status != 404 && c.real.Status != 400) || c.real.Status != c.missing.Status {
				t.Errorf("%s: status %d, a missing one %d, want the same 404 or 400\n%s", name, c.real.Status, c.missing.Status, c.real.Body)
				continue
			}
			if normalize(t, c.real) != normalize(t, c.missing) {
				t.Errorf("%s: the answer differs from the one for a resource that does not exist:\n%s\n%s", name, normalize(t, c.real), normalize(t, c.missing))
			}
			for _, secret := range []string{apiB.tenant.ID, apiB.tokenIssuer, apiB.sa.ID, platformOnlyB} {
				if strings.Contains(string(c.real.Body), secret) {
					t.Errorf("%s: the answer holds %s", name, secret)
				}
			}
		}
		if after := w.api.SnapshotTenant(t, apiB.tenant.ID); after != before {
			t.Error("a mapping request of tenant A changed a row of tenant B")
		}
		// The control: A's own registration and service account, and an issuer of the platform.
		if r := create("tenant", apiA.tokenIssuer, apiA.sa.ID); r.Status != 201 {
			t.Errorf("a mapping of A's own registration and service account: %d\n%s", r.Status, r.Body)
		}
		// A platform-level registration is for programs of the platform: a tenant maps identities of its organization's issuers only (sprint 13.2).
		if r := create("platform", apiA.platformIssuer, apiA.sa.ID); r.Status != 400 {
			t.Errorf("a mapping of an issuer of the platform: %d, want 400\n%s", r.Status, r.Body)
		}
	})

	t.Run("the lists of a tenant show its own registrations and mappings only", func(t *testing.T) {
		// A's own registrations are not B's: the list of token issuers shows A's only.
		rl := w.api.Do(t, "GET", "/v1/tenants/"+apiA.tenant.ID+"/token-issuers", apiA.adminKey, nil, nil)
		if rl.Status != 200 || strings.Contains(string(rl.Body), apiB.tokenIssuer) || !strings.Contains(string(rl.Body), apiA.tokenIssuer) {
			t.Errorf("A's token issuers: %d\n%s", rl.Status, rl.Body)
		}
		rm := w.api.Do(t, "GET", "/v1/tenants/"+apiA.tenant.ID+"/subject-mappings", apiA.adminKey, nil, nil)
		if rm.Status != 200 || strings.Contains(string(rm.Body), apiB.mapping) || strings.Contains(string(rm.Body), apiB.tenant.ID) || !strings.Contains(string(rm.Body), apiA.mapping) {
			t.Errorf("A's subject mappings: %d\n%s", rm.Status, rm.Body)
		}
	})

	t.Run("the registrations and mappings of tenant B are not found by A by ID", func(t *testing.T) {
		for path, name := range map[string]string{
			"/v1/tenants/" + apiA.tenant.ID + "/token-issuers/" + apiB.tokenIssuer: "a registration",
			"/v1/tenants/" + apiA.tenant.ID + "/subject-mappings/" + apiB.mapping:  "a mapping",
		} {
			real := w.api.Do(t, "GET", path, apiA.adminKey, nil, nil)
			missing := w.api.Do(t, "GET", strings.Replace(strings.Replace(path, apiB.tokenIssuer, randomUUID(t, w), 1), apiB.mapping, randomUUID(t, w), 1), apiA.adminKey, nil, nil)
			if real.Status != 404 || normalize(t, real) != normalize(t, missing) {
				t.Errorf("%s of B in A's path: %d, a missing one %d\n%s", name, real.Status, missing.Status, real.Body)
			}
		}
		for _, method := range []string{"PATCH", "DELETE"} {
			p := "/v1/tenants/" + apiA.tenant.ID + "/token-issuers/" + apiB.tokenIssuer
			var body any
			if method == "PATCH" {
				body = map[string]any{"description": "taken over"}
			}
			if r := w.api.Do(t, method, p, apiA.adminKey, body, nil); r.Status != 404 {
				t.Errorf("%s a registration of B in A's path: %d\n%s", method, r.Status, r.Body)
			}
		}
		if r := w.api.Do(t, "DELETE", "/v1/tenants/"+apiA.tenant.ID+"/subject-mappings/"+apiB.mapping, apiA.adminKey, nil, nil); r.Status != 404 {
			t.Errorf("DELETE a mapping of B in A's path: %d\n%s", r.Status, r.Body)
		}
	})
}
