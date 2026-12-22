package migrations_test

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/migrations"
	"github.com/pandokos/pandokos/test/isolation"
	"github.com/pandokos/pandokos/test/probe"
)

// T-1655: the merged list of the binary ends at 30 without a gap and with the probe at 31; 0028 declares
// compatible-from 27; the lint of rolling migrations has no finding; migrations.sum is current.
func TestMigration0028(t *testing.T) {
	all, err := module.Migrations(composition.Declared())
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 30 || all[27].Name != "connections" || all[28].Name != "role_names" || all[29].Name != "connection_calls" {
		last := all[len(all)-1]
		t.Fatalf("%d migrations, the last is %s; want 30: 0028_connections, the kernel's 0029_role_names and 0030_connection_calls", len(all), last.ID())
	}
	for i, m := range all {
		if m.Version != i+1 {
			t.Fatalf("migration %d has version %d", i+1, m.Version)
		}
	}
	m := all[27]
	if m.CompatibleFrom != 27 {
		t.Errorf("0028 declares compatible-from %d, want 27", m.CompatibleFrom)
	}
	var earlier []string
	for _, e := range all[:27] {
		earlier = append(earlier, e.SQL)
	}
	for _, f := range isolation.LintRollingMigration(28, m.CompatibleFrom, m.SQL, earlier) {
		t.Errorf("%s %s: %s", f.Rule, f.Object, f.Detail)
	}

	withProbe, err := module.Migrations(probe.List(probe.Options{}))
	if err != nil {
		t.Fatal(err)
	}
	if len(withProbe) != 31 || withProbe[30].Name != "probe" {
		t.Errorf("with the probe the list has %d migrations, want 31 ending with the probe", len(withProbe))
	}

	sum, err := os.ReadFile("migrations.sum")
	if err != nil {
		t.Fatalf("migrations.sum: %v", err)
	}
	files, err := fs.Glob(migrations.FS(), "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, f := range files {
		b, err := fs.ReadFile(migrations.FS(), f)
		if err != nil {
			t.Fatal(err)
		}
		h := sha256.Sum256(b)
		want = append(want, f+" "+hex.EncodeToString(h[:]))
	}
	var got []string
	for _, l := range strings.Split(string(sum), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			got = append(got, l)
		}
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") || len(want) != 2 {
		t.Errorf("migrations.sum is %q, the files are %q; want the files 0028_connections.sql and 0030_connection_calls.sql", got, want)
	}
}
