package fakeprovider

import (
	"bytes"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ModelTokens answers, for the three protocols, with the tokens of the conversation it received: in a text and,
// when the request declares tools, as the arguments {"values":[...]} of a call of the first one. System texts,
// instructions and definitions are not read: what they hold in the shape of a token may be an example.
//
// The answer is steered by a control, words after "fake-tokens" in the User-Agent, the one header of a test that a
// gateway forwards on every protocol:
//
//	cut=N    a stream ends an event after the first N characters of each token
//	chars    a stream has one character an event
//	spaces   each token has a space next to each of its brackets
//	bare     the tokens of the arguments have no brackets
//	unknown  the answer also holds a token never issued, the first one with its last number raised by 1000, and a
//	         token altered in its shape
//
// A request with no token is answered with a text and no token.
const ModelTokens = "fake-tokens"

// The token that no scope issued in a test.
const neverIssued = "<PROJECT_7>"

// A token as a model may alter it: it has the label of one and not the shape.
const alteredToken = "<name 5>"

var (
	tokenShape = regexp.MustCompile(`<(?:PERSON_[1-9][0-9]*(?::[A-Z]+_[1-9][0-9]*(?: [A-Z]+_[1-9][0-9]*)*)?|[A-Z]{2,16}_[1-9][0-9]*)>`)
	lastNumber = regexp.MustCompile(`[0-9]+>$`)
)

// tokensOf returns the distinct tokens of the conversation of a request, in the order they appear.
func tokensOf(body []byte) []string {
	var doc map[string]json.RawMessage
	_ = json.Unmarshal(body, &doc)
	var out []string
	for _, member := range []string{"messages", "input"} {
		var v any
		if json.Unmarshal(doc[member], &v) != nil {
			continue
		}
		if items, ok := v.([]any); ok {
			v = slices.DeleteFunc(items, func(item any) bool {
				m, _ := item.(map[string]any)
				return m["role"] == "system" || m["role"] == "developer"
			})
		}
		// Written again, the members of an object are in a fixed order and the brackets as they are.
		written := marshal(v)
		for _, t := range tokenShape.FindAllString(string(written), -1) {
			if !slices.Contains(out, t) {
				out = append(out, t)
			}
		}
	}
	return out
}

func marshal(v any) []byte {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v)
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}

// tokensPlan is what one answer says.
type tokensPlan struct {
	text, args   string
	tool         string // "" for no call
	cut          int
	chars        bool
	writtenText  []string // the tokens as the text writes them
	writtenInArg []string
}

func planTokens(body []byte, control string) tokensPlan {
	var p tokensPlan
	var spaces, bare, unknown bool
	if words, ok := strings.CutPrefix(control, ModelTokens); ok {
		for _, w := range strings.Fields(words) {
			switch {
			case w == "chars":
				p.chars = true
			case w == "spaces":
				spaces = true
			case w == "bare":
				bare = true
			case w == "unknown":
				unknown = true
			case strings.HasPrefix(w, "cut="):
				p.cut, _ = strconv.Atoi(w[len("cut="):])
			}
		}
	}
	tokens := tokensOf(body)
	if unknown && len(tokens) > 0 {
		changed := lastNumber.ReplaceAllStringFunc(tokens[0], func(s string) string {
			n, _ := strconv.Atoi(strings.TrimSuffix(s, ">"))
			return strconv.Itoa(n+1000) + ">"
		})
		tokens = append(tokens, neverIssued, changed, alteredToken)
	}
	for _, t := range tokens {
		if spaces {
			t = "< " + strings.Trim(t, "<>") + " >"
		}
		p.writtenText = append(p.writtenText, t)
		if bare {
			t = strings.Trim(t, "<> ")
		}
		p.writtenInArg = append(p.writtenInArg, t)
	}
	p.text = "Seen: " + strings.Join(p.writtenText, " and ") + " end."
	var req struct {
		Tools []struct {
			Name     string
			Function struct{ Name string }
		}
	}
	_ = json.Unmarshal(body, &req)
	if len(req.Tools) > 0 {
		p.tool = req.Tools[0].Name + req.Tools[0].Function.Name
		p.args = string(marshal(map[string]any{"values": append([]string{}, p.writtenInArg...)}))
	}
	return p
}

