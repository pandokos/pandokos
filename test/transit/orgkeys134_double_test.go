//go:build sprint134

package transit

import (
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/vault/transittest"
)

// TestOrganizationKeysDouble is T-1612 and T-1613 against the double.
func TestOrganizationKeysDouble(t *testing.T) {
	RunOrganizationKeys(t, newDoubleTarget(t))
}

// TestOrganizationPolicyFilesAreTheDoublesPaths is T-1613: the double's token for the organizations' keys is made of
// the paths of the two files, so that what the suite proves on the double is what the files grant.
func TestOrganizationPolicyFilesAreTheDoublesPaths(t *testing.T) {
	for file, gateway := range map[string]bool{"pandokos-organization-keys-policy.hcl": false, "pandokos-organization-keys-gateway-policy.hcl": true} {
		got := parsePolicy(orgPolicy(t, file, "transit"))
		want := transittest.OrganizationKeyPaths("transit", orgPrefix, gateway)
		key := func(p transittest.Path) string { return p.Path + " " + p.Capability }
		var g, w []string
		for _, p := range got {
			g = append(g, key(p))
		}
		for _, p := range want {
			w = append(w, key(p))
		}
		slices.Sort(g)
		slices.Sort(w)
		if strings.Join(g, "\n") != strings.Join(w, "\n") {
			t.Errorf("%s grants\n%s\nthe double's token has\n%s", file, strings.Join(g, "\n"), strings.Join(w, "\n"))
		}
		for _, p := range got {
			if p.Capability == "create" {
				t.Errorf("%s grants create on %s: a key is made with update (key facts 1 and 6)", file, p.Path)
			}
		}
	}
}
