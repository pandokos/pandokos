package repo

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/kernel/authn"
)

// certificateCredentialNames are the names of the certificate as a credential (sprint 8.3), removed by sprint 8.4.
var certificateCredentialNames = []string{
	"certificate_scope", "certificate_mapping", "certificate-scope", "certificate-mapping", "CertificateScope", "CertificateMapping",
	"client-certificate", "client_ca_file", "clientCA", "client_max_lifetime", "KindCertificate", "AuthenticateCertificate",
}

// namesThatAssertTheirAbsence are the files of the tests of sprint 8.4 that name the removed things in order to say
// that they are gone (an unknown key, an unknown command, a column constraint, a literal that is an ordinary
// malformed credential). Each is a test file; none is read by the product.
var namesThatAssertTheirAbsence = map[string]bool{
	"cmd/pandokos/issuer_binding_db_test.go":                        true,
	"internal/config/request_client_certificate_test.go":            true,
	"internal/kernel/declare/issuer_binding_test.go":                true,
	"internal/modules/llmgateway/gateway/peer_certificates_test.go": true,
	"internal/kernel/lifecycle/erasure_0020_db_test.go":             true,
	"internal/kernel/store/migrations/upgrade_0020_db_test.go":      true,
	"internal/kernel/tenantexport/issuer_binding_test.go":           true,
	"test/chart/request_client_certificate_test.go":                 true,
	"test/isolation/issuer_binding_test.go":                         true,
	"test/repo/bound_tokens_test.go":                                true,
}

