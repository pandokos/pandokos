package admin_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/test/apitest"
)

// TestOrganizationSupportActionIsNotAmbient is the guard of T-1510: the support action of an organization is used
// only when the request names it, in its tenant, by the principal that opened it; no other request gains from it.
func TestOrganizationSupportActionIsNotAmbient(t *testing.T) {
	apitest.Need(t, "C8", "openOrganizationSupportAction")
	api, org := apitest.NewOrganization(t)
	tid, _ := org.Tenant(t, "ambient")
	other, _ := org.Tenant(t, "ambient-other")
	foreign := api.Organization(t, apitest.UniqueName("org"), 5)
	foreignTenant, _ := foreign.Tenant(t, "ambient-foreign")

	open := func(o *apitest.Organization, tenantID string) string {
		act := object(t, "open", o.Do(t, http.MethodPost, "/tenants/"+tenantID+"/support-actions",
			map[string]any{"reason": apitest.Reason("open"), "permissions": []string{"member:read"}}, newIdem()), http.StatusCreated)
		return text(act, "id")
	}
	mine, theirs := open(org, tid), open(foreign, foreignTenant)
	members := "/v1/tenants/" + tid + "/members"

	status(t, "no header", org.Admin.Do(t, http.MethodGet, members, nil, nil), http.StatusForbidden)
	status(t, "the header of the action", org.Admin.Do(t, http.MethodGet, members, nil, http.Header{supportHeader: {mine}}), http.StatusOK)
	status(t, "a header that is not an identifier", org.Admin.Do(t, http.MethodGet, members, nil, http.Header{supportHeader: {"x"}}), http.StatusForbidden)
	status(t, "the action of another organization", org.Admin.Do(t, http.MethodGet, members, nil, http.Header{supportHeader: {theirs}}), http.StatusForbidden)
	status(t, "the action in another tenant of the organization", org.Admin.Do(t, http.MethodGet, "/v1/tenants/"+other+"/members", nil, http.Header{supportHeader: {mine}}), http.StatusForbidden)
	status(t, "another organization's key on the tenant", foreign.Admin.Do(t, http.MethodGet, members, nil, http.Header{supportHeader: {mine}}), http.StatusForbidden)
	status(t, "the platform with the header", api.PlatformCaller().Do(t, http.MethodGet, members, nil, http.Header{supportHeader: {mine}}), http.StatusForbidden)
	status(t, "the tenant's own key with the header", api.Owner(t, tid).Do(t, http.MethodGet, members, nil, http.Header{supportHeader: {theirs}}), http.StatusOK)
	status(t, "another organization's action on a route of an organization", org.Do(t, http.MethodGet, "/tenants/"+tid+"/support-actions/"+theirs, nil, nil), http.StatusNotFound)
	status(t, "close another organization's action", foreign.Do(t, http.MethodPost, "/tenants/"+foreignTenant+"/support-actions/"+mine+"/close", map[string]any{}, nil), http.StatusNotFound)
	status(t, "an organization's action read from the tenant of another", org.Do(t, http.MethodGet, "/tenants/"+other+"/support-actions/"+mine, nil, nil), http.StatusNotFound)

	// What ends or withdraws the right of the actor ends the use of the action, whatever the header says.
	opens := func(c *apitest.Caller, o *apitest.Organization, tenantID string) string {
		return text(object(t, "open", c.Do(t, http.MethodPost, o.Path("/tenants/"+tenantID+"/support-actions"),
			map[string]any{"reason": apitest.Reason("open"), "permissions": []string{"member:read"}}, newIdem()), http.StatusCreated), "id")
	}
	t.Run("another actor of the organization presents the action", func(t *testing.T) {
		_, otherActor := apitest.NewOrganizationServiceAccount(t, org)
		status(t, "the action of the administrator", otherActor.Do(t, http.MethodGet, members, nil, http.Header{supportHeader: {mine}}), http.StatusForbidden)
	})
	t.Run("an expired action", func(t *testing.T) {
		_, actor := apitest.NewOrganizationServiceAccount(t, org)
		id := opens(actor, org, tid)
		status(t, "in force", actor.Do(t, http.MethodGet, members, nil, http.Header{supportHeader: {id}}), http.StatusOK)
		api.DB.ExpireSupportAction(t, id)
		status(t, "expired", actor.Do(t, http.MethodGet, members, nil, http.Header{supportHeader: {id}}), http.StatusForbidden)
	})
	t.Run("the actor loses organization_support:open", func(t *testing.T) {
		acct, actor := apitest.NewOrganizationServiceAccount(t, org)
		id := opens(actor, org, tid)
		status(t, "in force", actor.Do(t, http.MethodGet, members, nil, http.Header{supportHeader: {id}}), http.StatusOK)
		if _, err := api.Super(t).Exec(t.Context(), `UPDATE pandokos.organization_service_account SET roles = '{organization-auditor}' WHERE id = $1::uuid`, acct.ID); err != nil {
			t.Fatal(err)
		}
		status(t, "role removed", actor.Do(t, http.MethodGet, members, nil, http.Header{supportHeader: {id}}), http.StatusForbidden)
	})
	t.Run("the organization is suspended after the opening", func(t *testing.T) {
		o := api.Organization(t, apitest.UniqueName("org"), 5)
		otid, _ := o.Tenant(t, "suspended-org")
		id := opens(o.Admin, o, otid)
		omembers := "/v1/tenants/" + otid + "/members"
		status(t, "in force", o.Admin.Do(t, http.MethodGet, omembers, nil, http.Header{supportHeader: {id}}), http.StatusOK)
		status(t, "suspend", api.PlatformCaller().Do(t, http.MethodPost, "/v1/organizations/"+o.ID+"/suspend", map[string]any{"reason": apitest.Reason("suspend")}, nil), http.StatusOK)
		status(t, "organization suspended", o.Admin.Do(t, http.MethodGet, omembers, nil, http.Header{supportHeader: {id}}), http.StatusForbidden)
	})
	t.Run("the tenant is suspended", func(t *testing.T) {
		o := api.Organization(t, apitest.UniqueName("org"), 5)
		otid, _ := o.Tenant(t, "suspended-tenant")
		id := text(object(t, "open", o.Do(t, http.MethodPost, "/tenants/"+otid+"/support-actions",
			map[string]any{"reason": apitest.Reason("open"), "permissions": []string{"member:read", "member:write"}}, newIdem()), http.StatusCreated), "id")
		omembers := "/v1/tenants/" + otid + "/members"
		if _, err := api.SuspendTenant(t, api.PlatformKey(), otid); err != nil {
			t.Fatal(err)
		}
		status(t, "a change in a suspended tenant", o.Admin.Do(t, http.MethodPost, omembers, map[string]any{"username": apitest.UniqueName("m"), "roles": []string{"read-only"}},
			http.Header{supportHeader: {id}}), http.StatusForbidden, "tenant_suspended")
	})
	t.Run("support.enabled is off", func(t *testing.T) {
		id := opens(org.Admin, org, tid)
		status(t, "in force", org.Admin.Do(t, http.MethodGet, members, nil, http.Header{supportHeader: {id}}), http.StatusOK)
		off := apitest.NewOn(t, api.DB, func(o *admin.Options) { o.Support.Enabled = false })
		status(t, "switched off", (&apitest.Caller{API: off, Key: org.AdminKey}).Do(t, http.MethodGet, members, nil, http.Header{supportHeader: {id}}), http.StatusForbidden)
		status(t, "an opening", (&apitest.Caller{API: off, Key: org.AdminKey}).Do(t, http.MethodPost, org.Path("/tenants/"+tid+"/support-actions"),
			map[string]any{"reason": apitest.Reason("open"), "permissions": []string{"member:read"}}, newIdem()), http.StatusForbidden, "support_disabled")
	})
	t.Run("two openings of one actor meet", func(t *testing.T) {
		_, actor := apitest.NewOrganizationServiceAccount(t, org)
		first := object(t, "open", actor.Do(t, http.MethodPost, org.Path("/tenants/"+tid+"/support-actions"),
			map[string]any{"reason": apitest.Reason("open"), "permissions": []string{"member:read"}}, newIdem()), http.StatusCreated)
		// Another opening of the same actor commits while this one inserts: the second statement meets the unique
		// constraint of the open action and the answer is 409, not 500.
		conn := api.Super(t)
		c := ctx(t)
		tx, err := conn.Begin(c)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(c) }()
		actorID := text(first["actor"].(map[string]any), "id")
		if _, err := tx.Exec(c, `UPDATE pandokos.support_action SET closed_at = now(), closed_by = 'organization', closed_by_id = $2 WHERE id = $1::uuid`, text(first, "id"), actorID); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(c, `INSERT INTO pandokos.support_action (tenant_id, organization_id, actor_type, actor_id, actor_name, key_id, reason, permissions, request_id, expires_at)
			VALUES ($1::uuid, $2::uuid, 'service_account', $3, 'other request', '', 'the other request', '{member:read}', '', now() + interval '1 hour')`, tid, org.ID, actorID); err != nil {
			t.Fatal(err)
		}
		done := make(chan *apitest.Response, 1)
		go func() {
			done <- actor.Do(t, http.MethodPost, org.Path("/tenants/"+tid+"/support-actions"), map[string]any{"reason": apitest.Reason("open"), "permissions": []string{"member:read"}}, newIdem())
		}()
		var r *apitest.Response
		for deadline := time.Now().Add(15 * time.Second); r == nil && time.Now().Before(deadline); {
			var waiting int
			if err := tx.QueryRow(c, "SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'").Scan(&waiting); err != nil {
				t.Fatal(err)
			}
			if waiting > 0 {
				break
			}
			select {
			case r = <-done:
			case <-time.After(50 * time.Millisecond):
			}
		}
		if err := tx.Commit(c); err != nil {
			t.Fatal(err)
		}
		if r == nil {
			select {
			case r = <-done:
			case <-time.After(15 * time.Second):
				t.Fatal("the opening did not finish")
			}
		}
		if r.Status != http.StatusConflict || r.Problem() != "conflict" {
			t.Errorf("an opening that meets another of the same actor: %d %s, want 409 conflict", r.Status, r.Body)
		}
	})
}

