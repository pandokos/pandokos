package cbadmin

import (
	"context"
	"encoding/json"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	kqueries "github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/application"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/queries"
)

// The OAuth applications of an organization. The statements run in the organization's session; the client secret is
// sealed under the organization's key and no statement of this package reads it.

const applicationResource = "organization_oauth_application"

// inOrganization runs fn in the session of the organization of the caller. The kit has refused a path that names
// another organization; the check is made again here, so that no handler depends on it.
func (s *Server) inOrganization(ctx context.Context, ref string, fn func(ctx context.Context, tx store.Tx, org organization.ID) error) error {
	p := admin.PrincipalOf(ctx)
	if p.OrganizationID.IsZero() || (ref != p.OrganizationID.String() && ref != p.OrganizationName) {
		return admin.ErrNotFound
	}
	return s.o.Base.DB().WithOrganization(ctx, p.OrganizationID, func(ctx context.Context, tx store.Tx) error {
		return fn(ctx, tx, p.OrganizationID)
	})
}

// secretTimes is when the client secret of each application of the organization was last written, by application.
func secretTimes(ctx context.Context, tx store.Tx, org organization.ID) (map[string]time.Time, error) {
	rows, err := kqueries.New(tx).ListOrganizationSecretTimes(ctx, kqueries.ListOrganizationSecretTimesParams{Organization: org.String(), Purpose: application.Purpose})
	if err != nil {
		return nil, err
	}
	out := map[string]time.Time{}
	for _, r := range rows {
		out[r.ID] = r.SetAt.UTC()
	}
	return out, nil
}

// applicationOf is the row as the rules of an application read it.
func applicationOf(r queries.PandokosOrganizationOauthApplication) (application.Application, error) {
	a := application.Application{Name: r.Name, Description: r.Description, BaseURL: r.BaseUrl, AuthorizationURL: r.AuthorizationUrl,
		TokenURL: r.TokenUrl, RevocationURL: stringOf(r.RevocationUrl), ClientID: r.ClientID, ClientAuth: r.ClientAuth,
		Scopes: r.Scopes, Enabled: r.Enabled}
	err := json.Unmarshal([]byte(r.AuthorizationParams), &a.AuthorizationParams)
	return a, err
}

func applicationView(r queries.PandokosOrganizationOauthApplication, secretSetAt time.Time) (adminapi.OrganizationOAuthApplication, error) {
	a, err := applicationOf(r)
	if err != nil {
		return adminapi.OrganizationOAuthApplication{}, err
	}
	out := adminapi.OrganizationOAuthApplication{Name: a.Name, Description: a.Description, BaseURL: a.BaseURL,
		AuthorizationURL: a.AuthorizationURL, TokenURL: a.TokenURL, RevocationURL: a.RevocationURL, ClientID: a.ClientID,
		ClientAuth: adminapi.ConnectionClientAuth(a.ClientAuth), Scopes: append([]string{}, a.Scopes...),
		AuthorizationParams: map[string]string{}, Enabled: a.Enabled, SecretSetAt: secretSetAt,
		CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC()}
	for k, v := range a.AuthorizationParams {
		out.AuthorizationParams[k] = v
	}
	if r.ClientRefusedAt != nil {
		at := r.ClientRefusedAt.UTC()
		out.ClientRefusedAt = &at
	}
	return out, nil
}

