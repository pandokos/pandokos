package store_test

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
)

// identityEnv is a migrated database with the world of v0.4 of dbtest.SeedLegacyWorld.
type identityEnv struct {
	*orgEnv
	w dbtest.LegacyWorld
}

func newIdentityEnv(t *testing.T) *identityEnv {
	t.Helper()
	e := newOrgEnv(t)
	return &identityEnv{orgEnv: e, w: e.d.SeedLegacyWorld(t)}
}

func (e *identityEnv) count(q string, args ...any) int {
	e.t.Helper()
	return e.d.Count(e.t, q, args...)
}

func (e *identityEnv) text(q string, args ...any) string {
	e.t.Helper()
	var s string
	e.d.SuperQueryRow(e.t, q, &s, args...)
	return s
}

// convert is one pass of the conversion by the worker.
func (e *identityEnv) convert() store.IdentityConversion {
	e.t.Helper()
	r, err := e.worker.ConvertIdentity(ctx(e.t))
	if err != nil {
		e.t.Fatalf("ConvertIdentity: %v", err)
	}
	return r
}

// complete records the completion of the upgrade, as `pandokos upgrade complete` does.
func (e *identityEnv) complete() { e.t.Helper(); e.d.CompleteUpgrade(e.t) }

func (e *identityEnv) legacy() []queries.ListLegacyIdentitiesRow {
	e.t.Helper()
	var rows []queries.ListLegacyIdentitiesRow
	err := e.inPlatform(e.admin, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		var err error
		rows, err = q.ListLegacyIdentities(c)
		return err
	})
	if err != nil {
		e.t.Fatalf("ListLegacyIdentities: %v", err)
	}
	return rows
}

func (e *identityEnv) convertIssuer(id string) (string, error) {
	e.t.Helper()
	var out string
	err := e.inPlatform(e.admin, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		var err error
		out, err = q.ConvertPlatformIssuer(c, id)
		return err
	})
	return out, err
}

// TestPlatformKeysAdopt is T-1479: platform_keys_adopt is idempotent, safe to call at once from several instances,
// adopts a key that a v0.4 instance inserts after the migration on the next call, and platform_key.role follows the
// roles of the account (the administrator role when the account holds it, otherwise its first role).
func TestPlatformKeysAdopt(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	insert := func(keyID, role string) {
		mustExec(t, e.d, `INSERT INTO pandokos.platform_key (key_id, description, role, secret_hash)
			VALUES ($1::text, 'v0.4', $2, sha256(convert_to($1::text, 'UTF8')))`, keyID, role)
	}
	insert("padoptaaaaaaaaaaa", "platform-admin")
	insert("padoptbbbbbbbbbbb", "platform-auditor")

	var wg sync.WaitGroup
	var mu sync.Mutex
	adopted := 0
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, err := e.admin.AdoptPlatformKeys(ctx(t))
			if err != nil {
				t.Errorf("AdoptPlatformKeys: %v", err)
			}
			mu.Lock()
			adopted += n
			mu.Unlock()
		}()
	}
	wg.Wait()
	if adopted != 2 {
		t.Errorf("four concurrent calls adopted %d keys in all, want 2", adopted)
	}
	if n, err := e.admin.AdoptPlatformKeys(ctx(t)); err != nil || n != 0 {
		t.Errorf("a second call: %d %v, want nothing", n, err)
	}
	if n := e.d.Count(t, `SELECT count(*)::int FROM pandokos.platform_service_account`); n != 2 {
		t.Errorf("%d accounts, want 2", n)
	}
	if n := e.d.Count(t, `SELECT count(*)::int FROM pandokos.platform_key_account`); n != 2 {
		t.Errorf("%d key links, want 2", n)
	}
	// A key that a v0.4 instance issues later is adopted by the next call.
	insert("padoptccccccccccc", "platform-admin")
	if n, err := e.admin.AdoptPlatformKeys(ctx(t)); err != nil || n != 1 {
		t.Errorf("the key inserted afterwards: %d %v, want 1", n, err)
	}
	// The role follows the account.
	role := func(keyID string) string {
		t.Helper()
		var r string
		e.d.SuperQueryRow(t, `SELECT role FROM pandokos.platform_key WHERE key_id = $1`, &r, keyID)
		return r
	}
	setRoles := func(keyID, roles string) {
		t.Helper()
		mustExec(t, e.d, `UPDATE pandokos.platform_service_account a SET roles = $2::text[]
			FROM pandokos.platform_key_account l JOIN pandokos.platform_key k ON k.id = l.key_id WHERE l.service_account_id = a.id AND k.key_id = $1`, keyID, roles)
	}
	for _, c := range []struct{ roles, want string }{
		{"{platform-auditor}", "platform-auditor"},
		{"{platform-auditor,platform-admin}", "platform-admin"},
		{"{platform-admin}", "platform-admin"},
		{"{platform-auditor}", "platform-auditor"},
	} {
		setRoles("padoptaaaaaaaaaaa", c.roles)
		if got := role("padoptaaaaaaaaaaa"); got != c.want {
			t.Errorf("an account with %s: the key's role is %s, want %s", c.roles, got, c.want)
		}
	}
	if got := role("padoptbbbbbbbbbbb"); got != "platform-auditor" {
		t.Errorf("a key of an auditor keeps the auditor's role: %s", got)
	}
}

