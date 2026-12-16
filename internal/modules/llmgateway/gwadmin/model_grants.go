package gwadmin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

// The grants of models to organizations and of organizations to tenants (sprint 13.3, part C4) answer 501 until then.

// ListModelGrants is not implemented yet.
func (s *server) ListModelGrants(context.Context, adminapi.ListModelGrantsInput) (*adminapi.ModelOrganizationGrantList, error) {
	return nil, admin.ErrNotImplemented
}

// GrantModel is not implemented yet.
func (s *server) GrantModel(context.Context, adminapi.GrantModelInput) (*adminapi.ModelOrganizationGrant, error) {
	return nil, admin.ErrNotImplemented
}

// RevokeModelGrant is not implemented yet.
func (s *server) RevokeModelGrant(context.Context, adminapi.RevokeModelGrantInput) (*adminapi.ModelOrganizationGrant, error) {
	return nil, admin.ErrNotImplemented
}

// ListOrganizationModelGrants is not implemented yet.
func (s *server) ListOrganizationModelGrants(context.Context, adminapi.ListOrganizationModelGrantsInput) (*adminapi.OrganizationModelGrantList, error) {
	return nil, admin.ErrNotImplemented
}

// GrantOrganizationModel is not implemented yet.
func (s *server) GrantOrganizationModel(context.Context, adminapi.GrantOrganizationModelInput) (*adminapi.ModelGrant, error) {
	return nil, admin.ErrNotImplemented
}

// RevokeOrganizationModel is not implemented yet.
func (s *server) RevokeOrganizationModel(context.Context, adminapi.RevokeOrganizationModelInput) (*adminapi.ModelGrant, error) {
	return nil, admin.ErrNotImplemented
}
