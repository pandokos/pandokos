package tenantexport_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
	"github.com/pandokos/pandokos/internal/modules/llmgateway"
)

// allKinds are the kinds of the product, the kernel's and llm-gateway's, in the order of the files.
func allKinds() []tenantexport.Kind {
	kinds := slices.Concat(tenantexport.Kinds, binaryExportKinds())
	slices.SortFunc(kinds, func(a, b tenantexport.Kind) int { return a.Order - b.Order })
	return kinds
}

// always are the kinds that every export writes.
func always() []tenantexport.Kind {
	return slices.DeleteFunc(allKinds(), func(k tenantexport.Kind) bool { return k.Option != "" })
}

// TestWriteFailsClosed: v0.4 always wrote its sixteen files; an empty list of kinds, or one that lacks a kind of
// the kernel, is refused before anything is written, not exported as a valid-looking bundle of fewer files.
func TestWriteFailsClosed(t *testing.T) {
	t.Parallel()
	var withoutAudit []tenantexport.Kind
	for _, k := range allKinds() {
		if k.Name != "audit_event" {
			withoutAudit = append(withoutAudit, k)
		}
	}
	// "the gateway's alone" takes the gateway itself: the case is a list without the kernel's kinds.
	for name, kinds := range map[string][]tenantexport.Kind{"no kinds": nil, "no audit log": withoutAudit, "the gateway's alone": llmgateway.New(llmgateway.Options{}).ExportKinds()} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(t.TempDir(), "export")
			if _, err := tenantexport.Write(context.Background(), nil, tenantID, dir, tenantexport.Options{Kinds: kinds}); err == nil {
				t.Fatal("the export was written with an incomplete list of kinds")
			}
			for _, p := range []string{dir, dir + ".partial"} {
				if _, err := os.Lstat(p); err == nil {
					t.Errorf("%s exists after the refusal", p)
				}
			}
		})
	}
}

// binaryExportKinds are the export kinds of the modules of the binary.
func binaryExportKinds() (out []tenantexport.Kind) {
	for _, m := range composition.Declared() {
		out = append(out, m.ExportKinds()...)
	}
	return out
}
