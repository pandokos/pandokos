package pseudonymization_test

// What the protection of a call needs of the database, over the store and the gateway's part without the binary: the
// data key, which the role of the gateway cannot make, and the deletion of the entries of token-shaped input, the
// only one that role may do.

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	kernelvault "github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psgateway"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// overRole gives the store a process of a role has: a keyring and a pool of that role.
func overRole(t *testing.T, d *dbtest.Database) func(store.Role) *psstore.Store {
	t.Helper()
	provider := vaulttest.ProviderFor(t, d)
	return func(role store.Role) *psstore.Store {
		db := d.Open(t, role)
		ring, err := kernelvault.NewKeyring(kernelvault.KeyringOptions{Provider: provider, DB: db})
		if err != nil {
			t.Fatal(err)
		}
		return psstore.New(psstore.Options{DB: db, Keys: ring})
	}
}

// overGateway is the gateway's protection over the store of its role, with a recognizer whose catalogue was read.
func overGateway(t *testing.T, over func(store.Role) *psstore.Store) *psgateway.Gateway {
	t.Helper()
	client := newRecognizer(t).client(t)
	if _, err := client.Info(ctxFor(t)); err != nil {
		t.Fatal(err)
	}
	return psgateway.New(psgateway.Options{Store: psgateway.Database(over(store.RoleGateway)), Recognizer: client,
		MaxCharacters: 1 << 20, MaxNewValues: 2000, ProtectTimeout: time.Minute, Concurrency: 2, CacheBytes: 1 << 20,
		CacheAge: time.Hour})
}

// plainPolicy is a default policy with nothing to seal.
func plainPolicy(name string) policy.Policy {
	return policy.Policy{Name: name, Default: true, Kinds: []scope.Kind{scope.KindEmail},
		Unreadable: "refuse", Analyse: "all"}
}

func scopedCall(id tenant.ID, scope string, texts ...string) psgateway.Call {
	c := psgateway.Call{Tenant: id, Account: "0199a000-0000-7000-8000-000000000001", RequestID: "r-1",
		Provider: "openai", Model: "m-1", Operation: "chat.completions", Scope: scope}
	for _, x := range texts {
		c.Texts = append(c.Texts, psgateway.Input{Value: x})
	}
	return c
}

func dataKeys(t *testing.T, d *dbtest.Database, id tenant.ID) (keys, rows int) {
	t.Helper()
	return d.Count(t, `SELECT count(*) FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid`, id.String()),
		d.Count(t, `SELECT count(*) FROM pandokos.audit_event WHERE tenant_id = $1::uuid AND action = 'data_key.create'`, id.String())
}

func TestPolicyWritesMakeTheDataKey(t *testing.T) {
	t.Parallel()
	d := newDB(t)
	over := overRole(t, d)
	admin, gateway := over(store.RoleAdmin), overGateway(t, over)
	put := func(t *testing.T, id tenant.ID, name string) {
		t.Helper()
		if _, err := admin.PutPolicy(asPlatform(t), id, plainPolicy(name), true, nil); err != nil {
			t.Fatal(err)
		}
	}
	protects := func(t *testing.T, id tenant.ID, scope string) {
		t.Helper()
		if _, err := gateway.Begin(asPlatform(t), scopedCall(id, scope, "scrivi a "+address(1))); err != nil {
			t.Errorf("a call with a scope: %v", err)
		}
	}
	one := func(t *testing.T, id tenant.ID, rows int) {
		t.Helper()
		if k, a := dataKeys(t, d, id); k != 1 || a != rows {
			t.Errorf("%d data keys and %d rows of their creation, want 1 and %d", k, a, rows)
		}
	}

	t.Run("a policy with nothing to seal, once", func(t *testing.T) {
		id := d.SeedTenant(t, "key-policy")
		if k, _ := dataKeys(t, d, id); k != 0 {
			t.Fatalf("the tenant starts with %d data keys", k)
		}
		put(t, id, "standard")
		put(t, id, "standard")
		one(t, id, 1)
		protects(t, id, "s1")
	})
	t.Run("a binding written again after the key is gone", func(t *testing.T) {
		id := d.SeedTenant(t, "key-binding")
		put(t, id, "standard")
		account := d.SeedServiceAccount(t, id, "bound")
		bind := func() {
			if _, err := admin.SetBinding(asPlatform(t), id, account, psstore.Target{Policy: "standard"}, true, nil); err != nil {
				t.Fatal(err)
			}
		}
		bind()
		// As after the recovery from a lost key-encryption key, which removes the data keys and keeps the bindings.
		if _, err := d.Super(t).Exec(ctxFor(t), `DELETE FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid`, id.String()); err != nil {
			t.Fatal(err)
		}
		bind()
		one(t, id, 2)
		protects(t, id, "s1")
	})
	t.Run("two at once", func(t *testing.T) {
		id := d.SeedTenant(t, "key-both")
		account := d.SeedServiceAccount(t, id, "bound")
		var wg sync.WaitGroup
		for i := range 4 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ctx := asPlatform(t)
				var err error
				if i%2 == 0 {
					_, err = admin.PutPolicy(ctx, id, plainPolicy("p"+strconv.Itoa(i)), true, nil)
				} else {
					_, err = admin.SetBinding(ctx, id, account, psstore.Target{Exempt: true}, true, nil)
				}
				if err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
		one(t, id, 1)
	})
}

// A tenant has its data key from the transaction that created it, so a policy or a binding written by an earlier
// release has one too.
func TestTenantHasADataKeyFromItsCreation(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if n := w.count(t, `SELECT count(*)::int FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid`, w.tid); n != 1 {
		t.Errorf("%d data keys", n)
	}
}

// A call that adds token-shaped input past the bound of 1,000 entries of a scope goes through the role of the
// gateway: the oldest give way.
func TestGatewayTextsGiveWay(t *testing.T) {
	t.Parallel()
	d := newDB(t)
	over := overRole(t, d)
	id := d.SeedTenant(t, "texts")
	if _, err := over(store.RoleAdmin).PutPolicy(asPlatform(t), id, plainPolicy("standard"), true, nil); err != nil {
		t.Fatal(err)
	}
	g := overGateway(t, over)
	shaped := func(from, n int) string {
		var b strings.Builder
		for i := range n {
			b.WriteString("<EMAIL_" + strconv.Itoa(from+i) + "> ")
		}
		return b.String()
	}
	// One call takes at most 500 token-shaped parts: the third one passes the bound.
	for _, from := range []int{1000, 2000, 3000} {
		ctx, cancel := context.WithCancel(asPlatform(t))
		defer cancel()
		if _, err := g.Begin(ctx, scopedCall(id, "s1", shaped(from, 400))); err != nil {
			t.Fatalf("the call from %d: %v", from, err)
		}
	}
	if n := d.Count(t, `SELECT count(*) FROM pandokos.pseudonymization_entry WHERE tenant_id = $1::uuid AND kind = 'text'`, id.String()); n != 1000 {
		t.Errorf("%d entries of token-shaped input, want 1000", n)
	}
}
