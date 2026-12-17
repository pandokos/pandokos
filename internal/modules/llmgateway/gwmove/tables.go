package gwmove

import "github.com/pandokos/pandokos/internal/kernel/move"

// byTenant is the filter of a table that has the tenant's identifier in tenant_id.
const byTenant = move.ByTenant

// byOrganization is the filter of a table that has the organization's identifier in organization_id.
const byOrganization = move.ByOrganization

// tenantsOfOrganization are the tenants the organization links; the transaction sets the organization.
const tenantsOfOrganization = "(SELECT l.tenant_id FROM pandokos.organization_tenant l WHERE l." + byOrganization + ")"

// The platform rows an organization's rows point at (dependencies), the union over the organization and its
// tenants. A model is the organization's when the resolver shows it (availability all, or selected and granted to
// the organization or to one of its tenants) or when a row of the organization or of one of its tenants names it; a
// provider when one of those models, a credential of a tenant, a limit rule or a rule of the platform names it. The
// visible predicate is that of ListVisibleModels.
const (
	modelsOfOrganization = "SELECT m.id FROM pandokos.model m WHERE m.availability = 'all'" +
		" OR m.id IN (SELECT g.model_id FROM pandokos.model_organization_grant g WHERE g." + byOrganization + ")" +
		" OR m.id IN (SELECT g.model_id FROM pandokos.model_tenant_grant g WHERE g.tenant_id IN " + tenantsOfOrganization + ")" +
		" OR m.id IN (SELECT r.model_id FROM pandokos.limit_rule r WHERE r.model_id IS NOT NULL AND r.tenant_id IN " + tenantsOfOrganization + ")" +
		" OR m.id IN (SELECT r.model_id FROM pandokos.platform_limit_rule r WHERE r.model_id IS NOT NULL AND r.tenant_id IN " + tenantsOfOrganization + ")" +
		" OR m.id IN (SELECT r.model_id FROM pandokos.organization_limit_rule r WHERE r.model_id IS NOT NULL AND r." + byOrganization + ")" +
		" OR m.id IN (SELECT l.model_id FROM pandokos.platform_organization_limit l WHERE l.model_id IS NOT NULL AND l." + byOrganization + ")" +
		" OR m.id IN (SELECT v.model_id FROM pandokos.tenant_price_version v WHERE v.tenant_id IN " + tenantsOfOrganization + ")"
	providersOfOrganization = "SELECT p.id FROM pandokos.provider p WHERE p.id IN (SELECT m.provider_id FROM pandokos.model m WHERE m.id IN (" + modelsOfOrganization + "))" +
		" OR p.name IN (SELECT c.provider FROM pandokos.provider_credential c WHERE c.tenant_id IN " + tenantsOfOrganization + ")" +
		" OR p.id IN (SELECT r.provider_id FROM pandokos.limit_rule r WHERE r.provider_id IS NOT NULL AND r.tenant_id IN " + tenantsOfOrganization + ")" +
		" OR p.id IN (SELECT r.provider_id FROM pandokos.platform_limit_rule r WHERE r.provider_id IS NOT NULL AND r.tenant_id IN " + tenantsOfOrganization + ")" +
		" OR p.id IN (SELECT r.provider_id FROM pandokos.organization_limit_rule r WHERE r.provider_id IS NOT NULL AND r." + byOrganization + ")" +
		" OR p.id IN (SELECT l.provider_id FROM pandokos.platform_organization_limit l WHERE l.provider_id IS NOT NULL AND l." + byOrganization + ")"
)

