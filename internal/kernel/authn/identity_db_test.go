package authn_test

import (
	"crypto/sha256"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
)

// accountKey inserts a platform key linked to a new platform account with the roles, as the key of v0.5 is.
func platformAccountKey(t *testing.T, d *dbtest.Database, state string, roles ...string) (key, keyID, accountID string) {
	t.Helper()
	return platformAccountKeyWith(t, d, state, "", false, roles...)
}

// platformAccountKeyWith is platformAccountKey with an expiry (SQL, "" for none) and, when wrongSecret is set, a stored
// hash that is not the key's: a key is immutable once inserted.
func platformAccountKeyWith(t *testing.T, d *dbtest.Database, state, expires string, wrongSecret bool, roles ...string) (key, keyID, accountID string) {
	t.Helper()
	k, keyID, sum, err := authn.Generate(authn.KindPlatform)
	if err != nil {
		t.Fatal(err)
	}
	if wrongSecret {
		sum = sha256.Sum256([]byte("another secret"))
	}
	accountID = d.SeedPlatformServiceAccount(t, "acct-"+strings.ToLower(keyID[len(keyID)-8:]), roles...)
	if state != "active" {
		exec(t, d, `UPDATE pandokos.platform_service_account SET state = $2 WHERE id = $1::uuid`, accountID, state)
	}
	exec(t, d, `WITH k AS (INSERT INTO pandokos.platform_key (key_id, description, secret_hash, role, expires_at) VALUES ($1, 'ci', $2, $3, `+orNull(expires)+`) RETURNING id)
		INSERT INTO pandokos.platform_key_account (key_id, service_account_id) SELECT k.id, $4::uuid FROM k`, keyID, sum[:], roles[0], accountID)
	return k.Reveal(), keyID, accountID
}

// T-1493 is authentication by key with the account behind it: a disabled account, a revoked, an expired key, a wrong
// secret, a key with no account (issued by v0.4) that keeps the role of its row, and a platform auditor account that
// holds the auditor's permissions only; the same for an organization account.
func TestAuthenticateKeyOfAccount(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	auth, _ := newAuth(t, d.Open(t, store.RoleAdmin), 0, authn.KindPlatform, authn.KindOrganization)

	good, goodID, goodAccount := platformAccountKey(t, d, "active", authz.RolePlatformAdmin)
	p, err := auth.Authenticate(ctx(t), good)
	if err != nil {
		t.Fatal(err)
	}
	if p.Kind != authz.KindPlatform || p.ID != goodAccount || p.KeyID != goodID || len(p.Roles) != 1 || p.Roles[0] != authz.RolePlatformAdmin {
		t.Errorf("principal of an account: %+v", p)
	}

	disabled, _, _ := platformAccountKey(t, d, "disabled", authz.RolePlatformAdmin)
	if _, err := auth.Authenticate(ctx(t), disabled); failure(t, err).Reason != authn.ReasonServiceAccountDisabled {
		t.Errorf("a disabled account: %v", err)
	}
	revoked, revokedID, _ := platformAccountKey(t, d, "active", authz.RolePlatformAdmin)
	exec(t, d, `UPDATE pandokos.platform_key SET revoked_at = now() WHERE key_id = $1`, revokedID)
	if _, err := auth.Authenticate(ctx(t), revoked); failure(t, err).Reason != authn.ReasonRevoked {
		t.Errorf("a revoked key: %v", err)
	}
	expired, _, _ := platformAccountKeyWith(t, d, "active", "now() - interval '1 second'", false, authz.RolePlatformAdmin)
	if _, err := auth.Authenticate(ctx(t), expired); failure(t, err).Reason != authn.ReasonExpired {
		t.Errorf("an expired key: %v", err)
	}
	wrong, _, _ := platformAccountKeyWith(t, d, "active", "", true, authz.RolePlatformAdmin)
	if _, err := auth.Authenticate(ctx(t), wrong); failure(t, err).Reason != authn.ReasonWrongSecret {
		t.Errorf("a wrong secret: %v", err)
	}

	// A key that v0.4 issued and nothing adopted keeps the role of its row.
	legacy, legacyID := platformKey(t, d, false, "")
	exec(t, d, `UPDATE pandokos.platform_key SET role = 'platform-auditor' WHERE key_id = $1`, legacyID)
	if p, err := auth.Authenticate(ctx(t), legacy); err != nil || len(p.Roles) != 1 || p.Roles[0] != authz.RolePlatformAuditor {
		t.Errorf("a key with no account: %+v %v", p, err)
	}

	// The account of an auditor holds the auditor's permissions.
	auditor, _, _ := platformAccountKey(t, d, "active", authz.RolePlatformAuditor)
	p, err = auth.Authenticate(ctx(t), auditor)
	if err != nil {
		t.Fatal(err)
	}
	if got := authz.Decide(p, "platform_service_account:read", authz.Target{}); got != authz.Allow {
		t.Errorf("an auditor account reads accounts: %v", got)
	}
	if got := authz.Decide(p, "platform_service_account:write", authz.Target{}); got == authz.Allow {
		t.Error("an auditor account writes accounts")
	}
	if got := authz.Decide(p, authz.OrganizationWrite, authz.Target{}); got == authz.Allow {
		t.Error("an auditor account holds an administrator's permission")
	}

	// An organization key: the account's state and roles are read.
	org := d.NewOrganizationNamed(t, "identity-keys", 5)
	oKey, oKeyID := orgKey(t, d, org, "", "", false)
	exec(t, d, `UPDATE pandokos.organization_service_account SET roles = '{organization-auditor}' WHERE id = (SELECT service_account_id FROM pandokos.organization_key WHERE key_id = $1)`, oKeyID)
	p, err = auth.Authenticate(ctx(t), oKey)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Roles) != 1 || p.Roles[0] != authz.RoleOrganizationAuditor {
		t.Errorf("the roles of the organization account: %v", p.Roles)
	}
	if got := authz.Decide(p, authz.OrganizationTenantWrite, authz.Target{OrganizationID: org}); got == authz.Allow {
		t.Error("an auditor account writes")
	}
	exec(t, d, `UPDATE pandokos.organization_service_account SET state = 'disabled' WHERE id = (SELECT service_account_id FROM pandokos.organization_key WHERE key_id = $1)`, oKeyID)
	if _, err := auth.Authenticate(ctx(t), oKey); failure(t, err).Reason != authn.ReasonServiceAccountDisabled {
		t.Errorf("a disabled organization account: %v", err)
	}
}

