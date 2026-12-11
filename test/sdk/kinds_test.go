package sdk

import (
	"slices"

	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
	"github.com/pandokos/pandokos/internal/modules/llmgateway"
)

// exportKinds are the kinds of the tenant export of the product: the kernel's and llm-gateway's.
func exportKinds() []tenantexport.Kind {
	return slices.Concat(tenantexport.Kinds, llmgateway.New(llmgateway.Options{}).ExportKinds())
}