// ListOrganizationOAuthApplications lists the applications of the organization of the caller.
func (s *Server) ListOrganizationOAuthApplications(ctx context.Context, in adminapi.ListOrganizationOAuthApplicationsInput) (*adminapi.OrganizationOAuthApplicationList, error) {
	out := &adminapi.OrganizationOAuthApplicationList{Items: []adminapi.OrganizationOAuthApplication{}}
	err := s.inOrganization(ctx, in.Organization, func(ctx context.Context, tx store.Tx, org organization.ID) error {
		rows, err := queries.New(tx).ListOrganizationOAuthApplications(ctx)
		if err != nil {
			return err
		}
		times, err := secretTimes(ctx, tx, org)
		if err != nil {
			return err
		}
		for _, r := range rows {
			v, err := applicationView(r, times[r.ID])
			if err != nil {
				return err
			}
			out.Items = append(out.Items, v)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// GetOrganizationOAuthApplication reads an application.
func (s *Server) GetOrganizationOAuthApplication(ctx context.Context, in adminapi.GetOrganizationOAuthApplicationInput) (*adminapi.OrganizationOAuthApplication, error) {
	var out adminapi.OrganizationOAuthApplication
	err := s.inOrganization(ctx, in.Organization, func(ctx context.Context, tx store.Tx, org organization.ID) error {
		row, err := queries.New(tx).GetOrganizationOAuthApplication(ctx, in.Name)
		if admin.IsNoRowsErr(err) {
			return admin.ErrNotFound
		}
		if err != nil {
			return err
		}
		times, err := secretTimes(ctx, tx, org)
		if err != nil {
			return err
		}
		out, err = applicationView(row, times[row.ID])
		return err
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// PutOrganizationOAuthApplication registers or replaces an application. A replace is complete: a member that is absent
// takes its default, but the client secret, when absent, is kept, unless the application sends it elsewhere or is
// another client: then it is required. A change that voids the consents is carried out and said.
func (s *Server) PutOrganizationOAuthApplication(ctx context.Context, in adminapi.PutOrganizationOAuthApplicationInput) (*adminapi.OrganizationOAuthApplication, error) {
	if err := s.gate(ctx); err != nil {
		return nil, err
	}
	b := in.Body
	want, err := application.Application{Name: in.Name, Description: b.Description, BaseURL: b.BaseURL,
		AuthorizationURL: b.AuthorizationURL, TokenURL: b.TokenURL, RevocationURL: b.RevocationURL, ClientID: b.ClientID,
		ClientAuth: string(b.ClientAuth), Scopes: b.Scopes, AuthorizationParams: b.AuthorizationParams, Enabled: b.Enabled}.Canonical()
	if f := fieldError(err); f != nil {
		return nil, admin.InvalidFields([]adminapi.FieldError{*f})
	}
	if err != nil {
		return nil, err
	}
	if b.ClientSecret != "" {
		if f := fieldError(application.CheckClientSecret(b.ClientSecret)); f != nil {
			return nil, admin.InvalidFields([]adminapi.FieldError{*f})
		}
	}
	if want.Scopes == nil {
		want.Scopes = []string{}
	}
	if want.AuthorizationParams == nil {
		want.AuthorizationParams = map[string]string{}
	}
	params, err := json.Marshal(want.AuthorizationParams)
	if err != nil {
		return nil, err
	}
	p := admin.PrincipalOf(ctx)
	if p.OrganizationID.IsZero() {
		return nil, admin.ErrNotFound
	}
	// Before the work transaction: the key is made in a transaction of its own.
	if err := s.o.Keys.EnsureOrganizationKey(ctx, p.OrganizationID); err != nil {
		return nil, err
	}
	var out adminapi.OrganizationOAuthApplication
	err = s.inOrganization(ctx, in.Organization, func(ctx context.Context, tx store.Tx, org organization.ID) error {
		q := queries.New(tx)
		cur, err := q.LockOrganizationOAuthApplication(ctx, want.Name)
		created := admin.IsNoRowsErr(err)
		if err != nil && !created {
			return err
		}
		id, voided, action := cur.ID, false, applicationResource+".update"
		if created {
			if b.ClientSecret == "" {
				return admin.Invalid("client_secret", "is required when the application is created")
			}
			action = applicationResource + ".create"
			if id, err = q.NewConnectionCredentialID(ctx); err != nil {
				return err
			}
		} else {
			had, err := applicationOf(cur)
			if err != nil {
				return err
			}
			if had.SecretMoved(want) && b.ClientSecret == "" {
				return admin.Invalid("client_secret", "is required when token_url, revocation_url or client_id change")
			}
			voided = had.VersionChanged(want)
		}
		if b.ClientSecret != "" {
			if err := s.o.Keys.PutOrganizationSecret(ctx, tx, org, application.Purpose, id, secret.New(b.ClientSecret)); err != nil {
				return err
			}
		}
		var row queries.PandokosOrganizationOauthApplication
		if created {
			row, err = q.InsertOrganizationOAuthApplication(ctx, queries.InsertOrganizationOAuthApplicationParams{
				OrganizationID: org.String(), ID: id, Name: want.Name, Description: want.Description, BaseUrl: want.BaseURL,
				AuthorizationUrl: want.AuthorizationURL, TokenUrl: want.TokenURL, RevocationUrl: admin.NilIfEmpty(want.RevocationURL),
				ClientID: want.ClientID, ClientAuth: want.ClientAuth, Scopes: want.Scopes, AuthorizationParams: string(params), Enabled: want.Enabled})
		} else {
			row, err = q.UpdateOrganizationOAuthApplication(ctx, queries.UpdateOrganizationOAuthApplicationParams{
				ID: id, Description: want.Description, BaseUrl: want.BaseURL, AuthorizationUrl: want.AuthorizationURL,
				TokenUrl: want.TokenURL, RevocationUrl: admin.NilIfEmpty(want.RevocationURL), ClientID: want.ClientID,
				ClientAuth: want.ClientAuth, Scopes: want.Scopes, AuthorizationParams: string(params), Enabled: want.Enabled,
				SecretWritten: b.ClientSecret != ""})
		}
		if kind, _, ok := store.ConstraintViolation(err); ok && kind == "unique" {
			return admin.ErrConflict
		}
		if err != nil {
			return err
		}
		times, err := secretTimes(ctx, tx, org)
		if err != nil {
			return err
		}
		if out, err = applicationView(row, times[row.ID]); err != nil {
			return err
		}
		out.ConsentsVoided = adminapi.Value(voided)
		detail := applicationDetail(want)
		detail["secret_changed"], detail["consents_voided"] = b.ClientSecret != "", voided
		return audit.RecordOrganization(ctx, tx, org, admin.TenantEvent(ctx, action, applicationResource, row.ID, detail))
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// applicationDetail is what an audit row says of an application: its members, none of which is a secret.
func applicationDetail(a application.Application) map[string]any {
	return map[string]any{"name": a.Name, "description": a.Description, "base_url": a.BaseURL, "authorization_url": a.AuthorizationURL,
		"token_url": a.TokenURL, "revocation_url": a.RevocationURL, "client_id": a.ClientID, "client_auth": a.ClientAuth,
		"scopes": a.Scopes, "authorization_params": a.AuthorizationParams, "enabled": a.Enabled}
}

// DeleteOrganizationOAuthApplication deletes the record of an application's secret, and the application with it by the
// cascade. A connection that names the application, of whatever tenant, refuses it; the answer names none.
func (s *Server) DeleteOrganizationOAuthApplication(ctx context.Context, in adminapi.DeleteOrganizationOAuthApplicationInput) (*adminapi.NoContent, error) {
	err := s.inOrganization(ctx, in.Organization, func(ctx context.Context, tx store.Tx, org organization.ID) error {
		row, err := queries.New(tx).LockOrganizationOAuthApplication(ctx, in.Name)
		if admin.IsNoRowsErr(err) {
			return admin.ErrNotFound
		}
		if err != nil {
			return err
		}
		had, err := applicationOf(row)
		if err != nil {
			return err
		}
		n, err := kqueries.New(tx).DeleteOrganizationSecretRecord(ctx, kqueries.DeleteOrganizationSecretRecordParams{
			Organization: org.String(), ID: row.ID, Purpose: application.Purpose})
		if kind, _, ok := store.ConstraintViolation(err); ok && kind == "foreign_key" {
			return admin.InvalidState("name", "a connection names the application: disable it instead")
		}
		if err != nil {
			return err
		}
		if n != 1 {
			return admin.ErrNotFound
		}
		return audit.RecordOrganization(ctx, tx, org, admin.TenantEvent(ctx, applicationResource+".delete", applicationResource, row.ID, applicationDetail(had)))
	})
	if err != nil {
		return nil, err
	}
	return &adminapi.NoContent{}, nil
}

// ListTenantOAuthApplications lists the applications of the tenant's organization, as a tenant reads them.
func (s *Server) ListTenantOAuthApplications(ctx context.Context, in adminapi.ListTenantOAuthApplicationsInput) (*adminapi.TenantOAuthApplicationList, error) {
	out := &adminapi.TenantOAuthApplicationList{Items: []adminapi.TenantOAuthApplication{}}
	err := s.inTenant(ctx, in.Tenant, func(ctx context.Context, ses *session) error {
		rows, err := ses.q.ListTenantOAuthApplications(ctx)
		if err != nil {
			return err
		}
		for _, r := range rows {
			out.Items = append(out.Items, adminapi.TenantOAuthApplication{Name: r.Name, Description: r.Description,
				BaseURL: r.BaseUrl, Scopes: append([]string{}, r.Scopes...), Enabled: r.Enabled})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
