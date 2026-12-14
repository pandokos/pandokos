package admin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

// ListLegacyIdentities is not implemented yet (part C4 of sprint 13.2).
func (s *server) ListLegacyIdentities(_ context.Context, _ adminapi.ListLegacyIdentitiesInput) (*adminapi.LegacyIdentityList, error) {
	return nil, ErrNotImplemented
}

// ConvertPlatformIssuer is not implemented yet (part C4 of sprint 13.2).
func (s *server) ConvertPlatformIssuer(_ context.Context, _ adminapi.ConvertPlatformIssuerInput) (*adminapi.PlatformIssuerConversion, error) {
	return nil, ErrNotImplemented
}
