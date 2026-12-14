package admin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

// ListOrganizationSubjectMappings is not implemented yet (part C5 of sprint 13.2).
func (s *server) ListOrganizationSubjectMappings(_ context.Context, _ adminapi.ListOrganizationSubjectMappingsInput) (*adminapi.OrganizationSubjectMappingList, error) {
	return nil, ErrNotImplemented
}

// CreateOrganizationSubjectMapping is not implemented yet (part C5 of sprint 13.2).
func (s *server) CreateOrganizationSubjectMapping(_ context.Context, _ adminapi.CreateOrganizationSubjectMappingInput) (*adminapi.OrganizationSubjectMapping, error) {
	return nil, ErrNotImplemented
}

// GetOrganizationSubjectMapping is not implemented yet (part C5 of sprint 13.2).
func (s *server) GetOrganizationSubjectMapping(_ context.Context, _ adminapi.GetOrganizationSubjectMappingInput) (*adminapi.OrganizationSubjectMapping, error) {
	return nil, ErrNotImplemented
}

// DeleteOrganizationSubjectMapping is not implemented yet (part C5 of sprint 13.2).
func (s *server) DeleteOrganizationSubjectMapping(_ context.Context, _ adminapi.DeleteOrganizationSubjectMappingInput) (*adminapi.NoContent, error) {
	return nil, ErrNotImplemented
}
