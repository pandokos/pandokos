//go:build sprint134

package main

import (
	"regexp"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/vault/transittest"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/vaulttest"
)

var reCheckKey = regexp.MustCompile(`pandokos-org-check-[0-9a-f]{16}`)

// keysOfCheck is the names of the check's keys the double was asked to make.
func keysOfCheck(s *transittest.Server) []string {
	seen := map[string]bool{}
	var out []string
	for _, r := range s.Requests() {
		if n := reCheckKey.FindString(r.Path); n != "" && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

// TestKEKCheckOrganizationKeys is T-1617: `pandokos kek check --organization-keys` succeeds with the full policy,
// fails with the gateway's and leaves no key behind in either case.
func TestKEKCheckOrganizationKeys(t *testing.T) {
	on := "PANDOKOS_VAULT_KEK_TRANSIT_ORGANIZATION_KEYS_ENABLED=true"

	t.Run("the full policy", func(t *testing.T) {
		s := transittest.New(t)
		f := vaulttest.Transit(t, s, vaulttest.TransitSetup{OrganizationKeys: "pandokos-org-"})
		ce := newCheckEnv(t, s, f, on)
		code, out, errs := runCmd(t, ce.env, "kek", "check", "--organization-keys")
		if code != 0 {
			t.Fatalf("code %d, stdout %q, stderr %q", code, out, errs)
		}
		for _, step := range []string{"create", "wrap", "unwrap", "other associated data", "destroy"} {
			if !strings.Contains(out, step) {
				t.Errorf("the output has no line for the step %q: %q", step, out)
			}
		}
		names := keysOfCheck(s)
		if len(names) != 1 {
			t.Fatalf("the check made %d keys, want one: %v", len(names), names)
		}
		if s.Namespace("").HasKey(f.Mount, names[0]) {
			t.Errorf("the key %s is still in the service", names[0])
		}
		if got := ce.conns.Load(); got != 0 {
			t.Errorf("the command opened %d database connections", got)
		}
		secrets := transittest.Secrets(s, f.Token)
		testutil.AssertAbsent(t, "stdout", out, secrets...)
		testutil.AssertAbsent(t, "stderr", errs, secrets...)
	})

	t.Run("the gateway's policy", func(t *testing.T) {
		s := transittest.New(t)
		f := vaulttest.Transit(t, s, vaulttest.TransitSetup{OrganizationKeys: "pandokos-org-", GatewayOrganizationKeys: true})
		ce := newCheckEnv(t, s, f, on)
		code, out, errs := runCmd(t, ce.env, "kek", "check", "--organization-keys")
		if code == 0 {
			t.Fatalf("the check passed with the gateway's token: %q", out)
		}
		for _, n := range keysOfCheck(s) {
			if s.Namespace("").HasKey(f.Mount, n) {
				t.Errorf("the key %s was left behind", n)
			}
		}
		testutil.AssertAbsent(t, "stderr", errs, transittest.Secrets(s, f.Token)...)
	})

	t.Run("without the setting", func(t *testing.T) {
		s := transittest.New(t)
		f := vaulttest.Transit(t, s, vaulttest.TransitSetup{OrganizationKeys: "pandokos-org-"})
		ce := newCheckEnv(t, s, f)
		if code, out, errs := runCmd(t, ce.env, "kek", "check", "--organization-keys"); code == 0 || len(keysOfCheck(s)) != 0 {
			t.Errorf("the check with the setting off: code %d, %q %q, keys %v", code, out, errs, keysOfCheck(s))
		}
	})
}
