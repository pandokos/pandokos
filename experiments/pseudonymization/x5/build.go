package main

import (
	"encoding/json"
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

// raw is a text that is JSON already.
type raw string

// value writes a value as JSON; one that is JSON already stays as it is.
func value(v any) raw {
	if r, ok := v.(raw); ok {
		return r
	}
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return raw(b)
}

// object writes the names and values given in turn, in their order, which a map would not keep.
func object(pairs ...any) raw {
	var b strings.Builder
	b.WriteByte('{')
	for i := 0; i < len(pairs); i += 2 {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(string(value(pairs[i])))
		b.WriteByte(':')
		b.WriteString(string(value(pairs[i+1])))
	}
	b.WriteByte('}')
	return raw(b.String())
}

func list(items ...raw) raw {
	var b strings.Builder
	b.WriteByte('[')
	for i, x := range items {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(string(x))
	}
	b.WriteByte(']')
	return raw(b.String())
}

// id is the identifier of a block, as a provider would write it.
func id(prefix string, block int) string { return fmt.Sprintf("%s_%d", prefix, block) }

// build writes the stream of a script in a protocol, with its strings in a style.
func build(protocol string, sc script, style int) []byte {
	var b strings.Builder
	q := func(s string) raw { return raw(encode(s, style)) }
	started := map[int]bool{}
	var order []int
	switch protocol {
	case "messages":
		ev := func(name string, data raw) { fmt.Fprintf(&b, "event: %s\ndata: %s\n\n", name, data) }
		ev("message_start", `{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","content":[],"usage":{"input_tokens":3,"output_tokens":1}}}`)
		for _, s := range sc.steps {
			kind, field := "text_delta", "text"
			if sc.specs[s.block].tool {
				kind, field = "input_json_delta", "partial_json"
			}
			if !started[s.block] {
				started[s.block], order = true, append(order, s.block)
				block := object("type", "text", "text", "")
				if sc.specs[s.block].tool {
					block = object("type", "tool_use", "id", id("toolu", s.block), "name", id("tool", s.block), "input", object())
				}
				ev("content_block_start", object("type", "content_block_start", "index", s.block, "content_block", block))
				if len(order) == 1 {
					ev("ping", `{"type": "ping"}`)
				}
			}
			// The spaces after the delta are of the provider.
			ev("content_block_delta", object("type", "content_block_delta", "index", s.block,
				"delta", object("type", kind, field, q(s.piece))+"   "))
		}
		if sc.closed {
			for _, i := range order {
				ev("content_block_stop", object("type", "content_block_stop", "index", i))
			}
			ev("message_delta", `{"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":9}}`)
			ev("message_stop", `{"type":"message_stop"}`)
		}
	case "chat":
		chunk := func(choices raw, usage any) {
			fmt.Fprintf(&b, "data: %s\n\n", object("id", "chatcmpl-1", "object", "chat.completion.chunk", "created", 1,
				"model", "m", "choices", choices, "usage", usage, "obfuscation", "x1"))
		}
		choice := func(index int, delta raw, finish any) {
			chunk(list(object("index", index, "delta", delta, "finish_reason", finish)), nil)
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
				choice(c, object("role", "assistant", "content", "", "refusal", nil), nil)
			}
			var finish any
			if sc.closed && sc.together && last[c] == i {
				finish = "stop"
			}
			if !sc.specs[s.block].tool {
				choice(c, object("content", q(s.piece)), finish)
				continue
			}
			if !started[s.block] {
				started[s.block] = true
				choice(c, object("tool_calls", list(object("index", call(s.block), "id", id("call", s.block), "type", "function",
					"function", object("name", id("tool", s.block), "arguments", "")))), nil)
			}
			choice(c, object("tool_calls", list(object("index", call(s.block), "function", object("arguments", q(s.piece))))), finish)
		}
		if sc.closed {
			if !sc.together {
				for _, c := range choiceOrder {
					choice(c, object(), "stop")
				}
			}
			chunk(list(), object("prompt_tokens", 3, "completion_tokens", 9, "total_tokens", 12))
			b.WriteString("data: [DONE]\n\n")
		}
	default:
		n := 0
		ev := func(name string, pairs ...any) {
			fmt.Fprintf(&b, "event: %s\ndata: %s\n\n", name, object(append([]any{"type", name, "sequence_number", n}, pairs...)...))
			n++
		}
		part := func(text raw) raw {
			return object("type", "output_text", "annotations", list(), "logprobs", list(), "text", text)
		}
		item := func(i int, text string, done bool) raw {
			status, content := "in_progress", list()
			if done {
				status, content = "completed", list(part(q(text)))
			}
			if sc.specs[i].tool {
				return object("id", id("fc", i), "type", "function_call", "status", status, "arguments", q(text),
					"call_id", id("call", i), "name", id("tool", i))
			}
			return object("id", id("msg", i), "type", "message", "status", status, "content", content, "role", "assistant")
		}
		response := func(status string, output raw, more ...any) raw {
			return object(append([]any{"id", "resp_1", "object", "response", "status", status, "instructions", nil,
				"output", output}, more...)...)
		}
		ev("response.created", "response", response("in_progress", list()))
		for _, s := range sc.steps {
			i := s.block
			if !started[i] {
				started[i], order = true, append(order, i)
				ev("response.output_item.added", "output_index", i, "item", item(i, "", false))
				if !sc.specs[i].tool {
					ev("response.content_part.added", "item_id", id("msg", i), "output_index", i, "content_index", 0, "part", part(`""`))
				}
			}
			if sc.specs[i].tool {
				ev("response.function_call_arguments.delta", "item_id", id("fc", i), "output_index", i, "delta", q(s.piece),
					"obfuscation", "x1")
			} else {
				ev("response.output_text.delta", "item_id", id("msg", i), "output_index", i, "content_index", 0,
					"delta", q(s.piece), "logprobs", list(), "obfuscation", "x1")
			}
		}
		if sc.closed {
			texts := sc.texts()
			var items []raw
			for _, i := range order {
				text := q(texts[i])
				if sc.specs[i].tool {
					ev("response.function_call_arguments.done", "item_id", id("fc", i), "output_index", i, "arguments", text)
				} else {
					ev("response.output_text.done", "item_id", id("msg", i), "output_index", i, "content_index", 0,
						"text", text, "logprobs", list())
					ev("response.content_part.done", "item_id", id("msg", i), "output_index", i, "content_index", 0, "part", part(text))
				}
				ev("response.output_item.done", "output_index", i, "item", item(i, texts[i], true))
			}
			// The whole output, in the order of its indexes.
			for i := range sc.specs {
				if started[i] {
					items = append(items, item(i, texts[i], true))
				}
			}
			ev("response.completed", "response", response("completed", list(items...),
				"usage", object("input_tokens", 3, "output_tokens", 9)))
		}
	}
	return []byte(b.String())
}
