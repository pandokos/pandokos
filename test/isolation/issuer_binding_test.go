package isolation

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/test/dbtest"
)

// TestIssuerBindingColumns is T-1352: the Spec no longer names the certificate tables and functions of
// migration 0019; the two members of the issuer registrations (require_certificate_binding and
// client_certificate_authorities) have the column grants of the sprint (the admin role writes them, the gateway
// reads them, the worker has nothing); tenant A cannot read or change the members of B's registration, through
// the API or in SQL; the platform's registration is not writable in a tenant's session. The schema lint reports
// nothing.
func TestIssuerBindingColumns(t *testing.T) {
	t.Parallel()
	dbtest.Need0020(t)
	spec := DefaultSpec()

	for _, name := range []string{"certificate_scope", "certificate_mapping"} {
		if _, ok := spec.Global[name]; ok {
			t.Errorf("%s is still a global table of the Spec", name)
		}
		if _, ok := spec.Fixtures[name]; ok {
			t.Errorf("%s still has a fixture", name)
		}
		if _, ok := spec.Grants[name]; ok {
			t.Errorf("%s still has grants in the Spec", name)
		}
	}
	for _, fn := range spec.SecurityDefiner {
		if fn == "certificate_scope_lookup" || fn == "record_certificate_auth_failure" {
			t.Errorf("the function %s is still in the Spec's SECURITY DEFINER list", fn)
		}
	}
	for _, tbl := range []string{"trusted_issuer", "platform_issuer"} {
		admin, gateway := spec.Grants[tbl]["pandokos_admin"], spec.Grants[tbl]["pandokos_gateway"]
		for _, verb := range []string{"INSERT(", "UPDATE("} {
			found := false
			for _, g := range admin {
				if strings.HasPrefix(g, verb) {
					found = true
					if !strings.Contains(g, "client_certificate_authorities") || !strings.Contains(g, "require_certificate_binding") {
						t.Errorf("%s: the admin role's %s grant %q misses a binding member", tbl, verb, g)
					}
				}
			}
			if !found {
				t.Errorf("%s: no column %s grant for the admin role", tbl, verb)
			}
		}
		if len(gateway) != 1 || gateway[0] != "SELECT" {
			t.Errorf("%s: the gateway's grants are %v, want SELECT only", tbl, gateway)
		}
		if _, ok := spec.Grants[tbl]["pandokos_worker"]; ok {
			t.Errorf("%s: the worker has grants in the Spec", tbl)
		}
	}

	d := dbtest.NewMigrated(t)
	findings, err := Lint(ctx(t), d.Super(t), spec)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range findings {
		t.Errorf("lint %s %s: %s", f.Rule, f.Object, f.Detail)
	}

	dbtest.EachMode(t, func(t *testing.T, d *dbtest.Database) {
		a, b := d.SeedTenant(t, "tenant-a"), d.SeedTenant(t, "tenant-b")
		super := d.Super(t)
		fx := spec.Fixtures["trusted_issuer"]
		keyA, keyB := insertRow(t, super, fx, a), insertRow(t, super, fx, b)
		sessA, platform := sessions(a)[0], sessions(a)[3]
		gw, ad, wk := d.Connect(t, "gateway"), d.Connect(t, "admin"), d.Connect(t, "worker")

		// Give B's registration visible values: the flag stays false, so the constraint of the sprint holds with
		// no authority; the test looks at whether A can change or read it.
		before := snapshot(t, super, "trusted_issuer", b)

		cols := `id::text AS id, require_certificate_binding, client_certificate_authorities`
		// A reads its own row's members and none of B's, with the gateway and the admin role.
		for _, c := range []struct {
			role string
			conn *pgx.Conn
		}{{"gateway", gw}, {"admin", ad}} {
			conn := c.conn
			rows, err := query(t, conn, sessA, `SELECT `+cols+` FROM pandokos.trusted_issuer`)
			if err != nil {
				t.Fatalf("%s: reading the members in A's session: %v", c.role, err)
			}
			sawA := false
			for _, r := range rows {
				switch r["id"] {
				case keyB:
					t.Errorf("%s: A's session reads the members of B's registration", c.role)
				case keyA:
					sawA = true
					if r["require_certificate_binding"] != false || r["client_certificate_authorities"] != "" {
						t.Errorf("%s: the defaults of a registration are %v, %q", c.role, r["require_certificate_binding"], r["client_certificate_authorities"])
					}
				}
			}
			if !sawA {
				t.Errorf("%s: A's session does not read the members of its own registration", c.role)
			}
		}
		// The worker has no privilege on the members.
		if _, err := query(t, wk, sessA, `SELECT require_certificate_binding FROM pandokos.trusted_issuer`); sqlstate(err) != insufficientPrivilege {
			t.Errorf("the worker's SELECT of the binding flag: %v, want %s", err, insufficientPrivilege)
		}
		if _, err := query(t, wk, platform, `SELECT client_certificate_authorities FROM pandokos.platform_issuer`); sqlstate(err) != insufficientPrivilege {
			t.Errorf("the worker's SELECT of the authorities of a platform registration: %v, want %s", err, insufficientPrivilege)
		}

		// A changes nothing of B's registration, and the gateway changes nothing at all.
		for _, set := range []string{"require_certificate_binding = false", "client_certificate_authorities = ''"} {
			n, err := execIn(t, ad, sessA, `UPDATE pandokos.trusted_issuer SET `+set+` WHERE id = $1::uuid`, keyB)
			if err == nil && n != 0 {
				t.Errorf("the admin role changed %d rows of B's registration (%s) from A's session", n, set)
			}
			if err != nil && sqlstate(err) != insufficientPrivilege {
				t.Errorf("UPDATE %s of B's registration: %v", set, err)
			}
			if n, err := execIn(t, ad, sessA, `UPDATE pandokos.trusted_issuer SET `+set+` WHERE id = $1::uuid`, keyA); err != nil || n != 1 {
				t.Errorf("the admin role cannot write %s on A's own registration: %d rows, %v", set, n, err)
			}
			for _, s := range []session{sessA, platform} {
				if _, err := execIn(t, gw, s, `UPDATE pandokos.trusted_issuer SET `+set); sqlstate(err) != insufficientPrivilege {
					t.Errorf("the gateway's UPDATE %s in session %s: %v, want %s", set, s.name, err, insufficientPrivilege)
				}
				if _, err := execIn(t, gw, s, `UPDATE pandokos.platform_issuer SET `+set); sqlstate(err) != insufficientPrivilege {
					t.Errorf("the gateway's UPDATE of a platform registration, %s, in session %s: %v", set, s.name, err)
				}
			}
		}
		if _, err := execIn(t, ad, sessA, `INSERT INTO pandokos.trusted_issuer (tenant_id, name, issuer, audience, require_certificate_binding) VALUES ($1::uuid, 'ins', 'https://ins.example.test', 'aud', false)`, b.String()); err == nil {
			t.Error("the admin role made a registration for B in A's session")
		}
		if got := snapshot(t, super, "trusted_issuer", b); got != before {
			t.Errorf("tenant B's registrations changed:\nbefore %s\nafter  %s", before, got)
		}

		// The platform's registration is not writable in a tenant's session, in any of the members.
		pid := scalar(t, super, `INSERT INTO pandokos.platform_issuer (name, issuer, audience, tenant_claim) VALUES ('p-'||substr(md5(random()::text),1,10), 'https://' || substr(md5(random()::text),1,12) || '.example.test', 'aud', 'org') RETURNING id::text`)
		beforeP := scalar(t, super, `SELECT to_jsonb(p)::text FROM pandokos.platform_issuer p WHERE id = $1::uuid`, pid)
		for _, set := range []string{"require_certificate_binding = false", "client_certificate_authorities = ''", "description = 'taken'"} {
			for _, s := range []session{sessA, sessions(a)[1], sessions(a)[2]} {
				n, err := execIn(t, ad, s, `UPDATE pandokos.platform_issuer SET `+set+` WHERE id = $1::uuid`, pid)
				if err == nil && n != 0 {
					t.Errorf("the admin role changed a platform registration (%s) in session %s", set, s.name)
				}
				if err != nil && sqlstate(err) != insufficientPrivilege {
					t.Errorf("UPDATE %s in session %s: %v", set, s.name, err)
				}
			}
			if n, err := execIn(t, ad, platform, `UPDATE pandokos.platform_issuer SET `+set+` WHERE id = $1::uuid`, pid); err != nil || n != 1 {
				t.Errorf("the platform scope cannot write %s: %d rows, %v", set, n, err)
			}
		}
		if _, err := execIn(t, ad, sessA, `INSERT INTO pandokos.platform_issuer (name, issuer, audience, tenant_claim, require_certificate_binding) VALUES ('x', 'https://x.example.test', 'aud', 'org', false)`); err == nil {
			t.Error("the admin role made a platform registration in a tenant's session")
		}
		afterP := scalar(t, super, `SELECT to_jsonb(p)::text FROM pandokos.platform_issuer p WHERE id = $1::uuid`, pid)
		if afterP != beforeP && !strings.Contains(afterP, "taken") {
			t.Errorf("the platform registration changed in a way the platform scope did not make")
		}
	})
}
