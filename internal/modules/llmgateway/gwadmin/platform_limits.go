package gwadmin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/pricing"
)

// The ceilings of the platform on organizations and of organizations on tenants (sprint 13.3, part C4) answer 501 until then.

// observedText is the decimal of the column without trailing zeros.
func observedText(s string) string {
	d, err := pricing.ParseDecimal(s)
	if err != nil {
		return s
	}
	return d.String()
}

// ListPlatformLimits is not implemented yet.
func (s *server) ListPlatformLimits(context.Context, adminapi.ListPlatformLimitsInput) (*adminapi.PlatformLimitList, error) {
	return nil, admin.ErrNotImplemented
}

// CreatePlatformLimit is not implemented yet.
func (s *server) CreatePlatformLimit(context.Context, adminapi.CreatePlatformLimitInput) (*adminapi.PlatformLimit, error) {
	return nil, admin.ErrNotImplemented
}

// GetPlatformLimit is not implemented yet.
func (s *server) GetPlatformLimit(context.Context, adminapi.GetPlatformLimitInput) (*adminapi.PlatformLimit, error) {
	return nil, admin.ErrNotImplemented
}

// UpdatePlatformLimit is not implemented yet.
func (s *server) UpdatePlatformLimit(context.Context, adminapi.UpdatePlatformLimitInput) (*adminapi.PlatformLimit, error) {
	return nil, admin.ErrNotImplemented
}

// DeletePlatformLimit is not implemented yet.
func (s *server) DeletePlatformLimit(context.Context, adminapi.DeletePlatformLimitInput) (*adminapi.PlatformLimit, error) {
	return nil, admin.ErrNotImplemented
}

// ListOrganizationPlatformLimits is not implemented yet.
func (s *server) ListOrganizationPlatformLimits(context.Context, adminapi.ListOrganizationPlatformLimitsInput) (*adminapi.PlatformLimitList, error) {
	return nil, admin.ErrNotImplemented
}

// GetOrganizationLimitTimeZone is not implemented yet.
func (s *server) GetOrganizationLimitTimeZone(context.Context, adminapi.GetOrganizationLimitTimeZoneInput) (*adminapi.OrganizationLimitTimeZone, error) {
	return nil, admin.ErrNotImplemented
}

// SetOrganizationLimitTimeZone is not implemented yet.
func (s *server) SetOrganizationLimitTimeZone(context.Context, adminapi.SetOrganizationLimitTimeZoneInput) (*adminapi.OrganizationLimitTimeZone, error) {
	return nil, admin.ErrNotImplemented
}

// ListOrganizationLimits is not implemented yet.
func (s *server) ListOrganizationLimits(context.Context, adminapi.ListOrganizationLimitsInput) (*adminapi.OrganizationLimitList, error) {
	return nil, admin.ErrNotImplemented
}

// CreateOrganizationLimit is not implemented yet.
func (s *server) CreateOrganizationLimit(context.Context, adminapi.CreateOrganizationLimitInput) (*adminapi.OrganizationLimit, error) {
	return nil, admin.ErrNotImplemented
}

// GetOrganizationLimit is not implemented yet.
func (s *server) GetOrganizationLimit(context.Context, adminapi.GetOrganizationLimitInput) (*adminapi.OrganizationLimit, error) {
	return nil, admin.ErrNotImplemented
}

// UpdateOrganizationLimit is not implemented yet.
func (s *server) UpdateOrganizationLimit(context.Context, adminapi.UpdateOrganizationLimitInput) (*adminapi.OrganizationLimit, error) {
	return nil, admin.ErrNotImplemented
}

// DeleteOrganizationLimit is not implemented yet.
func (s *server) DeleteOrganizationLimit(context.Context, adminapi.DeleteOrganizationLimitInput) (*adminapi.OrganizationLimit, error) {
	return nil, admin.ErrNotImplemented
}

// ListTenantOrganizationLimits is not implemented yet.
func (s *server) ListTenantOrganizationLimits(context.Context, adminapi.ListTenantOrganizationLimitsInput) (*adminapi.AppliedCeilingList, error) {
	return nil, admin.ErrNotImplemented
}
