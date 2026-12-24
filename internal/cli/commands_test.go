package cli

import (
	"sort"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/authz"
)

// TestEveryOperationHasACommand is T-219: the table of commands covers every operation of the
// document and names none that does not exist.
func TestEveryOperationHasACommand(t *testing.T) {
	ops := map[string]bool{}
	exempt := map[string]bool{}
	for _, op := range adminapi.Operations {
		ops[op.ID] = true
		// Sprint 4.2 (section 5.12): the CLI authenticates with a key, so the public operations
		// and the ones of the caller's own session have no command; the user and member operations do.
		switch op.Permission {
		case "", authz.SessionSelf:
			exempt[op.ID] = true
		}
	}
	// The values of a vault have no command of their own: tenant-export --with vault reads them into a file that only
	// its owner reads, and no command prints them.
	exempt["exportVaultValues"] = true
	covered := map[string]bool{}
	words := map[string]bool{}
	// Sprint 16.3 (section 6.15): binding an account to a policy and exempting it are one operation and two
	// commands, so that "exempt" is never a flag of a bind.
	second := map[string]string{"pseudonymization account exempt": "setAccountPolicy"}
	seconds := 0
	for _, c := range commands {
		if c.operation == "" || len(c.words) == 0 || c.run == nil {
			t.Errorf("incomplete command %+v", c)
			continue
		}
		if !ops[c.operation] {
			t.Errorf("the command %q names %q, which is not an operation", strings.Join(c.words, " "), c.operation)
		}
		if second[strings.Join(c.words, " ")] == c.operation {
			seconds++
		} else if covered[c.operation] {
			t.Errorf("operation %s has two commands", c.operation)
		}
		covered[c.operation] = true
		if also, ok := alsoServes[c.operation]; ok {
			if covered[also] {
				t.Errorf("operation %s has two commands", also)
			}
			covered[also] = true
		}
		w := strings.Join(c.words, " ")
		if words[w] {
			t.Errorf("command %q is listed twice", w)
		}
		words[w] = true
	}
	var missing []string
	for id := range ops {
		if !covered[id] && !exempt[id] {
			missing = append(missing, id)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("operations without a command: %v", missing)
	}
	if len(commands)-seconds+len(alsoServes) != len(adminapi.Operations)-len(exempt) {
		t.Errorf("%d commands for %d operations, %d of them exempt", len(commands), len(adminapi.Operations), len(exempt))
	}
}
