package declare

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

// The order of the members of a document and of the steps of a plan that the kernel's sections have: those
// of v0.4, in steps of ten. A step of a module takes the number where it belongs.
const (
	// Platform document (the tenants of v0.4 were at 60, now in the organization document).
	orderOrganizations   = 65
	orderPlatformIssuers = 70
	// Organization document.
	orderOrganizationTenants = 10
	// Tenant document.
	orderRoles           = 30
	orderServiceAccounts = 40
	orderTokenIssuers    = 70
	orderSubjectMappings = 80
	orderDestinations    = 90

	// Plan of a platform document: providers, endpoints, models, grants, price overrides and ceilings are the
	// gateway's (10 to 60).
	stepOrganizations   = 70
	stepPlatformIssuers = 80
	// Plan of an organization document.
	stepOrganizationTenants = 10
	// Plan of a tenant document: the first half of the settings is 10, the model restriction 40, the limits 70,
	// the price lists 80, the second half of the settings 90 (the gateway's).
	stepRoles           = 20
	stepServiceAccounts = 30
	stepTokenIssuers    = 50
	stepSubjectMappings = 60
	stepDestinations    = 100
)

// KernelSections are the members of a document that the kernel owns: the tenants of an organization, the organizations, the platform issuers, the
// roles, the service accounts, the token issuers, the subject mappings and the event destinations.
func KernelSections() []Section {
	return []Section{
		{Key: "tenants", Kind: KindOrganization, Order: orderOrganizationTenants, AnyKind: true, New: func() any { return new([]OrganizationTenant) },
			Validate: validateTenants, Read: readOrganizationTenants, Export: exportTenants, Steps: []Step{{Order: stepOrganizationTenants, Plan: planTenants}}},
		{Key: "organizations", Kind: KindPlatform, Order: orderOrganizations, New: func() any { return new([]PlatformOrganization) },
			Validate: validateOrganizations, Read: readOrganizations, Export: exportOrganizations, Steps: []Step{{Order: stepOrganizations, Plan: planOrganizations}}},
		{Key: "platform_issuers", Kind: KindPlatform, Order: orderPlatformIssuers, AnyKind: true, New: func() any { return new([]PlatformIssuer) },
			Validate: validatePlatformIssuers, Read: readPlatformIssuers, Export: exportPlatformIssuers, Steps: []Step{{Order: stepPlatformIssuers, Plan: planPlatformIssuers}}},
		{Key: "roles", Kind: KindTenant, Order: orderRoles, AnyKind: true, New: func() any { return new([]Role) },
			Validate: validateRoles, Read: readRoles, Export: exportRoles, Steps: []Step{{Order: stepRoles, Plan: planRoles}}},
		{Key: "service_accounts", Kind: KindTenant, Order: orderServiceAccounts, AnyKind: true, New: func() any { return new([]ServiceAccount) },
			Validate: validateServiceAccounts, Read: readServiceAccounts, Export: exportServiceAccounts, Steps: []Step{{Order: stepServiceAccounts, Plan: planServiceAccounts}}},
		{Key: "token_issuers", Kind: KindTenant, Order: orderTokenIssuers, AnyKind: true, New: func() any { return new([]TokenIssuer) },
			Validate: validateTokenIssuers, Read: readTokenIssuers, Export: exportTokenIssuers, Steps: []Step{{Order: stepTokenIssuers, Plan: planTokenIssuers}}},
		{Key: "subject_mappings", Kind: KindTenant, Order: orderSubjectMappings, AnyKind: true, New: func() any { return new([]SubjectMapping) },
			Validate: validateSubjectMappings, Read: readSubjectMappings, Export: exportSubjectMappings, Steps: []Step{{Order: stepSubjectMappings, Plan: planSubjectMappings}}},
		{Key: "event_destinations", Kind: KindTenant, Order: orderDestinations, AnyKind: true, New: func() any { return new([]EventDestination) },
			Validate: validateDestinations, Read: readDestinations, Export: exportDestinations, Steps: []Step{{Order: stepDestinations, Plan: planDestinations}}},
	}
}

// ---- tenants (organization document)

func validateTenants(_ *Document, v any) error {
	once := Once()
	for _, t := range v.([]OrganizationTenant) {
		if t.Name == "" {
			return Invalidf("a tenant of the document has no name")
		}
		if err := once("tenant", t.Name); err != nil {
			return err
		}
	}
	return nil
}

