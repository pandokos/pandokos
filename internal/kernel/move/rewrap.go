package move

import (
	"context"
	"fmt"
)

// Rewrap is a part-B-style stub, replaced by part C4 (rewrap of an organization): the tenant-move version is in the history, at the
// commit d14878d, before the package became internal/kernel/move (tenantmove/rewrap.go).
func Rewrap(context.Context, RewrapOptions) (*RewrapReport, error) {
	return nil, fmt.Errorf("move: rewrap of an organization: %w (part C4)", ErrNotImplemented)
}
