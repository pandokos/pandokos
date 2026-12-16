package gwdeclare

import (
	"fmt"

	"go.yaml.in/yaml/v3"

	"github.com/pandokos/pandokos/internal/kernel/declare"
)

// Provider is a provider with its endpoints by name. Natural key: name.
type Provider struct {
	Name              string     `yaml:"name"`
	APIFamily         string     `yaml:"api_family"`
	DisplayName       string     `yaml:"display_name,omitempty"`
	Description       string     `yaml:"description,omitempty"`
	DatasetProvider   string     `yaml:"dataset_provider,omitempty"`
	StreamUsageOption string     `yaml:"stream_usage_option,omitempty"`
	Endpoints         []Endpoint `yaml:"endpoints,omitempty"`
}

// Endpoint is an endpoint of a provider. Natural key: name within the provider.
type Endpoint struct {
	Name        string `yaml:"name"`
	BaseURL     string `yaml:"base_url"`
	Region      string `yaml:"region,omitempty"`
	Private     bool   `yaml:"private,omitempty"`
	IsDefault   bool   `yaml:"is_default,omitempty"`
	Description string `yaml:"description,omitempty"`
}

// Model is a model of the catalogue. Natural key: provider and name.
type Model struct {
	Provider            string   `yaml:"provider"`
	Name                string   `yaml:"name"`
	UpstreamID          string   `yaml:"upstream_id,omitempty"`
	DisplayName         string   `yaml:"display_name,omitempty"`
	Description         string   `yaml:"description,omitempty"`
	Status              string   `yaml:"status,omitempty"`
	Availability        string   `yaml:"availability,omitempty"`
	Capabilities        []string `yaml:"capabilities,omitempty"`
	ContextWindow       int      `yaml:"context_window,omitempty"`
	MaxOutputTokens     int      `yaml:"max_output_tokens,omitempty"`
	DefaultOutputTokens int      `yaml:"default_output_tokens,omitempty"`
}

// ModelGrant is the grants of a model: to organizations in the platform document, to tenants in an organization's.
// Natural key of a grant: provider, model and the name of the organization or of the tenant. Tenant is the member
// of v0.4, which a document refuses.
type ModelGrant struct {
	Provider      string   `yaml:"provider"`
	Model         string   `yaml:"model"`
	Organizations []string `yaml:"organizations,omitempty"`
	Tenants       []string `yaml:"tenants,omitempty"`
	Tenant        string   `yaml:"tenant,omitempty"`
}

// OrganizationTimeZone is the time zone in which the days and months of the ceilings of an organization start.
// Natural key: organization.
type OrganizationTimeZone struct {
	Organization string `yaml:"organization"`
	TimeZone     string `yaml:"time_zone"`
}

// PriceVersion is a price version of a model (an override) or of a tenant's price list. Natural
// key: provider, model and valid_from; versions are only added.
type PriceVersion struct {
	Provider  string `yaml:"provider,omitempty"` // platform price overrides; in a price list the list's own
	Model     string `yaml:"model"`
	ValidFrom string `yaml:"valid_from"` // RFC 3339
	Note      string `yaml:"note,omitempty"`
	Currency  string `yaml:"currency,omitempty"`
	Rates     []Rate `yaml:"rates"`
}

// Rate is a price per million units of a category above a threshold of input tokens; the rate is a
// decimal string and is never converted.
type Rate struct {
	Category  string `yaml:"category"`
	Threshold int    `yaml:"threshold"`
	Rate      string `yaml:"rate"`
}

// Limit is a limit rule: of a tenant, a ceiling of the platform on an organization or a ceiling of an organization
// on a tenant. Natural key: subject, provider, model, metric and currency. Subject is "tenant",
// "service_account: <name>" or "key: <key ID>" in a tenant document, or the mapping form (Mapping, written as
// subject: {mapping: {scope, issuer, subject}}); a ceiling of the platform names an organization, a ceiling of an
// organization a tenant, each absent for the default of every one. Tenant of a platform ceiling is the member
// of v0.4, which a document refuses.
type Limit struct {
	Subject      string                  `yaml:"subject,omitempty"`
	Mapping      *declare.MappingSubject `yaml:"-"` // the subject of the mapping form; then Subject is empty
	Organization string                  `yaml:"organization,omitempty"`
	Tenant       string                  `yaml:"tenant,omitempty"`
	Provider     string                  `yaml:"provider,omitempty"`
	Model        string                  `yaml:"model,omitempty"`
	Metric       string                  `yaml:"metric"`
	Limit        int                     `yaml:"limit,omitempty"`
	Amount       string                  `yaml:"amount,omitempty"`
	Currency     string                  `yaml:"currency,omitempty"`
	Enforce      bool                    `yaml:"enforce"`
	Thresholds   []int                   `yaml:"thresholds,omitempty"`
}

