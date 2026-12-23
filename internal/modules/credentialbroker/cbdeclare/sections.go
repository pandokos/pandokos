// Package cbdeclare is the credential broker's part of a declarative document: the member connections of a
// tenant document and the member oauth_applications of an organization document, how they are validated, read,
// planned and exported. It works through the generated client only,
// and a document never holds a secret.
package cbdeclare

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
)

// The place of the member in a tenant document and of its step in a plan: after the kernel's service accounts,
// which the access lists name.
const (
	orderConnections = 110
	stepConnections  = 110
)

// maxAccounts is the length of the access list that the API accepts.
const maxAccounts = 200

// Connection is an entry of the member connections: the members of a creation. A member left out leaves what the
// connection has; a description stated empty clears it. An entry whose base_url is http states private: true. An
// entry of type oauth2_authorization_code states neither: its base address is the application's.
type Connection struct {
	Name        string  `yaml:"name"`
	Description *string `yaml:"description,omitempty"`
	BaseURL     string  `yaml:"base_url,omitempty"`
	Private     *bool   `yaml:"private,omitempty"`
	Enabled     *bool   `yaml:"enabled,omitempty"`
	Scheme      Scheme  `yaml:"scheme"`
	Access      *Access `yaml:"access,omitempty"`
}

// Scheme is how the credential of a connection is presented.
type Scheme struct {
	Type       string `yaml:"type"`
	HeaderName string `yaml:"header_name,omitempty"`
	Username   string `yaml:"username,omitempty"`

	// oauth2_client_credentials; the client secret has no place in a document.
	TokenURL   string   `yaml:"token_url,omitempty"`
	ClientID   string   `yaml:"client_id,omitempty"`
	ClientAuth string   `yaml:"client_auth,omitempty"`
	Scopes     []string `yaml:"scopes,omitempty"`

	// oauth2_authorization_code: the name of an application of the organization; a consent has no place in a
	// document.
	Application string `yaml:"application,omitempty"`
}

// Access says which service accounts may use a connection, by name.
type Access struct {
	All             bool     `yaml:"all"`
	ServiceAccounts []string `yaml:"service_accounts,omitempty"`
}

// Sections are the members of a document that the credential broker owns.
func Sections() []declare.Section {
	return []declare.Section{
		{Key: "connections", Kind: declare.KindTenant, Order: orderConnections, New: func() any { return new([]Connection) },
			Validate: validate, Read: read, Export: export,
			Steps: []declare.Step{{Order: stepConnections, Plan: plan}}},
		applicationsSection(),
	}
}

// canonical is the scheme as the server stores it, or the rule it breaks.
func (s Scheme) canonical(private bool) (connection.Scheme, error) {
	return connection.Scheme{Type: connection.SchemeType(s.Type), HeaderName: s.HeaderName, Username: s.Username,
		TokenURL: s.TokenURL, ClientID: s.ClientID, ClientAuth: s.ClientAuth, Scopes: s.Scopes, Application: s.Application}.Canonical(private)
}

func (s Scheme) request() adminapi.ConnectionScheme {
	return adminapi.ConnectionScheme{Type: adminapi.ConnectionSchemeType(s.Type), HeaderName: s.HeaderName, Username: s.Username,
		TokenURL: s.TokenURL, ClientID: s.ClientID, ClientAuth: adminapi.ConnectionClientAuth(s.ClientAuth), Scopes: s.Scopes,
		Application: s.Application}
}

// schemeOf is the scheme of a connection as the administration returns it.
func schemeOf(s adminapi.ConnectionScheme) Scheme {
	return Scheme{Type: string(s.Type), HeaderName: s.HeaderName, Username: s.Username,
		TokenURL: s.TokenURL, ClientID: s.ClientID, ClientAuth: string(s.ClientAuth), Scopes: s.Scopes, Application: s.Application}
}

// ofApplication reports whether a scheme type is that of a connection of an application.
func ofApplication(schemeType string) bool {
	return schemeType == connection.TypeOAuth2AuthorizationCode
}

// entryBase is the base address of an entry as the rules compare it: a connection of an
// application has none of its own.
func entryBase(schemeType, baseURL string, private bool) (string, error) {
	if !ofApplication(schemeType) {
		return connection.CanonicalBaseURL(baseURL, private)
	}
	var stated *string
	if baseURL != "" {
		stated = &baseURL
	}
	return "", connection.CheckApplicationConnection(stated, private)
}

func (a Access) request() adminapi.ConnectionAccess {
	return adminapi.ConnectionAccess{All: a.All, ServiceAccounts: declare.NonNilStrings(declare.Sorted(a.ServiceAccounts))}
}

