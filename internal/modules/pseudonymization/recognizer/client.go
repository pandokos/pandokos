package recognizer

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/pandokos/pandokos/internal/requestid"
)

// Model names the model that gave an answer.
type Model struct{ Name, Digest string }

// Engine names the program that answers.
type Engine struct{ Name, Version string }

// Options configure a Client.
type Options struct {
	Transport       http.RoundTripper // from egress.Guard.Recognizer
	Address         *url.URL
	RequestTimeout  time.Duration // one request, connection included
	MaxRequestBytes int           // the JSON body; larger is refused before anything is sent
	Digest          string        // optional pin: "sha256:<64 hex>"
	Logger          *slog.Logger  // for "recognizer request failed"; nil: no line
	// Observe, when not nil, is told how each call of Ask ended and how long it took.
	Observe func(outcome string, d time.Duration)
}

// Client calls one recognizer. It is safe for concurrent use and keeps no text.
type Client struct {
	o Options

	mu     sync.Mutex
	digest string // of the last answer that was accepted
	held   *Catalogue
}

// New returns a Client.
func New(o Options) *Client {
	return &Client{o: o}
}

// Digest is that of the last answer that was accepted, of Info or of Ask; empty before one.
func (c *Client) Digest() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.digest
}

// AskOption changes one call of Ask.
type AskOption func(*askCall)

type askCall struct{ requestID string }

// WithRequestID sends id as the request ID of the call.
func WithRequestID(id string) AskOption { return func(c *askCall) { c.requestID = id } }

// timeMargin is what the recognizer is told to use less than what is left, so that its answer arrives in time.
const timeMargin = 200 * time.Millisecond

// maxTimeoutMS is the largest timeout_ms of the contract.
const maxTimeoutMS = 120000

// do sends one request and returns the body of a 200 answer of type JSON, within its size. It calls the
// transport itself, so no redirect is followed.
func (c *Client) do(ctx context.Context, method, path string, send []byte, requestID string) ([]byte, error) {
	u := *c.o.Address
	u.Path, u.RawPath = path, ""
	var reader io.Reader
	if send != nil {
		reader = bytes.NewReader(send)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), reader)
	if err != nil {
		return nil, &Error{Err: ErrUnavailable, Class: "request"}
	}
	if send != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if requestID != "" {
		req.Header.Set(requestid.Header, requestID)
	}
	resp, err := c.o.Transport.RoundTrip(req)
	if err != nil {
		return nil, networkError(ctx, err, 0)
	}
	defer func() { _ = resp.Body.Close() }()
	status := resp.StatusCode
	if status != http.StatusOK {
		return nil, statusError(status, resp.Body)
	}
	if mediaType, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
		return nil, &Error{Err: ErrInvalidResponse, Status: status}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswerBytes+1))
	if err != nil {
		return nil, networkError(ctx, err, status)
	}
	if len(data) > maxAnswerBytes {
		return nil, &Error{Err: ErrInvalidResponse, Status: status}
	}
	return data, nil
}

// maxErrorBytes bounds what is read of an error answer.
const maxErrorBytes = 4096

// statusError is the error of an answer that is not 200.
func statusError(status int, r io.Reader) *Error {
	e := &Error{Err: ErrInvalidResponse, Status: status} // the two sides disagree
	switch {
	case status == http.StatusBadRequest:
		e.refused = refusals[errorCode(io.LimitReader(r, maxErrorBytes))]
	case status == http.StatusRequestEntityTooLarge:
		e.Err = ErrTooLarge
	case status == http.StatusGatewayTimeout:
		e.Err = ErrTimeout
	case status == http.StatusServiceUnavailable && errorCode(io.LimitReader(r, maxErrorBytes)) == errorOverloaded:
		e.Err = ErrOverloaded
	case status >= 500:
		e.Err = ErrUnavailable
	}
	return e
}
