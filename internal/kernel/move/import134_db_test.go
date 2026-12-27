package move_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/testutil"
)

// sameAfterMove are the tables whose rows of the organization (and of its tenants) are equal after a move, column by
// column: the keys wrapped by the cell (organization_kek, tenant_data_key) and the chains that the move continues
// are not among them.
var sameAfterMove = []string{"organization", "organization_tenant", "tenant", "service_account", "virtual_key", "limit_rule",
	"role_assignment", "tenant_role", "usage_record", "provider_credential", "event_destination",
	"organization_key", "organization_service_account", "organization_issuer", "identity_mapping", "app_user",
	"organization_user", "organization_local_account", "organization_user_identity", "model_organization_grant",
	"organization_limit_setting", "organization_limit_rule", "platform_organization_limit"}

func (c *cell) chainBreaks(t *testing.T, org organization.ID) int {
	t.Helper()
	return c.w.DB.Count(t, `SELECT count(*)::int FROM (SELECT seq, prev_hash, lag(hash) OVER (ORDER BY seq) AS before FROM pandokos.organization_audit_event WHERE organization_id = $1::uuid) x
		WHERE x.before IS NOT NULL AND x.prev_hash <> x.before`, org.String())
}

// TestOrganizationImport is T-1599: after the import the destination holds the organization as the source did,
// identifiers, key hashes, audit chains, usage, ceilings, grants, issuers and identities, users and their password
// hashes equal; organization.move_in and one tenant.move_in per tenant continue the chains.
func TestOrganizationImport(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	org := src.organization(t, "imp-a", "imp-b")
	src.w.DB.SeedUsage(t, org.Tenants[0].UUID, dbtest.UsageRow{StartedAt: monthsAgo(3), Provider: "openai", InputTokens: 7})
	before := src.w.DB.OrganizationDigests(t, org.ID, org.tenantIDs())
	srcOrgRows := len(src.w.DB.OrganizationAuditRows(t, org.ID.String()))
	srcTenantRows := map[string]int{}
	for _, tn := range org.Tenants {
		srcTenantRows[tn.ID] = len(src.w.DB.AuditRows(t, tn.UUID))
	}

	dst.w.DB.CompleteUpgrade(t)
	dir := src.exportOrganization(t, org)
	dst.rewrapTo(t, src, dir)
	rep, err := dst.importOrganization(t, dir, tenant.Pin{})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	after := dst.w.DB.OrganizationDigests(t, org.ID, org.tenantIDs())
	for _, table := range sameAfterMove {
		if before[table] != after[table] {
			t.Errorf("%s differs at the destination", table)
		}
	}
	// A credential of a provider stays for the address it was entered for at the source, where the destination's provider
	// has another.
	const addresses = `SELECT count(*)::int FROM pandokos.provider_credential c JOIN pandokos.provider p ON p.name = c.provider
		JOIN pandokos.provider_endpoint e ON e.provider_id = p.id AND e.is_default
		WHERE c.base_url <> '' AND (c.base_url, c.private) IS DISTINCT FROM (e.base_url, e.private)`
	if held, here := src.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.provider_credential`), dst.w.DB.Count(t, addresses); held == 0 || here != held || src.w.DB.Count(t, addresses) != 0 {
		t.Errorf("%d of %d credentials of the source have another address than the destination's provider: want all", here, held)
	}
	if before["organization_kek"] == after["organization_kek"] || before["tenant_data_key"] == after["tenant_data_key"] {
		t.Error("the keys are wrapped as the source wrapped them: they must be wrapped by the destination's")
	}
	if rep.AuditHead.Seq == 0 || len(rep.Tables) == 0 {
		t.Errorf("the report is empty: %+v", rep)
	}

	// The chains continue: the rows of the source, then one row of the move.
	rows := dst.w.DB.OrganizationAuditRows(t, org.ID.String())
	if len(rows) != srcOrgRows+1 || rows[len(rows)-1].Action != "organization.move_in" {
		t.Errorf("the organization's log has %d rows (the source's %d) and ends with %q: want the same and one organization.move_in", len(rows), srcOrgRows, rows[len(rows)-1].Action)
	}
	if n := dst.chainBreaks(t, org.ID); n != 0 {
		t.Errorf("the organization's chain has %d breaks at the destination", n)
	}
	for _, tn := range org.Tenants {
		tr := dst.w.DB.AuditRows(t, tn.UUID)
		if len(tr) != srcTenantRows[tn.ID]+1 || tr[len(tr)-1].Action != "tenant.move_in" {
			t.Errorf("tenant %s: %d rows, the last %q: want %d and tenant.move_in", tn.Name, len(tr), tr[len(tr)-1].Action, srcTenantRows[tn.ID]+1)
		}
		if res, _ := dst.w.DB.VerifyAuditChain(t, "tenant:"+tn.ID); len(res.Breaks) != 0 {
			t.Errorf("tenant %s: the chain has breaks at the destination: %+v", tn.Name, res.Breaks)
		}
	}
	var in int
	dst.w.DB.QueryRow(t, `SELECT count(*)::int FROM pandokos.platform_audit_event WHERE action = 'organization.move_in' AND resource_id = $1`, &in, org.ID.String())
	if in != 1 {
		t.Errorf("the platform's log has %d rows organization.move_in, want 1", in)
	}
	if res, _ := dst.w.DB.VerifyAuditChain(t, "platform"); len(res.Breaks) != 0 {
		t.Errorf("the platform's chain breaks at the destination: %+v", res.Breaks)
	}
	if _, err := os.Stat(filepath.Join(dir, "receipt.json")); err != nil {
		t.Errorf("no receipt: %v", err)
	}
}

// TestOrganizationImportPreflight is T-1600: each clash, a pin that does not allow, a foreign ledger, a destination whose
// upgrade is not complete, a bundle not re-wrapped for the cell and a key the provider cannot open is refused with
// its reason and nothing written; a username that exists is not a clash.
func TestOrganizationImportPreflight(t *testing.T) {
	src := newCell(t)
	org := src.organization(t, "pf-a", "pf-b")
	pristine := src.exportOrganization(t, org)
	other, err := vault.GenerateLocalKey()
	if err != nil {
		t.Fatal(err)
	}
	stranger, err := vault.NewLocalProvider(other)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name     string
		want     string
		pin      tenant.Pin
		rewrap   bool
		complete bool
		setup    func(t *testing.T, dst *cell, dir string)
		provider vault.KeyProvider
	}{
		{name: "the organization's ID", want: "organization", rewrap: true, complete: true, setup: func(t *testing.T, dst *cell, _ string) {
			dst.w.DB.SuperExecReplica(t, "the organization", `INSERT INTO pandokos.organization (id, name, max_tenants) VALUES ($1::uuid, 'elsewhere', 1)`, org.ID.String())
		}},
		{name: "the organization's name", want: "name", rewrap: true, complete: true, setup: func(t *testing.T, dst *cell, _ string) {
			dst.w.DB.NewOrganizationNamed(t, org.Name, 5)
		}},
		{name: "a tenant's name", want: org.Tenants[1].Name, rewrap: true, complete: true, setup: func(t *testing.T, dst *cell, _ string) {
			dst.w.DB.SeedTenant(t, org.Tenants[1].Name)
		}},
		{name: "a tenant's ID", want: org.Tenants[0].ID, rewrap: true, complete: true, setup: func(t *testing.T, dst *cell, _ string) {
			dst.w.DB.SuperExecReplica(t, "the tenant", `WITH o AS (INSERT INTO pandokos.organization (name, max_tenants) VALUES ('tenant-holder', 1) RETURNING id),
				t AS (INSERT INTO pandokos.tenant (id, name, state) VALUES ($1::uuid, 'elsewhere', 'suspended') RETURNING id)
				INSERT INTO pandokos.organization_tenant (tenant_id, organization_id) SELECT t.id, o.id FROM t, o`, org.Tenants[0].ID)
		}},
		{name: "an issuer and audience pair", want: "issuer", rewrap: true, complete: true, setup: func(t *testing.T, dst *cell, _ string) {
			holder := dst.w.DB.NewOrganization(t)
			dst.w.DB.SuperExecReplica(t, "the issuer", `INSERT INTO pandokos.organization_issuer (organization_id, name, issuer, audience) VALUES ($1::uuid, 'same', $2, $3)`,
				holder.String(), org.Issuer.Issuer, org.Issuer.Audience)
		}},
		{name: "a key identifier", want: "key", rewrap: true, complete: true, setup: func(t *testing.T, dst *cell, _ string) {
			holder := dst.w.DB.NewOrganization(t)
			sa := dst.w.DB.SeedOrganizationServiceAccount(t, holder, "holder")
			dst.w.DB.SeedOrganizationKeyOf(t, holder, sa, org.Key)
		}},
		{name: "a user's ID", want: "user", rewrap: true, complete: true, setup: func(t *testing.T, dst *cell, _ string) {
			dst.w.DB.SuperExecReplica(t, "the user", `INSERT INTO pandokos.app_user (id, sign_in) VALUES ($1::uuid, 'local')`, org.User.ID)
		}},
		{name: "a pin on another organization", want: "pinned", rewrap: true, complete: true, pin: tenant.PinToOrganization(organization.ID{9, 9, 9})},
		{name: "another ledger", want: "schema differs", rewrap: true, complete: true, setup: func(t *testing.T, _ *cell, dir string) {
			m, _, err := move.ReadManifest(dir)
			if err != nil {
				t.Fatal(err)
			}
			m.Source.Schema[len(m.Source.Schema)-1].Checksum = strings.Repeat("0", 64)
			if _, err := move.WriteManifest(dir, m); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "a destination whose upgrade is not complete", want: "upgrade", rewrap: true, complete: false},
		{name: "a bundle not re-wrapped", want: "rewrap", rewrap: false, complete: true},
		{name: "a key the provider cannot open", want: "key", rewrap: true, complete: true, provider: stranger},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dst := newCell(t)
			if tc.complete {
				dst.w.DB.CompleteUpgrade(t)
			}
			dir := copyDir(t, pristine)
			if tc.rewrap {
				dst.rewrapTo(t, src, dir)
			}
			if tc.setup != nil {
				tc.setup(t, dst, dir)
			}
			before := dst.w.DB.OrganizationDigests(t, org.ID, org.tenantIDs())
			_, err := move.Import(context.Background(), move.ImportOptions{Parts: moveParts(), Target: dst.target("destination", tc.pin),
				BundleDir: dir, ManifestSHA256: manifestDigest(t, dir), Version: "test", Provider: tc.provider})
			var r *move.Refusal
			if !errors.As(err, &r) {
				t.Fatalf("the import returned %v, want a refusal", err)
			}
			if !strings.Contains(strings.ToLower(joined(r)), strings.ToLower(tc.want)) {
				t.Errorf("the refusal %q does not say %q", joined(r), tc.want)
			}
			if got := dst.w.DB.OrganizationDigests(t, org.ID, org.tenantIDs()); !equalDigests(before, got) {
				t.Error("a refused import changed the cell")
			}
			if _, err := os.Stat(filepath.Join(dir, "receipt.json")); err == nil {
				t.Error("a refused import wrote a receipt")
			}
		})
	}

	t.Run("every reason at once", func(t *testing.T) {
		dst := newCell(t) // the upgrade is not complete, and the bundle is not re-wrapped
		dst.w.DB.NewOrganizationNamed(t, org.Name, 5)
		_, err := dst.importOrganization(t, copyDir(t, pristine), tenant.PinToOrganization(organization.ID{9, 9, 9}))
		r := refusal(t, err)
		if len(r.Reasons) < 3 {
			t.Errorf("%d reasons %q, want the name, the upgrade, the pin and the wrapping together", len(r.Reasons), joined(r))
		}
	})

	t.Run("the pin of the organization allows it, and a username that exists is no clash", func(t *testing.T) {
		dst := newCell(t)
		dst.w.DB.CompleteUpgrade(t)
		dst.w.DB.PlatformUser(t, org.User.Username, []string{"platform-admin"})
		dir := copyDir(t, pristine)
		dst.rewrapTo(t, src, dir)
		if _, err := dst.importOrganization(t, dir, tenant.PinToOrganization(org.ID)); err != nil {
			t.Fatalf("import into a cell pinned to the organization: %v", err)
		}
	})
}

func equalDigests(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// TestOrganizationImportIsAtomic is T-1601: a failure after each table of either inventory leaves no row of the
// organization or of its tenants, no dependency, no receipt; a file that does not match its digest is refused whole.
func TestOrganizationImportIsAtomic(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	org := src.organization(t, "at-a", "at-b")
	dst.w.DB.CompleteUpgrade(t)
	dir := src.exportOrganization(t, org)
	dst.rewrapTo(t, src, dir)

	var tables []string
	for _, inv := range [][]move.Table{move.Inventory(moveParts()), move.OrganizationInventory(moveParts())} {
		for _, tb := range inv {
			if (tb.Class == move.ClassRecord || tb.Class == move.ClassState || tb.Class == move.ClassDependency) && !slices.Contains(tables, tb.Name) {
				tables = append(tables, tb.Name)
			}
		}
	}
	if len(tables) < 59 {
		t.Fatalf("the two inventories have %d tables that move", len(tables))
	}
	deps := func() []int {
		var out []int
		for _, tb := range []string{"provider", "provider_endpoint", "model"} {
			out = append(out, dst.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.`+tb))
		}
		return out
	}
	depsBefore := deps()
	for _, table := range tables {
		boom := errors.New("injected after " + table)
		_, err := move.Import(context.Background(), move.ImportOptions{Parts: moveParts(), Target: dst.target("destination", tenant.Pin{}), BundleDir: dir, ManifestSHA256: manifestDigest(t, dir), Version: "test",
			Hooks: &move.Hooks{AfterTable: func(done string) error {
				if done == table {
					return boom
				}
				return nil
			}}})
		if !errors.Is(err, boom) {
			t.Fatalf("after %s: the import returned %v, want the injected failure", table, err)
		}
		if n := dst.rowsOf(t, org); n != 0 {
			t.Fatalf("after a failure injected after %s, %d rows of the organization remain", table, n)
		}
		if !slices.Equal(depsBefore, deps()) {
			t.Fatalf("after a failure injected after %s, dependencies were left behind", table)
		}
		if _, err := os.Stat(filepath.Join(dir, "receipt.json")); err == nil {
			t.Fatalf("after a failure injected after %s, a receipt exists", table)
		}
	}
	bad := copyDir(t, dir)
	m, _, err := move.ReadManifest(bad)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(bad, "tenants", m.Tenants[0].TenantID, "tables", "virtual_key.copy")
	b, err := os.ReadFile(file)
	if err != nil || len(b) == 0 {
		t.Fatalf("the bundle has no virtual keys: %v", err)
	}
	if err := os.WriteFile(file, append(b, b...), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := dst.importOrganization(t, bad, tenant.Pin{}); err == nil {
		t.Fatal("a bundle whose file does not match its digest was imported")
	}
	if n := dst.rowsOf(t, org); n != 0 {
		t.Errorf("%d rows remain after a digest mismatch", n)
	}
	if _, err := dst.importOrganization(t, dir, tenant.Pin{}); err != nil {
		t.Fatalf("the import after the failures: %v", err)
	}
}

