// The test of the commands of identity by level (T-1522, sprint 13.2).
package cli

import (
	"strings"
	"testing"
)

// T-1522 is the CLI: every command of section 5.11 exists with two words, the removed ones are absent, and the words
// of the list commands are the document's.
func TestIdentityCommands(t *testing.T) {
	have := map[string]bool{}
	for _, c := range commands {
		have[strings.Join(c.words, " ")] = true
	}
	var want []string
	groups := map[string]bool{}
	add := func(group string, verbs ...string) {
		groups[group] = group != "organization"
		for _, v := range verbs {
			want = append(want, group+" "+v)
		}
	}
	add("platform-service-account", "list", "create", "get", "update", "disable", "enable")
	add("platform-subject-mapping", "list", "create", "get", "delete")
	add("organization", "administrator")
	add("organization-service-account", "list", "create", "get", "update", "disable", "enable")
	add("organization-issuer", "list", "create", "get", "update", "delete")
	add("organization-subject-mapping", "list", "create", "get", "delete")
	add("organization-user", "list", "create", "get", "update", "disable", "enable", "unlock", "reset-password", "revoke-sessions", "set-membership", "remove-membership")
	add("organization-support", "list", "open", "get", "close")
	add("organization-credential", "list", "get", "disable", "revoke")
	for _, w := range want {
		if !have[w] {
			t.Errorf("no command %q", w)
		}
	}
	for _, gone := range []string{"platform-issuer add-tenant", "token-issuer create", "token-issuer update", "token-issuer delete", "organization administrator-key",
		"platform-issuer convert", "platform-issuer legacy", "platform-issuer tenants", "platform-issuer remove-tenant", "token-issuer platform"} {
		if have[gone] {
			t.Errorf("the command %q is still there", gone)
		}
	}
	for _, c := range commands {
		// The older groups keep the words they have (whoami, tenant deletion get, organization key list).
		if groups[c.words[0]] && len(c.words) != 2 {
			t.Errorf("the command %q has %d words, want two", strings.Join(c.words, " "), len(c.words))
		}
	}
	if out := helpOf(t, "organization-issuer", "create"); !strings.Contains(out, "-organization") || !strings.Contains(out, "-issuer") || !strings.Contains(out, "-audience") {
		t.Errorf("organization-issuer create: %s", out)
	}
	if out := helpOf(t, "organization-subject-mapping", "create"); !strings.Contains(out, "-service-account") || !strings.Contains(out, "-subject") {
		t.Errorf("organization-subject-mapping create: %s", out)
	}
	if out := helpOf(t, "organization-user", "set-membership"); !strings.Contains(out, "-tenant") || !strings.Contains(out, "-role") {
		t.Errorf("organization-user set-membership: %s", out)
	}
}
