package queries_test

import (
	"context"
	"encoding/pem"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
)

// issuerStatements is the part of T-230 (and T-393) that covers the statements of the issuers of the platform and
// the authentication statements the gateway role runs for them. Each is called through a store helper in the
// session it is written for, directly and through the pooler; values that go in come back unchanged.
func issuerStatements(c context.Context, t *testing.T, admin, gateway *store.DB, tid tenant.ID, called map[string]bool) {
	t.Helper()
	mark := func(name string) { called[name] = true }
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	required := `{"tier": "gold"}`
	sameJSON := func(what, got, want string) {
		t.Helper()
		if strings.ReplaceAll(got, " ", "") != strings.ReplaceAll(want, " ", "") {
			t.Errorf("%s: required_claims came back as %s, want %s", what, got, want)
		}
	}

	replaced := `{"env": "prod", "tier": "silver"}`
	var platform queries.CreatePlatformIssuerRow
	must("platform-level registrations", admin.Platform(c, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("CreatePlatformIssuer")
		var err error
		platform, err = q.CreatePlatformIssuer(c, queries.CreatePlatformIssuerParams{Name: "shared-uni", Description: "d, é", Issuer: "https://shared-4-1.example.test/é", Audience: "shared-aud ünï",
			Algorithms: []string{"PS256", "ES256"}, SubjectClaim: "sub", RequiredClaims: required, Enabled: true})
		if err != nil {
			return err
		}
		if platform.Name != "shared-uni" || platform.Audience != "shared-aud ünï" || !reflect.DeepEqual(platform.Algorithms, []string{"PS256", "ES256"}) || len(platform.ID) != 36 || platform.CreatedAt.IsZero() {
			t.Errorf("CreatePlatformIssuer: %+v", platform)
		}
		sameJSON("CreatePlatformIssuer", platform.RequiredClaims, required)
		mark("LockPlatformIssuer")
		if id, err := q.LockPlatformIssuer(c, platform.ID); err != nil || id != platform.ID {
			t.Errorf("LockPlatformIssuer: %q %v", id, err)
		}
		mark("GetPlatformIssuer")
		got, err := q.GetPlatformIssuer(c, platform.ID)
		if err != nil || got.ID != platform.ID || got.Issuer != platform.Issuer || !reflect.DeepEqual(got.Algorithms, platform.Algorithms) {
			t.Errorf("GetPlatformIssuer: %+v %v", got, err)
		}
		if _, err := q.GetPlatformIssuer(c, "00000000-0000-7000-8000-000000000000"); !errors.Is(err, store.ErrNoRows) {
			t.Errorf("GetPlatformIssuer of an ID that does not exist: %v", err)
		}
		mark("ListPlatformIssuers")
		pl, err := q.ListPlatformIssuers(c, queries.ListPlatformIssuersParams{Sort: "name", AfterID: zeroID, PageSize: 10})
		if err != nil || len(pl) != 1 || pl[0].ID != platform.ID {
			t.Errorf("ListPlatformIssuers: %+v %v", pl, err)
		}
		if pl, err := q.ListPlatformIssuers(c, queries.ListPlatformIssuersParams{Sort: "-created_at", Name: "shared-uni", Enabled: "false", AfterID: zeroID, PageSize: 10}); err != nil || len(pl) != 0 {
			t.Errorf("ListPlatformIssuers with filters: %+v %v", pl, err)
		}
		mark("UpdatePlatformIssuer")
		enabled := false
		upd, err := q.UpdatePlatformIssuer(c, queries.UpdatePlatformIssuerParams{ID: platform.ID, Enabled: &enabled})
		if err != nil || upd.Enabled || upd.Name != "shared-uni" || !reflect.DeepEqual(upd.Algorithms, []string{"PS256", "ES256"}) {
			t.Errorf("UpdatePlatformIssuer: %+v %v (members that were not given must stay)", upd, err)
		}
		on := true
		if _, err := q.UpdatePlatformIssuer(c, queries.UpdatePlatformIssuerParams{ID: platform.ID, Enabled: &on}); err != nil {
			t.Errorf("UpdatePlatformIssuer enable: %v", err)
		}
		return nil
	}))

	// The members that are JSON objects are replaced as a whole. The parameter of an update is a
	// nullable jsonb, sent through the extended protocol without a prepared statement, which is
	// how every statement of the product runs: it must reach the server as JSON text.
	err := admin.Platform(c, func(c context.Context, tx store.Tx) error {
		p := queries.UpdatePlatformIssuerParams{ID: platform.ID}
		setJSON(t, &p.RequiredClaims, replaced)
		upd, err := queries.New(tx).UpdatePlatformIssuer(c, p)
		if err != nil {
			return err
		}
		sameJSON("UpdatePlatformIssuer with required_claims", upd.RequiredClaims, `{"env":"prod","tier":"silver"}`)
		return nil
	})
	if err != nil {
		t.Errorf("UpdatePlatformIssuer with required_claims: %v", err)
	}

	// The statements of authentication, as the gateway role runs them.
	must("the gateway's statements", gateway.Unscoped(c, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("GetPlatformIssuerForAuth")
		pa, err := q.GetPlatformIssuerForAuth(c, platform.ID)
		if err != nil || pa.ID != platform.ID || !pa.Enabled || pa.SubjectClaim != "sub" || !reflect.DeepEqual(pa.Algorithms, []string{"PS256", "ES256"}) {
			t.Errorf("GetPlatformIssuerForAuth: %+v %v", pa, err)
		}
		return nil
	}))
	// The refusal of a token whose identity is a tenant's goes to the tenant's log.
	must("the failure in the tenant's session", gateway.WithTenant(c, tid, func(c context.Context, tx store.Tx) error {
		mark("RecordTokenAuthFailure")
		return queries.New(tx).RecordTokenAuthFailure(c, queries.RecordTokenAuthFailureParams{Scope: "organization", IssuerID: platform.ID, Reason: "bad_signature", Subject: "", RequestID: "0123456789abcdef0123456789abcdef"})
	}))

	// The delete, last.
	must("delete the platform-level registration", admin.Platform(c, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("DeletePlatformIssuer")
		del, err := q.DeletePlatformIssuer(c, platform.ID)
		if err != nil || del.ID != platform.ID {
			t.Errorf("DeletePlatformIssuer: %+v %v", del, err)
		}
		if _, err := q.DeletePlatformIssuer(c, platform.ID); !errors.Is(err, store.ErrNoRows) {
			t.Errorf("a second DeletePlatformIssuer: %v", err)
		}
		return nil
	}))
}

