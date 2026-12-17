//go:build legacytenantmove

// The test of a tenant-move that part C3 to C6 ports to an organization (the tag is never set until then).

package move

import (
	"context"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/vault"
)

// TestCheckSecretsOpensInTheOwnersDomainOnly: the open callback that a part's CheckSecrets receives refuses
// a domain of another module, before it looks at the key version.
func TestCheckSecretsOpensInTheOwnersDomainOnly(t *testing.T) {
	t.Parallel()
	own, err := vault.NewDomain("probe", "things")
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := vault.NewDomain("llm-gateway", "provider-credentials")
	if err != nil {
		t.Fatal(err)
	}
	webhook, err := vault.NewDomain("kernel", "webhook-secret")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		d    vault.Domain
		want string // "" for an own domain, which passes to the key lookup
	}{
		{"own domain", own, "names a data key the bundle does not hold"},
		{"another module's domain", foreign, "not the domain of its owner"},
		{"the kernel's domain", webhook, "not the domain of its owner"},
	} {
		var got error
		part := Part{Owner: "probe", CheckSecrets: func(_ string, open func(vault.Domain, string) (*vault.DataKey, error)) (int, error) {
			_, got = open(c.d, "1")
			return 0, got
		}}
		_, err := checkSecrets(context.Background(), t.TempDir(), nil, [16]byte{}, nil, []Part{part})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
}
