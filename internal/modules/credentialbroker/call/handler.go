package call

// The steps of a brokered call (sprint 15.2, section 5.2), in this order, the first refusal answers: request ID,
// authentication, the request, the permission, room, the connection, the record, the forward, the answer.

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptrace"
	"net/http/httputil"
	"net/url"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/pandokos/pandokos/internal/buildinfo"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/perm"
	"github.com/pandokos/pandokos/internal/requestid"
)

// Authenticator turns the presented credential into a principal. It returns an error that wraps
// authz.ErrUnauthenticated or authz.ErrUnavailable.
type Authenticator interface {
	Authenticate(ctx context.Context, presented string, peer []*x509.Certificate) (authz.Principal, error)
}

// AuthFailure is a failed authentication to audit.
type AuthFailure struct{ RequestID, Reason, KeyID, TenantID, IssuerID, IssuerScope, Subject, OrganizationID string }

// FailureRecorder audits a failed authentication.
type FailureRecorder interface {
	Record(ctx context.Context, f AuthFailure) (audited bool)
}

// Options configure a Handler.
type Options struct {
	Logger              *slog.Logger      // required
	Authenticator       Authenticator     // required
	Failures            FailureRecorder   // optional
	Connections         Connections       // required
	Recorder            Recorder          // required
	Public, Private     http.RoundTripper // required: Guard.Transport(false), Guard.Within(networks)
	Timeout             time.Duration     // to the answer headers; positive
	MaxDuration         time.Duration     // the whole call; not below Timeout
	MaxRequestBodyBytes int64             // positive
	MaxConcurrent       int               // positive
	// MaxConcurrentPerTenant is the share of one tenant in MaxConcurrent, and never more than it; positive.
	MaxConcurrentPerTenant int
	Tracer                 trace.TracerProvider // required
	PropagateTrace         bool
	Metrics                Metrics          // optional
	Now                    func() time.Time // optional
	Callback               http.Handler     // the return of a consent, at /-/oauth/callback; optional
}

// The values of Retry-After: no slot, and a database or a key service out of reach.
const (
	retryBusy        = "1"
	retryUnavailable = "5"
)

// ioGrace is added to max_duration for the deadlines of the caller's connection, so that the call's own end comes
// first and is the one that is answered and reported.
const ioGrace = 5 * time.Second

// refuseTimeout bounds the mark of a token that the external API refused, which the answer waits for.
const refuseTimeout = 2 * time.Second

// methods are the ones that are forwarded. PROPFIND (RFC 4918) and REPORT (RFC 3253) read a CalDAV calendar (RFC 4791);
// the other methods of WebDAV are not forwarded.
var methods = []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
	http.MethodDelete, http.MethodOptions, "PROPFIND", "REPORT"}

func forwarded(m string) bool { return slices.Contains(methods, m) }

// The causes a forwarded call ends for on Pandokos's side.
var (
	errHeaderTimeout = errors.New("call: no answer headers in time")
	errMaxDuration   = errors.New("call: the call is over its maximum duration")
	errUpgrade       = errors.New("call: the external API switched protocols")
)

// blocked is what is recognized of a refusal of the egress guard.
type blocked interface {
	BlockedReason() string
	BlockedAddr() string
}

// Handler serves brokered calls.
type Handler struct {
	log         *slog.Logger
	auth        Authenticator
	failures    FailureRecorder
	conns       Connections
	records     Recorder
	timeout     time.Duration
	maxDuration time.Duration
	maxBody     int64
	places      *places[tenant.ID] // one per call in flight
	tracer      trace.Tracer
	propagate   bool
	metrics     Metrics
	now         func() time.Time
	proxy       *httputil.ReverseProxy
	callback    http.Handler
}

