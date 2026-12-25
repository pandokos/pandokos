package anthropic

import (
	"slices"
	"strings"
	"testing"
)

// The places of the request bodies where a text is read, and which of them are not exported with a call. A member
// that a table gains shows here: whether its text may leave the installation is decided with it.
var textRows = map[string]string{
	"messages": `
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
	for _, member := range []string{`"fallbacks":[{"model":"n"}]`} {
		read, err := requestTables[OperationMessages].Read([]byte(`{"model":"m",` + member + `}`))
		if err != nil || !read.Fallbacks {
			t.Errorf("%s: other models %v (%v)", member, read.Fallbacks, err)
		}
	}
}
