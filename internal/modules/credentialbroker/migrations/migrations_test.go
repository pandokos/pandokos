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

// T-1655: the merged list of the binary ends at 44 without a gap and with the probe at 45; 0028 declares
// compatible-from 27; the lint of rolling migrations has no finding; migrations.sum is current.
func TestMigration0028(t *testing.T) {
	all, err := module.Migrations(composition.Declared())
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 57 || all[56].Name != "no_data_of_0x" || all[55].Name != "recognition_kinds" || all[54].Name != "restoration_tokens" || all[53].Name != "expired_consents" || all[52].Name != "revocations_by_organization" || all[51].Name != "limit_notifications" || all[50].Name != "credential_address" || all[49].Name != "audit_retention_in_order" || all[48].Name != "identity_notifications" || all[47].Name != "issuer_authority_bundles" || all[46].Name != "relay_claim_in_turn" || all[45].Name != "removal_of_platform_limit_rules" || all[27].Name != "connections" || all[28].Name != "role_names" || all[29].Name != "connection_calls" ||
		all[30].Name != "event_types" || all[31].Name != "renewing_credentials" ||
		all[32].Name != "organization_secrets" || all[33].Name != "oauth_applications" || all[34].Name != "connection_lifecycle" ||
		all[35].Name != "organization_tenants" || all[36].Name != "application_connections" ||
		all[37].Name != "connection_call_methods" || all[38].Name != "role_names" || all[39].Name != "usage_protection" || all[40].Name != "pseudonymization" ||
		all[41].Name != "pseudonymization_policies" || all[42].Name != "pseudonymization_gateway" || all[43].Name != "pseudonymization_export" || all[44].Name != "removal_of_v04_identity" {
		last := all[len(all)-1]
		t.Fatalf("%d migrations, the last is %s; want 57: pseudonymization 0041 to 0044, the removals 0045 and 0046, then 0047 to 0057", len(all), last.ID())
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
	if len(withProbe) != 57 || withProbe[56].Name != "probe" {
		t.Errorf("with the probe the list has %d migrations, want 57 ending with the probe", len(withProbe))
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
	if strings.Join(got, "\n") != strings.Join(want, "\n") || len(want) != 9 {
		t.Errorf("migrations.sum is %q, the files are %q; want the files 0028_connections.sql, 0030_connection_calls.sql, 0032_renewing_credentials.sql, 0034_oauth_applications.sql, 0035_connection_lifecycle.sql, 0037_application_connections.sql, 0038_connection_call_methods.sql, 0053_revocations_by_organization.sql and 0054_expired_consents.sql", got, want)
	}
}
