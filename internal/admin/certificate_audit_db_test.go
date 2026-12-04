package admin_test

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/adminapi"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
)

// certificateMutations are the mutating operations of sprint 8.3 that TestCertificateAudit covers (the rows
// themselves are checked by TestCertificateScopes and TestCertificateMappings); the enumerating tests of earlier
// sprints (T-281, T-282) leave them to it.
var certificateMutations = map[string]bool{
	"createCertificateScope": true, "updateCertificateScope": true, "deleteCertificateScope": true,
	"createCertificateMapping": true, "deleteCertificateMapping": true,
}

// TestCertificateAudit: a change of a scope or a mapping whose audit record cannot be written leaves the
// tables as they were, and answers 500 without saying why.
func TestCertificateAudit(t *testing.T) {
	t.Parallel()
	dbtest.Need0019(t)
	w := newIW(t)
	api := w.api
	tid := w.a.ID
	scope := w.scope(t, tid, "uri", "spiffe://atomic.example/ns/")
	toDelete := w.scope(t, tid, "uri", "spiffe://atomic-del.example/ns/")
	m := decodeInto[mappingJSON](t, w.do(t, w.ka, "POST", "/v1/tenants/"+tid+"/certificate-mappings",
		map[string]any{"scope_id": scope.ID, "identity": "spiffe://atomic.example/ns/first", "service_account_id": w.saA.ID}), 201)
	calls := map[string]func() *apitest.Response{
		"createCertificateScope": func() *apitest.Response {
			return w.do(t, w.plat, "POST", "/v1/certificate-scopes", map[string]any{"tenant_id": tid, "kind": "uri", "pattern": "spiffe://atomic-new.example/"})
		},
		"updateCertificateScope": func() *apitest.Response {
			return w.do(t, w.plat, "PATCH", "/v1/certificate-scopes/"+scope.ID, map[string]any{"enabled": false})
		},
		"deleteCertificateScope": func() *apitest.Response {
			return w.do(t, w.plat, "DELETE", "/v1/certificate-scopes/"+toDelete.ID, nil)
		},
		"createCertificateMapping": func() *apitest.Response {
			return w.do(t, w.ka, "POST", "/v1/tenants/"+tid+"/certificate-mappings",
				map[string]any{"scope_id": scope.ID, "identity": "spiffe://atomic.example/ns/second", "service_account_id": w.saA.ID})
		},
		"deleteCertificateMapping": func() *apitest.Response {
			return w.do(t, w.ka, "DELETE", "/v1/tenants/"+tid+"/certificate-mappings/"+m.ID, nil)
		},
	}
	for _, op := range adminapi.Operations {
		if certificateMutations[op.ID] && calls[op.ID] == nil {
			t.Errorf("the operation %s has no call here", op.ID)
		}
	}
	super := api.Super(t)
	for _, q := range []string{
		`CREATE FUNCTION pandokos.zz_fail_certificates() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'audit is down'; END $$`,
		`CREATE TRIGGER a_fail BEFORE INSERT ON pandokos.audit_event FOR EACH ROW EXECUTE FUNCTION pandokos.zz_fail_certificates()`,
		`CREATE TRIGGER a_fail BEFORE INSERT ON pandokos.platform_audit_event FOR EACH ROW EXECUTE FUNCTION pandokos.zz_fail_certificates()`,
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
	for _, q := range []string{`DROP TRIGGER a_fail ON pandokos.audit_event`, `DROP TRIGGER a_fail ON pandokos.platform_audit_event`} {
		if _, err := super.Exec(ctx(t), q); err != nil {
			t.Fatal(err)
		}
	}
	for _, op := range []string{"createCertificateScope", "createCertificateMapping"} {
		if r := calls[op](); r.Status != 201 {
			t.Errorf("%s after the trigger is gone: %d %s", op, r.Status, r.Body)
		}
	}
}
