package call

// The return of a consent (sprint 15.3, section 5.6): the one target under /-/ that takes no Pandokos credential.
// The person's browser brings the state of a consent that an administrator started, and the provider's code. The
// started consent is deleted by the statement that finds it, the code is exchanged with no database connection held
// and the tokens are stored where the connection is still as it was. Nothing of the request is logged, stored or
// answered.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	kqueries "github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/oauth"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/queries"
	"github.com/pandokos/pandokos/internal/requestid"
)

// Applications opens the client secret of an application of the organization of the tenant of tx (a tenant
// session).
type Applications interface {
	ClientSecret(ctx context.Context, tx store.Tx, applicationID string) (secret.Secret, error)
}

// ConsentMetrics counts the returns of consents (M89).
type ConsentMetrics interface {
	Consent(ctx context.Context, outcome string)
}

// The outcomes of a return whose state is known.
const (
	consentConnected      = "connected"
	consentDenied         = "denied"
	consentProviderError  = "provider_error"
	consentChanged        = "connection_changed"
	consentExchangeFailed = "exchange_failed"
	consentUnavailable    = "unavailable"
)

// ConsentOutcomes are how a return ends once its state is known.
var ConsentOutcomes = []string{consentConnected, consentDenied, consentProviderError, consentChanged, consentExchangeFailed,
	consentUnavailable}

// consentInvalid is what a return whose state is not known is counted as.
const consentInvalid = "invalid_request"

// The bounds of a return.
const (
	callbackSlots = 16 // returns whose state is being read, in the process
	exchangeMax   = 64 // returns whose state is known, in the process: they wait for a provider
	exchangeShare = 4  // of these, those of one organization
	maxQuery      = 4096
	maxCode       = 2048
)

// errNoPlace is a return that has no place among those that wait for a provider.
var errNoPlace = errors.New("no place for the exchange")

// callbackPath is the path of the return on the inference listener.
const callbackPath = "/-/oauth/callback"

// isCallback reports whether a target, as sent, is the return's.
func isCallback(target string) bool {
	rest, ok := strings.CutPrefix(target, callbackPath)
	return ok && (rest == "" || rest[0] == '?')
}

// CallbackOptions are the arguments of NewCallback.
type CallbackOptions struct {
	DB           *store.DB // the gateway role's, as the resolver's
	Unsealer     *vault.Unsealer
	Sealer       Sealer
	Applications Applications
	OAuth        *oauth.Client
	Logger       *slog.Logger
	Metrics      ConsentMetrics
	Invalidate   func(tid tenant.ID)
}

type callback struct {
	o         CallbackOptions
	slots     chan struct{}
	exchanges *places[string] // by organization: a slow provider of one leaves places to the others
}

// NewCallback returns the handler of the return of a consent.
func NewCallback(o CallbackOptions) http.Handler {
	return &callback{o: o, slots: make(chan struct{}, callbackSlots), exchanges: newPlaces[string](exchangeMax, exchangeShare)}
}

// returnQuery is what is read of the query of a return.
type returnQuery struct {
	state, code, problem string
	hasCode, hasProblem  bool
}

// parseReturn reads the query by hand: a parameter that counts is given once, and anything that another reader
// could take otherwise is refused. Every other parameter is ignored.
func parseReturn(raw string) (q returnQuery, ok bool) {
	if len(raw) > maxQuery || strings.Contains(raw, ";") {
		return q, false
	}
	var hasState bool
	for pair := range strings.SplitSeq(raw, "&") {
		name, value, _ := strings.Cut(pair, "=")
		name, err := url.QueryUnescape(name)
		if err != nil {
			return q, false
		}
		if value, err = url.QueryUnescape(value); err != nil {
			return q, false
		}
		var into *string
		var seen *bool
		switch name {
		case "state":
			into, seen = &q.state, &hasState
		case "code":
			into, seen = &q.code, &q.hasCode
		case "error":
			into, seen = &q.problem, &q.hasProblem
		default:
			continue
		}
		if *seen {
			return q, false
		}
		*into, *seen = value, true
	}
	if q.hasCode && (q.code == "" || len(q.code) > maxCode || strings.ContainsFunc(q.code, func(r rune) bool { return r < 0x20 || r > 0x7e })) {
		return q, false
	}
	return q, hasState
}

