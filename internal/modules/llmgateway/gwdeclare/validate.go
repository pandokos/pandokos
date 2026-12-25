package gwdeclare

import (
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/declare"
)

func validateProviders(_ *declare.Document, v any) error {
	once := declare.Once()
	for _, p := range v.([]Provider) {
		if p.Name == "" {
			return declare.Invalidf("a provider has no name")
		}
		if err := once("provider", p.Name); err != nil {
			return err
		}
		for _, e := range p.Endpoints {
			if e.Name == "" {
				return declare.Invalidf("an endpoint of provider %s has no name", p.Name)
			}
			if err := once("endpoint", p.Name+"/"+e.Name); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateModels(_ *declare.Document, v any) error {
	once := declare.Once()
	for _, m := range v.([]Model) {
		if m.Provider == "" || m.Name == "" {
			return declare.Invalidf("a model needs provider and name")
		}
		if err := once("model", m.Provider+"/"+m.Name); err != nil {
			return err
		}
	}
	return nil
}

func validateGrants(_ *declare.Document, v any) error {
	once := declare.Once()
	for i, g := range v.([]ModelGrant) {
		switch {
		case g.Tenant != "":
			return declare.Invalidf("model_grants[%d].tenant: a grant of the platform names organizations: write organizations", i)
		case len(g.Tenants) > 0:
			return declare.Invalidf("model_grants[%d].tenants: a grant of the platform names organizations: write organizations; tenants belong to the document of the organization", i)
		}
		for _, o := range g.Organizations {
			if err := once("model grant", g.Provider+"/"+g.Model+" "+o); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateOrganizationGrants(_ *declare.Document, v any) error {
	once := declare.Once()
	for i, g := range v.([]ModelGrant) {
		switch {
		case g.Tenant != "":
			return declare.Invalidf("model_grants[%d].tenant: a grant of an organization names tenants: write tenants", i)
		case len(g.Organizations) > 0:
			return declare.Invalidf("model_grants[%d].organizations: the organization grants a model to its tenants: write tenants; the platform grants it to organizations", i)
		}
		for _, t := range g.Tenants {
			if err := once("model grant", g.Provider+"/"+g.Model+" "+t); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateTimeZones(_ *declare.Document, v any) error {
	once := declare.Once()
	for i, z := range v.([]OrganizationTimeZone) {
		if z.Organization == "" || z.TimeZone == "" {
			return declare.Invalidf("organization_limit_time_zones[%d] needs organization and time_zone", i)
		}
		if err := once("organization time zone", z.Organization); err != nil {
			return err
		}
	}
	return nil
}

func validatePriceOverrides(_ *declare.Document, v any) error {
	once := declare.Once()
	for _, o := range v.([]PriceVersion) {
		if err := declare.CheckInstant("price override "+o.Provider+"/"+o.Model, o.ValidFrom); err != nil {
			return err
		}
		if err := once("price override", o.Provider+"/"+o.Model+" "+o.ValidFrom); err != nil {
			return err
		}
	}
	return nil
}

// precheckCeilings is what v0.4 checked first of all: a ceiling has no subject.
func precheckCeilings(_ *declare.Document, v any) error {
	for _, l := range v.([]Limit) {
		if l.Mapping != nil {
			return declare.Invalidf("a platform ceiling has no subject: a mapping subject belongs to a limit of a tenant")
		}
	}
	return nil
}

func validateCeilings(_ *declare.Document, v any) error {
	once := declare.Once()
	for i, l := range v.([]Limit) {
		if l.Metric == "" {
			return declare.Invalidf("a platform limit has no metric")
		}
		if l.Tenant != "" {
			return declare.Invalidf("platform_limits[%d].tenant: a ceiling of the platform names an organization: write organization", i)
		}
		if err := once("platform limit", limitKey(l.orgRef(), l)); err != nil {
			return err
		}
	}
	return nil
}

func validateOrganizationLimits(_ *declare.Document, v any) error {
	once := declare.Once()
	for i, l := range v.([]Limit) {
		switch {
		case l.Metric == "":
			return declare.Invalidf("a limit has no metric")
		case !adminapi.LimitMetric(l.Metric).Valid():
			return declare.Invalidf("limits[%d].metric is not a metric of limits", i)
		case l.Subject != "" || l.Mapping != nil:
			return declare.Invalidf("limits[%d].subject: a ceiling of an organization is on a tenant: write tenant, or none for the default of every tenant", i)
		case l.Organization != "":
			return declare.Invalidf("limits[%d].organization: the limits are those of the organization of the document", i)
		}
		if err := once("limit", limitKey(l.tenantRef(), l)); err != nil {
			return err
		}
	}
	return nil
}

func validateLimits(_ *declare.Document, v any) error {
	once := declare.Once()
	for i, l := range v.([]Limit) {
		if l.Metric == "" {
			return declare.Invalidf("a limit has no metric")
		}
		if l.Organization != "" {
			return declare.Invalidf("limits[%d].organization: a limit of a tenant has a subject", i)
		}
		if l.Mapping != nil {
			m := l.Mapping
			switch {
			case l.Subject != "":
				return declare.Invalidf("a limit has a subject and a mapping subject")
			case m.Scope != declare.IssuerScopeTenant && m.Scope != declare.IssuerScopePlatform:
				return declare.Invalidf("the scope of a mapping subject is tenant or platform")
			case m.Issuer == "" || m.Subject == "":
				return declare.Invalidf("a mapping subject needs scope, issuer and subject")
			case m.Scope == declare.IssuerScopePlatform:
				return declare.Invalidf("limit subject %s: a tenant maps identities of an issuer of its organization", m.Subject)
			}
		} else if _, _, ok := subjectOf(l.Subject); !ok {
			return declare.Invalidf("the subject %q of a limit is not tenant, service_account: NAME, key: KEY-ID or a mapping", l.Subject)
		}
		if err := once("limit", limitKey(l.subjectText(), l)); err != nil {
			return err
		}
	}
	return nil
}

func validatePriceLists(_ *declare.Document, v any) error {
	once := declare.Once()
	for _, pl := range v.([]PriceList) {
		if pl.Currency == "" {
			return declare.Invalidf("a price list has no currency")
		}
		if err := once("price list", pl.Currency); err != nil {
			return err
		}
		for _, ver := range pl.Versions {
			if ver.Provider == "" || ver.Model == "" {
				return declare.Invalidf("a version of price list %s needs provider and model", pl.Currency)
			}
			if err := declare.CheckInstant("price list "+pl.Currency+" "+ver.Provider+"/"+ver.Model, ver.ValidFrom); err != nil {
				return err
			}
			if err := once("price version", pl.Currency+" "+ver.Provider+"/"+ver.Model+" "+ver.ValidFrom); err != nil {
				return err
			}
		}
	}
	return nil
}
