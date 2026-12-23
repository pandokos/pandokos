package pseudonymization_test

// A vault written with SQL, for the tests of the schema and of the lifecycle: it needs the tables and nothing else
// of the module. Its sealed values are placeholders.

import (
	"testing"

	"github.com/pandokos/pandokos/test/dbtest"
)

// seeded are the identifiers of a vault of a tenant: a scope with four entries (one of them taken for another) and a
// person, a scope retired into it and an erased one.
type seeded struct {
	tid, scope, retired, erased      string
	given, family, alias, phone, who string
}

func seedVault(t testing.TB, d *dbtest.Database, tid string) seeded {
	t.Helper()
	s := seeded{tid: tid}
	ctx := ctxFor(t)
	super := d.SharedSuper(t)
	one := func(sql string, args ...any) (id string) {
		if err := super.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatalf("seed: %v\n%s", err, sql)
		}
		return id
	}
	run := func(sql string, args ...any) {
		if _, err := super.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("seed: %v\n%s", err, sql)
		}
	}
	run(`INSERT INTO pandokos.pseudonymization_settings (tenant_id, scopes, name_key_version) VALUES ($1::uuid, 3, 1)`, tid)
	s.scope = one(`INSERT INTO pandokos.pseudonymization_scope (tenant_id, name, restore, entries, people)
		VALUES ($1::uuid, 'contact-1', 'normalized', 4, 1) RETURNING id::text`, tid)
	s.retired = one(`INSERT INTO pandokos.pseudonymization_scope (tenant_id, name, restore, retired_into)
		VALUES ($1::uuid, 'contact-old', 'normalized', $2::uuid) RETURNING id::text`, tid, s.scope)
	s.erased = one(`INSERT INTO pandokos.pseudonymization_scope (tenant_id, name_lookup, restore, erased_at)
		VALUES ($1::uuid, decode(md5('erased'), 'hex'), 'normalized', now()) RETURNING id::text`, tid)
	run(`INSERT INTO pandokos.pseudonymization_counter (tenant_id, scope_id, series, last)
		VALUES ($1::uuid, $2::uuid, 'name', 4), ($1::uuid, $2::uuid, 'phone', 1), ($1::uuid, $3::uuid, 'name', 1)`, tid, s.scope, s.erased)
	const entry = `INSERT INTO pandokos.pseudonymization_entry (tenant_id, id, scope_id, kind, number, role, alias_of, lookup, key_version, sealed)
		VALUES ($1::uuid, pandokos.uuid_v7(), $2::uuid, $3, $4, $5, $6::uuid, decode(md5($7), 'hex'), 1, decode(repeat('00', 61), 'hex')) RETURNING id::text`
	s.given = one(entry, tid, s.scope, "name", 1, "given", nil, "1")
	s.family = one(entry, tid, s.scope, "name", 2, "family", nil, "2")
	s.alias = one(entry, tid, s.scope, "name", 3, "given", s.given, "3")
	s.phone = one(entry, tid, s.scope, "phone", 1, nil, nil, "4")
	s.who = one(`INSERT INTO pandokos.pseudonymization_person (tenant_id, scope_id, external_id, number)
		VALUES ($1::uuid, $2::uuid, 'person-1', 4) RETURNING id::text`, tid, s.scope)
	run(`INSERT INTO pandokos.pseudonymization_person_entry (tenant_id, person_id, form, position, entry_id)
		VALUES ($1::uuid, $2::uuid, 1, 0, $3::uuid), ($1::uuid, $2::uuid, 1, 1, $4::uuid), ($1::uuid, $2::uuid, 0, 0, $5::uuid)`,
		tid, s.who, s.given, s.family, s.phone)
	return s
}
