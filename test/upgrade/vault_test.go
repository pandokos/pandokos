//go:build upgrade

package upgrade

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/personal"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestUpgradeNoCollidingRole is T-1929: a tenant of the previous release cannot take the name of the built-in role of
// pseudonymization, so the upgrade finds no custom role to report. (That a custom role with the name of a built-in
// role is reported and holds back "upgrade complete" is TestUpgradeCommandsCollidingRole in cmd/pandokos, for
// connection-user and pseudonymization-user.)
func TestUpgradeNoCollidingRole(t *testing.T) {
	t.Parallel()
	w := newWorldOf(t, []string{"a"})
	a := w.tenants["a"]
	const role = "pseudonymization-user"
	if code, out, errs := w.proc.CLI(t, a.Admin, "role", "create", "--tenant", a.ID, "--permission", "audit:read", role); code == 0 {
		t.Fatalf("the previous release created a custom role with the name of a built-in role\n%s%s", out, errs)
	}

	p, _, _ := quietUpgrade(t, w)
	code, out, errs := p.New.WithCanaries(p.Canaries).Run(t, p.Env, "upgrade", "status")
	if code != 0 || !strings.Contains(out, "custom roles with the name of a built-in role: 0\n") {
		t.Errorf("upgrade status: exit %d, want no role reported\n%s%s", code, out, errs)
	}
}

// heldOf0x is the query the upgrade guide gives to know, before the window, whether the upgrade will stop. It is run
// by a superuser: row security hides the rows from every other user.
const heldOf0x = `SELECT (SELECT count(*) FROM pandokos.pseudonymization_policy) AS policies, (SELECT count(*) FROM pandokos.pseudonymization_entry) AS stored_values`

// held is the answer of that query.
func held(t *testing.T, d *dbtest.Database) (policies, values int) {
	t.Helper()
	if err := d.Super(t).QueryRow(testCtx(), heldOf0x).Scan(&policies, &values); err != nil {
		t.Fatal(err)
	}
	return policies, values
}