// setJSON sets the JSON member of an update's parameters, whatever Go type the generator gave it
// ([]byte for a nullable jsonb, *string when the statement casts through text).
func setJSON(t *testing.T, field any, text string) {
	t.Helper()
	switch f := field.(type) {
	case *[]byte:
		*f = []byte(text)
	case **string:
		*f = &text
	default:
		t.Fatalf("the required_claims parameter is a %T", field)
	}
}

// authorityStatements exercises the worker's reading of the issuers' certificate authorities.
func authorityStatements(c context.Context, t *testing.T, d *dbtest.Database, called map[string]bool) {
	called["ListIssuerAuthorityBundles"] = true
	bundle := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("statement")}))
	if _, err := d.Super(t).Exec(c, `UPDATE pandokos.platform_issuer SET client_certificate_authorities = $2 WHERE id = $1::uuid`, d.SeedPlatformIssuer(t, "authority-statement"), bundle); err != nil {
		t.Fatal(err)
	}
	if err := d.Open(t, store.RoleWorker).Platform(c, func(c context.Context, tx store.Tx) error {
		rows, err := queries.New(tx).ListIssuerAuthorityBundles(c)
		if err == nil && !slices.Contains(rows, queries.ListIssuerAuthorityBundlesRow{Scope: "platform", Bundle: bundle}) {
			t.Errorf("ListIssuerAuthorityBundles: %+v, want the bundle of the platform's issuer", rows)
		}
		return err
	}); err != nil {
		t.Errorf("ListIssuerAuthorityBundles: %v", err)
	}
}
