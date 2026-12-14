package declare

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

// State is what the sections read from the API: a store by key, so that a section of a module reads what
// the kernel's section read (the service accounts a rule names). Doc is the document a plan is made for; it
// is nil in an export.
type State struct {
	Doc    *Document
	target string // the tenant ID of a tenant document
	org    string // the organization of an organization document
	vals   map[string]any
}

// Tenant is the ID of the tenant a tenant document is read for or planned against.
func (s *State) Tenant() string { return s.target }

// Organization is the ID or name of the organization an organization document is read for or planned against.
func (s *State) Organization() string { return s.org }

// Put stores what a section read, under a key of its own.
func (s *State) Put(key string, v any) {
	if s.vals == nil {
		s.vals = map[string]any{}
	}
	s.vals[key] = v
}

// StateGet returns what was stored under key as a T, the zero value when nothing was.
func StateGet[T any](s *State, key string) T {
	v, _ := s.vals[key].(T)
	return v
}

// The keys of what the kernel's sections read.
const (
	keyTenants               = "tenants"
	keyOrganizations         = "organizations"
	keyOrganizationTenants   = "organization_tenants"
	keyPlatformIssuers       = "platform_issuers"
	keyPlatformIssuerTenants = "platform_issuer_tenants"
	keyRoles                 = "roles"
	keyServiceAccounts       = "service_accounts"
	keyTokenIssuers          = "token_issuers"
	keyTenantPlatformIssuers = "tenant_platform_issuers"
	keyMappings              = "subject_mappings"
	keyDestinations          = "event_destinations"
)

// Tenants are the tenants of the installation (a platform document's state).
func (s *State) Tenants() []adminapi.Tenant { return StateGet[[]adminapi.Tenant](s, keyTenants) }

// ServiceAccounts are the service accounts of the tenant.
func (s *State) ServiceAccounts() []adminapi.ServiceAccount {
	return StateGet[[]adminapi.ServiceAccount](s, keyServiceAccounts)
}

// SubjectMappings are the subject mappings of the tenant.
func (s *State) SubjectMappings() []adminapi.SubjectMapping {
	return StateGet[[]adminapi.SubjectMapping](s, keyMappings)
}

// Drain reads every page of a list.
func Drain[T any](fetch func(cursor string) ([]T, string, error)) ([]T, error) {
	var all []T
	cursor := ""
	for {
		items, next, err := fetch(cursor)
		if err != nil {
			return nil, err
		}
		all = append(all, items...)
		if next == "" || len(items) == 0 {
			return all, nil
		}
		cursor = next
	}
}

// Soft turns the 404 of a setting that has no value yet into the zero value.
func Soft[T any](v *T, err error) (*T, error) {
	var pe *adminapi.ProblemError
	if errors.As(err, &pe) && pe.Problem.Status == http.StatusNotFound {
		return nil, nil
	}
	return v, err
}

// Sorted is a sorted copy.
func Sorted(in []string) []string {
	out := slices.Clone(in)
	slices.Sort(out)
	return out
}

// SameSet compares two lists as sets of values.
func SameSet(a, b []string) bool { return slices.Equal(Sorted(a), Sorted(b)) }

// SameInts compares two lists of numbers as sets of values.
func SameInts(a, b []int) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

// Instant is a time as the document writes it.
func Instant(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// ParseInstant is the time of a value the document validation accepted.
func ParseInstant(v string) time.Time {
	t, _ := time.Parse(time.RFC3339, v)
	return t.UTC()
}

// NonNilStrings is the list, empty and not nil.
func NonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

// NonEmptyStrings is the list, nil when it is empty.
func NonEmptyStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	return in
}

// NonEmptyInts is a copy of the list, nil when it is empty.
func NonEmptyInts(in []int) []int {
	if len(in) == 0 {
		return nil
	}
	return slices.Clone(in)
}

// Join writes a list as the detail of a line: members separated by a comma and a space.
func Join(in []string) string {
	out := ""
	for i, s := range in {
		if i > 0 {
			out += ", "
		}
		out += s
	}
	return out
}

// SortedKeys are the keys of a map, sorted.
func SortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// Ptr is a pointer to a copy of the value.
func Ptr[T any](v T) *T { return &v }

// issuerName is the name of the registration a mapping belongs to: the answer names it, or it is
// found by ID among the issuers the tenant knows.
func (s *State) issuerName(m adminapi.SubjectMapping) (string, bool) {
	if m.Issuer.Name != "" {
		return m.Issuer.Name, true
	}
	switch m.Issuer.Scope {
	case adminapi.IssuerScopeTenant:
		for _, i := range StateGet[[]adminapi.TokenIssuer](s, keyTokenIssuers) {
			if i.ID == m.Issuer.ID {
				return i.Name, true
			}
		}
	case adminapi.IssuerScopePlatform:
		for _, i := range StateGet[[]adminapi.TenantPlatformIssuer](s, keyTenantPlatformIssuers) {
			if i.ID == m.Issuer.ID {
				return i.Name, true
			}
		}
	}
	return "", false
}

// ServiceAccountName is the name of the service account of a mapping.
func (s *State) ServiceAccountName(m adminapi.SubjectMapping) (string, bool) {
	if m.ServiceAccountName != "" {
		return m.ServiceAccountName, true
	}
	for _, a := range s.ServiceAccounts() {
		if a.ID == m.ServiceAccountID {
			return a.Name, true
		}
	}
	return "", false
}

// MappingKey is the portable name of a mapping: its issuer's scope and name, and its subject.
func (s *State) MappingKey(m adminapi.SubjectMapping) (MappingSubject, bool) {
	name, ok := s.issuerName(m)
	if !ok {
		return MappingSubject{}, false
	}
	return MappingSubject{Scope: string(m.Issuer.Scope), Issuer: name, Subject: m.Subject}, true
}

func nonNilClaims(in map[string]string) map[string]string {
	if in == nil {
		return map[string]string{}
	}
	return in
}

func sameClaims(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

// Export reads the configuration of target into a document, sorted by natural key. It makes no
// call that changes anything.
func (d *Declarer) Export(ctx context.Context, c *adminapi.Client, target Target) (*Document, error) {
	kind := target.kind()
	// A declarer that lacks a section of the kernel would write a document that looks whole and is not.
	for _, k := range KernelSections() {
		if _, ok := d.byKey[[2]string{k.Kind, k.Key}]; !ok {
			return nil, fmt.Errorf("declare: the declarer lacks the section %q of kind %q: the export would not be whole", k.Key, k.Kind)
		}
	}
	st := &State{target: target.Tenant, org: target.Organization}
	secs := d.of(kind)
	for _, s := range secs {
		if s.Read != nil {
			if err := s.Read(ctx, c, st); err != nil {
				return nil, err
			}
		}
	}
	doc := d.NewDocument(kind)
	for _, s := range secs {
		if s.Export == nil {
			continue
		}
		v, left := s.Export(st)
		doc.LeftOut = append(doc.LeftOut, left...)
		if err := doc.Set(s.Key, v); err != nil {
			return nil, fmt.Errorf("declare: %s: %w", s.Key, err)
		}
	}
	slices.Sort(doc.LeftOut)
	return doc, nil
}

func (t Target) kind() string {
	if t.Platform {
		return KindPlatform
	}
	if t.Organization != "" {
		return KindOrganization
	}
	return KindTenant
}
