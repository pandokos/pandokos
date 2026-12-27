package openai_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/openai"
	"github.com/pandokos/pandokos/test/wire/families"
)

// The maximal bodies hold every part and item type a request can have, one value in each leaf. The lists of the
// leaves that must be protected and of those that must not are written by hand: they read no table of the code.

const maximalChat = `{"model":"m-1", "stream":false,"temperature":0.5,"n":1,"seed":7,"store":true,
 "user":"anna@example.com","safety_identifier":"Ada Verdi","metadata":{"ticket":"Ada Verdi"},
 "messages":[
  {"role":"system","name":"sys","content":"You help Ada"},
  {"role":"developer","content":[{"type":"text","text":"Rules of Ada"}]},
  {"role":"user","name":"u1","content":[{"type":"text","text":"Call Ada"}]},
  {"role":"assistant","content":null,"refusal":"not Ada","tool_calls":[
    {"id":"call_1","type":"function","function":{"name":"lookup","arguments":"{\"who\":\"Ada\",\"name\":\"Bruno\",\"model\":[\"Carla\"],\"n\":3}"}},
    {"id":"call_2","type":"custom","custom":{"name":"run","input":"find Ada"}}]},
  {"role":"tool","tool_call_id":"call_1","content":"Ada lives here"},
  {"role":"tool","tool_call_id":"call_2","content":[{"type":"text","text":"Bruno too"}]},
  {"role":"assistant","content":[{"type":"refusal","refusal":"Ada no"}],"function_call":{"name":"old","arguments":"{\"q\":\"Ada\"}"}},
  {"role":"function","name":"old","content":"result for Ada"}],
 "prediction":{"type":"content","content":"the draft of Ada"},
 "stop":["Ada","Bruno"],
 "logit_bias":{"50256":-100},"stream_options":{"include_usage":true},
 "web_search_options":{"user_location":{"approximate":{"city":"Adaville"}}},
 "tools":[{"type":"function","function":{"name":"lookup","description":"Find Ada","strict":true,
   "parameters":{"type":"object","properties":{"who":{"type":"string","enum":["Ada"]}}}}}],
 "tool_choice":{"type":"function","function":{"name":"lookup"}},
 "functions":[{"name":"old","description":"about Ada"}],"function_call":{"name":"old"},
 "response_format":{"type":"json_schema","json_schema":{"name":"r","schema":{"type":"object","title":"Ada"}}},
 "reasoning_effort":"max","service_tier":"auto","verbosity":"low","modalities":["text"],"audio":{"voice":"alloy"}}`

const chatProtected = `user safety_identifier metadata.ticket messages.0.content messages.1.content.0.text
 messages.2.content.0.text messages.3.refusal
 messages.3.tool_calls.0.function.arguments.who messages.3.tool_calls.0.function.arguments.name
 messages.3.tool_calls.0.function.arguments.model.0 messages.3.tool_calls.1.custom.input
 messages.4.content messages.5.content.0.text messages.6.content.0.refusal
 messages.6.function_call.arguments.q messages.7.content prediction.content stop.0 stop.1
 web_search_options.user_location.approximate.city`

const chatKept = `model stream temperature n seed store
 messages.0.role messages.0.name messages.1.role messages.1.content.0.type messages.2.role messages.2.name
 messages.2.content.0.type messages.3.role messages.3.content
 messages.3.tool_calls.0.id messages.3.tool_calls.0.type messages.3.tool_calls.0.function.name
 messages.3.tool_calls.0.function.arguments.n
 messages.3.tool_calls.1.id messages.3.tool_calls.1.type messages.3.tool_calls.1.custom.name
 messages.4.role messages.4.tool_call_id messages.5.role messages.5.tool_call_id messages.5.content.0.type
 messages.6.role messages.6.content.0.type messages.6.function_call.name messages.7.role messages.7.name
 prediction.type logit_bias.50256 stream_options.include_usage
 tools.0.type tools.0.function.name tools.0.function.description tools.0.function.strict
 tools.0.function.parameters.type tools.0.function.parameters.properties.who.type
 tools.0.function.parameters.properties.who.enum.0 tool_choice.type tool_choice.function.name
 functions.0.name functions.0.description function_call.name response_format.type response_format.json_schema.name
 response_format.json_schema.schema.type response_format.json_schema.schema.title
 reasoning_effort service_tier verbosity modalities.0 audio.voice`

