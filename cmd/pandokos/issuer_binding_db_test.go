package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/topology"
)

// TestIssuerBindingFlags is T-1353: the four flags (--client-ca-file, --no-client-ca,
// --require-certificate-binding, --no-require-certificate-binding) on "organization-issuer" (sprint 13.2: it was
// "token-issuer") and "platform-issuer",
// "create" and "update", against a running instance. The exclusive pairs are exit 2; several files make one
// bundle; "get" prints three members in JSON and, in text, one line per authority with its subject, SHA-256 and
// end of validity; the tenant's view shows the flag. "certificate-scope" and "certificate-mapping" are unknown
// commands.
func TestIssuerBindingFlags(t *testing.T) {
	w := topology.New(t)
	adm := w.Start("admin")
	w.Catalogue()
	tn := w.AddTenant("cli-binding")
	plat, tadm := w.Inst.PlatformKey, tn.Admin

	dir := t.TempDir()
	var pems [3]string
	var fps [3]string
	var files [3]string
	for i := range pems {
		ca, err := testcert.NewCA(48 * time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		pems[i] = string(ca.CertPEM())
		b, _ := pem.Decode([]byte(pems[i]))
		sum := sha256.Sum256(b.Bytes)
		fps[i] = hex.EncodeToString(sum[:])
		files[i] = filepath.Join(dir, "ca"+string(rune('a'+i))+".pem")
		if err := os.WriteFile(files[i], []byte(pems[i]), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(key string, args ...string) (int, string, string) {
		t.Helper()
		return adm.CLI(t, key, args...)
	}
	asJSON := func(key string, args ...string) map[string]any {
		t.Helper()
		code, out, errs := run(key, append(args, "-o", "json")...)
		if code != 0 {
			t.Fatalf("%s: exit %d\n%s\n%s", strings.Join(args, " "), code, out, errs)
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(out), &m); err != nil {
			t.Fatalf("%s: the output is not JSON: %v\n%s", strings.Join(args, " "), err, out)
		}
		return m
	}

	// The token issuers are the organization's since sprint 13.2: "token-issuer create" is gone, and the registration of
	// a tenant's issuer is made by the administrator of an organization, here one made for the test.
	orgKey := filepath.Join(dir, "organization.key")
	if code, _, errs := run(plat, "organization", "create", "--max-tenants", "1", "--administrator-key-out", orgKey, "cli-binding-org"); code != 0 {
		t.Fatalf("organization create: exit %d %s", code, errs)
	}

	for _, k := range []struct {
		name, key string
		cmd       string
		scope     []string
		extra     []string
	}{
		{"organization-issuer", orgKey, "organization-issuer", []string{"--organization", "cli-binding-org"}, nil},
		{"platform-issuer", plat, "platform-issuer", nil, []string{"--tenant-claim", "org"}},
	} {
		t.Run(k.name, func(t *testing.T) {
			n := 0
			create := func(args ...string) []string {
				n++
				id := strings.ReplaceAll(k.name, "-", "") + string(rune('a'+n))
				base := append([]string{k.cmd, "create"}, k.scope...)
				base = append(base, "--name", id, "--issuer", "https://"+id+".example.test", "--audience", "aud-"+id)
				return append(append(base, k.extra...), args...)
			}
			update := func(id string, args ...string) []string {
				return append(append(append([]string{k.cmd, "update"}, k.scope...), args...), id)
			}

			m := asJSON(k.key, create("--client-ca-file", files[0], "--require-certificate-binding")...)
			id, _ := m["id"].(string)
			if id == "" || m["require_certificate_binding"] != true || m["client_certificate_authorities"] != pems[0] {
				t.Fatalf("created with the flags: %v", m)
			}
			if info, _ := m["client_certificate_authority_info"].([]any); len(info) != 1 {
				t.Errorf("the description of the bundle: %v", m["client_certificate_authority_info"])
			}
			// several files make one bundle, in the order given
			m = asJSON(k.key, update(id, "--client-ca-file", files[1], "--client-ca-file", files[2])...)
			if m["client_certificate_authorities"] != pems[1]+pems[2] || m["require_certificate_binding"] != true {
				t.Errorf("two files: %v", m)
			}
			// a file with two certificates is the same as two files
			both := filepath.Join(dir, "both-"+k.name+".pem")
			if err := os.WriteFile(both, []byte(pems[1]+pems[2]), 0o600); err != nil {
				t.Fatal(err)
			}
			if m = asJSON(k.key, update(id, "--client-ca-file", both)...); m["client_certificate_authorities"] != pems[1]+pems[2] {
				t.Errorf("one file of two certificates: %v", m)
			}
			// get: JSON has the three members, text one line per authority
			g := asJSON(k.key, append(append([]string{k.cmd, "get"}, k.scope...), id)...)
			if info, _ := g["client_certificate_authority_info"].([]any); len(info) != 2 || g["require_certificate_binding"] != true {
				t.Errorf("get -o json: %v", g)
			}
			code, out, errs := run(k.key, append(append([]string{k.cmd, "get"}, k.scope...), id)...)
			if code != 0 {
				t.Fatalf("get: exit %d %s", code, errs)
			}
			for _, fp := range fps[1:] {
				lines := 0
				for _, l := range strings.Split(out, "\n") {
					if strings.Contains(l, fp) {
						lines++
						if !strings.Contains(l, "20") { // not_after, a date with the year
							t.Errorf("the line of %s has no end of validity: %q", fp[:8], l)
						}
					}
				}
				if lines != 1 {
					t.Errorf("the text of get has %d lines naming %s, want one:\n%s", lines, fp, out)
				}
			}
			if strings.Contains(out, "BEGIN CERTIFICATE") {
				t.Errorf("the text of get prints the PEM:\n%s", out)
			}
			if code, out, _ := run(k.key, append([]string{k.cmd, "list"}, k.scope...)...); code != 0 || !strings.Contains(out, id) {
				t.Errorf("list: exit %d\n%s", code, out)
			}
			// the flag is cleared and the bundle emptied
			if m = asJSON(k.key, update(id, "--no-require-certificate-binding")...); m["require_certificate_binding"] != false || m["client_certificate_authorities"] != pems[1]+pems[2] {
				t.Errorf("--no-require-certificate-binding: %v", m)
			}
			if m = asJSON(k.key, update(id, "--no-client-ca")...); m["client_certificate_authorities"] != "" {
				t.Errorf("--no-client-ca: %v", m)
			}
			// the flag without an authority is refused by the API (the CLI says what it was told)
			if code, _, errs := run(k.key, update(id, "--require-certificate-binding")...); code != 1 || !strings.Contains(errs, "invalid_request") {
				t.Errorf("the flag without an authority: exit %d, %q", code, errs)
			}
			// both in one request
			if m = asJSON(k.key, update(id, "--client-ca-file", files[0], "--require-certificate-binding")...); m["require_certificate_binding"] != true {
				t.Errorf("both in one update: %v", m)
			}
			// a file that is not a bundle: the API's refusal
			bad := filepath.Join(dir, "bad.pem")
			_ = os.WriteFile(bad, []byte("not a certificate"), 0o600)
			if code, _, errs := run(k.key, update(id, "--client-ca-file", bad)...); code != 1 || !strings.Contains(errs, "client_certificate_authorities") {
				t.Errorf("a file that is not PEM: exit %d, %q", code, errs)
			}
			// a file that does not exist: a usage error before any request
			if code, out, errs := run(k.key, update(id, "--client-ca-file", filepath.Join(dir, "missing.pem"))...); code != 2 || out != "" || errs == "" {
				t.Errorf("a missing file: exit %d, %q, %q", code, out, errs)
			}

			t.Run("usage errors are exit 2", func(t *testing.T) {
				for name, args := range map[string][]string{
					"the two flags of the flag":      update(id, "--require-certificate-binding", "--no-require-certificate-binding"),
					"a file and no-client-ca":        update(id, "--client-ca-file", files[0], "--no-client-ca"),
					"no-client-ca on create":         create("--no-client-ca"),
					"no-require on create":           create("--no-require-certificate-binding"),
					"client-ca-file without a value": update(id, "--client-ca-file"),
				} {
					if code, out, errs := run(k.key, args...); code != 2 || out != "" || errs == "" {
						t.Errorf("%s: exit %d, stdout %q, stderr %q", name, code, out, errs)
					}
				}
			})
		})
	}

	t.Run("the tenant's view shows the flag", func(t *testing.T) {
		code, out, errs := run(tadm, "token-issuer", "platform", "--tenant", tn.ID, "-o", "json")
		if code != 0 {
			t.Fatalf("exit %d %s", code, errs)
		}
		if strings.Contains(out, "BEGIN CERTIFICATE") || strings.Contains(out, "client_certificate_authorities") {
			t.Errorf("the tenant's view shows the authorities:\n%s", out)
		}
		var v struct {
			Items []map[string]any `json:"items"`
		}
		if err := json.Unmarshal([]byte(out), &v); err != nil {
			t.Fatal(err)
		}
		for _, it := range v.Items {
			if _, ok := it["require_certificate_binding"]; !ok {
				t.Errorf("an item without the flag: %v", it)
			}
		}
	})
	t.Run("the commands of the certificate credential are gone", func(t *testing.T) {
		for _, args := range [][]string{{"certificate-scope", "list"}, {"certificate-mapping", "list", "--tenant", tn.ID}} {
			if code, _, errs := run(plat, args...); code != 2 || !strings.Contains(strings.ToLower(errs), "unknown") {
				t.Errorf("%v: exit %d, %q", args, code, errs)
			}
		}
		code, out, _ := runCmd(t, nil, "help")
		if code != 0 {
			t.Fatalf("help: exit %d", code)
		}
		for _, gone := range []string{"certificate-scope", "certificate-mapping"} {
			if strings.Contains(out, gone) {
				t.Errorf("the usage text still names %s", gone)
			}
		}
	})
}
