package declare

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/authz"
)

// The sections of identity by level (sprint 13.2): the service accounts, token issuers and subject mappings of an
// organization, and the service accounts and subject mappings of the platform (whose platform issuers are in
// kernel_sections.go). An organization or the platform declares them as a tenant declares its own; apply never
// creates a key, and never deletes: what a document leaves out is reported.

// ---- what the levels share

// accountHeld is a service account as the plan compares it, whichever level holds it.
type accountHeld struct {
	ID, Name, Description string
	Roles                 []string
}

// planAccounts plans the service accounts of a level: create an absent one, update the description and roles of one
// that exists, report what the document leaves out. Validity dates are a tenant's.
func planAccounts(p *Planner, docs []ServiceAccount, held []accountHeld,
	create func(ctx context.Context, c *adminapi.Client, a ServiceAccount) (string, error),
	update func(ctx context.Context, c *adminapi.Client, id string, description adminapi.Optional[string], roles adminapi.Optional[[]string]) error) {
	have := map[string]accountHeld{}
	for _, a := range held {
		have[a.Name] = a
		p.Ref("serviceAccount")[a.Name] = a.ID
	}
	docs = slices.Clone(docs)
	slices.SortFunc(docs, func(a, b ServiceAccount) int { return cmp.Compare(a.Name, b.Name) })
	seen := map[string]bool{}
	for _, a := range docs {
		seen[a.Name] = true
		res := "service_account " + a.Name
		cur, ok := have[a.Name]
		if !ok {
			p.Ref("serviceAccount")[a.Name] = "" // the plan creates it: a mapping may name it
			p.Create(res, func(ctx context.Context, c *adminapi.Client) error {
				id, err := create(ctx, c, a)
				if err != nil {
					return err
				}
				p.Ref("serviceAccount")[a.Name] = id
				return nil
			})
			continue
		}
		var description adminapi.Optional[string]
		var roles adminapi.Optional[[]string]
		var changed []string
		if a.Description != "" && a.Description != cur.Description {
			description = adminapi.Some(a.Description)
			changed = append(changed, "description")
		}
		if len(a.Roles) > 0 && !SameSet(a.Roles, cur.Roles) {
			roles = adminapi.Some(a.Roles)
			changed = append(changed, "roles")
		}
		if len(changed) > 0 {
			id := cur.ID
			p.Update(res, Join(changed), func(ctx context.Context, c *adminapi.Client) error { return update(ctx, c, id, description, roles) })
		}
	}
	for _, n := range SortedKeys(have) {
		if !seen[n] {
			p.NotInDocument("service_account " + n)
		}
	}
}

// validateAccounts checks the service accounts of a level: a name, the roles of the scope of the level, no validity.
func validateAccounts(v any, scope authz.Scope, what string) error {
	once := Once()
	for _, a := range v.([]ServiceAccount) {
		if a.Name == "" {
			return Invalidf("a service account has no name")
		}
		if err := once("service account", a.Name); err != nil {
			return err
		}
		if a.ValidFrom != "" || a.ValidUntil != "" {
			return Invalidf("service account %s: valid_from and valid_until belong to a service account of a tenant", a.Name)
		}
		for _, r := range a.Roles {
			if role, ok := authz.RoleByName(r); !ok || role.Scope != scope {
				return Invalidf("service account %s: the roles of %s are built-in roles of that scope", a.Name, what)
			}
		}
	}
	return nil
}

// issuerHeld is the registration of an issuer as the plan compares it, whichever level holds it.
type issuerHeld struct {
	Description, Issuer, Audience, JwksURI, SubjectClaim, ClientCertificateAuthorities string
	Algorithms                                                                         []string
	RequiredClaims                                                                     map[string]string
	Enabled, RequireCertificateBinding                                                 bool
}

// issuerPatch is the update of an issuer: the members of the update body of a platform issuer, which the update of an
// organization issuer shares but for the tenant claim.
type issuerPatch struct {
	Description, Issuer, Audience, JwksUri, SubjectClaim, TenantClaim, ClientCertificateAuthorities adminapi.Optional[string]
	Algorithms                                                                                      adminapi.Optional[[]string]
	RequiredClaims                                                                                  adminapi.Optional[map[string]string]
	Enabled, RequireCertificateBinding                                                              adminapi.Optional[bool]
}

