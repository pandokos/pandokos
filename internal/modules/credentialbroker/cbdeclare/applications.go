package cbdeclare

// The OAuth applications in an organization's declarative document. The client secret has no place in it: an
// application is registered with it through the API, and a document holds what may be changed without it and without
// ending a consent.

import (
	"cmp"
	"context"
	"maps"
	"slices"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/application"
)

// The place of the member in an organization document and of its step in a plan: after the kernel's members.
const (
	orderApplications = 90
	stepApplications  = 90
)

// What the plan says of a change that a document does not make.
const (
	applicationMissing      = "register it with its client secret first (organization oauth-application set)"
	applicationEndsConsents = "the change ends every consent given through the application"
	applicationNeedsSecret  = " and needs the client secret again"
	applicationByHand       = "; make it with organization oauth-application set"
)

const applicationsKey = "credential-broker/applications"

// OAuthApplication is an entry of the member oauth_applications: the members of a registration but the client secret.
// client_auth left out means basic, enabled left out means true, description and revocation_url left out mean empty.
type OAuthApplication struct {
	Name                string            `yaml:"name"`
	Description         string            `yaml:"description,omitempty"`
	BaseURL             string            `yaml:"base_url"`
	AuthorizationURL    string            `yaml:"authorization_url"`
	TokenURL            string            `yaml:"token_url"`
	RevocationURL       string            `yaml:"revocation_url,omitempty"`
	ClientID            string            `yaml:"client_id"`
	ClientAuth          string            `yaml:"client_auth,omitempty"`
	Scopes              []string          `yaml:"scopes,omitempty"`
	AuthorizationParams map[string]string `yaml:"authorization_params,omitempty"`
	Enabled             *bool             `yaml:"enabled,omitempty"`
}

// canonical is the entry as the server stores it, or the rule it breaks.
func (a OAuthApplication) canonical() (application.Application, error) {
	return application.Application{Name: a.Name, Description: a.Description, BaseURL: a.BaseURL,
		AuthorizationURL: a.AuthorizationURL, TokenURL: a.TokenURL, RevocationURL: a.RevocationURL, ClientID: a.ClientID,
		ClientAuth: a.ClientAuth, Scopes: a.Scopes, AuthorizationParams: a.AuthorizationParams,
		Enabled: a.Enabled == nil || *a.Enabled}.Canonical()
}

func applicationsSection() declare.Section {
	return declare.Section{Key: "oauth_applications", Kind: declare.KindOrganization, Order: orderApplications,
		New: func() any { return new([]OAuthApplication) }, Validate: validateApplications, Read: readApplications,
		Export: exportApplications, Steps: []declare.Step{{Order: stepApplications, Plan: planApplications}}}
}

func validateApplications(_ *declare.Document, v any) error {
	once := declare.Once()
	for _, a := range v.([]OAuthApplication) {
		if a.Name == "" {
			return declare.Invalidf("an OAuth application has no name")
		}
		if err := once("oauth_application", a.Name); err != nil {
			return err
		}
		if _, err := a.canonical(); err != nil {
			return declare.Invalidf("oauth_application %s: %v", a.Name, err)
		}
	}
	return nil
}

func readApplications(ctx context.Context, c *adminapi.Client, st *declare.State) error {
	l, err := c.ListOrganizationOAuthApplications(ctx, adminapi.ListOrganizationOAuthApplicationsInput{Organization: st.Organization()})
	if err != nil {
		return err
	}
	st.Put(applicationsKey, l.Items)
	return nil
}

func sortedApplications(st *declare.State) []adminapi.OrganizationOAuthApplication {
	all := slices.Clone(declare.StateGet[[]adminapi.OrganizationOAuthApplication](st, applicationsKey))
	slices.SortFunc(all, func(a, b adminapi.OrganizationOAuthApplication) int { return cmp.Compare(a.Name, b.Name) })
	return all
}

