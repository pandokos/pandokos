package resolver

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
)

// Ensurer makes sure the period counters of limits are loaded from the ledger (the limits.Reconciler).
type Ensurer interface {
	Ensure(ctx context.Context, t tenant.ID, ls []limits.Limit) error
}

// LimitsOptions configure Limits.
type LimitsOptions struct {
	Rules  *limits.RuleCache
	Store  limits.Store
	TTL    time.Duration // the lifetime of a reservation the store was not told about
	Logger *slog.Logger
	// Sprint 5.2: the calendar of the period limits (nil: they do not apply, as in 5.1), what loads
	// their counters, and the two settings that say what a request that cannot be measured or
	// verified meets: "refuse" (the default) or "allow".
	Reconciler     Ensurer
	OnUnknownPrice string
	OnStoreFailure string
	// Unlimited is told of the first unlimited request of a tenant in a day (sprint 5.3, C3); nil:
	// nobody.
	Unlimited UnlimitedNoter
	// Degraded reports whether the counter store is being served from this instance's own counters
	// (sprint 8.1, section 5.12): an admission then has state unverified. Nil: never.
	Degraded func() bool
}

// Limits implements gateway.Limits over the rule cache and a store of counters.
type Limits struct {
	rules       *limits.RuleCache
	store       limits.Store
	ttl         time.Duration
	log         *slog.Logger
	ensurer     Ensurer
	refusePrice bool // on_unknown_price is "refuse" (the default)
	refuseStore bool // on_store_failure is "refuse" (the default)
	unlimited   UnlimitedNoter
	degraded    func() bool

	mu      sync.Mutex
	noticed map[tenant.ID]time.Time

	admittedUnpriced atomic.Int64
}

// LimitsStats is a snapshot of the counters of Limits.
type LimitsStats struct {
	AdmittedUnpriced int64 // requests admitted although a cost limit could not measure their price
}

// Stats returns the counters.
func (l *Limits) Stats() LimitsStats { return LimitsStats{AdmittedUnpriced: l.admittedUnpriced.Load()} }

var _ gateway.Limits = (*Limits)(nil)

// NewLimits returns the gateway's view of the limits. The rule cache, the store and the logger
// are required.
func NewLimits(o LimitsOptions) (*Limits, error) {
	switch {
	case o.Rules == nil:
		return nil, errors.New("resolver: limits need a rule cache")
	case o.Store == nil:
		return nil, errors.New("resolver: limits need a store")
	case o.Logger == nil:
		return nil, errors.New("resolver: limits need a logger")
	}
	return &Limits{
		rules: o.Rules, store: o.Store, ttl: o.TTL, log: o.Logger, ensurer: o.Reconciler,
		refusePrice: o.OnUnknownPrice != "allow", refuseStore: o.OnStoreFailure != "allow",
		noticed: map[tenant.ID]time.Time{}, unlimited: o.Unlimited, degraded: o.Degraded,
	}, nil
}

// settleTimeout bounds a call to the store made after the request ended.
const settleTimeout = 2 * time.Second

// noReservation is the reservation of a call no limit applies to: it does nothing.
type noReservation struct{}

func (noReservation) Settle(gateway.LimitUsage) {}
func (noReservation) Release()                  {}

// reservation ends the reservations of the store, the tenant's first and the organization's last. It uses a context
// of its own: the request's is often cancelled by the time the request ends.
type reservation struct {
	l   *Limits
	id  string
	res []limits.Reservation
}

func (r *reservation) Settle(u gateway.LimitUsage) {
	r.l.endReservations(r.id, r.res, &limits.Amounts{Tokens: u.Tokens, Cost: u.Cost})
}

func (r *reservation) Release() { r.l.endReservations(r.id, r.res, nil) }

// endReservations settles the reservations with the amounts, or releases them without.
func (l *Limits) endReservations(id string, res []limits.Reservation, a *limits.Amounts) {
	ctx, cancel := context.WithTimeout(context.Background(), settleTimeout)
	defer cancel()
	for _, r := range res {
		var err error
		if a != nil {
			err = l.store.Settle(ctx, r, *a)
		} else {
			err = l.store.Release(ctx, r)
		}
		if err != nil {
			l.log.Error("limit settle failed", "request_id", id, "error", err.Error())
		}
	}
}

// missingStore is implemented by a store that knows which period counters it cannot serve.
type missingStore interface {
	Missing(ls []limits.Limit) []limits.Limit
}

