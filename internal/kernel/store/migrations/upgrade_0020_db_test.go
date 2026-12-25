package migrations_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
	"github.com/pandokos/pandokos/test/testcert"
)

// bundleOfN is a PEM bundle of n certificates in the form the administration API writes.
func bundleOfN(t *testing.T, n int) string {
	t.Helper()
	var b strings.Builder
	for i := 0; i < n; i++ {
		ca, err := testcert.NewCA(time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(ca.CertPEM())
	}
	return b.String()
}

// TestUpgrade0020 is T-1349: migration 0020 on a database at 19 that holds a certificate scope, a mapping,
// issuers and usage. After it the two tables and the five functions of the certificates are gone, the three
// columns and their constraints exist, the grants of section 5.2 are given and no others change, compatible_from
// is 20, the data and the privileges of every other table are as before, both erasure functions run and name no
// certificate table, the issuers have the defaults; from 17 the chain 18, 19, 20 applies; a second run changes
// nothing; the lint of rule L-24 accepts the file.
func TestUpgrade0020(t *testing.T) {
	dbtest.Need0020(t)
	d := dbtest.New(t)
	d.MigrateTo(t, 19)
	super := d.Super(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := super.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	scalar := func(q string, args ...any) string {
		t.Helper()
		var s string
		if err := super.QueryRow(ctx, q, args...).Scan(&s); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
		return s
	}

	// A world at 19: the schema is at 19 and this binary's is 20, so everything is seeded by the superuser.
	a := d.SeedTenantBare(t, "up20-a")
	sa := d.SeedServiceAccount(t, a, "up20-sa")
	d.SeedVirtualKey(t, a, sa)
	ti := seedTrustedIssuer(t, d, a, "up20-ti")
	seedSubjectMapping(t, d, a, ti, false, sa, "up20-subject")
	pi := seedListingIssuer(t, d, "up20-pi", a)
	b := d.SeedTenantBare(t, "up20-b")
	var scope string
	if err := super.QueryRow(ctx, `INSERT INTO pandokos.certificate_scope (tenant_id, kind, pattern) VALUES ($1::uuid, 'uri', 'spiffe://up20.test/') RETURNING id::text`, a.String()).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO pandokos.certificate_mapping (tenant_id, scope_id, identity, service_account_id) VALUES ($1::uuid, $2::uuid, 'spiffe://up20.test/w', $3::uuid)`, a.String(), scope, sa)
	exec(`INSERT INTO pandokos.usage_record (tenant_id, id, started_at, request_id, principal_kind, principal_id, provider, api_family, operation, model, outcome,
			duration_ms, input_source, output_source, cost_status)
		VALUES ($1::uuid, pandokos.uuid_v7(), now(), md5('up20'), 'service_account', $2::uuid, 'openai', 'openai', 'chat.completions', 'm', 'ok', 1, 'none', 'none', 'none')`, a.String(), sa)

	grants := func() string {
		return scalar(`SELECT coalesce(string_agg(table_name || ':' || grantee || ':' || privilege_type, ',' ORDER BY table_name, grantee, privilege_type), '')
			FROM information_schema.role_table_grants WHERE table_schema = 'pandokos' AND table_name NOT IN ('certificate_scope', 'certificate_mapping')`)
	}
	digests := d.TableDigests(t, a)
	beforeGrants := grants()
	issuersBefore := issuerRows2(t, scalar)
	for _, table := range []string{"certificate_scope", "certificate_mapping"} {
		if scalar(`SELECT count(*)::text FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = 'pandokos' AND c.relname = $1`, table) != "1" {
			t.Fatalf("%s does not exist at 19", table)
		}
	}

	d.MigrateTo(t, 20)

	t.Run("the certificate tables and functions are gone", func(t *testing.T) {
		for _, table := range []string{"certificate_scope", "certificate_mapping"} {
			if got := scalar(`SELECT count(*)::text FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = 'pandokos' AND c.relname = $1`, table); got != "0" {
				t.Errorf("%s still exists", table)
			}
		}
		for _, fn := range []string{"certificate_pattern_covers", "certificate_scope_guard", "certificate_mapping_guard", "certificate_scope_lookup", "record_certificate_auth_failure"} {
			if got := scalar(`SELECT count(*)::text FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname = 'pandokos' AND p.proname = $1`, fn); got != "0" {
				t.Errorf("the function %s still exists", fn)
			}
		}
		if got := scalar(`SELECT count(*)::text FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = 'pandokos' AND (c.relname LIKE '%certificate_scope%' OR c.relname LIKE '%certificate_mapping%')`); got != "0" {
			t.Errorf("%s relations of the certificates are left (indexes, sequences)", got)
		}
		// What 0019 added besides stays: the function of the cells and the partitions.
		for _, fn := range []string{"cell_other_tenants", "ensure_usage_partitions_range"} {
			if got := scalar(`SELECT count(*)::text FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname = 'pandokos' AND p.proname = $1`, fn); got == "0" {
				t.Errorf("the function %s of migration 0019 is gone", fn)
			}
		}
	})

	t.Run("the columns and the constraints exist, the registrations have the defaults", func(t *testing.T) {
		for _, c := range []struct{ table, column, typ, def string }{
			{"trusted_issuer", "require_certificate_binding", "boolean", "false"}, {"trusted_issuer", "client_certificate_authorities", "text", "''::text"},
			{"platform_issuer", "require_certificate_binding", "boolean", "false"}, {"platform_issuer", "client_certificate_authorities", "text", "''::text"},
		} {
			got := scalar(`SELECT data_type || '|' || is_nullable || '|' || coalesce(column_default, '') FROM information_schema.columns WHERE table_schema = 'pandokos' AND table_name = $1 AND column_name = $2`, c.table, c.column)
			if got != c.typ+"|NO|"+c.def {
				t.Errorf("%s.%s is %q, want %s NOT NULL DEFAULT %s", c.table, c.column, got, c.typ, c.def)
			}
		}
		if got := scalar(`SELECT data_type || '|' || is_nullable || '|' || coalesce(column_default, '') FROM information_schema.columns WHERE table_schema = 'pandokos' AND table_name = 'usage_record' AND column_name = 'certificate_bound'`); got != "boolean|YES|" {
			t.Errorf("usage_record.certificate_bound is %q, want boolean, nullable, no default", got)
		}
		for _, name := range []string{"trusted_issuer_client_authorities_format", "trusted_issuer_binding_needs_authority", "platform_issuer_client_authorities_format",
			"platform_issuer_binding_needs_authority", "usage_record_certificate_bound_kind"} {
			if got := scalar(`SELECT count(*)::text FROM pg_catalog.pg_constraint WHERE conname = $1 AND contype = 'c'`, name); got == "0" {
				t.Errorf("the constraint %s is missing", name)
			}
		}
		// every partition of the ledger has the column
		if got := scalar(`SELECT count(*)::text FROM pg_catalog.pg_inherits i JOIN pg_catalog.pg_class p ON p.oid = i.inhparent JOIN pg_catalog.pg_class c ON c.oid = i.inhrelid
			WHERE p.relname = 'usage_record' AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_attribute a WHERE a.attrelid = c.oid AND a.attname = 'certificate_bound' AND NOT a.attisdropped)`); got != "0" {
			t.Errorf("%s partitions have no certificate_bound", got)
		}
		for table, id := range map[string]string{"trusted_issuer": ti, "platform_issuer": pi} {
			if got := scalar(`SELECT require_certificate_binding::text || '|' || client_certificate_authorities FROM pandokos.`+table+` WHERE id = $1::uuid`, id); got != "false|" {
				t.Errorf("the existing %s has %q, want the defaults", table, got)
			}
		}
		if got := scalar(`SELECT coalesce(certificate_bound::text, 'NULL') FROM pandokos.usage_record WHERE tenant_id = $1::uuid`, a.String()); got != "NULL" {
			t.Errorf("an existing usage record has certificate_bound %s, want NULL", got)
		}
	})

	t.Run("the constraints", func(t *testing.T) {
		good, eight, nine := bundleOfN(t, 1), bundleOfN(t, 8), bundleOfN(t, 9)
		for _, table := range []string{"trusted_issuer", "platform_issuer"} {
			id := map[string]string{"trusted_issuer": ti, "platform_issuer": pi}[table]
			set := func(require bool, bundle string) error {
				_, err := super.Exec(ctx, `UPDATE pandokos.`+table+` SET require_certificate_binding = $2, client_certificate_authorities = $3 WHERE id = $1::uuid`, id, require, bundle)
				return err
			}
			reset := func() {
				exec(`UPDATE pandokos.`+table+` SET require_certificate_binding = false, client_certificate_authorities = '' WHERE id = $1::uuid`, id)
			}
			for name, c := range map[string]struct {
				require bool
				bundle  string
				ok      bool
			}{
				"empty bundle, flag off":                  {false, "", true},
				"one certificate":                         {false, good, true},
				"one certificate and the flag":            {true, good, true},
				"eight certificates":                      {false, eight, true},
				"nine certificates":                       {false, nine, false},
				"the flag without an authority":           {true, "", false},
				"text between the blocks":                 {false, strings.Replace(eight, "-----END CERTIFICATE-----\n----"+"-BEGIN", "-----END CERTIFICATE-----\nx\n----"+"-BEGIN", 1), false},
				"a private key block":                     {false, "----" + "-BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n", false},
				"a missing final line feed":               {false, strings.TrimSuffix(good, "\n"), false},
				"CRLF":                                    {false, strings.ReplaceAll(good, "\n", "\r\n"), false},
				"a blank line between lines":              {false, strings.Replace(good, "\n", "\n\n", 2), false},
				"leading text":                            {false, "x\n" + good, false},
				"a line of 65 characters":                 {false, "----" + "-BEGIN CERTIFICATE-----\n" + strings.Repeat("A", 65) + "\n-----END CERTIFICATE-----\n", false},
				"a character outside the base64 alphabet": {false, "----" + "-BEGIN CERTIFICATE-----\nAA*A\n-----END CERTIFICATE-----\n", false},
			} {
				reset()
				err := set(c.require, c.bundle)
				switch {
				case c.ok && err != nil:
					t.Errorf("%s: %s refused: %v", table, name, err)
				case !c.ok && err == nil:
					t.Errorf("%s: %s was accepted", table, name)
				}
			}
			reset()
			if err := set(true, good); err != nil {
				t.Fatal(err)
			}
			if _, err := super.Exec(ctx, `UPDATE pandokos.`+table+` SET client_certificate_authorities = '' WHERE id = $1::uuid`, id); err == nil {
				t.Errorf("%s: the bundle was emptied while the flag is set", table)
			}
			reset()
		}
		// usage_record: the value belongs to a token's row
		for _, c := range []struct {
			kind  string
			bound any
			ok    bool
		}{{"token", true, true}, {"token", false, true}, {"token", nil, true}, {"service_account", nil, true}, {"service_account", true, false}, {"service_account", false, false}} {
			_, err := super.Exec(ctx, `INSERT INTO pandokos.usage_record (tenant_id, id, started_at, request_id, principal_kind, principal_id, provider, api_family, operation, model, outcome,
				duration_ms, input_source, output_source, cost_status, certificate_bound)
				VALUES ($1::uuid, pandokos.uuid_v7(), now(), md5(random()::text), $2, $3::uuid, 'openai', 'openai', 'chat.completions', 'm', 'ok', 1, 'none', 'none', 'none', $4)`, a.String(), c.kind, sa, c.bound)
			if (err == nil) != c.ok {
				t.Errorf("usage_record %s with certificate_bound %v: error %v, want ok=%v", c.kind, c.bound, err, c.ok)
			}
		}
	})

	t.Run("the grants of section 5.2 and no others", func(t *testing.T) {
		if got := grants(); got != beforeGrants {
			t.Errorf("the table privileges changed\nbefore: %s\nafter:  %s", beforeGrants, got)
		}
		has := func(role, table, column, privilege string) bool {
			return scalar(`SELECT has_column_privilege($1, 'pandokos.'||$2, $3, $4)::text`, d.User(role), table, column, privilege) == "true"
		}
		for _, table := range []string{"trusted_issuer", "platform_issuer"} {
			for _, column := range []string{"require_certificate_binding", "client_certificate_authorities"} {
				for _, role := range []string{"gateway", "admin", "worker"} {
					for _, privilege := range []string{"INSERT", "UPDATE"} {
						want := role == "admin"
						if got := has(role, table, column, privilege); got != want {
							t.Errorf("%s may %s %s.%s: %v, want %v", role, privilege, table, column, got, want)
						}
					}
					// read as an existing column is read
					if got, want := has(role, table, column, "SELECT"), has(role, table, "audience", "SELECT"); got != want {
						t.Errorf("%s SELECT on %s.%s: %v, as audience: %v", role, table, column, got, want)
					}
				}
			}
		}
		for _, role := range []string{"gateway", "admin", "worker"} {
			if got, want := has(role, "usage_record", "certificate_bound", "INSERT"), role == "gateway"; got != want {
				t.Errorf("%s may INSERT usage_record.certificate_bound: %v, want %v", role, got, want)
			}
			if has(role, "usage_record", "certificate_bound", "UPDATE") {
				t.Errorf("%s may UPDATE usage_record.certificate_bound", role)
			}
			if got, want := has(role, "usage_record", "certificate_bound", "SELECT"), has(role, "usage_record", "outcome", "SELECT"); got != want {
				t.Errorf("%s SELECT on usage_record.certificate_bound: %v, as outcome: %v", role, got, want)
			}
		}
	})

	t.Run("the ledger row, the data and the privileges of the other tables", func(t *testing.T) {
		if got := scalar(`SELECT coalesce(compatible_from::text, 'NULL') FROM pandokos.schema_migration WHERE version = 20`); got != "20" {
			t.Errorf("row 20 holds compatible_from %s, want 20", got)
		}
		if got := scalar(`SELECT name FROM pandokos.schema_migration WHERE version = 20`); got != "certificate_bound_tokens" {
			t.Errorf("row 20 is %q", got)
		}
		for table, dg := range d.TableDigests(t, a) {
			switch table {
			case "schema_migration", "trusted_issuer", "platform_issuer", "usage_record":
				continue
			case "outbox_event", "outbox_stream":
				continue // the rows of the ledger that the constraint cases insert write their own events
			}
			if digests[table] != dg {
				t.Errorf("the rows of %s changed", table)
			}
		}
		if got := issuerRows2(t, scalar); got != issuersBefore {
			t.Errorf("the pre-existing columns of the issuers or of the ledger changed")
		}
		_ = b
	})

	t.Run("both erasure functions run and name no certificate table", func(t *testing.T) {
		for _, fn := range []string{"tenant_residue", "tenant_erasure_access"} {
			if def := scalar(`SELECT pg_get_functiondef(p.oid) FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname = 'pandokos' AND p.proname = $1`, fn); strings.Contains(def, "certificate") {
				t.Errorf("%s names a certificate table", fn)
			}
			tx, err := super.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, a.String()); err != nil {
				t.Fatal(err)
			}
			var out string
			if err := tx.QueryRow(ctx, `SELECT pandokos.`+fn+`()::text`).Scan(&out); err != nil {
				t.Errorf("%s: %v", fn, err)
			}
			if strings.Contains(out, "certificate") {
				t.Errorf("%s answers with a certificate table: %s", fn, out)
			}
			_ = tx.Rollback(ctx)
		}
	})

	t.Run("a second run changes nothing", func(t *testing.T) {
		conn := d.Connect(t, "owner")
		res, err := migrate.Apply(ctx, conn, embeddedMigrations(t)[:20], "v-test")
		if err != nil || len(res.Applied) != 0 {
			t.Fatalf("a second run: %+v %v, want nothing applied", res, err)
		}
		if got := scalar(`SELECT count(*)::text FROM pandokos.schema_migration`); got != "20" {
			t.Errorf("the ledger has %s rows, want 20", got)
		}
	})

	t.Run("the lint accepts the file (L-24)", func(t *testing.T) {
		var earlier []string
		for _, m := range embeddedMigrations(t) {
			if m.Version == 20 {
				if m.CompatibleFrom != 20 {
					t.Errorf("0020 declares compatible-from %d, want 20", m.CompatibleFrom)
				}
				if fs := isolation.LintRollingMigration(m.Version, m.CompatibleFrom, m.SQL, earlier); len(fs) != 0 {
					t.Errorf("findings: %+v", fs)
				}
			}
			earlier = append(earlier, m.SQL)
		}
	})
}

// issuerRows2 digests the columns that existed at 19 of the issuers and of the ledger.
func issuerRows2(t *testing.T, scalar func(string, ...any) string) string {
	t.Helper()
	var parts []string
	for _, q := range []string{
		`SELECT coalesce(md5(string_agg(x.j::text, ',' ORDER BY x.id)), '') FROM (SELECT id, to_jsonb(t) - 'require_certificate_binding' - 'client_certificate_authorities' - 'updated_at' AS j FROM pandokos.trusted_issuer t) x`,
		`SELECT coalesce(md5(string_agg(x.j::text, ',' ORDER BY x.id)), '') FROM (SELECT id, to_jsonb(t) - 'require_certificate_binding' - 'client_certificate_authorities' - 'updated_at' AS j FROM pandokos.platform_issuer t) x`,
		`SELECT coalesce(md5(string_agg(x.j::text, ',' ORDER BY x.id)), '') FROM (SELECT id, to_jsonb(t) - 'certificate_bound' - 'recorded_at' AS j FROM pandokos.usage_record t WHERE t.request_id = md5('up20')) x`,
	} {
		parts = append(parts, scalar(q))
	}
	return strings.Join(parts, "|")
}

// TestUpgrade0020From17 is the second half of T-1349: a database at 17 reaches 20 through 18 and 19, the data
// stays, and the issuers have the defaults.
func TestUpgrade0020From17(t *testing.T) {
	dbtest.Need0020(t)
	d := dbtest.New(t)
	d.MigrateTo(t, 17)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	a := d.SeedTenantBare(t, "up20-from17")
	ti := seedTrustedIssuer(t, d, a, "up20-from17-ti")
	pi := seedListingIssuer(t, d, "up20-from17-pi", a)
	d.MigrateTo(t, 20)
	super := d.Super(t)
	rows, err := super.Query(ctx, `SELECT version, name, coalesce(compatible_from, 0) FROM pandokos.schema_migration WHERE version >= 17 ORDER BY version`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var v, cf int
		var name string
		if err := rows.Scan(&v, &name, &cf); err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%d:%s:%d", v, name, cf))
	}
	rows.Close()
	if len(got) != 4 || !strings.HasPrefix(got[1], "18:") || !strings.HasPrefix(got[2], "19:") || !strings.HasPrefix(got[3], "20:certificate_bound_tokens:20") {
		t.Errorf("the ledger of migrations after 17 is %v", got)
	}
	for table, id := range map[string]string{"trusted_issuer": ti, "platform_issuer": pi} {
		var s string
		if err := super.QueryRow(ctx, `SELECT require_certificate_binding::text || '|' || client_certificate_authorities FROM pandokos.`+table+` WHERE id = $1::uuid`, id).Scan(&s); err != nil || s != "false|" {
			t.Errorf("%s: %q %v", table, s, err)
		}
	}
	var n string
	if err := super.QueryRow(ctx, `SELECT count(*)::text FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = 'pandokos' AND c.relname LIKE 'certificate\_%'`).Scan(&n); err != nil || n != "0" {
		t.Errorf("a certificate relation exists after the chain: %s %v", n, err)
	}
}
