package admin_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/fixtures"
	"github.com/pandokos/pandokos/test/testutil"
)

type auditRow struct {
	Log          string // "tenant", "platform" or "organization"
	TenantID     string // the tenant of a row of the tenant log, the organization of a row of the organization log
	ID           string
	ActorType    string
	ActorID      string
	ActorName    string
	KeyID        string
	Action       string
	ResourceType string
	ResourceID   string
	Outcome      string
	RequestID    string
	Reason       string
	Detail       map[string]any
}

// auditRows reads the three audit logs as superuser.
func auditRows(t testing.TB, api *apitest.API) []auditRow {
	t.Helper()
	rows, err := api.Super(t).Query(ctx(t), `
SELECT 'tenant', tenant_id::text, id::text, actor_type, actor_id, actor_name, key_id, action, resource_type, resource_id, outcome, request_id, reason, detail::text FROM pandokos.audit_event
UNION ALL
SELECT 'platform', '', id::text, actor_type, actor_id, actor_name, key_id, action, resource_type, resource_id, outcome, request_id, reason, detail::text FROM pandokos.platform_audit_event
UNION ALL
SELECT 'organization', organization_id::text, id::text, actor_type, actor_id, actor_name, key_id, action, resource_type, resource_id, outcome, request_id, reason, detail::text FROM pandokos.organization_audit_event
ORDER BY 3`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []auditRow
	for rows.Next() {
		var r auditRow
		var detail string
		if err := rows.Scan(&r.Log, &r.TenantID, &r.ID, &r.ActorType, &r.ActorID, &r.ActorName, &r.KeyID, &r.Action, &r.ResourceType, &r.ResourceID, &r.Outcome, &r.RequestID, &r.Reason, &detail); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(detail), &r.Detail); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// seenIDs marks the rows that exist now.
func seenIDs(t testing.TB, api *apitest.API) map[string]bool {
	t.Helper()
	m := map[string]bool{}
	for _, r := range auditRows(t, api) {
		m[r.ID] = true
	}
	return m
}

// newRows returns the rows that are not in seen, sorted by log and action, and marks them seen.
func newRows(t testing.TB, api *apitest.API, seen map[string]bool) []auditRow {
	t.Helper()
	var out []auditRow
	for _, r := range auditRows(t, api) {
		if !seen[r.ID] {
			seen[r.ID] = true
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Log != out[j].Log {
			return out[i].Log < out[j].Log
		}
		return out[i].Action < out[j].Action
	})
	return out
}

func rfc(tm time.Time) string { return tm.UTC().Format(time.RFC3339) }

// step is one mutating operation with the audit rows it must write.
type step struct {
	op   string
	do   func() *apitest.Response
	want func(resp *apitest.Response) []auditRow
}

// fixt is what the steps act on.
type fixt struct {
	w          *world
	platID     string // service account of the platform key that acts
	platName   string
	platKey    string // key ID of that key
	admin      adminapi.Me
	closing    apitest.Organization // an organization without tenants, for the request of its deletion
	dormantOrg apitest.Organization // a suspended one
	frozen     adminapi.Tenant      // suspended, with an administrator key
	dormant    adminapi.ServiceAccount
	spare      adminapi.Credential // an active credential that is not the default
	off        adminapi.Credential // a disabled one

	cat *apitest.Catalogue // the catalogue of the price list steps (sprint 5.4), created by catalogue
}

// catalogue creates, once, a provider with a model every tenant may use. It writes platform audit rows,
// so a test that watches the audit log calls it before it marks the rows it has seen.
func (f *fixt) catalogue(t *testing.T) apitest.Catalogue {
	t.Helper()
	if f.cat == nil {
		c := f.w.api.Catalog(t)
		f.cat = &c
	}
	return *f.cat
}

func newFixtures(t *testing.T, opts ...func(*admin.Options)) *fixt {
	t.Helper()
	w := &world{api: apitest.New(t, opts...)}
	w.api.DB.CompleteUpgrade(t) // the organizations of the steps hold a key
	w.api.DB.ConvertGovernance(t)
	w.fill(t, "audited")
	f := &fixt{w: w}
	f.platID, f.platName, f.platKey = w.api.PlatformActor(t)
	f.admin = *me(t, w.api, w.adminKey)
	frozen, _ := w.api.Tenant(t, "frozen")
	if _, err := w.api.SuspendTenant(t, w.platform, frozen.ID); err != nil {
		t.Fatal(err)
	}
	f.frozen = frozen
	f.closing = *w.api.Organization(t, "closing", 1)
	f.dormantOrg = *w.api.Organization(t, "dormant-org", 1)
	if r := w.api.Do(t, "POST", "/v1/organizations/"+f.dormantOrg.ID+"/suspend", w.platform, map[string]any{"reason": "test"}, nil); r.Status != 200 {
		t.Fatalf("suspend the dormant organization: %d %s", r.Status, r.Body)
	}
	dormant, err := w.api.Client(w.adminKey).CreateServiceAccount(ctx(t), adminapi.CreateServiceAccountInput{Tenant: w.tenant.ID, Body: adminapi.ServiceAccountCreate{Name: "dormant"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.api.Client(w.adminKey).DisableServiceAccount(ctx(t), adminapi.DisableServiceAccountInput{Tenant: w.tenant.ID, ServiceAccount: dormant.ID}); err != nil {
		t.Fatal(err)
	}
	f.dormant = *dormant
	f.spare = w.api.Credential(t, w.tenant.ID, w.adminKey, "openai", "spare")
	f.off = w.api.Credential(t, w.tenant.ID, w.adminKey, "anthropic", "off")
	if _, err := w.api.Client(w.adminKey).DisableCredential(ctx(t), adminapi.DisableCredentialInput{Tenant: w.tenant.ID, Credential: f.off.ID}); err != nil {
		t.Fatal(err)
	}
	return f
}

// kekVersion is the version of the key-encryption key that wraps the data keys of the API.
func kekVersion(t testing.TB, api *apitest.API) string {
	t.Helper()
	v, _, err := api.KeyProvider.Wrap(ctx(t), make([]byte, 32), []byte("version probe"))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func (f *fixt) platActor(r auditRow) auditRow {
	r.Log, r.ActorType, r.ActorID, r.ActorName, r.KeyID, r.Outcome = "platform", "platform", f.platID, f.platName, f.platKey, "success"
	return r
}

// inBoth is a row that the platform writes in its own log and in the log of the organization.
func (f *fixt) inBoth(org string, rows []auditRow) []auditRow {
	var out []auditRow
	for _, r := range rows {
		p := r
		out = append(out, f.platActor(p))
		o := f.platActor(r)
		o.Log, o.TenantID = "organization", org
		out = append(out, o)
	}
	return out
}

// orgActor is a row of the organization log written by the key of an administrator of the organization.
func (f *fixt) orgActor(r auditRow, org, keyID string) auditRow {
	r.Log, r.TenantID, r.ActorType, r.ActorID, r.ActorName, r.KeyID, r.Outcome = "organization", org, "service_account", keyID, "", keyID, "success"
	return r
}

func (f *fixt) tenantActor(r auditRow, tenantID string) auditRow {
	r.Log, r.TenantID, r.ActorType, r.ActorID, r.ActorName, r.KeyID, r.Outcome = "tenant", tenantID, "service_account", f.admin.ID, f.admin.Name, f.admin.KeyID, "success"
	return r
}

// steps lists the mutating operations (the twelve of epic 1 and the ten of sprint 2.1), in an order
// in which each step finds what it needs.
func (f *fixt) steps(t *testing.T) []step {
	t.Helper()
	w := f.w
	tid := w.tenant.ID
	exp := time.Now().Add(6 * time.Hour).UTC().Truncate(time.Second)
	from := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	until := from.Add(24 * time.Hour)
	cat := f.catalogue(t)
	priceStart := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Second)
	var newPrice, otherPrice adminapi.TenantPriceVersion
	var newSA adminapi.ServiceAccount
	var newKey adminapi.VirtualKeyCreated
	var newPlat adminapi.PlatformKeyCreated
	var newOrg adminapi.OrganizationCreated
	var newAdmin adminapi.OrganizationAdministratorCreated
	var readerAccount string
	var orgReader adminapi.OrganizationAPIKeyCreated
	var newTenant adminapi.OrganizationTenantCreated
	closing := f.closing
	var conn, consentConn adminapi.Connection
	var appID string
	var cred1, cred2, rotated adminapi.Credential
	var newRole adminapi.Role
	var newAction adminapi.SupportAction
	var endedAction string
	var pinnedKey adminapi.VirtualKeyCreated
	kek := kekVersion(t, w.api)
	decode := func(resp *apitest.Response, into any) {
		t.Helper()
		if err := json.Unmarshal(resp.Body, into); err != nil {
			t.Fatalf("%v\n%s", err, resp.Body)
		}
	}
	rid := func(r *apitest.Response) string { return r.Header.Get("X-Pandokos-Request-Id") }
	return []step{
		{"createServiceAccount",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenants/"+tid+"/service-accounts", w.adminKey, map[string]any{
					"name": "audited-sa", "roles": []string{"inference"}, "valid_from": rfc(from), "valid_until": rfc(until)}, nil)
			},
			func(r *apitest.Response) []auditRow {
				decode(r, &newSA)
				return []auditRow{f.tenantActor(auditRow{Action: "service_account.create", ResourceType: "service_account", ResourceID: newSA.ID, RequestID: rid(r),
					Detail: map[string]any{"name": "audited-sa", "roles": []any{"inference"}, "valid_from": rfc(from), "valid_until": rfc(until)}}, tid)}
			}},
		{"updateServiceAccount",
			func() *apitest.Response {
				return w.api.Do(t, "PATCH", "/v1/tenants/"+tid+"/service-accounts/"+newSA.ID, w.adminKey, map[string]any{
					"description": "new text", "roles": []string{"inference", "tenant-admin"}, "valid_until": nil}, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.tenantActor(auditRow{Action: "service_account.update", ResourceType: "service_account", ResourceID: newSA.ID, RequestID: rid(r),
					Detail: map[string]any{
						"description": map[string]any{"from": "", "to": "new text"},
						"roles":       map[string]any{"from": []any{"inference"}, "to": []any{"inference", "tenant-admin"}},
						"valid_until": map[string]any{"from": rfc(until), "to": nil},
					}}, tid)}
			}},
		{"disableServiceAccount",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenants/"+tid+"/service-accounts/"+newSA.ID+"/disable", w.adminKey, map[string]any{"reason": "left the team"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				row := f.tenantActor(auditRow{Action: "service_account.disable", ResourceType: "service_account", ResourceID: newSA.ID, RequestID: rid(r), Reason: "left the team", Detail: map[string]any{}}, tid)
				return []auditRow{row}
			}},
		{"enableServiceAccount",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenants/"+tid+"/service-accounts/"+newSA.ID+"/enable", w.adminKey, nil, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.tenantActor(auditRow{Action: "service_account.enable", ResourceType: "service_account", ResourceID: newSA.ID, RequestID: rid(r), Detail: map[string]any{}}, tid)}
			}},
		{"createVirtualKey",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenants/"+tid+"/virtual-keys", w.adminKey, map[string]any{
					"service_account_id": newSA.ID, "scopes": []string{"model:invoke"}, "expires_at": rfc(exp)}, nil)
			},
			func(r *apitest.Response) []auditRow {
				decode(r, &newKey)
				return []auditRow{f.tenantActor(auditRow{Action: "virtual_key.create", ResourceType: "virtual_key", ResourceID: newKey.Key.ID, RequestID: rid(r),
					Detail: map[string]any{"service_account_id": newSA.ID, "scopes": []any{"model:invoke"}, "expires_at": rfc(exp)}}, tid)}
			}},
		{"revokeVirtualKey",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenants/"+tid+"/virtual-keys/"+newKey.Key.ID+"/revoke", w.adminKey, map[string]any{"reason": "leaked"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.tenantActor(auditRow{Action: "virtual_key.revoke", ResourceType: "virtual_key", ResourceID: newKey.Key.ID, RequestID: rid(r), Reason: "leaked",
					Detail: map[string]any{"service_account_id": newSA.ID, "limit_rules_deleted": float64(0)}}, tid)}
			}},
		// Sprint 2.1: credentials. The first is created with an expiry; a key is pinned to it and
		// revoked; the secret is replaced; the state goes round; the default moves there and back;
		// the platform acts on the second; the first is revoked and deleted.
		{"createCredential",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenants/"+tid+"/credentials", w.adminKey, map[string]any{
					"provider": "openai", "label": "audited-cred", "secret": fixtures.CanaryCredential, "expires_at": rfc(exp)}, nil)
			},
			func(r *apitest.Response) []auditRow {
				decode(r, &cred1)
				return []auditRow{f.tenantActor(auditRow{Action: "credential.create", ResourceType: "credential", ResourceID: cred1.ID, RequestID: rid(r),
					Detail: map[string]any{"provider": "openai", "label": "audited-cred", "fingerprint": cred1.Fingerprint, "hint": cred1.Hint, "is_default": false, "validated": false, "expires_at": rfc(exp)}}, tid)}
			}},
		{"createCredential",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenants/"+tid+"/credentials", w.adminKey, map[string]any{
					"provider": "anthropic", "label": "audited-second", "secret": "synthetic-audit-second-secret-0002"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				decode(r, &cred2)
				return []auditRow{f.tenantActor(auditRow{Action: "credential.create", ResourceType: "credential", ResourceID: cred2.ID, RequestID: rid(r),
					Detail: map[string]any{"provider": "anthropic", "label": "audited-second", "fingerprint": cred2.Fingerprint, "hint": cred2.Hint, "is_default": false, "validated": false}}, tid)}
			}},
		// Sprint 15.1: connections. One is created, changed, given a credential, loses it and is deleted.
		{"createConnection",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenants/"+tid+"/connections", w.adminKey, map[string]any{
					"name": "audited-conn", "base_url": "https://api.example.test", "scheme": map[string]any{"type": "bearer"}}, nil)
			},
			func(r *apitest.Response) []auditRow {
				decode(r, &conn)
				return []auditRow{f.tenantActor(auditRow{Action: "connection.create", ResourceType: "connection", ResourceID: conn.ID, RequestID: rid(r),
					Detail: map[string]any{"name": "audited-conn", "base_url": "https://api.example.test", "private": false, "enabled": true,
						"scheme": map[string]any{"type": "bearer"}, "access": map[string]any{"all": false, "service_accounts": []any{}}}}, tid)}
			}},
		{"updateConnection",
			func() *apitest.Response {
				return w.api.Do(t, "PATCH", "/v1/tenants/"+tid+"/connections/audited-conn", w.adminKey, map[string]any{"description": "changed"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.tenantActor(auditRow{Action: "connection.update", ResourceType: "connection", ResourceID: conn.ID, RequestID: rid(r),
					Detail: map[string]any{"name": "audited-conn", "description": map[string]any{"from": "", "to": "changed"}}}, tid)}
			}},
		// Sprint 15.4: the connection is stopped from outside and enabled again by the tenant, which lifts the stop.
		{"disableTenantConnection",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenant-connections/"+tid+"/audited-conn/disable", w.platform, map[string]any{"reason": "abuse report"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				row := f.platActor(auditRow{Action: "connection.disable", ResourceType: "connection", ResourceID: conn.ID, RequestID: rid(r), Reason: "abuse report",
					Detail: map[string]any{"name": "audited-conn", "by": "platform"}})
				row.Log, row.TenantID = "tenant", tid
				return []auditRow{row}
			}},
		{"updateConnection",
			func() *apitest.Response {
				return w.api.Do(t, "PATCH", "/v1/tenants/"+tid+"/connections/audited-conn", w.adminKey, map[string]any{"enabled": true}, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.tenantActor(auditRow{Action: "connection.update", ResourceType: "connection", ResourceID: conn.ID, RequestID: rid(r),
					Detail: map[string]any{"name": "audited-conn", "enabled": map[string]any{"from": false, "to": true}, "stop_cleared": "platform"}}, tid)}
			}},
		{"writeConnectionCredential",
			func() *apitest.Response {
				return w.api.Do(t, "PUT", "/v1/tenants/"+tid+"/connections/audited-conn/credential", w.adminKey, map[string]any{"secret": fixtures.CanaryCredential}, nil)
			},
			func(r *apitest.Response) []auditRow {
				decode(r, &conn)
				return []auditRow{f.tenantActor(auditRow{Action: "connection_credential.write", ResourceType: "connection", ResourceID: conn.ID, RequestID: rid(r),
					Detail: map[string]any{"name": "audited-conn", "fingerprint": conn.Credential.Fingerprint, "hint": conn.Credential.Hint,
						"key_version": float64(conn.Credential.KeyVersion), "replaced": false}}, tid)}
			}},
		{"revokeConnectionCredential",
			func() *apitest.Response {
				return w.api.Do(t, "DELETE", "/v1/tenants/"+tid+"/connections/audited-conn/credential", w.adminKey, nil, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.tenantActor(auditRow{Action: "connection_credential.revoke", ResourceType: "connection", ResourceID: conn.ID, RequestID: rid(r),
					Detail: map[string]any{"name": "audited-conn", "fingerprint": conn.Credential.Fingerprint}}, tid)}
			}},
		{"revokeTenantConnection",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenant-connections/"+tid+"/audited-conn/revoke", w.platform, map[string]any{"reason": "abuse confirmed"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				row := f.platActor(auditRow{Action: "connection.revoke", ResourceType: "connection", ResourceID: conn.ID, RequestID: rid(r), Reason: "abuse confirmed",
					Detail: map[string]any{"name": "audited-conn", "by": "platform", "credential_discarded": false}})
				row.Log, row.TenantID = "tenant", tid
				return []auditRow{row}
			}},
		{"deleteConnection",
			func() *apitest.Response {
				return w.api.Do(t, "DELETE", "/v1/tenants/"+tid+"/connections/audited-conn", w.adminKey, nil, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.tenantActor(auditRow{Action: "connection.delete", ResourceType: "connection", ResourceID: conn.ID, RequestID: rid(r),
					Detail: map[string]any{"name": "audited-conn", "base_url": "https://api.example.test", "credential_stored": false}}, tid)}
			}},
		{"createVirtualKey",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenants/"+tid+"/virtual-keys", w.adminKey, map[string]any{"service_account_id": newSA.ID, "credential_id": cred1.ID}, nil)
			},
			func(r *apitest.Response) []auditRow {
				decode(r, &pinnedKey)
				return []auditRow{f.tenantActor(auditRow{Action: "virtual_key.create", ResourceType: "virtual_key", ResourceID: pinnedKey.Key.ID, RequestID: rid(r),
					Detail: map[string]any{"service_account_id": newSA.ID, "credential_id": cred1.ID}}, tid)}
			}},
		{"revokeVirtualKey",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenants/"+tid+"/virtual-keys/"+pinnedKey.Key.ID+"/revoke", w.adminKey, nil, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.tenantActor(auditRow{Action: "virtual_key.revoke", ResourceType: "virtual_key", ResourceID: pinnedKey.Key.ID, RequestID: rid(r),
					Detail: map[string]any{"service_account_id": newSA.ID, "limit_rules_deleted": float64(0)}}, tid)}
			}},
		{"updateCredential",
			func() *apitest.Response {
				return w.api.Do(t, "PATCH", "/v1/tenants/"+tid+"/credentials/"+cred1.ID, w.adminKey, map[string]any{
					"label": "audited-renamed", "description": "new text", "expires_at": nil}, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.tenantActor(auditRow{Action: "credential.update", ResourceType: "credential", ResourceID: cred1.ID, RequestID: rid(r),
					Detail: map[string]any{
						"label":       map[string]any{"from": "audited-cred", "to": "audited-renamed"},
						"description": map[string]any{"from": "", "to": "new text"},
						"expires_at":  map[string]any{"from": rfc(exp), "to": nil},
					}}, tid)}
			}},
		{"replaceCredentialSecret",
			func() *apitest.Response {
				return w.api.Do(t, "PUT", "/v1/tenants/"+tid+"/credentials/"+cred1.ID+"/secret", w.adminKey, map[string]any{"secret": "synthetic-audit-replacement-0003"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				decode(r, &rotated)
				return []auditRow{f.tenantActor(auditRow{Action: "credential.rotate", ResourceType: "credential", ResourceID: cred1.ID, RequestID: rid(r),
					Detail: map[string]any{"provider": "openai", "label": "audited-renamed", "fingerprint": map[string]any{"from": cred1.Fingerprint, "to": rotated.Fingerprint},
						"hint": rotated.Hint, "validated": false}}, tid)}
			}},
		{"disableCredential",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenants/"+tid+"/credentials/"+cred1.ID+"/disable", w.adminKey, map[string]any{"reason": "lost"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.tenantActor(auditRow{Action: "credential.disable", ResourceType: "credential", ResourceID: cred1.ID, RequestID: rid(r), Reason: "lost",
					Detail: map[string]any{"provider": "openai", "label": "audited-renamed", "fingerprint": rotated.Fingerprint}}, tid)}
			}},
		{"enableCredential",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenants/"+tid+"/credentials/"+cred1.ID+"/enable", w.adminKey, nil, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.tenantActor(auditRow{Action: "credential.enable", ResourceType: "credential", ResourceID: cred1.ID, RequestID: rid(r),
					Detail: map[string]any{"provider": "openai", "label": "audited-renamed", "fingerprint": rotated.Fingerprint}}, tid)}
			}},
		{"setDefaultCredential",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenants/"+tid+"/credentials/"+cred1.ID+"/set-default", w.adminKey, nil, nil)
			},
			func(r *apitest.Response) []auditRow {
				// The credential of the world is the default of openai until now.
				return []auditRow{f.tenantActor(auditRow{Action: "credential.set_default", ResourceType: "credential", ResourceID: cred1.ID, RequestID: rid(r),
					Detail: map[string]any{"provider": "openai", "label": "audited-renamed", "previous": w.cred.ID}}, tid)}
			}},
		{"setDefaultCredential",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenants/"+tid+"/credentials/"+w.cred.ID+"/set-default", w.adminKey, nil, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.tenantActor(auditRow{Action: "credential.set_default", ResourceType: "credential", ResourceID: w.cred.ID, RequestID: rid(r),
					Detail: map[string]any{"provider": "openai", "label": "world", "previous": cred1.ID}}, tid)}
			}},
		{"disableTenantCredential",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenant-credentials/"+tid+"/"+cred2.ID+"/disable", w.platform, map[string]any{"reason": "abuse report"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				row := f.platActor(auditRow{Action: "credential.disable", ResourceType: "credential", ResourceID: cred2.ID, RequestID: rid(r), Reason: "abuse report",
					Detail: map[string]any{"provider": "anthropic", "label": "audited-second", "fingerprint": cred2.Fingerprint}})
				row.Log, row.TenantID = "tenant", tid // the log of the tenant, with the platform as the actor
				return []auditRow{row}
			}},
		{"revokeTenantCredential",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenant-credentials/"+tid+"/"+cred2.ID+"/revoke", w.platform, map[string]any{"reason": "abuse confirmed"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				row := f.platActor(auditRow{Action: "credential.revoke", ResourceType: "credential", ResourceID: cred2.ID, RequestID: rid(r), Reason: "abuse confirmed",
					Detail: map[string]any{"provider": "anthropic", "label": "audited-second", "fingerprint": cred2.Fingerprint}})
				row.Log, row.TenantID = "tenant", tid
				return []auditRow{row}
			}},
		{"revokeCredential",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenants/"+tid+"/credentials/"+cred1.ID+"/revoke", w.adminKey, map[string]any{"reason": "leaked"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.tenantActor(auditRow{Action: "credential.revoke", ResourceType: "credential", ResourceID: cred1.ID, RequestID: rid(r), Reason: "leaked",
					Detail: map[string]any{"provider": "openai", "label": "audited-renamed", "fingerprint": rotated.Fingerprint}}, tid)}
			}},
		{"deleteCredential",
			func() *apitest.Response {
				return w.api.Do(t, "DELETE", "/v1/tenants/"+tid+"/credentials/"+cred1.ID, w.adminKey, nil, nil)
			},
			func(r *apitest.Response) []auditRow {
				// Revoked, and no longer the default: the pin of the key that was revoked is cleared.
				return []auditRow{f.tenantActor(auditRow{Action: "credential.delete", ResourceType: "credential", ResourceID: cred1.ID, RequestID: rid(r),
					Detail: map[string]any{"provider": "openai", "label": "audited-renamed", "fingerprint": rotated.Fingerprint, "state": "revoked", "cleared_pins": float64(1)}}, tid)}
			}},
		{"createPlatformKey",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/platform-keys", w.platform, map[string]any{"description": "ops", "expires_at": rfc(exp)}, nil)
			},
			func(r *apitest.Response) []auditRow {
				decode(r, &newPlat)
				acct := newPlat.Key.ServiceAccount.ID
				return []auditRow{
					f.platActor(auditRow{Action: "platform_key.create", ResourceType: "platform_key", ResourceID: newPlat.Key.ID, RequestID: rid(r),
						Detail: map[string]any{"description": "ops", "expires_at": rfc(exp), "service_account": acct}}),
					// A key acts as a service account of the platform (sprint 13.2): the account is made with it.
					f.platActor(auditRow{Action: "platform_service_account.create", ResourceType: "platform_service_account", ResourceID: acct, RequestID: rid(r),
						Detail: map[string]any{"name": "key-" + newPlat.Key.ID, "roles": []any{"platform-admin"}, "key_id": newPlat.Key.ID}}),
				}
			}},
		{"revokePlatformKey",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/platform-keys/"+newPlat.Key.ID+"/revoke", w.platform, map[string]any{"reason": "rotated"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.platActor(auditRow{Action: "platform_key.revoke", ResourceType: "platform_key", ResourceID: newPlat.Key.ID, RequestID: rid(r), Reason: "rotated",
					Detail: map[string]any{"bootstrap": false}})}
			}},
		{"createOrganization",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/organizations", w.platform, map[string]any{"name": "audited-org", "display_name": "Audited Org", "max_tenants": 5}, nil)
			},
			func(r *apitest.Response) []auditRow {
				decode(r, &newOrg)
				id, key, acct := newOrg.Organization.ID, newOrg.AdministratorKey.KeyID, newOrg.AdministratorKey.ServiceAccount.ID
				return f.inBoth(id, []auditRow{
					{Action: "organization.create", ResourceType: "organization", ResourceID: id, RequestID: rid(r),
						Detail: map[string]any{"name": "audited-org", "display_name": "Audited Org", "max_tenants": float64(5), "billing_currency": "", "administrator_key_id": key, "key_version": float64(1)}},
					{Action: "organization_key.create", ResourceType: "organization_key", ResourceID: key, RequestID: rid(r),
						Detail: map[string]any{"roles": []any{"organization-admin"}, "description": "", "service_account_id": acct}},
					{Action: "organization_service_account.create", ResourceType: "organization_service_account", ResourceID: acct, RequestID: rid(r),
						Detail: map[string]any{"name": "admin", "roles": []any{"organization-admin"}}},
				})
			}},
		{"updateOrganization",
			func() *apitest.Response {
				return w.api.Do(t, "PATCH", "/v1/organizations/"+newOrg.Organization.ID, w.platform, map[string]any{"display_name": "Audited Organization", "max_tenants": 6}, nil)
			},
			func(r *apitest.Response) []auditRow {
				return f.inBoth(newOrg.Organization.ID, []auditRow{{Action: "organization.update", ResourceType: "organization", ResourceID: newOrg.Organization.ID, RequestID: rid(r),
					Detail: map[string]any{"display_name": map[string]any{"from": "Audited Org", "to": "Audited Organization"}, "max_tenants": map[string]any{"from": float64(5), "to": float64(6)}}}})
			}},
		{"createOrganizationAdministrator",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/organizations/"+newOrg.Organization.ID+"/administrators", w.platform, map[string]any{"name": "second", "description": "second"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				decode(r, &newAdmin)
				key, acct := newAdmin.AdministratorKey.KeyID, newAdmin.AdministratorKey.ServiceAccount.ID
				return f.inBoth(newOrg.Organization.ID, []auditRow{
					{Action: "organization.administrator_create", ResourceType: "organization", ResourceID: newOrg.Organization.ID, RequestID: rid(r),
						Detail: map[string]any{"kind": "service_account", "service_account_id": acct, "name": "second", "key_id": key}},
					{Action: "organization_key.create", ResourceType: "organization_key", ResourceID: key, RequestID: rid(r),
						Detail: map[string]any{"roles": []any{"organization-admin"}, "description": "second", "service_account_id": acct}},
					{Action: "organization_service_account.create", ResourceType: "organization_service_account", ResourceID: acct, RequestID: rid(r),
						Detail: map[string]any{"name": "second", "roles": []any{"organization-admin"}}},
				})
			}},
		{"rotateOrganizationKey",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/organizations/"+newOrg.Organization.ID+"/key-versions", w.platform, nil, nil)
			},
			func(r *apitest.Response) []auditRow {
				return f.inBoth(newOrg.Organization.ID, []auditRow{{Action: "organization_kek.rotate", ResourceType: "organization_kek", ResourceID: newOrg.Organization.ID, RequestID: rid(r),
					Detail: map[string]any{"from_version": float64(1), "to_version": float64(2)}}})
			}},
		{"createOrganizationTenant",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/organizations/"+newOrg.Organization.ID+"/tenants", newOrg.AdministratorKey.Key, map[string]any{"name": "audited-new", "display_name": "New Inc"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				decode(r, &newTenant)
				nt := newTenant.Tenant.ID
				actor := func(row auditRow) auditRow {
					return f.orgActor(row, newOrg.Organization.ID, newOrg.AdministratorKey.KeyID)
				}
				inTenant := func(row auditRow) auditRow {
					row = actor(row)
					row.Log, row.TenantID = "tenant", nt
					// A row that an organization writes in a tenant names the organization.
					row.Detail["organization_id"] = newOrg.Organization.ID
					return row
				}
				return []auditRow{
					actor(auditRow{Action: "tenant.create", ResourceType: "tenant", ResourceID: nt, RequestID: rid(r),
						Detail: map[string]any{"name": "audited-new", "display_name": "New Inc", "time_zone": "", "admin_service_account_id": newTenant.AdminServiceAccount.ID, "admin_key_id": newTenant.AdminKey.Key.ID}}),
					inTenant(auditRow{Action: "service_account.create", ResourceType: "service_account", ResourceID: newTenant.AdminServiceAccount.ID, RequestID: rid(r),
						Detail: map[string]any{"name": "admin", "roles": []any{"owner"}}}),
					inTenant(auditRow{Action: "virtual_key.create", ResourceType: "virtual_key", ResourceID: newTenant.AdminKey.Key.ID, RequestID: rid(r),
						Detail: map[string]any{"service_account_id": newTenant.AdminServiceAccount.ID}}),
					inTenant(auditRow{Action: "data_key.create", ResourceType: "data_key", ResourceID: "1", RequestID: rid(r),
						Detail: map[string]any{"version": float64(1), "kek_version": kek}}),
				}
			}},
		{"updateOrganizationTenant",
			func() *apitest.Response {
				return w.api.Do(t, "PATCH", "/v1/organizations/"+newOrg.Organization.ID+"/tenants/"+newTenant.Tenant.ID, newOrg.AdministratorKey.Key,
					map[string]any{"name": "audited-renamed-new", "display_name": "Audited"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.orgActor(auditRow{Action: "tenant.update", ResourceType: "tenant", ResourceID: newTenant.Tenant.ID, RequestID: rid(r),
					Detail: map[string]any{"name": map[string]any{"from": "audited-new", "to": "audited-renamed-new"}, "display_name": map[string]any{"from": "New Inc", "to": "Audited"}}},
					newOrg.Organization.ID, newOrg.AdministratorKey.KeyID)}
			}},
		{"suspendOrganizationTenant",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/organizations/"+newOrg.Organization.ID+"/tenants/"+newTenant.Tenant.ID+"/suspend", newOrg.AdministratorKey.Key, map[string]any{"reason": "unpaid"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.orgActor(auditRow{Action: "tenant.suspend", ResourceType: "tenant", ResourceID: newTenant.Tenant.ID, RequestID: rid(r), Reason: "unpaid",
					Detail: map[string]any{"from": "active", "to": "suspended"}}, newOrg.Organization.ID, newOrg.AdministratorKey.KeyID)}
			}},
		{"requestOrganizationTenantDeletion",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/organizations/"+newOrg.Organization.ID+"/tenants/"+newTenant.Tenant.ID+"/deletion", newOrg.AdministratorKey.Key,
					map[string]any{"reason": "closing", "confirm_name": "audited-renamed-new"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				var del struct {
					ExecuteAfter time.Time `json:"execute_after"`
				}
				decode(r, &del)
				return []auditRow{f.orgActor(auditRow{Action: "tenant.delete_request", ResourceType: "tenant", ResourceID: newTenant.Tenant.ID, RequestID: rid(r), Reason: "closing",
					Detail: map[string]any{"from": "suspended", "not_before": del.ExecuteAfter.UTC().Format(time.RFC3339)}}, newOrg.Organization.ID, newOrg.AdministratorKey.KeyID)}
			}},
		{"cancelOrganizationTenantDeletion",
			func() *apitest.Response {
				return w.api.Do(t, "DELETE", "/v1/organizations/"+newOrg.Organization.ID+"/tenants/"+newTenant.Tenant.ID+"/deletion", newOrg.AdministratorKey.Key, nil, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.orgActor(auditRow{Action: "tenant.delete_cancel", ResourceType: "tenant", ResourceID: newTenant.Tenant.ID, RequestID: rid(r),
					Detail: map[string]any{}}, newOrg.Organization.ID, newOrg.AdministratorKey.KeyID)}
			}},
		{"reactivateOrganizationTenant",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/organizations/"+newOrg.Organization.ID+"/tenants/"+newTenant.Tenant.ID+"/reactivate", newOrg.AdministratorKey.Key, map[string]any{"reason": "paid"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.orgActor(auditRow{Action: "tenant.reactivate", ResourceType: "tenant", ResourceID: newTenant.Tenant.ID, RequestID: rid(r), Reason: "paid",
					Detail: map[string]any{"from": "suspended", "to": "active"}}, newOrg.Organization.ID, newOrg.AdministratorKey.KeyID)}
			}},
		{"createOrganizationKey",
			func() *apitest.Response {
				oid, err := organization.ParseID(newOrg.Organization.ID)
				if err != nil {
					t.Fatal(err)
				}
				readerAccount = w.api.DB.SeedOrganizationServiceAccount(t, oid, "reader", "organization-auditor")
				return w.api.Do(t, "POST", "/v1/organizations/"+newOrg.Organization.ID+"/keys", newOrg.AdministratorKey.Key, map[string]any{"description": "reader", "service_account": readerAccount}, nil)
			},
			func(r *apitest.Response) []auditRow {
				decode(r, &orgReader)
				return []auditRow{f.orgActor(auditRow{Action: "organization_key.create", ResourceType: "organization_key", ResourceID: orgReader.KeyID, RequestID: rid(r),
					Detail: map[string]any{"roles": []any{"organization-auditor"}, "description": "reader", "service_account_id": readerAccount}}, newOrg.Organization.ID, newOrg.AdministratorKey.KeyID)}
			}},
		{"revokeOrganizationKey",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/organizations/"+newOrg.Organization.ID+"/keys/"+orgReader.KeyID+"/revoke", newOrg.AdministratorKey.Key, map[string]any{"reason": "rotated"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.orgActor(auditRow{Action: "organization_key.revoke", ResourceType: "organization_key", ResourceID: orgReader.KeyID, RequestID: rid(r), Reason: "rotated",
					Detail: map[string]any{"roles": []any{"organization-auditor"}}}, newOrg.Organization.ID, newOrg.AdministratorKey.KeyID)}
			}},
		// Sprint 13.3: the event webhook of an organization. The row holds the host of the address and the state, never the address or a secret.
		{"putOrganizationEventWebhook",
			func() *apitest.Response {
				return w.api.Do(t, "PUT", "/v1/organizations/"+w.org.ID+"/event-webhook", w.org.AdminKey, map[string]any{"url": "https://hooks.example.test/audited"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.orgActor(auditRow{Action: "organization_event_webhook.put", ResourceType: "organization_event_webhook", ResourceID: w.org.ID, RequestID: rid(r),
					Detail: map[string]any{"url_host": "hooks.example.test", "enabled": true}}, w.org.ID, w.org.AdminKeyID)}
			}},
		{"rotateOrganizationEventWebhookSecret",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/organizations/"+w.org.ID+"/event-webhook/rotate-secret", w.org.AdminKey, map[string]any{}, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.orgActor(auditRow{Action: "organization_event_webhook.rotate", ResourceType: "organization_event_webhook", ResourceID: w.org.ID, RequestID: rid(r),
					Detail: map[string]any{"url_host": "hooks.example.test", "enabled": true}}, w.org.ID, w.org.AdminKeyID)}
			}},
		{"deleteOrganizationEventWebhook",
			func() *apitest.Response {
				return w.api.Do(t, "DELETE", "/v1/organizations/"+w.org.ID+"/event-webhook", w.org.AdminKey, nil, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.orgActor(auditRow{Action: "organization_event_webhook.delete", ResourceType: "organization_event_webhook", ResourceID: w.org.ID, RequestID: rid(r),
					Detail: map[string]any{"url_host": "hooks.example.test", "enabled": true}}, w.org.ID, w.org.AdminKeyID)}
			}},
		// Sprint 13.4: the sign-in provider of an organization. The row holds the host of the issuer, the client ID, the number of rules, the state and whether the secret changed.
		{"putOrganizationSigninProvider",
			func() *apitest.Response {
				return w.api.Do(t, "PUT", "/v1/organizations/"+w.org.ID+"/signin-provider", w.org.AdminKey, map[string]any{
					"issuer": "https://idp.example.test/realm", "client_id": "audited-client", "client_secret": strings.Repeat("c", 24),
					"group_rules": []string{"organization:organization-auditor=auditors"}}, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.orgActor(auditRow{Action: "organization_signin_provider.put", ResourceType: "organization_signin_provider", ResourceID: w.org.ID, RequestID: rid(r),
					Detail: map[string]any{"issuer_host": "idp.example.test", "client_id": "audited-client", "rules": float64(1), "enabled": true, "secret_changed": true}}, w.org.ID, w.org.AdminKeyID)}
			}},
		{"deleteOrganizationSigninProvider",
			func() *apitest.Response {
				return w.api.Do(t, "DELETE", "/v1/organizations/"+w.org.ID+"/signin-provider", w.org.AdminKey, nil, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.orgActor(auditRow{Action: "organization_signin_provider.delete", ResourceType: "organization_signin_provider", ResourceID: w.org.ID, RequestID: rid(r),
					Detail: map[string]any{"issuer_host": "idp.example.test", "client_id": "audited-client", "rules": float64(1), "enabled": true, "secret_changed": false}}, w.org.ID, w.org.AdminKeyID)}
			}},
		// Sprint 15.3: the OAuth applications of an organization. The row holds every member and no secret.
		{"putOrganizationOAuthApplication",
			func() *apitest.Response {
				return w.api.Do(t, "PUT", "/v1/organizations/"+w.org.ID+"/oauth-applications/audited-app", w.org.AdminKey, map[string]any{
					"base_url": "https://api.example.test", "authorization_url": "https://auth.example.test/authorize",
					"token_url": "https://auth.example.test/token", "client_id": "audited-client", "client_secret": strings.Repeat("c", 24)}, nil)
			},
			func(r *apitest.Response) []auditRow {
				if err := w.api.Super(t).QueryRow(context.Background(), `SELECT id::text FROM pandokos.organization_oauth_application WHERE name = 'audited-app'`).Scan(&appID); err != nil {
					t.Fatal(err)
				}
				detail := auditedApplication()
				detail["secret_changed"], detail["consents_voided"] = true, false
				return []auditRow{f.orgActor(auditRow{Action: "organization_oauth_application.create", ResourceType: "organization_oauth_application", ResourceID: appID, RequestID: rid(r),
					Detail: detail}, w.org.ID, w.org.AdminKeyID)}
			}},
		// The consent of a connection of the application: started, revoked while it waits for the person, and the
		// connection deleted so that the application can go.
		{"createConnection",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenants/"+tid+"/connections", w.adminKey, map[string]any{
					"name": "audited-consent", "scheme": map[string]any{"type": "oauth2_authorization_code", "application": "audited-app"}}, nil)
			},
			func(r *apitest.Response) []auditRow {
				decode(r, &consentConn)
				return []auditRow{f.tenantActor(auditRow{Action: "connection.create", ResourceType: "connection", ResourceID: consentConn.ID, RequestID: rid(r),
					Detail: map[string]any{"name": "audited-consent", "base_url": "https://api.example.test", "private": false, "enabled": true,
						"scheme": map[string]any{"type": "oauth2_authorization_code", "application": "audited-app"},
						"access": map[string]any{"all": false, "service_accounts": []any{}}}}, tid)}
			}},
		{"startConnectionConsent",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenants/"+tid+"/connections/audited-consent/consent", w.adminKey,
					map[string]any{"return_url": "https://app.example.test/done?x=1"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				var started adminapi.ConnectionConsent
				decode(r, &started)
				return []auditRow{f.tenantActor(auditRow{Action: "connection_consent.start", ResourceType: "connection", ResourceID: consentConn.ID, RequestID: rid(r),
					Detail: map[string]any{"name": "audited-consent", "application": "audited-app", "return_host": "app.example.test",
						"expires_at": started.ExpiresAt.UTC().Format(time.RFC3339)}}, tid)}
			}},
		{"revokeConnectionConsent",
			func() *apitest.Response {
				return w.api.Do(t, "DELETE", "/v1/tenants/"+tid+"/connections/audited-consent/consent", w.adminKey, nil, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.tenantActor(auditRow{Action: "connection_consent.revoke", ResourceType: "connection", ResourceID: consentConn.ID, RequestID: rid(r),
					Detail: map[string]any{"name": "audited-consent", "service_revocation": "nothing_to_revoke"}}, tid)}
			}},
		{"deleteConnection",
			func() *apitest.Response {
				return w.api.Do(t, "DELETE", "/v1/tenants/"+tid+"/connections/audited-consent", w.adminKey, nil, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.tenantActor(auditRow{Action: "connection.delete", ResourceType: "connection", ResourceID: consentConn.ID, RequestID: rid(r),
					Detail: map[string]any{"name": "audited-consent", "base_url": "https://api.example.test", "credential_stored": false}}, tid)}
			}},
		{"deleteOrganizationOAuthApplication",
			func() *apitest.Response {
				return w.api.Do(t, "DELETE", "/v1/organizations/"+w.org.ID+"/oauth-applications/audited-app", w.org.AdminKey, nil, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.orgActor(auditRow{Action: "organization_oauth_application.delete", ResourceType: "organization_oauth_application", ResourceID: appID, RequestID: rid(r),
					Detail: auditedApplication()}, w.org.ID, w.org.AdminKeyID)}
			}},
		{"putOrganizationPseudonymizationExport",
			func() *apitest.Response {
				return w.api.Do(t, "PUT", "/v1/organizations/"+w.org.ID+"/pseudonymization/export", w.org.AdminKey,
					map[string]any{"endpoint": "https://collector.example.test/audited"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.orgActor(auditRow{Action: "organization_pseudonymization_export.update", ResourceType: "organization_pseudonymization_export",
					ResourceID: w.org.ID, RequestID: rid(r), Detail: map[string]any{"endpoint_host": map[string]any{"from": nil, "to": "collector.example.test"}}}, w.org.ID, w.org.AdminKeyID)}
			}},
		{"deleteOrganizationPseudonymizationExport",
			func() *apitest.Response {
				return w.api.Do(t, "DELETE", "/v1/organizations/"+w.org.ID+"/pseudonymization/export", w.org.AdminKey, nil, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.orgActor(auditRow{Action: "organization_pseudonymization_export.delete", ResourceType: "organization_pseudonymization_export",
					ResourceID: w.org.ID, RequestID: rid(r), Detail: map[string]any{"endpoint_host": "collector.example.test"}}, w.org.ID, w.org.AdminKeyID)}
			}},
		{"suspendOrganization",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/organizations/"+newOrg.Organization.ID+"/suspend", w.platform, map[string]any{"reason": "unpaid"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				return f.inBoth(newOrg.Organization.ID, []auditRow{{Action: "organization.suspend", ResourceType: "organization", ResourceID: newOrg.Organization.ID, RequestID: rid(r), Reason: "unpaid",
					Detail: map[string]any{"from": "active", "to": "suspended", "tenants_changed": float64(1)}}})
			}},
		{"reactivateOrganization",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/organizations/"+newOrg.Organization.ID+"/reactivate", w.platform, map[string]any{"reason": "paid"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				return f.inBoth(newOrg.Organization.ID, []auditRow{{Action: "organization.reactivate", ResourceType: "organization", ResourceID: newOrg.Organization.ID, RequestID: rid(r), Reason: "paid",
					Detail: map[string]any{"from": "suspended", "to": "active", "tenants_changed": float64(1)}}})
			}},
		{"requestOrganizationDeletion",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/organizations/"+closing.ID+"/deletion", w.platform, map[string]any{"reason": "closing", "confirm_name": closing.Name}, nil)
			},
			func(r *apitest.Response) []auditRow {
				return f.inBoth(closing.ID, []auditRow{{Action: "organization.delete_request", ResourceType: "organization", ResourceID: closing.ID, RequestID: rid(r), Reason: "closing",
					Detail: map[string]any{"from": "active", "to": "deleting", "tenants_changed": float64(0)}}})
			}},
		{"suspendTenant",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenants/"+tid+"/suspend", w.platform, map[string]any{"reason": "unpaid"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				// A tenant of an organization: the row is in the log of the organization too.
				return f.inBoth(w.org.ID, []auditRow{{Action: "tenant.suspend", ResourceType: "tenant", ResourceID: tid, RequestID: rid(r), Reason: "unpaid",
					Detail: map[string]any{"from": "active", "to": "suspended"}}})
			}},
		{"reactivateTenant",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenants/"+tid+"/reactivate", w.platform, map[string]any{"reason": "test"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				// A tenant of an organization: the row is in the log of the organization too.
				return f.inBoth(w.org.ID, []auditRow{{Action: "tenant.reactivate", ResourceType: "tenant", ResourceID: tid, RequestID: rid(r), Reason: "test",
					Detail: map[string]any{"from": "suspended", "to": "active"}}})
			}},
		{"setTenantTimeZone", // sprint 5.3: the tenant changes its own time zone; the change is pending, the zone in force is the default
			func() *apitest.Response {
				return w.api.Do(t, "PUT", "/v1/tenants/"+tid+"/time-zone", w.adminKey, map[string]any{"time_zone": "Europe/Rome"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				var z adminapi.TenantTimeZone
				decode(r, &z)
				var effective any
				if z.EffectiveFrom != nil {
					effective = rfc(z.EffectiveFrom.UTC())
				}
				return []auditRow{f.tenantActor(auditRow{Action: "tenant.time_zone_update", ResourceType: "tenant", ResourceID: tid, RequestID: rid(r),
					Detail: map[string]any{"from": "", "to": "Europe/Rome", "in_force": z.InForce, "effective_from": effective}}, tid)}
			}},
		// Sprint 5.4: the tenant's price lists and its active currency (section 5.9).
		{"createPriceListVersion",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenants/"+tid+"/prices", w.adminKey, map[string]any{"provider": cat.Provider.Name, "model": cat.All.Name, "currency": "EUR",
					"valid_from": rfc(priceStart), "note": "negotiated", "rates": []map[string]any{{"category": "input", "threshold": 0, "rate": "2.50"}, {"category": "output", "threshold": 0, "rate": "10"}}}, nil)
			},
			func(r *apitest.Response) []auditRow {
				decode(r, &newPrice)
				return []auditRow{f.tenantActor(auditRow{Action: "tenant_price.create", ResourceType: "tenant_price_version", ResourceID: newPrice.ID, RequestID: rid(r),
					Detail: map[string]any{"provider": cat.Provider.Name, "model": cat.All.Name, "model_id": cat.All.ID, "currency": "EUR", "kind": "price", "valid_from": rfc(priceStart),
						"rates": []any{map[string]any{"category": "input", "threshold": float64(0), "rate": "2.5"}, map[string]any{"category": "output", "threshold": float64(0), "rate": "10"}}}}, tid)}
			}},
		{"setActiveCurrency", // the list of the step above makes EUR acceptable; the change is pending
			func() *apitest.Response {
				return w.api.Do(t, "PUT", "/v1/tenants/"+tid+"/active-currency", w.adminKey, map[string]any{"currency": "EUR"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				var c adminapi.ActiveCurrency
				decode(r, &c)
				var effective any
				if c.EffectiveFrom != nil {
					effective = rfc(c.EffectiveFrom.UTC())
				}
				return []auditRow{f.tenantActor(auditRow{Action: "tenant.active_currency_update", ResourceType: "tenant", ResourceID: tid, RequestID: rid(r),
					Detail: map[string]any{"from": "", "to": "EUR", "in_force": c.InForce, "effective_from": effective, "inactive_limits": float64(1)}}, tid)}
			}},
		{"deletePriceListVersion",
			func() *apitest.Response {
				// A second scheduled version, seeded without an audit row, which the deletion removes; the
				// first stays, so that the tenant keeps a list in EUR.
				id, err := tenant.ParseID(tid)
				if err != nil {
					t.Fatal(err)
				}
				otherPrice.ID = w.api.DB.SeedTenantPrice(t, id, "EUR", cat.Provider.Name, cat.All.Name, priceStart.Add(time.Hour))
				return w.api.Do(t, "DELETE", "/v1/tenants/"+tid+"/prices/"+otherPrice.ID, w.adminKey, nil, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.tenantActor(auditRow{Action: "tenant_price.delete", ResourceType: "tenant_price_version", ResourceID: otherPrice.ID, RequestID: rid(r),
					Detail: map[string]any{"provider": cat.Provider.Name, "model": cat.All.Name, "model_id": cat.All.ID, "currency": "EUR", "kind": "price", "valid_from": rfc(priceStart.Add(time.Hour))}}, tid)}
			}},
		// Sprint 4.3: custom roles and support actions.
		{"createRole",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenants/"+tid+"/roles", w.adminKey, map[string]any{
					"name": "audited-role", "description": "for the audit", "permissions": []string{"usage:read", "member:read"}}, nil)
			},
			func(r *apitest.Response) []auditRow {
				decode(r, &newRole)
				return []auditRow{f.tenantActor(auditRow{Action: "role.create", ResourceType: "role", ResourceID: newRole.ID, RequestID: rid(r),
					Detail: map[string]any{"name": "audited-role", "permissions": []any{"member:read", "usage:read"}}}, tid)}
			}},
		{"updateRole",
			func() *apitest.Response {
				return w.api.Do(t, "PATCH", "/v1/tenants/"+tid+"/roles/audited-role", w.adminKey, map[string]any{
					"description": "changed", "permissions": []string{"usage:read"}, "reason": "narrowed"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.tenantActor(auditRow{Action: "role.update", ResourceType: "role", ResourceID: newRole.ID, RequestID: rid(r), Reason: "narrowed",
					Detail: map[string]any{
						"description": map[string]any{"from": "for the audit", "to": "changed"},
						"permissions": map[string]any{"added": []any{}, "removed": []any{"member:read"}},
					}}, tid)}
			}},
		{"deactivateRole",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenants/"+tid+"/roles/audited-role/deactivate", w.adminKey, map[string]any{"reason": "not needed now"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.tenantActor(auditRow{Action: "role.deactivate", ResourceType: "role", ResourceID: newRole.ID, RequestID: rid(r), Reason: "not needed now", Detail: map[string]any{}}, tid)}
			}},
		{"activateRole",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenants/"+tid+"/roles/audited-role/activate", w.adminKey, map[string]any{"reason": "needed again"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.tenantActor(auditRow{Action: "role.activate", ResourceType: "role", ResourceID: newRole.ID, RequestID: rid(r), Reason: "needed again", Detail: map[string]any{}}, tid)}
			}},
		{"deleteRole",
			func() *apitest.Response {
				return w.api.Do(t, "DELETE", "/v1/tenants/"+tid+"/roles/audited-role", w.adminKey, nil, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.tenantActor(auditRow{Action: "role.delete", ResourceType: "role", ResourceID: newRole.ID, RequestID: rid(r), Detail: map[string]any{"permissions": []any{"usage:read"}}}, tid)}
			}},
		{"openSupportAction",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenant-support/"+tid+"/actions", w.platform, map[string]any{
					"permissions": []string{"member:read"}, "reason": "audited visit", "duration_seconds": 600}, nil)
			},
			func(r *apitest.Response) []auditRow {
				decode(r, &newAction)
				detail := map[string]any{"permissions": []any{"member:read"}, "expires_at": rfc(newAction.ExpiresAt)}
				return []auditRow{
					f.platActor(auditRow{Action: "support_action.open", ResourceType: "support_action", ResourceID: newAction.ID, RequestID: rid(r), Reason: "audited visit",
						Detail: map[string]any{"permissions": detail["permissions"], "expires_at": detail["expires_at"], "tenant_id": tid}}),
					func() auditRow {
						row := f.platActor(auditRow{Action: "support_action.open", ResourceType: "support_action", ResourceID: newAction.ID, RequestID: rid(r), Reason: "audited visit", Detail: detail})
						row.Log, row.TenantID = "tenant", tid
						return row
					}(),
				}
			}},
		{"closeSupportAction",
			func() *apitest.Response {
				return w.api.Do(t, "POST", "/v1/tenant-support/"+tid+"/actions/"+newAction.ID+"/close", w.platform, map[string]any{"reason": "done"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{
					f.platActor(auditRow{Action: "support_action.close", ResourceType: "support_action", ResourceID: newAction.ID, RequestID: rid(r), Reason: "done",
						Detail: map[string]any{"tenant_id": tid}}),
					func() auditRow {
						row := f.platActor(auditRow{Action: "support_action.close", ResourceType: "support_action", ResourceID: newAction.ID, RequestID: rid(r), Reason: "done", Detail: map[string]any{}})
						row.Log, row.TenantID = "tenant", tid
						return row
					}(),
				}
			}},
		{"endSupportAction",
			func() *apitest.Response {
				// An action of the platform that the audited steps did not open, for the tenant to end.
				id, err := tenant.ParseID(tid)
				if err != nil {
					t.Fatal(err)
				}
				endedAction = w.api.DB.SupportAction(t, id, "platform", f.platID, "to be ended", time.Hour, "member:read")
				return w.api.Do(t, "POST", "/v1/tenants/"+tid+"/support-actions/"+endedAction+"/end", w.adminKey, map[string]any{"reason": "enough"}, nil)
			},
			func(r *apitest.Response) []auditRow {
				return []auditRow{f.tenantActor(auditRow{Action: "support_action.end", ResourceType: "support_action", ResourceID: endedAction, RequestID: rid(r), Reason: "enough", Detail: map[string]any{}}, tid)}
			}},
	}
}

