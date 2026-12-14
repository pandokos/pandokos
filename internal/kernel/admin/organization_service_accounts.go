package admin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

// ListOrganizationServiceAccounts is not implemented yet (part C5 of sprint 13.2).
func (s *server) ListOrganizationServiceAccounts(_ context.Context, _ adminapi.ListOrganizationServiceAccountsInput) (*adminapi.OrganizationServiceAccountList, error) {
	return nil, ErrNotImplemented
}

// CreateOrganizationServiceAccount is not implemented yet (part C5 of sprint 13.2).
func (s *server) CreateOrganizationServiceAccount(_ context.Context, _ adminapi.CreateOrganizationServiceAccountInput) (*adminapi.OrganizationServiceAccount, error) {
	return nil, ErrNotImplemented
}

// GetOrganizationServiceAccount is not implemented yet (part C5 of sprint 13.2).
func (s *server) GetOrganizationServiceAccount(_ context.Context, _ adminapi.GetOrganizationServiceAccountInput) (*adminapi.OrganizationServiceAccount, error) {
	return nil, ErrNotImplemented
}

// UpdateOrganizationServiceAccount is not implemented yet (part C5 of sprint 13.2).
func (s *server) UpdateOrganizationServiceAccount(_ context.Context, _ adminapi.UpdateOrganizationServiceAccountInput) (*adminapi.OrganizationServiceAccount, error) {
	return nil, ErrNotImplemented
}

// DisableOrganizationServiceAccount is not implemented yet (part C5 of sprint 13.2).
func (s *server) DisableOrganizationServiceAccount(_ context.Context, _ adminapi.DisableOrganizationServiceAccountInput) (*adminapi.OrganizationServiceAccount, error) {
	return nil, ErrNotImplemented
}

// EnableOrganizationServiceAccount is not implemented yet (part C5 of sprint 13.2).
func (s *server) EnableOrganizationServiceAccount(_ context.Context, _ adminapi.EnableOrganizationServiceAccountInput) (*adminapi.OrganizationServiceAccount, error) {
	return nil, ErrNotImplemented
}
