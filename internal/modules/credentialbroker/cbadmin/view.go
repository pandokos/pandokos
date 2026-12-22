package cbadmin

import (
	"context"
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
	out := view(c, access, k, g)
	return &out, nil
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
	return grantOf(g.AccessID, g.AccessObtainedAt, g.AccessExpiresAt, g.Scope, g.Failure, g.FailedAt, g.RetryAt), nil
}

func grantOf(accessID *string, obtained, expires *time.Time, scope, failure string, failed, retry *time.Time) connection.Grant {
	return connection.Grant{Present: true, HasAccess: accessID != nil, RenewedAt: obtained, AccessExpiresAt: expires,
		Scope: scope, Failure: failure, FailedAt: failed, RetryAt: retry}
}

// apiGrant is the grant as the API shows it, nil when there is none. The scopes are those the provider said it
// granted, and those asked for when it said nothing.
func apiGrant(g connection.Grant, asked []string) *adminapi.ConnectionGrant {
	if !g.Present {
		return nil
	}
	out := &adminapi.ConnectionGrant{Renewable: true, RenewedAt: utc(g.RenewedAt), AccessTokenExpiresAt: utc(g.AccessExpiresAt)}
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

func view(c queries.PandokosConnection, access adminapi.ConnectionAccess, k *queries.GetConnectionCredentialRow, g connection.Grant) adminapi.Connection {
	scheme := schemeOf(c)
	out := adminapi.Connection{
		ID: c.ID, Name: c.Name, Description: c.Description, BaseURL: stringOf(c.BaseUrl), Private: c.Private, Enabled: c.Enabled,
		Scheme: apiScheme(scheme), Access: access, Grant: apiGrant(g, scheme.Scopes),
		Status:    adminapi.ConnectionStatus(connection.StatusOf(c.Enabled, k != nil, c.Scheme, g)),
		CreatedAt: c.CreatedAt.UTC(), UpdatedAt: c.UpdatedAt.UTC(),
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
		TokenURL: s.TokenURL, ClientID: s.ClientID, ClientAuth: string(s.ClientAuth), Scopes: s.Scopes}
}

func apiScheme(s connection.Scheme) adminapi.ConnectionScheme {
	return adminapi.ConnectionScheme{Type: adminapi.ConnectionSchemeType(s.Type), HeaderName: s.HeaderName, Username: s.Username,
		TokenURL: s.TokenURL, ClientID: s.ClientID, ClientAuth: adminapi.ConnectionClientAuth(s.ClientAuth), Scopes: s.Scopes}
}
