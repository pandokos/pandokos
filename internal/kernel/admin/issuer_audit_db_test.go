package admin_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/test/apitest"
)

// detailValues returns every scalar value of a detail, to find a value without knowing its key.
func detailValues(v any, out *[]string) {
	switch x := v.(type) {
	case map[string]any:
		for _, e := range x {
			detailValues(e, out)
		}
	case []any:
		for _, e := range x {
			detailValues(e, out)
		}
	case string:
		*out = append(*out, x)
	}
}

func containsValue(detail map[string]any, want string) bool {
	var vals []string
	detailValues(detail, &vals)
	for _, v := range vals {
		if v == want {
			return true
		}
	}
	return false
}

// TestIssuerAudit is T-590: each of the ten actions writes one row in the right log, in the
// transaction of the change, with the actor, the resource and the detail of section 5.12; a change
// that fails writes none, and one whose audit row cannot be written changes nothing.
func TestIssuerAudit(t *testing.T) {
	t.Parallel()
	w := newIW(t)
	api := w.api
	platID := api.PlatformKey()[4:21]
	orgID := w.org.ID
	tid, ownerKey := w.org.Tenant(t, apitest.UniqueName("audited"))
	owner := *me(t, api, ownerKey)
	var orgAdmin struct{ ID, Name, KeyID string }
	orgAdmin.KeyID = w.org.AdminKeyID
	orgAccount := decodeInto[adminapi.OrganizationServiceAccount](t, w.do(t, w.org.AdminKey, "GET", w.org.Path("/service-accounts/admin"), nil), 200)
	orgAdmin.ID, orgAdmin.Name = orgAccount.ID, orgAccount.Name
	account := decodeInto[adminapi.ServiceAccount](t, w.do(t, ownerKey, "POST", "/v1/tenants/"+tid+"/service-accounts", map[string]any{"name": "workload", "roles": []string{"inference"}}), 201)
	seen := seenIDs(t, api)
	rid := func(r *apitest.Response) string { return r.Header.Get("X-Pandokos-Request-Id") }

	// expectOne checks that a step wrote exactly one row, in the log, with the actor of the key, and
	// returns it for the checks of its detail.
	expectOne := func(t *testing.T, step string, r *apitest.Response, status int, log, action, resourceType, resourceID string) auditRow {
		t.Helper()
		if r.Status != status {
			t.Fatalf("%s: status %d, want %d\n%s", step, r.Status, status, r.Body)
		}
		rows := newRows(t, api, seen)
		if len(rows) != 1 {
			t.Fatalf("%s: %d audit rows, want 1: %+v", step, len(rows), rows)
		}
		row := rows[0]
		want := auditRow{Log: log, Action: action, ResourceType: resourceType, ResourceID: resourceID, Outcome: "success", RequestID: rid(r)}
		if log == "platform" {
			want.ActorType, want.ActorID, want.ActorName, want.KeyID = "platform", platID, "apitest", platID
		} else {
			admin, scope := struct{ ID, Name, KeyID string }{owner.ID, owner.Name, owner.KeyID}, tid
			if log == "organization" {
				admin, scope = orgAdmin, orgID
			}
			want.TenantID, want.ActorType, want.ActorID, want.ActorName, want.KeyID = scope, "service_account", admin.ID, admin.Name, admin.KeyID
		}
		got := row
		got.ID, got.Detail, got.Reason = "", nil, ""
		want.Detail = nil
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: row\n got %+v\nwant %+v", step, got, want)
		}
		if row.Reason != "" {
			t.Errorf("%s: a reason %q that nobody gave", step, row.Reason)
		}
		return row
	}
	// onlyKeys checks that the detail has these keys and no others.
	onlyKeys := func(t *testing.T, step string, d map[string]any, keys ...string) {
		t.Helper()
		var got []string
		for k := range d {
			got = append(got, k)
		}
		sort.Strings(got)
		sort.Strings(keys)
		if !reflect.DeepEqual(got, keys) {
			t.Errorf("%s: the detail has the keys %v, want %v: %v", step, got, keys, d)
		}
	}
	has := func(t *testing.T, step string, d map[string]any, key string, want any) {
		t.Helper()
		if !reflect.DeepEqual(d[key], want) {
			t.Errorf("%s: detail[%s] = %#v, want %#v (%v)", step, key, d[key], want, d)
		}
	}

	// The organization's registration: create, update, a mapping of one of its tenants, its deletion, the deletion of the registration.
	ti := uniqueIssuer(map[string]any{"description": "the realm", "algorithms": []string{"ES256", "PS256"}, "subject_claim": "azp", "required_claims": map[string]string{"tier": "gold"}})
	base := w.org.Path("/token-issuers")
	var created adminapi.OrganizationIssuer
	t.Run("organization_issuer.create", func(t *testing.T) {
		r := w.do(t, w.org.AdminKey, "POST", base, ti)
		_ = json.Unmarshal(r.Body, &created)
		row := expectOne(t, "createOrganizationIssuer", r, 201, "organization", "organization_issuer.create", "organization_issuer", created.ID)
		for k, v := range map[string]any{"name": ti["name"], "issuer": ti["issuer"], "audience": ti["audience"], "enabled": true, "algorithms": []any{"ES256", "PS256"}} {
			has(t, "createOrganizationIssuer", row.Detail, k, v)
		}
		if row.Detail["description"] != nil {
			has(t, "createOrganizationIssuer", row.Detail, "description", "the realm")
		}
	})
	t.Run("organization_issuer.update", func(t *testing.T) {
		r := w.do(t, w.org.AdminKey, "PATCH", base+"/"+created.ID, map[string]any{"audience": "aud-changed", "enabled": false, "algorithms": []string{"RS256"}})
		row := expectOne(t, "updateOrganizationIssuer", r, 200, "organization", "organization_issuer.update", "organization_issuer", created.ID)
		onlyKeys(t, "updateOrganizationIssuer", row.Detail, "changed", "audience", "enabled", "algorithms")
		has(t, "updateOrganizationIssuer", row.Detail, "changed", []any{"algorithms", "audience", "enabled"})
		has(t, "updateOrganizationIssuer", row.Detail, "audience", "aud-changed")
		has(t, "updateOrganizationIssuer", row.Detail, "enabled", false)
		has(t, "updateOrganizationIssuer", row.Detail, "algorithms", []any{"RS256"})
		// Enabling is a PATCH and says so.
		r = w.do(t, w.org.AdminKey, "PATCH", base+"/"+created.ID, map[string]any{"enabled": true})
		row = expectOne(t, "enable", r, 200, "organization", "organization_issuer.update", "organization_issuer", created.ID)
		onlyKeys(t, "enable", row.Detail, "changed", "enabled")
		has(t, "enable", row.Detail, "enabled", true)
		// A change of the claims the registration requires is named, whatever its detail.
		r = w.do(t, w.org.AdminKey, "PATCH", base+"/"+created.ID, map[string]any{"required_claims": map[string]string{"env": "prod"}, "name": ti["name"].(string) + "-2"})
		row = expectOne(t, "claims", r, 200, "organization", "organization_issuer.update", "organization_issuer", created.ID)
		has(t, "claims", row.Detail, "changed", []any{"name", "required_claims"})
		has(t, "claims", row.Detail, "name", ti["name"].(string)+"-2")
		// An update that changes nothing writes nothing.
		r = w.do(t, w.org.AdminKey, "PATCH", base+"/"+created.ID, map[string]any{"enabled": true, "audience": "aud-changed"})
		if r.Status != 200 || len(newRows(t, api, seen)) != 0 {
			t.Errorf("an update that changes nothing: %d, wrote rows", r.Status)
		}
	})
	var mapping adminapi.SubjectMapping
	t.Run("subject_mapping.create and delete", func(t *testing.T) {
		r := w.do(t, ownerKey, "POST", "/v1/tenants/"+tid+"/subject-mappings", map[string]any{"issuer": created.ID, "subject": "spiffe://acme/ns/ci", "service_account": account.ID, "description": "ci"})
		_ = json.Unmarshal(r.Body, &mapping)
		row := expectOne(t, "createSubjectMapping", r, 201, "tenant", "subject_mapping.create", "subject_mapping", mapping.ID)
		if !containsValue(row.Detail, "spiffe://acme/ns/ci") || !containsValue(row.Detail, account.ID) || !containsValue(row.Detail, created.ID) {
			t.Errorf("createSubjectMapping: the detail names neither the subject, the service account nor the registration: %v", row.Detail)
		}
		r = w.do(t, ownerKey, "DELETE", "/v1/tenants/"+tid+"/subject-mappings/"+mapping.ID, nil)
		row = expectOne(t, "deleteSubjectMapping", r, 200, "tenant", "subject_mapping.delete", "subject_mapping", mapping.ID)
		if !containsValue(row.Detail, "spiffe://acme/ns/ci") || !containsValue(row.Detail, account.ID) {
			t.Errorf("deleteSubjectMapping: the detail names neither the subject nor the service account: %v", row.Detail)
		}
	})
	t.Run("organization_issuer.delete", func(t *testing.T) {
		for i := 0; i < 2; i++ {
			decodeInto[adminapi.SubjectMapping](t, w.do(t, ownerKey, "POST", "/v1/tenants/"+tid+"/subject-mappings", map[string]any{"issuer": created.ID, "subject": fmt.Sprintf("s%d", i), "service_account": account.ID}), 201)
		}
		newRows(t, api, seen)
		r := w.do(t, w.org.AdminKey, "DELETE", base+"/"+created.ID, nil)
		row := expectOne(t, "deleteOrganizationIssuer", r, 204, "organization", "organization_issuer.delete", "organization_issuer", created.ID)
		has(t, "deleteOrganizationIssuer", row.Detail, "name", ti["name"].(string)+"-2")
		has(t, "deleteOrganizationIssuer", row.Detail, "mappings_deleted", float64(2))
	})

	// The platform-level registration and its list.
	pbody := uniqueIssuer(map[string]any{"tenant_claim": "org", "algorithms": []string{"EdDSA"}, "required_claims": map[string]string{"tier": "gold"}})
	var plat adminapi.PlatformIssuer
	ptid := w.a.ID
	t.Run("platform_issuer.create, update, tenant_add, tenant_remove and delete", func(t *testing.T) {
		r := w.do(t, w.plat, "POST", "/v1/platform-issuers", pbody)
		_ = json.Unmarshal(r.Body, &plat)
		row := expectOne(t, "createPlatformIssuer", r, 201, "platform", "platform_issuer.create", "platform_issuer", plat.ID)
		for k, v := range map[string]any{"name": pbody["name"], "issuer": pbody["issuer"], "audience": pbody["audience"], "tenant_claim": "org", "enabled": true, "algorithms": []any{"EdDSA"}} {
			has(t, "createPlatformIssuer", row.Detail, k, v)
		}

		r = w.do(t, w.plat, "PATCH", "/v1/platform-issuers/"+plat.ID, map[string]any{"tenant_claim": "org_id", "enabled": false})
		row = expectOne(t, "updatePlatformIssuer", r, 200, "platform", "platform_issuer.update", "platform_issuer", plat.ID)
		onlyKeys(t, "updatePlatformIssuer", row.Detail, "changed", "enabled", "tenant_claim")
		has(t, "updatePlatformIssuer", row.Detail, "changed", []any{"enabled", "tenant_claim"})
		has(t, "updatePlatformIssuer", row.Detail, "tenant_claim", "org_id")
		has(t, "updatePlatformIssuer", row.Detail, "enabled", false)

		api.SeedPlatformIssuerTenant(t, plat.ID, ptid)
		newRows(t, api, seen)

		r = w.do(t, w.plat, "DELETE", "/v1/platform-issuers/"+plat.ID+"/tenants/"+ptid, nil)
		row = expectOne(t, "deletePlatformIssuerTenant", r, 200, "platform", "platform_issuer.tenant_remove", "platform_issuer", plat.ID)
		onlyKeys(t, "deletePlatformIssuerTenant", row.Detail, "tenant_id", "claim_value")
		has(t, "deletePlatformIssuerTenant", row.Detail, "tenant_id", ptid)
		has(t, "deletePlatformIssuerTenant", row.Detail, "claim_value", ptid)

		// Mappings in two tenants: the platform session sees none of them, the row counts all three.
		api.SeedPlatformIssuerTenant(t, plat.ID, ptid)
		api.SeedPlatformIssuerTenant(t, plat.ID, w.b.ID)
		for _, m := range []struct{ tenant, sa, subject string }{{ptid, w.saA.ID, "p1"}, {ptid, w.saA.ID, "p2"}, {w.b.ID, w.saB.ID, "p3"}} {
			if _, err := api.Super(t).Exec(ctx(t), `INSERT INTO pandokos.subject_mapping (tenant_id, platform_issuer_id, subject, service_account_id) VALUES ($1::uuid, $2::uuid, $3, $4::uuid)`,
				m.tenant, plat.ID, m.subject, m.sa); err != nil {
				t.Fatal(err)
			}
		}
		newRows(t, api, seen)
		r = w.do(t, w.plat, "DELETE", "/v1/platform-issuers/"+plat.ID, nil)
		row = expectOne(t, "deletePlatformIssuer", r, 200, "platform", "platform_issuer.delete", "platform_issuer", plat.ID)
		has(t, "deletePlatformIssuer", row.Detail, "name", pbody["name"])
		has(t, "deletePlatformIssuer", row.Detail, "mappings_deleted", float64(3))
	})

	t.Run("a change that fails writes no row", func(t *testing.T) {
		first := decodeInto[adminapi.OrganizationIssuer](t, w.do(t, w.org.AdminKey, "POST", base, uniqueIssuer(nil)), 201)
		p := decodeInto[adminapi.PlatformIssuer](t, w.do(t, w.plat, "POST", "/v1/platform-issuers", uniqueIssuer(map[string]any{"tenant_claim": "org"})), 201)
		newRows(t, api, seen)
		missing := "0192f0f0-0000-7000-8000-0000000000ee"
		for name, r := range map[string]*apitest.Response{
			"a conflict":                           w.do(t, w.org.AdminKey, "POST", base, uniqueIssuer(map[string]any{"name": first.Name})),
			"an invalid body":                      w.do(t, w.org.AdminKey, "POST", base, uniqueIssuer(map[string]any{"issuer": "http://x.example.test"})),
			"an update of a missing one":           w.do(t, w.org.AdminKey, "PATCH", base+"/"+missing, map[string]any{"description": "x"}),
			"a delete of a missing one":            w.do(t, w.org.AdminKey, "DELETE", base+"/"+missing, nil),
			"another tenant's key":                 w.do(t, w.kb, "DELETE", base+"/"+first.ID, nil),
			"a mapping to a missing one":           w.do(t, ownerKey, "POST", "/v1/tenants/"+tid+"/subject-mappings", map[string]any{"issuer": missing, "subject": "x", "service_account": account.ID}),
			"a mapping that is deleted":            w.do(t, ownerKey, "DELETE", "/v1/tenants/"+tid+"/subject-mappings/"+missing, nil),
			"a platform conflict":                  w.do(t, w.plat, "POST", "/v1/platform-issuers", uniqueIssuer(map[string]any{"tenant_claim": "org", "name": p.Name})),
			"a removal from a missing list":        w.do(t, w.plat, "DELETE", "/v1/platform-issuers/"+missing+"/tenants/"+ptid, nil),
			"a removal of a missing tenant":        w.do(t, w.plat, "DELETE", "/v1/platform-issuers/"+p.ID+"/tenants/"+missing, nil),
			"a removal that is not there":          w.do(t, w.plat, "DELETE", "/v1/platform-issuers/"+p.ID+"/tenants/"+ptid, nil),
			"a tenant key on a platform operation": w.do(t, w.ka, "POST", "/v1/platform-issuers", uniqueIssuer(map[string]any{"tenant_claim": "org"})),
		} {
			if r.Status < 400 {
				t.Errorf("%s: status %d", name, r.Status)
			}
			if rows := newRows(t, api, seen); len(rows) != 0 {
				t.Errorf("%s wrote audit rows: %+v", name, rows)
			}
		}
		// Reads write nothing.
		for _, p := range []struct{ key, path string }{
			{w.org.AdminKey, base}, {w.org.AdminKey, base + "/" + first.ID},
			{ownerKey, "/v1/tenants/" + tid + "/subject-mappings"}, {ownerKey, "/v1/tenants/" + tid + "/token-issuers"}, {ownerKey, "/v1/tenants/" + tid + "/platform-issuers"},
		} {
			if r := w.do(t, p.key, "GET", p.path, nil); r.Status != 200 {
				t.Errorf("GET %s: %d", p.path, r.Status)
			}
		}
		for _, p := range []string{"/v1/platform-issuers", "/v1/platform-issuers/" + p.ID, "/v1/platform-issuers/" + p.ID + "/tenants"} {
			if r := w.do(t, w.plat, "GET", p, nil); r.Status != 200 {
				t.Errorf("GET %s: %d", p, r.Status)
			}
		}
		if rows := newRows(t, api, seen); len(rows) != 0 {
			t.Errorf("a read wrote audit rows: %+v", rows)
		}
	})

	t.Run("an audit record that cannot be written leaves the tables as they were", func(t *testing.T) {
		ti := decodeInto[adminapi.OrganizationIssuer](t, w.do(t, w.org.AdminKey, "POST", base, uniqueIssuer(nil)), 201)
		m := decodeInto[adminapi.SubjectMapping](t, w.do(t, ownerKey, "POST", "/v1/tenants/"+tid+"/subject-mappings", map[string]any{"issuer": ti.ID, "subject": "x", "service_account": account.ID}), 201)
		p := decodeInto[adminapi.PlatformIssuer](t, w.do(t, w.plat, "POST", "/v1/platform-issuers", uniqueIssuer(map[string]any{"tenant_claim": "org"})), 201)
		api.SeedPlatformIssuerTenant(t, p.ID, w.b.ID)
		calls := map[string]func() *apitest.Response{
			"createOrganizationIssuer": func() *apitest.Response {
				return w.do(t, w.org.AdminKey, "POST", base, uniqueIssuer(nil))
			},
			"updateOrganizationIssuer": func() *apitest.Response {
				return w.do(t, w.org.AdminKey, "PATCH", base+"/"+ti.ID, map[string]any{"description": "changed"})
			},
			"deleteOrganizationIssuer": func() *apitest.Response {
				return w.do(t, w.org.AdminKey, "DELETE", base+"/"+ti.ID, nil)
			},
			"createSubjectMapping": func() *apitest.Response {
				return w.do(t, ownerKey, "POST", "/v1/tenants/"+tid+"/subject-mappings", map[string]any{"issuer": ti.ID, "subject": "y", "service_account": account.ID})
			},
			"deleteSubjectMapping": func() *apitest.Response {
				return w.do(t, ownerKey, "DELETE", "/v1/tenants/"+tid+"/subject-mappings/"+m.ID, nil)
			},
			"createPlatformIssuer": func() *apitest.Response {
				return w.do(t, w.plat, "POST", "/v1/platform-issuers", uniqueIssuer(map[string]any{"tenant_claim": "org"}))
			},
			"updatePlatformIssuer": func() *apitest.Response {
				return w.do(t, w.plat, "PATCH", "/v1/platform-issuers/"+p.ID, map[string]any{"description": "changed"})
			},
			"deletePlatformIssuer": func() *apitest.Response { return w.do(t, w.plat, "DELETE", "/v1/platform-issuers/"+p.ID, nil) },
			"deletePlatformIssuerTenant": func() *apitest.Response {
				return w.do(t, w.plat, "DELETE", "/v1/platform-issuers/"+p.ID+"/tenants/"+w.b.ID, nil)
			},
		}
		for _, op := range adminapi.Operations {
			if issuerMutations[op.ID] && calls[op.ID] == nil {
				t.Errorf("the operation %s has no call here", op.ID)
			}
		}
		super := api.Super(t)
		for _, q := range []string{
			`CREATE FUNCTION pandokos.zz_fail_issuers() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'audit is down'; END $$`,
			`CREATE TRIGGER a_fail BEFORE INSERT ON pandokos.audit_event FOR EACH ROW EXECUTE FUNCTION pandokos.zz_fail_issuers()`,
			`CREATE TRIGGER a_fail BEFORE INSERT ON pandokos.platform_audit_event FOR EACH ROW EXECUTE FUNCTION pandokos.zz_fail_issuers()`,
			`CREATE TRIGGER a_fail BEFORE INSERT ON pandokos.organization_audit_event FOR EACH ROW EXECUTE FUNCTION pandokos.zz_fail_issuers()`,
		} {
			if _, err := super.Exec(ctx(t), q); err != nil {
				t.Fatal(err)
			}
		}
		for op, call := range calls {
			before := api.Snapshot(t)
			r := call()
			p := expect(t, r, 500, adminapi.ProblemCodeInternal)
			if strings.Contains(string(r.Body), "audit is down") || p.Detail != "Internal error." {
				t.Errorf("%s: the failure leaks: %s", op, r.Body)
			}
			if api.Snapshot(t) != before {
				t.Errorf("%s: a table changed although the audit record could not be written", op)
			}
		}
		for _, q := range []string{`DROP TRIGGER a_fail ON pandokos.audit_event`, `DROP TRIGGER a_fail ON pandokos.platform_audit_event`, `DROP TRIGGER a_fail ON pandokos.organization_audit_event`} {
			if _, err := super.Exec(ctx(t), q); err != nil {
				t.Fatal(err)
			}
		}
		for _, op := range []string{"createOrganizationIssuer", "deleteSubjectMapping"} {
			if r := calls[op](); r.Status != 200 && r.Status != 201 {
				t.Errorf("%s after the trigger is gone: %d %s", op, r.Status, r.Body)
			}
		}
	})

	t.Run("no row holds anything a registration could not publish", func(t *testing.T) {
		for _, r := range auditRows(t, api) {
			if !strings.HasPrefix(r.Action, "organization_issuer.") && !strings.HasPrefix(r.Action, "subject_mapping.") && !strings.HasPrefix(r.Action, "platform_issuer.") {
				continue
			}
			text := fmt.Sprintf("%+v", r)
			for _, secret := range api.Secrets() {
				if strings.Contains(text, secret) {
					t.Errorf("the row of %s holds a key", r.Action)
				}
			}
		}
	})
}
