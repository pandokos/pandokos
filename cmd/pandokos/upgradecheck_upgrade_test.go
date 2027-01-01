//go:build upgrade

package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/topology"
)

// T-2812 on a database that the binary of v0.7 made and filled: the command opens the content of its policies,
// changes nothing and prints none of the terms, values, names of scopes and identifiers of people; with another
// key the policies that have content are unread.
func TestUpgradeCheckOnV07(t *testing.T) {
	t.Parallel()
	old := instance.Previous(t)
	w := topology.NewMigratedBy(t, old)
	admin := w.Start("admin")
	tn := w.AddTenant("check")
	canaries := &instance.Canaries{}
	term, value, scope, person := planted(canaries), planted(canaries), planted(canaries), planted(canaries)

	file := filepath.Join(t.TempDir(), "policy.yaml")
	policy := "name: standard\ndefault: true\nkinds: [email]\nordinary_words: always\n" +
		"patterns:\n  - label: CODE\n    expression: 'AB-[0-9]{1,8}'\nterms:\n  - label: DATE\n    values: [" + term + "]\n"
	if err := os.WriteFile(file, []byte(policy), 0o600); err != nil {
		t.Fatal(err)
	}
	w.CLI(tn.Admin, "pseudonymization", "policy", "apply", "--tenant", tn.ID, "--file", file)
	key, err := os.ReadFile(tn.Admin)
	if err != nil {
		t.Fatal(err)
	}
	post := func(operation string, body any) {
		t.Helper()
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(http.MethodPost, admin.Scheme+"://"+admin.Admin+"/v1/tenants/"+tn.ID+"/pseudonymization/"+operation, bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(key)))
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%s on v0.7: %d", operation, res.StatusCode)
		}
	}
	post("people/register", map[string]any{"scope": scope, "people": []any{map[string]any{"id": person, "names": []any{map[string]string{"text": value}}}}})
	post("protect", map[string]any{"scope": scope, "texts": []any{map[string]string{"text": value + " " + term + " AB-12"}}})
	if code := w.Stop(admin); code != 0 {
		t.Fatalf("the previous release exited %d", code)
	}

	id, err := tenant.ParseID(tn.ID)
	if err != nil {
		t.Fatal(err)
	}
	before := w.DB.TableDigests(t, id)
	code, out, errs := runCheck(t, w.Inst.Env, checkSources())
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		if f := strings.Fields(l); len(f) > 1 && (f[0] == "refused" || f[0] == "less") {
			word := ""
			for _, p := range f {
				if v, ok := strings.CutPrefix(p, "word="); ok {
					word = " " + v
				}
			}
			lines = append(lines, f[1]+word)
		}
	}
	slices.Sort(lines)
	want := []string{"label_held CODE", "label_held DATE", "label_reserved CODE", "label_reserved DATE", "recognizer_not_configured"}
	if code != 3 || !slices.Equal(lines, want) {
		t.Errorf("exit %d, items %v, want %v\n%s%s", code, lines, want, out, errs)
	}
	canaries.Scan(t, "upgrade check on v0.7", []byte(out), []byte(errs))

	// The same database, and no key of it: what the policy writes cannot be read.
	env := append(slices.Clone(w.Inst.Env), "PANDOKOS_VAULT_KEK_LOCAL_KEY_FILE="+testutil.WriteKEK(t))
	code, out, errs = runCheck(t, env, checkSources())
	if code != 3 || !strings.Contains(out, "refused unread ") || strings.Contains(out, "label_reserved") {
		t.Errorf("with another key: exit %d\n%s%s", code, out, errs)
	}
	canaries.Scan(t, "upgrade check with another key", []byte(out), []byte(errs))
	after := w.DB.TableDigests(t, id)
	for name, dg := range before {
		if after[name] != dg {
			t.Errorf("the command changed %s", name)
		}
	}
}
