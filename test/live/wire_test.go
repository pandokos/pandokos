package live

// The requests of the three protocols as a program sends them to the gateway, and what it reads back, whole or
// streamed. Arguments of tools are kept as the text received.

import (
	"encoding/json"
	"fmt"
	"strings"
)

const (
	chatProtocol      = "chat.completions"
	responsesProtocol = "responses"
	messagesProtocol  = "messages"
)

var paths = map[string]string{
	chatProtocol:      "/openai/v1/chat/completions",
	responsesProtocol: "/openai/v1/responses",
	messagesProtocol:  "/anthropic/v1/messages",
}

type object = map[string]any

type toolCall struct{ id, name, arguments string }

// entry is one step of a conversation: a text of a role, an answer of the model given back as it came, or what
// the tools returned.
type entry struct {
	role, text string
	raw        []any
	results    []toolCall // id and, in arguments, the result
}

// reply is one answer of the gateway, read.
type reply struct {
	text             string
	calls            []toolCall
	raw              []any
	tokensIn, output int
	left             int // tokens the product reports it did not restore
	cut              bool
}

func buildBody(protocol, model, system string, entries []entry, tools []Tool, limit int, stream bool) ([]byte, error) {
	items := []any{}
	var body object
	switch protocol {
	case messagesProtocol:
		for _, e := range entries {
			switch {
			case e.raw != nil:
				items = append(items, object{"role": "assistant", "content": e.raw})
			case e.results != nil:
				var blocks []any
				for _, r := range e.results {
					blocks = append(blocks, object{"type": "tool_result", "tool_use_id": r.id, "content": r.arguments})
				}
				items = append(items, object{"role": "user", "content": blocks})
			default:
				items = append(items, object{"role": e.role, "content": e.text})
			}
		}
		body = object{"model": model, "max_tokens": limit, "system": system, "messages": items,
			"output_config": object{"effort": "medium"}}
		var list []any
		for _, t := range tools {
			list = append(list, object{"name": t.Name, "description": t.Description, "input_schema": t.Schema})
		}
		if list != nil {
			body["tools"] = list
		}
	case chatProtocol:
		items = append(items, object{"role": "system", "content": system})
		for _, e := range entries {
			switch {
			case e.raw != nil:
				items = append(items, e.raw...)
			case e.results != nil:
				for _, r := range e.results {
					items = append(items, object{"role": "tool", "tool_call_id": r.id, "content": r.arguments})
				}
			default:
				items = append(items, object{"role": e.role, "content": e.text})
			}
		}
		body = object{"model": model, "max_completion_tokens": limit, "messages": items, "reasoning_effort": "medium"}
		var list []any
		for _, t := range tools {
			list = append(list, object{"type": "function",
				"function": object{"name": t.Name, "description": t.Description, "parameters": t.Schema}})
		}
		if list != nil {
			// The model refuses tools together with reasoning on this operation.
			body["tools"], body["reasoning_effort"] = list, "none"
		}
		if stream {
			body["stream_options"] = object{"include_usage": true}
		}
	case responsesProtocol:
		for _, e := range entries {
			switch {
			case e.raw != nil:
				items = append(items, e.raw...)
			case e.results != nil:
				for _, r := range e.results {
					items = append(items, object{"type": "function_call_output", "call_id": r.id, "output": r.arguments})
				}
			default:
				items = append(items, object{"role": e.role, "content": e.text})
			}
		}
		body = object{"model": model, "max_output_tokens": limit, "instructions": system, "input": items,
			"reasoning": object{"effort": "medium"}, "store": false, "include": []any{"reasoning.encrypted_content"}}
		var list []any
		for _, t := range tools {
			list = append(list, object{"type": "function", "name": t.Name, "description": t.Description,
				"parameters": t.Schema, "strict": false})
		}
		if list != nil {
			body["tools"] = list
		}
	default:
		return nil, fmt.Errorf("no protocol %q", protocol)
	}
	if stream {
		body["stream"] = true
	}
	return json.Marshal(body)
}

// events gives the data of each event of a stream.
func events(body string) (out []string) {
	for line := range strings.Lines(body) {
		if data, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), "data: "); ok {
			out = append(out, data)
		}
	}
	return out
}

type usage struct {
	Prompt     int `json:"prompt_tokens"`
	Completion int `json:"completion_tokens"`
	Input      int `json:"input_tokens"`
	Output     int `json:"output_tokens"`
	CacheMade  int `json:"cache_creation_input_tokens"`
	CacheRead  int `json:"cache_read_input_tokens"`
}

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	Thinking  string          `json:"thinking"`
	Signature string          `json:"signature"`
	Data      string          `json:"data"`
}

