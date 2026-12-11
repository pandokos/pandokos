package admin

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// Part is what one module brings to the administration API: its operations and its hooks (sprint 14.3,
// section 5.5). Part C4 fills Routes and calls the hooks.
type Part struct {
	Owner  string
	Routes adminapi.Routes
	Hooks  Hooks
}

// Hooks are the points where the kernel's own operations ask a module. A nil function means nothing to do.
type Hooks struct {
	// CheckVirtualKey runs in the transaction that issues a virtual key: what the key says about the
	// module's resources (the pinned credential, the models) is valid, or a kit error.
	CheckVirtualKey func(ctx context.Context, tx store.Tx, id tenant.ID, credentialID string, models []string) error
	// VirtualKeyDetail adds to the detail of the audit record of a new key what the module knows about it.
	VirtualKeyDetail func(ctx context.Context, tx store.Tx, detail map[string]any, models []string) error
	// SubjectRemoved runs in the transaction that revokes a virtual key or deletes a subject mapping or a
	// token issuer; what it returns is merged into the detail of the audit record of the removal.
	SubjectRemoved func(ctx context.Context, tx store.Tx, r SubjectRemoval) (detail map[string]any, err error)
}

// SubjectRemoval says which subject was removed: Cause is key_revoked, subject_mapping_deleted or
// token_issuer_deleted, and CauseID the identifier of the key, the mapping or the issuer.
type SubjectRemoval struct {
	Cause    string
	CauseID  string
	TenantID tenant.ID
}

// Zones is the calendar the kernel needs for the time zone of a tenant: a port the kernel declares.
type Zones interface {
	// Canonical returns the name of the zone, or an error when it is unknown.
	Canonical(zone string) (string, error)
	// NextChange returns when a change of zone takes effect.
	NextChange(inForce string, now time.Time) (time.Time, error)
}

// BaseOptions are what NewBase needs.
type BaseOptions struct {
	Logger *slog.Logger     // required
	DB     *store.DB        // required: the admin pool
	Now    func() time.Time // time.Now when nil
}

// Base is what the handlers of the administration API share: the kernel's server and a module's embed it.
// Part C4 fills the kit with what the moved handlers use.
type Base struct {
	logger *slog.Logger
	db     *store.DB
	now    func() time.Time
}

// NewBase builds the kit of the administration API.
func NewBase(o BaseOptions) (*Base, error) {
	switch {
	case o.Logger == nil:
		return nil, errors.New("admin: Base needs a Logger")
	case o.DB == nil:
		return nil, errors.New("admin: Base needs a DB")
	}
	now := o.Now
	if now == nil {
		now = time.Now
	}
	return &Base{logger: o.Logger, db: o.DB, now: now}, nil
}
