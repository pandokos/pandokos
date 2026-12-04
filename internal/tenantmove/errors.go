package tenantmove

import (
	"errors"
	"strings"
)

// ErrNotImplemented is returned by the entry points that are not written yet.
var ErrNotImplemented = errors.New("tenantmove: not implemented")

// Refusal is a preflight that stopped a command before anything was written: the tool exits with code 3
// and prints each reason on its own line.
type Refusal struct{ Reasons []string }

// Error joins the reasons.
func (r *Refusal) Error() string { return "tenantmove: refused: " + strings.Join(r.Reasons, "; ") }
