package cbadmin

// What a platform administrator and an organization may do with a tenant's connections: read them, stop one and revoke
// what it holds; and which connections of an organization's tenants use one of its applications.
//
// The model is the oversight of provider credentials: each operation runs in the session of the tenant named by the
// path, reads and writes metadata only, and records who did it, with the reason, in the tenant's log. A stop is not a
// lock: the tenant enables the connection again with its own update.

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	kqueries "github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/queries"
)

// The levels that stop a connection from outside its tenant, as the connection and the audit log name them.
const (
	byPlatform     = "platform"
	byOrganization = "organization"
)

// overseer is who oversees a tenant's connections from outside: the platform, or the organization of the path.
type overseer struct{ organization string }

var platformOverseer = overseer{}

func (o overseer) by() string {
	if o.organization != "" {
		return byOrganization
	}
	return byPlatform
}

// oversee runs fn in the session of a tenant for the overseer. A tenant that does not exist, that is deleted or that is
// not the organization's answers as one that does not exist; a change of a tenant that is being deleted is refused
// before anything is written. suspended says that the tenant is not active: nothing is queued for its services.
func (s *Server) oversee(ctx context.Context, tenantText string, o overseer, change bool,
	fn func(ctx context.Context, ses *session, suspended bool) error) error {
	run := func(ctx context.Context, tx store.Tx, kq *kqueries.Queries, tid tenant.ID) error {
		row, err := kq.GetTenant(ctx, tid.String())
		if admin.IsNoRowsErr(err) {
			return admin.ErrNotFound
		}
		if err != nil {
			return err
		}
		switch tenant.State(row.State) {
		case tenant.StateDeleted:
			return admin.ErrNotFound
		case tenant.StateDeleting:
			if change {
				return admin.InvalidState("tenant", "the tenant is being deleted or is deleted")
			}
		}
		ses := &session{tid: tid, tx: tx, q: queries.New(tx), kq: kq, names: map[string]string{}}
		return fn(ctx, ses, tenant.State(row.State) != tenant.StateActive)
	}
	if o.organization != "" {
		return s.o.Base.InOrganizationTenantPath(ctx, o.organization, tenantText, run)
	}
	return s.o.Base.InTenantPath(ctx, tenantText, run)
}

func (s *Server) listOverseen(ctx context.Context, tenantText string, o overseer, lq listQuery) (*adminapi.ConnectionList, error) {
	return s.list(ctx, lq, func(ctx context.Context, fn func(context.Context, *session) error) error {
		return s.oversee(ctx, tenantText, o, false, func(ctx context.Context, ses *session, _ bool) error { return fn(ctx, ses) })
	})
}

