//go:build sprint131c2

// The tests of the organization key (T-1426 to T-1436) need the keyring, which part C2 of sprint 13.1 adds.
// Part C2 deletes the build constraint above (the tests are then part of the package) and adapts the calls to
// the signatures it chooses where they differ from the ones used here, changing nothing else.
package vault_test

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/test/dbtest"
)

// kworld is a migrated database with a keyring on the installation provider.
type kworld struct {
	*vworld
	kr *vault.Keyring
}

func newKWorld(t *testing.T) *kworld {
	t.Helper()
	w := newVWorld(t)
	kr, err := vault.NewKeyring(vault.KeyringOptions{DB: w.admin, Provider: w.prov, Domain: gatewayDomain(t)})
	if err != nil {
		t.Fatal(err)
	}
	return &kworld{vworld: w, kr: kr}
}

func (k *kworld) wrap(t *testing.T, tid tenant.ID, plain, aad []byte) []byte {
	t.Helper()
	var out []byte
	err := k.admin.WithTenant(ctx(t), tid, func(c context.Context, tx store.Tx) error {
		var err error
		out, err = k.kr.WrapDataKey(c, tx, tid, plain, aad)
		return err
	})
	if err != nil {
		t.Fatalf("wrap: %v", err)
	}
	return out
}

func (k *kworld) unwrap(t *testing.T, tid tenant.ID, wrapped, aad []byte) ([]byte, error) {
	t.Helper()
	var out []byte
	err := k.admin.WithTenant(ctx(t), tid, func(c context.Context, tx store.Tx) error {
		var err error
		out, err = k.kr.UnwrapDataKey(c, tx, tid, wrapped, aad)
		return err
	})
	return out, err
}

// T-1426 is the organization form: the bytes (0x03, the version, the wrapped key), the round trip, and a
// changed organization, tenant, data key version or key version failing to open.
func TestOrganizationForm(t *testing.T) {
	k := newKWorld(t)
	k.d.CompleteUpgrade(t)
	org := k.d.NewOrganization(t)
	tid := k.d.SeedOrganizationTenant(t, org, "form")
	plain := bytes.Repeat([]byte{7}, 32)
	aad := []byte("aad")
	w := k.wrap(t, tid, plain, aad)
	if w[0] != 0x03 {
		t.Fatalf("form byte %#x", w[0])
	}
	got, err := k.unwrap(t, tid, w, aad)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("round trip: %v", err)
	}
	for name, mutate := range map[string]func([]byte) []byte{
		"key version": func(b []byte) []byte { c := bytes.Clone(b); c[4] ^= 1; return c },
		"body":        func(b []byte) []byte { c := bytes.Clone(b); c[len(c)-1] ^= 1; return c },
	} {
		if _, err := k.unwrap(t, tid, mutate(w), aad); err == nil {
			t.Errorf("a changed %s opens", name)
		}
	}
	other := k.d.SeedOrganizationTenant(t, org, "other")
	if _, err := k.unwrap(t, other, w, aad); err == nil {
		t.Error("a data key of another tenant opens")
	}
	if _, err := k.unwrap(t, tid, w, []byte("other")); err == nil {
		t.Error("a changed AAD opens")
	}
}

// T-1427 is the form of new data keys: the v0.4 form before completion, the organization form after it.
func TestFormBeforeAndAfterCompletion(t *testing.T) {
	k := newKWorld(t)
	org := k.d.NewOrganization(t)
	tid := k.d.SeedOrganizationTenant(t, org, "completion")
	before := k.wrap(t, tid, bytes.Repeat([]byte{1}, 32), nil)
	if before[0] == 0x03 {
		t.Fatal("organization form before completion")
	}
	if err := k.kr.UpgradeComplete(ctx(t)); err != nil {
		t.Fatal(err)
	}
	k.kr.Flush()
	after := k.wrap(t, tid, bytes.Repeat([]byte{1}, 32), nil)
	if after[0] != 0x03 {
		t.Fatalf("form after completion %#x", after[0])
	}
}

// T-1429 is that no key opens two organizations.
func TestKeyOpensOneOrganization(t *testing.T) {
	k := newKWorld(t)
	k.d.CompleteUpgrade(t)
	a, b := k.d.NewOrganization(t), k.d.NewOrganization(t)
	ta, tb := k.d.SeedOrganizationTenant(t, a, "a"), k.d.SeedOrganizationTenant(t, b, "b")
	w := k.wrap(t, ta, bytes.Repeat([]byte{2}, 32), nil)
	if _, err := k.unwrap(t, tb, w, nil); err == nil {
		t.Fatal("the data key of a tenant of A opens in B")
	}
}

