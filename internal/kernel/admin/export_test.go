package admin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// OrganizationTenantID is organizationTenantID, for the tests.
func OrganizationTenantID(ctx context.Context, q *queries.Queries, ref string) (string, error) {
	return (&server{}).organizationTenantID(ctx, q, ref)
}