// noticeEvery is how often, per tenant, the line "limit counters unavailable" may appear.
const noticeEvery = 10 * time.Second

// marked is the reservation of a call that holds nothing in the store, or whose limits were
// partly left out: it says so through Unpriced and Unverified.
type marked struct {
	inner      gateway.Reservation
	unpriced   bool
	unverified bool
}

func (m *marked) Settle(u gateway.LimitUsage) { m.inner.Settle(u) }
func (m *marked) Release()                    { m.inner.Release() }
func (m *marked) Unpriced() bool              { return m.unpriced }
func (m *marked) Unverified() bool            { return m.unverified }

// wrap returns res itself unless a mark applies.
func wrap(res gateway.Reservation, unpriced, unverified bool) gateway.Reservation {
	if !unpriced && !unverified {
		return res
	}
	return &marked{inner: res, unpriced: unpriced, unverified: unverified}
}

// unavailable logs, at most once per tenant and noticeEvery, that counters could not be used.
func (l *Limits) unavailable(t tenant.ID, err error) {
	now := time.Now()
	l.mu.Lock()
	if last, ok := l.noticed[t]; ok && now.Sub(last) < noticeEvery {
		l.mu.Unlock()
		return
	}
	if len(l.noticed) >= 1024 {
		for k, v := range l.noticed {
			if now.Sub(v) >= noticeEvery {
				delete(l.noticed, k)
			}
		}
	}
	l.noticed[t] = now
	l.mu.Unlock()
	l.log.Warn("limit counters unavailable", "error_class", errorClass(err))
}

// errorClass names the kind of an error without its text.
func errorClass(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, limits.ErrNotLoaded):
		return "not_loaded"
	case errors.Is(err, limits.ErrNoWorker):
		return "no_worker"
	case errors.Is(err, limits.ErrLoadTimeout):
		return "load_timeout"
	case errors.Is(err, limits.ErrLoadQueueFull):
		return "load_queue_full"
	case errors.Is(err, limits.ErrStoreUnavailable):
		return "store"
	}
	return "store"
}

// scopeOf says how narrow a limit is.
func scopeOf(l limits.Limit) string {
	switch {
	case l.ModelID != "":
		return "model"
	case l.ProviderID != "":
		return "provider"
	}
	return "all"
}

// Reserve reserves the estimate against the limits of the principal's service account, key and
// tenant. A principal no limit applies to gets a reservation that does nothing.
//
// The state is that of sprint 5.3, section 5.5: unlimited when no rule matches the request,
// unverified with every error and whenever a matching limit was left out because counters could
// not be loaded or reserved, limited otherwise (refusals included).
func (l *Limits) Reserve(ctx context.Context, p authz.Principal, e gateway.LimitEstimate) (gateway.Reservation, *gateway.LimitRefusal, gateway.LimitState, error) {
	res, ref, state, err := l.reserve(ctx, p, e)
	if err != nil {
		state = gateway.LimitStateUnverified
	}
	return res, ref, state, err
}

