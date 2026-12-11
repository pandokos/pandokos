package gwdeclare

import (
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
	for _, g := range v.([]ModelGrant) {
		if err := once("model grant", g.Provider+"/"+g.Model+" "+g.Tenant); err != nil {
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
	ls := v.([]Limit)
	for _, l := range ls {
		if l.Metric == "" {
			return declare.Invalidf("a platform limit has no metric")
		}
		if err := once("platform limit", limitKey(l.tenantRef(), l)); err != nil {
			return err
		}
	}
	return nil
}

func validateLimits(_ *declare.Document, v any) error {
	once := declare.Once()
	for _, l := range v.([]Limit) {
		if l.Metric == "" {
			return declare.Invalidf("a limit has no metric")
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
