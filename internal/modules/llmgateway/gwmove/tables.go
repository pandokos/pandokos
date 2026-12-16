package gwmove

import "github.com/pandokos/pandokos/internal/kernel/tenantmove"

// byTenant is the filter of a table that has the tenant's identifier in tenant_id.
const byTenant = tenantmove.ByTenant

// The platform rows a tenant's rows point at (dependencies). A model is the tenant's when the resolver shows
// it (availability all, or selected and granted to the tenant) or when a row of the tenant names it; a
// provider when one of those models, a credential, a limit rule or a rule of the platform for the tenant
// names it. The visible predicate is that of ListVisibleModels.
const (
	modelsOfTenant = "SELECT m.id FROM pandokos.model m WHERE m.availability = 'all'" +
		" OR EXISTS (SELECT 1 FROM pandokos.model_tenant_grant g WHERE g.model_id = m.id AND g." + byTenant + ")" +
		" OR m.id IN (SELECT r.model_id FROM pandokos.limit_rule r WHERE r.model_id IS NOT NULL AND r." + byTenant + ")" +
		" OR m.id IN (SELECT r.model_id FROM pandokos.platform_limit_rule r WHERE r.model_id IS NOT NULL AND r." + byTenant + ")" +
		" OR m.id IN (SELECT v.model_id FROM pandokos.tenant_price_version v WHERE v." + byTenant + ")"
	providersOfTenant = "SELECT p.id FROM pandokos.provider p WHERE p.id IN (SELECT m.provider_id FROM pandokos.model m WHERE m.id IN (" + modelsOfTenant + "))" +
		" OR p.name IN (SELECT c.provider FROM pandokos.provider_credential c WHERE c." + byTenant + ")" +
		" OR p.id IN (SELECT r.provider_id FROM pandokos.limit_rule r WHERE r.provider_id IS NOT NULL AND r." + byTenant + ")" +
		" OR p.id IN (SELECT r.provider_id FROM pandokos.platform_limit_rule r WHERE r.provider_id IS NOT NULL AND r." + byTenant + ")"
)

