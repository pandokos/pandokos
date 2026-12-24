package gateway

import (
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/anthropic"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/openai"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/sse"
)

// Families returns a new map of the adapters this build serves, by family name.
func Families() map[string]family.Adapter {
	return map[string]family.Adapter{
		anthropic.Name: anthropic.Adapter(),
		openai.Name:    openai.Adapter(),
	}
}

// exportFraming cuts the events of a stream for the copy of its answer.
type exportFraming struct{ sse.Framing }

func newExportFraming() family.EventFraming {
	return &exportFraming{sse.Framing{Max: family.MaxRestoredEventBytes}}
}

func (f *exportFraming) Data(ev []byte) []byte     { return sse.Data(ev) }
func (f *exportFraming) Copy() family.EventFraming { return &exportFraming{f.CopyFraming()} }
