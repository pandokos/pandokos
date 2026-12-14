package admin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

// ListOrganizationIssuers is not implemented yet (part C5 of sprint 13.2).
func (s *server) ListOrganizationIssuers(_ context.Context, _ adminapi.ListOrganizationIssuersInput) (*adminapi.OrganizationIssuerList, error) {
	return nil, ErrNotImplemented
}

// CreateOrganizationIssuer is not implemented yet (part C5 of sprint 13.2).
func (s *server) CreateOrganizationIssuer(_ context.Context, _ adminapi.CreateOrganizationIssuerInput) (*adminapi.OrganizationIssuer, error) {
	return nil, ErrNotImplemented
}

// GetOrganizationIssuer is not implemented yet (part C5 of sprint 13.2).
func (s *server) GetOrganizationIssuer(_ context.Context, _ adminapi.GetOrganizationIssuerInput) (*adminapi.OrganizationIssuer, error) {
	return nil, ErrNotImplemented
}

// UpdateOrganizationIssuer is not implemented yet (part C5 of sprint 13.2).
func (s *server) UpdateOrganizationIssuer(_ context.Context, _ adminapi.UpdateOrganizationIssuerInput) (*adminapi.OrganizationIssuer, error) {
	return nil, ErrNotImplemented
}

// DeleteOrganizationIssuer is not implemented yet (part C5 of sprint 13.2).
func (s *server) DeleteOrganizationIssuer(_ context.Context, _ adminapi.DeleteOrganizationIssuerInput) (*adminapi.NoContent, error) {
	return nil, ErrNotImplemented
}
