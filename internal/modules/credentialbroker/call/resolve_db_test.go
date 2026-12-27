package call_test

// The connection of a call read from the database, its cache and its invalidation (sprint 15.2, section 5.8):
// T-1730 to T-1732 and T-1737.

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/vaulttest"
)

func dbCtx(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	return c
}

// countingProvider counts the unwraps and can be taken down.
type countingProvider struct {
	vault.KeyProvider
	unwraps *atomic.Int64
	down    *atomic.Bool
}

func (p countingProvider) Unwrap(ctx context.Context, version string, wrapped, aad []byte) ([]byte, error) {
	if p.down.Load() {
		return nil, vault.ErrProviderUnavailable
	}
	p.unwraps.Add(1)
	return p.KeyProvider.Unwrap(ctx, version, wrapped, aad)
}

type dbWorld struct {
	d         *dbtest.Database
	admin, gw *store.DB
	prov      countingProvider
	sealer    *vault.Sealer
}

func newDBWorld(t *testing.T) *dbWorld {
	t.Helper()
	d := dbtest.NewMigrated(t)
	w := &dbWorld{d: d, admin: d.Open(t, store.RoleAdmin), gw: d.Open(t, store.RoleGateway),
		prov: countingProvider{vaulttest.ProviderFor(t, d), &atomic.Int64{}, &atomic.Bool{}}}
	domain, err := vault.NewDomain("credential-broker", "connection-credentials")
	if err != nil {
		t.Fatal(err)
	}
	if w.sealer, err = vault.NewSealer(vault.InstallationKeyring(w.prov.KeyProvider), domain); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *dbWorld) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := w.d.Super(t).Exec(dbCtx(t), sql, args...); err != nil {
		t.Fatalf("%v\n%s", err, sql)
	}
}

type spec struct {
	name, baseURL, scheme string
	header, username      any
	private, all          bool
}

