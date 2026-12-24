package anthropic_test

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/anthropic"
	"github.com/pandokos/pandokos/test/wire/families"
)

// The paths below which all is structure, and the objects whose keys the caller chooses: written by hand.
const (
	definitions = `tools tool_choice mcp_servers container messages.2.content.14.tools`
	freeKeys    = `metadata messages.2.content.3.input messages.2.content.4.input messages.2.content.11.input`
)

func TestRandomBodies(t *testing.T) {
	body := strings.Replace(maximal, "%s", `"max_tokens":100,"stream":false,`, 1)
	families.Random(t, anthropic.Adapter(), "messages", body,
		families.Structure{Leaves: kept + " max_tokens stream", Definitions: definitions, Keys: freeKeys})
}
