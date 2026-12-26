package psgateway

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
)

// maxPolicies bounds the answers that are kept: past it all are dropped, and read again.
const maxPolicies = 10_000

// known is what applies to an account, as read at a moment. It is shared by the calls that use it and is not
// changed. rules is nil where no policy applies.
type known struct {
	applied psstore.Applied
	rules   *policy.Compiled
	read    time.Time
}

type accountKey struct {
	tenant  tenant.ID
	account string
}

// policies keeps what applies to each account for a time at most, and forgets it when told.
type policies struct {
	store Store
	age   time.Duration
	now   func() time.Time

	mu      sync.Mutex
	entries map[accountKey]known
	// changes counts what was forgotten: an answer read while something was is not kept, and not given to a call that
	// comes after.
	changes uint64

	reads lookup.Shared[policyRead, known]
}

// policyRead names the read of what applies to an account.
type policyRead struct {
	accountKey
	changes uint64
}

// kept is the answer that is held for an account and young enough, and the number of changes so far.
func (p *policies) kept(key accountKey) (k known, ok bool, changes uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	k, ok = p.entries[key]
	return k, ok && p.now().Sub(k.read) < p.age, p.changes
}

// get is what applies to an account. Calls that need it at once, when it is not held, share one read.
func (p *policies) get(ctx context.Context, t tenant.ID, account string) (known, error) {
	key := accountKey{t, account}
	k, ok, changes := p.kept(key)
	if ok {
		return k, nil
	}
	start := p.now() // the answer is at least as recent as this
	return p.reads.Do(ctx, policyRead{key, changes}, func(ctx context.Context) (known, error) {
		if k, ok, _ := p.kept(key); ok {
			return k, nil
		}
		applied, err := p.store.AppliedPolicy(ctx, t, account)
		if err != nil {
			return known{}, err
		}
		k := known{applied: applied, read: start}
		if applied.Policy != nil {
			// The error may hold an expression: it is not passed on.
			if k.rules, err = policy.Compile(applied.Policy); err != nil {
				return known{}, refuse(codeUnavailable, "policy")
			}
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.changes == changes && ctx.Err() == nil {
			if len(p.entries) >= maxPolicies {
				clear(p.entries)
			}
			p.entries[key] = k
		}
		return k, nil
	})
}

// forget drops the answers of a tenant, or all of them when t is nil.
func (p *policies) forget(t *tenant.ID) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.changes++
	for key := range p.entries {
		if t == nil || key.tenant == *t {
			delete(p.entries, key)
		}
	}
}

// Invalidate forgets what a notification of the database says is stale: the policies of a tenant, after a change
// of a policy, of a binding or of the tenant. Other payloads say nothing about a policy.
func (g *Gateway) Invalidate(payload string) {
	kind, id, _ := strings.Cut(payload, ":")
	if kind != "pseudonymization" && kind != "tenant" {
		return
	}
	if t, err := tenant.ParseID(id); err == nil {
		g.policies.forget(&t)
		return
	}
	g.policies.forget(nil)
}

// Flush forgets every policy: a listener that starts again may have missed any notification.
func (g *Gateway) Flush() { g.policies.forget(nil) }
