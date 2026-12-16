// Package gwdeclare is llm-gateway's part of a declarative document: its members (providers, models, grants,
// price overrides, ceilings, time zones of the organizations' ceilings, settings, model restriction, limits and price lists), how each is validated, read,
// planned and exported. The kernel's declare package runs them with its own, in the order of v0.4.
package gwdeclare

import (
	"github.com/pandokos/pandokos/internal/kernel/declare"
)

// The order of the members of a document and of the steps of a plan: those of v0.4, in steps of ten; the
// kernel's sections take the numbers between.
const (
	// Platform document: providers 10, models 20, grants 30, price overrides 40, ceilings 50; the kernel's
	// tenants (60) and platform issuers (70) follow.
	orderProviders      = 10
	orderModels         = 20
	orderGrants         = 30
	orderPriceOverrides = 40
	orderCeilings       = 50
	orderTimeZones      = 55
	// Tenant document: settings 10, model restriction 20; the kernel's roles (30) and service accounts (40);
	// limits 50, price lists 60; the kernel's token issuers (70), mappings (80) and destinations (90).
	orderSettings         = 10
	orderModelRestriction = 20
	orderLimits           = 50
	orderPriceLists       = 60
	// Organization document: the kernel's tenants (10), service accounts (20), token issuers (30) and mappings (40);
	// grants 50, limits 60; the kernel's event webhook (70).
	orderOrganizationGrants = 50
	orderOrganizationLimits = 60
	// v0.4 validated the price lists last, after the kernel's destinations (90).
	validatePriceListsOrder = 100

	// Plan of a platform document: providers 10, endpoints 20, models 30, grants 40, price overrides 50,
	// ceilings 60; the kernel's tenants (70) and platform issuers (80) follow.
	stepProviders = 10
	stepEndpoints = 20
	stepModels    = 30
	stepGrants    = 40
	stepOverrides = 50
	stepCeilings  = 60
	stepTimeZones = 65
	// Plan of a tenant document: settings 10, the kernel's roles (20) and service accounts (30), the model
	// restriction 40, the kernel's token issuers (50) and mappings (60), limits 70, price lists 80, the
	// active currency 90, the kernel's event destinations (100).
	stepSettings         = 10
	stepModelRestriction = 40
	stepLimits           = 70
	stepPrices           = 80
	stepCurrency         = 90
	// Plan of an organization document: the kernel's steps 10 to 40, grants 50, limits 60; the kernel's event
	// webhook (70).
	stepOrganizationGrants = 50
	stepOrganizationLimits = 60
)

// Sections are the members of a document that llm-gateway owns.
func Sections() []declare.Section {
	return []declare.Section{
		{Key: "providers", Kind: declare.KindPlatform, Order: orderProviders, AnyKind: true, New: func() any { return new([]Provider) },
			Validate: validateProviders, Read: readProviders, Export: exportProviders,
			Steps: []declare.Step{{Order: stepProviders, Plan: planProviders}, {Order: stepEndpoints, Plan: planEndpoints}}},
		{Key: "models", Kind: declare.KindPlatform, Order: orderModels, AnyKind: true, New: func() any { return new([]Model) },
			Validate: validateModels, Read: readModels, Export: exportModels,
			Steps: []declare.Step{{Order: stepModels, Plan: planModels}}},
		{Key: "model_grants", Kind: declare.KindPlatform, Order: orderGrants, AnyKind: true, New: func() any { return new([]ModelGrant) },
			Validate: validateGrants, Read: readGrants, Export: exportGrants,
			Steps: []declare.Step{{Order: stepGrants, Plan: planGrants}}},
		{Key: "price_overrides", Kind: declare.KindPlatform, Order: orderPriceOverrides, AnyKind: true, New: func() any { return new([]PriceVersion) },
			Validate: validatePriceOverrides, Read: readOverrides, Export: exportOverrides,
			Steps: []declare.Step{{Order: stepOverrides, Plan: planOverrides}}},
		{Key: "platform_limits", Kind: declare.KindPlatform, Order: orderCeilings, AnyKind: true, New: func() any { return new([]Limit) },
			Precheck: precheckCeilings, Validate: validateCeilings, Read: readCeilings, Export: exportCeilings,
			Steps: []declare.Step{{Order: stepCeilings, Plan: planCeilings}}},
		{Key: "organization_limit_time_zones", Kind: declare.KindPlatform, Order: orderTimeZones, New: func() any { return new([]OrganizationTimeZone) },
			Validate: validateTimeZones, Read: readTimeZones, Export: exportTimeZones,
			Steps: []declare.Step{{Order: stepTimeZones, Plan: planTimeZones}}},

		{Key: "model_grants", Kind: declare.KindOrganization, Order: orderOrganizationGrants, New: func() any { return new([]ModelGrant) },
			Validate: validateOrganizationGrants, Read: readOrganizationGrants, Export: exportOrganizationGrants,
			Steps: []declare.Step{{Order: stepOrganizationGrants, Plan: planOrganizationGrants}}},
		{Key: "limits", Kind: declare.KindOrganization, Order: orderOrganizationLimits, New: func() any { return new([]Limit) },
			Validate: validateOrganizationLimits, Read: readOrganizationLimits, Export: exportOrganizationLimits,
			Steps: []declare.Step{{Order: stepOrganizationLimits, Plan: planOrganizationLimits}}},

		{Key: "settings", Kind: declare.KindTenant, Order: orderSettings, AnyKind: true, New: func() any { return new(*Settings) },
			Read: readSettings, Export: exportSettings,
			Steps: []declare.Step{{Order: stepSettings, Plan: planSettings}, {Order: stepCurrency, Plan: planCurrency}}},
		{Key: "model_restriction", Kind: declare.KindTenant, Order: orderModelRestriction, AnyKind: true, New: func() any { return new(*Restriction) },
			Read: readRestriction, Export: exportRestriction,
			Steps: []declare.Step{{Order: stepModelRestriction, Plan: planModelRestriction}}},
		{Key: "limits", Kind: declare.KindTenant, Order: orderLimits, AnyKind: true, New: func() any { return new([]Limit) },
			Validate: validateLimits, Read: readLimits, Export: exportLimits,
			Steps: []declare.Step{{Order: stepLimits, Plan: planLimits}}},
		{Key: "price_lists", Kind: declare.KindTenant, Order: orderPriceLists, ValidateOrder: validatePriceListsOrder, AnyKind: true, New: func() any { return new([]PriceList) },
			Validate: validatePriceLists, Read: readPrices, Export: exportPrices,
			Steps: []declare.Step{{Order: stepPrices, Plan: planPrices}}},
	}
}
