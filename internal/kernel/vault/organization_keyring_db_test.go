// The tests of the organization key (T-1426 to T-1436): the form of a data key under an organization key, the
// rotations, the erasure, the canaries.
package vault_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// kworld is a migrated database whose installation started with the key keys[0], with a keyring on it.
type kworld struct {
	d      *dbtest.Database
	admin  *store.DB
	gw     *store.DB
	worker *store.DB
	keys   []vaulttest.Key
	prov   vault.KeyProvider
	kr     *vault.Keyring
}

func newKWorld(t *testing.T) *kworld {
	t.Helper()
	return newKWorldWith(t, nil)
}

// newKWorldWith is newKWorld with first as the key the installation started with, when it is not nil.
func newKWorldWith(t *testing.T, first *vaulttest.Key) *kworld {
	t.Helper()
	d := dbtest.NewMigrated(t)
	keys := vaulttest.Keys(t, 3)
	if first != nil {
		keys[0] = *first
	}
	d.UseKEK(t, keys[0].Version)
	k := &kworld{d: d, admin: d.Open(t, store.RoleAdmin), gw: d.Open(t, store.RoleGateway), worker: d.Open(t, store.RoleWorker), keys: keys}
	k.useProvider(t, vaulttest.Provider(t, keys[0]))
	return k
}

func (k *kworld) useProvider(t *testing.T, p vault.KeyProvider) {
	t.Helper()
	kr, err := vault.NewKeyring(vault.KeyringOptions{DB: k.admin, Provider: p})
	if err != nil {
		t.Fatal(err)
	}
	k.prov, k.kr = p, kr
}

// orgKey creates the next version of the organization key, in platform scope, and returns its number.
func (k *kworld) orgKey(t *testing.T, org organization.ID) int32 {
	t.Helper()
	var v int32
	err := k.admin.Platform(ctx(t), func(c context.Context, tx store.Tx) error {
		var err error
		v, err = k.kr.CreateOrganizationKey(c, tx, org)
		return err
	})
	if err != nil {
		t.Fatalf("create the organization key: %v", err)
	}
	return v
}

// rotateOrganization makes the active version of the organization key retiring and creates the next one.
func (k *kworld) rotateOrganization(t *testing.T, org organization.ID, active int32) int32 {
	t.Helper()
	var v int32
	err := k.admin.Platform(ctx(t), func(c context.Context, tx store.Tx) error {
		if _, err := queries.New(tx).SetOrganizationKEKState(c, queries.SetOrganizationKEKStateParams{State: "retiring", OrganizationID: org.String(), Version: active}); err != nil {
			return err
		}
		var err error
		v, err = k.kr.CreateOrganizationKey(c, tx, org)
		return err
	})
	if err != nil {
		t.Fatalf("rotate the organization key: %v", err)
	}
	return v
}

// rotateInstallation activates the next installation key and moves the keyring to a provider that wraps with it
// and still unwraps with the previous ones.
func (k *kworld) rotateInstallation(t *testing.T) {
	t.Helper()
	if got := k.d.ActivateKEK(t, k.keys[1].Version); got != "activated" {
		t.Fatalf("activate the next installation key: %q", got)
	}
	k.useProvider(t, vaulttest.Provider(t, k.keys[1], k.keys[0]))
}

// rewrapper is a re-wrap job on the worker pool and the keyring of the world.
func (k *kworld) rewrapper() *vault.Rewrapper {
	return &vault.Rewrapper{DB: k.worker, Keyring: k.kr}
}

type wrapped struct {
	kek   string
	bytes []byte
}

// wrap wraps a data key in the session of the tenant, as the sealer does (data key version 1).
func (k *kworld) wrap(t *testing.T, tid tenant.ID, plain []byte) wrapped {
	t.Helper()
	var w wrapped
	err := k.admin.WithTenant(ctx(t), tid, func(c context.Context, tx store.Tx) error {
		var err error
		w.kek, w.bytes, err = k.kr.WrapDataKey(c, tx, tid, 1, plain)
		return err
	})
	if err != nil {
		t.Fatalf("wrap: %v", err)
	}
	return w
}

