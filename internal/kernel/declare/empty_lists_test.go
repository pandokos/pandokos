package declare_test

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/declare"
)

// An empty list of capabilities in a document clears the capabilities of the model; a list that is left out changes nothing.
func TestEmptyCapabilitiesOfAModel(t *testing.T) {
	target := declare.Target{Platform: true}
	const head = "pandokos: v1\nkind: platform\nmodels:\n  - provider: openai\n    name: gpt-4o\n"
	for body, want := range map[string]string{"    capabilities: []\n": `{"capabilities":[]}`, "    status: active\n": ""} {
		f := newFake(t, platformState())
		doc, err := decl.Parse([]byte(head + body))
		if err == nil {
			err = doc.Validate(target)
		}
		if err != nil {
			t.Fatal(err)
		}
		p, err := decl.Diff(ctx(t), f.client(), target, doc)
		if err != nil {
			t.Fatal(err)
		}
		res, err := p.Apply(ctx(t), f.client())
		if err != nil {
			t.Fatal(err)
		}
		var got string
		for _, w := range f.writeCalls() {
			got += w.Body
		}
		if got != want || strings.Contains(strings.Join(res.Lines, "\n"), "update model openai/gpt-4o: capabilities") != (want != "") {
			t.Errorf("%q: the lines %q and the writes %q, want the writes %q", body, res.Lines, got, want)
		}
	}
}

// An issuer and a sign-in provider always have a signature algorithm: a document that writes an empty list is refused, one
// that leaves the list out is not.
func TestEmptyAlgorithmsAreRefused(t *testing.T) {
	const names = "  - name: corp\n    issuer: https://idp.example.test\n    audience: pandokos\n    algorithms: "
	for name, c := range map[string]struct {
		target    declare.Target
		doc, want string
	}{
		"organization": {declare.Target{Organization: orgA}, "kind: organization\ntoken_issuers:\n" + names, "token issuer corp: algorithms must name at least one algorithm"},
		"platform":     {declare.Target{Platform: true}, "kind: platform\nplatform_issuers:\n" + names, "platform issuer corp: algorithms must name at least one algorithm"},
		"sign-in": {declare.Target{Organization: orgA}, "kind: organization\nsignin_provider:\n  issuer: https://idp.example.test\n  client_id: pandokos\n  algorithms: ",
			"the sign-in provider: algorithms must name at least one algorithm"},
	} {
		t.Run(name, func(t *testing.T) {
			for value, refused := range map[string]bool{"[]": true, "[RS256]": false, "": false} {
				doc, err := decl.Parse([]byte("pandokos: v1\n" + c.doc + value + "\n"))
				if err == nil {
					err = doc.Validate(c.target)
				}
				if refused != (err != nil && strings.Contains(err.Error(), c.want)) || !refused && err != nil {
					t.Errorf("algorithms: %s: %v", value, err)
				}
			}
		})
	}
}

// A sign-in provider always asks for the scope openid: a document that writes an empty list of scopes is refused, one that
// leaves the list out is not.
func TestEmptyScopesOfASigninProviderAreRefused(t *testing.T) {
	const head = "pandokos: v1\nkind: organization\nsignin_provider:\n  issuer: https://idp.example.test\n  client_id: pandokos\n  scopes: "
	for value, refused := range map[string]bool{"[]": true, "[openid]": false, "": false} {
		doc, err := decl.Parse([]byte(head + value + "\n"))
		if err == nil {
			err = doc.Validate(declare.Target{Organization: orgA})
		}
		if refused != (err != nil && strings.Contains(err.Error(), "the sign-in provider: scopes must name at least one scope")) || !refused && err != nil {
			t.Errorf("scopes: %s: %v", value, err)
		}
	}
}
