// Package declare is declarative configuration through the administration API: Export reads the
// configuration of the platform, of an organization or of a tenant into a Document, Plan compares a Document with the
// current state by natural key, and Apply carries the plan out (ADR 0066). It reads and writes
// only through the generated client: no secret, key, credential, person or usage figure is in a
// document.
//
// A document is made of members, each declared by a Section: the kernel declares its own (KernelSections)
// and every module declares its own (sprint 14.3, section 5.7). New assembles them.
package declare

// Version is the value of the pandokos member of a document.
const Version = "v1"

// The kinds of document.
const (
	KindPlatform     = "platform"
	KindTenant       = "tenant"
	KindOrganization = "organization"
)

// Target is what a document describes: the platform, one tenant by ID, or one organization by ID or name
// (the one of the principal that applies or exports the document).
type Target struct {
	Platform     bool
	Tenant       string
	Organization string
}

// MappingSubject names a subject mapping of the tenant by the registration it belongs to and the
// subject of the token: the portable form of a rule on a subject mapping.
type MappingSubject struct {
	Scope   string `yaml:"scope"`  // IssuerScopeTenant or IssuerScopePlatform
	Issuer  string `yaml:"issuer"` // the issuer registration's name
	Subject string `yaml:"subject"`
}

// Text is the subject as a text: "mapping: SCOPE/ISSUER/SUBJECT" (the order of the rules of an export is
// the order of this text).
func (m MappingSubject) Text() string {
	return "mapping: " + m.Scope + "/" + m.Issuer + "/" + m.Subject
}

// The scopes of the issuer of a subject mapping.
const (
	IssuerScopeTenant   = "tenant"
	IssuerScopePlatform = "platform"
)

// OrganizationTenant is a tenant of the organization as an organization document sets it. Natural key: name.
type OrganizationTenant struct {
	Name              string `yaml:"name"`
	ExternalReference string `yaml:"external_reference,omitempty"`
}

// PlatformOrganization is an organization of the installation as a platform document sets it. Natural key:
// name. An absent member leaves the stored value alone.
type PlatformOrganization struct {
	Name            string `yaml:"name"`
	DisplayName     string `yaml:"display_name,omitempty"`
	MaxTenants      int    `yaml:"max_tenants,omitempty"`
	BillingCurrency string `yaml:"billing_currency,omitempty"`
}

// For the members that are pointers (jwks_uri, required_claims, enabled, event_types), absent means "leave
// the stored value alone" on an update and the safe default on a create (disabled, empty), and an explicit empty
// value (required_claims: {}, event_types: []) clears. An export always writes them.

// PlatformIssuer is a platform-level token issuer with the tenants it lists. Natural key: name.
type PlatformIssuer struct {
	Name           string             `yaml:"name"`
	Description    string             `yaml:"description,omitempty"`
	Issuer         string             `yaml:"issuer"`
	Audience       string             `yaml:"audience"`
	JWKSURI        *string            `yaml:"jwks_uri,omitempty"`
	Algorithms     []string           `yaml:"algorithms,omitempty"`
	SubjectClaim   string             `yaml:"subject_claim,omitempty"`
	TenantClaim    string             `yaml:"tenant_claim"`
	RequiredClaims *map[string]string `yaml:"required_claims,omitempty"`
	Enabled        *bool              `yaml:"enabled,omitempty"`
	Tenants        []IssuerTenant     `yaml:"tenants,omitempty"`
	// RequireCertificateBinding and ClientCertificateAuthorities are the two members of sprint 8.4: omitted is
	// not managed, an empty bundle empties it; the plan compares the canonical forms.
	RequireCertificateBinding    *bool   `yaml:"require_certificate_binding,omitempty"`
	ClientCertificateAuthorities *string `yaml:"client_certificate_authorities,omitempty"`
}

