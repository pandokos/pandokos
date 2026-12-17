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
	orderOrganizations           = 65
	orderPlatformServiceAccounts = 66
	orderPlatformIssuers         = 70
	orderPlatformSubjectMappings = 75
	// Organization document.
	orderOrganizationTenants         = 10
	orderOrganizationServiceAccounts = 20
	orderOrganizationIssuers         = 30
	orderOrganizationMappings        = 40
	orderEventWebhook                = 70 // after the gateway's members (50, 60)
	orderSigninProvider              = 80
	// Tenant document.
	orderRoles           = 30
	orderServiceAccounts = 40
	orderTokenIssuers    = 70
	orderSubjectMappings = 80
	orderDestinations    = 90

	// Plan of a platform document: providers, endpoints, models, grants, price overrides and ceilings are the
	// gateway's (10 to 60).
	stepOrganizations           = 70
	stepPlatformServiceAccounts = 75
	stepPlatformIssuers         = 80
	stepPlatformMappings        = 85
	// Plan of an organization document.
	stepOrganizationTenants         = 10
	stepOrganizationServiceAccounts = 20
	stepOrganizationIssuers         = 30
	stepOrganizationMappings        = 40
	stepEventWebhook                = 70 // after the gateway's steps (50, 60)
	stepSigninProvider              = 80
	// Plan of a tenant document: the first half of the settings is 10, the model restriction 40, the limits 70,
	// the price lists 80, the second half of the settings 90 (the gateway's).
	stepRoles           = 20
	stepServiceAccounts = 30
	stepTokenIssuers    = 50
	stepSubjectMappings = 60
	stepDestinations    = 100
)

