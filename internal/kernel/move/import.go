package move

import (
	"context"
	"fmt"
)

// Import is a part-B-style stub, replaced by part C5 (import of an organization): the tenant-move version is in the history, at the
// commit d14878d, before the package became internal/kernel/move (tenantmove/import.go).
func Import(context.Context, ImportOptions) (*ImportReport, error) {
	return nil, fmt.Errorf("move: import of an organization: %w (part C5)", ErrNotImplemented)
}