// TestOrganizationImportWorks is T-1602: after the import the destination's worker opens a credential of each tenant,
// the webhook's secret opens and signs, and a person of the organization signs in with the password of the source.
func TestOrganizationImportWorks(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	org := src.organization(t, "wk-a", "wk-b")
	secretFile := filepath.Join(t.TempDir(), "webhook.secret")
	p := src.w.Start("admin")
	src.w.CLI(src.w.Inst.PlatformKey, "organization", "reactivate", "--reason", "webhook", org.Name)
	src.w.CLI(org.Tenants[0].OrgKey, "organization", "webhook", "set", "--organization", org.Name, "--url", "http://localhost:9/hook", "--secret-out", secretFile)
	src.w.CLI(src.w.Inst.PlatformKey, "organization", "suspend", "--reason", "move", org.Name)
	src.w.Stop(p)
	want := strings.TrimSpace(readFile(t, secretFile))
	dst.w.Inst.Canaries.Add(want)
	// A secret that the organization holds for a module travels with it.
	const recordID, purpose = "0192f0f0-7777-7000-8000-000000000001", "moved/secret"
	moduleSecret := "module-" + org.ID.String()
	dst.w.Inst.Canaries.Add(moduleSecret)
	srcKeys, err := vault.NewKeyring(vault.KeyringOptions{DB: src.w.DB.Open(t, store.RoleAdmin), Provider: src.localProvider(t)})
	if err != nil {
		t.Fatal(err)
	}
	if err := src.w.DB.Open(t, store.RoleAdmin).WithOrganization(context.Background(), org.ID, func(c context.Context, tx store.Tx) error {
		return srcKeys.PutOrganizationSecret(c, tx, org.ID, purpose, recordID, secret.New(moduleSecret))
	}); err != nil {
		t.Fatalf("the module's secret at the source: %v", err)
	}

	dst.w.DB.CompleteUpgrade(t)
	dir := src.exportOrganization(t, org)
	dst.rewrapTo(t, src, dir)
	if _, err := dst.importOrganization(t, dir, tenant.Pin{}); err != nil {
		t.Fatalf("import: %v", err)
	}

	// The secret of the webhook opens under the key of the organization at the destination.
	kr, err := vault.NewKeyring(vault.KeyringOptions{DB: dst.w.DB.Open(t, store.RoleAdmin), Provider: dst.localProvider(t)})
	if err != nil {
		t.Fatal(err)
	}
	var sealed []byte
	var version int32
	if err := dst.w.DB.Super(t).QueryRow(context.Background(), `SELECT secret, secret_key_version FROM pandokos.organization_event_webhook WHERE organization_id = $1::uuid`, org.ID.String()).Scan(&sealed, &version); err != nil {
		t.Fatalf("the webhook did not arrive: %v", err)
	}
	var got string
	err = dst.w.DB.Open(t, store.RoleAdmin).WithOrganization(context.Background(), org.ID, func(c context.Context, tx store.Tx) error {
		s, err := kr.OpenOrganizationSecret(c, tx, org.ID, vault.PurposeEventWebhook, version, sealed)
		got = s.Reveal()
		return err
	})
	if err != nil || got != want {
		t.Errorf("the webhook's secret at the destination: %v, equal to the source's: %v", err, got == want)
	}

	// The secret of the module opens at the destination, in the session of a tenant that travelled.
	gatewayDB := dst.w.DB.Open(t, store.RoleGateway)
	gatewayKeys, err := vault.NewKeyring(vault.KeyringOptions{DB: gatewayDB, Provider: dst.localProvider(t)})
	if err != nil {
		t.Fatal(err)
	}
	moved, err := tenant.ParseID(org.Tenants[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	err = gatewayDB.WithTenant(context.Background(), moved, func(c context.Context, tx store.Tx) error {
		s, err := gatewayKeys.OpenTenantOrganizationSecret(c, tx, purpose, recordID)
		got = s.Reveal()
		return err
	})
	if err != nil || got != moduleSecret {
		t.Errorf("the module's secret at the destination: %v, equal to the source's: %v", err, got == moduleSecret)
	}

	// The worker, the gateway and the administration of the destination.
	pr := dst.w.Start("admin,worker,gateway")
	// The provider of the destination is at the address of the source, for which the credentials were entered.
	dst.w.CLI(dst.w.Inst.PlatformKey, "endpoint", "update", "--base-url", src.w.Provider.URL(), "--private", "openai", "default")
	var credentials []string
	for _, tn := range org.Tenants {
		credentials = append(credentials, tn.Credential)
	}
	dst.w.Provider.Accept(credentials...)
	for _, tn := range org.Tenants {
		dst.w.DB.SuperExecReplica(t, "restrictions", `DELETE FROM pandokos.tenant_model_restriction WHERE tenant_id = $1::uuid`, tn.ID)
		// The content of the seeded policy is a placeholder that does not open, and a call under it would be refused.
		for _, table := range []string{"pseudonymization_binding", "pseudonymization_policy"} {
			dst.w.DB.SuperExecReplica(t, "policies", `DELETE FROM pandokos.`+table+` WHERE tenant_id = $1::uuid`, tn.ID)
		}
	}
	dst.w.CLI(dst.w.Inst.PlatformKey, "organization", "reactivate", "--reason", "T-1602", org.Name)
	for _, tn := range org.Tenants {
		dst.w.CLI(dst.w.Inst.PlatformKey, "tenant", "reactivate", "--reason", "T-1602", tn.ID)
	}
	for _, tn := range org.Tenants {
		testutil.Eventually(t, time.Minute, "the credential of "+tn.Name+" opens at the destination", func() bool {
			status, _ := pr.Call(t, tn.Key, fakeprovider.ModelBasic)
			return status == http.StatusOK
		})
	}
	// At another address nothing is sent until the tenant enters the credential again.
	dst.w.CLI(dst.w.Inst.PlatformKey, "endpoint", "update", "--base-url", dst.w.Provider.URL(), "--private", "openai", "default")
	answers := func(name, key string, want int) {
		t.Helper()
		testutil.Eventually(t, time.Minute, fmt.Sprintf("the call of %s to be answered %d", name, want), func() bool {
			status, _ := pr.Call(t, key, fakeprovider.ModelBasic)
			return status == want
		})
	}
	for _, tn := range org.Tenants {
		answers(tn.Name, tn.Key, http.StatusConflict)
	}
	if n := len(dst.w.Provider.Requests()); n != 0 {
		t.Errorf("the provider at the other address received %d requests", n)
	}
	for _, tn := range org.Tenants {
		dst.w.Tenants.ReenterCredential(tn)
		answers(tn.Name, tn.Key, http.StatusOK)
	}
	body := map[string]any{"organization": org.Name, "username": org.User.Username, "password": org.User.Password}
	if r := apitest.NewBrowserAt(pr.Scheme+"://"+pr.Admin, http.DefaultTransport).Do(t, http.MethodPost, "/v1/auth/sign-in", body, nil); r.Status != http.StatusOK {
		t.Errorf("the person signs in with the password of the source: status %d %s", r.Status, r.Body)
	}
	dst.w.Stop(pr)
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestOrganizationImportKeepsDeletedTenants is T-1603: the kept records of a deleted tenant arrive with the organization:
// the tenant row, the closure, the completion record, and its audit chain verifies.
func TestOrganizationImportKeepsDeletedTenants(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	org := src.organization(t, "kp-a", "kp-gone")
	gone := org.Tenants[1]
	src.w.DB.CompleteDeletion(t, gone.UUID)
	closed := src.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.tenant_closed WHERE tenant_id = $1::uuid`, gone.ID)
	deletion := src.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.tenant_deletion WHERE tenant_id = $1::uuid`, gone.ID)
	if closed == 0 || deletion == 0 {
		t.Fatalf("the source keeps %d closures and %d completion records of the deleted tenant", closed, deletion)
	}
	dst.w.DB.CompleteUpgrade(t)
	dir := src.exportOrganization(t, org)
	dst.rewrapTo(t, src, dir)
	if _, err := dst.importOrganization(t, dir, tenant.Pin{}); err != nil {
		t.Fatalf("import: %v", err)
	}
	var state string
	dst.w.DB.QueryRow(t, `SELECT state FROM pandokos.tenant WHERE id = $1::uuid`, &state, gone.ID)
	if state != "deleted" {
		t.Errorf("the deleted tenant is %q at the destination", state)
	}
	for table, want := range map[string]int{"tenant_closed": closed, "tenant_deletion": deletion} {
		if n := dst.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.`+table+` WHERE tenant_id = $1::uuid`, gone.ID); n != want {
			t.Errorf("%s: %d rows at the destination, %d at the source", table, n, want)
		}
	}
	if res, head := dst.w.DB.VerifyAuditChain(t, "tenant:"+gone.ID); len(res.Breaks) != 0 || head.Seq == 0 {
		t.Errorf("the chain of the deleted tenant at the destination: %+v, head %+v", res.Breaks, head)
	}
}

// TestOrganizationVerify is T-1604: verify finds the copy equal; a changed row is named; a lost receipt is written again
// only for a committed import.
func TestOrganizationVerify(t *testing.T) {
	src, dst, never := newCell(t), newCell(t), newCell(t)
	org := src.organization(t, "vf-a", "vf-b")
	dst.w.DB.CompleteUpgrade(t)
	never.w.DB.CompleteUpgrade(t)
	dir := src.exportOrganization(t, org)
	dst.rewrapTo(t, src, dir)
	if _, err := dst.importOrganization(t, dir, tenant.Pin{}); err != nil {
		t.Fatal(err)
	}
	verify := func(c *cell, bundle string) (*move.VerifyReport, error) {
		return move.Verify(context.Background(), move.VerifyOptions{Parts: moveParts(), Target: c.target("destination", tenant.Pin{}), BundleDir: bundle, Version: "test"})
	}
	if rep, err := verify(dst, dir); err != nil || len(rep.Differences) != 0 {
		t.Fatalf("verify of an equal copy: %+v %v", rep, err)
	}

	t.Run("a lost receipt is written again after a committed import", func(t *testing.T) {
		lost := copyDir(t, dir)
		if err := os.Remove(filepath.Join(lost, "receipt.json")); err != nil {
			t.Fatal(err)
		}
		rep, err := verify(dst, lost)
		if err != nil || !rep.ReceiptWritten {
			t.Fatalf("verify without the receipt: %+v %v, want the receipt written again", rep, err)
		}
		if _, err := os.Stat(filepath.Join(lost, "receipt.json")); err != nil {
			t.Errorf("no receipt: %v", err)
		}
	})
	t.Run("no receipt for an import that did not commit", func(t *testing.T) {
		bare := copyDir(t, dir)
		_ = os.Remove(filepath.Join(bare, "receipt.json"))
		rep, err := verify(never, bare)
		if err == nil && (len(rep.Differences) == 0 || rep.ReceiptWritten) {
			t.Errorf("verify at a cell that never imported: %+v", rep)
		}
		if _, err := os.Stat(filepath.Join(bare, "receipt.json")); err == nil {
			t.Error("a receipt was written for a bundle the cell never imported")
		}
	})
	t.Run("a changed row is named", func(t *testing.T) {
		dst.w.DB.SuperExecReplica(t, "a change", `UPDATE pandokos.service_account SET name = name || '-changed' WHERE tenant_id = $1::uuid`, org.Tenants[0].ID)
		rep, err := verify(dst, dir)
		if err != nil || len(rep.Differences) == 0 || !strings.Contains(strings.Join(rep.Differences, "\n"), "service_account") {
			t.Errorf("verify after a change: %+v %v, want the table named", rep, err)
		}
		dst.w.DB.SuperExecReplica(t, "a change in the organization's rows", `UPDATE pandokos.organization_service_account SET name = name || '-changed' WHERE organization_id = $1::uuid`, org.ID.String())
		rep, err = verify(dst, dir)
		if err != nil || !strings.Contains(strings.Join(rep.Differences, "\n"), "organization_service_account") {
			t.Errorf("verify after a change of the organization's rows: %+v %v", rep, err)
		}
	})
}

// TestOrganizationMoveCarriesNoSessions is T-1609: sessions, sign-in transactions, idempotency keys, throttling state
// and the record of the cell's transit key do not travel.
func TestOrganizationMoveCarriesNoSessions(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	org := src.organization(t, "ns-a")
	d := src.w.DB
	d.Session(t, org.User.ID, "local", []byte("0123456789abcdef0123456789abcdef"), time.Hour)
	d.SuperExecReplica(t, "a sign-in transaction", `INSERT INTO pandokos.oidc_login (state_hash, expires_at, organization_id) VALUES (sha256('state'::bytea), now() + interval '10 minutes', $1::uuid)`, org.ID.String())
	d.SuperExecReplica(t, "throttling state", `INSERT INTO pandokos.signin_throttle (key, kind, failures) VALUES (sha256('key'::bytea), 'account', 1)`)
	d.SuperExecReplica(t, "the cell's transit key", `INSERT INTO pandokos.organization_transit_key (organization_id, name) VALUES ($1::uuid, $2)`, org.ID.String(), "pandokos-org-"+org.ID.String())
	for table, want := range map[string]int{"user_session": 1, "oidc_login": 1, "signin_throttle": 1, "idempotency_key": 1, "organization_transit_key": 1} {
		if n := d.Count(t, `SELECT count(*)::int FROM pandokos.`+table); n < want {
			t.Fatalf("the source has %d rows of %s: the fixture is wrong", n, table)
		}
	}
	dst.w.DB.CompleteUpgrade(t)
	dir := src.exportOrganization(t, org)
	for name := range bundleText(t, dir) {
		for _, table := range []string{"user_session", "oidc_login", "signin_throttle", "idempotency_key", "organization_transit_key"} {
			if strings.HasSuffix(name, "/"+table+".copy") {
				t.Errorf("the bundle holds %s", name)
			}
		}
	}
	dst.rewrapTo(t, src, dir)
	if _, err := dst.importOrganization(t, dir, tenant.Pin{}); err != nil {
		t.Fatalf("import: %v", err)
	}
	for _, table := range []string{"user_session", "oidc_login", "signin_throttle", "idempotency_key", "organization_transit_key"} {
		if n := dst.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.`+table); n != 0 {
			t.Errorf("%d rows of %s arrived at the destination", n, table)
		}
	}
}
