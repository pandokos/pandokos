package gateway_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/openai"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/test/fixtures"
	"github.com/pandokos/pandokos/test/testutil"
)

const (
	openaiChatRoute      = "/openai/v1/chat/completions"
	openaiResponsesRoute = "/openai/v1/responses"
	openaiEmbeddings     = "/openai/v1/embeddings"
	otherModel           = "synthetic-other-model-name" // no target: in "model" it is refused with model_not_allowed
	inlineBeta           = "inline-tools-2026-09-15"
)

// familyHeader is the header of an authenticated call of a path, with the values of Anthropic-Beta.
func familyHeader(path string, beta ...string) http.Header {
	if strings.HasPrefix(path, "/openai/") {
		return http.Header{"Authorization": {"Bearer " + testKey}, "Content-Type": {"application/json"}}
	}
	h := anthropicHdr()
	if len(beta) > 0 {
		h["Anthropic-Beta"] = beta
	}
	return h
}

// inlineTool is a request body whose conversation defines a tool that names a model.
func inlineTool(block string) string {
	return `{"model":"fake-basic","max_tokens":16,"messages":[{"role":"user","content":[` + block + `]}]}`
}

const inlineAddition = `{"type":"tool_addition","tool":{"type":"tool_definition","definition":` +
	`{"type":"advisor_20260301","name":"advisor","model":"` + otherModel + `"}}}`

// TestOtherModelMemberIsRefused: the model of a call is the one that is checked, limited and priced, so a
// request that names another one in a listed member is refused before the model check, the reservation, the
// credential and any call upstream.
func TestOtherModelMemberIsRefused(t *testing.T) {
	t.Parallel()
	msg := `"messages":[{"role":"user","content":"` + fixtures.CanaryPrompt + `"}]`
	cases := []struct {
		name, path, body, member string
		beta                     []string
	}{
		{"fallbacks list", anthropicRoute, `{"model":"fake-basic","max_tokens":16,"fallbacks":[{"model":"` + otherModel + `"}],` + msg + `}`,
			"fallbacks", []string{"server-side-fallback-2026-07-01"}},
		{"fallbacks default", anthropicRoute, `{"model":"fake-basic","max_tokens":16,"fallbacks":"default",` + msg + `}`,
			"fallbacks", []string{"server-side-fallback-2026-07-01"}},
		{"advisor tool", anthropicRoute,
			`{"model":"fake-basic","max_tokens":16,"tools":[{"type":"advisor_20260301","name":"advisor","model":"` + otherModel + `"}],` + msg + `}`,
			"tools[].model", []string{"advisor-tool-2026-03-01"}},
		{"tool defined inline", anthropicRoute, inlineTool(inlineAddition), "messages[].content[].tool.definition.model",
			[]string{inlineBeta}},
		{"tool defined in the system prompt", anthropicRoute,
			`{"model":"fake-basic","max_tokens":16,"system":[{"type":"tool_definition","definition":{"model":"` + otherModel + `"}}],` + msg + `}`,
			"messages[].content[].tool.definition.model", []string{inlineBeta}},
		{"token counting", countRoute, `{"model":"fake-basic","fallbacks":"default",` + msg + `}`, "fallbacks", nil},
		{"a stream", anthropicRoute, `{"model":"fake-basic","max_tokens":16,"stream":true,"fallbacks":"default",` + msg + `}`, "fallbacks", nil},
		{"chat models", openaiChatRoute, `{"model":"fake-basic","models":["` + otherModel + `"],` + msg + `}`, "models", nil},
		{"chat fallbacks, a stream", openaiChatRoute, `{"model":"fake-basic","stream":true,"fallbacks":["` + otherModel + `"],` + msg + `}`,
			"fallbacks", nil},
		{"responses models", openaiResponsesRoute, `{"model":"fake-basic","input":"hi","models":["` + otherModel + `"]}`, "models", nil},
		{"chat preset", openaiChatRoute, `{"model":"fake-basic","preset":"@preset/` + otherModel + `",` + msg + `}`, "preset", nil},
		{"chat gateway options", openaiChatRoute,
			`{"model":"fake-basic","providerOptions":{"gateway":{"models":["` + otherModel + `"]}},` + msg + `}`, "providerOptions.gateway.models", nil},
		{"chat tool of a router", openaiChatRoute,
			`{"model":"fake-basic","tools":[{"type":"openrouter:advisor","parameters":{"model":"` + otherModel + `"}}],` + msg + `}`, "tools[].parameters.model", nil},
		{"responses tool in the input", openaiResponsesRoute,
			`{"model":"fake-basic","input":[{"type":"additional_tools","tools":[{"type":"openrouter:fusion","parameters":{"analysis_models":["` + otherModel + `"]}}]}]}`,
			"input[].tools[].parameters.analysis_models", nil},
		{"messages models", anthropicRoute, `{"model":"fake-basic","max_tokens":16,"models":["` + otherModel + `"],` + msg + `}`, "models", nil},
		{"messages gateway options", anthropicRoute,
			`{"model":"fake-basic","max_tokens":16,"providerOptions":{"gateway":{"models":["` + otherModel + `"]}},` + msg + `}`, "providerOptions.gateway.models", nil},
		{"embeddings fallbacks", openaiEmbeddings, `{"model":"fake-basic","input":"hi","fallbacks":["` + otherModel + `"]}`, "fallbacks", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			lim := testutil.NewStaticLimits()
			h := newFamilies(t, func(o *gateway.Options) { o.Limits = lim })
			got := h.send(t, http.MethodPost, c.path, []byte(c.body), familyHeader(c.path, c.beta...))
			if got.status != 400 || got.header.Get(family.HeaderError) != string(family.CodeInvalidRequest) ||
				got.header.Get("Content-Type") != "application/json" {
				t.Fatalf("status %d, %s %q, body %s", got.status, family.HeaderError, got.header.Get(family.HeaderError), got.body)
			}
			var body struct {
				Type  string
				Error struct{ Type, Code, Message string }
			}
			if err := json.Unmarshal(got.body, &body); err != nil {
				t.Fatal(err)
			}
			if want := family.CodeInvalidRequest.Message() + " The member is " + c.member + "."; body.Error.Message != want {
				t.Errorf("message %q, want %q", body.Error.Message, want)
			}
			if strings.HasPrefix(c.path, "/openai/") {
				if body.Error.Type != "pandokos_error" || body.Error.Code != "invalid_request" {
					t.Errorf("not the shape of the family: %s", got.body)
				}
			} else if body.Type != "error" || body.Error.Type != "invalid_request_error" {
				t.Errorf("not the shape of the family: %s", got.body)
			}
			line := h.awaitOutcome(t, "pandokos_error")
			if line["invalid_reason"] != "other_model" || line["error_code"] != "invalid_request" {
				t.Errorf("line: %v", line)
			}
			rec := h.records(t, 1)[0]
			if rec.Model != "" || rec.UpstreamModel != "" {
				t.Errorf("the record names a model: %q %q", rec.Model, rec.UpstreamModel)
			}
			if n := len(h.up.Requests()); n != 0 {
				t.Errorf("the provider received %d requests", n)
			}
			if n := h.cat.Resolves.Load(); n != 0 {
				t.Errorf("the model was resolved")
			}
			if n := len(lim.Calls()); n != 0 {
				t.Errorf("%d calls to the limits", n)
			}
			if n := len(h.creds.Calls()); n != 0 {
				t.Errorf("a credential was opened")
			}
			testutil.AssertNoCanary(t, "the response", got.dump())
			testutil.AssertNoCanary(t, "the logs", h.logs.String())
			testutil.AssertAbsent(t, "the response", got.dump(), otherModel)
			testutil.AssertAbsent(t, "the logs", h.logs.String(), otherModel)
		})
	}
}

