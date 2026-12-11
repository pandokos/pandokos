package declare_test

import (
	"context"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gwdeclare"
)

// TestRefusalsAreThoseOfV04 pins, as literals taken from a run of v0.4 (fdeebeb), what Parse and Validate say for
// documents that go through the sections: the text of a refusal, the one reported first, and what v0.4 accepted.
func TestRefusalsAreThoseOfV04(t *testing.T) {
	t.Parallel()
	const (
		tenantHead   = "pandokos: v1\nkind: tenant\n"
		platformHead = "pandokos: v1\nkind: platform\n"
		inv          = "invalid document: "
	)
	cases := []struct {
		name, doc string
		want      string // "" for accepted; else the error, after "invalid document: "
	}{
		{"a root that is a sequence", "- a\n- b\n", "unmarshal errors:\n  line 1: cannot unmarshal !!seq into declare.Document"},
		{"a root that is a scalar", "foo\n", "unmarshal errors:\n  line 1: cannot unmarshal !!str a value into declare.Document"},
		{"an unknown member and a type error", tenantHead + "bogus: 1\nroles: a\n",
			"unmarshal errors:\n  line 3: field bogus not found in type declare.Document\n  line 4: cannot unmarshal !!str a value into []declare.Role"},
		{"a type error and an unknown member", tenantHead + "roles: a\nbogus: 1\n",
			"unmarshal errors:\n  line 3: cannot unmarshal !!str a value into []declare.Role\n  line 4: field bogus not found in type declare.Document"},
		{"a nested unknown field of a gateway member", platformHead + "providers:\n  - name: a\n    bogus: 1\n",
			"unmarshal errors:\n  line 5: field bogus not found in type declare.Provider"},
		{"a type error of a gateway member", platformHead + "providers: a\n",
			"unmarshal errors:\n  line 3: cannot unmarshal !!str a value into []declare.Provider"},
		{"settings and restriction", tenantHead + "settings:\n  bogus: 1\nmodel_restriction: 5\n",
			"unmarshal errors:\n  line 4: field bogus not found in type declare.Settings\n  line 5: cannot unmarshal !!int a value into declare.Restriction"},
		{"a nested unknown field of a member of the other kind", tenantHead + "providers:\n  - name: a\n    bogus: 1\n",
			"unmarshal errors:\n  line 5: field bogus not found in type declare.Provider"},
		{"an empty list of the other kind", tenantHead + "providers: []\n", ""},
		{"empty lists of the other kind", tenantHead + "platform_limits: []\nmodels: []\ntenants: []\nplatform_issuers: []\nmodel_grants: []\nprice_overrides: []\n", ""},
		{"empty members of the other kind in a platform document", platformHead + "subject_mappings: []\ntoken_issuers: []\nevent_destinations: []\nprice_lists: []\nservice_accounts: []\nmodel_restriction:\nsettings:\n", ""},
		{"a member of the other kind", tenantHead + "providers: [{name: a}]\n", "the section providers belongs to a document of kind platform"},
		{"a tenant member in a platform document", platformHead + "roles: [{name: a}]\n", "the section roles belongs to a document of kind tenant"},
		{"empty settings in a platform document", platformHead + "limits: []\nroles: []\nsettings: {}\n", "the section settings belongs to a document of kind tenant"},
		{"an empty restriction in a platform document", platformHead + "model_restriction: {}\n", "the section model_restriction belongs to a document of kind tenant"},
		// The first error is that of the first member in the order of v0.4's validation: roles, service accounts,
		// limits, token issuers, subject mappings, event destinations, price lists.
		{"price lists after token issuers", tenantHead + "price_lists:\n  - versions: []\ntoken_issuers:\n  - name: a\n", "a token issuer needs name, issuer and audience"},
		{"price lists after a bad instant too", tenantHead + "price_lists:\n  - currency: USD\n    versions: [{provider: a, model: b, valid_from: x}]\ntoken_issuers:\n  - name: a\n", "a token issuer needs name, issuer and audience"},
		{"price lists after event destinations", tenantHead + "event_destinations: [{name: \"\"}]\nprice_lists: [{currency: \"\"}]\n", "an event destination needs a name and a url"},
		{"price lists after subject mappings", tenantHead + "subject_mappings: [{subject: \"\"}]\nprice_lists: [{currency: \"\"}]\n", "the scope of the issuer of a subject mapping is tenant or platform"},
		// v0.4 checked the platform ceilings for a mapping subject first, before the refusal of a member of the
		// other kind and before every member, in a document of either kind.
		{"a ceiling with a mapping subject in a tenant document", tenantHead + "platform_limits: [{subject: {mapping: {scope: tenant, issuer: a, subject: b}}, metric: m}]\n",
			"a platform ceiling has no subject: a mapping subject belongs to a limit of a tenant"},
		{"a ceiling with a mapping subject before the other members", platformHead + "providers: [{name: \"\"}]\nplatform_limits: [{subject: {mapping: {scope: tenant, issuer: a, subject: b}}, metric: m}]\n",
			"a platform ceiling has no subject: a mapping subject belongs to a limit of a tenant"},
		{"roles before limits", tenantHead + "limits: [{metric: \"\"}]\nroles: [{name: \"\"}]\n", "a role has no name"},
		{"service accounts before limits", tenantHead + "limits: [{metric: \"\"}]\nservice_accounts: [{name: \"\"}]\n", "a service account has no name"},
		{"limits before token issuers", tenantHead + "limits: [{metric: \"\"}]\ntoken_issuers: [{name: \"\"}]\n", "a limit has no metric"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc, err := decl.Parse([]byte(tc.doc))
			if err == nil {
				err = doc.Validate(declare.Target{Platform: doc.Kind == declare.KindPlatform})
			}
			switch {
			case tc.want == "" && err != nil:
				t.Fatalf("v0.4 accepts this document, now: %v", err)
			case tc.want != "" && (err == nil || err.Error() != inv+tc.want):
				t.Fatalf("got %v\nwant %q", err, inv+tc.want)
			}
			if err != nil && strings.Contains(err.Error(), "struct {") {
				t.Fatalf("the refusal prints the anonymous struct: %v", err)
			}
		})
	}
}

// TestExportFailsClosed: a declarer without the kernel's sections would export a document that looks complete
// and is not; Export refuses before it reads anything (a nil client proves it).
func TestExportFailsClosed(t *testing.T) {
	t.Parallel()
	for name, d := range map[string]*declare.Declarer{
		"no sections":         declare.New(nil),
		"the gateway's alone": declare.New(gwdeclare.Sections()),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, target := range []declare.Target{{Platform: true}, {Tenant: tidAcme}} {
				if _, err := d.Export(context.Background(), nil, target); err == nil {
					t.Errorf("Export of %+v gave a document", target)
				}
			}
		})
	}
}