func (s *Server) getOverseen(ctx context.Context, tenantText string, o overseer, name string) (*adminapi.Connection, error) {
	var out *adminapi.Connection
	err := s.oversee(ctx, tenantText, o, false, func(ctx context.Context, ses *session, _ bool) error {
		c, err := ses.q.GetConnectionByName(ctx, name)
		if admin.IsNoRowsErr(err) {
			return admin.ErrNotFound
		}
		if err != nil {
			return err
		}
		out, err = ses.read(ctx, c)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// stop disables a connection from outside its tenant and, with revoke, destroys what it holds, in one transaction. A
// request that finds nothing left to do writes nothing.
func (s *Server) stop(ctx context.Context, tenantText string, o overseer, name, reason string, revoke bool) (*adminapi.Connection, error) {
	var out *adminapi.Connection
	err := s.oversee(ctx, tenantText, o, true, func(ctx context.Context, ses *session, suspended bool) error {
		c, err := ses.lock(ctx, name)
		if err != nil {
			return err
		}
		stopped, err := ses.q.StopConnection(ctx, queries.StopConnectionParams{ID: c.ID, StoppedBy: o.by(), StoppedReason: reason})
		wrote := err == nil
		switch {
		case err == nil:
			c = stopped
		case !admin.IsNoRowsErr(err):
			return err
		}
		detail := map[string]any{"name": c.Name, "by": o.by()}
		action, serviceRevocation := "connection.disable", ""
		if revoke {
			action = "connection.revoke"
			var discarded bool
			if serviceRevocation, discarded, err = ses.destroy(ctx, c, suspended, detail); err != nil {
				return err
			}
			wrote = wrote || discarded
		}
		if out, err = ses.read(ctx, c); err != nil {
			return err
		}
		out.ServiceRevocation = adminapi.ConnectionServiceRevocation(serviceRevocation)
		if !wrote {
			return nil
		}
		ev := admin.TenantEvent(ctx, action, "connection", c.ID, detail)
		ev.Reason = reason
		return audit.RecordTenant(ctx, ses.tx, ses.tid, ev)
	})
	if err != nil {
		return nil, mapConstraint(err)
	}
	return out, nil
}

// destroy deletes what a connection holds, with the statements of the tenant's own revocation, and says what becomes of
// the authorization at the service (for a connection of an application only), whether anything was deleted and, in
// detail, what the audit row says of it. In a tenant that is not active nothing is queued, since nothing would be sent.
func (ses *session) destroy(ctx context.Context, c queries.PandokosConnection, suspended bool, detail map[string]any) (string, bool, error) {
	detail["credential_discarded"] = false
	if c.Scheme != connection.TypeOAuth2AuthorizationCode {
		credential := true
		if _, err := ses.q.DeleteConnectionCredential(ctx, c.ID); admin.IsNoRowsErr(err) {
			credential = false
		} else if err != nil {
			return "", false, err
		}
		grants, err := ses.q.DeleteConnectionGrant(ctx, c.ID)
		if err != nil {
			return "", false, err
		}
		detail["credential_discarded"] = credential
		if grants > 0 {
			detail["grant_discarded"] = true
		}
		return "", credential || grants > 0, nil
	}
	revocation, discarded := "nothing_to_revoke", false
	if suspended {
		// What the view shows is read before the grant goes: a token that the service still honors.
		held, err := ses.grant(ctx, c)
		if err != nil {
			return "", false, err
		}
		if held.HasAccess || held.HasRefresh {
			revocation = "not_sent"
		}
		grants, err := ses.q.DeleteConnectionGrant(ctx, c.ID)
		if err != nil {
			return "", false, err
		}
		consents, err := ses.q.DeleteConnectionConsent(ctx, c.ID)
		if err != nil {
			return "", false, err
		}
		if grants > 0 {
			detail["grant_discarded"] = true
		}
		discarded = grants > 0 || consents > 0
	} else {
		_, err := ses.q.GetGrantConsent(ctx, c.ID)
		if err != nil && !admin.IsNoRowsErr(err) {
			return "", false, err
		}
		granted := err == nil
		answer, err := ses.q.RevokeConnectionGrant(ctx, c.ID)
		if err != nil {
			return "", false, err
		}
		if answer != "" {
			revocation, discarded = answer, true
		}
		if granted {
			detail["grant_discarded"] = true
		}
	}
	detail["service_revocation"] = revocation
	return revocation, discarded, nil
}

// ListTenantConnections lists the connections of any tenant, as the tenant reads them.
func (s *Server) ListTenantConnections(ctx context.Context, in adminapi.ListTenantConnectionsInput) (*adminapi.ConnectionList, error) {
	return s.listOverseen(ctx, in.Tenant, platformOverseer, listQuery{in.Sort, in.Cursor, in.Limit, in.Status})
}

// GetTenantConnection reads a connection of any tenant.
func (s *Server) GetTenantConnection(ctx context.Context, in adminapi.GetTenantConnectionInput) (*adminapi.Connection, error) {
	return s.getOverseen(ctx, in.Tenant, platformOverseer, in.Connection)
}

// DisableTenantConnection disables a connection of a tenant, with a reason.
func (s *Server) DisableTenantConnection(ctx context.Context, in adminapi.DisableTenantConnectionInput) (*adminapi.Connection, error) {
	return s.stop(ctx, in.Tenant, platformOverseer, in.Connection, in.Body.Reason, false)
}

// RevokeTenantConnection disables a connection of a tenant and destroys what it holds, with a reason.
func (s *Server) RevokeTenantConnection(ctx context.Context, in adminapi.RevokeTenantConnectionInput) (*adminapi.Connection, error) {
	return s.stop(ctx, in.Tenant, platformOverseer, in.Connection, in.Body.Reason, true)
}

// ListOrganizationTenantConnections lists the connections of a tenant of the organization.
func (s *Server) ListOrganizationTenantConnections(ctx context.Context, in adminapi.ListOrganizationTenantConnectionsInput) (*adminapi.ConnectionList, error) {
	return s.listOverseen(ctx, in.Tenant, overseer{in.Organization}, listQuery{in.Sort, in.Cursor, in.Limit, in.Status})
}

// GetOrganizationTenantConnection reads a connection of a tenant of the organization.
func (s *Server) GetOrganizationTenantConnection(ctx context.Context, in adminapi.GetOrganizationTenantConnectionInput) (*adminapi.Connection, error) {
	return s.getOverseen(ctx, in.Tenant, overseer{in.Organization}, in.Connection)
}

// DisableOrganizationTenantConnection disables a connection of a tenant of the organization, with a reason.
func (s *Server) DisableOrganizationTenantConnection(ctx context.Context, in adminapi.DisableOrganizationTenantConnectionInput) (*adminapi.Connection, error) {
	return s.stop(ctx, in.Tenant, overseer{in.Organization}, in.Connection, in.Body.Reason, false)
}

// RevokeOrganizationTenantConnection disables a connection of a tenant of the organization and destroys what it holds,
// with a reason.
func (s *Server) RevokeOrganizationTenantConnection(ctx context.Context, in adminapi.RevokeOrganizationTenantConnectionInput) (*adminapi.Connection, error) {
	return s.stop(ctx, in.Tenant, overseer{in.Organization}, in.Connection, in.Body.Reason, true)
}

// applicationConnectionsSort is the one order of the list, by tenant and connection; a cursor names it.
const applicationConnectionsSort = "application-connections"

// ListOrganizationOAuthApplicationConnections lists the connections of the organization's tenants that use one of its
// applications.
func (s *Server) ListOrganizationOAuthApplicationConnections(ctx context.Context,
	in adminapi.ListOrganizationOAuthApplicationConnectionsInput) (*adminapi.OAuthApplicationConnectionList, error) {
	limit, ask := admin.LimitOf(in.Limit)
	out := &adminapi.OAuthApplicationConnectionList{Items: []adminapi.OAuthApplicationConnection{}}
	err := s.inOrganization(ctx, in.Organization, func(ctx context.Context, tx store.Tx, _ organization.ID) error {
		q := queries.New(tx)
		app, err := q.GetOrganizationOAuthApplication(ctx, in.Name)
		if admin.IsNoRowsErr(err) {
			return admin.ErrNotFound
		}
		if err != nil {
			return err
		}
		p := queries.ListOrganizationOAuthApplicationConnectionsParams{ApplicationID: app.ID, PageSize: ask}
		if in.Cursor != "" {
			c, err := admin.DecodeFullCursor(in.Cursor, applicationConnectionsSort)
			if err != nil {
				return err
			}
			if _, err := tenant.ParseID(c.N); err != nil || c.Q != app.ID {
				return admin.Invalid("cursor", "is not a cursor of this collection and sort")
			}
			p.AfterTenant, p.AfterConnection = &c.N, &c.I
		}
		rows, err := q.ListOrganizationOAuthApplicationConnections(ctx, p)
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			last := rows[limit-1]
			out.NextCursor = admin.EncodeFullCursor(admin.Cursor{S: applicationConnectionsSort, N: last.TenantID, I: last.ConnectionID, Q: app.ID})
		}
		for _, r := range rows {
			out.Items = append(out.Items, adminapi.OAuthApplicationConnection{TenantID: r.TenantID, Connection: r.ConnectionName,
				Enabled: r.Enabled, Consented: r.Consented})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