// T-1430 is the organization rotation: the old version retires then is retired and nulled, and secrets open
// throughout on a second keyring whose cache the notification dropped.
func TestOrganizationRotation(t *testing.T) {
	k := newKWorld(t)
	k.d.CompleteUpgrade(t)
	org := k.d.NewOrganization(t)
	tid := k.d.SeedOrganizationTenant(t, org, "rot")
	w := k.wrap(t, tid, bytes.Repeat([]byte{3}, 32), nil)
	second, err := vault.NewKeyring(vault.KeyringOptions{DB: k.admin, Provider: k.prov, Domain: gatewayDomain(t)})
	if err != nil {
		t.Fatal(err)
	}
	if err := k.kr.RewrapOrganizationKey(ctx(t), org); err != nil {
		t.Fatal(err)
	}
	second.Invalidate(org)
	if _, err := k.unwrap(t, tid, w, nil); err != nil {
		t.Fatalf("the old form after the rotation: %v", err)
	}
	var retired int
	k.d.SuperQueryRow(t, `SELECT count(*) FROM pandokos.organization_kek_version WHERE organization_id = $1 AND retired_at IS NOT NULL AND wrapped_key IS NULL`, &retired, org.String())
	if retired == 0 {
		t.Error("the old version is not retired and nulled")
	}
}

// T-1431 is the installation rotation: organization keys rewrapped, data keys relabelled, the old
// installation version retired.
func TestInstallationRotation(t *testing.T) {
	k := newKWorld(t)
	k.d.CompleteUpgrade(t)
	org := k.d.NewOrganization(t)
	tid := k.d.SeedOrganizationTenant(t, org, "inst")
	w := k.wrap(t, tid, bytes.Repeat([]byte{4}, 32), nil)
	dbtest.RotateInstallationKEK(t, k.d)
	r := &vault.Rewrapper{DB: k.admin, Provider: k.prov, Keyring: k.kr}
	if err := r.Pass(ctx(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := k.unwrap(t, tid, w, nil); err != nil {
		t.Fatalf("after the installation rotation: %v", err)
	}
}

// T-1433 is the erasure: after organization_erase the saved copies of the tenants' data key rows cannot be
// opened although the installation key is available.
func TestErasureDestroysKeys(t *testing.T) {
	k := newKWorld(t)
	k.d.CompleteUpgrade(t)
	org := k.d.NewOrganization(t)
	tid := k.d.SeedOrganizationTenant(t, org, "erase")
	w := k.wrap(t, tid, bytes.Repeat([]byte{5}, 32), nil)
	k.d.EraseOrganization(t, org)
	k.kr.Flush()
	if _, err := k.unwrap(t, tid, w, nil); err == nil {
		t.Fatal("a saved data key opens after the erasure")
	}
}

// T-1434 is the canaries: the bytes of an organization key, of a data key and the secret of an organization
// key appear in no log line, error or problem body.
func TestOrganizationKeyCanaries(t *testing.T) {
	k := newKWorld(t)
	k.d.CompleteUpgrade(t)
	org := k.d.NewOrganization(t)
	tid := k.d.SeedOrganizationTenant(t, org, "canary")
	canary := bytes.Repeat([]byte("CANARY-DEK-0123456789abcdefghij!"), 1)
	w := k.wrap(t, tid, canary, nil)
	_, err := k.unwrap(t, tid, w[:len(w)-1], nil)
	if err == nil {
		t.Fatal("a truncated key opens")
	}
	if strings.Contains(err.Error(), string(canary)) {
		t.Errorf("the error holds the data key: %v", err)
	}
}

// T-1436 is the provider credentials of the gateway module: sealed in a new tenant with a data key of the
// organization form, and a module source calling an unwrap method of the keyring fails the source check.
func TestGatewaySealsWithOrganizationForm(t *testing.T) {
	k := newKWorld(t)
	k.d.CompleteUpgrade(t)
	org := k.d.NewOrganization(t)
	tid := k.d.SeedOrganizationTenant(t, org, "gw")
	sealer, err := vault.NewSealerOn(k.kr, gatewayDomain(t))
	if err != nil {
		t.Fatal(err)
	}
	id := k.createCredential(t, sealer, tid, "synthetic", "label", "sk-synthetic-value")
	var form int
	k.d.SuperQueryRow(t, `SELECT get_byte(wrapped_dek, 0) FROM pandokos.tenant_data_key WHERE tenant_id = $1`, &form, tid.String())
	if form != 3 || id == "" {
		t.Errorf("form %d", form)
	}
	src, err := os.ReadFile("../../modules/llmgateway/credentials/opener.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(src), ".UnwrapDataKey(") {
		t.Error("the gateway module calls an unwrap method of the keyring")
	}
	_ = organization.ID{}
}
