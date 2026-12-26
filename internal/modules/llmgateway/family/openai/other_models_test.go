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

func TestOtherModelMembersAccepted(t *testing.T) {
	a := openai.Adapter()
	for _, body := range []string{
		`{"model":"m","models":null,"fallbacks":null}`,
		`{"model":"m","tools":[{"type":"image_generation","model":"n"}]}`,
		`{"model":"m","moderation":{"model":"n"}}`,
		`{"model":"m","input":[{"type":"additional_tools","tools":[{"type":"image_generation","model":"n"}]}]}`,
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
