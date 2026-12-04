package tenantmove

import "context"

// Rewrap moves the data keys of a bundle from the source's key-encryption key to the destination's. Not
// implemented yet.
func Rewrap(ctx context.Context, o RewrapOptions) (*RewrapReport, error) {
	_, _ = ctx, o
	return nil, ErrNotImplemented
}

// Import writes a bundle into the destination cell in one transaction that proves itself. Not
// implemented yet.
func Import(ctx context.Context, o ImportOptions) (*ImportReport, error) {
	_, _ = ctx, o
	return nil, ErrNotImplemented
}

// Verify compares a cell's copy of the tenant with the bundle. Not implemented yet.
func Verify(ctx context.Context, o VerifyOptions) (*VerifyReport, error) {
	_, _ = ctx, o
	return nil, ErrNotImplemented
}

// Release removes a moved tenant's rows at the source. Not implemented yet.
func Release(ctx context.Context, o ReleaseOptions) (*ReleaseReport, error) {
	_, _ = ctx, o
	return nil, ErrNotImplemented
}
