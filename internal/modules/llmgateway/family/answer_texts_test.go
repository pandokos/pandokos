package family_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/sse"
)

type framing struct{ sse.Framing }

func (f *framing) Data(ev []byte) []byte     { return sse.Data(ev) }
func (f *framing) Copy() family.EventFraming { return &framing{f.CopyFraming()} }

func answerTexts(op string, limit int) *family.AnswerTexts {
	return family.NewAnswerTexts(op, limit, &framing{sse.Framing{Max: family.MaxRestoredEventBytes}})
}

func joined(texts []family.Text) string {
	var out []string
	for _, x := range texts {
		out = append(out, x.Role+"="+x.Value)
	}
	return strings.Join(out, "|")
}

func events(data ...string) string {
	var b strings.Builder
	for _, d := range data {
		b.WriteString("data: " + d + "\n\n")
	}
	return b.String()
}

func TestAnswerTexts(t *testing.T) {
	// What must never be read is marked HIDDEN.
	for _, c := range []struct{ name, op, body, stream, want string }{
		{name: "chat", op: "chat.completions",
			body: `{"id":"HIDDEN","choices":[{"message":{"role":"assistant","content":"a <NAME_1>","reasoning_content":"HIDDEN","reasoning":"HIDDEN",` +
				`"images":[{"image_url":{"url":"HIDDEN"}}],"audio":{"data":"HIDDEN"},` +
				`"tool_calls":[{"id":"HIDDEN","type":"function","function":{"name":"HIDDEN","arguments":"{\"q\":1}"}}]}}]}`,
			want: `assistant=a <NAME_1>|assistant={"q":1}`},
		{name: "chat parts", op: "chat.completions",
			body: `{"choices":[{"message":{"content":[{"type":"text","text":"one"},{"type":"thinking","thinking":"HIDDEN","text":"HIDDEN"},{"type":"image_url","image_url":"HIDDEN"}],"refusal":"no"}}]}`,
			want: `assistant=one|assistant=no`},
		{name: "chat stream", op: "chat.completions",
			stream: events(`{"choices":[{"index":0,"delta":{"content":"hel","reasoning_content":"HIDDEN"}}]}`,
				`{"choices":[{"index":0,"delta":{"content":"lo","tool_calls":[{"index":0,"function":{"arguments":"{\"a\""}}]}}]}`,
				`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":":1}"}}]}}]}`,
				`{"error":{"message":"HIDDEN"}}`, `[DONE]`),
			want: `assistant=hello|assistant={"a":1}`},
		{name: "responses", op: "responses",
			body: `{"instructions":"HIDDEN","output":[{"type":"reasoning","summary":[{"type":"summary_text","text":"HIDDEN"}]},` +
				`{"type":"message","content":[{"type":"output_text","text":"yes"},{"type":"refusal","refusal":"no"}]},` +
				`{"type":"function_call","name":"HIDDEN","arguments":"{}"},{"type":"custom_tool_call","input":"run"},` +
				`{"type":"mcp_call","arguments":"HIDDEN","output":"HIDDEN"},{"type":"mcp_list_tools","tools":[{"description":"HIDDEN"}]},` +
				`{"type":"image_generation_call","result":"HIDDEN"},{"type":"file_search_call","results":[{"text":"HIDDEN"}]}]}`,
			want: `assistant=yes|assistant=no|assistant={}|assistant=run`},
		{name: "responses stream", op: "responses",
			stream: events(`{"type":"response.created","response":{"instructions":"HIDDEN"}}`,
				`{"type":"response.reasoning_summary_text.delta","output_index":0,"delta":"HIDDEN"}`,
				`{"type":"response.output_text.delta","output_index":1,"content_index":0,"delta":"ye"}`,
				`{"type":"response.output_text.delta","output_index":1,"content_index":0,"delta":"s"}`,
				`{"type":"response.output_text.done","output_index":1,"content_index":0,"text":"HIDDEN"}`,
				`{"type":"response.mcp_call_arguments.delta","output_index":2,"delta":"HIDDEN"}`,
				`{"type":"response.audio.delta","output_index":3,"delta":"HIDDEN"}`,
				`{"type":"response.function_call_arguments.delta","output_index":4,"delta":"{}"}`,
				`{"type":"error","message":"HIDDEN"}`),
			want: `assistant=yes|assistant={}`},
		{name: "messages", op: "messages",
			body: `{"content":[{"type":"thinking","thinking":"HIDDEN","signature":"HIDDEN"},{"type":"text","text":"hi","citations":[{"cited_text":"HIDDEN"}]},` +
				`{"type":"tool_use","name":"HIDDEN","input":{"a":"b"}},{"type":"mcp_tool_use","input":{"a":"HIDDEN"}},` +
				`{"type":"mcp_tool_result","content":"HIDDEN"},{"type":"web_search_tool_result","content":[{"text":"HIDDEN"}]}]}`,
			want: `assistant=hi|assistant={"a":"b"}`},
		{name: "messages stream", op: "messages",
			stream: events(`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"HIDDEN"}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"HIDDEN"}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"HIDDEN"}}`,
				`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
				`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"hi"}}`,
				`{"type":"content_block_start","index":2,"content_block":{"type":"mcp_tool_use","input":{}}}`,
				`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"HIDDEN"}}`,
				`{"type":"content_block_start","index":3,"content_block":{"type":"tool_use","input":{}}}`,
				`{"type":"content_block_delta","index":3,"delta":{"type":"input_json_delta","partial_json":"{\"a\":1}"}}`,
				`{"type":"error","error":{"message":"HIDDEN"}}`),
			want: `assistant=hi|assistant={"a":1}`},
		{name: "embeddings", op: "embeddings", body: `{"data":[{"embedding":"HIDDEN"}]}`, want: ""},
		{name: "not JSON", op: "messages", body: `HIDDEN`, want: ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			cuts := []int{1 << 30}
			if c.stream != "" {
				cuts = []int{1, 7, 1 << 30}
			}
			for _, size := range cuts {
				r := answerTexts(c.op, 1<<20)
				if c.stream == "" {
					r.Body([]byte(c.body))
				}
				for rest := c.stream; rest != ""; {
					n := min(size, len(rest))
					r.Write([]byte(rest[:n]))
					rest = rest[n:]
				}
				got, cut := r.Texts()
				if joined(got) != c.want || cut {
					t.Fatalf("pieces of %s: %q (cut %v), want %q", strconv.Itoa(size), joined(got), cut, c.want)
				}
			}
		})
	}
}

func TestAnswerTextsBound(t *testing.T) {
	r := answerTexts("chat.completions", 10)
	for range 5 {
		r.Write([]byte(events(`{"choices":[{"index":0,"delta":{"content":"àààà"}}]}`)))
	}
	got, cut := r.Texts()
	if !cut || len(got) != 1 || got[0].Value != "ààààà" {
		t.Fatalf("%q %v", joined(got), cut)
	}
	// An event too large to be read cuts the export and holds nothing of it.
	r = answerTexts("chat.completions", 10)
	r.Write([]byte("data: " + strings.Repeat("x", family.MaxRestoredEventBytes+2)))
	if got, cut := r.Texts(); !cut || len(got) != 0 {
		t.Fatalf("%d %v", len(got), cut)
	}
}
