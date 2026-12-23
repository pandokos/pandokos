package pseudonymization

// What the deletion of a tenant and the move of an organization do with the vault.

import (
	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
)

// movedTables are the six tables of the vault, in the order of their import: after the data key, under which every
// sealed value and blind index was made, and each after the tables its rows name. The rows travel as they are. The
// columns are named: with movedColumns, a destination whose tables differ is refused and nothing is left behind.
var movedTables = []move.Table{
	{Name: "pseudonymization_settings", Class: move.ClassRecord,
		Export: "COPY (SELECT tenant_id, default_restore, default_similar_words, unused_retention_days, scopes, name_key_version, updated_at" +
			" FROM pandokos.pseudonymization_settings WHERE " + move.ByTenant + " ORDER BY tenant_id) TO STDOUT",
		Import: "COPY pandokos.pseudonymization_settings (tenant_id, default_restore, default_similar_words, unused_retention_days, scopes, name_key_version, updated_at) FROM STDIN",
		Delete: "DELETE FROM pandokos.pseudonymization_settings WHERE " + move.ByTenant,
		Count:  "SELECT count(*) FROM pandokos.pseudonymization_settings WHERE " + move.ByTenant,
		Order:  71},
	{Name: "pseudonymization_scope", Class: move.ClassRecord,
		Export: "COPY (SELECT tenant_id, id, name, name_lookup, restore, similar_words, retired_into, version, entries, people, created_at, erased_at" +
			" FROM pandokos.pseudonymization_scope WHERE " + move.ByTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.pseudonymization_scope (tenant_id, id, name, name_lookup, restore, similar_words, retired_into, version, entries, people, created_at, erased_at) FROM STDIN",
		Delete: "DELETE FROM pandokos.pseudonymization_scope WHERE " + move.ByTenant,
		Count:  "SELECT count(*) FROM pandokos.pseudonymization_scope WHERE " + move.ByTenant,
		Order:  72},
	{Name: "pseudonymization_counter", Class: move.ClassRecord,
		Export: "COPY (SELECT tenant_id, scope_id, series, last" +
			" FROM pandokos.pseudonymization_counter WHERE " + move.ByTenant + " ORDER BY tenant_id, scope_id, series COLLATE \"C\") TO STDOUT",
		Import: "COPY pandokos.pseudonymization_counter (tenant_id, scope_id, series, last) FROM STDIN",
		Delete: "DELETE FROM pandokos.pseudonymization_counter WHERE " + move.ByTenant,
		Count:  "SELECT count(*) FROM pandokos.pseudonymization_counter WHERE " + move.ByTenant,
		Order:  73},
	{Name: "pseudonymization_entry", Class: move.ClassRecord,
		Export: "COPY (SELECT tenant_id, id, scope_id, kind, label, number, role, as_number, part, alias_of, lookup, key_version, sealed, created_at, last_used_on" +
			" FROM pandokos.pseudonymization_entry WHERE " + move.ByTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.pseudonymization_entry (tenant_id, id, scope_id, kind, label, number, role, as_number, part, alias_of, lookup, key_version, sealed, created_at, last_used_on) FROM STDIN",
		Delete: "DELETE FROM pandokos.pseudonymization_entry WHERE " + move.ByTenant,
		Count:  "SELECT count(*) FROM pandokos.pseudonymization_entry WHERE " + move.ByTenant,
		Order:  74},
	{Name: "pseudonymization_person", Class: move.ClassRecord,
		Export: "COPY (SELECT tenant_id, id, scope_id, external_id, number, active, created_at" +
			" FROM pandokos.pseudonymization_person WHERE " + move.ByTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.pseudonymization_person (tenant_id, id, scope_id, external_id, number, active, created_at) FROM STDIN",
		Delete: "DELETE FROM pandokos.pseudonymization_person WHERE " + move.ByTenant,
		Count:  "SELECT count(*) FROM pandokos.pseudonymization_person WHERE " + move.ByTenant,
		Order:  75},
	{Name: "pseudonymization_person_entry", Class: move.ClassRecord,
		Export: "COPY (SELECT tenant_id, person_id, form, position, entry_id" +
			" FROM pandokos.pseudonymization_person_entry WHERE " + move.ByTenant + " ORDER BY tenant_id, person_id, form, position) TO STDOUT",
		Import: "COPY pandokos.pseudonymization_person_entry (tenant_id, person_id, form, position, entry_id) FROM STDIN",
		Delete: "DELETE FROM pandokos.pseudonymization_person_entry WHERE " + move.ByTenant,
		Count:  "SELECT count(*) FROM pandokos.pseudonymization_person_entry WHERE " + move.ByTenant,
		Order:  76},
}

// movedColumns are the columns of the tables, as the statements above name them. The check of the sealed values
// reads the fields of an entry by their positions.
var movedColumns = map[string][]string{
	"pseudonymization_settings":     {"tenant_id", "default_restore", "default_similar_words", "unused_retention_days", "scopes", "name_key_version", "updated_at"},
	"pseudonymization_scope":        {"tenant_id", "id", "name", "name_lookup", "restore", "similar_words", "retired_into", "version", "entries", "people", "created_at", "erased_at"},
	"pseudonymization_counter":      {"tenant_id", "scope_id", "series", "last"},
	"pseudonymization_entry":        psstore.EntryColumns,
	"pseudonymization_person":       {"tenant_id", "id", "scope_id", "external_id", "number", "active", "created_at"},
	"pseudonymization_person_entry": {"tenant_id", "person_id", "form", "position", "entry_id"},
}

// movePart is the module's part of the move of an organization between cells.
func movePart() move.Part {
	return move.Part{Owner: Name, Tables: append([]move.Table(nil), movedTables...), Columns: movedColumns,
		CheckSecrets: psstore.CheckSecrets}
}
