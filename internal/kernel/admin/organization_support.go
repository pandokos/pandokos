package admin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

// ListOrganizationSupportActions is not implemented yet (part C8 of sprint 13.2).
func (s *server) ListOrganizationSupportActions(_ context.Context, _ adminapi.ListOrganizationSupportActionsInput) (*adminapi.SupportActionList, error) {
	return nil, ErrNotImplemented
}

// OpenOrganizationSupportAction is not implemented yet (part C8 of sprint 13.2).
func (s *server) OpenOrganizationSupportAction(_ context.Context, _ adminapi.OpenOrganizationSupportActionInput) (*adminapi.SupportAction, error) {
	return nil, ErrNotImplemented
}

// GetOrganizationSupportAction is not implemented yet (part C8 of sprint 13.2).
func (s *server) GetOrganizationSupportAction(_ context.Context, _ adminapi.GetOrganizationSupportActionInput) (*adminapi.SupportAction, error) {
	return nil, ErrNotImplemented
}

// CloseOrganizationSupportAction is not implemented yet (part C8 of sprint 13.2).
func (s *server) CloseOrganizationSupportAction(_ context.Context, _ adminapi.CloseOrganizationSupportActionInput) (*adminapi.SupportAction, error) {
	return nil, ErrNotImplemented
}