// TestEveryChangeIsAudited is T-281, extended in sprint 2.1 (T-343): the ten mutating operations
// on credentials write the rows of section 5.10, and createTenant writes data_key.create.
func TestEveryChangeIsAudited(t *testing.T) {
	t.Parallel()
	f := newFixtures(t, withConsents())
	api := f.w.api
	f.catalogue(t) // writes platform audit rows: before the rows that exist are marked seen
	steps := f.steps(t)
	seen := seenIDs(t, api)

	byOp := map[string]bool{}
	for _, s := range steps {
		byOp[s.op] = true
	}
	for _, op := range adminapi.Operations {
		if op.Method != "GET" && !byOp[op.ID] && !catalogueMutations[op.ID] && !issuerMutations[op.ID] && !limitMutations[op.ID] && !peopleMutations[op.ID] && !identityMutations[op.ID] && !reportsMutations[op.ID] && !lifecycleMutations[op.ID] && !eventsMutations[op.ID] && !policyMutations[op.ID] && !vaultMutations[op.ID] {
			t.Errorf("the mutating operation %s has no audit step: add it (the catalogue operations are in TestCatalogAudit, the token issuer operations in TestIssuerAudit)", op.ID)
		}
	}

	for _, s := range steps {
		resp := s.do()
		if resp.Status != 200 && resp.Status != 201 && resp.Status != 204 {
			t.Fatalf("%s: status %d\n%s", s.op, resp.Status, resp.Body)
		}
		want := s.want(resp)
		sort.Slice(want, func(i, j int) bool {
			if want[i].Log != want[j].Log {
				return want[i].Log < want[j].Log
			}
			return want[i].Action < want[j].Action
		})
		got := newRows(t, api, seen)
		if len(got) != len(want) {
			t.Errorf("%s: %d audit rows, want %d: %+v", s.op, len(got), len(want), got)
			continue
		}
		for i := range want {
			g, w := got[i], want[i]
			g.ID = ""
			if w.ActorType == "service_account" && w.ActorName == "" && w.ActorID == w.KeyID {
				// A key of an organization acts as its service account (sprint 13.2): the row names the account.
				var account, name string
				if err := api.Super(t).QueryRow(ctx(t), `SELECT a.id::text, a.name FROM pandokos.organization_key k JOIN pandokos.organization_service_account a
					ON a.organization_id = k.organization_id AND a.id = k.service_account_id WHERE k.key_id = $1`, w.KeyID).Scan(&account, &name); err != nil {
					t.Fatalf("%s: the account of key %s: %v", s.op, w.KeyID, err)
				}
				w.ActorID, w.ActorName = account, name
			}
			if !reflect.DeepEqual(g, w) {
				t.Errorf("%s: row %d\n got %+v\nwant %+v", s.op, i, g, w)
			}
		}
	}

	// A repeat that changes nothing writes nothing.
	repeats := []struct {
		name string
		do   func() *apitest.Response
	}{
		{"suspend", func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenants/"+f.frozen.ID+"/suspend", api.PlatformKey(), map[string]any{"reason": "test"}, nil)
		}},
		{"reactivate an active tenant", func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenants/"+f.w.tenant.ID+"/reactivate", api.PlatformKey(), map[string]any{"reason": "test"}, nil)
		}},
		{"enable an enabled account", func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenants/"+f.w.tenant.ID+"/service-accounts/"+f.w.sa.ID+"/enable", f.w.adminKey, nil, nil)
		}},
		{"disable a disabled account", func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenants/"+f.w.tenant.ID+"/service-accounts/"+f.dormant.ID+"/disable", f.w.adminKey, nil, nil)
		}},
		{"revoke a revoked key", func() *apitest.Response {
			return api.Do(t, "POST", "/v1/platform-keys/"+f.w.platformK.Key.ID+"/revoke", api.PlatformKey(), nil, nil)
		}},
		{"update to the same values", func() *apitest.Response {
			return api.PatchTenant(t, f.w.tenant.ID, map[string]any{"name": f.w.tenant.Name})
		}},
		{"update an account to the same values", func() *apitest.Response {
			return api.Do(t, "PATCH", "/v1/tenants/"+f.w.tenant.ID+"/service-accounts/"+f.w.sa.ID, f.w.adminKey, map[string]any{"name": "worker"}, nil)
		}},
	}
	// The key that the "revoke a revoked key" repeat needs is revoked first, and that revocation
	// is itself audited: take it out of the picture.
	if resp := api.Do(t, "POST", "/v1/platform-keys/"+f.w.platformK.Key.ID+"/revoke", api.PlatformKey(), nil, nil); resp.Status != 200 {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
	newRows(t, api, seen)
	for _, r := range repeats {
		resp := r.do()
		if resp.Status != 200 {
			t.Errorf("%s: status %d\n%s", r.name, resp.Status, resp.Body)
		}
		if rows := newRows(t, api, seen); len(rows) != 0 {
			t.Errorf("%s wrote audit rows: %+v", r.name, rows)
		}
	}
	// Revoking a virtual key twice.
	k, err := api.Client(f.w.adminKey).CreateVirtualKey(ctx(t), adminapi.CreateVirtualKeyInput{Tenant: f.w.tenant.ID, Body: adminapi.VirtualKeyCreate{ServiceAccountID: f.w.sa.ID}})
	if err != nil {
		t.Fatal(err)
	}
	newRows(t, api, seen)
	for i := 0; i < 2; i++ {
		resp := api.Do(t, "POST", "/v1/tenants/"+f.w.tenant.ID+"/virtual-keys/"+k.Key.ID+"/revoke", f.w.adminKey, nil, nil)
		if resp.Status != 200 {
			t.Fatalf("%d %s", resp.Status, resp.Body)
		}
		rows := newRows(t, api, seen)
		if (i == 0) != (len(rows) == 1) || len(rows) > 1 {
			t.Errorf("revocation %d wrote %d rows", i, len(rows))
		}
	}

	// Reads write nothing: every GET operation, with a key that is allowed to make it. The role and the
	// support action that the reads of sprint 4.3 name are made without an audit row.
	readTenant, err := tenant.ParseID(f.w.tenant.ID)
	if err != nil {
		t.Fatal(err)
	}
	readRole := api.DB.CustomRole(t, readTenant, "read-only-probe", authz.MemberRead)
	readAction := api.DB.SupportAction(t, readTenant, "platform", f.platID, "probe", time.Hour, authz.MemberRead)
	orgAction := text(object(t, "open", f.w.org.Do(t, "POST", "/tenants/"+f.w.tenant.ID+"/support-actions",
		map[string]any{"reason": "probe", "permissions": []string{authz.MemberRead}}, newIdem()), 201), "id")
	const readConnection = "read-probe"
	if r := api.Do(t, "POST", "/v1/tenants/"+f.w.tenant.ID+"/connections", f.w.adminKey, map[string]any{
		"name": readConnection, "base_url": "https://api.example.test", "scheme": map[string]any{"type": "bearer"}}, nil); r.Status != 201 {
		t.Fatalf("creating the connection that is read: %d %s", r.Status, r.Body)
	}
	newRows(t, api, seen)
	for _, op := range adminapi.Operations {
		if op.Method != "GET" || op.Public || op.Permission == authz.SessionSelf {
			continue // sprint 4.2: the public operations and those of one's own session are not made with a key
		}
		key := f.w.adminKey
		switch perm, _ := authz.Lookup(op.Permission); perm.Scope {
		case authz.ScopePlatform:
			key = api.PlatformKey()
		case authz.ScopeOrganization:
			key = f.w.org.AdminKey
		}
		// The reads of a user or a member (sprint 4.2) name a user that exists: a platform user, or a
		// member that the tenant manages.
		params := f.w.params()
		params.Role, params.SupportAction = readRole, readAction
		params.OrganizationKey = f.w.org.AdminKeyID
		params.Connection = readConnection
		if strings.HasPrefix(op.Path, "/v1/organizations/") && strings.Contains(op.Path, "/support-actions") {
			params.SupportAction = orgAction
		}
		if strings.Contains(op.Path, "{user}") {
			if strings.HasPrefix(op.Path, "/v1/users") {
				params.User = api.DB.PlatformUser(t, apitest.UniqueName("reader"), nil).ID
			} else {
				tid, err := tenant.ParseID(f.w.tenant.ID)
				if err != nil {
					t.Fatal(err)
				}
				params.User = api.DB.TenantUser(t, tid, apitest.UniqueName("reader"), []string{"tenant-admin"}).ID
			}
		}
		c := apitest.CallFor(t, op, params)
		// The tenant of the fixture is active: it has no deletion (404), and no log kept for a deleted tenant (409).
		// The webhook and the sign-in provider of the steps are deleted by them (404).
		want := map[string]int{"getTenantDeletion": 404, "getOrganizationTenantDeletion": 404, "getDeletedTenantAuditHead": 409, "exportDeletedTenantAuditEvents": 409, "getOrganizationEventWebhook": 404, "getOrganizationSigninProvider": 404, "getOrganizationOAuthApplication": 404,
			"getOrganizationPseudonymizationExport":       404,
			"listOrganizationOAuthApplicationConnections": 404,
			// The fixture has no policy of pseudonymization.
			"getPolicy": 404, "getPolicyContent": 404}[op.ID]
		if want == 0 {
			want = 200
		}
		if resp := api.Do(t, c.Method, c.Path, key, c.Body, nil); resp.Status != want {
			t.Errorf("%s: status %d, want %d\n%s", op.ID, resp.Status, want, resp.Body)
		}
	}
	var written []auditRow
	for _, r := range newRows(t, api, seen) {
		// The exports of usage totals and of the events of an organization are recorded by design (sprint 13.3, sections 5.7 and 5.9).
		if r.Action != "organization_usage.export" && r.Action != "platform_usage.export" && r.Action != "organization_event.export" {
			written = append(written, r)
		}
	}
	if len(written) != 0 {
		t.Errorf("a read wrote audit rows: %+v", written)
	}
	// And nothing in the logs of the rows holds a key.
	for _, r := range auditRows(t, api) {
		testutil.AssertAbsent(t, "audit row "+r.Action, fmt.Sprintf("%+v", r), api.Secrets()...)
	}
}

