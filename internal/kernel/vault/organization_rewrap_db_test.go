// The tests of the rewrap with organization keys (T-1428, T-1432).
package vault_test

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// v04Fixture is test/fixtures/vault/v0.4-sealed.json, the fields the test reads.
type v04Fixture struct {
	KEKFile        string `json:"kek_file"`
	KEKVersion     string `json:"kek_version"`
	Tenant         string `json:"tenant"`
	DataKeyVersion int32  `json:"data_key_version"`
	WrappedDataKey string `json:"wrapped_dek"`
	Credentials    []struct {
		ID        string `json:"id"`
		Plaintext string `json:"plaintext"`
		Sealed    string `json:"sealed"`
	} `json:"credentials"`
	Named []struct {
		Kind      string `json:"kind"`
		Object    string `json:"object"`
		Plaintext string `json:"plaintext"`
		Sealed    string `json:"sealed"`
	} `json:"named"`
}

// fixtureWorld is a database with the data that a v0.4 installation sealed: the key of the fixture is the active
// installation key, and the tenant of the fixture, in an organization of its own, has the data key of the fixture.
func fixtureWorld(t *testing.T) (*kworld, v04Fixture, tenant.ID) {
	t.Helper()
	raw, err := os.ReadFile("../../../test/fixtures/vault/v0.4-sealed.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx v04Fixture
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	key := vaulttest.Key{Secret: secret.New(fx.KEKFile), Version: fx.KEKVersion}
	k := newKWorldWith(t, &key)
	k.useProvider(t, vaulttest.Provider(t, key))
	tid, err := tenant.ParseID(fx.Tenant)
	if err != nil {
		t.Fatal(err)
	}
	wrapped, err := hex.DecodeString(fx.WrappedDataKey)
	if err != nil {
		t.Fatal(err)
	}
	conn := k.d.Super(t)
	for _, sql := range []string{
		`WITH o AS (INSERT INTO pandokos.organization (name, max_tenants) VALUES ('v04-fixture', 1) RETURNING id),
			t AS (INSERT INTO pandokos.tenant (id, name) VALUES ($1::uuid, 'v04-fixture') RETURNING id)
			INSERT INTO pandokos.organization_tenant (tenant_id, organization_id) SELECT t.id, o.id FROM t, o`,
		`UPDATE pandokos.tenant SET state = 'active' WHERE id = $1::uuid`,
	} {
		if _, err := conn.Exec(ctx(t), sql, tid.String()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := conn.Exec(ctx(t), `INSERT INTO pandokos.tenant_data_key (tenant_id, version, kek_version, wrapped_key) VALUES ($1::uuid, $2, $3, $4)`,
		tid.String(), fx.DataKeyVersion, fx.KEKVersion, wrapped); err != nil {
		t.Fatal(err)
	}
	return k, fx, tid
}

// opensFixture opens every sealed value of the fixture through a new unsealer on the keyring of the world.
func (k *kworld) opensFixture(t *testing.T, fx v04Fixture, tid tenant.ID) error {
	t.Helper()
	u, err := vault.NewUnsealer(vault.UnsealerOptions{Domain: gatewayDomain(t), DB: k.gw, Keyring: k.kr, Logger: newLogger(&testutil.LogBuffer{}), DataKeyTTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range fx.Credentials {
		sealed, err := hex.DecodeString(c.Sealed)
		if err != nil {
			t.Fatal(err)
		}
		got, err := u.Unseal(ctx(t), tid, c.ID, fx.DataKeyVersion, sealed)
		if err != nil {
			return err
		}
		if got.Reveal() != c.Plaintext {
			t.Fatal("a credential of the fixture opens to another value")
		}
	}
	for _, n := range fx.Named {
		sealed, err := hex.DecodeString(n.Sealed)
		if err != nil {
			t.Fatal(err)
		}
		err = k.admin.WithTenant(ctx(t), tid, func(c context.Context, tx store.Tx) error {
			got, err := vault.OpenNamed(c, tx, k.kr, tid, vault.SecretKind(n.Kind), n.Object, fx.DataKeyVersion, sealed)
			if err == nil && got.Reveal() != n.Plaintext {
				t.Fatal("a named secret of the fixture opens to another value")
			}
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// T-1428 is the v0.4 sealed fixture (test/fixtures/vault/v0.4-sealed.json, unchanged): it opens after 0021,
// after completion, during the rewrap (stopped half way), after it, after an organization
// rotation and after an installation rotation.
func TestV04SealedOpensThroughout(t *testing.T) {
	k, fx, tid := fixtureWorld(t)
	opens := func(step string) {
		t.Helper()
		if err := k.opensFixture(t, fx, tid); err != nil {
			t.Fatalf("the fixture does not open %s: %v", step, err)
		}
	}
	form := func() int {
		var f int
		k.d.SuperQueryRow(t, `SELECT get_byte(wrapped_key, 0) FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid`, &f, tid.String())
		return f
	}
	opens("after 0021")
	k.d.CompleteUpgrade(t)
	opens("after completion")
	if form() == 3 {
		t.Fatal("the completion alone moved a data key")
	}
	r := k.rewrapper()
	r.StopAfter = 1
	// The fixture has one data key: the pass may end with it moved. The stop itself, with several data keys, is
	// exercised by T-1432.
	_ = r.Pass(ctx(t))
	opens("during the rewrap")
	r.StopAfter = 0
	if err := r.Pass(ctx(t)); err != nil {
		t.Fatal(err)
	}
	opens("after the rewrap")
	if form() != 3 {
		t.Fatalf("the data key is in the form %d after the rewrap", form())
	}
	var orgID string
	k.d.SuperQueryRow(t, `SELECT organization_id::text FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid`, &orgID, tid.String())
	org, err := organization.ParseID(orgID)
	if err != nil {
		t.Fatal(err)
	}
	k.rotateOrganization(t, org, 1)
	if err := r.Pass(ctx(t)); err != nil {
		t.Fatal(err)
	}
	k.kr.Invalidate(org)
	opens("after an organization rotation")
	k.rotateInstallation(t)
	r = k.rewrapper()
	if err := r.Pass(ctx(t)); err != nil {
		t.Fatal(err)
	}
	opens("after an installation rotation")
}

// T-1432 is that the rewrap resumes after a failure between any two steps and is safe with two workers.
func TestRewrapResumesAndIsSafeWithTwoWorkers(t *testing.T) {
	k := newKWorld(t)
	org := k.d.NewOrganization(t)
	tenants := make([]tenant.ID, 4)
	ids := make([]string, 4)
	for i := range tenants {
		tenants[i] = k.d.SeedOrganizationTenant(t, org, "w"+string(rune('a'+i)))
		ids[i] = k.credential(t, tenants[i], "synthetic-resume-value") // the v0.4 form: the upgrade is not complete
	}
	k.d.CompleteUpgrade(t)
	for stop := 1; stop <= 4; stop++ {
		r := k.rewrapper()
		r.StopAfter = stop
		_ = r.Pass(ctx(t))
		for i, tid := range tenants {
			if err := k.opens(t, k.kr, tid, ids[i], "synthetic-resume-value"); err != nil {
				t.Fatalf("after a pass stopped after %d: %v", stop, err)
			}
		}
	}
	done := make(chan error, 2)
	for i := 0; i < 2; i++ {
		r := k.rewrapper()
		go func() { done <- r.Pass(ctx(t)) }()
	}
	for i := 0; i < 2; i++ {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	if n := k.d.Count(t, `SELECT count(*)::int FROM pandokos.tenant_data_key WHERE get_byte(wrapped_key, 0) <> 3`); n != 0 {
		t.Errorf("%d data keys are not in the organization form", n)
	}
	for i, tid := range tenants {
		if err := k.opens(t, k.kr, tid, ids[i], "synthetic-resume-value"); err != nil {
			t.Errorf("after the two workers: %v", err)
		}
	}
}
