package tenantmove

import "context"

// Release removes a moved tenant's rows at the source. Not implemented yet.
func Release(ctx context.Context, o ReleaseOptions) (*ReleaseReport, error) {
	_, _ = ctx, o
	return nil, ErrNotImplemented
}