// issuerMembers is the order the members of an issuer are listed in the detail of an update line.
var issuerMembers = []string{"description", "issuer", "audience", "jwks_uri", "algorithms", "subject_claim", "tenant_claim", "required_claims", "enabled",
	"require_certificate_binding", "client_certificate_authorities"}

func sortIssuerChanges(changed []string) []string {
	slices.SortStableFunc(changed, func(a, b string) int { return slices.Index(issuerMembers, a) - slices.Index(issuerMembers, b) })
	return changed
}

// diffIssuer compares the issuer a document declares with the one that exists: a member the document omits is left alone
// (but the issuer and the audience, which it always gives).
func diffIssuer(d TokenIssuer, cur issuerHeld) (patch issuerPatch, changed []string) {
	if d.Description != "" && d.Description != cur.Description {
		patch.Description = adminapi.Some(d.Description)
		changed = append(changed, "description")
	}
	if d.Issuer != cur.Issuer {
		patch.Issuer = adminapi.Some(d.Issuer)
		changed = append(changed, "issuer")
	}
	if d.Audience != cur.Audience {
		patch.Audience = adminapi.Some(d.Audience)
		changed = append(changed, "audience")
	}
	if d.JWKSURI != nil && *d.JWKSURI != cur.JwksURI {
		patch.JwksUri = adminapi.Some(*d.JWKSURI)
		changed = append(changed, "jwks_uri")
	}
	if len(d.Algorithms) > 0 && !SameSet(d.Algorithms, cur.Algorithms) {
		patch.Algorithms = adminapi.Some(d.Algorithms)
		changed = append(changed, "algorithms")
	}
	if d.SubjectClaim != "" && d.SubjectClaim != cur.SubjectClaim {
		patch.SubjectClaim = adminapi.Some(d.SubjectClaim)
		changed = append(changed, "subject_claim")
	}
	if d.RequiredClaims != nil && !sameClaims(*d.RequiredClaims, cur.RequiredClaims) {
		patch.RequiredClaims = adminapi.Some(nonNilClaims(*d.RequiredClaims))
		changed = append(changed, "required_claims")
	}
	if d.Enabled != nil && *d.Enabled != cur.Enabled {
		patch.Enabled = adminapi.Some(*d.Enabled)
		changed = append(changed, "enabled")
	}
	if d.RequireCertificateBinding != nil && *d.RequireCertificateBinding != cur.RequireCertificateBinding {
		patch.RequireCertificateBinding = adminapi.Some(*d.RequireCertificateBinding)
		changed = append(changed, "require_certificate_binding")
	}
	if d.ClientCertificateAuthorities != nil && canonicalBundle(*d.ClientCertificateAuthorities) != cur.ClientCertificateAuthorities {
		patch.ClientCertificateAuthorities = adminapi.Some(canonicalBundle(*d.ClientCertificateAuthorities))
		changed = append(changed, "client_certificate_authorities")
	}
	return patch, changed
}

// mappingHeld is a subject mapping as the plan compares it, whichever level holds it.
type mappingHeld struct {
	ID, Issuer, Subject, ServiceAccount, Description string
}

// validateLevelMappings checks the subject mappings of an organization or platform document: an issuer by name.
func validateLevelMappings(v any) error {
	once := Once()
	for _, m := range v.([]SubjectMapping) {
		switch {
		case m.Issuer.Scope != "":
			return Invalidf("the issuer of a subject mapping of an organization or of the platform is a name: it has no scope")
		case m.Issuer.Name == "" || m.Subject == "" || m.ServiceAccount == "":
			return Invalidf("a subject mapping needs an issuer, a subject and a service_account")
		}
		if err := once("subject mapping", m.Issuer.Name+"/"+m.Subject); err != nil {
			return err
		}
	}
	return nil
}

