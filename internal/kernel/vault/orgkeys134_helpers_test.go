//go:build sprint134

package vault_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/kernel/vault/transittest"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/vaulttest"
)

const orgKeyPrefix = "pandokos-org-"

// withOrganizationKeys turns on the key per organization (vault.kek.transit.organization_keys); part C2 maps this
// one place to the member it adds to TransitOptions.
func withOrganizationKeys(prefix string) func(*vault.TransitOptions) {
	return func(o *vault.TransitOptions) { o.OrganizationKeyPrefix = prefix }
}

type orgKeyWorld struct {
	s      *transittest.Server
	f      vaulttest.TransitFiles
	d      *dbtest.Database
	admin  *store.DB
	worker *store.DB
	p      *vault.TransitProvider
	svc    vault.OrganizationKeyService
	kr     *vault.Keyring
}

func newOrgKeyService(t *testing.T) (*transittest.Server, vaulttest.TransitFiles, *vault.TransitProvider) {
	t.Helper()
	s := transittest.New(t)
	f := vaulttest.Transit(t, s, vaulttest.TransitSetup{OrganizationKeys: orgKeyPrefix})
	return s, f, vaulttest.TransitProvider(t, s, f, withOrganizationKeys(orgKeyPrefix))
}

func newOrgKeyWorld(t *testing.T) *orgKeyWorld {
	t.Helper()
	s, f, p := newOrgKeyService(t)
	d := dbtest.NewMigrated(t)
	d.UseKEK(t, p.Info().Version)
	d.CompleteUpgrade(t)
	w := &orgKeyWorld{s: s, f: f, d: d, admin: d.Open(t, store.RoleAdmin), worker: d.Open(t, store.RoleWorker), p: p, svc: p.OrganizationKeys()}
	if w.svc == nil {
		t.Fatal("the provider has no service for the keys of organizations although the setting is on")
	}
	w.kr = w.keyring(t, w.admin, p)
	return w
}

func (w *orgKeyWorld) keyring(t *testing.T, db *store.DB, p *vault.TransitProvider) *vault.Keyring {
	t.Helper()
	kr, err := vault.NewKeyring(vault.KeyringOptions{DB: db, Provider: p, OrganizationKeys: p.OrganizationKeys()})
	if err != nil {
		t.Fatal(err)
	}
	return kr
}

func (w *orgKeyWorld) organization(t *testing.T, name string) (organization.ID, tenant.ID) {
	t.Helper()
	org := w.d.NewOrganization(t)
	err := w.admin.Platform(ctx(t), func(c context.Context, tx store.Tx) error {
		_, err := w.kr.CreateOrganizationKey(c, tx, org)
		return err
	})
	if err != nil {
		t.Fatalf("the first key of the organization: %v", err)
	}
	return org, w.d.SeedOrganizationTenant(t, org, name)
}

func (w *orgKeyWorld) firstByte(t *testing.T, org organization.ID) int {
	t.Helper()
	return w.d.Count(t, `SELECT get_byte(wrapped_key, 0) FROM pandokos.organization_kek WHERE organization_id = $1::uuid ORDER BY version DESC LIMIT 1`, org.String())
}

func orgKeyName(org organization.ID) string { return orgKeyPrefix + org.String() }

func associatedDigest(aad []byte) string {
	sum := sha256.Sum256(append(append([]byte("pandokos/transit-aad/v1"), 0), aad...))
	return base64.StdEncoding.EncodeToString(sum[:])
}

func vaultProviderWithoutOrganizationKeys(t *testing.T, w *orgKeyWorld) *vault.TransitProvider {
	t.Helper()
	return vaulttest.TransitProvider(t, w.s, w.f)
}

func vaultProviderOn(t *testing.T, w *orgKeyWorld) *vault.TransitProvider {
	t.Helper()
	return vaulttest.TransitProvider(t, w.s, w.f, withOrganizationKeys(orgKeyPrefix))
}
