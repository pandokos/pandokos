package call

// Renewal on demand (sprint 15.3, section 5.7): a connection's access token is renewed by the call that needs it, by
// one call in the process and, through a lease on the grant's row, by one instance of the installation. No database
// connection is held while the provider is waited for.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"runtime/debug"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/oauth"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/queries"
)

// RenewalError is a token that could not be renewed.
type RenewalError struct {
	Class      string
	RetryAfter time.Duration
}

// Error names the class only.
func (e *RenewalError) Error() string { return "call: renewal failed: " + e.Class }

// Sealer seals what a token request obtains for a record of the tenant; *vault.Sealer is one.
type Sealer interface {
	Seal(ctx context.Context, tx store.Tx, id tenant.ID, record string, plaintext secret.Secret) (vault.Sealed, error)
}

// The times of a renewal.
const (
	pollEvery     = 250 * time.Millisecond // between two reads of a row that another instance holds
	waitSlack     = 5 * time.Second        // beyond the token timeout, the longest wait for another instance
	leaseSlack    = 20 * time.Second       // beyond the token timeout, the life of a lease
	settleTimeout = 5 * time.Second        // of the statements that store a result, and of any other statement
	settleTries   = 3
	settlePause   = 200 * time.Millisecond
	backoffBase   = 5 * time.Second
	backoffMax    = 5 * time.Minute
	marginMax     = time.Minute
	// waitRetry is what a caller is told that waited for another instance in vain.
	waitRetry = time.Second
)

// flightKey is what is being renewed: a connection at the settings its caller read, so that a caller that saw new
// settings never takes the result of a renewal for the old ones.
type flightKey struct {
	tenant     tenant.ID
	connection string
	settings   int32
	// application is the version of the application of a connection that names one, else 0.
	application int32
}

// flight is one renewal in the process. Its result is read once done is closed.
type flight struct {
	done chan struct{}
	got  renewed
	err  error
}

// renewed is what a renewal gives: a ready connection and the time, on the process clock, at which its token is due
// again (zero: not by time). held says that another instance is renewing and the renewer has a valid token of its own.
type renewed struct {
	resolved Resolved
	due      time.Time
	held     bool
}

// The outcomes of a lease that are not an error of the call.
var (
	errHeld    = errors.New("call: the lease is taken or the backoff is running")
	errCurrent = errors.New("call: a token is already stored")
	errChanged = errors.New("call: the row changed while its token was obtained")
)

// tokenState is what a row says of the access token, on the database's clock.
type tokenState struct {
	stored, valid, due bool
	dueIn              time.Duration // to the renewal time, when the token has a lifetime
	bounded            bool          // the token has a lifetime
	expiresIn          time.Duration // to its end, when the token has a lifetime
	retryIn            time.Duration // of the backoff, when positive
	leased             bool
}

func stateOfRow(row queries.GetConnectionForCallRow) tokenState {
	s := tokenState{stored: row.AccessID != nil && row.AccessObtainedAt != nil && row.GrantKeyVersion != nil}
	if row.RetryAt != nil {
		s.retryIn = row.RetryAt.Sub(row.DbNow)
	}
	s.leased = row.LeaseUntil != nil && row.LeaseUntil.After(row.DbNow)
	switch {
	case !s.stored:
		s.due = true
	case row.AccessExpiresAt == nil:
		s.valid = true
	default:
		margin := min(marginMax, row.AccessExpiresAt.Sub(*row.AccessObtainedAt)/2)
		s.bounded = true
		s.dueIn = row.AccessExpiresAt.Add(-margin).Sub(row.DbNow)
		s.expiresIn = row.AccessExpiresAt.Sub(row.DbNow)
		s.valid = s.expiresIn > 0
		s.due = !s.valid || s.dueIn <= 0
	}
	return s
}

// consented reports whether what is obtained for the connection comes from the consent of a person.
func consented(row queries.GetConnectionForCallRow) bool {
	return row.Scheme == connection.TypeOAuth2AuthorizationCode
}

