package admin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

// ListPlatformSubjectMappings is not implemented yet (part C4 of sprint 13.2).
func (s *server) ListPlatformSubjectMappings(_ context.Context, _ adminapi.ListPlatformSubjectMappingsInput) (*adminapi.PlatformSubjectMappingList, error) {
	return nil, ErrNotImplemented
}

// CreatePlatformSubjectMapping is not implemented yet (part C4 of sprint 13.2).
func (s *server) CreatePlatformSubjectMapping(_ context.Context, _ adminapi.CreatePlatformSubjectMappingInput) (*adminapi.PlatformSubjectMapping, error) {
	return nil, ErrNotImplemented
}

// GetPlatformSubjectMapping is not implemented yet (part C4 of sprint 13.2).
func (s *server) GetPlatformSubjectMapping(_ context.Context, _ adminapi.GetPlatformSubjectMappingInput) (*adminapi.PlatformSubjectMapping, error) {
	return nil, ErrNotImplemented
}

// DeletePlatformSubjectMapping is not implemented yet (part C4 of sprint 13.2).
func (s *server) DeletePlatformSubjectMapping(_ context.Context, _ adminapi.DeletePlatformSubjectMappingInput) (*adminapi.NoContent, error) {
	return nil, ErrNotImplemented
}
