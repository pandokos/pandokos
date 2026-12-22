package sdk

import (
	"slices"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
)

// exportKinds are the kinds of the tenant export of the product: the kernel's and llm-gateway's.
func exportKinds() []tenantexport.Kind {
	return slices.Concat(tenantexport.Kinds, binaryExportKinds())
}

// binaryExportKinds are the export kinds of the modules of the binary.
func binaryExportKinds() (out []tenantexport.Kind) {
	for _, m := range composition.Declared() {
		out = append(out, m.ExportKinds()...)
	}
	return out
}