// hasCredential is that of the connection's type: a stored secret, or, for a connection of an application, that the
// application is enabled.
func hasCredential(row queries.GetConnectionForCallRow) bool {
	if consented(row) {
		return row.ApplicationEnabled
	}
	return row.CredentialID != nil && row.KeyVersion != nil
}

// renewableRow reports whether another access token can be had without a person.
func renewableRow(row queries.GetConnectionForCallRow) bool {
	return !consented(row) || row.RefreshID != nil
}

// failureOf is the class that a row records, or the one of a wait that ended with nothing.
func failureOf(row queries.GetConnectionForCallRow) string {
	if row.Failure != nil && *row.Failure != "" {
		return *row.Failure
	}
	return oauth.ClassUnreachable
}

// ready makes the connection of a row with an access token: the token is presented as a bearer.
func ready(row queries.GetConnectionForCallRow, record string, token secret.Secret) (Resolved, error) {
	base, err := url.Parse(row.BaseUrl)
	if err != nil { // the text of the error holds the address
		return Resolved{}, fmt.Errorf("%w: the stored address of a connection does not parse", vault.ErrUnavailable)
	}
	return Resolved{ID: row.ID, Name: row.Name, Base: base, Private: row.Private,
		Scheme: connection.Scheme{Type: connection.SchemeBearer}, Secret: token, GrantID: record,
		Renewable: renewableRow(row)}, nil
}

// stored opens the access token of a row.
func (r *Resolver) stored(ctx context.Context, tid tenant.ID, requestID string, row queries.GetConnectionForCallRow) (renewed, error) {
	start := r.now()
	plain, err := r.unseal(ctx, tid, requestID, *row.AccessID, *row.GrantKeyVersion, row.AccessSealed)
	if err != nil {
		return renewed{}, err
	}
	out := renewed{}
	if out.resolved, err = ready(row, *row.AccessID, plain); err != nil {
		return renewed{}, err
	}
	if s := stateOfRow(row); s.bounded {
		due := s.dueIn
		if !renewableRow(row) { // served until it ends
			due = s.expiresIn
		}
		out.due = start.Add(due)
	}
	return out, nil
}

// storedInTime is stored for a renewal, which runs apart from its callers: nothing else would end it.
func (r *Resolver) storedInTime(ctx context.Context, tid tenant.ID, requestID string, row queries.GetConnectionForCallRow) (renewed, error) {
	ctx, cancel := context.WithTimeout(ctx, settleTimeout)
	defer cancel()
	return r.stored(ctx, tid, requestID, row)
}

// join returns the flight of a connection, and whether the caller has to fly it.
func (r *Resolver) join(k flightKey) (*flight, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if f, ok := r.flights[k]; ok {
		return f, false
	}
	f := &flight{done: make(chan struct{})}
	r.flights[k] = f
	return f, true
}

// renewable returns the connection of a row whose scheme is renewed, with a token to present. With a valid token
// only one caller renews and every other one uses that token; without one the callers wait for the renewal. read is
// when the row was read, on the process clock.
func (r *Resolver) renewable(ctx context.Context, tid tenant.ID, requestID string, row queries.GetConnectionForCallRow,
	read time.Time,
) (renewed, error) {
	s := stateOfRow(row)
	switch {
	case s.stored && !s.due:
		return r.stored(ctx, tid, requestID, row)
	case !renewableRow(row) && s.valid: // nothing to renew with
		return r.stored(ctx, tid, requestID, row)
	case !renewableRow(row):
		r.expire(ctx, tid, requestID, row)
		return renewed{}, ErrConsentRequired
	case s.valid && (s.retryIn > 0 || s.leased): // another instance is renewing, or nobody does for now
		return r.stored(ctx, tid, requestID, row)
	case !s.valid && s.retryIn > 0:
		return renewed{}, &RenewalError{Class: failureOf(row), RetryAfter: s.retryIn}
	case r.oauth == nil && s.valid:
		return r.stored(ctx, tid, requestID, row)
	case r.oauth == nil || consented(row) && r.apps == nil: // before any lease is taken
		return renewed{}, fmt.Errorf("%w: no token can be requested", vault.ErrUnavailable)
	}
	k := flightKey{tid, row.ID, row.SettingsVersion, row.ApplicationVersion}
	for {
		f, leader := r.join(k)
		if leader {
			// The renewal does not end with the caller that asked for it: others wait for it, and its result must be
			// stored whatever happens to the caller.
			go r.fly(context.WithoutCancel(ctx), k, f, requestID, row.Name, s.valid)
		} else if s.valid {
			return r.stored(ctx, tid, requestID, row)
		}
		select {
		case <-f.done:
		case <-ctx.Done():
			return renewed{}, fmt.Errorf("%w: %w", vault.ErrUnavailable, ctx.Err())
		}
		// The wait may have outlived the token read before it, which is served only while it is valid still.
		if s.valid && s.bounded && r.now().Sub(read) >= s.expiresIn {
			s.valid = false
		}
		var failed *RenewalError
		switch {
		case f.err == nil && !f.got.held:
			return f.got, nil
		case s.valid && (f.err == nil || errors.As(f.err, &failed) || errors.Is(f.err, vault.ErrUnavailable)):
			return r.stored(ctx, tid, requestID, row)
		case f.err != nil:
			return renewed{}, f.err
		}
		// The renewer had a token and left the renewal to another instance; this caller has none and waits.
	}
}

