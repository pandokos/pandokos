package pseudonymization

// What the deletion of a tenant and the move of an organization do with the vault.

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psadmin"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
)

// movedTables are the six tables of the vault and the two of the policies, in the order of their import: after the data key, under which every
// sealed value and blind index was made, and each after the tables its rows name. The rows travel as they are. The
// columns are named: with movedColumns, a destination whose tables differ is refused and nothing is left behind.
var movedTables = []move.Table{
	{Name: "pseudonymization_settings", Class: move.ClassRecord,
		Export: "COPY (SELECT tenant_id, default_restore, default_similar_words, unused_retention_days, scopes, name_key_version, updated_at, export_enabled, export_endpoint, export_headers, export_headers_key_version, language, country" +
			" FROM pandokos.pseudonymization_settings WHERE " + move.ByTenant + " ORDER BY tenant_id) TO STDOUT",
		Import: "COPY pandokos.pseudonymization_settings (tenant_id, default_restore, default_similar_words, unused_retention_days, scopes, name_key_version, updated_at, export_enabled, export_endpoint, export_headers, export_headers_key_version, language, country) FROM STDIN",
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
	{Name: "pseudonymization_policy", Class: move.ClassRecord,
		Export: "COPY (SELECT tenant_id, id, name, description, is_default, kinds, ordinary_words, labels, unreadable, exempt_models, patterns, terms, allowed, key_version, sealed, content_lost, version, created_at, updated_at, \"analyse\", scope_required" +
			" FROM pandokos.pseudonymization_policy WHERE " + move.ByTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.pseudonymization_policy (tenant_id, id, name, description, is_default, kinds, ordinary_words, labels, unreadable, exempt_models, patterns, terms, allowed, key_version, sealed, content_lost, version, created_at, updated_at, \"analyse\", scope_required) FROM STDIN",
		Delete: "DELETE FROM pandokos.pseudonymization_policy WHERE " + move.ByTenant,
		Count:  "SELECT count(*) FROM pandokos.pseudonymization_policy WHERE " + move.ByTenant,
		Order:  77},
	{Name: "pseudonymization_binding", Class: move.ClassRecord,
		Export: "COPY (SELECT tenant_id, service_account_id, policy_id, exempt, updated_at" +
			" FROM pandokos.pseudonymization_binding WHERE " + move.ByTenant + " ORDER BY tenant_id, service_account_id) TO STDOUT",
		Import: "COPY pandokos.pseudonymization_binding (tenant_id, service_account_id, policy_id, exempt, updated_at) FROM STDIN",
		Delete: "DELETE FROM pandokos.pseudonymization_binding WHERE " + move.ByTenant,
		Count:  "SELECT count(*) FROM pandokos.pseudonymization_binding WHERE " + move.ByTenant,
		Order:  78},
}

// movedColumns are the columns of the tables, as the statements above name them. The check of the sealed values
// reads the fields of an entry and of a policy by their positions.
var movedColumns = map[string][]string{
	"pseudonymization_settings":     psstore.SettingsColumns,
	"pseudonymization_scope":        {"tenant_id", "id", "name", "name_lookup", "restore", "similar_words", "retired_into", "version", "entries", "people", "created_at", "erased_at"},
	"pseudonymization_counter":      {"tenant_id", "scope_id", "series", "last"},
	"pseudonymization_entry":        psstore.EntryColumns,
	"pseudonymization_person":       {"tenant_id", "id", "scope_id", "external_id", "number", "active", "created_at"},
	"pseudonymization_person_entry": {"tenant_id", "person_id", "form", "position", "entry_id"},
	"pseudonymization_policy":       psstore.PolicyColumns,
	"pseudonymization_binding":      {"tenant_id", "service_account_id", "policy_id", "exempt", "updated_at"},
}

// movedOrganizationTables is the destination of the text export of an organization. Its headers are a secret of the
// organization, which the kernel moves before it and whose seal it checks.
var movedOrganizationTables = []move.Table{
	{Name: "pseudonymization_organization_export", Class: move.ClassRecord,
		Export: "COPY (SELECT organization_id, id, endpoint, headers_set, updated_at FROM pandokos.pseudonymization_organization_export WHERE " +
			move.ByOrganization + " ORDER BY organization_id) TO STDOUT",
		Import: "COPY pandokos.pseudonymization_organization_export (organization_id, id, endpoint, headers_set, updated_at) FROM STDIN",
		Delete: "DELETE FROM pandokos.pseudonymization_organization_export WHERE " + move.ByOrganization,
		Count:  "SELECT count(*) FROM pandokos.pseudonymization_organization_export WHERE " + move.ByOrganization,
		Order:  845},
}

// keptTables stay with the cell: the days of exempt traffic are what its own audit log was told. The release of the
// source removes them.
var keptTables = []move.Table{
	{Name: "pseudonymization_exempt_day", Class: move.ClassExcluded,
		Delete: "DELETE FROM pandokos.pseudonymization_exempt_day WHERE " + move.ByTenant,
		Count:  "SELECT count(*) FROM pandokos.pseudonymization_exempt_day WHERE " + move.ByTenant,
		Order:  79},
}

// movePart is the module's part of the move of an organization between cells.
func movePart() move.Part {
	return move.Part{Owner: Name, Tables: append(append([]move.Table(nil), movedTables...), keptTables...), Columns: movedColumns,
		OrganizationTables: append([]move.Table(nil), movedOrganizationTables...),
		Preflight:          preflight, CheckSecrets: psstore.CheckSecrets}
}

// preflight refuses a bundle for a cell in which a process of an earlier release may still run: with a vault, whose
// rows its worker would not delete with their tenant, and with a policy or a binding, which it would not apply.
func preflight(_ context.Context, p *move.Preflight) error {
	for _, g := range []struct {
		holds  string
		tables []string
		schema int
	}{
		{"a vault", []string{"pseudonymization_settings", "pseudonymization_scope", "pseudonymization_counter",
			"pseudonymization_entry", "pseudonymization_person", "pseudonymization_person_entry"}, psadmin.GateSchema},
		{"policies or bindings", []string{"pseudonymization_policy", "pseudonymization_binding"}, psadmin.PolicyGateSchema},
	} {
		rows := 0
		for _, table := range g.tables {
			n, err := p.TenantRows(table)
			if err != nil {
				return err
			}
			rows += n
		}
		if rows == 0 {
			continue
		}
		upgraded, err := p.UpgradedTo(g.schema)
		if err != nil {
			return err
		}
		if !upgraded {
			p.Refuse("the organization holds %s of pseudonymization: the upgrade of this cell must be complete at schema %d or later",
				g.holds, g.schema)
		}
	}
	return nil
}
