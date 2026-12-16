package gwadmin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

// The usage totals of an organization per tenant and of the platform per organization (sprint 13.3, part C6) answer 501 until then.

// GetOrganizationUsageReport is not implemented yet.
func (s *server) GetOrganizationUsageReport(context.Context, adminapi.GetOrganizationUsageReportInput) (*adminapi.OrganizationUsageReport, error) {
	return nil, admin.ErrNotImplemented
}

// ExportOrganizationUsage is not implemented yet.
func (s *server) ExportOrganizationUsage(context.Context, adminapi.ExportOrganizationUsageInput) (*adminapi.Stream, error) {
	return nil, admin.ErrNotImplemented
}

// GetPlatformUsageReport is not implemented yet.
func (s *server) GetPlatformUsageReport(context.Context, adminapi.GetPlatformUsageReportInput) (*adminapi.PlatformUsageReport, error) {
	return nil, admin.ErrNotImplemented
}

// ExportPlatformUsage is not implemented yet.
func (s *server) ExportPlatformUsage(context.Context, adminapi.ExportPlatformUsageInput) (*adminapi.Stream, error) {
	return nil, admin.ErrNotImplemented
}
