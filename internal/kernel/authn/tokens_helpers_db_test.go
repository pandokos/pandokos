package authn_test

import (
	"context"
	"crypto"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/jwks"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeidp"
	"github.com/pandokos/pandokos/test/testutil"
)

// idpKeys is a key source backed by the keys of fake issuers, without HTTP: the source is found
// by its issuer URL.
type idpKeys struct {
	mu   sync.Mutex
	idps map[string]*fakeidp.Server
}

func newIDPKeys(idps ...*fakeidp.Server) *idpKeys {
	k := &idpKeys{idps: map[string]*fakeidp.Server{}}
	for _, s := range idps {
		k.idps[s.Issuer()] = s
	}
	return k
}

func (k *idpKeys) Key(_ context.Context, src jwks.Source, kid, alg string) (crypto.PublicKey, error) {
	k.mu.Lock()
	idp := k.idps[src.Issuer]
	k.mu.Unlock()
	if idp == nil {
		return nil, jwks.ErrKeyNotFound
	}
	if kid == "" {
		return idp.PublicKey(alg), nil
	}
	if pub := idp.PublicKeyByID(kid); pub != nil {
		return pub, nil
	}
	return nil, jwks.ErrKeyNotFound
}

// stepClock is a clock the test moves; it starts at the real time of the test, so that tokens
// signed with real time claims are valid.
type stepClock struct {
	mu sync.Mutex
	t  time.Time
}

func newStepClock() *stepClock { return &stepClock{t: time.Now().UTC().Truncate(time.Second)} }
func (c *stepClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}
func (c *stepClock) advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// tokenRig is a migrated database, a fake issuer, and an authenticator of the gateway role that
// accepts tokens.
type tokenRig struct {
	d    *dbtest.Database
	idp  *fakeidp.Server
	keys *idpKeys
	clk  *stepClock
	ttl  time.Duration
	auth *authn.Authenticator
	logs *testutil.LogBuffer
}

// newTokenRig builds the authenticator with the given principal cache lifetime (0: none).
func newTokenRig(t *testing.T, d *dbtest.Database, ttl time.Duration, more ...*fakeidp.Server) *tokenRig {
	t.Helper()
	r := &tokenRig{d: d, idp: fakeidp.Start(t, fakeidp.Options{}), clk: newStepClock(), ttl: ttl, logs: &testutil.LogBuffer{}}
	r.keys = newIDPKeys(append([]*fakeidp.Server{r.idp}, more...)...)
	var err error
	r.auth, err = authn.New(authn.Options{
		DB: d.Open(t, store.RoleGateway), Logger: telemetry.NewLogger(r.logs, "debug"), Kinds: []authn.Kind{authn.KindTenant, authn.KindToken},
		CacheTTL: ttl, Now: r.clk.now,
		Tokens: authn.TokenOptions{Keys: r.keys, MaxBytes: 8192, ClockSkew: 60 * time.Second, MaxLifetime: 24 * time.Hour},
	})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// token signs a token of the fake issuer at the clock of the rig, for ten minutes.
func (r *tokenRig) token(t *testing.T, alg, sub string, aud any) string {
	t.Helper()
	return r.idp.Sign(alg, r.idp.StandardAt(r.clk.now(), sub, aud, 10*time.Minute))
}

// The helpers of the plan: they write as the owner of the database (the handlers of the
// administration API are not needed to build a world), which fires the same triggers.

// newTenantIssuer registers the fake issuer, with the audience, as an issuer of the organization of the tenant and
// returns the ID of the registration.
func newTenantIssuer(t *testing.T, d *dbtest.Database, tid tenant.ID, srv *fakeidp.Server, audience string) string {
	t.Helper()
	return newOrganizationIssuer(t, d, d.OrganizationOf(t, tid), srv, audience)
}

// newPlatformIssuer registers the fake issuer at platform level with the audience.
func newPlatformIssuer(t *testing.T, d *dbtest.Database, srv *fakeidp.Server, audience string) string {
	t.Helper()
	var id string
	err := d.Super(t).QueryRow(ctx(t), `INSERT INTO pandokos.platform_issuer (name, issuer, audience) VALUES ($1, $2, $3) RETURNING id::text`,
		"shared-"+testutil.RandomUUID()[24:], srv.Issuer(), audience).Scan(&id)
	if err != nil {
		t.Fatalf("platform issuer: %v", err)
	}
	return id
}

// mapPlatformSubject maps the subject of the platform issuer onto the account of the platform and returns the ID of
// the mapping.
func mapPlatformSubject(t *testing.T, d *dbtest.Database, issuerID, subject, accountID string) string {
	t.Helper()
	var id string
	if err := d.Super(t).QueryRow(ctx(t), `INSERT INTO pandokos.platform_subject_mapping (issuer_id, subject, service_account_id) VALUES ($1::uuid, $2, $3::uuid) RETURNING id::text`,
		issuerID, subject, accountID).Scan(&id); err != nil {
		t.Fatalf("platform subject mapping: %v", err)
	}
	return id
}

// mapSubject maps the subject of an issuer of the tenant's organization onto the service account of the tenant and
// returns the ID of the mapping.
func mapSubject(t *testing.T, d *dbtest.Database, tid tenant.ID, issuerID, subject, serviceAccountID string) string {
	t.Helper()
	return d.SeedTenantIdentityMapping(t, d.OrganizationOf(t, tid), issuerID, tid, serviceAccountID, subject)
}

// newServiceAccount creates a service account with the roles and returns its ID.
func newServiceAccount(t *testing.T, d *dbtest.Database, tid tenant.ID, name string, roles ...string) string {
	t.Helper()
	var id string
	if err := d.Super(t).QueryRow(ctx(t), `INSERT INTO pandokos.service_account (tenant_id, name) VALUES ($1::uuid, $2) RETURNING id::text`, tid.String(), name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	for _, r := range roles {
		if _, err := d.Super(t).Exec(ctx(t), `INSERT INTO pandokos.role_assignment (tenant_id, service_account_id, role) VALUES ($1::uuid, $2::uuid, $3)`, tid.String(), id, r); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func exec(t *testing.T, d *dbtest.Database, sql string, args ...any) {
	t.Helper()
	if _, err := d.Super(t).Exec(ctx(t), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// execInTenant and execInOrganization run a statement in a session of the tenant or of the organization, as the product
// does: the database tells the caches whose rows changed by the session.
func execInTenant(t *testing.T, d *dbtest.Database, tid tenant.ID, sql string, args ...any) {
	t.Helper()
	execIn(t, d, []string{"app.tenant_id", tid.String()}, sql, args...)
}

func execInOrganization(t *testing.T, d *dbtest.Database, org organization.ID, sql string, args ...any) {
	t.Helper()
	execIn(t, d, []string{"app.scope", "organization", "app.organization_id", org.String()}, sql, args...)
}

func execIn(t *testing.T, d *dbtest.Database, settings []string, sql string, args ...any) {
	t.Helper()
	tx, err := d.Super(t).Begin(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx(t)) }()
	for i := 0; i < len(settings); i += 2 {
		if _, err := tx.Exec(ctx(t), `SELECT set_config($1, $2, true)`, settings[i], settings[i+1]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tx.Exec(ctx(t), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	if err := tx.Commit(ctx(t)); err != nil {
		t.Fatal(err)
	}
}

func newLogger(w *testutil.LogBuffer) *slog.Logger { return telemetry.NewLogger(w, "debug") }