// ServeHTTP handles one return.
func (c *callback) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	id := requestid.New()
	h := w.Header()
	h.Set(HeaderRequestID, id)
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	st := &state{id: id, rawMethod: r.Method, sw: &statusWriter{ResponseWriter: w, requestID: id}}
	defer func() {
		if rec := recover(); rec != nil {
			c.o.Logger.Error("panic recovered", "request_id", id, "panic_type", fmt.Sprintf("%T", rec), "stack", string(debug.Stack()))
			if st.sw.code == 0 {
				problem(st, http.StatusInternalServerError, CodeInternal)
			}
		}
	}()
	leave := sync.OnceFunc(func() { <-c.slots })
	select {
	case c.slots <- struct{}{}:
		defer leave()
	default:
		c.count(r.Context(), consentUnavailable)
		retry(st, retryBusy)
		return
	}
	if r.Method != http.MethodGet {
		h.Set("Allow", http.MethodGet)
		c.refuse(r.Context(), st, http.StatusMethodNotAllowed)
		return
	}
	q, ok := parseReturn(r.URL.RawQuery)
	if !ok {
		c.refuse(r.Context(), st, http.StatusBadRequest)
		return
	}
	tid, hash, ok := oauth.ParseState(q.state)
	if !ok {
		c.refuse(r.Context(), st, http.StatusBadRequest)
		return
	}
	// The state is spent by the first statement and the code by the exchange: what follows does not end with a
	// browser that leaves.
	c.consent(context.WithoutCancel(r.Context()), st, q, tid, hash, leave)
}

// refuse answers a return that names no started consent: it is never redirected.
func (c *callback) refuse(ctx context.Context, st *state, status int) {
	c.count(ctx, consentInvalid)
	problem(st, status, CodeInvalidRequest)
}

func (c *callback) count(ctx context.Context, outcome string) {
	if c.o.Metrics != nil {
		c.o.Metrics.Consent(context.WithoutCancel(ctx), outcome)
	}
}

// consent runs the steps from the one that finds the started consent, in the tenant that the state names. A tenant
// that does not exist, one that is not active, a state that is not stored and one whose time has passed, which this
// spends, are answered alike. A return whose
// organization holds its share of the places keeps its state: it can be sent again. leave gives back the place among
// the returns that are being read.
func (c *callback) consent(ctx context.Context, st *state, q returnQuery, tid tenant.ID, hash [32]byte, leave func()) {
	var row queries.TakeConnectionConsentRow
	var organization string // whose place is held, "" for none
	defer func() {
		if organization != "" {
			c.exchanges.giveBack(organization)
		}
	}()
	err := c.bounded(ctx, func(ctx context.Context) error {
		return c.o.DB.WithTenant(ctx, tid, func(ctx context.Context, tx store.Tx) error {
			of, err := kqueries.New(tx).GetTenant(ctx, tid.String())
			if err != nil {
				return err
			}
			if tenant.State(of.State) != tenant.StateActive {
				return store.ErrNoRows
			}
			if row, err = queries.New(tx).TakeConnectionConsent(ctx, hash[:]); err != nil {
				return err
			}
			if row.Expired {
				return nil
			}
			owner, err := kqueries.New(tx).GetTenantOrganization(ctx)
			if err != nil {
				return err
			}
			if c.exchanges.take(owner.ID) != placeTaken {
				return errNoPlace
			}
			organization = owner.ID
			return nil
		})
	})
	switch {
	case errors.Is(err, errNoPlace):
		c.count(ctx, consentUnavailable)
		retry(st, retryBusy)
		return
	case errors.Is(err, store.ErrNoRows) || errors.Is(err, store.ErrTenantNotPinned) || err == nil && row.Expired:
		c.refuse(ctx, st, http.StatusBadRequest)
		return
	case err != nil:
		c.o.Logger.Warn("a return of a consent cannot be read", "request_id", st.id, "error", err.Error())
		c.count(ctx, consentUnavailable)
		retry(st, retryUnavailable)
		return
	}
	leave()
	outcome, recorded := c.complete(ctx, st.id, tid, row, q)
	if !recorded {
		c.record(ctx, st.id, tid, row.ConnectionID, outcome)
	}
	c.count(ctx, outcome)
	answer(st, row.ReturnUrl, outcome)
}

