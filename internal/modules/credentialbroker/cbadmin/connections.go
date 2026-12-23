package cbadmin

import (
	"context"
	"errors"
	"slices"
	"strconv"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/store"
	kqueries "github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/perm"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/queries"
)

// listQuery is what the lists of connections have in common.
type listQuery struct {
	sort   adminapi.NamedSort
	cursor string
	limit  int
	status adminapi.ConnectionStatus
}

// ListConnections lists the connections of a tenant.
func (s *Server) ListConnections(ctx context.Context, in adminapi.ListConnectionsInput) (*adminapi.ConnectionList, error) {
	return s.list(ctx, listQuery{in.Sort, in.Cursor, in.Limit, in.Status}, func(ctx context.Context, fn func(context.Context, *session) error) error {
		return s.inTenant(ctx, in.Tenant, fn)
	})
}

// list reads one page of the connections of the tenant whose session in opens.
func (s *Server) list(ctx context.Context, lq listQuery, in func(context.Context, func(context.Context, *session) error) error) (*adminapi.ConnectionList, error) {
	sortBy := string(lq.sort)
	if sortBy == "" {
		sortBy = "created_at"
	}
	after, name, id, err := admin.DecodeCursor(lq.cursor, sortBy)
	if err != nil {
		return nil, err
	}
	limit, ask := admin.LimitOf(lq.limit)
	out := &adminapi.ConnectionList{Items: []adminapi.Connection{}}
	err = in(ctx, func(ctx context.Context, ses *session) error {
		rows, err := ses.q.ListConnections(ctx, queries.ListConnectionsParams{
			Status: string(lq.status), After: after, Sort: sortBy, AfterID: admin.AfterID(after, id), AfterName: name, PageSize: ask,
		})
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			out.NextCursor = admin.EncodeCursor(sortBy, rows[limit-1].Name, rows[limit-1].ID)
		}
		ids := make([]string, len(rows))
		for i, r := range rows {
			ids[i] = r.ID
		}
		access, err := ses.q.ListConnectionAccessOf(ctx, ids)
		if err != nil {
			return err
		}
		accounts := map[string][]string{}
		for _, a := range access {
			accounts[a.ConnectionID] = append(accounts[a.ConnectionID], a.ServiceAccountID)
		}
		credentials, err := ses.q.ListConnectionCredentialsOf(ctx, ids)
		if err != nil {
			return err
		}
		stored := map[string]*queries.GetConnectionCredentialRow{}
		for _, k := range credentials {
			row := queries.GetConnectionCredentialRow(k)
			stored[k.ConnectionID] = &row
		}
		views, err := ses.q.ListConnectionGrantViewsOf(ctx, ids)
		if err != nil {
			return err
		}
		grants := map[string]connection.Grant{}
		for _, g := range views {
			grants[g.ConnectionID] = grantOf(g)
		}
		for _, r := range rows {
			names, err := ses.accountNames(ctx, accounts[r.ID])
			if err != nil {
				return err
			}
			app, err := ses.application(ctx, r)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, view(r, adminapi.ConnectionAccess{All: r.UseAll, ServiceAccounts: names}, stored[r.ID], grants[r.ID], app))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// GetConnection reads a connection.
func (s *Server) GetConnection(ctx context.Context, in adminapi.GetConnectionInput) (*adminapi.Connection, error) {
	var out *adminapi.Connection
	err := s.inTenant(ctx, in.Tenant, func(ctx context.Context, ses *session) error {
		c, err := ses.q.GetConnectionByName(ctx, in.Connection)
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

// admits says whether an access admits anybody: giving such an access is a grant of the permission to use.
func admits(a adminapi.ConnectionAccess) bool { return a.All || len(a.ServiceAccounts) > 0 }

// guardAccess is the rule against escalation for an access that admits somebody.
func (s *Server) guardAccess(ctx context.Context, a adminapi.ConnectionAccess) error {
	if !admits(a) {
		return nil
	}
	return s.o.Base.GuardGrant(ctx, admin.PrincipalOf(ctx), []string{perm.Use})
}

// resolveAccess returns the identifiers of the accounts that an access names, or the fields at fault.
func (ses *session) resolveAccess(ctx context.Context, a adminapi.ConnectionAccess) ([]string, error) {
	if a.All && len(a.ServiceAccounts) > 0 {
		return nil, admin.Invalid("access.service_accounts", "must be empty when all is true")
	}
	ids := make([]string, 0, len(a.ServiceAccounts))
	var unknown []adminapi.FieldError
	for i, name := range a.ServiceAccounts {
		rows, err := ses.kq.ListServiceAccounts(ctx, kqueries.ListServiceAccountsParams{
			Name: name, Sort: "created_at", AfterID: admin.AfterID(false, ""), PageSize: 1,
		})
		if err != nil {
			return nil, err
		}
		if len(rows) == 0 {
			unknown = append(unknown, adminapi.FieldError{Field: "access.service_accounts[" + strconv.Itoa(i) + "]", Message: "must name a service account of the tenant"})
			continue
		}
		ids = append(ids, rows[0].ID)
		ses.names[rows[0].ID] = name
	}
	if len(unknown) > 0 {
		return nil, admin.InvalidFields(unknown)
	}
	return ids, nil
}

func (ses *session) writeAccess(ctx context.Context, connectionID string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return ses.q.InsertConnectionAccess(ctx, queries.InsertConnectionAccessParams{TenantID: ses.tid.String(), ConnectionID: connectionID, ServiceAccountIds: ids})
}

// record writes the audit row of a change of a connection or of its credential.
func (ses *session) record(ctx context.Context, action, connectionID string, detail map[string]any) error {
	return audit.RecordTenant(ctx, ses.tx, ses.tid, admin.TenantEvent(ctx, action, "connection", connectionID, detail))
}

func schemeDetail(s connection.Scheme) map[string]any {
	out := map[string]any{"type": string(s.Type)}
	if s.HeaderName != "" {
		out["header_name"] = s.HeaderName
	}
	if s.Username != "" {
		out["username"] = s.Username
	}
	if s.Type == connection.TypeOAuth2AuthorizationCode {
		out["application"] = s.Application
	}
	if s.Type == connection.TypeOAuth2ClientCredentials {
		out["token_url"], out["client_id"], out["client_auth"] = s.TokenURL, s.ClientID, s.ClientAuth
		out["scopes"] = append([]string{}, s.Scopes...)
	}
	return out
}

// checkTokenAddress applies the rules of the private mark to the token address of a renewing scheme, which is
// reached as the base address is; the fault is named after the token address.
func (s *Server) checkTokenAddress(scheme connection.Scheme, private bool) error {
	if scheme.Type != connection.TypeOAuth2ClientCredentials {
		return nil
	}
	err := connection.CheckAddress(scheme.TokenURL, private, s.o.PrivateNetworks)
	var fault *connection.Error
	if errors.As(err, &fault) {
		return &connection.Error{Field: "scheme.token_url", Message: fault.Message}
	}
	return err
}

func accessDetail(a adminapi.ConnectionAccess) map[string]any {
	return map[string]any{"all": a.All, "service_accounts": a.ServiceAccounts}
}

// mapConstraint turns a constraint that a concurrent change can break into its answer.
func mapConstraint(err error) error {
	kind, name, ok := store.ConstraintViolation(err)
	switch {
	case ok && kind == "unique" && name == "connection_name_key":
		return admin.ErrConflict
	case ok && kind == "foreign_key" && name == "connection_service_account_account_fkey":
		return admin.Invalid("access.service_accounts", "must name service accounts of the tenant")
	}
	return err
}

// CreateConnection creates a connection, without a credential.
func (s *Server) CreateConnection(ctx context.Context, in adminapi.CreateConnectionInput) (*adminapi.Connection, error) {
	if err := s.gate(ctx); err != nil {
		return nil, err
	}
	b := in.Body
	scheme, schemeErr := requestScheme(b.Scheme).Canonical(b.Private)
	var base string
	var baseErr error
	if scheme.Type == connection.TypeOAuth2AuthorizationCode {
		baseErr = connection.CheckApplicationConnection(admin.NilIfEmpty(b.BaseURL), b.Private)
	} else {
		if base, baseErr = connection.CanonicalBaseURL(b.BaseURL, b.Private); baseErr == nil {
			baseErr = connection.CheckAddress(base, b.Private, s.o.PrivateNetworks)
		}
		if baseErr == nil && schemeErr == nil {
			schemeErr = s.checkTokenAddress(scheme, b.Private)
		}
	}
	if err := admin.FieldsError(fieldError(connection.CheckName(b.Name)), fieldError(connection.CheckDescription(b.Description)),
		fieldError(baseErr), fieldError(schemeErr)); err != nil {
		return nil, err
	}
	access := adminapi.ConnectionAccess{ServiceAccounts: []string{}}
	if b.Access != nil {
		access = *b.Access
	}
	var out *adminapi.Connection
	err := s.inTenant(ctx, in.Tenant, func(ctx context.Context, ses *session) error {
		if err := s.guardAccess(ctx, access); err != nil {
			return err
		}
		ids, err := ses.resolveAccess(ctx, access)
		if err != nil {
			return err
		}
		var applicationID *string
		if scheme.Type == connection.TypeOAuth2AuthorizationCode {
			id, err := ses.applicationID(ctx, scheme.Application)
			if err != nil {
				return err
			}
			applicationID = &id
		}
		c, err := ses.q.CreateConnection(ctx, queries.CreateConnectionParams{
			TenantID: ses.tid.String(), Name: b.Name, Description: b.Description, BaseUrl: admin.NilIfEmpty(base), Private: b.Private,
			Scheme: string(scheme.Type), HeaderName: admin.NilIfEmpty(scheme.HeaderName), Username: admin.NilIfEmpty(scheme.Username),
			TokenUrl: admin.NilIfEmpty(scheme.TokenURL), ClientID: admin.NilIfEmpty(scheme.ClientID),
			ClientAuth: admin.NilIfEmpty(scheme.ClientAuth), Scopes: append([]string{}, scheme.Scopes...),
			Enabled: b.Enabled, UseAll: access.All, ApplicationID: applicationID,
		})
		if err != nil {
			return err
		}
		if err := ses.writeAccess(ctx, c.ID, ids); err != nil {
			return err
		}
		if out, err = ses.read(ctx, c); err != nil {
			return err
		}
		return ses.record(ctx, "connection.create", c.ID, map[string]any{
			"name": c.Name, "base_url": out.BaseURL, "private": c.Private, "enabled": c.Enabled,
			"scheme": schemeDetail(scheme), "access": accessDetail(out.Access),
		})
	})
	if err != nil {
		return nil, mapConstraint(err)
	}
	return out, nil
}

// UpdateConnection changes the members that are present. A change of the destination or of the presentation
// discards the stored credential, so that nobody sends it where it was not written for.
func (s *Server) UpdateConnection(ctx context.Context, in adminapi.UpdateConnectionInput) (*adminapi.Connection, error) {
	b := in.Body
	var out *adminapi.Connection
	err := s.inTenant(ctx, in.Tenant, func(ctx context.Context, ses *session) error {
		cur, err := ses.lock(ctx, in.Connection)
		if err != nil {
			return err
		}
		before, err := ses.access(ctx, cur)
		if err != nil {
			return err
		}
		curScheme := schemeOf(cur)
		app, err := ses.application(ctx, cur)
		if err != nil {
			return err
		}
		if app != nil {
			curScheme.Application, curScheme.Scopes = app.Name, nil
		}
		want, scheme, err := s.wanted(cur, curScheme, b)
		if err != nil {
			return err
		}
		if scheme.Type == connection.TypeOAuth2AuthorizationCode {
			id, err := ses.applicationID(ctx, scheme.Application)
			if err != nil {
				return err
			}
			want.ApplicationID = &id
		}
		discard := connection.DiscardOf(stringOf(cur.BaseUrl), cur.Private, curScheme, stringOf(want.BaseUrl), want.Private, scheme)
		detail := map[string]any{}
		if want.Description != cur.Description {
			detail["description"] = admin.Change(cur.Description, want.Description)
		}
		if stringOf(want.BaseUrl) != stringOf(cur.BaseUrl) {
			detail["base_url"] = admin.Change(stringOf(cur.BaseUrl), stringOf(want.BaseUrl))
		}
		if want.Private != cur.Private {
			detail["private"] = admin.Change(cur.Private, want.Private)
		}
		if want.Enabled != cur.Enabled {
			detail["enabled"] = admin.Change(cur.Enabled, want.Enabled)
		}
		// Enabling a connection that was stopped from outside lifts the stop, which the statement clears.
		if want.Enabled && cur.StoppedBy != nil {
			detail["stop_cleared"] = *cur.StoppedBy
		}
		if !scheme.Equal(curScheme) {
			detail["scheme"] = admin.Change(schemeDetail(curScheme), schemeDetail(scheme))
		}
		var ids []string
		accessChanges := false
		if b.Access.Set {
			access := b.Access.Value
			slices.Sort(access.ServiceAccounts)
			if access.All != before.All || !slices.Equal(access.ServiceAccounts, before.ServiceAccounts) {
				if err := s.guardAccess(ctx, access); err != nil {
					return err
				}
				if ids, err = ses.resolveAccess(ctx, access); err != nil {
					return err
				}
				accessChanges, want.UseAll = true, access.All
				detail["access"] = admin.Change(accessDetail(before), accessDetail(access))
			}
		}
		if len(detail) == 0 {
			out, err = ses.read(ctx, cur)
			return err
		}
		if discard.Grant {
			// Before the change, with which the database removes it: a grant of an earlier version of the application is
			// discarded too, though no view shows it.
			held, err := ses.q.DeleteConnectionGrant(ctx, cur.ID)
			if err != nil {
				return err
			}
			if held > 0 {
				detail["grant_discarded"] = true
			}
		}
		if discard.Credential {
			_, err := ses.q.DeleteConnectionCredential(ctx, cur.ID)
			switch {
			case err == nil:
				detail["credential_discarded"] = true
			case !admin.IsNoRowsErr(err):
				return err
			}
		}
		row, err := ses.q.UpdateConnection(ctx, want)
		if err != nil {
			return err
		}
		if accessChanges {
			if err := ses.q.DeleteConnectionAccess(ctx, cur.ID); err != nil {
				return err
			}
			if err := ses.writeAccess(ctx, cur.ID, ids); err != nil {
				return err
			}
		}
		if out, err = ses.read(ctx, row); err != nil {
			return err
		}
		detail["name"] = cur.Name
		return ses.record(ctx, "connection.update", cur.ID, detail)
	})
	if err != nil {
		return nil, mapConstraint(err)
	}
	return out, nil
}

// wanted returns the row that an update asks for, with its scheme; the access is the caller's to apply. Only what
// the request changes is checked, so that a stored connection stays editable after the operator narrowed the
// private networks.
func (s *Server) wanted(cur queries.PandokosConnection, scheme connection.Scheme, b adminapi.ConnectionUpdate) (queries.UpdateConnectionParams, connection.Scheme, error) {
	p := queries.UpdateConnectionParams{
		ID: cur.ID, Description: cur.Description, BaseUrl: cur.BaseUrl, Private: cur.Private, Enabled: cur.Enabled, UseAll: cur.UseAll,
		ApplicationID: cur.ApplicationID,
	}
	curScheme := scheme
	var descErr, baseErr, schemeErr error
	if b.Description.Set {
		p.Description, descErr = b.Description.Value, connection.CheckDescription(b.Description.Value)
	}
	if b.Enabled.Set {
		p.Enabled = b.Enabled.Value
	}
	if b.Private.Set {
		p.Private = b.Private.Value
	}
	// What the request makes of the connection decides which members of the destination it may state.
	ofApplication := scheme.Type == connection.TypeOAuth2AuthorizationCode
	if b.Scheme.Set {
		ofApplication = b.Scheme.Value.Type == adminapi.ConnectionSchemeType(connection.TypeOAuth2AuthorizationCode)
	}
	switch {
	case ofApplication:
		var stated *string
		if b.BaseURL.Set {
			stated = &b.BaseURL.Value
		}
		baseErr, p.BaseUrl = connection.CheckApplicationConnection(stated, p.Private), nil
	case b.BaseURL.Set || b.Private.Set || curScheme.Type == connection.TypeOAuth2AuthorizationCode:
		raw := stringOf(cur.BaseUrl)
		if b.BaseURL.Set {
			raw = b.BaseURL.Value
		}
		var base string
		if base, baseErr = connection.CanonicalBaseURL(raw, p.Private); baseErr == nil {
			p.BaseUrl = &base
			if base != stringOf(cur.BaseUrl) || p.Private != cur.Private {
				baseErr = connection.CheckAddress(base, p.Private, s.o.PrivateNetworks)
			}
		}
		p.ApplicationID = nil
	}
	switch {
	case b.Scheme.Set:
		scheme, schemeErr = requestScheme(b.Scheme.Value).Canonical(p.Private)
	case scheme.Type == connection.TypeOAuth2ClientCredentials && p.Private != cur.Private: // an http token address needs the mark
		scheme, schemeErr = scheme.Canonical(p.Private)
	}
	if baseErr == nil && schemeErr == nil && (scheme.TokenURL != curScheme.TokenURL || p.Private != cur.Private) {
		schemeErr = s.checkTokenAddress(scheme, p.Private)
	}
	p.Scheme, p.HeaderName, p.Username = string(scheme.Type), admin.NilIfEmpty(scheme.HeaderName), admin.NilIfEmpty(scheme.Username)
	p.TokenUrl, p.ClientID = admin.NilIfEmpty(scheme.TokenURL), admin.NilIfEmpty(scheme.ClientID)
	p.ClientAuth, p.Scopes = admin.NilIfEmpty(scheme.ClientAuth), append([]string{}, scheme.Scopes...)
	return p, scheme, admin.FieldsError(fieldError(descErr), fieldError(baseErr), fieldError(schemeErr))
}

// DeleteConnection deletes a connection, with its credential and access list, and returns it as it was.
func (s *Server) DeleteConnection(ctx context.Context, in adminapi.DeleteConnectionInput) (*adminapi.Connection, error) {
	var out *adminapi.Connection
	err := s.inTenant(ctx, in.Tenant, func(ctx context.Context, ses *session) error {
		c, err := ses.lock(ctx, in.Connection)
		if err != nil {
			return err
		}
		if out, err = ses.read(ctx, c); err != nil {
			return err
		}
		// Before the row goes: a token that can be revoked at the service is queued.
		revocation, err := ses.q.RevokeConnectionGrant(ctx, c.ID)
		if err != nil {
			return err
		}
		if _, err := ses.q.DeleteConnection(ctx, c.ID); err != nil {
			return err
		}
		detail := map[string]any{"name": c.Name, "base_url": out.BaseURL, "credential_stored": out.Credential != nil}
		if revocation != "" {
			detail["service_revocation"] = revocation
		}
		if out.Grant != nil {
			detail["grant_discarded"] = true
		}
		return ses.record(ctx, "connection.delete", c.ID, detail)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
