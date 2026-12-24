package openai

import (
	"bytes"
	"slices"
	"strconv"
	"strings"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/sse"
)

func (adapter) RestoreBody(op family.Operation, body []byte,
	newText func(family.TextKind, bool) family.TextRestorer) ([]byte, error) {
	if op.Name == OperationEmbeddings { // no text in the answer
		return body, nil
	}
	return family.RestoreAnswer(body, newText, op.Name == OperationResponses)
}

func (adapter) NewStreamRestorer(op family.Operation, newText func(family.TextKind, bool) family.TextRestorer,
	usage family.StreamReader) family.StreamRestorer {
	if op.Name == OperationResponses {
		return family.NewAnswerStream(responsesStream{}, newFraming(), newText, usage)
	}
	return family.NewAnswerStream(&chatStream{}, newFraming(), newText, usage)
}

func (adapter) StreamError(op family.Operation, code family.ErrorCode, sequence int) []byte {
	message := family.EncodeString(code.Message())
	if op.Name == OperationResponses {
		return []byte("event: error\ndata: {\"type\":\"error\",\"code\":" + family.EncodeString(string(code)) +
			",\"message\":" + message + ",\"sequence_number\":" + strconv.Itoa(sequence) + "}\n\n")
	}
	return []byte("data: {\"error\":{\"message\":" + message + ",\"type\":\"server_error\",\"code\":" +
		family.EncodeString(string(code)) + "}}\n\n")
}

// restoreFraming is the framing of a restored stream.
type restoreFraming struct{ sse.Framing }

func newFraming() family.EventFraming {
	return &restoreFraming{sse.Framing{Max: family.MaxRestoredEventBytes}}
}

func (f *restoreFraming) Data(ev []byte) []byte { return sse.Data(ev) }

func (f *restoreFraming) Copy() family.EventFraming { return &restoreFraming{f.CopyFraming()} }

// CloneReader returns a reader in the same state.
func (r *StreamReader) CloneReader() family.StreamReader {
	c := *r
	c.Framing, c.out = r.CopyFraming(), nil
	return &c
}

// CloneReader returns a reader in the same state.
func (r *ResponsesStreamReader) CloneReader() family.StreamReader {
	c := *r
	c.Framing = r.CopyFraming()
	return &c
}

// chatStream restores a chat completions stream: its texts are by choice, and by tool call within a choice.
type chatStream struct {
	last []byte // the data of the last chunk, which an added chunk takes its envelope from
}

// chatPlace is where a piece sits in a choice: the members of an added delta around it.
type chatPlace struct {
	choice       int
	before, past string
}

func (c *chatStream) Clone() family.AnswerProtocol { return &chatStream{last: slices.Clone(c.last)} }

// chunk writes a chunk of the gateway: the envelope of the provider's chunks around choices.
func (c *chatStream) chunk(s *family.AnswerStream, choices, member string) {
	out := []byte("{")
	if root, ok := family.ReadJSON(c.last); ok {
		for _, name := range [...]string{"id", "object", "created", "model"} {
			if v, ok := root.Get(name); ok {
				out = append(append(append(append(out, '"'), name...), `":`...), c.last[v.Start:v.End]...)
				out = append(out, ',')
			}
		}
	}
	out = append(append(out, `"choices":`...), choices...)
	if member != "" {
		out = append(append(out, ','), member...)
	}
	s.Add("", append(out, '}'))
}

// finish ends the texts that start with prefix, each in a chunk of its own.
func (c *chatStream) finish(s *family.AnswerStream, prefix string) {
	for _, key := range s.Open(prefix) {
		tail, form := s.Close(key)
		if tail == "" {
			continue
		}
		at := form.(chatPlace)
		c.chunk(s, `[{"index":`+strconv.Itoa(at.choice)+`,"delta":`+at.before+family.EncodeString(tail)+at.past+
			`,"finish_reason":null}]`, "")
	}
}

func (c *chatStream) End(s *family.AnswerStream) { c.finish(s, "") }

// chatPiece is one piece of a chunk and what is written in its place.
type chatPiece struct {
	key        string
	value      family.JSONValue
	came, text string
}