// TestMirrorFollowsTheOldTables is T-1480: before the upgrade is complete a mapping and an issuer that a v0.4
// instance removes or changes are removed or changed on the next call, and a mirrored row is refused changes by the
// organization's and the tenant's policies.
func TestMirrorFollowsTheOldTables(t *testing.T) {
	t.Parallel()
	e := newIdentityEnv(t)
	w := e.w
	ti := w.TenantIssuer
	if r := e.convert(); r.TenantIssuers != 1 || r.Complete {
		t.Fatalf("the first call: %+v", r)
	}
	mirrored := func() string {
		return e.text(`SELECT description || '|' || enabled::text || '|' || jwks_uri FROM pandokos.organization_issuer WHERE id = $1::uuid`, ti.ID)
	}
	mustExec(t, e.d, `UPDATE pandokos.trusted_issuer SET description = 'changed by v0.4', enabled = false, jwks_uri = 'https://keys.example/jwks' WHERE id = $1::uuid`, ti.ID)
	e.convert()
	if got := mirrored(); got != "changed by v0.4|false|https://keys.example/jwks" {
		t.Errorf("the mirrored issuer after a change of v0.4: %q", got)
	}
	// A mapping v0.4 adds is mirrored; one it removes is removed.
	added := e.d.SeedLegacyMapping(t, ti, w.A1, w.SA[w.A1], "added-by-v04")
	e.convert()
	if n := e.count(`SELECT count(*)::int FROM pandokos.identity_mapping WHERE id = $1::uuid AND legacy`, added); n != 1 {
		t.Errorf("a mapping added by v0.4: %d mirrored rows, want 1", n)
	}
	mustExec(t, e.d, `DELETE FROM pandokos.subject_mapping WHERE id = $1::uuid`, added)
	e.convert()
	if n := e.count(`SELECT count(*)::int FROM pandokos.identity_mapping WHERE id = $1::uuid`, added); n != 0 {
		t.Errorf("a mapping removed by v0.4 is still mirrored")
	}

	t.Run("the policies of the organization and of the tenant refuse a change of a mirrored row", func(t *testing.T) {
		mapping := e.text(`SELECT id::text FROM pandokos.identity_mapping WHERE issuer_id = $1::uuid AND legacy`, ti.ID)
		conn := e.d.Connect(t, "admin")
		for name, c := range map[string]struct {
			settings []string
			sql      string
		}{
			"the organization changes the issuer": {[]string{"organization", w.OrgA.String()}, `UPDATE pandokos.organization_issuer SET description = 'mine' WHERE id = '` + ti.ID + `'`},
			"the tenant changes the mapping":      {[]string{"tenant", w.A1.String()}, `UPDATE pandokos.identity_mapping SET description = 'mine' WHERE id = '` + mapping + `'`},
			"the organization deletes the issuer": {[]string{"organization", w.OrgA.String()}, `DELETE FROM pandokos.organization_issuer WHERE id = '` + ti.ID + `'`},
			"the tenant deletes the mapping":      {[]string{"tenant", w.A1.String()}, `DELETE FROM pandokos.identity_mapping WHERE id = '` + mapping + `'`},
		} {
			tx, err := conn.Begin(ctx(t))
			if err != nil {
				t.Fatal(err)
			}
			if c.settings[0] == "organization" {
				_, _ = tx.Exec(ctx(t), `SELECT set_config('app.scope', 'organization', true), set_config('app.organization_id', $1, true)`, c.settings[1])
			} else {
				_, _ = tx.Exec(ctx(t), `SELECT set_config('app.tenant_id', $1, true)`, c.settings[1])
			}
			tag, err := tx.Exec(ctx(t), c.sql)
			_ = tx.Rollback(ctx(t))
			if err == nil && tag.RowsAffected() > 0 {
				t.Errorf("%s: %d rows changed", name, tag.RowsAffected())
			}
		}
	})

	// An issuer that v0.4 deletes is removed with its mappings.
	mustExec(t, e.d, `DELETE FROM pandokos.subject_mapping WHERE trusted_issuer_id = $1::uuid`, ti.ID)
	mustExec(t, e.d, `DELETE FROM pandokos.trusted_issuer WHERE id = $1::uuid`, ti.ID)
	e.convert()
	if n := e.count(`SELECT count(*)::int FROM pandokos.organization_issuer WHERE id = $1::uuid`, ti.ID) +
		e.count(`SELECT count(*)::int FROM pandokos.identity_mapping WHERE issuer_id = $1::uuid`, ti.ID); n != 0 {
		t.Errorf("an issuer removed by v0.4 left %d rows of the mirror", n)
	}
}

// TestMirrorRecreatedRows is T-1480 continued: a mapping or an issuer that a v0.4 instance deletes and creates again
// with the same subject, or the same name and pair, between two passes replaces its mirror; before the completion
// nothing is mapped through v0.5 on a mirrored issuer (D-8: it is read-only), so the subject that v0.4 maps next is
// mirrored; a conflict that is left anyway (written here behind the triggers) is skipped and listed by identity_legacy,
// never raised, and the issuer of v0.4 that holds it stays at the completion.
func TestMirrorRecreatedRows(t *testing.T) {
	t.Parallel()
	e := newIdentityEnv(t)
	w := e.w
	ti := w.TenantIssuer
	e.convert()
	ids := func(issuer, subject string) string {
		return e.text(`SELECT COALESCE(string_agg(id::text, ',' ORDER BY id), '') FROM pandokos.identity_mapping WHERE issuer_id = $1::uuid AND subject = $2`, issuer, subject)
	}

	first := e.d.SeedLegacyMapping(t, ti, w.A1, w.SA[w.A1], "recreated")
	e.convert()
	mustExec(t, e.d, `DELETE FROM pandokos.subject_mapping WHERE id = $1::uuid`, first)
	second := e.d.SeedLegacyMapping(t, ti, w.A1, w.SA[w.A1], "recreated")
	if r := e.convert(); r.Complete {
		t.Fatalf("the pass after a mapping was made again: %+v", r)
	}
	if got := ids(ti.ID, "recreated"); got != second {
		t.Errorf("the mirror of a mapping deleted and made again holds %q, want %s", got, second)
	}

	// Through v0.5 a mirrored issuer takes no mapping, of its tenant, of another tenant or of the organization.
	for _, tid := range []tenant.ID{w.A1, w.A2} {
		err := e.admin.WithTenant(ctx(t), tid, func(c context.Context, tx store.Tx) error {
			_, err := queries.New(tx).CreateTenantIdentityMapping(c, queries.CreateTenantIdentityMappingParams{
				IssuerID: ti.ID, Subject: "v05-first", TenantID: tid.String(), ServiceAccountID: w.SA[tid]})
			return err
		})
		if err == nil {
			t.Errorf("tenant %s mapped an identity on a mirrored issuer through v0.5", tid)
		}
	}
	account := e.d.SeedOrganizationServiceAccount(t, w.OrgA, "mirror-reader")
	if err := e.inOrg(e.admin, w.OrgA, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		_, err := q.CreateOrganizationIdentityMapping(c, queries.CreateOrganizationIdentityMappingParams{
			OrganizationID: w.OrgA.String(), IssuerID: ti.ID, Subject: "v05-first", ServiceAccountID: account})
		return err
	}); err == nil {
		t.Error("the organization mapped an identity on a mirrored issuer")
	}
	v04 := e.d.SeedLegacyMapping(t, ti, w.A1, w.SA[w.A1], "v05-first")
	e.convert()
	if got := ids(ti.ID, "v05-first"); got != v04 {
		t.Errorf("the subject that v0.4 maps after the refusal: mirror %q, want %s", got, v04)
	}

	// An issuer deleted and made again with the same name and pair, in another tenant of the organization.
	other := e.d.SeedLegacyIssuer(t, dbtest.LegacyTenantIssuer, w.A2)
	e.d.SeedLegacyMapping(t, other, w.A2, w.SA[w.A2], "on-other")
	e.convert()
	mustExec(t, e.d, `DELETE FROM pandokos.subject_mapping WHERE trusted_issuer_id = $1::uuid`, other.ID)
	mustExec(t, e.d, `DELETE FROM pandokos.trusted_issuer WHERE id = $1::uuid`, other.ID)
	var again string
	e.d.SuperQueryRow(t, `INSERT INTO pandokos.trusted_issuer (tenant_id, name, issuer, audience) VALUES ($1::uuid, $2, $3, $4) RETURNING id::text`,
		&again, w.A1.String(), other.Name, other.Issuer, other.Audience)
	m := e.d.SeedLegacyMapping(t, dbtest.LegacyIssuer{Kind: dbtest.LegacyTenantIssuer, ID: again}, w.A1, w.SA[w.A1], "on-other")
	e.convert()
	if got := e.text(`SELECT concat_ws('|', (SELECT count(*) FROM pandokos.organization_issuer WHERE id = $1::uuid),
		(SELECT name || ':' || legacy_tenant_id::text FROM pandokos.organization_issuer WHERE id = $2::uuid))`, other.ID, again); got != "0|"+other.Name+":"+w.A1.String() {
		t.Errorf("the mirror of an issuer made again: %q, want the old one gone and the new one under the same name", got)
	}
	if got := ids(again, "on-other"); got != m {
		t.Errorf("the mapping of the issuer made again: %q, want %s", got, m)
	}

	// A conflict left behind the triggers: a row of another tenant holds the subject that v0.4 maps next.
	e.d.SuperExecReplica(t, "a mapping behind the guard", `INSERT INTO pandokos.identity_mapping (organization_id, issuer_id, subject, tenant_id, service_account_id)
		VALUES ($1::uuid, $2::uuid, 'taken', $3::uuid, $4::uuid)`, w.OrgA.String(), ti.ID, w.A2.String(), w.SA[w.A2])
	e.d.SeedLegacyMapping(t, ti, w.A1, w.SA[w.A1], "taken")
	e.convert()
	listed := func(kind, subject string) string {
		for _, r := range e.legacy() {
			if r.Kind == kind && r.Subject == subject && r.IssuerID == ti.ID {
				return r.Reason
			}
		}
		return ""
	}
	if got := listed("identity", "taken"); got != "mirror_conflict" {
		t.Errorf("the mapping that cannot be mirrored is listed with %q, want mirror_conflict", got)
	}
	e.complete()
	e.convert()
	if n := e.count(`SELECT count(*)::int FROM pandokos.trusted_issuer WHERE id = $1::uuid`, ti.ID); n != 1 {
		t.Error("the completion deleted the issuer of v0.4 that holds a mapping without a mirror")
	}
	if got := listed("tenant_issuer", ""); got != "mirror_conflict" {
		t.Errorf("the issuer that stays is listed with %q, want mirror_conflict", got)
	}
	if n := e.count(`SELECT count(*)::int FROM pandokos.trusted_issuer WHERE id = $1::uuid`, again); n != 0 {
		t.Error("the completion kept an issuer of v0.4 without a conflict")
	}
}

