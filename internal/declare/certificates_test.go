package declare_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/declare"
)

// Identifiers of the fixture of sprint 8.3.
const (
	scopePaymentsID = "0192f0f0-8888-7000-8000-0000000000a1" // a URI scope of acme
	scopeLegacyID   = "0192f0f0-8888-7000-8000-0000000000a2" // a DNS scope of acme, disabled
	scopeGlobexID   = "0192f0f0-8888-7000-8000-0000000000a3" // a URI scope of globex
	certMappingID   = "0192f0f0-9999-7000-8000-0000000000a1"

	certPrefix   = "spiffe://cluster.example.test/ns/payments/"
	certIdentity = certPrefix + "sa/checkout"
)

func scopeItem(id, tenant, kind, pattern, description string, enabled bool) map[string]any {
	return map[string]any{"id": id, "tenant_id": tenant, "kind": kind, "pattern": pattern, "description": description,
		"enabled": enabled, "created_at": t0, "updated_at": t0}
}

func certStatePlatform() map[string]any {
	st := platformStateFull()
	st["/v1/certificate-scopes"] = items(
		scopeItem(scopeGlobexID, tidGlobex, "uri", "spiffe://other.example.test/ns/globex/", "", true),
		scopeItem(scopePaymentsID, tidAcme, "uri", certPrefix, "Payments workloads", true),
		scopeItem(scopeLegacyID, tidAcme, "dns", "*.legacy.example.test", "", false))
	return st
}

func certStateTenant() map[string]any {
	st := tenantStateFull()
	base := "/v1/tenants/" + tidAcme
	st[base+"/certificate-scopes"] = items(
		scopeItem(scopeLegacyID, tidAcme, "dns", "*.legacy.example.test", "", false),
		scopeItem(scopePaymentsID, tidAcme, "uri", certPrefix, "Payments workloads", true))
	st[base+"/certificate-mappings"] = items(map[string]any{"id": certMappingID, "tenant_id": tidAcme, "scope_id": scopePaymentsID,
		"identity": certIdentity, "service_account_id": saBilling, "service_account_name": "billing", "description": "the checkout", "created_at": t0})
	return st
}

func wantCertPlatform() *declare.Document {
	d := wantPlatformFull()
	d.CertificateScopes = []declare.CertificateScope{
		{Tenant: "acme", Kind: "dns", Pattern: "*.legacy.example.test", Enabled: ptr(false)},
		{Tenant: "acme", Kind: "uri", Pattern: certPrefix, Description: "Payments workloads", Enabled: ptr(true)},
		{Tenant: "globex", Kind: "uri", Pattern: "spiffe://other.example.test/ns/globex/", Enabled: ptr(true)},
	}
	return d
}

func wantCertTenant() *declare.Document {
	d := wantTenantFull()
	d.CertificateMappings = []declare.CertificateMapping{
		{Scope: declare.CertificateScopeRef{Kind: "uri", Pattern: certPrefix}, Identity: certIdentity, ServiceAccount: "billing", Description: "the checkout"}}
	return d
}