func (k *kworld) unwrap(t *testing.T, kr *vault.Keyring, tid tenant.ID, version int32, w wrapped) ([]byte, error) {
	t.Helper()
	var out []byte
	err := k.admin.WithTenant(ctx(t), tid, func(c context.Context, tx store.Tx) error {
		var err error
		out, err = kr.UnwrapDataKey(c, tx, tid, version, w.kek, w.bytes)
		return err
	})
	return out, err
}

func (k *kworld) sealer(t *testing.T) *vault.Sealer {
	t.Helper()
	s, err := vault.NewSealer(k.kr, gatewayDomain(t))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// credential seals a value for the tenant and stores it as a credential; it returns its ID.
func (k *kworld) credential(t *testing.T, tid tenant.ID, plain string) string {
	t.Helper()
	w := &vworld{d: k.d, admin: k.admin, gw: k.gw}
	return w.createCredential(t, k.sealer(t), tid, "openai", "label", plain)
}

// opens reports whether a new unsealer on the keyring opens the credential to want.
func (k *kworld) opens(t *testing.T, kr *vault.Keyring, tid tenant.ID, id, want string) error {
	t.Helper()
	var version int32
	var sealed []byte
	if err := k.d.Super(t).QueryRow(ctx(t), `SELECT key_version, secret FROM pandokos.provider_credential WHERE id = $1::uuid`, id).Scan(&version, &sealed); err != nil {
		t.Fatal(err)
	}
	u, err := vault.NewUnsealer(vault.UnsealerOptions{Domain: gatewayDomain(t), DB: k.gw, Keyring: kr, Logger: newLogger(&testutil.LogBuffer{}), DataKeyTTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	got, err := u.Unseal(ctx(t), tid, id, version, sealed)
	if err != nil {
		return err
	}
	if got.Reveal() != want {
		t.Fatalf("the credential opens to another value")
	}
	return nil
}

// newOrgTenant is a tenant of a new organization that has its first key, after the completion.
func (k *kworld) newOrgTenant(t *testing.T, name string) (organization.ID, tenant.ID) {
	t.Helper()
	org := k.d.NewOrganization(t)
	k.orgKey(t, org)
	return org, k.d.SeedOrganizationTenant(t, org, name)
}

// T-1426 is the organization form: the bytes (0x03, the version, the wrapped key), the round trip, and a changed
// organization, tenant, data key version or key version failing to open.
func TestOrganizationForm(t *testing.T) {
	k := newKWorld(t)
	k.d.CompleteUpgrade(t)
	org, tid := k.newOrgTenant(t, "form")
	plain := bytes.Repeat([]byte{7}, 32)
	w := k.wrap(t, tid, plain)
	if w.bytes[0] != 0x03 || len(w.bytes) != 65 {
		t.Fatalf("form byte %#x, length %d", w.bytes[0], len(w.bytes))
	}
	if w.kek != k.keys[0].Version {
		t.Errorf("the label is %q, want the installation version %q", w.kek, k.keys[0].Version)
	}
	got, err := k.unwrap(t, k.kr, tid, 1, w)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("round trip: %v", err)
	}
	for name, mutate := range map[string]func([]byte) []byte{
		"key version": func(b []byte) []byte { c := bytes.Clone(b); c[4] ^= 1; return c },
		"nonce":       func(b []byte) []byte { c := bytes.Clone(b); c[6] ^= 1; return c },
		"body":        func(b []byte) []byte { c := bytes.Clone(b); c[len(c)-1] ^= 1; return c },
		"length":      func(b []byte) []byte { return b[:len(b)-1] },
	} {
		if _, err := k.unwrap(t, k.kr, tid, 1, wrapped{w.kek, mutate(w.bytes)}); err == nil {
			t.Errorf("a changed %s opens", name)
		}
	}
	if _, err := k.unwrap(t, k.kr, tid, 2, w); err == nil {
		t.Error("a changed data key version opens")
	}
	other := k.d.SeedOrganizationTenant(t, org, "other")
	if _, err := k.unwrap(t, k.kr, other, 1, w); err == nil {
		t.Error("a data key of another tenant opens")
	}
}

// T-1427 is the form of new data keys: the v0.4 form before completion, the organization form after it.
func TestFormBeforeAndAfterCompletion(t *testing.T) {
	k := newKWorld(t)
	_, tid := k.newOrgTenant(t, "completion")
	before := k.wrap(t, tid, bytes.Repeat([]byte{1}, 32))
	if before.bytes[0] == 0x03 {
		t.Fatal("organization form before completion")
	}
	if done, err := k.kr.UpgradeComplete(ctx(t)); err != nil || done {
		t.Fatalf("complete before the command: %v, %v", done, err)
	}
	k.d.CompleteUpgrade(t)
	if done, err := k.kr.UpgradeComplete(ctx(t)); err != nil || !done {
		t.Fatalf("complete after the command: %v, %v", done, err)
	}
	after := k.wrap(t, tid, bytes.Repeat([]byte{1}, 32))
	if after.bytes[0] != 0x03 {
		t.Fatalf("form after completion %#x", after.bytes[0])
	}
	// The v0.4 form still opens.
	if _, err := k.unwrap(t, k.kr, tid, 1, before); err != nil {
		t.Errorf("the v0.4 form after completion: %v", err)
	}
}

// T-1429 is that no key opens two organizations.
func TestKeyOpensOneOrganization(t *testing.T) {
	k := newKWorld(t)
	k.d.CompleteUpgrade(t)
	_, ta := k.newOrgTenant(t, "a")
	_, tb := k.newOrgTenant(t, "b")
	w := k.wrap(t, ta, bytes.Repeat([]byte{2}, 32))
	if _, err := k.unwrap(t, k.kr, tb, 1, w); err == nil {
		t.Fatal("the data key of a tenant of A opens in B")
	}
}

// T-1430 is the organization rotation: the old version retires then is retired and nulled, and secrets open
// throughout on a second keyring whose cache the notification dropped. The saved bytes of the old form no longer
// open once the version is destroyed: the data key row names the new one.
func TestOrganizationRotation(t *testing.T) {
	k := newKWorld(t)
	k.d.CompleteUpgrade(t)
	org, tid := k.newOrgTenant(t, "rot")
	id := k.credential(t, tid, "synthetic-rotation-value")
	saved := k.dataKey(t, tid)
	second, err := vault.NewKeyring(vault.KeyringOptions{DB: k.admin, Provider: k.prov})
	if err != nil {
		t.Fatal(err)
	}
	if err := k.opens(t, second, tid, id, "synthetic-rotation-value"); err != nil {
		t.Fatal(err)
	}
	k.rotateOrganization(t, org, 1)
	second.Invalidate(org)
	if err := k.opens(t, second, tid, id, "synthetic-rotation-value"); err != nil {
		t.Fatalf("while the old version retires: %v", err)
	}
	if err := k.rewrapper().Pass(ctx(t)); err != nil {
		t.Fatal(err)
	}
	second.Invalidate(org)
	if err := k.opens(t, second, tid, id, "synthetic-rotation-value"); err != nil {
		t.Fatalf("after the rotation: %v", err)
	}
	if n := k.d.Count(t, `SELECT count(*)::int FROM pandokos.organization_kek WHERE organization_id = $1::uuid AND state = 'retired' AND wrapped_key IS NULL AND kek_version IS NULL`, org.String()); n != 1 {
		t.Errorf("%d retired and nulled versions, want 1", n)
	}
	if now := k.dataKey(t, tid); bytes.Equal(now, saved) {
		t.Error("the data key row did not change")
	}
	if _, err := k.unwrap(t, k.kr, tid, 1, wrapped{k.keys[0].Version, saved}); err == nil {
		t.Error("the saved form opens after its key version was destroyed")
	}
}

func (k *kworld) dataKey(t *testing.T, tid tenant.ID) []byte {
	t.Helper()
	var b []byte
	if err := k.d.Super(t).QueryRow(ctx(t), `SELECT wrapped_key FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid`, tid.String()).Scan(&b); err != nil {
		t.Fatal(err)
	}
	return b
}

// T-1431 is the installation rotation: organization keys rewrapped, data keys relabelled, the old installation
// version retired; the data keys keep their bytes.
func TestInstallationRotation(t *testing.T) {
	k := newKWorld(t)
	k.d.CompleteUpgrade(t)
	org, tid := k.newOrgTenant(t, "inst")
	id := k.credential(t, tid, "synthetic-installation-value")
	before := k.dataKey(t, tid)
	k.rotateInstallation(t)
	if err := k.opens(t, k.kr, tid, id, "synthetic-installation-value"); err != nil {
		t.Fatalf("after the activation: %v", err)
	}
	if err := k.rewrapper().Pass(ctx(t)); err != nil {
		t.Fatal(err)
	}
	if err := k.opens(t, k.kr, tid, id, "synthetic-installation-value"); err != nil {
		t.Fatalf("after the installation rotation: %v", err)
	}
	if after := k.dataKey(t, tid); !bytes.Equal(after, before) {
		t.Error("the bytes of the data key changed: only its label moves")
	}
	if got := k.d.Count(t, `SELECT count(*)::int FROM pandokos.organization_kek WHERE organization_id = $1::uuid AND kek_version = $2`, org.String(), k.keys[1].Version); got != 1 {
		t.Errorf("%d organization keys under the new installation version, want 1", got)
	}
	if got := k.d.Count(t, `SELECT count(*)::int FROM pandokos.kek_version WHERE id = $1 AND state = 'retired'`, k.keys[0].Version); got != 1 {
		t.Error("the old installation version is not retired")
	}
	// A provider that no longer holds the old key opens it still.
	only, err := vault.NewKeyring(vault.KeyringOptions{DB: k.admin, Provider: vaulttest.Provider(t, k.keys[1])})
	if err != nil {
		t.Fatal(err)
	}
	if err := k.opens(t, only, tid, id, "synthetic-installation-value"); err != nil {
		t.Fatalf("without the old installation key: %v", err)
	}
}

// T-1433 is the erasure: after organization_erase the saved copies of the tenants' data key rows cannot be
// opened although the installation key is available.
func TestErasureDestroysKeys(t *testing.T) {
	k := newKWorld(t)
	k.d.CompleteUpgrade(t)
	org, tid := k.newOrgTenant(t, "erase")
	w := k.wrap(t, tid, bytes.Repeat([]byte{5}, 32))
	k.d.CompleteDeletion(t, tid)
	k.d.RequestOrganizationDeletion(t, org)
	k.d.EraseOrganization(t, org)
	k.kr.Invalidate(org)
	if _, err := k.unwrap(t, k.kr, tid, 1, w); err == nil {
		t.Fatal("a saved data key opens after the erasure")
	}
	if n := k.d.Count(t, `SELECT count(*)::int FROM pandokos.organization_kek WHERE organization_id = $1::uuid AND wrapped_key IS NOT NULL`, org.String()); n != 0 {
		t.Errorf("%d organization keys survive the erasure", n)
	}
}

// T-1434 is the canaries: the bytes of an organization key and of a data key appear in no log line, error,
// formatted value or audit row.
func TestOrganizationKeyCanaries(t *testing.T) {
	k := newKWorld(t)
	k.d.CompleteUpgrade(t)
	org, tid := k.newOrgTenant(t, "canary")
	canary := []byte("CANARY-DEK-0123456789abcdefghij!")
	// The keyring itself logs at debug level: what it writes is part of what the canaries look for.
	logs := &testutil.LogBuffer{}
	kr, err := vault.NewKeyring(vault.KeyringOptions{DB: k.admin, Provider: k.prov, Logger: newLogger(logs)})
	if err != nil {
		t.Fatal(err)
	}
	k.kr = kr
	w := k.wrap(t, tid, canary)
	var seen []string
	note := func(err error) {
		if err != nil {
			seen = append(seen, err.Error(), fmt.Sprintf("%v|%+v|%#v", err, err, err))
		}
	}
	_, err = k.unwrap(t, k.kr, tid, 1, wrapped{w.kek, w.bytes[:len(w.bytes)-1]})
	if err == nil {
		t.Fatal("a truncated key opens")
	}
	note(err)
	_, err = k.unwrap(t, k.kr, tid, 2, w)
	note(err)
	other := k.d.SeedOrganizationTenant(t, org, "canary-other")
	_, err = k.unwrap(t, k.kr, other, 1, w)
	note(err)

	// The key of the organization is read back through the provider: the bytes the canary looks for.
	var orgWrapped []byte
	k.d.SuperQueryRow(t, `SELECT wrapped_key FROM pandokos.organization_kek WHERE organization_id = $1::uuid AND state = 'active'`, &orgWrapped, org.String())
	var orgKey []byte
	err = k.admin.WithTenant(ctx(t), tid, func(c context.Context, _ store.Tx) error {
		var err error
		orgKey, err = k.prov.Unwrap(c, k.keys[0].Version, orgWrapped, vault.OrganizationKeyAAD(org, 1))
		return err
	})
	if err != nil {
		t.Fatalf("read back the organization key: %v", err)
	}
	r := k.rewrapper()
	r.Logger = newLogger(logs)
	note(r.Pass(ctx(t)))
	seen = append(seen, fmt.Sprintf("%v %+v %#v %s", k.kr, k.kr, k.kr, k.kr))
	rows, err := k.d.Super(t).Query(ctx(t), `SELECT detail::text FROM pandokos.organization_audit_event WHERE organization_id = $1::uuid UNION ALL SELECT detail::text FROM pandokos.platform_audit_event`, org.String())
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		seen = append(seen, s)
	}
	rows.Close()
	seen = append(seen, logs.String())
	for _, secretBytes := range [][]byte{canary, orgKey, w.bytes} {
		for _, s := range seen {
			if strings.Contains(s, string(secretBytes)) || strings.Contains(s, fmt.Sprintf("%x", secretBytes)) {
				t.Fatalf("secret bytes appear in %q", s)
			}
		}
	}
}

// T-1436 is the provider credentials of the gateway module: sealed in a new tenant with a data key of the
// organization form, and a module source calling an unwrap method of the keyring fails the source check.
func TestGatewaySealsWithOrganizationForm(t *testing.T) {
	k := newKWorld(t)
	k.d.CompleteUpgrade(t)
	_, tid := k.newOrgTenant(t, "gw")
	id := k.credential(t, tid, "synthetic-gateway-value")
	var form int
	k.d.SuperQueryRow(t, `SELECT get_byte(wrapped_key, 0) FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid`, &form, tid.String())
	if form != 3 || id == "" {
		t.Errorf("form %d", form)
	}
	if err := k.opens(t, k.kr, tid, id, "synthetic-gateway-value"); err != nil {
		t.Fatalf("the credential does not open: %v", err)
	}
	src, err := os.ReadFile("../../modules/llmgateway/credentials/opener.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(src), ".UnwrapDataKey(") || strings.Contains(string(src), ".WrapDataKey(") {
		t.Error("the gateway module calls a wrap or unwrap method of the keyring")
	}
}
