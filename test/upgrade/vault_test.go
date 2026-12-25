//go:build upgrade

package upgrade

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/instance"
)

// TestUpgradeToTheVault is T-1929 on the previous release, which has the vault: what it protected is restored after
// the upgrade, the same text gets the same tokens, and its policy and the account bound to it are still there. A
// tenant of the previous release cannot take the name of the built-in role of pseudonymization, so the upgrade finds no
// custom role to report. (That a custom role with the name of a built-in role is reported and holds back "upgrade
// complete" is TestUpgradeCommandsCollidingRole in cmd/pandokos, for connection-user and pseudonymization-user.)
func TestUpgradeToTheVault(t *testing.T) {
	t.Parallel()
	w := newWorldOf(t, []string{"a"})
	a := w.tenants["a"]
	key := readFileTrim(t, a.Admin)
	const role = "pseudonymization-user"
	if code, out, errs := w.proc.CLI(t, a.Admin, "role", "create", "--tenant", a.ID, "--permission", "audit:read", role); code == 0 {
		t.Fatalf("the previous release created a custom role with the name of a built-in role\n%s%s", out, errs)
	}
	file := filepath.Join(t.TempDir(), "policy.yaml")
	if err := os.WriteFile(file, []byte("name: standard\nkinds: [email]\nordinary_words: always\nterms:\n  - label: PROJECT\n    values: [Aurora]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.cli(a.Admin, "pseudonymization", "policy", "apply", "--tenant", a.ID, "--file", file)
	w.cli(a.Admin, "pseudonymization", "account", "bind", "--tenant", a.ID, "--policy", "standard", a.SA)

	url := func(p *instance.Process, operation string) string {
		return "http://" + p.Admin + "/v1/tenants/" + a.ID + "/pseudonymization/" + operation
	}
	const text = "Ha chiamato Mario Rossi, richiamare il signor Rossi."
	status, _, body := post(t, http.MethodPost, url(w.proc, "people/register"), key,
		map[string]any{"scope": "call", "people": []any{map[string]any{"id": "person-1", "names": []any{map[string]string{"text": "Mario Rossi"}}}}}, nil)
	if status != http.StatusOK {
		t.Fatalf("register a person on the previous release: %d %s", status, body)
	}
	// Known people alone: the installation has no recognizer.
	protect := func(p *instance.Process) string {
		status, _, body := post(t, http.MethodPost, url(p, "protect"), key,
			map[string]any{"scope": "call", "detect": "known", "texts": []any{map[string]string{"text": text}}}, nil)
		var out struct{ Texts []struct{ Text string } }
		if status != http.StatusOK || json.Unmarshal([]byte(body), &out) != nil || len(out.Texts) != 1 {
			t.Fatalf("protect: %d %s", status, body)
		}
		return out.Texts[0].Text
	}
	protected := protect(w.proc)
	if strings.Contains(protected, "Rossi") {
		t.Fatalf("the previous release did not protect the text: %s", protected)
	}

	p, _, proc := quietUpgrade(t, w)
	code, out, errs := p.New.WithCanaries(p.Canaries).Run(t, p.Env, "upgrade", "status")
	if code != 0 || !strings.Contains(out, "custom roles with the name of a built-in role: 0\n") {
		t.Errorf("upgrade status: exit %d, want no role reported\n%s%s", code, out, errs)
	}
	status, _, body = post(t, http.MethodPost, url(proc, "restore"), key, map[string]any{"scope": "call", "texts": []string{protected}}, nil)
	if status != http.StatusOK || !strings.Contains(body, text) {
		t.Errorf("restore of what the previous release protected: %d %s", status, body)
	}
	if again := protect(proc); again != protected {
		t.Errorf("the same text has other tokens after the upgrade: %s, was %s", again, protected)
	}
	status, _, body = post(t, http.MethodGet, url(proc, "accounts/"+a.SA), key, nil, nil)
	if status != http.StatusOK || !json.Valid([]byte(body)) || !strings.Contains(body, `"standard"`) {
		t.Errorf("the account after the upgrade: %d %s, want it bound to standard", status, body)
	}
}
