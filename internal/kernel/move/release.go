package move

import (
	"context"
	"fmt"
)

// Release is a part-B-style stub, replaced by part C6 (release of an organization): the tenant-move version is in the history, at the
// commit d14878d, before the package became internal/kernel/move (tenantmove/release.go).
func Release(context.Context, ReleaseOptions) (*ReleaseReport, error) {
	return nil, fmt.Errorf("move: release of an organization: %w (part C6)", ErrNotImplemented)
}
