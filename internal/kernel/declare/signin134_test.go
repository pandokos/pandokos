package declare_test

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/declare"
)

// signinState is organizationState and the sign-in provider of orgA. The state holds a member that the API never sends
// (a planted secret): the export must not carry what the schema does not name.
func signinState(planted string) map[string]any {
	st := organizationState()
	st["/v1/organizations/"+orgA+"/signin-provider"] = map[string]any{
		"issuer": "https://idp.example.test", "client_id": "pandokos", "client_auth": "basic", "scopes": []string{"openid", "profile", "email"},
		"algorithms": []string{"RS256", "ES256"}, "name_claim": "name", "email_claim": "email", "groups_claim": "groups",
		"group_rules": []string{"organization:organization-admin=admins"}, "auto_provision": true, "display_name": "Acme sign-on", "enabled": true,
		"client_secret_set_at": "2026-01-02T03:04:05Z", "redirect_uri": "https://admin.example.test/v1/auth/oidc/callback",
		"created_at": "2026-01-02T03:04:05Z", "updated_at": "2026-01-02T03:04:05Z", "client_secret": planted,
	}
	return st
}

const signinHead = "pandokos: v1\nkind: organization\n"

// TestSigninProviderDocument is T-1637, the document: the export writes the provider without the secret, an apply changes
// it keeping the secret, a provider the cell does not have is a conflict, and a provider that the document does not
// mention is left alone.
func TestSigninProviderDocument(t *testing.T) {
	target := declare.Target{Organization: orgA}
	planted := "planted-" + strings.Repeat("c4", 16)

	t.Run("export", func(t *testing.T) {
		f := newFake(t, signinState(planted))
		doc, err := decl.Export(ctx(t), f.client(), target)
		if err != nil {
			t.Fatalf("export: %v", err)
		}
		text := string(marshal(t, doc))
		for _, want := range []string{"signin_provider:", "issuer: https://idp.example.test", "client_id: pandokos", "auto_provision: true", "display_name: Acme sign-on", "organization:organization-admin=admins"} {
			if !strings.Contains(text, want) {
				t.Errorf("the document lacks %q:\n%s", want, text)
			}
		}
		for _, never := range []string{planted, "client_secret", "redirect_uri", "created_at", "updated_at"} {
			if strings.Contains(text, never) {
				t.Errorf("the document holds %q:\n%s", never, text)
			}
		}
		// Without a provider the section is absent.
		g := newFake(t, organizationState())
		bare, err := decl.Export(ctx(t), g.client(), target)
		if err != nil || strings.Contains(string(marshal(t, bare)), "signin_provider") {
			t.Errorf("export without a provider: %v", err)
		}
	})

	t.Run("a change is one update and the secret is kept", func(t *testing.T) {
		f := newFake(t, signinState(planted))
		doc, err := decl.Parse([]byte(signinHead + "signin_provider:\n  issuer: https://idp.example.test\n  client_id: pandokos\n  client_auth: basic\n  scopes: [openid, profile, email]\n" +
			"  algorithms: [RS256, ES256]\n  name_claim: name\n  email_claim: email\n  groups_claim: groups\n  group_rules: [\"organization:organization-admin=admins\"]\n  auto_provision: true\n  display_name: Renamed\n  enabled: true\n"))
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		if err := doc.Validate(target); err != nil {
			t.Fatalf("validate: %v", err)
		}
		p, err := decl.Diff(ctx(t), f.client(), target, doc)
		if err != nil {
			t.Fatal(err)
		}
		if got := actions(p); len(got) != 1 || !has(got, "update") || !has(got, "signin") {
			t.Fatalf("the plan: %v", got)
		}
		if res, err := p.Apply(ctx(t), f.client()); err != nil || res.Changes != 1 || res.Conflicts != 0 {
			t.Fatalf("apply: %+v %v", res, err)
		}
		writes := f.writeCalls()
		if len(writes) != 1 || writes[0].Method != "PUT" || writes[0].Path != "/v1/organizations/"+orgA+"/signin-provider" {
			t.Fatalf("the writes: %+v", writes)
		}
		if strings.Contains(writes[0].Body, "client_secret") || strings.Contains(writes[0].Body, planted) || !strings.Contains(writes[0].Body, "Renamed") {
			t.Errorf("the body of the update: %s", writes[0].Body)
		}
	})

	t.Run("a new issuer is a conflict: the secret does not follow it", func(t *testing.T) {
		f := newFake(t, signinState(planted))
		doc, err := decl.Parse([]byte(signinHead + "signin_provider:\n  issuer: https://other-idp.example.test\n  client_id: pandokos\n"))
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		p, err := decl.Diff(ctx(t), f.client(), target, doc)
		if err != nil {
			t.Fatal(err)
		}
		var conflict bool
		for _, c := range p.Changes {
			if c.Action == "conflict" && strings.Contains(c.Resource, "signin") && strings.Contains(c.Detail, "register it again with its client secret") {
				conflict = true
			}
		}
		if !conflict {
			t.Fatalf("the plan: %v %+v", actions(p), p.Changes)
		}
		if res, err := p.Apply(ctx(t), f.client()); err != nil || res.Conflicts != 1 || len(f.writeCalls()) != 0 {
			t.Errorf("apply: %+v %v, %d writes", res, err, len(f.writeCalls()))
		}
	})

	t.Run("a document equal to the cell is no change", func(t *testing.T) {
		f := newFake(t, signinState(planted))
		exported, err := decl.Export(ctx(t), f.client(), target)
		if err != nil {
			t.Fatal(err)
		}
		p, err := decl.Diff(ctx(t), f.client(), target, exported)
		if err != nil || len(f.writeCalls()) != 0 {
			t.Fatalf("diff: %v, %d writes", err, len(f.writeCalls()))
		}
		for _, c := range p.Changes {
			if strings.Contains(c.Resource, "signin") && c.Action != "unchanged" {
				t.Errorf("a change in a document that was exported: %+v", c)
			}
		}
	})

	t.Run("a provider the cell does not have is a conflict", func(t *testing.T) {
		f := newFake(t, organizationState())
		doc, err := decl.Parse([]byte(signinHead + "signin_provider:\n  issuer: https://idp.example.test\n  client_id: pandokos\n"))
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		p, err := decl.Diff(ctx(t), f.client(), target, doc)
		if err != nil {
			t.Fatal(err)
		}
		var conflict bool
		for _, c := range p.Changes {
			if c.Action == "conflict" && strings.Contains(c.Resource, "signin") && strings.Contains(c.Detail, "register it with its client secret first") {
				conflict = true
			}
		}
		if !conflict {
			t.Fatalf("the plan: %v %+v", actions(p), p.Changes)
		}
		if res, err := p.Apply(ctx(t), f.client()); err != nil || res.Conflicts != 1 || len(f.writeCalls()) != 0 {
			t.Errorf("apply: %+v %v, %d writes", res, err, len(f.writeCalls()))
		}
	})

	t.Run("a provider the document does not mention is left alone", func(t *testing.T) {
		f := newFake(t, signinState(planted))
		doc, err := decl.Parse([]byte(signinHead + "tenants:\n  - name: acme\n    external_reference: crm-4711\n"))
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		p, err := decl.Diff(ctx(t), f.client(), target, doc)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range p.Changes {
			if strings.Contains(c.Resource, "signin") {
				t.Errorf("the plan touches the provider: %+v", c)
			}
		}
		if _, err := p.Apply(ctx(t), f.client()); err != nil || len(f.writeCalls()) != 0 {
			t.Errorf("apply: %v, %d writes", err, len(f.writeCalls()))
		}
	})

	t.Run("a secret in the document is refused", func(t *testing.T) {
		if _, err := decl.Parse([]byte(signinHead + "signin_provider:\n  issuer: https://idp.example.test\n  client_id: pandokos\n  client_secret: " + planted + "\n")); err == nil {
			t.Error("a document with client_secret is accepted")
		} else if strings.Contains(err.Error(), planted) {
			t.Errorf("the error quotes the secret: %v", err)
		}
	})
}
