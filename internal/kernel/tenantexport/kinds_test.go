package tenantexport_test

import (
	"slices"

	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
	"github.com/pandokos/pandokos/internal/modules/llmgateway"
)

// allKinds are the kinds of the product, the kernel's and llm-gateway's, in the order of the files.
func allKinds() []tenantexport.Kind {
	kinds := slices.Concat(tenantexport.Kinds, llmgateway.New(llmgateway.Options{}).ExportKinds())
	slices.SortFunc(kinds, func(a, b tenantexport.Kind) int { return a.Order - b.Order })
	return kinds
}
