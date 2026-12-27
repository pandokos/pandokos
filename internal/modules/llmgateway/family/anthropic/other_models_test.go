package anthropic_test

import (
	"bytes"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/anthropic"
)

const (
	topMember    = "fallbacks"
	toolMember   = "tools[].model"
	inlineMember = "messages[].content[].tool.definition.model"
)

func parse(t *testing.T, op, body string, beta ...string) (family.Request, error) {
	t.Helper()
	h := http.Header{}
	for _, v := range beta {
		h.Add("Anthropic-Beta", v)
	}
	a := anthropic.Adapter()
	return a.ParseRequest(opNamed(t, a, op), []byte(body), h)
}

func wantRefused(t *testing.T, body, member string, beta ...string) {
	t.Helper()
	for _, op := range operations {
		r, err := parse(t, op, body, beta...)
		if err == nil || r != nil {
			t.Errorf("%s: %s %q accepted", op, body, beta)
			continue
		}
		if !errors.Is(err, family.ErrInvalidRequest) || family.InvalidReason(err) != "other_model" || family.InvalidMember(err) != member {
			t.Errorf("%s: %s: reason %q, member %q, want other_model and %q", op, body, family.InvalidReason(err), family.InvalidMember(err), member)
		}
	}
}

func wantAccepted(t *testing.T, body string, beta ...string) {
	t.Helper()
	for _, op := range operations {
		r, err := parse(t, op, body, beta...)
		if err != nil {
			t.Errorf("%s: %s %q: %s %s", op, body, beta, family.InvalidReason(err), family.InvalidMember(err))
			continue
		}
		if out, _ := r.Prepare(family.Preparation{}); !bytes.Equal(out, []byte(body)) {
			t.Errorf("%s: %s changed to %s", op, body, out)
		}
	}
}

func TestOtherModelMembers(t *testing.T) {
	for _, c := range []struct{ name, members, member string }{
		{"a list", `"fallbacks":[{"model":"n"}]`, topMember},
		{"the word default", `"fallbacks":"default"`, topMember},
		{"an empty list", `"fallbacks":[]`, topMember},
		{"an object", `"fallbacks":{}`, topMember},
		{"false", `"fallbacks":false`, topMember},
		{"null then a list", `"fallbacks":null,"fallbacks":[{"model":"n"}]`, topMember},
		{"a list then null", `"fallbacks":[{"model":"n"}],"fallbacks":null`, topMember},
		{"capitalised", `"Fallbacks":"default"`, topMember},
		{"upper case", `"FALLBACKS":"default"`, topMember},
		{"escaped", `"fall\u0062acks":"default"`, topMember},
		{"long s", `"fallback\u017f":"default"`, topMember},
		{"kelvin sign", `"fallbac\u212as":"default"`, topMember},
		{"models", `"models":["n"]`, "models"},
		{"an empty list of models", `"models":[]`, "models"},
		{"models with a long s", `"model\u017f":["n"]`, "models"},
		{"a preset", `"preset":"@preset/n"`, "preset"},
		{"for a long context", `"context_window_fallbacks":[{"m":["n"]}]`, "context_window_fallbacks"},
		{"for a refused content", `"content_policy_fallbacks":[{"m":["n"]}]`, "content_policy_fallbacks"},
		{"a list of models of the caller", `"user_config":{"model_list":[]}`, "user_config"},
		{"settings of a router", `"router_settings_override":{"fallbacks":[{"m":["n"]}]}`, "router_settings_override.fallbacks"},
		{"options of a gateway", `"providerOptions":{"gateway":{"order":["a"],"models":["n"]}}`, "providerOptions.gateway.models"},
		{"options of a gateway in another case, twice", `"PROVIDEROPTIONS":{"Gateway":{"mod\u0065ls":["n"]}},"providerOptions":null`,
			"providerOptions.gateway.models"},
		{"a model in an extra body", `"extra_body":{"model":"n"}`, "extra_body.model"},
		{"a plugin with a model", `"plugins":[{"id":"web"},{"id":"fusion","model":"n"}]`, "plugins[].model"},
		{"a plugin with several models", `"plugins":[{"id":"fusion","analysis_models":["n"]}]`, "plugins[].analysis_models"},
		{"a tool with a model", `"tools":[{"name":"t"},{"type":"advisor_20260301","model":"n"}]`, toolMember},
		{"a tool of no known type", `"tools":[{"type":"some_future_tool","model":7}]`, toolMember},
		{"two tools members, the model in the first", `"tools":[{"model":"n"}],"tools":[]`, toolMember},
		{"two model members of a tool, null last", `"tools":[{"model":"n","model":null}]`, toolMember},
		{"two model members of a tool, null first", `"tools":[{"model":null,"model":"n"}]`, toolMember},
		{"Tools", `"Tools":[{"model":"n"}]`, toolMember},
		{"tools with a long s", `"tool\u017f":[{"model":"n"}]`, toolMember},
		{"Model in a tool", `"tools":[{"Model":"n"}]`, toolMember},
		{"model escaped in a tool", `"tools":[{"mod\u0065l":"n"}]`, toolMember},
		{"after a string element", `"tools":["x",{"model":"n"}]`, toolMember},
	} {
		t.Run(c.name, func(t *testing.T) { wantRefused(t, `{"model":"m",`+c.members+`,"messages":[]}`, c.member) })
	}
}