// The names under which a signing secret goes to the sink of the options.
const (
	secretDestination = "event-destination-"
	secretWebhook     = "organization-event-webhook"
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
		{Key: "service_accounts", Kind: KindOrganization, Order: orderOrganizationServiceAccounts, New: func() any { return new([]ServiceAccount) },
			Validate: validateOrganizationAccounts, Read: readOrganizationAccounts, Export: exportOrganizationAccounts, Steps: []Step{{Order: stepOrganizationServiceAccounts, Plan: planOrganizationAccounts}}},
		{Key: "token_issuers", Kind: KindOrganization, Order: orderOrganizationIssuers, New: func() any { return new([]TokenIssuer) },
			Validate: validateOrganizationIssuers, Read: readOrganizationIssuers, Export: exportOrganizationIssuers, Steps: []Step{{Order: stepOrganizationIssuers, Plan: planOrganizationIssuers}}},
		{Key: "subject_mappings", Kind: KindOrganization, Order: orderOrganizationMappings, New: func() any { return new([]SubjectMapping) },
			Validate: validateOrganizationMappings, Read: readOrganizationMappings, Export: exportOrganizationMappings, Steps: []Step{{Order: stepOrganizationMappings, Plan: planOrganizationMappings}}},
		{Key: "event_webhook", Kind: KindOrganization, Order: orderEventWebhook, New: func() any { return new(*EventWebhook) },
			Validate: validateEventWebhook, Read: readEventWebhook, Export: exportEventWebhook, Steps: []Step{{Order: stepEventWebhook, Plan: planEventWebhook}}},
		{Key: "signin_provider", Kind: KindOrganization, Order: orderSigninProvider, New: func() any { return new(*SigninProvider) },
			Validate: validateSigninProvider, Read: readSigninProvider, Export: exportSigninProvider, Steps: []Step{{Order: stepSigninProvider, Plan: planSigninProvider}}},
		{Key: "service_accounts", Kind: KindPlatform, Order: orderPlatformServiceAccounts, New: func() any { return new([]ServiceAccount) },
			Validate: validatePlatformAccounts, Read: readPlatformAccounts, Export: exportPlatformAccounts, Steps: []Step{{Order: stepPlatformServiceAccounts, Plan: planPlatformAccounts}}},
		{Key: "subject_mappings", Kind: KindPlatform, Order: orderPlatformSubjectMappings, New: func() any { return new([]SubjectMapping) },
			Validate: validatePlatformMappings, Read: readPlatformMappings, Export: exportPlatformMappings, Steps: []Step{{Order: stepPlatformMappings, Plan: planPlatformMappings}}},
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
		if len(i.Tenants) > 0 {
			return Invalidf("platform issuer %s lists tenants: a platform issuer no longer lists tenants; declare the issuer in a document of kind organization", i.Name)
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
	st.Put(keyPlatformIssuers, issuers)
	return nil
}

func exportPlatformIssuers(st *State) (any, []string) {
	var out []PlatformIssuer
	for _, i := range StateGet[[]adminapi.PlatformIssuer](st, keyPlatformIssuers) {
		pi := PlatformIssuer{Name: i.Name, Description: i.Description, Issuer: i.Issuer, Audience: i.Audience, JWKSURI: Ptr(i.JwksUri), Algorithms: NonEmptyStrings(Sorted(i.Algorithms)),
			SubjectClaim: i.SubjectClaim, TenantClaim: i.TenantClaim, RequiredClaims: Ptr(nonNilClaims(i.RequiredClaims)), Enabled: Ptr(i.Enabled),
			RequireCertificateBinding: bindingFlag(i.RequireCertificateBinding, i.ClientCertificateAuthorities), ClientCertificateAuthorities: bindingBundle(i.RequireCertificateBinding, i.ClientCertificateAuthorities)}
		out = append(out, pi)
	}
	slices.SortFunc(out, func(a, b PlatformIssuer) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

// planPlatformIssuers plans the platform-level issuers. Nothing is deleted: an issuer that the document leaves
// out is reported.
func planPlatformIssuers(p *Planner, st *State, v any) error {
	have := map[string]adminapi.PlatformIssuer{}
	for _, i := range StateGet[[]adminapi.PlatformIssuer](st, keyPlatformIssuers) {
		have[i.Name] = i
		p.Ref("platformIssuer")[i.Name] = i.ID
	}
	docIssuers := slices.Clone(v.([]PlatformIssuer))
	slices.SortFunc(docIssuers, func(a, b PlatformIssuer) int { return cmp.Compare(a.Name, b.Name) })
	inDoc := map[string]bool{}
	for _, d := range docIssuers {
		inDoc[d.Name] = true
		res := "platform_issuer " + d.Name
		cur, ok := have[d.Name]
		name := d.Name
		if !ok {
			p.Ref("platformIssuer")[name] = "" // the plan creates it: a mapping may name it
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
			continue
		}
		patch, changed := diffIssuer(TokenIssuer{Description: d.Description, Issuer: d.Issuer, Audience: d.Audience, JWKSURI: d.JWKSURI, Algorithms: d.Algorithms,
			SubjectClaim: d.SubjectClaim, RequiredClaims: d.RequiredClaims, Enabled: d.Enabled, RequireCertificateBinding: d.RequireCertificateBinding,
			ClientCertificateAuthorities: d.ClientCertificateAuthorities}, issuerHeld{Description: cur.Description, Issuer: cur.Issuer, Audience: cur.Audience, JwksURI: cur.JwksUri,
			Algorithms: cur.Algorithms, SubjectClaim: cur.SubjectClaim, RequiredClaims: cur.RequiredClaims, Enabled: cur.Enabled, RequireCertificateBinding: cur.RequireCertificateBinding,
			ClientCertificateAuthorities: cur.ClientCertificateAuthorities})
		if d.TenantClaim != "" && d.TenantClaim != cur.TenantClaim {
			patch.TenantClaim = adminapi.Some(d.TenantClaim)
			changed = append(changed, "tenant_claim")
		}
		if len(changed) > 0 {
			id := cur.ID
			p.Update(res, Join(sortIssuerChanges(changed)), func(ctx context.Context, c *adminapi.Client) error {
				_, err := c.UpdatePlatformIssuer(ctx, adminapi.UpdatePlatformIssuerInput{Issuer: id, Body: adminapi.PlatformIssuerUpdate{
					Description: patch.Description, Issuer: patch.Issuer, Audience: patch.Audience, JwksUri: patch.JwksUri, Algorithms: patch.Algorithms, SubjectClaim: patch.SubjectClaim,
					TenantClaim: patch.TenantClaim, RequiredClaims: patch.RequiredClaims, Enabled: patch.Enabled, RequireCertificateBinding: patch.RequireCertificateBinding,
					ClientCertificateAuthorities: patch.ClientCertificateAuthorities}})
				return err
			})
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
	if len(v.([]TokenIssuer)) > 0 {
		return Invalidf("the section token_issuers belongs to a document of kind organization: an organization registers its token issuers, a tenant names them in its subject mappings")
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

// exportTokenIssuers writes nothing: the token issuers a tenant sees are those of its organization, which its
// document names in the subject mappings and the organization's document declares.
func exportTokenIssuers(*State) (any, []string) { return nil, nil }

// planTokenIssuers records the IDs of the issuers of the organization that the tenant sees, for the subject mappings
// that name them. Validate refuses a token issuer in a tenant document, so there is nothing to compare.
func planTokenIssuers(p *Planner, st *State, _ any) error {
	for _, i := range StateGet[[]adminapi.TokenIssuer](st, keyTokenIssuers) {
		p.Ref("tokenIssuer")[i.Name] = i.ID
	}
	return nil
}

// ---- subject mappings

func validateSubjectMappings(_ *Document, v any) error {
	once := Once()
	for _, m := range v.([]SubjectMapping) {
		switch {
		case m.Issuer.Scope == "" && m.Issuer.Name == "",
			m.Issuer.Scope != "" && m.Issuer.Scope != IssuerScopeTenant && m.Issuer.Scope != IssuerScopePlatform:
			return Invalidf("the scope of the issuer of a subject mapping is tenant or platform")
		case m.Issuer.Name == "" || m.Subject == "" || m.ServiceAccount == "":
			return Invalidf("a subject mapping needs the scope and name of its issuer, a subject and a service account")
		}
		if err := once("subject mapping", scopeOf(m.Issuer)+"/"+m.Issuer.Name+"/"+m.Subject); err != nil {
			return err
		}
	}
	return nil
}

// scopeOf is the scope of the issuer of a mapping of a tenant document: an issuer written as a name is one the
// organization registers (what v0.4 called the tenant's own).
func scopeOf(i MappingIssuer) string {
	if i.Scope == "" {
		return IssuerScopeTenant
	}
	return i.Scope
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
// not exist. The issuer is one that the organization of the tenant registers (a mapping onto a platform issuer of
// v0.4 exists until the upgrade converts it and is never created). The IDs of the mappings that exist are recorded for
// the limits that name them.
func planSubjectMappings(p *Planner, st *State, v any) error {
	id := p.Target.Tenant
	sas, err := Get[[]ServiceAccount](p.Doc, "service_accounts")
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
	platformIssuer := func(name string) bool {
		for _, i := range StateGet[[]adminapi.TenantPlatformIssuer](st, keyTenantPlatformIssuers) {
			if i.Name == name {
				return true
			}
		}
		return false
	}
	docMappings := slices.Clone(v.([]SubjectMapping))
	slices.SortFunc(docMappings, func(a, b SubjectMapping) int {
		return cmp.Or(cmp.Compare(scopeOf(a.Issuer), scopeOf(b.Issuer)), cmp.Compare(a.Issuer.Name, b.Issuer.Name), cmp.Compare(a.Subject, b.Subject))
	})
	inDoc := map[string]bool{}
	for _, d := range docMappings {
		scope := scopeOf(d.Issuer)
		key := MappingSubject{Scope: scope, Issuer: d.Issuer.Name, Subject: d.Subject}
		text := key.Text()
		inDoc[text] = true
		res := "subject_mapping " + scope + " " + d.Issuer.Name + " " + d.Subject
		if cur, ok := have[text]; ok {
			if d.ServiceAccount != cur.sa || (d.Description != "" && d.Description != cur.m.Description) {
				p.Conflict(res, "a mapping cannot be changed: its service account and description are fixed when it is created")
			}
			continue
		}
		switch {
		case scope == IssuerScopePlatform && platformIssuer(d.Issuer.Name):
			p.Conflict(res, "a platform issuer of v0.4 takes no new mapping: register the issuer in the organization")
			continue
		case scope == IssuerScopePlatform || p.Ref("tokenIssuer")[d.Issuer.Name] == "":
			p.Conflict(res, "the issuer does not exist")
			continue
		}
		if _, known := p.Ref("serviceAccount")[d.ServiceAccount]; !known && !inSAs(sas, d.ServiceAccount) {
			p.Conflict(res, "the service account does not exist")
			continue
		}
		p.Ref("mapping")[text] = "" // the plan creates it: a rule may name it
		p.Create(res, func(ctx context.Context, c *adminapi.Client) error {
			iid := p.Ref("tokenIssuer")[d.Issuer.Name]
			if iid == "" {
				return errors.New("the issuer has no ID")
			}
			said := p.Ref("serviceAccount")[d.ServiceAccount]
			if said == "" {
				return errors.New("the service account has no ID")
			}
			made, err := c.CreateSubjectMapping(ctx, adminapi.CreateSubjectMappingInput{Tenant: id, Body: adminapi.SubjectMappingCreate{
				Issuer: iid, Subject: d.Subject, ServiceAccount: said, Description: d.Description}})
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
				if err := sink(secretDestination+d.Name, secret); err != nil {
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

// ---- event webhook (organization document)

func validateEventWebhook(_ *Document, v any) error {
	if w := v.(*EventWebhook); w != nil && w.URL == "" {
		return Invalidf("the event webhook needs a url")
	}
	return nil
}

func readEventWebhook(ctx context.Context, c *adminapi.Client, st *State) error {
	w, err := Soft(c.GetOrganizationEventWebhook(ctx, adminapi.GetOrganizationEventWebhookInput{Organization: st.Organization()}))
	if err != nil {
		return err
	}
	st.Put(keyEventWebhook, w)
	return nil
}

func exportEventWebhook(st *State) (any, []string) {
	w := StateGet[*adminapi.OrganizationEventWebhook](st, keyEventWebhook)
	if w == nil {
		return (*EventWebhook)(nil), nil
	}
	return &EventWebhook{URL: w.URL, Enabled: Ptr(w.Enabled)}, nil
}

// planEventWebhook plans the address and the state of the webhook of an organization. An absent webhook is created
// only when there is a sink for its signing secret, which the answer carries once; without a sink it is skipped.
func planEventWebhook(p *Planner, st *State, v any) error {
	d := v.(*EventWebhook)
	cur := StateGet[*adminapi.OrganizationEventWebhook](st, keyEventWebhook)
	org := p.Target.Organization
	const res = "event_webhook"
	switch {
	case d == nil && cur != nil:
		p.NotInDocument(res)
	case d == nil:
	case cur == nil:
		sink := p.opts.SecretSink
		if sink == nil {
			p.changes = append(p.changes, Change{Action: "skipped", Resource: res, Detail: "needs --secrets-out", alone: true})
			return nil
		}
		p.Create(res, func(ctx context.Context, c *adminapi.Client) error {
			made, err := c.PutOrganizationEventWebhook(ctx, adminapi.PutOrganizationEventWebhookInput{Organization: org,
				Body: adminapi.OrganizationEventWebhookPut{URL: d.URL, Enabled: d.Enabled == nil || *d.Enabled}})
			if err != nil {
				return err
			}
			if made.Secret == "" {
				return errors.New("the webhook was created and the answer holds no signing secret: run organization webhook rotate-secret to obtain one")
			}
			secret := []byte(made.Secret)
			defer clear(secret)
			if err := sink(secretWebhook, secret); err != nil {
				return fmt.Errorf("the webhook was created and its signing secret could not be written (run organization webhook rotate-secret to obtain one): %w", err)
			}
			return nil
		})
	default:
		enabled := cur.Enabled
		var changed []string
		if d.URL != cur.URL {
			changed = append(changed, "url")
		}
		if d.Enabled != nil && *d.Enabled != cur.Enabled {
			enabled = *d.Enabled
			changed = append(changed, "enabled")
		}
		if len(changed) > 0 {
			p.Update(res, Join(changed), func(ctx context.Context, c *adminapi.Client) error {
				_, err := c.PutOrganizationEventWebhook(ctx, adminapi.PutOrganizationEventWebhookInput{Organization: org,
					Body: adminapi.OrganizationEventWebhookPut{URL: d.URL, Enabled: enabled}})
				return err
			})
		}
	}
	return nil
}

// ---- sign-in provider (organization document)

func validateSigninProvider(_ *Document, v any) error {
	if d := v.(*SigninProvider); d != nil && (d.Issuer == "" || d.ClientID == "") {
		return Invalidf("the sign-in provider needs an issuer and a client_id")
	}
	return nil
}

func readSigninProvider(ctx context.Context, c *adminapi.Client, st *State) error {
	p, err := Soft(c.GetOrganizationSigninProvider(ctx, adminapi.GetOrganizationSigninProviderInput{Organization: st.Organization()}))
	if err != nil {
		return err
	}
	st.Put(keySigninProvider, p)
	return nil
}

// exportSigninProvider writes the members the schema names; the secret is never one of them.
func exportSigninProvider(st *State) (any, []string) {
	p := StateGet[*adminapi.OrganizationSigninProvider](st, keySigninProvider)
	if p == nil {
		return (*SigninProvider)(nil), nil
	}
	return &SigninProvider{Issuer: p.Issuer, ClientID: p.ClientID, ClientAuth: string(p.ClientAuth), Scopes: p.Scopes, Algorithms: p.Algorithms,
		NameClaim: p.NameClaim, EmailClaim: p.EmailClaim, GroupsClaim: p.GroupsClaim, GroupRules: p.GroupRules,
		AutoProvision: Ptr(p.AutoProvision), DisplayName: p.DisplayName, Enabled: Ptr(p.Enabled)}, nil
}

// planSigninProvider updates the provider of the cell, with the secret kept. A provider that the cell does not have is
// a conflict: the secret comes with the registration, which a document cannot carry; so is a new issuer, which the
// kept secret must not be sent to. A document without the section
// leaves the provider alone.
func planSigninProvider(p *Planner, st *State, v any) error {
	d := v.(*SigninProvider)
	cur := StateGet[*adminapi.OrganizationSigninProvider](st, keySigninProvider)
	const res = "signin_provider"
	switch {
	case d == nil:
	case cur == nil:
		p.Conflict(res, "register it with its client secret first (organization signin-provider set)")
	case d.Issuer != cur.Issuer:
		p.Conflict(res, "the issuer changes and the client secret does not follow it: register it again with its client secret (organization signin-provider set)")
	default:
		body := adminapi.OrganizationSigninProviderPut{Issuer: d.Issuer, ClientID: d.ClientID, ClientAuth: cur.ClientAuth, Scopes: cur.Scopes, Algorithms: cur.Algorithms,
			NameClaim: cur.NameClaim, EmailClaim: cur.EmailClaim, GroupsClaim: cur.GroupsClaim, GroupRules: cur.GroupRules,
			AutoProvision: cur.AutoProvision, DisplayName: cur.DisplayName, Enabled: cur.Enabled}
		var changed []string
		set := func(name string, differs bool) bool {
			if differs {
				changed = append(changed, name)
			}
			return differs
		}
		set("client_id", d.ClientID != cur.ClientID)
		if d.ClientAuth != "" && set("client_auth", d.ClientAuth != string(cur.ClientAuth)) {
			body.ClientAuth = adminapi.SigninClientAuth(d.ClientAuth)
		}
		if d.Scopes != nil && set("scopes", !slices.Equal(d.Scopes, cur.Scopes)) {
			body.Scopes = d.Scopes
		}
		if d.Algorithms != nil && set("algorithms", !slices.Equal(d.Algorithms, cur.Algorithms)) {
			body.Algorithms = d.Algorithms
		}
		if d.NameClaim != "" && set("name_claim", d.NameClaim != cur.NameClaim) {
			body.NameClaim = d.NameClaim
		}
		if d.EmailClaim != "" && set("email_claim", d.EmailClaim != cur.EmailClaim) {
			body.EmailClaim = d.EmailClaim
		}
		if d.GroupsClaim != "" && set("groups_claim", d.GroupsClaim != cur.GroupsClaim) {
			body.GroupsClaim = d.GroupsClaim
		}
		if d.GroupRules != nil && set("group_rules", !slices.Equal(d.GroupRules, cur.GroupRules)) {
			body.GroupRules = d.GroupRules
		}
		if d.AutoProvision != nil && set("auto_provision", *d.AutoProvision != cur.AutoProvision) {
			body.AutoProvision = *d.AutoProvision
		}
		if d.DisplayName != "" && set("display_name", d.DisplayName != cur.DisplayName) {
			body.DisplayName = d.DisplayName
		}
		if d.Enabled != nil && set("enabled", *d.Enabled != cur.Enabled) {
			body.Enabled = *d.Enabled
		}
		if len(changed) > 0 {
			org := p.Target.Organization
			p.Update(res, Join(changed), func(ctx context.Context, c *adminapi.Client) error {
				_, err := c.PutOrganizationSigninProvider(ctx, adminapi.PutOrganizationSigninProviderInput{Organization: org, Body: body})
				return err
			})
		}
	}
	return nil
}
