package apitest

import (
	"crypto/rand"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

// Has reports whether the administration API of this build has the operation.
func Has(operationID string) bool {
	for _, op := range adminapi.Operations {
		if op.ID == operationID {
			return true
		}
	}
	return false
}

// Organization is an organization made through the API, with the key of its first administrator.
type Organization struct {
	API        *API
	ID         string
	Name       string
	AdminKeyID string
	AdminKey   string
	Admin      *Caller // holds AdminKey

	tenants []string // the tenants made by Tenant, in order
}

// ReKey matches the key of an organization's administrator as the API shows it once.
var ReKey = regexp.MustCompile(`^pdk_o[a-z2-7]{16}[A-Za-z0-9_-]+$`)

// NewOrganization makes an API on a migrated database, with the idempotency of the creates, and an organization on
// it (a maximum of ten tenants).
func NewOrganization(tb testing.TB) (*API, *Organization) {
	tb.Helper()
	a := NewPeople(tb, PeopleConfig{})
	return a, a.Organization(tb, UniqueName("org"), 10)
}

// Organization creates an organization with the platform key and returns it with its administrator's key.
func (a *API) Organization(tb testing.TB, name string, maxTenants int) *Organization {
	tb.Helper()
	r := a.Do(tb, "POST", "/v1/organizations", a.platformKey, map[string]any{"name": name, "max_tenants": maxTenants}, nil)
	if r.Status != 201 {
		tb.Fatalf("create organization %s: %d %s", name, r.Status, r.Body)
	}
	var out struct {
		Organization struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"organization"`
		AdministratorKey struct {
			KeyID string `json:"key_id"`
			Key   string `json:"key"`
		} `json:"administrator_key"`
	}
	r.JSON(tb, &out)
	a.track(out.AdministratorKey.Key)
	o := &Organization{API: a, ID: out.Organization.ID, Name: out.Organization.Name, AdminKeyID: out.AdministratorKey.KeyID, AdminKey: out.AdministratorKey.Key}
	o.Admin = &Caller{API: a, Key: o.AdminKey, Name: "organization-admin of " + name}
	return o
}

// Path returns the path of a route of the organization: "/v1/organizations/<id>" and sub.
func (o *Organization) Path(sub string) string { return "/v1/organizations/" + o.ID + sub }

// Do calls a route of the organization with its administrator's key; sub is what follows the organization in
// the path ("/tenants").
func (o *Organization) Do(tb testing.TB, method, sub string, body any, hdr http.Header) *Response {
	tb.Helper()
	return o.Admin.Do(tb, method, o.Path(sub), body, hdr)
}

// CallerWith returns a caller that holds a new key of a new service account of the organization with the roles, made
// by its administrator.
func (o *Organization) CallerWith(tb testing.TB, roles ...string) *Caller {
	tb.Helper()
	label := strings.Join(roles, "+")
	r := o.Do(tb, "POST", "/service-accounts", map[string]any{"name": UniqueName("oa"), "roles": roles}, nil)
	if r.Status != 201 {
		tb.Fatalf("create an account with %v: %d %s", roles, r.Status, r.Body)
	}
	var account struct {
		ID string `json:"id"`
	}
	r.JSON(tb, &account)
	r = o.Do(tb, "POST", "/keys", map[string]any{"service_account": account.ID, "description": label}, nil)
	if r.Status != 201 {
		tb.Fatalf("create a key of the account with %v: %d %s", roles, r.Status, r.Body)
	}
	var out struct {
		Key string `json:"key"`
	}
	r.JSON(tb, &out)
	o.API.track(out.Key)
	return &Caller{API: o.API, Key: out.Key, Name: label}
}

// Tenant creates a tenant of the organization with its administrator's key and returns its ID with the key of the
// tenant's first administrator (the owner), which Owner then finds as for a tenant made by API.Tenant.
func (o *Organization) Tenant(tb testing.TB, name string) (tenantID, ownerKey string) {
	tb.Helper()
	r := o.Do(tb, "POST", "/tenants", map[string]any{"name": name}, nil)
	if r.Status != 201 {
		tb.Fatalf("create tenant %s in %s: %d %s", name, o.Name, r.Status, r.Body)
	}
	var out struct {
		Tenant struct {
			ID string `json:"id"`
		} `json:"tenant"`
		AdminKey struct {
			Secret string `json:"secret"`
		} `json:"admin_key"`
	}
	r.JSON(tb, &out)
	o.API.track(out.AdminKey.Secret)
	o.API.mu.Lock()
	if o.API.owners == nil {
		o.API.owners = map[string]string{}
	}
	o.API.owners[out.Tenant.ID] = out.AdminKey.Secret
	if o.API.tenantOrgs == nil {
		o.API.tenantOrgs = map[string]*Organization{}
	}
	o.API.tenantOrgs[out.Tenant.ID] = o
	o.tenants = append(o.tenants, out.Tenant.ID)
	o.API.mu.Unlock()
	return out.Tenant.ID, out.AdminKey.Secret
}

// RandomUUID returns a random version 4 UUID, which names nothing.
func RandomUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// PatchTenant changes a tenant that an organization of this API made, as that organization's administrator does:
// the platform changes no tenant (sprint 13.1). The tenant is named by ID.
func (a *API) PatchTenant(tb testing.TB, tenantID string, body any) *Response {
	tb.Helper()
	a.mu.Lock()
	o := a.tenantOrgs[tenantID]
	a.mu.Unlock()
	if o == nil {
		tb.Fatalf("tenant %s was not made by an organization of this API", tenantID)
	}
	return o.Do(tb, "PATCH", "/tenants/"+tenantID, body, nil)
}