// pieces cuts s into the pieces of its events.
func (p tokensPlan) pieces(s string, tokens []string) []string {
	if p.chars {
		var out []string
		for _, r := range s {
			out = append(out, string(r))
		}
		return out
	}
	var out []string
	from, at := 0, 0
	for _, t := range tokens {
		i := strings.Index(s[at:], t)
		if i < 0 {
			continue
		}
		start := at + i
		at = start + len(t)
		if p.cut > 0 && p.cut < len(t) {
			out, from = append(out, s[from:start+p.cut]), start+p.cut
		}
	}
	return append(out, s[from:])
}

type object = map[string]any

// tokensStream writes the events of an answer.
type tokensStream struct {
	w http.ResponseWriter
	n int
}

func (s *tokensStream) send(event string, data any) {
	var out []byte
	if event != "" {
		out = []byte("event: " + event + "\n")
	}
	if text, ok := data.(string); ok {
		out = append(out, "data: "+text+"\n\n"...)
	} else {
		out = append(append(append(out, "data: "...), marshal(data)...), "\n\n"...)
	}
	writeEvent(s.w, out)
}

func writeEvent(w http.ResponseWriter, event []byte) {
	w.Header().Set("Content-Type", "text/event-stream") // of use before the first event only
	_, _ = w.Write(event)
	_ = http.NewResponseController(w).Flush()
}

// numbered sends an event of the Responses API, which numbers its events.
func (s *tokensStream) numbered(name string, members object) {
	members["type"], members["sequence_number"] = name, s.n
	s.n++
	s.send(name, members)
}

// tokens answers a request of ModelTokens.
func (s *Server) tokens(w http.ResponseWriter, r *http.Request, op string, body []byte) {
	var req struct {
		Stream        bool
		StreamOptions struct {
			IncludeUsage bool `json:"include_usage"`
		} `json:"stream_options"`
	}
	_ = json.Unmarshal(body, &req)
	p := planTokens(body, r.Header.Get("User-Agent"))
	if !req.Stream {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(marshal(wholeTokens(op, p)))
		return
	}
	out := &tokensStream{w: w}
	switch op {
	case pathChat:
		streamTokensChat(out, p, req.StreamOptions.IncludeUsage)
	case pathResponses:
		streamTokensResponses(out, p)
	default:
		streamTokensMessages(out, p)
	}
}

func chatUsage() object {
	return object{"prompt_tokens": 3, "completion_tokens": 3, "total_tokens": 6}
}

func responseOf(status string, output []object) object {
	r := object{"id": "resp_tokens", "object": "response", "created_at": 1, "status": status, "model": ModelTokens, "output": output}
	if status == "completed" {
		r["usage"] = object{"input_tokens": 3, "output_tokens": 3, "total_tokens": 6}
	}
	return r
}

func textPart(text string) object {
	return object{"type": "output_text", "text": text, "annotations": []any{}}
}

func messageItem(status string, content []object) object {
	return object{"type": "message", "id": "msg_tokens", "status": status, "role": "assistant", "content": content}
}

func callItem(status, name, args string) object {
	return object{"type": "function_call", "id": "fc_tokens", "call_id": "call_tokens", "status": status, "name": name, "arguments": args}
}

// wholeTokens is the answer that is not a stream.
func wholeTokens(op string, p tokensPlan) object {
	switch op {
	case pathChat:
		message, finish := object{"role": "assistant", "content": p.text}, "stop"
		if p.tool != "" {
			message["tool_calls"] = []object{{"id": "call_tokens", "type": "function", "function": object{"name": p.tool, "arguments": p.args}}}
			finish = "tool_calls"
		}
		return object{"id": "chatcmpl-tokens", "object": "chat.completion", "created": 1, "model": ModelTokens,
			"choices": []object{{"index": 0, "message": message, "finish_reason": finish}}, "usage": chatUsage()}
	case pathResponses:
		output := []object{messageItem("completed", []object{textPart(p.text)})}
		if p.tool != "" {
			output = append(output, callItem("completed", p.tool, p.args))
		}
		return responseOf("completed", output)
	}
	content, stop := []object{{"type": "text", "text": p.text}}, "end_turn"
	if p.tool != "" {
		content = append(content, object{"type": "tool_use", "id": "toolu_tokens", "name": p.tool, "input": json.RawMessage(p.args)})
		stop = "tool_use"
	}
	return object{"id": "msg_tokens", "type": "message", "role": "assistant", "model": ModelTokens, "content": content,
		"stop_reason": stop, "stop_sequence": nil, "usage": object{"input_tokens": 3, "output_tokens": 3}}
}

