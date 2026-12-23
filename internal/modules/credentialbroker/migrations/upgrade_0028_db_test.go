package migrations_test

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/test/dbtest"
)

// TestUpgrade0028 is the upgrade test of migration 0028 for the rolling rule: on a database at 27 that holds a
// tenant with a service account, the migration keeps what exists, a connection with its credential and its access
// list is written for them, the schema is not declared complete by the upgrade itself, the ledger declares
// compatible-from 27 and a second run changes nothing.
func TestUpgrade0028(t *testing.T) {
	d := dbtest.New(t)
	d.MigrateTo(t, 27)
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
	all, err := module.Migrations(composition.Declared())
	if err != nil {
		t.Fatal(err)
	}
	tid := d.SeedTenant(t, "up28-tenant")
	account := d.SeedServiceAccount(t, tid, "caller")
	completed := scalar(`SELECT coalesce(max(schema_version), 0)::text FROM pandokos.upgrade_completed`)

	res, err := migrate.Apply(ctx, d.Connect(t, "owner"), all[:28], "v-test")
	if err != nil || len(res.Applied) != 1 || res.Applied[0].Version != 28 {
		t.Fatalf("the upgrade: %+v %v", res, err)
	}

	if got := scalar(`SELECT count(*)::text FROM pandokos.service_account WHERE id = $1::uuid`, account); got != "1" {
		t.Errorf("%s service accounts, want the one that existed", got)
	}
	conn := scalar(`INSERT INTO pandokos.connection (tenant_id, name, base_url, scheme) VALUES ($1::uuid, 'crm', 'https://api.example.test', 'bearer') RETURNING id::text`, tid.String())
	scalar(`INSERT INTO pandokos.connection_credential (tenant_id, id, connection_id, key_version, sealed, fingerprint)
		VALUES ($1::uuid, pandokos.uuid_v7(), $2::uuid, 1, decode(repeat('00', 61), 'hex'), repeat('a', 32)) RETURNING id::text`, tid.String(), conn)
	scalar(`INSERT INTO pandokos.connection_service_account (tenant_id, connection_id, service_account_id)
		VALUES ($1::uuid, $2::uuid, $3::uuid) RETURNING connection_id::text`, tid.String(), conn, account)

	if got := scalar(`SELECT coalesce(max(schema_version), 0)::text FROM pandokos.upgrade_completed`); got != completed {
		t.Errorf("the completed version is %s after the migration, %s before: the operator declares it", got, completed)
	}
	if got := scalar(`SELECT name || ':' || compatible_from FROM pandokos.schema_migration WHERE version = 28`); got != "connections:27" {
		t.Errorf("row 28 is %q, want connections:27", got)
	}
	res, err = migrate.Apply(ctx, d.Connect(t, "owner"), all[:28], "v-test")
	if err != nil || len(res.Applied) != 0 {
		t.Fatalf("a second run: %+v %v, want nothing applied", res, err)
	}
}
