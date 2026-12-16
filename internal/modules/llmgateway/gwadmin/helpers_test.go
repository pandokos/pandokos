package gwadmin_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/apitest"
)

// Helpers of the tests of the administration API that both owners use: copies of those of internal/kernel/admin.

type auditRow struct {
	Log          string // "tenant", "platform" or "organization"
	TenantID     string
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

func ctx(t testing.TB) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	return c
}

func decodeInto[T any](t *testing.T, r *apitest.Response, status int) T {
	t.Helper()
	var v T
	ok(t, r, status, &v)
	return v
}

func expect(t testing.TB, r *apitest.Response, status int, code adminapi.ProblemCode) adminapi.Problem {
	t.Helper()
	if r.Status != status {
		t.Fatalf("status %d, want %d (%s)\n%s", r.Status, status, code, r.Body)
	}
	p := problem(t, r)
	if p.Code != code {
		t.Fatalf("code %q, want %q\n%s", p.Code, code, r.Body)
	}
	return p
}

// get makes a raw request on the API with a key and returns the response without reading its body.
func get(t *testing.T, api *apitest.API, key, path string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx(t), "GET", api.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

// iw is two tenants, each with an administrator and a service account, and the platform key.
type iw struct {
	api    *apitest.API
	plat   string
	a, b   adminapi.Tenant
	ka, kb string // administrator keys
	saA    adminapi.ServiceAccount
	saB    adminapi.ServiceAccount
}

func (w *iw) do(t *testing.T, key, method, path string, body any) *apitest.Response {
	t.Helper()
	return w.api.Do(t, method, path, key, body, nil)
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

func me(t *testing.T, a *apitest.API, key string) *adminapi.Me {
	t.Helper()
	out, err := a.Client(key).GetMe(ctx(t), adminapi.GetMeInput{})
	if err != nil {
		t.Fatalf("getMe: %v", err)
	}
	return out
}

func namesMember(p adminapi.Problem, member string) bool {
	for _, f := range fieldsOf(p) {
		if f == member || strings.HasPrefix(f, member+".") || strings.HasPrefix(f, member+"[") || strings.HasPrefix(f, member+"/") {
			return true
		}
	}
	return false
}

func ndjsonLines(t *testing.T, body io.Reader) ([][]byte, error) {
	t.Helper()
	var out [][]byte
	r := bufio.NewReaderSize(body, 1<<20)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 && err == nil {
			out = append(out, bytes.TrimSuffix(line, []byte("\n")))
		}
		if err != nil {
			if errors.Is(err, io.EOF) && len(line) == 0 {
				return out, nil
			}
			return out, err
		}
	}
}

func newIW(t *testing.T) *iw {
	t.Helper()
	w := &iw{api: apitest.NewPeople(t, apitest.PeopleConfig{})}
	w.plat = w.api.PlatformKey()
	w.a, w.ka = w.api.Tenant(t, "issuers-a")
	w.b, w.kb = w.api.Tenant(t, "issuers-b")
	mk := func(ten adminapi.Tenant, key string) adminapi.ServiceAccount {
		sa, err := w.api.Client(key).CreateServiceAccount(ctx(t), adminapi.CreateServiceAccountInput{Tenant: ten.ID, Body: adminapi.ServiceAccountCreate{Name: "workload", Roles: []string{"inference"}}})
		if err != nil {
			t.Fatal(err)
		}
		return *sa
	}
	w.saA, w.saB = mk(w.a, w.ka), mk(w.b, w.kb)
	return w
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

func newWorld(t *testing.T, name string) *world {
	t.Helper()
	w := &world{api: apitest.New(t)}
	w.fill(t, name)
	return w
}

func ok(t testing.TB, r *apitest.Response, status int, into any) {
	t.Helper()
	if r.Status != status {
		t.Fatalf("status %d, want %d\n%s", r.Status, status, r.Body)
	}
	if ct := r.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type %q", ct)
	}
	if id := r.Header.Get("X-Pandokos-Request-Id"); !reRequestID.MatchString(id) {
		t.Errorf("request ID %q", id)
	}
	if into != nil {
		if err := json.Unmarshal(r.Body, into); err != nil {
			t.Fatalf("%v\n%s", err, r.Body)
		}
	}
}

// probeParams names the resources of the calls that probe every operation of the document: the
// tenant is real, every other identifier is well formed and names nothing, so that a request is
// refused or answered by its handler with a 404 and the router never rejects the path. A request
// whose permission the caller holds reaches its handler; that is all a probe needs.
func probeParams(t testing.TB, _ *apitest.API, tenantID string) apitest.Params {
	t.Helper()
	_, keyID, _, err := authn.Generate(authn.KindTenant)
	if err != nil {
		t.Fatal(err)
	}
	return apitest.Params{Tenant: tenantID, ServiceAccount: apitest.NoUser, VirtualKey: keyID, PlatformKey: "pabcdefghijklmnop", Credential: apitest.NoUser,
		Provider: "synthetic-missing", Endpoint: "ep-missing", Model: apitest.NoUser, PriceVersion: apitest.NoUser, PriceImport: apitest.NoUser,
		TokenIssuer: apitest.NoUser, SubjectMapping: apitest.NoUser, PlatformIssuer: apitest.NoUser, LimitRule: apitest.NoLimitRule, PlatformLimit: apitest.NoLimitRule,
		TenantPrice: apitest.NoUser, User: apitest.NoUser, Session: apitest.NoUser, Role: apitest.NoRole, SupportAction: apitest.NoUser, Destination: apitest.NoUser}
}

// problem decodes a problem response and checks the parts every problem has.
func problem(t testing.TB, r *apitest.Response) adminapi.Problem {
	t.Helper()
	var p adminapi.Problem
	if err := json.Unmarshal(r.Body, &p); err != nil {
		t.Fatalf("status %d, the body is not a problem: %v\n%s", r.Status, err, r.Body)
	}
	if ct := r.Header.Get("Content-Type"); ct != "application/problem+json" {
		t.Errorf("Content-Type %q on a problem", ct)
	}
	if p.Status != r.Status || p.Type != "urn:pandokos:problem:"+string(p.Code) {
		t.Errorf("problem %+v does not match status %d", p, r.Status)
	}
	if id := r.Header.Get("X-Pandokos-Request-Id"); !reRequestID.MatchString(id) || p.RequestID != id {
		t.Errorf("request ID %q in the body, %q in the header", p.RequestID, id)
	}
	if cc := r.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control %q", cc)
	}
	return p
}