func TestOtherModelMembersAccepted(t *testing.T) {
	for _, c := range []struct{ name, members string }{
		{"fallbacks null", `"fallbacks":null`},
		{"a tool with a null model", `"tools":[{"model":null}]`},
		{"a property named model in a schema", `"tools":[{"name":"t","input_schema":{"type":"object","properties":{"model":{"type":"string"}}}}]`},
		{"a model in the input of a tool_use block", `"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"i","name":"t","input":{"model":"n"}}]}]`},
		{"a fallback block", `"messages":[{"role":"assistant","content":[{"type":"fallback","from":{"model":"n"},"to":{"model":"m"}}]}]`},
		{"tools that is not an array", `"tools":{"model":"n"}`},
		{"a string in tools", `"tools":["model"]`},
		{"a fallback credit token", `"fallback_credit_token":"t"`},
		{"null", `"models":null,"preset":null,"user_config":null,"extra_body":null,"providerOptions":{"gateway":{"models":null,"order":["a"]}}`},
		{"a plugin without a model", `"plugins":[{"id":"web","model":null}],"provider":{"order":["a"]},"route":"fallback"`},
		{"other places of the names", `"metadata":{"models":"n"},"providerOptions":{"models":["n"]},"plugins":{"model":"n"}`},
	} {
		t.Run(c.name, func(t *testing.T) { wantAccepted(t, `{"model":"m",`+c.members+`}`) })
	}
}

func TestToolDefinedInline(t *testing.T) {
	definition := `{"type":"tool_definition","definition":{"type":"advisor_20260301","name":"a","model":"n"}}`
	addition := `{"type":"tool_addition","tool":` + definition + `}`
	body := func(content string) string {
		return `{"model":"m","messages":[{"role":"user","content":"a text"},{"role":"system","content":[{"type":"text","text":"x"},` + content + `]}]}`
	}
	bodies := map[string]string{
		"an added tool":                 body(addition),
		"a change kept by a compaction": body(`{"type":"compaction","content":"x","tool_changes":[{"type":"tool_removal"},` + addition + `]}`),
		"other case and escapes":        `{"model":"m","Messages":[{"Content":[{"Tool":{"Definition":{"mod\u0065l":"n"}}}]}]}`,
		"duplicates":                    `{"model":"m","messages":[{"content":[` + addition + `],"content":"x"}],"messages":null}`,
	}
	betas := map[string][]string{
		"alone":              {"inline-tools-2026-09-15"},
		"in a list":          {"advisor-tool-2026-03-01, inline-tools-2026-09-15 ,x"},
		"in a second header": {"advisor-tool-2026-03-01", "inline-tools-2026-09-15"},
		"another case":       {"Inline-Tools-2027-01-01"},
		"of a compaction":    {"compact-2026-09-04"},
	}
	for name, b := range bodies {
		t.Run(name, func(t *testing.T) {
			for _, beta := range betas {
				wantRefused(t, b, inlineMember, beta...)
			}
			// Without the beta a tool cannot be defined in the conversation, and the conversation is not walked.
			wantAccepted(t, b)
			wantAccepted(t, b, "advisor-tool-2026-03-01")
			wantAccepted(t, b, "x-inline-tools-2026-09-15")
		})
	}
	for _, b := range []string{
		body(`{"type":"tool_addition","tool":{"type":"tool_reference","name":"t"}}`),
		body(`{"type":"tool_use","id":"i","name":"t","input":{"model":"n","tool":{"definition":{"model":"n"}}}}`),
		body(`{"type":"tool_addition","tool":{"type":"tool_definition","definition":{"name":"t","model":null}}}`),
		`{"model":"m","messages":"none"}`,
		`{"model":"m","messages":[1,"x",{"content":[1,"y",{"tool":"t","tool_changes":{}}]}]}`,
	} {
		wantAccepted(t, b, "inline-tools-2026-09-15")
	}
}

