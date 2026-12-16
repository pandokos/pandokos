// The test of the commands of governance (T-1578, sprint 13.3).
package cli

import (
	"strings"
	"testing"
)

// T-1578 is the CLI: every command of section 5.12 exists, and the words of the commands that the sprint replaces are gone.
func TestGovernanceCommands(t *testing.T) {
	have := map[string]bool{}
	for _, c := range commands {
		have[strings.Join(c.words, " ")] = true
	}
	for _, want := range []string{
		"organization grants list", "organization grants grant", "organization grants revoke",
		"organization limits list", "organization limits create", "organization limits update", "organization limits delete",
		"organization platform-limits list",
		"organization usage report", "organization usage export",
		"organization events export",
		"organization webhook show", "organization webhook set", "organization webhook rotate-secret", "organization webhook delete",
		"platform usage report", "platform usage export",
		"platform-limit time-zone show", "platform-limit time-zone set",
		"model grant", "model revoke",
	} {
		if !have[want] {
			t.Errorf("no command %q", want)
		}
	}
	for _, flagged := range []struct {
		words []string
		flag  string
	}{
		{[]string{"platform-limit", "create"}, "-organization"},
		{[]string{"platform-limit", "update"}, "-organization"},
		{[]string{"model", "grant"}, "-organization"},
		{[]string{"model", "revoke"}, "-organization"},
	} {
		if out := helpOf(t, flagged.words...); !strings.Contains(out, flagged.flag) {
			t.Errorf("the help of %q does not name %s", strings.Join(flagged.words, " "), flagged.flag)
		}
	}
	for _, gone := range []string{"tenant platform-limits"} {
		if have[gone] {
			t.Errorf("the command %q is still there", gone)
		}
	}
}
