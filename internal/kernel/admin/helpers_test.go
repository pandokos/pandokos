package admin_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/apitest"
)

// Helpers of the tests of the administration API that both owners use: copies of those of internal/kernel/admin.

// catalogueMutations are the mutating operations of sprint 2.2 that TestCatalogAudit (T-405)
// covers; the enumerating tests of epic 1 and sprint 2.1 (T-281, T-282) leave them to it.
var catalogueMutations = map[string]bool{
	"createProvider": true, "updateProvider": true, "deleteProvider": true,
	"createEndpoint": true, "updateEndpoint": true, "deleteEndpoint": true,
	"createModel": true, "updateModel": true, "deleteModel": true,
	"grantModel": true, "revokeModelGrant": true,
	"grantOrganizationModel": true, "revokeOrganizationModel": true, // sprint 13.3: gwadmin TestCatalogAudit covers them
	"createPriceOverride": true, "deletePriceVersion": true, "clearPriceOverride": true, "runPriceImport": true,
	"setModelRestriction": true, "clearModelRestriction": true,
}

// decode checks the status of a successful response and decodes its body.
func decode[T any](t testing.TB, r *apitest.Response, status int) T {
	t.Helper()
	var v T
	ok(t, r, status, &v)
	return v
}

// fieldsOf returns the members named by an invalid_request.
func fieldsOf(p adminapi.Problem) []string {
	var out []string
	for _, e := range p.Errors {
		out = append(out, e.Field)
	}
	return out
}

// invalidOn expects a 400 that names the member.
func invalidOn(t testing.TB, what string, r *apitest.Response, field string) adminapi.Problem {
	t.Helper()
	if r.Status != 400 {
		t.Errorf("%s: status %d, want 400 on %s\n%s", what, r.Status, field, r.Body)
		return adminapi.Problem{}
	}
	p := problem(t, r)
	if p.Code != adminapi.ProblemCodeInvalidRequest {
		t.Errorf("%s: code %s", what, p.Code)
	}
	named := false
	for _, f := range fieldsOf(p) {
		named = named || f == field
	}
	if !named {
		t.Errorf("%s: the member %q is not named: %+v", what, field, p.Errors)
	}
	return p
}

