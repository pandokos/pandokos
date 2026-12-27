package openai

import "testing"

// TestStreamText: the text of the content events is measured in bytes of what the model wrote, whatever carries it, and not
// in bytes of the event.
func TestStreamText(t *testing.T) {
	t.Parallel()
	chat := func(delta string) string {
		return `data: {"id":"x","choices":[{"index":0,"delta":` + delta + `,"finish_reason":null}],"usage":null}` + "\n\n"
	}
	response := func(kind, delta string) string {
		return `data: {"type":"response.` + kind + `","item_id":"msg_1","output_index":0,"delta":` + delta + `}` + "\n\n"
	}
	for _, c := range []struct {
		name, op, stream string
		events, text     int64
	}{
		{"content", OperationChatCompletions, chat(`{"content":"hello"}`) + chat(`{"content":" you"}`), 2, 9},
		{"content with escapes", OperationChatCompletions, chat(`{"content":"a\n\u00e8"}`), 1, 4},
		{"two choices in one event", OperationChatCompletions, `data: {"choices":[{"delta":{"content":"ab"}},{"delta":{"content":"cde"}}]}` + "\n\n", 1, 5},
		{"a refusal", OperationChatCompletions, chat(`{"refusal":"no way"}`), 1, 6},
		{"reasoning of compatible servers", OperationChatCompletions, chat(`{"reasoning_content":"hm"}`) + chat(`{"reasoning":"hmm"}`), 2, 5},
		{"the arguments of tools", OperationChatCompletions, chat(`{"tool_calls":[{"index":0,"id":"call_1","function":{"name":"f","arguments":"{\"a\":1}"}},{"index":1,"custom":{"input":"xy"}}]}`), 1, 9},
		{"the arguments of a function", OperationChatCompletions, chat(`{"function_call":{"name":"f","arguments":"{}"}}`), 1, 2},
		{"a role and no text", OperationChatCompletions, chat(`{"role":"assistant","content":null}`), 1, 0},
		{"a shape that is not known", OperationChatCompletions, chat(`{"content":[{"type":"text","text":"abc"}],"refusal":"no"}`), 1, 2},
		{"the usage event", OperationChatCompletions, `data: {"choices":[],"usage":{"prompt_tokens":1,"completion_tokens":2,"total_tokens":3}}` + "\n\n", 0, 0},
		{"output text", OperationResponses, response("output_text.delta", `"hello"`) + response("output_text.delta", `" you"`), 2, 9},
		{"arguments, a refusal and a summary", OperationResponses, response("function_call_arguments.delta", `"{}"`) + response("refusal.delta", `"no"`) + response("reasoning_summary_text.delta", `"so"`), 3, 6},
		{"audio is not text", OperationResponses, response("audio.delta", `"QUJDREVGR0hJSktM"`), 1, 0},
		{"the text again at the end", OperationResponses, response("output_text.delta", `"hello"`) + `data: {"type":"response.output_text.done","text":"hello"}` + "\n\n", 1, 5},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := NewStreamReaderFor(c.op, false)
			r.Filter([]byte(c.stream))
			r.Flush()
			if r.Deltas() != c.events || r.Text() != c.text {
				t.Errorf("%d events with %d bytes of text, want %d with %d", r.Deltas(), r.Text(), c.events, c.text)
			}
		})
	}
}

// TestStreamTextKeepsTheUsage: a content event of a shape that is not known costs neither the usage nor the bytes.
func TestStreamTextKeepsTheUsage(t *testing.T) {
	t.Parallel()
	const event = `data: {"choices":[{"delta":{"content":7,"tool_calls":{"a":1}}},"x"],"usage":{"prompt_tokens":1,"completion_tokens":2,"total_tokens":3}}` + "\n\n"
	r := NewStreamReader(false)
	if got := string(r.Filter([]byte(event))); got != event {
		t.Errorf("forwarded %q", got)
	}
	if u, _ := r.Usage(); u.InputTokens != 1 || u.OutputTokens != 2 || r.Deltas() != 1 || r.Text() != 0 {
		t.Errorf("usage %+v, %d events, %d bytes of text", u, r.Deltas(), r.Text())
	}
}
