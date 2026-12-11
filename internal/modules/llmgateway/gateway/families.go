package gateway

import (
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/anthropic"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/openai"
)

// Families returns a new map of the adapters this build serves, by family name.
func Families() map[string]family.Adapter {
	return map[string]family.Adapter{
		anthropic.Name: anthropic.Adapter(),
		openai.Name:    openai.Adapter(),
	}
}
