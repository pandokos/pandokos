package gateway_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

// What is exported of a history: the words of the conversation and of the tools the caller runs. Reasoning, file
// names, and all of a tool server or of a tool the provider runs are searched and replaced for the provider as any
// text, and are not copied. Every text of these bodies says whether it is exported: kept-N is, gone-N is not.
func TestExportLeavesOutOfTheHistory(t *testing.T) {
	bodies := map[string]string{
		"chat": `{"model":"m-1","said_at_root":"gone-9","models":[{"of_a_model":"kept-5"}],"messages":[
			{"role":"assistant","content":"kept-1","reasoning_text":"gone-10","thinking":"gone-11",
			 "provider_specific_fields":{"thought":"gone-12","more":[{"deep":"gone-13"}]},"reasoning_content":"gone-1","reasoning":"gone-2",
			 "reasoning_details":[{"type":"reasoning.text","text":"gone-3"}],"thinking_blocks":[{"thinking":"gone-4"}],
			 "annotations":[{"type":"url_citation","url_citation":{"url":"gone-5","title":"gone-6"}}],
			 "tool_calls":[{"id":"c","type":"function","function":{"name":"f","arguments":"{\"a\":\"kept-2\"}"}}]},
			{"role":"tool","tool_call_id":"c","content":"kept-3"},
			{"role":"user","content":[{"type":"text","text":"kept-4","note":"gone-14"},{"type":"file","file":{"file_id":"f","filename":"gone-7"}},
			 {"type":"thinking","thinking":"gone-8"}]}]}`,
		"responses": `{"model":"m-1","said_at_root":"gone-25","instructions":"kept-1","input":[
			{"type":"message","role":"user","content":[{"type":"input_text","text":"kept-2"},
			 {"type":"input_file","file_id":"f","filename":"gone-1"}]},
			{"type":"message","role":"assistant","content":[{"type":"output_text","text":"kept-3","annotations":[
			 {"type":"file_citation","file_id":"f","filename":"gone-2"},{"type":"url_citation","url":"gone-3","title":"gone-4"}]}]},
			{"type":"function_call","call_id":"c","name":"f","arguments":"{\"a\":\"kept-4\"}","thought":"gone-26"},
			{"type":"function_call_output","call_id":"c","output":[{"type":"input_text","text":"kept-5"},
			 {"type":"input_file","file_id":"f","filename":"gone-5"}]},
			{"type":"custom_tool_call","call_id":"d","name":"g","input":"kept-6"},
			{"type":"mcp_call","server_label":"s","name":"f","arguments":"{\"a\":\"gone-6\"}","output":"gone-7"},
			{"type":"mcp_list_tools","server_label":"s","tools":[],"error":"gone-8"},
			{"type":"mcp_approval_request","server_label":"s","name":"f","arguments":"{\"a\":\"gone-9\"}"},
			{"type":"mcp_approval_response","approval_request_id":"r","approve":true,"reason":"gone-10"},
			{"type":"web_search_call","action":{"type":"search","query":"gone-11","sources":[{"type":"url","url":"gone-12"}]}},
			{"type":"file_search_call","queries":["gone-13"],"results":[{"file_id":"f","filename":"gone-14","text":"gone-15"}]},
			{"type":"code_interpreter_call","container_id":"k","code":"gone-16","outputs":[{"type":"logs","logs":"gone-17"}]},
			{"type":"shell_call","action":{"commands":["gone-18"]}},
			{"type":"shell_call_output","output":[{"stdout":"gone-19","stderr":"gone-20","outcome":{"type":"timeout"}}]},
			{"type":"program","code":"gone-21","fingerprint":"p"},{"type":"program_output","result":"gone-22"},
			{"type":"reasoning","summary":[{"type":"summary_text","text":"gone-23"}]},
			{"type":"never_heard_of","said":"gone-24"}]}`,
		"messages": `{"model":"m-1","said_at_root":"gone-14","max_tokens":9,"system":"kept-1","messages":[{"role":"assistant","content":[
			{"type":"thinking","thinking":"gone-1"},
			{"type":"text","thought":"gone-15","text":"kept-2","citations":[{"type":"web_search_result_location","cited_text":"gone-2","url":"gone-3","title":"gone-4"}]},
			{"type":"tool_use","id":"t","name":"f","input":{"a":"kept-3"}},
			{"type":"server_tool_use","id":"s","name":"web_search","input":{"query":"gone-5"}},
			{"type":"web_search_tool_result","tool_use_id":"s","content":[{"type":"web_search_result","url":"gone-6","title":"gone-7"}]},
			{"type":"mcp_tool_use","id":"m","name":"f","server_name":"s","input":{"a":"gone-8"}},
			{"type":"mcp_tool_result","tool_use_id":"m","content":[{"type":"text","text":"gone-9"}]},
			{"type":"mcp_tool_result","tool_use_id":"m","content":"gone-10"},
			{"type":"code_execution_tool_result","tool_use_id":"x","content":{"type":"code_execution_result","stdout":"gone-11","stderr":"gone-12","content":[]}}]},
			{"role":"user","content":[{"type":"tool_result","tool_use_id":"t","content":[{"type":"text","text":"kept-4"}]},
			{"type":"document","title":"gone-13","context":"kept-5","source":{"type":"text","media_type":"text/plain","data":"kept-6"}}]}]}`,
	}
	for _, r := range wireRoutes {
		body, ok := bodies[r.protocol]
		if !ok {
			t.Fatalf("no body for %s", r.protocol)
		}
		p, e := &provider{answer: []byte(r.answer("ok"))}, &exporter{}
		port := protecting()
		h := over(t, p, port, exporting(e))
		h.send(t, http.MethodPost, r.path, []byte(body), r.header())
		h.requestLines(t, 1)
		calls := e.exported()
		if len(calls) != 1 {
			t.Fatalf("%s: %d copies", r.protocol, len(calls))
		}
		exported := exportedTexts(calls[0].Request)
		var wrong []string
		for _, word := range words(body, "kept-") {
			if !slices.Contains(words(exported, "kept-"), word) {
				wrong = append(wrong, "missing "+word)
			}
		}
		if gone := words(exported, "gone-"); len(gone) > 0 {
			wrong = append(wrong, "exported "+strings.Join(gone, " "))
		}
		if len(wrong) > 0 {
			t.Errorf("%s: %s", r.protocol, strings.Join(wrong, "; "))
		}
	}
}

// words are the words of s that start with prefix and end with a number.
func words(s, prefix string) []string {
	var out []string
	for _, rest := range strings.Split(s, prefix)[1:] {
		n := 0
		for n < len(rest) && rest[n] >= '0' && rest[n] <= '9' {
			n++
		}
		out = append(out, prefix+rest[:n])
	}
	return out
}