// expire records, once, that an access token without a refresh token ended: it is dropped and the event written.
// A failure to record changes nothing of the answer; the next call records it.
func (r *Resolver) expire(ctx context.Context, tid tenant.ID, requestID string, row queries.GetConnectionForCallRow) {
	if row.AccessID == nil {
		return // nothing was ever obtained, or it is gone
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), settleTimeout)
	defer cancel()
	err := r.db.WithTenant(ctx, tid, func(ctx context.Context, tx store.Tx) error {
		_, err := queries.New(tx).ExpireGrant(ctx, queries.ExpireGrantParams{ConnectionID: row.ID, AccessID: *row.AccessID})
		return err
	})
	if err != nil {
		r.log.Warn("an expired access token cannot be recorded", "request_id", requestID, "error", err.Error())
	}
}

// fly runs the renewal of a flight and ends it.
func (r *Resolver) fly(ctx context.Context, k flightKey, f *flight, requestID, name string, haveValid bool) {
	defer func() {
		if rec := recover(); rec != nil {
			r.log.Error("panic recovered", "request_id", requestID, "panic_type", fmt.Sprintf("%T", rec), "stack", string(debug.Stack()))
			f.err = fmt.Errorf("%w: the renewal ended abnormally", vault.ErrUnavailable)
		}
		r.mu.Lock()
		delete(r.flights, k)
		r.mu.Unlock()
		close(f.done)
	}()
	f.got, f.err = r.renew(ctx, k, requestID, name, haveValid)
}

// read returns the row of a connection, which must still be the one that is being renewed and usable.
func (r *Resolver) read(ctx context.Context, q *queries.Queries, id, name string) (queries.GetConnectionForCallRow, error) {
	row, err := q.GetConnectionForCall(ctx, name)
	switch {
	case errors.Is(err, store.ErrNoRows) || err == nil && row.ID != id:
		return row, ErrNotFound
	case err != nil:
		return row, fmt.Errorf("%w: %w", vault.ErrUnavailable, err)
	case !row.Enabled:
		return row, ErrDisabled
	case !hasCredential(row):
		return row, ErrNoCredential
	case consented(row):
	case row.Scheme != connection.TypeOAuth2ClientCredentials || row.TokenUrl == nil || row.ClientID == nil || row.ClientAuth == nil:
		return row, fmt.Errorf("%w: the connection changed", vault.ErrUnavailable)
	}
	return row, nil
}

