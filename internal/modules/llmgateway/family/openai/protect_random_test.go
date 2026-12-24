package openai_test

import (
	"testing"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/openai"
	"github.com/pandokos/pandokos/test/wire/families"
)

// The paths below which all is structure, and the objects whose keys the caller chooses: written by hand.
func TestRandomBodies(t *testing.T) {
	for name, c := range map[string]struct {
		operation, body string
		structure       families.Structure
	}{
		"chat": {openai.OperationChatCompletions, maximalChat, families.Structure{
			Leaves:      chatKept + ` web_search_options.user_location.type`,
			Definitions: `tools tool_choice functions function_call response_format audio.voice`,
			Keys:        `metadata messages.3.tool_calls.0.function.arguments messages.6.function_call.arguments`,
		}},
		"responses": {openai.OperationResponses, maximalResponses, families.Structure{
			Leaves:      responsesKept,
			Definitions: `tools tool_choice text.format input.10.tools input.23.tools input.24.tools`,
			Keys: `metadata input.3.arguments input.11.arguments input.22.arguments input.27.arguments
			 input.9.results.0.attributes`,
		}},
		"embeddings": {openai.OperationEmbeddings, maximalEmbeddings, families.Structure{
			Leaves: `model encoding_format dimensions`,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			families.Random(t, openai.Adapter(), c.operation, c.body, c.structure)
		})
	}
}
