package cbadmin

import (
	"context"
	"slices"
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
	out := view(c, access, k)
	return &out, nil
}

func view(c queries.PandokosConnection, access adminapi.ConnectionAccess, k *queries.GetConnectionCredentialRow) adminapi.Connection {
	out := adminapi.Connection{
		ID: c.ID, Name: c.Name, Description: c.Description, BaseURL: c.BaseUrl, Private: c.Private, Enabled: c.Enabled,
		Scheme: apiScheme(schemeOf(c)), Access: access,
		Status:    adminapi.ConnectionStatus(connection.StatusOf(c.Enabled, k != nil, c.Scheme, connection.Grant{}, time.Time{})),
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
	return s
}

func requestScheme(s adminapi.ConnectionScheme) connection.Scheme {
	return connection.Scheme{Type: connection.SchemeType(s.Type), HeaderName: s.HeaderName, Username: s.Username}
}

func apiScheme(s connection.Scheme) adminapi.ConnectionScheme {
	return adminapi.ConnectionScheme{Type: adminapi.ConnectionSchemeType(s.Type), HeaderName: s.HeaderName, Username: s.Username}
}