// lease takes the lease of a connection's renewal and returns the row as it is then: a revocation or a change that
// committed before is seen. errCurrent comes with the row of a token that another instance stored meanwhile.
func (r *Resolver) lease(ctx context.Context, k flightKey, name string) (row queries.GetConnectionForCallRow, taken queries.TakeGrantLeaseRow, token string, err error) {
	ctx, cancel := context.WithTimeout(ctx, settleTimeout)
	defer cancel()
	err = r.db.WithTenant(ctx, k.tenant, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		if err := q.DeleteStaleGrant(ctx, k.connection); err != nil {
			return err
		}
		var err error
		if token, err = q.NewConnectionCredentialID(ctx); err != nil { // a new identifier of the database
			return err
		}
		taken, err = q.TakeGrantLease(ctx, queries.TakeGrantLeaseParams{Lease: token, Hold: queries.Interval(r.tokenTimeout + leaseSlack), ConnectionID: k.connection})
		if errors.Is(err, store.ErrNoRows) {
			return errHeld
		}
		if err != nil {
			return err
		}
		if row, err = r.read(ctx, q, k.connection, name); err != nil {
			return err
		}
		s := stateOfRow(row)
		switch {
		case s.stored && !s.due, !renewableRow(row) && s.valid:
			return errCurrent // the lease is rolled back
		case !renewableRow(row): // the consent was revoked or ended meanwhile
			return ErrConsentRequired
		case row.SettingsVersion != taken.SettingsVersion,
			consented(row) && (taken.ApplicationVersion == nil || *taken.ApplicationVersion != row.ApplicationVersion):
			return errChanged
		}
		return nil
	})
	return row, taken, token, err
}

// renew obtains a token, or waits for the instance that is obtaining one. A result that the row no longer takes is
// not used: the row is resolved once more.
func (r *Resolver) renew(ctx context.Context, k flightKey, requestID, name string, haveValid bool) (renewed, error) {
	deadline := time.Now().Add(r.tokenTimeout + waitSlack)
	waiting, again := false, false
	for {
		if waiting {
			time.Sleep(pollEvery)
			row, err := r.poll(ctx, k, name)
			if err != nil {
				return renewed{}, err
			}
			switch s := stateOfRow(row); {
			case s.valid:
				return r.storedInTime(ctx, k.tenant, requestID, row)
			case s.retryIn > 0:
				return renewed{}, &RenewalError{Class: failureOf(row), RetryAfter: s.retryIn}
			case time.Now().After(deadline):
				return renewed{}, &RenewalError{Class: failureOf(row), RetryAfter: waitRetry}
			case s.leased:
				continue
			}
		}
		row, taken, lease, err := r.lease(ctx, k, name)
		switch {
		case errors.Is(err, errCurrent):
			return r.storedInTime(ctx, k.tenant, requestID, row)
		case errors.Is(err, errHeld) && haveValid:
			return renewed{held: true}, nil
		case errors.Is(err, errHeld) || errors.Is(err, errChanged):
			if time.Now().After(deadline) {
				return renewed{}, &RenewalError{Class: oauth.ClassUnreachable, RetryAfter: waitRetry}
			}
			waiting = true
			continue
		case errors.Is(err, ErrNotFound) || errors.Is(err, ErrDisabled) || errors.Is(err, ErrNoCredential) ||
			errors.Is(err, ErrConsentRequired) || errors.Is(err, vault.ErrUnavailable):
			return renewed{}, err
		case err != nil:
			return renewed{}, fmt.Errorf("%w: %w", vault.ErrUnavailable, err)
		}
		got, err := r.request(ctx, k, requestID, row, taken, lease)
		if !errors.Is(err, errChanged) {
			return got, err
		}
		if again {
			return renewed{}, &RenewalError{Class: oauth.ClassUnreachable, RetryAfter: waitRetry}
		}
		again, haveValid, waiting = true, false, false
		deadline = time.Now().Add(r.tokenTimeout + waitSlack)
	}
}

// poll reads the row again.
func (r *Resolver) poll(ctx context.Context, k flightKey, name string) (row queries.GetConnectionForCallRow, err error) {
	ctx, cancel := context.WithTimeout(ctx, settleTimeout)
	defer cancel()
	err = r.db.WithTenant(ctx, k.tenant, func(ctx context.Context, tx store.Tx) (err error) {
		row, err = r.read(ctx, queries.New(tx), k.connection, name)
		return err
	})
	if err != nil && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrDisabled) && !errors.Is(err, ErrNoCredential) && !errors.Is(err, vault.ErrUnavailable) {
		err = fmt.Errorf("%w: %w", vault.ErrUnavailable, err)
	}
	return row, err
}

