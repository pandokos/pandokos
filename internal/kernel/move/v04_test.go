package move_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/move"
)

// TestBundleOfV04IsRefusedByName: the manifest that v0.4 wrote (test/fixtures/v0.4/move, written from the code of v0.4
// and never changed) is refused by every command with the way to move the organization.
func TestBundleOfV04IsRefusedByName(t *testing.T) {
	dir := t.TempDir()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "test", "fixtures", "v0.4", "move", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := move.ReadManifest(dir); err == nil || !strings.Contains(err.Error(), "organization-move") {
		t.Errorf("the manifest of v0.4 is read as %v, want a refusal that names organization-move", err)
	}
}
