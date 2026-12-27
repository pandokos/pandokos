package resolver

import (
	"cmp"
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
)

const (
	suppressWindow = 10 * time.Minute
	maxSeen        = 4096
	recordTimeout  = 2 * time.Second
)

// FailureAuditor implements gateway.FailureRecorder: it writes authentication failures of the inference listener to
// the audit log of the tenant of the key or of the identity, and those of a token whose identity is no tenant's to the
// log of the issuer's organization or of the platform, at a bounded rate in which each tenant, and each organization for
// the tokens of its issuers, has a share.
type FailureAuditor struct {
	db  *store.DB
	log *slog.Logger
	now func() time.Time

	limiter *audit.FailureLimiter

	mu   sync.Mutex
	seen map[string]time.Time
}

// NewFailureAuditor returns a recorder that writes through db.
func NewFailureAuditor(db *store.DB, log *slog.Logger, now func() time.Time) *FailureAuditor {
	if now == nil {
		now = time.Now
	}
	return &FailureAuditor{db: db, log: log, now: now, limiter: audit.NewFailureLimiter(now), seen: map[string]time.Time{}}
}

// allow takes the suppression and the rate decisions, and reserves the key: a concurrent
// identical failure is suppressed while the record is being written. It takes a place of whose
// share only when the failure is not suppressed.
func (a *FailureAuditor) allow(key, whose string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	t := a.now()
	if at, ok := a.seen[key]; ok && t.Sub(at) < suppressWindow {
		return false
	}
	if !a.limiter.Allow(whose) {
		return false
	}
	if len(a.seen) >= maxSeen {
		clear(a.seen)
	}
	a.seen[key] = t
	return true
}

// release drops the reservation of a key whose record could not be written, so that the next
// failure is recorded.
func (a *FailureAuditor) release(key string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.seen, key)
}

// Record reports whether a record was written. It writes only a failure that names a tenant or the registration of
// a token, not repeated for the same key and reason in the last ten minutes, within the rate and the share; the write
// does not depend on the context of the request.
func (a *FailureAuditor) Record(ctx context.Context, f gateway.AuthFailure) bool {
	tid, err := tenant.ParseID(f.TenantID)
	if err != nil && f.IssuerID == "" {
		return false
	}
	key := f.KeyID + "\x00" + f.Reason
	if f.IssuerID != "" {
		key = "token\x00" + f.IssuerID + "\x00" + f.Subject + "\x00" + f.Reason
	}
	if !a.allow(key, cmp.Or(f.OrganizationID, f.TenantID, f.IssuerID)) {
		return false
	}
	// The record is no read that admits the call: it waits for no place among the calls that read the database.
	wctx, cancel := context.WithTimeout(lookup.WithoutPlace(context.WithoutCancel(ctx)), recordTimeout)
	defer cancel()
	written := true
	if tid.IsZero() {
		err = a.db.Unscoped(wctx, func(ctx context.Context, tx store.Tx) error {
			var err error
			written, err = audit.RecordIssuerTokenFailure(ctx, tx, f.IssuerID, f.Reason, f.Subject, "inference", f.RequestID)
			return err
		})
	} else {
		err = a.db.WithTenant(wctx, tid, func(ctx context.Context, tx store.Tx) error {
			if f.IssuerID != "" {
				return audit.RecordTokenAuthFailure(ctx, tx, f.IssuerScope, f.IssuerID, f.Reason, f.Subject, f.RequestID)
			}
			return audit.RecordAuthFailure(ctx, tx, f.KeyID, f.Reason, f.RequestID)
		})
	}
	if err != nil || !written {
		a.log.DebugContext(ctx, "authentication failure not recorded", "request_id", f.RequestID)
		a.release(key)
		return false
	}
	return true
}
