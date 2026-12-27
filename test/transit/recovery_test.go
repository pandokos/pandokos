package transit

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fixture"
)

// TestRecoveryKeepsTheKeysOfOrganizationsDouble runs the recovery after the loss of the installation's key against the double.
func TestRecoveryKeepsTheKeysOfOrganizationsDouble(t *testing.T) {
	runRecovery(t, newDoubleTarget(t))
}

// runRecovery follows the guide after the loss of the installation's key where each organization has a transit key of its
// own. Two organizations keep theirs and lose nothing; the key of the third is gone too, and only the run of the script
// that says so gives up what is under it.
func runRecovery(t *testing.T, target Target) {
	ctx := context.Background()
	c := newTransitCell(t, target, true)
	c.withOrganizationKeys(t, target)
	first, _ := c.organization(t, "keeps-first")
	second, _ := c.organization(t, "keeps-second")
	third, _ := c.organization(t, "loses")
	for _, org := range []organization.ID{first, second, third} {
		if got := c.firstBytes(t, org); len(got) != 1 || got[0] != 0x05 {
			t.Fatalf("the organization key starts with %v, want 0x05", got)
		}
	}
	label := func(org organization.ID) (id string) {
		t.Helper()
		c.w.DB.QueryRow(t, `SELECT coalesce(max(kek_version), '') FROM pandokos.organization_kek WHERE organization_id = $1::uuid AND state <> 'retired'`, &id, org.String())
		return id
	}
	credentials := func(org organization.ID, state string) int {
		t.Helper()
		return c.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.provider_credential p JOIN pandokos.organization_tenant l USING (tenant_id)
			WHERE l.organization_id = $1::uuid AND p.state = $2`, org.String(), state)
	}
	lost := label(first)
	if lost == "" || label(second) != lost || label(third) != lost || credentials(first, "active") == 0 {
		t.Fatal("the organizations do not carry the installation's version, or have no credential")
	}

	// The installation's key is deleted and made again, and so is lost the key of the third organization.
	drop := func(name string) {
		t.Helper()
		admin(t, target, "POST", c.mount+"/keys/"+name+"/config", map[string]any{"deletion_allowed": true})
		admin(t, target, "DELETE", c.mount+"/keys/"+name, nil)
	}
	drop(c.key)
	admin(t, target, "POST", c.mount+"/keys/"+c.key, map[string]any{"type": "aes256-gcm96"})
	drop(orgPrefix + third.String())

	report, err := c.w.DB.RecoverLostKEK(t, lost)
	if err != nil {
		t.Fatalf("the recovery script: %v", err)
	}
	for what, want := range map[string]string{"organization keys kept, under a transit key of their own": "3", "organization keys destroyed": "0", "credentials revoked": "0"} {
		if report[what] != want {
			t.Errorf("the script reports %q %q, want %s", what, report[what], want)
		}
	}
	if n := c.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.kek_version WHERE id = $1 AND state = 'retired'`, lost); n != 1 {
		t.Error("the lost version is not kept as retired while rows carry its label")
	}

	// The start on the new key, and a pass of the worker.
	prov, svc := orgProvider(t, target, c.mount, c.key, c.token)
	adm, wrk := c.w.DB.Open(t, store.RoleAdmin), c.w.DB.Open(t, store.RoleWorker)
	fresh, result, err := vault.Activate(ctx, adm, wrk, prov)
	if err != nil || result != "activated" || fresh == lost {
		t.Fatalf("the start on the new key: %q (the lost one: %v), %v", result, fresh == lost, err)
	}
	kr, err := vault.NewKeyring(vault.KeyringOptions{DB: adm, Provider: prov, OrganizationKeys: svc})
	if err != nil {
		t.Fatal(err)
	}
	pass := func() error { return (&vault.Rewrapper{DB: wrk, Keyring: kr}).Pass(ctx) }
	if err := pass(); err == nil {
		t.Error("the pass reports no failure although one organization key does not open")
	}
	if label(first) != fresh || label(second) != fresh || label(third) != lost {
		t.Fatalf("the labels after the pass: first %v, second %v, third %v, want the new version for the keys that open alone",
			label(first) == fresh, label(second) == fresh, label(third) == fresh)
	}

	// The run that says that the organizations' own keys are lost too concerns what no pass could open.
	if _, err := c.w.DB.RecoverLostKEK(t, lost, "-v", "organization_keys_lost=perhaps"); err == nil {
		t.Error("a value of organization_keys_lost that is not yes or no was taken")
	}
	report, err = c.w.DB.RecoverLostKEK(t, lost, "-v", "organization_keys_lost=yes")
	if err != nil {
		t.Fatalf("the recovery script with organization_keys_lost: %v", err)
	}
	if report["organization keys destroyed"] != "1" || report["credentials revoked"] != "1" {
		t.Errorf("the second run reports %v, want one organization key and one credential", report)
	}
	if n := c.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.kek_version WHERE id = $1`, lost); n != 0 {
		t.Error("the lost version is still registered although no row carries its label")
	}
	if err := pass(); err != nil {
		t.Errorf("the pass after the second run: %v", err)
	}
	if credentials(third, "revoked") != 1 || credentials(third, "active") != 0 {
		t.Error("the credential under the lost organization key is not revoked")
	}
	for _, org := range []organization.ID{first, second} {
		if credentials(org, "active") == 0 || credentials(org, "revoked") != 0 {
			t.Error("a credential under a kept organization key was revoked")
		}
		opensEverySecret(t, c, org)
	}
}

// opensEverySecret exports the organization and re-wraps the bundle for the same cell, which opens every sealed value.
func opensEverySecret(t *testing.T, c *transitCell, org organization.ID) {
	t.Helper()
	var parts []move.Part
	for _, m := range composition.Declared() {
		if part := m.Lifecycle().Move; part.Owner != "" {
			parts = append(parts, part)
		}
	}
	user, pwFile := dbtest.TransferUser(t, c.w.DB)
	from := move.Target{Conn: store.ConnOptions{Host: c.w.DB.Host, Port: c.w.DB.Port, Database: c.w.DB.Name, User: user,
		Password: secret.New(fixture.ReadTrim(pwFile)), TLSMode: "disable"}, CellName: "source"}
	dir := filepath.Join(t.TempDir(), "bundle")
	if _, err := move.Export(context.Background(), move.ExportOptions{Parts: parts, Target: from, Organization: org, OutDir: dir, Version: "test"}); err != nil {
		t.Fatalf("export: %v", err)
	}
	if _, err := move.Rewrap(context.Background(), move.RewrapOptions{Parts: parts, From: c.config(t), To: c.config(t), FromCell: "source", ToCell: "source",
		BundleDir: dir, ManifestSHA256: manifestDigest(t, dir)}); err != nil {
		t.Errorf("a secret of a kept organization does not open: %v", err)
	}
}