// IssuerTenant lists a tenant, by name, on a platform-level issuer. Natural key: tenant.
// ClaimValue is absent when it is the tenant's ID (so that a document is portable).
type IssuerTenant struct {
	Tenant     string `yaml:"tenant"`
	ClaimValue string `yaml:"claim_value,omitempty"`
}

// TokenIssuer is a token issuer of a tenant. Natural key: name.
type TokenIssuer struct {
	Name           string             `yaml:"name"`
	Description    string             `yaml:"description,omitempty"`
	Issuer         string             `yaml:"issuer"`
	Audience       string             `yaml:"audience"`
	JWKSURI        *string            `yaml:"jwks_uri,omitempty"`
	Algorithms     []string           `yaml:"algorithms,omitempty"`
	SubjectClaim   string             `yaml:"subject_claim,omitempty"`
	RequiredClaims *map[string]string `yaml:"required_claims,omitempty"`
	Enabled        *bool              `yaml:"enabled,omitempty"`
	// See PlatformIssuer.
	RequireCertificateBinding    *bool   `yaml:"require_certificate_binding,omitempty"`
	ClientCertificateAuthorities *string `yaml:"client_certificate_authorities,omitempty"`
}

// SubjectMapping maps the subject of a token of an issuer to a service account of the tenant.
// Natural key: the issuer (scope and name) and the subject.
type SubjectMapping struct {
	Issuer         MappingIssuer `yaml:"issuer"`
	Subject        string        `yaml:"subject"`
	ServiceAccount string        `yaml:"service_account"` // a name
	Description    string        `yaml:"description,omitempty"`
}

// MappingIssuer is the registration a subject mapping belongs to.
type MappingIssuer struct {
	Scope string `yaml:"scope"` // IssuerScopeTenant or IssuerScopePlatform
	Name  string `yaml:"name"`
}

// EventDestination is an event destination of a tenant, without its signing secret, cursor or
// delivery state. Natural key: name.
type EventDestination struct {
	Name        string    `yaml:"name"`
	Description string    `yaml:"description,omitempty"`
	URL         string    `yaml:"url"`
	EventTypes  *[]string `yaml:"event_types,omitempty"`
	Enabled     *bool     `yaml:"enabled,omitempty"`
}

// Options are what the caller gives Diff and Apply beyond the document.
type Options struct {
	// SecretSink receives the signing secret of an event destination that apply creates, under the
	// name "event-destination-<destination>", once; the secret is in no document, plan line or
	// error. With no sink an absent destination is not created: it is skipped, and the plan line
	// says so.
	SecretSink func(name string, secret []byte) error
}

// Role is a custom role of a tenant. Natural key: name.
type Role struct {
	Name        string   `yaml:"name"`
	Description string   `yaml:"description,omitempty"`
	Permissions []string `yaml:"permissions"`
}

// ServiceAccount is a service account of a tenant with its roles. Natural key: name.
type ServiceAccount struct {
	Name        string   `yaml:"name"`
	Description string   `yaml:"description,omitempty"`
	ValidFrom   string   `yaml:"valid_from,omitempty"`
	ValidUntil  string   `yaml:"valid_until,omitempty"`
	Roles       []string `yaml:"roles,omitempty"`
}

// Change is one line of a plan.
type Change struct {
	Action   string // create, update, conflict, skipped, not in document
	Resource string // the resource type and its natural key, as the output line writes it
	Detail   string

	run   Call // the call that carries a create or an update out; nil for the other actions
	alone bool // a skipped line that counts as left alone (a destination that needs --secrets-out)
}

// Line is the line the command prints for the change.
func (c Change) Line() string {
	if c.Detail == "" {
		return c.Action + " " + c.Resource
	}
	return c.Action + " " + c.Resource + ": " + c.Detail
}

// Plan is what Apply would do to bring the state in line with a document.
type Plan struct {
	Target  Target
	Changes []Change
	refs    map[string]map[string]string
	opts    Options
}

// Result is what Apply did, or with a dry run what it would do.
type Result struct {
	Changes, Conflicts, LeftAlone int
	Lines                         []string
}
