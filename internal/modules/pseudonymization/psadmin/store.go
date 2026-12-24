package psadmin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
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
	Active(ctx context.Context, t tenant.ID) error
	ExportPiece(ctx context.Context, t tenant.ID, scopeID string, after psstore.Cursor,
		record func(context.Context, store.Tx, []psstore.Value) error) ([]psstore.Value, psstore.Cursor, error)
	UpdateSettings(ctx context.Context, t tenant.ID, c psstore.SettingsChange,
		audit func(ctx context.Context, tx store.Tx, before, after psstore.Settings) error) (psstore.Settings, error)
	OrganizationExport(ctx context.Context, org organization.ID) (psstore.Destination, error)
	PutOrganizationExport(ctx context.Context, org organization.ID, c psstore.DestinationChange,
		audit func(ctx context.Context, tx store.Tx, before, after psstore.Destination) error) (psstore.Destination, error)
	DeleteOrganizationExport(ctx context.Context, org organization.ID,
		audit func(ctx context.Context, tx store.Tx, had psstore.Destination) error) (psstore.Destination, error)
	PutPolicy(ctx context.Context, t tenant.ID, p policy.Policy, mayWeaken bool, record psstore.Record) (psstore.Change, error)
	DeletePolicy(ctx context.Context, t tenant.ID, name string, mayWeaken bool, record psstore.Record) (psstore.Change, error)
	SetBinding(ctx context.Context, t tenant.ID, account string, to psstore.Target, mayWeaken bool,
		record psstore.Record) (psstore.Change, error)
	Policy(ctx context.Context, t tenant.ID, name string, content bool) (psstore.PolicyRow, error)
	Policies(ctx context.Context, t tenant.ID, after string, limit int) ([]psstore.PolicyRow, error)
	Bindings(ctx context.Context, t tenant.ID, after string, limit int) ([]psstore.Binding, error)
	ServiceAccount(ctx context.Context, t tenant.ID, account string) error
	Account(ctx context.Context, t tenant.ID, account string) (psstore.AccountPolicy, error)
	AppliedPolicy(ctx context.Context, t tenant.ID, account string) (psstore.Applied, error)
}

var _ Store = (*psstore.Store)(nil)