// complete ends a known consent and returns how; recorded says that its audit row is written with what it stored.
func (c *callback) complete(ctx context.Context, requestID string, tid tenant.ID, row queries.TakeConnectionConsentRow, q returnQuery,
) (outcome string, recorded bool) {
	switch {
	case q.hasProblem && q.problem == "access_denied":
		return consentDenied, false
	case q.hasProblem || !q.hasCode:
		return consentProviderError, false
	}

	var conn queries.GetConnectionForCallRow
	var client secret.Secret
	before := grantState{present: row.Granted}
	if row.ConsentedAt != nil {
		before.consented = *row.ConsentedAt
	}
	err := c.bounded(ctx, func(ctx context.Context) error {
		return c.o.DB.WithTenant(ctx, tid, func(ctx context.Context, tx store.Tx) error {
			qs := queries.New(tx)
			read, err := qs.GetConnectionForConsent(ctx, queries.GetConnectionForConsentParams{ConnectionID: row.ConnectionID, SettingsVersion: row.SettingsVersion})
			if errors.Is(err, store.ErrNoRows) {
				return errChanged
			}
			if err != nil {
				return err
			}
			conn = queries.GetConnectionForCallRow(read)
			if !consented(conn) || !conn.ApplicationEnabled || conn.ApplicationVersion != row.ApplicationVersion {
				return errChanged
			}
			client, err = c.o.Applications.ClientSecret(ctx, tx, conn.ApplicationID)
			return err
		})
	})
	switch {
	case errors.Is(err, errChanged):
		return consentChanged, false
	case err != nil:
		// The error may name the organization of a key: it is not written.
		c.o.Logger.Error("credential cannot be opened", "request_id", requestID)
		return consentUnavailable, false
	}
	var verifier secret.Secret
	err = c.bounded(ctx, func(ctx context.Context) (err error) {
		verifier, err = c.o.Unsealer.Unseal(ctx, tid, row.ID, row.KeyVersion, row.VerifierSealed)
		return err
	})
	if err != nil {
		c.o.Logger.Error("credential cannot be opened", "request_id", requestID)
		return consentUnavailable, false
	}

	got, err := c.o.OAuth.Exchange(ctx, oauth.Endpoint{TokenURL: conn.ApplicationTokenUrl, ClientID: conn.ApplicationClientID,
		ClientAuth: conn.ApplicationClientAuth, Secret: client}, q.code, row.RedirectUri, verifier)
	if err != nil {
		var oe *oauth.Error
		errors.As(err, &oe)
		logBlocked(c.o.Logger, requestID, err)
		if oe != nil && oe.Class == oauth.ClassInvalidClient && !conn.ApplicationClientRefused {
			c.mark(ctx, requestID, tid, conn.ApplicationID, conn.ApplicationSecretVersion)
		}
		if oe != nil && oe.Report != nil {
			// The row of the audit log is what the database takes of a failed exchange.
			oe.Report(requestID, c.record(ctx, requestID, tid, row.ConnectionID, consentExchangeFailed))
			return consentExchangeFailed, true
		}
		return consentExchangeFailed, false
	}

	err = c.store(ctx, requestID, tid, row, conn, before, got)
	if got.Report != nil {
		got.Report(requestID, err == nil)
	}
	switch {
	case errors.Is(err, errChanged):
		return consentChanged, false
	case err != nil:
		// The error may name the organization of a key: it is not written.
		c.o.Logger.Warn("a consent cannot be stored", "request_id", requestID)
		return consentUnavailable, false
	}
	if c.o.Invalidate != nil {
		c.o.Invalidate(tid)
	}
	return consentConnected, true
}

