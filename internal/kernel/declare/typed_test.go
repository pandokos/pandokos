package declare_test

import (
	"context"
	"reflect"
	"slices"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gwdeclare"
)

// decl is the declarations of the product: the kernel's sections and llm-gateway's.
var decl = declare.New(slices.Concat(declare.KernelSections(), gwdeclare.Sections()))

// tdoc is a document with its members typed, for the tests that build one by hand or read a member of one:
// since sprint 14.3 a declare.Document holds them by key (declare.Get).
type tdoc struct {
	Pandokos, Kind string
	LeftOut        []string

	Providers         []gwdeclare.Provider
	Models            []gwdeclare.Model
	ModelGrants       []gwdeclare.ModelGrant
	PriceOverrides    []gwdeclare.PriceVersion
	PlatformLimits    []gwdeclare.Limit
	Tenants           []declare.OrganizationTenant
	Organizations     []declare.PlatformOrganization
	PlatformIssuers   []declare.PlatformIssuer
	Settings          *gwdeclare.Settings
	ModelRestriction  *gwdeclare.Restriction
	Roles             []declare.Role
	ServiceAccounts   []declare.ServiceAccount
	Limits            []gwdeclare.Limit
	PriceLists        []gwdeclare.PriceList
	TokenIssuers      []declare.TokenIssuer
	SubjectMappings   []declare.SubjectMapping
	EventDestinations []declare.EventDestination
}

// doc is the declare.Document of the typed members.
func (d *tdoc) doc() *declare.Document {
	out := decl.NewDocument(d.Kind)
	out.Pandokos, out.LeftOut = d.Pandokos, d.LeftOut
	for _, m := range []struct {
		key string
		v   any
	}{
		{"providers", d.Providers}, {"models", d.Models}, {"model_grants", d.ModelGrants}, {"price_overrides", d.PriceOverrides},
		{"platform_limits", d.PlatformLimits}, {"tenants", d.Tenants}, {"organizations", d.Organizations}, {"platform_issuers", d.PlatformIssuers},
		{"settings", d.Settings}, {"model_restriction", d.ModelRestriction}, {"roles", d.Roles}, {"service_accounts", d.ServiceAccounts},
		{"limits", d.Limits}, {"price_lists", d.PriceLists}, {"token_issuers", d.TokenIssuers}, {"subject_mappings", d.SubjectMappings},
		{"event_destinations", d.EventDestinations},
	} {
		// A member that holds nothing is not set: the key may belong to no section of the kind (organizations).
		if v := reflect.ValueOf(m.v); (v.Kind() == reflect.Slice && v.Len() == 0) || (v.Kind() == reflect.Pointer && v.IsNil()) {
			continue
		}
		if err := out.Set(m.key, m.v); err != nil {
			panic(err)
		}
	}
	return out
}

// Validate is Validate of the document of the typed members.
func (d *tdoc) Validate(target declare.Target) error { return d.doc().Validate(target) }

// YAML is YAML of the document of the typed members.
func (d *tdoc) YAML() ([]byte, error) { return d.doc().YAML() }

// typed reads the members of a document.
func typed(d *declare.Document) (*tdoc, error) {
	out := &tdoc{Pandokos: d.Pandokos, Kind: d.Kind, LeftOut: d.LeftOut}
	for _, m := range []struct {
		key string
		dst any
	}{
		{"providers", &out.Providers}, {"models", &out.Models}, {"model_grants", &out.ModelGrants}, {"price_overrides", &out.PriceOverrides},
		{"platform_limits", &out.PlatformLimits}, {"tenants", &out.Tenants}, {"organizations", &out.Organizations}, {"platform_issuers", &out.PlatformIssuers},
		{"settings", &out.Settings}, {"model_restriction", &out.ModelRestriction}, {"roles", &out.Roles}, {"service_accounts", &out.ServiceAccounts},
		{"limits", &out.Limits}, {"price_lists", &out.PriceLists}, {"token_issuers", &out.TokenIssuers}, {"subject_mappings", &out.SubjectMappings},
		{"event_destinations", &out.EventDestinations},
	} {
		var err error
		switch dst := m.dst.(type) {
		case *[]gwdeclare.Provider:
			*dst, err = declare.Get[[]gwdeclare.Provider](d, m.key)
		case *[]gwdeclare.Model:
			*dst, err = declare.Get[[]gwdeclare.Model](d, m.key)
		case *[]gwdeclare.ModelGrant:
			*dst, err = declare.Get[[]gwdeclare.ModelGrant](d, m.key)
		case *[]gwdeclare.PriceVersion:
			*dst, err = declare.Get[[]gwdeclare.PriceVersion](d, m.key)
		case *[]gwdeclare.Limit:
			*dst, err = declare.Get[[]gwdeclare.Limit](d, m.key)
		case *[]declare.OrganizationTenant:
			*dst, err = declare.Get[[]declare.OrganizationTenant](d, m.key)
		case *[]declare.PlatformOrganization:
			*dst, err = declare.Get[[]declare.PlatformOrganization](d, m.key)
		case *[]declare.PlatformIssuer:
			*dst, err = declare.Get[[]declare.PlatformIssuer](d, m.key)
		case **gwdeclare.Settings:
			*dst, err = declare.Get[*gwdeclare.Settings](d, m.key)
		case **gwdeclare.Restriction:
			*dst, err = declare.Get[*gwdeclare.Restriction](d, m.key)
		case *[]declare.Role:
			*dst, err = declare.Get[[]declare.Role](d, m.key)
		case *[]declare.ServiceAccount:
			*dst, err = declare.Get[[]declare.ServiceAccount](d, m.key)
		case *[]gwdeclare.PriceList:
			*dst, err = declare.Get[[]gwdeclare.PriceList](d, m.key)
		case *[]declare.TokenIssuer:
			*dst, err = declare.Get[[]declare.TokenIssuer](d, m.key)
		case *[]declare.SubjectMapping:
			*dst, err = declare.Get[[]declare.SubjectMapping](d, m.key)
		case *[]declare.EventDestination:
			*dst, err = declare.Get[[]declare.EventDestination](d, m.key)
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// asDoc is a document of either form.
func asDoc(d any) *declare.Document {
	switch d := d.(type) {
	case *declare.Document:
		return d
	case *tdoc:
		return d.doc()
	}
	panic("not a document")
}

// parseT is Parse with the members typed.
func parseT(data []byte) (*tdoc, error) {
	d, err := decl.Parse(data)
	if err != nil {
		return nil, err
	}
	return typed(d)
}

// exportT is Export with the members typed.
func exportT(ctx context.Context, c *adminapi.Client, target declare.Target) (*tdoc, error) {
	d, err := decl.Export(ctx, c, target)
	if err != nil {
		return nil, err
	}
	return typed(d)
}

// diffT is Diff of a typed document.
func diffT(ctx context.Context, c *adminapi.Client, target declare.Target, d *tdoc, opts ...declare.Options) (declare.Plan, error) {
	return decl.Diff(ctx, c, target, d.doc(), opts...)
}
