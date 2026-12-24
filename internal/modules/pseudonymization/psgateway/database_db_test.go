package psgateway_test

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	kernelvault "github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psgateway"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// tables is one tenant in a database, with the store of the administration and that of the gateway, each with the
// pool and the keyring of its role.
type tables struct {
	t       *testing.T
	ctx     context.Context
	d       *dbtest.Database
	id      tenant.ID
	admin   *psstore.Store
	gateway psgateway.Store
}

func newTables(t *testing.T, content policy.Content) *tables {
	t.Helper()
	d := dbtest.NewMigrated(t)
	provider := vaulttest.ProviderFor(t, d)
	ctx, cancel := context.WithTimeout(authz.WithPrincipal(context.Background(),
		authz.Principal{Kind: authz.KindPlatform, ID: "test", Name: "test"}), 2*time.Minute)
	t.Cleanup(cancel)
	over := func(role store.Role) *psstore.Store {
		db := d.Open(t, role)
		ring, err := kernelvault.NewKeyring(kernelvault.KeyringOptions{Provider: provider, DB: db})
		if err != nil {
			t.Fatal(err)
		}
		return psstore.New(psstore.Options{DB: db, Keys: ring, Lists: names.Load()})
	}
	b := &tables{t: t, ctx: ctx, d: d, id: d.SeedTenant(t, "acme"), admin: over(store.RoleAdmin),
		gateway: psgateway.Database(over(store.RoleGateway))}
	if _, err := b.admin.PutPolicy(ctx, b.id, policy.Policy{Name: "standard", Default: true,
		Kinds: []canon.Kind{canon.Email}, OrdinaryWords: "second_sign", Unreadable: "refuse", Analyse: "all",
		Content: content, ExemptModels: []string{"openai/m-free"}}, true, nil); err != nil {
		t.Fatal(err)
	}
	return b
}

func (b *tables) call(name, text string) psgateway.Call {
	return psgateway.Call{Tenant: b.id, Account: "0199a000-0000-7000-8000-000000000001", RequestID: "r-1",
		Provider: "openai", Model: "m-1", Operation: "chat.completions", Scope: name,
		Texts: []psgateway.Input{{Value: text}}}
}

func (b *tables) count(sql string, args ...any) int { return b.d.Count(b.t, sql, args...) }

func (b *tables) exec(sql string, args ...any) {
	b.t.Helper()
	if _, err := b.d.SharedSuper(b.t).Exec(b.ctx, sql, args...); err != nil {
		b.t.Fatal(err)
	}
}

// entries counts the entries of the scope of a name.
func (b *tables) entries(name string) int {
	b.t.Helper()
	_, meta, err := b.admin.Read(b.ctx, b.id, name)
	if err != nil {
		b.t.Fatal(err)
	}
	return b.count(`SELECT count(*) FROM pandokos.pseudonymization_entry WHERE scope_id = $1::uuid`, meta.ID)
}

// A call with a scope on the tables, with the role of the gateway: the policy and its sealed terms are read, the
// scope is made, a second call gives the same tokens, and the two rows of the audit log are written.
func TestDatabase(t *testing.T) {
	b := newTables(t, policy.Content{Terms: []policy.Terms{{Label: "CLIENT", Values: []string{"Zanzibar"}}}})
	g := psgateway.New(psgateway.Options{Store: b.gateway})
	c := b.call("s1", "Zanzibar at a@example.com")
	var first string
	for range 2 {
		s := begin0(t, g, c)
		if first == "" {
			first = s.Texts()[0]
		} else if s.Texts()[0] != first {
			t.Error("the second call gives other tokens")
		}
		if _, out := feed(t, s.NewText(false, false), s.Texts()[0]); out != c.Texts[0].Value {
			t.Error("the answer is not restored")
		}
		if err := s.End(b.ctx, true); err != nil {
			t.Fatal(err)
		}
	}
	c.Model = "m-free"
	for range 2 {
		if s := begin0(t, g, c); s.State() != psgateway.StateExemptModel {
			t.Fatal(s.State())
		}
	}
	for action, want := range map[string]int{"pseudonymization.restore_gateway": 2, "pseudonymization.exempt_traffic": 1} {
		if n := b.count(`SELECT count(*) FROM pandokos.audit_event WHERE action = $1`, action); n != want {
			t.Errorf("%s: %d rows", action, n)
		}
	}
}

