package admin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// OrganizationTenantID is organizationTenantID, for the tests.
func OrganizationTenantID(ctx context.Context, q *queries.Queries, ref string) (string, error) {
	return (&server{}).organizationTenantID(ctx, q, ref)
}

// SetAfterSupportBinding sets the seam that runs once the support action of a request is bound, before the work
// transaction, and returns the function that clears it.
func SetAfterSupportBinding(f func(ctx context.Context)) (restore func()) {
	afterSupportBinding.Store(&f)
	return func() { afterSupportBinding.Store(nil) }
}

// SetBeforeIdempotencyFinish sets the seam that runs after the handler and before the claim of the request is stored
// or released, and returns the function that clears it.
func SetBeforeIdempotencyFinish(f func()) (restore func()) {
	beforeIdempotencyFinish.Store(&f)
	return func() { beforeIdempotencyFinish.Store(nil) }
}
