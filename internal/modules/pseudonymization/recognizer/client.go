package recognizer

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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

// Result holds the spans of one text.
type Result struct{ Spans []Span }

// Model names the model that gave an answer.
type Model struct{ Name, Digest string }

// Answer is what Analyze returns.
type Answer struct {
	Model   Model
	Results []Result
}

// Engine names the program that answers.
type Engine struct{ Name, Version string }

// Parameters are those the recognizer works with.
type Parameters struct {
	PartChars, PartOverlap int
	Floor                  float64
}

// Limits are those the recognizer announces.
type Limits struct{ MaxBodyBytes, MaxTexts, MaxTextChars, MaxTotalChars int }

// Info is the description a recognizer gives of itself.
type Info struct {
	Contract   string
	Engine     Engine
	Model      Model
	Languages  []string
	Kinds      []Kind
	Parameters Parameters
	Limits     Limits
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

// Client calls one recognizer.
type Client struct{}

// New returns a Client.
func New(Options) *Client { return &Client{} }

// Info asks the recognizer for its description. Not implemented.
func (c *Client) Info(context.Context) (Info, error) { return Info{}, errNotImplemented }

// AnalyzeOption changes one call of Analyze.
type AnalyzeOption func(*analyzeCall)

type analyzeCall struct{ requestID string }

// WithRequestID sends id as the request ID of the call.
func WithRequestID(id string) AnalyzeOption { return func(c *analyzeCall) { c.requestID = id } }

// Analyze returns one Result for each text. Not implemented.
func (c *Client) Analyze(context.Context, []string, ...AnalyzeOption) (Answer, error) {
	return Answer{}, errNotImplemented
}

// The errors of a call, compared with errors.Is.
var (
	ErrTooLarge        = errors.New("recognizer: the request is too large")
	ErrTimeout         = errors.New("recognizer: timeout")
	ErrUnavailable     = errors.New("recognizer: unavailable")
	ErrOverloaded      = errors.New("recognizer: overloaded")
	ErrBlocked         = errors.New("recognizer: the address is refused")
	ErrInvalidResponse = errors.New("recognizer: invalid answer")
	ErrContract        = errors.New("recognizer: another major version of the contract")
	ErrModel           = errors.New("recognizer: not the pinned model")
)

// Error is a failed call: one of the errors above, with the HTTP status (0 without an answer) and, for a failure
// of the network, its class. It holds nothing of a request or of an answer body.
type Error struct {
	Err    error
	Status int
	Class  string
}

func (e *Error) Error() string { return e.Err.Error() }

// Unwrap returns the error of the list above.
func (e *Error) Unwrap() error { return e.Err }

// Outcome is the word for the result of a call, as metrics and logs write it. Not implemented.
func Outcome(error) string { return "" }