func (c *chatStream) Event(s *family.AnswerStream, e family.StreamEvent) {
	if string(e.Data) == "[DONE]" {
		c.End(s)
		if member := s.Member(); member != "" {
			c.chunk(s, "[]", member)
		}
		s.Keep(e)
		return
	}
	choices, ok := e.Root.Get("choices")
	if !ok || choices.Kind != '[' {
		if _, failed := e.Root.Get("error"); failed {
			c.End(s)
		}
		s.Keep(e)
		return
	}
	c.last = append(c.last[:0], e.Data...)
	var pieces []chatPiece
	feed := func(key string, v family.JSONValue, kind family.TextKind, at chatPlace) {
		if came, ok := v.Str(e.Data); ok && came != "" {
			pieces = append(pieces, chatPiece{key, v, came, s.Piece(key, kind, came, at)})
		}
	}
	for n, choice := range choices.Items {
		index := choice.Index(e.Data, "index", n)
		prefix := strconv.Itoa(index) + "/"
		delta, _ := choice.Get("delta")
		for _, field := range [...]string{"content", "refusal"} {
			if v, ok := delta.Get(field); ok {
				feed(prefix+field, v, family.Prose, chatPlace{index, `{"` + field + `":`, `}`})
			}
		}
		if call, ok := delta.Get("function_call"); ok {
			if v, ok := call.Get("arguments"); ok {
				feed(prefix+"function", v, family.Document, chatPlace{index, `{"function_call":{"arguments":`, `}}`})
			}
		}
		calls, _ := delta.Get("tool_calls")
		for k, call := range calls.Items {
			number := strconv.Itoa(call.Index(e.Data, "index", k))
			at := `{"tool_calls":[{"index":` + number + `,`
			if function, ok := call.Get("function"); ok {
				if v, ok := function.Get("arguments"); ok {
					feed(prefix+"tool/"+number, v, family.Document, chatPlace{index, at + `"function":{"arguments":`, `}}]}`})
				}
			}
			if custom, ok := call.Get("custom"); ok {
				if v, ok := custom.Get("input"); ok {
					feed(prefix+"custom/"+number, v, family.Prose, chatPlace{index, at + `"custom":{"input":`, `}}]}`})
				}
			}
		}
		if reason, ok := choice.Get("finish_reason"); ok && reason.Kind == '"' {
			// A text that ends in the chunk that carries its last piece takes its end there.
			for i := len(pieces) - 1; i >= 0; i-- {
				if strings.HasPrefix(pieces[i].key, prefix) {
					tail, _ := s.Close(pieces[i].key)
					pieces[i].text += tail
				}
			}
			c.finish(s, prefix)
		}
	}
	var edits []family.Edit
	for _, p := range pieces {
		if p.text != p.came {
			edits = append(edits, family.Edit{Start: p.value.Start, End: p.value.End, With: family.EncodeString(p.text)})
		}
	}
	s.Rewrite(e, edits)
}

// responsesStream restores a responses stream: its texts are by item and content index.
type responsesStream struct{}

// responsesPiece is the last delta event of a text, which an added one has the shape of.
type responsesPiece struct {
	name     string
	data     []byte
	delta    family.JSONValue
	sequence family.JSONValue // zero when the events are not numbered
}

func (p responsesStream) Clone() family.AnswerProtocol { return p }

// finish ends the texts that start with prefix, each in an event of its own, numbered from number.
func (responsesStream) finish(s *family.AnswerStream, prefix string, number func() int) {
	for _, key := range s.Open(prefix) {
		tail, form := s.Close(key)
		if tail == "" {
			continue
		}
		last := form.(responsesPiece)
		edits := []family.Edit{{Start: last.delta.Start, End: last.delta.End, With: family.EncodeString(tail)}}
		if last.sequence.End > 0 {
			n := number()
			edits = append(edits, family.Edit{Start: last.sequence.Start, End: last.sequence.End, With: strconv.Itoa(n)})
			s.Number(n)
		}
		s.Add(last.name, family.ApplyEdits(last.data, edits))
	}
}

func (p responsesStream) End(s *family.AnswerStream) { p.finish(s, "", s.Sequence) }

func (p responsesStream) Event(s *family.AnswerStream, e family.StreamEvent) {
	name := e.Root.Field(e.Data, "type")
	sequence, numbered := e.Root.Get("sequence_number")
	n := e.Root.Index(e.Data, "sequence_number", -1)
	numbered = numbered && n >= 0
	// A text is of one item and, in it, of one part; its key starts with them, so that the end of an item or
	// of a part finds its texts.
	item := strconv.Itoa(e.Root.Index(e.Data, "output_index", 0)) + "/"
	part := item + strconv.Itoa(e.Root.Index(e.Data, "content_index", 0)) + "/"
	next := func() int {
		if numbered {
			return n + s.Added()
		}
		return s.Sequence()
	}
	var edits []family.Edit
	switch {
	case strings.HasPrefix(name, "response.reasoning"):
	case strings.HasSuffix(name, ".delta"):
		delta, ok := e.Root.Get("delta")
		came, isText := delta.Str(e.Data)
		if !ok || !isText || came == "" || name == "response.audio.delta" {
			break
		}
		kind := family.Prose
		if strings.HasSuffix(name, "_arguments.delta") {
			kind = family.Document
		}
		form := responsesPiece{name: name, data: bytes.Clone(e.Data), delta: delta}
		if numbered {
			form.sequence = sequence
		}
		if out := s.Piece(part+strings.TrimSuffix(name, ".delta"), kind, came, form); out != came {
			edits = append(edits, family.Edit{Start: delta.Start, End: delta.End, With: family.EncodeString(out)})
		}
	default:
		switch name {
		case "response.completed", "response.incomplete", "response.failed", "error":
			p.finish(s, "", next)
		case "response.output_item.done":
			p.finish(s, item, next)
		case "response.content_part.done":
			p.finish(s, part, next)
		default:
			if stem, done := strings.CutSuffix(name, ".done"); done {
				p.finish(s, part+stem, next)
			}
		}
		// The response an event carries repeats members of the request: all of it but its output.
		edits = s.Whole(e, e.Root, false, true)
		if name == "response.completed" || name == "response.incomplete" || name == "response.failed" {
			if member := s.Member(); member != "" {
				edits = append(edits, family.AddMember(e.Root, member))
			}
		}
	}
	if numbered {
		if added := s.Added(); added > 0 {
			edits = append(edits, family.Edit{Start: sequence.Start, End: sequence.End, With: strconv.Itoa(n + added)})
		}
		s.Number(n + s.Added())
	}
	s.Rewrite(e, edits)
}
