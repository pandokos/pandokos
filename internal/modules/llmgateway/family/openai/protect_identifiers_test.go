package openai_test

import (
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/openai"
	"github.com/pandokos/pandokos/test/wire/families"
)

// The name of a participant and the identifiers of a caller are searched and told by their member; the name of a
// tool or function is structure.
func TestIdentifiers(t *testing.T) {
	for name, c := range map[string]struct {
		operation, body string
		want            []family.Identifier
	}{
		"chat": {openai.OperationChatCompletions, `{"model":"m","safety_identifier":"a","prompt_cache_key":"b","messages":[
		 {"name":"c","role":"user","content":""},{"role":"assistant","name":"d"},
		 {"role":"tool","name":"lookup","tool_call_id":"1","content":""},{"name":"old","role":"function","content":""}]}`,
			[]family.Identifier{{Member: "safety_identifier", Value: "a"}, {Member: "prompt_cache_key", Value: "b"},
				{Member: "messages[].name", Value: "c"}, {Member: "messages[].name", Value: "d"}}},
		"responses": {openai.OperationResponses, `{"model":"m","prompt_cache_key":"b","input":[{"role":"user","name":"c"},
		 {"type":"function_call","call_id":"1","name":"lookup","arguments":"{}"}]}`,
			[]family.Identifier{{Member: "prompt_cache_key", Value: "b"}, {Member: "input[].name", Value: "c"}}},
	} {
		got, err := families.Parse(t, openai.Adapter(), c.operation, c.body).Texts()
		if err != nil || got.Unreadable != 0 || !slices.Equal(got.Identifiers, c.want) {
			t.Errorf("%s: %d identifiers, %d unreadable, %v", name, len(got.Identifiers), got.Unreadable, err)
		}
	}
}
