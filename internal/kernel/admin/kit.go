package admin

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
)

// This file is the kit of the administration API (sprint 14.3, section 5.5): what the handlers of the
// kernel and of a module share. The kernel's server and a module's server embed *Base; what a module's
// handlers need besides is exported here, by name, and nothing else of this package is reachable from a
// module. The kit is the transaction helpers (InTenantPath, InPlatform), the request state (RequestID,
// PrincipalOf), the audit builders (TenantEvent, PlatformEvent, RecordDataKey), the cursor, the errors
// (ErrNotFound, ErrConflict, ErrInvalidState, Invalid, InvalidState, InvalidFields, FieldsError), the time
// zone and the active currency of a tenant (the columns are the tenant's, over the Zones port), the stream
// of an export with its counter, and the small pure helpers of helpers.go.

// BaseOptions are what NewBase needs.
type BaseOptions struct {
	Logger *slog.Logger     // required
	DB     *store.DB        // required: the admin pool
	Now    func() time.Time // time.Now when nil
	// Pin is what a silo cell serves, an organization or a tenant; the zero value is a pool cell (sprint 8.3, section 5.1): the
	// routes of another tenant or organization answer 404 and createOrganization 409 cell_pinned.
	Pin tenant.Pin
	// OnPinRefusal, when set, is called with the guard ("admin" for a route of another tenant, "create" for
	// createTenant) each time the pin refuses a request.
	OnPinRefusal func(guard string)
	// DefaultCurrency is pricing.default_currency: the active currency of a tenant that chose none; USD
	// when empty.
	DefaultCurrency string
	// Zones is the calendar of the time zone of a tenant (required).
	Zones Zones
	// PriceDetailRead is the permission that reads what the audit log withholds of the price actions
	// (PriceDetailActions): the permission of the module that writes those actions.
	PriceDetailRead string
}

// Base is what the handlers of the administration API share: the kernel's server and a module's embed it.
type Base struct {
	// stats are the counters of the handler; the export counters are here, so that the export of a module
	// counts where it did.
	stats adminCounters
	log   *slog.Logger
	db    *store.DB
	now   func() time.Time
	// pin and onPinRefusal are BaseOptions.Pin and BaseOptions.OnPinRefusal.
	pin          tenant.Pin
	onPinRefusal func(guard string)
	// defaultCurrency is BaseOptions.DefaultCurrency, USD when that is empty.
	defaultCurrency string
	zones           Zones
	// priceDetailRead is BaseOptions.PriceDetailRead.
	priceDetailRead string
}

// NewBase builds the kit of the administration API.
func NewBase(o BaseOptions) (*Base, error) {
	switch {
	case o.Logger == nil:
		return nil, errors.New("admin: Base needs a Logger")
	case o.DB == nil:
		return nil, errors.New("admin: Base needs a DB")
	case o.Zones == nil:
		return nil, errors.New("admin: Base needs Zones")
	}
	b := &Base{log: o.Logger, db: o.DB, now: o.Now, pin: o.Pin, onPinRefusal: o.OnPinRefusal, defaultCurrency: o.DefaultCurrency, zones: o.Zones, priceDetailRead: o.PriceDetailRead}
	if b.now == nil {
		b.now = time.Now
	}
	if b.defaultCurrency == "" {
		b.defaultCurrency = "USD"
	}
	return b, nil
}

// Logger returns the logger of the handlers.
func (b *Base) Logger() *slog.Logger { return b.log }

// DB returns the admin pool.
func (b *Base) DB() *store.DB { return b.db }

// Now returns the time of the handlers' clock.
func (b *Base) Now() time.Time { return b.now() }

// DefaultCurrency returns the active currency of a tenant that chose none.
func (b *Base) DefaultCurrency() string { return b.defaultCurrency }