// request sends the one token request of a lease, and stores or records what became of it. The token timeout runs
// from here, where the lease was just taken.
func (r *Resolver) request(ctx context.Context, k flightKey, requestID string, row queries.GetConnectionForCallRow,
	taken queries.TakeGrantLeaseRow, lease string,
) (renewed, error) {
	reqCtx, cancel := context.WithTimeout(ctx, r.tokenTimeout)
	defer cancel()
	endpoint, refresh, err := r.asking(reqCtx, k.tenant, requestID, row)
	if err != nil {
		// The key service is away, not the provider: nothing is recorded against the connection. A lease that cannot
		// be given back ends by itself.
		_ = r.store(ctx, k.tenant, func(ctx context.Context, tx store.Tx) error {
			return queries.New(tx).ReleaseGrantLease(ctx, queries.ReleaseGrantLeaseParams{ConnectionID: k.connection, Lease: lease})
		})
		return renewed{}, err
	}
	var got oauth.Tokens
	if consented(row) {
		got, err = r.oauth.Refresh(reqCtx, endpoint, refresh)
	} else {
		got, err = r.oauth.ClientCredentials(reqCtx, endpoint, row.Scopes)
	}
	if err != nil {
		class, report := oauth.ClassUnreachable, oauth.Report(nil)
		var oe *oauth.Error
		if errors.As(err, &oe) {
			class, report = oe.Class, oe.Report
		}
		logBlocked(r.log, requestID, err)
		if class == oauth.ClassInvalidGrant {
			return renewed{}, r.dropped(ctx, k, requestID, taken, lease, report)
		}
		return renewed{}, r.failed(ctx, k, requestID, row, taken, lease, class, report)
	}
	return r.settle(ctx, k, requestID, row, taken, lease, refresh, got)
}

// asking opens what a token request of the row is made with: the client and, for the grant of a consent, the
// refresh token. An error is that the key service or the database is away.
func (r *Resolver) asking(ctx context.Context, tid tenant.ID, requestID string, row queries.GetConnectionForCallRow,
) (e oauth.Endpoint, refresh secret.Secret, err error) {
	if !consented(row) {
		e = oauth.Endpoint{TokenURL: *row.TokenUrl, ClientID: *row.ClientID, ClientAuth: *row.ClientAuth, Private: row.Private}
		e.Secret, err = r.unseal(ctx, tid, requestID, *row.CredentialID, *row.KeyVersion, row.Sealed)
		return e, refresh, err
	}
	e = oauth.Endpoint{TokenURL: row.ApplicationTokenUrl, ClientID: row.ApplicationClientID, ClientAuth: row.ApplicationClientAuth}
	if e.Secret, err = applicationSecret(ctx, r.db, r.apps, tid, row.ApplicationID); err != nil {
		// The error names the organization of the key: the line says only that the secret does not open.
		r.log.Error("credential cannot be opened", "request_id", requestID)
		return e, refresh, fmt.Errorf("%w: %w", vault.ErrUnavailable, err)
	}
	refresh, err = r.unseal(ctx, tid, requestID, *row.RefreshID, *row.GrantKeyVersion, row.RefreshSealed)
	return e, refresh, err
}

// applicationSecret opens the client secret of an application in the session of the tenant.
func applicationSecret(ctx context.Context, db *store.DB, apps Applications, tid tenant.ID, id string) (v secret.Secret, err error) {
	err = db.WithTenant(ctx, tid, func(ctx context.Context, tx store.Tx) (err error) {
		v, err = apps.ClientSecret(ctx, tx, id)
		return err
	})
	return v, err
}

// dropped deletes what was obtained with a consent that the provider says it ended, where the refresh token is still
// the one that was sent, and returns the error of the call.
func (r *Resolver) dropped(ctx context.Context, k flightKey, requestID string, taken queries.TakeGrantLeaseRow, lease string,
	report oauth.Report,
) error {
	var rows int64
	err := r.store(ctx, k.tenant, func(ctx context.Context, tx store.Tx) (err error) {
		q := queries.New(tx)
		rows, err = write(ctx, q, k.connection, lease, func() (int64, error) {
			return q.DropGrantTokens(ctx, queries.DropGrantTokensParams{ConnectionID: k.connection, RefreshID: *taken.RefreshID})
		})
		return err
	})
	if report != nil {
		report(requestID, err == nil && rows == 1)
	}
	switch {
	case err != nil:
		return fmt.Errorf("%w: the refusal cannot be recorded", vault.ErrUnavailable)
	case rows == 0: // another holder stored a token, or the consent changed
		return errChanged
	}
	return ErrConsentRequired
}