const maximalResponses = `{"model":"m-1","stream":false,"store":false,"instructions":"Help Ada","user":"anna@example.com",
 "metadata":{"ticket":"Ada Verdi"},"reasoning":{"effort":"max","summary":"auto"},"truncation":"auto",
 "include":["reasoning.encrypted_content"],"service_tier":"auto","max_output_tokens":50,
 "text":{"verbosity":"low","format":{"type":"json_schema","name":"r","schema":{"type":"object","title":"Ada"}}},
 "tools":[{"type":"function","name":"lookup","description":"Find Ada","parameters":{"type":"object"}}],
 "tool_choice":{"type":"function","name":"lookup"},
 "input":[
  {"role":"user","content":"Call Ada"},
  {"type":"message","role":"user","content":[{"type":"input_text","text":"Ada again"}]},
  {"type":"message","id":"msg_1","role":"assistant","status":"completed","content":[{"type":"output_text","text":"Ada here","annotations":[]},{"type":"refusal","refusal":"Ada no"}]},
  {"type":"function_call","id":"fc_1","call_id":"call_1","name":"lookup","status":"completed","arguments":"{\"who\":\"Ada\",\"id\":\"Bruno\"}"},
  {"type":"function_call_output","call_id":"call_1","output":"Ada is out"},
  {"type":"function_call_output","call_id":"call_1b","output":[{"type":"input_text","text":"Ada was out"}]},
  {"type":"custom_tool_call","id":"ctc_1","call_id":"call_2","name":"run","input":"find Ada"},
  {"type":"custom_tool_call_output","call_id":"call_2","output":"Ada found"},
  {"type":"web_search_call","id":"ws_1","status":"completed","action":{"type":"search","query":"Ada Verdi","queries":["Ada"]}},
  {"type":"file_search_call","id":"fs_1","status":"completed","queries":["Ada"],"results":[{"file_id":"file_1","filename":"Ada.txt","score":0.5,"text":"Ada wrote"}]},
  {"type":"mcp_list_tools","id":"mcpl_1","server_label":"crm","tools":[{"name":"find","description":"Ada","input_schema":{"type":"object"}}]},
  {"type":"mcp_call","id":"mcp_1","server_label":"crm","name":"find","arguments":"{\"who\":\"Ada\"}","output":"Ada found"},
  {"type":"code_interpreter_call","id":"ci_1","container_id":"cntr_1","status":"completed","code":"print('Ada')","outputs":[{"type":"logs","logs":"Ada"}]},
  {"type":"computer_call","id":"cc_1","call_id":"call_3","status":"completed","action":{"type":"type","text":"Ada"}},
  {"type":"reasoning","id":"rs_1","summary":[{"type":"summary_text","text":"Ada thought"}],"encrypted_content":"gAAAAAB"},
  {"type":"compaction","id":"cmp_1","encrypted_content":"gBBBBBB"},
  {"type":"shell_call","id":"sh_1","call_id":"call_4","status":"completed","action":{"commands":["grep Ada file"]}},
  {"type":"shell_call_output","call_id":"call_4","output":[{"stdout":"Ada line","stderr":"Ada error","outcome":{"type":"exit","exit_code":0}}]},
  {"type":"apply_patch_call","id":"ap_1","call_id":"call_5","status":"completed","operation":{"type":"update_file","path":"/home/ada/a","diff":"+Ada"}},
  {"type":"apply_patch_call_output","call_id":"call_5","status":"completed","output":"Ada patched"},
  {"type":"program","id":"pg_1","call_id":"call_6","code":"say('Ada')"},
  {"type":"program_output","id":"po_1","call_id":"call_6","status":"completed","result":"Ada said"},
  {"type":"tool_search_call","id":"ts_1","call_id":"call_7","arguments":{"query":"Ada"}},
  {"type":"tool_search_output","id":"to_1","call_id":"call_7","tools":[{"type":"function","name":"x","description":"Ada"}]},
  {"type":"additional_tools","role":"developer","tools":[{"type":"function","name":"y","description":"Ada"}]},
  {"type":"configuration_update","id":"cu_1"},
  {"type":"compaction_trigger"},
  {"type":"mcp_approval_request","id":"mcpr_1","server_label":"crm","name":"find","arguments":"{\"who\":\"Ada\"}"},
  {"type":"mcp_approval_response","approval_request_id":"mcpr_1","approve":true,"reason":"Ada asked"},
  {"type":"reasoning_deadline","id":"rd_1","deadline":"Ada o'clock","reason":"updated"},
  {"type":"current_time_reminder","id":"ct_1","current_time":"Ada time"},
  {"type":"clock_call","id":"ck_1","call_id":"call_8"},
  {"type":"clock_call_output","id":"ck_2","call_id":"call_8","output":"Ada noon"},
  {"type":"image_generation_call","id":"ig_1","status":"completed","revised_prompt":"a portrait of Ada","result":null}]}`

