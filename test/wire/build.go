package wire

import (
	"fmt"
	"strings"
)

// Spec is one text of a made-up answer: prose or the arguments of a tool. In a chat completion it belongs to a
// choice.
type Spec struct {
	Tool   bool
	Choice int
}

// Step is one piece of one text.
type Step struct {
	Text  int
	Piece string
}

// Script is a made-up answer: its texts and the order in which their pieces arrive. Without Closed the stream
// stops after the last piece.
type Script struct {
	Specs  []Spec
	Steps  []Step
	Closed bool
}

// Texts are the pieces of each text, joined.
func (s Script) Texts() []string {
	out := make([]string, len(s.Specs))
	for _, x := range s.Steps {
		out[x.Text] += x.Piece
	}
	return out
}

// Build writes the stream of a script in a protocol.
func Build(protocol string, sc Script) []byte {
	switch protocol {
	case "messages":
		return buildMessages(sc)
	case "chat":
		return buildChat(sc)
	}
	return buildResponses(sc)
}

func buildMessages(sc Script) []byte {
	var b strings.Builder
	ev := func(name, data string) { fmt.Fprintf(&b, "event: %s\ndata: %s\n\n", name, data) }
	ev("message_start", `{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","content":[],"usage":{"input_tokens":3,"output_tokens":1}}}`)
	started := map[int]bool{}
	var order []int
	for _, s := range sc.Steps {
		kind, field := "text_delta", "text"
		if sc.Specs[s.Text].Tool {
			kind, field = "input_json_delta", "partial_json"
		}
		if !started[s.Text] {
			started[s.Text], order = true, append(order, s.Text)
			block := `{"type":"text","text":""}`
			if sc.Specs[s.Text].Tool {
				block = fmt.Sprintf(`{"type":"tool_use","id":"toolu_%d","name":"tool_%d","input":{}}`, s.Text, s.Text)
			}
			ev("content_block_start", fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":%s}`, s.Text, block))
		}
		ev("content_block_delta", fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"%s","%s":%s}   }`, s.Text, kind, field, Quote(s.Piece)))
	}
	if sc.Closed {
		for _, i := range order {
			ev("content_block_stop", fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, i))
		}
		ev("message_delta", `{"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":9}}`)
		ev("message_stop", `{"type":"message_stop"}`)
	}
	return []byte(b.String())
}

func buildChat(sc Script) []byte {
	var b strings.Builder
	chunk := func(choices, usage string) {
		fmt.Fprintf(&b, `data: {"id":"chatcmpl-1","object":"chat.completion.chunk","created":1,"model":"m-9","choices":%s,"usage":%s}`+"\n\n", choices, usage)
	}
	call := func(text int) int {
		n := 0
		for i := range text {
			if sc.Specs[i].Tool && sc.Specs[i].Choice == sc.Specs[text].Choice {
				n++
			}
		}
		return n
	}
	seen, started := map[int]bool{}, map[int]bool{}
	var choices []int
	for _, s := range sc.Steps {
		c := sc.Specs[s.Text].Choice
		if !seen[c] {
			seen[c], choices = true, append(choices, c)
		}
		if !sc.Specs[s.Text].Tool {
			chunk(fmt.Sprintf(`[{"index":%d,"delta":{"content":%s},"finish_reason":null}]`, c, Quote(s.Piece)), "null")
			continue
		}
		if !started[s.Text] {
			started[s.Text] = true
			chunk(fmt.Sprintf(`[{"index":%d,"delta":{"tool_calls":[{"index":%d,"id":"call_%d","type":"function","function":{"name":"tool_%d","arguments":""}}]},"finish_reason":null}]`,
				c, call(s.Text), s.Text, s.Text), "null")
		}
		chunk(fmt.Sprintf(`[{"index":%d,"delta":{"tool_calls":[{"index":%d,"function":{"arguments":%s}}]},"finish_reason":null}]`,
			c, call(s.Text), Quote(s.Piece)), "null")
	}
	if sc.Closed {
		for _, c := range choices {
			chunk(fmt.Sprintf(`[{"index":%d,"delta":{},"finish_reason":"stop"}]`, c), "null")
		}
		chunk(`[]`, `{"prompt_tokens":3,"completion_tokens":9,"total_tokens":12}`)
		b.WriteString("data: [DONE]\n\n")
	}
	return []byte(b.String())
}

// Instructions of a made-up answer of the protocol responses, repeated by three events.
const Instructions = "Write to <NAME_1>."

func buildResponses(sc Script) []byte {
	var b strings.Builder
	n := 0
	ev := func(name, rest string) {
		fmt.Fprintf(&b, "event: %s\ndata: {\"type\":\"%s\",\"sequence_number\":%d,%s}\n\n", name, name, n, rest)
		n++
	}
	item := func(i int, text string, done bool) string {
		status := "in_progress"
		if done {
			status = "completed"
		}
		if sc.Specs[i].Tool {
			return fmt.Sprintf(`{"id":"fc_%d","type":"function_call","status":"%s","arguments":%s,"call_id":"call_%d","name":"tool_%d"}`, i, status, Quote(text), i, i)
		}
		content := "[]"
		if done {
			content = fmt.Sprintf(`[{"type":"output_text","annotations":[],"text":%s}]`, Quote(text))
		}
		return fmt.Sprintf(`{"id":"msg_%d","type":"message","status":"%s","content":%s,"role":"assistant"}`, i, status, content)
	}
	response := func(status, output string) string {
		return fmt.Sprintf(`"response":{"id":"resp_1","object":"response","status":"%s","instructions":%s,"output":[%s]}`, status, Quote(Instructions), output)
	}
	ev("response.created", response("in_progress", ""))
	ev("response.in_progress", response("in_progress", ""))
	started := map[int]bool{}
	var order []int
	for _, s := range sc.Steps {
		i := s.Text
		if !started[i] {
			started[i], order = true, append(order, i)
			ev("response.output_item.added", fmt.Sprintf(`"output_index":%d,"item":%s`, i, item(i, "", false)))
		}
		if sc.Specs[i].Tool {
			ev("response.function_call_arguments.delta", fmt.Sprintf(`"item_id":"fc_%d","output_index":%d,"delta":%s`, i, i, Quote(s.Piece)))
		} else {
			ev("response.output_text.delta", fmt.Sprintf(`"item_id":"msg_%d","output_index":%d,"content_index":0,"delta":%s`, i, i, Quote(s.Piece)))
		}
	}
	if sc.Closed {
		texts := sc.Texts()
		var items []string
		for _, i := range order {
			if sc.Specs[i].Tool {
				ev("response.function_call_arguments.done", fmt.Sprintf(`"item_id":"fc_%d","output_index":%d,"arguments":%s`, i, i, Quote(texts[i])))
			} else {
				ev("response.output_text.done", fmt.Sprintf(`"item_id":"msg_%d","output_index":%d,"content_index":0,"text":%s`, i, i, Quote(texts[i])))
				ev("response.content_part.done", fmt.Sprintf(`"item_id":"msg_%d","output_index":%d,"content_index":0,"part":{"type":"output_text","annotations":[],"text":%s}`, i, i, Quote(texts[i])))
			}
			ev("response.output_item.done", fmt.Sprintf(`"output_index":%d,"item":%s`, i, item(i, texts[i], true)))
		}
		for i := range sc.Specs {
			if started[i] {
				items = append(items, item(i, texts[i], true))
			}
		}
		ev("response.completed", response("completed", strings.Join(items, ",")))
	}
	return []byte(b.String())
}