// TestCertificateKinds is T-1329: both kinds are exported (scopes in the platform document with the tenant by
// name, mappings in the tenant's with the scope by its pattern and the service account by name), a document that
// was just exported plans nothing, a missing scope or mapping is created (the mapping with the ID of the scope
// it names), a scope's description and state are updated, a mapping has no update, and what the document does
// not list is reported and kept.
func TestCertificateKinds(t *testing.T) {
	platform, tenant := declare.Target{Platform: true}, declare.Target{Tenant: tidAcme}

	t.Run("export", func(t *testing.T) {
		doc, err := declare.Export(ctx(t), newFake(t, certStatePlatform()).client(), platform)
		if err != nil {
			t.Fatal(err)
		}
		if want := wantCertPlatform(); !reflect.DeepEqual(doc.CertificateScopes, want.CertificateScopes) {
			t.Errorf("the scopes:\n%+v\nwant:\n%+v", doc.CertificateScopes, want.CertificateScopes)
		}
		tdoc, err := declare.Export(ctx(t), newFake(t, certStateTenant()).client(), tenant)
		if err != nil {
			t.Fatal(err)
		}
		if want := wantCertTenant(); !reflect.DeepEqual(tdoc.CertificateMappings, want.CertificateMappings) {
			t.Errorf("the mappings:\n%+v\nwant:\n%+v", tdoc.CertificateMappings, want.CertificateMappings)
		}
		for _, text := range []string{string(marshal(t, doc)), string(marshal(t, tdoc))} {
			for _, banned := range []string{scopePaymentsID, scopeLegacyID, scopeGlobexID, certMappingID, tidAcme, tidGlobex} {
				if strings.Contains(text, banned) {
					t.Errorf("a document holds the identifier %s", banned)
				}
			}
		}
	})

	t.Run("a document that was just exported plans nothing", func(t *testing.T) {
		if got := actions(diff(t, newFake(t, certStatePlatform()), platform, wantCertPlatform())); len(got) != 0 {
			t.Errorf("the platform plan is %v, want empty", got)
		}
		if got := actions(diff(t, newFake(t, certStateTenant()), tenant, wantCertTenant())); len(got) != 0 {
			t.Errorf("the tenant plan is %v, want empty", got)
		}
	})

	t.Run("a scope is created for its tenant and updated in place", func(t *testing.T) {
		f := newFake(t, certStatePlatform())
		doc := wantCertPlatform()
		doc.CertificateScopes = append(doc.CertificateScopes, declare.CertificateScope{Tenant: "globex", Kind: "dns", Pattern: "*.globex.example.test", Description: "new", Enabled: ptr(true)})
		doc.CertificateScopes[0].Enabled = ptr(true)
		doc.CertificateScopes[1].Description = "Payments, renamed"
		p := diff(t, f, platform, doc)
		got := actions(p)
		if len(got) != 3 || !has(got, "create certificate_scope") || !has(got, "update certificate_scope") {
			t.Fatalf("the plan: %v, want one create and two updates of certificate_scope", got)
		}
		if _, err := p.Apply(ctx(t), f.client()); err != nil {
			t.Fatal(err)
		}
		var posts, patches int
		for _, w := range f.writeCalls() {
			switch {
			case w.Method == "POST" && w.Path == "/v1/certificate-scopes":
				posts++
				for _, want := range []string{`"tenant_id":"` + tidGlobex + `"`, `"kind":"dns"`, `"pattern":"*.globex.example.test"`} {
					if !strings.Contains(w.Body, want) {
						t.Errorf("the create lacks %s: %s", want, w.Body)
					}
				}
			case w.Method == "PATCH" && (w.Path == "/v1/certificate-scopes/"+scopeLegacyID || w.Path == "/v1/certificate-scopes/"+scopePaymentsID):
				patches++
				if strings.Contains(w.Body, "pattern") || strings.Contains(w.Body, "tenant_id") || strings.Contains(w.Body, `"kind"`) {
					t.Errorf("an update sends an immutable member: %s", w.Body)
				}
			default:
				t.Errorf("an unexpected write %s %s", w.Method, w.Path)
			}
		}
		if posts != 1 || patches != 2 {
			t.Errorf("%d creates and %d updates, want 1 and 2: %v", posts, patches, writePaths(f))
		}
		noDeletes(t, f)
	})

	t.Run("a scope of another tenant for a pattern that exists is a conflict, a tenant that does not exist is too", func(t *testing.T) {
		for name, change := range map[string]func(*declare.CertificateScope){
			"another tenant": func(s *declare.CertificateScope) { s.Tenant = "globex" },
			"no such tenant": func(s *declare.CertificateScope) { s.Tenant = "nowhere" },
		} {
			f := newFake(t, certStatePlatform())
			doc := wantCertPlatform()
			change(&doc.CertificateScopes[1])
			p := diff(t, f, platform, doc)
			if got := actions(p); !has(got, "conflict certificate_scope") {
				t.Errorf("%s: the plan %v, want a conflict on the scope", name, got)
			}
			if res, err := p.Apply(ctx(t), f.client()); err != nil || res.Conflicts < 1 {
				t.Errorf("%s: Apply: %+v %v", name, res, err)
			}
			for _, w := range f.writeCalls() {
				if strings.Contains(w.Path, scopePaymentsID) {
					t.Errorf("%s: the conflicting scope was written: %s %s", name, w.Method, w.Path)
				}
			}
		}
	})

	t.Run("a mapping is created with the ID of the scope it names", func(t *testing.T) {
		f := newFake(t, certStateTenant())
		doc := wantCertTenant()
		doc.CertificateMappings = append(doc.CertificateMappings,
			declare.CertificateMapping{Scope: declare.CertificateScopeRef{Kind: "uri", Pattern: certPrefix}, Identity: certPrefix + "sa/refunds", ServiceAccount: "reports", Description: "refunds"})
		p := diff(t, f, tenant, doc)
		if got := actions(p); len(got) != 1 || !has(got, "create certificate_mapping") {
			t.Fatalf("the plan: %v, want one create of certificate_mapping", got)
		}
		if _, err := p.Apply(ctx(t), f.client()); err != nil {
			t.Fatal(err)
		}
		w := f.writeCalls()
		if len(w) != 1 || w[0].Method != "POST" || w[0].Path != "/v1/tenants/"+tidAcme+"/certificate-mappings" {
			t.Fatalf("writes: %v", writePaths(f))
		}
		for _, want := range []string{`"scope_id":"` + scopePaymentsID + `"`, `"identity":"` + certPrefix + `sa/refunds"`, `"service_account_id":"` + saReports + `"`} {
			if !strings.Contains(w[0].Body, want) {
				t.Errorf("the body lacks %s: %s", want, w[0].Body)
			}
		}
	})

	t.Run("a mapping has no update: a change is a conflict; a scope or a service account that is missing is too", func(t *testing.T) {
		for name, change := range map[string]func(*declare.CertificateMapping){
			"another service account": func(m *declare.CertificateMapping) { m.ServiceAccount = "reports" },
			"another description":     func(m *declare.CertificateMapping) { m.Description = "something else" },
			"a scope that is not the tenant's": func(m *declare.CertificateMapping) {
				m.Scope = declare.CertificateScopeRef{Kind: "uri", Pattern: "spiffe://other.example.test/ns/globex/"}
				m.Identity = "spiffe://other.example.test/ns/globex/x"
			},
			"a service account that does not exist": func(m *declare.CertificateMapping) { m.ServiceAccount = "ghost" },
		} {
			f := newFake(t, certStateTenant())
			doc := wantCertTenant()
			change(&doc.CertificateMappings[0])
			p := diff(t, f, tenant, doc)
			if got := actions(p); !has(got, "conflict certificate_mapping") {
				t.Errorf("%s: the plan %v, want a conflict on the mapping", name, got)
			}
			if res, err := p.Apply(ctx(t), f.client()); err != nil || res.Conflicts < 1 || len(f.writeCalls()) != 0 {
				t.Errorf("%s: Apply: %+v %v, %d writes", name, res, err, len(f.writeCalls()))
			}
		}
	})

	t.Run("what the document does not list is reported and kept", func(t *testing.T) {
		f := newFake(t, certStateTenant())
		doc := wantCertTenant()
		doc.CertificateMappings = nil
		p := diff(t, f, tenant, doc)
		if got := actions(p); !has(got, "not in document certificate_mapping") {
			t.Errorf("the plan: %v, want not in document certificate_mapping", got)
		}
		g := newFake(t, certStatePlatform())
		pdoc := wantCertPlatform()
		pdoc.CertificateScopes = pdoc.CertificateScopes[:1]
		pp := diff(t, g, platform, pdoc)
		if got := actions(pp); !has(got, "not in document certificate_scope") {
			t.Errorf("the plan: %v, want not in document certificate_scope", got)
		}
		for _, x := range []struct {
			p declare.Plan
			f *fakeAPI
		}{{p, f}, {pp, g}} {
			if _, err := x.p.Apply(ctx(t), x.f.client()); err != nil {
				t.Fatal(err)
			}
			if n := len(x.f.writeCalls()); n != 0 {
				t.Errorf("%d writes: what is not in the document is reported, never deleted", n)
			}
		}
	})

	t.Run("each kind belongs to its document", func(t *testing.T) {
		pd := wantCertPlatform()
		pd.CertificateMappings = wantCertTenant().CertificateMappings
		if _, err := declare.Diff(ctx(t), newFake(t, certStatePlatform()).client(), platform, pd); err == nil {
			t.Error("a platform document with certificate_mappings was accepted")
		}
		td := wantCertTenant()
		td.CertificateScopes = wantCertPlatform().CertificateScopes
		if _, err := declare.Diff(ctx(t), newFake(t, certStateTenant()).client(), tenant, td); err == nil {
			t.Error("a tenant document with certificate_scopes was accepted")
		}
	})

	t.Run("a document with an identity outside its scope or a repeated key is invalid", func(t *testing.T) {
		doc := wantCertTenant()
		doc.CertificateMappings[0].Identity = "spiffe://elsewhere.example.test/x"
		if err := doc.Validate(tenant); err == nil {
			t.Error("an identity outside its scope was accepted")
		}
		twice := wantCertTenant()
		twice.CertificateMappings = append(twice.CertificateMappings, twice.CertificateMappings[0])
		if err := twice.Validate(tenant); err == nil {
			t.Error("a mapping that occurs twice was accepted")
		}
		scopes := wantCertPlatform()
		scopes.CertificateScopes = append(scopes.CertificateScopes, scopes.CertificateScopes[0])
		if err := scopes.Validate(platform); err == nil {
			t.Error("a scope that occurs twice was accepted")
		}
		bad := wantCertPlatform()
		bad.CertificateScopes[0].Kind = "ip"
		if err := bad.Validate(platform); err == nil {
			t.Error("a scope of kind ip was accepted")
		}
	})
}
