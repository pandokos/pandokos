package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/vault/transittest"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// kek check and the commands of the move load a configuration, and say on standard error what it warns about, as migrate does;
// the outcome and standard output stay the same.
func TestCommandsPrintTheWarningsOfTheConfiguration(t *testing.T) {
	s := transittest.New(t)
	env := newCheckEnv(t, s, vaulttest.Transit(t, s, vaulttest.TransitSetup{}), "PANDOKOS_DATABASE_DIRECT_ADDRESS=db.example.test:5432").env
	const want = "warning: database.tls.mode: the database connection is not encrypted\n"
	absent := filepath.Join(t.TempDir(), "absent")
	bundle := filepath.Join(t.TempDir(), "bundle")
	for name, c := range map[string]struct {
		code int
		args []string
	}{
		"kek check":                {0, []string{"kek", "check"}},
		"organization-move export": {1, []string{"organization-move", "export", "--user", "transfer", "--password-file", absent, "--organization", "0192f0f0-0000-7000-8000-000000000001", "--out", bundle}},
		"organization-move verify": {1, []string{"organization-move", "verify", "--user", "transfer", "--password-file", absent, "--bundle", bundle}},
	} {
		code, out, errs := runCmd(t, env, c.args...)
		if code != c.code || strings.Count(errs, want) != 1 || strings.Contains(out, "warning") {
			t.Errorf("%s: exit %d, want %d and the warning on standard error\n%s%s", name, code, c.code, out, errs)
		}
	}
}
