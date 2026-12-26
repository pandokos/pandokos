package authn_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/test/dbtest"
)

// countKeyReads makes the database count the two reads of the authentication of a virtual key: the lookup of the
// tenant of a key ID, and the rows of virtual_key that a session reads (one for each read of a principal, in a
// tenant with one key).
func countKeyReads(t *testing.T, d *dbtest.Database) (reads func() (lookups, principals int)) {
	t.Helper()
	super := d.Super(t)
	for _, q := range []string{
		`CREATE SEQUENCE public.lookups`, `CREATE SEQUENCE public.principals`,
		`GRANT USAGE ON SCHEMA public TO PUBLIC`, `GRANT USAGE ON SEQUENCE public.lookups, public.principals TO PUBLIC`,
		`ALTER FUNCTION pandokos.virtual_key_lookup(text) RENAME TO virtual_key_lookup_uncounted`,
		`CREATE FUNCTION pandokos.virtual_key_lookup(p text) RETURNS uuid LANGUAGE sql VOLATILE AS
			$$ SELECT nextval('public.lookups'); SELECT pandokos.virtual_key_lookup_uncounted(p) $$`,
		`CREATE POLICY counted ON pandokos.virtual_key AS RESTRICTIVE FOR SELECT USING (nextval('public.principals') > 0)`,
	} {
		if _, err := super.Exec(ctx(t), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	return func() (lookups, principals int) {
		t.Helper()
		if err := super.QueryRow(ctx(t), `SELECT (SELECT CASE WHEN is_called THEN last_value ELSE 0 END FROM public.lookups),
			(SELECT CASE WHEN is_called THEN last_value ELSE 0 END FROM public.principals)`).Scan(&lookups, &principals); err != nil {
			t.Fatal(err)
		}
		return lookups, principals
	}
}

type authenticated struct {
	p   authz.Principal
	err error
}

func authenticateAsync(ctx context.Context, a *authn.Authenticator, presented string) chan authenticated {
	out := make(chan authenticated, 1)
	go func() {
		p, err := a.Authenticate(lookup.Start(ctx), presented)
		out <- authenticated{p, err}
	}()
	return out
}

func waitForCallers(t *testing.T, a *authn.Authenticator, n int) {
	t.Helper()
	for deadline := time.Now().Add(4 * time.Second); authn.WaitingForKeys(a) != n; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d callers wait for a read, want %d", authn.WaitingForKeys(a), n)
		}
	}
}

