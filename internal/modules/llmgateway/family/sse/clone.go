package sse

import "slices"

// CopyFraming returns a framing in the same state that shares nothing that changes.
func (f *Framing) CopyFraming() Framing {
	c := *f
	c.buf = slices.Clone(f.buf)
	return c
}