// TestConversionAndClosedTenants is T-1482 and T-1483 continued: a platform issuer that lists a tenant being deleted
// is not converted (tenant_closing) and nothing of that tenant is deleted with it; a user is split into the open
// tenants only; once the tenant is erased its mirrored issuer goes with the next pass.
func TestConversionAndClosedTenants(t *testing.T) {
	t.Parallel()
	e := newIdentityEnv(t)
	w := e.w
	closing := e.d.SeedOrganizationTenant(t, w.OrgA, "legacy-closing")
	sa := e.d.SeedServiceAccount(t, closing, "workload")
	pi := e.d.SeedLegacyIssuer(t, dbtest.LegacyPlatformIssuer, closing)
	e.d.SeedLegacyMapping(t, pi, closing, sa, "closing-subject")
	ti := e.d.SeedLegacyIssuer(t, dbtest.LegacyTenantIssuer, closing)
	e.d.SeedLegacyMapping(t, ti, closing, sa, "closing-tenant-subject")
	var member string
	e.d.SuperQueryRow(t, `WITH u AS (INSERT INTO pandokos.app_user (sign_in) VALUES ('local') RETURNING id),
		a AS (INSERT INTO pandokos.local_account (user_id, username, password_hash, must_change)
			SELECT u.id, 'closing-member', '$argon2id$v=19$m=19456,t=2,p=1$' || repeat('A', 22) || '$' || repeat('A', 43), false FROM u RETURNING user_id)
		SELECT user_id::text FROM a`, &member)
	for _, tid := range []tenant.ID{w.A1, closing} {
		mustExec(t, e.d, `INSERT INTO pandokos.membership (tenant_id, user_id) VALUES ($1::uuid, $2::uuid)`, tid.String(), member)
		mustExec(t, e.d, `INSERT INTO pandokos.membership_role (tenant_id, user_id, role) VALUES ($1::uuid, $2::uuid, 'tenant-admin')`, tid.String(), member)
	}
	e.convert()
	e.d.BeginDeletion(t, closing)
	e.complete()
	e.convert()

	if n := e.count(`SELECT count(*)::int FROM pandokos.platform_issuer WHERE id = $1::uuid`, pi.ID); n != 1 {
		t.Error("a platform issuer that lists a tenant being deleted was converted")
	}
	if n := e.count(`SELECT count(*)::int FROM pandokos.subject_mapping WHERE tenant_id = $1::uuid`, closing.String()); n != 2 {
		t.Errorf("the tenant being deleted keeps %d mappings, want its 2", n)
	}
	if got, err := e.convertIssuer(pi.ID); err != nil || got != "tenant_closing" {
		t.Errorf("platform_issuer_convert of the issuer of a tenant being deleted: %q %v, want tenant_closing", got, err)
	}
	reasons := map[string]string{}
	for _, r := range e.legacy() {
		reasons[r.Kind+":"+r.IssuerID] = r.Reason
	}
	if got := reasons["platform_issuer:"+pi.ID]; got != "tenant_closing" {
		t.Errorf("identity_legacy gives the platform issuer the reason %q, want tenant_closing", got)
	}
	if got := reasons["tenant_issuer:"+ti.ID]; got != "tenant_closing" {
		t.Errorf("identity_legacy gives the mirrored issuer of the tenant being deleted the reason %q, want tenant_closing", got)
	}
	split := e.text(`SELECT user_id::text FROM pandokos.organization_user WHERE organization_id = $1::uuid AND split_from = $2::uuid`, w.OrgA.String(), member)
	if got := e.text(`SELECT string_agg(tenant_id::text, ',') FROM pandokos.membership WHERE user_id = $1::uuid`, split); got != w.A1.String() {
		t.Errorf("the split user is a member of %s, want the open tenant %s only", got, w.A1)
	}

	e.d.CompleteDeletion(t, closing)
	e.convert()
	if n := e.count(`SELECT count(*)::int FROM pandokos.organization_issuer WHERE id = $1::uuid OR legacy_tenant_id = $2::uuid`, ti.ID, closing.String()); n != 0 {
		t.Errorf("%d mirrored issuers of the erased tenant are left", n)
	}
}