// New validates the options and returns a Handler.
func New(o Options) (*Handler, error) {
	switch {
	case o.Logger == nil || o.Authenticator == nil || o.Connections == nil || o.Recorder == nil || o.Public == nil || o.Private == nil || o.Tracer == nil:
		return nil, errors.New("call: a handler needs a logger, an authenticator, connections, a recorder, two transports and a tracer")
	case o.Timeout <= 0 || o.MaxDuration < o.Timeout || o.MaxRequestBodyBytes <= 0 || o.MaxConcurrent <= 0 || o.MaxConcurrentPerTenant <= 0:
		return nil, errors.New("call: the limits of a handler must be positive, and the maximum duration not below the timeout")
	}
	now := o.Now
	if now == nil {
		now = time.Now
	}
	h := &Handler{log: o.Logger, auth: o.Authenticator, failures: o.Failures, conns: o.Connections, records: o.Recorder,
		timeout: o.Timeout, maxDuration: o.MaxDuration, maxBody: o.MaxRequestBodyBytes, places: newPlaces[tenant.ID](o.MaxConcurrent, o.MaxConcurrentPerTenant),
		tracer:    o.Tracer.Tracer("github.com/pandokos/pandokos", trace.WithInstrumentationVersion(buildinfo.Version)),
		propagate: o.PropagateTrace, metrics: o.Metrics, now: now, callback: o.Callback}
	h.proxy = &httputil.ReverseProxy{
		Rewrite:        rewrite,
		Transport:      &classTransport{public: o.Public, private: o.Private},
		FlushInterval:  -1,
		ModifyResponse: h.modifyResponse,
		ErrorHandler:   h.errorHandler,
		// The library's lines quote errors of the connection, which hold the destination: none is written.
		ErrorLog: slog.NewLogLogger(slog.DiscardHandler, slog.LevelDebug),
	}
	return h, nil
}

type stateKey struct{}

// state is the state of one call, reached through the request context by the proxy's callbacks, which run on the
// handler goroutine. Only connected and the flags of body are written elsewhere.
type state struct {
	start             time.Time
	id                string
	rawMethod, method string // as sent, and the label of the line, spans and metrics
	sw                *statusWriter
	callerCx, outCx   context.Context

	tenant    tenant.ID
	resolved  Resolved
	out       outRequest
	injected  string
	timer     *time.Timer
	body      *requestBody
	connected atomic.Bool // a connection to the external API was obtained
	forwardAt time.Time

	errCode, refusal          string
	upstreamErr, egressReason string
	upstreamStatus, echoes    int
	ttfb                      time.Duration
	clientError, delivered    bool
	server, client            trace.Span
	traceID                   string
}

func stateOf(ctx context.Context) *state {
	st, _ := ctx.Value(stateKey{}).(*state)
	return st
}

// ServeHTTP handles one brokered call, or the return of a consent.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.callback != nil && isCallback(r.RequestURI) {
		h.returned(w, r)
		return
	}
	st := &state{start: h.now(), id: requestid.New(), rawMethod: r.Method, method: methodLabel(r.Method), callerCx: r.Context()}
	st.sw = &statusWriter{ResponseWriter: w, requestID: st.id}
	w.Header().Set(HeaderRequestID, st.id)
	defer func() { h.finish(st, recover()) }()

	// The reads of the authentication share one bound; the context carries no deadline (lookup.Bound).
	r = r.WithContext(lookup.Start(r.Context()))
	p, ok := h.authenticate(r, st)
	if !ok {
		return
	}
	ctx := h.startServerSpan(r, st)

	name, t, ok := h.request(r, st)
	if !ok {
		return
	}
	switch authz.Decide(p, perm.Use, authz.Target{TenantID: p.TenantID}) {
	case authz.Allow:
	case authz.DenyTenantState:
		problem(st, http.StatusForbidden, CodeTenantSuspended)
		return
	default:
		problem(st, http.StatusForbidden, CodeForbidden)
		return
	}
	// A call that a Pandokos sent, this one or another, would hold a place at every turn (HeaderHop).
	if _, came := r.Header[HeaderHop]; came {
		st.refusal = "loop"
		problem(st, http.StatusForbidden, CodeDestinationNotAllowed)
		return
	}
	switch h.places.take(p.TenantID) {
	case placeTaken:
	case shareFull:
		st.refusal = "tenant_share"
		retry(st, retryBusy)
		return
	default:
		retry(st, retryBusy)
		return
	}
	// The place is given back on every way out, a panic included.
	defer func() {
		h.places.giveBack(p.TenantID)
		h.measure(st.id, func(m Metrics) { m.Active(-1) })
	}()
	h.measure(st.id, func(m Metrics) { m.Active(1) })

	if !h.connection(ctx, st, p, name) || !h.record(ctx, st, p) {
		return
	}
	h.forward(ctx, w, r, st, t)
}