// logBlocked writes the line of a refusal of the egress guard, as a brokered call does.
func logBlocked(log *slog.Logger, requestID string, err error) {
	var b blocked
	if !errors.As(err, &b) {
		return
	}
	attrs := []any{"request_id", requestID, "reason", b.BlockedReason()}
	if addr := b.BlockedAddr(); addr != "" {
		attrs = append(attrs, "address", addr)
	}
	log.Warn("egress blocked", attrs...)
}

// store runs the statements that store a result, again when they fail, on a time of their own.
func (r *Resolver) store(ctx context.Context, tid tenant.ID, fn func(ctx context.Context, tx store.Tx) error) (err error) {
	ctx, cancel := context.WithTimeout(ctx, settleTimeout)
	defer cancel()
	for try := 1; ; try++ {
		if err = r.db.WithTenant(ctx, tid, fn); err == nil || try == settleTries || ctx.Err() != nil {
			return err
		}
		time.Sleep(settlePause)
	}
}

// write runs the statement that stores or records the result of a token request, which changes one row or none. It
// runs behind the lock of the row, so that it sees a client secret that was written meanwhile, and a holder whose
// result is not taken gives its lease back.
func write(ctx context.Context, q *queries.Queries, connectionID, lease string, statement func() (int64, error)) (int64, error) {
	if err := q.LockGrant(ctx, connectionID); err != nil {
		return 0, err
	}
	rows, err := statement()
	if err != nil || rows == 1 {
		return rows, err
	}
	return rows, q.ReleaseGrantLease(ctx, queries.ReleaseGrantLeaseParams{ConnectionID: connectionID, Lease: lease})
}

// settle seals the new token and stores it where the row still holds what was used to obtain it.
func (r *Resolver) settle(ctx context.Context, k flightKey, requestID string, row queries.GetConnectionForCallRow,
	taken queries.TakeGrantLeaseRow, lease string, refresh secret.Secret, got oauth.Tokens,
) (renewed, error) {
	var record string
	var rows int64
	err := r.store(ctx, k.tenant, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		var err error
		if record, err = q.NewConnectionCredentialID(ctx); err != nil {
			return err
		}
		sealed, err := r.sealer.Seal(ctx, tx, k.tenant, record, got.Access)
		if err != nil {
			return err
		}
		p := queries.SettleGrantParams{KeyVersion: sealed.KeyVersion, AccessID: record, AccessSealed: sealed.Secret,
			ConnectionID: k.connection, SettingsVersion: taken.SettingsVersion, ApplicationVersion: taken.ApplicationVersion,
			UsedAccessID: taken.AccessID, UsedRefreshID: taken.RefreshID, Lease: lease, CredentialID: row.CredentialID}
		// The key version of a row covers both tokens: a refresh token that is kept is sealed again when the data
		// key of the access token is another.
		next := got.Refresh
		if next.IsZero() && consented(row) && sealed.KeyVersion != *row.GrantKeyVersion {
			next = refresh
		}
		if !next.IsZero() && consented(row) {
			id, err := q.NewConnectionCredentialID(ctx)
			if err != nil {
				return err
			}
			kept, err := r.sealer.Seal(ctx, tx, k.tenant, id, next)
			if err != nil {
				return err
			}
			p.RefreshID, p.RefreshSealed = &id, kept.Secret
		}
		if got.Lifetime > 0 {
			p.Lifetime = queries.Interval(got.Lifetime)
		}
		if got.HasScope {
			p.Scope = &got.Scope
		}
		rows, err = write(ctx, q, k.connection, lease, func() (int64, error) { return q.SettleGrant(ctx, p) })
		if err != nil || rows != 1 || !row.ApplicationClientRefused {
			return err
		}
		return q.SetOAuthApplicationClient(ctx, queries.SetOAuthApplicationClientParams{ID: row.ApplicationID, Refused: false,
			SecretVersion: row.ApplicationSecretVersion})
	})
	if got.Report != nil {
		got.Report(requestID, err == nil && rows == 1, !got.Refresh.IsZero())
	}
	switch {
	case err != nil:
		return renewed{}, fmt.Errorf("%w: the access token cannot be stored", vault.ErrUnavailable)
	case rows == 0:
		return renewed{}, errChanged
	}
	out := renewed{}
	if out.resolved, err = ready(row, record, got.Access); err != nil {
		return renewed{}, err
	}
	if got.Lifetime > 0 {
		out.due = r.now().Add(got.Lifetime - min(marginMax, got.Lifetime/2))
	}
	return out, nil
}