// grantState is what tells whether a connection's grant was revoked, or written by a consent, between two reads.
type grantState struct {
	present   bool
	consented time.Time
}

func grantOfConsent(ctx context.Context, q *queries.Queries, connectionID string) (grantState, error) {
	at, err := q.GetGrantConsent(ctx, connectionID)
	if errors.Is(err, store.ErrNoRows) {
		return grantState{}, nil
	}
	out := grantState{present: err == nil}
	if at != nil {
		out.consented = *at
	}
	return out, err
}

// store seals the tokens of an exchange and stores them with the audit row, in one transaction of the tenant, tried
// again like the settle of a renewal: the code is spent. A connection whose settings changed, a grant that was
// revoked while the provider was waited for, or one that another consent wrote meanwhile, takes nothing.
func (c *callback) store(ctx context.Context, requestID string, tid tenant.ID, row queries.TakeConnectionConsentRow,
	conn queries.GetConnectionForCallRow, before grantState, got oauth.Tokens,
) error {
	ctx, cancel := context.WithTimeout(ctx, settleTimeout)
	defer cancel()
	write := func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		if err := q.LockGrant(ctx, row.ConnectionID); err != nil {
			return err
		}
		now, err := grantOfConsent(ctx, q, row.ConnectionID)
		if err != nil {
			return err
		}
		if before.present && !now.present || now.present && !now.consented.Equal(before.consented) {
			return errChanged
		}
		seal := func(value secret.Secret) (string, vault.Sealed, error) {
			id, err := q.NewConnectionCredentialID(ctx)
			if err != nil {
				return "", vault.Sealed{}, err
			}
			sealed, err := c.o.Sealer.Seal(ctx, tx, tid, id, value)
			return id, sealed, err
		}
		id, access, err := seal(got.Access)
		if err != nil {
			return err
		}
		p := queries.StoreConsentGrantParams{ApplicationVersion: row.ApplicationVersion, KeyVersion: access.KeyVersion,
			AccessID: id, AccessSealed: access.Secret, Scope: got.Scope, ConnectionID: row.ConnectionID, SettingsVersion: row.SettingsVersion}
		if got.Lifetime > 0 {
			p.Lifetime = queries.Interval(got.Lifetime)
		}
		if !got.Refresh.IsZero() {
			refreshID, refresh, err := seal(got.Refresh)
			if err != nil {
				return err
			}
			p.RefreshID, p.RefreshSealed = &refreshID, refresh.Secret
		}
		rows, err := q.StoreConsentGrant(ctx, p)
		if err != nil {
			return err
		}
		if rows != 1 {
			return errChanged
		}
		// A stop that held the connection's row while the tokens were inserted did not see them.
		if stopped, err := q.IsConnectionStopped(ctx, row.ConnectionID); err != nil {
			return err
		} else if stopped {
			return errChanged
		}
		// A revocation of an earlier token that is still queued must not end this consent.
		if _, err := q.DeleteApplicationRevocations(ctx, conn.ApplicationID); err != nil {
			return err
		}
		if conn.ApplicationClientRefused {
			if err := q.SetOAuthApplicationClient(ctx, queries.SetOAuthApplicationClientParams{ID: conn.ApplicationID, Refused: false,
				SecretVersion: conn.ApplicationSecretVersion}); err != nil {
				return err
			}
		}
		return q.RecordConnectionConsent(ctx, queries.RecordConnectionConsentParams{ConnectionID: row.ConnectionID,
			RequestID: requestID, Outcome: consentConnected, Renewable: !got.Refresh.IsZero(), Scope: got.Scope})
	}
	var err error
	for try := 1; ; try++ {
		if err = c.o.DB.WithTenant(ctx, tid, write); err == nil || errors.Is(err, errChanged) || try == settleTries || ctx.Err() != nil {
			return err
		}
		time.Sleep(settlePause)
	}
}

