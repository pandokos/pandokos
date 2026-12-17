//go:build legacytenantmove

// The helpers of the tests of a tenant-move that part C3 to C6 ports to an organization (the tag is never set until then).

package move_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/topology"
)

// exportTo exports the tenant of the cell into a new bundle directory and returns it.
func (c *cell) exportTo(t *testing.T, tn *topology.Tenant) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "bundle")
	if _, err := move.Export(context.Background(), move.ExportOptions{Parts: moveParts(), Target: c.target("source", tenant.Pin{}),
		Tenant: tn.UUID, OutDir: dir, Version: "test"}); err != nil {
		t.Fatalf("export: %v", err)
	}
	return dir
}

// moved exports, re-wraps and imports: the whole way to a destination cell, and returns the bundle.
func moved(t *testing.T, src, dst *cell, tn *topology.Tenant) string {
	t.Helper()
	dir := src.exportTo(t, tn)
	dst.rewrapTo(t, src, dir)
	if _, err := dst.importFrom(t, dir, false); err != nil {
		t.Fatalf("import: %v", err)
	}
	return dir
}