type chatCall struct {
	Index    int    `json:"index"`
	ID       string `json:"id"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type chatMessage struct {
	Content string     `json:"content"`
	Calls   []chatCall `json:"tool_calls"`
}

type response struct {
	Status string            `json:"status"`
	Output []json.RawMessage `json:"output"`
	Usage  usage             `json:"usage"`
}

type notRestored struct {
	Tokens []string `json:"tokens_not_restored"`
}

// readAnswer reads a whole answer or a stream. It fails on a stream that did not reach its end.
func readAnswer(protocol string, stream bool, body string) (reply, error) {
	switch protocol {
	case messagesProtocol:
		return readMessages(stream, body)
	case chatProtocol:
		return readChat(stream, body)
	}
	return readResponses(stream, body)
}

var errUnfinished = fmt.Errorf("the stream did not reach its end")

func readMessages(stream bool, body string) (r reply, err error) {
	var blocks []*block
	var u usage
	var stop string
	if !stream {
		var m struct {
			Content []*block `json:"content"`
			Stop    string   `json:"stop_reason"`
			Usage   usage    `json:"usage"`
		}
		if err := json.Unmarshal([]byte(body), &m); err != nil {
			return r, err
		}
		blocks, stop, u = m.Content, m.Stop, m.Usage
	} else {
		done := false
		inputs := map[int]string{}
		for _, data := range events(body) {
			var ev struct {
				Type    string `json:"type"`
				Index   int    `json:"index"`
				Message struct {
					Usage usage `json:"usage"`
				} `json:"message"`
				Block block `json:"content_block"`
				Delta struct {
					Type      string `json:"type"`
					Text      string `json:"text"`
					Partial   string `json:"partial_json"`
					Thinking  string `json:"thinking"`
					Signature string `json:"signature"`
					Stop      string `json:"stop_reason"`
				} `json:"delta"`
				Usage usage       `json:"usage"`
				Left  notRestored `json:"pandokos"`
			}
			if err := json.Unmarshal([]byte(data), &ev); err != nil {
				return r, err
			}
			r.left += len(ev.Left.Tokens)
			switch ev.Type {
			case "error":
				return r, errUnfinished
			case "message_start":
				u = ev.Message.Usage
			case "content_block_start":
				b := ev.Block
				blocks = append(blocks, &b)
			case "content_block_delta":
				if ev.Index < 0 || ev.Index >= len(blocks) {
					return r, errUnfinished
				}
				b := blocks[ev.Index]
				b.Text += ev.Delta.Text
				b.Thinking += ev.Delta.Thinking
				b.Signature += ev.Delta.Signature
				inputs[ev.Index] += ev.Delta.Partial
			case "message_delta":
				stop, u.Output = ev.Delta.Stop, ev.Usage.Output
			case "message_stop":
				done = true
			}
		}
		if !done {
			return r, errUnfinished
		}
		for i, input := range inputs {
			if input != "" {
				blocks[i].Input = json.RawMessage(input)
			}
		}
	}
	// What is given back to the model holds the members of each kind of block and no other.
	for _, b := range blocks {
		switch b.Type {
		case "text":
			r.text += b.Text
			r.raw = append(r.raw, object{"type": "text", "text": b.Text})
		case "tool_use":
			r.calls = append(r.calls, toolCall{b.ID, b.Name, string(b.Input)})
			var input any = object{}
			if json.Valid(b.Input) {
				input = b.Input
			}
			r.raw = append(r.raw, object{"type": "tool_use", "id": b.ID, "name": b.Name, "input": input})
		case "thinking":
			r.raw = append(r.raw, object{"type": "thinking", "thinking": b.Thinking, "signature": b.Signature})
		case "redacted_thinking":
			r.raw = append(r.raw, object{"type": "redacted_thinking", "data": b.Data})
		}
	}
	r.tokensIn, r.output = u.Input+u.CacheMade+u.CacheRead, u.Output
	r.cut = stop != "end_turn" && stop != "tool_use"
	return r, nil
}

func readChat(stream bool, body string) (r reply, err error) {
	var message chatMessage
	var finish string
	var u usage
	type choice struct {
		Message chatMessage `json:"message"`
		Delta   chatMessage `json:"delta"`
		Finish  string      `json:"finish_reason"`
	}
	type chunk struct {
		Choices []choice        `json:"choices"`
		Usage   *usage          `json:"usage"`
		Left    notRestored     `json:"pandokos"`
		Error   json.RawMessage `json:"error"`
	}
	if !stream {
		var c chunk
		if err := json.Unmarshal([]byte(body), &c); err != nil {
			return r, err
		}
		if len(c.Choices) == 0 || c.Usage == nil {
			return r, fmt.Errorf("an answer with no choice or no usage")
		}
		message, finish, u = c.Choices[0].Message, c.Choices[0].Finish, *c.Usage
	} else {
		done := false
		for _, data := range events(body) {
			if data == "[DONE]" {
				done = true
				continue
			}
			var c chunk
			if err := json.Unmarshal([]byte(data), &c); err != nil {
				return r, err
			}
			if c.Error != nil {
				return r, errUnfinished
			}
			r.left += len(c.Left.Tokens)
			if c.Usage != nil {
				u = *c.Usage
			}
			for _, ch := range c.Choices {
				message.Content += ch.Delta.Content
				for _, d := range ch.Delta.Calls {
					for len(message.Calls) <= d.Index {
						message.Calls = append(message.Calls, chatCall{})
					}
					call := &message.Calls[d.Index]
					call.ID += d.ID
					call.Function.Name += d.Function.Name
					call.Function.Arguments += d.Function.Arguments
				}
				if ch.Finish != "" {
					finish = ch.Finish
				}
			}
		}
		if !done {
			return r, errUnfinished
		}
	}
	r.text = message.Content
	raw := object{"role": "assistant", "content": message.Content}
	var calls []any
	for _, c := range message.Calls {
		r.calls = append(r.calls, toolCall{c.ID, c.Function.Name, c.Function.Arguments})
		calls = append(calls, object{"id": c.ID, "type": "function",
			"function": object{"name": c.Function.Name, "arguments": c.Function.Arguments}})
	}
	if calls != nil {
		raw["tool_calls"] = calls
	}
	r.raw = []any{raw}
	r.tokensIn, r.output = u.Prompt, u.Completion
	r.cut = finish != "stop" && finish != "tool_calls"
	return r, nil
}

func readResponses(stream bool, body string) (r reply, err error) {
	var last response
	var text, arguments strings.Builder
	perCall := map[string]*strings.Builder{}
	if !stream {
		if err := json.Unmarshal([]byte(body), &last); err != nil {
			return r, err
		}
	} else {
		done := false
		for _, data := range events(body) {
			var ev struct {
				Type     string      `json:"type"`
				Delta    string      `json:"delta"`
				ItemID   string      `json:"item_id"`
				Response response    `json:"response"`
				Left     notRestored `json:"pandokos"`
			}
			// Some events hold a text as delta and others an object; only texts are read.
			if err := json.Unmarshal([]byte(data), &ev); err != nil && ev.Type == "" {
				return r, err
			}
			r.left += len(ev.Left.Tokens)
			switch ev.Type {
			case "error", "response.failed":
				return r, errUnfinished
			case "response.output_text.delta":
				text.WriteString(ev.Delta)
			case "response.function_call_arguments.delta":
				if perCall[ev.ItemID] == nil {
					perCall[ev.ItemID] = &arguments
					if len(perCall) > 1 {
						perCall[ev.ItemID] = &strings.Builder{}
					}
				}
				perCall[ev.ItemID].WriteString(ev.Delta)
			case "response.completed", "response.incomplete":
				done, last = true, ev.Response
			}
		}
		if !done {
			return r, errUnfinished
		}
	}
	for _, item := range last.Output {
		var o struct {
			Type      string `json:"type"`
			ID        string `json:"id"`
			CallID    string `json:"call_id"`
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
			Content   []struct {
				Text string `json:"text"`
			} `json:"content"`
		}
		if err := json.Unmarshal(item, &o); err != nil {
			return r, err
		}
		r.raw = append(r.raw, item)
		switch o.Type {
		case "message":
			if !stream {
				for _, p := range o.Content {
					r.text += p.Text
				}
			}
		case "function_call":
			a := o.Arguments
			if b := perCall[o.ID]; stream && b != nil {
				a = b.String() // what the caller read piece by piece
			}
			r.calls = append(r.calls, toolCall{o.CallID, o.Name, a})
		}
	}
	if stream {
		r.text = text.String()
	}
	r.tokensIn, r.output = last.Usage.Input, last.Usage.Output
	r.cut = last.Status != "completed"
	return r, nil
}
