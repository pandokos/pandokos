package gwadmin_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/test/apitest"
)

// TestLimitAudit is T-677: each of the six actions writes one row in the right log, in the
// transaction of the change, with the actor, the resource and the detail of section 5.12; a change
// that is refused writes none, and one whose audit row cannot be written changes nothing.
func TestLimitAudit(t *testing.T) {
	t.Parallel()
	w := newLW(t)
	api := w.api
	platID, platName, platKey := api.PlatformActor(t)
	admin := *me(t, api, w.ka)
	seen := seenIDs(t, api)
	tid := w.a.ID
	orgID := api.TenantsOrganization(t).ID
	rid := func(r *apitest.Response) string { return r.Header.Get("X-Pandokos-Request-Id") }

	one := func(t *testing.T, step string, r *apitest.Response, status int, log, action, resourceType, resourceID string) auditRow {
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
			want.ActorType, want.ActorID, want.ActorName, want.KeyID = "platform", platID, platName, platKey
		} else {
			want.TenantID, want.ActorType, want.ActorID, want.ActorName, want.KeyID = tid, "service_account", admin.ID, admin.Name, admin.KeyID
		}
		got := row
		got.ID, got.Detail, got.Reason = "", nil, ""
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: row\n got %+v\nwant %+v", step, got, want)
		}
		return row
	}
	// pair is a ceiling of the platform on an organization: one row in the platform's log and the same row in the log of the organization.
	pair := func(t *testing.T, step string, r *apitest.Response, status int, action, resourceID string) auditRow {
		t.Helper()
		if r.Status != status {
			t.Fatalf("%s: status %d, want %d\n%s", step, r.Status, status, r.Body)
		}
		rows := newRows(t, api, seen)
		if len(rows) != 2 || rows[0].Log != "organization" || rows[1].Log != "platform" {
			t.Fatalf("%s: %d audit rows, want one in the log of the organization and one in the platform's: %+v", step, len(rows), rows)
		}
		for _, row := range rows {
			want := auditRow{Log: row.Log, ActorType: "platform", ActorID: platID, ActorName: platName, KeyID: platKey, Action: action, ResourceType: "platform_limit", ResourceID: resourceID, Outcome: "success", RequestID: rid(r)}
			if row.Log == "organization" {
				want.TenantID = orgID
			}
			got := row
			got.ID, got.Detail, got.Reason = "", nil, ""
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s: row\n got %+v\nwant %+v", step, got, want)
			}
		}
		if !reflect.DeepEqual(rows[0].Detail, rows[1].Detail) {
			t.Errorf("%s: the two logs differ in detail: %v / %v", step, rows[0].Detail, rows[1].Detail)
		}
		return rows[1]
	}
	has := func(t *testing.T, step string, d map[string]any, want map[string]any) {
		t.Helper()
		for k, v := range want {
			if !reflect.DeepEqual(d[k], v) {
				t.Errorf("%s: detail[%s] = %#v, want %#v (%v)", step, k, d[k], v, d)
			}
		}
	}
	nothing := func(t *testing.T, step string, d map[string]any, keys ...string) {
		t.Helper()
		for _, k := range keys {
			if _, ok := d[k]; ok {
				t.Errorf("%s: detail names %s, which did not change: %v", step, k, d)
			}
		}
	}

	var rule adminapi.LimitRule
	t.Run("limit.create", func(t *testing.T) {
		r := w.do(t, w.ka, "POST", w.baseA, map[string]any{"metric": "cost_per_month", "amount": "250.50", "currency": "EUR", "enforce": false, "thresholds": []int{100, 80},
			"subject_kind": "service_account", "subject_id": w.saA.ID, "provider": w.cat.Provider.Name, "model": w.cat.All.Name})
		rule = decodeInto[adminapi.LimitRule](t, r, 201)
		row := one(t, "createLimit", r, 201, "tenant", "limit.create", "limit_rule", rule.ID)
		has(t, "createLimit", row.Detail, map[string]any{"subject_kind": "service_account", "subject_id": w.saA.ID, "provider": w.cat.Provider.Name, "model": w.cat.All.Name,
			"metric": "cost_per_month", "amount": "250.5", "currency": "EUR", "enforce": false, "thresholds": []any{float64(80), float64(100)}})
	})
	t.Run("limit.update", func(t *testing.T) {
		path := w.baseA + "/" + rule.ID
		r := w.do(t, w.ka, "PATCH", path, map[string]any{"amount": "300", "enforce": true, "thresholds": []int{}})
		row := one(t, "updateLimit", r, 200, "tenant", "limit.update", "limit_rule", rule.ID)
		has(t, "updateLimit", row.Detail, map[string]any{
			"subject_kind": "service_account", "metric": "cost_per_month",
			"amount": map[string]any{"from": "250.5", "to": "300"}, "enforce": map[string]any{"from": false, "to": true},
			"thresholds": map[string]any{"from": []any{float64(80), float64(100)}, "to": []any{}},
		})
		// Only what changed is named.
		r = w.do(t, w.ka, "PATCH", path, map[string]any{"amount": "300", "enforce": false, "thresholds": []int{70}})
		row = one(t, "updateLimit (two members change)", r, 200, "tenant", "limit.update", "limit_rule", rule.ID)
		nothing(t, "updateLimit (two members change)", row.Detail, "amount", "limit")
		has(t, "updateLimit (two members change)", row.Detail, map[string]any{"enforce": map[string]any{"from": true, "to": false}})
		// An update that changes nothing writes nothing.
		r = w.do(t, w.ka, "PATCH", path, map[string]any{"amount": "300", "enforce": false, "thresholds": []int{70}})
		if r.Status != 200 || len(newRows(t, api, seen)) != 0 {
			t.Errorf("an update that changes nothing: %d, wrote rows", r.Status)
		}
	})
	t.Run("limit.delete", func(t *testing.T) {
		r := w.do(t, w.ka, "DELETE", w.baseA+"/"+rule.ID, nil)
		row := one(t, "deleteLimit", r, 200, "tenant", "limit.delete", "limit_rule", rule.ID)
		has(t, "deleteLimit", row.Detail, map[string]any{"metric": "cost_per_month", "amount": "300", "currency": "EUR", "enforce": false, "subject_id": w.saA.ID})
	})

	var plat adminapi.PlatformLimit
	t.Run("platform_limit.create, update and delete", func(t *testing.T) {
		r := w.do(t, w.plat, "POST", "/v1/platform-limits", map[string]any{"organization": orgID, "metric": "tokens_per_day", "limit": 1000, "provider": w.cat.Provider.Name})
		plat = decodeInto[adminapi.PlatformLimit](t, r, 201)
		row := pair(t, "createPlatformLimit", r, 201, "platform_limit.create", plat.ID)
		has(t, "createPlatformLimit", row.Detail, map[string]any{"organization_id": orgID, "metric": "tokens_per_day", "provider": w.cat.Provider.Name, "enforce": true})
		if !containsValue(row.Detail, "1000") && row.Detail["limit"] != float64(1000) {
			t.Errorf("createPlatformLimit: the detail does not hold the limit: %v", row.Detail)
		}
		// A default names no organization, and only the platform's log holds it.
		r = w.do(t, w.plat, "POST", "/v1/platform-limits", map[string]any{"metric": "requests_per_minute", "limit": 900})
		def := decodeInto[adminapi.PlatformLimit](t, r, 201)
		row = one(t, "createPlatformLimit (default)", r, 201, "platform", "platform_limit.create", "platform_limit", def.ID)
		if v, ok := row.Detail["organization_id"]; ok && v != "" && v != nil {
			t.Errorf("a default names the organization %v", v)
		}

		r = w.do(t, w.plat, "PATCH", "/v1/platform-limits/"+plat.ID, map[string]any{"limit": 2000})
		row = pair(t, "updatePlatformLimit", r, 200, "platform_limit.update", plat.ID)
		has(t, "updatePlatformLimit", row.Detail, map[string]any{"organization_id": orgID, "metric": "tokens_per_day", "limit": map[string]any{"from": float64(1000), "to": float64(2000)}})
		nothing(t, "updatePlatformLimit", row.Detail, "enforce", "thresholds")
		r = w.do(t, w.plat, "PATCH", "/v1/platform-limits/"+plat.ID, map[string]any{"limit": 2000})
		if r.Status != 200 || len(newRows(t, api, seen)) != 0 {
			t.Errorf("a platform update that changes nothing: %d, wrote rows", r.Status)
		}

		r = w.do(t, w.plat, "DELETE", "/v1/platform-limits/"+plat.ID, nil)
		row = pair(t, "deletePlatformLimit", r, 200, "platform_limit.delete", plat.ID)
		has(t, "deletePlatformLimit", row.Detail, map[string]any{"organization_id": orgID, "metric": "tokens_per_day"})
		w.do(t, w.plat, "DELETE", "/v1/platform-limits/"+def.ID, nil)
		newRows(t, api, seen)
	})

	t.Run("organization_limit.create, update and delete, and the time zone", func(t *testing.T) {
		org := api.TenantsOrganization(t)
		// A ceiling of the organization on one tenant is in the organization's log and in the tenant's; one for every tenant is in the organization's alone.
		both := func(step string, r *apitest.Response, status int, action, id string) {
			t.Helper()
			if r.Status != status {
				t.Fatalf("%s: status %d, want %d\n%s", step, r.Status, status, r.Body)
			}
			rows := newRows(t, api, seen)
			if len(rows) != 2 || rows[0].Log != "organization" || rows[1].Log != "tenant" || rows[0].TenantID != org.ID || rows[1].TenantID != tid {
				t.Fatalf("%s: want one row in the log of the organization and one in the tenant's: %+v", step, rows)
			}
			for _, row := range rows {
				if row.Action != action || row.ResourceType != "organization_limit" || row.ResourceID != id || row.Outcome != "success" || row.RequestID != rid(r) {
					t.Errorf("%s: row %+v", step, row)
				}
			}
			if rows[0].ActorID != rows[1].ActorID || rows[0].ActorType == "platform" {
				t.Errorf("%s: the actor is %s %s and %s", step, rows[0].ActorType, rows[0].ActorID, rows[1].ActorID)
			}
		}
		r := org.Do(t, "POST", "/limits", map[string]any{"tenant": tid, "metric": "tokens_per_day", "limit": 500, "provider": w.cat.Provider.Name}, nil)
		ol := decodeInto[adminapi.OrganizationLimit](t, r, 201)
		both("createOrganizationLimit", r, 201, "organization_limit.create", ol.ID)
		both("updateOrganizationLimit", org.Do(t, "PATCH", "/limits/"+ol.ID, map[string]any{"limit": 600}, nil), 200, "organization_limit.update", ol.ID)
		if r := org.Do(t, "PATCH", "/limits/"+ol.ID, map[string]any{"limit": 600}, nil); r.Status != 200 || len(newRows(t, api, seen)) != 0 {
			t.Errorf("an update that changes nothing: %d, wrote rows", r.Status)
		}
		both("deleteOrganizationLimit", org.Do(t, "DELETE", "/limits/"+ol.ID, nil, nil), 200, "organization_limit.delete", ol.ID)

		r = org.Do(t, "POST", "/limits", map[string]any{"metric": "tokens_per_day", "limit": 700, "provider": w.cat.Provider.Name}, nil)
		all := decodeInto[adminapi.OrganizationLimit](t, r, 201)
		rows := newRows(t, api, seen)
		if len(rows) != 1 || rows[0].Log != "organization" || rows[0].TenantID != org.ID || rows[0].Action != "organization_limit.create" {
			t.Errorf("a ceiling for every tenant: %+v", rows)
		}
		org.Do(t, "DELETE", "/limits/"+all.ID, nil, nil)
		newRows(t, api, seen)

		// The time zone is the platform's to set, and is in the platform's log and the organization's.
		r = w.do(t, w.plat, "PUT", "/v1/organizations/"+org.ID+"/limit-time-zone", map[string]any{"time_zone": "Europe/Rome"})
		if r.Status != 200 {
			t.Fatalf("setOrganizationLimitTimeZone: %d %s", r.Status, r.Body)
		}
		rows = newRows(t, api, seen)
		if len(rows) != 2 || rows[0].Log != "organization" || rows[1].Log != "platform" || rows[0].TenantID != org.ID {
			t.Fatalf("setOrganizationLimitTimeZone: %+v", rows)
		}
		for _, row := range rows {
			if row.Action != "organization_limit_time_zone.set" || row.ActorType != "platform" || row.RequestID != rid(r) {
				t.Errorf("setOrganizationLimitTimeZone: row %+v", row)
			}
		}
		if r := w.do(t, w.plat, "PUT", "/v1/organizations/"+org.ID+"/limit-time-zone", map[string]any{"time_zone": "Europe/Rome"}); r.Status != 200 || len(newRows(t, api, seen)) != 0 {
			t.Errorf("a time zone that does not change: %d, wrote rows", r.Status)
		}
		w.do(t, w.plat, "PUT", "/v1/organizations/"+org.ID+"/limit-time-zone", map[string]any{"time_zone": "UTC"})
		newRows(t, api, seen)
	})

	t.Run("a change that is refused writes no row", func(t *testing.T) {
		first := w.create(t, map[string]any{"metric": "tokens_per_month", "limit": 5})
		pl := decodeInto[adminapi.PlatformLimit](t, w.do(t, w.plat, "POST", "/v1/platform-limits", map[string]any{"metric": "tokens_per_month", "limit": 5}), 201)
		newRows(t, api, seen)
		missing := "0192f0f0-0000-7000-8000-0000000000ee"
		for name, r := range map[string]*apitest.Response{
			"a conflict":                      w.do(t, w.ka, "POST", w.baseA, map[string]any{"metric": "tokens_per_month", "limit": 6}),
			"an invalid body":                 w.do(t, w.ka, "POST", w.baseA, map[string]any{"metric": "tokens_per_month", "limit": 0, "provider": w.cat.Provider.Name}),
			"a subject that is not there":     w.do(t, w.ka, "POST", w.baseA, map[string]any{"metric": "requests_per_day", "limit": 1, "subject_kind": "key", "subject_id": "tnosuchkeyid000000"}),
			"an update of a missing one":      w.do(t, w.ka, "PATCH", w.baseA+"/"+missing, map[string]any{"limit": 1}),
			"an invalid update":               w.do(t, w.ka, "PATCH", w.baseA+"/"+first.ID, map[string]any{"amount": "5"}),
			"a delete of a missing one":       w.do(t, w.ka, "DELETE", w.baseA+"/"+missing, nil),
			"another tenant's key":            w.do(t, w.kb, "DELETE", w.baseA+"/"+first.ID, nil),
			"a platform conflict":             w.do(t, w.plat, "POST", "/v1/platform-limits", map[string]any{"metric": "tokens_per_month", "limit": 9}),
			"a platform missing organization": w.do(t, w.plat, "POST", "/v1/platform-limits", map[string]any{"organization": missing, "metric": "tokens_per_month", "limit": 9}),
			"a platform update of none":       w.do(t, w.plat, "PATCH", "/v1/platform-limits/"+missing, map[string]any{"limit": 1}),
			"a tenant key on a platform":      w.do(t, w.ka, "POST", "/v1/platform-limits", map[string]any{"metric": "tokens_per_day", "limit": 1}),
			"a platform key on a tenant":      w.do(t, w.plat, "POST", w.baseA, map[string]any{"metric": "tokens_per_day", "limit": 1}),
		} {
			if r.Status < 400 {
				t.Errorf("%s: status %d", name, r.Status)
			}
			if rows := newRows(t, api, seen); len(rows) != 0 {
				t.Errorf("%s wrote audit rows: %+v", name, rows)
			}
		}
		for _, p := range []string{w.baseA, w.baseA + "/" + first.ID, "/v1/tenants/" + tid + "/organization-limits", "/v1/tenants/" + tid + "/limit-events"} {
			if r := w.do(t, w.ka, "GET", p, nil); r.Status != 200 {
				t.Errorf("GET %s: %d", p, r.Status)
			}
		}
		for _, p := range []string{"/v1/platform-limits", "/v1/platform-limits/" + pl.ID} {
			if r := w.do(t, w.plat, "GET", p, nil); r.Status != 200 {
				t.Errorf("GET %s: %d", p, r.Status)
			}
		}
		if rows := newRows(t, api, seen); len(rows) != 0 {
			t.Errorf("a read wrote audit rows: %+v", rows)
		}
	})

	t.Run("an audit record that cannot be written leaves the tables as they were", func(t *testing.T) {
		keep := w.create(t, map[string]any{"metric": "requests_per_month", "limit": 8})
		pk := decodeInto[adminapi.PlatformLimit](t, w.do(t, w.plat, "POST", "/v1/platform-limits", map[string]any{"metric": "requests_per_month", "limit": 8}), 201)
		org := api.TenantsOrganization(t)
		olTenant := decodeInto[adminapi.OrganizationLimit](t, org.Do(t, "POST", "/limits", map[string]any{"tenant": tid, "metric": "requests_per_month", "limit": 8}, nil), 201)
		olAll := decodeInto[adminapi.OrganizationLimit](t, org.Do(t, "POST", "/limits", map[string]any{"metric": "requests_per_month", "limit": 8}, nil), 201)
		po := decodeInto[adminapi.PlatformLimit](t, w.do(t, w.plat, "POST", "/v1/platform-limits", map[string]any{"organization": org.ID, "metric": "requests_per_month", "limit": 8}), 201)
		newRows(t, api, seen)
		super := api.Super(t)
		for _, q := range []string{
			`CREATE FUNCTION pandokos.zz_fail_limits() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'audit is down'; END $$`,
			`CREATE TRIGGER a_fail BEFORE INSERT ON pandokos.audit_event FOR EACH ROW EXECUTE FUNCTION pandokos.zz_fail_limits()`,
			`CREATE TRIGGER a_fail BEFORE INSERT ON pandokos.platform_audit_event FOR EACH ROW EXECUTE FUNCTION pandokos.zz_fail_limits()`,
		} {
			if _, err := super.Exec(ctx(t), q); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
		}
		setZone := func() *apitest.Response {
			return w.do(t, w.plat, "PUT", "/v1/organizations/"+org.ID+"/limit-time-zone", map[string]any{"time_zone": "Asia/Tokyo"})
		}
		// The platform's log and the tenant's fail: the ceilings of a tenant and of the platform, and the time zone.
		pass1 := map[string]func() *apitest.Response{
			"createLimit": func() *apitest.Response {
				return w.do(t, w.ka, "POST", w.baseA, map[string]any{"metric": "tokens_per_day", "limit": 3})
			},
			"updateLimit": func() *apitest.Response {
				return w.do(t, w.ka, "PATCH", w.baseA+"/"+keep.ID, map[string]any{"limit": 99})
			},
			"deleteLimit": func() *apitest.Response { return w.do(t, w.ka, "DELETE", w.baseA+"/"+keep.ID, nil) },
			"createPlatformLimit": func() *apitest.Response {
				return w.do(t, w.plat, "POST", "/v1/platform-limits", map[string]any{"metric": "tokens_per_day", "limit": 3})
			},
			"updatePlatformLimit": func() *apitest.Response {
				return w.do(t, w.plat, "PATCH", "/v1/platform-limits/"+pk.ID, map[string]any{"limit": 99})
			},
			"deletePlatformLimit": func() *apitest.Response { return w.do(t, w.plat, "DELETE", "/v1/platform-limits/"+pk.ID, nil) },
			"createOrganizationLimit": func() *apitest.Response {
				return org.Do(t, "POST", "/limits", map[string]any{"tenant": tid, "metric": "tokens_per_day", "limit": 3}, nil)
			},
			"updateOrganizationLimit": func() *apitest.Response {
				return org.Do(t, "PATCH", "/limits/"+olTenant.ID, map[string]any{"limit": 99}, nil)
			},
			"deleteOrganizationLimit":      func() *apitest.Response { return org.Do(t, "DELETE", "/limits/"+olTenant.ID, nil, nil) },
			"setOrganizationLimitTimeZone": setZone,
		}
		// The log of the organization fails: a ceiling that names an organization and one of the organization for every tenant
		// (no row in a tenant's log) are in it first.
		pass2 := map[string]func() *apitest.Response{
			"createPlatformLimit (organization)": func() *apitest.Response {
				return w.do(t, w.plat, "POST", "/v1/platform-limits", map[string]any{"organization": org.ID, "metric": "tokens_per_day", "limit": 3})
			},
			"updatePlatformLimit (organization)": func() *apitest.Response {
				return w.do(t, w.plat, "PATCH", "/v1/platform-limits/"+po.ID, map[string]any{"limit": 99})
			},
			"deletePlatformLimit (organization)": func() *apitest.Response { return w.do(t, w.plat, "DELETE", "/v1/platform-limits/"+po.ID, nil) },
			"createOrganizationLimit (every tenant)": func() *apitest.Response {
				return org.Do(t, "POST", "/limits", map[string]any{"metric": "tokens_per_day", "limit": 3}, nil)
			},
			"updateOrganizationLimit (every tenant)": func() *apitest.Response {
				return org.Do(t, "PATCH", "/limits/"+olAll.ID, map[string]any{"limit": 99}, nil)
			},
			"deleteOrganizationLimit (every tenant)": func() *apitest.Response { return org.Do(t, "DELETE", "/limits/"+olAll.ID, nil, nil) },
			"createOrganizationLimit (a tenant)": func() *apitest.Response {
				return org.Do(t, "POST", "/limits", map[string]any{"tenant": tid, "metric": "tokens_per_day", "limit": 3}, nil)
			},
			"setOrganizationLimitTimeZone": setZone,
		}
		failing := func(calls map[string]func() *apitest.Response) {
			t.Helper()
			for op, call := range calls {
				before := api.Snapshot(t)
				resp := call()
				p := expect(t, resp, 500, adminapi.ProblemCodeInternal)
				if strings.Contains(string(resp.Body), "audit is down") || p.Detail != "Internal error." {
					t.Errorf("%s: the failure leaks: %s", op, resp.Body)
				}
				if after := api.Snapshot(t); after != before {
					t.Errorf("%s: a table changed although the audit record could not be written", op)
				}
			}
		}
		failing(pass1)
		for _, q := range []string{`DROP TRIGGER a_fail ON pandokos.audit_event`, `DROP TRIGGER a_fail ON pandokos.platform_audit_event`,
			`CREATE TRIGGER a_fail BEFORE INSERT ON pandokos.organization_audit_event FOR EACH ROW EXECUTE FUNCTION pandokos.zz_fail_limits()`} {
			if _, err := super.Exec(ctx(t), q); err != nil {
				t.Fatal(err)
			}
		}
		failing(pass2)
		if _, err := super.Exec(ctx(t), `DROP TRIGGER a_fail ON pandokos.organization_audit_event`); err != nil {
			t.Fatal(err)
		}
		if r := w.do(t, w.ka, "PATCH", w.baseA+"/"+keep.ID, map[string]any{"limit": 99}); r.Status != 200 {
			t.Errorf("the same update once the trigger is gone: %d %s", r.Status, r.Body)
		}
	})
}

