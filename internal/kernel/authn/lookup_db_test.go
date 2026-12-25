package authn_test

import (
	"context"
	"errors"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/boundtest"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeidp"
	"github.com/pandokos/pandokos/test/testutil"
)

// boundedRefusal requires the authentication of presented to be refused as unavailable when the stage is spent.
func boundedRefusal(t *testing.T, what string, a *authn.Authenticator, presented string) {
	t.Helper()
	err := boundtest.Bounded(t, what, func(ctx context.Context) error {
		_, err := a.Authenticate(ctx, presented)
		return err
	})
	if !errors.Is(err, authz.ErrUnavailable) || errors.Is(err, authz.ErrUnauthenticated) {
		t.Errorf("%s: %v, want authz.ErrUnavailable", what, err)
	}
}

// A database that never answers ends the authentication of a key and of a token with the class "unavailable".
func TestAuthenticateOnSilentDatabase(t *testing.T) {
	t.Parallel()
	idp := fakeidp.Start(t, fakeidp.Options{})
	a, err := authn.New(authn.Options{
		DB: boundtest.SilentStore(t, store.RoleGateway, 1), Logger: telemetry.NewLogger(&testutil.LogBuffer{}, "debug"),
		Kinds: []authn.Kind{authn.KindTenant, authn.KindToken}, CacheTTL: lookup.Timeout,
		Tokens: authn.TokenOptions{Keys: newIDPKeys(idp), MaxBytes: 8192},
	})
	if err != nil {
		t.Fatal(err)
	}
	key, _, _, err := authn.Generate(authn.KindTenant)
	if err != nil {
		t.Fatal(err)
	}
	clk := newStepClock()
	token := idp.Sign("ES256", idp.StandardAt(clk.now(), "someone", "somewhere", lookup.Timeout*60))
	t.Run("key", func(t *testing.T) {
		t.Parallel()
		boundedRefusal(t, "a key", a, key.Reveal())
	})
	t.Run("token", func(t *testing.T) {
		t.Parallel()
		boundedRefusal(t, "a token", a, token)
	})
}

// A lock that no read passes, on the table of each read of the authentication of a key, ends the authentication in
// the same way; the refusal is not kept: the key authenticates once the lock is gone.
func TestAuthenticateKeyOnLockedRows(t *testing.T) {
	t.Parallel()
	for name, table := range map[string]string{
		"the tenant of the key": "virtual_key_directory",
		"the principal":         "role_assignment",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := dbtest.NewMigrated(t)
			f := newFixture(t, d, "acme")
			key, _ := f.key(t, nil, nil, "")
			a, _ := newAuth(t, d.Open(t, store.RoleGateway), lookup.Timeout*6, authn.KindTenant)
			release := d.Lock(t, table)
			boundedRefusal(t, name, a, key)
			release()
			if _, err := a.Authenticate(lookup.Start(ctx(t)), key); err != nil {
				t.Errorf("after the lock: %v", err)
			}
		})
	}
}

// The check of an organization pin is one of the reads.
func TestAuthenticatePinOnLockedRows(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	f := newFixture(t, d, "acme")
	key, _ := f.key(t, nil, nil, "")
	pin := tenant.PinToOrganization(d.OrganizationOf(t, f.tenant))
	a, err := authn.New(authn.Options{DB: d.OpenPinned(t, store.RoleGateway, pin, nil), Logger: telemetry.NewLogger(&testutil.LogBuffer{}, "debug"),
		Kinds: []authn.Kind{authn.KindTenant}, Pin: pin})
	if err != nil {
		t.Fatal(err)
	}
	release := d.Lock(t, "organization_tenant")
	boundedRefusal(t, "the pin", a, key)
	release()
	if _, err := a.Authenticate(lookup.Start(ctx(t)), key); err != nil {
		t.Errorf("after the lock: %v", err)
	}
}

// Each read of the authentication of a token is bounded: the registration, the identity and the account.
func TestAuthenticateTokenOnLockedRows(t *testing.T) {
	t.Parallel()
	for name, table := range map[string]string{
		"the registration": "organization_issuer",
		"the identity":     "identity_mapping",
		"the account":      "role_assignment",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := dbtest.NewMigrated(t)
			f := newFixture(t, d, "acme")
			r := newTokenRig(t, d, 0)
			mapSubject(t, d, f.tenant, newTenantIssuer(t, d, f.tenant, r.idp, "somewhere"), "someone", f.sa)
			token := r.token(t, "ES256", "someone", "somewhere")
			if _, err := r.auth.Authenticate(ctx(t), token); err != nil {
				t.Fatalf("before the lock: %v", err)
			}
			release := d.Lock(t, table)
			boundedRefusal(t, name, r.auth, token)
			release()
			if _, err := r.auth.Authenticate(lookup.Start(ctx(t)), token); err != nil {
				t.Errorf("after the lock: %v", err)
			}
		})
	}
}