func mustJSONBytes(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func newCat(t *testing.T, opts ...func(*admin.Options)) *cat {
	t.Helper()
	c := &cat{api: apitest.New(t, opts...)}
	c.plat = c.api.PlatformKey()
	c.a, c.ka = c.api.Tenant(t, "cat-a")
	c.b, c.kb = c.api.Tenant(t, "cat-b")
	return c
}

func newPW(t *testing.T) *pw {
	t.Helper()
	p := &pw{iw: newIW(t)}
	p.cat = p.api.Catalog(t)
	plat := p.api.Client(p.plat)
	granted, err := plat.CreateModel(ctx(t), adminapi.CreateModelInput{Body: adminapi.ModelCreate{
		Provider: p.cat.Provider.Name, Name: apitest.UniqueName("synthetic-granted"), Availability: adminapi.ModelAvailabilitySelected}})
	if err != nil {
		t.Fatal(err)
	}
	p.api.DB.GrantModelToTenant(t, granted.ID, p.a.ID)
	p.granted = *granted
	retired, err := plat.CreateModel(ctx(t), adminapi.CreateModelInput{Body: adminapi.ModelCreate{
		Provider: p.cat.Provider.Name, Name: apitest.UniqueName("synthetic-retired"), Availability: adminapi.ModelAvailabilityAll}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plat.UpdateModel(ctx(t), adminapi.UpdateModelInput{Model: retired.ID, Body: adminapi.ModelUpdate{Status: adminapi.Some(adminapi.ModelStatusRetired)}}); err != nil {
		t.Fatal(err)
	}
	p.retired = *retired
	if p.idA, err = tenant.ParseID(p.a.ID); err != nil {
		t.Fatal(err)
	}
	if p.idB, err = tenant.ParseID(p.b.ID); err != nil {
		t.Fatal(err)
	}
	return p
}

// priceBody is the body of createPriceListVersion for a model: input 1 and output 2 unless rates are given.
func priceBody(model adminapi.Model, provider, currency string, rates []map[string]any, extra map[string]any) map[string]any {
	if rates == nil {
		rates = tpRates("input", "0", "1", "output", "0", "2")
	}
	body := map[string]any{"provider": provider, "model": model.Name, "currency": currency, "rates": rates}
	for k, v := range extra {
		body[k] = v
	}
	return body
}

// pw is the world of the tests of sprint 5.4: two tenants with an administrator each, the platform key,
// and a catalogue of one provider with a model for everybody, a model granted to tenant A only, a model
// that nobody was granted and a model that is retired.
type pw struct {
	*iw
	cat     apitest.Catalogue
	granted adminapi.Model // selected, granted to A
	retired adminapi.Model // available to all and retired
	idA     tenant.ID
	idB     tenant.ID
}

func (p *pw) pricesPath(tn adminapi.Tenant) string { return "/v1/tenants/" + tn.ID + "/prices" }

// createPrice creates a version for tenant A with its key and decodes the 201.
func (p *pw) createPrice(t *testing.T, body map[string]any) adminapi.TenantPriceVersion {
	t.Helper()
	return decodeInto[adminapi.TenantPriceVersion](t, p.do(t, p.ka, "POST", p.pricesPath(p.a), body), 201)
}

// rawJSON decodes a response body into a generic object.
func rawJSON(t testing.TB, r *apitest.Response) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(r.Body, &m); err != nil {
		t.Fatalf("%v\n%s", err, r.Body)
	}
	return m
}

// scheduled is an instant in the future that differs per call, in RFC 3339 with seconds.
func scheduled(hours int, offsetSeconds int) string {
	return time.Now().UTC().Add(time.Duration(hours)*time.Hour + time.Duration(offsetSeconds)*time.Second).Truncate(time.Second).Format(time.RFC3339)
}

// tpRates builds the rates of a body from category, threshold and rate triples.
func tpRates(kv ...string) []map[string]any {
	var out []map[string]any
	for i := 0; i+3 <= len(kv); i += 3 {
		th := 0
		for _, c := range kv[i+1] {
			th = th*10 + int(c-'0')
		}
		out = append(out, map[string]any{"category": kv[i], "threshold": th, "rate": kv[i+2]})
	}
	return out
}

// cat is an API with two tenants, for the tests of the catalogue.
type cat struct {
	api    *apitest.API
	plat   string // the platform key
	a, b   adminapi.Tenant
	ka, kb string // the keys of their administrators
}

// do calls the API with a key.
func (c *cat) do(t testing.TB, method, path, key string, body any) *apitest.Response {
	t.Helper()
	return c.api.Do(t, method, path, key, body, nil)
}

// platform calls the API with the platform key.
func (c *cat) platform(t testing.TB, method, path string, body any) *apitest.Response {
	t.Helper()
	return c.do(t, method, path, c.plat, body)
}

// createProvider makes a provider (family openai unless the body says otherwise) and returns it.
func (c *cat) createProvider(t testing.TB, body map[string]any) adminapi.Provider {
	t.Helper()
	if body == nil {
		body = map[string]any{}
	}
	if _, ok := body["name"]; !ok {
		body["name"] = apitest.UniqueName("synthetic")
	}
	if _, ok := body["api_family"]; !ok {
		body["api_family"] = "openai"
	}
	return decode[adminapi.Provider](t, c.platform(t, "POST", "/v1/providers", body), 201)
}

// createEndpoint makes an endpoint of the provider and returns it.
func (c *cat) createEndpoint(t testing.TB, provider string, body map[string]any) adminapi.Endpoint {
	t.Helper()
	if body == nil {
		body = map[string]any{}
	}
	if _, ok := body["name"]; !ok {
		body["name"] = apitest.UniqueName("ep")
	}
	if _, ok := body["base_url"]; !ok {
		body["base_url"] = "https://synthetic.invalid"
	}
	return decode[adminapi.Endpoint](t, c.platform(t, "POST", "/v1/providers/"+provider+"/endpoints", body), 201)
}

// createModel makes a model of the provider and returns it.
func (c *cat) createModel(t testing.TB, provider string, body map[string]any) adminapi.Model {
	t.Helper()
	if body == nil {
		body = map[string]any{}
	}
	body["provider"] = provider
	if _, ok := body["name"]; !ok {
		body["name"] = apitest.UniqueName("synthetic-model")
	}
	return decode[adminapi.Model](t, c.platform(t, "POST", "/v1/models", body), 201)
}