const responsesProtected = `instructions user metadata.ticket input.0.content input.1.content.0.text
 input.2.content.0.text input.2.content.1.refusal input.3.arguments.who input.3.arguments.id input.4.output
 input.5.output.0.text input.6.input input.7.output input.8.action.query input.8.action.queries.0
 input.9.queries.0 input.9.results.0.filename input.9.results.0.text input.11.arguments.who input.11.output
 input.12.code input.12.outputs.0.logs input.13.action.text input.16.action.commands.0
 input.17.output.0.stdout input.17.output.0.stderr input.18.operation.path input.18.operation.diff
 input.19.output input.20.code input.21.result input.22.arguments.query input.27.arguments.who
 input.28.reason input.29.deadline input.30.current_time input.32.output input.33.revised_prompt`

const responsesKept = `model stream store reasoning.effort reasoning.summary truncation include.0 service_tier
 max_output_tokens text.verbosity text.format.type text.format.name text.format.schema.type
 text.format.schema.title tools.0.type tools.0.name tools.0.description tools.0.parameters.type tool_choice.type
 tool_choice.name
 input.0.role input.1.type input.1.role input.1.content.0.type
 input.2.type input.2.id input.2.role input.2.status input.2.content.0.type input.2.content.1.type
 input.3.type input.3.id input.3.call_id input.3.name input.3.status input.4.type input.4.call_id
 input.5.type input.5.call_id input.5.output.0.type input.6.type input.6.id input.6.call_id input.6.name
 input.7.type input.7.call_id input.8.type input.8.id input.8.status input.8.action.type
 input.9.type input.9.id input.9.status input.9.results.0.file_id input.9.results.0.score
 input.10.type input.10.id input.10.server_label input.10.tools.0.name input.10.tools.0.description
 input.10.tools.0.input_schema.type input.11.type input.11.id input.11.server_label input.11.name
 input.12.type input.12.id input.12.container_id input.12.status input.12.outputs.0.type
 input.13.type input.13.id input.13.call_id input.13.status input.13.action.type
 input.14.type input.14.id input.14.summary.0.type input.14.summary.0.text input.14.encrypted_content
 input.15.type input.15.id input.15.encrypted_content
 input.16.type input.16.id input.16.call_id input.16.status
 input.17.type input.17.call_id input.17.output.0.outcome.type input.17.output.0.outcome.exit_code
 input.18.type input.18.id input.18.call_id input.18.status input.18.operation.type
 input.19.type input.19.call_id input.19.status input.20.type input.20.id input.20.call_id
 input.21.type input.21.id input.21.call_id input.21.status input.22.type input.22.id input.22.call_id
 input.23.type input.23.id input.23.call_id input.23.tools.0.type input.23.tools.0.name
 input.23.tools.0.description input.24.type input.24.role input.24.tools.0.type input.24.tools.0.name
 input.24.tools.0.description input.25.type input.25.id input.26.type
 input.27.type input.27.id input.27.server_label input.27.name
 input.28.type input.28.approval_request_id input.28.approve input.29.type input.29.id input.29.reason
 input.30.type input.30.id input.31.type input.31.id input.31.call_id input.32.type input.32.id
 input.32.call_id input.33.type input.33.id input.33.status input.33.result`

// The reason of an approval response is text; that of a reasoning deadline is one of a list of words.

const maximalEmbeddings = `{"model":"m-1","input":["Ada Verdi","Bruno"],"encoding_format":"float","dimensions":8,
 "user":"anna@example.com"}`

