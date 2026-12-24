package main

import (
	"fmt"
	"strings"
)

// spec is one text of a made-up answer: prose or the arguments of a tool. In a chat completion it belongs to a
// choice.
type spec struct {
	tool   bool
	choice int
}

type step struct {
	block int
	piece string
}

// script is a made-up answer: its texts and the order in which their pieces arrive.
type script struct {
	specs []spec
	steps []step
	// closed says that the stream ends with the events that end it; otherwise it stops after the last piece.
	closed bool
	// together puts the end of a choice in the chunk of its last piece (chat completions only), as some
	// providers of this protocol do.
	together bool
}

func (sc script) texts() []string {
	out := make([]string, len(sc.specs))
	for _, s := range sc.steps {
		out[s.block] += s.piece
	}
	return out
}

// build writes the stream of a script in a protocol, with its strings in a style.
func build(protocol string, sc script, style int) []byte {
	var b strings.Builder
	q := func(s string) string { return encode(s, style) }
	started := map[int]bool{}
	var order []int
	switch protocol {
	case "messages":
		ev := func(name, data string) { fmt.Fprintf(&b, "event: %s\ndata: %s\n\n", name, data) }
		ev("message_start", `{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","content":[],"usage":{"input_tokens":3,"output_tokens":1}}}`)
		for _, s := range sc.steps {
			kind, field := "text_delta", "text"
			if sc.specs[s.block].tool {
				kind, field = "input_json_delta", "partial_json"
			}
			if !started[s.block] {
				started[s.block], order = true, append(order, s.block)
				block := `{"type":"text","text":""}`
				if sc.specs[s.block].tool {
					block = fmt.Sprintf(`{"type":"tool_use","id":"toolu_%d","name":"tool_%d","input":{}}`, s.block, s.block)
				}
				ev("content_block_start", fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":%s}`, s.block, block))
				if len(order) == 1 {
					ev("ping", `{"type": "ping"}`)
				}
			}
			ev("content_block_delta", fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"%s","%s":%s}   }`, s.block, kind, field, q(s.piece)))
		}
		if sc.closed {
			for _, i := range order {
				ev("content_block_stop", fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, i))
			}
			ev("message_delta", `{"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":9}}`)
			ev("message_stop", `{"type":"message_stop"}`)
		}
	case "chat":
		chunk := func(choices, usage string) {
			fmt.Fprintf(&b, `data: {"id":"chatcmpl-1","object":"chat.completion.chunk","created":1,"model":"m","choices":%s,"usage":%s,"obfuscation":"x1"}`+"\n\n", choices, usage)
		}
		// The number of a tool call among those of its choice.
		call := func(block int) int {
			n := 0
			for i := 0; i < block; i++ {
				if sc.specs[i].tool && sc.specs[i].choice == sc.specs[block].choice {
					n++
				}
			}
			return n
		}
		choices := map[int]bool{}
		var choiceOrder []int
		last := map[int]int{} // the last step of each choice
		for i, s := range sc.steps {
			last[sc.specs[s.block].choice] = i
		}
		for i, s := range sc.steps {
			c := sc.specs[s.block].choice
			if !choices[c] {
				choices[c], choiceOrder = true, append(choiceOrder, c)
				chunk(fmt.Sprintf(`[{"index":%d,"delta":{"role":"assistant","content":"","refusal":null},"finish_reason":null}]`, c), "null")
			}
			finish := "null"
			if sc.closed && sc.together && last[c] == i {
				finish = `"stop"`
			}
			if !sc.specs[s.block].tool {
				chunk(fmt.Sprintf(`[{"index":%d,"delta":{"content":%s},"finish_reason":%s}]`, c, q(s.piece), finish), "null")
				continue
			}
			if !started[s.block] {
				started[s.block] = true
				chunk(fmt.Sprintf(`[{"index":%d,"delta":{"tool_calls":[{"index":%d,"id":"call_%d","type":"function","function":{"name":"tool_%d","arguments":""}}]},"finish_reason":null}]`,
					c, call(s.block), s.block, s.block), "null")
			}
			chunk(fmt.Sprintf(`[{"index":%d,"delta":{"tool_calls":[{"index":%d,"function":{"arguments":%s}}]},"finish_reason":%s}]`, c, call(s.block), q(s.piece), finish), "null")
		}
		if sc.closed {
			if !sc.together {
				for _, c := range choiceOrder {
					chunk(fmt.Sprintf(`[{"index":%d,"delta":{},"finish_reason":"stop"}]`, c), "null")
				}
			}
			chunk(`[]`, `{"prompt_tokens":3,"completion_tokens":9,"total_tokens":12}`)
			b.WriteString("data: [DONE]\n\n")
		}
	default:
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
			if sc.specs[i].tool {
				return fmt.Sprintf(`{"id":"fc_%d","type":"function_call","status":"%s","arguments":%s,"call_id":"call_%d","name":"tool_%d"}`, i, status, q(text), i, i)
			}
			content := "[]"
			if done {
				content = fmt.Sprintf(`[{"type":"output_text","annotations":[],"logprobs":[],"text":%s}]`, q(text))
			}
			return fmt.Sprintf(`{"id":"msg_%d","type":"message","status":"%s","content":%s,"role":"assistant"}`, i, status, content)
		}
		ev("response.created", `"response":{"id":"resp_1","object":"response","status":"in_progress","instructions":null,"output":[]}`)
		for _, s := range sc.steps {
			i := s.block
			if !started[i] {
				started[i], order = true, append(order, i)
				ev("response.output_item.added", fmt.Sprintf(`"output_index":%d,"item":%s`, i, item(i, "", false)))
				if !sc.specs[i].tool {
					ev("response.content_part.added", fmt.Sprintf(`"item_id":"msg_%d","output_index":%d,"content_index":0,"part":{"type":"output_text","annotations":[],"logprobs":[],"text":""}`, i, i))
				}
			}
			if sc.specs[i].tool {
				ev("response.function_call_arguments.delta", fmt.Sprintf(`"item_id":"fc_%d","output_index":%d,"delta":%s,"obfuscation":"x1"`, i, i, q(s.piece)))
			} else {
				ev("response.output_text.delta", fmt.Sprintf(`"item_id":"msg_%d","output_index":%d,"content_index":0,"delta":%s,"logprobs":[],"obfuscation":"x1"`, i, i, q(s.piece)))
			}
		}
		if sc.closed {
			texts := sc.texts()
			var items []string
			for _, i := range order {
				if sc.specs[i].tool {
					ev("response.function_call_arguments.done", fmt.Sprintf(`"item_id":"fc_%d","output_index":%d,"arguments":%s`, i, i, q(texts[i])))
				} else {
					ev("response.output_text.done", fmt.Sprintf(`"item_id":"msg_%d","output_index":%d,"content_index":0,"text":%s,"logprobs":[]`, i, i, q(texts[i])))
					ev("response.content_part.done", fmt.Sprintf(`"item_id":"msg_%d","output_index":%d,"content_index":0,"part":{"type":"output_text","annotations":[],"logprobs":[],"text":%s}`, i, i, q(texts[i])))
				}
				ev("response.output_item.done", fmt.Sprintf(`"output_index":%d,"item":%s`, i, item(i, texts[i], true)))
			}
			// The whole output, in the order of its indexes.
			for i := range sc.specs {
				if started[i] {
					items = append(items, item(i, texts[i], true))
				}
			}
			ev("response.completed", fmt.Sprintf(`"response":{"id":"resp_1","object":"response","status":"completed","instructions":null,"output":[%s],"usage":{"input_tokens":3,"output_tokens":9}}`, strings.Join(items, ",")))
		}
	}
	return []byte(b.String())
}