// TestUserSplitUsernameTaken is T-1483 continued: a username that the organization already holds is not taken by the
// split: that user is not split into that organization, keeps its memberships there, stays enabled, and is listed by
// identity_legacy; the others are split and the completion is not rolled back.
func TestUserSplitUsernameTaken(t *testing.T) {
	t.Parallel()
	e := newIdentityEnv(t)
	w := e.w
	e.d.SeedOrganizationUser(t, w.OrgA, w.Split.Username)
	e.complete()
	if r := e.convert(); r.Users != 3 {
		t.Errorf("%d users created, want 3: split-one is not split into OrgA", r.Users)
	}
	if n := e.count(`SELECT count(*)::int FROM pandokos.organization_user WHERE split_from = $1::uuid`, w.Split.ID); n != 0 {
		t.Errorf("the user whose username is taken was split %d times", n)
	}
	if got := e.text(`SELECT state || ':' || (SELECT count(*) FROM pandokos.membership m WHERE m.user_id = u.id)::text FROM pandokos.app_user u WHERE id = $1::uuid`, w.Split.ID); got != "active:2" {
		t.Errorf("the user whose username is taken: %s, want active with its 2 memberships", got)
	}
	if n := e.count(`SELECT count(*)::int FROM pandokos.organization_user WHERE split_from = $1::uuid`, w.SplitTwo.ID); n != 2 {
		t.Errorf("split-two was split %d times, want 2", n)
	}
	found := false
	for _, r := range e.legacy() {
		if r.Kind == "user" && r.Subject == w.Split.Username {
			found = r.Reason == "username_taken" && r.Tenants == 2 && r.Organizations == 1
		}
	}
	if !found {
		t.Errorf("identity_legacy does not list %s with username_taken in its two tenants: %+v", w.Split.Username, e.legacy())
	}
	if r := e.convert(); r.Users != 0 {
		t.Errorf("a second pass: %+v", r)
	}
}

// TestCompletion is T-1481: at completion the rows of v0.4 are deleted, the rows are no longer legacy, the directory
// holds rows of scope organization, a second call changes nothing, and a tenant issuer inserted afterwards (a tenant
// that was moved in) is converted and deleted in one call.
func TestCompletion(t *testing.T) {
	t.Parallel()
	e := newIdentityEnv(t)
	w := e.w
	e.convert()
	ti := w.TenantIssuer
	if e.count(`SELECT count(*)::int FROM pandokos.trusted_issuer WHERE id = $1::uuid`, ti.ID) != 1 {
		t.Fatal("the issuer of v0.4 is gone before the completion")
	}
	e.complete()
	r := e.convert()
	if !r.Complete || r.TenantIssuers != 0 {
		t.Fatalf("after the completion: %+v", r)
	}
	if n := e.count(`SELECT count(*)::int FROM pandokos.trusted_issuer`) + e.count(`SELECT count(*)::int FROM pandokos.subject_mapping WHERE trusted_issuer_id IS NOT NULL`); n != 0 {
		t.Errorf("%d rows of v0.4 are left", n)
	}
	if got := e.text(`SELECT concat_ws('|', legacy_source IS NULL, legacy_tenant_id IS NULL) FROM pandokos.organization_issuer WHERE id = $1::uuid`, ti.ID); got != "t|t" {
		t.Errorf("the issuer is still legacy: %s", got)
	}
	if n := e.count(`SELECT count(*)::int FROM pandokos.identity_mapping WHERE legacy AND issuer_id = $1::uuid`, ti.ID); n != 0 {
		t.Errorf("%d mappings still legacy", n)
	}
	if got := e.text(`SELECT scope FROM pandokos.issuer_directory WHERE issuer_id = $1::uuid`, ti.ID); got != "organization" {
		t.Errorf("the directory row of the issuer has scope %q, want organization", got)
	}
	if n := e.count(`SELECT count(*)::int FROM pandokos.issuer_directory WHERE issuer = $1 AND audience = $2`, ti.Issuer, ti.Audience); n != 1 {
		t.Errorf("%d directory rows for the pair, want 1", n)
	}
	snapshot := func() string {
		return e.text(`SELECT concat_ws(',', (SELECT count(*) FROM pandokos.organization_issuer), (SELECT count(*) FROM pandokos.identity_mapping),
			(SELECT count(*) FROM pandokos.issuer_directory), (SELECT count(*) FROM pandokos.platform_issuer), (SELECT count(*) FROM pandokos.organization_user),
			(SELECT count(*) FROM pandokos.membership), (SELECT count(*) FROM pandokos.platform_audit_event), (SELECT count(*) FROM pandokos.organization_audit_event))`)
	}
	before := snapshot()
	if r := e.convert(); r.TenantIssuers != 0 || r.PlatformIssuers != 0 || r.Users != 0 {
		t.Errorf("a second call converted %+v", r)
	}
	if after := snapshot(); after != before {
		t.Errorf("a second call changed the rows: %s, was %s", after, before)
	}

	// A tenant that is moved in after the completion brings its issuer in the v0.4 form.
	moved := e.d.SeedLegacyIssuer(t, dbtest.LegacyTenantIssuer, w.A2)
	m := e.d.SeedLegacyMapping(t, moved, w.A2, w.SA[w.A2], "moved-subject")
	if r := e.convert(); r.TenantIssuers != 1 {
		t.Errorf("the moved tenant's issuer: %+v, want one issuer converted", r)
	}
	if got := e.text(`SELECT concat_ws('|', (SELECT count(*) FROM pandokos.trusted_issuer WHERE id = $1::uuid), (SELECT legacy_source IS NULL FROM pandokos.organization_issuer WHERE id = $1::uuid),
		(SELECT NOT legacy FROM pandokos.identity_mapping WHERE id = $2::uuid))`, moved.ID, m); got != "0|t|t" {
		t.Errorf("the moved tenant's issuer after one call: %s, want deleted from v0.4, the organization's own, mapping not legacy", got)
	}
}

