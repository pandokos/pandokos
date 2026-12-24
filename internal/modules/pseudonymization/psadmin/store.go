package psadmin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// Store is what the handlers ask of the storage of the vault: the methods of psstore.Store they use.
type Store interface {
	Read(ctx context.Context, t tenant.ID, name string) (*scope.State, psstore.Meta, error)
	Write(ctx context.Context, t tenant.ID, name string, read psstore.Meta, create bool, plan psstore.Plan,
		audit psstore.Audit) (scope.Plan, psstore.Meta, error)
	TouchUsed(ctx context.Context, t tenant.ID, read psstore.Meta, used []scope.Ref) error
	Restore(ctx context.Context, t tenant.ID, name string, refs []scope.Ref, use psstore.Use) (psstore.Meta, map[scope.Ref]scope.Shown, error)
	Check(ctx context.Context, t tenant.ID, name string, refs []scope.Ref) (psstore.Meta, map[scope.Ref]scope.Shown, error)
	Group(ctx context.Context, t tenant.ID, names []string, settings bool, fn func(context.Context, *psstore.Group) error) error
	Configure(ctx context.Context, t tenant.ID, name string, similarWords *bool, restore *canon.Mode,
		audit func(ctx context.Context, tx store.Tx, before, after psstore.Scope, created bool) error) (psstore.Scope, error)
	Describe(ctx context.Context, t tenant.ID, name string) (psstore.Scope, error)
	List(ctx context.Context, t tenant.ID, after string, limit int) ([]psstore.Scope, error)
	Settings(ctx context.Context, t tenant.ID) (psstore.Settings, error)
	UpdateSettings(ctx context.Context, t tenant.ID, c psstore.SettingsChange,
		audit func(ctx context.Context, tx store.Tx, before, after psstore.Settings) error) (psstore.Settings, error)
}

var _ Store = (*psstore.Store)(nil)
