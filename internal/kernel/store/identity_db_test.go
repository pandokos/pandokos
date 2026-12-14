package store_test

import (
	"context"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/store"
)

// TestIdentityHelpers is the store half of part A of sprint 13.2: AdoptPlatformKeys gives a key an account of its
// own with the key's role, once; before the upgrade is complete ConvertIdentity mirrors the issuers of tenants
// and keeps v0.4's rows; once it is, the rows of v0.4 go, except the issuer whose mapping a limit rule names,
// which stays mirrored and listed until the rule goes.
func TestIdentityHelpers(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	super := e.d.Super(t)
	org := e.d.NewOrganization(t)
	tid := e.d.SeedOrganizationTenant(t, org, "identity-helpers")

	if done, err := e.admin.IdentityComplete(ctx(t)); err != nil || done {
		t.Fatalf("IdentityComplete on a fresh database: %v %v", done, err)
	}
	e.d.SuperExecReplica(t, "a platform key without an account", `INSERT INTO pandokos.platform_key (key_id, description, role, secret_hash)
		VALUES ('pidentityhelperss', 'v0.4', 'platform-admin', sha256('x'))`)
	if n, err := e.admin.AdoptPlatformKeys(ctx(t)); err != nil || n != 1 {
		t.Fatalf("AdoptPlatformKeys: %d %v, want 1", n, err)
	}
	if n, err := e.admin.AdoptPlatformKeys(ctx(t)); err != nil || n != 0 {
		t.Fatalf("a second AdoptPlatformKeys: %d %v, want 0", n, err)
	}
	var roles string
	if err := super.QueryRow(ctx(t), `SELECT a.roles::text FROM pandokos.platform_key k JOIN pandokos.platform_key_account l ON l.key_id = k.id
		JOIN pandokos.platform_service_account a ON a.id = l.service_account_id WHERE k.key_id = 'pidentityhelperss'`).Scan(&roles); err != nil || roles != "{platform-admin}" {
		t.Fatalf("the account of the key: %q %v", roles, err)
	}

	for _, name := range []string{"plain", "ruled"} {
		e.d.SuperExecReplica(t, "tenant issuer "+name, `INSERT INTO pandokos.trusted_issuer (tenant_id, name, issuer, audience)
			VALUES ($1::uuid, $2, 'https://' || $2 || '.example', 'pandokos')`, tid.String(), name)
		e.d.SuperExecReplica(t, "service account "+name, `INSERT INTO pandokos.service_account (tenant_id, name) VALUES ($1::uuid, $2)`, tid.String(), name)
		e.d.SuperExecReplica(t, "mapping "+name, `INSERT INTO pandokos.subject_mapping (tenant_id, trusted_issuer_id, subject, service_account_id)
			SELECT $1::uuid, i.id, 'subject-' || $2, s.id FROM pandokos.trusted_issuer i, pandokos.service_account s
			 WHERE i.tenant_id = $1::uuid AND i.name = $2 AND s.tenant_id = $1::uuid AND s.name = $2`, tid.String(), name)
	}
	e.d.SuperExecReplica(t, "a limit rule on a mapping", `INSERT INTO pandokos.limit_rule (tenant_id, subject_kind, subject_mapping_id, metric, limit_value)
		SELECT m.tenant_id, 'key', m.id, 'requests_per_minute', 10 FROM pandokos.subject_mapping m WHERE m.subject = 'subject-ruled'`)

	conv, err := e.admin.ConvertIdentity(ctx(t))
	if err != nil || conv.Complete || conv.TenantIssuers != 2 {
		t.Fatalf("ConvertIdentity before completion: %+v %v, want two issuers mirrored", conv, err)
	}
	count := func(q string) int {
		t.Helper()
		var n int
		if err := super.QueryRow(ctx(t), q).Scan(&n); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
		return n
	}
	if n := count(`SELECT count(*) FROM pandokos.organization_issuer WHERE legacy_source = 'tenant'`); n != 2 {
		t.Errorf("%d mirrored issuers, want 2", n)
	}
	if n := count(`SELECT count(*) FROM pandokos.identity_mapping WHERE legacy`); n != 2 {
		t.Errorf("%d mirrored mappings, want 2", n)
	}
	if n := count(`SELECT count(*) FROM pandokos.trusted_issuer`); n != 2 {
		t.Errorf("%d issuers of v0.4 before completion, want both kept", n)
	}

	e.d.SuperExecReplica(t, "complete", `INSERT INTO pandokos.upgrade_completed (schema_version, completed_by) VALUES (22, 'test')`)
	if done, err := e.admin.IdentityComplete(ctx(t)); err != nil || !done {
		t.Fatalf("IdentityComplete after the record: %v %v", done, err)
	}
	if conv, err = e.admin.ConvertIdentity(ctx(t)); err != nil || !conv.Complete {
		t.Fatalf("ConvertIdentity after completion: %+v %v", conv, err)
	}
	if n := count(`SELECT count(*) FROM pandokos.trusted_issuer`); n != 1 {
		t.Errorf("%d issuers of v0.4 after completion, want only the one with a rule", n)
	}
	if n := count(`SELECT count(*) FROM pandokos.organization_issuer WHERE legacy_source IS NULL AND name = 'plain'`); n != 1 {
		t.Errorf("the converted issuer is not the organization's own")
	}
	if n := count(`SELECT count(*) FROM pandokos.organization_issuer WHERE legacy_source = 'tenant' AND name = 'ruled'`); n != 1 {
		t.Errorf("the issuer with a rule is not still mirrored")
	}
	if n := count(`SELECT count(*) FROM pandokos.identity_mapping WHERE legacy`); n != 1 {
		t.Errorf("%d mirrored mappings after completion, want the one of the rule", n)
	}
	var kind, reason string
	err = e.admin.Platform(ctx(t), func(c context.Context, tx store.Tx) error {
		return tx.QueryRow(c, `SELECT kind, reason FROM pandokos.identity_legacy() WHERE kind = 'tenant_issuer'`).Scan(&kind, &reason)
	})
	if err != nil || reason != "has_limit_rules" {
		t.Errorf("identity_legacy lists %q %q, %v, want the issuer with has_limit_rules", kind, reason, err)
	}

	e.d.SuperExecReplica(t, "the rule goes", `DELETE FROM pandokos.limit_rule`)
	if _, err = e.worker.ConvertIdentity(ctx(t)); err != nil {
		t.Fatalf("ConvertIdentity once the rule is gone: %v", err)
	}
	if n := count(`SELECT count(*) FROM pandokos.trusted_issuer`) + count(`SELECT count(*) FROM pandokos.identity_mapping WHERE legacy`); n != 0 {
		t.Errorf("v0.4's rows are still there after the rule went: %d", n)
	}
}
