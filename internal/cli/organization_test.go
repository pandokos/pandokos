// The test of the commands of organizations (T-1463). The words of the organization keys, of the organization
// view and of the upgrade commands belong to parts C5 and C6 of sprint 13.1, which add them here.
package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

// helpOf is the text a command prints for --help.
func helpOf(t *testing.T, words ...string) string {
	t.Helper()
	var out, errb bytes.Buffer
	if code := Run(context.Background(), append(words, "--help"), &out, &errb, nil, Options{}); code != 0 && code != 2 {
		t.Fatalf("%v --help: exit %d, %s", words, code, errb.String())
	}
	return out.String() + errb.String()
}

// T-1463 is the CLI: the organization commands, tenant create against an organization and kek rotate
// --organization have a command each, with the words and flags of the guide.
func TestOrganizationCommands(t *testing.T) {
	for _, words := range []string{
		"organization create", "organization list", "organization get", "organization update", "organization suspend",
		"organization reactivate", "organization delete", "organization administrator-key", "tenant create",
		"kek list", "kek rotate", "audit list",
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
	if out := helpOf(t, "tenant", "create"); !strings.Contains(out, "-organization") {
		t.Errorf("tenant create has no -organization: %s", out)
	}
	if out := helpOf(t, "kek", "rotate"); !strings.Contains(out, "-organization") {
		t.Errorf("kek rotate has no -organization: %s", out)
	}
}
