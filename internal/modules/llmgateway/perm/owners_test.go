package perm_test

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/perm"
)

// TestCatalogueOwners is T-1385 for the owners: every permission has an owner, 56 are the kernel's and 24
// the gateway's, the ranks are unique and the catalogue is in the order of its ranks. The comparison with
// test/fixtures/v0.4/catalogue.json is TestCatalogueOfV04.
func TestCatalogueOwners(t *testing.T) {
	t.Parallel()
	count := map[string]int{}
	ranks := map[int]string{}
	prev := 0
	for _, p := range authz.Catalogue() {
		if p.Owner == "" {
			t.Errorf("permission %s has no owner", p.Name)
		}
		count[p.Owner]++
		if other, dup := ranks[p.Rank]; dup {
			t.Errorf("permissions %s and %s have the rank %d", other, p.Name, p.Rank)
		}
		ranks[p.Rank] = p.Name
		if p.Rank <= prev {
			t.Errorf("permission %s (rank %d) is listed after rank %d: the catalogue is in the order of the ranks", p.Name, p.Rank, prev)
		}
		prev = p.Rank
	}
	if count["kernel"] != 75 || count["llm-gateway"] != 33 || len(count) != 2 {
		t.Fatalf("owners = %v, want kernel 75 and llm-gateway 33", count)
	}
	for _, name := range []string{perm.ModelInvoke} {
		p, ok := authz.Lookup(name)
		if !ok || p.Owner != "llm-gateway" {
			t.Errorf("%s: found %v, owner %q", name, ok, p.Owner)
		}
	}
}

// declareCase is a Declare that must panic: what it does, after what, and a word of the panic.
var declareCases = []struct {
	name, want string
	read       bool
	ps         []authz.Permission
}{
	{"after the catalogue was read", "already read", true, []authz.Permission{{Name: "probe:one", Scope: authz.ScopeTenant, Rank: 90001}}},
	{"a name declared twice", "twice", false, []authz.Permission{{Name: "probe:one", Scope: authz.ScopeTenant, Rank: 90001}, {Name: "probe:one", Scope: authz.ScopeTenant, Rank: 90002}}},
	{"a name of another owner", "twice", false, []authz.Permission{{Name: perm.ModelInvoke, Scope: authz.ScopeTenant, Rank: 90001}}},
	{"a rank declared twice", "rank", false, []authz.Permission{{Name: "probe:one", Scope: authz.ScopeTenant, Rank: 90001}, {Name: "probe:two", Scope: authz.ScopeTenant, Rank: 90001}}},
	{"an unknown role", "not a built-in role", false, []authz.Permission{{Name: "probe:one", Scope: authz.ScopeTenant, Rank: 90001, Roles: []string{"no-such-role"}}}},
	{"a role of the other scope", "scope", false, []authz.Permission{{Name: "probe:one", Scope: authz.ScopeTenant, Rank: 90001, Roles: []string{authz.RolePlatformAdmin}}}},
}

// TestDeclare is part of T-1385: Declare panics, and the catalogue is global, so each case runs in a child
// process (this binary, with the case's number in the environment).
func TestDeclare(t *testing.T) {
	t.Parallel()
	for i, c := range declareCases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			cmd := exec.Command(os.Args[0], "-test.run=^TestDeclareChild$")
			cmd.Env = append(os.Environ(), fmt.Sprintf("PANDOKOS_DECLARE_CASE=%d", i))
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("the child failed: %v\n%s", err, out)
			}
			line := ""
			for _, l := range strings.Split(string(out), "\n") {
				if strings.HasPrefix(l, "declare-result: ") {
					line = l
				}
			}
			if !strings.HasPrefix(line, "declare-result: panic ") || !strings.Contains(line, c.want) {
				t.Fatalf("the child reported %q, want a panic that says %q", line, c.want)
			}
		})
	}
}

// TestDeclareChild is the child of TestDeclare; it does nothing when run by itself.
func TestDeclareChild(t *testing.T) {
	var i int
	if _, err := fmt.Sscanf(os.Getenv("PANDOKOS_DECLARE_CASE"), "%d", &i); err != nil {
		t.Skip("child of TestDeclare")
	}
	c := declareCases[i]
	if c.read {
		_ = authz.Catalogue()
	}
	msg := func() (msg string) {
		defer func() {
			if r := recover(); r != nil {
				msg = fmt.Sprint(r)
			}
		}()
		authz.Declare("probe", c.ps...)
		authz.Catalogue() // the roles that a permission names are checked at the first read
		return ""
	}()
	if msg == "" {
		fmt.Fprintln(os.Stdout, "declare-result: no panic")
		return
	}
	fmt.Fprintln(os.Stdout, "declare-result: panic "+msg)
}
