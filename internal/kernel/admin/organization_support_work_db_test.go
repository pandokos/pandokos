package admin_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/test/apitest"
)

// The work of an organization under its support action runs in the organization's transaction with the tenant bound,
// and the action is read again there (section 5.8): an action that ends, or a tenant that leaves the organization,
// between the authorization of the request and its work transaction refuses the request. The seam runs exactly in
// that gap, so that the proof does not depend on timing.
func TestOrganizationSupportActionEndsBeforeTheWork(t *testing.T) {
	apitest.Need(t, "C8", "openOrganizationSupportAction")
	api, org := apitest.NewOrganization(t)
	_, browser := apitest.NewOrganizationUser(t, org)

	type who struct {
		name string
		do   func(t *testing.T, tid, id string) *apitest.Response
		open func(t *testing.T, tid string) string
	}
	body := map[string]any{"reason": apitest.Reason("open"), "permissions": []string{"member:read"}}
	actors := []who{
		{"key", func(t *testing.T, tid, id string) *apitest.Response {
			return org.Admin.Do(t, http.MethodGet, "/v1/tenants/"+tid+"/members", nil, http.Header{supportHeader: {id}})
		}, func(t *testing.T, tid string) string {
			return text(object(t, "open", org.Do(t, http.MethodPost, "/tenants/"+tid+"/support-actions", body, newIdem()), http.StatusCreated), "id")
		}},
		{"session", func(t *testing.T, tid, id string) *apitest.Response {
			return browser.Do(t, http.MethodGet, "/v1/tenants/"+tid+"/members", nil, http.Header{supportHeader: {id}})
		}, func(t *testing.T, tid string) string {
			return text(object(t, "open", browser.Do(t, http.MethodPost, org.Path("/tenants/"+tid+"/support-actions"), body, newIdem()), http.StatusCreated), "id")
		}},
	}
	super := api.Super(t)
	for _, a := range actors {
		for _, c := range []struct {
			what string
			// end ends the action, or the link of the tenant, once the request is authorized.
			end  func(t *testing.T, tid, id string) error
			want int
			code string
		}{
			{"closed by the organization", func(t *testing.T, tid, id string) error {
				r := org.Do(t, http.MethodPost, "/tenants/"+tid+"/support-actions/"+id+"/close", map[string]any{}, nil)
				return statusErr(r, http.StatusOK)
			}, http.StatusForbidden, "forbidden"},
			{"ended by the tenant", func(t *testing.T, tid, id string) error {
				r := api.Owner(t, tid).Do(t, http.MethodPost, "/v1/tenants/"+tid+"/support-actions/"+id+"/end", map[string]any{}, nil)
				return statusErr(r, http.StatusOK)
			}, http.StatusForbidden, "forbidden"},
			{"expired", func(t *testing.T, _, id string) error {
				api.DB.ExpireSupportAction(t, id)
				return nil
			}, http.StatusForbidden, "forbidden"},
			{"the tenant no longer linked", func(_ *testing.T, tid, _ string) error {
				// A tenant never leaves its organization: only a test, with the guard off for this one statement.
				ctx := context.Background()
				tx, err := super.Begin(ctx)
				if err != nil {
					return err
				}
				defer func() { _ = tx.Rollback(ctx) }()
				for _, q := range []string{`ALTER TABLE pandokos.organization_tenant DISABLE TRIGGER organization_tenant_guard`,
					`DELETE FROM pandokos.organization_tenant WHERE tenant_id = '` + tid + `'::uuid`,
					`ALTER TABLE pandokos.organization_tenant ENABLE TRIGGER organization_tenant_guard`} {
					if _, err := tx.Exec(ctx, q); err != nil {
						return err
					}
				}
				return tx.Commit(ctx)
			}, http.StatusNotFound, "not_found"},
		} {
			t.Run(a.name+"/"+c.what, func(t *testing.T) {
				tid, _ := org.Tenant(t, apitest.UniqueName("work"))
				id := a.open(t, tid)
				status(t, "before", a.do(t, tid, id), http.StatusOK)

				var endErr error
				restore := admin.SetAfterSupportBinding(func(context.Context) { endErr = c.end(t, tid, id) })
				r := a.do(t, tid, id)
				restore()
				if endErr != nil {
					t.Fatalf("ending the action: %v", endErr)
				}
				status(t, "the request whose action ended before its work", r, c.want, c.code)
			})
		}
	}
}

