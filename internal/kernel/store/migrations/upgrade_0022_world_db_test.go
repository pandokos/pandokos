package migrations_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/dbtest"
)

// TestUpgrade0022World is T-1471: migration 0022 on a database at schema 21 seeded as v0.4 leaves it (a tenant issuer
// with mappings, four platform issuers, a platform key, an organization key of 13.1, users of each kind) adopts the
// keys into accounts, mirrors the tenant issuer and its mappings with the same identifiers, leaves issuer_directory
// as it was, and converts nothing else.
func TestUpgrade0022World(t *testing.T) {
	d := dbtest.New(t)
	d.MigrateTo(t, 21)
	w := seedLegacyWorld(t, d)
	d.SuperExecReplica(t, "a platform key", `INSERT INTO pandokos.platform_key (key_id, description, role, secret_hash)
		VALUES ('pworldupgradeaaaa', 'v0.4 operator', 'platform-auditor', sha256('x'))`)
	d.SuperExecReplica(t, "an organization key of 13.1", `INSERT INTO pandokos.organization_key (organization_id, key_id, description, roles, secret_hash)
		VALUES ($1::uuid, 'oworldupgradeaaaa', '13.1 auditor', ARRAY['organization-auditor'], sha256('x'))`, w.orgA.String())

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	super := d.Super(t)
	text := func(q string, args ...any) string {
		t.Helper()
		var s string
		if err := super.QueryRow(ctx, q, args...).Scan(&s); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
		return s
	}
	const directory = `SELECT COALESCE(string_agg(issuer || '|' || audience || '|' || scope || '|' || COALESCE(tenant_id::text, '') || '|' || issuer_id::text, ';' ORDER BY issuer_id), '') FROM pandokos.issuer_directory`
	counts := func() string {
		return text(`SELECT concat_ws(',', (SELECT count(*) FROM pandokos.trusted_issuer), (SELECT count(*) FROM pandokos.subject_mapping),
			(SELECT count(*) FROM pandokos.platform_issuer), (SELECT count(*) FROM pandokos.platform_issuer_tenant), (SELECT count(*) FROM pandokos.app_user),
			(SELECT count(*) FROM pandokos.local_account), (SELECT count(*) FROM pandokos.membership), (SELECT count(*) FROM pandokos.membership_role))`)
	}
	dirBefore, countsBefore := text(directory), counts()
	tenantIssuerBefore := text(`SELECT id::text FROM pandokos.trusted_issuer WHERE tenant_id = $1::uuid`, w.a1.String())
	mappingBefore := text(`SELECT id::text FROM pandokos.subject_mapping WHERE trusted_issuer_id = $1::uuid`, w.tenantIssuer)
	orgKeyBefore := text(`SELECT id::text FROM pandokos.organization_key WHERE key_id = 'oworldupgradeaaaa'`)

	d.MigrateTo(t, 44) // the last schema that holds the v0.4 rows of this test

	t.Run("each key has an account with the key's role", func(t *testing.T) {
		if got := text(`SELECT a.name || ':' || a.roles::text FROM pandokos.platform_key k JOIN pandokos.platform_key_account l ON l.key_id = k.id
			JOIN pandokos.platform_service_account a ON a.id = l.service_account_id WHERE k.key_id = 'pworldupgradeaaaa'`); got != "key-pworldupgradeaaaa:{platform-auditor}" {
			t.Errorf("the account of the platform key: %q", got)
		}
		if got := text(`SELECT a.id::text || ':' || a.name || ':' || a.roles::text FROM pandokos.organization_key k
			JOIN pandokos.organization_service_account a ON a.organization_id = k.organization_id AND a.id = k.service_account_id WHERE k.key_id = 'oworldupgradeaaaa'`); got != orgKeyBefore+":key-oworldupgradeaaaa:{organization-auditor}" {
			t.Errorf("the account of the organization key: %q, want the key's identifier and roles", got)
		}
		if got := text(`SELECT count(*)::text FROM pandokos.platform_service_account`); got != "1" {
			t.Errorf("%s platform accounts, want one for the one key", got)
		}
	})
	t.Run("the tenant issuer and its mappings are mirrored with the same identifiers", func(t *testing.T) {
		if got := text(`SELECT organization_id::text || ':' || legacy_source || ':' || legacy_tenant_id::text FROM pandokos.organization_issuer WHERE id = $1::uuid`, tenantIssuerBefore); got != fmt.Sprintf("%s:tenant:%s", w.orgA, w.a1) {
			t.Errorf("the mirrored issuer: %q", got)
		}
		if got := text(`SELECT subject || ':' || legacy::text || ':' || tenant_id::text FROM pandokos.identity_mapping WHERE id = $1::uuid`, mappingBefore); got != fmt.Sprintf("tenant-subject:true:%s", w.a1) {
			t.Errorf("the mirrored mapping: %q", got)
		}
		if got := text(`SELECT count(*)::text FROM pandokos.organization_issuer`) + "/" + text(`SELECT count(*)::text FROM pandokos.identity_mapping`); got != "1/1" {
			t.Errorf("%s issuers and mappings of organizations, want only the tenant issuer's", got)
		}
	})
	t.Run("issuer_directory is as it was", func(t *testing.T) {
		if got := text(directory); got != dirBefore {
			t.Errorf("the directory changed:\n%s\n%s", dirBefore, got)
		}
	})
	t.Run("nothing else is converted", func(t *testing.T) {
		if got := counts(); got != countsBefore {
			t.Errorf("the rows of v0.4 are %s, were %s", got, countsBefore)
		}
		for what, q := range map[string]string{
			"organization users":       `SELECT count(*) FROM pandokos.organization_user`,
			"platform subject mapping": `SELECT count(*) FROM pandokos.platform_subject_mapping`,
			"completed upgrades":       `SELECT count(*) FROM pandokos.upgrade_completed WHERE schema_version >= 22`,
		} {
			if got := text(`SELECT (` + q + `)::text`); got != "0" {
				t.Errorf("%s: %s, want none", what, got)
			}
		}
		if got := text(`SELECT count(*)::text FROM pandokos.platform_issuer_tenant pt JOIN pandokos.platform_issuer p ON p.id = pt.issuer_id`); got != "6" {
			t.Errorf("the lists of the platform issuers hold %s tenants, want the 6 seeded", got)
		}
	})
}