func (l *Limits) reserve(ctx context.Context, p authz.Principal, e gateway.LimitEstimate) (gateway.Reservation, *gateway.LimitRefusal, gateway.LimitState, error) {
	if p.Kind != authz.KindServiceAccount || p.TenantID == (tenant.ID{}) {
		return nil, nil, gateway.LimitStateUnverified, errors.New("resolver: limits need a service account principal with a tenant")
	}
	rules, err := l.rules.Rules(ctx, p.TenantID)
	if err != nil {
		return nil, nil, gateway.LimitStateUnverified, err
	}
	// The counters are loaded and reserved without a place among the calls that read the database. Their load waits
	// for a worker, for the load of another call or for the lock of the tenant: a call that waited so with a place
	// would hold back the calls of every tenant, and one that asked for a place under the lock would wait for the
	// calls that wait for its lock.
	lookup.Pause(ctx)
	ctx = lookup.WithoutPlace(ctx)
	q := limits.Query{ServiceAccountID: p.ID, KeyID: p.KeyID, ProviderID: e.ProviderID, ModelID: e.ModelID, Provider: e.Provider, Model: e.Model, Start: e.Start}

	// The organization's counters first, then the tenant's: a reservation is held at the parent before the child is asked.
	var parent, own ownerAdmission
	handedOver := false
	if ps := rules.Parent(); ps != nil {
		// A cost ceiling counts only the tenants whose active currency is its own: the others are neither counted nor
		// refused. A tenant without an active currency is counted by every ceiling.
		parent, err = l.reserveOwner(ctx, ps, q, e, rules.Currency.At(e.Start))
		if err != nil {
			return nil, nil, gateway.LimitStateUnverified, err
		}
		if parent.ref != nil {
			if parent.ref.Code != string(family.CodeNoPrice) {
				parent.ref.Level, parent.ref.Limit, parent.ref.Remaining = limits.LevelPlatform, 0, 0
			}
			return nil, parent.ref, stateOf(parent.unverified), nil
		}
	}
	// A panic of the tenant's admission gives back the organization's reservation, unless the result holds it.
	defer func() {
		if parent.held && !handedOver {
			l.endReservations(e.RequestID, []limits.Reservation{parent.res}, nil)
		}
	}()
	own, err = l.reserveOwner(ctx, &rules, q, e, "")
	if err != nil || own.ref != nil {
		if err != nil {
			return nil, nil, gateway.LimitStateUnverified, err
		}
		return nil, own.ref, stateOf(parent.unverified || own.unverified), nil
	}
	if !parent.matched && !own.matched {
		l.noteUnlimited(p.TenantID, rules, e)
		return noReservation{}, nil, gateway.LimitStateUnlimited, nil
	}

	unpriced, unverified := parent.unpriced || own.unpriced, parent.unverified || own.unverified
	if unpriced {
		l.admittedUnpriced.Add(1)
	}
	state := stateOf(unverified)
	var held []limits.Reservation // the tenant's first: settled and released with the parent last
	if own.held {
		held = append(held, own.res)
	}
	if parent.held {
		held = append(held, parent.res)
	}
	if len(held) == 0 {
		return wrap(noReservation{}, unpriced, unverified), nil, state, nil
	}
	handedOver = true
	return wrap(&reservation{l: l, id: e.RequestID, res: held}, unpriced, unverified), nil, state, nil
}

// stateOf is the state of a request whose limits were evaluated.
func stateOf(unverified bool) gateway.LimitState {
	if unverified {
		return gateway.LimitStateUnverified
	}
	return gateway.LimitStateLimited
}

// ownerAdmission is what one owner of counters, the organization or the tenant, made of a request.
type ownerAdmission struct {
	res                  limits.Reservation
	held                 bool // res is a reservation of the store
	matched              bool // a rule of this owner matched the request
	unpriced, unverified bool
	ref                  *gateway.LimitRefusal
}

