package openai_test

import (
	"bytes"
	"errors"
	"net/http"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/openai"
)

var everyOperation = []string{openai.OperationChatCompletions, openai.OperationResponses, openai.OperationEmbeddings}

func TestOtherModelMembers(t *testing.T) {
	for _, c := range []struct{ name, members, member string }{
		{"models", `"models":["n"]`, "models"},
		{"an empty list", `"models":[]`, "models"},
		{"fallbacks", `"fallbacks":[{"model":"n"}]`, "fallbacks"},
		{"a word", `"fallbacks":"default"`, "fallbacks"},
		{"null then a list", `"models":null,"models":["n"]`, "models"},
		{"a list then null", `"models":["n"],"models":null`, "models"},
		{"capitalised", `"Models":["n"]`, "models"},
		{"upper case", `"FALLBACKS":["n"]`, "fallbacks"},
		{"escaped", `"mod\u0065ls":["n"]`, "models"},
		{"long s", `"model\u017f":["n"]`, "models"},
		{"kelvin sign", `"fallbac\u212as":["n"]`, "fallbacks"},
		{"a preset", `"preset":"@preset/n"`, "preset"},
		{"for a long context", `"context_window_fallbacks":[{"m":["n"]}]`, "context_window_fallbacks"},
		{"for a long context, a map", `"context_window_fallback_dict":{"m":"n"}`, "context_window_fallback_dict"},
		{"for a refused content", `"content_policy_fallbacks":[{"m":["n"]}]`, "content_policy_fallbacks"},
		{"a list of models of the caller", `"user_config":{"model_list":[{"model_name":"m","litellm_params":{"model":"n"}}]}`, "user_config"},
		{"settings of a router", `"router_settings_override":{"timeout":1,"fallbacks":[{"m":["n"]}]}`, "router_settings_override.fallbacks"},
		{"settings of a router, long context", `"router_settings_override":{"context_window_fallbacks":[{"m":["n"]}]}`,
			"router_settings_override.context_window_fallbacks"},
		{"settings of a router, refused content", `"router_settings_override":{"content_policy_fallbacks":[{"m":["n"]}]}`,
			"router_settings_override.content_policy_fallbacks"},
		{"options of a gateway", `"providerOptions":{"gateway":{"order":["a"],"models":["n"]}}`, "providerOptions.gateway.models"},
		{"a model in an extra body", `"extra_body":{"model":"n"}`, "extra_body.model"},
		{"models in an extra body", `"extra_body":{"models":["n"]}`, "extra_body.models"},
		{"fallbacks in an extra body", `"extra_body":{"fallbacks":["n"]}`, "extra_body.fallbacks"},
		{"an object twice", `"extra_body":{"models":["n"]},"extra_body":{}`, "extra_body.models"},
		{"an object twice, the second", `"providerOptions":null,"providerOptions":{"gateway":{},"gateway":{"models":null,"models":["n"]}}`,
			"providerOptions.gateway.models"},
		{"a plugin with a model", `"plugins":[{"id":"web"},{"id":"fusion","model":"n"}]`, "plugins[].model"},
		{"a plugin with several models", `"plugins":[{"id":"fusion","Analysis_Models":["n"]}]`, "plugins[].analysis_models"},
		{"a tool with a model", `"tools":[{"type":"function","name":"f"},{"type":"some_future_tool","model":"n"}]`, "tools[].model"},
		{"an advisor", `"tools":[{"type":"openrouter:advisor","parameters":{"name":"a","model":"n"}}]`, "tools[].parameters.model"},
		{"a subagent, its type last", `"tools":[{"parameters":{"model":"n"},"type":"openrouter:subagent"}]`, "tools[].parameters.model"},
		{"several models", `"tools":[{"type":"openrouter:fusion","parameters":{"analysis_models":["n"]}}]`, "tools[].parameters.analysis_models"},
		{"a tool of a tool", `"tools":[{"type":"openrouter:subagent","parameters":{"tools":[{"type":"openrouter:advisor","parameters":{"model":"n"}}]}}]`,
			"tools[].parameters.model"},
		{"a tool of a group", `"tools":[{"type":"namespace","tools":[{"type":"openrouter:advisor","parameters":{"model":"n"}}]}]`, "tools[].parameters.model"},
		{"two types, the first a function", `"tools":[{"type":"function","type":"openrouter:advisor","parameters":{"model":"n"}}]`, "tools[].parameters.model"},
		{"two types, the last a function", `"tools":[{"type":"openrouter:advisor","type":"function","parameters":{"model":"n"}}]`, "tools[].parameters.model"},
		{"two types, one an image tool", `"tools":[{"type":"image_generation","Type":"openrouter:advisor","parameters":{"model":"n"}}]`, "tools[].parameters.model"},
		{"an image tool, the model that writes the SVG", `"tools":[{"type":"image_generation","svg":{"model":"n"}}]`, "tools[].svg.model"},
		{"an image tool with both models, its type last", `"tools":[{"model":"i","SVG":{"reasoning":{},"Model":"n"},"type":"image_generation"}]`, "tools[].svg.model"},
		{"two svg, null last", `"tools":[{"type":"image_generation","svg":{"model":"n"},"svg":null}]`, "tools[].svg.model"},
		{"two parameters, null last", `"tools":[{"type":"openrouter:advisor","parameters":{"model":"n"},"parameters":null}]`, "tools[].parameters.model"},
		{"two models, null last", `"tools":[{"type":"openrouter:advisor","parameters":{"model":"n","model":null}}]`, "tools[].parameters.model"},
		{"two tools members", `"tools":[{"type":"openrouter:advisor","parameters":{"model":"n"}}],"tools":[]`, "tools[].parameters.model"},
		{"other case and escapes", `"Tools":[{"Type":"openrouter:advisor","Param\u0065ters":{"MODEL":"n"}}]`, "tools[].parameters.model"},
		{"an object in another case", `"PROVIDEROPTIONS":{"Gateway":{"mod\u0065ls":["n"]}}`, "providerOptions.gateway.models"},
	} {
		t.Run(c.name, func(t *testing.T) {
			body := []byte(`{"model":"m",` + c.members + `}`)
			for _, op := range everyOperation {
				r, err := openai.ParseOperation(op, body)
				if err == nil || r != nil {
					t.Errorf("%s: %s accepted", op, body)
					continue
				}
				if !errors.Is(err, family.ErrInvalidRequest) || family.InvalidReason(err) != "other_model" || family.InvalidMember(err) != c.member {
					t.Errorf("%s: %s: reason %q, member %q", op, body, family.InvalidReason(err), family.InvalidMember(err))
				}
			}
		})
	}
}

