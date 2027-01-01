//go:build upgrade

package upgrade

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/personal"
	"github.com/pandokos/pandokos/test/testutil"
)

// ibanOf is an invented Italian IBAN with correct check digits: the bank and branch codes are zeros.
func ibanOf(account int) string {
	bban := fmt.Sprintf("X0000000000%012d", account)
	var digits strings.Builder
	for _, c := range bban + "IT00" {
		if c >= 'A' {
			fmt.Fprintf(&digits, "%d", c-'A'+10)
		} else {
			digits.WriteRune(c)
		}
	}
	n, _ := new(big.Int).SetString(digits.String(), 10)
	return fmt.Sprintf("IT%02d%s", 98-n.Mod(n, big.NewInt(97)).Int64(), bban)
}

// entries is the number of values of each kind that the vault of a tenant holds, read as the superuser.
func entries(t *testing.T, w *world, tenantID string) map[string]int {
	t.Helper()
	rows, err := w.db.Super(t).Query(testCtx(), `SELECT kind, count(*)::int FROM pandokos.pseudonymization_entry WHERE tenant_id = $1::uuid GROUP BY kind`, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var kind string
		var n int
		if err := rows.Scan(&kind, &n); err != nil {
			t.Fatal(err)
		}
		out[kind] = n
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestUpgradeToTheVault is T-1929 and T-2773 on the previous release, which has the vault: what it protected is restored
// after the upgrade, its values are found again as known values with their tokens, <IBAN_1> and the name words included, and
// its policy and the account bound to it are still there. The policy it wrote names a kind that this release asks a
// recognizer for: with none it refuses, on the direct API and on a model call, and written again without kinds it works
// for known values. A bank account found from then on is of the new kind, and no new IBAN is made. A tenant of the
// previous release cannot take the name of the built-in role of pseudonymization, so the upgrade finds no custom role
// to report. (That a custom role with the name of a built-in role is reported and holds back "upgrade complete" is
// TestUpgradeCommandsCollidingRole in cmd/pandokos, for connection-user and pseudonymization-user.)
func TestUpgradeToTheVault(t *testing.T) {
	t.Parallel()
	w := newWorldOf(t, []string{"a"})
	a := w.tenants["a"]
	key := readFileTrim(t, a.Admin)
	const role = "pseudonymization-user"
	if code, out, errs := w.proc.CLI(t, a.Admin, "role", "create", "--tenant", a.ID, "--permission", "audit:read", role); code == 0 {
		t.Fatalf("the previous release created a custom role with the name of a built-in role\n%s%s", out, errs)
	}
	dir := t.TempDir()
	apply := func(p *instance.Process, members string) {
		t.Helper()
		file := filepath.Join(dir, "policy.yaml")
		doc := "name: standard\ndefault: true\n" + members + "terms:\n  - label: PROJECT\n    values: [Aurora]\n"
		if err := os.WriteFile(file, []byte(doc), 0o600); err != nil {
			t.Fatal(err)
		}
		if code, out, errs := p.CLI(t, a.Admin, "pseudonymization", "policy", "apply", "--tenant", a.ID, "--file", file); code != 0 {
			t.Fatalf("policy apply: exit %d\n%s%s", code, out, errs)
		}
	}
	apply(w.proc, "kinds: [email, iban]\nordinary_words: always\nlabels: it\n")
	w.cli(a.Admin, "pseudonymization", "account", "bind", "--tenant", a.ID, "--policy", "standard", a.SA)

	url := func(p *instance.Process, operation string) string {
		return "http://" + p.Admin + "/v1/tenants/" + a.ID + "/pseudonymization/" + operation
	}
	iban, mail := ibanOf(1), "mario.rossi@example.com"
	text := "Ha chiamato Mario Rossi, richiamare il signor Rossi: Mario scrive da " + mail + ", IBAN " + iban + ", progetto Aurora."
	protect := func(p *instance.Process, text string, members map[string]any) (int, string) {
		t.Helper()
		in := map[string]any{"scope": "call", "texts": []any{map[string]string{"text": text}}}
		maps.Copy(in, members)
		status, _, body := post(t, http.MethodPost, url(p, "protect"), key, in, nil)
		var out struct{ Texts []struct{ Text string } }
		if status != http.StatusOK {
			return status, body
		}
		if json.Unmarshal([]byte(body), &out) != nil || len(out.Texts) != 1 {
			t.Fatalf("protect: %d %s", status, body)
		}
		return status, out.Texts[0].Text
	}
	status, _, body := post(t, http.MethodPost, url(w.proc, "people/register"), key,
		map[string]any{"scope": "call", "people": []any{map[string]any{"id": "person-1", "names": []any{map[string]string{"text": "Mario Rossi"}}}}}, nil)
	if status != http.StatusOK {
		t.Fatalf("register a person on the previous release: %d %s", status, body)
	}
	status, protected := protect(w.proc, text, nil)
	if status != http.StatusOK {
		t.Fatalf("protect on the previous release: %d %s", status, protected)
	}
	for _, token := range []string{"<PERSONA_1:NOME_2 ", "<NOME_2>", "<COGNOME_3>", "<EMAIL_1>", "<IBAN_1>", "<PROJECT_1>"} {
		if !strings.Contains(protected, token) {
			t.Fatalf("the previous release wrote no %s: %s", token, protected)
		}
	}
	vault := entries(t, w, a.ID)

	p, _, proc := quietUpgrade(t, w)
	code, out, errs := p.New.WithCanaries(p.Canaries).Run(t, p.Env, "upgrade", "status")
	if code != 0 || !strings.Contains(out, "custom roles with the name of a built-in role: 0\n") {
		t.Errorf("upgrade status: exit %d, want no role reported\n%s%s", code, out, errs)
	}
	status, _, body = post(t, http.MethodPost, url(proc, "restore"), key, map[string]any{"scope": "call", "texts": []string{protected}}, nil)
	var restored struct{ Texts []string }
	if status != http.StatusOK || json.Unmarshal([]byte(body), &restored) != nil || !slices.Equal(restored.Texts, []string{text}) {
		t.Errorf("restore of what the previous release protected: %d %s", status, body)
	}
	status, _, body = post(t, http.MethodGet, url(proc, "accounts/"+a.SA), key, nil, nil)
	if status != http.StatusOK || !json.Valid([]byte(body)) || !strings.Contains(body, `"standard"`) {
		t.Errorf("the account after the upgrade: %d %s, want it bound to standard", status, body)
	}

	// The stored policy is still the one of the previous release, and no recognizer is configured.
	status, _, body = post(t, http.MethodGet, url(proc, "policies/standard"), key, nil, nil)
	if status != http.StatusOK || !strings.Contains(body, `"usable":false`) || !strings.Contains(body, `"unusable_reason":"recognizer_not_configured"`) {
		t.Errorf("the stored policy after the upgrade: %d %s", status, body)
	}
	if status, answer := protect(proc, text, nil); status != http.StatusConflict || !strings.Contains(answer, `"recognizer_not_configured"`) {
		t.Errorf("protect under the stored policy: %d %s", status, answer)
	}
	sent := len(w.up.Requests())
	status, _, body = post(t, http.MethodPost, "http://"+proc.Inference+"/openai/v1/chat/completions", a.InferenceKey,
		map[string]any{"model": fakeprovider.ModelBasic, "messages": []any{map[string]string{"role": "user", "content": text}}},
		map[string]string{"X-Pandokos-Scope": "call"})
	if status != http.StatusServiceUnavailable || !strings.Contains(body, "protection_unavailable") {
		t.Errorf("a model call under the stored policy: %d %s", status, body)
	}
	if n := len(w.up.Requests()); n != sent {
		t.Errorf("the provider received %d requests of a call that is refused", n-sent)
	}
	if got := entries(t, w, a.ID); !maps.Equal(got, vault) {
		t.Errorf("the refused calls left the vault with %v, it held %v", got, vault)
	}

	// Written again without kinds: the values of the previous release are known ones, with their tokens.
	apply(proc, "kinds: []\n")
	italian := map[string]any{"language": "it"}
	testutil.Eventually(t, time.Minute, "the policy in force", func() bool {
		status, _ := protect(proc, text, italian)
		return status == http.StatusOK
	})
	if status, again := protect(proc, text, italian); status != http.StatusOK || again != protected {
		t.Errorf("the same text has other tokens after the upgrade: %d %s, was %s", status, again, protected)
	}
	if got := entries(t, w, a.ID); !maps.Equal(got, vault) {
		t.Errorf("protecting the known text changed the vault: %v, was %v", got, vault)
	}

	// With a recognizer that finds both accounts: the known one keeps its token, the other is a bank account.
	recognizer := personal.NewRecognizer(t)
	other := ibanOf(2)
	recognizer.Value("bank_account", iban)
	recognizer.Value("bank_account", other)
	if code := proc.Stop(t); code != 0 {
		t.Errorf("the server exited %d", code)
	}
	found := p.New.WithCanaries(p.Canaries).Serve(t, append(recognizer.Env(), p.Env...))
	found.Ready(t)
	testutil.Eventually(t, time.Minute, "the catalogue of the recognizer", func() bool {
		status, _, _ := post(t, http.MethodGet, url(found, "kinds"), key, nil, nil)
		return status == http.StatusOK
	})
	apply(found, "kinds: [bank_account]\n")
	var got string
	testutil.Eventually(t, time.Minute, "the policy in force", func() bool {
		status, got = protect(found, "Da "+iban+" a "+other+".", italian)
		return status == http.StatusOK && !strings.Contains(got, other)
	})
	if want := "Da <IBAN_1> a <CONTO_1>."; got != want {
		t.Errorf("a known IBAN and a bank account found: %s, want %s", got, want)
	}
	vault["bank_account"] = 1
	if after := entries(t, w, a.ID); !maps.Equal(after, vault) {
		t.Errorf("the vault holds %v, want %v", after, vault)
	}
}