// reserveOwner runs the half "rules, unpriced filter, Ensure, Reserve" for the counters of one rule set. A refusal
// is in the result; an error is the caller's to return.
func (l *Limits) reserveOwner(ctx context.Context, set *limits.RuleSet, q limits.Query, e gateway.LimitEstimate, onlyCurrency string) (ownerAdmission, error) {
	var out ownerAdmission
	owner := set.Tenant
	ls := set.For(q)
	if onlyCurrency != "" {
		kept := make([]limits.Limit, 0, len(ls))
		for _, x := range ls {
			if !x.Metric.Cost() || x.Currency == onlyCurrency {
				kept = append(kept, x)
			}
		}
		ls = kept
	}
	if len(ls) == 0 {
		return out, nil
	}
	out.matched = true

	// Unpriced: a cost limit whose currency the estimate cannot be priced in.
	var enforced bool
	var budgetCurrency string
	for _, x := range ls {
		if cannotMeasure(x, e) {
			out.unpriced = true
			// An unenforced budget (threshold events only) never refuses: enforce false.
			if x.Max > 0 && !enforced {
				budgetCurrency = x.Currency
			}
			enforced = enforced || x.Max > 0
		}
	}
	if out.unpriced {
		if l.refusePrice && enforced {
			out.ref = &gateway.LimitRefusal{Code: string(family.CodeNoPrice), Currency: budgetCurrency, PriceCurrency: e.Cost.Currency, PriceSource: e.Cost.Source}
			return out, nil
		}
		kept := make([]limits.Limit, 0, len(ls))
		for _, x := range ls {
			if !cannotMeasure(x, e) {
				kept = append(kept, x)
			}
		}
		ls = kept
	}

	ensureFailed := false
	hasPeriod := false
	for _, x := range ls {
		if _, ok := x.Metric.Period(); ok {
			hasPeriod = true
			break
		}
	}
	if hasPeriod && l.ensurer != nil {
		if err := l.ensurer.Ensure(ctx, owner, ls); err != nil {
			if l.refuseStore || ctx.Err() != nil {
				return out, err
			}
			l.unavailable(owner, err)
			out.unverified = true
			ensureFailed = true
			if ms, ok := l.store.(missingStore); ok {
				ls = without(ls, ms.Missing(ls))
			}
		}
	}
	if len(ls) == 0 {
		return out, nil
	}

	req := limits.Request{
		ID:       e.RequestID,
		Limits:   ls,
		Start:    e.Start,
		Estimate: limits.Amounts{Tokens: e.InputTokens + e.OutputTokens, Cost: e.Cost},
		TTL:      l.ttl,
	}
	res, ref, err := l.store.Reserve(ctx, req)
	if errors.Is(err, limits.ErrNotLoaded) && hasPeriod && l.ensurer != nil && ctx.Err() == nil {
		if ensureFailed {
			// The load already failed for this request and is not asked a second time: the reply named the
			// counters still missing; the request goes on without those period limits only.
			if ms, ok := l.store.(missingStore); ok {
				if rest := without(ls, ms.Missing(ls)); len(rest) > 0 && len(rest) < len(ls) {
					req.Limits = rest
					res, ref, err = l.store.Reserve(ctx, req)
				}
			}
		} else if err = l.ensurer.Ensure(ctx, owner, ls); err == nil {
			// A sweep dropped the counter or the cut between the load and the reservation: load it
			// again, once, before the failure policy applies.
			res, ref, err = l.store.Reserve(ctx, req)
		}
	}
	switch {
	case err != nil:
		if l.refuseStore || ctx.Err() != nil {
			return out, err
		}
		l.unavailable(owner, err)
		out.unverified = true
		return out, nil
	case ref != nil:
		out.ref = &gateway.LimitRefusal{
			Code:  string(family.CodeRateLimited),
			Level: ref.Limit.Level, Subject: string(ref.Limit.Subject), Metric: string(ref.Limit.Metric),
			Scope: scopeOf(ref.Limit),
			Limit: ref.Limit.Max, Remaining: ref.Remaining, RetryAfter: ref.RetryAfter, Reset: ref.Reset,
			OverLimit: ref.OverLimit,
		}
		if _, ok := ref.Limit.Metric.Period(); ok {
			out.ref.Code = string(family.CodeQuotaExceeded)
		}
		if ref.Limit.Metric.Cost() {
			out.ref.Currency = ref.Limit.Currency
		}
		return out, nil
	}
	// An admission from this instance's own counters, while the shared store cannot be reached, is unverified
	// (sprint 8.1, section 5.12): the limits were not checked against what the other instances admitted.
	if res.Degraded || (l.degraded != nil && l.degraded()) {
		out.unverified = true
	}
	out.res, out.held = res, true
	return out, nil
}

// noteUnlimited tells the unlimited-traffic recorder, if there is one, that the request met no
// rule: the day is the civil date of the request in the calendar of the tenant, in force at the
// request's start.
func (l *Limits) noteUnlimited(t tenant.ID, rules limits.RuleSet, e gateway.LimitEstimate) {
	if l.unlimited == nil {
		return
	}
	cal := rules.Calendar.At(e.Start)
	if cal == nil {
		return
	}
	l.unlimited.Note(t, rules.Calendar.Day(e.Start), cal.Zone(), e.Provider, e.Model, e.RequestID)
}

// cannotMeasure reports whether x is a cost limit the estimate has no price in the currency of.
func cannotMeasure(x limits.Limit, e gateway.LimitEstimate) bool {
	return x.Metric.Cost() && (!e.Cost.Known || e.Cost.Currency != x.Currency)
}

// without returns ls minus the limits in drop.
func without(ls, drop []limits.Limit) []limits.Limit {
	if len(drop) == 0 {
		return ls
	}
	out := make([]limits.Limit, 0, len(ls))
next:
	for _, x := range ls {
		for _, d := range drop {
			if x.RuleID == d.RuleID && x.Subject == d.Subject && x.ID == d.ID && x.Metric == d.Metric &&
				x.ProviderID == d.ProviderID && x.ModelID == d.ModelID && x.Period == d.Period {
				continue next
			}
		}
		out = append(out, x)
	}
	return out
}