// create inserts a connection of the tenant and returns its ID.
func (w *dbWorld) create(t *testing.T, tid tenant.ID, s spec) (id string) {
	t.Helper()
	if s.baseURL == "" {
		s.baseURL = "https://api.example.test/v1"
	}
	if s.scheme == "" {
		s.scheme = "bearer"
	}
	err := w.d.Super(t).QueryRow(dbCtx(t), `INSERT INTO pandokos.connection (tenant_id, name, base_url, private, scheme, header_name, username, use_all)
		VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8) RETURNING id::text`, tid.String(), s.name, s.baseURL, s.private, s.scheme, s.header, s.username, s.all).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// write seals the value in the module's domain and stores it as the credential of the connection, replacing one.
func (w *dbWorld) write(t *testing.T, tid tenant.ID, conn, value string) {
	t.Helper()
	w.exec(t, `DELETE FROM pandokos.connection_credential WHERE connection_id = $1::uuid`, conn)
	var record string
	if err := w.d.Super(t).QueryRow(dbCtx(t), `SELECT pandokos.uuid_v7()::text`).Scan(&record); err != nil {
		t.Fatal(err)
	}
	var sealed vault.Sealed
	if err := w.admin.WithTenant(dbCtx(t), tid, func(ctx context.Context, tx store.Tx) (err error) {
		sealed, err = w.sealer.Seal(ctx, tx, tid, record, secret.New(value))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	w.exec(t, `INSERT INTO pandokos.connection_credential (tenant_id, id, connection_id, key_version, sealed, fingerprint)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6)`, tid.String(), record, conn, sealed.KeyVersion, sealed.Secret, sealed.Fingerprint)
}

func (w *dbWorld) admit(t *testing.T, tid tenant.ID, conn, account string) {
	t.Helper()
	w.exec(t, `INSERT INTO pandokos.connection_service_account (tenant_id, connection_id, service_account_id) VALUES ($1::uuid, $2::uuid, $3::uuid)`, tid.String(), conn, account)
}

// principal is the account of a tenant as the authenticator gives it.
func principalOf(tid tenant.ID, account string) authz.Principal {
	p := caller()
	p.TenantID, p.ID = tid, account
	return p
}

// resolver returns a resolver on the gateway role with a lifetime of thirty seconds.
func (w *dbWorld) resolver(t *testing.T, mutate ...func(*call.ResolverOptions)) *call.Resolver {
	t.Helper()
	o := call.ResolverOptions{DB: w.gw, Keyring: vault.InstallationKeyring(w.prov), Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		CredentialTTL: 30 * time.Second, DataKeyTTL: 5 * time.Minute}
	for _, m := range mutate {
		m(&o)
	}
	r, err := call.NewResolver(o)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func resolve(t *testing.T, r *call.Resolver, p authz.Principal, name string) (call.Resolved, error) {
	t.Helper()
	return r.Resolve(dbCtx(t), p, strings.Repeat("a", 32), name)
}

// ready demands a connection with the secret.
func ready(t *testing.T, r *call.Resolver, p authz.Principal, name, value string) call.Resolved {
	t.Helper()
	got, err := resolve(t, r, p, name)
	if err != nil {
		t.Fatalf("resolve %s: %v", name, err)
	}
	if got.Secret.Reveal() != value {
		t.Errorf("%s: the secret is not the one written", name)
	}
	return got
}

func refusedWith(t *testing.T, r *call.Resolver, p authz.Principal, name string, want error) {
	t.Helper()
	if _, err := resolve(t, r, p, name); !errors.Is(err, want) {
		t.Errorf("resolve %s: %v, want %v", name, err, want)
	}
}

// T-1730: a ready connection gives its members and the secret written, for each scheme; another tenant's name is not
// found; access by use_all, by the list and refused.
func TestResolve(t *testing.T) {
	t.Parallel()
	w := newDBWorld(t)
	tid, other := w.d.SeedTenant(t, "res-a"), w.d.SeedTenant(t, "res-b")
	account, second := w.d.SeedServiceAccount(t, tid, "caller"), w.d.SeedServiceAccount(t, tid, "second")
	p := principalOf(tid, account)
	r := w.resolver(t)
	for name, s := range map[string]spec{
		"header": {scheme: "api_key_header", header: "x-api-key"},
		"bearer": {baseURL: "http://inner.example.test:8080/a/b", private: true},
		"basic":  {scheme: "basic", username: "alice", baseURL: "https://api.example.test"},
	} {
		s.name, s.all = name, true
		conn, value := w.create(t, tid, s), random("value-"+name)
		w.write(t, tid, conn, value)
		got := ready(t, r, p, name, value)
		base := s.baseURL
		if base == "" {
			base = "https://api.example.test/v1"
		}
		want, err := url.Parse(base)
		if err != nil {
			t.Fatal(err)
		}
		if got.ID != conn || got.Name != name || got.Base == nil || got.Base.String() != want.String() || got.Private != s.private {
			t.Errorf("%s: %+v", name, got)
		}
		scheme := connection.Scheme{Type: connection.SchemeType(s.scheme)}
		if s.scheme == "" {
			scheme.Type = connection.SchemeBearer
		}
		if h, ok := s.header.(string); ok {
			scheme.HeaderName = h
		}
		if u, ok := s.username.(string); ok {
			scheme.Username = u
		}
		if !got.Scheme.Equal(scheme) {
			t.Errorf("%s: the scheme %+v, want %+v", name, got.Scheme, scheme)
		}
	}

	listed := w.create(t, tid, spec{name: "listed"})
	value := random("value")
	w.write(t, tid, listed, value)
	w.admit(t, tid, listed, account)
	ready(t, r, p, "listed", value)
	refusedWith(t, r, principalOf(tid, second), "listed", call.ErrNotFound)
	if _, err := resolve(t, r, principalOf(tid, second), "listed"); !call.NotAdmitted(err) {
		t.Errorf("an account that is not admitted: %v, want NotAdmitted", err)
	}
	refusedWith(t, r, p, "absent", call.ErrNotFound)
	if _, err := resolve(t, r, p, "absent"); call.NotAdmitted(err) {
		t.Error("an unknown name is not a refused account")
	}

	// Another tenant has the same name, with use_all: it is its own, and ours is not seen from there.
	theirs := w.create(t, other, spec{name: "listed", all: true})
	w.write(t, other, theirs, "value-of-the-other-tenant")
	o := principalOf(other, w.d.SeedServiceAccount(t, other, "caller"))
	ready(t, r, o, "listed", "value-of-the-other-tenant")
	refusedWith(t, r, o, "header", call.ErrNotFound)
}

// T-1731: the cache of the ready connections.
func TestCache(t *testing.T) {
	t.Parallel()
	w := newDBWorld(t)
	tid := w.d.SeedTenant(t, "cache-a")
	account, second := w.d.SeedServiceAccount(t, tid, "caller"), w.d.SeedServiceAccount(t, tid, "second")
	p := principalOf(tid, account)
	var now atomic.Int64
	now.Store(time.Now().UnixNano())
	r := w.resolver(t, func(o *call.ResolverOptions) {
		o.Now = func() time.Time { return time.Unix(0, now.Load()) }
	})
	disable := func(conn string, enabled bool) {
		t.Helper()
		w.exec(t, `UPDATE pandokos.connection SET enabled = $2 WHERE id = $1::uuid`, conn, enabled)
	}
	newReady := func(name string, all bool) (conn, value string) {
		t.Helper()
		conn, value = w.create(t, tid, spec{name: name, all: all}), random("value-"+name)
		w.write(t, tid, conn, value)
		return conn, value
	}

	t.Run("within the lifetime nothing is read, after it the connection is read again", func(t *testing.T) {
		conn, value := newReady("lifetime", true)
		ready(t, r, p, "lifetime", value)
		disable(conn, false) // behind the back of the cache: nothing notifies this resolver
		now.Add(int64(29 * time.Second))
		ready(t, r, p, "lifetime", value)
		now.Add(int64(2 * time.Second))
		refusedWith(t, r, p, "lifetime", call.ErrDisabled)
	})

	t.Run("what is not ready, or unknown, is not cached", func(t *testing.T) {
		conn, value := newReady("off", true)
		disable(conn, false)
		refusedWith(t, r, p, "off", call.ErrDisabled)
		disable(conn, true)
		ready(t, r, p, "off", value)

		bare := w.create(t, tid, spec{name: "bare", all: true})
		refusedWith(t, r, p, "bare", call.ErrNoCredential)
		w.write(t, tid, bare, "value-written-later")
		ready(t, r, p, "bare", "value-written-later")

		refusedWith(t, r, p, "later", call.ErrNotFound)
		_, later := newReady("later", true)
		ready(t, r, p, "later", later)
	})

	t.Run("access is checked on a cached entry", func(t *testing.T) {
		conn, value := newReady("listed", false)
		w.admit(t, tid, conn, account)
		ready(t, r, p, "listed", value)
		refusedWith(t, r, principalOf(tid, second), "listed", call.ErrNotFound)
		// The account that is not admitted asks first: the entry it leaves admits the one that is.
		conn2, value2 := newReady("listed-2", false)
		w.admit(t, tid, conn2, account)
		refusedWith(t, r, principalOf(tid, second), "listed-2", call.ErrNotFound)
		ready(t, r, p, "listed-2", value2)
	})

	t.Run("a full cache is emptied", func(t *testing.T) {
		small := w.resolver(t)
		small.SetMaxEntries(2)
		a, av := newReady("full-a", true)
		b, bv := newReady("full-b", true)
		c, cv := newReady("full-c", true)
		ready(t, small, p, "full-a", av)
		ready(t, small, p, "full-b", bv)
		ready(t, small, p, "full-c", cv) // the map is full: emptied, then this one
		for _, conn := range []string{a, b, c} {
			disable(conn, false)
		}
		ready(t, small, p, "full-c", cv)
		refusedWith(t, small, p, "full-a", call.ErrDisabled)
		refusedWith(t, small, p, "full-b", call.ErrDisabled)
	})

	t.Run("a read that raced an invalidation is not cached", func(t *testing.T) {
		conn, _ := newReady("raced", true)
		fresh := w.resolver(t)
		release := w.d.LockTable(t, "connection")
		done := make(chan error, 1)
		go func() {
			_, err := fresh.Resolve(context.Background(), p, strings.Repeat("a", 32), "raced")
			done <- err
		}()
		super := w.d.Super(t)
		testutil.Eventually(t, long, "the read to wait for the table", func() bool {
			var n int
			err := super.QueryRow(dbCtx(t), `SELECT count(*)::int FROM pg_catalog.pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n)
			return err == nil && n > 0
		})
		fresh.Invalidate("vault:" + tid.String())
		release()
		if err := await(t, done, "the raced read"); err != nil {
			t.Fatal(err)
		}
		disable(conn, false)
		refusedWith(t, fresh, p, "raced", call.ErrDisabled)
	})
}

// listen runs a listener of the gateway role for a resolver and returns when it listens; reset counts the
// (re)connections.
func (w *dbWorld) listen(t *testing.T, r *call.Resolver) (reset chan struct{}) {
	t.Helper()
	reset = make(chan struct{}, 16)
	l, err := store.NewListener(store.ListenerOptions{Conn: w.d.ConnOptions("gateway"), Role: store.RoleGateway,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), OnNotify: r.Invalidate,
		OnReset: func() { r.Flush(); reset <- struct{}{} }})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Go(func() { l.Run(ctx) })
	t.Cleanup(func() { cancel(); wg.Wait() })
	await(t, reset, "the listener")
	return reset
}

// T-1732: a change made through one instance takes effect in the other, whose cache lives for sixty seconds; the
// payloads that are dropped, ignored and unknown; a reconnection flushes.
func TestInvalidation(t *testing.T) {
	t.Parallel()
	w := newDBWorld(t)
	tid := w.d.SeedTenant(t, "inv-a")
	account := w.d.SeedServiceAccount(t, tid, "caller")
	p := principalOf(tid, account)
	long60 := func(o *call.ResolverOptions) { o.CredentialTTL = time.Minute }
	one, two := w.resolver(t, long60), w.resolver(t, long60)
	w.listen(t, one)
	w.listen(t, two)

	for _, c := range []struct {
		name   string
		change func(conn, value string)
		after  func(got call.Resolved, err error) bool
	}{
		{"revocation", func(conn, _ string) {
			w.exec(t, `DELETE FROM pandokos.connection_credential WHERE connection_id = $1::uuid`, conn)
		},
			func(_ call.Resolved, err error) bool { return errors.Is(err, call.ErrNoCredential) }},
		{"replacement", func(conn, value string) { w.write(t, tid, conn, value+"-new") },
			func(got call.Resolved, err error) bool {
				return err == nil && strings.HasSuffix(got.Secret.Reveal(), "-new")
			}},
		{"disable", func(conn, _ string) {
			w.exec(t, `UPDATE pandokos.connection SET enabled = false WHERE id = $1::uuid`, conn)
		},
			func(_ call.Resolved, err error) bool { return errors.Is(err, call.ErrDisabled) }},
		{"access", func(conn, _ string) {
			w.exec(t, `DELETE FROM pandokos.connection_service_account WHERE connection_id = $1::uuid`, conn)
		},
			func(_ call.Resolved, err error) bool { return call.NotAdmitted(err) }},
		{"address", func(conn, value string) {
			w.exec(t, `DELETE FROM pandokos.connection_credential WHERE connection_id = $1::uuid`, conn)
			w.exec(t, `UPDATE pandokos.connection SET base_url = 'https://moved.example.test' WHERE id = $1::uuid`, conn)
			w.write(t, tid, conn, value)
		}, func(got call.Resolved, err error) bool { return err == nil && got.Base.Host == "moved.example.test" }},
		{"deletion", func(conn, _ string) { w.exec(t, `DELETE FROM pandokos.connection WHERE id = $1::uuid`, conn) },
			func(_ call.Resolved, err error) bool {
				return errors.Is(err, call.ErrNotFound) && !call.NotAdmitted(err)
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			conn, value := w.create(t, tid, spec{name: c.name}), random("value")
			w.write(t, tid, conn, value)
			w.admit(t, tid, conn, account)
			ready(t, one, p, c.name, value)
			ready(t, two, p, c.name, value)
			c.change(conn, value)
			testutil.Eventually(t, 2*time.Second, "the other instance to see the "+c.name, func() bool {
				return c.after(two.Resolve(context.Background(), p, strings.Repeat("a", 32), c.name))
			})
		})
	}

	t.Run("the payloads", func(t *testing.T) {
		other := w.d.SeedTenant(t, "inv-b")
		r := w.resolver(t, long60)
		for i, c := range []struct {
			payload string
			dropped bool
		}{
			{"vault:" + tid.String(), true}, {"tenant:" + tid.String(), true}, {"something", true}, {"", true}, {"vault:not-an-id", true},
			{"vault:" + other.String(), false}, {"tenant:" + other.String(), false}, {"platform", false}, {"issuers", false},
			{"probe:abc", false}, {"catalog", false}, {"catalog:" + tid.String(), false}, {"limits", false}, {"limits:" + tid.String(), false},
			{"organization:" + w.d.OrganizationOf(t, tid).String(), false}, // the connection names no application
		} {
			name := "payload-" + string(rune('a'+i))
			conn, value := w.create(t, tid, spec{name: name, all: true}), random("value")
			w.write(t, tid, conn, value)
			ready(t, r, p, name, value)
			w.exec(t, `UPDATE pandokos.connection SET enabled = false WHERE id = $1::uuid`, conn)
			r.Invalidate(c.payload)
			_, err := resolve(t, r, p, name)
			if c.dropped != errors.Is(err, call.ErrDisabled) {
				t.Errorf("after %q: %v, dropped should be %v", c.payload, err, c.dropped)
			}
		}
	})

	t.Run("a reconnection flushes", func(t *testing.T) {
		r := w.resolver(t, long60)
		conn, value := w.create(t, tid, spec{name: "reconnect", all: true}), random("value")
		w.write(t, tid, conn, value)
		// Listening starts after these writes: a notification of theirs that arrives late would drop the entry.
		reset := w.listen(t, r)
		ready(t, r, p, "reconnect", value)
		// A change that sends no notification: only the reconnection can make it seen.
		w.d.SuperExecReplica(t, "disable without a notification", `UPDATE pandokos.connection SET enabled = false WHERE id = $1::uuid`, conn)
		ready(t, r, p, "reconnect", value)
		w.exec(t, `SELECT pg_catalog.pg_terminate_backend(pid) FROM pg_catalog.pg_stat_activity
			WHERE datname = current_database() AND application_name = 'pandokos-gateway-listen'`)
		await(t, reset, "the reconnection")
		refusedWith(t, r, p, "reconnect", call.ErrDisabled)
	})
}

// T-1737: a key service that is away: the resolver is unavailable, the call is 503 with Retry-After, the line has the
// cause and the request ID and no tenant; two unsealers unwrap once each, concurrent first calls of one share a load.
func TestKeyServiceAway(t *testing.T) {
	t.Parallel()
	w := newDBWorld(t)
	tid := w.d.SeedTenant(t, "away-a")
	p := principalOf(tid, w.d.SeedServiceAccount(t, tid, "caller"))
	var names []string
	var values []string
	for i := range 8 {
		name := "c" + string(rune('a'+i))
		conn, value := w.create(t, tid, spec{name: name, all: true}), random("value")
		w.write(t, tid, conn, value)
		names, values = append(names, name), append(values, value)
	}

	logs := &testutil.LogBuffer{}
	r := w.resolver(t, func(o *call.ResolverOptions) { o.Logger = slog.New(slog.NewJSONHandler(logs, nil)) })
	w.prov.down.Store(true)
	if _, err := resolve(t, r, p, names[0]); !errors.Is(err, vault.ErrUnavailable) {
		t.Errorf("with the provider down: %v, want vault.ErrUnavailable", err)
	}
	api := newAPI(t)
	b := newBroker(t, api, func(o *call.Options) { o.Connections = r })
	b.auth.set(b.key, p)
	a := b.do(t, "GET", "/-/connections/"+names[0], "")
	ownAnswer(t, "the key service away", a, 503, call.CodeUnavailable)
	if a.Header.Get("Retry-After") != "5" || api.count() != 0 {
		t.Errorf("Retry-After %q, %d requests of the API", a.Header.Get("Retry-After"), api.count())
	}
	lines := logs.Find(t, "credential cannot be opened")
	if len(lines) == 0 {
		t.Fatalf("no line says why:\n%s", logs.String())
	}
	last := lines[len(lines)-1]
	if last["cause"] != "kek_provider_unavailable" || last["request_id"] != a.Header.Get(call.HeaderRequestID) {
		t.Errorf("the line %v", last)
	}
	if strings.Contains(logs.String(), tid.String()) || strings.Contains(b.logs.String(), tid.String()) {
		t.Error("a line names the tenant")
	}

	// Each unsealer unwraps the data key of the tenant once, whatever it opens with it afterwards.
	w.prov.down.Store(false)
	w.prov.unwraps.Store(0)
	first, second := w.resolver(t), w.resolver(t)
	var wg sync.WaitGroup
	for i := range names {
		wg.Go(func() {
			got, err := first.Resolve(context.Background(), p, strings.Repeat("a", 32), names[i])
			if err != nil || got.Secret.Reveal() != values[i] {
				t.Errorf("%s: %v", names[i], err)
			}
		})
	}
	wg.Wait()
	if n := w.prov.unwraps.Load(); n != 1 {
		t.Errorf("%d unwraps for concurrent first calls, want 1", n)
	}
	ready(t, second, p, names[0], values[0])
	ready(t, second, p, names[1], values[1])
	if n := w.prov.unwraps.Load(); n != 2 {
		t.Errorf("%d unwraps with two unsealers, want 2", n)
	}
}
