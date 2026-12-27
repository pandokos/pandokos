package openai_test

import (
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/openai"
	"github.com/pandokos/pandokos/test/wire/families"
)

// numbersOfTheProvider hold a number, the same one everywhere, in each member that the provider reads as a number.
var numbersOfTheProvider = map[string]string{
	openai.OperationChatCompletions: `{"model":"m","temperature":3951234567,"top_p":3951234567,"n":3951234567,"seed":3951234567,
 "max_tokens":3951234567,"max_completion_tokens":3951234567,"presence_penalty":3951234567,"frequency_penalty":3951234567,
 "top_logprobs":3951234567,"logit_bias":{"50256":3951234567},
 "messages":[{"role":"assistant","content":"x","annotations":[
  {"type":"url_citation","url_citation":{"start_index":3951234567,"end_index":3951234567,"url":"u","title":"t"}}]}]}`,
	openai.OperationResponses: `{"model":"m","temperature":3951234567,"top_p":3951234567,"top_logprobs":3951234567,
 "max_output_tokens":3951234567,"max_tool_calls":3951234567,
 "context_management":[{"type":"compaction","compact_threshold":3951234567}],
 "input":[
  {"role":"assistant","content":[{"type":"output_text","text":"x","annotations":[
   {"type":"file_citation","file_id":"f","filename":"a","index":3951234567},{"type":"file_path","file_id":"f","index":3951234567},
   {"type":"url_citation","url":"u","title":"t","start_index":3951234567,"end_index":3951234567},
   {"type":"container_file_citation","container_id":"c","file_id":"f","filename":"a","start_index":3951234567,"end_index":3951234567}]}]},
  {"type":"file_search_call","id":"fs","queries":["q"],"results":[{"file_id":"f","filename":"a","text":"x","score":0.3951234567}]},
  {"type":"computer_call","id":"cc","call_id":"c","actions":[{"type":"click","button":"left","x":3951234567,"y":3951234567},
   {"type":"double_click","x":3951234567,"y":3951234567},{"type":"move","x":3951234567,"y":3951234567},
   {"type":"drag","path":[{"x":3951234567,"y":3951234567}]},
   {"type":"scroll","x":3951234567,"y":3951234567,"scroll_x":3951234567,"scroll_y":3951234567}]},
  {"type":"shell_call","id":"sh","call_id":"c","action":{"commands":["ls"],"timeout_ms":3951234567,"max_output_length":3951234567}},
  {"type":"web_search_call","id":"ws","action":{"type":"search","query":"q"},"results":[{"type":"image_result","image_url":"u",
   "image_height":3951234567,"image_width":3951234567,"thumbnail_height":3951234567,"thumbnail_width":3951234567}]},
  {"type":"mcp_call","id":"m1","server_label":"s","name":"f","arguments":"{}","error":{"type":"http_error","code":3951234567,"message":"x"}},
  {"type":"mcp_call","id":"m2","server_label":"s","name":"f","arguments":"{}","error":{"type":"mcp_protocol_error","code":3951234567,"message":"x"}},
  {"type":"image_generation_call","id":"ig","result":null,"svg_usage":{"model":"g","input_tokens":3951234567,"output_tokens":3951234567,
   "reasoning_tokens":3951234567,"total_tokens":3951234567}},
  {"type":"video_read_call","id":"v","call_id":"c","start_seconds":3951234567,"end_seconds":3951234567,"compression":3951234567,
   "frames":{"fps":3951234567,"crop":{"x":3951234567,"y":3951234567,"height":3951234567,"width":3951234567},
    "size":{"height":3951234567,"width":3951234567}}},
  {"type":"shell_call_output","call_id":"c","max_output_length":3951234567,"output":[
   {"stdout":"x","stderr":"","outcome":{"type":"exit","exit_code":3951234567}}]}]}`,
	openai.OperationEmbeddings: `{"model":"m","input":"x","dimensions":3951234567}`,
}

