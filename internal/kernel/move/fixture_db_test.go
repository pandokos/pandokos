package move_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/topology"
)

// cell is one cell of a move: a migrated database with its own key-encryption key, a transfer user, and the
// World that makes real tenants in it (wrapped data keys and sealed secrets only a real key provider makes).
type cell struct {
	w        *topology.World
	user, pw string
	pwFile   string
}

// newCell makes a cell of the bin shared by the tests of the package. No process runs.
func newCell(t *testing.T) *cell {
	t.Helper()
	w := topology.New(t)
	c := &cell{w: w}
	var file string
	c.user, file = dbtest.TransferUser(t, w.DB)
	c.pwFile, c.pw = file, fixture.ReadTrim(file)
	w.Inst.Canaries.Add(c.pw)
	return c
}

// target is the Target of the cell for the transfer user.
func (c *cell) target(name string, pin tenant.Pin) move.Target {
	return move.Target{
		Conn: store.ConnOptions{Host: c.w.DB.Host, Port: c.w.DB.Port, Database: c.w.DB.Name, User: c.user,
			Password: secret.New(c.pw), TLSMode: "disable"},
		CellName: name, Pin: pin,
	}
}

// bundleText is every file of the bundle as text.
func bundleText(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		rel, _ := filepath.Rel(dir, path)
		out[filepath.ToSlash(rel)] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

var _ = instance.Build

func sha256Hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func refusal(t *testing.T, err error) *move.Refusal {
	t.Helper()
	var r *move.Refusal
	if !errors.As(err, &r) {
		t.Fatalf("the error is %v, want a refusal (exit 3)", err)
	}
	return r
}

func joined(r *move.Refusal) string { return strings.Join(r.Reasons, "\n") }
