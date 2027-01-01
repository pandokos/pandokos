package psdeclare_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psdeclare"
)

func declarer() *declare.Declarer {
	return declare.New(slices.Concat(declare.KernelSections(), psdeclare.Sections()))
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

// T-2008, the section: one member of a tenant document, at order and step 120, after the service accounts.
func TestSection(t *testing.T) {
	t.Parallel()
	s := psdeclare.Sections()
	if len(s) != 1 || s[0].Key != "pseudonymization" || s[0].Kind != declare.KindTenant || s[0].Order != 120 ||
		len(s[0].Steps) != 1 || s[0].Steps[0].Order != 120 {
		t.Fatalf("sections %d", len(s))
	}
}

// T-2008, the shape and its errors. No error holds a term, an allow value or an expression.
func TestDocumentValidation(t *testing.T) {
	t.Parallel()
	const valid = `pseudonymization:
  policies:
    - name: standard
      default: true
      kinds: [email, phone, person, address]
      patterns:
        - {label: PRACTICE, expression: 'PR-[0-9]{6}'}
      terms:
        - {label: PROJECT, values: [Aurora, Boreale]}
      allow: ["Studio Esempio"]
      service_accounts: [intake-agent]
    - name: strict
      kinds: []
  exempt_service_accounts: [public-pages]
`
	for name, doc := range map[string]string{"a valid document": valid, "an empty member": "pseudonymization: {}\n",
		"no member": "service_accounts: []\n"} {
		if err := validate(t, doc); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	const secret = "Zzsecretvalue"
	one := func(members string) string { return "pseudonymization:\n  policies:\n    - " + members + "\n" }
	for name, c := range map[string]struct{ doc, want string }{
		"an unknown member":           {one("{name: a, extra: 1}"), "extra"},
		"a name twice":                {"pseudonymization:\n  policies: [{name: a, kinds: []}, {name: a, kinds: []}]\n", "twice"},
		"two defaults":                {"pseudonymization:\n  policies: [{name: a, kinds: [], default: true}, {name: b, kinds: [], default: true}]\n", "default"},
		"no name":                     {one("{default: true}"), "name"},
		"a bad name":                  {one("{name: 'Bad Name'}"), "policies[0]"},
		"no kinds":                    {one("{name: a}"), "kinds is required"},
		"a kind that is not one":      {one("{name: a, kinds: [name]}"), "kinds is not one of"},
		"an unknown kind":             {one("{name: a, kinds: [passport]}"), "kinds"},
		"a bad expression":            {one("{name: a, kinds: [], patterns: [{label: CASE, expression: '" + secret + "('}]}"), "patterns[0].expression"},
		"a short term":                {one("{name: a, kinds: [], terms: [{label: CASE, values: [z]}], allow: [" + secret + "]}"), "terms[0].values[0]"},
		"a term that is not a list":   {one("{name: a, terms: [{label: CASE, values: " + secret + "}]}"), "unmarshal"},
		"an account in two policies":  {"pseudonymization:\n  policies: [{name: a, kinds: [], service_accounts: [x]}, {name: b, kinds: [], service_accounts: [x]}]\n", "x"},
		"an account bound and exempt": {"pseudonymization:\n  policies: [{name: a, kinds: [], service_accounts: [x]}]\n  exempt_service_accounts: [x]\n", "x"},
		"an account exempt twice":     {"pseudonymization:\n  exempt_service_accounts: [x, x]\n", "x"},
		"an empty account":            {"pseudonymization:\n  exempt_service_accounts: ['']\n", "service_accounts"},
	} {
		err := validate(t, c.doc)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
			continue
		}
		if strings.Contains(err.Error(), secret) {
			t.Errorf("%s: the error holds a value of the document", name)
		}
	}
}