// mark records on the application that the provider refuses its client. A failure changes nothing of the answer.
func (c *callback) mark(ctx context.Context, requestID string, tid tenant.ID, applicationID string, secretVersion int32) {
	err := c.bounded(ctx, func(ctx context.Context) error {
		return c.o.DB.WithTenant(ctx, tid, func(ctx context.Context, tx store.Tx) error {
			return queries.New(tx).SetOAuthApplicationClient(ctx, queries.SetOAuthApplicationClientParams{ID: applicationID, Refused: true,
				SecretVersion: secretVersion})
		})
	})
	if err != nil {
		c.o.Logger.Warn("a refused client cannot be marked", "request_id", requestID, "error", err.Error())
	}
}

// record writes the audit row of a consent that stored nothing, in a transaction of its own. Its failure is logged
// and does not change the answer.
func (c *callback) record(ctx context.Context, requestID string, tid tenant.ID, connectionID, outcome string) bool {
	err := c.bounded(ctx, func(ctx context.Context) error {
		return c.o.DB.WithTenant(ctx, tid, func(ctx context.Context, tx store.Tx) error {
			return queries.New(tx).RecordConnectionConsent(ctx, queries.RecordConnectionConsentParams{
				ConnectionID: connectionID, RequestID: requestID, Outcome: outcome})
		})
	})
	if err != nil {
		c.o.Logger.Warn("a consent cannot be recorded", "request_id", requestID, "error", err.Error())
	}
	return err == nil
}

// bounded runs the statements of a return under their time.
func (c *callback) bounded(ctx context.Context, f func(ctx context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, settleTimeout)
	defer cancel()
	return f(ctx)
}

// answer sends the browser to the return address of the consent with how it ended, or, without one, says it. The
// state is spent by now: nothing suggests sending the return again.
func answer(st *state, returnURL, outcome string) {
	h := st.sw.Header()
	if returnURL != "" {
		if u, err := url.Parse(returnURL); err == nil {
			u.RawQuery = returnParameters(u.RawQuery, outcome)
			h.Set("Location", u.String())
			st.sw.WriteHeader(http.StatusSeeOther)
			return
		}
	}
	status, body := http.StatusOK, map[string]string{"status": consentConnected}
	if outcome != consentConnected {
		status, body = http.StatusBadRequest, map[string]string{"status": "failed", "error": outcome, "detail": startAgain}
	}
	if outcome == consentUnavailable {
		status = http.StatusServiceUnavailable
	}
	out, err := json.Marshal(body)
	if err != nil {
		out = []byte(`{"status":"failed"}`)
	}
	h.Set("Content-Type", "application/json")
	h.Set("Content-Length", strconv.Itoa(len(out)))
	st.sw.WriteHeader(status)
	_, _ = st.sw.Write(out)
}

// startAgain is what a failed return says to do.
const startAgain = "this return cannot be sent again: start the consent again"

// returnParameters adds the outcome to the query of a return address. The caller's parameters stay as they were given,
// in their order and their encoding; one of its own named consent or error would be taken for the outcome and goes.
func returnParameters(raw, outcome string) string {
	var kept []string
	for pair := range strings.SplitSeq(raw, "&") {
		name, _, _ := strings.Cut(pair, "=")
		if n, err := url.QueryUnescape(name); err == nil && (n == "consent" || n == "error") || pair == "" {
			continue
		}
		kept = append(kept, pair)
	}
	if outcome == consentConnected {
		kept = append(kept, "consent="+consentConnected)
	} else {
		kept = append(kept, "consent=failed", "error="+url.QueryEscape(outcome))
	}
	return strings.Join(kept, "&")
}