// returned hands the return of a consent to its handler, under a server span that names the constant path only:
// the query holds the state and the code.
func (h *Handler) returned(w http.ResponseWriter, r *http.Request) {
	method := methodLabel(r.Method)
	ctx, span := h.tracer.Start(r.Context(), method+" "+callbackPath, trace.WithSpanKind(trace.SpanKindServer),
		trace.WithAttributes(attribute.String(attrMethod, method), attribute.String(attrPath, callbackPath)))
	defer span.End()
	h.callback.ServeHTTP(w, r.WithContext(ctx))
}

// gone aborts the connection when the caller left or the server is being forced down: there is nobody to answer,
// and returning without a write would let net/http send an empty 200.
func gone(st *state) {
	if st.callerCx.Err() != nil {
		panic(http.ErrAbortHandler)
	}
}

// failureDetail is the shape of authn.FailureDetail, which is an alias of this struct.
type failureDetail = struct{ Reason, KeyID, TenantID, IssuerID, IssuerScope, Subject, OrganizationID string }

// bearerCredential returns the value of "Authorization: Bearer <value>", the one place of the caller's credential.
func bearerCredential(h http.Header) (string, bool) {
	scheme, v, ok := strings.Cut(h.Get("Authorization"), " ")
	v = strings.TrimSpace(v)
	return v, ok && strings.EqualFold(scheme, "Bearer") && v != ""
}

// authenticate runs step 2. It answers and returns false when the call is refused.
func (h *Handler) authenticate(r *http.Request, st *state) (authz.Principal, bool) {
	detail := failureDetail{Reason: "malformed"}
	if presented, ok := bearerCredential(r.Header); ok {
		var peer []*x509.Certificate
		if r.TLS != nil {
			peer = r.TLS.PeerCertificates
		}
		p, err := h.auth.Authenticate(r.Context(), presented, peer)
		switch {
		case err == nil:
			return p, true
		case errors.Is(err, authz.ErrUnavailable):
			gone(st)
			retry(st, retryUnavailable)
			return authz.Principal{}, false
		}
		detail = failureDetail{Reason: "unauthenticated"}
		var d interface{ Detail() failureDetail }
		if errors.As(err, &d) {
			detail = d.Detail()
		}
	}
	// The line says why, never who (ADR 0055).
	attrs := []any{"listener", "inference", "request_id", st.id, "reason", detail.Reason}
	if h.failures != nil && authz.FailureAuditable(detail.TenantID, detail.IssuerID, detail.IssuerScope, detail.Subject) {
		audited := h.failures.Record(r.Context(), AuthFailure{RequestID: st.id, Reason: detail.Reason, KeyID: detail.KeyID,
			TenantID: detail.TenantID, IssuerID: detail.IssuerID, IssuerScope: detail.IssuerScope, Subject: detail.Subject, OrganizationID: detail.OrganizationID})
		attrs = append(attrs, "audited", audited)
	}
	h.log.Warn("authentication failed", attrs...)
	problem(st, http.StatusUnauthorized, CodeUnauthenticated)
	return authz.Principal{}, false
}

// request runs step 3: the method, then the target.
func (h *Handler) request(r *http.Request, st *state) (string, target, bool) {
	if !forwarded(r.Method) {
		st.sw.Header().Set("Allow", strings.Join(methods, ", "))
		problem(st, http.StatusMethodNotAllowed, CodeInvalidRequest)
		return "", target{}, false
	}
	t, err := parseTarget(r.RequestURI)
	if r.URL.Scheme != "" || r.URL.Host != "" || r.URL.Opaque != "" {
		err = errPath
	}
	switch {
	case err == nil:
		return t.name, t, true
	case errors.Is(err, errNotConnection):
		problem(st, http.StatusNotFound, CodeNotFound)
	case errors.Is(err, errNoSuchName):
		st.refusal = "unknown"
		problem(st, http.StatusNotFound, CodeConnectionNotFound)
	default:
		problem(st, http.StatusBadRequest, CodeInvalidRequest)
	}
	return "", target{}, false
}

