package psdeclare

import (
	"fmt"
	"slices"

	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
)

// The place of the member in a tenant document and of its step in a plan: after the kernel's service accounts,
// which the bindings name.
const (
	orderPseudonymization = 120
	stepPseudonymization  = 120
)

const memberKey = "pseudonymization"

// Document is the member pseudonymization of a tenant document. When a document has the member, it says every
// binding and every exemption of the tenant.
type Document struct {
	Policies              []Policy `yaml:"policies,omitempty"`
	ExemptServiceAccounts []string `yaml:"exempt_service_accounts,omitempty"`
	// Export left out leaves the export of the tenant as it is.
	Export *Export `yaml:"export,omitempty"`
}

// Export is the export of the text of protected calls over OTLP, without its headers, which are secrets and are
// written only by the operation on the settings.
type Export struct {
	Enabled  bool   `yaml:"enabled"`
	Endpoint string `yaml:"endpoint,omitempty"`
}

// Policy is an entry of the policies: a policy and the names of the service accounts bound to it. A member left out
// takes its default. Kinds left out are all of them and an empty list is none, so it is always written.
type Policy struct {
	Name          string   `yaml:"name"`
	Description   string   `yaml:"description,omitempty"`
	Default       bool     `yaml:"default,omitempty"`
	Kinds         []string `yaml:"kinds"`
	OrdinaryWords string   `yaml:"ordinary_words,omitempty"`
	Labels        string   `yaml:"labels,omitempty"`
	Unreadable    string   `yaml:"unreadable,omitempty"`
	ExemptModels  []string `yaml:"exempt_models,omitempty"`
	Analyse       string   `yaml:"analyse,omitempty"`
	// ScopeRequired left out is true: a scope is turned off only by saying so.
	ScopeRequired   *bool     `yaml:"scope_required,omitempty"`
	Patterns        []Pattern `yaml:"patterns,omitempty"`
	Terms           []Terms   `yaml:"terms,omitempty"`
	Allow           []string  `yaml:"allow,omitempty"`
	ServiceAccounts []string  `yaml:"service_accounts,omitempty"`
}

// Pattern is a custom pattern.
type Pattern struct {
	Label      string `yaml:"label"`
	Expression string `yaml:"expression"`
}

// Terms is a list of terms and its label.
type Terms struct {
	Label  string   `yaml:"label"`
	Values []string `yaml:"values"`
}

// Sections are the members of a document that pseudonymization owns.
func Sections() []declare.Section {
	return []declare.Section{{Key: memberKey, Kind: declare.KindTenant, Order: orderPseudonymization,
		New: func() any { return new(*Document) }, Validate: validate, Read: read, Export: export,
		Steps: []declare.Step{{Order: stepPseudonymization, Plan: plan}}}}
}

// policy is the entry as the rules see it, normalized: defaults filled and values trimmed.
func (w Policy) policy() policy.Policy {
	p := policy.Policy{Name: w.Name, Description: w.Description, Default: w.Default, OrdinaryWords: w.OrdinaryWords,
		Unreadable: w.Unreadable, ExemptModels: w.ExemptModels, Analyse: w.Analyse, ScopeRequired: w.ScopeRequired == nil || *w.ScopeRequired,
		Content: policy.Content{Allow: w.Allow}}
	p.SetWritten(w.Kinds, w.Labels)
	for _, x := range w.Patterns {
		p.Content.Patterns = append(p.Content.Patterns, policy.Pattern{Label: x.Label, Expression: x.Expression})
	}
	for _, x := range w.Terms {
		p.Content.Terms = append(p.Content.Terms, policy.Terms{Label: x.Label, Values: x.Values})
	}
	return policy.Normalize(p)
}

// validate applies the rules of a policy and those of the document: a name once, one default, an account in one
// place only. An error names a member and never holds a term, an allow value or an expression.
func validate(_ *declare.Document, v any) error {
	d := v.(*Document)
	if d == nil {
		return nil
	}
	once, placed, defaults := declare.Once(), map[string]bool{}, 0
	place := func(at string, accounts []string) error {
		for _, a := range accounts {
			if a == "" {
				return declare.Invalidf("%s: an account has no name", at)
			}
			if placed[a] {
				return declare.Invalidf("%s: the service account %q is bound or exempt twice", at, a)
			}
			placed[a] = true
		}
		return nil
	}
	for i, w := range d.Policies {
		at := fmt.Sprintf("%s.policies[%d]", memberKey, i)
		if w.Name == "" {
			return declare.Invalidf("%s: a policy has no name", at)
		}
		p := w.policy()
		if faults := policy.Validate(p); len(faults) > 0 {
			return declare.Invalidf("%s: %s %s", at, faults[0].Field, faults[0].Message)
		}
		if err := once(memberKey+" policy", w.Name); err != nil {
			return err
		}
		if p.Default {
			defaults++
		}
		if err := place(at+".service_accounts", w.ServiceAccounts); err != nil {
			return err
		}
	}
	if defaults > 1 {
		return declare.Invalidf("%s.policies: more than one policy is the default", memberKey)
	}
	return place(memberKey+".exempt_service_accounts", slices.Clone(d.ExemptServiceAccounts))
}
