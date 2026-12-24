package sdk

import (
	"slices"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
)

// exportKinds are the kinds that every tenant export of the product writes: none that needs an option.
func exportKinds() []tenantexport.Kind {
	return slices.DeleteFunc(slices.Concat(tenantexport.Kinds, binaryExportKinds()), func(k tenantexport.Kind) bool { return k.Option != "" })
}

// binaryExportKinds are the export kinds of the modules of the binary.
func binaryExportKinds() (out []tenantexport.Kind) {
	for _, m := range composition.Declared() {
		out = append(out, m.ExportKinds()...)
	}
	return out
}