func streamTokensChat(out *tokensStream, p tokensPlan, usage bool) {
	chunk := func(delta object, finish any) {
		out.send("", object{"id": "chatcmpl-tokens", "object": "chat.completion.chunk", "created": 1, "model": ModelTokens,
			"choices": []object{{"index": 0, "delta": delta, "finish_reason": finish}}})
	}
	chunk(object{"role": "assistant", "content": ""}, nil)
	for _, piece := range p.pieces(p.text, p.writtenText) {
		chunk(object{"content": piece}, nil)
	}
	finish := "stop"
	if p.tool != "" {
		finish = "tool_calls"
		chunk(object{"tool_calls": []object{{"index": 0, "id": "call_tokens", "type": "function",
			"function": object{"name": p.tool, "arguments": ""}}}}, nil)
		for _, piece := range p.pieces(p.args, p.writtenInArg) {
			chunk(object{"tool_calls": []object{{"index": 0, "function": object{"arguments": piece}}}}, nil)
		}
	}
	chunk(object{}, finish)
	if usage {
		out.send("", object{"id": "chatcmpl-tokens", "object": "chat.completion.chunk", "created": 1, "model": ModelTokens,
			"choices": []object{}, "usage": chatUsage()})
	}
	out.send("", "[DONE]")
}

func streamTokensResponses(out *tokensStream, p tokensPlan) {
	out.numbered("response.created", object{"response": responseOf("in_progress", []object{})})
	at := object{"item_id": "msg_tokens", "output_index": 0, "content_index": 0}
	with := func(members object) object {
		for k, v := range at {
			members[k] = v
		}
		return members
	}
	out.numbered("response.output_item.added", object{"output_index": 0, "item": messageItem("in_progress", []object{})})
	out.numbered("response.content_part.added", with(object{"part": textPart("")}))
	for _, piece := range p.pieces(p.text, p.writtenText) {
		out.numbered("response.output_text.delta", with(object{"delta": piece}))
	}
	out.numbered("response.output_text.done", with(object{"text": p.text}))
	out.numbered("response.content_part.done", with(object{"part": textPart(p.text)}))
	message := messageItem("completed", []object{textPart(p.text)})
	out.numbered("response.output_item.done", object{"output_index": 0, "item": message})
	output := []object{message}
	if p.tool != "" {
		out.numbered("response.output_item.added", object{"output_index": 1, "item": callItem("in_progress", p.tool, "")})
		for _, piece := range p.pieces(p.args, p.writtenInArg) {
			out.numbered("response.function_call_arguments.delta", object{"item_id": "fc_tokens", "output_index": 1, "delta": piece})
		}
		out.numbered("response.function_call_arguments.done",
			object{"item_id": "fc_tokens", "output_index": 1, "name": p.tool, "arguments": p.args})
		call := callItem("completed", p.tool, p.args)
		out.numbered("response.output_item.done", object{"output_index": 1, "item": call})
		output = append(output, call)
	}
	out.numbered("response.completed", object{"response": responseOf("completed", output)})
}

func streamTokensMessages(out *tokensStream, p tokensPlan) {
	event := func(name string, members object) {
		members["type"] = name
		out.send(name, members)
	}
	event("message_start", object{"message": object{"id": "msg_tokens", "type": "message", "role": "assistant",
		"model": ModelTokens, "content": []any{}, "stop_reason": nil, "stop_sequence": nil,
		"usage": object{"input_tokens": 3, "output_tokens": 1}}})
	event("content_block_start", object{"index": 0, "content_block": object{"type": "text", "text": ""}})
	for _, piece := range p.pieces(p.text, p.writtenText) {
		event("content_block_delta", object{"index": 0, "delta": object{"type": "text_delta", "text": piece}})
	}
	event("content_block_stop", object{"index": 0})
	stop := "end_turn"
	if p.tool != "" {
		stop = "tool_use"
		event("content_block_start", object{"index": 1,
			"content_block": object{"type": "tool_use", "id": "toolu_tokens", "name": p.tool, "input": object{}}})
		for _, piece := range p.pieces(p.args, p.writtenInArg) {
			event("content_block_delta", object{"index": 1, "delta": object{"type": "input_json_delta", "partial_json": piece}})
		}
		event("content_block_stop", object{"index": 1})
	}
	event("message_delta", object{"delta": object{"stop_reason": stop, "stop_sequence": nil}, "usage": object{"output_tokens": 3}})
	event("message_stop", object{})
}
