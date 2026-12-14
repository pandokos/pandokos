package gwadmin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

// ListOrganizationTenantCredentials is not implemented yet (part C8 of sprint 13.2).
func (s *server) ListOrganizationTenantCredentials(_ context.Context, _ adminapi.ListOrganizationTenantCredentialsInput) (*adminapi.CredentialList, error) {
	return nil, admin.ErrNotImplemented
}

// GetOrganizationTenantCredential is not implemented yet (part C8 of sprint 13.2).
func (s *server) GetOrganizationTenantCredential(_ context.Context, _ adminapi.GetOrganizationTenantCredentialInput) (*adminapi.Credential, error) {
	return nil, admin.ErrNotImplemented
}

// DisableOrganizationTenantCredential is not implemented yet (part C8 of sprint 13.2).
func (s *server) DisableOrganizationTenantCredential(_ context.Context, _ adminapi.DisableOrganizationTenantCredentialInput) (*adminapi.Credential, error) {
	return nil, admin.ErrNotImplemented
}

// RevokeOrganizationTenantCredential is not implemented yet (part C8 of sprint 13.2).
func (s *server) RevokeOrganizationTenantCredential(_ context.Context, _ adminapi.RevokeOrganizationTenantCredentialInput) (*adminapi.Credential, error) {
	return nil, admin.ErrNotImplemented
}
