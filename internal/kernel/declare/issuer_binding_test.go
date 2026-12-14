package declare_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/test/testcert"
)

// bundleOf returns the PEM of n new certificate authorities, one per element.
func bundleOf(t *testing.T, n int) []string {
	t.Helper()
	out := make([]string, n)
	for i := range out {
		ca, err := testcert.NewCA(48 * time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = string(ca.CertPEM())
	}
	return out
}

// withMembers sets the two members of the registration whose ID is id in the listing at path (the state the
// fake serves).
func withMembers(t *testing.T, st map[string]any, path, id string, require bool, authorities string) {
	t.Helper()
	list, ok := st[path].([]any)
	if !ok {
		t.Fatalf("no listing at %s", path)
	}
	for i, it := range list {
		raw, err := json.Marshal(it)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		if m["id"] != id {
			continue
		}
		m["require_certificate_binding"], m["client_certificate_authorities"] = require, authorities
		list[i] = m
		return
	}
	t.Fatalf("no registration %s at %s", id, path)
}

func indent(pem string) string {
	return "      " + strings.ReplaceAll(strings.TrimRight(pem, "\n"), "\n", "\n      ") + "\n"
}

// organizationDoc is a document of an organization with one token issuer: since sprint 13.2 the token issuer is an
// organization's, and a tenant document refuses it.
func organizationDoc(t *testing.T, body string) *tdoc {
	t.Helper()
	d, err := parseT([]byte("pandokos: v1\nkind: organization\ntoken_issuers:\n  - name: corp-idp\n    issuer: https://idp.example.test\n    audience: pandokos-acme\n" + body))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return d
}

func platformDoc(t *testing.T, body string) *tdoc {
	t.Helper()
	d, err := parseT([]byte("pandokos: v1\nkind: platform\nplatform_issuers:\n  - name: shared-idp\n    issuer: https://shared.example.test\n    audience: pandokos\n    tenant_claim: org\n" + body))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return d
}

// TestIssuerBindingMembers is T-1354: both members of the registrations are read and written by a document, in
// both kinds of document (the token issuer's is an organization document since sprint 13.2): exported with the flag and the bundle; planned and applied as one PATCH carrying the
// member that differs and nothing else; an exported document plans nothing; a bundle in another spelling plans
// nothing (the plan compares canonical forms); omitted means not managed; an empty value empties; a change of the
// bundle is one update; the flag without an authority is invalid; certificate_scopes and certificate_mappings
// refuse the document.
func TestIssuerBindingMembers(t *testing.T) {
	cas := bundleOf(t, 3)
	one, two := cas[0], cas[0]+cas[1]
	platform, org := declare.Target{Platform: true}, declare.Target{Organization: orgA}

	kinds := []struct {
		name     string
		target   declare.Target
		path     string
		id       string
		resource string
		write    string
		state    func() map[string]any
		doc      func(*testing.T, string) *tdoc
	}{
		{"token issuer", org, "/v1/organizations/" + orgA + "/token-issuers", orgIssuerID, "token_issuer",
			"/v1/organizations/" + orgA + "/token-issuers/" + orgIssuerID, organizationStateFull, organizationDoc},
		{"platform issuer", platform, "/v1/platform-issuers", issuerPlatformID, "platform_issuer",
			"/v1/platform-issuers/" + issuerPlatformID, platformStateFull, platformDoc},
	}
	for _, k := range kinds {
		t.Run(k.name, func(t *testing.T) {
			state := func(require bool, authorities string) *fakeAPI {
				st := k.state()
				withMembers(t, st, k.path, k.id, require, authorities)
				return newFake(t, st)
			}
			block := func(pem string) string { return "    client_certificate_authorities: |\n" + indent(pem) }

			t.Run("export", func(t *testing.T) {
				doc, err := exportT(ctx(t), state(true, two).client(), k.target)
				if err != nil {
					t.Fatal(err)
				}
				text := string(marshal(t, doc))
				if !strings.Contains(text, "require_certificate_binding: true") || !strings.Contains(text, "client_certificate_authorities:") || !strings.Contains(text, strings.SplitN(cas[1], "\n", 3)[1]) {
					t.Errorf("the exported document lacks the members:\n%s", text)
				}
				back, err := parseT([]byte(text))
				if err != nil {
					t.Fatalf("the exported document does not parse: %v", err)
				}
				if got := changesOf(diff(t, state(true, two), k.target, back)); len(got) != 0 {
					t.Errorf("an exported document plans %v", got)
				}
				none, err := exportT(ctx(t), state(false, "").client(), k.target)
				if err != nil {
					t.Fatal(err)
				}
				if text := string(marshal(t, none)); strings.Contains(text, "BEGIN CERTIFICATE") {
					t.Errorf("a registration with no authority exports one:\n%s", text)
				}
			})

			t.Run("each member is one update of its own", func(t *testing.T) {
				for _, c := range []struct {
					what    string
					from    *fakeAPI
					body    string
					members []string
				}{
					{"the flag set", state(false, one), "    require_certificate_binding: true\n", []string{"require_certificate_binding"}},
					{"the flag cleared", state(true, one), "    require_certificate_binding: false\n", []string{"require_certificate_binding"}},
					{"the bundle replaced", state(false, one), block(two), []string{"client_certificate_authorities"}},
					{"the bundle emptied", state(false, two), "    client_certificate_authorities: \"\"\n", []string{"client_certificate_authorities"}},
				} {
					p := diff(t, c.from, k.target, k.doc(t, c.body))
					got := changesOf(p)
					if len(got) != 1 || !strings.HasPrefix(got[0], "update "+k.resource) {
						t.Errorf("%s: the plan %v, want one update of %s", c.what, got, k.resource)
						continue
					}
					if _, err := p.Apply(ctx(t), c.from.client()); err != nil {
						t.Fatal(err)
					}
					w := c.from.writeCalls()
					if len(w) != 1 || w[0].Method != "PATCH" || w[0].Path != k.write || !reflect.DeepEqual(bodyKeys(t, w[0]), c.members) {
						t.Errorf("%s: writes %v, want one PATCH of %v", c.what, w, c.members)
					}
					noDeletes(t, c.from)
				}
				// both in one document
				f := state(false, "")
				p := diff(t, f, k.target, k.doc(t, "    require_certificate_binding: true\n"+block(one)))
				if _, err := p.Apply(ctx(t), f.client()); err != nil {
					t.Fatal(err)
				}
				if w := f.writeCalls(); len(w) != 1 || !reflect.DeepEqual(bodyKeys(t, w[0]), []string{"client_certificate_authorities", "require_certificate_binding"}) {
					t.Errorf("both members: %v", w)
				}
			})

			t.Run("a non-canonical bundle plans nothing", func(t *testing.T) {
				crlf := strings.ReplaceAll(two, "\n", "\r\n")
				spaced := "\n\n" + cas[0] + "\n\n" + cas[1] + "\n\n"
				for name, spelling := range map[string]string{"CRLF": crlf, "blank lines": spaced} {
					raw, _ := json.Marshal(spelling)
					text := "    client_certificate_authorities: " + string(raw) + "\n"
					if got := changesOf(diff(t, state(false, two), k.target, k.doc(t, text))); len(got) != 0 {
						t.Errorf("%s: the plan %v, want none (the plan compares canonical forms)", name, got)
					}
				}
			})

			t.Run("omitted means not managed", func(t *testing.T) {
				f := state(true, two)
				if got := changesOf(diff(t, f, k.target, k.doc(t, ""))); len(got) != 0 {
					t.Errorf("a document without the members plans %v against a registration that has them", got)
				}
				// one member omitted, the other managed
				if got := changesOf(diff(t, f, k.target, k.doc(t, "    require_certificate_binding: true\n"))); len(got) != 0 {
					t.Errorf("the flag as it is, the bundle omitted: %v", got)
				}
			})

			t.Run("a created registration carries the members", func(t *testing.T) {
				f := newFake(t, k.state())
				doc := k.doc(t, "    require_certificate_binding: true\n"+block(one))
				name := "new-idp"
				if k.target.Platform {
					doc.PlatformIssuers[0].Name = name
					doc.PlatformIssuers[0].Issuer = "https://new.example.test"
				} else {
					doc.TokenIssuers[0].Name = name
					doc.TokenIssuers[0].Issuer = "https://new.example.test"
				}
				p := diff(t, f, k.target, doc)
				if _, err := p.Apply(ctx(t), f.client()); err != nil {
					t.Fatal(err)
				}
				found := false
				for _, w := range f.writeCalls() {
					if w.Method == "POST" && strings.HasSuffix(w.Path, k.path) {
						found = true
						keys := bodyKeys(t, w)
						if !strings.Contains(strings.Join(keys, ","), "require_certificate_binding") || !strings.Contains(strings.Join(keys, ","), "client_certificate_authorities") {
							t.Errorf("the create carries %v", keys)
						}
					}
				}
				if !found {
					t.Errorf("no create: %v", writePaths(f))
				}
			})

			t.Run("invalid documents", func(t *testing.T) {
				for name, body := range map[string]string{
					"the flag with an empty bundle": "    require_certificate_binding: true\n    client_certificate_authorities: \"\"\n",
					"text for a bundle":             "    client_certificate_authorities: not a bundle\n",
					"a bundle of nine":              block(strings.Join(bundleOf(t, 9), "")),
				} {
					d, err := parseT([]byte(string(marshalHeader(k.target)) + body))
					if err == nil {
						err = d.Validate(k.target)
					}
					if err == nil {
						t.Errorf("%s: the document was accepted", name)
					}
				}
			})
		})
	}

	t.Run("the kinds of the certificate credential refuse the document", func(t *testing.T) {
		for name, doc := range map[string]string{
			"certificate_scopes":   "pandokos: v1\nkind: platform\ncertificate_scopes:\n  - tenant: acme\n    kind: uri\n    pattern: spiffe://x.example.test/\n",
			"certificate_mappings": "pandokos: v1\nkind: tenant\ncertificate_mappings:\n  - identity: spiffe://x.example.test/a\n",
		} {
			_, err := parseT([]byte(doc))
			if err == nil || !strings.Contains(err.Error(), name) {
				t.Errorf("%s: %v, want an unknown member", name, err)
			}
		}
	})
}

// marshalHeader is the head of a document of the kind, with one registration whose members follow.
func marshalHeader(target declare.Target) []byte {
	if target.Platform {
		return []byte("pandokos: v1\nkind: platform\nplatform_issuers:\n  - name: shared-idp\n    issuer: https://shared.example.test\n    audience: pandokos\n    tenant_claim: org\n")
	}
	return []byte("pandokos: v1\nkind: organization\ntoken_issuers:\n  - name: corp-idp\n    issuer: https://idp.example.test\n    audience: pandokos-acme\n")
}

// changesOf is the actions of a plan without the lines for what the state holds and the small document leaves
// out: those say nothing about the two members.
func changesOf(p declare.Plan) []string {
	var out []string
	for _, a := range actions(p) {
		if !strings.HasPrefix(a, "not in document") {
			out = append(out, a)
		}
	}
	return out
}
