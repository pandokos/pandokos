package authn_test

import (
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/authn"
	"github.com/pandokos/pandokos/internal/authz"
	"github.com/pandokos/pandokos/internal/store"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/internal/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeidp"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestPinRefusesOtherTenant is T-1288: on a cell pinned to A, a key, a token (of a tenant issuer and of a
// platform issuer) and a certificate of tenant B are refused as tenant_not_pinned with no tenant, so that
// nothing is written in B's audit log; the store's own guard is never reached (it would be a 500); the
// refusal is counted (M76, guard authn). A's own credentials, and a platform key, pass.
func TestPinRefusesOtherTenant(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	a, b := newFixture(t, d, "pin-a"), newFixture(t, d, "pin-b")

	var mu sync.Mutex
	var authnRefusals, storeRefusals []string
	pin := tenant.PinTo(a.tenant)
	var err error
	db := d.OpenPinned(t, store.RoleGateway, pin, func(g string) { mu.Lock(); storeRefusals = append(storeRefusals, g); mu.Unlock() })

	idp := fakeidp.Start(t, fakeidp.Options{})
	clk := newStepClock()
	logs := &testutil.LogBuffer{}
	auth, err := authn.New(authn.Options{
		DB: db, Logger: telemetry.NewLogger(logs, "debug"), Now: clk.now, Pin: pin,
		Kinds:        []authn.Kind{authn.KindTenant, authn.KindToken, authn.KindCertificate},
		Tokens:       authn.TokenOptions{Keys: newIDPKeys(idp), MaxBytes: 8192, ClockSkew: time.Minute, MaxLifetime: 24 * time.Hour},
		OnPinRefusal: func(g string) { mu.Lock(); authnRefusals = append(authnRefusals, g); mu.Unlock() },
	})
	if err != nil {
		t.Fatal(err)
	}
	counted := func() int { mu.Lock(); defer mu.Unlock(); return len(authnRefusals) }

	notPinned := func(t *testing.T, what string, err error) {
		t.Helper()
		fl := failed(t, what, err, authn.ReasonTenantNotPinned)
		if !fl.TenantID.IsZero() || fl.Detail().TenantID != "" {
			t.Errorf("%s: the failure names tenant %v: it would be written in that tenant's audit log", what, fl.TenantID)
		}
	}
	before := counted()

	t.Run("keys", func(t *testing.T) {
		keyA, keyAID := a.key(t, nil, nil, "")
		keyB, _ := b.key(t, nil, nil, "")
		p, err := auth.Authenticate(ctx(t), keyA)
		if err != nil || p.TenantID != a.tenant || p.KeyID != keyAID {
			t.Fatalf("the pinned tenant's key: %+v, %v", p, err)
		}
		_, err = auth.Authenticate(ctx(t), keyB)
		notPinned(t, "another tenant's key", err)
		// An unknown key is still unknown, not a pin refusal.
		_, err = auth.Authenticate(ctx(t), "pdk_tzzzzzzzzzzzzzzzz_zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz")
		if err == nil {
			t.Error("a made-up key was accepted")
		}
	})

	t.Run("tokens of a tenant issuer", func(t *testing.T) {
		issA := newTrustedIssuer(t, d, a.tenant, idp, "aud-pin-a")
		issB := newTrustedIssuer(t, d, b.tenant, idp, "aud-pin-b")
		mapSubject(t, d, a.tenant, issA, false, "w", a.sa)
		mapSubject(t, d, b.tenant, issB, false, "w", b.sa)
		if p, err := auth.Authenticate(ctx(t), idp.Sign("ES256", idp.StandardAt(clk.now(), "w", "aud-pin-a", 10*time.Minute))); err != nil || p.TenantID != a.tenant {
			t.Fatalf("the pinned tenant's token: %+v, %v", p, err)
		}
		_, err := auth.Authenticate(ctx(t), idp.Sign("ES256", idp.StandardAt(clk.now(), "w", "aud-pin-b", 10*time.Minute)))
		notPinned(t, "another tenant's token", err)
	})

	t.Run("tokens of a platform issuer", func(t *testing.T) {
		iss := newPlatformIssuer(t, d, idp, "aud-pin-platform", "org", map[tenant.ID]string{a.tenant: "org-a", b.tenant: "org-b"})
		mapSubject(t, d, a.tenant, iss, true, "svc", a.sa)
		mapSubject(t, d, b.tenant, iss, true, "svc", b.sa)
		tok := func(org string) string {
			return idp.Sign("ES256", idp.StandardAt(clk.now(), "svc", "aud-pin-platform", 10*time.Minute).With("org", org))
		}
		if p, err := auth.Authenticate(ctx(t), tok("org-a")); err != nil || p.TenantID != a.tenant {
			t.Fatalf("the pinned tenant through a platform issuer: %+v, %v", p, err)
		}
		_, err := auth.Authenticate(ctx(t), tok("org-b"))
		notPinned(t, "a platform issuer that asserts another tenant", err)
	})

	t.Run("certificates", func(t *testing.T) {
		ca := newCA(t)
		scopeA := newScope(t, d, a.tenant, "uri", "spiffe://pin.test/a/")
		scopeB := newScope(t, d, b.tenant, "uri", "spiffe://pin.test/b/")
		newMapping(t, d, a.tenant, scopeA, "spiffe://pin.test/a/w", a.sa)
		newMapping(t, d, b.tenant, scopeB, "spiffe://pin.test/b/w", b.sa)
		if p, err := auth.AuthenticateCertificate(ctx(t), leaf(t, ca, []string{"spiffe://pin.test/a/w"}, nil)); err != nil || p.TenantID != a.tenant {
			t.Fatalf("the pinned tenant's certificate: %+v, %v", p, err)
		}
		_, err := auth.AuthenticateCertificate(ctx(t), leaf(t, ca, []string{"spiffe://pin.test/b/w"}, nil))
		notPinned(t, "another tenant's certificate", err)
	})

	t.Run("a platform key is not a tenant", func(t *testing.T) {
		adb := d.OpenPinned(t, store.RoleAdmin, pin, nil)
		pa, err := authn.New(authn.Options{DB: adb, Logger: telemetry.NewLogger(logs, "debug"), Kinds: []authn.Kind{authn.KindPlatform}, Pin: pin})
		if err != nil {
			t.Fatal(err)
		}
		key, _ := platformKey(t, d, false, "")
		p, err := pa.Authenticate(ctx(t), key)
		if err != nil || p.Kind != authz.KindPlatform {
			t.Fatalf("a platform key on a pinned cell: %+v, %v", p, err)
		}
	})

	t.Run("what was refused is counted, and written nowhere", func(t *testing.T) {
		if got := counted() - before; got != 4 {
			t.Errorf("OnPinRefusal calls with guard authn: %d, want 4 (key, tenant token, platform token, certificate)", got)
		}
		mu.Lock()
		defer mu.Unlock()
		for _, g := range authnRefusals {
			if g != "authn" {
				t.Errorf("guard %q, want authn", g)
			}
		}
		if len(storeRefusals) != 0 {
			t.Errorf("the store's guard was reached %d times: authentication must refuse first", len(storeRefusals))
		}
		for _, tid := range []tenant.ID{a.tenant, b.tenant} {
			if rows := d.FailureRows(t, tid); len(rows) != 0 {
				t.Errorf("tenant %v has %d authentication failure rows", tid, len(rows))
			}
		}
		st := auth.Stats().Attempts
		n := int64(0)
		for k, v := range st {
			if k.Reason == authn.ReasonTenantNotPinned {
				n += v
			}
		}
		if n != 4 {
			t.Errorf("the attempts counted with the reason tenant_not_pinned: %d, want 4 (%v)", n, st)
		}
		if _, ok := st[authn.Attempt{Kind: "certificate", Result: "failed", Reason: authn.ReasonTenantNotPinned}]; !ok {
			t.Errorf("no attempt of kind certificate: %v", st)
		}
	})
}
