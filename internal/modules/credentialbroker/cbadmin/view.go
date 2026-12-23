package cbadmin

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/store"
	kqueries "github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/queries"
)

// session is one transaction of a tenant with the statements of the module and of the kernel.
type session struct {
	tid tenant.ID
	tx  store.Tx
	q   *queries.Queries
	kq  *kqueries.Queries
	// names are the names of the service accounts read so far.
	names map[string]string
	// apps are the applications of the tenant's organization by ID, read once.
	apps map[string]queries.ListTenantOAuthApplicationsRow
}

func (s *Server) inTenant(ctx context.Context, tenantText string, fn func(ctx context.Context, ses *session) error) error {
	return s.o.Base.InTenantPath(ctx, tenantText, func(ctx context.Context, tx store.Tx, kq *kqueries.Queries, tid tenant.ID) error {
		return fn(ctx, &session{tid: tid, tx: tx, q: queries.New(tx), kq: kq, names: map[string]string{}})
	})
}

// lock reads the connection and locks its row; every write starts here.
func (ses *session) lock(ctx context.Context, name string) (queries.PandokosConnection, error) {
	c, err := ses.q.LockConnectionByName(ctx, name)
	if admin.IsNoRowsErr(err) {
		return c, admin.ErrNotFound
	}
	return c, err
}

// credential is the metadata of the stored credential of a connection, nil when none is stored.
func (ses *session) credential(ctx context.Context, connectionID string) (*queries.GetConnectionCredentialRow, error) {
	k, err := ses.q.GetConnectionCredential(ctx, connectionID)
	if admin.IsNoRowsErr(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &k, nil
}

// accountNames are the names of the service accounts, sorted.
func (ses *session) accountNames(ctx context.Context, ids []string) ([]string, error) {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		name, ok := ses.names[id]
		if !ok {
			sa, err := ses.kq.GetServiceAccount(ctx, id)
			if err != nil {
				return nil, err
			}
			name, ses.names[id] = sa.Name, sa.Name
		}
		out = append(out, name)
	}
	slices.Sort(out)
	return out, nil
}

// access is the access of a connection as the API shows it.
func (ses *session) access(ctx context.Context, c queries.PandokosConnection) (adminapi.ConnectionAccess, error) {
	ids, err := ses.q.ListConnectionAccess(ctx, c.ID)
	if err != nil {
		return adminapi.ConnectionAccess{}, err
	}
	names, err := ses.accountNames(ctx, ids)
	return adminapi.ConnectionAccess{All: c.UseAll, ServiceAccounts: names}, err
}