// openaiToolPlaces are the places of the other family, written here and not read from the product: a place that leaves its
// list is noticed.
var openaiToolPlaces = []string{
	"tools[]",
	"tool_choice.tools[]",
	"tool_choice.allowed_tools.tools[]",
	"input[].tools[]",
	"input[].tools.add[].definition",
	"input[].tools.replace[].definition",
}

// anthropicToolPlaces are the places where the request types of the provider let a tool be defined, and the value of
// Anthropic-Beta that each needs. The check of that family goes into every block, so it holds no list of its own.
var anthropicToolPlaces = []struct{ place, beta, named string }{
	{"tools[]", "", "tools[].model"},
	{"messages[].content[].tool.definition", inlineBeta, "messages[].content[].tool.definition.model"},
	{"messages[].content[].tool_changes[].tool.definition", inlineBeta, "messages[].content[].tool.definition.model"},
	{"messages[].content[].tool_changes[].tool.definition", "compact-2026-09-04", "messages[].content[].tool.definition.model"},
}

// toolAt is a request body with the tool at the place.
func toolAt(place, tool string) string {
	names := strings.Split(place, ".")
	for i := len(names) - 1; i >= 0; i-- {
		name, list := strings.CutSuffix(names[i], "[]")
		if list {
			tool = `[` + tool + `]`
		}
		tool = `"` + name + `":` + tool
		if i > 0 {
			tool = `{` + tool + `}`
		}
	}
	return `{"model":"fake-basic","max_tokens":16,` + tool + `}`
}

