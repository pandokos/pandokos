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
	"regexp"
	"slices"
	"strconv"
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

// vatOf is an invented Italian VAT number with a correct check digit.
func vatOf(number int) string {
	digits := fmt.Sprintf("%010d", number)
	sum := 0
	for i, c := range digits {
		d := int(c - '0')
		if i%2 == 1 {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
	}
	return digits + fmt.Sprint((10-sum%10)%10)
}

// rows is every row of the entries of a tenant, with every column, as the superuser reads it.
func rows(t *testing.T, w *world, tenantID string) []string {
	t.Helper()
	r, err := w.db.Super(t).Query(testCtx(), `SELECT e::text FROM pandokos.pseudonymization_entry e WHERE tenant_id = $1::uuid ORDER BY id`, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var out []string
	for r.Next() {
		var row string
		if err := r.Scan(&row); err != nil {
			t.Fatal(err)
		}
		out = append(out, row)
	}
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestVaultOfThePreviousReleaseIsFound is T-2799: a vault that the previous release filled is read by this one with
// no recognizer. Every value is found in the writing it was stored in, with its token. No two values of the vault
// are one value, but the two pairs named below. Nothing is written to its rows. What is not found of it is listed in
// the table, one row for each case.
func TestVaultOfThePreviousReleaseIsFound(t *testing.T) {
	t.Parallel()
	w := newWorldOf(t, []string{"a"})
	a := w.tenants["a"]
	key := readFileTrim(t, a.Admin)
	url := func(p *instance.Process, operation string) string {
		return "http://" + p.Admin + "/v1/tenants/" + a.ID + "/pseudonymization/" + operation
	}
	file := filepath.Join(t.TempDir(), "policy.yaml")
	apply := func(p *instance.Process, kinds string) {
		t.Helper()
		doc := "name: standard\ndefault: true\nkinds: " + kinds + "\n"
		if err := os.WriteFile(file, []byte(doc), 0o600); err != nil {
			t.Fatal(err)
		}
		if code, out, errs := p.CLI(t, a.Admin, "pseudonymization", "policy", "apply", "--tenant", a.ID, "--file", file); code != 0 {
			t.Fatalf("policy apply: exit %d\n%s%s", code, out, errs)
		}
	}
	protect := func(p *instance.Process, text string) string {
		t.Helper()
		return protectText(t, url(p, "protect"), key, text)
	}
	apply(w.proc, "[card, vat]")

	// The stored writings, by the name the table below calls their tokens with.
	card, vat, iban := "4111 1111 1111 1111", "IT"+vatOf(1234567001), ibanOf(3)
	stored := []struct{ name, writing string }{
		{"person", "Mario Rossi"},
		{"phone", "+39 342 000 1234"},
		{"national", "343 000 5678"},
		{"mail", "mario.rossi@example.com"},
		{"street", "Via Verdi, 12, Bologna"},
		{"tax", "BNCMRA80A01F205X"},
		{"iban", iban},
		{"card", card},
		{"vat", vat},
		{"ward", "Reparto Blu"},
		{"code", "QX-7781"},
		// The two pairs that are one value from this release on. Two values of others by their capitals and white
		// space alone: this release compares neither.
		{"ward2", "reparto verde"},
		{"ward3", "Reparto  Verde"},
		// Two tax codes by a sign that the previous release kept: this release compares the letters and numbers of a
		// given value.
		{"slash", "ZZ12/34"},
		{"plain", "ZZ1234"},
	}
	values := func(names ...string) []string {
		var out []string
		for _, s := range stored {
			if slices.Contains(names, s.name) {
				out = append(out, s.writing)
			}
		}
		return out
	}
	status, _, body := post(t, http.MethodPost, url(w.proc, "people/register"), key, map[string]any{"scope": "call", "people": []any{map[string]any{
		"id": "person-1", "names": []any{map[string]string{"text": "Mario Rossi"}},
		"phones": values("phone", "national"), "emails": values("mail"), "addresses": values("street"),
		"tax_codes": values("tax", "slash", "plain"), "ibans": values("iban"),
		"others": []any{
			map[string]string{"label": "REPARTO", "value": "Reparto Blu"}, map[string]string{"label": "PRATICA", "value": "QX-7781"},
			map[string]string{"label": "REPARTO", "value": "reparto verde"}, map[string]string{"label": "REPARTO", "value": "Reparto  Verde"},
		},
	}}}, nil)
	if status != http.StatusOK {
		t.Fatalf("register on the previous release: %d %s", status, body)
	}
	all := make([]string, len(stored))
	for i, s := range stored {
		all[i] = s.writing
	}
	// The card and the VAT number are stored by what the previous release finds.
	text := strings.Join(all, " ; ")
	protected := protect(w.proc, text)
	tokens, seen := map[string]string{}, map[string]string{}
	for _, s := range stored {
		token := protect(w.proc, s.writing)
		if !strings.HasPrefix(token, "<") || !strings.HasSuffix(token, ">") {
			t.Fatalf("the previous release replaced the %s with %q", s.name, token)
		}
		if first, ok := seen[token]; ok {
			t.Fatalf("the previous release holds %s and %s as one value", first, s.name)
		}
		tokens[s.name], seen[token] = token, s.name
	}
	vault := rows(t, w, a.ID)

	_, _, proc := quietUpgrade(t, w)
	apply(proc, "[]")
	testutil.Eventually(t, time.Minute, "the policy in force", func() bool {
		status, _, _ := post(t, http.MethodPost, url(proc, "protect"), key, map[string]any{"scope": "call", "texts": []any{map[string]string{"text": "x"}}}, nil)
		return status == http.StatusOK
	})
	restore := func(text string) string {
		t.Helper()
		status, _, body := post(t, http.MethodPost, url(proc, "restore"), key, map[string]any{"scope": "call", "texts": []string{text}}, nil)
		var out struct{ Texts []string }
		if status != http.StatusOK || json.Unmarshal([]byte(body), &out) != nil || len(out.Texts) != 1 {
			t.Fatalf("restore: %d %s", status, body)
		}
		return out.Texts[0]
	}
	// The previous release wrote each run of white space of a value as one space.
	if got := restore(protected); got != strings.ReplaceAll(text, "  ", " ") {
		t.Errorf("restore of what the previous release protected: %q", got)
	}

	// Every stored writing has its token, but the second of each pair: the lowest number answers for both, and both
	// tokens still restore.
	numbered := func(token string) int {
		n, err := strconv.Atoi(strings.TrimSuffix(token[strings.LastIndex(token, "_")+1:], ">"))
		if err != nil {
			t.Fatalf("no number in %s", token)
		}
		return n
	}
	one := map[string]string{}
	for _, pair := range [][2]string{{"ward2", "ward3"}, {"slash", "plain"}} {
		low, high := pair[0], pair[1]
		if numbered(tokens[low]) > numbered(tokens[high]) {
			low, high = high, low
		}
		one[high] = low
		if restore(tokens[low]) == restore(tokens[high]) {
			t.Errorf("%s and %s restore as one writing", low, high)
		}
	}
	for _, s := range stored {
		want := tokens[s.name]
		if other, ok := one[s.name]; ok {
			want = tokens[other]
		}
		if got := protect(proc, s.writing); got != want {
			t.Errorf("the %s in the writing it was stored in: %s, want %s", s.name, got, want)
		}
	}

	// Other writings of the stored values. In want, {x} is the token of x; a row without one is a value that this
	// release does not find without a recognizer.
	name := regexp.MustCompile(`\{[a-z]+\}`)
	spaced := strings.ReplaceAll(iban[:4]+" "+iban[4:], " ", "  ")
	for _, c := range []struct{ what, text, want string }{
		{"a phone parted otherwise, its plus sign part of the place", "+39.342-000-1234", "{phone}"},
		{"a tax code parted", "BNC MRA 80A01 F205X", "{tax}"},
		{"an IBAN parted", spaced, "{iban}"},
		{"a card parted otherwise", "4111-1111-1111-1111", "{card}"},
		{"a VAT number parted", vat[:2] + " " + vat[2:], "{vat}"},
		{"an e-mail address in capitals", "MARIO.ROSSI@EXAMPLE.COM", "{mail}"},
		{"an e-mail address without its dot", "mariorossi@example.com", "mariorossi@example.com"},
		{"an address in capitals and spaces", "VIA VERDI,  12, BOLOGNA", "{street}"},
		{"a value of others in capitals", "REPARTO BLU", "{ward}"},
		{"a value of others without its sign", "QX 7781", "QX 7781"},
		// §10 of the design, for 17.4.
		{"an address stored with commas, written without", "Via Verdi 12 Bologna", "Via Verdi 12 Bologna"},
		{"a phone stored without prefix, written with it apart", "+39 343 000 5678", "+39 {national}"},
		{"a phone stored without prefix, written with it in one group", "+393430005678", "+393430005678"},
		{"a phone stored with prefix, written without it", "342 000 1234", "342 000 1234"},
		{"the words of a name declared as one text", "Rossi e Mario", "<SURNAME_3> e <NAME_2>"},
	} {
		want := name.ReplaceAllStringFunc(c.want, func(m string) string { return tokens[m[1:len(m)-1]] })
		if got := protect(proc, c.text); got != want {
			t.Errorf("%s: %s, want %s", c.what, got, want)
		}
	}
	if after := rows(t, w, a.ID); !slices.Equal(after, vault) {
		t.Errorf("the rows of the vault changed: %d rows, were %d", len(after), len(vault))
	}
}