// connection runs step 6.
func (h *Handler) connection(ctx context.Context, st *state, p authz.Principal, name string) bool {
	res, err := h.conns.Resolve(ctx, p, st.id, name)
	if err == nil && res.Base != nil {
		st.tenant, st.resolved = p.TenantID, res
		return true
	}
	gone(st)
	var renewal *RenewalError
	switch {
	case errors.As(err, &renewal):
		st.sw.Header().Set("Retry-After", retryAfter(renewal.RetryAfter))
		problem(st, http.StatusBadGateway, CodeRenewalFailed)
	case errors.Is(err, ErrNotFound):
		st.refusal = "unknown"
		if NotAdmitted(err) {
			st.refusal = "not_admitted"
		}
		problem(st, http.StatusNotFound, CodeConnectionNotFound)
	case errors.Is(err, ErrDisabled):
		problem(st, http.StatusConflict, CodeConnectionDisabled)
	case errors.Is(err, ErrNoCredential):
		problem(st, http.StatusConflict, CodeNoCredential)
	case errors.Is(err, ErrConsentRequired):
		problem(st, http.StatusConflict, CodeConsentRequired)
	default:
		retry(st, retryUnavailable)
	}
	return false
}

// retryAfter is a wait in whole seconds, rounded up, from 1 to 300.
func retryAfter(d time.Duration) string {
	return strconv.FormatInt(int64(min(max((d+time.Second-1)/time.Second, 1), 300)), 10)
}

// record runs step 7: no credential is used for a call that has no record.
func (h *Handler) record(ctx context.Context, st *state, p authz.Principal) bool {
	err := h.records.Record(ctx, Call{Tenant: p.TenantID, RequestID: st.id, ConnectionID: st.resolved.ID,
		ConnectionName: st.resolved.Name, Actor: audit.ActorOf(p), Method: st.rawMethod})
	if err == nil {
		return true
	}
	gone(st)
	retry(st, retryUnavailable)
	return false
}

// outRequest is what the outgoing request is made of, built and checked before the proxy is asked.
type outRequest struct {
	url    *url.URL
	header http.Header
}

// requestBody notes how the reading of the caller's body went: the transport reads it on its own goroutine.
type requestBody struct {
	io.ReadCloser
	ended, tooLarge, failed atomic.Bool
}

func (b *requestBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	var large *http.MaxBytesError
	switch {
	case errors.Is(err, io.EOF):
		b.ended.Store(true)
	case errors.As(err, &large):
		b.tooLarge.Store(true)
	case err != nil:
		b.failed.Store(true)
	}
	return n, err
}

