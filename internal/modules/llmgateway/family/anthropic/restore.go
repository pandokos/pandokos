package anthropic

import (
	"encoding/json"
	"slices"
	"strconv"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/sse"
)

func (adapter) RestoreBody(_ family.Operation, body []byte,
	newText func(family.TextKind, bool) family.TextRestorer) ([]byte, error) {
	return family.RestoreAnswer(body, newText, false)
}

func (adapter) NewStreamRestorer(_ family.Operation, newText func(family.TextKind, bool) family.TextRestorer,
	usage family.StreamReader) family.StreamRestorer {
	return family.NewAnswerStream(messagesStream{}, newFraming(), newText, usage)
}

func (adapter) StreamError(_ family.Operation, code family.ErrorCode, _ int) []byte {
	b := errorBody{Type: "error"}
	b.Error.Type = ErrorType(code)
	b.Error.Message = code.Message()
	body, err := json.Marshal(b)
	if err != nil { // cannot happen: the body holds constants
		body = []byte(`{"type":"error","error":{"type":"api_error","message":"Pandokos: internal error."}}`)
	}
	return slices.Concat([]byte("event: error\ndata: "), body, []byte("\n\n"))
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
	c.Framing = r.CopyFraming()
	return &c // cur is replaced, never changed
}

// messagesStream restores a Messages stream: its texts are those of the blocks, by index.
type messagesStream struct{}

// blockDelta is what a delta of a block holds: its type and the member with the piece.
type blockDelta struct {
	index        int
	kind, member string
}

func (p messagesStream) Clone() family.AnswerProtocol { return p }

func (p messagesStream) Event(s *family.AnswerStream, e family.StreamEvent) {
	index := e.Root.Index(e.Data, "index", 0)
	key := strconv.Itoa(index)
	var edits []family.Edit
	switch e.Root.Field(e.Data, "type") {
	case "content_block_start":
		block, _ := e.Root.Get("content_block")
		switch kind := block.Field(e.Data, "type"); {
		case kind == "text":
			if text, ok := block.Get("text"); ok {
				edits = p.piece(s, e, text, blockDelta{index, "text_delta", "text"}, family.Prose)
			}
		case !family.IsReasoningType(kind):
			edits = s.Whole(e, block, false, false)
		}
	case "content_block_delta":
		delta, _ := e.Root.Get("delta")
		switch delta.Field(e.Data, "type") {
		case "text_delta":
			if text, ok := delta.Get("text"); ok {
				edits = p.piece(s, e, text, blockDelta{index, "text_delta", "text"}, family.Prose)
			}
		case "input_json_delta":
			if text, ok := delta.Get("partial_json"); ok {
				edits = p.piece(s, e, text, blockDelta{index, "input_json_delta", "partial_json"}, family.Document)
			}
		case "citations_delta": // it quotes the request
			edits = s.Whole(e, delta, true, false)
		}
	case "content_block_stop":
		p.stop(s, key)
	case "message_start":
		if message, ok := e.Root.Get("message"); ok {
			edits = s.Whole(e, message, false, false)
		}
	case "message_delta":
		p.End(s)
		if member := s.Member(); member != "" {
			edits = append(edits, family.AddMember(e.Root, member))
		}
	case "message_stop", "error":
		p.End(s)
	}
	s.Rewrite(e, edits)
}

func (messagesStream) piece(s *family.AnswerStream, e family.StreamEvent, v family.JSONValue, form blockDelta,
	kind family.TextKind) []family.Edit {
	came, ok := v.Str(e.Data)
	if !ok || came == "" {
		return nil
	}
	if out := s.Piece(strconv.Itoa(form.index), kind, came, form); out != came {
		return []family.Edit{{Start: v.Start, End: v.End, With: family.EncodeString(out)}}
	}
	return nil
}

// stop ends the text of a block: what was held leaves in an event of its own, before what ends it.
func (messagesStream) stop(s *family.AnswerStream, key string) {
	tail, form := s.Close(key)
	if tail == "" {
		return
	}
	d := form.(blockDelta)
	s.Add("content_block_delta", []byte(`{"type":"content_block_delta","index":`+key+`,"delta":{"type":"`+d.kind+
		`","`+d.member+`":`+family.EncodeString(tail)+`}}`))
}

func (p messagesStream) End(s *family.AnswerStream) {
	for _, key := range s.Open("") {
		p.stop(s, key)
	}
}
