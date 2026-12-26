package anthropic

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
)

// The places of the request bodies where a text is read, and which of them are not exported with a call. A member
// that a table gains shows here: whether its text may leave the installation is decided with it.
var textRows = map[string]string{
	"messages": `
.content_policy_fallbacks (not exported)
.context_window_fallback_dict (not exported)
.context_window_fallbacks (not exported)
.extra_body.fallbacks (not exported)
.extra_body.model (not exported)
.extra_body.models (not exported)
.messages[].content
.messages[].content{advisor_tool_result} (not exported)
.messages[].content{bash_code_execution_tool_result} (not exported)
.messages[].content{browser_state} (not exported)
.messages[].content{code_execution_tool_result} (not exported)
.messages[].content{document}.context
.messages[].content{document}.source
.messages[].content{document}.source{content}.content (as above)
.messages[].content{document}.source{text}.data
.messages[].content{document}.title (not exported)
.messages[].content{mcp_tool_result} (not exported)
.messages[].content{mcp_tool_use} (not exported)
.messages[].content{search_result}.content (as above)
.messages[].content{search_result}.source
.messages[].content{search_result}.title
.messages[].content{server_tool_use} (not exported)
.messages[].content{text_editor_code_execution_tool_result} (not exported)
.messages[].content{text}.citations (not exported)
.messages[].content{text}.text
.messages[].content{tool_addition}.tool (as above)
.messages[].content{tool_removal}.tool (as above)
.messages[].content{tool_result}.content (as above)
.messages[].content{tool_search_tool_result} (not exported)
.messages[].content{tool_use}.input
.messages[].content{web_fetch_tool_result} (not exported)
.messages[].content{web_search_tool_result} (not exported)
.metadata.*
.models (not exported)
.plugins[].analysis_models (not exported)
.plugins[].model (not exported)
.preset (not exported)
.providerOptions.gateway.models (not exported)
.router_settings_override.content_policy_fallbacks (not exported)
.router_settings_override.context_window_fallbacks (not exported)
.router_settings_override.fallbacks (not exported)
.stop_sequences
.system
.system{advisor_tool_result} (not exported)
.system{bash_code_execution_tool_result} (not exported)
.system{browser_state} (not exported)
.system{code_execution_tool_result} (not exported)
.system{document}.context
.system{document}.source
.system{document}.source{content}.content (as above)
.system{document}.source{text}.data
.system{document}.title (not exported)
.system{mcp_tool_result} (not exported)
.system{mcp_tool_use} (not exported)
.system{search_result}.content (as above)
.system{search_result}.source
.system{search_result}.title
.system{server_tool_use} (not exported)
.system{text_editor_code_execution_tool_result} (not exported)
.system{text}.citations (not exported)
.system{text}.text
.system{tool_addition}.tool (as above)
.system{tool_removal}.tool (as above)
.system{tool_result}.content (as above)
.system{tool_search_tool_result} (not exported)
.system{tool_use}.input
.system{web_fetch_tool_result} (not exported)
.system{web_search_tool_result} (not exported)
.thread
.user_config (not exported)
`,
}

func TestEveryTextRowIsDecided(t *testing.T) {
	for op, table := range requestTables {
		want := textRows["messages"]
		got, rows := table.TextRows(), strings.Split(strings.Trim(want, "\n"), "\n")
		if !slices.Equal(got, rows) {
			t.Errorf("%s: the places of text are\n%s", op, strings.Join(got, "\n"))
		}
	}
}

// The request is refused before the table is read; the rows that say other models may answer are the second line.
func TestTableSaysOtherModels(t *testing.T) {
	for _, path := range OtherModelMembers {
		body := bodyWith(path, `[{"model":"n"}]`)
		read, err := requestTables[OperationMessages].Read([]byte(body))
		if !errors.Is(err, family.ErrNotProtectable) && !read.Fallbacks {
			t.Errorf("%s: other models %v (%v)", body, read.Fallbacks, err)
		}
	}
}

// Every type of the tables, and every member of it that can hold blocks, is on the way of the reading that looks
// for tools with a model; the arguments of a tool are not.
func TestToolsAreLookedForInEveryBlock(t *testing.T) {
	const definition = `{"type":"tool_definition","definition":{"model":"n"}}`
	refused := func(block string) bool {
		_, err := parseOperation(OperationMessages, []byte(`{"model":"m","messages":[{"content":[`+block+`]}]}`), true)
		return family.InvalidMember(err) == InlineToolModel
	}
	places, arguments := requestTables[OperationMessages].BlockMembers()
	if len(places) < 15 || len(arguments) < 3 {
		t.Fatalf("the table names %v and %v", places, arguments)
	}
	for _, p := range places {
		if block := `{"type":"` + p.Type + `","` + p.Member + `":[` + definition + `]}`; !refused(block) {
			t.Errorf("%s is accepted", block)
		}
	}
	for _, p := range arguments {
		if block := `{"type":"` + p.Type + `","` + p.Member + `":` + definition + `}`; refused(block) {
			t.Errorf("%s is refused", block)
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
