//go:build sprint131c4

// The test of the commands of organizations (T-1463) needs the commands of parts C4 and C5 of sprint 13.1, which
// delete the build constraint above and adapt the names they choose.
package cli

import (
	"strings"
	"testing"
)

// T-1463 is the CLI: the organization commands, tenant create against an organization, upgrade status,
// upgrade complete and kek rotate --organization have a command each, with the words and flags of the guide.
func TestOrganizationCommands(t *testing.T) {
	for _, words := range []string{
		"organization create", "organization list", "organization get", "organization update", "organization suspend",
		"organization reactivate", "organization delete", "organization key create", "organization key list",
		"organization key revoke", "tenant create", "kek rotate", "audit list",
	} {
		found := false
		for _, c := range commands {
			if strings.Join(c.words, " ") == words {
				found = true
			}
		}
		if !found {
			t.Errorf("no command %q", words)
		}
	}
	for _, flag := range []string{"--organization"} {
		out := helpOf(t, "tenant", "create")
		if !strings.Contains(out, flag) {
			t.Errorf("tenant create has no %s: %s", flag, out)
		}
	}
	for _, args := range [][]string{{"upgrade", "status"}, {"upgrade", "complete"}, {"kek", "rotate", "--organization", "x"}} {
		if out := helpOf(t, args...); out == "" {
			t.Errorf("no help for %v", args)
		}
	}
}
