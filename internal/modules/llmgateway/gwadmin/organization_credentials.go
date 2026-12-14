package gwadmin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

// The oversight of an organization (sprint 13.2, section 5.8): the same metadata, disable and revoke as the
// platform's, in a tenant of the organization of the path only; the row of the audit log is the tenant's, with the
// organization's principal as actor. The platform side of the state ("platform") is recorded for it: the credential
// is changed from outside the tenant.

// ListOrganizationTenantCredentials lists the credentials of a tenant of the organization, as metadata.
func (s *server) ListOrganizationTenantCredentials(ctx context.Context, in adminapi.ListOrganizationTenantCredentialsInput) (*adminapi.CredentialList, error) {
	tid, err := admin.TenantID(in.Tenant)
	if err != nil {
		return nil, err
	}
	return s.listCredentials(ctx, tid, credentialSide{organization: in.Organization}, listQuery{in.Sort, in.Cursor, in.Limit, string(in.State), in.Provider})
}

// GetOrganizationTenantCredential reads the metadata of a credential of a tenant of the organization.
func (s *server) GetOrganizationTenantCredential(ctx context.Context, in adminapi.GetOrganizationTenantCredentialInput) (*adminapi.Credential, error) {
	tid, err := admin.TenantID(in.Tenant)
	if err != nil {
		return nil, err
	}
	return s.getCredential(ctx, tid, credentialSide{organization: in.Organization}, in.Credential)
}

// DisableOrganizationTenantCredential disables a credential of a tenant of the organization, with a reason.
func (s *server) DisableOrganizationTenantCredential(ctx context.Context, in adminapi.DisableOrganizationTenantCredentialInput) (*adminapi.Credential, error) {
	tid, err := admin.TenantID(in.Tenant)
	if err != nil {
		return nil, err
	}
	return s.changeState(ctx, tid, credentialSide{organization: in.Organization}, in.Credential, "disable", in.Body.Reason)
}

// RevokeOrganizationTenantCredential revokes a credential of a tenant of the organization, with a reason.
func (s *server) RevokeOrganizationTenantCredential(ctx context.Context, in adminapi.RevokeOrganizationTenantCredentialInput) (*adminapi.Credential, error) {
	tid, err := admin.TenantID(in.Tenant)
	if err != nil {
		return nil, err
	}
	return s.changeState(ctx, tid, credentialSide{organization: in.Organization}, in.Credential, "revoke", in.Body.Reason)
}
