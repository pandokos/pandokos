package migrations_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

// The kinds of a policy and of a stored value of release 0.7, and those added to them.
var (
	policyKindsBefore = []string{"email", "phone", "tax_code", "iban", "card", "vat", "name", "address"}
	policyKindsAdded  = []string{"person", "place", "bank_account", "identity_document", "id_code", "date", "organization",
		"account", "secret", "network_address", "url", "coordinates", "vehicle"}
	entryKindsBefore = []string{"name", "address", "email", "phone", "tax_code", "iban", "card", "vat", "text", "other"}
	entryKindsAdded  = []string{"place", "bank_account", "identity_document", "id_code", "date", "organization",
		"account", "secret", "network_address", "url", "coordinates", "vehicle"}
)

// TestUpgrade0056 is T-2765: every row of the release before stays valid, the new kinds are accepted and others
// refused, a tenant has a language and a country that only the administration writes, and the migration does not
// roll.
func TestUpgrade0056(t *testing.T) {
	all, err := module.Migrations(composition.Declared())
	if err != nil {
		t.Fatal(err)
	}
	if len(all) < 56 {
		t.Fatalf("there are %d migrations, want 0056", len(all))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	d := dbtest.New(t)
	d.MigrateTo(t, 55)
	tenant := d.SeedOrganizationTenant(t, dbtest.NewOrganization(t, d), "up55-tenant")
	super := d.Super(t)
	exec := func(sql string, args ...any) error {
		_, err := super.Exec(ctx, sql, args...)
		return err
	}
	must := func(sql string, args ...any) {
		t.Helper()
		if err := exec(sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	var scope string
	must(`INSERT INTO pandokos.pseudonymization_settings (tenant_id) VALUES ($1::uuid)`, tenant.String())
	if err := super.QueryRow(ctx, `INSERT INTO pandokos.pseudonymization_scope (tenant_id, name, restore)
		VALUES ($1::uuid, 's', 'normalized') RETURNING id::text`, tenant.String()).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	policies, entries := 0, 0
	policy := func(kinds []string) error {
		policies++
		return exec(`INSERT INTO pandokos.pseudonymization_policy (tenant_id, name, kinds) VALUES ($1::uuid, $2, $3)`,
			tenant.String(), "p"+strconv.Itoa(policies), kinds)
	}
	entry := func(kind string) error {
		entries++
		var label string
		var role *string
		switch kind {
		case "other":
			label = "BADGE"
		case "name":
			given := "given"
			role = &given
		}
		return exec(`INSERT INTO pandokos.pseudonymization_entry (tenant_id, id, scope_id, kind, label, number, role, lookup, key_version, sealed)
			VALUES ($1::uuid, pandokos.uuid_v7(), $2::uuid, $3, $4, $5, $6, decode(lpad(to_hex($5::int), 32, '0'), 'hex'), 1,
				decode(repeat('00', 40), 'hex'))`, tenant.String(), scope, kind, label, entries, role)
	}
	counter := func(series string) error {
		return exec(`INSERT INTO pandokos.pseudonymization_counter (tenant_id, scope_id, series, last) VALUES ($1::uuid, $2::uuid, $3, 1)`,
			tenant.String(), scope, series)
	}
	if err := policy(policyKindsBefore); err != nil {
		t.Fatalf("a policy of the release before: %v", err)
	}
	for _, k := range entryKindsBefore {
		if err := entry(k); err != nil {
			t.Fatalf("a value of the kind %s of the release before: %v", k, err)
		}
	}
	if err := errors.Join(counter("name"), counter("other:BADGE")); err != nil {
		t.Fatalf("counters of the release before: %v", err)
	}

	res, err := migrate.Apply(ctx, d.Connect(t, "owner"), all[:56], "v-test")
	if err != nil || len(res.Applied) != 1 || res.Applied[0].Version != 56 {
		t.Fatalf("applied %d migrations, version %d, err %v", len(res.Applied), res.Version, err)
	}
	var stored int
	if err := super.QueryRow(ctx, `SELECT count(*)::int FROM pandokos.pseudonymization_entry`).Scan(&stored); err != nil || stored != len(entryKindsBefore) {
		t.Errorf("%d values after the migration, %v", stored, err)
	}

	state := func(err error) string {
		var pe interface {
			error
			SQLState() string
		}
		if errors.As(err, &pe) {
			return pe.SQLState()
		}
		return ""
	}
	violates := func(err error) bool { return state(err) == "23514" }
	for _, k := range slices.Concat(policyKindsBefore, policyKindsAdded) {
		if err := policy([]string{k}); err != nil {
			t.Errorf("a policy with the kind %s: %v", k, err)
		}
	}
	for _, k := range []string{"text", "other", "nothing"} {
		if err := policy([]string{k}); !violates(err) {
			t.Errorf("a policy with the kind %s: %v, want a check violation", k, err)
		}
	}
	for _, k := range entryKindsAdded {
		if err := entry(k); err != nil {
			t.Errorf("a value of the kind %s: %v", k, err)
		}
	}
	for _, k := range []string{"person", "nothing"} {
		if err := entry(k); !violates(err) {
			t.Errorf("a value of the kind %s: %v, want a check violation", k, err)
		}
	}
	if err := counter("identity_document"); err != nil {
		t.Errorf("a counter of identity_document: %v", err)
	}
	if err := counter("a_series_that_is_far_too_long"); !violates(err) {
		t.Errorf("a counter of a series of 29 letters: %v, want a check violation", err)
	}

	// as runs one statement that must reach one row, as a role of the processes under the tenant.
	as := func(role, sql string, args ...any) error {
		tx, err := d.Connect(t, role).Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx) //nolint:errcheck // after a commit there is nothing to undo
		if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenant.String()); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, sql, args...)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return errors.New("no row")
		}
		return tx.Commit(ctx)
	}
	denied := func(err error) bool { return state(err) == "42501" }
	const update = `UPDATE pandokos.pseudonymization_settings SET language = $1, country = $2`
	const read = `SELECT language, country FROM pandokos.pseudonymization_settings`
	if err := as("admin", update, "it", "IT"); err != nil {
		t.Errorf("the administration writes the language and the country: %v", err)
	}
	for _, bad := range [][2]string{{"IT", "IT"}, {"it", "it"}, {"ita", "IT"}, {"it", "ITA"}, {"", "IT"}, {"it", ""}} {
		if err := as("admin", update, bad[0], bad[1]); !violates(err) {
			t.Errorf("language %q and country %q: %v, want a check violation", bad[0], bad[1], err)
		}
	}
	if err := as("admin", read); err != nil {
		t.Errorf("the administration reads them: %v", err)
	}
	if err := as("gateway", read); err != nil {
		t.Errorf("the gateway reads them: %v", err)
	}
	if err := as("gateway", update, "it", "IT"); !denied(err) {
		t.Errorf("the gateway writes them: %v", err)
	}
	if err := as("worker", read); !denied(err) {
		t.Errorf("the worker reads them: %v", err)
	}
	if err := as("worker", update, "it", "IT"); !denied(err) {
		t.Errorf("the worker writes them: %v", err)
	}

	var earlier []string
	for _, m := range all[:55] {
		earlier = append(earlier, m.SQL)
	}
	if k := all[55].CompatibleFrom; k != 56 {
		t.Errorf("0056 declares compatible-from %d, want 56: a binary of the release before cannot run beside it", k)
	}
	if f := isolation.LintRollingMigration(56, all[55].CompatibleFrom, all[55].SQL, earlier); len(f) != 0 {
		t.Errorf("the lint finds %v in a migration that does not roll", f)
	}
}
