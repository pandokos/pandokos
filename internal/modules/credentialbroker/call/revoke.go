package call

// The sender of revocations (sprint 15.3, section 5.5): what the administration queued when a consent was revoked
// is told to the service by the gateway role, which alone opens a token.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/oauth"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/queries"
	"github.com/pandokos/pandokos/internal/requestid"
)

// How a queued revocation ends.
const (
	revocationRevoked = "revoked"
	revocationRefused = "refused"
	revocationGaveUp  = "gave_up"
)

// RevocationOutcomes are how a queued revocation ends.
var RevocationOutcomes = []string{revocationRevoked, revocationRefused, revocationGaveUp}

// revocationSteps are the waits after the first and the second failed attempt, and revocationTimes the times of the
// second and the third attempt counted from the queueing: three attempts, at once, after one minute and after four.
// The third ends the revocation.
var (
	revocationSteps = []time.Duration{time.Minute, 3 * time.Minute}
	revocationTimes = []time.Duration{time.Minute, 4 * time.Minute}
)

// The bounds of a sender. An organization has two rows in flight at most, of all senders: the statement that takes a
// row passes it over then (migration 0053), so it never holds all the places.
const (
	revocationBatch  = 16 // rows of a pass
	revocationPlaces = 8  // rows in flight
	revocationEvery  = 15 * time.Second
)

// RevokerOptions are the arguments of NewRevoker.
type RevokerOptions struct {
	DB           *store.DB
	Unsealer     *vault.Unsealer
	Applications Applications
	OAuth        *oauth.Client
	Logger       *slog.Logger
	Every        time.Duration // between two passes; 15 s
}

// Revoker sends the queued revocations, several at once.
type Revoker struct {
	o       RevokerOptions
	places  chan struct{} // one per row in flight
	sending sync.WaitGroup
}

// NewRevoker returns a sender of revocations.
func NewRevoker(o RevokerOptions) *Revoker {
	if o.Every <= 0 {
		o.Every = revocationEvery
	}
	return &Revoker{o: o, places: make(chan struct{}, revocationPlaces)}
}

// Run makes a pass every o.Every until ctx ends, then waits for what is in flight.
func (r *Revoker) Run(ctx context.Context) {
	defer r.sending.Wait()
	tick := time.NewTicker(r.o.Every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			r.run(ctx)
		}
	}
}

// run makes one pass and keeps the sender alive whatever happens in it.
func (r *Revoker) run(ctx context.Context) {
	defer r.recovered()
	if _, err := r.pass(ctx); err != nil && ctx.Err() == nil {
		r.o.Logger.Warn("the queued revocations cannot be read", "error", err.Error())
	}
}

// recovered ends a panic of the sender with a line of the log.
func (r *Revoker) recovered() {
	if rec := recover(); rec != nil {
		r.o.Logger.Error("panic recovered", "panic_type", fmt.Sprintf("%T", rec), "stack", string(debug.Stack()))
	}
}

// Pass makes one pass, waits for what it sent and returns how many rows it took.
func (r *Revoker) Pass(ctx context.Context) (int, error) {
	defer r.sending.Wait()
	return r.pass(ctx)
}

// pass takes the due rows, at most sixteen, each when there is a place to send it from, and returns how many it took. A
// row is leased by the statement that takes it; one that cannot be finished is taken again when its lease ends.
func (r *Revoker) pass(ctx context.Context) (int, error) {
	ended := make(chan struct{}, revocationBatch) // one for each row of this pass that is no longer in flight
	n, flying := 0, 0
	for n < revocationBatch {
		select {
		case <-ctx.Done():
			return n, nil
		case r.places <- struct{}{}:
		}
		tid, row, err := r.take(ctx)
		if err == nil {
			n++
			flying++
			r.sending.Go(func() {
				defer func() { <-r.places; ended <- struct{}{} }()
				defer r.recovered()
				// A row that is taken is finished also when the process is told to stop: the request has its own time.
				r.send(context.WithoutCancel(ctx), tid, row.ID, row.LeaseUntil)
			})
			continue
		}
		<-r.places
		if !errors.Is(err, store.ErrNoRows) {
			return n, err
		}
		if flying == 0 {
			return n, nil
		}
		// What is left may be of an organization with two in flight, and another row can become due meanwhile.
		select {
		case <-ctx.Done():
			return n, nil
		case <-ended:
			flying--
		case <-time.After(r.o.Every):
		}
	}
	return n, nil
}

// take leases one due row.
func (r *Revoker) take(ctx context.Context) (tid tenant.ID, row queries.TakeConnectionRevocationRow, err error) {
	err = r.o.DB.Unscoped(ctx, func(ctx context.Context, tx store.Tx) (err error) {
		row, err = queries.New(tx).TakeConnectionRevocation(ctx)
		return err
	})
	if err == nil {
		tid, err = tenant.ParseID(row.TenantID)
	}
	return tid, row, err
}

// taken is a row that this sender holds: the end of the lease it took tells it from a later holder of the row.
type taken struct {
	queries.PandokosConnectionRevocation
	lease     time.Time
	secretVer int32
}

