package outbox

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
)

// OrganizationRelay delivers the events of an organization to its webhook (sprint 13.3, section 5.9): a worker takes the
// lease of a webhook, sends the events after its cursor in order and settles. An event that failed its last attempt is
// skipped, never parked: the organization recovers it from the export.
type OrganizationRelay struct {
	DB      *store.DB
	Keys    *vault.Keyring
	Deliver *Deliverer
	Source  string
	// MaxAttempts is the number of attempts to deliver an event before it is skipped; zero: 10.
	MaxAttempts int
	// MaxBackoff is the longest wait between two attempts; zero: 15 minutes.
	MaxBackoff time.Duration
	// Lease is how long a worker holds a webhook; zero: 60 seconds. No request starts after half of it.
	Lease time.Duration
	// Batch is the number of events read for one round; zero: 100.
	Batch int
	// Workers is the number of organizations delivered to at once; zero: 4.
	Workers  int
	Interval time.Duration // between two passes of Run; zero: one second
	Log      *slog.Logger
	Now      func() time.Time
	// OnEvent, when set, is called with delivered, failed or skipped for every attempt and every skip (M82).
	OnEvent func(outcome string)

	more     atomic.Bool // a round settled a full batch without a failure: the next pass has work
	mu       sync.Mutex
	failLine time.Time // the last "organization event relay failing"
}

const (
	organizationLineEvery = time.Minute
	organizationsPerPass  = 100
)

func (r *OrganizationRelay) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *OrganizationRelay) log() *slog.Logger {
	if r.Log != nil {
		return r.Log
	}
	return slog.New(slog.DiscardHandler)
}

func (r *OrganizationRelay) batch() int {
	if r.Batch > 0 {
		return r.Batch
	}
	return defaultBatch
}

func (r *OrganizationRelay) maxAttempts() int {
	if r.MaxAttempts > 0 {
		return r.MaxAttempts
	}
	return 10
}

func (r *OrganizationRelay) maxBackoff() time.Duration {
	if r.MaxBackoff > 0 {
		return r.MaxBackoff
	}
	return 15 * time.Minute
}

func (r *OrganizationRelay) lease() time.Duration {
	if r.Lease > 0 {
		return r.Lease
	}
	return minLease
}

func (r *OrganizationRelay) workers() int {
	if r.Workers > 0 {
		return r.Workers
	}
	return 4
}

func (r *OrganizationRelay) event(outcome string) {
	if r.OnEvent != nil {
		r.OnEvent(outcome)
	}
}