// read is the whole representation of a connection.
func (ses *session) read(ctx context.Context, c queries.PandokosConnection) (*adminapi.Connection, error) {
	access, err := ses.access(ctx, c)
	if err != nil {
		return nil, err
	}
	k, err := ses.credential(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	g, err := ses.grant(ctx, c)
	if err != nil {
		return nil, err
	}
	app, err := ses.application(ctx, c)
	if err != nil {
		return nil, err
	}
	out := view(c, access, k, g, app)
	return &out, nil
}

// applications are the applications that the tenant's connections can name, by ID.
func (ses *session) applications(ctx context.Context) (map[string]queries.ListTenantOAuthApplicationsRow, error) {
	if ses.apps != nil {
		return ses.apps, nil
	}
	rows, err := ses.q.ListTenantOAuthApplications(ctx)
	if err != nil {
		return nil, err
	}
	ses.apps = map[string]queries.ListTenantOAuthApplicationsRow{}
	for _, r := range rows {
		ses.apps[r.ID] = r
	}
	return ses.apps, nil
}

// application is the one that a connection names; nil for a connection that names none.
func (ses *session) application(ctx context.Context, c queries.PandokosConnection) (*queries.ListTenantOAuthApplicationsRow, error) {
	if c.ApplicationID == nil {
		return nil, nil
	}
	apps, err := ses.applications(ctx)
	if err != nil {
		return nil, err
	}
	a, ok := apps[*c.ApplicationID]
	if !ok {
		return nil, fmt.Errorf("cbadmin: the application of the connection %s is not of the tenant's organization", c.ID)
	}
	return &a, nil
}

// applicationID is the ID of the application that a request names.
func (ses *session) applicationID(ctx context.Context, name string) (string, error) {
	apps, err := ses.applications(ctx)
	if err != nil {
		return "", err
	}
	for id, a := range apps {
		if a.Name == name {
			return id, nil
		}
	}
	return "", admin.Invalid("scheme.application", "must name an OAuth application of the organization")
}

// grant is what was obtained for a connection at its current settings; only a renewing scheme has one.
func (ses *session) grant(ctx context.Context, c queries.PandokosConnection) (connection.Grant, error) {
	if !schemeOf(c).OAuth() {
		return connection.Grant{}, nil
	}
	g, err := ses.q.GetConnectionGrantView(ctx, c.ID)
	if admin.IsNoRowsErr(err) {
		return connection.Grant{}, nil
	}
	if err != nil {
		return connection.Grant{}, err
	}
	return grantOf(queries.ListConnectionGrantViewsOfRow{ConnectionID: c.ID, AccessID: g.AccessID, AccessObtainedAt: g.AccessObtainedAt,
		AccessExpiresAt: g.AccessExpiresAt, Scope: g.Scope, Failure: g.Failure, FailedAt: g.FailedAt, RetryAt: g.RetryAt,
		RefreshID: g.RefreshID, ConsentedAt: g.ConsentedAt, DbNow: g.DbNow}), nil
}

func grantOf(g queries.ListConnectionGrantViewsOfRow) connection.Grant {
	return connection.Grant{Present: true, HasAccess: g.AccessID != nil, RenewedAt: g.AccessObtainedAt, AccessExpiresAt: g.AccessExpiresAt,
		Scope: g.Scope, Failure: g.Failure, FailedAt: g.FailedAt, RetryAt: g.RetryAt,
		HasRefresh: g.RefreshID != nil, ConsentedAt: g.ConsentedAt, Now: g.DbNow}
}

// apiGrant is the grant as the API shows it, nil when there is none. The scopes are those the provider said it
// granted, and those asked for when it said nothing. Client credentials always give another token; a consent only
// with a refresh token.
func apiGrant(g connection.Grant, scheme connection.SchemeType, asked []string) *adminapi.ConnectionGrant {
	if !g.Present {
		return nil
	}
	out := &adminapi.ConnectionGrant{Renewable: true, RenewedAt: utc(g.RenewedAt), AccessTokenExpiresAt: utc(g.AccessExpiresAt)}
	if scheme == connection.TypeOAuth2AuthorizationCode {
		out.Renewable, out.ConsentedAt = g.HasRefresh, utc(g.ConsentedAt)
	}
	if g.HasAccess {
		if out.Scopes = strings.Fields(g.Scope); len(out.Scopes) == 0 {
			out.Scopes = asked
		}
	}
	if g.Failure != "" && g.FailedAt != nil {
		out.Failure = &adminapi.ConnectionGrantFailure{Class: g.Failure, At: g.FailedAt.UTC(), RetryAt: utc(g.RetryAt)}
	}
	return out
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

// stringOf is a nullable column as a string: a connection of an application holds no destination of its own.
func stringOf(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

// view is the representation of a connection; app is the application it names, whose base address and scopes it
// shows as its own, and whose being enabled is its having a credential.
func view(c queries.PandokosConnection, access adminapi.ConnectionAccess, k *queries.GetConnectionCredentialRow, g connection.Grant,
	app *queries.ListTenantOAuthApplicationsRow) adminapi.Connection {
	scheme := schemeOf(c)
	base, hasCredential, asked := stringOf(c.BaseUrl), k != nil, scheme.Scopes
	if app != nil {
		scheme.Application, scheme.Scopes = app.Name, nil
		base, hasCredential, asked = app.BaseUrl, app.Enabled, app.Scopes
	}
	out := adminapi.Connection{
		ID: c.ID, Name: c.Name, Description: c.Description, BaseURL: base, Private: c.Private, Enabled: c.Enabled,
		Scheme: apiScheme(scheme), Access: access, Grant: apiGrant(g, scheme.Type, asked),
		Status:    adminapi.ConnectionStatus(connection.StatusOf(c.Enabled, hasCredential, c.Scheme, g)),
		CreatedAt: c.CreatedAt.UTC(), UpdatedAt: c.UpdatedAt.UTC(),
	}
	if c.StoppedBy != nil {
		out.Stopped = &adminapi.ConnectionStop{By: adminapi.ConnectionStopper(*c.StoppedBy), Reason: stringOf(c.StoppedReason), At: c.StoppedAt.UTC()}
	}
	if k != nil {
		out.Credential = &adminapi.ConnectionCredential{Fingerprint: k.Fingerprint, Hint: k.Hint, KeyVersion: int(k.KeyVersion), WrittenAt: k.CreatedAt.UTC()}
	}
	return out
}

// schemeOf is the scheme of a stored connection.
func schemeOf(c queries.PandokosConnection) connection.Scheme {
	s := connection.Scheme{Type: connection.SchemeType(c.Scheme)}
	if c.HeaderName != nil {
		s.HeaderName = *c.HeaderName
	}
	if c.Username != nil {
		s.Username = *c.Username
	}
	if c.TokenUrl != nil {
		s.TokenURL = *c.TokenUrl
	}
	if c.ClientID != nil {
		s.ClientID = *c.ClientID
	}
	if c.ClientAuth != nil {
		s.ClientAuth = *c.ClientAuth
	}
	s.Scopes = c.Scopes
	return s
}

func requestScheme(s adminapi.ConnectionScheme) connection.Scheme {
	return connection.Scheme{Type: connection.SchemeType(s.Type), HeaderName: s.HeaderName, Username: s.Username,
		TokenURL: s.TokenURL, ClientID: s.ClientID, ClientAuth: string(s.ClientAuth), Scopes: s.Scopes, Application: s.Application}
}

func apiScheme(s connection.Scheme) adminapi.ConnectionScheme {
	return adminapi.ConnectionScheme{Type: adminapi.ConnectionSchemeType(s.Type), HeaderName: s.HeaderName, Username: s.Username,
		TokenURL: s.TokenURL, ClientID: s.ClientID, ClientAuth: adminapi.ConnectionClientAuth(s.ClientAuth), Scopes: s.Scopes,
		Application: s.Application}
}
