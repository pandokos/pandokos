package cli_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/pandokos/pandokos/internal/adminapi"
)

func (f *fakeAPI) ListCertificateScopes(_ context.Context, in adminapi.ListCertificateScopesInput) (*adminapi.CertificateScopeList, error) {
	return pick[adminapi.CertificateScopeList](f, "listCertificateScopes"), f.rec("listCertificateScopes", in)
}
func (f *fakeAPI) CreateCertificateScope(_ context.Context, in adminapi.CreateCertificateScopeInput) (*adminapi.CertificateScope, error) {
	return pick[adminapi.CertificateScope](f, "createCertificateScope"), f.rec("createCertificateScope", in)
}
func (f *fakeAPI) GetCertificateScope(_ context.Context, in adminapi.GetCertificateScopeInput) (*adminapi.CertificateScope, error) {
	return pick[adminapi.CertificateScope](f, "getCertificateScope"), f.rec("getCertificateScope", in)
}
func (f *fakeAPI) UpdateCertificateScope(_ context.Context, in adminapi.UpdateCertificateScopeInput) (*adminapi.CertificateScope, error) {
	return pick[adminapi.CertificateScope](f, "updateCertificateScope"), f.rec("updateCertificateScope", in)
}
func (f *fakeAPI) DeleteCertificateScope(_ context.Context, in adminapi.DeleteCertificateScopeInput) (*adminapi.NoContent, error) {
	return &adminapi.NoContent{}, f.rec("deleteCertificateScope", in)
}
func (f *fakeAPI) ListTenantCertificateScopes(_ context.Context, in adminapi.ListTenantCertificateScopesInput) (*adminapi.CertificateScopeList, error) {
	return pick[adminapi.CertificateScopeList](f, "listTenantCertificateScopes"), f.rec("listTenantCertificateScopes", in)
}
func (f *fakeAPI) ListCertificateMappings(_ context.Context, in adminapi.ListCertificateMappingsInput) (*adminapi.CertificateMappingList, error) {
	return pick[adminapi.CertificateMappingList](f, "listCertificateMappings"), f.rec("listCertificateMappings", in)
}
func (f *fakeAPI) CreateCertificateMapping(_ context.Context, in adminapi.CreateCertificateMappingInput) (*adminapi.CertificateMapping, error) {
	return pick[adminapi.CertificateMapping](f, "createCertificateMapping"), f.rec("createCertificateMapping", in)
}
func (f *fakeAPI) GetCertificateMapping(_ context.Context, in adminapi.GetCertificateMappingInput) (*adminapi.CertificateMapping, error) {
	return pick[adminapi.CertificateMapping](f, "getCertificateMapping"), f.rec("getCertificateMapping", in)
}
func (f *fakeAPI) DeleteCertificateMapping(_ context.Context, in adminapi.DeleteCertificateMappingInput) (*adminapi.NoContent, error) {
	return &adminapi.NoContent{}, f.rec("deleteCertificateMapping", in)
}

const (
	certScopeID   = "0192f0f0-0000-7000-8000-000000000040"
	certMappingID = "0192f0f0-0000-7000-8000-000000000041"
)

