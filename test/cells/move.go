package cells

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/topology"
)

// MoveOption changes what Move does.
type MoveOption func(*moveSpec)

type moveSpec struct {
	release string
}

// WithRelease ends the move with "organization-move release --confirm name" at the source; name is the
// organization's.
func WithRelease(name string) MoveOption { return func(s *moveSpec) { s.release = name } }

// MoveResult is what Move left behind: the bundle directory and the standard output and standard error of
// every command it ran, in order, for the canary scans of the suites.
type MoveResult struct {
	Bundle  string
	Outputs [][]byte
}

var printedDigest = regexp.MustCompile(`manifest(?:_sha256": "| )([0-9a-f]{64})`)

// PrintedDigest is the digest of the manifest in what export or rewrap printed, as text or as JSON: the one that the
// command after it is given.
func PrintedDigest(tb testing.TB, out string) string {
	tb.Helper()
	m := printedDigest.FindStringSubmatch(out)
	if m == nil {
		tb.Fatalf("no digest of a manifest in %q", out)
	}
	return m[1]
}

var printedReceipt = regexp.MustCompile(`receipt(?:_sha256": "| )([0-9a-f]{64})`)

// PrintedReceipt is the digest of the receipt in what import printed: the one that release is given.
func PrintedReceipt(tb testing.TB, out string) string {
	tb.Helper()
	m := printedReceipt.FindStringSubmatch(out)
	if m == nil {
		tb.Fatalf("no digest of a receipt in %q", out)
	}
	return m[1]
}

// Move runs the commands of the move of the organization of a tenant from one cell to the other, as the built
// binary, each with its world's configuration file: export at the source, rewrap, import at the destination and,
// with WithRelease, release at the source. It does not suspend the organization, resume it or change the edge:
// the caller does, through the administration API, as the guide says. Each cell gets a
// transfer user of its own, made for the move and dropped when the test ends; their passwords are canaries of
// the worlds. A command that exits non-zero fails the test; a suite that wants a refusal runs the command
// itself with World.Command.
func Move(tb testing.TB, from, to *topology.World, tenantID string, opts ...MoveOption) *MoveResult {
	tb.Helper()
	var organizationID string
	from.DB.QueryRow(tb, `SELECT organization_id::text FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid`, &organizationID, tenantID)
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
	step := func(w *topology.World, args ...string) string {
		tb.Helper()
		code, out, errs := w.Command(nil, args...)
		res.Outputs = append(res.Outputs, []byte(out), []byte(errs))
		if code != 0 {
			tb.Fatalf("pandokos %s: exit %d\nstdout: %s\nstderr: %s", strings.Join(args[:2], " "), code, out, errs)
		}
		return out
	}
	fromUser, fromPW := userOf(from)
	digest := PrintedDigest(tb, step(from, "organization-move", "export", "--config", from.ConfigFile(), "--user", fromUser, "--password-file", fromPW,
		"--organization", organizationID, "--out", res.Bundle))
	digest = PrintedDigest(tb, step(to, "organization-move", "rewrap", "--from-config", from.ConfigFile(), "--config", to.ConfigFile(), "--bundle", res.Bundle, "--manifest-sha256", digest))
	toUser, toPW := userOf(to)
	imported := step(to, "organization-move", "import", "--config", to.ConfigFile(), "--user", toUser, "--password-file", toPW, "--bundle", res.Bundle, "--manifest-sha256", digest)
	if spec.release != "" {
		step(from, "organization-move", "release", "--config", from.ConfigFile(), "--user", fromUser, "--password-file", fromPW,
			"--bundle", res.Bundle, "--receipt-sha256", PrintedReceipt(tb, imported), "--confirm", spec.release)
	}
	return res
}