// tables are the gateway's 18 tables of the inventory, at the places of v0.4 (the Order is that of the 57).
var tables = []tenantmove.Table{
	{Name: "provider_credential", Class: tenantmove.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.provider_credential WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.provider_credential FROM STDIN",
		Delete: "DELETE FROM pandokos.provider_credential WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.provider_credential WHERE " + byTenant,
		Order:  60},
	{Name: "limit_rule", Class: tenantmove.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.limit_rule WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.limit_rule FROM STDIN",
		Delete: "DELETE FROM pandokos.limit_rule WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.limit_rule WHERE " + byTenant,
		Order:  110},
	{Name: "platform_limit_rule", Class: tenantmove.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.platform_limit_rule WHERE " + byTenant + " ORDER BY id) TO STDOUT",
		Import: "COPY pandokos.platform_limit_rule FROM STDIN",
		Delete: "DELETE FROM pandokos.platform_limit_rule WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.platform_limit_rule WHERE " + byTenant,
		Order:  120},
	{Name: "model_tenant_grant", Class: tenantmove.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.model_tenant_grant WHERE " + byTenant + " ORDER BY model_id, tenant_id) TO STDOUT",
		Import: "COPY pandokos.model_tenant_grant FROM STDIN",
		Delete: "DELETE FROM pandokos.model_tenant_grant WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.model_tenant_grant WHERE " + byTenant,
		Order:  130},
	{Name: "tenant_model_restriction", Class: tenantmove.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.tenant_model_restriction WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.tenant_model_restriction FROM STDIN",
		Delete: "DELETE FROM pandokos.tenant_model_restriction WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.tenant_model_restriction WHERE " + byTenant,
		Order:  140},
	{Name: "metadata_key_policy", Class: tenantmove.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.metadata_key_policy WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.metadata_key_policy FROM STDIN",
		Delete: "DELETE FROM pandokos.metadata_key_policy WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.metadata_key_policy WHERE " + byTenant,
		Order:  150},
	{Name: "tenant_price_version", Class: tenantmove.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.tenant_price_version WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.tenant_price_version FROM STDIN",
		Delete: "DELETE FROM pandokos.tenant_price_version WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.tenant_price_version WHERE " + byTenant,
		Order:  160},
	{Name: "tenant_price_rate", Class: tenantmove.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.tenant_price_rate WHERE " + byTenant + " ORDER BY tenant_id, price_version_id, category COLLATE \"C\", threshold) TO STDOUT",
		Import: "COPY pandokos.tenant_price_rate FROM STDIN",
		Delete: "DELETE FROM pandokos.tenant_price_rate WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.tenant_price_rate WHERE " + byTenant,
		Order:  170},
	{Name: "usage_record", Class: tenantmove.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.usage_record WHERE " + byTenant + " ORDER BY tenant_id, started_at, id) TO STDOUT",
		Import: "COPY pandokos.usage_record FROM STDIN",
		Delete: "DELETE FROM pandokos.usage_record WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.usage_record WHERE " + byTenant,
		Order:  250},
	{Name: "limit_event", Class: tenantmove.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.limit_event WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.limit_event FROM STDIN",
		Delete: "DELETE FROM pandokos.limit_event WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.limit_event WHERE " + byTenant,
		Order:  260},
	{Name: "usage_rollup", Class: tenantmove.ClassState,
		Export: "COPY (SELECT * FROM pandokos.usage_rollup WHERE " + byTenant + " ORDER BY tenant_id, hour, principal_kind COLLATE \"C\", principal_id COLLATE \"C\"," +
			" key_id COLLATE \"C\", provider COLLATE \"C\", model COLLATE \"C\", model_id COLLATE \"C\", currency COLLATE \"C\", price_source COLLATE \"C\"," +
			" outcome COLLATE \"C\", credential) TO STDOUT",
		Import: "COPY pandokos.usage_rollup FROM STDIN",
		Delete: "DELETE FROM pandokos.usage_rollup WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.usage_rollup WHERE " + byTenant,
		Order:  320},
	{Name: "usage_rollup_state", Class: tenantmove.ClassState,
		Export: "COPY (SELECT * FROM pandokos.usage_rollup_state WHERE " + byTenant + " ORDER BY tenant_id) TO STDOUT",
		Import: "COPY pandokos.usage_rollup_state FROM STDIN",
		Delete: "DELETE FROM pandokos.usage_rollup_state WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.usage_rollup_state WHERE " + byTenant,
		Order:  330},

	{Name: "provider", Class: tenantmove.ClassDependency,
		Export: "COPY (SELECT * FROM pandokos.provider WHERE id IN (" + providersOfTenant + ") ORDER BY id) TO STDOUT",
		Import: "COPY pandokos.provider FROM STDIN",
		Order:  340},
	{Name: "provider_endpoint", Class: tenantmove.ClassDependency,
		Export: "COPY (SELECT * FROM pandokos.provider_endpoint WHERE provider_id IN (" + providersOfTenant + ") ORDER BY id) TO STDOUT",
		Import: "COPY pandokos.provider_endpoint FROM STDIN",
		Order:  350},
	{Name: "model", Class: tenantmove.ClassDependency,
		Export: "COPY (SELECT * FROM pandokos.model WHERE id IN (" + modelsOfTenant + ") ORDER BY id) TO STDOUT",
		Import: "COPY pandokos.model FROM STDIN",
		Order:  360},
	{Name: "price_version", Class: tenantmove.ClassExcluded, Order: 490},
	{Name: "price_rate", Class: tenantmove.ClassExcluded, Order: 500},
	{Name: "price_import", Class: tenantmove.ClassExcluded, Order: 510},
}

// released are the ceilings of the tenant's organization (sprint 13.3): the organization keeps its own, they
// are removed at release and not carried.
var released = []tenantmove.Table{{
	Name:   "organization_limit_rule",
	Delete: "DELETE FROM pandokos.organization_limit_rule WHERE " + byTenant,
	Count:  "SELECT count(*) FROM pandokos.organization_limit_rule WHERE " + byTenant,
}}