func rfc(tm time.Time) string { return tm.UTC().Format(time.RFC3339) }

// sameProblem checks that two problem responses are the same but for the request ID.
func sameProblem(t *testing.T, what string, r1, r2 *apitest.Response) {
	t.Helper()
	norm := func(r *apitest.Response) string {
		p := problem(t, r)
		return strings.ReplaceAll(string(r.Body), p.RequestID, "ID")
	}
	if r1.Status != r2.Status || norm(r1) != norm(r2) {
		t.Errorf("%s: the answers differ:\n%d %s\n%d %s", what, r1.Status, norm(r1), r2.Status, norm(r2))
	}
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

// uniqueIssuer returns a body for a tenant-bound or platform-level registration with an issuer and
// an audience that are unique in the process.
func uniqueIssuer(extra map[string]any) map[string]any {
	n := apitest.UniqueName("idp")
	body := map[string]any{"name": n, "issuer": "https://" + n + ".example.test", "audience": "aud-" + n}
	for k, v := range extra {
		if v == nil {
			delete(body, k)
		} else {
			body[k] = v
		}
	}
	return body
}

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

var reRequestID = regexp.MustCompile(`^[0-9a-f]{32}$`)

// ids creates a tenant, a service account and a virtual key through the API and returns what
// the tests need to address them.
type world struct {
	api       *apitest.API
	tenant    adminapi.Tenant
	adminKey  string
	sa        adminapi.ServiceAccount
	key       adminapi.VirtualKeyCreated
	platform  string
	platformK adminapi.PlatformKeyCreated
	cred      adminapi.Credential // the default openai credential of the tenant

	// The catalogue of sprint 2.2, for the tests that call every operation: a provider with an
	// endpoint and two models, a price version of one of them, and a price import row.
	cat apitest.Catalogue
	pv  adminapi.PriceVersion
	imp string

	// The token issuers of sprint 4.1, seeded as superuser: a tenant-bound issuer of the tenant
	// with one mapping, and a platform-level issuer that lists the tenant.
	tokenIssuer, mapping, platformIssuer string

	// The limit rules of sprint 5.2, seeded as superuser: a rule of the tenant and a platform rule
	// for it.
	limitRule, platformLimit, organizationLimit string

	// A scheduled price version of the tenant's own price lists (sprint 5.4), seeded as superuser.
	tenantPrice string
	destination string // an event destination of the tenant (sprint 6.4), with a placeholder secret
}

func (w *world) fill(t *testing.T, name string) {
	t.Helper()
	w.platform = w.api.PlatformKey()
	w.tenant, w.adminKey = w.api.Tenant(t, name)
	c := w.api.Client(w.adminKey)
	sa, err := c.CreateServiceAccount(ctx(t), adminapi.CreateServiceAccountInput{Tenant: w.tenant.ID, Body: adminapi.ServiceAccountCreate{Name: "worker", Roles: []string{"inference"}}})
	if err != nil {
		t.Fatal(err)
	}
	w.sa = *sa
	k, err := c.CreateVirtualKey(ctx(t), adminapi.CreateVirtualKeyInput{Tenant: w.tenant.ID, Body: adminapi.VirtualKeyCreate{ServiceAccountID: sa.ID, Description: "first"}})
	if err != nil {
		t.Fatal(err)
	}
	w.key = *k
	pk, err := w.api.Client(w.platform).CreatePlatformKey(ctx(t), adminapi.CreatePlatformKeyInput{Body: adminapi.PlatformKeyCreate{Description: "second platform key"}})
	if err != nil {
		t.Fatal(err)
	}
	w.platformK = *pk
	w.cred = w.api.Credential(t, w.tenant.ID, w.adminKey, "openai", "world")

	w.cat = w.api.Catalog(t)
	pv, err := w.api.Client(w.platform).CreatePriceOverride(ctx(t), adminapi.CreatePriceOverrideInput{Model: w.cat.All.ID, Body: adminapi.PriceOverride{
		Currency: "USD", Rates: []adminapi.PriceRate{{Category: adminapi.PriceCategoryInput, Rate: "1"}}}})
	if err != nil {
		t.Fatal(err)
	}
	w.pv = *pv
	// An import row, made as superuser: running an import would write an audit row for every priced model.
	if err := w.api.Super(t).QueryRow(ctx(t), `INSERT INTO pandokos.price_import (started_at, source, dataset_format, outcome, actor_type)
		VALUES (now(), 'file', 'genai-prices-v2', 'success', 'host') RETURNING id::text`).Scan(&w.imp); err != nil {
		t.Fatal(err)
	}
	w.tokenIssuer = w.api.SeedTokenIssuer(t, w.tenant.ID)
	w.mapping = w.api.SeedSubjectMapping(t, w.tenant.ID, w.tokenIssuer, w.sa.ID)
	w.platformIssuer = w.api.SeedPlatformIssuer(t)
	w.api.SeedPlatformIssuerTenant(t, w.platformIssuer, w.tenant.ID)
	w.limitRule = w.api.SeedLimitRule(t, w.tenant.ID)
	w.platformLimit = w.api.SeedPlatformOrganizationLimit(t, w.api.TenantsOrganization(t).ID)
	w.organizationLimit = w.api.SeedOrganizationLimit(t, w.api.TenantsOrganization(t).ID)
	w.destination = w.api.SeedEventDestination(t, w.tenant.ID)
	tid, err := tenant.ParseID(w.tenant.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.tenantPrice = w.api.DB.SeedTenantPrice(t, tid, "CHF", w.cat.Provider.Name, w.cat.All.Name, time.Now().Add(72*time.Hour))
}

func (w *world) params() apitest.Params {
	return apitest.Params{Tenant: w.tenant.ID, ServiceAccount: w.sa.ID, VirtualKey: w.key.Key.ID, PlatformKey: w.platformK.Key.ID, Credential: w.cred.ID,
		Provider: w.cat.Provider.Name, Endpoint: w.cat.Endpoint.Name, Model: w.cat.All.ID, PriceVersion: w.pv.ID, PriceImport: w.imp,
		TokenIssuer: w.tokenIssuer, SubjectMapping: w.mapping, PlatformIssuer: w.platformIssuer,
		LimitRule: w.limitRule, PlatformLimit: w.platformLimit, OrganizationLimit: w.organizationLimit, TenantPrice: w.tenantPrice, Destination: w.destination}
}

// converted completes the upgrade and converts governance, as `pandokos upgrade complete` does, so that the writes of grants and
// ceilings are open.
func converted(t testing.TB, api *apitest.API) {
	t.Helper()
	api.DB.CompleteUpgrade(t)
	api.DB.ConvertGovernance(t)
}

// grantToTenant makes a selected model reach a tenant: the platform grants it to the organization of the tenants and the
// organization to the tenant.
func grantToTenant(t testing.TB, api *apitest.API, model, tenantID string) {
	t.Helper()
	org := api.TenantsOrganization(t)
	ok(t, api.Do(t, "PUT", "/v1/models/"+model+"/grants/"+org.ID, api.PlatformKey(), nil, nil), 200, nil)
	ok(t, org.Do(t, "PUT", "/model-grants/"+model+"/tenants/"+tenantID, nil, nil), 200, nil)
}