// planLevelMappings plans the subject mappings of a level. A mapping has no update: a different service account or
// description is a conflict, and so is an issuer or service account that does not exist. issuers is the kind of Ref
// that holds the issuers of the level.
func planLevelMappings(p *Planner, docs []SubjectMapping, held []mappingHeld, issuers string,
	create func(ctx context.Context, c *adminapi.Client, issuer, subject, serviceAccount, description string) error) {
	have := map[string]mappingHeld{}
	for _, m := range held {
		have[m.Issuer+"\x00"+m.Subject] = m
	}
	docs = slices.Clone(docs)
	slices.SortFunc(docs, func(a, b SubjectMapping) int {
		return cmp.Or(cmp.Compare(a.Issuer.Name, b.Issuer.Name), cmp.Compare(a.Subject, b.Subject))
	})
	inDoc := map[string]bool{}
	for _, d := range docs {
		k := d.Issuer.Name + "\x00" + d.Subject
		inDoc[k] = true
		res := "subject_mapping " + d.Issuer.Name + " " + d.Subject
		if cur, ok := have[k]; ok {
			if d.ServiceAccount != cur.ServiceAccount || (d.Description != "" && d.Description != cur.Description) {
				p.Conflict(res, "a mapping cannot be changed: its service account and description are fixed when it is created")
			}
			continue
		}
		if _, known := p.Ref(issuers)[d.Issuer.Name]; !known {
			p.Conflict(res, "the issuer does not exist")
			continue
		}
		if _, known := p.Ref("serviceAccount")[d.ServiceAccount]; !known {
			p.Conflict(res, "the service account does not exist")
			continue
		}
		p.Create(res, func(ctx context.Context, c *adminapi.Client) error {
			iid := p.Ref(issuers)[d.Issuer.Name]
			if iid == "" {
				return errors.New("the issuer has no ID")
			}
			said := p.Ref("serviceAccount")[d.ServiceAccount]
			if said == "" {
				return errors.New("the service account has no ID")
			}
			return create(ctx, c, iid, d.Subject, said, d.Description)
		})
	}
	for _, k := range SortedKeys(have) {
		if !inDoc[k] {
			p.NotInDocument("subject_mapping " + have[k].Issuer + " " + have[k].Subject)
		}
	}
}

func exportLevelMappings(held []mappingHeld) (any, []string) {
	var out []SubjectMapping
	var left []string
	for _, m := range held {
		if m.Issuer == "" || m.ServiceAccount == "" {
			left = append(left, "a subject mapping whose issuer or service account is not known is not in the document")
			continue
		}
		out = append(out, SubjectMapping{Issuer: MappingIssuer{Name: m.Issuer}, Subject: m.Subject, ServiceAccount: m.ServiceAccount, Description: m.Description})
	}
	slices.SortFunc(out, func(a, b SubjectMapping) int {
		return cmp.Or(cmp.Compare(a.Issuer.Name, b.Issuer.Name), cmp.Compare(a.Subject, b.Subject))
	})
	return out, left
}

func exportIssuer(name string, h issuerHeld) TokenIssuer {
	return TokenIssuer{Name: name, Description: h.Description, Issuer: h.Issuer, Audience: h.Audience, JWKSURI: Ptr(h.JwksURI), Algorithms: NonEmptyStrings(Sorted(h.Algorithms)),
		SubjectClaim: h.SubjectClaim, RequiredClaims: Ptr(nonNilClaims(h.RequiredClaims)), Enabled: Ptr(h.Enabled),
		RequireCertificateBinding: bindingFlag(h.RequireCertificateBinding, h.ClientCertificateAuthorities), ClientCertificateAuthorities: bindingBundle(h.RequireCertificateBinding, h.ClientCertificateAuthorities)}
}

// ---- service accounts of an organization

func validateOrganizationAccounts(_ *Document, v any) error {
	return validateAccounts(v, authz.ScopeOrganization, "an organization service account")
}