// TestCanaryOfTheRequest is T-2024 for the openai family: every leaf of a maximal body is in one of the two
// lists, and what is not protected is byte for byte.
func TestCanaryOfTheRequest(t *testing.T) {
	for name, c := range map[string]struct{ operation, body, protected, kept string }{
		"chat":                     {openai.OperationChatCompletions, maximalChat, chatProtected, chatKept},
		"responses":                {openai.OperationResponses, maximalResponses, responsesProtected, responsesKept},
		"embeddings":               {openai.OperationEmbeddings, maximalEmbeddings, `input.0 input.1 user`, `model encoding_format dimensions`},
		"embeddings of one string": {openai.OperationEmbeddings, `{"model":"m","input":"Ada"}`, `input`, `model`},
	} {
		t.Run(name, func(t *testing.T) {
			req := families.Parse(t, openai.Adapter(), c.operation, c.body)
			families.Classify(t, []byte(c.body), req, c.protected, c.kept)
			got, err := req.Texts()
			if err != nil {
				t.Fatal(err)
			}
			// A history with each item type passes at its second turn.
			if got.Unreadable != 0 || got.KeptAtProvider {
				t.Errorf("unreadable %d, kept at the provider %t", got.Unreadable, got.KeptAtProvider)
			}
		})
	}
}

// TestKindsOfTexts: arguments are documents, the input of a custom tool is prose.
func TestKindsOfTexts(t *testing.T) {
	req := families.Parse(t, openai.Adapter(), openai.OperationChatCompletions, maximalChat)
	got, err := req.Texts()
	if err != nil {
		t.Fatal(err)
	}
	documents, custom := 0, false
	for _, x := range got.Texts {
		if x.Kind == family.Document {
			documents++
		}
		custom = custom || (x.Value == "find Ada" && x.Kind == family.Prose)
	}
	if documents != 2 || !custom {
		t.Errorf("%d documents, custom input as prose %t", documents, custom)
	}
}

// TestUnreadableAndKept: media and unknown types are unreadable; what the provider holds is told.
func TestUnreadableAndKept(t *testing.T) {
	chatPart := func(part string) string {
		return `{"model":"m","messages":[{"role":"user","content":[` + part + `]}]}`
	}
	input := func(item string) string { return `{"model":"m","input":[` + item + `]}` }
	part := func(p string) string { return input(`{"role":"user","content":[` + p + `]}`) }
	for i, c := range []struct {
		operation, body  string
		unreadable, kept bool
	}{
		{"chat.completions", chatPart(`{"type":"image_url","image_url":{"url":"data:x"}}`), true, false},
		{"chat.completions", chatPart(`{"type":"input_audio","input_audio":{"data":"x","format":"wav"}}`), true, false},
		{"chat.completions", chatPart(`{"type":"file","file":{"file_id":"f"}}`), true, false},
		{"chat.completions", chatPart(`{"type":"hologram","text":"Ada"}`), true, false},
		{"chat.completions", `{"model":"m","messages":[{"role":"assistant","audio":{"id":"audio_1"}}]}`, true, false},
		{"responses", part(`{"type":"input_image","image_url":"data:x"}`), true, false},
		{"responses", part(`{"type":"input_file","file_id":"f"}`), true, false},
		{"responses", part(`{"type":"input_audio","input_audio":{"data":"x"}}`), true, false},
		{"responses", part(`{"type":"input_video_reference","id":"v"}`), true, false},
		{"responses", input(`{"type":"hologram","text":"Ada"}`), true, false},
		{"responses", input(`{"type":"image_generation_call","id":"ig","status":"completed","result":"aGk="}`), true, false},
		{"responses", input(`{"type":"computer_call_output","call_id":"c","output":{"type":"computer_screenshot","image_url":"data:x"}}`), true, false},
		{"responses", input(`{"type":"item_reference","id":"msg_1"}`), false, true},
		{"responses", input(`{"id":"msg_1"}`), false, true},
		{"responses", input(`{"type":null,"id":"msg_1"}`), false, true},
		{"responses", `{"model":"m","previous_response_id":"resp_1","input":"x"}`, false, true},
		{"responses", `{"model":"m","conversation":"conv_1","input":"x"}`, false, true},
		{"responses", `{"model":"m","prompt":{"id":"pmpt_1"},"input":"x"}`, false, true},
	} {
		got, err := families.Parse(t, openai.Adapter(), c.operation, c.body).Texts()
		if err != nil {
			t.Errorf("case %d: %v", i, err)
			continue
		}
		if (got.Unreadable > 0) != c.unreadable || got.KeptAtProvider != c.kept {
			t.Errorf("case %d: unreadable %d, kept %t", i, got.Unreadable, got.KeptAtProvider)
		}
	}
}

