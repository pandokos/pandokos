package admin

import (
	"context"
	"errors"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

// The sign-in provider of an organization (sprint 13.4, section 5.2). The routes exist and are authorized; the handlers
// answer 500 until the provider is registered here.

var errSigninProviderNotImplemented = errors.New("admin: the sign-in provider of an organization is not implemented")

// GetOrganizationSigninProvider reads the sign-in provider of the organization of the caller.
func (s *server) GetOrganizationSigninProvider(context.Context, adminapi.GetOrganizationSigninProviderInput) (*adminapi.OrganizationSigninProvider, error) {
	return nil, errSigninProviderNotImplemented
}

// PutOrganizationSigninProvider registers or replaces the sign-in provider of the organization of the caller.
func (s *server) PutOrganizationSigninProvider(context.Context, adminapi.PutOrganizationSigninProviderInput) (*adminapi.OrganizationSigninProvider, error) {
	return nil, errSigninProviderNotImplemented
}

// DeleteOrganizationSigninProvider deletes the sign-in provider of the organization of the caller.
func (s *server) DeleteOrganizationSigninProvider(context.Context, adminapi.DeleteOrganizationSigninProviderInput) (*adminapi.OrganizationSigninProvider, error) {
	return nil, errSigninProviderNotImplemented
}