func statusErr(r *apitest.Response, want int) error {
	if r.Status != want {
		return &statusError{r}
	}
	return nil
}

type statusError struct{ r *apitest.Response }

func (e *statusError) Error() string { return string(e.r.Body) }

// Every row that an organization writes in a tenant, under a support action or from outside the tenant, names the
// organization in its detail, with the action it ran under.
func TestOrganizationRowsInATenantNameTheOrganization(t *testing.T) {
	apitest.Need(t, "C8", "openOrganizationSupportAction")
	api, org := apitest.NewOrganization(t)
	tid, _ := org.Tenant(t, "named")
	act := object(t, "open", org.Do(t, http.MethodPost, "/tenants/"+tid+"/support-actions",
		map[string]any{"reason": apitest.Reason("open"), "permissions": []string{"service_account:write"}}, newIdem()), http.StatusCreated)
	id := text(act, "id")
	name := apitest.UniqueName("sa")
	created := object(t, "a change under the action", org.Admin.Do(t, http.MethodPost, "/v1/tenants/"+tid+"/service-accounts",
		map[string]any{"name": name, "roles": []string{"inference"}}, http.Header{supportHeader: {id}}), http.StatusCreated)
	accountID := text(created, "id")
	status(t, "close", org.Do(t, http.MethodPost, "/tenants/"+tid+"/support-actions/"+id+"/close", map[string]any{}, nil), http.StatusOK)

	rows := map[string]string{}
	r, err := api.Super(t).Query(t.Context(), `SELECT action, COALESCE(detail->>'organization_id', ''), COALESCE(support_action_id::text, '') FROM pandokos.audit_event WHERE tenant_id = $1::uuid
		AND ((action IN ('support_action.open', 'support_action.close') AND resource_id = $2) OR (action = 'service_account.create' AND resource_id = $3))`, tid, id, accountID)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for r.Next() {
		var action, orgID, actionID string
		if err := r.Scan(&action, &orgID, &actionID); err != nil {
			t.Fatal(err)
		}
		rows[action] = orgID
		if orgID != org.ID {
			t.Errorf("the row %s names the organization %q, want %s", action, orgID, org.ID)
		}
		if action == "service_account.create" && actionID != id {
			t.Errorf("the change under the action names the action %q, want %s", actionID, id)
		}
	}
	for _, want := range []string{"support_action.open", "support_action.close", "service_account.create"} {
		if _, ok := rows[want]; !ok {
			t.Errorf("no row %s in the tenant's log", want)
		}
	}
}

// The claim of an Idempotency-Key is the tenant's row, stored or released in a plain tenant session: a support action
// that was closed between the work and the end of the request does not keep the claim in flight. The response is
// stored, and the same key replays it.
func TestOrganizationSupportActionClosedStillFinishesTheClaim(t *testing.T) {
	_, org := apitest.NewOrganization(t)
	tid, _ := org.Tenant(t, apitest.UniqueName("claim"))
	open := func() string {
		return text(object(t, "open", org.Do(t, http.MethodPost, "/tenants/"+tid+"/support-actions",
			map[string]any{"reason": apitest.Reason("open"), "permissions": []string{"service_account:write"}}, newIdem()), http.StatusCreated), "id")
	}
	first := open()
	body := map[string]any{"name": apitest.UniqueName("sa"), "roles": []string{"inference"}}
	key := newIdem()
	create := func(action string) *apitest.Response {
		h := http.Header{supportHeader: {action}}
		for k, v := range key {
			h[k] = v
		}
		return org.Admin.Do(t, http.MethodPost, "/v1/tenants/"+tid+"/service-accounts", body, h)
	}
	var endErr error
	restore := admin.SetBeforeIdempotencyFinish(func() {
		endErr = statusErr(org.Do(t, http.MethodPost, "/tenants/"+tid+"/support-actions/"+first+"/close", map[string]any{}, nil), http.StatusOK)
	})
	r := create(first)
	restore()
	if endErr != nil {
		t.Fatalf("closing the action: %v", endErr)
	}
	status(t, "the request whose action closed after its work", r, http.StatusCreated)
	replay := create(open())
	status(t, "the same key under a new action", replay, http.StatusCreated)
	if replay.Header.Get("Idempotency-Replayed") != "true" {
		t.Errorf("the second answer is not the replay of the first: the claim was not stored")
	}
}
