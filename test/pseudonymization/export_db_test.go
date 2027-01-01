package pseudonymization_test

// The policies and the bindings in a tenant export, and nothing of the vault: T-2077.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
	"github.com/pandokos/pandokos/test/testutil"
)

func TestTenantExportOfPolicies(t *testing.T) {
	t.Parallel()
	w := newWorld(t)

	// The values: in the content of the policies, in the vault under two scopes, and as the name of each scope.
	name, address, phone := invented("Zn"), invented("Za"), "39"+digits(10)
	mail, ticket, person := strings.ToLower(invented("Zm"))+"@example.com", invented("Lv"), "p-"+invented("q")
	term, allowed, code := invented("Zt"), invented("Zw"), invented("Zc")
	expression := code + "-[0-9]{6}"
	matched := code + "-" + digits(6)
	scopes := []string{"s-" + invented("q"), "s-" + invented("q")}
	w.rec.people(name)
	w.rec.addresses(address)
	w.rec.emails(mail)

	w.putPolicy(t, "strict", obj{"default": true, "description": "the default", "kinds": []string{"email", "phone", "person", "address"},
		"patterns": []obj{{"label": "CASE", "expression": expression}}, "terms": terms("PROJECT", term), "allow": []string{allowed}})
	policies := []string{"second", "strict"}
	w.putPolicy(t, "second", obj{"kinds": []string{"email"}})

	var tokens []string
	// A token is written between brackets; the token of a person holds the token of the form of its name after a colon.
	token := regexp.MustCompile(`[A-Z][A-Z0-9_]*_[0-9]+`)
	text := strings.Join([]string{name, "of", address, "writes from", mail, "about", term, matched, "and", allowed}, " ")
	for _, scope := range scopes {
		w.register(t, scope, obj{"id": person, "names": []obj{{"text": name}}, "phones": []string{phone},
			"others": []obj{{"label": "TICKET", "value": ticket}}})
		for _, bracketed := range regexp.MustCompile(`<[^<>]+>`).FindAllString(w.protected(t, scope, text+" "+phone), -1) {
			tokens = append(tokens, token.FindAllString(bracketed, -1)...)
		}
	}
	// The vault is full: every kind of value of the text became a token.
	if len(tokens) < 2*6 {
		t.Fatalf("%d tokens for the two scopes", len(tokens))
	}
	entries := w.count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_entry WHERE tenant_id = $1::uuid`, w.tid)
	if entries < 2*6 {
		t.Fatalf("%d entries in the vault", entries)
	}

	// More bindings than a page holds, one of them an exemption.
	const bindings = 55
	accounts := map[string]bool{}
	for i := range bindings {
		account := w.newAccount(t, fmt.Sprintf("bound-%02d", i))
		body := obj{"policy": "second"}
		if i == 0 {
			body = obj{"exempt": true}
		}
		w.bind(t, account, body)
		accounts[account] = true
	}

	kinds := slices.Clone(tenantexport.Kinds)
	for _, m := range composition.Declared() {
		kinds = append(kinds, m.ExportKinds()...)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	export := func(key, dir string) (tenantexport.Manifest, error) {
		return tenantexport.Write(ctx, w.api.Client(key), w.tid, dir, tenantexport.Options{PandokosVersion: "test", Kinds: kinds})
	}

	// An auditor, who writes nothing and erases nothing, makes the export. The role does not hold every read that an
	// export needs (the prices and the usage among them), so the account holds those in a role of its own, which holds
	// no permission of pseudonymization: the two files are read with what auditor holds.
	var auditor []string
	for _, r := range authz.Roles() {
		if r.Name == authz.RoleAuditor {
			auditor = r.Permissions
		}
	}
	if !slices.Contains(auditor, permRead) {
		t.Fatalf("auditor does not hold %s", permRead)
	}
	reads := func(skip ...string) (out []string) {
		for _, p := range authz.Catalogue() {
			if p.Scope == authz.ScopeTenant && (strings.HasSuffix(p.Name, ":read") || p.Name == authz.IdentityRead) && !slices.Contains(skip, p.Name) {
				out = append(out, p.Name)
			}
		}
		return out
	}
	rest := w.api.CustomRole(t, w.tid, reads(append(slices.Clone(auditor), permRead)...)...)
	dir := filepath.Join(t.TempDir(), "export")
	manifest, err := export(w.keyOf(t, w.newAccount(t, "exporter", authz.RoleAuditor, rest)), dir)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int64{}
	for _, f := range manifest.Files {
		counts[f.Name] = f.Records
	}
	lines := func(file string) (out []map[string]any) {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
			var m map[string]any
			if err := json.Unmarshal([]byte(l), &m); err != nil {
				t.Fatalf("%s: a line is not an object: %v", file, err)
			}
			out = append(out, m)
		}
		if int64(len(out)) != counts[file] {
			t.Errorf("%s: %d lines, the manifest counts %d", file, len(out), counts[file])
		}
		return out
	}
	var names []string
	for _, p := range lines("pseudonymization_policies.ndjson") {
		n, _ := p["name"].(string)
		names = append(names, n)
		if n == "strict" && (p["pattern_count"] != 1.0 || p["term_count"] != 1.0 || p["allow_count"] != 1.0 || p["default"] != true) {
			t.Errorf("the default policy: %v", p)
		}
	}
	if !slices.Equal(names, policies) {
		t.Errorf("the policies are %v, want %v", names, policies)
	}
	bound := map[string]bool{}
	exemptions := 0
	for _, b := range lines("pseudonymization_bindings.ndjson") {
		account, _ := b["service_account"].(string)
		bound[account] = true
		if b["exempt"] == true {
			exemptions++
		}
	}
	if len(bound) != bindings || exemptions != 1 {
		t.Errorf("%d bindings and %d exemptions, want %d and 1", len(bound), exemptions, bindings)
	}
	for account := range accounts {
		if !bound[account] {
			t.Errorf("the binding of %s is not in the export", account)
		}
	}

	// No file holds a value, a term, an expression or the name of a scope, and no file but the audit log holds a
	// token. The audit log names the people that a declaration touched by their tokens, and nothing else of them.
	planted := map[string]string{"a name": name, "an address": address, "a phone": phone, "a mail address": mail, "a declared value": ticket,
		"the identifier of a person": person, "a term": term, "an allowed value": allowed, "a pattern": code, "a matched value": matched,
		"the name of the first scope": scopes[0], "the name of the second scope": scopes[1]}
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Every kind that needs no option, and the manifest.
	always := 0
	for _, k := range kinds {
		if k.Option == "" {
			always++
		}
	}
	if len(files) != always+1 {
		t.Errorf("%d files for %d kinds", len(files), always)
	}
	for _, e := range files {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		content := strings.ToLower(string(b))
		for what, v := range planted {
			for _, form := range testutil.SecretForms(v) {
				if strings.Contains(content, strings.ToLower(form)) {
					t.Errorf("%s holds %s", e.Name(), what)
					break
				}
			}
		}
		for _, line := range strings.Split(string(b), "\n") {
			declaration := e.Name() == "audit_events.ndjson" && strings.Contains(line, `"action":"pseudonymization.register"`)
			for _, tk := range tokens {
				if strings.Contains(line, tk) && (!declaration || !strings.HasPrefix(tk, "PERSON_")) {
					t.Errorf("%s holds the token %s", e.Name(), tk)
				}
			}
		}
	}

	// A caller that reads everything of the tenant but the policies gets no export, and is told what it lacks.
	_, other := w.caller(t, reads(permRead)...)
	refusedDir := filepath.Join(t.TempDir(), "refused")
	if _, err := export(other.Key, refusedDir); err == nil || !strings.Contains(err.Error(), permRead) {
		t.Errorf("without %s: %v", permRead, err)
	}
	if _, err := os.Lstat(refusedDir); err == nil {
		t.Error("the refused export left its directory")
	}
}

// keyOf makes a key for a service account of the tenant.
func (w *world) keyOf(t testing.TB, account string) string {
	t.Helper()
	r := w.api.Do(t, "POST", "/v1/tenants/"+w.tid+"/virtual-keys", w.owner, obj{"service_account_id": account}, nil)
	var key struct {
		Secret string `json:"secret"`
	}
	if r.Status != http.StatusCreated {
		t.Fatalf("a key: %d %q", r.Status, r.Problem())
	}
	r.JSON(t, &key)
	return key.Secret
}