// TestLimitPermissions is T-678: each of the twelve operations needs its permission: it is refused to
// the role inference, to a key scoped without it, to a platform key on a tenant route and to a tenant
// key on a platform route.
func TestLimitPermissions(t *testing.T) {
	t.Parallel()
	w := newLW(t)
	rule := w.create(t, map[string]any{"metric": "requests_per_day", "limit": 5})
	pl := decodeInto[adminapi.PlatformLimit](t, w.do(t, w.plat, "POST", "/v1/platform-limits", map[string]any{"organization": w.api.TenantsOrganization(t).ID, "metric": "requests_per_day", "limit": 5}), 201)

	type op struct {
		id, method, path string
		body             map[string]any
		perm             string
		platform         bool
	}
	base := "/v1/tenants/" + w.a.ID
	ops := []op{
		{"listLimits", "GET", base + "/limits", nil, "limit:read", false},
		{"createLimit", "POST", base + "/limits", map[string]any{"metric": "tokens_per_day", "limit": 1}, "limit:write", false},
		{"getLimit", "GET", base + "/limits/" + rule.ID, nil, "limit:read", false},
		{"updateLimit", "PATCH", base + "/limits/" + rule.ID, map[string]any{"limit": 7}, "limit:write", false},
		{"deleteLimit", "DELETE", base + "/limits/" + rule.ID, nil, "limit:delete", false},
		{"listTenantOrganizationLimits", "GET", base + "/organization-limits", nil, "limit:read", false},
		{"getLimitUsage", "GET", base + "/limits/" + rule.ID + "/usage", nil, "usage:read", false}, // sprint 6.2
		{"listLimitEvents", "GET", base + "/limit-events", nil, "limit:read", false},
		{"listPlatformLimits", "GET", "/v1/platform-limits", nil, "platform_limit:read", true},
		{"createPlatformLimit", "POST", "/v1/platform-limits", map[string]any{"metric": "tokens_per_day", "limit": 1}, "platform_limit:write", true},
		{"getPlatformLimit", "GET", "/v1/platform-limits/" + pl.ID, nil, "platform_limit:read", true},
		{"updatePlatformLimit", "PATCH", "/v1/platform-limits/" + pl.ID, map[string]any{"limit": 7}, "platform_limit:write", true},
		{"deletePlatformLimit", "DELETE", "/v1/platform-limits/" + pl.ID, nil, "platform_limit:delete", true},
	}
	// The operations of an organization and of the platform on it: no tenant key and no platform key reaches the ones of an
	// organization, and no tenant key the ones of the platform.
	orgPath := "/v1/organizations/" + w.api.TenantsOrganization(t).ID
	orgOps := []op{
		{"listOrganizationLimits", "GET", orgPath + "/limits", nil, "organization_limit:read", false},
		{"createOrganizationLimit", "POST", orgPath + "/limits", map[string]any{"metric": "tokens_per_day", "limit": 1}, "organization_limit:write", false},
		{"getOrganizationLimit", "GET", orgPath + "/limits/" + pl.ID, nil, "organization_limit:read", false},
		{"updateOrganizationLimit", "PATCH", orgPath + "/limits/" + pl.ID, map[string]any{"limit": 7}, "organization_limit:write", false},
		{"deleteOrganizationLimit", "DELETE", orgPath + "/limits/" + pl.ID, nil, "organization_limit:delete", false},
		{"listOrganizationPlatformLimits", "GET", orgPath + "/platform-limits", nil, "organization_limit:read", false},
	}
	ops = append(ops,
		op{"getOrganizationLimitTimeZone", "GET", orgPath + "/limit-time-zone", nil, "platform_limit:read", true},
		op{"setOrganizationLimitTimeZone", "PUT", orgPath + "/limit-time-zone", map[string]any{"time_zone": "UTC"}, "platform_limit:write", true},
	)
	for _, o := range orgOps {
		for _, key := range []string{w.plat, w.ka} {
			expect(t, w.do(t, key, o.method, o.path, o.body), 403, adminapi.ProblemCodeForbidden)
		}
	}
	// Every operation of the document is here.
	byID := map[string]bool{}
	for _, o := range append(append([]op{}, ops...), orgOps...) {
		byID[o.id] = true
	}
	for _, o := range adminapi.Operations {
		if (strings.Contains(o.Path, "limit")) && !byID[o.ID] {
			t.Errorf("the operation %s is not in the table of this test", o.ID)
		}
	}
	for _, o := range append(append([]op{}, ops...), orgOps...) {
		spec := ""
		for _, s := range adminapi.Operations {
			if s.ID == o.id {
				spec = s.Permission
			}
		}
		if spec != o.perm {
			t.Errorf("%s declares %q, the design says %q", o.id, spec, o.perm)
		}
	}

	// A key of a service account with the role inference, and keys scoped to everything but the permission.
	inference := decodeInto[adminapi.ServiceAccount](t, w.do(t, w.ka, "POST", base+"/service-accounts", map[string]any{"name": "inference-only", "roles": []string{"inference"}}), 201)
	infKey := decodeInto[adminapi.VirtualKeyCreated](t, w.do(t, w.ka, "POST", base+"/virtual-keys", map[string]any{"service_account_id": inference.ID}), 201)
	admin2 := decodeInto[adminapi.ServiceAccount](t, w.do(t, w.ka, "POST", base+"/service-accounts", map[string]any{"name": "scoped-admin", "roles": []string{"tenant-admin"}}), 201)
	scopedKey := func(perms ...string) string {
		k := decodeInto[adminapi.VirtualKeyCreated](t, w.do(t, w.ka, "POST", base+"/virtual-keys", map[string]any{"service_account_id": admin2.ID, "scopes": perms}), 201)
		return k.Secret
	}
	allTenant := []string{"limit:read", "limit:write", "limit:delete", "usage:read", "service_account:read", "virtual_key:read"}
	for _, o := range ops {
		do := func(key string) *apitest.Response { return w.do(t, key, o.method, o.path, o.body) }
		if o.platform {
			expect(t, do(w.ka), 403, adminapi.ProblemCodeForbidden) // a tenant key on a platform route
			expect(t, do(infKey.Secret), 403, adminapi.ProblemCodeForbidden)
			continue
		}
		expect(t, do(w.plat), 403, adminapi.ProblemCodeForbidden) // a platform key on a tenant route
		expect(t, do(infKey.Secret), 403, adminapi.ProblemCodeForbidden)
		var without []string
		for _, p := range allTenant {
			if p != o.perm {
				without = append(without, p)
			}
		}
		expect(t, do(scopedKey(without...)), 403, adminapi.ProblemCodeForbidden)
	}
	// The permission itself is enough, and no more: a key scoped to it alone does the operation.
	for _, o := range ops {
		if o.platform {
			continue
		}
		key := scopedKey(o.perm)
		r := w.do(t, key, o.method, o.path, o.body)
		if r.Status == 403 {
			t.Errorf("%s: refused to a key scoped to %s: %s", o.id, o.perm, r.Body)
		}
	}
	// A suspended tenant cannot be administered.
	if _, err := w.api.SuspendTenant(t, w.plat, w.b.ID); err != nil {
		t.Fatal(err)
	}
	expect(t, w.do(t, w.kb, "GET", "/v1/tenants/"+w.b.ID+"/limits", nil), 403, adminapi.ProblemCodeTenantSuspended)
	expect(t, w.do(t, w.kb, "POST", "/v1/tenants/"+w.b.ID+"/limits", map[string]any{"metric": "tokens_per_day", "limit": 1}), 403, adminapi.ProblemCodeTenantSuspended)
}
