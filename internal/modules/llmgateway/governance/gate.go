// Package governance holds the gateway's governance of organizations: the conversion of what v0.4 holds and the gate that
// holds the writes of grants and ceilings until it is complete (sprint 13.3, ADR 0092).
package governance

import (
	"context"
	"sync/atomic"

	"github.com/pandokos/pandokos/internal/kernel/store"
)

// Gate says whether the conversion is complete. Once it is, the answer never changes, so it is not asked again.
type Gate struct {
	db        *store.DB
	converted atomic.Bool
}

// NewGate builds the gate over the pool that reads the state of the conversion.
func NewGate(db *store.DB) *Gate { return &Gate{db: db} }

// Converted reports whether the operator declared the upgrade complete (the package function Converted), keeping only the answer true.
func (g *Gate) Converted(ctx context.Context) (bool, error) {
	if g.converted.Load() {
		return true, nil
	}
	done, err := Converted(ctx, g.db)
	if err != nil {
		return false, err
	}
	if done {
		g.converted.Store(true)
	}
	return done, nil
}
