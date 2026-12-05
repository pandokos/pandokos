package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/topology"
)

const cliIdentity = "spiffe://cluster.example.test/ns/payments/sa/checkout"
const cliPrefix = "spiffe://cluster.example.test/ns/payments/"

// TestCertificateCommands is T-1328: "pandokos certificate-scope list|create|get|update|delete" and
// "pandokos certificate-mapping list|create|get|delete" against a running instance. A scope is the platform's, a
// mapping is the tenant's; both print as JSON with -o json; a usage error is exit 2; a refusal of the API is
// exit 1 with the problem's code and nothing the reader should not see.
func TestCertificateCommands(t *testing.T) {
	w := topology.New(t)
	adm := w.Start("admin")
	w.Catalogue()
	tn := w.AddTenant("cli-certs")
	other := w.AddTenant("cli-other")
	plat, tadm := w.Inst.PlatformKey, tn.Admin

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

	scope := asJSON(plat, "certificate-scope", "create", "--tenant", tn.ID, "--kind", "uri", "--pattern", cliPrefix, "--description", "payments")
	id, _ := scope["id"].(string)
	if id == "" || scope["kind"] != "uri" || scope["pattern"] != cliPrefix || scope["tenant_id"] != tn.ID || scope["enabled"] != true {
		t.Fatalf("the created scope is %v", scope)
	}
	if got := asJSON(plat, "certificate-scope", "get", id); got["id"] != id {
		t.Errorf("get returned %v", got)
	}
	list := asJSON(plat, "certificate-scope", "list", "--tenant", tn.ID)
	if items, _ := list["items"].([]any); len(items) != 1 {
		t.Errorf("list: %v", list)
	}
	if got := asJSON(plat, "certificate-scope", "update", id, "--disable", "--description", "off"); got["enabled"] != false || got["description"] != "off" {
		t.Errorf("update --disable: %v", got)
	}
	if got := asJSON(plat, "certificate-scope", "update", id, "--enable"); got["enabled"] != true {
		t.Errorf("update --enable: %v", got)
	}
	// The table output names the scope too.
	if code, out, _ := run(plat, "certificate-scope", "list", "--tenant", tn.ID); code != 0 || !strings.Contains(out, id) {
		t.Errorf("the table of scopes: exit %d\n%s", code, out)
	}

	sa := asJSON(tadm, "service-account", "create", "--tenant", tn.ID, "--role", "inference", "cert-caller")
	saID, _ := sa["id"].(string)
	m := asJSON(tadm, "certificate-mapping", "create", "--tenant", tn.ID, "--scope", id, "--identity", cliIdentity, "--service-account", saID, "--description", "checkout")
	mid, _ := m["id"].(string)
	if mid == "" || m["identity"] != cliIdentity || m["scope_id"] != id || m["service_account_id"] != saID {
		t.Fatalf("the created mapping is %v", m)
	}
	if got := asJSON(tadm, "certificate-mapping", "get", "--tenant", tn.ID, mid); got["id"] != mid {
		t.Errorf("get mapping: %v", got)
	}
	for name, args := range map[string][]string{
		"by scope":           {"--scope", id},
		"by service account": {"--service-account", saID},
		"by identity":        {"--identity", cliIdentity},
	} {
		l := asJSON(tadm, append([]string{"certificate-mapping", "list", "--tenant", tn.ID}, args...)...)
		if items, _ := l["items"].([]any); len(items) != 1 {
			t.Errorf("list %s: %v", name, l)
		}
	}

	t.Run("refusals", func(t *testing.T) {
		// A scope that has a mapping is not deleted (409).
		if code, _, errs := run(plat, "certificate-scope", "delete", id); code != 1 || !strings.Contains(errs, "conflict") {
			t.Errorf("deleting a scope with a mapping: exit %d, %q", code, errs)
		}
		// An overlapping scope of another tenant is refused (409).
		if code, _, errs := run(plat, "certificate-scope", "create", "--tenant", other.ID, "--kind", "uri", "--pattern", cliPrefix+"sa/"); code != 1 || !strings.Contains(errs, "conflict") {
			t.Errorf("an overlapping scope: exit %d, %q", code, errs)
		}
		// An identity outside the scope is a bad request.
		if code, _, errs := run(tadm, "certificate-mapping", "create", "--tenant", tn.ID, "--scope", id, "--identity", "spiffe://elsewhere.example.test/x", "--service-account", saID); code != 1 || !strings.Contains(errs, "invalid_request") {
			t.Errorf("an identity outside the scope: exit %d, %q", code, errs)
		}
		// A tenant administrator cannot manage scopes, and another tenant's administrator cannot see the mapping.
		if code, _, _ := run(tadm, "certificate-scope", "create", "--tenant", tn.ID, "--kind", "dns", "--pattern", "*.example.test"); code != 1 {
			t.Errorf("a tenant administrator created a scope: exit %d", code)
		}
		if code, _, _ := run(other.Admin, "certificate-mapping", "get", "--tenant", tn.ID, mid); code != 1 {
			t.Errorf("another tenant's administrator read the mapping: exit %d", code)
		}
	})
	t.Run("usage errors are exit 2", func(t *testing.T) {
		for name, args := range map[string][]string{
			"a scope group needs a sub-command":   {"certificate-scope"},
			"a mapping group needs a sub-command": {"certificate-mapping"},
			"an unknown scope sub-command":        {"certificate-scope", "frobnicate"},
			"no kind":                             {"certificate-scope", "create", "--tenant", tn.ID, "--pattern", cliPrefix},
			"no pattern":                          {"certificate-scope", "create", "--tenant", tn.ID, "--kind", "uri"},
			"an unknown kind":                     {"certificate-scope", "create", "--tenant", tn.ID, "--kind", "ip", "--pattern", "10.0.0.1"},
			"get without an ID":                   {"certificate-scope", "get"},
			"both --enable and --disable":         {"certificate-scope", "update", id, "--enable", "--disable"},
			"a mapping without a scope":           {"certificate-mapping", "create", "--tenant", tn.ID, "--identity", cliIdentity, "--service-account", saID},
			"a mapping without an identity":       {"certificate-mapping", "create", "--tenant", tn.ID, "--scope", id, "--service-account", saID},
			"a mapping without a service account": {"certificate-mapping", "create", "--tenant", tn.ID, "--scope", id, "--identity", cliIdentity},
			"an unknown flag":                     {"certificate-mapping", "list", "--nonsense"},
		} {
			if code, out, errs := run(plat, args...); code != 2 || out != "" || errs == "" {
				t.Errorf("%s: exit %d, stdout %q, stderr %q", name, code, out, errs)
			}
		}
	})
	t.Run("delete", func(t *testing.T) {
		if code, out, errs := run(tadm, "certificate-mapping", "delete", "--tenant", tn.ID, mid); code != 0 {
			t.Fatalf("delete mapping: exit %d\n%s\n%s", code, out, errs)
		}
		if code, _, _ := run(tadm, "certificate-mapping", "get", "--tenant", tn.ID, mid); code != 1 {
			t.Errorf("the deleted mapping is still there: exit %d", code)
		}
		if code, out, errs := run(plat, "certificate-scope", "delete", id); code != 0 {
			t.Fatalf("delete scope: exit %d\n%s\n%s", code, out, errs)
		}
		if code, _, _ := run(plat, "certificate-scope", "get", id); code != 1 {
			t.Errorf("the deleted scope is still there: exit %d", code)
		}
	})
	t.Run("the help lists the commands", func(t *testing.T) {
		code, out, _ := runCmd(t, nil, "help")
		if code != 0 {
			t.Fatalf("exit %d", code)
		}
		for _, want := range []string{"certificate-scope list|create|get|update|delete", "certificate-mapping list|create|get|delete"} {
			if !strings.Contains(out, want) {
				t.Errorf("the usage text lacks %q", want)
			}
		}
	})
}