// InTenantPath runs fn in the session of the tenant named by a path, with the statements bound to it. For a request
// that runs under a support action of an organization the session is the organization's transaction with the tenant
// bound, after the action is read again (store.DB.WithTenant says how); the handlers of a module get the same from
// their own WithTenant calls, since the context carries the action.
func (s *Base) InTenantPath(ctx context.Context, tenantText string, fn func(ctx context.Context, tx store.Tx, q *queries.Queries, tid tenant.ID) error) error {
	tid, err := TenantID(tenantText)
	if err != nil {
		return err
	}
	return s.db.WithTenant(ctx, tid, func(ctx context.Context, tx store.Tx) error { return fn(ctx, tx, queries.New(tx), tid) })
}

// InOrganizationTenantPath runs fn in the caller's organization transaction with the tenant bound, after the
// database confirmed that the tenant is the organization's; otherwise the 404 of an unknown tenant, the same for a
// tenant that does not exist, that is another organization's and that is not a tenant ID. The organization that the
// path names must be the caller's own, by ID or by name.
func (s *Base) InOrganizationTenantPath(ctx context.Context, organizationText, tenantText string, fn func(ctx context.Context, tx store.Tx, q *queries.Queries, tid tenant.ID) error) error {
	p := PrincipalOf(ctx)
	if p.OrganizationID.IsZero() || (organizationText != p.OrganizationID.String() && organizationText != p.OrganizationName) {
		return ErrNotFound
	}
	tid, err := TenantID(tenantText)
	if err != nil {
		return err
	}
	return s.db.WithOrganization(ctx, p.OrganizationID, func(ctx context.Context, tx store.Tx) error {
		if err := store.BindOrganizationTenant(ctx, tx, tid); err != nil {
			if errors.Is(err, store.ErrNotInOrganization) {
				return ErrNotFound
			}
			return err
		}
		return fn(ctx, tx, queries.New(tx), tid)
	})
}

// InPlatform runs fn in a platform transaction with the statements bound to it.
func (s *Base) InPlatform(ctx context.Context, fn func(ctx context.Context, tx store.Tx, q *queries.Queries) error) error {
	return s.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error { return fn(ctx, tx, queries.New(tx)) })
}

// RequestID returns the identifier of the request the context belongs to.
func RequestID(ctx context.Context) string { return stateOf(ctx).id }

// TenantEvent is the audit event of a successful change by the principal of the request in a
// tenant's log.
func TenantEvent(ctx context.Context, action, resourceType, resourceID string, detail map[string]any) audit.Event {
	return audit.Event{Actor: audit.ActorOf(PrincipalOf(ctx)), Action: action, ResourceType: resourceType, ResourceID: resourceID,
		Outcome: "success", RequestID: stateOf(ctx).id, Detail: detail}
}

// PlatformEvent is the audit event of an operation of the platform administrator.
func PlatformEvent(ctx context.Context, action, resourceType, resourceID string, detail map[string]any) audit.Event {
	return audit.Event{Actor: audit.ActorOf(PrincipalOf(ctx)), Action: action, ResourceType: resourceType, ResourceID: resourceID,
		Outcome: "success", RequestID: stateOf(ctx).id, Detail: detail}
}

// RecordDataKey audits the creation of a tenant's data key, when this write created it.
func RecordDataKey(ctx context.Context, tx store.Tx, tid tenant.ID, sealed vault.Sealed) error {
	if !sealed.DataKeyCreated {
		return nil
	}
	return audit.RecordTenant(ctx, tx, tid, audit.Event{Actor: audit.ActorOf(PrincipalOf(ctx)), Action: "data_key.create", ResourceType: "data_key", ResourceID: "1",
		Outcome: "success", RequestID: stateOf(ctx).id, Detail: map[string]any{"version": sealed.KeyVersion, "kek_version": sealed.KEKVersion}})
}

// AfterRuleDeletion is a test seam (T-714): when set, the handlers that delete the rules of a subject
// fail the transaction after the rules are deleted, to prove that the subject and its rules stay. The
// kernel's deletion of a platform issuer and a module's hook both read it; nothing but a test sets it.
var AfterRuleDeletion func() error