// A tool can also be defined in the input of the responses operation.
func TestOtherModelOfAToolInTheInput(t *testing.T) {
	for body, member := range map[string]string{
		`{"model":"m","input":["x",{"role":"user","content":"hi"},{"type":"additional_tools","tools":[{"type":"openrouter:advisor","parameters":{"model":"n"}}]}]}`: "input[].tools[].parameters.model",
		`{"model":"m","input":[{"type":"tool_search_output","tools":[{"type":"some_future_tool","model":"n"}]}]}`:                                                   "input[].tools[].model",
		`{"model":"m","input":[{"type":"additional_tools","tools":[{"type":"image_generation","svg":{"model":"n"}}]}]}`:                                             "input[].tools[].svg.model",
	} {
		if _, err := openai.ParseOperation(openai.OperationResponses, []byte(body)); family.InvalidMember(err) != member {
			t.Errorf("%s: %v, member %q, want %q", body, err, family.InvalidMember(err), member)
		}
	}
}

func TestOtherModelMembersAccepted(t *testing.T) {
	a := openai.Adapter()
	for _, body := range []string{
		`{"model":"m","models":null,"fallbacks":null}`,
		`{"model":"m","tools":[{"type":"image_generation","model":"n"}]}`,
		// The schema of a function, in the shape of each operation, is content, and so is what a custom tool holds.
		`{"model":"m","tools":[{"type":"function","name":"f","parameters":{"type":"object","properties":{"model":{"type":"string"}},"required":["model"]}}]}`,
		`{"model":"m","tools":[{"type":"function","function":{"name":"f","parameters":{"type":"object","properties":{"model":{},"analysis_models":{}}}}}]}`,
		`{"model":"m","tools":[{"type":"function","name":"f","parameters":{"model":"n","tools":[{"type":"x","model":"n"}]}}]}`,
		`{"model":"m","tools":[{"type":"namespace","name":"g","tools":[{"type":"function","name":"f","parameters":{"model":"n"}}]}]}`,
		`{"model":"m","tools":[{"type":"custom","name":"c","format":{"model":"n"}}]}`,
		`{"model":"m","functions":[{"name":"f","parameters":{"model":"n"}}]}`,
		`{"model":"m","tools":[{"type":"openrouter:advisor"},{"type":"openrouter:web_search","parameters":{"model":null,"max_results":3}}]}`,
		`{"model":"m","tools":[{"type":"openrouter:image_generation","parameters":{"model":"n"}}]}`,
		`{"model":"m","tools":["x",{"name":"no type","model":"n"},null,3]}`,
		`{"model":"m","tools":{"type":"x","model":"n"},"plugins":{"model":"n"}}`,
		`{"model":"m","input":[{"type":"mcp_list_tools","tools":[{"name":"t","input_schema":{"properties":{"model":{}}}}]}]}`,
		`{"model":"m","input":[{"type":"function_call","name":"f","arguments":"{\"tools\":[{\"type\":\"x\",\"model\":\"n\"}]}"}]}`,
		`{"model":"m","moderation":{"model":"n"}}`,
		`{"model":"m","input":[{"type":"additional_tools","tools":[{"type":"image_generation","model":"n"}]}]}`,
		`{"model":"m","tools":[{"type":"image_generation","svg":{"model":null,"reasoning":{"effort":"low"}}},{"type":"image_generation","svg":null}]}`,
		`{"model":"m","tools":[{"type":"function","name":"f","svg":{"model":"n"}}]}`,
		`{"model":"m","metadata":{"models":"n","fallbacks":"n"}}`,
		`{"model":"m","preset":null,"context_window_fallbacks":null,"context_window_fallback_dict":null,"content_policy_fallbacks":null,"user_config":null}`,
		`{"model":"m","router_settings_override":{"fallbacks":null,"num_retries":2},"extra_body":{"models":null,"top_k":1}}`,
		`{"model":"m","providerOptions":{"gateway":{"models":null,"order":["a"]},"models":["n"]}}`,
		`{"model":"m","providerOptions":"x","router_settings_override":[],"extra_body":null}`,
		`{"model":"m","route":"fallback","provider":{"allow_fallbacks":true,"order":["a"]},"plugins":[{"id":"web"}]}`,
	} {
		for _, op := range a.Operations() {
			r, err := a.ParseRequest(op, []byte(body), http.Header{"Openai-Beta": {"responses_multi_agent=v1"}})
			if err != nil {
				t.Errorf("%s: %s: %s", op.Name, body, family.InvalidReason(err))
				continue
			}
			if out, _ := r.Prepare(family.Preparation{}); !bytes.Equal(out, []byte(body)) {
				t.Errorf("%s: %s changed to %s", op.Name, body, out)
			}
		}
	}
}
