package admin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

// ListOrganizationUsers is not implemented yet (part P1 of sprint 13.2).
func (s *server) ListOrganizationUsers(_ context.Context, _ adminapi.ListOrganizationUsersInput) (*adminapi.OrganizationUserList, error) {
	return nil, ErrNotImplemented
}

// CreateOrganizationUser is not implemented yet (part P1 of sprint 13.2).
func (s *server) CreateOrganizationUser(_ context.Context, _ adminapi.CreateOrganizationUserInput) (*adminapi.OrganizationUserPassword, error) {
	return nil, ErrNotImplemented
}

// GetOrganizationUser is not implemented yet (part P1 of sprint 13.2).
func (s *server) GetOrganizationUser(_ context.Context, _ adminapi.GetOrganizationUserInput) (*adminapi.OrganizationUser, error) {
	return nil, ErrNotImplemented
}

// UpdateOrganizationUser is not implemented yet (part P1 of sprint 13.2).
func (s *server) UpdateOrganizationUser(_ context.Context, _ adminapi.UpdateOrganizationUserInput) (*adminapi.OrganizationUser, error) {
	return nil, ErrNotImplemented
}

// DisableOrganizationUser is not implemented yet (part P1 of sprint 13.2).
func (s *server) DisableOrganizationUser(_ context.Context, _ adminapi.DisableOrganizationUserInput) (*adminapi.OrganizationUser, error) {
	return nil, ErrNotImplemented
}

// EnableOrganizationUser is not implemented yet (part P1 of sprint 13.2).
func (s *server) EnableOrganizationUser(_ context.Context, _ adminapi.EnableOrganizationUserInput) (*adminapi.OrganizationUser, error) {
	return nil, ErrNotImplemented
}

// UnlockOrganizationUser is not implemented yet (part P1 of sprint 13.2).
func (s *server) UnlockOrganizationUser(_ context.Context, _ adminapi.UnlockOrganizationUserInput) (*adminapi.OrganizationUser, error) {
	return nil, ErrNotImplemented
}

// ResetOrganizationUserPassword is not implemented yet (part P1 of sprint 13.2).
func (s *server) ResetOrganizationUserPassword(_ context.Context, _ adminapi.ResetOrganizationUserPasswordInput) (*adminapi.OrganizationUserPassword, error) {
	return nil, ErrNotImplemented
}

// RevokeOrganizationUserSessions is not implemented yet (part P1 of sprint 13.2).
func (s *server) RevokeOrganizationUserSessions(_ context.Context, _ adminapi.RevokeOrganizationUserSessionsInput) (*adminapi.SessionsRevoked, error) {
	return nil, ErrNotImplemented
}

// GetOrganizationUserMembership is not implemented yet (part P1 of sprint 13.2).
func (s *server) GetOrganizationUserMembership(_ context.Context, _ adminapi.GetOrganizationUserMembershipInput) (*adminapi.OrganizationUserMembership, error) {
	return nil, ErrNotImplemented
}

// PutOrganizationUserMembership is not implemented yet (part P1 of sprint 13.2).
func (s *server) PutOrganizationUserMembership(_ context.Context, _ adminapi.PutOrganizationUserMembershipInput) (*adminapi.OrganizationUserMembership, error) {
	return nil, ErrNotImplemented
}

// DeleteOrganizationUserMembership is not implemented yet (part P1 of sprint 13.2).
func (s *server) DeleteOrganizationUserMembership(_ context.Context, _ adminapi.DeleteOrganizationUserMembershipInput) (*adminapi.NoContent, error) {
	return nil, ErrNotImplemented
}
