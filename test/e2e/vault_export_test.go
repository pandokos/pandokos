package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
)

// TestTenantExportWithTheVault is T-2082: the binary writes the vault only when asked, in files of their owner
// alone, and a key without the permission of the values gets no export.
func TestTenantExportWithTheVault(t *testing.T) {
	t.Parallel()
	p := startBinary(t, opts{level: "info"})
	boot := p.bootstrap(t)
	p.db.CompleteUpgrade(t)
	tid, adminFile := p.newTenant(t, boot, "acme")

	// Two declared values: no recognizer is configured.
	values := []string{"mail-" + strings.Repeat("q", 6) + "@example.com", "other-" + strings.Repeat("z", 6) + "@example.com"}
	request := filepath.Join(t.TempDir(), "register.json")
	body, err := json.Marshal(map[string]any{"scope": "contact-1", "people": []any{map[string]any{"id": "person-1", "emails": values}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(request, body, 0o600); err != nil {
		t.Fatal(err)
	}
	p.mustCLI(t, adminFile, "pseudonymization", "register", "--tenant", tid, "--file", request)

	files := []string{"pseudonymization_settings.json", "pseudonymization_scopes.ndjson", "pseudonymization_values.ndjson"}
	plain := filepath.Join(t.TempDir(), "plain")
	p.mustCLI(t, adminFile, "tenant-export", "--tenant", tid, "--out", plain)
	entries, err := os.ReadDir(plain)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if slices.Contains(files, e.Name()) {
			t.Errorf("an export without the option writes %s", e.Name())
		}
		content, err := os.ReadFile(filepath.Join(plain, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range values {
			if strings.Contains(string(content), v) {
				t.Errorf("an export without the option holds a value in %s", e.Name())
			}
		}
	}

	dir := filepath.Join(t.TempDir(), "vault")
	code, stdout, stderr := p.cli(t, adminFile, "tenant-export", "--tenant", tid, "--out", dir, "--with", "vault")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if !strings.Contains(stderr, "pseudonymization_values.ndjson") || !strings.Contains(stderr, "in clear") {
		t.Errorf("no warning on the error output: %s", stderr)
	}
	for _, v := range values {
		if strings.Contains(stdout+stderr, v) {
			t.Error("the command prints a value")
		}
	}
	for _, name := range append([]string{"manifest.json"}, files...) {
		st, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != 0o600 {
			t.Errorf("%s has mode %v", name, st.Mode().Perm())
		}
	}
	if st, err := os.Stat(dir); err != nil || st.Mode().Perm() != 0o700 {
		t.Errorf("the directory: %v", err)
	}
	content, err := os.ReadFile(filepath.Join(dir, "pseudonymization_values.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, line := range strings.Split(strings.TrimSuffix(string(content), "\n"), "\n") {
		var l struct{ Scope, Token, Kind, Value string }
		if err := json.Unmarshal([]byte(line), &l); err != nil {
			t.Fatal(err)
		}
		if l.Scope != "contact-1" || l.Kind != "email" || !strings.HasPrefix(l.Token, "<EMAIL_") {
			t.Errorf("a line: %s %s %s", l.Scope, l.Token, l.Kind)
		}
		got = append(got, l.Value)
	}
	if !slices.Equal(got, values) {
		t.Errorf("%d values in the file, not those of the vault", len(got))
	}
	var manifest tenantexport.Manifest
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	listed := 0
	for _, f := range manifest.Files {
		if slices.Contains(files, f.Name) {
			listed++
		}
	}
	if listed != len(files) {
		t.Errorf("the manifest lists %d of the files of the vault", listed)
	}

	// Without the permission of the values: everything else that the export reads, and no export.
	var me struct {
		Items []struct {
			Name        string   `json:"name"`
			Permissions []string `json:"permissions"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(p.mustCLI(t, adminFile, "role", "list", "--tenant", tid, "--limit", "100", "-o", "json")), &me); err != nil {
		t.Fatal(err)
	}
	args := []string{"role", "create", "--tenant", tid}
	for _, r := range me.Items {
		if r.Name != "tenant-admin" {
			continue
		}
		for _, perm := range r.Permissions {
			if perm != "pseudonymization:export" {
				args = append(args, "--permission", perm)
			}
		}
	}
	p.mustCLI(t, adminFile, append(args, "all-but-export")...)
	lacking := filepath.Join(t.TempDir(), "lacking.key")
	if err := os.WriteFile(lacking, []byte(p.keyWithRole(t, adminFile, tid, "all-but-export")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	denied := filepath.Join(t.TempDir(), "denied")
	code, _, stderr = p.cli(t, lacking, "tenant-export", "--tenant", tid, "--out", denied, "--with", "vault")
	if code == 0 || !strings.Contains(stderr, "pseudonymization:export") {
		t.Errorf("exit %d, the missing permission is not named: %s", code, stderr)
	}
	if _, err := os.Stat(denied); err == nil {
		t.Error("the directory of a refused export exists")
	}
	if _, err := os.Stat(filepath.Join(denied+".partial", "manifest.json")); err == nil {
		t.Error("a manifest was written by a refused export")
	}
	if b, err := os.ReadFile(filepath.Join(denied+".partial", "pseudonymization_values.ndjson")); err == nil && len(b) != 0 {
		t.Error("the refused export holds values")
	}
	// The same key still makes the export of every day.
	p.mustCLI(t, lacking, "tenant-export", "--tenant", tid, "--out", filepath.Join(t.TempDir(), "everyday"))
	if code := p.stop(t); code != 0 {
		t.Fatalf("exit code %d", code)
	}
}