// TestNotAStringWhereTextIsExpected: a number, a boolean, an object or an array of integers in the place of a
// text is unreadable, so that tokens already counted never pass.
func TestNotAStringWhereTextIsExpected(t *testing.T) {
	for i, c := range []struct{ operation, body string }{
		{"embeddings", `{"model":"m","input":[1,2,3]}`},
		{"embeddings", `{"model":"m","input":[[1,2],[3]]}`},
		{"embeddings", `{"model":"m","input":["a",[1]]}`},
		{"embeddings", `{"model":"m","input":7}`},
		{"embeddings", `{"model":"m","input":{"text":"a"}}`},
		{"chat.completions", `{"model":"m","messages":[{"role":"user","content":7}]}`},
		{"chat.completions", `{"model":"m","messages":[{"role":"user","content":true}]}`},
		{"chat.completions", `{"model":"m","messages":[{"role":"user","content":[[1,2]]}]}`},
		{"chat.completions", `{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":[1,2]}]}]}`},
		{"chat.completions", `{"model":"m","user":5,"messages":[]}`},
		{"responses", `{"model":"m","input":[1,2]}`},
		{"responses", `{"model":"m","instructions":5,"input":"a"}`},
		{"responses", `{"model":"m","input":[{"type":"function_call_output","call_id":"c","output":12}]}`},
	} {
		got, err := families.Parse(t, openai.Adapter(), c.operation, c.body).Texts()
		if err != nil || got.Unreadable == 0 {
			t.Errorf("case %d is not unreadable (%v)", i, err)
		}
	}
}

// TestNoWayToPassUnseen: T-2024, one case for each way a text could be missed.
func TestNoWayToPassUnseen(t *testing.T) {
	const a, b = "PLANTED-ONE", "PLANTED-TWO"
	user := func(rest string) string {
		return `{"model":"m","messages":[{"role":"user","content":"x"` + rest + `}]}`
	}
	for name, c := range map[string]struct {
		operation, body string
		planted         []string
	}{
		"unknown member of the body":   {"chat.completions", `{"model":"m","messages":[],"zzz":{"deep":[{"er":"` + a + `"}]}}`, []string{a}},
		"unknown member of a message":  {"chat.completions", user(`,"note":"` + a + `"`), []string{a}},
		"nested content":               {"chat.completions", `{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"x","more":[{"type":"text","text":"` + a + `"}]}]}]}`, []string{a}},
		"names of structure elsewhere": {"chat.completions", `{"model":"m","messages":[],"zz":{"model":"` + a + `","role":"` + b + `","type":"` + a + `","id":"` + b + `","call_id":"` + a + `","tools":["` + b + `"]}}`, []string{a, b}},
		"names of structure in a tool": {"responses", `{"model":"m","input":[{"type":"function_call","call_id":"c","name":"f","arguments":"{\"model\":\"` + a + `\",\"tools\":{\"type\":\"` + b + `\"}}"}]}`, []string{a, b}},
		"member twice":                 {"chat.completions", `{"model":"m","messages":[{"role":"user","content":"` + a + `","content":"` + b + `"}]}`, []string{a, b}},
		"type twice":                   {"responses", `{"model":"m","input":[{"type":"reasoning","id":"r","type":"message","role":"user","content":"` + a + `"}]}`, []string{a}},
		"case of a key":                {"chat.completions", `{"model":"m","messages":[{"Role":"` + a + `","CONTENT":"` + b + `"}]}`, []string{a, b}},
		"case of a key of the body":    {"responses", `{"model":"m","input":"x","Instructions":"` + a + `","Tools":["` + b + `"]}`, []string{a, b}},
		"bytes that are not UTF-8":     {"chat.completions", user(`,"note":"` + a + "\xff\xfe" + `"`), []string{a}},
		"escaped key":                  {"chat.completions", user(`,"n\u006fte":"` + a + `"`), []string{a}},
		"escaped value":                {"chat.completions", user(`,"note":"PLANTED\u002dONE"`), []string{a}},
		"arguments that are no JSON":   {"chat.completions", `{"model":"m","messages":[{"role":"assistant","tool_calls":[{"id":"c","type":"function","function":{"name":"f","arguments":"{` + a + `"}}]}]}`, []string{a}},
		"arguments that are an object": {"chat.completions", `{"model":"m","messages":[{"role":"assistant","tool_calls":[{"id":"c","type":"function","function":{"name":"f","arguments":{"who":"` + a + `"}}}]}]}`, []string{a}},
		"a string as a message":        {"chat.completions", `{"model":"m","messages":["` + a + `"]}`, []string{a}},
		"a message that is an array":   {"chat.completions", `{"model":"m","messages":[["` + a + `"]]}`, []string{a}},
		"tools under a message":        {"chat.completions", user(`,"tools":[{"description":"` + a + `"}]`), []string{a}},
		"a key that holds a value":     {"embeddings", `{"model":"m","input":"x","extra":{"v":"` + a + `"}}`, []string{a}},
	} {
		t.Run(name, func(t *testing.T) {
			families.NoLeak(t, openai.Adapter(), families.Operation(t, openai.Adapter(), c.operation), []byte(c.body), c.planted...)
		})
	}
	// A value that a bad byte breaks is none that a detector looks for: the body is refused whole.
	const broken = "PLANTED\xff-ONE"
	for operation, body := range map[string]string{
		"chat.completions": user(`,"note":"` + broken + `"`),
		"responses":        `{"model":"m","input":"` + broken + `"}`,
	} {
		_, err := families.Parse(t, openai.Adapter(), operation, body).Texts()
		if !errors.Is(err, family.ErrNotProtectable) {
			t.Errorf("%s: a value broken by a byte that is not UTF-8 is not refused: %v", operation, err)
		}
	}
}

