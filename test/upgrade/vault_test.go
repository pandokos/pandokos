//go:build upgrade

package upgrade

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// TestUpgradeToTheVault is T-1929 on the previous release: a tenant of the previous release cannot take the name of
// the built-in role of pseudonymization, so the upgrade finds no custom role to report; a vault made after the
// upgrade, under the data key the previous release created, restores what it holds. (That a custom role with the name
// of a built-in role is reported and holds back "upgrade complete" is TestUpgradeCommandsCollidingRole in
// cmd/pandokos, which uses the built-in role of connections.)
func TestUpgradeToTheVault(t *testing.T) {
	t.Parallel()
	w := newWorldOf(t, []string{"a"})
	a := w.tenants["a"]
	const role = "pseudonymization-user"
	if code, out, errs := w.proc.CLI(t, a.Admin, "role", "create", "--tenant", a.ID, "--permission", "audit:read", role); code == 0 {
		t.Fatalf("the previous release created a custom role with the name of a built-in role\n%s%s", out, errs)
	}

	p, _, proc := quietUpgrade(t, w)
	code, out, errs := p.New.WithCanaries(p.Canaries).Run(t, p.Env, "upgrade", "status")
	if code != 0 || !strings.Contains(out, "custom roles with the name of a built-in role: 0\n") {
		t.Errorf("upgrade status: exit %d, want no role reported\n%s%s", code, out, errs)
	}
	file := filepath.Join(t.TempDir(), "policy.yaml")
	if err := os.WriteFile(file, []byte("name: standard\nkinds: [email]\nordinary_words: always\nterms:\n  - label: PROJECT\n    values: [Aurora]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"service-account", "create", "--tenant", a.ID, "intake"},
		{"pseudonymization", "policy", "apply", "--tenant", a.ID, "--file", file},
		{"pseudonymization", "account", "bind", "--tenant", a.ID, "--policy", "standard", "intake"},
	} {
		if code, out, errs := proc.CLI(t, a.Admin, args...); code != 0 {
			t.Errorf("%s: exit %d\n%s%s", strings.Join(args, " "), code, out, errs)
		}
	}

	// The vault, through the store of the module: what the new schema and its grants let the administration role do.
	id, err := tenant.ParseID(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	db := w.db.Open(t, store.RoleAdmin)
	ring, err := vault.NewKeyring(vault.KeyringOptions{Provider: vaulttest.ProviderFor(t, w.db), DB: db})
	if err != nil {
		t.Fatal(err)
	}
	s := psstore.New(psstore.Options{DB: db, Keys: ring, Lists: names.Load()})
	ctx := authz.WithPrincipal(testCtx(), authz.Principal{Kind: authz.KindPlatform, ID: "test", Name: "test"})
	_, meta, err := s.Read(ctx, id, "contact-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Write(ctx, id, "contact-1", meta, true, func(state *scope.State, _ psstore.Meta) (scope.Plan, error) {
		plan, _, err := state.Register([]scope.Person{{ID: "person-1", Names: []scope.Name{{Text: "Mario Rossi"}}}})
		return plan, err
	}, nil); err != nil {
		t.Fatalf("write the vault: %v", err)
	}
	// The person takes the number 1, its words 2 and 3.
	view, err := jsontext.Decode("<NAME_2> <SURNAME_3>", true)
	if err != nil {
		t.Fatal(err)
	}
	views := []jsontext.View{view}
	none := func(string) bool { return false }
	refs, _ := scope.Refs(views, none)
	_, shown, err := s.Restore(ctx, id, "contact-1", refs, func(_ psstore.Meta, held map[scope.Ref]scope.Shown) (used []scope.Ref, _ func(context.Context, store.Tx) error) {
		for ref := range held {
			used = append(used, ref)
		}
		return used, nil
	})
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	repl, _ := scope.Restore(views, shown, none)
	if got, err := view.Rewrite(repl[0]); err != nil || got != "Mario Rossi" {
		t.Errorf("the vault does not restore its words: %v", err)
	}
}
