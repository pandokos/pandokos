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