// TestToolPlaces: at every place where a tool may be defined or listed, one that names another model is refused and
// one that names none is forwarded as it came.
func TestToolPlaces(t *testing.T) {
	t.Parallel()
	if got, want := slices.Sorted(slices.Values(openai.ToolPlaces)), slices.Sorted(slices.Values(openaiToolPlaces)); !slices.Equal(got, want) {
		t.Errorf("the product looks for a tool at %v, want %v", got, want)
	}
	type call struct{ path, place, beta, named string }
	var calls []call
	for _, place := range openaiToolPlaces {
		calls = append(calls, call{openaiResponsesRoute, place, "", place + ".model"})
		if !strings.HasPrefix(place, "input") {
			calls = append(calls, call{openaiChatRoute, place, "", place + ".model"})
		}
	}
	for _, p := range anthropicToolPlaces {
		calls = append(calls, call{anthropicRoute, p.place, p.beta, p.named}, call{countRoute, p.place, p.beta, p.named})
	}
	for _, c := range calls {
		t.Run(c.path+" "+c.place+" "+c.beta, func(t *testing.T) {
			header := familyHeader(c.path)
			if c.beta != "" {
				header = familyHeader(c.path, c.beta)
			}
			h := newFamilies(t, nil)
			got := h.send(t, http.MethodPost, c.path, []byte(toolAt(c.place, `{"type":"some_tool","name":"t","model":"`+otherModel+`"}`)), header)
			if got.status != 400 || !strings.Contains(string(got.body), " The member is "+c.named+".") || len(h.up.Requests()) != 0 {
				t.Errorf("status %d, %d requests upstream: %s", got.status, len(h.up.Requests()), got.body)
			}

			h = newFamilies(t, nil)
			body := toolAt(c.place, `{"type":"some_tool","name":"t"}`)
			got = h.send(t, http.MethodPost, c.path, []byte(body), header)
			if reqs := h.up.Requests(); got.status != 200 || len(reqs) != 1 || string(reqs[0].Body) != body {
				t.Errorf("status %d, %d requests upstream: %s", got.status, len(reqs), got.body)
			}
		})
	}
}

// TestOtherModelMemberUnsetIsForwarded: a member that names no other model does not stop a call, and the
// body reaches the provider as it came.
func TestOtherModelMemberUnsetIsForwarded(t *testing.T) {
	t.Parallel()
	msg := `"messages":[{"role":"user","content":"hi"}]`
	cases := []struct {
		name, path, body string
		beta             []string
	}{
		{"null", anthropicRoute, `{"model":"fake-basic","max_tokens":16,"fallbacks":null,"tools":[{"name":"t","model":null}],` + msg + `}`, nil},
		{"null openai", openaiChatRoute, `{"model":"fake-basic","models":null,"fallbacks":null,` + msg + `}`, nil},
		{"inline definition without the beta", anthropicRoute, inlineTool(inlineAddition), []string{"advisor-tool-2026-03-01"}},
		// The image tool is one the provider runs: it is forwarded, and the guide states that scope.
		{"a tool of the openai family with a model", openaiResponsesRoute,
			`{"model":"fake-basic","input":"hi","tools":[{"type":"image_generation","model":"` + otherModel + `"}]}`, nil},
		{"a function with a property named model", openaiResponsesRoute,
			`{"model":"fake-basic","input":"hi","tools":[{"type":"function","name":"f","parameters":{"type":"object","properties":{"model":{"type":"string"}}}}]}`, nil},
		{"moderation model", openaiResponsesRoute, `{"model":"fake-basic","input":"hi","moderation":{"model":"` + otherModel + `"}}`, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newFamilies(t, nil)
			got := h.send(t, http.MethodPost, c.path, []byte(c.body), familyHeader(c.path, c.beta...))
			reqs := h.up.Requests()
			if got.status != 200 || len(reqs) != 1 {
				t.Fatalf("status %d, %d requests upstream: %s", got.status, len(reqs), got.body)
			}
			if !bytes.Equal(reqs[0].Body, []byte(c.body)) {
				t.Errorf("forwarded %s", reqs[0].Body)
			}
		})
	}
}

// TestOtherModelRefusedBeforeProtection: the refusal comes before the policy of personal data is asked, so
// an exempt model cannot be the way to another one and no exemption is recorded.
func TestOtherModelRefusedBeforeProtection(t *testing.T) {
	t.Parallel()
	p, port := &provider{}, protecting()
	port.state = gateway.ProtectionExemptModel
	h := over(t, p, port, nil)
	for _, body := range []string{
		`{"model":"m-1","max_tokens":1,"tools":[{"type":"advisor_20260301","name":"advisor","model":"other"}],"messages":[]}`,
		`{"model":"m-1","max_tokens":1,"fallbacks":[{"model":"other"}],"messages":[]}`,
	} {
		got := h.send(t, http.MethodPost, wireRoutes[2].path, []byte(body), wireRoutes[2].header())
		if got.status != 400 {
			t.Errorf("status %d", got.status)
		}
	}
	port.mu.Lock()
	defer port.mu.Unlock()
	if len(port.calls) != 0 || len(p.received()) != 0 {
		t.Errorf("the port was asked %d times, the provider %d", len(port.calls), len(p.received()))
	}
}