// TestProtectedBodyKeepsBrackets is T-2023 for the openai family.
func TestProtectedBodyKeepsBrackets(t *testing.T) {
	req := families.Parse(t, openai.Adapter(), "chat.completions", `{"model":"m","messages":[{"role":"user","content":"Ada"}]}`)
	after, err := req.WithTexts([]string{"<NAME_1> & <EMAIL_2>"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(after), `"<NAME_1> & <EMAIL_2>"`) {
		t.Errorf("the brackets are not written as they are: %s", after)
	}
}

// TestWalkReadsWhatJSONReads is T-2025.
func TestWalkReadsWhatJSONReads(t *testing.T) {
	deep := strings.Repeat("[", 9000) + `"deep down"` + strings.Repeat("]", 9000)
	body := `{"model":"m","messages":[{"role":"user","content":"caf\u00e9 \ud83d\ude00 \/ \t \"q\""}],"zz":` + deep + `}`
	var want struct {
		Messages []struct{ Content string }
	}
	if err := json.Unmarshal([]byte(body), &want); err != nil {
		t.Fatal(err)
	}
	got, err := families.Parse(t, openai.Adapter(), "chat.completions", body).Texts()
	if err != nil {
		return // a body refused whole leaks nothing
	}
	found := map[string]bool{}
	for _, x := range got.Texts {
		found[x.Value] = true
	}
	if !found[want.Messages[0].Content] || !found["deep down"] {
		t.Errorf("the walk does not read what encoding/json reads (%d texts)", len(got.Texts))
	}
}

// TestSearchedReasoning: reasoning that can be read is searched and never a text; signed reasoning is neither.
func TestSearchedReasoning(t *testing.T) {
	body := `{"model":"m","input":[{"type":"reasoning","id":"r1","summary":[{"type":"summary_text","text":"READABLE"}]},
	 {"type":"reasoning","id":"r2","encrypted_content":"x","summary":[{"type":"summary_text","text":"SEALED"}]},
	 {"type":"reasoning","id":"r3"}]}`
	got, err := families.Parse(t, openai.Adapter(), "responses", body).Texts()
	if err != nil {
		t.Fatal(err)
	}
	if !got.Reasoning || got.Unreadable != 0 || len(got.Texts) != 0 {
		t.Errorf("reasoning %t, unreadable %d, %d texts", got.Reasoning, got.Unreadable, len(got.Texts))
	}
	all := strings.Join(got.Searched, " ")
	if !strings.Contains(all, "READABLE") || strings.Contains(all, "SEALED") {
		t.Errorf("searched: %d texts", len(got.Searched))
	}
}