// T-1495 is the legacy platform issuer: it is served as v0.4, with the tenant claim, and once it is converted into an
// issuer of the organization the same token authenticates without the claim being read.
func TestLegacyPlatformIssuer(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	r := newTokenRig(t, d, 0)
	org := d.NewOrganizationNamed(t, "legacy-org", 5)
	tid := d.SeedOrganizationTenant(t, org, "legacy-tenant")
	sa := newServiceAccount(t, d, tid, "legacy-bot", "inference")
	const aud = "pandokos-legacy"
	issuer := newPlatformIssuer(t, d, r.idp, aud, "pandokos_org", map[tenant.ID]string{tid: "legacy-tenant"})
	mapSubject(t, d, tid, issuer, true, "workload", sa)

	claims := func(withClaim bool) string {
		c := r.idp.StandardAt(r.clk.now(), "workload", aud, 10*time.Minute)
		if withClaim {
			c["pandokos_org"] = "legacy-tenant"
		}
		return r.idp.Sign("ES256", c)
	}
	p, err := r.auth.Authenticate(ctx(t), claims(true))
	if err != nil || p.TenantID != tid || p.ID != sa {
		t.Fatalf("the legacy issuer with the claim: %+v %v", p, err)
	}
	if _, err := r.auth.Authenticate(ctx(t), claims(false)); failure(t, err).Reason != authn.ReasonTenantClaimMissing {
		t.Errorf("the legacy issuer without the claim: %v", err)
	}

	d.CompleteUpgrade(t)
	n, err := d.Open(t, store.RoleAdmin).ConvertIdentity(ctx(t))
	if err != nil || n.PlatformIssuers != 1 {
		t.Fatalf("conversion: %+v %v", n, err)
	}
	r.auth.Flush()
	p, err = r.auth.Authenticate(ctx(t), claims(false))
	if err != nil || p.TenantID != tid || p.ID != sa || p.Kind != authz.KindServiceAccount {
		t.Errorf("after the conversion, with no claim: %+v %v", p, err)
	}
	if p, err = r.auth.Authenticate(ctx(t), claims(true)); err != nil || p.ID != sa {
		t.Errorf("after the conversion, a token with a claim that is not read: %+v %v", p, err)
	}
}