// TestAuditIsAtomic is T-282, extended in sprint 2.1 (T-343): with an audit insert that fails,
// every mutating operation, the credential operations too, answers 500 and leaves every table
// as it was.
func TestAuditIsAtomic(t *testing.T) {
	t.Parallel()
	f := newFixtures(t, withConsents())
	api := f.w.api
	w := f.w
	tid := f.w.tenant.ID
	exp := time.Now().Add(6 * time.Hour).UTC().Truncate(time.Second)
	cat := f.catalogue(t)
	seededPrice := func() string {
		id, err := tenant.ParseID(tid)
		if err != nil {
			t.Fatal(err)
		}
		return w.api.DB.SeedTenantPrice(t, id, "EUR", cat.Provider.Name, cat.All.Name, time.Now().Add(72*time.Hour))
	}
	scheduled := seededPrice() // for the deletion, and a list in EUR for the change of the currency

	// What the organization's calls act on: a tenant to suspend, one to reactivate, one to delete and one whose deletion
	// is to be cancelled, and a key to revoke, all made by the organization's administrator.
	orgTenant := func(prefix string) (id, name string) {
		name = apitest.UniqueName(prefix)
		id, _ = w.org.Tenant(t, name)
		return id, name
	}
	atomicSuspend, _ := orgTenant("atomic-osusp")
	atomicReactivate, _ := orgTenant("atomic-oreact")
	atomicDelete, atomicDeleteName := orgTenant("atomic-odel")
	atomicCancel, atomicCancelName := orgTenant("atomic-ocancel")
	if r := w.org.Do(t, "POST", "/tenants/"+atomicReactivate+"/suspend", map[string]any{"reason": "atomic"}, nil); r.Status != 200 {
		t.Fatalf("suspending the tenant to reactivate: %d %s", r.Status, r.Body)
	}
	if r := w.org.Do(t, "POST", "/tenants/"+atomicCancel+"/deletion", map[string]any{"reason": "atomic", "confirm_name": atomicCancelName}, nil); r.Status != 200 && r.Status != 201 && r.Status != 202 {
		t.Fatalf("requesting the deletion to cancel: %d %s", r.Status, r.Body)
	}
	atomicOrgID, err := organization.ParseID(w.org.ID)
	if err != nil {
		t.Fatal(err)
	}
	atomicAccount := w.api.DB.SeedOrganizationServiceAccount(t, atomicOrgID, "atomic-reader", "organization-auditor")
	atomicOrgKey := decode[adminapi.OrganizationAPIKeyCreated](t, w.org.Do(t, "POST", "/keys", map[string]any{"description": "atomic", "service_account": atomicAccount}, nil), 201)
	// The webhook exists, and so does the key of the organization that sealed its secret: the calls below change nothing else.
	decode[adminapi.OrganizationEventWebhookCreated](t, w.org.Do(t, "PUT", "/event-webhook", map[string]any{"url": "https://hooks.example.test/atomic"}, nil), 200)
	if r := w.org.Do(t, "PUT", "/signin-provider", map[string]any{"issuer": "https://idp.example.test/realm", "client_id": "atomic-client", "client_secret": strings.Repeat("c", 24)}, nil); r.Status != 200 {
		t.Fatalf("registering the sign-in provider: %d %s", r.Status, r.Body)
	}

	// A consent that waits for the person, at an application of its own: the other one must stay free to be deleted.
	if r := w.org.Do(t, "PUT", "/oauth-applications/atomic-consent-app", map[string]any{"base_url": "https://api.example.test",
		"authorization_url": "https://auth.example.test/authorize", "token_url": "https://auth.example.test/token",
		"client_id": "pandokos", "client_secret": strings.Repeat("c", 24)}, nil); r.Status != 200 {
		t.Fatalf("the application of the consent: %d %s", r.Status, r.Body)
	}
	if r := api.Do(t, "POST", "/v1/tenants/"+tid+"/connections", f.w.adminKey, map[string]any{"name": "atomic-consent",
		"scheme": map[string]any{"type": "oauth2_authorization_code", "application": "atomic-consent-app"}}, nil); r.Status != 201 {
		t.Fatalf("creating the connection of the consent: %d %s", r.Status, r.Body)
	}
	if r := api.Do(t, "POST", "/v1/tenants/"+tid+"/connections/atomic-consent/consent", f.w.adminKey, nil, nil); r.Status != 200 {
		t.Fatalf("starting the consent: %d %s", r.Status, r.Body)
	}

	// What the role and support calls act on, made before the failing trigger exists.
	if r := api.Do(t, "POST", "/v1/tenants/"+tid+"/roles", f.w.adminKey, map[string]any{"name": "atomic-role", "permissions": []string{"usage:read"}}, nil); r.Status != 201 {
		t.Fatalf("creating the role: %d %s", r.Status, r.Body)
	}
	if r := api.Do(t, "POST", "/v1/tenants/"+tid+"/roles", f.w.adminKey, map[string]any{"name": "atomic-off", "permissions": []string{"usage:read"}}, nil); r.Status != 201 {
		t.Fatalf("creating the second role: %d %s", r.Status, r.Body)
	}
	if r := api.Do(t, "POST", "/v1/tenants/"+tid+"/roles/atomic-off/deactivate", f.w.adminKey, map[string]any{"reason": "atomic"}, nil); r.Status != 200 {
		t.Fatalf("deactivating the second role: %d %s", r.Status, r.Body)
	}
	parsed, err := tenant.ParseID(tid)
	if err != nil {
		t.Fatal(err)
	}
	openAction := api.DB.SupportAction(t, parsed, "platform", f.platID, "atomic", time.Hour, "member:read")
	if r := w.org.Do(t, "PUT", "/oauth-applications/atomic-app", map[string]any{"base_url": "https://api.example.test", "authorization_url": "https://auth.example.test/authorize",
		"token_url": "https://auth.example.test/token", "client_id": "pandokos", "client_secret": strings.Repeat("c", 24)}, nil); r.Status != 200 {
		t.Fatalf("the atomic application: %d %s", r.Status, r.Body)
	}
	if r := w.org.Do(t, "PUT", "/pseudonymization/export", map[string]any{"endpoint": "https://collector.example.test"}, nil); r.Status != 200 {
		t.Fatalf("the atomic destination of the export: %d %s", r.Status, r.Body)
	}
	if r := api.Do(t, "POST", "/v1/tenants/"+tid+"/connections", f.w.adminKey, map[string]any{"name": "atomic-conn", "base_url": "https://api.example.test", "scheme": map[string]any{"type": "bearer"}}, nil); r.Status != 201 {
		t.Fatalf("creating the connection: %d %s", r.Status, r.Body)
	}
	if r := api.Do(t, "PUT", "/v1/tenants/"+tid+"/connections/atomic-conn/credential", f.w.adminKey, map[string]any{"secret": "synthetic-atomic-value-0001"}, nil); r.Status != 200 {
		t.Fatalf("writing its credential: %d %s", r.Status, r.Body)
	}

	// Two scopes of pseudonymization, one with a person: what the vault's calls act on.
	vault := func(method, path string, body any) func() *apitest.Response {
		return func() *apitest.Response {
			return api.Do(t, method, "/v1/tenants/"+tid+"/pseudonymization"+path, w.adminKey, body, nil)
		}
	}
	for _, scope := range []string{"atomic", "atomic-other"} {
		if r := vault("POST", "/people/register", map[string]any{"scope": scope, "people": []any{map[string]any{"id": "person-1", "names": []any{map[string]any{"text": "Mario Rossi"}}}}})(); r.Status != 200 {
			t.Fatalf("registering a person in %s: %d %s", scope, r.Status, r.Body)
		}
	}

	calls := map[string]func() *apitest.Response{
		"createRole": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenants/"+tid+"/roles", f.w.adminKey, map[string]any{"name": "atomic-new-role", "permissions": []string{"usage:read"}}, nil)
		},
		"updateRole": func() *apitest.Response {
			return api.Do(t, "PATCH", "/v1/tenants/"+tid+"/roles/atomic-role", f.w.adminKey, map[string]any{"description": "changed"}, nil)
		},
		"deactivateRole": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenants/"+tid+"/roles/atomic-role/deactivate", f.w.adminKey, map[string]any{"reason": "atomic"}, nil)
		},
		"activateRole": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenants/"+tid+"/roles/atomic-off/activate", f.w.adminKey, map[string]any{"reason": "atomic"}, nil)
		},
		"deleteRole": func() *apitest.Response {
			return api.Do(t, "DELETE", "/v1/tenants/"+tid+"/roles/atomic-role", f.w.adminKey, nil, nil)
		},
		"openSupportAction": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenant-support/"+tid+"/actions", api.PlatformKey(), map[string]any{"permissions": []string{"member:read"}, "reason": "atomic"}, nil)
		},
		"closeSupportAction": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenant-support/"+tid+"/actions/"+openAction+"/close", api.PlatformKey(), map[string]any{"reason": "atomic"}, nil)
		},
		"endSupportAction": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenants/"+tid+"/support-actions/"+openAction+"/end", f.w.adminKey, map[string]any{"reason": "atomic"}, nil)
		},
		"createPriceListVersion": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenants/"+tid+"/prices", f.w.adminKey, map[string]any{"provider": cat.Provider.Name, "model": cat.All.Name, "currency": "EUR",
				"valid_from": rfc(time.Now().Add(96 * time.Hour)), "rates": []map[string]any{{"category": "input", "threshold": 0, "rate": "1"}}}, nil)
		},
		"deletePriceListVersion": func() *apitest.Response {
			return api.Do(t, "DELETE", "/v1/tenants/"+tid+"/prices/"+scheduled, f.w.adminKey, nil, nil)
		},
		"setActiveCurrency": func() *apitest.Response {
			return api.Do(t, "PUT", "/v1/tenants/"+tid+"/active-currency", f.w.adminKey, map[string]any{"currency": "EUR"}, nil)
		},
		"createOrganization": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/organizations", api.PlatformKey(), map[string]any{"name": "atomic-new", "max_tenants": 1}, nil)
		},
		"updateOrganization": func() *apitest.Response {
			return api.Do(t, "PATCH", "/v1/organizations/"+f.closing.ID, api.PlatformKey(), map[string]any{"display_name": "atomic"}, nil)
		},
		"suspendOrganization": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/organizations/"+f.closing.ID+"/suspend", api.PlatformKey(), map[string]any{"reason": "atomic"}, nil)
		},
		"reactivateOrganization": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/organizations/"+f.dormantOrg.ID+"/reactivate", api.PlatformKey(), map[string]any{"reason": "atomic"}, nil)
		},
		"requestOrganizationDeletion": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/organizations/"+f.closing.ID+"/deletion", api.PlatformKey(), map[string]any{"reason": "atomic", "confirm_name": f.closing.Name}, nil)
		},
		"createOrganizationAdministrator": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/organizations/"+f.closing.ID+"/administrators", api.PlatformKey(), map[string]any{"name": "atomic", "description": "atomic"}, nil)
		},
		"rotateOrganizationKey": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/organizations/"+f.closing.ID+"/key-versions", api.PlatformKey(), nil, nil)
		},
		"createOrganizationTenant": func() *apitest.Response {
			return f.closing.Do(t, "POST", "/tenants", map[string]any{"name": "atomic-new"}, nil)
		},
		"suspendOrganizationTenant": func() *apitest.Response {
			return w.org.Do(t, "POST", "/tenants/"+atomicSuspend+"/suspend", map[string]any{"reason": "atomic"}, nil)
		},
		"reactivateOrganizationTenant": func() *apitest.Response {
			return w.org.Do(t, "POST", "/tenants/"+atomicReactivate+"/reactivate", map[string]any{"reason": "atomic"}, nil)
		},
		"requestOrganizationTenantDeletion": func() *apitest.Response {
			return w.org.Do(t, "POST", "/tenants/"+atomicDelete+"/deletion", map[string]any{"reason": "atomic", "confirm_name": atomicDeleteName}, nil)
		},
		"cancelOrganizationTenantDeletion": func() *apitest.Response {
			return w.org.Do(t, "DELETE", "/tenants/"+atomicCancel+"/deletion", nil, nil)
		},
		"createOrganizationKey": func() *apitest.Response {
			return w.org.Do(t, "POST", "/keys", map[string]any{"description": "atomic-new", "service_account": atomicAccount}, nil)
		},
		"revokeOrganizationKey": func() *apitest.Response {
			return w.org.Do(t, "POST", "/keys/"+atomicOrgKey.KeyID+"/revoke", nil, nil)
		},
		"putOrganizationEventWebhook": func() *apitest.Response {
			return w.org.Do(t, "PUT", "/event-webhook", map[string]any{"url": "https://hooks.example.test/atomic-changed", "enabled": false}, nil)
		},
		"rotateOrganizationEventWebhookSecret": func() *apitest.Response {
			return w.org.Do(t, "POST", "/event-webhook/rotate-secret", map[string]any{}, nil)
		},
		"deleteOrganizationEventWebhook": func() *apitest.Response {
			return w.org.Do(t, "DELETE", "/event-webhook", nil, nil)
		},
		"putOrganizationOAuthApplication": func() *apitest.Response {
			return w.org.Do(t, "PUT", "/oauth-applications/atomic-app", map[string]any{"base_url": "https://api.example.test", "authorization_url": "https://auth.example.test/authorize",
				"token_url": "https://auth.example.test/token", "client_id": "pandokos", "description": "changed"}, nil)
		},
		"putOrganizationPseudonymizationExport": func() *apitest.Response {
			return w.org.Do(t, "PUT", "/pseudonymization/export", map[string]any{"endpoint": "https://other.example.test"}, nil)
		},
		"deleteOrganizationPseudonymizationExport": func() *apitest.Response {
			return w.org.Do(t, "DELETE", "/pseudonymization/export", nil, nil)
		},
		"startConnectionConsent": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenants/"+tid+"/connections/atomic-consent/consent", f.w.adminKey, nil, nil)
		},
		"revokeConnectionConsent": func() *apitest.Response {
			return api.Do(t, "DELETE", "/v1/tenants/"+tid+"/connections/atomic-consent/consent", f.w.adminKey, nil, nil)
		},
		"deleteOrganizationOAuthApplication": func() *apitest.Response {
			return w.org.Do(t, "DELETE", "/oauth-applications/atomic-app", nil, nil)
		},
		"putOrganizationSigninProvider": func() *apitest.Response {
			return w.org.Do(t, "PUT", "/signin-provider", map[string]any{"issuer": "https://idp.example.test/realm", "client_id": "atomic-changed"}, nil)
		},
		"deleteOrganizationSigninProvider": func() *apitest.Response {
			return w.org.Do(t, "DELETE", "/signin-provider", nil, nil)
		},
		"updateOrganizationTenant": func() *apitest.Response {
			return api.PatchTenant(t, tid, map[string]any{"display_name": "atomic"})
		},
		"suspendTenant": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenants/"+tid+"/suspend", api.PlatformKey(), map[string]any{"reason": "test"}, nil)
		},
		"reactivateTenant": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenants/"+f.frozen.ID+"/reactivate", api.PlatformKey(), map[string]any{"reason": "test"}, nil)
		},
		"setTenantTimeZone": func() *apitest.Response {
			return api.Do(t, "PUT", "/v1/tenants/"+tid+"/time-zone", f.w.adminKey, map[string]any{"time_zone": "Asia/Tokyo"}, nil)
		},
		"createServiceAccount": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenants/"+tid+"/service-accounts", f.w.adminKey, map[string]any{"name": "atomic-sa", "roles": []string{"inference"}}, nil)
		},
		"updateServiceAccount": func() *apitest.Response {
			return api.Do(t, "PATCH", "/v1/tenants/"+tid+"/service-accounts/"+f.w.sa.ID, f.w.adminKey, map[string]any{"description": "changed", "roles": []string{}}, nil)
		},
		"disableServiceAccount": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenants/"+tid+"/service-accounts/"+f.w.sa.ID+"/disable", f.w.adminKey, nil, nil)
		},
		"enableServiceAccount": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenants/"+tid+"/service-accounts/"+f.dormant.ID+"/enable", f.w.adminKey, nil, nil)
		},
		"restoreTexts":                   vault("POST", "/restore", map[string]any{"scope": "atomic", "texts": []string{"<NAME_1>"}}),
		"registerPeople":                 vault("POST", "/people/register", map[string]any{"scope": "atomic", "people": []any{map[string]any{"id": "person-2", "names": []any{map[string]any{"text": "Luca Bianchi"}}}}}),
		"removePeople":                   vault("POST", "/people/remove", map[string]any{"scope": "atomic", "people": []string{"person-1"}}),
		"eraseValues":                    vault("POST", "/erase", map[string]any{"scope": "atomic", "people": []string{"person-1"}}),
		"retireScope":                    vault("POST", "/scopes/retire", map[string]any{"scope": "atomic", "into": "atomic-other"}),
		"configureScope":                 vault("POST", "/scopes/configure", map[string]any{"scope": "atomic-configured", "similar_words": true}),
		"updatePseudonymizationSettings": vault("PATCH", "/settings", map[string]any{"unused_retention_days": 30}),
		"createVirtualKey": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenants/"+tid+"/virtual-keys", f.w.adminKey, map[string]any{"service_account_id": f.w.sa.ID, "expires_at": rfc(exp)}, nil)
		},
		"revokeVirtualKey": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenants/"+tid+"/virtual-keys/"+f.w.key.Key.ID+"/revoke", f.w.adminKey, nil, nil)
		},
		"createPlatformKey": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/platform-keys", api.PlatformKey(), map[string]any{"description": "atomic"}, nil)
		},
		"revokePlatformKey": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/platform-keys/"+f.w.platformK.Key.ID+"/revoke", api.PlatformKey(), nil, nil)
		},
		"createCredential": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenants/"+tid+"/credentials", f.w.adminKey, map[string]any{"provider": "anthropic", "label": "atomic", "secret": "synthetic-atomic-secret-0001"}, nil)
		},
		"createConnection": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenants/"+tid+"/connections", f.w.adminKey, map[string]any{"name": "atomic-new-conn", "base_url": "https://api.example.test", "scheme": map[string]any{"type": "bearer"}}, nil)
		},
		"updateConnection": func() *apitest.Response {
			return api.Do(t, "PATCH", "/v1/tenants/"+tid+"/connections/atomic-conn", f.w.adminKey, map[string]any{"description": "changed"}, nil)
		},
		"deleteConnection": func() *apitest.Response {
			return api.Do(t, "DELETE", "/v1/tenants/"+tid+"/connections/atomic-conn", f.w.adminKey, nil, nil)
		},
		"writeConnectionCredential": func() *apitest.Response {
			return api.Do(t, "PUT", "/v1/tenants/"+tid+"/connections/atomic-conn/credential", f.w.adminKey, map[string]any{"secret": "synthetic-atomic-value-0002"}, nil)
		},
		"revokeConnectionCredential": func() *apitest.Response {
			return api.Do(t, "DELETE", "/v1/tenants/"+tid+"/connections/atomic-conn/credential", f.w.adminKey, nil, nil)
		},
		"disableTenantConnection": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenant-connections/"+tid+"/atomic-conn/disable", api.PlatformKey(), map[string]any{"reason": "atomic"}, nil)
		},
		"revokeTenantConnection": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenant-connections/"+tid+"/atomic-conn/revoke", api.PlatformKey(), map[string]any{"reason": "atomic"}, nil)
		},
		"updateCredential": func() *apitest.Response {
			return api.Do(t, "PATCH", "/v1/tenants/"+tid+"/credentials/"+f.spare.ID, f.w.adminKey, map[string]any{"label": "atomic-renamed", "description": "changed"}, nil)
		},
		"replaceCredentialSecret": func() *apitest.Response {
			return api.Do(t, "PUT", "/v1/tenants/"+tid+"/credentials/"+f.spare.ID+"/secret", f.w.adminKey, map[string]any{"secret": "synthetic-atomic-secret-0002"}, nil)
		},
		"disableCredential": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenants/"+tid+"/credentials/"+f.spare.ID+"/disable", f.w.adminKey, nil, nil)
		},
		"enableCredential": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenants/"+tid+"/credentials/"+f.off.ID+"/enable", f.w.adminKey, nil, nil)
		},
		"setDefaultCredential": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenants/"+tid+"/credentials/"+f.spare.ID+"/set-default", f.w.adminKey, nil, nil)
		},
		"revokeCredential": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenants/"+tid+"/credentials/"+f.spare.ID+"/revoke", f.w.adminKey, nil, nil)
		},
		"deleteCredential": func() *apitest.Response {
			return api.Do(t, "DELETE", "/v1/tenants/"+tid+"/credentials/"+f.spare.ID, f.w.adminKey, nil, nil)
		},
		"disableTenantCredential": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenant-credentials/"+tid+"/"+f.spare.ID+"/disable", api.PlatformKey(), map[string]any{"reason": "atomic"}, nil)
		},
		"revokeTenantCredential": func() *apitest.Response {
			return api.Do(t, "POST", "/v1/tenant-credentials/"+tid+"/"+f.spare.ID+"/revoke", api.PlatformKey(), map[string]any{"reason": "atomic"}, nil)
		},
	}
	for _, op := range adminapi.Operations {
		if op.Method != "GET" && calls[op.ID] == nil && !catalogueMutations[op.ID] && !issuerMutations[op.ID] && !limitMutations[op.ID] && !peopleMutations[op.ID] && !identityMutations[op.ID] && !reportsMutations[op.ID] && !lifecycleMutations[op.ID] && !eventsMutations[op.ID] && !policyMutations[op.ID] && !vaultWithoutAuditRow[op.ID] {
			t.Errorf("the mutating operation %s has no call here: add it (the catalogue operations are in TestCatalogAudit, the token issuer operations in TestIssuerAudit)", op.ID)
		}
	}

	// The failing trigger is created after the fixtures exist. Its name sorts before the
	// stamp trigger, so the failure comes first.
	super := api.Super(t)
	for _, q := range []string{
		`CREATE FUNCTION pandokos.zz_fail() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'audit is down'; END $$`,
		`CREATE TRIGGER a_fail BEFORE INSERT ON pandokos.audit_event FOR EACH ROW EXECUTE FUNCTION pandokos.zz_fail()`,
		`CREATE TRIGGER a_fail BEFORE INSERT ON pandokos.platform_audit_event FOR EACH ROW EXECUTE FUNCTION pandokos.zz_fail()`,
		`CREATE TRIGGER a_fail BEFORE INSERT ON pandokos.organization_audit_event FOR EACH ROW EXECUTE FUNCTION pandokos.zz_fail()`,
	} {
		if _, err := super.Exec(ctx(t), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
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
	// Nothing was left half done: the same calls succeed once the trigger is gone.
	for _, q := range []string{
		`DROP TRIGGER a_fail ON pandokos.audit_event`,
		`DROP TRIGGER a_fail ON pandokos.platform_audit_event`,
		`DROP TRIGGER a_fail ON pandokos.organization_audit_event`,
	} {
		if _, err := super.Exec(ctx(t), q); err != nil {
			t.Fatal(err)
		}
	}
	for _, op := range []string{"createServiceAccount", "enableServiceAccount", "revokeVirtualKey", "createOrganization"} {
		if resp := calls[op](); resp.Status != 200 && resp.Status != 201 {
			t.Errorf("%s after the trigger is gone: %d %s", op, resp.Status, resp.Body)
		}
	}
}

// TestCorrelation is T-283: the response header, the log line and the audit row of one change
// hold the same request ID.
func TestCorrelation(t *testing.T) {
	t.Parallel()
	f := newFixtures(t)
	api := f.w.api
	seen := seenIDs(t, api)
	resp := api.Do(t, "POST", "/v1/tenants/"+f.w.tenant.ID+"/service-accounts", f.w.adminKey, map[string]any{"name": "correlated"}, nil)
	if resp.Status != 201 {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
	id := resp.Header.Get("X-Pandokos-Request-Id")
	if !reRequestID.MatchString(id) {
		t.Fatalf("request ID %q", id)
	}
	rows := newRows(t, api, seen)
	if len(rows) != 1 || rows[0].RequestID != id {
		t.Errorf("audit rows: %+v, want one with request ID %s", rows, id)
	}
	var line map[string]any
	for _, l := range api.Logs.Find(t, "admin request") {
		if l["request_id"] == id {
			line = l
		}
	}
	if line == nil {
		t.Fatalf("no admin request line with request ID %s", id)
	}
	if line["operation"] != "createServiceAccount" || line["method"] != "POST" || line["status"] != float64(201) || line["tenant_id"] != nil ||
		line["principal_type"] != "service_account" || line["principal_id"] != nil || line["key_id"] != nil {
		t.Errorf("the log line: %v", line)
	}
	if _, ok := line["duration_ms"]; !ok {
		t.Error("the log line has no duration_ms")
	}
	if _, ok := line["error_code"]; ok {
		t.Error("a success carries error_code")
	}
	for k, v := range line {
		if s, isString := v.(string); isString && (strings.Contains(s, "/v1/") || strings.Contains(s, f.w.adminKey)) {
			t.Errorf("the log line %s holds the path or a key: %v", k, v)
		}
	}
	// A problem carries error_code in the same line.
	bad := api.Do(t, "GET", "/v1/tenants", f.w.adminKey, nil, nil)
	expect(t, bad, 403, adminapi.ProblemCodeForbidden)
	for _, l := range api.Logs.Find(t, "admin request") {
		if l["request_id"] == bad.Header.Get("X-Pandokos-Request-Id") {
			if l["error_code"] != "forbidden" || l["status"] != float64(403) || l["operation"] != "listTenants" {
				t.Errorf("the line of a refused request: %v", l)
			}
		}
	}
}

// TestAuthenticationFailuresAreAudited is T-284.
func TestAuthenticationFailuresAreAudited(t *testing.T) {
	t.Parallel()
	now := time.Now()
	freeze := apitest.WithBase(func(o *admin.BaseOptions) { o.Now = func() time.Time { return now } })
	t.Run("one row per kind of failure", func(t *testing.T) {
		f := newFixtures(t, freeze)
		api := f.w.api
		super := api.Super(t)
		seen := seenIDs(t, api)

		// A wrong secret for a tenant key.
		key, keyID, _, _ := authn.Generate(authn.KindTenant)
		_, _, other, _ := authn.Generate(authn.KindTenant)
		if _, err := super.Exec(ctx(t), `INSERT INTO pandokos.virtual_key (tenant_id, service_account_id, key_id, secret_hash) VALUES ($1::uuid, $2::uuid, $3, $4)`, f.w.tenant.ID, f.w.sa.ID, keyID, other[:]); err != nil {
			t.Fatal(err)
		}
		resp := api.Do(t, "GET", "/v1/me", key.Reveal(), nil, nil)
		expect(t, resp, 401, adminapi.ProblemCodeUnauthenticated)
		rows := newRows(t, api, seen)
		if len(rows) != 1 {
			t.Fatalf("%d rows for a wrong secret: %+v", len(rows), rows)
		}
		want := auditRow{Log: "tenant", TenantID: f.w.tenant.ID, ActorType: "anonymous", KeyID: keyID, Action: "auth.failure", ResourceType: "virtual_key", ResourceID: keyID,
			Outcome: "failure", RequestID: resp.Header.Get("X-Pandokos-Request-Id"), Detail: map[string]any{"reason": "wrong_secret", "listener": "admin"}}
		got := rows[0]
		got.ID = ""
		if !reflect.DeepEqual(got, want) {
			t.Errorf("tenant key:\n got %+v\nwant %+v", got, want)
		}

		// A wrong secret for a platform key, an unknown key, a malformed credential: platform log.
		pkey, pkeyID, _, _ := authn.Generate(authn.KindPlatform)
		_, _, pother, _ := authn.Generate(authn.KindPlatform)
		if _, err := super.Exec(ctx(t), `INSERT INTO pandokos.platform_key (key_id, secret_hash) VALUES ($1, $2)`, pkeyID, pother[:]); err != nil {
			t.Fatal(err)
		}
		unknown, unknownID, _, _ := authn.Generate(authn.KindTenant)
		cases := []struct {
			name, key, resource, id, reason string
		}{
			{"platform key", pkey.Reveal(), "platform_key", pkeyID, "wrong_secret"},
			{"unknown key", unknown.Reveal(), "virtual_key", unknownID, "unknown_key"},
			{"malformed credential", "pdk_nonsense-4711", "credential", "", "malformed"},
		}
		for _, c := range cases {
			resp := api.Do(t, "GET", "/v1/me", c.key, nil, nil)
			expect(t, resp, 401, adminapi.ProblemCodeUnauthenticated)
			rows := newRows(t, api, seen)
			if len(rows) != 1 {
				t.Fatalf("%s: %d rows: %+v", c.name, len(rows), rows)
			}
			r := rows[0]
			if r.Log != "platform" || r.Action != "auth.failure" || r.ActorType != "anonymous" || r.ResourceType != c.resource || r.ResourceID != c.id || r.Outcome != "failure" ||
				r.RequestID != resp.Header.Get("X-Pandokos-Request-Id") || r.Detail["reason"] != c.reason || r.Detail["listener"] != "admin" || r.KeyID != c.id {
				t.Errorf("%s: %+v", c.name, r)
			}
		}
		// No row holds what was presented.
		var all strings.Builder
		for _, r := range auditRows(t, api) {
			all.WriteString(fmt.Sprintf("%+v\n", r))
		}
		for _, k := range []string{key.Reveal(), pkey.Reveal(), unknown.Reveal(), "pdk_nonsense-4711"} {
			testutil.AssertAbsent(t, "the audit log", all.String(), testutil.KeyForms(k)...)
		}
		if strings.Contains(all.String(), "nonsense") {
			t.Error("a malformed credential is in the audit log")
		}
		for _, l := range api.Logs.Find(t, "authentication failed") {
			if l["listener"] != "admin" || l["reason"] == nil || l["request_id"] == nil || l["audited"] != true {
				t.Errorf("the log line: %v", l)
			}
		}
		testutil.AssertAbsent(t, "the log", api.Logs.String(), testutil.KeyForms(key.Reveal())...)
	})

	t.Run("a burst is capped at 60 rows", func(t *testing.T) {
		api := apitest.New(t, freeze)
		unknown, _, _, _ := authn.Generate(authn.KindTenant)
		for i := 0; i < 100; i++ {
			r := api.Do(t, "GET", "/v1/me", unknown.Reveal(), nil, http.Header{})
			if r.Status != 401 {
				t.Fatalf("request %d: %d", i, r.Status)
			}
		}
		var n int
		if err := api.Super(t).QueryRow(ctx(t), `SELECT count(*) FROM pandokos.platform_audit_event WHERE action = 'auth.failure'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 60 {
			t.Errorf("%d audit rows, want 60", n)
		}
		audited, notAudited := 0, 0
		for _, l := range api.Logs.Find(t, "authentication failed") {
			switch l["audited"] {
			case true:
				audited++
			case false:
				notAudited++
			default:
				t.Errorf("the line has no audited field: %v", l)
			}
		}
		if audited != 60 || notAudited != 40 {
			t.Errorf("log lines: %d audited, %d not audited; want 60 and 40", audited, notAudited)
		}
		// The response is the same whether the failure was recorded or not.
		r := api.Do(t, "GET", "/v1/me", unknown.Reveal(), nil, nil)
		expect(t, r, 401, adminapi.ProblemCodeUnauthenticated)
	})
}

// auditedApplication are the members that the audit rows of the application of the steps say.
// withConsents gives the broker the address of the return of a consent, without which none is started.
func withConsents() func(*admin.Options) {
	return apitest.WithBroker(credentialbroker.Options{RedirectURI: "https://broker.example.test/-/oauth/callback"})
}

func auditedApplication() map[string]any {
	return map[string]any{"name": "audited-app", "description": "", "base_url": "https://api.example.test",
		"authorization_url": "https://auth.example.test/authorize", "token_url": "https://auth.example.test/token", "revocation_url": "",
		"client_id": "audited-client", "client_auth": "basic", "scopes": []any{}, "authorization_params": map[string]any{}, "enabled": true}
}
