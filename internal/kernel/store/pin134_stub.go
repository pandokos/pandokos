//go:build sprint134

package store

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// Part B stub of sprint 13.4: part C1 writes the real methods in db.go and cells.go and deletes this file.

func (db *DB) ResolvePin(context.Context) error { return nil }

func (db *DB) PinAllowsTenant(context.Context, tenant.ID) (bool, error) { return true, nil }

func (db *DB) CellOutside(context.Context) (int64, error) { return 0, nil }