// TestNumbersOfTheProvider: a number where the provider reads one is structure.
func TestNumbersOfTheProvider(t *testing.T) {
	for operation, body := range numbersOfTheProvider {
		got, err := families.Parse(t, openai.Adapter(), operation, body).Texts()
		if err != nil || got.Unreadable != 0 || len(got.Searched) != 0 {
			t.Errorf("%s: %v, unreadable %d, searched %q", operation, err, got.Unreadable, got.Searched)
		}
	}
}

// TestErrorOfAToolServer: the text of an error is protected, written as a string or in an object.
func TestErrorOfAToolServer(t *testing.T) {
	for _, e := range []string{`"Ada"`, `{"type":"http_error","code":404,"message":"Ada"}`,
		`{"type":"mcp_protocol_error","code":-32602,"message":"Ada"}`, `{"type":"mcp_tool_execution_error","content":[{"text":"Ada"}]}`} {
		got, err := families.Parse(t, openai.Adapter(), "responses", `{"model":"m","input":[{"type":"mcp_call","id":"m","error":`+e+`}]}`).Texts()
		if err != nil || got.Unreadable != 0 || !slices.ContainsFunc(got.Texts, func(x family.Text) bool { return x.Value == "Ada" && x.NotExported }) {
			t.Errorf("%s: %v, unreadable %d", e, err, got.Unreadable)
		}
	}
}

// TestNumbersWithNoRow: a whole number in a member that the tables do not hold is searched, by its digits.
func TestNumbersWithNoRow(t *testing.T) {
	for name, c := range map[string]struct {
		operation, body string
		searched        []string
	}{
		"in objects": {"chat.completions", `{"model":"m","messages":[],"chat_template_kwargs":{"customer":{"phone":3951234567,"vip":true,"note":null}}}`,
			[]string{"3951234567"}},
		"of the body":        {"chat.completions", `{"model":"m","messages":[],"prompt_cache_key":3951234567}`, []string{"3951234567"}},
		"in every writing":   {"responses", `{"model":"m","input":"x","zz":[{"a":-3951234567.00},{"b":3.951234567E+9},{"c":3951234567.5},{"d":0.82312}]}`, []string{"3951234567", "3951234567"}},
		"of a message":       {"chat.completions", `{"model":"m","messages":[{"role":"user","content":"x","phone":3951234567}]}`, []string{"3951234567"}},
		"in an array":        {"responses", `{"model":"m","input":"x","zz":[3951234567,7]}`, []string{"3951234567", "7"}},
		"of a file's result": {"responses", `{"model":"m","input":[{"type":"file_search_call","id":"fs","queries":["q"],"results":[{"file_id":"f","attributes":{"phone":3951234567}}]}]}`, []string{"3951234567"}},
		"of an earlier reasoning": {"chat.completions", `{"model":"m","messages":[{"role":"assistant","content":"x","reasoning_details":[{"type":"t","index":3951234567}]}]}`,
			[]string{"3951234567"}},
		"in embeddings": {"embeddings", `{"model":"m","input":"x","zz":3951234567}`, []string{"3951234567"}},
	} {
		got, err := families.Parse(t, openai.Adapter(), c.operation, c.body).Texts()
		if err != nil || !slices.Equal(got.Searched, c.searched) {
			t.Errorf("%s: %v, searched %q", name, err, got.Searched)
		}
	}
}

// TestAStringInThePlaceOfANumber is a text, which is not exported.
func TestAStringInThePlaceOfANumber(t *testing.T) {
	got, err := families.Parse(t, openai.Adapter(), "chat.completions", `{"model":"m","messages":[],"seed":"Ada","n":{"a":"Bruno"}}`).Texts()
	if err != nil || len(got.Texts) != 2 || got.Texts[0].Value != "Ada" || !got.Texts[0].NotExported || !got.Texts[1].NotExported {
		t.Errorf("%v, %d texts", err, len(got.Texts))
	}
}
