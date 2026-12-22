package migrations_test

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

// TestUpgrade0030 is T-1733: on a database at 29 that holds a connection, migration 0030 adds the record of calls
// and the three notification triggers, declares compatible-from 27 with no finding of the rolling lint, and each
// kind of change of a connection sends vault:<tenant> once for its transaction: the payload the gateway knows.
func TestUpgrade0030(t *testing.T) {
	d := dbtest.New(t)
	d.MigrateTo(t, 29)
	super := d.Super(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	scalar := func(q string, args ...any) string {
		t.Helper()
		var s string
		if err := super.QueryRow(ctx, q, args...).Scan(&s); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
		return s
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := super.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	all, err := module.Migrations(composition.Declared())
	if err != nil {
		t.Fatal(err)
	}
	tid := d.SeedTenant(t, "up30-tenant")
	account := d.SeedServiceAccount(t, tid, "caller")
	const connectionSQL = `INSERT INTO pandokos.connection (tenant_id, name, base_url, scheme) VALUES ($1::uuid, $2, 'https://api.example.test', 'bearer') RETURNING id::text`
	kept := scalar(connectionSQL, tid.String(), "kept")

	if len(all) < 30 {
		t.Fatalf("the binary has %d migrations, want 0030", len(all))
	}
	res, err := migrate.Apply(ctx, d.Connect(t, "owner"), all[:30], "v-test")
	if err != nil || len(res.Applied) != 1 || res.Applied[0].Version != 30 {
		t.Fatalf("the upgrade: %+v %v", res, err)
	}
	if got := scalar(`SELECT count(*)::text FROM pandokos.connection WHERE id = $1::uuid`, kept); got != "1" {
		t.Errorf("%s connections, want the one that existed", got)
	}
	if got := scalar(`SELECT name || ':' || compatible_from FROM pandokos.schema_migration WHERE version = 30`); got != "connection_calls:27" {
		t.Errorf("row 30 is %q, want connection_calls:27", got)
	}
	var earlier []string
	for _, e := range all[:29] {
		earlier = append(earlier, e.SQL)
	}
	for _, f := range isolation.LintRollingMigration(30, all[29].CompatibleFrom, all[29].SQL, earlier) {
		t.Errorf("%s %s: %s", f.Rule, f.Object, f.Detail)
	}
	if got := scalar(`SELECT string_agg(tgname, ',' ORDER BY tgname) FROM pg_catalog.pg_trigger WHERE tgname IN
		('connection_notify', 'connection_credential_notify', 'connection_service_account_notify')`); got != "connection_credential_notify,connection_notify,connection_service_account_notify" {
		t.Errorf("the triggers are %q", got)
	}

	listener := d.Connect(t, "gateway")
	if _, err := listener.Exec(ctx, `LISTEN pandokos_cache`); err != nil {
		t.Fatal(err)
	}
	// sent runs the statements in one transaction and returns the payloads that arrived, up to the marker.
	sent := func(statements ...func()) (payloads []string) {
		t.Helper()
		exec(`BEGIN`)
		for _, s := range statements {
			s()
		}
		exec(`COMMIT`)
		exec(`SELECT pg_catalog.pg_notify('pandokos_cache', 'marker')`)
		for {
			n, err := listener.WaitForNotification(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if n.Payload == "marker" {
				return payloads
			}
			payloads = append(payloads, n.Payload)
		}
	}
	var conn string
	run := func(q string, args ...any) func() { return func() { t.Helper(); exec(q, args...) } }
	for _, c := range []struct {
		what       string
		statements []func()
	}{
		{"a connection created", []func(){func() { conn = scalar(connectionSQL, tid.String(), "crm") }}},
		{"a connection updated twice", []func(){
			func() { exec(`UPDATE pandokos.connection SET enabled = false WHERE id = $1::uuid`, conn) },
			func() { exec(`UPDATE pandokos.connection SET enabled = true WHERE id = $1::uuid`, conn) }}},
		{"a credential written", []func(){func() {
			exec(`INSERT INTO pandokos.connection_credential (tenant_id, id, connection_id, key_version, sealed, fingerprint)
				VALUES ($1::uuid, pandokos.uuid_v7(), $2::uuid, 1, decode(repeat('00', 61), 'hex'), repeat('a', 32))`, tid.String(), conn)
		}}},
		{"a credential revoked", []func(){func() { exec(`DELETE FROM pandokos.connection_credential WHERE connection_id = $1::uuid`, conn) }}},
		{"an account admitted", []func(){func() {
			exec(`INSERT INTO pandokos.connection_service_account (tenant_id, connection_id, service_account_id) VALUES ($1::uuid, $2::uuid, $3::uuid)`,
				tid.String(), conn, account)
		}}},
		{"an account removed", []func(){func() {
			exec(`DELETE FROM pandokos.connection_service_account WHERE connection_id = $1::uuid`, conn)
		}}},
		{"a connection deleted", []func(){run(`DELETE FROM pandokos.connection WHERE id = $1::uuid`, kept)}},
	} {
		if got := sent(c.statements...); len(got) != 1 || got[0] != "vault:"+tid.String() {
			t.Errorf("%s sent %q, want vault:<tenant> once", c.what, got)
		}
	}
}
