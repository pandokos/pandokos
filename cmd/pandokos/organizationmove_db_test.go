package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/topology"
)

type moveCell struct {
	w        *topology.World
	user, pw string
}

func newMoveCell(t *testing.T) *moveCell {
	t.Helper()
	w := topology.New(t)
	user, file := dbtest.TransferUser(t, w.DB)
	pw := fixture.ReadTrim(file)
	w.Inst.Canaries.Add(pw)
	return &moveCell{w: w, user: user + "|" + file, pw: pw}
}

func (c *moveCell) userFile() (string, string) {
	u, f, _ := strings.Cut(c.user, "|")
	return u, f
}

// run runs the command against the cell, keeping the outputs for the canary scan.
func (c *moveCell) run(t *testing.T, outs *[][]byte, args ...string) (int, string, string) {
	t.Helper()
	code, out, errs := c.w.Command(nil, args...)
	*outs = append(*outs, []byte(out), []byte(errs))
	return code, out, errs
}

// digestOf is the SHA-256 digest of a file.
func digestOf(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

// TestOrganizationMoveCommand is T-1311 as it is for an organization: the flags of the five commands, the exit codes (0 done, 1 failed with
// nothing changed, 2 usage, 3 refused with each reason on a line), the report as JSON with -o json, the password
// only from a file, and no secret in any output.
func TestOrganizationMoveCommand(t *testing.T) {
	src, dst := newMoveCell(t), newMoveCell(t)
	src.w.Inst.Canaries.Add(fixture.ReadTrim(dst.w.DB.KEKFile(t)))
	dst.w.Inst.Canaries.Add(fixture.ReadTrim(src.w.DB.KEKFile(t)))
	src.w.DB.CompleteUpgrade(t)
	dst.w.DB.CompleteUpgrade(t)
	p := src.w.Start("admin")
	src.w.Catalogue()
	tn := src.w.AddTenant("commands")
	var orgID string
	src.w.DB.QueryRow(t, `SELECT organization_id::text FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid`, &orgID, tn.ID)
	var outs [][]byte
	suUser, suFile := src.userFile()
	deUser, deFile := dst.userFile()
	bundle := filepath.Join(t.TempDir(), "bundle")
	exportArgs := []string{"organization-move", "export", "--config", src.w.ConfigFile(), "--user", suUser, "--password-file", suFile, "--organization", orgID, "--out", bundle}

	digest := strings.Repeat("0", 64)
	t.Run("usage errors are exit 2", func(t *testing.T) {
		for name, args := range map[string][]string{
			"no subcommand":                     {"organization-move"},
			"unknown":                           {"organization-move", "teleport"},
			"no organization":                   {"organization-move", "export", "--config", src.w.ConfigFile(), "--user", suUser, "--password-file", suFile, "--out", bundle},
			"no out":                            {"organization-move", "export", "--config", src.w.ConfigFile(), "--user", suUser, "--password-file", suFile, "--organization", orgID},
			"an organization that is not an ID": {"organization-move", "export", "--config", src.w.ConfigFile(), "--user", suUser, "--password-file", suFile, "--organization", "acme", "--out", bundle},
			"no bundle for import":              {"organization-move", "import", "--config", dst.w.ConfigFile(), "--user", deUser, "--password-file", deFile, "--manifest-sha256", digest},
			"import without --manifest-sha256":  {"organization-move", "import", "--config", dst.w.ConfigFile(), "--user", deUser, "--password-file", deFile, "--bundle", bundle},
			"rewrap without --manifest-sha256":  {"organization-move", "rewrap", "--from-config", src.w.ConfigFile(), "--config", dst.w.ConfigFile(), "--bundle", bundle},
			"a digest that is not one":          {"organization-move", "rewrap", "--from-config", src.w.ConfigFile(), "--config", dst.w.ConfigFile(), "--bundle", bundle, "--manifest-sha256", "abc"},
			"release without --confirm":         {"organization-move", "release", "--config", src.w.ConfigFile(), "--user", suUser, "--password-file", suFile, "--bundle", bundle, "--receipt-sha256", digest},
			"release without --receipt-sha256":  {"organization-move", "release", "--config", src.w.ConfigFile(), "--user", suUser, "--password-file", suFile, "--bundle", bundle, "--confirm", tn.Organization},
			"a receipt digest that is not one":  {"organization-move", "release", "--config", src.w.ConfigFile(), "--user", suUser, "--password-file", suFile, "--bundle", bundle, "--receipt-sha256", "abc", "--confirm", tn.Organization},
			"rewrap without --from-config":      {"organization-move", "rewrap", "--config", dst.w.ConfigFile(), "--bundle", bundle, "--manifest-sha256", digest},
			"an unknown flag":                   {"organization-move", "verify", "--nonsense"},
		} {
			code, out, errs := src.run(t, &outs, args...)
			if code != 2 {
				t.Errorf("%s: exit %d, want 2\n%s%s", name, code, out, errs)
			}
		}
	})

	t.Run("the password only from a file", func(t *testing.T) {
		for name, args := range map[string][]string{
			"--password":       append(append([]string(nil), exportArgs...), "--password", src.pw),
			"--password=value": append(append([]string(nil), exportArgs...), "--password="+src.pw),
		} {
			code, out, errs := src.run(t, &outs, args...)
			if code != 2 {
				t.Errorf("%s: exit %d, want 2 (a flag that takes a secret does not exist)\n%s%s", name, code, out, errs)
			}
		}
		if _, err := os.Stat(bundle); err == nil {
			t.Error("a bundle was written by a refused command")
		}
		code, _, _ := src.run(t, &outs, "organization-move", "export", "--config", src.w.ConfigFile(), "--user", suUser, "--password-file", filepath.Join(t.TempDir(), "absent"), "--organization", orgID, "--out", bundle)
		if code == 0 {
			t.Error("a missing password file was accepted")
		}
		wrong := filepath.Join(t.TempDir(), "wrong")
		if err := os.WriteFile(wrong, []byte("not-the-password\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		code, _, errs := src.run(t, &outs, "organization-move", "export", "--config", src.w.ConfigFile(), "--user", suUser, "--password-file", wrong, "--organization", orgID, "--out", bundle)
		if code != 1 {
			t.Errorf("a wrong password: exit %d, want 1 (failed, nothing changed)\n%s", code, errs)
		}
		if _, err := os.Stat(bundle); err == nil {
			t.Error("a failed export left a bundle")
		}
	})

	t.Run("an active organization is refused with exit 3 and its reason on a line", func(t *testing.T) {
		code, out, errs := src.run(t, &outs, exportArgs...)
		if code != 3 {
			t.Fatalf("exit %d, want 3\n%s%s", code, out, errs)
		}
		if !strings.Contains(out+errs, "suspended") {
			t.Errorf("the refusal does not say the organization must be suspended:\n%s%s", out, errs)
		}
		if _, err := os.Stat(bundle); err == nil {
			t.Error("a refused export left a bundle")
		}
	})

	src.w.CLI(src.w.Inst.PlatformKey, "tenant", "suspend", "--reason", "move", tn.ID)
	src.w.CLI(src.w.Inst.PlatformKey, "organization", "suspend", "--reason", "move", tn.Organization)
	src.w.Stop(p)

	var receipt string // the digest that release is given
	t.Run("the five commands, exit 0, with -o json", func(t *testing.T) {
		report := func(c *moveCell, args ...string) map[string]any {
			t.Helper()
			code, out, errs := c.run(t, &outs, append(args, "-o", "json")...)
			if code != 0 {
				t.Fatalf("%v: exit %d\n%s%s", args[:2], code, out, errs)
			}
			var m map[string]any
			if err := json.Unmarshal([]byte(out), &m); err != nil {
				t.Fatalf("%v: -o json did not print a JSON object: %v\n%s", args[:2], err, out)
			}
			return m
		}
		exp := report(src, exportArgs...)
		if s, _ := exp["manifest_sha256"].(string); len(s) != 64 {
			t.Errorf("the export report has no manifest digest: %v", exp)
		}
		if o, _ := exp["organization"].(map[string]any); o["id"] != orgID {
			t.Errorf("the export report names the organization %v, want %s", exp["organization"], orgID)
		}
		if ts, _ := exp["tenants"].([]any); len(ts) != 1 {
			t.Errorf("the export report lists %d tenants, want 1", len(ts))
		}
		exported, _ := exp["manifest_sha256"].(string)
		rewrapArgs := []string{"organization-move", "rewrap", "--from-config", src.w.ConfigFile(), "--config", dst.w.ConfigFile(), "--bundle", bundle, "--manifest-sha256"}
		importArgs := []string{"organization-move", "import", "--config", dst.w.ConfigFile(), "--user", deUser, "--password-file", deFile, "--bundle", bundle, "--manifest-sha256"}
		// Another digest is exit 3 before a configuration, a key or a password is read: here there is none to read.
		absent := filepath.Join(t.TempDir(), "absent")
		for name, args := range map[string][]string{
			"rewrap": {"organization-move", "rewrap", "--from-config", absent, "--config", absent, "--bundle", bundle, "--manifest-sha256", digest},
			"import": {"organization-move", "import", "--config", absent, "--user", deUser, "--password-file", absent, "--bundle", bundle, "--manifest-sha256", digest},
		} {
			if code, out, errs := dst.run(t, &outs, args...); code != 3 || !strings.Contains(errs, "refused: ") {
				t.Errorf("%s with another digest: exit %d, want 3 and its reason\n%s%s", name, code, out, errs)
			}
		}
		rewrapped, _ := report(dst, append(rewrapArgs, exported)...)["manifest_sha256"].(string)
		if code, out, errs := dst.run(t, &outs, append(importArgs, exported)...); code != 3 {
			t.Errorf("import with the digest of the export: exit %d, want 3\n%s%s", code, out, errs)
		}
		imp := report(dst, append(importArgs, rewrapped)...)
		if _, ok := imp["tables"]; !ok {
			t.Errorf("the import report has no tables: %v", imp)
		}
		// The receipt says what the destination calls the organization's key; the setting is off here.
		says := func(when string) {
			t.Helper()
			r, err := move.ReadReceipt(bundle)
			if err != nil {
				t.Fatalf("%s: %v", when, err)
			}
			if k := r.Destination.TransitKey; k == nil || k.OrganizationKeys || k.Name != "pandokos-org-"+orgID {
				t.Errorf("%s: the receipt says %+v of the destination's transit key", when, k)
			}
		}
		says("after import")
		if s, _ := imp["receipt_sha256"].(string); s != digestOf(t, filepath.Join(bundle, "receipt.json")) {
			t.Errorf("import says the digest of the receipt is %q, and it is another", s)
		}
		if err := os.Remove(filepath.Join(bundle, "receipt.json")); err != nil {
			t.Fatal(err)
		}
		again := report(dst, "organization-move", "verify", "--config", dst.w.ConfigFile(), "--user", deUser, "--password-file", deFile, "--bundle", bundle)
		says("after verify wrote it again")
		if receipt, _ = again["receipt_sha256"].(string); receipt != digestOf(t, filepath.Join(bundle, "receipt.json")) {
			t.Errorf("verify says the digest of the receipt it wrote is %q, and it is another", receipt)
		}
		// Another digest is exit 3 before a configuration or a password is read: here there is none to read.
		if code, out, errs := src.run(t, &outs, "organization-move", "release", "--config", absent, "--user", suUser, "--password-file", absent, "--bundle", bundle,
			"--receipt-sha256", digest, "--confirm", tn.Organization); code != 3 || !strings.Contains(errs, "refused: the receipt does not have the digest given") {
			t.Errorf("release with another digest: exit %d, want 3 and its reason\n%s%s", code, out, errs)
		}
		// Text output is the default and is not JSON.
		code, out, _ := dst.run(t, &outs, "organization-move", "verify", "--config", dst.w.ConfigFile(), "--user", deUser, "--password-file", deFile, "--bundle", bundle)
		if code != 0 || json.Valid([]byte(out)) {
			t.Errorf("verify without -o json: exit %d, output %q", code, out)
		}
	})

	t.Run("release refuses a wrong name with exit 3, and then releases", func(t *testing.T) {
		rel := []string{"organization-move", "release", "--config", src.w.ConfigFile(), "--user", suUser, "--password-file", suFile, "--bundle", bundle, "--receipt-sha256", receipt}
		code, out, errs := src.run(t, &outs, append(rel, "--confirm", tn.Organization+"x")...)
		if code != 3 {
			t.Errorf("a wrong name: exit %d, want 3\n%s%s", code, out, errs)
		}
		if n := src.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.organization WHERE id = $1::uuid`, orgID); n != 1 {
			t.Error("a refused release removed the organization")
		}
		code, out, errs = src.run(t, &outs, append(rel, "--confirm", tn.Organization)...)
		if code != 0 {
			t.Fatalf("release: exit %d\n%s%s", code, out, errs)
		}
		if n := src.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.tenant WHERE id = $1::uuid`, tn.ID) + src.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.organization WHERE id = $1::uuid`, orgID); n != 0 {
			t.Error("the organization or its tenant is still at the source after release")
		}
		// Release again: the organization is gone, the command refuses and changes nothing.
		code, _, _ = src.run(t, &outs, append(rel, "--confirm", tn.Organization)...)
		if code == 0 {
			t.Error("a second release succeeded")
		}
	})

	t.Run("no secret in any output", func(t *testing.T) {
		src.w.Inst.Canaries.Scan(t, "the outputs of the commands", outs...)
		dst.w.Inst.Canaries.Scan(t, "the outputs of the commands (destination canaries)", outs...)
		for _, o := range outs {
			if strings.Contains(string(o), src.pw) || strings.Contains(string(o), dst.pw) {
				t.Error("an output holds a transfer password")
			}
		}
	})
	_ = instance.Build
}