// Callers that present one key at once, when nothing of it is cached, share the read of its row and nothing else: the
// secret of each is compared for it alone.
func TestVirtualKeyReadIsShared(t *testing.T) {
	t.Parallel()

	t.Run("one read, and a wrong secret is refused in it", func(t *testing.T) {
		t.Parallel()
		d := dbtest.NewMigrated(t)
		f := newFixture(t, d, "acme")
		key, keyID := f.key(t, nil, nil, "")
		wrong := otherSecret(t, key)
		reads := countKeyReads(t, d)
		a, _ := newAuth(t, d.Open(t, store.RoleGateway), time.Minute, authn.KindTenant)
		release := d.Lock(t, "role_assignment")
		var right, refused []chan authenticated
		refused = append(refused, authenticateAsync(ctx(t), a, wrong)) // the read may be begun by a wrong one
		waitForCallers(t, a, 1)
		for range 40 {
			right = append(right, authenticateAsync(ctx(t), a, key))
			refused = append(refused, authenticateAsync(ctx(t), a, wrong))
		}
		waitForCallers(t, a, 81)
		release()
		for _, c := range right {
			if r := <-c; r.err != nil || r.p.TenantID != f.tenant || r.p.KeyID != keyID {
				t.Errorf("the key: %+v, %v", r.p, r.err)
			}
		}
		for _, c := range refused {
			if r := <-c; failure(t, r.err).Reason != authn.ReasonWrongSecret || r.p.ID != "" {
				t.Errorf("a wrong secret: %+v, %v", r.p, r.err)
			}
		}
		if lookups, principals := reads(); lookups != 1 || principals != 1 {
			t.Errorf("%d lookups of the tenant and %d reads of the principal, want 1 and 1", lookups, principals)
		}
		if _, err := a.Authenticate(ctx(t), key); err != nil {
			t.Error(err)
		}
		if lookups, _ := reads(); lookups != 1 {
			t.Errorf("the shared answer was not cached: %d lookups", lookups)
		}
	})

	t.Run("an unknown key is read once and remembered", func(t *testing.T) {
		t.Parallel()
		d := dbtest.NewMigrated(t)
		key, _, _, err := authn.Generate(authn.KindTenant)
		if err != nil {
			t.Fatal(err)
		}
		reads := countKeyReads(t, d)
		a, _ := newAuth(t, d.Open(t, store.RoleGateway), time.Minute, authn.KindTenant)
		release := d.Lock(t, "virtual_key_directory")
		var asked []chan authenticated
		for range 20 {
			asked = append(asked, authenticateAsync(ctx(t), a, key.Reveal()))
		}
		waitForCallers(t, a, 20)
		release()
		for _, c := range append(asked, authenticateAsync(ctx(t), a, key.Reveal())) {
			if r := <-c; failure(t, r.err).Reason != authn.ReasonUnknownKey {
				t.Errorf("%v", r.err)
			}
		}
		if lookups, _ := reads(); lookups != 1 {
			t.Errorf("%d lookups, want 1", lookups)
		}
	})

	t.Run("the caller that began the read is cancelled", func(t *testing.T) {
		t.Parallel()
		d := dbtest.NewMigrated(t)
		f := newFixture(t, d, "acme")
		key, _ := f.key(t, nil, nil, "")
		reads := countKeyReads(t, d)
		a, _ := newAuth(t, d.Open(t, store.RoleGateway), time.Minute, authn.KindTenant)
		release := d.Lock(t, "role_assignment")
		first, cancel := context.WithCancel(ctx(t))
		leaving := authenticateAsync(first, a, key)
		waitForCallers(t, a, 1)
		staying := authenticateAsync(ctx(t), a, key)
		waitForCallers(t, a, 2)
		cancel()
		if r := <-leaving; !errors.Is(r.err, authz.ErrUnavailable) || errors.Is(r.err, authz.ErrUnauthenticated) {
			t.Errorf("the caller that left: %v, want authz.ErrUnavailable", r.err)
		}
		release()
		if r := <-staying; r.err != nil {
			t.Errorf("the caller that stayed: %v", r.err)
		}
		if lookups, _ := reads(); lookups != 1 {
			t.Errorf("%d lookups, want 1", lookups)
		}
	})

	t.Run("a failure is of every caller and is not kept", func(t *testing.T) {
		t.Parallel()
		d := dbtest.NewMigrated(t)
		f := newFixture(t, d, "acme")
		key, _ := f.key(t, nil, nil, "")
		a, _ := newAuth(t, d.Open(t, store.RoleGateway), time.Minute, authn.KindTenant)
		release := d.Lock(t, "role_assignment")
		asked := []chan authenticated{authenticateAsync(ctx(t), a, key), authenticateAsync(ctx(t), a, key)}
		waitForCallers(t, a, 2)
		if _, err := d.Super(t).Exec(ctx(t), `SELECT pg_terminate_backend(pid) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`); err != nil {
			t.Fatal(err)
		}
		for _, c := range asked {
			if r := <-c; !errors.Is(r.err, authz.ErrUnavailable) || errors.Is(r.err, authz.ErrUnauthenticated) {
				t.Errorf("%v, want authz.ErrUnavailable", r.err)
			}
		}
		release()
		if _, err := a.Authenticate(ctx(t), key); err != nil {
			t.Errorf("after the failure: %v", err)
		}
	})
}

