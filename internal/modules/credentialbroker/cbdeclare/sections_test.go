package cbdeclare_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/cbdeclare"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gwdeclare"
)

func declarer() *declare.Declarer {
	return declare.New(slices.Concat(declare.KernelSections(), gwdeclare.Sections(), cbdeclare.Sections()))
}

func validate(t *testing.T, yaml string) error {
	t.Helper()
	doc, err := declarer().Parse([]byte("pandokos: v1\nkind: tenant\n" + yaml))
	if err != nil {
		return err
	}
	var id tenant.ID
	id[0], id[6], id[8] = 1, 0x70, 0x80
	return doc.Validate(declare.Target{Tenant: id.String()})
}

const validConnections = `connections:
  - name: crm
    description: the CRM
    base_url: https://api.example.test/v1
    scheme: {type: api_key_header, header_name: x-api-key}
    access: {all: false, service_accounts: [agent]}
  - name: inner
    base_url: http://inner.example.test
    private: true
    enabled: false
    scheme: {type: basic, username: alice}
  - name: open
    base_url: https://open.example.test
    scheme: {type: bearer}
    access: {all: true}
`

// T-1682: a document with connections validates with the rules of the API, and a member that would hold a secret
// is unknown.
func TestDocumentValidation(t *testing.T) {
	if err := validate(t, validConnections); err != nil {
		t.Fatalf("a valid document: %v", err)
	}
	entry := func(members string) string { return "connections:\n  - " + members + "\n" }
	const base = "{name: crm, base_url: 'https://api.example.test', scheme: {type: bearer}"
	for name, doc := range map[string]string{
		"a secret member":             entry(base + ", secret: x}"),
		"a credential member":         entry(base + ", credential: x}"),
		"a secret in the scheme":      entry("{name: crm, base_url: 'https://api.example.test', scheme: {type: bearer, secret: x}}"),
		"a bad name":                  entry("{name: CRM, base_url: 'https://api.example.test', scheme: {type: bearer}}"),
		"no name":                     entry("{base_url: 'https://api.example.test', scheme: {type: bearer}}"),
		"a query in the address":      entry("{name: crm, base_url: 'https://api.example.test/?a=1', scheme: {type: bearer}}"),
		"http that is not private":    entry("{name: crm, base_url: 'http://api.example.test', scheme: {type: bearer}}"),
		"an unknown scheme":           entry("{name: crm, base_url: 'https://api.example.test', scheme: {type: oauth2}}"),
		"a header that is missing":    entry("{name: crm, base_url: 'https://api.example.test', scheme: {type: api_key_header}}"),
		"a refused header":            entry("{name: crm, base_url: 'https://api.example.test', scheme: {type: api_key_header, header_name: host}}"),
		"a username with a colon":     entry("{name: crm, base_url: 'https://api.example.test', scheme: {type: basic, username: 'a:b'}}"),
		"all with names":              entry(base + ", access: {all: true, service_accounts: [agent]}}"),
		"two connections of one name": "connections:\n  - " + base + "}\n  - " + base + "}\n",
	} {
		if err := validate(t, doc); err == nil {
			t.Errorf("%s is accepted", name)
		} else if strings.Contains(err.Error(), "unknown member connections") || strings.Contains(err.Error(), "field connections not found") {
			t.Errorf("%s: the member connections is unknown: %v", name, err)
		}
	}
}

// T-1682: an entry whose base_url is http states private: true, also when the connection is already private; the
// refusal of one that leaves it out says so.
func TestPlainHTTPStatesThePrivateMark(t *testing.T) {
	err := validate(t, "connections:\n  - {name: inner, base_url: 'http://inner.example.test', scheme: {type: bearer}}\n")
	if err == nil || !strings.Contains(err.Error(), "private: true") {
		t.Errorf("http without the mark: %v, want a message that says private: true", err)
	}
}