func readOrganizationAccounts(ctx context.Context, c *adminapi.Client, st *State) error {
	as, err := Drain(func(cur string) ([]adminapi.OrganizationServiceAccount, string, error) {
		l, err := c.ListOrganizationServiceAccounts(ctx, adminapi.ListOrganizationServiceAccountsInput{Organization: st.Organization(), Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.NextCursor, nil
	})
	if err != nil {
		return err
	}
	st.Put(keyOrgServiceAccounts, as)
	return nil
}

func exportOrganizationAccounts(st *State) (any, []string) {
	var out []ServiceAccount
	for _, a := range StateGet[[]adminapi.OrganizationServiceAccount](st, keyOrgServiceAccounts) {
		out = append(out, ServiceAccount{Name: a.Name, Description: a.Description, Roles: NonEmptyStrings(Sorted(a.Roles))})
	}
	slices.SortFunc(out, func(a, b ServiceAccount) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

func planOrganizationAccounts(p *Planner, st *State, v any) error {
	org := st.Organization()
	var held []accountHeld
	for _, a := range StateGet[[]adminapi.OrganizationServiceAccount](st, keyOrgServiceAccounts) {
		held = append(held, accountHeld{a.ID, a.Name, a.Description, a.Roles})
	}
	planAccounts(p, v.([]ServiceAccount), held,
		func(ctx context.Context, c *adminapi.Client, a ServiceAccount) (string, error) {
			made, err := c.CreateOrganizationServiceAccount(ctx, adminapi.CreateOrganizationServiceAccountInput{Organization: org,
				Body: adminapi.OrganizationServiceAccountCreate{Name: a.Name, Description: a.Description, Roles: NonNilStrings(a.Roles)}})
			if err != nil {
				return "", err
			}
			return made.ID, nil
		},
		func(ctx context.Context, c *adminapi.Client, id string, description adminapi.Optional[string], roles adminapi.Optional[[]string]) error {
			_, err := c.UpdateOrganizationServiceAccount(ctx, adminapi.UpdateOrganizationServiceAccountInput{Organization: org, ServiceAccount: id,
				Body: adminapi.OrganizationServiceAccountUpdate{Description: description, Roles: roles}})
			return err
		})
	return nil
}

// ---- token issuers of an organization

func validateOrganizationIssuers(_ *Document, v any) error {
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

func readOrganizationIssuers(ctx context.Context, c *adminapi.Client, st *State) error {
	is, err := Drain(func(cur string) ([]adminapi.OrganizationIssuer, string, error) {
		l, err := c.ListOrganizationIssuers(ctx, adminapi.ListOrganizationIssuersInput{Organization: st.Organization(), Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.NextCursor, nil
	})
	if err != nil {
		return err
	}
	st.Put(keyOrgIssuers, is)
	return nil
}

func heldOrganizationIssuer(i adminapi.OrganizationIssuer) issuerHeld {
	return issuerHeld{Description: i.Description, Issuer: i.Issuer, Audience: i.Audience, JwksURI: i.JwksUri, SubjectClaim: i.SubjectClaim, ClientCertificateAuthorities: i.ClientCertificateAuthorities,
		Algorithms: i.Algorithms, RequiredClaims: i.RequiredClaims, Enabled: i.Enabled, RequireCertificateBinding: i.RequireCertificateBinding}
}

func exportOrganizationIssuers(st *State) (any, []string) {
	var out []TokenIssuer
	for _, i := range StateGet[[]adminapi.OrganizationIssuer](st, keyOrgIssuers) {
		out = append(out, exportIssuer(i.Name, heldOrganizationIssuer(i)))
	}
	slices.SortFunc(out, func(a, b TokenIssuer) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

// planOrganizationIssuers plans the token issuers of the organization. An issuer that mirrors one of v0.4 cannot be
// changed until the upgrade is complete: a difference is a conflict. Nothing is deleted.
func planOrganizationIssuers(p *Planner, st *State, v any) error {
	org := st.Organization()
	have := map[string]adminapi.OrganizationIssuer{}
	for _, i := range StateGet[[]adminapi.OrganizationIssuer](st, keyOrgIssuers) {
		have[i.Name] = i
		p.Ref("tokenIssuer")[i.Name] = i.ID
	}
	docs := slices.Clone(v.([]TokenIssuer))
	slices.SortFunc(docs, func(a, b TokenIssuer) int { return cmp.Compare(a.Name, b.Name) })
	inDoc := map[string]bool{}
	for _, d := range docs {
		inDoc[d.Name] = true
		res := "token_issuer " + d.Name
		cur, ok := have[d.Name]
		name := d.Name
		if !ok {
			p.Ref("tokenIssuer")[name] = "" // the plan creates it: a mapping may name it
			p.Create(res, func(ctx context.Context, c *adminapi.Client) error {
				made, err := c.CreateOrganizationIssuer(ctx, adminapi.CreateOrganizationIssuerInput{Organization: org, Body: adminapi.OrganizationIssuerCreate{Name: d.Name, Description: d.Description,
					Issuer: d.Issuer, Audience: d.Audience, JwksUri: deref(d.JWKSURI), Algorithms: d.Algorithms, SubjectClaim: d.SubjectClaim, RequiredClaims: deref(d.RequiredClaims),
					Enabled: deref(d.Enabled), RequireCertificateBinding: deref(d.RequireCertificateBinding), ClientCertificateAuthorities: canonicalDeref(d.ClientCertificateAuthorities)}})
				if err != nil {
					return err
				}
				p.Ref("tokenIssuer")[name] = made.ID
				return nil
			})
			continue
		}
		patch, changed := diffIssuer(d, heldOrganizationIssuer(cur))
		if len(changed) == 0 {
			continue
		}
		if cur.Legacy {
			p.Conflict(res, "the issuer mirrors an issuer of v0.4: it cannot be changed until the upgrade is complete")
			continue
		}
		id := cur.ID
		p.Update(res, Join(sortIssuerChanges(changed)), func(ctx context.Context, c *adminapi.Client) error {
			_, err := c.UpdateOrganizationIssuer(ctx, adminapi.UpdateOrganizationIssuerInput{Organization: org, Issuer: id, Body: adminapi.OrganizationIssuerUpdate{
				Description: patch.Description, Issuer: patch.Issuer, Audience: patch.Audience, JwksUri: patch.JwksUri, Algorithms: patch.Algorithms, SubjectClaim: patch.SubjectClaim,
				RequiredClaims: patch.RequiredClaims, Enabled: patch.Enabled, RequireCertificateBinding: patch.RequireCertificateBinding,
				ClientCertificateAuthorities: patch.ClientCertificateAuthorities}})
			return err
		})
	}
	for _, n := range SortedKeys(have) {
		if !inDoc[n] {
			p.NotInDocument("token_issuer " + n)
		}
	}
	return nil
}

// ---- subject mappings of an organization

func validateOrganizationMappings(_ *Document, v any) error { return validateLevelMappings(v) }

func readOrganizationMappings(ctx context.Context, c *adminapi.Client, st *State) error {
	ms, err := Drain(func(cur string) ([]adminapi.OrganizationSubjectMapping, string, error) {
		l, err := c.ListOrganizationSubjectMappings(ctx, adminapi.ListOrganizationSubjectMappingsInput{Organization: st.Organization(), Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.NextCursor, nil
	})
	if err != nil {
		return err
	}
	st.Put(keyOrgMappings, ms)
	return nil
}

func heldOrganizationMappings(st *State) []mappingHeld {
	var out []mappingHeld
	for _, m := range StateGet[[]adminapi.OrganizationSubjectMapping](st, keyOrgMappings) {
		out = append(out, mappingHeld{m.ID, m.Issuer.Name, m.Subject, m.ServiceAccount.Name, m.Description})
	}
	return out
}

func exportOrganizationMappings(st *State) (any, []string) {
	return exportLevelMappings(heldOrganizationMappings(st))
}

func planOrganizationMappings(p *Planner, st *State, v any) error {
	org := st.Organization()
	planLevelMappings(p, v.([]SubjectMapping), heldOrganizationMappings(st), "tokenIssuer",
		func(ctx context.Context, c *adminapi.Client, issuer, subject, serviceAccount, description string) error {
			_, err := c.CreateOrganizationSubjectMapping(ctx, adminapi.CreateOrganizationSubjectMappingInput{Organization: org, Body: adminapi.OrganizationSubjectMappingCreate{
				Issuer: issuer, Subject: subject, ServiceAccount: serviceAccount, Description: description}})
			return err
		})
	return nil
}

// ---- service accounts of the platform

func validatePlatformAccounts(_ *Document, v any) error {
	return validateAccounts(v, authz.ScopePlatform, "a platform service account")
}

func readPlatformAccounts(ctx context.Context, c *adminapi.Client, st *State) error {
	as, err := Drain(func(cur string) ([]adminapi.PlatformServiceAccount, string, error) {
		l, err := c.ListPlatformServiceAccounts(ctx, adminapi.ListPlatformServiceAccountsInput{Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.NextCursor, nil
	})
	if err != nil {
		return err
	}
	st.Put(keyPlatformAccounts, as)
	return nil
}

func exportPlatformAccounts(st *State) (any, []string) {
	var out []ServiceAccount
	for _, a := range StateGet[[]adminapi.PlatformServiceAccount](st, keyPlatformAccounts) {
		out = append(out, ServiceAccount{Name: a.Name, Description: a.Description, Roles: NonEmptyStrings(Sorted(a.Roles))})
	}
	slices.SortFunc(out, func(a, b ServiceAccount) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

func planPlatformAccounts(p *Planner, st *State, v any) error {
	var held []accountHeld
	for _, a := range StateGet[[]adminapi.PlatformServiceAccount](st, keyPlatformAccounts) {
		held = append(held, accountHeld{a.ID, a.Name, a.Description, a.Roles})
	}
	planAccounts(p, v.([]ServiceAccount), held,
		func(ctx context.Context, c *adminapi.Client, a ServiceAccount) (string, error) {
			made, err := c.CreatePlatformServiceAccount(ctx, adminapi.CreatePlatformServiceAccountInput{
				Body: adminapi.PlatformServiceAccountCreate{Name: a.Name, Description: a.Description, Roles: NonNilStrings(a.Roles)}})
			if err != nil {
				return "", err
			}
			return made.ID, nil
		},
		func(ctx context.Context, c *adminapi.Client, id string, description adminapi.Optional[string], roles adminapi.Optional[[]string]) error {
			_, err := c.UpdatePlatformServiceAccount(ctx, adminapi.UpdatePlatformServiceAccountInput{ServiceAccount: id,
				Body: adminapi.PlatformServiceAccountUpdate{Description: description, Roles: roles}})
			return err
		})
	return nil
}

// ---- subject mappings of the platform

func validatePlatformMappings(_ *Document, v any) error { return validateLevelMappings(v) }

func readPlatformMappings(ctx context.Context, c *adminapi.Client, st *State) error {
	ms, err := Drain(func(cur string) ([]adminapi.PlatformSubjectMapping, string, error) {
		l, err := c.ListPlatformSubjectMappings(ctx, adminapi.ListPlatformSubjectMappingsInput{Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.NextCursor, nil
	})
	if err != nil {
		return err
	}
	st.Put(keyPlatformMappings, ms)
	return nil
}

func heldPlatformMappings(st *State) []mappingHeld {
	var out []mappingHeld
	for _, m := range StateGet[[]adminapi.PlatformSubjectMapping](st, keyPlatformMappings) {
		out = append(out, mappingHeld{m.ID, m.Issuer.Name, m.Subject, m.ServiceAccount.Name, m.Description})
	}
	return out
}

func exportPlatformMappings(st *State) (any, []string) {
	return exportLevelMappings(heldPlatformMappings(st))
}

func planPlatformMappings(p *Planner, st *State, v any) error {
	planLevelMappings(p, v.([]SubjectMapping), heldPlatformMappings(st), "platformIssuer",
		func(ctx context.Context, c *adminapi.Client, issuer, subject, serviceAccount, description string) error {
			_, err := c.CreatePlatformSubjectMapping(ctx, adminapi.CreatePlatformSubjectMappingInput{Body: adminapi.PlatformSubjectMappingCreate{
				Issuer: issuer, Subject: subject, ServiceAccount: serviceAccount, Description: description}})
			return err
		})
	return nil
}
