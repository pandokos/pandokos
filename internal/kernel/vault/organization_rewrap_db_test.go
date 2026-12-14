//go:build sprint131c3

// The tests of the rewrap with organization keys (T-1428, T-1432) need the rewrap of part C3 of sprint 13.1,
// which deletes the build constraint above and adapts the calls to the signatures it chooses.
package vault_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/vault"
)

// T-1428 is the v0.4 sealed fixture (test/fixtures/vault/v0.4-sealed.json, unchanged): it opens after 0021,
// after adoption, after completion, during the rewrap (stopped half way), after it, after an organization
// rotation and after an installation rotation.
func TestV04SealedOpensThroughout(t *testing.T) {
	k := newKWorld(t)
	raw, err := os.ReadFile("../../../test/fixtures/vault/v0.4-sealed.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx map[string]any
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	opens := func(step string) {
		t.Helper()
		if err := k.d.OpenV04Fixture(t, k.kr, fx); err != nil {
			t.Fatalf("the fixture does not open %s: %v", step, err)
		}
	}
	opens("after 0021")
	k.d.AdoptTenants(t)
	opens("after adoption")
	k.d.CompleteUpgrade(t)
	opens("after completion")
	r := &vault.Rewrapper{DB: k.admin, Provider: k.prov, Keyring: k.kr, StopAfter: 1}
	_ = r.Pass(ctx(t))
	opens("during the rewrap")
	r.StopAfter = 0
	if err := r.Pass(ctx(t)); err != nil {
		t.Fatal(err)
	}
	opens("after the rewrap")
	org := k.d.FixtureOrganization(t)
	if err := k.kr.RewrapOrganizationKey(ctx(t), org); err != nil {
		t.Fatal(err)
	}
	opens("after an organization rotation")
	k.d.RotateInstallationKEK(t)
	_ = r.Pass(ctx(t))
	opens("after an installation rotation")
}

// T-1432 is that the rewrap resumes after a failure between any two steps and is safe with two workers.
func TestRewrapResumesAndIsSafeWithTwoWorkers(t *testing.T) {
	k := newKWorld(t)
	k.d.CompleteUpgrade(t)
	org := k.d.NewOrganization(t)
	for i := 0; i < 4; i++ {
		tid := k.d.SeedOrganizationTenant(t, org, "w"+string(rune('a'+i)))
		k.wrap(t, tid, make([]byte, 32), nil)
	}
	for stop := 1; stop <= 4; stop++ {
		r := &vault.Rewrapper{DB: k.admin, Provider: k.prov, Keyring: k.kr, StopAfter: stop}
		_ = r.Pass(ctx(t))
	}
	done := make(chan error, 2)
	for i := 0; i < 2; i++ {
		r := &vault.Rewrapper{DB: k.admin, Provider: k.prov, Keyring: k.kr}
		go func() { done <- r.Pass(ctx(t)) }()
	}
	for i := 0; i < 2; i++ {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}