func exportApplications(st *declare.State) (any, []string) {
	var out []OAuthApplication
	var leftOut []string
	for _, a := range sortedApplications(st) {
		out = append(out, OAuthApplication{Name: a.Name, Description: a.Description, BaseURL: a.BaseURL,
			AuthorizationURL: a.AuthorizationURL, TokenURL: a.TokenURL, RevocationURL: a.RevocationURL, ClientID: a.ClientID,
			ClientAuth: string(a.ClientAuth), Scopes: declare.NonEmptyStrings(a.Scopes), AuthorizationParams: a.AuthorizationParams,
			Enabled: declare.Ptr(a.Enabled)})
		leftOut = append(leftOut, "oauth_application "+a.Name+": client secret")
	}
	return out, leftOut
}

// planApplications updates the applications that differ in what neither needs the secret nor ends a consent. An
// application that the cell does not have, and a change that ends the consents of every tenant at once, are conflicts:
// a person makes them. No application is deleted.
func planApplications(p *declare.Planner, st *declare.State, v any) error {
	org := p.Target.Organization
	have := map[string]adminapi.OrganizationOAuthApplication{}
	for _, a := range sortedApplications(st) {
		have[a.Name] = a
	}
	wanted := slices.Clone(v.([]OAuthApplication))
	slices.SortFunc(wanted, func(a, b OAuthApplication) int { return cmp.Compare(a.Name, b.Name) })
	seen := map[string]bool{}
	for _, w := range wanted {
		seen[w.Name] = true
		res := "oauth_application " + w.Name
		cur, ok := have[w.Name]
		if !ok {
			p.Conflict(res, applicationMissing)
			continue
		}
		want, err := w.canonical()
		if err != nil {
			return declare.Invalidf("oauth_application %s: %v", w.Name, err)
		}
		held := application.Application{Name: cur.Name, Description: cur.Description, BaseURL: cur.BaseURL,
			AuthorizationURL: cur.AuthorizationURL, TokenURL: cur.TokenURL, RevocationURL: cur.RevocationURL, ClientID: cur.ClientID,
			ClientAuth: string(cur.ClientAuth), Scopes: cur.Scopes, AuthorizationParams: cur.AuthorizationParams, Enabled: cur.Enabled}
		if held.VersionChanged(want) {
			what := applicationEndsConsents
			if held.SecretMoved(want) {
				what += applicationNeedsSecret
			}
			p.Conflict(res, what+applicationByHand)
			continue
		}
		var changed []string
		if want.Description != held.Description {
			changed = append(changed, "description")
		}
		if want.ClientAuth != held.ClientAuth {
			changed = append(changed, "client_auth")
		}
		if !maps.Equal(want.AuthorizationParams, held.AuthorizationParams) {
			changed = append(changed, "authorization_params")
		}
		if want.Enabled != held.Enabled {
			changed = append(changed, "enabled")
		}
		if len(changed) == 0 {
			continue
		}
		// Every member, and no client secret: the stored one and the consents are kept.
		body := adminapi.OrganizationOAuthApplicationPut{Description: want.Description, BaseURL: want.BaseURL,
			AuthorizationURL: want.AuthorizationURL, TokenURL: want.TokenURL, RevocationURL: want.RevocationURL,
			ClientID: want.ClientID, ClientAuth: adminapi.ConnectionClientAuth(want.ClientAuth), Scopes: want.Scopes,
			AuthorizationParams: want.AuthorizationParams, Enabled: want.Enabled}
		name := w.Name
		p.Update(res, declare.Join(changed), func(ctx context.Context, c *adminapi.Client) error {
			_, err := c.PutOrganizationOAuthApplication(ctx, adminapi.PutOrganizationOAuthApplicationInput{Organization: org, Name: name, Body: body})
			return err
		})
	}
	for _, n := range declare.SortedKeys(have) {
		if !seen[n] {
			p.NotInDocument("oauth_application " + n)
		}
	}
	return nil
}
