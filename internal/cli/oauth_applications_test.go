package cli_test

import (
	"strings"
	"testing"
)

// TestApplicationCommands is T-1776, second half: the commands of the consent and of the applications exist with
// their flags. What each sends is not proven here: the operations have no generated type yet.
func TestApplicationCommands(t *testing.T) {
	for command, flags := range map[string][]string{
		"connection consent":                    {"--return-url", "--tenant"},
		"connection revoke-consent":             {"--tenant"},
		"connection applications":               {"--tenant"},
		"connection create":                     {"--application"},
		"connection update":                     {"--application"},
		"organization oauth-application list":   nil,
		"organization oauth-application get":    nil,
		"organization oauth-application set":    {"--client-secret-file", "--base-url", "--authorization-url", "--token-url", "--revocation-url", "--client-id", "--scope"},
		"organization oauth-application delete": nil,
	} {
		r := newRig(t)
		args := append(strings.Fields(command), "--help")
		code, out, errs := r.run(t, args...)
		usage := out + errs
		if code != 0 || !strings.Contains(usage, command) {
			t.Errorf("%s: exit %d, no such command", command, code)
			continue
		}
		for _, flag := range flags {
			if !strings.Contains(usage, flag) {
				t.Errorf("%s has no %s", command, flag)
			}
		}
	}
}