// forward runs steps 8 and 9.
func (h *Handler) forward(ctx context.Context, w http.ResponseWriter, r *http.Request, st *state, t target) {
	gone(st)
	if r.ContentLength > h.maxBody {
		problem(st, http.StatusRequestEntityTooLarge, CodeRequestTooLarge)
		return
	}
	u, err := join(st.resolved.Base, t)
	header := outgoing(r.Header, st.resolved.Scheme, st.resolved.Secret)
	st.injected = inject(header, st.resolved.Scheme, st.resolved.Secret)
	if err != nil || st.injected == "" {
		problem(st, http.StatusInternalServerError, CodeInternal)
		return
	}
	header.Set(HeaderHop, hopMark)

	st.forwardAt = h.now()
	outCx, stop := context.WithTimeoutCause(ctx, h.maxDuration, errMaxDuration)
	defer stop()
	outCx, cancel := context.WithCancelCause(outCx)
	defer cancel(nil)
	outCx, st.client = h.tracer.Start(outCx, st.method, trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attributeMethod(st.method)))
	if h.propagate {
		// Without the trace state, which is what the caller wrote.
		own := trace.SpanContextFromContext(outCx).WithTraceState(trace.TraceState{})
		propagation.TraceContext{}.Inject(trace.ContextWithSpanContext(outCx, own), propagation.HeaderCarrier(header))
	}
	st.outCx = outCx
	st.out = outRequest{url: u, header: header}
	outCx = httptrace.WithClientTrace(outCx, &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { st.connected.Store(true) },
	})

	// The caller's connection does not outlive the call: a caller that stops sending its body or reading the answer
	// would otherwise hold the slot for as long as it likes. An early answer does not stop the body.
	rc := http.NewResponseController(w)
	_ = rc.EnableFullDuplex()
	deadline := time.Now().Add(h.maxDuration + ioGrace)
	_ = rc.SetWriteDeadline(deadline)

	req := r.WithContext(context.WithValue(outCx, stateKey{}, st))
	req.Header, req.Trailer, req.GetBody = http.Header{}, nil, nil
	if r.ContentLength != 0 {
		_ = rc.SetReadDeadline(deadline)
		st.body = &requestBody{ReadCloser: http.MaxBytesReader(w, r.Body, h.maxBody)}
		req.Body = st.body
		// The library closes the body before it gives up a call, and the close waits for a read in progress: a
		// caller that stops sending is interrupted when the call ends. A body read whole is left alone, because the
		// server then reads the connection to notice that the caller left.
		interrupted := make(chan struct{})
		body := st.body
		release := context.AfterFunc(outCx, func() {
			defer close(interrupted)
			if !body.ended.Load() {
				_ = rc.SetReadDeadline(time.Now())
			}
		})
		defer func() {
			if !release() {
				<-interrupted // the deadline is not moved after the handler returned
			}
		}()
	}

	st.timer = time.AfterFunc(h.timeout, func() { cancel(errHeaderTimeout) })
	defer st.timer.Stop()
	h.proxy.ServeHTTP(st.sw, req)
	// The proxy aborts the handler by panic when the copy of the answer fails: a normal return after an answer
	// means the caller was sent the whole of it.
	st.delivered = true
}

// classTransport sends a call through the round tripper of its connection's class. A request without state takes
// the public one, the stricter of the two.
type classTransport struct{ public, private http.RoundTripper }

func (t *classTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if st := stateOf(r.Context()); st != nil && st.resolved.Private {
		return t.private.RoundTrip(r)
	}
	return t.public.RoundTrip(r)
}

// rewrite puts what forward built in place of what the proxy copied from the caller.
func rewrite(pr *httputil.ProxyRequest) {
	st := stateOf(pr.In.Context())
	pr.Out.URL, pr.Out.Host = st.out.url, st.resolved.Base.Host
	pr.Out.Header = st.out.header
}

// answerBody drops the trailers of the answer, which the library fills in while the body is read.
type answerBody struct {
	io.ReadCloser
	resp *http.Response
}

func (b answerBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.resp.Trailer = nil
	return n, err
}

func (b answerBody) Close() error {
	err := b.ReadCloser.Close()
	b.resp.Trailer = nil
	return err
}

// modifyResponse filters the answer of the external API. Any status passes, 3xx included, but 101.
func (h *Handler) modifyResponse(resp *http.Response) error {
	st := stateOf(resp.Request.Context())
	if !st.timer.Stop() {
		return errHeaderTimeout // the timer fired while the headers arrived: the call is being cancelled
	}
	if resp.StatusCode == http.StatusSwitchingProtocols {
		return errUpgrade
	}
	st.upstreamStatus, st.ttfb = resp.StatusCode, h.now().Sub(st.forwardAt)
	// The answer passes as it is and nothing is sent twice; the token is renewed at the next call.
	if resp.StatusCode == http.StatusUnauthorized && st.resolved.GrantID != "" {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(resp.Request.Context()), refuseTimeout)
		h.conns.Refused(ctx, st.tenant, st.id, st.resolved)
		cancel()
	}
	st.echoes = filterResponse(resp.Header, secretIn(st.resolved.Scheme, st.injected), st.injected)
	// The server would add these two: what the API did not send is not there.
	for _, name := range []string{"Content-Type", "Date"} {
		if _, ok := resp.Header[name]; !ok {
			st.sw.Header()[name] = nil
		}
	}
	resp.Trailer = nil
	resp.Body = answerBody{ReadCloser: resp.Body, resp: resp}
	return nil
}

