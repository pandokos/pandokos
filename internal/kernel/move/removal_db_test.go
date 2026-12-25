package move_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// linked is the number of the organization's tenants that the cell links to it.
func (c *cell) linked(t *testing.T, org *orgSet) int {
	t.Helper()
	n := 0
	for _, tn := range org.Tenants {
		n += c.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid AND organization_id = $2::uuid`,
			tn.ID, org.ID.String())
	}
	return n
}

// editFile changes a file of the organization in the bundle and writes the manifest with the new rows and digest, so
// that only what the file says is wrong.
func editFile(t *testing.T, dir, table string, edit func([]byte) []byte) {
	t.Helper()
	m, _, err := move.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(m.Organization.Files, func(f move.File) bool { return f.Table == table })
	if i < 0 {
		t.Fatalf("the manifest names no file of %s", table)
	}
	path := filepath.Join(dir, filepath.FromSlash(m.Organization.Files[i].File))
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	b = edit(b)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	m.Organization.Files[i].Rows, m.Organization.Files[i].SHA256 = int64(bytes.Count(b, []byte("\n"))), hex.EncodeToString(sum[:])
	if _, err := move.WriteManifest(dir, m); err != nil {
		t.Fatal(err)
	}
}

// TestOrganizationMoveAfterTheRemoval is T-2110: an organization goes from one database of schema 46 to another and
// every tenant keeps its link; a bundle whose ledger ends at schema 44 is refused; a bundle that lacks the link of a
// tenant is refused and writes nothing, although the import runs with the triggers off.
func TestOrganizationMoveAfterTheRemoval(t *testing.T) {
	src := newCell(t)
	org := src.organization(t, "rm-a", "rm-b")
	pristine := src.exportOrganization(t, org)
	bundle := func(t *testing.T) (*cell, string) {
		t.Helper()
		dst := newCell(t)
		dst.w.DB.CompleteUpgrade(t)
		dir := copyDir(t, pristine)
		dst.rewrapTo(t, src, dir)
		return dst, dir
	}

	t.Run("round trip", func(t *testing.T) {
		dst, dir := bundle(t)
		if _, err := dst.importOrganization(t, dir, tenant.Pin{}); err != nil {
			t.Fatal(err)
		}
		for name, c := range map[string]*cell{"source": src, "destination": dst} {
			if v := c.w.DB.Count(t, `SELECT max(version)::int FROM pandokos.schema_migration`); v != 46 {
				t.Errorf("the %s is at schema %d, want 46", name, v)
			}
		}
		if got := dst.linked(t, org); got != len(org.Tenants) {
			t.Errorf("%d of %d imported tenants have their link", got, len(org.Tenants))
		}
		if n := dst.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.tenant t
			WHERE NOT EXISTS (SELECT 1 FROM pandokos.organization_tenant l WHERE l.tenant_id = t.id)`); n != 0 {
			t.Errorf("%d tenants of the destination have no organization", n)
		}
		back := filepath.Join(t.TempDir(), "back")
		if _, err := move.Export(context.Background(), dst.exportOptions(org, back)); err != nil {
			t.Fatalf("export from the destination: %v", err)
		}
	})
	t.Run("a bundle of schema 44", func(t *testing.T) {
		dst, dir := bundle(t)
		m, _, err := move.ReadManifest(dir)
		if err != nil {
			t.Fatal(err)
		}
		m.Source.Schema = slices.DeleteFunc(m.Source.Schema, func(r move.LedgerRow) bool { return r.Version > 44 })
		if _, err := move.WriteManifest(dir, m); err != nil {
			t.Fatal(err)
		}
		_, err = dst.importOrganization(t, dir, tenant.Pin{})
		if r := refusal(t, err); !strings.Contains(joined(r), "schema differs") {
			t.Errorf("the refusal %q does not say that the schema differs", joined(r))
		}
		if n := dst.rowsOf(t, org); n != 0 {
			t.Errorf("a refused import left %d rows", n)
		}
	})
	t.Run("a tenant without its link", func(t *testing.T) {
		dst, dir := bundle(t)
		lost := org.Tenants[1]
		editFile(t, dir, "organization_tenant", func(b []byte) []byte {
			var out []byte
			for _, l := range bytes.SplitAfter(b, []byte("\n")) {
				if !bytes.Contains(l, []byte(lost.ID)) {
					out = append(out, l...)
				}
			}
			if len(out) == len(b) {
				t.Fatalf("the file holds no link of %s", lost.ID)
			}
			return out
		})
		_, err := dst.importOrganization(t, dir, tenant.Pin{})
		r := refusal(t, err)
		for _, want := range []string{lost.ID, "has no link to the organization"} {
			if !strings.Contains(joined(r), want) {
				t.Errorf("the refusal %q does not say %q", joined(r), want)
			}
		}
		if n := dst.rowsOf(t, org); n != 0 {
			t.Errorf("a refused import left %d rows", n)
		}
		if _, err := os.Stat(filepath.Join(dir, "receipt.json")); err == nil {
			t.Error("a refused import wrote a receipt")
		}
	})
}