// TestPlatformIssuersAtCompletion is T-1482: a platform issuer of one tenant is converted with its mappings; one that
// lists tenants of two organizations stays (several_organizations); one with an identity in two tenants of one
// organization stays; one with platform mappings stays; a tenant with no organization stays; and
// platform_issuer_convert before completion answers upgrade_pending.
func TestPlatformIssuersAtCompletion(t *testing.T) {
	t.Parallel()
	e := newIdentityEnv(t)
	w := e.w
	pa := e.d.SeedPlatformServiceAccount(t, "operator")
	mustExec(t, e.d, `INSERT INTO pandokos.platform_subject_mapping (issuer_id, subject, service_account_id) VALUES ($1::uuid, 'operator', $2::uuid)`, w.WithPlatformID.ID, pa)
	orphan := e.d.SeedTenantBare(t, "no-organization")
	e.d.SeedLegacyMapping(t, e.d.SeedLegacyIssuer(t, dbtest.LegacyPlatformIssuer), w.A1, w.SA[w.A1], "placeholder")
	withOrphan := e.d.SeedLegacyIssuer(t, dbtest.LegacyPlatformIssuer, w.A1, orphan)

	// Before the completion the function refuses, naming the state.
	if _, err := e.convertIssuer(w.OneTenant.ID); err == nil {
		t.Error("platform_issuer_convert before the completion succeeded")
	} else if name := store.ErrorConstraint(err); name != "upgrade_pending" {
		t.Errorf("platform_issuer_convert before the completion: %v, want upgrade_pending", err)
	}
	e.convert()
	if n := e.count(`SELECT count(*)::int FROM pandokos.platform_issuer WHERE id = $1::uuid`, w.OneTenant.ID); n != 1 {
		t.Error("a platform issuer was converted before the completion")
	}
	e.complete()
	e.convert()

	if n := e.count(`SELECT count(*)::int FROM pandokos.platform_issuer WHERE id = $1::uuid`, w.OneTenant.ID); n != 0 {
		t.Error("the platform issuer of one tenant was not converted")
	}
	if got := e.text(`SELECT o.organization_id::text || '|' || m.tenant_id::text || '|' || m.subject || '|' || m.legacy::text
		FROM pandokos.organization_issuer o JOIN pandokos.identity_mapping m ON m.issuer_id = o.id WHERE o.id = $1::uuid`, w.OneTenant.ID); got != fmt.Sprintf("%s|%s|one-subject|false", w.OrgA, w.A1) {
		t.Errorf("the converted issuer and its mapping: %q", got)
	}
	if n := e.count(`SELECT count(*)::int FROM pandokos.issuer_directory WHERE issuer_id = $1::uuid AND scope = 'organization'`, w.OneTenant.ID); n != 1 {
		t.Errorf("%d directory rows of scope organization for the converted issuer", n)
	}
	for what, c := range map[string]struct{ issuer, reason string }{
		"several organizations":            {w.TwoOrgs.ID, "several_organizations"},
		"an identity in several tenants":   {w.SameIdentity.ID, "identity_in_several_tenants"},
		"platform mappings":                {w.WithPlatformID.ID, "has_platform_mappings"},
		"a tenant without an organization": {withOrphan.ID, "tenant_without_organization"},
	} {
		if n := e.count(`SELECT count(*)::int FROM pandokos.platform_issuer WHERE id = $1::uuid`, c.issuer); n != 1 {
			t.Errorf("%s: the issuer was converted", what)
		}
		got, err := e.convertIssuer(c.issuer)
		if err != nil || got != c.reason {
			t.Errorf("%s: platform_issuer_convert answers %q (%v), want %q", what, got, err, c.reason)
		}
	}
	if got, err := e.convertIssuer(w.OneTenant.ID); err != nil || got != "not_legacy" {
		t.Errorf("an issuer that was converted: %q %v, want not_legacy", got, err)
	}
	// An issuer that becomes convertible later converts by command: the second tenant leaves the list of the
	// one with the identity in two tenants.
	mustExec(t, e.d, `DELETE FROM pandokos.platform_issuer_tenant WHERE issuer_id = $1::uuid AND tenant_id = $2::uuid`, w.SameIdentity.ID, w.A2.String())
	mustExec(t, e.d, `DELETE FROM pandokos.subject_mapping WHERE platform_issuer_id = $1::uuid AND tenant_id = $2::uuid`, w.SameIdentity.ID, w.A2.String())
	if got, err := e.convertIssuer(w.SameIdentity.ID); err != nil || got != "converted" {
		t.Errorf("the issuer that became convertible: %q %v, want converted", got, err)
	}
}

// TestUserSplit is T-1483: at completion a platform-managed local user with memberships becomes one user per
// organization with the same username and hash, memberships and roles copied; the original loses its memberships and
// is disabled unless it holds a platform role; federated and tenant-managed users are untouched; a second call
// changes nothing.
func TestUserSplit(t *testing.T) {
	t.Parallel()
	e := newIdentityEnv(t)
	w := e.w
	if r := e.convert(); r.Users != 0 {
		t.Fatalf("users were split before the completion: %+v", r)
	}
	e.complete()
	r := e.convert()
	if r.Users != 4 {
		t.Fatalf("%d users created, want 4 (one in OrgA for split-one, one in each organization for split-two, one in OrgA for the operator)", r.Users)
	}
	splitOf := func(orig dbtest.Person, org organization.ID) (id string) {
		t.Helper()
		return e.text(`SELECT user_id::text FROM pandokos.organization_user WHERE organization_id = $1::uuid AND split_from = $2::uuid`, org.String(), orig.ID)
	}
	same := func(orig dbtest.Person, org organization.ID) string {
		t.Helper()
		id := splitOf(orig, org)
		if got := e.text(`SELECT (a.username = o.username AND a.password_hash = o.password_hash)::text FROM pandokos.local_account a
			JOIN pandokos.organization_local_account o ON o.user_id = $2::uuid WHERE a.user_id = $1::uuid`, orig.ID, id); got != "true" {
			t.Errorf("%s in %s: another username or hash than the original", orig.Username, org)
		}
		return id
	}
	memberships := func(user string) []string {
		t.Helper()
		var out []string
		rows, err := e.d.Super(t).Query(ctx(t), `SELECT m.tenant_id::text || ':' || r.role FROM pandokos.membership m
			JOIN pandokos.membership_role r ON r.tenant_id = m.tenant_id AND r.user_id = m.user_id WHERE m.user_id = $1::uuid ORDER BY 1`, user)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		return out
	}
	one := same(w.Split, w.OrgA)
	want := []string{w.A1.String() + ":tenant-admin", w.A2.String() + ":inference"}
	slices.Sort(want)
	if got := memberships(one); !slices.Equal(got, want) {
		t.Errorf("the memberships of the split user: %v, want %v", got, want)
	}
	if got := memberships(w.Split.ID); len(got) != 0 {
		t.Errorf("the original keeps %v", got)
	}
	if got := e.text(`SELECT state FROM pandokos.app_user WHERE id = $1::uuid`, w.Split.ID); got != "disabled" {
		t.Errorf("the original is %s, want disabled", got)
	}
	inA, inB := same(w.SplitTwo, w.OrgA), same(w.SplitTwo, w.OrgB)
	if inA == inB || len(memberships(inA)) != 1 || len(memberships(inB)) != 1 {
		t.Errorf("a person of two organizations: %s %v, %s %v, want one membership in each", inA, memberships(inA), inB, memberships(inB))
	}
	// The operator holds a platform role: the user is split, the original stays enabled without memberships.
	same(w.Operator, w.OrgA)
	if got := e.text(`SELECT state FROM pandokos.app_user WHERE id = $1::uuid`, w.Operator.ID); got != "active" || len(memberships(w.Operator.ID)) != 0 {
		t.Errorf("the operator is %s with %v, want active and no membership", got, memberships(w.Operator.ID))
	}
	for name, p := range map[string]dbtest.Person{"federated": w.Federated, "tenant-managed": w.TenantManaged} {
		if got := memberships(p.ID); len(got) != 1 {
			t.Errorf("the %s user has %v, want its membership untouched", name, got)
		}
		if n := e.count(`SELECT count(*)::int FROM pandokos.organization_user WHERE split_from = $1::uuid`, p.ID); n != 0 {
			t.Errorf("the %s user was split", name)
		}
		if got := e.text(`SELECT state FROM pandokos.app_user WHERE id = $1::uuid`, p.ID); got != "active" {
			t.Errorf("the %s user is %s", name, got)
		}
	}
	before := e.count(`SELECT count(*)::int FROM pandokos.app_user`)
	if r := e.convert(); r.Users != 0 || e.count(`SELECT count(*)::int FROM pandokos.app_user`) != before {
		t.Errorf("a second call: %+v, %d users, was %d", r, e.count(`SELECT count(*)::int FROM pandokos.app_user`), before)
	}
}