// TestOrganizationUserUsesSupportAction is the session twin of the test above: the user of an organization opens an
// action of a tenant of its organization and uses it by naming it in the header, as a key does, and only there.
func TestOrganizationUserUsesSupportAction(t *testing.T) {
	apitest.Need(t, "C8", "openOrganizationSupportAction")
	api, org := apitest.NewOrganization(t)
	tid, _ := org.Tenant(t, "session-support")
	other, _ := org.Tenant(t, "session-support-other")
	foreign := api.Organization(t, apitest.UniqueName("org"), 5)
	foreignTenant, _ := foreign.Tenant(t, "session-support-foreign")

	_, admin := apitest.NewOrganizationUser(t, org)
	_, reader := apitest.NewOrganizationUser(t, org, "organization-auditor")
	members := "/v1/tenants/" + tid + "/members"
	body := map[string]any{"reason": apitest.Reason("open"), "permissions": []string{"member:read"}}
	open := func(b *apitest.Browser, tenantID string, want int) string {
		r := b.Do(t, http.MethodPost, "/v1/organizations/"+org.ID+"/tenants/"+tenantID+"/support-actions", body, newIdem())
		if want != http.StatusCreated {
			status(t, "open for "+tenantID, r, want)
			return ""
		}
		return text(object(t, "open", r, http.StatusCreated), "id")
	}
	status(t, "the auditor opens none", reader.Do(t, http.MethodPost, "/v1/organizations/"+org.ID+"/tenants/"+tid+"/support-actions", body, newIdem()), http.StatusForbidden)
	id := open(admin, tid, http.StatusCreated)

	status(t, "no header", admin.Do(t, http.MethodGet, members, nil, nil), http.StatusForbidden)
	status(t, "the header of the action", admin.Do(t, http.MethodGet, members, nil, http.Header{supportHeader: {id}}), http.StatusOK)
	status(t, "beyond the permissions of the action", admin.Do(t, http.MethodPost, members, map[string]any{"username": "x", "roles": []string{"read-only"}}, http.Header{supportHeader: {id}}), http.StatusForbidden)
	status(t, "a header that is not an identifier", admin.Do(t, http.MethodGet, members, nil, http.Header{supportHeader: {"x"}}), http.StatusForbidden)
	status(t, "another tenant of the organization", admin.Do(t, http.MethodGet, "/v1/tenants/"+other+"/members", nil, http.Header{supportHeader: {id}}), http.StatusForbidden)
	status(t, "the action of another user", reader.Do(t, http.MethodGet, members, nil, http.Header{supportHeader: {id}}), http.StatusForbidden)
	status(t, "a tenant of another organization", admin.Do(t, http.MethodGet, "/v1/tenants/"+foreignTenant+"/members", nil, http.Header{supportHeader: {id}}), http.StatusNotFound)
	status(t, "a tenant of another organization, no header", admin.Do(t, http.MethodGet, "/v1/tenants/"+foreignTenant+"/members", nil, nil), http.StatusNotFound)
}