// The data key of a tenant is made by the write of its policy, also of one that seals nothing, so the first call of
// the gateway that stores a value finds it. Without it the call is refused: the gateway makes none.
func TestDatabaseFirstDataKey(t *testing.T) {
	b := newTables(t, policy.Content{})
	const keys = `SELECT count(*) FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid`
	if n := b.count(keys, b.id.String()); n != 1 {
		t.Fatalf("%d data keys after the policy", n)
	}
	g := psgateway.New(psgateway.Options{Store: b.gateway})
	begin(t, g, b.call("s1", "a@example.com"))
	if n := b.entries("s1"); n != 1 {
		t.Errorf("%d entries", n)
	}

	b = newTables(t, policy.Content{})
	b.exec(`DELETE FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid`, b.id.String())
	g = psgateway.New(psgateway.Options{Store: b.gateway})
	_, err := g.Begin(b.ctx, b.call("s1", "a@example.com"))
	if code(t, err) != "protection_unavailable" {
		t.Errorf("without a data key: %q", code(t, err))
	}
	if n := b.count(keys, b.id.String()) + b.count(`SELECT count(*) FROM pandokos.pseudonymization_entry`); n != 0 {
		t.Errorf("%d keys and entries written by a refused call", n)
	}
}

// A scope that another transaction holds locked: the call is refused and writes nothing, and passes afterwards.
func TestDatabaseBusyScope(t *testing.T) {
	b := newTables(t, policy.Content{})
	g := psgateway.New(psgateway.Options{Store: b.gateway})
	begin(t, g, b.call("s1", "a@example.com"))
	holder, err := b.d.SharedSuper(t).Begin(b.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(context.WithoutCancel(b.ctx)) }()
	if _, err := holder.Exec(b.ctx, `SELECT id FROM pandokos.pseudonymization_scope FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	_, err = g.Begin(b.ctx, b.call("s1", "b@example.com"))
	if code(t, err) != "protection_unavailable" {
		t.Errorf("a locked scope: %q", code(t, err))
	}
	if err := holder.Rollback(b.ctx); err != nil {
		t.Fatal(err)
	}
	if n := b.entries("s1"); n != 1 {
		t.Errorf("%d entries after a refused call", n)
	}
	begin(t, g, b.call("s1", "b@example.com"))
	if n := b.entries("s1"); n != 2 {
		t.Errorf("%d entries", n)
	}
}

// between runs a step of another between the read of a scope and what follows it, once.
type between struct {
	psgateway.Store
	step func()
}

func (s *between) Read(ctx context.Context, t tenant.ID, name string) (*scope.State, psstore.Meta, error) {
	state, meta, err := s.Store.Read(ctx, t, name)
	if step := s.step; step != nil && err == nil {
		s.step = nil
		step()
	}
	return state, meta, err
}

func (b *tables) retire(from, into string) {
	b.t.Helper()
	err := b.admin.Group(b.ctx, b.id, []string{from, into}, false, func(ctx context.Context, g *psstore.Group) error {
		_, err := g.Retire(ctx)
		return err
	})
	if err != nil {
		b.t.Fatal(err)
	}
}

// A call that names a retired scope goes to its successor, also when the scope is retired while the call is made;
// with a reasoning block it is refused.
func TestDatabaseRetiredScope(t *testing.T) {
	b := newTables(t, policy.Content{})
	hooked := &between{Store: b.gateway}
	g := psgateway.New(psgateway.Options{Store: hooked})
	begin(t, g, b.call("old", "a@example.com"))
	begin(t, g, b.call("new", "b@example.com"))
	hooked.step = func() { b.retire("old", "new") }
	begin(t, g, b.call("old", "c@example.com"))
	if n := b.entries("new"); n != 2 {
		t.Errorf("retired during the call: %d entries in the successor", n)
	}
	begin(t, g, b.call("old", "d@example.com"))
	if n := b.entries("new"); n != 3 {
		t.Errorf("retired before the call: %d entries in the successor", n)
	}
	c := b.call("old", "e@example.com")
	c.Reasoning = true
	if _, err := g.Begin(b.ctx, c); code(t, err) != "content_not_protectable" {
		t.Errorf("with a reasoning block: %q", code(t, err))
	}
	if n := b.entries("new"); n != 3 {
		t.Errorf("a refused call wrote: %d entries", n)
	}
}

// An entry that a call only used, deleted before its day of use is written: the call is computed again, and the
// value has an entry once more.
func TestDatabaseUsedEntryDeleted(t *testing.T) {
	b := newTables(t, policy.Content{})
	hooked := &between{Store: b.gateway}
	g := psgateway.New(psgateway.Options{Store: hooked})
	c := b.call("s1", "a@example.com")
	begin(t, g, c)
	// Only an entry that was not used today is touched.
	b.exec(`UPDATE pandokos.pseudonymization_entry SET last_used_on = CURRENT_DATE - 2`)
	hooked.step = func() { b.exec(`DELETE FROM pandokos.pseudonymization_entry`) }
	s := begin(t, g, c)
	if hooked.step != nil || b.entries("s1") != 1 {
		t.Errorf("%d entries", b.entries("s1"))
	}
	if _, out := feed(t, s.NewText(false, false), s.Texts()[0]); out != c.Texts[0].Value {
		t.Error("the answer is not restored")
	}
}
