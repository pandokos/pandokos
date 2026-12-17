//go:build legacytenantmove

// The test of a tenant-move through the key service that part C4 ports to an organization (the tag is never set until then).

package transit

import (
	"context"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	tenantpkg "github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fixture"
)

func wrappedKeys(t *testing.T, dir string) (versions []string, wrapped [][]byte, vers []int32) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "tables", "tenant_data_key.copy"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		fields := strings.Split(line, "\t")
		n, _ := strconv.Atoi(fields[2])
		vers = append(vers, int32(n))
		versions = append(versions, fields[3])
		for _, f := range fields {
			if strings.HasPrefix(f, `\\x`) {
				raw, err := hex.DecodeString(strings.TrimPrefix(f, `\\x`))
				if err != nil {
					t.Fatal(err)
				}
				wrapped = append(wrapped, raw)
			}
		}
	}
	return versions, wrapped, vers
}

// TestRewrapAcrossKeyServices is T-1303: a bundle exported from a cell whose key is local is re-wrapped for a
// cell whose key is a transit key, and one exported from a transit key of a mount is re-wrapped for another
// mount: each data key unwraps at the destination's provider to the key the source's provider unwraps, and
// the version it is wrapped under is the destination's.
func TestRewrapAcrossKeyServices(t *testing.T) {
	for name, fromTransit := range map[string]bool{"local to transit": false, "transit to transit, two mounts": true} {
		t.Run(name, func(t *testing.T) {
			target := newDoubleTarget(t)
			src := newTransitCell(t, target, fromTransit)
			dst := newTransitCell(t, target, true)
			tn := src.tenant(t, "across")

			user, pwFile := dbtest.TransferUser(t, src.w.DB)
			dir := filepath.Join(t.TempDir(), "bundle")
			conn := store.ConnOptions{Host: src.w.DB.Host, Port: src.w.DB.Port, Database: src.w.DB.Name, User: user,
				Password: secret.New(fixture.ReadTrim(pwFile)), TLSMode: "disable"}
			if _, err := move.Export(context.Background(), move.ExportOptions{
				Target: move.Target{Conn: conn, CellName: "source", Pin: tenantpkg.Pin{}}, Tenant: tn.UUID, OutDir: dir, Version: "test"}); err != nil {
				t.Fatalf("export: %v", err)
			}
			_, srcWrapped, srcVers := wrappedKeys(t, dir)
			if len(srcWrapped) == 0 {
				t.Fatal("no data key in the bundle")
			}
			rep, err := move.Rewrap(context.Background(), move.RewrapOptions{From: src.config(t), To: dst.config(t),
				FromCell: "source", ToCell: "destination", BundleDir: dir})
			if err != nil {
				t.Fatalf("rewrap: %v", err)
			}
			if !rep.Changed || rep.DataKeys != len(srcWrapped) {
				t.Errorf("the report: %+v", rep)
			}
			versions, wrapped, vers := wrappedKeys(t, dir)
			sp, dp := src.provider(t, target), dst.provider(t, target)
			for i := range wrapped {
				// The source's own wrapping is gone from the bundle: the original is what the source cell holds.
				var orig []byte
				var origVersion string
				if err := src.w.DB.Super(t).QueryRow(context.Background(), `SELECT wrapped_key, kek_version FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid AND version = $2`,
					tn.ID, srcVers[i]).Scan(&orig, &origVersion); err != nil {
					t.Fatal(err)
				}
				want, err := sp.Unwrap(context.Background(), origVersion, orig, vault.DataAAD(tn.UUID, srcVers[i]))
				if err != nil {
					t.Fatalf("the source's provider does not open its own key: %v", err)
				}
				got, err := dp.Unwrap(context.Background(), versions[i], wrapped[i], vault.DataAAD(tn.UUID, vers[i]))
				if err != nil {
					t.Fatalf("the destination's provider does not open the re-wrapped key: %v", err)
				}
				if string(got) != string(want) {
					t.Error("the re-wrapped data key is another key")
				}
				if versions[i] == origVersion {
					t.Errorf("the key is still wrapped under the source's version %s", origVersion)
				}
			}
		})
	}
}
