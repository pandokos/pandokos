package move

import (
	"context"
	"fmt"
)

// Verify is a part-B-style stub, replaced by part C5 (verify of an organization): the tenant-move version is in the history, at the
// commit d14878d, before the package became internal/kernel/move (tenantmove/verify.go).
func Verify(context.Context, VerifyOptions) (*VerifyReport, error) {
	return nil, fmt.Errorf("move: verify of an organization: %w (part C5)", ErrNotImplemented)
}