// failed records a failed request on the row, which starts the backoff and releases the lease, and returns the error of the call.
func (r *Resolver) failed(ctx context.Context, k flightKey, requestID string, row queries.GetConnectionForCallRow,
	taken queries.TakeGrantLeaseRow, lease, class string, report oauth.Report,
) error {
	backoff := backoffMax
	if taken.Failures >= 0 && taken.Failures < 16 {
		backoff = min(backoffBase<<taken.Failures, backoffMax)
	}
	var rows int64
	err := r.store(ctx, k.tenant, func(ctx context.Context, tx store.Tx) (err error) {
		q := queries.New(tx)
		var secretVersion *int32
		if consented(row) {
			secretVersion = &row.ApplicationSecretVersion
		}
		rows, err = write(ctx, q, k.connection, lease, func() (int64, error) {
			return q.FailGrant(ctx, queries.FailGrantParams{Failure: class, Backoff: queries.Interval(backoff),
				ConnectionID: k.connection, Lease: lease, ApplicationVersion: taken.ApplicationVersion, CredentialID: row.CredentialID,
				SecretVersion: secretVersion})
		})
		// The organization learns from its application that its client is refused.
		if err != nil || rows != 1 || class != oauth.ClassInvalidClient || !consented(row) || row.ApplicationClientRefused {
			return err
		}
		return q.SetOAuthApplicationClient(ctx, queries.SetOAuthApplicationClientParams{ID: row.ApplicationID, Refused: true,
			SecretVersion: row.ApplicationSecretVersion})
	})
	if report != nil {
		report(requestID, err == nil && rows == 1)
	}
	switch {
	case err != nil:
		return fmt.Errorf("%w: the failure cannot be recorded", vault.ErrUnavailable)
	case rows == 0: // the lease was taken over, the row discarded or the client secret replaced
		return errChanged
	}
	return &RenewalError{Class: class, RetryAfter: backoff}
}

// Refused marks the access token of a connection as refused by the API: the next call renews it, unless the token
// cannot be renewed or is less than a minute old, when nothing changes, what is kept included. A token that another instance already marked
// or replaced is only dropped here. An error is logged and not returned: the answer of the API passes as it is.
func (r *Resolver) Refused(ctx context.Context, tid tenant.ID, requestID string, v Resolved) {
	if v.GrantID == "" {
		return
	}
	var current bool
	err := r.db.WithTenant(ctx, tid, func(ctx context.Context, tx store.Tx) (err error) {
		q := queries.New(tx)
		if v.Renewable { // a token that cannot be renewed is never marked
			if _, err = q.RefuseGrantToken(ctx, queries.RefuseGrantTokenParams{ConnectionID: v.ID, AccessID: v.GrantID}); err != nil {
				return err
			}
		}
		current, err = q.IsCurrentGrantToken(ctx, queries.IsCurrentGrantTokenParams{ConnectionID: v.ID, AccessID: v.GrantID})
		return err
	})
	if err != nil {
		r.log.Warn("a refused access token cannot be marked", "request_id", requestID, "error", err.Error())
		return
	}
	if current {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.epoch++
	if _, ok := r.tenants[tid][v.Name]; ok {
		delete(r.tenants[tid], v.Name)
		r.n--
	}
}
