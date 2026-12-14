package admin_test

import (
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/test/apitest"
)

// A failed authentication with an organization key is written to the log of the organization that owns the key; the
// key of an organization that is deleted, and a key ID that no organization owns, behave as unknown keys and go to
// the platform log.
func TestOrganizationKeyFailureAudit(t *testing.T) {
	api := apitest.New(t)
	super := api.Super(t)
	org := api.DB.NewOrganizationNamed(t, apitest.UniqueName("org"), 5)
	count := func(query string, args ...any) (n int) {
		t.Helper()
		if err := super.QueryRow(ctx(t), query, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	key, keyID, _, _ := authn.Generate(authn.KindOrganization)
	_, _, other, _ := authn.Generate(authn.KindOrganization)
	if _, err := super.Exec(ctx(t), `WITH a AS (INSERT INTO pandokos.organization_service_account (organization_id, name, roles)
		VALUES ($1::uuid, 'key-' || $2::text, ARRAY['organization-admin']) RETURNING id)
		INSERT INTO pandokos.organization_key (organization_id, key_id, description, service_account_id, secret_hash)
		SELECT $1::uuid, $2, 'ci', a.id, $3 FROM a`, org.String(), keyID, other[:]); err != nil {
		t.Fatal(err)
	}
	const inOrg = `SELECT count(*) FROM pandokos.organization_audit_event WHERE key_id = $1 AND action = 'auth.failure'`
	const inPlatform = `SELECT count(*) FROM pandokos.platform_audit_event WHERE key_id = $1 AND action = 'auth.failure' AND resource_type = 'organization_key'`

	expect(t, api.Do(t, "GET", "/v1/me", key.Reveal(), nil, nil), 401, adminapi.ProblemCodeUnauthenticated)
	if n, p := count(inOrg, keyID), count(inPlatform, keyID); n != 1 || p != 0 {
		t.Errorf("wrong secret: %d rows in the organization log, %d in the platform log", n, p)
	}

	unknown, unknownID, _, _ := authn.Generate(authn.KindOrganization)
	expect(t, api.Do(t, "GET", "/v1/me", unknown.Reveal(), nil, nil), 401, adminapi.ProblemCodeUnauthenticated)
	if p := count(inPlatform, unknownID); p != 1 {
		t.Errorf("a key ID no organization owns: %d rows in the platform log", p)
	}

	for _, state := range []string{"deleting", "deleted"} {
		if _, err := super.Exec(ctx(t), `UPDATE pandokos.organization SET state = $2 WHERE id = $1::uuid`, org.String(), state); err != nil {
			t.Fatal(err)
		}
	}
	expect(t, api.Do(t, "GET", "/v1/me", key.Reveal(), nil, nil), 401, adminapi.ProblemCodeUnauthenticated)
	if n, p := count(inOrg, keyID), count(inPlatform, keyID); n != 1 || p != 1 {
		t.Errorf("deleted organization: %d rows in the organization log, %d in the platform log", n, p)
	}
}
