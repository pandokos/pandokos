package psstore

import (
	"context"
	"errors"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// Options are what a Store is built from.
type Options struct {
	DB   *store.DB
	Keys *vault.Keyring
}

// Store keeps the vault. It does nothing yet.
type Store struct{}

// Meta is what a read says about a scope besides its content.
type Meta struct{ Exists bool }

// New returns a Store.
func New(Options) *Store { return &Store{} }

// Read is the read of a scope without its lock. Not written yet.
func (*Store) Read(context.Context, tenant.ID, string) (*scope.State, Meta, error) {
	return nil, Meta{}, errors.New("psstore: not written yet")
}

// Invalidate forgets what a notification of the database says is stale. Not written yet.
func (*Store) Invalidate(string) {}
