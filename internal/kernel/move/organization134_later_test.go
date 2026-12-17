package move_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/move"
)

// exportOrganization exports the organization into a new bundle directory and returns it.
func (c *cell) exportOrganization(t *testing.T, org *orgSet) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "bundle")
	if _, err := move.Export(context.Background(), c.exportOptions(org, dir)); err != nil {
		t.Fatalf("export: %v", err)
	}
	return dir
}

// importOrganization imports the bundle into the cell, with the cell's provider, pinned as given.
// movedOrganization exports, re-wraps and imports: the whole way to a destination cell, and returns the bundle.
// rowsOf counts the rows of the organization and of its tenants in the cell: the organization, its link rows, its
// tenants and their service accounts, virtual keys and audit rows.
