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

// TestUpgradeToTheVault is T-1929 on the previous release: a custom role that has the name of the built-in role of
// pseudonymization survives the upgrade, is reported, and holds back its completion until it is replaced; a vault
// made after the completion, under the data key the previous release created, restores what it holds.
func TestUpgradeToTheVault(t *testing.T) {
	t.Parallel()
	w := newWorldOf(t, []string{"a"})
	a := w.tenants["a"]
	const role = "pseudonymization-user"
	w.cli(a.Admin, "role", "create", "--tenant", a.ID, "--permission", "audit:read", role)

	p, _, proc := quietUpgrade(t, w)
	run := func(args ...string) (int, string) {
		code, out, errs := p.New.WithCanaries(p.Canaries).Run(t, p.Env, args...)
		return code, out + errs
	}
	reported := "tenant " + a.Name + ": " + role
	if code, out := run("upgrade", "status"); code != 0 || !strings.Contains(out, reported) {
		t.Errorf("upgrade status: exit %d, want the role reported\n%s", code, out)
	}
	if code, out := run("upgrade", "complete"); code != 1 || !strings.Contains(out, reported) {
		t.Fatalf("upgrade complete with the role: exit %d\n%s", code, out)
	}
	if code, out, errs := proc.CLI(t, a.Admin, "role", "delete", "--tenant", a.ID, role); code != 0 {
		t.Fatalf("delete the custom role: exit %d\n%s%s", code, out, errs)
	}
	// A policy is written only once every instance reads it: until then the operation waits (T-1993).
	file := filepath.Join(t.TempDir(), "policy.yaml")
	if err := os.WriteFile(file, []byte("name: standard\nkinds: [email]\nordinary_words: always\nterms:\n  - label: PROJECT\n    values: [Aurora]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	apply := []string{"pseudonymization", "policy", "apply", "--tenant", a.ID, "--file", file}
	if code, out, errs := proc.CLI(t, a.Admin, apply...); code == 0 || !strings.Contains(out+errs, "upgrade_pending") {
		t.Errorf("a policy before upgrade complete: exit %d\n%s%s", code, out, errs)
	}
	if code, out := run("upgrade", "complete"); code != 0 {
		t.Fatalf("upgrade complete: exit %d\n%s", code, out)
	}
	for _, args := range [][]string{
		{"service-account", "create", "--tenant", a.ID, "intake"},
		apply,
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
