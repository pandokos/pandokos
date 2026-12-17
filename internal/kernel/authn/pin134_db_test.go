//go:build sprint134

package authn_test

import (
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeidp"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestOrganizationPinRefusesOtherOrganization is T-1589: on a cell pinned to organization A a key and a token of a tenant
// of organization B, a key of a tenant that has no organization and a pdk_o key of B are 401 with tenant_not_pinned
// and no tenant, so that nothing is written in B's or in the organization's log; the store's own guard is never
// reached; each refusal is counted (guard authn); the credentials of A, a tenant A creates after the start and a
// platform key pass.
func TestOrganizationPinRefusesOtherOrganization(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	orgA, orgB := d.NewOrganizationNamed(t, "pin-org-a", 5), d.NewOrganizationNamed(t, "pin-org-b", 5)
	link := func(f fixture, org string) {
		d.SuperExecReplica(t, "link", `INSERT INTO pandokos.organization_tenant (tenant_id, organization_id) VALUES ($1::uuid, $2::uuid)`, f.tenant.String(), org)
	}
	a, b, loose := newFixture(t, d, "opin-a"), newFixture(t, d, "opin-b"), newFixture(t, d, "opin-loose")
	link(a, orgA.String())
	link(b, orgB.String())

	var mu sync.Mutex
	var authnRefusals, storeRefusals []string
	pin := tenant.PinToOrganization(orgA)
	db := d.OpenPinned(t, store.RoleGateway, pin, func(g string) { mu.Lock(); storeRefusals = append(storeRefusals, g); mu.Unlock() })
	idp := fakeidp.Start(t, fakeidp.Options{})
	clk := newStepClock()
	logs := &testutil.LogBuffer{}
	auth, err := authn.New(authn.Options{
		DB: db, Logger: telemetry.NewLogger(logs, "debug"), Now: clk.now, Pin: pin,
		Kinds:        []authn.Kind{authn.KindTenant, authn.KindToken},
		Tokens:       authn.TokenOptions{Keys: newIDPKeys(idp), MaxBytes: 8192, ClockSkew: time.Minute, MaxLifetime: 24 * time.Hour},
		OnPinRefusal: func(g string) { mu.Lock(); authnRefusals = append(authnRefusals, g); mu.Unlock() },
	})
	if err != nil {
		t.Fatal(err)
	}
	notPinned := func(t *testing.T, what string, err error) {
		t.Helper()
		fl := failed(t, what, err, authn.ReasonTenantNotPinned)
		if !fl.TenantID.IsZero() || fl.Detail().TenantID != "" {
			t.Errorf("%s: the failure names tenant %v: it would be written in that tenant's audit log", what, fl.TenantID)
		}
	}

	t.Run("keys of tenants", func(t *testing.T) {
		keyA, keyAID := a.key(t, nil, nil, "")
		if p, err := auth.Authenticate(ctx(t), keyA); err != nil || p.TenantID != a.tenant || p.KeyID != keyAID {
			t.Fatalf("a key of the pinned organization's tenant: %+v, %v", p, err)
		}
		keyB, _ := b.key(t, nil, nil, "")
		_, err := auth.Authenticate(ctx(t), keyB)
		notPinned(t, "a key of a tenant of another organization", err)
		keyL, _ := loose.key(t, nil, nil, "")
		_, err = auth.Authenticate(ctx(t), keyL)
		notPinned(t, "a key of a tenant with no organization", err)
		late := newFixture(t, d, "opin-late")
		link(late, orgA.String())
		keyLate, _ := late.key(t, nil, nil, "")
		if p, err := auth.Authenticate(ctx(t), keyLate); err != nil || p.TenantID != late.tenant {
			t.Errorf("a tenant the organization created after the start: %+v, %v", p, err)
		}
	})

	t.Run("tokens of a tenant issuer", func(t *testing.T) {
		issA := newTrustedIssuer(t, d, a.tenant, idp, "aud-opin-a")
		issB := newTrustedIssuer(t, d, b.tenant, idp, "aud-opin-b")
		mapSubject(t, d, a.tenant, issA, false, "w", a.sa)
		mapSubject(t, d, b.tenant, issB, false, "w", b.sa)
		if p, err := auth.Authenticate(ctx(t), idp.Sign("ES256", idp.StandardAt(clk.now(), "w", "aud-opin-a", 10*time.Minute))); err != nil || p.TenantID != a.tenant {
			t.Fatalf("the pinned organization's tenant's token: %+v, %v", p, err)
		}
		_, err := auth.Authenticate(ctx(t), idp.Sign("ES256", idp.StandardAt(clk.now(), "w", "aud-opin-b", 10*time.Minute)))
		notPinned(t, "a token of a tenant of another organization", err)
	})

	t.Run("pdk_o keys", func(t *testing.T) {
		oadb := d.OpenPinned(t, store.RoleAdmin, pin, nil)
		oauth, err := authn.New(authn.Options{DB: oadb, Logger: telemetry.NewLogger(logs, "debug"), Kinds: []authn.Kind{authn.KindOrganization}, Pin: pin,
			OnPinRefusal: func(g string) { mu.Lock(); authnRefusals = append(authnRefusals, g); mu.Unlock() }})
		if err != nil {
			t.Fatal(err)
		}
		mine, _ := orgKey(t, d, orgA, "", "", false)
		if p, err := oauth.Authenticate(ctx(t), mine); err != nil || p.OrganizationID != orgA {
			t.Fatalf("the key of the pinned organization: %+v, %v", p, err)
		}
		foreign, _ := orgKey(t, d, orgB, "", "", false)
		_, err = oauth.Authenticate(ctx(t), foreign)
		notPinned(t, "a pdk_o key of another organization", err)
	})

	t.Run("a platform key is not a tenant", func(t *testing.T) {
		adb := d.OpenPinned(t, store.RoleAdmin, pin, nil)
		pa, err := authn.New(authn.Options{DB: adb, Logger: telemetry.NewLogger(logs, "debug"), Kinds: []authn.Kind{authn.KindPlatform}, Pin: pin})
		if err != nil {
			t.Fatal(err)
		}
		key, _ := platformKey(t, d, false, "")
		if _, err := pa.Authenticate(ctx(t), key); err != nil {
			t.Errorf("a platform key on a cell pinned to an organization: %v", err)
		}
	})

	t.Run("what was refused is counted and written nowhere", func(t *testing.T) {
		mu.Lock()
		defer mu.Unlock()
		if len(authnRefusals) != 4 {
			t.Errorf("OnPinRefusal calls: %v, want 4 (two keys of tenants, a token, a pdk_o key), each with the guard authn", authnRefusals)
		}
		for _, g := range authnRefusals {
			if g != "authn" {
				t.Errorf("guard %q, want authn", g)
			}
		}
		if len(storeRefusals) != 0 {
			t.Errorf("the store's guard was reached %d times: authentication must refuse first", len(storeRefusals))
		}
		for _, tid := range []tenant.ID{a.tenant, b.tenant, loose.tenant} {
			if rows := d.FailureRows(t, tid); len(rows) != 0 {
				t.Errorf("tenant %v has %d authentication failure rows", tid, len(rows))
			}
		}
		for _, org := range []string{orgA.String(), orgB.String()} {
			for _, r := range d.OrganizationAuditRows(t, org) {
				if r.Action == "auth.failed" || r.Action == "auth.failure" {
					t.Errorf("organization %s has the audit row %s for a refusal", org, r.Action)
				}
			}
		}
	})
}