func readOrganizationTenants(ctx context.Context, c *adminapi.Client, st *State) error {
	ts, err := Drain(func(cur string) ([]adminapi.OrganizationTenant, string, error) {
		l, err := c.ListOrganizationTenants(ctx, adminapi.ListOrganizationTenantsInput{Organization: st.Organization(), Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.NextCursor, nil
	})
	if err != nil {
		return err
	}
	st.Put(keyOrganizationTenants, ts)
	return nil
}

func exportTenants(st *State) (any, []string) {
	var out []OrganizationTenant
	for _, t := range StateGet[[]adminapi.OrganizationTenant](st, keyOrganizationTenants) {
		if t.ExternalReference != "" && t.State != adminapi.TenantStateDeleted {
			out = append(out, OrganizationTenant{Name: t.Name, ExternalReference: t.ExternalReference})
		}
	}
	slices.SortFunc(out, func(a, b OrganizationTenant) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

// tenantsByName are the tenants of the platform that are not deleted, by name.
func tenantsByName(st *State) map[string]adminapi.Tenant {
	tenantByName := map[string]adminapi.Tenant{}
	for _, t := range st.Tenants() {
		if t.State != adminapi.TenantStateDeleted {
			tenantByName[t.Name] = t
		}
	}
	return tenantByName
}

// planTenants plans the external reference of the existing tenants of the organization: apply never creates a
// tenant, and a name that is not one of the organization's is as unknown as one of another organization.
func planTenants(p *Planner, st *State, v any) error {
	tenantByName := map[string]adminapi.OrganizationTenant{}
	for _, t := range StateGet[[]adminapi.OrganizationTenant](st, keyOrganizationTenants) {
		if t.State != adminapi.TenantStateDeleted {
			tenantByName[t.Name] = t
		}
	}
	docTenants := slices.Clone(v.([]OrganizationTenant))
	slices.SortFunc(docTenants, func(a, b OrganizationTenant) int { return cmp.Compare(a.Name, b.Name) })
	for _, d := range docTenants {
		res := "tenant " + d.Name
		cur, ok := tenantByName[d.Name]
		switch {
		case !ok:
			p.Conflict(res, "the tenant is unknown to the organization; apply never creates a tenant")
		case d.ExternalReference != "" && d.ExternalReference != cur.ExternalReference:
			org, id, ref := st.Organization(), cur.ID, d.ExternalReference
			p.Update(res, "external_reference", func(ctx context.Context, c *adminapi.Client) error {
				_, err := c.UpdateOrganizationTenant(ctx, adminapi.UpdateOrganizationTenantInput{Organization: org, Tenant: id,
					Body: adminapi.OrganizationTenantUpdate{ExternalReference: adminapi.Some(ref)}})
				return err
			})
		}
	}
	return nil
}

// ---- organizations (platform document)

func validateOrganizations(_ *Document, v any) error {
	once := Once()
	for _, o := range v.([]PlatformOrganization) {
		if o.Name == "" {
			return Invalidf("an organization of the document has no name")
		}
		if o.MaxTenants < 0 {
			return Invalidf("the maximum of tenants of organization %s is negative", o.Name)
		}
		if err := once("organization", o.Name); err != nil {
			return err
		}
	}
	return nil
}

// readOrganizations reads the organizations and the tenants of the platform: the platform members that name a
// tenant (issuers, ceilings, grants) read their names from the state.
func readOrganizations(ctx context.Context, c *adminapi.Client, st *State) error {
	os, err := Drain(func(cur string) ([]adminapi.Organization, string, error) {
		l, err := c.ListOrganizations(ctx, adminapi.ListOrganizationsInput{Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.NextCursor, nil
	})
	if err != nil {
		return err
	}
	st.Put(keyOrganizations, os)
	ts, err := Drain(func(cur string) ([]adminapi.Tenant, string, error) {
		l, err := c.ListTenants(ctx, adminapi.ListTenantsInput{Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.NextCursor, nil
	})
	if err != nil {
		return err
	}
	st.Put(keyTenants, ts)
	return nil
}

func exportOrganizations(st *State) (any, []string) {
	var out []PlatformOrganization
	for _, o := range StateGet[[]adminapi.Organization](st, keyOrganizations) {
		if o.State != adminapi.OrganizationStateDeleted {
			out = append(out, PlatformOrganization{Name: o.Name, DisplayName: o.DisplayName, MaxTenants: o.MaxTenants, BillingCurrency: o.BillingCurrency})
		}
	}
	slices.SortFunc(out, func(a, b PlatformOrganization) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

// planOrganizations plans the display name, the maximum of tenants and the billing currency of existing
// organizations: apply never creates an organization (its first administrator key is a secret).
func planOrganizations(p *Planner, st *State, v any) error {
	have := map[string]adminapi.Organization{}
	for _, o := range StateGet[[]adminapi.Organization](st, keyOrganizations) {
		if o.State != adminapi.OrganizationStateDeleted {
			have[o.Name] = o
		}
	}
	docOrgs := slices.Clone(v.([]PlatformOrganization))
	slices.SortFunc(docOrgs, func(a, b PlatformOrganization) int { return cmp.Compare(a.Name, b.Name) })
	for _, d := range docOrgs {
		res := "organization " + d.Name
		cur, ok := have[d.Name]
		if !ok {
			p.Conflict(res, "the organization does not exist; apply never creates an organization")
			continue
		}
		var body adminapi.OrganizationUpdate
		var changed []string
		if d.DisplayName != "" && d.DisplayName != cur.DisplayName {
			body.DisplayName = adminapi.Some(d.DisplayName)
			changed = append(changed, "display_name")
		}
		if d.MaxTenants != 0 && d.MaxTenants != cur.MaxTenants {
			body.MaxTenants = adminapi.Some(d.MaxTenants)
			changed = append(changed, "max_tenants")
		}
		if d.BillingCurrency != "" && d.BillingCurrency != cur.BillingCurrency {
			body.BillingCurrency = adminapi.Some(d.BillingCurrency)
			changed = append(changed, "billing_currency")
		}
		if len(changed) == 0 {
			continue
		}
		id := cur.ID
		p.Update(res, strings.Join(changed, ", "), func(ctx context.Context, c *adminapi.Client) error {
			_, err := c.UpdateOrganization(ctx, adminapi.UpdateOrganizationInput{Organization: id, Body: body})
			return err
		})
	}
	return nil
}

// ---- platform issuers

func validatePlatformIssuers(_ *Document, v any) error {
	once := Once()
	for _, i := range v.([]PlatformIssuer) {
		if i.Name == "" || i.Issuer == "" || i.Audience == "" {
			return Invalidf("a platform issuer needs name, issuer and audience")
		}
		if err := once("platform issuer", i.Name); err != nil {
			return err
		}
		if err := checkBinding("platform issuer", i.Name, i.RequireCertificateBinding, i.ClientCertificateAuthorities); err != nil {
			return err
		}
		for _, t := range i.Tenants {
			if t.Tenant == "" {
				return Invalidf("a tenant of platform issuer %s has no name", i.Name)
			}
			if err := once("tenant of platform issuer "+i.Name, t.Tenant); err != nil {
				return err
			}
		}
	}
	return nil
}

func readPlatformIssuers(ctx context.Context, c *adminapi.Client, st *State) error {
	issuers, err := Drain(func(cur string) ([]adminapi.PlatformIssuer, string, error) {
		l, err := c.ListPlatformIssuers(ctx, adminapi.ListPlatformIssuersInput{Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.NextCursor, nil
	})
	if err != nil {
		return err
	}
	listed := map[string][]adminapi.PlatformIssuerTenant{}
	for _, i := range issuers {
		id := i.ID
		ts, err := Drain(func(cur string) ([]adminapi.PlatformIssuerTenant, string, error) {
			l, err := c.ListPlatformIssuerTenants(ctx, adminapi.ListPlatformIssuerTenantsInput{Issuer: id, Cursor: cur})
			if err != nil {
				return nil, "", err
			}
			return l.Items, l.NextCursor, nil
		})
		if err != nil {
			return err
		}
		listed[id] = ts
	}
	st.Put(keyPlatformIssuers, issuers)
	st.Put(keyPlatformIssuerTenants, listed)
	return nil
}

func exportPlatformIssuers(st *State) (any, []string) {
	var out []PlatformIssuer
	listed := StateGet[map[string][]adminapi.PlatformIssuerTenant](st, keyPlatformIssuerTenants)
	for _, i := range StateGet[[]adminapi.PlatformIssuer](st, keyPlatformIssuers) {
		pi := PlatformIssuer{Name: i.Name, Description: i.Description, Issuer: i.Issuer, Audience: i.Audience, JWKSURI: Ptr(i.JwksUri), Algorithms: NonEmptyStrings(Sorted(i.Algorithms)),
			SubjectClaim: i.SubjectClaim, TenantClaim: i.TenantClaim, RequiredClaims: Ptr(nonNilClaims(i.RequiredClaims)), Enabled: Ptr(i.Enabled),
			RequireCertificateBinding: bindingFlag(i.RequireCertificateBinding, i.ClientCertificateAuthorities), ClientCertificateAuthorities: bindingBundle(i.RequireCertificateBinding, i.ClientCertificateAuthorities)}
		for _, t := range listed[i.ID] {
			it := IssuerTenant{Tenant: t.TenantName}
			if t.ClaimValue != t.TenantID {
				it.ClaimValue = t.ClaimValue
			}
			pi.Tenants = append(pi.Tenants, it)
		}
		slices.SortFunc(pi.Tenants, func(a, b IssuerTenant) int { return cmp.Compare(a.Tenant, b.Tenant) })
		out = append(out, pi)
	}
	slices.SortFunc(out, func(a, b PlatformIssuer) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

// planPlatformIssuers plans the platform-level issuers and the tenants they list. Nothing is deleted:
// an issuer or a listed tenant that the document leaves out is reported.
func planPlatformIssuers(p *Planner, st *State, v any) error {
	tenantByName := tenantsByName(st)
	have := map[string]adminapi.PlatformIssuer{}
	for _, i := range StateGet[[]adminapi.PlatformIssuer](st, keyPlatformIssuers) {
		have[i.Name] = i
		p.Ref("platformIssuer")[i.Name] = i.ID
	}
	listedBy := StateGet[map[string][]adminapi.PlatformIssuerTenant](st, keyPlatformIssuerTenants)
	docIssuers := slices.Clone(v.([]PlatformIssuer))
	slices.SortFunc(docIssuers, func(a, b PlatformIssuer) int { return cmp.Compare(a.Name, b.Name) })
	inDoc := map[string]bool{}
	for _, d := range docIssuers {
		inDoc[d.Name] = true
		res := "platform_issuer " + d.Name
		cur, ok := have[d.Name]
		name := d.Name
		var listed map[string]adminapi.PlatformIssuerTenant
		if !ok {
			p.Create(res, func(ctx context.Context, c *adminapi.Client) error {
				made, err := c.CreatePlatformIssuer(ctx, adminapi.CreatePlatformIssuerInput{Body: adminapi.PlatformIssuerCreate{Name: d.Name, Description: d.Description, Issuer: d.Issuer,
					Audience: d.Audience, JwksUri: deref(d.JWKSURI), Algorithms: d.Algorithms, SubjectClaim: d.SubjectClaim, TenantClaim: d.TenantClaim, RequiredClaims: deref(d.RequiredClaims), Enabled: deref(d.Enabled),
					RequireCertificateBinding: deref(d.RequireCertificateBinding), ClientCertificateAuthorities: canonicalDeref(d.ClientCertificateAuthorities)}})
				if err != nil {
					return err
				}
				p.Ref("platformIssuer")[name] = made.ID
				return nil
			})
		} else {
			var body adminapi.PlatformIssuerUpdate
			var changed []string
			if d.Description != "" && d.Description != cur.Description {
				body.Description = adminapi.Some(d.Description)
				changed = append(changed, "description")
			}
			if d.Issuer != cur.Issuer {
				body.Issuer = adminapi.Some(d.Issuer)
				changed = append(changed, "issuer")
			}
			if d.Audience != cur.Audience {
				body.Audience = adminapi.Some(d.Audience)
				changed = append(changed, "audience")
			}
			if d.JWKSURI != nil && *d.JWKSURI != cur.JwksUri {
				body.JwksUri = adminapi.Some(*d.JWKSURI)
				changed = append(changed, "jwks_uri")
			}
			if len(d.Algorithms) > 0 && !SameSet(d.Algorithms, cur.Algorithms) {
				body.Algorithms = adminapi.Some(d.Algorithms)
				changed = append(changed, "algorithms")
			}
			if d.SubjectClaim != "" && d.SubjectClaim != cur.SubjectClaim {
				body.SubjectClaim = adminapi.Some(d.SubjectClaim)
				changed = append(changed, "subject_claim")
			}
			if d.TenantClaim != "" && d.TenantClaim != cur.TenantClaim {
				body.TenantClaim = adminapi.Some(d.TenantClaim)
				changed = append(changed, "tenant_claim")
			}
			if d.RequiredClaims != nil && !sameClaims(*d.RequiredClaims, cur.RequiredClaims) {
				body.RequiredClaims = adminapi.Some(nonNilClaims(*d.RequiredClaims))
				changed = append(changed, "required_claims")
			}
			if d.Enabled != nil && *d.Enabled != cur.Enabled {
				body.Enabled = adminapi.Some(*d.Enabled)
				changed = append(changed, "enabled")
			}
			if d.RequireCertificateBinding != nil && *d.RequireCertificateBinding != cur.RequireCertificateBinding {
				body.RequireCertificateBinding = adminapi.Some(*d.RequireCertificateBinding)
				changed = append(changed, "require_certificate_binding")
			}
			if d.ClientCertificateAuthorities != nil && canonicalBundle(*d.ClientCertificateAuthorities) != cur.ClientCertificateAuthorities {
				body.ClientCertificateAuthorities = adminapi.Some(canonicalBundle(*d.ClientCertificateAuthorities))
				changed = append(changed, "client_certificate_authorities")
			}
			if len(changed) > 0 {
				id := cur.ID
				p.Update(res, Join(changed), func(ctx context.Context, c *adminapi.Client) error {
					_, err := c.UpdatePlatformIssuer(ctx, adminapi.UpdatePlatformIssuerInput{Issuer: id, Body: body})
					return err
				})
			}
			listed = map[string]adminapi.PlatformIssuerTenant{}
			for _, t := range listedBy[cur.ID] {
				listed[t.TenantName] = t
			}
		}

		// The tenants it lists: by the tenant's name, the claim value defaulting to the tenant's ID.
		tenants := slices.Clone(d.Tenants)
		slices.SortFunc(tenants, func(a, b IssuerTenant) int { return cmp.Compare(a.Tenant, b.Tenant) })
		seen := map[string]bool{}
		for _, t := range tenants {
			seen[t.Tenant] = true
			tres := "platform_issuer_tenant " + d.Name + " " + t.Tenant
			tenant, exists := tenantByName[t.Tenant]
			if !exists {
				p.Conflict(tres, "the tenant does not exist")
				continue
			}
			want := cmp.Or(t.ClaimValue, tenant.ID)
			put := func(ctx context.Context, c *adminapi.Client) error {
				id := p.Ref("platformIssuer")[name]
				if id == "" {
					return errors.New("the issuer has no ID")
				}
				_, err := c.PutPlatformIssuerTenant(ctx, adminapi.PutPlatformIssuerTenantInput{Issuer: id, Tenant: tenant.ID, Body: adminapi.PlatformIssuerTenantPut{ClaimValue: t.ClaimValue}})
				return err
			}
			switch cur, listedAlready := listed[t.Tenant]; {
			case !listedAlready:
				p.Create(tres, put)
			case cur.ClaimValue != want:
				p.Update(tres, "claim_value", put)
			}
		}
		for _, n := range SortedKeys(listed) {
			if !seen[n] {
				p.NotInDocument("platform_issuer_tenant " + d.Name + " " + n)
			}
		}
	}
	for _, n := range SortedKeys(have) {
		if !inDoc[n] {
			p.NotInDocument("platform_issuer " + n)
		}
	}
	return nil
}

// ---- roles

func validateRoles(_ *Document, v any) error {
	once := Once()
	for _, r := range v.([]Role) {
		if r.Name == "" {
			return Invalidf("a role has no name")
		}
		if err := once("role", r.Name); err != nil {
			return err
		}
	}
	return nil
}

func readRoles(ctx context.Context, c *adminapi.Client, st *State) error {
	id := st.target
	rs, err := Drain(func(cur string) ([]adminapi.Role, string, error) {
		l, err := c.ListRoles(ctx, adminapi.ListRolesInput{Tenant: id, Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.NextCursor, nil
	})
	if err != nil {
		return err
	}
	st.Put(keyRoles, rs)
	return nil
}

func exportRoles(st *State) (any, []string) {
	var out []Role
	for _, r := range StateGet[[]adminapi.Role](st, keyRoles) {
		out = append(out, Role{Name: r.Name, Description: r.Description, Permissions: Sorted(r.Permissions)})
	}
	slices.SortFunc(out, func(a, b Role) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

// planRoles plans the custom roles.
func planRoles(p *Planner, st *State, v any) error {
	id := p.Target.Tenant
	haveRole := map[string]adminapi.Role{}
	for _, r := range StateGet[[]adminapi.Role](st, keyRoles) {
		haveRole[r.Name] = r
	}
	roles := slices.Clone(v.([]Role))
	slices.SortFunc(roles, func(a, b Role) int { return cmp.Compare(a.Name, b.Name) })
	seen := map[string]bool{}
	for _, r := range roles {
		seen[r.Name] = true
		res := "role " + r.Name
		cur, ok := haveRole[r.Name]
		if !ok {
			p.Create(res, func(ctx context.Context, c *adminapi.Client) error {
				_, err := c.CreateRole(ctx, adminapi.CreateRoleInput{Tenant: id, Body: adminapi.RoleCreate{Name: r.Name, Description: r.Description, Permissions: NonNilStrings(r.Permissions)}})
				return err
			})
			continue
		}
		var body adminapi.RoleUpdate
		var changed []string
		if r.Description != "" && r.Description != cur.Description {
			body.Description = adminapi.Some(r.Description)
			changed = append(changed, "description")
		}
		if !SameSet(r.Permissions, cur.Permissions) {
			body.Permissions = adminapi.Some(NonNilStrings(r.Permissions))
			changed = append(changed, "permissions")
		}
		if len(changed) > 0 {
			name := r.Name
			p.Update(res, Join(changed), func(ctx context.Context, c *adminapi.Client) error {
				_, err := c.UpdateRole(ctx, adminapi.UpdateRoleInput{Tenant: id, Role: name, Body: body})
				return err
			})
		}
	}
	for _, n := range SortedKeys(haveRole) {
		if !seen[n] {
			p.NotInDocument("role " + n)
		}
	}
	return nil
}

// ---- service accounts

func validateServiceAccounts(_ *Document, v any) error {
	once := Once()
	for _, a := range v.([]ServiceAccount) {
		if a.Name == "" {
			return Invalidf("a service account has no name")
		}
		if err := once("service account", a.Name); err != nil {
			return err
		}
		for _, v := range []string{a.ValidFrom, a.ValidUntil} {
			if v != "" {
				if _, err := time.Parse(time.RFC3339, v); err != nil {
					return Invalidf("service account %s: valid_from and valid_until must be RFC 3339 instants", a.Name)
				}
			}
		}
	}
	return nil
}

func readServiceAccounts(ctx context.Context, c *adminapi.Client, st *State) error {
	id := st.target
	as, err := Drain(func(cur string) ([]adminapi.ServiceAccount, string, error) {
		l, err := c.ListServiceAccounts(ctx, adminapi.ListServiceAccountsInput{Tenant: id, Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.NextCursor, nil
	})
	if err != nil {
		return err
	}
	st.Put(keyServiceAccounts, as)
	return nil
}

func exportServiceAccounts(st *State) (any, []string) {
	var out []ServiceAccount
	for _, a := range st.ServiceAccounts() {
		sa := ServiceAccount{Name: a.Name, Description: a.Description, Roles: NonEmptyStrings(Sorted(a.Roles))}
		if a.ValidFrom != nil {
			sa.ValidFrom = Instant(*a.ValidFrom)
		}
		if a.ValidUntil != nil {
			sa.ValidUntil = Instant(*a.ValidUntil)
		}
		out = append(out, sa)
	}
	slices.SortFunc(out, func(a, b ServiceAccount) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

// planServiceAccounts plans the service accounts with their roles.
func planServiceAccounts(p *Planner, st *State, v any) error {
	id := p.Target.Tenant
	haveSA := map[string]adminapi.ServiceAccount{}
	for _, a := range st.ServiceAccounts() {
		haveSA[a.Name] = a
		p.Ref("serviceAccount")[a.Name] = a.ID
	}
	sas := slices.Clone(v.([]ServiceAccount))
	slices.SortFunc(sas, func(a, b ServiceAccount) int { return cmp.Compare(a.Name, b.Name) })
	seen := map[string]bool{}
	for _, a := range sas {
		seen[a.Name] = true
		res := "service_account " + a.Name
		cur, ok := haveSA[a.Name]
		if !ok {
			p.Create(res, func(ctx context.Context, c *adminapi.Client) error {
				body := adminapi.ServiceAccountCreate{Name: a.Name, Description: a.Description, Roles: a.Roles}
				if a.ValidFrom != "" {
					t := ParseInstant(a.ValidFrom)
					body.ValidFrom = &t
				}
				if a.ValidUntil != "" {
					t := ParseInstant(a.ValidUntil)
					body.ValidUntil = &t
				}
				created, err := c.CreateServiceAccount(ctx, adminapi.CreateServiceAccountInput{Tenant: id, Body: body})
				if err != nil {
					return err
				}
				p.Ref("serviceAccount")[a.Name] = created.ID
				return nil
			})
			continue
		}
		var body adminapi.ServiceAccountUpdate
		var changed []string
		if a.Description != "" && a.Description != cur.Description {
			body.Description = adminapi.Some(a.Description)
			changed = append(changed, "description")
		}
		if a.ValidFrom != "" && (cur.ValidFrom == nil || !ParseInstant(a.ValidFrom).Equal(*cur.ValidFrom)) {
			body.ValidFrom = adminapi.Value(ParseInstant(a.ValidFrom))
			changed = append(changed, "valid_from")
		}
		if a.ValidUntil != "" && (cur.ValidUntil == nil || !ParseInstant(a.ValidUntil).Equal(*cur.ValidUntil)) {
			body.ValidUntil = adminapi.Value(ParseInstant(a.ValidUntil))
			changed = append(changed, "valid_until")
		}
		if len(a.Roles) > 0 && !SameSet(a.Roles, cur.Roles) {
			body.Roles = adminapi.Some(a.Roles)
			changed = append(changed, "roles")
		}
		if len(changed) > 0 {
			sid := cur.ID
			p.Update(res, Join(changed), func(ctx context.Context, c *adminapi.Client) error {
				_, err := c.UpdateServiceAccount(ctx, adminapi.UpdateServiceAccountInput{Tenant: id, ServiceAccount: sid, Body: body})
				return err
			})
		}
	}
	for _, n := range SortedKeys(haveSA) {
		if !seen[n] {
			p.NotInDocument("service_account " + n)
		}
	}
	return nil
}

// ---- token issuers

func validateTokenIssuers(_ *Document, v any) error {
	once := Once()
	for _, i := range v.([]TokenIssuer) {
		if i.Name == "" || i.Issuer == "" || i.Audience == "" {
			return Invalidf("a token issuer needs name, issuer and audience")
		}
		if err := once("token issuer", i.Name); err != nil {
			return err
		}
		if err := checkBinding("token issuer", i.Name, i.RequireCertificateBinding, i.ClientCertificateAuthorities); err != nil {
			return err
		}
	}
	return nil
}

func readTokenIssuers(ctx context.Context, c *adminapi.Client, st *State) error {
	id := st.target
	is, err := Drain(func(cur string) ([]adminapi.TokenIssuer, string, error) {
		l, err := c.ListTokenIssuers(ctx, adminapi.ListTokenIssuersInput{Tenant: id, Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.NextCursor, nil
	})
	if err != nil {
		return err
	}
	st.Put(keyTokenIssuers, is)
	return nil
}

func exportTokenIssuers(st *State) (any, []string) {
	var out []TokenIssuer
	for _, i := range StateGet[[]adminapi.TokenIssuer](st, keyTokenIssuers) {
		out = append(out, TokenIssuer{Name: i.Name, Description: i.Description, Issuer: i.Issuer, Audience: i.Audience, JWKSURI: Ptr(i.JwksUri),
			Algorithms: NonEmptyStrings(Sorted(i.Algorithms)), SubjectClaim: i.SubjectClaim, RequiredClaims: Ptr(nonNilClaims(i.RequiredClaims)), Enabled: Ptr(i.Enabled),
			RequireCertificateBinding: bindingFlag(i.RequireCertificateBinding, i.ClientCertificateAuthorities), ClientCertificateAuthorities: bindingBundle(i.RequireCertificateBinding, i.ClientCertificateAuthorities)})
	}
	slices.SortFunc(out, func(a, b TokenIssuer) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

// planTokenIssuers plans the token issuers of a tenant: created, updated member by member, never deleted.
func planTokenIssuers(p *Planner, st *State, v any) error {
	id := p.Target.Tenant
	have := map[string]adminapi.TokenIssuer{}
	for _, i := range StateGet[[]adminapi.TokenIssuer](st, keyTokenIssuers) {
		have[i.Name] = i
		p.Ref("tokenIssuer")[i.Name] = i.ID
	}
	docIssuers := slices.Clone(v.([]TokenIssuer))
	slices.SortFunc(docIssuers, func(a, b TokenIssuer) int { return cmp.Compare(a.Name, b.Name) })
	inDoc := map[string]bool{}
	for _, d := range docIssuers {
		inDoc[d.Name] = true
		res := "token_issuer " + d.Name
		cur, ok := have[d.Name]
		name := d.Name
		if !ok {
			p.Create(res, func(ctx context.Context, c *adminapi.Client) error {
				made, err := c.CreateTokenIssuer(ctx, adminapi.CreateTokenIssuerInput{Tenant: id, Body: adminapi.TokenIssuerCreate{Name: d.Name, Description: d.Description, Issuer: d.Issuer,
					Audience: d.Audience, JwksUri: deref(d.JWKSURI), Algorithms: d.Algorithms, SubjectClaim: d.SubjectClaim, RequiredClaims: deref(d.RequiredClaims), Enabled: deref(d.Enabled),
					RequireCertificateBinding: deref(d.RequireCertificateBinding), ClientCertificateAuthorities: canonicalDeref(d.ClientCertificateAuthorities)}})
				if err != nil {
					return err
				}
				p.Ref("tokenIssuer")[name] = made.ID
				return nil
			})
			continue
		}
		var body adminapi.TokenIssuerUpdate
		var changed []string
		if d.Description != "" && d.Description != cur.Description {
			body.Description = adminapi.Some(d.Description)
			changed = append(changed, "description")
		}
		if d.Issuer != cur.Issuer {
			body.Issuer = adminapi.Some(d.Issuer)
			changed = append(changed, "issuer")
		}
		if d.Audience != cur.Audience {
			body.Audience = adminapi.Some(d.Audience)
			changed = append(changed, "audience")
		}
		if d.JWKSURI != nil && *d.JWKSURI != cur.JwksUri {
			body.JwksUri = adminapi.Some(*d.JWKSURI)
			changed = append(changed, "jwks_uri")
		}
		if len(d.Algorithms) > 0 && !SameSet(d.Algorithms, cur.Algorithms) {
			body.Algorithms = adminapi.Some(d.Algorithms)
			changed = append(changed, "algorithms")
		}
		if d.SubjectClaim != "" && d.SubjectClaim != cur.SubjectClaim {
			body.SubjectClaim = adminapi.Some(d.SubjectClaim)
			changed = append(changed, "subject_claim")
		}
		if d.RequiredClaims != nil && !sameClaims(*d.RequiredClaims, cur.RequiredClaims) {
			body.RequiredClaims = adminapi.Some(nonNilClaims(*d.RequiredClaims))
			changed = append(changed, "required_claims")
		}
		if d.Enabled != nil && *d.Enabled != cur.Enabled {
			body.Enabled = adminapi.Some(*d.Enabled)
			changed = append(changed, "enabled")
		}
		if d.RequireCertificateBinding != nil && *d.RequireCertificateBinding != cur.RequireCertificateBinding {
			body.RequireCertificateBinding = adminapi.Some(*d.RequireCertificateBinding)
			changed = append(changed, "require_certificate_binding")
		}
		if d.ClientCertificateAuthorities != nil && canonicalBundle(*d.ClientCertificateAuthorities) != cur.ClientCertificateAuthorities {
			body.ClientCertificateAuthorities = adminapi.Some(canonicalBundle(*d.ClientCertificateAuthorities))
			changed = append(changed, "client_certificate_authorities")
		}
		if len(changed) > 0 {
			iid := cur.ID
			p.Update(res, Join(changed), func(ctx context.Context, c *adminapi.Client) error {
				_, err := c.UpdateTokenIssuer(ctx, adminapi.UpdateTokenIssuerInput{Tenant: id, Issuer: iid, Body: body})
				return err
			})
		}
	}
	for _, n := range SortedKeys(have) {
		if !inDoc[n] {
			p.NotInDocument("token_issuer " + n)
		}
	}
	return nil
}

// ---- subject mappings

func validateSubjectMappings(_ *Document, v any) error {
	once := Once()
	for _, m := range v.([]SubjectMapping) {
		switch {
		case m.Issuer.Scope != IssuerScopeTenant && m.Issuer.Scope != IssuerScopePlatform:
			return Invalidf("the scope of the issuer of a subject mapping is tenant or platform")
		case m.Issuer.Name == "" || m.Subject == "" || m.ServiceAccount == "":
			return Invalidf("a subject mapping needs the scope and name of its issuer, a subject and a service account")
		}
		if err := once("subject mapping", m.Issuer.Scope+"/"+m.Issuer.Name+"/"+m.Subject); err != nil {
			return err
		}
	}
	return nil
}

func readSubjectMappings(ctx context.Context, c *adminapi.Client, st *State) error {
	id := st.target
	pis, err := Drain(func(cur string) ([]adminapi.TenantPlatformIssuer, string, error) {
		l, err := c.ListTenantPlatformIssuers(ctx, adminapi.ListTenantPlatformIssuersInput{Tenant: id, Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.NextCursor, nil
	})
	if err != nil {
		return err
	}
	ms, err := Drain(func(cur string) ([]adminapi.SubjectMapping, string, error) {
		l, err := c.ListSubjectMappings(ctx, adminapi.ListSubjectMappingsInput{Tenant: id, Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.NextCursor, nil
	})
	if err != nil {
		return err
	}
	st.Put(keyTenantPlatformIssuers, pis)
	st.Put(keyMappings, ms)
	return nil
}

func exportSubjectMappings(st *State) (any, []string) {
	var out []SubjectMapping
	var left []string
	for _, m := range st.SubjectMappings() {
		key, ok := st.MappingKey(m)
		sa, okSA := st.ServiceAccountName(m)
		if !ok || !okSA {
			left = append(left, "a subject mapping whose issuer or service account is not known is not in the document")
			continue
		}
		out = append(out, SubjectMapping{Issuer: MappingIssuer{Scope: key.Scope, Name: key.Issuer}, Subject: key.Subject, ServiceAccount: sa, Description: m.Description})
	}
	slices.SortFunc(out, func(a, b SubjectMapping) int {
		return cmp.Or(cmp.Compare(a.Issuer.Scope, b.Issuer.Scope), cmp.Compare(a.Issuer.Name, b.Issuer.Name), cmp.Compare(a.Subject, b.Subject))
	})
	return out, left
}

// planSubjectMappings plans the subject mappings of a tenant. A mapping has no update: a different
// service account or description is a conflict, and so is an issuer or a service account that does
// not exist. The IDs of the mappings that exist are recorded for the limits that name them.
func planSubjectMappings(p *Planner, st *State, v any) error {
	id := p.Target.Tenant
	sas, err := Get[[]ServiceAccount](p.Doc, "service_accounts")
	if err != nil {
		return err
	}
	docIssuers, err := Get[[]TokenIssuer](p.Doc, "token_issuers")
	if err != nil {
		return err
	}
	type held struct {
		m   adminapi.SubjectMapping
		sa  string
		key MappingSubject
	}
	have := map[string]held{}
	for _, m := range st.SubjectMappings() {
		key, ok := st.MappingKey(m)
		if !ok {
			continue
		}
		sa, _ := st.ServiceAccountName(m)
		text := key.Text()
		have[text] = held{m, sa, key}
		p.Ref("mapping")[text] = m.ID
	}
	issuerID := func(scope, name string) (string, bool) {
		switch scope {
		case IssuerScopeTenant:
			id, ok := p.Ref("tokenIssuer")[name]
			if !ok {
				// A token issuer the plan creates has no ID yet; it is known by its name in the document.
				for _, d := range docIssuers {
					if d.Name == name {
						return "", true
					}
				}
			}
			return id, ok
		default:
			for _, i := range StateGet[[]adminapi.TenantPlatformIssuer](st, keyTenantPlatformIssuers) {
				if i.Name == name {
					return i.ID, true
				}
			}
			return "", false
		}
	}
	docMappings := slices.Clone(v.([]SubjectMapping))
	slices.SortFunc(docMappings, func(a, b SubjectMapping) int {
		return cmp.Or(cmp.Compare(a.Issuer.Scope, b.Issuer.Scope), cmp.Compare(a.Issuer.Name, b.Issuer.Name), cmp.Compare(a.Subject, b.Subject))
	})
	inDoc := map[string]bool{}
	for _, d := range docMappings {
		key := MappingSubject{Scope: d.Issuer.Scope, Issuer: d.Issuer.Name, Subject: d.Subject}
		text := key.Text()
		inDoc[text] = true
		res := "subject_mapping " + d.Issuer.Scope + " " + d.Issuer.Name + " " + d.Subject
		if cur, ok := have[text]; ok {
			if d.ServiceAccount != cur.sa || (d.Description != "" && d.Description != cur.m.Description) {
				p.Conflict(res, "a mapping cannot be changed: its service account and description are fixed when it is created")
			}
			continue
		}
		if _, known := issuerID(d.Issuer.Scope, d.Issuer.Name); !known {
			p.Conflict(res, "the issuer does not exist")
			continue
		}
		if _, known := p.Ref("serviceAccount")[d.ServiceAccount]; !known && !inSAs(sas, d.ServiceAccount) {
			p.Conflict(res, "the service account does not exist")
			continue
		}
		p.Ref("mapping")[text] = "" // the plan creates it: a rule may name it
		p.Create(res, func(ctx context.Context, c *adminapi.Client) error {
			iid, _ := issuerID(d.Issuer.Scope, d.Issuer.Name)
			if d.Issuer.Scope == IssuerScopeTenant {
				iid = p.Ref("tokenIssuer")[d.Issuer.Name]
			}
			if iid == "" {
				return errors.New("the issuer has no ID")
			}
			said := p.Ref("serviceAccount")[d.ServiceAccount]
			if said == "" {
				return errors.New("the service account has no ID")
			}
			made, err := c.CreateSubjectMapping(ctx, adminapi.CreateSubjectMappingInput{Tenant: id, Body: adminapi.SubjectMappingCreate{
				Issuer: adminapi.IssuerRef{Scope: adminapi.IssuerScope(d.Issuer.Scope), ID: iid}, Subject: d.Subject, ServiceAccountID: said, Description: d.Description}})
			if err != nil {
				return err
			}
			p.Ref("mapping")[text] = made.ID
			return nil
		})
	}
	for _, t := range SortedKeys(have) {
		if !inDoc[t] {
			k := have[t].key
			p.NotInDocument("subject_mapping " + k.Scope + " " + k.Issuer + " " + k.Subject)
		}
	}
	return nil
}

// InSAs reports whether the document declares a service account of the name.
func inSAs(sas []ServiceAccount, name string) bool {
	for _, a := range sas {
		if a.Name == name {
			return true
		}
	}
	return false
}

// ---- event destinations

func validateDestinations(_ *Document, v any) error {
	once := Once()
	for _, e := range v.([]EventDestination) {
		if e.Name == "" || e.URL == "" {
			return Invalidf("an event destination needs a name and a url")
		}
		if err := once("event destination", e.Name); err != nil {
			return err
		}
	}
	return nil
}

func readDestinations(ctx context.Context, c *adminapi.Client, st *State) error {
	id := st.target
	ds, err := Drain(func(cur string) ([]adminapi.EventDestination, string, error) {
		l, err := c.ListEventDestinations(ctx, adminapi.ListEventDestinationsInput{Tenant: id, Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.NextCursor, nil
	})
	if err != nil {
		return err
	}
	st.Put(keyDestinations, ds)
	return nil
}

func exportDestinations(st *State) (any, []string) {
	var out []EventDestination
	for _, e := range StateGet[[]adminapi.EventDestination](st, keyDestinations) {
		types := make([]string, len(e.EventTypes))
		for i, t := range e.EventTypes {
			types[i] = string(t)
		}
		out = append(out, EventDestination{Name: e.Name, Description: e.Description, URL: e.URL, EventTypes: Ptr(NonNilStrings(Sorted(types))), Enabled: Ptr(e.Enabled)})
	}
	slices.SortFunc(out, func(a, b EventDestination) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

// planDestinations plans the destinations of a tenant. An absent one is created only when there is
// a sink for its signing secret, which the answer carries once; without a sink it is skipped.
func planDestinations(p *Planner, st *State, v any) error {
	id := p.Target.Tenant
	have := map[string]adminapi.EventDestination{}
	for _, e := range StateGet[[]adminapi.EventDestination](st, keyDestinations) {
		have[e.Name] = e
	}
	docs := slices.Clone(v.([]EventDestination))
	slices.SortFunc(docs, func(a, b EventDestination) int { return cmp.Compare(a.Name, b.Name) })
	inDoc := map[string]bool{}
	for _, d := range docs {
		inDoc[d.Name] = true
		res := "event_destination " + d.Name
		cur, ok := have[d.Name]
		if !ok {
			sink := p.opts.SecretSink
			if sink == nil {
				p.changes = append(p.changes, Change{Action: "skipped", Resource: res, Detail: "needs --secrets-out", alone: true})
				continue
			}
			p.Create(res, func(ctx context.Context, c *adminapi.Client) error {
				made, err := c.CreateEventDestination(ctx, adminapi.CreateEventDestinationInput{Tenant: id, Body: adminapi.EventDestinationCreate{Name: d.Name, Description: d.Description,
					URL: d.URL, EventTypes: eventTypes(deref(d.EventTypes)), Enabled: deref(d.Enabled)}})
				if err != nil {
					return err
				}
				if made.Secret == "" {
					return errors.New("the destination was created and the answer holds no signing secret: run event-destination rotate-secret to obtain one")
				}
				secret := []byte(made.Secret)
				defer clear(secret)
				if err := sink("event-destination-"+d.Name, secret); err != nil {
					return fmt.Errorf("the destination was created and its signing secret could not be written (run event-destination rotate-secret to obtain one): %w", err)
				}
				return nil
			})
			continue
		}
		var body adminapi.EventDestinationUpdate
		var changed []string
		if d.Description != "" && d.Description != cur.Description {
			body.Description = adminapi.Some(d.Description)
			changed = append(changed, "description")
		}
		if d.URL != cur.URL {
			body.URL = adminapi.Some(d.URL)
			changed = append(changed, "url")
		}
		if d.EventTypes != nil && !SameSet(*d.EventTypes, eventTypeNames(cur.EventTypes)) {
			body.EventTypes = adminapi.Some(eventTypes(*d.EventTypes))
			changed = append(changed, "event_types")
		}
		if d.Enabled != nil && *d.Enabled != cur.Enabled {
			body.Enabled = adminapi.Some(*d.Enabled)
			changed = append(changed, "enabled")
		}
		if len(changed) > 0 {
			did := cur.ID
			p.Update(res, Join(changed), func(ctx context.Context, c *adminapi.Client) error {
				_, err := c.UpdateEventDestination(ctx, adminapi.UpdateEventDestinationInput{Tenant: id, Destination: did, Body: body})
				return err
			})
		}
	}
	for _, n := range SortedKeys(have) {
		if !inDoc[n] {
			p.NotInDocument("event_destination " + n)
		}
	}
	return nil
}

func eventTypes(in []string) []adminapi.EventType {
	out := make([]adminapi.EventType, len(in))
	for i, t := range in {
		out[i] = adminapi.EventType(t)
	}
	return out
}

func eventTypeNames(in []adminapi.EventType) []string {
	out := make([]string, len(in))
	for i, t := range in {
		out[i] = string(t)
	}
	return out
}

// deref is the value a member points to, the zero value when it is absent: what a create sends.
func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

// canonicalDeref is the canonical bundle of an optional one, "" when absent.
func canonicalDeref(p *string) string {
	if p == nil {
		return ""
	}
	return canonicalBundle(*p)
}

// An export writes the two members of a registration only when it uses them: a registration that does not
// require binding and has no authority exports neither (omitted is not managed, and plans nothing).
func bindingFlag(require bool, bundle string) *bool {
	if !require && bundle == "" {
		return nil
	}
	return Ptr(require)
}

func bindingBundle(require bool, bundle string) *string {
	if !require && bundle == "" {
		return nil
	}
	return Ptr(bundle)
}
