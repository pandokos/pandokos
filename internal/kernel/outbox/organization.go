package outbox

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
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
// skipped, never parked: the organization recovers it from the export. A slow webhook occupies one of the Workers slots
// and delays no other.
type OrganizationRelay struct {
	DB      *store.DB
	Keys    *vault.Keyring
	Deliver *Deliverer
	Source  string
	// MaxAttempts is the number of attempts to deliver an event before it is skipped; zero: 10.
	MaxAttempts int
	// MaxBackoff is the longest wait between two attempts; zero: 15 minutes.
	MaxBackoff time.Duration
	// Lease is how long a worker holds a webhook; zero: 60 seconds. A round starts requests for a small part of it.
	Lease time.Duration
	// Batch is the number of events read for one round; zero: 100.
	Batch int
	// Workers is the number of organizations delivered to at once; zero: 4.
	Workers  int
	Interval time.Duration // between two looks of Run when nothing is due; zero: one second
	Log      *slog.Logger
	Now      func() time.Time
	// OnEvent, when set, is called with delivered, failed or skipped for every attempt and every skip (M82).
	OnEvent func(outcome string)

	mu       sync.Mutex
	failLine time.Time                // the last "organization event relay failing"
	open     map[organization.ID]bool // the organizations whose round is open here
}

const organizationLineEvery = time.Minute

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

// Run delivers until ctx ends. It looks for work as Relay.Run does: at once while there is more, and otherwise every
// Interval.
func (r *OrganizationRelay) Run(ctx context.Context) {
	interval := r.Interval
	if interval <= 0 {
		interval = time.Second
	}
	s := slots{n: r.workers(), interval: interval,
		claim: func(ctx context.Context, free int) ([]round, bool, error) { return r.claim(ctx, free, nil) },
		over: func(err error, _ bool) {
			if err != nil && ctx.Err() == nil {
				r.failing(err)
			}
		},
	}
	s.run(ctx)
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

// Pass delivers what is due and returns the number of events settled: delivered or skipped. A round that fails for a
// reason that is not the receiver's does not stop the others; the pass then returns the first of those failures. What a
// round leaves is for the next call.
func (r *OrganizationRelay) Pass(ctx context.Context) (int, error) {
	var (
		total atomic.Int64
		first error
	)
	s := slots{n: r.workers(), once: true,
		claim: func(ctx context.Context, free int) ([]round, bool, error) {
			return r.claim(ctx, free, func(n int) { total.Add(int64(n)) })
		},
		over: func(err error, _ bool) {
			if first == nil {
				first = err
			}
		},
	}
	s.run(ctx)
	return int(total.Load()), first
}

// claim returns the rounds of up to free organizations with something due, the one that waited longest first. The lease
// is taken by the round itself, so an organization whose round is open here is left out: its lease may not be written yet.
// settled, when set, is called with the events that a round settled.
func (r *OrganizationRelay) claim(ctx context.Context, free int, settled func(int)) (rounds []round, more bool, err error) {
	r.mu.Lock()
	open := maps.Clone(r.open)
	r.mu.Unlock()
	var due []string
	err = r.DB.Platform(ctx, func(c context.Context, tx store.Tx) (err error) {
		due, err = queries.New(tx).ListOrganizationWebhooksDue(c, int32(free+len(open))) //nolint:gosec // bounded by the configuration
		return err
	})
	if err != nil {
		return nil, false, &relayError{cause: "claim", err: err}
	}
	for _, s := range due {
		org, err := organization.ParseID(s)
		if err != nil || open[org] || len(rounds) == free {
			continue
		}
		r.setOpen(org, true)
		rounds = append(rounds, func(ctx context.Context) (bool, error) {
			defer r.setOpen(org, false)
			n, left, err := r.round(ctx, org)
			if settled != nil {
				settled(n)
			}
			return left, err
		})
	}
	return rounds, len(rounds) == free, nil
}

func (r *OrganizationRelay) setOpen(org organization.ID, open bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !open {
		delete(r.open, org)
		return
	}
	if r.open == nil {
		r.open = map[organization.ID]bool{}
	}
	r.open[org] = true
}

// round delivers to one organization: lease and read, send, settle. It returns the events it settled, and whether it left
// some that are due: the batch was full, or the share of the round was over before its end.
func (r *OrganizationRelay) round(ctx context.Context, org organization.ID) (settledEvents int, left bool, err error) {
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
	err = r.DB.WithOrganization(ctx, org, func(c context.Context, tx store.Tx) (err error) {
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
		return 0, false, err
	}

	if unsecret {
		return 0, false, r.settleSecret(ctx, org, row, token)
	}
	// No request starts after the share of the round, nor so late that the settle would come after the lease: the last request
	// may last the delivery timeout, and a wave the same (as the relay of the tenants).
	deadline := minTime(r.now().Add(roundShare), started.Add(r.lease()-2*r.Deliver.Timeout))
	set := queries.SettleOrganizationEventWebhookParams{
		CursorSeq: row.CursorSeq, Failures: row.Failures, NextAttemptAt: row.NextAttemptAt, LastError: row.LastError,
		LastStatus: row.LastStatus, Token: token,
	}
	delivered, skipped := 0, 0
	var failed *Result
	for delivered < len(events) {
		if ctx.Err() != nil || r.now().After(deadline) {
			break
		}
		res := r.Deliver.Send(ctx, row.Url, OrganizationEvent(events[delivered]), OrganizationEnvelope(r.Source, org, events[delivered]), keys...)
		if res.Outcome != OutcomeDelivered {
			failed = &res
			r.event("failed")
			break
		}
		r.event("delivered")
		delivered++
	}
	if err := ctx.Err(); err != nil { // a worker that stops settles nothing: the lease expires
		return 0, false, err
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
		left = delivered < len(events) || len(events) == r.batch()
	}
	settled, err := r.settle(ctx, org, set)
	if err != nil {
		return 0, false, err
	}
	if !settled { // the lease is not ours any more: nothing of this round is recorded, nothing is counted
		return 0, false, nil
	}
	if skipped > 0 {
		e := events[delivered]
		r.event("skipped")
		r.log().Warn("organization event skipped", slog.String("organization_id", org.String()), slog.Int64("seq", *e.Seq),
			slog.String("type", e.Type), slog.String("outcome", string(failed.Outcome)))
	}
	return delivered + skipped, left, nil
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
func (r *OrganizationRelay) settleSecret(ctx context.Context, org organization.ID, row queries.GetOrganizationEventWebhookForDeliveryRow, token string) error {
	now := r.now()
	set := queries.SettleOrganizationEventWebhookParams{
		CursorSeq: row.CursorSeq, Failures: row.Failures, NextAttemptAt: now.Add(min(time.Minute, r.maxBackoff())),
		LastError: "secret", LastStatus: nil, LastFailureAt: &now, Token: token,
	}
	settled, err := r.settle(ctx, org, set)
	if err != nil {
		return err
	}
	if settled {
		r.log().Warn("organization webhook secret cannot be opened", slog.String("organization_id", org.String()))
	}
	return nil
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
