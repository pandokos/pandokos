package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/testutil"
)

const psAccount = "0190b3a0-0000-7000-8000-000000002009"

// policyServer answers the operations of the policies, and the list of accounts with the one account "intake".
func policyServer(t *testing.T) (*psServer, []string) {
	t.Helper()
	s := &psServer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.calls = append(s.calls, psCall{r.Method, r.URL.Path, string(b)})
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/service-accounts"):
			_, _ = io.WriteString(w, `{"items":[{"id":"`+psAccount+`","name":"intake"}]}`)
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			_, _ = io.WriteString(w, `{}`)
		}
	}))
	t.Cleanup(srv.Close)
	return s, []string{"PANDOKOS_CLI_SERVER=" + srv.URL, "PANDOKOS_CLI_KEY_FILE=" + testutil.WriteSecret(t, "key", testutil.NewKey(t))}
}

func sameJSON(a, b string) bool {
	var x, y any
	return json.Unmarshal([]byte(a), &x) == nil && json.Unmarshal([]byte(b), &y) == nil && reflect.DeepEqual(x, y)
}

// TestPolicyCommands is T-2009: one command for each operation of the policies and the bindings; the policy comes from
// a file or from standard input, in YAML or JSON; no flag takes an expression, a term or an allow value.
func TestPolicyCommands(t *testing.T) {
	s, environ := policyServer(t)
	for _, words := range []string{"policy list", "policy get", "policy content", "policy apply", "policy delete",
		"account list", "account get", "account bind", "account exempt", "account clear"} {
		args := append(append([]string{"pseudonymization"}, strings.Fields(words)...), "--help")
		code, out, errs := runWith(t, environ, args...)
		if code != 0 {
			t.Errorf("pseudonymization %s --help: exit %d %s", words, code, errs)
		}
		for _, flag := range []string{"expression", "term", "allow", "value", "pattern"} {
			if strings.Contains(out+errs, "-"+flag) {
				t.Errorf("pseudonymization %s takes the flag %s", words, flag)
			}
		}
	}

	base := "/v1/tenants/" + psTenant + "/pseudonymization"
	for _, c := range []struct {
		args         []string
		method, path string
		body         string
	}{
		{[]string{"policy", "list"}, http.MethodGet, "/policies", ""},
		{[]string{"policy", "get", "standard"}, http.MethodGet, "/policies/standard", ""},
		{[]string{"policy", "content", "standard"}, http.MethodGet, "/policies/standard/content", ""},
		{[]string{"policy", "delete", "standard"}, http.MethodDelete, "/policies/standard", ""},
		{[]string{"account", "list"}, http.MethodGet, "/bindings", ""},
		{[]string{"account", "get", psAccount}, http.MethodGet, "/accounts/" + psAccount, ""},
		{[]string{"account", "get", "intake"}, http.MethodGet, "/accounts/" + psAccount, ""},
		{[]string{"account", "bind", "intake", "--policy", "standard"}, http.MethodPut, "/accounts/" + psAccount, `{"policy":"standard"}`},
		{[]string{"account", "exempt", psAccount}, http.MethodPut, "/accounts/" + psAccount, `{"exempt":true}`},
		{[]string{"account", "clear", "intake"}, http.MethodDelete, "/accounts/" + psAccount, ""},
	} {
		args := append(append([]string{"pseudonymization"}, c.args...), "--tenant", psTenant)
		code, _, errs := runWith(t, environ, args...)
		call, _ := s.last()
		if code != 0 || call.Method != c.method || call.Path != base+c.path || c.body != "" && !sameJSON(call.Body, c.body) {
			t.Errorf("%v: exit %d, %s %s %s %s", c.args, code, call.Method, call.Path, call.Body, errs)
		}
	}
	if code, _, _ := runWith(t, environ, "pseudonymization", "account", "bind", "intake", "--tenant", psTenant); code != 2 {
		t.Errorf("bind without --policy: exit %d", code)
	}

	const yamlDoc = "name: standard\ndefault: true\nkinds: []\nlabels: it\npatterns:\n  - {label: PRACTICE, expression: 'PR-[0-9]{6}'}\n" +
		"terms:\n  - {label: PROJECT, values: [Aurora, 2026-01-02, \"0042\"]}\nallow: [Studio]\n"
	const want = `{"default":true,"kinds":[],"labels":"it","patterns":[{"label":"PRACTICE","expression":"PR-[0-9]{6}"}],` +
		`"terms":[{"label":"PROJECT","values":["Aurora","2026-01-02","0042"]}],"allow":["Studio"],"scope_required":true}`
	const jsonDoc = `{"name":"standard","default":true,"kinds":[],"labels":"it","patterns":[{"label":"PRACTICE","expression":"PR-[0-9]{6}"}],` +
		`"terms":[{"label":"PROJECT","values":["Aurora","2026-01-02","0042"]}],"allow":["Studio"]}`
	for name, doc := range map[string]string{"yaml": yamlDoc, "json": jsonDoc} {
		file := filepath.Join(t.TempDir(), "policy")
		if err := os.WriteFile(file, []byte(doc), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, from := range []string{file, "-"} {
			if from == "-" {
				rd, wr, err := os.Pipe()
				if err != nil {
					t.Fatal(err)
				}
				_, _ = wr.WriteString(doc)
				wr.Close()
				saved := os.Stdin
				os.Stdin = rd
				t.Cleanup(func() { os.Stdin = saved; _ = rd.Close() })
			}
			_, before := s.last()
			code, _, errs := runWith(t, environ, "pseudonymization", "policy", "apply", "--tenant", psTenant, "--file", from)
			call, n := s.last()
			if code != 0 || n != before+1 || call.Method != http.MethodPut || call.Path != base+"/policies/standard" || !sameJSON(call.Body, want) {
				t.Errorf("apply %s from %s: exit %d %s %s %s %s", name, filepath.Base(from), code, call.Method, call.Path, call.Body, errs)
			}
		}
	}

	// The requirement of a scope is turned off only where the file says so; analyse goes as it is written.
	file := filepath.Join(t.TempDir(), "loose")
	if err := os.WriteFile(file, []byte("name: standard\nanalyse: marked\nscope_required: false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, errs := runWith(t, environ, "pseudonymization", "policy", "apply", "--tenant", psTenant, "--file", file)
	if call, _ := s.last(); code != 0 || !sameJSON(call.Body, `{"analyse":"marked","scope_required":false}`) {
		t.Errorf("apply with no scope: exit %d %s %s", code, call.Body, errs)
	}

	const secret = "Zzsecretvalue"
	for name, doc := range map[string]string{
		"service_accounts":  "name: a\nservice_accounts: [x]\n",
		"an unknown member": "name: a\n" + secret + ": 1\n",
		"a wrong type":      "name: a\nallow: " + secret + "\n",
		"not a document":    secret + ": [",
		"two documents":     "name: a\n---\nname: " + secret + "\n",
		"no name":           "allow: [" + secret + "]\n",
	} {
		file := filepath.Join(t.TempDir(), "policy")
		if err := os.WriteFile(file, []byte(doc), 0o600); err != nil {
			t.Fatal(err)
		}
		_, before := s.last()
		code, out, errs := runWith(t, environ, "pseudonymization", "policy", "apply", "--tenant", psTenant, "--file", file)
		if _, n := s.last(); code != 2 || n != before || strings.Contains(out+errs, secret) {
			t.Errorf("%s: exit %d, %d requests, or the value is printed", name, code, n-before)
		}
	}
}
