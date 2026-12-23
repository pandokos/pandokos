package cli

import (
	"flag"
	"strings"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

func init() { commands = append(commands, connectionCommands...) }

// connectionFlags are the members that a connection is created and changed with.
type connectionFlags struct {
	description, baseURL, scheme, header, username string
	tokenURL, clientID, clientAuth                 string
	private, disabled, allAccounts, noAccounts     bool
	application                                    string
	accounts, scopes                               multi
}

func (c *connectionFlags) register(fs *flag.FlagSet) {
	fs.StringVar(&c.description, "description", "", "description")
	fs.StringVar(&c.baseURL, "base-url", "", "address of the API")
	fs.StringVar(&c.scheme, "scheme", "", "how the credential is presented: api_key_header, bearer, basic, oauth2_client_credentials or oauth2_authorization_code")
	fs.StringVar(&c.application, "application", "", "OAuth application of the organization, of the oauth2_authorization_code scheme")
	fs.StringVar(&c.header, "header-name", "", "header of the api_key_header scheme")
	fs.StringVar(&c.username, "username", "", "username of the basic scheme")
	fs.StringVar(&c.tokenURL, "token-url", "", "token endpoint of the oauth2_client_credentials scheme")
	fs.StringVar(&c.clientID, "client-id", "", "client identifier of the oauth2_client_credentials scheme")
	fs.StringVar(&c.clientAuth, "client-auth", "", "how the client presents itself to the token endpoint: basic (default) or post")
	fs.Var(&c.scopes, "scope", "scope to ask for with the oauth2_client_credentials scheme (repeatable)")
	fs.BoolVar(&c.private, "private", false, "the address is in a private network")
	fs.BoolVar(&c.disabled, "disabled", false, "the connection takes no call")
	fs.BoolVar(&c.allAccounts, "all-service-accounts", false, "admit every service account")
	fs.Var(&c.accounts, "service-account", "name of a service account to admit (repeatable; replaces the list)")
}

func (c *connectionFlags) schemeOf() adminapi.ConnectionScheme {
	return adminapi.ConnectionScheme{Type: adminapi.ConnectionSchemeType(c.scheme), HeaderName: c.header, Username: c.username,
		TokenURL: c.tokenURL, ClientID: c.clientID, ClientAuth: adminapi.ConnectionClientAuth(c.clientAuth), Scopes: c.scopes, Application: c.application}
}

// access is the access that the flags ask for, nil when they say nothing of it.
func (c *connectionFlags) access() (*adminapi.ConnectionAccess, error) {
	given := 0
	for _, on := range []bool{c.allAccounts, c.noAccounts, len(c.accounts) > 0} {
		if on {
			given++
		}
	}
	if given > 1 {
		return nil, usagef("--all-service-accounts, --service-account and --no-service-accounts exclude one another")
	}
	if given == 0 {
		return nil, nil //nolint:nilnil // the flags were not given
	}
	return &adminapi.ConnectionAccess{All: c.allAccounts, ServiceAccounts: append([]string{}, c.accounts...)}, nil
}

// connectionTarget parses the flags and the name of a command on one connection, and resolves the tenant.
func (a *app) connectionTarget(fs *flag.FlagSet, args []string) (tenantID, name string, err error) {
	tenantFlag := fs.String("tenant", "", "tenant ID or name")
	pos, err := parse(fs, args, 1)
	if err != nil {
		return "", "", err
	}
	if err := a.connect(); err != nil {
		return "", "", err
	}
	tid, err := a.resolveTenant(*tenantFlag)
	if err != nil {
		return "", "", err
	}
	return tid, pos[0], nil
}

var connectionCommands = []command{
	{[]string{"connection", "list"}, "listConnections", func(a *app, args []string) error {
		fs := a.flags("connection list")
		tenantFlag := fs.String("tenant", "", "tenant ID or name")
		status := fs.String("status", "", "only connections in this status")
		var l listFlags
		fs.StringVar(&l.sort, "sort", "", "order of the items")
		fs.StringVar(&l.cursor, "cursor", "", "the next_cursor of the previous page")
		fs.IntVar(&l.limit, "limit", 0, "page size")
		fs.BoolVar(&l.all, "all", false, "follow the cursors to the end")
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		tid, err := a.resolveTenant(*tenantFlag)
		if err != nil {
			return err
		}
		return a.paged(&l, func(cursor string) ([]any, string, error) {
			out, err := a.client.ListConnections(a.ctx, adminapi.ListConnectionsInput{Tenant: tid, Status: adminapi.ConnectionStatus(*status), Sort: adminapi.NamedSort(l.sort), Limit: l.limit, Cursor: cursor})
			if err != nil {
				return nil, "", err
			}
			return toAny(out.Items), out.NextCursor, nil
		}, func(items []any) any { return map[string]any{"items": items} })
	}},

	{[]string{"connection", "get"}, "getConnection", func(a *app, args []string) error {
		tid, name, err := a.connectionTarget(a.flags("connection get"), args)
		if err != nil {
			return err
		}
		c, err := a.client.GetConnection(a.ctx, adminapi.GetConnectionInput{Tenant: tid, Connection: name})
		if err != nil {
			return err
		}
		return a.printResource(c)
	}},

	{[]string{"connection", "create"}, "createConnection", func(a *app, args []string) error {
		fs := a.flags("connection create")
		tenantFlag := fs.String("tenant", "", "tenant ID or name")
		var f connectionFlags
		f.register(fs)
		pos, err := parse(fs, args, 1)
		if err != nil {
			return err
		}
		// An application gives the base address of its connections.
		if f.scheme == "" || (f.baseURL == "" && f.scheme != string(adminapi.ConnectionSchemeTypeOauth2AuthorizationCode)) {
			return usagef("connection create needs --scheme, and --base-url unless the scheme is oauth2_authorization_code")
		}
		access, err := f.access()
		if err != nil {
			return err
		}
		if err := a.connect(); err != nil {
			return err
		}
		tid, err := a.resolveTenant(*tenantFlag)
		if err != nil {
			return err
		}
		c, err := a.client.CreateConnection(a.ctx, adminapi.CreateConnectionInput{Tenant: tid, Body: adminapi.ConnectionCreate{
			Name: pos[0], Description: f.description, BaseURL: f.baseURL, Private: f.private, Enabled: !f.disabled, Scheme: f.schemeOf(), Access: access}})
		if err != nil {
			return err
		}
		return a.printResource(c)
	}},

	{[]string{"connection", "update"}, "updateConnection", func(a *app, args []string) error {
		fs := a.flags("connection update")
		tenantFlag := fs.String("tenant", "", "tenant ID or name")
		var f connectionFlags
		f.register(fs)
		fs.BoolVar(&f.noAccounts, "no-service-accounts", false, "admit no service account")
		pos, err := parse(fs, args, 1)
		if err != nil {
			return err
		}
		var body adminapi.ConnectionUpdate
		if given(fs, "description") {
			body.Description = adminapi.Some(f.description) // an empty description clears it
		}
		body.BaseURL = nonEmpty(f.baseURL)
		if given(fs, "private") {
			body.Private = adminapi.Some(f.private)
		}
		if given(fs, "disabled") {
			body.Enabled = adminapi.Some(!f.disabled) // --disabled=false enables
		}
		if f.scheme != "" {
			body.Scheme = adminapi.Some(f.schemeOf())
		} else if f.header != "" || f.username != "" || f.tokenURL != "" || f.clientID != "" || f.clientAuth != "" || len(f.scopes) > 0 || f.application != "" {
			return usagef("--header-name, --username, --token-url, --client-id, --client-auth, --scope and --application go with --scheme")
		}
		access, err := f.access()
		if err != nil {
			return err
		}
		if access != nil {
			body.Access = adminapi.Some(*access)
		}
		if !body.Description.Set && !body.BaseURL.Set && !body.Private.Set && !body.Enabled.Set && !body.Scheme.Set && !body.Access.Set {
			return usagef("connection update needs a member to change")
		}
		if err := a.connect(); err != nil {
			return err
		}
		tid, err := a.resolveTenant(*tenantFlag)
		if err != nil {
			return err
		}
		c, err := a.client.UpdateConnection(a.ctx, adminapi.UpdateConnectionInput{Tenant: tid, Connection: pos[0], Body: body})
		if err != nil {
			return err
		}
		return a.printResource(c)
	}},

	{[]string{"connection", "delete"}, "deleteConnection", func(a *app, args []string) error {
		tid, name, err := a.connectionTarget(a.flags("connection delete"), args)
		if err != nil {
			return err
		}
		c, err := a.client.DeleteConnection(a.ctx, adminapi.DeleteConnectionInput{Tenant: tid, Connection: name})
		if err != nil {
			return err
		}
		return a.printResource(c)
	}},

	{[]string{"connection", "set-credential"}, "writeConnectionCredential", func(a *app, args []string) error {
		fs := a.flags("connection set-credential")
		tenantFlag := fs.String("tenant", "", "tenant ID or name")
		secretFile := fs.String("secret-file", "", "file with the credential of the external API (required)")
		pos, err := parse(fs, args, 1)
		if err != nil {
			return err
		}
		sec, err := readSecretFile(*secretFile)
		if err != nil {
			return err
		}
		if err := a.connect(); err != nil {
			return err
		}
		tid, err := a.resolveTenant(*tenantFlag)
		if err != nil {
			return err
		}
		c, err := a.client.WriteConnectionCredential(a.ctx, adminapi.WriteConnectionCredentialInput{Tenant: tid, Connection: pos[0],
			Body: adminapi.ConnectionSecret{Secret: sec.Reveal()}}) // the request body is the one place where the secret is revealed
		if err != nil {
			return err
		}
		return a.printResource(c)
	}},

	{[]string{"connection", "revoke-credential"}, "revokeConnectionCredential", func(a *app, args []string) error {
		tid, name, err := a.connectionTarget(a.flags("connection revoke-credential"), args)
		if err != nil {
			return err
		}
		c, err := a.client.RevokeConnectionCredential(a.ctx, adminapi.RevokeConnectionCredentialInput{Tenant: tid, Connection: name})
		if err != nil {
			return err
		}
		return a.printResource(c)
	}},

	{[]string{"connection", "consent"}, "startConnectionConsent", func(a *app, args []string) error {
		fs := a.flags("connection consent")
		returnURL := fs.String("return-url", "", "where the browser goes when the consent ends (https, or http with a loopback host)")
		tid, name, err := a.connectionTarget(fs, args)
		if err != nil {
			return err
		}
		c, err := a.client.StartConnectionConsent(a.ctx, adminapi.StartConnectionConsentInput{Tenant: tid, Connection: name,
			Body: adminapi.ConnectionConsentStart{ReturnURL: *returnURL}})
		if err != nil {
			return err
		}
		return a.printResource(c)
	}},

	{[]string{"connection", "revoke-consent"}, "revokeConnectionConsent", func(a *app, args []string) error {
		tid, name, err := a.connectionTarget(a.flags("connection revoke-consent"), args)
		if err != nil {
			return err
		}
		c, err := a.client.RevokeConnectionConsent(a.ctx, adminapi.RevokeConnectionConsentInput{Tenant: tid, Connection: name})
		if err != nil {
			return err
		}
		return a.printResource(c)
	}},

	{[]string{"connection", "applications"}, "listTenantOAuthApplications", func(a *app, args []string) error {
		fs := a.flags("connection applications")
		tenantFlag := fs.String("tenant", "", "tenant ID or name")
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		tid, err := a.resolveTenant(*tenantFlag)
		if err != nil {
			return err
		}
		l, err := a.client.ListTenantOAuthApplications(a.ctx, adminapi.ListTenantOAuthApplicationsInput{Tenant: tid})
		if err != nil {
			return err
		}
		return a.printResource(l)
	}},
}

func init() { commands = append(commands, oauthApplicationCommands...) }

// oauthApplicationCommands are the commands of an organization on its OAuth applications.
var oauthApplicationCommands = []command{
	{[]string{"organization", "oauth-application", "list"}, "listOrganizationOAuthApplications", func(a *app, args []string) error {
		fs := a.flags("organization oauth-application list")
		pos, err := a.begin(fs, args, 1)
		if err != nil {
			return err
		}
		l, err := a.client.ListOrganizationOAuthApplications(a.ctx, adminapi.ListOrganizationOAuthApplicationsInput{Organization: pos[0]})
		if err != nil {
			return err
		}
		return a.printResource(l)
	}},

	{[]string{"organization", "oauth-application", "get"}, "getOrganizationOAuthApplication", func(a *app, args []string) error {
		fs := a.flags("organization oauth-application get")
		pos, err := a.begin(fs, args, 2)
		if err != nil {
			return err
		}
		p, err := a.client.GetOrganizationOAuthApplication(a.ctx, adminapi.GetOrganizationOAuthApplicationInput{Organization: pos[0], Name: pos[1]})
		if err != nil {
			return err
		}
		return a.printResource(p)
	}},

	{[]string{"organization", "oauth-application", "set"}, "putOrganizationOAuthApplication", func(a *app, args []string) error {
		fs := a.flags("organization oauth-application set")
		description := fs.String("description", "", "description")
		baseURL := fs.String("base-url", "", "address of the API (required)")
		authorizationURL := fs.String("authorization-url", "", "where a person consents (required)")
		tokenURL := fs.String("token-url", "", "token endpoint (required)")
		revocationURL := fs.String("revocation-url", "", "revocation endpoint, when the service has one")
		clientID := fs.String("client-id", "", "client identifier registered at the service (required)")
		secretFile := fs.String("client-secret-file", "", "file with the client secret, - for standard input (required the first time; left out, the secret is kept)")
		clientAuth := fs.String("client-auth", "", "how the client presents itself to the token endpoint: basic (default) or post")
		var scopes, params repeated
		fs.Var(&scopes, "scope", "scope to ask of the person (repeatable)")
		fs.Var(&params, "param", "further parameter of the authorization address, name=value (repeatable)")
		disabled := fs.Bool("disabled", false, "the application takes no consent and no call")
		pos, err := parse(fs, args, 2)
		if err != nil {
			return err
		}
		if *baseURL == "" || *authorizationURL == "" || *tokenURL == "" || *clientID == "" {
			return usagef("organization oauth-application set needs --base-url, --authorization-url, --token-url and --client-id")
		}
		body := adminapi.OrganizationOAuthApplicationPut{Description: *description, BaseURL: *baseURL, AuthorizationURL: *authorizationURL,
			TokenURL: *tokenURL, RevocationURL: *revocationURL, ClientID: *clientID, ClientAuth: adminapi.ConnectionClientAuth(*clientAuth),
			Scopes: scopes, Enabled: !*disabled}
		for _, p := range params {
			name, value, ok := strings.Cut(p, "=")
			if !ok || name == "" {
				return usagef("--param takes name=value")
			}
			if body.AuthorizationParams == nil {
				body.AuthorizationParams = map[string]string{}
			}
			body.AuthorizationParams[name] = value
		}
		if *secretFile != "" {
			if body.ClientSecret, err = readSigninSecret(*secretFile); err != nil {
				return err
			}
		}
		if err := a.connect(); err != nil {
			return err
		}
		p, err := a.client.PutOrganizationOAuthApplication(a.ctx, adminapi.PutOrganizationOAuthApplicationInput{Organization: pos[0], Name: pos[1], Body: body})
		if err != nil {
			return err
		}
		return a.printResource(p)
	}},

	{[]string{"organization", "oauth-application", "delete"}, "deleteOrganizationOAuthApplication", func(a *app, args []string) error {
		fs := a.flags("organization oauth-application delete")
		pos, err := a.begin(fs, args, 2)
		if err != nil {
			return err
		}
		if _, err := a.client.DeleteOrganizationOAuthApplication(a.ctx, adminapi.DeleteOrganizationOAuthApplicationInput{Organization: pos[0], Name: pos[1]}); err != nil {
			return err
		}
		return a.printNone()
	}},
}