// TestCertificateCommandFlags: the flags of the certificate commands map to the members of the body, a member
// that is not given is not sent, and a flag that is wrong is a usage error before any call.
func TestCertificateCommandFlags(t *testing.T) {
	call := func(t *testing.T, id string, args ...string) any {
		t.Helper()
		r := newRig(t)
		mustRun(t, r, args...)
		return r.f.only(t, id)
	}
	check := func(t *testing.T, what string, got, want any) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: the API received\n %+v\nwant\n %+v", what, got, want)
		}
	}
	check(t, "scope list", call(t, "listCertificateScopes", "certificate-scope", "list", "--tenant", tid, "--limit", "4", "--sort", "-created_at"),
		adminapi.ListCertificateScopesInput{Tenant: tid, Limit: 4, Sort: adminapi.SortMinusCreatedAt})
	check(t, "scope create", call(t, "createCertificateScope", "certificate-scope", "create", "--tenant", tid, "--kind", "dns", "--pattern", ".example.test", "--description", "d", "--disabled"),
		adminapi.CreateCertificateScopeInput{Body: adminapi.CertificateScopeCreate{TenantID: tid, Kind: adminapi.CertificateKindDns, Pattern: ".example.test", Description: "d"}})
	check(t, "scope create enabled", call(t, "createCertificateScope", "certificate-scope", "create", "--tenant", tid, "--kind", "uri", "--pattern", "spiffe://x.example/"),
		adminapi.CreateCertificateScopeInput{Body: adminapi.CertificateScopeCreate{TenantID: tid, Kind: adminapi.CertificateKindUri, Pattern: "spiffe://x.example/", Enabled: true}})
	check(t, "scope get", call(t, "getCertificateScope", "certificate-scope", "get", certScopeID), adminapi.GetCertificateScopeInput{Scope: certScopeID})
	check(t, "scope update", call(t, "updateCertificateScope", "certificate-scope", "update", certScopeID, "--disable", "--description", ""),
		adminapi.UpdateCertificateScopeInput{Scope: certScopeID, Body: adminapi.CertificateScopeUpdate{Description: adminapi.Some(""), Enabled: adminapi.Some(false)}})
	check(t, "scope update enable", call(t, "updateCertificateScope", "certificate-scope", "update", certScopeID, "--enable"),
		adminapi.UpdateCertificateScopeInput{Scope: certScopeID, Body: adminapi.CertificateScopeUpdate{Enabled: adminapi.Some(true)}})
	check(t, "scope delete", call(t, "deleteCertificateScope", "certificate-scope", "delete", certScopeID), adminapi.DeleteCertificateScopeInput{Scope: certScopeID})
	check(t, "mapping list", call(t, "listCertificateMappings", "certificate-mapping", "list", "--tenant", tid, "--scope", certScopeID, "--identity", "spiffe://x.example/a", "--service-account", sid),
		adminapi.ListCertificateMappingsInput{Tenant: tid, Scope: certScopeID, Identity: "spiffe://x.example/a", ServiceAccount: sid, Limit: 50, Sort: adminapi.SortCreatedAt})
	check(t, "mapping create", call(t, "createCertificateMapping", "certificate-mapping", "create", "--tenant", tid, "--scope", certScopeID, "--identity", "spiffe://x.example/a", "--service-account", sid, "--description", "d"),
		adminapi.CreateCertificateMappingInput{Tenant: tid, Body: adminapi.CertificateMappingCreate{ScopeID: certScopeID, Identity: "spiffe://x.example/a", ServiceAccountID: sid, Description: "d"}})
	check(t, "mapping get", call(t, "getCertificateMapping", "certificate-mapping", "get", "--tenant", tid, certMappingID), adminapi.GetCertificateMappingInput{Tenant: tid, Mapping: certMappingID})
	check(t, "mapping delete", call(t, "deleteCertificateMapping", "certificate-mapping", "delete", "--tenant", tid, certMappingID), adminapi.DeleteCertificateMappingInput{Tenant: tid, Mapping: certMappingID})
	check(t, "tenant scopes", call(t, "listTenantCertificateScopes", "certificate-mapping", "scopes", "--tenant", tid, "--limit", "3"),
		adminapi.ListTenantCertificateScopesInput{Tenant: tid, Limit: 3, Sort: adminapi.SortCreatedAt})

	for name, args := range map[string][]string{
		"an unknown kind":            {"certificate-scope", "create", "--tenant", tid, "--kind", "ip", "--pattern", "10.0.0.1"},
		"no pattern":                 {"certificate-scope", "create", "--tenant", tid, "--kind", "uri"},
		"enable and disable":         {"certificate-scope", "update", certScopeID, "--enable", "--disable"},
		"an update without a change": {"certificate-scope", "update", certScopeID},
		"a mapping without a scope":  {"certificate-mapping", "create", "--tenant", tid, "--identity", "x", "--service-account", sid},
	} {
		r := newRig(t)
		if code, _, errs := r.run(t, args...); code != 2 || errs == "" {
			t.Errorf("%s: exit %d, %q, want a usage error", name, code, errs)
		}
		if n := len(r.f.got); n != 0 {
			t.Errorf("%s: %d calls were made", name, n)
		}
	}
}