// Every place where the conversation or the system prompt can hold a block is looked at, whatever holds it.
func TestToolDefinedInAnyBlock(t *testing.T) {
	const tool = `{"type":"advisor_20260301","name":"a","model":"n"}`
	const beta = "inline-tools-2026-09-15"
	for name, block := range map[string]string{
		"a definition alone":                `{"type":"tool_definition","definition":` + tool + `}`,
		"a definition under tool":           `{"type":"tool_definition","name":"a","tool":` + tool + `}`,
		"an addition of a tool":             `{"type":"tool_addition","tool":` + tool + `}`,
		"an addition of an array":           `{"type":"tool_addition","tool":[{"type":"tool_reference","name":"t"},{"type":"tool_definition","definition":` + tool + `}]}`,
		"an array of arrays":                `{"type":"tool_addition","tool":[[` + tool + `]]}`,
		"an array of definitions":           `{"type":"tool_definition","definition":[` + tool + `]}`,
		"a definition in a definition":      `{"type":"tool_definition","definition":{"tool":{"definition":` + tool + `}}}`,
		"a model that is not a string":      `{"type":"tool_definition","definition":{"model":{}}}`,
		"null and then a model":             `{"type":"tool_definition","definition":{"model":null,"model":"n"}}`,
		"a model and then null":             `{"type":"tool_definition","definition":{"model":"n","model":null}}`,
		"white space, escapes, other case":  "{ \"d\\u0065finition\" : [ 1 , \"x\\\"y\" , { \"a\" : null , \"MODEL\" :\n7 } ] }",
		"a schema first":                    `{"type":"tool_definition","definition":{"input_schema":{"properties":{"model":{}}},"model":"n"}}`,
		"a member of a tool that has input": `{"type":"tool_use","input":{"q":[]},"tool":` + tool + `}`,
	} {
		t.Run(name, func(t *testing.T) {
			for place, body := range map[string]string{
				"messages":                 `"messages":[{"role":"user","content":[` + block + `]}]`,
				"content as an object":     `"messages":[{"role":"user","content":` + block + `}]`,
				"system":                   `"system":[{"type":"text","text":"x"},` + block + `]`,
				"system, in other case":    `"System":[` + block + `]`,
				"a tool result":            `"messages":[{"role":"user","content":[{"type":"tool_result","tool_use_id":"i","content":[` + block + `]}]}]`,
				"a search result":          `"messages":[{"role":"user","content":[{"type":"search_result","content":[` + block + `]}]}]`,
				"a document":               `"messages":[{"role":"user","content":[{"type":"document","source":{"type":"content","content":[` + block + `]}}]}]`,
				"a document of a system":   `"system":[{"type":"document","source":{"type":"content","content":[` + block + `]}}]`,
				"a fetched page":           `"messages":[{"role":"assistant","content":[{"type":"web_fetch_tool_result","content":{"type":"web_fetch_result","content":` + block + `}}]}]`,
				"the change of a summary":  `"messages":[{"role":"assistant","content":[{"type":"compaction","content":"x","tool_changes":[` + block + `]}]}]`,
				"a block of no known type": `"messages":[{"role":"user","content":[{"type":"some_future_block","blocks":[` + block + `]}]}]`,
			} {
				b := `{"model":"m",` + body + `}`
				if _, err := parse(t, anthropic.OperationMessages, b); err != nil {
					t.Errorf("%s: refused without the beta: %v", place, err)
				}
				wantRefused(t, b, inlineMember, beta)
			}
		})
	}
	for name, block := range map[string]string{
		"the input of a tool call":        `{"type":"tool_use","id":"i","name":"t","input":{"tool":{"model":"n"},"definition":{"model":"n"}}}`,
		"the input of a server tool":      `{"type":"server_tool_use","id":"i","name":"t","input":{"tool":{"model":"n"}}}`,
		"the schema of a defined tool":    `{"type":"tool_definition","definition":{"name":"t","input_schema":{"properties":{"model":{},"tool":{"model":{}},"definition":{"model":{}}}}}}`,
		"the examples of a defined tool":  `{"type":"tool_definition","definition":{"name":"t","input_examples":[{"tool":{"model":"n"}}]}}`,
		"the tools that a server listed":  `{"type":"mcp_tool_listing","mcp_server_name":"s","tools":[{"name":"t","input_schema":{"properties":{"tool":{"model":"n"}}}}]}`,
		"a tool named model of a toolset": `{"type":"tool_addition","tool":{"type":"tool_definition","definition":{"type":"mcp_toolset","configs":{"model":{"enabled":true}}}}}`,
		"a fallback block":                `{"type":"fallback","from":{"model":"n"},"to":{"model":"m"}}`,
		"a text that looks like a tool":   `{"type":"text","text":"{\"tool\":{\"model\":\"n\"}}"}`,
		"a model of null":                 `{"type":"tool_addition","tool":[{"type":"tool_definition","definition":{"model": null }}]}`,
		"a reference":                     `{"type":"tool_addition","tool":{"type":"tool_reference","name":"model"}}`,
		"values that are no object":       `{"type":"tool_definition","definition":"model","tool":["model",1,true,null,-1.5e3,[],{}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			wantAccepted(t, `{"model":"m","system":[`+block+`],"messages":[{"role":"user","content":[`+block+`,{"type":"tool_result","content":[`+block+`]}]}]}`, beta)
		})
	}
}

// Reading the conversation costs its length once, whatever the depth.
func TestToolsOfADeepConversation(t *testing.T) {
	const depth = 4000
	long := strings.Repeat("x", 1<<20)
	body := `{"model":"m","messages":` + strings.Repeat(`[{"content":`, depth) + `"` + long + `"` + strings.Repeat(`}]`, depth) + `}`
	start := time.Now()
	wantAccepted(t, body, "inline-tools-2026-09-15")
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("read in %v", d)
	}
}