// TestIdentityLegacyList is T-1484: identity_legacy lists, for the world of T-1482 and T-1483, the platform issuers
// that stay with their reason and counts, the identity mapped in several tenants, and the federated members.
func TestIdentityLegacyList(t *testing.T) {
	t.Parallel()
	e := newIdentityEnv(t)
	w := e.w
	pa := e.d.SeedPlatformServiceAccount(t, "operator")
	mustExec(t, e.d, `INSERT INTO pandokos.platform_subject_mapping (issuer_id, subject, service_account_id) VALUES ($1::uuid, 'operator', $2::uuid)`, w.WithPlatformID.ID, pa)
	type row struct {
		kind, subject, reason  string
		tenants, organizations int64
	}
	rowsOf := func() map[string]row {
		out := map[string]row{}
		for _, r := range e.legacy() {
			key := r.Kind + ":" + r.IssuerName + ":" + r.Subject
			out[key] = row{r.Kind, r.Subject, r.Reason, r.Tenants, r.Organizations}
		}
		return out
	}
	// Before the completion every platform issuer that lists tenants is listed, the one that can convert as pending.
	before := rowsOf()
	if got := before["platform_issuer:"+w.OneTenant.Name+":"]; got.reason != "pending" || got.tenants != 1 || got.organizations != 1 {
		t.Errorf("the issuer of one tenant before the completion: %+v", got)
	}
	e.complete()
	e.convert()
	got := rowsOf()
	want := map[string]row{
		"platform_issuer:" + w.TwoOrgs.Name + ":":        {"platform_issuer", "", "several_organizations", 2, 2},
		"platform_issuer:" + w.SameIdentity.Name + ":":   {"platform_issuer", "", "identity_in_several_tenants", 2, 1},
		"identity:" + w.SameIdentity.Name + ":shared":    {"identity", "shared", "several_tenants", 2, 0},
		"platform_issuer:" + w.WithPlatformID.Name + ":": {"platform_issuer", "", "has_platform_mappings", 1, 1},
		"federated_users::":                              {"federated_users", "", "platform_provider", 1, 0},
	}
	for k, v := range want {
		if g, ok := got[k]; !ok || g != v {
			t.Errorf("%s: %+v (listed %v), want %+v", k, g, ok, v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("%d rows listed, want %d: %+v", len(got), len(want), got)
	}
	if _, ok := got["platform_issuer:"+w.OneTenant.Name+":"]; ok {
		t.Error("the converted issuer is still listed")
	}
}

// TestMembershipGuard is T-1485: a user of an organization is a member of tenants of its organization only: a tenant
// of another organization is refused, its own accepted.
func TestMembershipGuard(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	orgA, orgB := dbtest.NewOrganization(t, d), dbtest.NewOrganization(t, d)
	own, other := d.SeedOrganizationTenant(t, orgA, "guard-own"), d.SeedOrganizationTenant(t, orgB, "guard-other")
	u := d.SeedOrganizationUser(t, orgA, "guarded")
	super := d.Super(t)
	if _, err := super.Exec(ctx(t), `INSERT INTO pandokos.membership (tenant_id, user_id) VALUES ($1::uuid, $2::uuid)`, other.String(), u.ID); err == nil {
		t.Error("a user of organization A became a member of a tenant of B")
	} else if kind, _, _ := store.ConstraintViolation(err); kind == "" && store.SQLState(err) != "23514" {
		t.Errorf("the refusal: %v, want a check violation", err)
	}
	if _, err := super.Exec(ctx(t), `INSERT INTO pandokos.membership (tenant_id, user_id) VALUES ($1::uuid, $2::uuid)`, own.String(), u.ID); err != nil {
		t.Errorf("a membership in its own organization: %v", err)
	}
	// A platform-managed user is not restricted, as before.
	p := d.PlatformUser(t, "unrestricted", nil)
	if _, err := super.Exec(ctx(t), `INSERT INTO pandokos.membership (tenant_id, user_id) VALUES ($1::uuid, $2::uuid)`, other.String(), p.ID); err != nil {
		t.Errorf("a platform user in a tenant: %v", err)
	}
}

// TestIdentityErasure is T-1486: the erasure of a tenant removes its identity_mapping rows and leaves no residue,
// and organization_erase removes the mappings, issuers, keys, accounts and local accounts of the organization and
// leaves its users disabled and emptied.
func TestIdentityErasure(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	org := dbtest.NewOrganization(t, d)
	gone, kept := d.SeedOrganizationTenant(t, org, "erase-gone"), d.SeedOrganizationTenant(t, org, "erase-kept")
	iss := d.SeedOrganizationIssuer(t, org)
	d.SeedTenantIdentityMapping(t, org, iss.ID, gone, d.SeedServiceAccount(t, gone, "a"), "gone-subject")
	d.SeedTenantIdentityMapping(t, org, iss.ID, kept, d.SeedServiceAccount(t, kept, "b"), "kept-subject")
	account := d.SeedOrganizationServiceAccount(t, org, "operator")
	d.SeedOrganizationIdentityMapping(t, org, iss.ID, account, "operator-subject")
	d.CompleteDeletion(t, gone)
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.identity_mapping WHERE tenant_id = $1::uuid`, gone.String()); n != 0 {
		t.Errorf("%d mappings of the erased tenant are left", n)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.identity_mapping WHERE organization_id = $1::uuid`, org.String()); n != 2 {
		t.Errorf("%d mappings of the organization, want the kept tenant's and the organization's own", n)
	}

	d.CompleteDeletion(t, kept)
	u := d.SeedOrganizationUser(t, org, "leaving")
	d.SeedOrganizationKey(t, org)
	if _, err := d.Super(t).Exec(ctx(t), `UPDATE pandokos.app_user SET display_name = 'Leaving Person', email = 'leaving@example.test' WHERE id = $1::uuid`, u.ID); err != nil {
		t.Fatal(err)
	}
	d.EraseOrganization(t, org)
	for what, q := range map[string]string{
		"mappings":       `SELECT count(*)::int FROM pandokos.identity_mapping WHERE organization_id = $1::uuid`,
		"issuers":        `SELECT count(*)::int FROM pandokos.organization_issuer WHERE organization_id = $1::uuid`,
		"keys":           `SELECT count(*)::int FROM pandokos.organization_key WHERE organization_id = $1::uuid`,
		"accounts":       `SELECT count(*)::int FROM pandokos.organization_service_account WHERE organization_id = $1::uuid`,
		"local accounts": `SELECT count(*)::int FROM pandokos.organization_local_account WHERE organization_id = $1::uuid`,
		"directory rows": `SELECT count(*)::int FROM pandokos.issuer_directory WHERE issuer_id IN (SELECT $1::uuid)`,
	} {
		if n := d.Count(t, q, org.String()); n != 0 {
			t.Errorf("%s of the erased organization: %d left", what, n)
		}
	}
	var state, name, email string
	d.SuperQueryRow(t, `SELECT state FROM pandokos.app_user WHERE id = $1::uuid`, &state, u.ID)
	d.SuperQueryRow(t, `SELECT display_name FROM pandokos.app_user WHERE id = $1::uuid`, &name, u.ID)
	d.SuperQueryRow(t, `SELECT email FROM pandokos.app_user WHERE id = $1::uuid`, &email, u.ID)
	if state != "disabled" || name != "" || email != "" {
		t.Errorf("the user of the erased organization: %q %q %q, want disabled and emptied", state, name, email)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.issuer_directory WHERE issuer = $1`, iss.Issuer); n != 0 {
		t.Errorf("%d directory rows of the issuer of the erased organization", n)
	}
}

// TestSupportOpenAndTokenFailure is T-1487: organization_support_open opens an action in a tenant of the
// organization only, the row names the organization and is read and closed in the tenant's session; and
// record_organization_token_failure writes one row in the log of the issuer's organization and none for an unknown
// issuer.
func TestSupportOpenAndTokenFailure(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	orgA, orgB := e.d.NewOrganization(t), e.d.NewOrganization(t)
	tenantA, tenantB := e.d.SeedOrganizationTenant(t, orgA, "support-a"), e.d.SeedOrganizationTenant(t, orgB, "support-b")
	open := func(tid tenant.ID) (string, error) {
		var id string
		err := e.inOrg(e.admin, orgA, func(c context.Context, _ store.Tx, q *queries.Queries) error {
			var err error
			id, err = q.OpenOrganizationSupportAction(c, queries.OpenOrganizationSupportActionParams{
				TenantID: tid.String(), ActorType: "service_account", ActorID: "0192f0f0-0000-7000-8000-000000000001", ActorName: "operator",
				Reason: "a customer asked", Permissions: []string{"member:read"}, RequestID: "0123456789abcdef0123456789abcdef", ExpiresAt: time.Now().Add(time.Hour),
			})
			return err
		})
		return id, err
	}
	id, err := open(tenantA)
	if err != nil {
		t.Fatalf("open in the organization's own tenant: %v", err)
	}
	if _, err := open(tenantB); err == nil {
		t.Error("an organization opened an action in a tenant of another organization")
	}
	if got := e.d.Count(t, `SELECT count(*)::int FROM pandokos.support_action WHERE organization_id = $1::uuid AND tenant_id = $2::uuid AND id = $3::uuid`, orgA.String(), tenantA.String(), id); got != 1 {
		t.Errorf("the row names the organization: %d rows", got)
	}
	if got := e.d.Count(t, `SELECT count(*)::int FROM pandokos.support_action WHERE tenant_id = $1::uuid`, tenantB.String()); got != 0 {
		t.Errorf("%d rows for the other organization's tenant", got)
	}
	err = e.admin.WithTenant(ctx(t), tenantA, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		a, err := q.GetSupportAction(c, queries.GetSupportActionParams{ID: id, TenantID: tenantA.String()})
		if err != nil {
			return fmt.Errorf("read in the tenant's session: %w", err)
		}
		if a.OrganizationID == nil || *a.OrganizationID != orgA.String() {
			t.Errorf("the tenant reads organization %v", a.OrganizationID)
		}
		n, err := q.CloseSupportAction(c, queries.CloseSupportActionParams{ClosedBy: "tenant", ClosedByID: "0192f0f0-0000-7000-8000-000000000002", ID: id})
		if err != nil || n != 1 {
			return fmt.Errorf("close in the tenant's session: %d %w", n, err)
		}
		return nil
	})
	if err != nil {
		t.Error(err)
	}

	iss := e.d.SeedOrganizationIssuer(t, orgA)
	record := func(issuer, reason string) bool {
		var ok bool
		err := e.admin.Unscoped(ctx(t), func(c context.Context, tx store.Tx) error {
			var err error
			ok, err = queries.New(tx).RecordOrganizationTokenFailure(c, queries.RecordOrganizationTokenFailureParams{
				IssuerID: issuer, Reason: reason, Subject: "someone", Listener: "inference", RequestID: "fedcba9876543210fedcba9876543210"})
			return err
		})
		if err != nil {
			t.Fatalf("RecordOrganizationTokenFailure: %v", err)
		}
		return ok
	}
	if !record(iss.ID, "subject_not_mapped") {
		t.Error("a failure of an organization's issuer was not recorded")
	}
	if record("0192f0f0-0000-7000-8000-0000000000aa", "subject_not_mapped") {
		t.Error("a failure of an unknown issuer was recorded")
	}
	if got := e.d.Count(t, `SELECT count(*)::int FROM pandokos.organization_audit_event WHERE organization_id = $1::uuid AND action = 'auth.failure' AND resource_id = $2`, orgA.String(), iss.ID); got != 1 {
		t.Errorf("%d rows in the organization's log, want 1", got)
	}
	if got := e.d.Count(t, `SELECT count(*)::int FROM pandokos.organization_audit_event WHERE organization_id = $1::uuid AND action = 'auth.failure'`, orgB.String()); got != 0 {
		t.Errorf("%d rows in another organization's log", got)
	}
}

// TestFederatedUsersKeepMemberships is the database half of T-1520: a federated platform user keeps its membership
// and its account at completion and is counted by identity_legacy as federated_users; the rest of T-1520, that the group
// rules add no platform-managed local user and the warning at start, is the API test T-1518 and the job test T-1523.
func TestFederatedUsersKeepMemberships(t *testing.T) {
	t.Parallel()
	e := newIdentityEnv(t)
	w := e.w
	before := e.text(`SELECT count(*)::text FROM pandokos.membership WHERE user_id = $1::uuid`, w.Federated.ID)
	e.complete()
	e.convert()
	if after := e.text(`SELECT count(*)::text FROM pandokos.membership WHERE user_id = $1::uuid`, w.Federated.ID); after != before || after == "0" {
		t.Errorf("the federated user's memberships: %s before, %s after", before, after)
	}
	if got := e.text(`SELECT state FROM pandokos.app_user WHERE id = $1::uuid`, w.Federated.ID); got != "active" {
		t.Errorf("the federated user is %s", got)
	}
	var found bool
	for _, r := range e.legacy() {
		if r.Kind == "federated_users" {
			found = r.Tenants >= 1 || r.Subject != "" || r.Reason == "platform_provider"
		}
	}
	if !found {
		t.Errorf("identity_legacy does not count the federated users: %+v", e.legacy())
	}
}

// TestMirrorFailureOfOneTenant: the conversion of each tenant runs in its own subtransaction, so a tenant whose
// mirroring raises does not stop the update of another tenant's mirror; the tenant is counted, its new issuer is
// listed as mirror_conflict, and the next pass converts it once what raised is gone.
func TestMirrorFailureOfOneTenant(t *testing.T) {
	t.Parallel()
	e := newIdentityEnv(t)
	w := e.w
	other := e.d.SeedLegacyIssuer(t, dbtest.LegacyTenantIssuer, w.B1)
	if r := e.convert(); r.TenantIssuers != 2 || r.FailedTenants != 0 {
		t.Fatalf("the first pass: %+v", r)
	}
	mustExec(t, e.d, `CREATE FUNCTION public.fail_mirror() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN IF NEW.legacy_tenant_id = '`+w.A1.String()+`'::uuid THEN RAISE EXCEPTION 'mirror refused'; END IF; RETURN NEW; END $$;
		CREATE TRIGGER fail_mirror BEFORE INSERT ON pandokos.organization_issuer FOR EACH ROW EXECUTE FUNCTION public.fail_mirror()`)
	added := e.d.SeedLegacyIssuer(t, dbtest.LegacyTenantIssuer, w.A1)
	mustExec(t, e.d, `UPDATE pandokos.trusted_issuer SET description = 'changed by v0.4' WHERE id = $1::uuid`, other.ID)
	r := e.convert()
	if r.FailedTenants != 1 || r.TenantIssuers != 0 {
		t.Errorf("the pass with a tenant that raises: %+v, want one failed tenant and no issuer counted", r)
	}
	if got := e.text(`SELECT description FROM pandokos.organization_issuer WHERE id = $1::uuid`, other.ID); got != "changed by v0.4" {
		t.Errorf("the other tenant's mirror was not updated: %q", got)
	}
	if n := e.count(`SELECT count(*)::int FROM pandokos.organization_issuer WHERE id = $1::uuid`, added.ID); n != 0 {
		t.Errorf("the issuer of the failed tenant is mirrored")
	}
	found := false
	for _, l := range e.legacy() {
		if l.Kind == "tenant_issuer" && l.IssuerID == added.ID {
			found = l.Reason == "mirror_conflict"
		}
	}
	if !found {
		t.Errorf("the issuer of the failed tenant is not listed as mirror_conflict: %+v", e.legacy())
	}
	mustExec(t, e.d, `DROP TRIGGER fail_mirror ON pandokos.organization_issuer`)
	if r := e.convert(); r.FailedTenants != 0 || r.TenantIssuers != 1 {
		t.Errorf("the pass after the cause is gone: %+v, want the issuer mirrored", r)
	}
}

// TestSplitDisablesOnce: the original of a split user is disabled, with an audit row, in the pass that removes its
// last membership only; a platform user that loses its role later is not disabled by a later pass. The status counts
// the users the split has still to move.
func TestSplitDisablesOnce(t *testing.T) {
	t.Parallel()
	e := newIdentityEnv(t)
	w := e.w
	pending := func() int {
		t.Helper()
		_, n, err := e.admin.IdentityPending(ctx(t))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := pending(); n != 3 {
		t.Errorf("%d users to split before the completion, want 3 (split-one, split-two, the operator)", n)
	}
	e.complete()
	e.convert()
	if n := pending(); n != 0 {
		t.Errorf("%d users to split after the split, want 0", n)
	}
	audits := func() int {
		return e.count(`SELECT count(*)::int FROM pandokos.platform_audit_event WHERE action = 'identity.split_disable'`)
	}
	if n := audits(); n != 2 {
		t.Errorf("%d audit rows for disabled originals, want 2 (split-one and split-two)", n)
	}
	if n := e.count(`SELECT count(*)::int FROM pandokos.platform_audit_event WHERE action = 'identity.split_disable' AND resource_id = $1::text`, w.Split.ID); n != 1 {
		t.Errorf("%d audit rows for split-one, want 1", n)
	}
	mustExec(t, e.d, `DELETE FROM pandokos.platform_role_assignment WHERE user_id = $1::uuid`, w.Operator.ID)
	e.convert()
	if got := e.text(`SELECT state FROM pandokos.app_user WHERE id = $1::uuid`, w.Operator.ID); got != "active" {
		t.Errorf("the operator that lost its platform role later is %s, want active", got)
	}
	if n := audits(); n != 2 {
		t.Errorf("%d audit rows after a later pass, want 2", n)
	}
}