// TestNoCertificateCredential is T-R122: outside the frozen history (docs/history, planning/, ADR 0086, the two
// migrations 0019 and 0020 and the test of 0019, the release notes) and the files of the tests that say the names are gone, no file
// holds a name of the certificate as a credential; docs/operations/mutual-tls.md does not exist and nothing links
// to it.
func TestNoCertificateCredential(t *testing.T) {
	base := root(t)
	skipDir := map[string]bool{".git": true, "node_modules": true, "local": true, "__pycache__": true, ".venv": true, "vendor": true}
	exempt := func(rel string) bool {
		switch {
		case strings.HasPrefix(rel, "docs/history/"), strings.HasPrefix(rel, "planning/"), strings.HasPrefix(rel, "docs/releases/"),
			strings.HasPrefix(rel, "docs/adr/0086-"):
			return true
		case strings.HasPrefix(rel, "internal/kernel/store/migrations/sql/0019_"), strings.HasPrefix(rel, "internal/kernel/store/migrations/sql/0020_"):
			return true
		case rel == "internal/kernel/store/migrations/upgrade_0019_db_test.go": // the test of migration 0019, which creates the tables
			return true
		}
		return namesThatAssertTheirAbsence[rel]
	}
	found := map[string][]string{}
	scanned := 0
	err := filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skipDir[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(base, path)
		rel = filepath.ToSlash(rel)
		info, err := d.Info()
		if err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		if !info.Mode().IsRegular() || info.Size() > 4<<20 || exempt(rel) {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		if !utf8.Valid(b) || strings.IndexByte(string(b), 0) >= 0 {
			return nil
		}
		scanned++
		text := string(b)
		for _, name := range certificateCredentialNames {
			if strings.Contains(text, name) {
				found[rel] = append(found[rel], name)
			}
		}
		if strings.Contains(text, "mutual-tls.md") {
			found[rel] = append(found[rel], "a link to mutual-tls.md")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if scanned < 500 {
		t.Fatalf("only %d files scanned: the walk looked at nothing", scanned)
	}
	var files []string
	for f := range found {
		files = append(files, f)
	}
	sort.Strings(files)
	for _, f := range files {
		t.Errorf("%s still holds %s", f, strings.Join(found[f], ", "))
	}
	if _, err := os.Stat(filepath.Join(base, "docs", "operations", "mutual-tls.md")); err == nil {
		t.Error("docs/operations/mutual-tls.md still exists")
	}
}

// TestBoundTokensGuide is T-R123: the guide names the key, the two members, the four flags of the CLI and exactly
// the reasons of section 5.6 that the code has; its table of identity providers names the versions pinned in
// test/idp/compose.yaml; the files it names exist.
func TestBoundTokensGuide(t *testing.T) {
	const guidePath = "docs/operations/certificate-bound-tokens.md"
	guide := read(t, guidePath)

	for _, want := range []string{
		"listeners.inference.tls.request_client_certificate", "PANDOKOS_LISTENERS_INFERENCE_TLS_REQUEST_CLIENT_CERTIFICATE",
		"require_certificate_binding", "client_certificate_authorities",
		"--client-ca-file", "--no-client-ca", "--require-certificate-binding", "--no-require-certificate-binding",
		"tls.inference.requestClientCertificate", "cnf", "x5t#S256",
	} {
		if !strings.Contains(guide, want) {
			t.Errorf("the guide does not name %s", want)
		}
	}

	t.Run("the reasons are those the code has", func(t *testing.T) {
		want := []string{"certificate_binding_required", "certificate_missing", "certificate_mismatch", "certificate_expired", "certificate_untrusted"}
		code := map[string]bool{}
		for _, r := range authn.Reasons {
			if strings.HasPrefix(r, "certificate_") {
				code[r] = true
			}
		}
		for _, r := range want {
			if !code[r] {
				t.Errorf("the code has no reason %s", r)
			}
		}
		if len(code) != len(want) {
			t.Errorf("the code has %d reasons that start with certificate_ (%v), the design has %d", len(code), code, len(want))
		}
		named := map[string]bool{}
		for _, m := range regexp.MustCompile("`(certificate_[a-z_]+)`").FindAllStringSubmatch(guide, -1) {
			named[m[1]] = true
		}
		for r := range code {
			if !named[r] {
				t.Errorf("the guide does not explain the reason %s", r)
			}
		}
		for r := range named {
			if !code[r] && r != "certificate_bound" {
				t.Errorf("the guide names %s, which is no reason of the code", r)
			}
		}
		for _, gone := range []string{"ambiguous_identity", "identity_not_acceptable", "no_identity", "scope_unknown", "identity_not_mapped", "no_certificate"} {
			if strings.Contains(guide, "`"+gone+"`") {
				t.Errorf("the guide names the removed reason %s", gone)
			}
		}
	})

	t.Run("the identity providers are those of the rig", func(t *testing.T) {
		compose := read(t, "test/idp/compose.yaml")
		pinned := func(image string) string {
			m := regexp.MustCompile(`image: \S*` + image + `:([^@\s]+)`).FindStringSubmatch(compose)
			if m == nil {
				t.Fatalf("test/idp/compose.yaml pins no image of %s", image)
			}
			return m[1]
		}
		for name, version := range map[string]string{"Keycloak": pinned("keycloak"), "Ory Hydra": pinned("hydra"), "authentik": pinned("server")} {
			found := false
			for _, line := range strings.Split(guide, "\n") {
				if strings.HasPrefix(line, "|") && strings.Contains(line, name) && strings.Contains(line, version) {
					found = true
				}
			}
			if !found {
				t.Errorf("the table of identity providers has no row for %s %s", name, version)
			}
		}
	})

	t.Run("the files it names exist", func(t *testing.T) {
		paths := map[string]bool{}
		for _, m := range regexp.MustCompile("`((?:docs|test|deploy|internal|cmd|api)/[A-Za-z0-9_./-]+[A-Za-z0-9_])`").FindAllStringSubmatch(guide, -1) {
			paths[m[1]] = true
		}
		dir := filepath.Dir(guidePath)
		for _, m := range regexp.MustCompile(`\]\(([^)#\s]+)(?:#[^)]*)?\)`).FindAllStringSubmatch(guide, -1) {
			if strings.Contains(m[1], "://") || strings.HasPrefix(m[1], "mailto:") {
				continue
			}
			paths[filepath.ToSlash(filepath.Join(dir, m[1]))] = true
		}
		if len(paths) == 0 {
			t.Error("the guide names no file: the check looked at nothing")
		}
		for p := range paths {
			if _, err := os.Stat(filepath.Join(root(t), filepath.FromSlash(p))); err != nil {
				t.Errorf("the guide names %s, which does not exist", p)
			}
		}
	})
}

// TestRequirementsAndRoadmapAgree is T-R124: IAM-15 and IAM-16 have the texts of the sprint and priority S; the
// exclusions row and SEC-02 name IAM-16; the roadmap has sprints 8.3 and 8.4 under v0.4.0 and no certificate-bound
// tokens after 1.0.
func TestRequirementsAndRoadmapAgree(t *testing.T) {
	reqs := read(t, "docs/requirements/README.md")
	row := func(id string) []string {
		t.Helper()
		for _, l := range strings.Split(reqs, "\n") {
			if strings.HasPrefix(l, "| "+id+" |") {
				var cells []string
				for _, c := range strings.Split(strings.Trim(l, "|"), "|") {
					cells = append(cells, strings.TrimSpace(c))
				}
				return cells
			}
		}
		t.Fatalf("the requirements have no row %s", id)
		return nil
	}
	t.Run("IAM-15 and IAM-16", func(t *testing.T) {
		for id, text := range map[string]string{
			"IAM-15": "The inference listener can request a client certificate and verify it against the certificate authorities registered on a trusted issuer. A certificate is never a credential on its own: it binds tokens (IAM-16)",
			"IAM-16": "Access tokens of a trusted issuer can be bound to the client certificate (RFC 8705): a bound token is accepted only on a connection that proved possession of that certificate, and a registration can require binding",
		} {
			cells := row(id)
			if len(cells) < 3 || cells[1] != text {
				t.Errorf("%s: the text is %q, want %q", id, cells[1], text)
			}
			if len(cells) < 3 || cells[2] != "S" {
				t.Errorf("%s: the priority is %q, want S", id, cells[2])
			}
		}
	})
	t.Run("SEC-02 and the exclusions", func(t *testing.T) {
		if cells := row("SEC-02"); len(cells) < 2 || !strings.Contains(cells[1], "IAM-16") || strings.Contains(cells[1], "IAM-15") {
			t.Errorf("SEC-02 says %q: the sender-constrained option is IAM-16", cells[1])
		}
		found := false
		for _, l := range strings.Split(reqs, "\n") {
			if strings.HasPrefix(l, "| DPoP, HTTP message signatures") {
				found = true
				if !strings.Contains(l, "IAM-16") || strings.Contains(l, "mutual TLS (IAM-15") {
					t.Errorf("the exclusions row says %q", l)
				}
			}
		}
		if !found {
			t.Error("the requirements have no exclusions row for DPoP")
		}
	})
	t.Run("the roadmap", func(t *testing.T) {
		lines := strings.Split(read(t, "planning/roadmap.md"), "\n")
		idx := func(prefix string) int {
			for i, l := range lines {
				if strings.HasPrefix(l, prefix) {
					return i
				}
			}
			t.Fatalf("the roadmap has no line that starts with %s", prefix)
			return -1
		}
		v04, v10, after := idx("| | **v0.4.0"), idx("| | **v1.0.0"), idx("## After 1.0")
		for _, sprint := range []string{"| 8.3 |", "| 8.4 |"} {
			if i := idx(sprint); i <= v04 || i >= v10 {
				t.Errorf("sprint %s is on line %d, not between v0.4.0 (%d) and v1.0.0 (%d)", sprint, i, v04, v10)
			}
		}
		later := strings.Join(strings.Fields(strings.Join(lines[after:], " ")), " ")
		if strings.Contains(strings.ToLower(later), "certificate-bound tokens") {
			t.Error("the roadmap still plans certificate-bound tokens after 1.0")
		}
	})
}
