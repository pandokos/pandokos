package authn_test

import (
	"testing"

	"github.com/pandokos/pandokos/test/dbtest"
)

// TestLegacyIdentityRevocation: a token that is authenticated through the mirror of a mapping of v0.4 is refused as
// soon as the mapping is deleted or the issuer disabled in v0.4, without a pass of the conversion; what v0.4 creates
// after a pass is refused until the next pass (it fails closed).
func TestLegacyIdentityRevocation(t *testing.T) {
	t.Parallel()
	dbtest.EachMode(t, func(t *testing.T, d *dbtest.Database) {
		r := newTokenRig(t, d, 0)
		f := newFixture(t, d, "revoke")
		const aud = "pandokos-revoke"
		super := func(sql string, args ...any) {
			t.Helper()
			// Straight to the database: no pass of the conversion follows.
			if _, err := d.Super(t).Exec(ctx(t), sql, args...); err != nil {
				t.Fatalf("%s: %v", sql, err)
			}
		}
		issuerID := newTrustedIssuer(t, d, f.tenant, r.idp, aud) // mirrored by a pass
		mappingID := mapSubject(t, d, f.tenant, issuerID, false, "w", f.sa)
		if _, err := r.auth.Authenticate(ctx(t), r.token(t, "ES256", "w", aud)); err != nil {
			t.Fatalf("before the change: %v", err)
		}

		// Created after the pass: not mirrored, refused until the next pass.
		super(`INSERT INTO pandokos.subject_mapping (tenant_id, trusted_issuer_id, subject, service_account_id) VALUES ($1::uuid, $2::uuid, 'late', $3::uuid)`,
			f.tenant.String(), issuerID, f.sa)
		_, err := r.auth.Authenticate(ctx(t), r.token(t, "ES256", "late", aud))
		_ = failed(t, "a mapping made after the pass", err, "subject_not_mapped")
		d.MirrorLegacyIdentity(t)
		if _, err := r.auth.Authenticate(ctx(t), r.token(t, "ES256", "late", aud)); err != nil {
			t.Errorf("after the next pass: %v", err)
		}

		// Disabled in v0.4: refused at once.
		super(`UPDATE pandokos.trusted_issuer SET enabled = false WHERE id = $1::uuid`, issuerID)
		_, err = r.auth.Authenticate(ctx(t), r.token(t, "ES256", "w", aud))
		_ = failed(t, "an issuer disabled in v0.4", err, "subject_not_mapped")
		super(`UPDATE pandokos.trusted_issuer SET enabled = true WHERE id = $1::uuid`, issuerID)
		if _, err := r.auth.Authenticate(ctx(t), r.token(t, "ES256", "w", aud)); err != nil {
			t.Errorf("enabled again: %v", err)
		}

		// Deleted in v0.4: refused at once.
		super(`DELETE FROM pandokos.subject_mapping WHERE id = $1::uuid`, mappingID)
		_, err = r.auth.Authenticate(ctx(t), r.token(t, "ES256", "w", aud))
		_ = failed(t, "a mapping deleted in v0.4", err, "subject_not_mapped")
	})
}