// validate applies the rules of the shape of a connection. Whether an address may be reached depends on the
// private networks of the installation, which only the server knows.
func validate(_ *declare.Document, v any) error {
	once := declare.Once()
	for _, c := range v.([]Connection) {
		if c.Name == "" {
			return declare.Invalidf("a connection has no name")
		}
		if err := once("connection", c.Name); err != nil {
			return err
		}
		_, schemeErr := c.Scheme.canonical(c.Private != nil && *c.Private)
		_, baseErr := entryBase(c.Scheme.Type, c.BaseURL, c.Private != nil && *c.Private)
		if baseErr != nil && c.Private == nil && strings.HasPrefix(strings.ToLower(c.BaseURL), "http://") {
			return declare.Invalidf("connection %s: base_url is http: state private: true", c.Name)
		}
		for _, err := range []error{connection.CheckName(c.Name), connection.CheckDescription(description(c)), baseErr, schemeErr} {
			if err != nil {
				return declare.Invalidf("connection %s: %v", c.Name, err)
			}
		}
		if err := validateAccess(c); err != nil {
			return err
		}
	}
	return nil
}

func validateAccess(c Connection) error {
	if c.Access == nil {
		return nil
	}
	names := c.Access.ServiceAccounts
	switch {
	case c.Access.All && len(names) > 0:
		return declare.Invalidf("connection %s: access.service_accounts must be empty when all is true", c.Name)
	case len(names) > maxAccounts:
		return declare.Invalidf("connection %s: access.service_accounts has more than %d names", c.Name, maxAccounts)
	case len(slices.Compact(declare.Sorted(names))) != len(names) || slices.Contains(names, ""):
		return declare.Invalidf("connection %s: access.service_accounts must hold distinct names", c.Name)
	}
	return nil
}

// description is the one that the entry states, empty when it states none.
func description(c Connection) string {
	if c.Description == nil {
		return ""
	}
	return *c.Description
}

const stateKey = "credential-broker"