// send makes the one attempt of a taken row and records what became of it.
func (r *Revoker) send(ctx context.Context, tid tenant.ID, id string, lease time.Time) {
	requestID := requestid.New()
	warn := func(msg string, err error) {
		r.o.Logger.Warn(msg, "request_id", requestID, "error", err.Error())
	}
	var row taken
	row.lease = lease
	var app queries.GetTenantOAuthApplicationRow
	var client secret.Secret
	var secretErr error
	err := r.tenant(ctx, tid, func(ctx context.Context, tx store.Tx) (err error) {
		q := queries.New(tx)
		if row.PandokosConnectionRevocation, err = q.GetConnectionRevocation(ctx, id); err != nil {
			return err
		}
		app, err = q.GetTenantOAuthApplication(ctx, row.ApplicationID)
		if err != nil || app.Version != row.ApplicationVersion || app.RevocationUrl == "" {
			return err
		}
		row.secretVer = app.SecretVersion
		client, secretErr = r.o.Applications.ClientSecret(ctx, tx, app.ID)
		return nil
	})
	if errors.Is(err, store.ErrNoRows) {
		return // deleted meanwhile: by a newer consent, the erasure or the hygiene
	}
	if err != nil {
		warn("a queued revocation cannot be read", err)
		return
	}

	// A row that cannot be sent ends at once; a key service that is away is an attempt, so that it ends too.
	if app.Version != row.ApplicationVersion || app.RevocationUrl == "" {
		r.finish(ctx, tid, row, requestID, revocationGaveUp, false, false)
		return
	}
	var token secret.Secret
	openErr := secretErr
	if openErr == nil {
		opening, cancel := context.WithTimeout(ctx, settleTimeout)
		token, openErr = r.o.Unsealer.Unseal(opening, tid, row.TokenID, row.KeyVersion, row.TokenSealed)
		cancel()
	}
	if openErr != nil {
		// The error may name the organization of a key: it is not written.
		r.o.Logger.Error("credential cannot be opened", "request_id", requestID)
		if errors.Is(openErr, vault.ErrUndecryptable) {
			r.finish(ctx, tid, row, requestID, revocationGaveUp, false, false)
		} else {
			r.again(ctx, tid, row, requestID)
		}
		return
	}

	var sent oauth.Report
	err = r.o.OAuth.Revoke(ctx, oauth.Endpoint{ClientID: app.ClientID, ClientAuth: app.ClientAuth, Secret: client,
		Revoked: func(report oauth.Report) { sent = report }}, app.RevocationUrl, token, row.Refresh)
	if err == nil {
		settled := r.finish(ctx, tid, row, requestID, revocationRevoked, true, false)
		if sent != nil {
			sent(requestID, settled)
		}
		return
	}
	var oe *oauth.Error
	if !errors.As(err, &oe) {
		oe = &oauth.Error{Class: oauth.ClassUnreachable}
	}
	logBlocked(r.o.Logger, requestID, err)
	var settled bool
	switch oe.Class {
	case oauth.ClassStatus, oauth.ClassUnreachable, oauth.ClassEgress:
		settled = r.again(ctx, tid, row, requestID)
	default:
		settled = r.finish(ctx, tid, row, requestID, revocationRefused, true,
			oe.Class == oauth.ClassInvalidClient && !app.ClientRefused)
	}
	if oe.Report != nil {
		oe.Report(requestID, settled)
	}
}

// again counts a failed attempt and sets the time of the next one; the third ends the revocation.
func (r *Revoker) again(ctx context.Context, tid tenant.ID, row taken, requestID string) bool {
	if int(row.Attempts) >= len(revocationSteps) {
		return r.finish(ctx, tid, row, requestID, revocationGaveUp, true, false)
	}
	var rows int64
	err := r.tenant(ctx, tid, func(ctx context.Context, tx store.Tx) (err error) {
		rows, err = queries.New(tx).RetryConnectionRevocation(ctx, queries.RetryConnectionRevocationParams{
			Wait: queries.Interval(revocationSteps[row.Attempts]), SinceQueued: queries.Interval(revocationTimes[row.Attempts]),
			ID: row.ID, LeaseUntil: row.lease})
		return err
	})
	if err != nil {
		r.o.Logger.Warn("a queued revocation cannot be recorded", "request_id", requestID, "error", err.Error())
	}
	return err == nil && rows == 1
}

// finish deletes the row and writes its audit row, in one transaction, and reports whether it did: a row that another
// sender took over meanwhile is left to it. attempted counts the attempt that ends it: the audit row says how many
// were made. refusedClient marks the application.
func (r *Revoker) finish(ctx context.Context, tid tenant.ID, row taken, requestID, outcome string, attempted, refusedClient bool) bool {
	var held bool
	err := r.tenant(ctx, tid, func(ctx context.Context, tx store.Tx) error {
		held = false
		q := queries.New(tx)
		if attempted {
			rows, err := q.RetryConnectionRevocation(ctx, queries.RetryConnectionRevocationParams{Wait: queries.Interval(0),
				SinceQueued: queries.Interval(0), ID: row.ID, LeaseUntil: row.lease})
			if err != nil || rows == 0 {
				return err
			}
		} else if _, err := q.HoldConnectionRevocation(ctx, queries.HoldConnectionRevocationParams{ID: row.ID, LeaseUntil: row.lease}); errors.Is(err, store.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		held = true
		if refusedClient {
			if err := q.SetOAuthApplicationClient(ctx, queries.SetOAuthApplicationClientParams{ID: row.ApplicationID, Refused: true, SecretVersion: row.secretVer}); err != nil {
				return err
			}
		}
		return q.FinishConnectionRevocation(ctx, queries.FinishConnectionRevocationParams{ID: row.ID, RequestID: requestID, Outcome: outcome})
	})
	if err != nil {
		r.o.Logger.Warn("a queued revocation cannot be recorded", "request_id", requestID, "error", err.Error())
	}
	return err == nil && held
}

// tenant runs a transaction of the tenant under its time.
func (r *Revoker) tenant(ctx context.Context, tid tenant.ID, f func(ctx context.Context, tx store.Tx) error) error {
	ctx, cancel := context.WithTimeout(ctx, settleTimeout)
	defer cancel()
	return r.o.DB.WithTenant(ctx, tid, f)
}
