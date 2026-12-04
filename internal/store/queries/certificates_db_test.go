package queries_test

import (
	"context"
	"errors"
	"testing"

	"github.com/pandokos/pandokos/internal/store"
	"github.com/pandokos/pandokos/internal/store/queries"
	"github.com/pandokos/pandokos/internal/tenant"
)

// certificateStatements exercises the statements of certificate scopes and mappings (sprint 8.3): the scopes
// in platform scope, the lookup without a tenant, the mappings and the principal in the tenant's session.
func certificateStatements(c context.Context, t *testing.T, admin, gateway *store.DB, tid tenant.ID, tenantID, serviceAccountID string, called map[string]bool) {
	t.Helper()
	mark := func(name string) { called[name] = true }
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	const prefix = "spiffe://queries.example.test/ns/"
	var scope queries.PandokosCertificateScope
	must("scopes", admin.Platform(c, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("CreateCertificateScope")
		var err error
		scope, err = q.CreateCertificateScope(c, queries.CreateCertificateScopeParams{TenantID: tenantID, Kind: "uri", Pattern: prefix, Description: "d", Enabled: true})
		if err != nil {
			return err
		}
		if scope.TenantID != tenantID || scope.Kind != "uri" || scope.Pattern != prefix || !scope.Enabled || len(scope.ID) != 36 {
			t.Errorf("CreateCertificateScope: %+v", scope)
		}
		mark("GetCertificateScope")
		got, err := q.GetCertificateScope(c, scope.ID)
		if err != nil || got.ID != scope.ID || got.Pattern != prefix {
			t.Errorf("GetCertificateScope: %+v %v", got, err)
		}
		if _, err := q.GetCertificateScope(c, "00000000-0000-7000-8000-000000000000"); !errors.Is(err, store.ErrNoRows) {
			t.Errorf("GetCertificateScope of an ID that does not exist: %v", err)
		}
		mark("LockCertificateScope")
		if id, err := q.LockCertificateScope(c, scope.ID); err != nil || id != scope.ID {
			t.Errorf("LockCertificateScope: %q %v", id, err)
		}
		mark("ListCertificateScopes")
		rows, err := q.ListCertificateScopes(c, queries.ListCertificateScopesParams{TenantID: tenantID, Sort: "created_at", AfterID: zeroID, PageSize: 10})
		if err != nil || len(rows) != 1 || rows[0].ID != scope.ID {
			t.Errorf("ListCertificateScopes: %+v %v", rows, err)
		}
		rows, err = q.ListCertificateScopes(c, queries.ListCertificateScopesParams{TenantID: "00000000-0000-7000-8000-000000000000", Sort: "-created_at", AfterID: zeroID, PageSize: 10})
		if err != nil || len(rows) != 0 {
			t.Errorf("ListCertificateScopes of another tenant: %+v %v", rows, err)
		}
		mark("UpdateCertificateScope")
		desc := "changed"
		upd, err := q.UpdateCertificateScope(c, queries.UpdateCertificateScopeParams{ID: scope.ID, Description: &desc})
		if err != nil || upd.Description != "changed" || !upd.Enabled || upd.Pattern != prefix {
			t.Errorf("UpdateCertificateScope: %+v %v", upd, err)
		}
		return nil
	}))

	// The lookup, without a tenant: an identity under the prefix finds the scope, another finds nothing.
	must("lookup", gateway.Unscoped(c, func(c context.Context, tx store.Tx) error {
		mark("CertificateScopeLookup")
		q := queries.New(tx)
		rows, err := q.CertificateScopeLookup(c, queries.CertificateScopeLookupParams{Kind: "uri", Identity: prefix + "a/sa/b"})
		if err != nil || len(rows) != 1 || rows[0].ScopeID != scope.ID || rows[0].TenantID != tenantID {
			t.Errorf("CertificateScopeLookup: %+v %v", rows, err)
		}
		for _, id := range [][2]string{{"uri", "spiffe://queries.example.test/ns"}, {"dns", prefix + "a"}, {"uri", "spiffe://other.example.test/ns/a"}} {
			rows, err = q.CertificateScopeLookup(c, queries.CertificateScopeLookupParams{Kind: id[0], Identity: id[1]})
			if err != nil || len(rows) != 0 {
				t.Errorf("CertificateScopeLookup of %q: %+v %v, want none", id[1], rows, err)
			}
		}
		return nil
	}))

	// The mappings and the principal, in the tenant's session.
	identity := prefix + "a/sa/b"
	var mapping queries.CreateCertificateMappingRow
	must("mappings", admin.WithTenant(c, tid, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("CreateCertificateMapping")
		var err error
		mapping, err = q.CreateCertificateMapping(c, queries.CreateCertificateMappingParams{TenantID: tenantID, ScopeID: scope.ID, Identity: identity,
			ServiceAccountID: serviceAccountID, Description: "m"})
		if err != nil {
			return err
		}
		if mapping.ScopeID != scope.ID || mapping.Identity != identity || mapping.ServiceAccountID != serviceAccountID || mapping.ServiceAccountName == "" || len(mapping.ID) != 36 {
			t.Errorf("CreateCertificateMapping: %+v", mapping)
		}
		mark("GetCertificateMapping")
		got, err := q.GetCertificateMapping(c, mapping.ID)
		if err != nil || got.ID != mapping.ID || got.Identity != identity {
			t.Errorf("GetCertificateMapping: %+v %v", got, err)
		}
		mark("ListCertificateMappings")
		rows, err := q.ListCertificateMappings(c, queries.ListCertificateMappingsParams{Sort: "created_at", AfterID: zeroID, PageSize: 10})
		if err != nil || len(rows) != 1 || rows[0].ID != mapping.ID {
			t.Errorf("ListCertificateMappings: %+v %v", rows, err)
		}
		rows, err = q.ListCertificateMappings(c, queries.ListCertificateMappingsParams{ScopeID: scope.ID, ServiceAccountID: serviceAccountID, Identity: identity, Sort: "-created_at", AfterID: zeroID, PageSize: 10})
		if err != nil || len(rows) != 1 {
			t.Errorf("ListCertificateMappings with filters: %+v %v", rows, err)
		}
		rows, err = q.ListCertificateMappings(c, queries.ListCertificateMappingsParams{Identity: prefix + "other", Sort: "created_at", AfterID: zeroID, PageSize: 10})
		if err != nil || len(rows) != 0 {
			t.Errorf("ListCertificateMappings of another identity: %+v %v", rows, err)
		}
		return nil
	}))
	must("principal", gateway.WithTenant(c, tid, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("CertificatePrincipal")
		p, err := q.CertificatePrincipal(c, queries.CertificatePrincipalParams{ScopeID: scope.ID, Identity: identity})
		if err != nil || p.MappingID != mapping.ID || p.ServiceAccountID != serviceAccountID || p.TenantID != tenantID {
			t.Errorf("CertificatePrincipal: %+v %v", p, err)
		}
		if _, err := q.CertificatePrincipal(c, queries.CertificatePrincipalParams{ScopeID: scope.ID, Identity: prefix + "nobody"}); !errors.Is(err, store.ErrNoRows) {
			t.Errorf("CertificatePrincipal of an identity that is not mapped: %v", err)
		}
		mark("RecordCertificateAuthFailure")
		return q.RecordCertificateAuthFailure(c, queries.RecordCertificateAuthFailureParams{ScopeID: scope.ID, Reason: "identity_not_mapped", Identity: prefix + "nobody",
			RequestID: "0123456789abcdef0123456789abcdef"})
	}))

	// A scope with a mapping is not deleted (the foreign key); a mapping is, and then the scope.
	must("delete", admin.WithTenant(c, tid, func(c context.Context, tx store.Tx) error {
		mark("DeleteCertificateMapping")
		got, err := queries.New(tx).DeleteCertificateMapping(c, mapping.ID)
		if err != nil || got.ID != mapping.ID {
			t.Errorf("DeleteCertificateMapping: %+v %v", got, err)
		}
		return nil
	}))
	must("delete scope", admin.Platform(c, func(c context.Context, tx store.Tx) error {
		mark("DeleteCertificateScope")
		got, err := queries.New(tx).DeleteCertificateScope(c, scope.ID)
		if err != nil || got.ID != scope.ID {
			t.Errorf("DeleteCertificateScope: %+v %v", got, err)
		}
		return nil
	}))
}