// Settings are the settings of a tenant.
type Settings struct {
	TimeZone       string `yaml:"time_zone,omitempty"`
	ActiveCurrency string `yaml:"active_currency,omitempty"`
	// MetadataKeys is the caller metadata keys the tenant accepts. Absent leaves the policy alone;
	// an explicit empty list is the empty policy (no key accepted), which is not the same as no policy.
	MetadataKeys *[]string `yaml:"metadata_keys,omitempty"`
}

// Restriction is the model restriction of a tenant, by model reference.
type Restriction struct {
	Models []string `yaml:"models"`
}

// PriceList is the price list of a tenant in one currency. Natural key: currency.
type PriceList struct {
	Currency string         `yaml:"currency"`
	Versions []PriceVersion `yaml:"versions"`
}

var limitMembers = map[string]bool{"subject": true, "organization": true, "tenant": true, "provider": true, "model": true, "metric": true,
	"limit": true, "amount": true, "currency": true, "enforce": true, "thresholds": true}

// UnmarshalYAML decodes a limit whose subject is a string or the mapping form. The members are
// checked here because a node decoded by hand is not strict.
func (l *Limit) UnmarshalYAML(n *yaml.Node) error {
	type plain Limit
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: a limit is a mapping", n.Line)
	}
	rest := *n
	rest.Content = nil
	var mapping *yaml.Node
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if !limitMembers[k.Value] {
			return fmt.Errorf("line %d: field %s not found in type declare.Limit", k.Line, k.Value)
		}
		if k.Value == "subject" && v.Kind == yaml.MappingNode {
			mapping = v
			continue
		}
		rest.Content = append(rest.Content, k, v)
	}
	var p plain
	if err := rest.Decode(&p); err != nil {
		return err
	}
	if mapping != nil {
		if len(mapping.Content) != 2 || mapping.Content[0].Value != "mapping" || mapping.Content[1].Kind != yaml.MappingNode {
			return fmt.Errorf("line %d: the subject of a limit is a string or mapping: {scope, issuer, subject}", mapping.Line)
		}
		inner := mapping.Content[1]
		for i := 0; i+1 < len(inner.Content); i += 2 {
			if k := inner.Content[i].Value; k != "scope" && k != "issuer" && k != "subject" {
				return fmt.Errorf("line %d: field %s not found in type declare.MappingSubject", inner.Content[i].Line, k)
			}
		}
		var m declare.MappingSubject
		if err := inner.Decode(&m); err != nil {
			return err
		}
		p.Mapping = &m
	}
	*l = Limit(p)
	return nil
}

// MarshalYAML writes a limit with its members in order, the mapping form as subject: {mapping: …}.
func (l Limit) MarshalYAML() (any, error) {
	type out struct {
		Subject      any    `yaml:"subject,omitempty"`
		Organization string `yaml:"organization,omitempty"`
		Tenant       string `yaml:"tenant,omitempty"`
		Provider     string `yaml:"provider,omitempty"`
		Model        string `yaml:"model,omitempty"`
		Metric       string `yaml:"metric"`
		Limit        int    `yaml:"limit,omitempty"`
		Amount       string `yaml:"amount,omitempty"`
		Currency     string `yaml:"currency,omitempty"`
		Enforce      bool   `yaml:"enforce"`
		Thresholds   []int  `yaml:"thresholds,omitempty"`
	}
	o := out{Organization: l.Organization, Tenant: l.Tenant, Provider: l.Provider, Model: l.Model, Metric: l.Metric, Limit: l.Limit, Amount: l.Amount,
		Currency: l.Currency, Enforce: l.Enforce, Thresholds: l.Thresholds}
	switch {
	case l.Mapping != nil:
		o.Subject = map[string]any{"mapping": l.Mapping}
	case l.Subject != "":
		o.Subject = l.Subject
	}
	return o, nil
}
