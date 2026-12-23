package oauth

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
)

// The grants of a token request, and what a request that revokes a token is counted as.
const (
	GrantClientCredentials = "client_credentials" //nolint:gosec // the name of a grant, not a credential
	GrantAuthorizationCode = "authorization_code"
	GrantRefreshToken      = "refresh_token" //nolint:gosec // the name of a grant, not a credential
	GrantRevocation        = "revocation"
)

// ClassInvalidGrant is the class of a refresh or an exchange whose grant the provider no longer accepts.
const ClassInvalidGrant = "invalid_grant"

// The classes of a failed token request.
const (
	ClassInvalidClient = "invalid_client"
	ClassRefused       = "refused"
	ClassStatus        = "status"
	ClassUnreachable   = "unreachable"
	ClassAnswer        = "answer"
	ClassEgress        = "egress"
)

// outcomeOK is what is observed of a request that gave a token.
const outcomeOK = "ok"

// Classes are the seven classes.
var Classes = []string{ClassInvalidClient, ClassRefused, ClassStatus, ClassUnreachable, ClassAnswer, ClassEgress, ClassInvalidGrant}

// MaxAnswer is the most that is read of an answer of a token endpoint.
const MaxAnswer = 64 << 10

// The bounds of what an answer says beside its token.
const (
	maxScope    = 16384
	maxLifetime = 365 * 24 * 60 * 60 // seconds
)

// Endpoint is a token endpoint with the client that asks it.
type Endpoint struct {
	TokenURL, ClientID, ClientAuth string
	Secret                         secret.Secret
	Private                        bool
	// Revoked takes the report of a revocation that succeeded, which returns no Tokens to hold it.
	Revoked func(Report)
}

// Report tells the observer what became of a request, once its result was stored or recorded: the ID of the call
// that asked for it, and whether the database took it. Of a refresh, rotated says that the refresh token was
// replaced.
type Report func(requestID string, settled bool, rotated ...bool)

// Observer is told of each request when it ends: the grant, "ok" or the class, the status (0 without an answer)
// and the duration. ctx is the request's. What it returns, when not nil, is the Report of the request.
type Observer func(ctx context.Context, grant, outcome string, status int, d time.Duration) Report

// Tokens is what an answer gives.
type Tokens struct {
	Access   secret.Secret
	Refresh  secret.Secret // empty when the answer has none
	Lifetime time.Duration // 0: unknown
	Scope    string
	HasScope bool
	Report   Report // nil when nothing is to be told
}

// Error is a failed token request.
type Error struct {
	Class  string
	Status int
	Report Report // nil when nothing is to be told

	cause error
	// invalidGrant says that the answer's code was invalid_grant, which means something only for a grant that a
	// person gave.
	invalidGrant bool
}

// Error names the class and nothing of the request or of the answer.
func (e *Error) Error() string { return "token request: " + e.Class }

// Unwrap returns what the transport said, which tells the reason of a refusal of the egress guard. Its text may
// quote the address: it is for errors.As, not for a line.
func (e *Error) Unwrap() error { return e.cause }

// Client sends token requests.
type Client struct {
	Public, Private http.RoundTripper
	Timeout         time.Duration
	Observe         Observer
}

// NewClient returns a client over the transports of the two classes of connection. observe may be nil.
func NewClient(public, private http.RoundTripper, timeout time.Duration, observe Observer) *Client {
	return &Client{Public: public, Private: private, Timeout: timeout, Observe: observe}
}

// ClientCredentials asks for a token with the client's own credentials. An error is an *Error.
func (c *Client) ClientCredentials(ctx context.Context, e Endpoint, scopes []string) (Tokens, error) {
	form := url.Values{"grant_type": {GrantClientCredentials}}
	if len(scopes) > 0 {
		form.Set("scope", strings.Join(scopes, " "))
	}
	return c.do(ctx, GrantClientCredentials, e, form, parseAnswer)
}

// do sends one request with the client's credentials, in the header or in the form and never in both, reads the
// answer with read, and tells the observer and the trace.
func (c *Client) do(ctx context.Context, grant string, e Endpoint, form url.Values,
	read func(status int, body []byte) (Tokens, error),
) (Tokens, error) {
	start := time.Now()
	ctx, span := trace.SpanFromContext(ctx).TracerProvider().Tracer("github.com/pandokos/pandokos").Start(ctx, http.MethodPost,
		trace.WithSpanKind(trace.SpanKindClient), trace.WithAttributes(attribute.String("http.request.method", http.MethodPost)))
	defer span.End()

	basic := ""
	if e.ClientAuth == "post" {
		form.Set("client_id", e.ClientID)
		form.Set("client_secret", e.Secret.Reveal())
	} else {
		pair := url.QueryEscape(e.ClientID) + ":" + url.QueryEscape(e.Secret.Reveal())
		basic = "Basic " + base64.StdEncoding.EncodeToString([]byte(pair))
	}
	var got Tokens
	body, status, err := c.send(ctx, e, basic, form)
	if err == nil {
		got, err = read(status, body)
	}

	outcome := outcomeOK
	var failed *Error
	if errors.As(err, &failed) {
		if failed.invalidGrant && (grant == GrantRefreshToken || grant == GrantAuthorizationCode) &&
			(failed.Status == http.StatusBadRequest || failed.Status == http.StatusUnauthorized) {
			failed.Class = ClassInvalidGrant
		}
		outcome = failed.Class
	}
	if c.Observe != nil {
		report := c.Observe(ctx, grant, outcome, status, time.Since(start))
		if failed != nil {
			failed.Report = report
		} else {
			got.Report = report
		}
	}
	return got, err
}