func read(ctx context.Context, c *adminapi.Client, st *declare.State) error {
	id := st.Tenant()
	all, err := declare.Drain(func(cur string) ([]adminapi.Connection, string, error) {
		l, err := c.ListConnections(ctx, adminapi.ListConnectionsInput{Tenant: id, Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.NextCursor, nil
	})
	if err != nil {
		return err
	}
	st.Put(stateKey, all)
	return nil
}

func export(st *declare.State) (any, []string) {
	var out []Connection
	var leftOut []string
	all := slices.Clone(declare.StateGet[[]adminapi.Connection](st, stateKey))
	slices.SortFunc(all, func(a, b adminapi.Connection) int { return cmp.Compare(a.Name, b.Name) })
	for _, c := range all {
		out = append(out, Connection{
			Name: c.Name, Description: stated(c.Description), BaseURL: ownBase(c), Private: declare.Ptr(c.Private), Enabled: declare.Ptr(c.Enabled),
			Scheme: schemeOf(c.Scheme),
			Access: &Access{All: c.Access.All, ServiceAccounts: declare.NonEmptyStrings(declare.Sorted(c.Access.ServiceAccounts))},
		})
		if c.Credential != nil {
			leftOut = append(leftOut, "connection "+c.Name+": credential")
		}
		if consented(c) {
			leftOut = append(leftOut, "connection "+c.Name+": consent")
		}
	}
	return out, leftOut
}

// ownBase is the base address that a document states of a connection.
func ownBase(c adminapi.Connection) string {
	if ofApplication(string(c.Scheme.Type)) {
		return ""
	}
	return c.BaseURL
}

// consented reports whether a person consented for a connection and what was obtained is still held.
func consented(c adminapi.Connection) bool { return c.Grant != nil && c.Grant.ConsentedAt != nil }

// stated is the description as an export writes it: left out when there is none.
func stated(d string) *string {
	if d == "" {
		return nil
	}
	return &d
}

// stoppedBy names who stopped a connection from outside its tenant, as the plan says it.
func stoppedBy(by adminapi.ConnectionStopper) string {
	if by == adminapi.ConnectionStopperOrganization {
		return "its organization"
	}
	return "the platform"
}

// plan creates what is missing and updates what differs. It never deletes a connection, and an update that would
// discard a stored credential or a consent is a conflict: applying a document never destroys what a person must give again. A
// token the broker obtained is not such a thing: it is obtained again at the next call.
func plan(p *declare.Planner, st *declare.State, v any) error {
	id := p.Target.Tenant
	have := map[string]adminapi.Connection{}
	for _, c := range declare.StateGet[[]adminapi.Connection](st, stateKey) {
		have[c.Name] = c
	}
	wanted := slices.Clone(v.([]Connection))
	slices.SortFunc(wanted, func(a, b Connection) int { return cmp.Compare(a.Name, b.Name) })
	seen := map[string]bool{}
	for _, w := range wanted {
		seen[w.Name] = true
		res := "connection " + w.Name
		cur, ok := have[w.Name]
		if !ok {
			p.Create(res, create(id, w))
			continue
		}
		body, changed, discarding, discard, err := differences(w, cur)
		if err != nil {
			return err
		}
		switch {
		// Undoing a stop from outside is a decision a person takes, not a side effect of an apply.
		case cur.Stopped != nil && (w.Enabled == nil || *w.Enabled):
			p.Conflict(res, "the connection was disabled by "+stoppedBy(cur.Stopped.By)+": enable it with connection update")
		case discard.Credential && cur.Credential != nil:
			p.Conflict(res, "changing "+declare.Join(discarding)+" discards the stored credential: revoke it first")
		case discard.Grant && consented(cur):
			p.Conflict(res, "changing "+declare.Join(discarding)+" discards the consent: revoke it first")
		case len(changed) > 0:
			name := w.Name
			p.Update(res, declare.Join(changed), func(ctx context.Context, c *adminapi.Client) error {
				_, err := c.UpdateConnection(ctx, adminapi.UpdateConnectionInput{Tenant: id, Connection: name, Body: body})
				return err
			})
		}
	}
	for _, n := range declare.SortedKeys(have) {
		if !seen[n] {
			p.NotInDocument("connection " + n)
		}
	}
	return nil
}

func create(tenant string, w Connection) declare.Call {
	return func(ctx context.Context, c *adminapi.Client) error {
		body := adminapi.ConnectionCreate{
			Name: w.Name, Description: description(w), BaseURL: w.BaseURL, Private: w.Private != nil && *w.Private,
			Enabled: w.Enabled == nil || *w.Enabled, Scheme: w.Scheme.request(),
		}
		if w.Access != nil {
			body.Access = declare.Ptr(w.Access.request())
		}
		_, err := c.CreateConnection(ctx, adminapi.CreateConnectionInput{Tenant: tenant, Body: body})
		return err
	}
}

// differences returns the update that makes cur what w says, the members it changes and, among them, those that
// say where and how the credential is sent, with what a change of them discards.
func differences(w Connection, cur adminapi.Connection) (body adminapi.ConnectionUpdate, changed, destination []string,
	discard connection.Discard, err error) {
	private := cur.Private
	if w.Private != nil {
		private = *w.Private
	}
	base, err := entryBase(w.Scheme.Type, w.BaseURL, private)
	if err != nil {
		return body, nil, nil, discard, declare.Invalidf("connection %s: %v", w.Name, err)
	}
	scheme, err := w.Scheme.canonical(private)
	if err != nil {
		return body, nil, nil, discard, declare.Invalidf("connection %s: %v", w.Name, err)
	}
	held := schemeOf(cur.Scheme)
	curScheme := connection.Scheme{Type: connection.SchemeType(held.Type), HeaderName: held.HeaderName, Username: held.Username,
		TokenURL: held.TokenURL, ClientID: held.ClientID, ClientAuth: held.ClientAuth, Scopes: held.Scopes, Application: held.Application}
	curBase := ownBase(cur)
	discard = connection.DiscardOf(curBase, cur.Private, curScheme, base, private, scheme)
	if base != curBase && base != "" {
		body.BaseURL = adminapi.Some(base)
		destination = append(destination, "base_url")
	}
	if private != cur.Private {
		body.Private = adminapi.Some(private)
		destination = append(destination, "private")
	}
	if !scheme.Equal(curScheme) {
		body.Scheme = adminapi.Some(w.Scheme.request())
		destination = append(destination, "scheme")
	}
	changed = slices.Clone(destination)
	if w.Description != nil && *w.Description != cur.Description {
		body.Description = adminapi.Some(*w.Description)
		changed = append(changed, "description")
	}
	if w.Enabled != nil && *w.Enabled != cur.Enabled {
		body.Enabled = adminapi.Some(*w.Enabled)
		changed = append(changed, "enabled")
	}
	if w.Access != nil && (w.Access.All != cur.Access.All || !declare.SameSet(w.Access.ServiceAccounts, cur.Access.ServiceAccounts)) {
		body.Access = adminapi.Some(w.Access.request())
		changed = append(changed, "access")
	}
	return body, changed, destination, discard, nil
}
