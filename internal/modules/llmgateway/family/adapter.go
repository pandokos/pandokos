package family

import (
	"errors"
	"net/http"
)

// Operation is one metered endpoint of a family.
type Operation struct {
	Name   string // "chat.completions"
	Method string // "POST"
	Path   string // native path appended to the endpoint base URL: "/v1/chat/completions"
	// GenAI is the value of gen_ai.operation.name on the provider span: a well-known value of the
	// OpenTelemetry GenAI conventions when one applies ("chat", "embeddings"), else the name.
	GenAI string
	// NoUsage marks an operation that consumes no tokens (token counting): its records carry no
	// usage, no estimate and no cost.
	NoUsage bool
}

// Parts says which totals of a Usage the provider reported.
type Parts uint8

// The parts of a Usage a provider can report.
const (
	PartInput  Parts = 1 << iota // InputTokens, CacheReadTokens, CacheWriteTokens
	PartOutput                   // OutputTokens, ReasoningTokens
	PartsAll   = PartInput | PartOutput
)

// Preparation is what Request.Prepare needs from the catalogue.
type Preparation struct {
	UpstreamModel string // replaces the model when not empty and different from Model()
	StreamUsage   bool   // the provider accepts the stream usage option (openai family only)
}

// OutputBound is what a request says about the output it may produce.
type OutputBound struct {
	None    bool  // the operation produces no output tokens
	Tokens  int64 // the caller's limit per choice; 0 when the caller set none
	Choices int64 // the number of choices asked for; at least 1
}

// Request is what a family read from a request body.
type Request interface {
	Model() string // as the caller wrote it, JSON-decoded
	Stream() bool
	// OutputBound returns what the request says about the output it may produce.
	OutputBound() OutputBound
	// Prepare returns the body to forward: the caller's bytes, with the usage option added
	// when the family needs it and p.StreamUsage allows it (strip reports that) and the model
	// replaced by p.UpstreamModel when that is not empty and differs from Model().
	Prepare(p Preparation) (body []byte, strip bool)
	// Texts returns every string of the body that is not structure. An error wraps ErrNotProtectable.
	Texts() (RequestTexts, error)
	// WithTexts returns the body with each text of Texts replaced by the element of protected of the same place,
	// every other byte kept.
	WithTexts(protected []string) ([]byte, error)
}

// StreamReader reads usage from a response stream and says what to forward.
type StreamReader interface {
	Filter(p []byte) []byte
	Flush() []byte
	// Usage returns the usage read so far and which parts of it the provider reported.
	Usage() (Usage, Parts)
	Failed() bool
	// Deltas counts the content events seen so far, and Text the bytes of the text that they carry: the evidence of
	// an estimate.
	Deltas() int64
	Text() int64
}

// Adapter is everything the gateway needs to know about one wire protocol (ADR 0009).
type Adapter interface {
	Name() string
	Operations() []Operation
	Match(method, path string) (Operation, bool)
	InboundCredential(h http.Header) (string, bool)
	AttachCredential(h http.Header, secret string)
	RequestHeaders() []string
	AllowResponseHeader(canonicalName string) bool
	// ParseRequest reads a request body. h is the header of the request: a family reads in it what the caller
	// switched on that changes where the body may name a model. An error wraps ErrInvalidRequest.
	ParseRequest(op Operation, body []byte, h http.Header) (Request, error)
	ReadUsage(op Operation, body []byte) (Usage, bool, error)
	NewStreamReader(op Operation, strip bool) StreamReader
	// RestoreBody returns a whole answer with its texts restored, every other byte as it came. It fails on a
	// body that is not JSON.
	RestoreBody(op Operation, body []byte, newText func(kind TextKind, echo bool) TextRestorer) ([]byte, error)
	// NewStreamRestorer returns the restorer of a stream, which gives usage the provider's bytes.
	NewStreamRestorer(op Operation, newText func(kind TextKind, echo bool) TextRestorer, usage StreamReader) StreamRestorer
	// StreamError is the event that ends a stream that cannot go on. sequence is its number, where events are
	// numbered.
	StreamError(op Operation, code ErrorCode, sequence int) []byte
	// EstimateUsage estimates the usage of a request whose provider reported none.
	EstimateUsage(op Operation, e Evidence) Usage
	WriteError(w http.ResponseWriter, code ErrorCode)
	// WriteErrorMessage is WriteError with another fixed message of Pandokos for the code.
	WriteErrorMessage(w http.ResponseWriter, code ErrorCode, message string)
	// WriteRefusal is WriteError for a refusal that is about one member of the request, which the message names.
	WriteRefusal(w http.ResponseWriter, code ErrorCode, member string)
	// Recognizes reports whether a request that reached no provider looks like a call of this
	// family. It reads the method, the native path and the header only.
	Recognizes(method, nativePath string, h http.Header) bool
	// UpstreamRequestID returns the provider's request ID header value, unchecked; "" if none.
	UpstreamRequestID(h http.Header) string
}

// ErrInvalidRequest is wrapped by every refusal of ParseRequest.
var ErrInvalidRequest = errors.New("family: invalid request")

// invalid is a refusal of ParseRequest with the reason that names the row of the contract.
type invalid struct{ reason, member string }

func (e invalid) Error() string { return "family: invalid request" }

// Unwrap makes errors.Is(err, ErrInvalidRequest) true.
func (e invalid) Unwrap() error { return ErrInvalidRequest }

// Invalid returns a refusal of ParseRequest with a reason such as "model_missing".
func Invalid(reason string) error { return invalid{reason: reason} }

// InvalidMember returns the member a refusal of ParseRequest is about, named as the family writes it and never
// by the caller; "" when err is about no member.
func InvalidMember(err error) string {
	var e invalid
	if errors.As(err, &e) {
		return e.member
	}
	return ""
}

// OtherModel returns the refusal of a request that names another model than "model" in member, which is a
// constant of the family and never bytes of the body. The model of a call is the one that is checked, limited
// and priced.
func OtherModel(member string) error { return invalid{reason: "other_model", member: member} }

// InvalidReason returns the reason of a refusal of ParseRequest ("" when err is not one).
func InvalidReason(err error) string {
	var e invalid
	if errors.As(err, &e) {
		return e.reason
	}
	return ""
}