// tables are the gateway's tables of a tenant, at the places of v0.4 (the Order is that of the 57).
var tables = []move.Table{
	{Name: "provider_credential", Class: move.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.provider_credential WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.provider_credential FROM STDIN",
		Delete: "DELETE FROM pandokos.provider_credential WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.provider_credential WHERE " + byTenant,
		Order:  60},
	{Name: "limit_rule", Class: move.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.limit_rule WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.limit_rule FROM STDIN",
		Delete: "DELETE FROM pandokos.limit_rule WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.limit_rule WHERE " + byTenant,
		Order:  110},
	{Name: "platform_limit_rule", Class: move.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.platform_limit_rule WHERE " + byTenant + " ORDER BY id) TO STDOUT",
		Import: "COPY pandokos.platform_limit_rule FROM STDIN",
		Delete: "DELETE FROM pandokos.platform_limit_rule WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.platform_limit_rule WHERE " + byTenant,
		Order:  120},
	{Name: "model_tenant_grant", Class: move.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.model_tenant_grant WHERE " + byTenant + " ORDER BY model_id, tenant_id) TO STDOUT",
		Import: "COPY pandokos.model_tenant_grant FROM STDIN",
		Delete: "DELETE FROM pandokos.model_tenant_grant WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.model_tenant_grant WHERE " + byTenant,
		Order:  130},
	{Name: "tenant_model_restriction", Class: move.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.tenant_model_restriction WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.tenant_model_restriction FROM STDIN",
		Delete: "DELETE FROM pandokos.tenant_model_restriction WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.tenant_model_restriction WHERE " + byTenant,
		Order:  140},
	{Name: "metadata_key_policy", Class: move.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.metadata_key_policy WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.metadata_key_policy FROM STDIN",
		Delete: "DELETE FROM pandokos.metadata_key_policy WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.metadata_key_policy WHERE " + byTenant,
		Order:  150},
	{Name: "tenant_price_version", Class: move.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.tenant_price_version WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.tenant_price_version FROM STDIN",
		Delete: "DELETE FROM pandokos.tenant_price_version WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.tenant_price_version WHERE " + byTenant,
		Order:  160},
	{Name: "tenant_price_rate", Class: move.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.tenant_price_rate WHERE " + byTenant + " ORDER BY tenant_id, price_version_id, category COLLATE \"C\", threshold) TO STDOUT",
		Import: "COPY pandokos.tenant_price_rate FROM STDIN",
		Delete: "DELETE FROM pandokos.tenant_price_rate WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.tenant_price_rate WHERE " + byTenant,
		Order:  170},
	{Name: "usage_record", Class: move.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.usage_record WHERE " + byTenant + " ORDER BY tenant_id, started_at, id) TO STDOUT",
		Import: "COPY pandokos.usage_record FROM STDIN",
		Delete: "DELETE FROM pandokos.usage_record WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.usage_record WHERE " + byTenant,
		Order:  250},
	{Name: "limit_event", Class: move.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.limit_event WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.limit_event FROM STDIN",
		Delete: "DELETE FROM pandokos.limit_event WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.limit_event WHERE " + byTenant,
		Order:  260},
	{Name: "usage_rollup", Class: move.ClassState,
		Export: "COPY (SELECT * FROM pandokos.usage_rollup WHERE " + byTenant + " ORDER BY tenant_id, hour, principal_kind COLLATE \"C\", principal_id COLLATE \"C\"," +
			" key_id COLLATE \"C\", provider COLLATE \"C\", model COLLATE \"C\", model_id COLLATE \"C\", currency COLLATE \"C\", price_source COLLATE \"C\"," +
			" outcome COLLATE \"C\", credential) TO STDOUT",
		Import: "COPY pandokos.usage_rollup FROM STDIN",
		Delete: "DELETE FROM pandokos.usage_rollup WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.usage_rollup WHERE " + byTenant,
		Order:  320},
	{Name: "usage_rollup_state", Class: move.ClassState,
		Export: "COPY (SELECT * FROM pandokos.usage_rollup_state WHERE " + byTenant + " ORDER BY tenant_id) TO STDOUT",
		Import: "COPY pandokos.usage_rollup_state FROM STDIN",
		Delete: "DELETE FROM pandokos.usage_rollup_state WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.usage_rollup_state WHERE " + byTenant,
		Order:  330},

	{Name: "price_version", Class: move.ClassExcluded, Order: 490},
	{Name: "price_rate", Class: move.ClassExcluded, Order: 500},
	{Name: "price_import", Class: move.ClassExcluded, Order: 510},
}

// organizationTables are the gateway's tables of an organization: its grants, its ceilings and the platform's ceilings
// that name it.
var organizationTables = []move.Table{
	{Name: "model_organization_grant", Class: move.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.model_organization_grant WHERE " + byOrganization + " ORDER BY model_id, organization_id) TO STDOUT",
		Import: "COPY pandokos.model_organization_grant FROM STDIN",
		Delete: "DELETE FROM pandokos.model_organization_grant WHERE " + byOrganization,
		Count:  "SELECT count(*) FROM pandokos.model_organization_grant WHERE " + byOrganization,
		Order:  800},
	{Name: "platform_organization_limit", Class: move.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.platform_organization_limit WHERE " + byOrganization + " ORDER BY id) TO STDOUT",
		Import: "COPY pandokos.platform_organization_limit FROM STDIN",
		Delete: "DELETE FROM pandokos.platform_organization_limit WHERE " + byOrganization,
		Count:  "SELECT count(*) FROM pandokos.platform_organization_limit WHERE " + byOrganization,
		Order:  810},
	{Name: "organization_limit_setting", Class: move.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.organization_limit_setting WHERE " + byOrganization + " ORDER BY organization_id) TO STDOUT",
		Import: "COPY pandokos.organization_limit_setting FROM STDIN",
		Delete: "DELETE FROM pandokos.organization_limit_setting WHERE " + byOrganization,
		Count:  "SELECT count(*) FROM pandokos.organization_limit_setting WHERE " + byOrganization,
		Order:  820},
	{Name: "organization_limit_rule", Class: move.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.organization_limit_rule WHERE " + byOrganization + " ORDER BY organization_id, id) TO STDOUT",
		Import: "COPY pandokos.organization_limit_rule FROM STDIN",
		Delete: "DELETE FROM pandokos.organization_limit_rule WHERE " + byOrganization,
		Count:  "SELECT count(*) FROM pandokos.organization_limit_rule WHERE " + byOrganization,
		Order:  830},
}

// organizationDependencies are the platform rows the organization's rows and its tenants' rows point at.
var organizationDependencies = []move.Table{
	{Name: "provider", Class: move.ClassDependency,
		Export: "COPY (SELECT * FROM pandokos.provider WHERE id IN (" + providersOfOrganization + ") ORDER BY id) TO STDOUT",
		Import: "COPY pandokos.provider FROM STDIN",
		Order:  770},
	{Name: "provider_endpoint", Class: move.ClassDependency,
		Export: "COPY (SELECT * FROM pandokos.provider_endpoint WHERE provider_id IN (" + providersOfOrganization + ") ORDER BY id) TO STDOUT",
		Import: "COPY pandokos.provider_endpoint FROM STDIN",
		Order:  775},
	{Name: "model", Class: move.ClassDependency,
		Export: "COPY (SELECT * FROM pandokos.model WHERE id IN (" + modelsOfOrganization + ") ORDER BY id) TO STDOUT",
		Import: "COPY pandokos.model FROM STDIN",
		Order:  780},
}