// Run passes until ctx ends: every Interval, and again at once while a round settled a full batch.
func (r *OrganizationRelay) Run(ctx context.Context) {
	interval := r.Interval
	if interval <= 0 {
		interval = time.Second
	}
	for ctx.Err() == nil {
		if _, err := r.Pass(ctx); err != nil && ctx.Err() == nil {
			r.failing(err)
		}
		if r.more.Swap(false) {
			continue
		}
		t := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

// failing writes "organization event relay failing" at most once a minute; it never quotes the error.
func (r *OrganizationRelay) failing(err error) {
	now := r.now()
	r.mu.Lock()
	quiet := !r.failLine.IsZero() && now.Sub(r.failLine) < organizationLineEvery
	if !quiet {
		r.failLine = now
	}
	r.mu.Unlock()
	if !quiet {
		r.log().Warn("organization event relay failing", slog.String("error_class", errorClass(err)), slog.String("sqlstate", store.SQLState(err)))
	}
}

// Pass delivers what is due once and returns the number of events settled: delivered or skipped. A round that fails for
// a reason that is not the receiver's does not stop the others; the pass then returns the first of those failures.
func (r *OrganizationRelay) Pass(ctx context.Context) (int, error) {
	var due []string
	err := r.DB.Platform(ctx, func(c context.Context, tx store.Tx) (err error) {
		due, err = queries.New(tx).ListOrganizationWebhooksDue(c, organizationsPerPass)
		return err
	})
	if err != nil {
		return 0, &relayError{cause: "claim", err: err}
	}
	var (
		wg    sync.WaitGroup
		emu   sync.Mutex
		first error
		total int
		sem   = make(chan struct{}, r.workers())
	)
	for _, s := range due {
		org, err := organization.ParseID(s)
		if err != nil {
			continue
		}
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			n, err := r.round(ctx, org)
			emu.Lock()
			total += n
			if err != nil && first == nil {
				first = err
			}
			emu.Unlock()
		}()
	}
	wg.Wait()
	return total, first
}

// round delivers to one organization: lease and read, send, settle. It returns the events it settled.
func (r *OrganizationRelay) round(ctx context.Context, org organization.ID) (int, error) {
	token := newToken()
	started := r.now()
	var (
		row      queries.GetOrganizationEventWebhookForDeliveryRow
		events   []queries.ListOrganizationEventsRow
		keys     []Key
		leased   bool
		unsecret bool // the secret could not be opened
	)
	defer func() { // the signing keys live for one round
		for i := range keys {
			keys[i].Clear()
		}
	}()
	err := r.DB.WithOrganization(ctx, org, func(c context.Context, tx store.Tx) (err error) {
		q := queries.New(tx)
		if _, err = q.SequenceOrganizationEvents(c); err != nil {
			return &relayError{cause: "read", err: err}
		}
		n, err := q.LeaseOrganizationEventWebhook(c, queries.LeaseOrganizationEventWebhookParams{Token: token, LeaseSeconds: int32(r.lease() / time.Second)}) //nolint:gosec // bounded by the configuration
		if err != nil {
			return &relayError{cause: "claim", err: err}
		}
		if n == 0 {
			return nil // not due, disabled, or another worker holds it
		}
		leased = true
		if row, err = q.GetOrganizationEventWebhookForDelivery(c, token); err != nil {
			return &relayError{cause: "read", err: err}
		}
		if keys, err = r.openKeys(c, tx, org, row); err != nil {
			if c.Err() != nil {
				return err
			}
			unsecret = true // settled below as a failure of the round, not of an event
			return nil
		}
		if events, err = q.ListOrganizationEvents(c, queries.ListOrganizationEventsParams{After: row.CursorSeq, Max: int32(r.batch())}); err != nil { //nolint:gosec // bounded by the configuration
			return &relayError{cause: "read", err: err}
		}
		return nil
	})
	if err != nil || !leased {
		return 0, err
	}

	if unsecret {
		return r.settleSecret(ctx, org, row, token)
	}
	// No request starts after half the lease, nor so late that the settle would come after the lease: the last request
	// may last the delivery timeout, and a wave the same (as the relay of the tenants).
	deadline := minTime(started.Add(r.lease()/2), started.Add(r.lease()-2*r.Deliver.Timeout))
	set := queries.SettleOrganizationEventWebhookParams{
		CursorSeq: row.CursorSeq, Failures: row.Failures, NextAttemptAt: row.NextAttemptAt, LastError: row.LastError,
		LastStatus: row.LastStatus, Token: token,
	}
	delivered, skipped, k := 0, 0, 0
	var failed *Result
	for ; k < len(events); k++ {
		if ctx.Err() != nil || r.now().After(deadline) {
			break
		}
		res := r.Deliver.Send(ctx, row.Url, OrganizationEvent(events[k]), OrganizationEnvelope(r.Source, org, events[k]), keys...)
		if res.Outcome != OutcomeDelivered {
			failed = &res
			r.event("failed")
			break
		}
		r.event("delivered")
		delivered++
	}
	if err := ctx.Err(); err != nil { // a worker that stops settles nothing: the lease expires
		return 0, err
	}
	now := r.now()
	if delivered > 0 {
		set.CursorSeq = *events[delivered-1].Seq
		set.LastSuccessAt = &now
	}
	switch {
	case failed != nil:
		set.Failures = 1
		if delivered == 0 {
			set.Failures = row.Failures + 1
		}
		set.LastError, set.LastStatus, set.LastFailureAt = string(failed.Outcome), statusPtr(*failed), &now
		r.log().Warn("organization webhook delivery failed", slog.String("organization_id", org.String()), slog.Int("status", failed.Status),
			slog.String("error", string(failed.Outcome)), slog.Int("attempt", int(set.Failures)))
		if int(set.Failures) >= r.maxAttempts() {
			e := events[delivered]
			seq := *e.Seq
			set.CursorSeq, set.Failures, set.NextAttemptAt = seq, 0, now
			set.Skipped, set.SkippedSeq = 1, &seq
			skipped = 1
		} else {
			set.NextAttemptAt = now.Add(Backoff(int(set.Failures), r.maxBackoff(), nil))
		}
	case delivered > 0:
		set.Failures, set.LastError, set.LastStatus = 0, "", nil
		set.NextAttemptAt = now
		if delivered == len(events) && len(events) == r.batch() {
			r.more.Store(true)
		}
	}
	settled, err := r.settle(ctx, org, set)
	if err != nil {
		return 0, err
	}
	if !settled { // the lease is not ours any more: nothing of this round is recorded, nothing is counted
		return 0, nil
	}
	if skipped > 0 {
		e := events[delivered]
		r.event("skipped")
		r.log().Warn("organization event skipped", slog.String("organization_id", org.String()), slog.Int64("seq", *e.Seq),
			slog.String("type", e.Type), slog.String("outcome", string(failed.Outcome)))
	}
	return delivered + skipped, nil
}

// settle records the round; false when the lease is not ours any more.
func (r *OrganizationRelay) settle(ctx context.Context, org organization.ID, set queries.SettleOrganizationEventWebhookParams) (bool, error) {
	var n int64
	err := r.DB.WithOrganization(ctx, org, func(c context.Context, tx store.Tx) (err error) {
		n, err = queries.New(tx).SettleOrganizationEventWebhook(c, set)
		return err
	})
	if err != nil {
		return false, &relayError{cause: "settle", err: err}
	}
	return n == 1, nil
}

// settleSecret records a round whose secret cannot be opened (damaged, or the key service is down) as a failure with a
// back-off. It is not an attempt to deliver the head event: the failures that decide a skip stay as they are.
func (r *OrganizationRelay) settleSecret(ctx context.Context, org organization.ID, row queries.GetOrganizationEventWebhookForDeliveryRow, token string) (int, error) {
	now := r.now()
	set := queries.SettleOrganizationEventWebhookParams{
		CursorSeq: row.CursorSeq, Failures: row.Failures, NextAttemptAt: now.Add(min(time.Minute, r.maxBackoff())),
		LastError: "secret", LastStatus: nil, LastFailureAt: &now, Token: token,
	}
	settled, err := r.settle(ctx, org, set)
	if err != nil {
		return 0, err
	}
	if settled {
		r.log().Warn("organization webhook secret cannot be opened", slog.String("organization_id", org.String()))
	}
	return 0, nil
}

// OrganizationEvent is a row of the log of an organization as the renderer takes it.
func OrganizationEvent(r queries.ListOrganizationEventsRow) Event {
	e := Event{ID: r.ID, Type: r.Type, Subject: r.Subject, Time: r.OccurredAt, Data: json.RawMessage(r.Data)}
	if r.Seq != nil {
		e.Seq = *r.Seq
	}
	return e
}

// OrganizationEnvelope is the envelope of an event of an organization: the source, the organization and, for an event of
// a tenant, the tenant with the external reference that the event carries.
func OrganizationEnvelope(source string, org organization.ID, r queries.ListOrganizationEventsRow) Envelope {
	env := Envelope{Source: source, OrganizationID: org}
	if r.TenantID != nil {
		if tid, err := tenant.ParseID(*r.TenantID); err == nil {
			env.TenantID = tid
			var d struct {
				ExternalReference string `json:"external_reference"`
			}
			if json.Unmarshal([]byte(r.Data), &d) == nil {
				env.TenantRef = d.ExternalReference
			}
		}
	}
	return env
}

// openKeys opens the secret of the webhook and, while its expiry is in the future, the previous one: the database
// removes an expired previous secret only at the next reseal, so the time is checked here.
func (r *OrganizationRelay) openKeys(ctx context.Context, tx store.Tx, org organization.ID, row queries.GetOrganizationEventWebhookForDeliveryRow) ([]Key, error) {
	open := func(sealed []byte, version int32) (Key, error) {
		plain, err := r.Keys.OpenOrganizationSecret(ctx, tx, org, vault.PurposeEventWebhook, version, sealed)
		if err != nil {
			return Key{}, err
		}
		k, err := ParseKey(plain)
		if err != nil {
			return Key{}, errBadSecret
		}
		return k, nil
	}
	k, err := open(row.Secret, row.SecretKeyVersion)
	if err != nil {
		return nil, err
	}
	keys := []Key{k}
	if row.PreviousSecret != nil && row.PreviousSecretKeyVersion != nil && row.PreviousSecretExpiresAt != nil && row.PreviousSecretExpiresAt.After(r.now()) {
		p, err := open(row.PreviousSecret, *row.PreviousSecretKeyVersion)
		if err != nil {
			k.Clear()
			return nil, err
		}
		keys = append(keys, p)
	}
	return keys, nil
}