// send makes the exchange within the timeout and returns the body, of which one byte more than MaxAnswer is read at
// most. The transport is used directly: no redirect is followed and no cookie is kept. e.TokenURL is the address
// of the request.
func (c *Client) send(ctx context.Context, e Endpoint, basic string, form url.Values) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, 0, &Error{Class: ClassUnreachable} // the cause holds the address
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Accept-Encoding", "identity")
	if basic != "" {
		req.Header.Set("Authorization", basic)
	}
	transport := c.Public
	if e.Private {
		transport = c.Private
	}
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return nil, 0, transportError(err, 0)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxAnswer+1))
	if err != nil {
		return nil, resp.StatusCode, transportError(err, resp.StatusCode)
	}
	return body, resp.StatusCode, nil
}

// transportError classes a failure of the exchange: a refusal of the egress guard, or anything else.
func transportError(err error, status int) *Error {
	class := ClassUnreachable
	var refused interface{ BlockedReason() string }
	if errors.As(err, &refused) {
		class = ClassEgress
	}
	return &Error{Class: class, Status: status, cause: err}
}

// parseAnswer reads the answer of a token endpoint. Of an error only its code is compared with the known words;
// nothing of the body is kept in an error.
func parseAnswer(status int, body []byte) (Tokens, error) {
	fail := func(class string) (Tokens, error) { return Tokens{}, &Error{Class: class, Status: status} }
	if status != http.StatusOK {
		var said struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(body, &said) // an answer that is not JSON has no code
		switch {
		case status == http.StatusTooManyRequests || status < 400 || status >= 500:
			return fail(ClassStatus)
		}
		failed := &Error{Class: ClassRefused, Status: status, invalidGrant: said.Error == ClassInvalidGrant}
		if status == http.StatusUnauthorized || refusesClient(said.Error) {
			failed.Class = ClassInvalidClient
		}
		return Tokens{}, failed
	}
	var answer struct {
		AccessToken string          `json:"access_token"`
		Refresh     json.RawMessage `json:"refresh_token"`
		TokenType   string          `json:"token_type"`
		Scope       *string         `json:"scope"`
		Error       string          `json:"error"`
		ExpiresIn   json.RawMessage `json:"expires_in"`
	}
	if len(body) > MaxAnswer {
		return fail(ClassAnswer)
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	if err := dec.Decode(&answer); err != nil {
		return fail(ClassAnswer)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return fail(ClassAnswer)
	}
	// A refresh token that is not a string is none.
	refresh := ""
	_ = json.Unmarshal(answer.Refresh, &refresh)
	switch {
	case answer.AccessToken == "" && refusesClient(answer.Error):
		return fail(ClassInvalidClient)
	case answer.AccessToken == "" && answer.Error != "":
		return fail(ClassRefused)
	case answer.TokenType != "" && !strings.EqualFold(answer.TokenType, "bearer"):
		return fail(ClassAnswer)
	case connection.CheckToken([]byte(answer.AccessToken)) != nil:
		return fail(ClassAnswer)
	case refresh != "" && connection.CheckToken([]byte(refresh)) != nil:
		return fail(ClassAnswer)
	}
	got := Tokens{Access: secret.New(answer.AccessToken), Lifetime: lifetime(answer.ExpiresIn)}
	if refresh != "" {
		got.Refresh = secret.New(refresh)
	}
	if s := answer.Scope; s != nil && len(*s) <= maxScope && !strings.ContainsFunc(*s, func(r rune) bool { return r < 0x20 || r > 0x7e }) {
		got.Scope, got.HasScope = *s, true
	}
	return got, nil
}

// refusesClient reports whether a code of an error says that the client itself is not accepted.
func refusesClient(code string) bool {
	return code == "invalid_client" || code == "unauthorized_client"
}

// lifetime reads expires_in, a number or a string of digits of at most a year; anything else is unknown, 0.
func lifetime(raw json.RawMessage) time.Duration {
	text := string(raw)
	if inner, quoted := strings.CutPrefix(text, `"`); quoted {
		text = strings.TrimSuffix(inner, `"`)
	}
	if len(text) > 9 {
		return 0
	}
	n, err := strconv.ParseUint(text, 10, 32)
	if err != nil || n > maxLifetime {
		return 0
	}
	return time.Duration(n) * time.Second
}
