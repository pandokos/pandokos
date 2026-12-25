package anthropic_test

import (
	"bytes"
	"errors"
	"net/http"
	"testing"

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
		{"models", `"models":["n"]`},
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
