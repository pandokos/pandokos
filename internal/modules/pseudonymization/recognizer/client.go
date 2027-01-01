package recognizer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/pandokos/pandokos/internal/requestid"
)

// Kind is the kind of a span.
type Kind string

// The kinds of the contract.
const (
	Person  Kind = "person"
	Address Kind = "address"
	Other   Kind = "other"
)

// Span is a part of a text, as byte offsets, with its kind and score.
type Span struct {
	Start, End int
	Kind       Kind
	Score      float64
}

// SpanResult holds the spans of one text.
type SpanResult struct{ Spans []Span }

// Model names the model that gave an answer.
type Model struct{ Name, Digest string }

// SpanAnswer is what Analyze returns.
type SpanAnswer struct {
	Model   Model
	Results []SpanResult
}

// Engine names the program that answers.
type Engine struct{ Name, Version string }

// Parameters are those the recognizer works with.
type Parameters struct {
	PartChars, PartOverlap int
	PartTokens             int // the most tokens of one run of the model
	Floor                  float64
}

// SpanLimits are those the recognizer announces.
type SpanLimits struct{ MaxBodyBytes, MaxTexts, MaxTextChars, MaxTotalChars int }

// SpanInfo is the description a recognizer gives of itself.
type SpanInfo struct {
	Contract   string
	Engine     Engine
	Model      Model
	Languages  []string
	Kinds      []Kind
	Parameters Parameters
	Limits     SpanLimits
}

// Options configure a Client.
type Options struct {
	Transport       http.RoundTripper // from egress.Guard.Recognizer
	Address         *url.URL
	RequestTimeout  time.Duration // one request, connection included
	MaxRequestBytes int           // the JSON body; larger is refused before anything is sent
	ModelDigest     string        // optional pin: "sha256:<64 hex>"
	Logger          *slog.Logger  // for "recognizer request failed" and "recognizer model changed"; nil: no line
	// Observe, when not nil, is told how each call of Analyze ended and how long it took.
	Observe func(outcome string, d time.Duration)
}

// Client calls one recognizer. It is safe for concurrent use and keeps no text.
type Client struct {
	o Options

	mu     sync.Mutex
	digest string // of the model, or of the recognizer in version 2, of the last answer that was accepted
	held   *Catalogue
}

// New returns a Client.
func New(o Options) *Client { return &Client{o: o} }

// Digest is that of the model of the last answer that was accepted, of Info or of Analyze; empty before one.
func (c *Client) Digest() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.digest
}

// AskOption changes one call of Ask or of Analyze.
type AskOption func(*askCall)

type askCall struct{ requestID string }

// WithRequestID sends id as the request ID of the call.
func WithRequestID(id string) AskOption { return func(c *askCall) { c.requestID = id } }

// SpanInfo asks GET /v1/info and checks the contract and, if pinned, the model.
func (c *Client) SpanInfo(ctx context.Context) (SpanInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, c.o.RequestTimeout)
	defer cancel()
	data, err := c.do(ctx, http.MethodGet, pathInfo, nil, "")
	if err != nil {
		return SpanInfo{}, err
	}
	info, err := decodeInfo(data)
	if err != nil {
		return SpanInfo{}, &Error{Err: err, Status: http.StatusOK}
	}
	if err := c.accept(ctx, info.Model); err != nil {
		return SpanInfo{}, err
	}
	return info, nil
}

// Analyze returns one Result for each text, in order. Positions are byte offsets in the text, on rune boundaries.
// It sends one request at most: nothing is retried or split.
func (c *Client) Analyze(ctx context.Context, texts []string, options ...AskOption) (SpanAnswer, error) {
	var call askCall
	for _, o := range options {
		o(&call)
	}
	start := time.Now()
	answer, err := c.analyze(ctx, texts, call)
	outcome := Outcome(err)
	if c.o.Observe != nil {
		c.o.Observe(outcome, time.Since(start))
	}
	if err != nil {
		if c.o.Logger != nil {
			var status int
			var e *Error
			if errors.As(err, &e) {
				status = e.Status
			}
			c.o.Logger.WarnContext(ctx, "recognizer request failed", "request_id", call.requestID, "outcome", outcome, "status", status)
		}
		return SpanAnswer{}, err
	}
	return answer, nil
}

// timeMargin is what the recognizer is told to use less than what is left, so that its answer arrives in time.
const timeMargin = 200 * time.Millisecond

// maxTimeoutMS is the largest timeout_ms of the contract.
const maxTimeoutMS = 120000

func (c *Client) analyze(ctx context.Context, texts []string, call askCall) (SpanAnswer, error) {
	ctx, cancel := context.WithTimeout(ctx, c.o.RequestTimeout)
	defer cancel()
	deadline, _ := ctx.Deadline()
	if texts == nil {
		texts = []string{}
	}
	left := min(max((time.Until(deadline)-timeMargin).Milliseconds(), 1), maxTimeoutMS)
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(analyzeRequest{Texts: texts, TimeoutMS: left}); err != nil {
		return SpanAnswer{}, &Error{Err: ErrInvalidResponse, Class: "request"} // strings and a number: it cannot happen
	}
	encoded := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	if len(encoded) > c.o.MaxRequestBytes {
		return SpanAnswer{}, &Error{Err: ErrTooLarge}
	}
	data, err := c.do(ctx, http.MethodPost, pathAnalyze, encoded, call.requestID)
	if err != nil {
		return SpanAnswer{}, err
	}
	answer, err := decodeAnswer(data, texts)
	if err != nil {
		return SpanAnswer{}, &Error{Err: err, Status: http.StatusOK}
	}
	if err := c.accept(ctx, answer.Model); err != nil {
		return SpanAnswer{}, err
	}
	return answer, nil
}

// accept refuses a model that is not the pinned one, and reports once each change of the model.
func (c *Client) accept(ctx context.Context, m Model) error {
	if c.o.ModelDigest != "" && !strings.EqualFold(m.Digest, c.o.ModelDigest) {
		return &Error{Err: ErrModel, Status: http.StatusOK}
	}
	c.mu.Lock()
	changed := c.digest != "" && c.digest != m.Digest
	c.digest = m.Digest
	c.mu.Unlock()
	if changed && c.o.Logger != nil {
		c.o.Logger.WarnContext(ctx, "recognizer model changed", "model", m.Name, "model_digest", m.Digest)
	}
	return nil
}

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
