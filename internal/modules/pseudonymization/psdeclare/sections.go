package psdeclare

import "github.com/pandokos/pandokos/internal/kernel/declare"

// Document is the member pseudonymization of a tenant document. When a document has the member, it says every
// binding and every exemption of the tenant.
type Document struct {
	Policies              []Policy `yaml:"policies,omitempty"`
	ExemptServiceAccounts []string `yaml:"exempt_service_accounts,omitempty"`
}

// Policy is an entry of the policies: a policy and the names of the service accounts bound to it. A member left out
// takes its default. Kinds left out are all of them and an empty list is none, so it is always written.
type Policy struct {
	Name            string    `yaml:"name"`
	Description     string    `yaml:"description,omitempty"`
	Default         bool      `yaml:"default,omitempty"`
	Kinds           []string  `yaml:"kinds"`
	OrdinaryWords   string    `yaml:"ordinary_words,omitempty"`
	Labels          string    `yaml:"labels,omitempty"`
	Unreadable      string    `yaml:"unreadable,omitempty"`
	ExemptModels    []string  `yaml:"exempt_models,omitempty"`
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
func Sections() []declare.Section { return nil }
