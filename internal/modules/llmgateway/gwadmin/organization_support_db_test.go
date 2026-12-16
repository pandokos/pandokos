package gwadmin_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gwadmin"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/pricing/genaiprices"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/testutil"
)

// The tenant session of the gateway's handlers is the one of the kit: a request that runs under a support action of an
// organization does its work in the organization's transaction with the tenant bound, after reading the action again.
// No route of the gateway can carry a support action today (the permissions of the gateway have no Support attribute),
// so the proof is at the handler: the context that decide gives such a request, the action closed or the tenant
// unlinked before the work transaction.
func TestTenantSessionUnderAnOrganizationSupportAction(t *testing.T) {
	apitest.Need(t, "C8", "openOrganizationSupportAction")
	api, org := apitest.NewOrganization(t)
	tid, key := org.Tenant(t, "gateway-support")
	cat := api.Catalog(t)
	cred := api.Credential(t, tid, key, cat.Provider.Name, apitest.UniqueName("cred"))

	zones, err := limits.NewZones(time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	base, err := admin.NewBase(admin.BaseOptions{Logger: telemetry.NewLogger(&testutil.LogBuffer{}, "debug"), DB: api.Admin, Zones: gwadmin.Zones(zones)})
	if err != nil {
		t.Fatal(err)
	}
	h, err := gwadmin.New(gwadmin.Options{Base: base, Sealer: api.Sealer, Snapshot: genaiprices.Snapshot(), Zones: zones, Ledger: limits.NewLedger(api.Admin), OrganizationLedger: limits.NewOrganizationLedger(api.Admin)})
	if err != nil {
		t.Fatal(err)
	}

	var open adminapi.SupportAction
	ok(t, org.Do(t, http.MethodPost, "/tenants/"+tid+"/support-actions",
		map[string]any{"reason": apitest.Reason("open"), "permissions": []string{"member:read"}}, http.Header{"Idempotency-Key": {apitest.UniqueName("idem")}}), http.StatusCreated, &open)
	id := open.ID
	tenantID, err := tenant.ParseID(tid)
	if err != nil {
		t.Fatal(err)
	}
	orgID, err := organization.ParseID(org.ID)
	if err != nil {
		t.Fatal(err)
	}
	bound := store.WithSupportAction(context.Background(), store.SupportAction{ID: id, OrganizationID: orgID, TenantID: tenantID, ActorType: "service_account", ActorID: open.Actor.ID})

	list, err := h.ListCredentials(bound, adminapi.ListCredentialsInput{Tenant: tid})
	if err != nil {
		t.Fatalf("the credentials of the tenant under its open action: %v", err)
	}
	found := false
	for _, c := range list.Items {
		found = found || c.ID == cred.ID
	}
	if !found {
		t.Errorf("the organization's transaction does not read the tenant's credentials: %v", list.Items)
	}

	// Another tenant than the action's is not reached.
	if _, err := h.ListCredentials(bound, adminapi.ListCredentialsInput{Tenant: apitest.RandomUUID()}); !errors.Is(err, store.ErrNotInOrganization) {
		t.Errorf("another tenant under the action: %v, want ErrNotInOrganization", err)
	}

	ok(t, org.Do(t, http.MethodPost, "/tenants/"+tid+"/support-actions/"+id+"/close", map[string]any{}, nil), http.StatusOK, nil)
	if _, err := h.ListCredentials(bound, adminapi.ListCredentialsInput{Tenant: tid}); !errors.Is(err, store.ErrSupportActionGone) {
		t.Errorf("the credentials of the tenant under a closed action: %v, want ErrSupportActionGone", err)
	}
	// The same context without the action is a tenant session as before: the helper of the platform and the tenant's own
	// routes are not changed.
	if _, err := h.ListCredentials(context.Background(), adminapi.ListCredentialsInput{Tenant: tid}); err != nil {
		t.Errorf("a tenant session without an action: %v", err)
	}
}

// A credential that an organization disables or revokes from outside the tenant is audited in the tenant's log with the
// organization in the detail.
func TestOrganizationCredentialRowsNameTheOrganization(t *testing.T) {
	apitest.Need(t, "C7", "disableOrganizationTenantCredential", "revokeOrganizationTenantCredential")
	api, org := apitest.NewOrganization(t)
	tid, key := org.Tenant(t, "gateway-audit")
	cat := api.Catalog(t)
	cred := api.Credential(t, tid, key, cat.Provider.Name, apitest.UniqueName("cred"))
	base := "/tenants/" + tid + "/credentials/" + cred.ID
	ok(t, org.Do(t, http.MethodPost, base+"/disable", map[string]any{"reason": apitest.Reason("disable")}, nil), http.StatusOK, nil)
	ok(t, org.Do(t, http.MethodPost, base+"/revoke", map[string]any{"reason": apitest.Reason("revoke")}, nil), http.StatusOK, nil)
	n := 0
	for _, r := range auditRows(t, api) {
		if r.Log == "tenant" && r.ResourceID == cred.ID && (r.Action == "credential.disable" || r.Action == "credential.revoke") {
			n++
			if r.Detail["organization_id"] != org.ID {
				t.Errorf("the row %s names the organization %v, want %s", r.Action, r.Detail["organization_id"], org.ID)
			}
		}
	}
	if n != 2 {
		t.Errorf("%d rows of the disable and the revoke, want 2", n)
	}
}
