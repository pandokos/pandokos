package openai

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
)

// The places of the request bodies where a text is read, and which of them are not exported with a call. A member
// that a table gains shows here: whether its text may leave the installation is decided with it.
var textRows = map[string]string{
	"chat.completions": `
.content_policy_fallbacks (not exported)
.context_window_fallback_dict (not exported)
.context_window_fallbacks (not exported)
.extra_body.fallbacks (not exported)
.extra_body.model (not exported)
.extra_body.models (not exported)
.fallbacks (not exported)
.logit_bias.*
.messages[].annotations (not exported)
.messages[].content
.messages[].content{file}.file.filename (not exported)
.messages[].content{refusal}.refusal
.messages[].content{text}.text
.messages[].function_call.arguments
.messages[].reasoning (not exported)
.messages[].reasoning_content (not exported)
.messages[].reasoning_details (not exported)
.messages[].refusal
.messages[].thinking_blocks (not exported)
.messages[].tool_calls[]
.messages[].tool_calls[]{custom}.custom.input
.messages[].tool_calls[]{function}.function.arguments
.metadata.*
.models (not exported)
.plugins[].analysis_models (not exported)
.plugins[].model (not exported)
.prediction.content
.prediction.content{file}.file.filename (not exported)
.prediction.content{refusal}.refusal
.prediction.content{text}.text
.preset (not exported)
.providerOptions.gateway.models (not exported)
.router_settings_override.content_policy_fallbacks (not exported)
.router_settings_override.context_window_fallbacks (not exported)
.router_settings_override.fallbacks (not exported)
.safety_identifier
.stop
.user
.user_config (not exported)
`,
	"embeddings": `
.input
.user
`,
	"responses": `
.content_policy_fallbacks (not exported)
.context_window_fallback_dict (not exported)
.context_window_fallbacks (not exported)
.extra_body.fallbacks (not exported)
.extra_body.model (not exported)
.extra_body.models (not exported)
.fallbacks (not exported)
.input
.input{apply_patch_call_output}.output
.input{apply_patch_call}.operation
.input{apply_patch_call}.operation{create_file}.diff
.input{apply_patch_call}.operation{create_file}.path
.input{apply_patch_call}.operation{delete_file}.diff
.input{apply_patch_call}.operation{delete_file}.path
.input{apply_patch_call}.operation{update_file}.diff
.input{apply_patch_call}.operation{update_file}.path
.input{clock_call_output}.output
.input{clock_call_output}.output{input_file}.filename (not exported)
.input{clock_call_output}.output{input_text}.text
.input{clock_call_output}.output{output_text}.annotations (not exported)
.input{clock_call_output}.output{output_text}.logprobs
.input{clock_call_output}.output{output_text}.text
.input{clock_call_output}.output{refusal}.refusal
.input{code_interpreter_call} (not exported)
.input{computer_call_output}.output
.input{computer_call}.action
.input{computer_call}.actions[]
.input{computer_call}.actions[]{keypress}.keys
.input{computer_call}.actions[]{type}.text
.input{computer_call}.action{keypress}.keys
.input{computer_call}.action{type}.text
.input{current_time_reminder}.current_time
.input{custom_tool_call_output}.output
.input{custom_tool_call_output}.output{input_file}.filename (not exported)
.input{custom_tool_call_output}.output{input_text}.text
.input{custom_tool_call_output}.output{output_text}.annotations (not exported)
.input{custom_tool_call_output}.output{output_text}.logprobs
.input{custom_tool_call_output}.output{output_text}.text
.input{custom_tool_call_output}.output{refusal}.refusal
.input{custom_tool_call}.input
.input{file_search_call} (not exported)
.input{function_call_output}.output
.input{function_call_output}.output{input_file}.filename (not exported)
.input{function_call_output}.output{input_text}.text
.input{function_call_output}.output{output_text}.annotations (not exported)
.input{function_call_output}.output{output_text}.logprobs
.input{function_call_output}.output{output_text}.text
.input{function_call_output}.output{refusal}.refusal
.input{function_call}.arguments
.input{image_generation_call} (not exported)
.input{mcp_approval_request} (not exported)
.input{mcp_approval_response} (not exported)
.input{mcp_call} (not exported)
.input{mcp_list_tools} (not exported)
.input{message}.content
.input{message}.content{input_file}.filename (not exported)
.input{message}.content{input_text}.text
.input{message}.content{output_text}.annotations (not exported)
.input{message}.content{output_text}.logprobs
.input{message}.content{output_text}.text
.input{message}.content{refusal}.refusal
.input{program_output} (not exported)
.input{program} (not exported)
.input{reasoning_deadline}.deadline
.input{shell_call_output} (not exported)
.input{shell_call} (not exported)
.input{tool_search_call} (not exported)
.input{tool_search_output} (not exported)
.input{video_metadata_call_output} (not exported)
.input{video_metadata_call} (not exported)
.input{video_read_call_output} (not exported)
.input{video_read_call} (not exported)
.input{web_search_call} (not exported)
.instructions
.metadata.*
.models (not exported)
.plugins[].analysis_models (not exported)
.plugins[].model (not exported)
.preset (not exported)
.providerOptions.gateway.models (not exported)
.router_settings_override.content_policy_fallbacks (not exported)
.router_settings_override.context_window_fallbacks (not exported)
.router_settings_override.fallbacks (not exported)
.safety_identifier
.user
.user_config (not exported)
`,
}

func TestEveryTextRowIsDecided(t *testing.T) {
	for op, table := range requestTables {
		want := textRows[op]
		got, rows := table.TextRows(), strings.Split(strings.Trim(want, "\n"), "\n")
		if !slices.Equal(got, rows) {
			t.Errorf("%s: the places of text are\n%s", op, strings.Join(got, "\n"))
		}
	}
}

// A member that a table does not know is protected as text and not exported.
func TestUnknownMemberIsProtectedAndNotExported(t *testing.T) {
	read, err := requestTables[OperationChatCompletions].Read([]byte(`{"messages":[{"role":"user","content":"a","thought":{"of":["b"]}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, x := range read.Texts {
		got = append(got, x.Value+" "+strconv.FormatBool(x.NotExported))
	}
	if want := []string{"a false", "b true"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

// The request is refused before the table is read; the rows that say other models may answer are the second line.
// A name that is not one of a member, as with capitals, is refused by the table itself.
func TestTableSaysOtherModels(t *testing.T) {
	for _, path := range OtherModelMembers {
		body := bodyWith(path, `["n"]`)
		for _, op := range []string{OperationChatCompletions, OperationResponses} {
			read, err := requestTables[op].Read([]byte(body))
			if !errors.Is(err, family.ErrNotProtectable) && !read.Fallbacks {
				t.Errorf("%s: %s: other models %v (%v)", op, body, read.Fallbacks, err)
			}
		}
	}
}

// bodyWith is a body with value at the path, where a dot goes into an object and [] into the elements of an array.
func bodyWith(path, value string) string {
	names := strings.Split(path, ".")
	for _, name := range slices.Backward(names) {
		if list, ok := strings.CutSuffix(name, "[]"); ok {
			name, value = list, "["+value+"]"
		}
		value = `{"` + name + `":` + value + `}`
	}
	return `{"model":"m",` + value[1:]
}
