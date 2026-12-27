package openai

import (
	"encoding/json"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/sse"
)

const maxEventBytes = 1 << 20

type chunk struct {
	Choices []json.RawMessage `json:"choices"`
	Usage   json.RawMessage   `json:"usage"`
}

// StreamReader reads usage from a chat completions event stream, incrementally. With strip
// set it also removes the usage-only event; otherwise it is a pure tee.
type StreamReader struct {
	sse.Framing
	strip    bool
	out      []byte // reused output buffer (strip mode)
	usage    family.Usage
	hasUsage bool
	deltas   int64
	text     int64
}

// NewStreamReader returns a reader; strip says whether usage-only events are removed.
func NewStreamReader(strip bool) *StreamReader {
	return &StreamReader{Framing: sse.Framing{Max: maxEventBytes}, strip: strip}
}

// Filter takes the next bytes of the stream and returns the bytes to forward; the result is
// valid until the next call.
func (r *StreamReader) Filter(p []byte) []byte {
	if r.Failed() {
		return p
	}
	r.out = r.out[:0]
	overflow := r.Split(p, func(ev []byte) {
		usageOnly := r.inspect(ev)
		if r.strip && !usageOnly {
			r.out = append(r.out, ev...)
		}
	})
	if !r.strip {
		return p
	}
	return append(r.out, overflow...)
}

// Flush returns the bytes still held at the end of the stream. An event the stream ended in the
// middle of is still read for its usage, and forwarded, unless it is the usage-only event that
// Pandokos asked for: that one is removed in strip mode, terminated or not.
func (r *StreamReader) Flush() []byte {
	if r.Failed() {
		return nil
	}
	b := r.Take()
	usageOnly := len(b) > 0 && r.inspect(b)
	if !r.strip || usageOnly {
		return nil
	}
	return b
}

// inspect records the usage carried by an event and counts it among the content events, and
// reports whether the event is a usage-only event.
func (r *StreamReader) inspect(ev []byte) bool {
	data := sse.Data(ev)
	if len(data) == 0 || data[0] != '{' {
		return false
	}
	var c chunk
	if err := json.Unmarshal(data, &c); err != nil {
		return false
	}
	if len(c.Choices) > 0 {
		r.deltas++
	}
	for _, raw := range c.Choices {
		r.text += textOf(raw)
	}
	if isAbsent(c.Usage) {
		return false
	}
	u, err := normalizeUsage(OperationChatCompletions, c.Usage) // error on a negative count
	if err != nil {
		return false
	}
	r.usage, r.hasUsage = u, true
	return c.Choices != nil && len(c.Choices) == 0
}

// Usage returns the usage read so far; the parts are PartsAll, or 0 when none was seen.
func (r *StreamReader) Usage() (family.Usage, family.Parts) { return r.usage, partsOf(r.hasUsage) }

// Failed reports that the reader gave up because an event exceeded the size bound.
func (r *StreamReader) Failed() bool { return r.Framing.Failed() }

// Deltas counts the chunks with a non-empty choices array seen so far.
func (r *StreamReader) Deltas() int64 { return r.deltas }

// Text counts the bytes of the text of the choices seen so far.
func (r *StreamReader) Text() int64 { return r.text }

// argumentsPart holds what a model writes to call a tool.
type argumentsPart struct {
	Arguments string `json:"arguments"`
	Input     string `json:"input"`
}

// textOf measures what the model wrote in one choice of a chunk: the content, a refusal, the reasoning that compatible
// servers send and the arguments of tools. A member of another shape counts nothing.
func textOf(choice json.RawMessage) int64 {
	var c struct {
		Delta struct {
			Content          string        `json:"content"`
			Refusal          string        `json:"refusal"`
			Reasoning        string        `json:"reasoning"`
			ReasoningContent string        `json:"reasoning_content"`
			FunctionCall     argumentsPart `json:"function_call"`
			ToolCalls        []struct {
				Function argumentsPart `json:"function"`
				Custom   argumentsPart `json:"custom"`
			} `json:"tool_calls"`
		} `json:"delta"`
	}
	_ = json.Unmarshal(choice, &c) // what has the expected shape is read
	d := &c.Delta
	// A server that sends the reasoning under both names sends the same text twice.
	n := len(d.Content) + len(d.Refusal) + max(len(d.Reasoning), len(d.ReasoningContent)) + len(d.FunctionCall.Arguments)
	for _, t := range d.ToolCalls {
		n += len(t.Function.Arguments) + len(t.Custom.Input)
	}
	return int64(n)
}
