package psgateway_test

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/store"
	kernelvault "github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psgateway"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// A call with a scope on the tables, with the role of the gateway: the policy and its sealed terms are read, the
// scope is made, a second call gives the same tokens, and the two rows of the audit log are written.
func TestDatabase(t *testing.T) {
	d := dbtest.NewMigrated(t)
	provider := vaulttest.ProviderFor(t, d)
	ctx, cancel := context.WithTimeout(authz.WithPrincipal(context.Background(),
		authz.Principal{Kind: authz.KindPlatform, ID: "test", Name: "test"}), 2*time.Minute)
	t.Cleanup(cancel)
	// As a process of each role has them: a keyring and a store on the pool of the role.
	over := func(role store.Role) *psstore.Store {
		db := d.Open(t, role)
		ring, err := kernelvault.NewKeyring(kernelvault.KeyringOptions{Provider: provider, DB: db})
		if err != nil {
			t.Fatal(err)
		}
		return psstore.New(psstore.Options{DB: db, Keys: ring, Lists: names.Load()})
	}
	id := d.SeedTenant(t, "acme")
	if _, err := over(store.RoleAdmin).PutPolicy(ctx, id, policy.Policy{Name: "standard", Default: true,
		Kinds: []canon.Kind{canon.Email}, OrdinaryWords: "second_sign", Unreadable: "refuse", Analyse: "all",
		Content:      policy.Content{Terms: []policy.Terms{{Label: "CLIENT", Values: []string{"Zanzibar"}}}},
		ExemptModels: []string{"openai/m-free"}}, true, nil); err != nil {
		t.Fatal(err)
	}
	g := psgateway.New(psgateway.Options{Store: psgateway.Database(over(store.RoleGateway))})
	c := psgateway.Call{Tenant: id, Account: "0199a000-0000-7000-8000-000000000001", RequestID: "r-1", Provider: "openai",
		Model: "m-1", Operation: "chat.completions", Scope: "s1",
		Texts: []psgateway.Input{{Value: "Zanzibar at a@example.com"}}}
	var first string
	for range 2 {
		s, err := g.Begin(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		if first == "" {
			first = s.Texts()[0]
		} else if s.Texts()[0] != first {
			t.Error("the second call gives other tokens")
		}
		_, out := feed(t, s.NewText(false, false), s.Texts()[0])
		if out != c.Texts[0].Value {
			t.Error("the answer is not restored")
		}
		if err := s.End(ctx, true); err != nil {
			t.Fatal(err)
		}
	}
	c.Model = "m-free"
	for range 2 {
		if s, err := g.Begin(ctx, c); err != nil || s.State() != psgateway.StateExemptModel {
			t.Fatal(err)
		}
	}
	for action, want := range map[string]int{"pseudonymization.restore_gateway": 2, "pseudonymization.exempt_traffic": 1} {
		if n := d.Count(t, `SELECT count(*) FROM pandokos.audit_event WHERE action = $1`, action); n != want {
			t.Errorf("%s: %d rows", action, n)
		}
	}
}