// A key revoked while its row is being read: the caller that comes after the invalidation does not get the answer of
// that read, and the cache does not keep it.
func TestRevocationDuringTheSharedRead(t *testing.T) {
	t.Parallel()
	notified := func(a *authn.Authenticator, tenantID string) { a.Invalidate("tenant:" + tenantID) }
	for name, c := range map[string]struct {
		invalidate func(a *authn.Authenticator, tenantID string)
		another    bool // a caller comes while the read before the revocation still runs
	}{
		"the notification":                  {notified, true},
		"the notification, nobody after it": {notified, false},
		"an unknown one":                    {func(a *authn.Authenticator, _ string) { a.Invalidate("something-else") }, true},
		"a flush":                           {func(a *authn.Authenticator, _ string) { a.Flush() }, true},
		"a flush, nobody after it":          {func(a *authn.Authenticator, _ string) { a.Flush() }, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := dbtest.NewMigrated(t)
			f := newFixture(t, d, "acme")
			key, keyID := f.key(t, nil, nil, "")
			// The read of the principal takes the row as it is now, then waits for a lock that this test holds.
			super := d.Super(t)
			for _, q := range []string{
				`GRANT USAGE ON SCHEMA public TO PUBLIC`,
				`CREATE FUNCTION public.held() RETURNS boolean LANGUAGE plpgsql VOLATILE AS $$ BEGIN PERFORM pg_advisory_xact_lock_shared(1010); RETURN true; END $$`,
				`CREATE POLICY held ON pandokos.virtual_key AS RESTRICTIVE FOR SELECT TO pandokos_gateway USING (public.held())`,
			} {
				if _, err := super.Exec(ctx(t), q); err != nil {
					t.Fatalf("%s: %v", q, err)
				}
			}
			hold := d.Super(t)
			if _, err := hold.Exec(ctx(t), `SELECT pg_advisory_lock(1010)`); err != nil {
				t.Fatal(err)
			}
			a, _ := newAuth(t, d.Open(t, store.RoleGateway), time.Minute, authn.KindTenant)
			before := authenticateAsync(ctx(t), a, key)
			for deadline := time.Now().Add(4 * time.Second); ; time.Sleep(time.Millisecond) {
				var n int
				if err := super.QueryRow(ctx(t), `SELECT count(*) FROM pg_locks l JOIN pg_database b ON b.oid = l.database
					WHERE b.datname = current_database() AND l.locktype = 'advisory' AND NOT l.granted`).Scan(&n); err != nil {
					t.Fatal(err)
				}
				if n == 1 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("the read does not reach the row")
				}
			}
			f.exec(t, `UPDATE pandokos.virtual_key SET revoked_at = now() WHERE key_id = $1`, keyID)
			c.invalidate(a, f.tenant.String())
			var after chan authenticated
			if c.another {
				after = authenticateAsync(ctx(t), a, key)
				waitForCallers(t, a, 2)
			}
			if _, err := hold.Exec(ctx(t), `SELECT pg_advisory_unlock(1010)`); err != nil {
				t.Fatal(err)
			}
			if r := <-before; r.err != nil {
				t.Errorf("the caller that came before the revocation: %v; the test proves nothing if its read saw it", r.err)
			}
			if c.another {
				if r := <-after; failure(t, r.err).Reason != authn.ReasonRevoked {
					t.Errorf("the caller that came after it: %v", r.err)
				}
			}
			if _, err := a.Authenticate(ctx(t), key); failure(t, err).Reason != authn.ReasonRevoked {
				t.Errorf("the cache: %v", err)
			}
		})
	}
}

// otherSecret is a well-formed key with the key ID of key and another secret.
func otherSecret(t *testing.T, key string) string {
	t.Helper()
	other, _, _, err := authn.Generate(authn.KindTenant)
	if err != nil {
		t.Fatal(err)
	}
	return authn.WithSecretOf(key, other.Reveal())
}