// errorHandler runs when there is no answer of the external API to return. Nothing of err reaches the caller or a
// line: it can quote the destination.
func (h *Handler) errorHandler(_ http.ResponseWriter, r *http.Request, err error) {
	st := stateOf(r.Context())
	// The first to end the call is its cause: Pandokos's own timeouts are answered also when the server noticed the
	// interrupted read and cancelled the caller's context afterwards.
	cause := context.Cause(st.outCx)
	timedOut := errors.Is(err, errHeaderTimeout) || errors.Is(cause, errHeaderTimeout) || errors.Is(cause, errMaxDuration)
	if !timedOut {
		gone(st)
	}
	var b blocked
	switch {
	case st.body != nil && st.body.tooLarge.Load():
		problem(st, http.StatusRequestEntityTooLarge, CodeRequestTooLarge)
	case timedOut:
		st.upstreamErr = "timeout"
		problem(st, http.StatusGatewayTimeout, CodeUpstreamTimeout)
	case st.body != nil && st.body.failed.Load():
		st.clientError = true
		panic(http.ErrAbortHandler)
	case errors.As(err, &b):
		st.upstreamErr, st.egressReason = "egress", b.BlockedReason()
		attrs := []any{"request_id", st.id, "reason", b.BlockedReason()}
		if addr := b.BlockedAddr(); addr != "" {
			attrs = append(attrs, "address", addr)
		}
		h.log.Warn("egress blocked", attrs...)
		problem(st, http.StatusForbidden, CodeDestinationNotAllowed)
	case errors.Is(err, errUpgrade):
		st.upstreamErr = "protocol"
		problem(st, http.StatusBadGateway, CodeUpstreamUnreachable)
	default:
		st.upstreamErr = "connect"
		if st.connected.Load() {
			st.upstreamErr = "protocol"
		}
		problem(st, http.StatusBadGateway, CodeUpstreamUnreachable)
	}
	// The answer leaves now: what is left of the caller's body is waited for afterwards.
	_ = http.NewResponseController(st.sw).Flush()
}

// outcome is how a call ended, first match wins. A caller that goes away after the answer was written whole does
// not change it.
func (st *state) outcome(aborted, panicked bool) string {
	switch {
	case st.errCode != "":
		return outcomePandokos
	case st.clientError:
		return outcomeClient
	case st.delivered:
		return outcomeOK
	// The server's forced close cancels with a cause of its own; a caller that leaves does not.
	case st.callerCx.Err() != nil && !errors.Is(context.Cause(st.callerCx), context.Canceled):
		return outcomeShutdown
	case st.upstreamStatus != 0 && st.outCx != nil && errors.Is(context.Cause(st.outCx), errMaxDuration):
		return outcomeTimeout
	case st.callerCx.Err() != nil:
		return outcomeGone
	case aborted:
		return outcomeAborted
	case panicked:
		return outcomePandokos
	}
	return outcomeOK
}

// finish runs when the handler ends, also by panic: it answers 500 when nothing was answered, and reports.
func (h *Handler) finish(st *state, rec any) {
	err, _ := rec.(error)
	aborted := errors.Is(err, http.ErrAbortHandler)
	panicked := rec != nil && !aborted
	wrote := st.sw.code != 0
	if panicked {
		h.log.Error("panic recovered", "request_id", st.id, "panic_type", fmt.Sprintf("%T", rec), "stack", string(debug.Stack()))
		if !wrote {
			problem(st, http.StatusInternalServerError, CodeInternal)
		} else if st.errCode == "" {
			st.errCode = CodeInternal
		}
	}
	h.report(st, st.outcome(aborted, panicked))
	switch {
	case aborted:
		panic(rec)
	case panicked && wrote:
		panic(http.ErrAbortHandler)
	}
}
