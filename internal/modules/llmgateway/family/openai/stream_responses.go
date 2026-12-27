package openai

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/sse"
)

// maxResponsesEventBytes is the size bound of a buffered JSON answer: the terminal event repeats
// the whole response.
const maxResponsesEventBytes = 4 << 20

// NewStreamReaderFor returns the stream reader of an operation of the family; strip says
// whether usage-only events are removed (chat completions only).
func NewStreamReaderFor(operation string, strip bool) family.StreamReader {
	if operation == OperationResponses {
		return &ResponsesStreamReader{Framing: sse.Framing{Max: maxResponsesEventBytes}}
	}
	return NewStreamReader(strip)
}

// ResponsesStreamReader reads usage from a responses event stream. It never strips: it forwards
// what it is given.
type ResponsesStreamReader struct {
	sse.Framing
	usage    family.Usage
	hasUsage bool
	deltas   int64
	text     int64
}

type responsesEvent struct {
	Type     string          `json:"type"`
	Delta    json.RawMessage `json:"delta"`
	Response *struct {
		Usage json.RawMessage `json:"usage"`
	} `json:"response"`
}

// Filter reads the stream and returns p.
func (r *ResponsesStreamReader) Filter(p []byte) []byte {
	if r.Failed() {
		return p
	}
	r.Split(p, r.inspect)
	return p
}

// Flush reads an event the stream ended in the middle of and returns nil.
func (r *ResponsesStreamReader) Flush() []byte {
	if r.Failed() {
		return nil
	}
	if b := r.Take(); len(b) > 0 {
		r.inspect(b)
	}
	return nil
}

var (
	usageMark = []byte(`"usage"`)
	deltaMark = []byte(`.delta"`)
)

func (r *ResponsesStreamReader) inspect(ev []byte) {
	data := sse.Data(ev)
	if len(data) == 0 || data[0] != '{' || (!bytes.Contains(data, usageMark) && !bytes.Contains(data, deltaMark)) {
		return
	}
	var e responsesEvent
	if json.Unmarshal(data, &e) != nil {
		return
	}
	if strings.HasSuffix(e.Type, ".delta") {
		r.deltas++
		var text string
		if !strings.HasSuffix(e.Type, "audio.delta") && json.Unmarshal(e.Delta, &text) == nil {
			r.text += int64(len(text))
		}
	}
	switch e.Type {
	case "response.completed", "response.incomplete", "response.failed":
	default:
		return
	}
	if e.Response == nil || isAbsent(e.Response.Usage) {
		return
	}
	if u, err := normalizeUsage(OperationResponses, e.Response.Usage); err == nil {
		r.usage, r.hasUsage = u, true
	}
}

// Usage returns the usage read so far; ok is false when none was seen.
func (r *ResponsesStreamReader) Usage() (family.Usage, family.Parts) {
	return r.usage, partsOf(r.hasUsage)
}

// Failed reports that the reader gave up because an event exceeded the size bound.
func (r *ResponsesStreamReader) Failed() bool { return r.Framing.Failed() }

// Deltas counts the events whose type ends in .delta.
func (r *ResponsesStreamReader) Deltas() int64 { return r.deltas }

// Text counts the bytes of the text of those events; audio is not text.
func (r *ResponsesStreamReader) Text() int64 { return r.text }
