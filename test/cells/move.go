package cells

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/topology"
)

// MoveOption changes what Move does.
type MoveOption func(*moveSpec)

type moveSpec struct {
	release        string
	withoutSecrets bool
}

// WithRelease ends the move with "tenant-move release --confirm name" at the source.
func WithRelease(name string) MoveOption { return func(s *moveSpec) { s.release = name } }

// WithoutSecrets is the path of re-entry by the tenant (section 5.7): no re-wrap, and the import is made
// with --without-secrets.
func WithoutSecrets() MoveOption { return func(s *moveSpec) { s.withoutSecrets = true } }

// MoveResult is what Move left behind: the bundle directory and the standard output and standard error of
// every command it ran, in order, for the canary scans of the suites.
type MoveResult struct {
	Bundle  string
	Outputs [][]byte
}

// Move runs the commands of the move of the tenant from one cell to the other, as the built binary, each with
// its world's configuration file: export at the source, rewrap (unless WithoutSecrets), import at the
// destination and, with WithRelease, release at the source. It does not suspend the tenant, resume it or
// change the edge: the caller does, through the administration API, as the guide says. Each cell gets a
// transfer user of its own, made for the move and dropped when the test ends; their passwords are canaries of
// the worlds. A command that exits non-zero fails the test; a suite that wants a refusal runs the command
// itself with World.Command.
func Move(tb testing.TB, from, to *topology.World, tenantID string, opts ...MoveOption) *MoveResult {
	tb.Helper()
	var spec moveSpec
	for _, o := range opts {
		o(&spec)
	}
	res := &MoveResult{Bundle: filepath.Join(tb.TempDir(), "bundle")}
	userOf := func(w *topology.World) (user, passwordFile string) {
		user, passwordFile = dbtest.TransferUser(tb, w.DB)
		w.Inst.Canaries.Add(fixture.ReadTrim(passwordFile))
		return user, passwordFile
	}
	step := func(w *topology.World, args ...string) {
		tb.Helper()
		code, out, errs := w.Command(nil, args...)
		res.Outputs = append(res.Outputs, []byte(out), []byte(errs))
		if code != 0 {
			tb.Fatalf("pandokos %s: exit %d\nstdout: %s\nstderr: %s", strings.Join(args[:2], " "), code, out, errs)
		}
	}
	fromUser, fromPW := userOf(from)
	step(from, "tenant-move", "export", "--config", from.ConfigFile(), "--user", fromUser, "--password-file", fromPW,
		"--tenant", tenantID, "--out", res.Bundle)
	if !spec.withoutSecrets {
		step(to, "tenant-move", "rewrap", "--from-config", from.ConfigFile(), "--config", to.ConfigFile(), "--bundle", res.Bundle)
	}
	toUser, toPW := userOf(to)
	imp := []string{"tenant-move", "import", "--config", to.ConfigFile(), "--user", toUser, "--password-file", toPW, "--bundle", res.Bundle}
	if spec.withoutSecrets {
		imp = append(imp, "--without-secrets")
	}
	step(to, imp...)
	if spec.release != "" {
		step(from, "tenant-move", "release", "--config", from.ConfigFile(), "--user", fromUser, "--password-file", fromPW,
			"--bundle", res.Bundle, "--confirm", spec.release)
	}
	return res
}
