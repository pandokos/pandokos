package limits

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	kqueries "github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/pricing"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
)

// OwnerLedger answers Ledger.Usage for the owner of a counter of either kind: a tenant, whose ledger is read in its
// session, or an organization, whose tenants' ledgers are summed in its session.
type OwnerLedger struct {
	Tenant       Ledger                                                // the ledger of a tenant
	Organization Ledger                                                // organization_usage_for_limits, organization session
	Known        func(ctx context.Context, id tenant.ID) (bool, error) // organization_known; asked once per identifier

	kinds sync.Map // tenant.ID -> bool, an identifier never changes kind
}

var _ Ledger = (*OwnerLedger)(nil)

// Usage reads the ledger of the kind the owner is.
func (l *OwnerLedger) Usage(ctx context.Context, owner tenant.ID, from, liveFrom, to time.Time) ([]UsageGroup, error) {
	org, err := l.isOrganization(ctx, owner)
	if err != nil {
		return nil, err
	}
	if org {
		return l.Organization.Usage(ctx, owner, from, liveFrom, to)
	}
	return l.Tenant.Usage(ctx, owner, from, liveFrom, to)
}

func (l *OwnerLedger) isOrganization(ctx context.Context, id tenant.ID) (bool, error) {
	if l.Known == nil {
		return false, nil
	}
	if v, ok := l.kinds.Load(id); ok {
		return v.(bool), nil
	}
	known, err := l.Known(ctx, id)
	if err != nil {
		return false, fmt.Errorf("limits: owner kind: %w", err)
	}
	l.kinds.Store(id, known)
	return known, nil
}

// OrganizationKnown returns the check of OwnerLedger.Known on a pool: whether an identifier is the one of an
// organization.
func OrganizationKnown(db *store.DB) func(ctx context.Context, id tenant.ID) (bool, error) {
	return func(ctx context.Context, id tenant.ID) (bool, error) {
		ctx, cancel := context.WithTimeout(ctx, usageTimeout)
		defer cancel()
		var known bool
		err := db.Unscoped(ctx, func(ctx context.Context, tx store.Tx) (err error) {
			known, err = kqueries.New(tx).OrganizationKnown(ctx, id.String())
			return err
		})
		return known, err
	}
}

type organizationLedger struct{ db *store.DB }

// NewOrganizationLedger returns the reader of the ledgers of the tenants of an organization, summed, on a pool that has
// the organization scope (the worker pool, or the admin pool for the capability check).
func NewOrganizationLedger(db *store.DB) Ledger { return &organizationLedger{db: db} }

// Usage runs AggregateOrganizationUsageForLimits in the session of the organization the owner identifies.
func (l *organizationLedger) Usage(ctx context.Context, owner tenant.ID, from, liveFrom, to time.Time) ([]UsageGroup, error) {
	ctx, cancel := context.WithTimeout(ctx, usageTimeout)
	defer cancel()
	var out []UsageGroup
	err := l.db.WithOrganization(ctx, organization.ID(owner), func(ctx context.Context, tx store.Tx) error {
		if err := store.WithoutJIT(ctx, tx); err != nil {
			return err
		}
		rows, err := queries.New(tx).AggregateOrganizationUsageForLimits(ctx, queries.AggregateOrganizationUsageForLimitsParams{
			LiveFrom: liveFrom, FromTime: from, ToTime: to})
		if err != nil {
			return err
		}
		out = make([]UsageGroup, 0, len(rows))
		for _, r := range rows {
			tokens, err := parseTokens(r.Tokens)
			if err != nil {
				return err
			}
			cost, err := pricing.ParseDecimal(r.Cost)
			if err != nil {
				return fmt.Errorf("limits: usage cost %q: %w", r.Cost, err)
			}
			out = append(out, UsageGroup{Minute: r.Minute, ProviderID: r.ProviderID, ModelID: r.ModelID, Currency: r.Currency,
				Requests: r.Requests, Tokens: tokens, Cost: cost})
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("limits: read organization usage: %w", err)
	}
	return out, nil
}
