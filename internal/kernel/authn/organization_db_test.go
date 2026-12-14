package authn_test

import (
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
)

// orgKey inserts an organization key with a real secret and returns the key and its ID. hash is a SQL expression
// for the stored hash ("" for the hash of the secret), expires one for expires_at ("" for none), and a revoked key
// is revoked after the insert.
func orgKey(t *testing.T, d *dbtest.Database, org organization.ID, hash, expires string, revoked bool) (key, keyID string) {
	t.Helper()
	k, keyID, sum, err := authn.Generate(authn.KindOrganization)
	if err != nil {
		t.Fatal(err)
	}
	if hash == "" {
		hash = "$3"
	}
	if expires == "" {
		expires = "NULL"
	}
	args := []any{org.String(), keyID, sum[:]}
	if hash != "$3" {
		args = args[:2]
	}
	if _, err := d.Super(t).Exec(ctx(t), `WITH a AS (INSERT INTO pandokos.organization_service_account (organization_id, name, roles)
		VALUES ($1::uuid, 'key-' || $2::text, ARRAY['organization-admin']) RETURNING id)
		INSERT INTO pandokos.organization_key (organization_id, key_id, description, service_account_id, secret_hash, expires_at)
		SELECT $1::uuid, $2, 'ci', a.id, `+hash+`, `+expires+` FROM a`, args...); err != nil {
		t.Fatal(err)
	}
	if revoked {
		if _, err := d.Super(t).Exec(ctx(t), `UPDATE pandokos.organization_key SET revoked_at = now() WHERE key_id = $1`, keyID); err != nil {
			t.Fatal(err)
		}
	}
	return k.Reveal(), keyID
}

// TestOrganizationKeys is the authentication half of T-1446: a valid key, a wrong secret, a revoked and an expired
// key, an unknown key ID, a deleted organization, a suspended one, and the gateway listener.
func TestOrganizationKeys(t *testing.T) {
	t.Parallel()
	dbtest.EachMode(t, func(t *testing.T, d *dbtest.Database) {
		org := d.NewOrganizationNamed(t, "acme-org", 5)
		auth, _ := newAuth(t, d.Open(t, store.RoleAdmin), 0, authn.KindOrganization)
		gwAuth, _ := newAuth(t, d.Open(t, store.RoleGateway), 0, authn.KindTenant)
		good, goodID := orgKey(t, d, org, "", "", false)

		p, err := auth.Authenticate(ctx(t), good)
		if err != nil {
			t.Fatal(err)
		}
		if p.Kind != authz.KindServiceAccount || p.KeyID != goodID || p.OrganizationID != org || p.OrganizationName != "acme-org" ||
			p.OrganizationState != organization.StateActive || len(p.Roles) != 1 || p.Roles[0] != authz.RoleOrganizationAdmin || !p.TenantID.IsZero() {
			t.Errorf("principal: %+v", p)
		}
		if got := authz.Decide(p, authz.OrganizationTenantWrite, authz.Target{OrganizationID: org}); got != authz.Allow {
			t.Errorf("the administrator is %v on its organization", got)
		}

		unknown, _, _, _ := authn.Generate(authn.KindOrganization)
		if _, err := auth.Authenticate(ctx(t), unknown.Reveal()); failure(t, err).Reason != "unknown_key" {
			t.Errorf("unknown key: %v", err)
		}
		wrong, _ := orgKey(t, d, org, "sha256('another secret'::bytea)", "", false)
		if _, err := auth.Authenticate(ctx(t), wrong); failure(t, err).Reason != "wrong_secret" {
			t.Errorf("wrong secret: %v", err)
		}

		revoked, _ := orgKey(t, d, org, "", "", true)
		if _, err := auth.Authenticate(ctx(t), revoked); failure(t, err).Reason != "revoked" {
			t.Errorf("revoked: %v", err)
		}
		expired, _ := orgKey(t, d, org, "", "now() + interval '1 second'", false)
		time.Sleep(1100 * time.Millisecond)
		if _, err := auth.Authenticate(ctx(t), expired); failure(t, err).Reason != "expired" {
			t.Errorf("expired: %v", err)
		}

		if _, err := gwAuth.Authenticate(ctx(t), good); failure(t, err).Reason != "kind_not_accepted" {
			t.Errorf("gateway: %v", err)
		}
		if _, err := authn.New(authn.Options{DB: d.Open(t, store.RoleGateway), Logger: newLogger(&testutil.LogBuffer{}), Kinds: []authn.Kind{authn.KindOrganization}}); err == nil {
			t.Error("the gateway pool was accepted for organization keys")
		}

		if _, err := d.Super(t).Exec(ctx(t), `UPDATE pandokos.organization SET state = 'suspended' WHERE id = $1::uuid`, org.String()); err != nil {
			t.Fatal(err)
		}
		if p, err := auth.Authenticate(ctx(t), good); err != nil || p.OrganizationState != organization.StateSuspended {
			t.Errorf("suspended organization: %+v %v", p, err)
		} else if got := authz.Decide(p, authz.OrganizationTenantWrite, authz.Target{OrganizationID: org}); got != authz.DenyOrganizationState {
			t.Errorf("a write in a suspended organization is %v", got)
		}

		for _, state := range []string{"deleting", "deleted"} {
			if _, err := d.Super(t).Exec(ctx(t), `UPDATE pandokos.organization SET state = $2 WHERE id = $1::uuid`, org.String(), state); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := auth.Authenticate(ctx(t), good); failure(t, err).Reason != "unknown_key" {
			t.Errorf("deleted organization: %v", err)
		}
	})
}

// On a cell pinned to a tenant only the key of the organization of that tenant authenticates: the key of another
// organization is refused as tenant_not_pinned, as that of another tenant is, and the refusal is counted.
func TestOrganizationKeyOnPinnedCell(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	mine, other := d.NewOrganizationNamed(t, "pin-mine", 5), d.NewOrganizationNamed(t, "pin-other", 5)
	pinned := d.SeedOrganizationTenant(t, mine, "pin-tenant")
	d.SeedOrganizationTenant(t, other, "pin-elsewhere")
	var refusals []string
	pin := tenant.PinTo(pinned)
	auth, err := authn.New(authn.Options{DB: d.OpenPinned(t, store.RoleAdmin, pin, nil), Logger: telemetry.NewLogger(&testutil.LogBuffer{}, "debug"),
		Kinds: []authn.Kind{authn.KindOrganization}, Pin: pin, OnPinRefusal: func(g string) { refusals = append(refusals, g) }})
	if err != nil {
		t.Fatal(err)
	}
	good, _ := orgKey(t, d, mine, "", "", false)
	if p, err := auth.Authenticate(ctx(t), good); err != nil || p.OrganizationID != mine {
		t.Errorf("the key of the organization of the pinned tenant: %+v, %v", p, err)
	}
	foreign, _ := orgKey(t, d, other, "", "", false)
	if _, err := auth.Authenticate(ctx(t), foreign); failure(t, err).Reason != authn.ReasonTenantNotPinned {
		t.Errorf("the key of another organization: %v", err)
	}
	if len(refusals) != 1 || refusals[0] != "authn" {
		t.Errorf("refusals: %v, want one with the guard authn", refusals)
	}
}