// TestUpgradeOfAVault is T-2824: the upgrade stops on the pseudonymization data of the previous release, whose backup
// is served again by that release; after the data is removed with its commands, as the section "Pseudonymization data
// of 0.x" of the upgrade guide says, the upgrade passes. This release does not know a token of the previous one, and
// changes nothing in a model call of the account until a policy is written and bound again.
func TestUpgradeOfAVault(t *testing.T) {
	t.Parallel()
	w := newWorldOf(t, []string{"a"})
	a := w.tenants["a"]
	key := readFileTrim(t, a.Admin)
	dir := t.TempDir()
	file := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	// command runs one command of pseudonymization of the tenant against a process and returns its output.
	command := func(p *instance.Process, args ...string) string {
		t.Helper()
		code, out, errs := p.CLI(t, a.Admin, append(append([]string{"pseudonymization"}, args...), "--tenant", a.ID)...)
		if code != 0 {
			t.Fatalf("pseudonymization %s: exit %d\n%s%s", strings.Join(args, " "), code, out, errs)
		}
		return out
	}
	url := func(p *instance.Process, operation string) string {
		return "http://" + p.Admin + "/v1/tenants/" + a.ID + "/pseudonymization/" + operation
	}
	type answer struct {
		Texts    []json.RawMessage
		Restored int
		Unknown  []string
	}
	ask := func(p *instance.Process, operation string, body any) answer {
		t.Helper()
		status, _, out := post(t, http.MethodPost, url(p, operation), key, body, nil)
		var in answer
		if status != http.StatusOK || json.Unmarshal([]byte(out), &in) != nil {
			t.Fatalf("%s: %d %s", operation, status, out)
		}
		return in
	}
	// call is a model call of the bound account, and what the provider received of it.
	const mail = "mario.rossi@example.com"
	text := "Ha chiamato Mario Rossi: scrive da " + mail + ", progetto Aurora."
	call := func(p *instance.Process) (http.Header, string) {
		t.Helper()
		sent := len(w.up.Requests())
		status, head, out := post(t, http.MethodPost, "http://"+p.Inference+"/openai/v1/chat/completions", a.InferenceKey,
			map[string]any{"model": fakeprovider.ModelBasic, "messages": []any{map[string]string{"role": "user", "content": text}}},
			map[string]string{"X-Pandokos-Scope": "call"})
		requests := w.up.Requests()
		if status != http.StatusOK || len(requests) != sent+1 {
			t.Fatalf("a model call: %d %s", status, out)
		}
		return head, string(requests[sent].Body)
	}

	// The previous release: a policy, a bound account, a declared person and a protected text.
	command(w.proc, "policy", "apply", "--file", file("old.yaml",
		"name: standard\ndefault: true\nkinds: [email, iban]\nordinary_words: always\nlabels: it\nterms:\n  - label: PROJECT\n    values: [Aurora]\n"))
	command(w.proc, "account", "bind", "--policy", "standard", a.SA)
	ask(w.proc, "people/register", map[string]any{"scope": "call",
		"people": []any{map[string]any{"id": "person-1", "names": []any{map[string]string{"text": "Mario Rossi"}}}}})
	var protected struct{ Text string }
	if got := ask(w.proc, "protect", map[string]any{"scope": "call", "texts": []any{map[string]string{"text": text}}}); len(got.Texts) != 1 ||
		json.Unmarshal(got.Texts[0], &protected) != nil || strings.Contains(protected.Text, mail) || !strings.Contains(protected.Text, "<EMAIL_1>") {
		t.Fatalf("the previous release did not protect the text: %s", protected.Text)
	}
	if _, body := call(w.proc); strings.Contains(body, mail) {
		t.Fatal("the previous release sent the address of a bound account to the provider")
	}

	// Step 1: the query says that there is data to remove.
	if policies, values := held(t, w.db); policies != 1 || values == 0 {
		t.Fatalf("the query of the guide: %d policies, %d stored values", policies, values)
	}

	// An upgrade all the same stops, and the schema is left past the previous release.
	p := &Procedure{Old: w.inst.Bin, New: instance.Build(t), DB: w.db, Env: w.env, Canaries: w.inst.Canaries}
	p.Check(t)
	p.Prepare(t)
	dump := p.Backup(t)
	p.Stop(t, w.proc)
	code, out, errs := p.New.WithCanaries(p.Canaries).Run(t, p.Env, "migrate")
	if code != 1 || !strings.Contains(errs, "v1.0.0 does not read the pseudonymization data of release 0.x: 1 tenant(s) hold some") ||
		!strings.Contains(errs, "\n  tenant "+a.Name+" ("+a.ID+"): 1 policies, ") {
		t.Fatalf("migrate over a vault: exit %d, want the stop\n%s%s", code, out, errs)
	}
	var version int
	if err := w.db.Super(t).QueryRow(testCtx(), `SELECT max(version) FROM pandokos.schema_migration`).Scan(&version); err != nil || version != 56 {
		t.Errorf("the schema is at %d after the stop, want 56: %v", version, err)
	}

	// The backup taken before migrate, restored: the previous release starts on it and restores its text.
	back := dbtest.New(t)
	Restore(t, dump, back)
	env := append(slices.Clone(w.env), back.Env(t)...)
	env = append(env, "PANDOKOS_VAULT_KEK_LOCAL_KEY_FILE="+w.db.KEKFile(t))
	old := w.inst.Bin.WithCanaries(w.inst.Canaries).Serve(t, env)
	old.Ready(t)

	// Step 2: restore first what is still needed.
	if out := command(old, "restore", "--file", file("restore.json",
		`{"scope":"call","texts":[`+quoted(t, protected.Text)+`]}`)); !strings.Contains(out, mail) {
		t.Errorf("the restored previous release does not restore its text:\n%s", out)
	}
	// Step 3 (no traffic of the account) has no command. Step 4: the binding, the policy, every scope.
	command(old, "account", "clear", a.SA)
	command(old, "policy", "delete", "standard")
	command(old, "erase", "--file", file("erase.json", `{"scope":"call","all":true}`))
	// Step 5: nothing is held, and the window follows.
	if policies, values := held(t, back); policies != 0 || values != 0 {
		t.Fatalf("after the removal the query says %d policies, %d stored values", policies, values)
	}
	p = &Procedure{Old: w.inst.Bin, New: p.New, DB: back, Env: env, Canaries: w.inst.Canaries}
	p.Prepare(t)
	p.Backup(t)
	p.Stop(t, old)
	p.Migrate(t)

	// Step 6, and what holds until it is done.
	recognizer := personal.NewRecognizer(t)
	recognizer.Value("email", mail)
	p.Env = append(slices.Clone(env), recognizer.Env()...)
	proc := p.Start(t)
	p.Complete(t)
	if got := ask(proc, "restore", map[string]any{"scope": "call", "texts": []string{protected.Text}}); got.Restored != 0 ||
		!slices.Contains(got.Unknown, "<EMAIL_1>") || len(got.Texts) != 1 || string(got.Texts[0]) != quoted(t, protected.Text) {
		t.Errorf("a token of the previous release: restored %d, unknown %v", got.Restored, got.Unknown)
	}
	if head, body := call(proc); !strings.Contains(body, mail) || head.Get("X-Pandokos-Protection") == "protected" {
		t.Errorf("a call before any policy is not passed unchanged: protection %q", head.Get("X-Pandokos-Protection"))
	}
	command(proc, "settings", "update", "--file", file("settings.json", `{"language":"it","country":"IT"}`))
	testutil.Eventually(t, time.Minute, "the catalogue of the recognizer", func() bool {
		status, _, _ := post(t, http.MethodGet, url(proc, "kinds"), key, nil, nil)
		return status == http.StatusOK
	})
	command(proc, "policy", "apply", "--file", file("new.yaml",
		"name: standard\ndefault: true\nkinds: [email]\nterms:\n  - label: PROJECT\n    values: [Aurora]\n"))
	command(proc, "account", "bind", "--policy", "standard", a.SA)
	testutil.Eventually(t, time.Minute, "the binding to be in force", func() bool {
		head, _ := call(proc)
		return head.Get("X-Pandokos-Protection") == "protected"
	})
	// The token of the previous release is not issued again. The scope was erased and its numbers go on, each series from
	// the highest the scope issued: 3, of the name words of the declared person, so the address is the fourth.
	if _, body := call(proc); strings.Contains(body, mail) || strings.Contains(body, "Aurora") {
		t.Error("a call under the policy of this release sends a value to the provider")
	} else if said := unescaped(t, body); !strings.Contains(said, "<EMAIL_4>") || strings.Contains(said, "<EMAIL_1>") {
		t.Errorf("the address is not sent as <EMAIL_4>:\n%s", said)
	}
	if code := proc.Stop(t); code != 0 {
		t.Errorf("the server exited %d", code)
	}
}

// quoted is s as a JSON string.
func quoted(t *testing.T, s string) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// unescaped is a JSON document written again with no character of its strings as an escape.
func unescaped(t *testing.T, document string) string {
	t.Helper()
	var v any
	var out strings.Builder
	e := json.NewEncoder(&out)
	e.SetEscapeHTML(false)
	if err := json.Unmarshal([]byte(document), &v); err != nil || e.Encode(v) != nil {
		t.Fatalf("not a JSON document: %v", err)
	}
	return out.String()
}
