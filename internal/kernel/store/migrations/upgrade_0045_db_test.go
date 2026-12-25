package migrations_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
)

const (
	removalMessage = "this installation is not ready for v1.0.0: %d item(s) of v0.4 are left"
	removalHint    = `Nothing was changed. Start v0.7 again, resolve each item (docs/operations/upgrade.md, "Before v1.0.0"), run "pandokos upgrade complete", then migrate.`
)

// convertedAt44 is a database at the schema of the previous release that holds a converted world.
func convertedAt44(t *testing.T) (*dbtest.Database, dbtest.ConvertedWorld) {
	t.Helper()
	d := dbtest.New(t)
	d.MigrateTo(t, 44)
	return d, d.SeedConvertedWorld(t)
}

// applyTo applies the migrations up to the version, as `pandokos migrate` does.
func applyTo(t *testing.T, d *dbtest.Database, version int) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	_, err := migrate.Apply(ctx, d.Connect(t, "owner"), embeddedMigrations(t)[:version], "v-test")
	return err
}

func textOf(t *testing.T, d *dbtest.Database, sql string, args ...any) string {
	t.Helper()
	var s string
	d.SuperQueryRow(t, sql, &s, args...)
	return s
}

func linesOf(t *testing.T, d *dbtest.Database, sql string) []string {
	t.Helper()
	rows, err := d.Super(t).Query(context.Background(), sql)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return lines
}

// catalogObjects names every table, column, policy, function, trigger and constraint of the schema. A NOT NULL belongs
// to its column and is left out: PostgreSQL 18 keeps it as a constraint too, older versions do not.
const catalogObjects = `
	SELECT 'table ' || c.relname FROM pg_catalog.pg_class c WHERE c.relnamespace = 'pandokos'::regnamespace AND c.relkind IN ('r', 'p')
	UNION ALL SELECT 'column ' || c.relname || '.' || a.attname FROM pg_catalog.pg_class c JOIN pg_catalog.pg_attribute a ON a.attrelid = c.oid
		WHERE c.relnamespace = 'pandokos'::regnamespace AND c.relkind IN ('r', 'p') AND a.attnum > 0 AND NOT a.attisdropped
	UNION ALL SELECT 'policy ' || tablename || '.' || policyname FROM pg_catalog.pg_policies WHERE schemaname = 'pandokos'
	UNION ALL SELECT 'function ' || p.proname || '(' || pg_catalog.pg_get_function_identity_arguments(p.oid) || ')' FROM pg_catalog.pg_proc p
		WHERE p.pronamespace = 'pandokos'::regnamespace
	UNION ALL SELECT 'trigger ' || c.relname || '.' || g.tgname FROM pg_catalog.pg_trigger g JOIN pg_catalog.pg_class c ON c.oid = g.tgrelid
		WHERE c.relnamespace = 'pandokos'::regnamespace AND NOT g.tgisinternal
	UNION ALL SELECT 'constraint ' || c.relname || '.' || k.conname FROM pg_catalog.pg_constraint k JOIN pg_catalog.pg_class c ON c.oid = k.conrelid
		WHERE c.relnamespace = 'pandokos'::regnamespace AND k.contype <> 'n'`

// without returns the elements of a that are not in b, sorted.
func without(a, b []string) []string {
	in := map[string]bool{}
	for _, x := range b {
		in[x] = true
	}
	var out []string
	for _, x := range a {
		if !in[x] {
			out = append(out, x)
		}
	}
	sort.Strings(out)
	return out
}

// collapsed leaves, of what belongs to a table that is in the list, the line of the table only.
func collapsed(objects []string) []string {
	return slices.DeleteFunc(slices.Clone(objects), func(o string) bool {
		kind, name, _ := strings.Cut(o, " ")
		table, _, ofTable := strings.Cut(name, ".")
		return kind != "function" && ofTable && slices.Contains(objects, "table "+table)
	})
}

// stateDigest is one line per table with a digest of its rows, and one per object of the catalog with its
// definition: two equal lists mean that nothing changed.
func stateDigest(t *testing.T, d *dbtest.Database) []string {
	t.Helper()
	out := linesOf(t, d, catalogObjects)
	out = append(out, linesOf(t, d, `SELECT 'body ' || p.oid::regprocedure::text || ' ' || pg_catalog.md5(pg_catalog.pg_get_functiondef(p.oid))
		FROM pg_catalog.pg_proc p WHERE p.pronamespace = 'pandokos'::regnamespace AND p.prokind = 'f'`)...)
	out = append(out, linesOf(t, d, `SELECT 'rule ' || tablename || '.' || policyname || ' ' || cmd || ' ' || COALESCE(qual, '') || ' ' || COALESCE(with_check, '')
		FROM pg_catalog.pg_policies WHERE schemaname = 'pandokos'`)...)
	for _, name := range linesOf(t, d, `SELECT c.relname::text FROM pg_catalog.pg_class c WHERE c.relnamespace = 'pandokos'::regnamespace AND c.relkind IN ('r', 'p') AND NOT c.relispartition`) {
		out = append(out, "rows "+name+" "+textOf(t, d, `SELECT pg_catalog.count(*)::text || ' ' || pg_catalog.md5(COALESCE(pg_catalog.string_agg(x::text, ',' ORDER BY x::text), ''))
			FROM pandokos.`+name+` x`))
	}
	sort.Strings(out)
	return out
}

// TestUpgrade0045 is T-2098: a converted installation migrates; who every token, key and user is, the ceilings, the
// rules and the counts are the same after; and the catalog has lost exactly what the migration removes.
func TestUpgrade0045(t *testing.T) {
	t.Parallel()
	d, w := convertedAt44(t)
	before := d.Observe(t, w)
	catalogBefore := linesOf(t, d, catalogObjects)

	if err := applyTo(t, d, 45); err != nil {
		t.Fatalf("0045 on a converted installation: %v", err)
	}
	catalogAfter := linesOf(t, d, catalogObjects)
	if got := collapsed(without(catalogBefore, catalogAfter)); !slices.Equal(got, removedBy0045) {
		t.Errorf("0045 removed:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(removedBy0045, "\n"))
	}
	if got := without(catalogAfter, catalogBefore); !slices.Equal(got, addedBy0045) {
		t.Errorf("0045 added:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(addedBy0045, "\n"))
	}
	if err := applyTo(t, d, 46); err != nil {
		t.Fatalf("0046: %v", err)
	}
	if after := d.Observe(t, w); !slices.Equal(before, after) {
		t.Errorf("the callers see something else after the upgrade\nlost:\n%s\ngained:\n%s",
			strings.Join(without(before, after), "\n"), strings.Join(without(after, before), "\n"))
	}
	if len(before) < 20 {
		t.Errorf("only %d observations: the comparison does not prove much:\n%s", len(before), strings.Join(before, "\n"))
	}
}

// TestUpgrade0045ConvertsWhatIsLeft is part of T-2098: what a stopped worker of v0.7 had not reached is converted by
// the migration, and nothing of a tenant that is not being deleted is lost.
func TestUpgrade0045ConvertsWhatIsLeft(t *testing.T) {
	t.Parallel()
	d, w := convertedAt44(t)
	issuer := seedTrustedIssuer(t, d, w.A2, "left-behind")
	sa := d.SeedServiceAccount(t, w.A2, "left-behind")
	mapping := seedSubjectMapping(t, d, w.A2, issuer, false, sa, "left-subject")
	// A rule that names a mapping of v0.4.
	execSeed(t, d, `INSERT INTO pandokos.limit_rule (tenant_id, subject_kind, subject_mapping_id, metric, limit_value)
		VALUES ($1::uuid, 'key', $2::uuid, 'requests_per_day', 7)`, w.A2.String(), mapping)
	listing := seedListingIssuer(t, d, "left-listing", w.B1)
	saB := d.SeedServiceAccount(t, w.B1, "listed")
	listed := seedSubjectMapping(t, d, w.B1, listing, true, saB, "listed-subject")
	execSeed(t, d, `INSERT INTO pandokos.platform_key (key_id, description, role, secret_hash)
		VALUES ('pleftbehindaaaaaa', 'v0.4', 'platform-auditor', sha256('x'))`)
	user := insertReturning(t, d, `INSERT INTO pandokos.app_user (sign_in) VALUES ('local') RETURNING id::text`)
	execSeed(t, d, `INSERT INTO pandokos.local_account (user_id, username, password_hash, must_change)
		VALUES ($1::uuid, 'split-me', '$argon2id$v=19$m=19456,t=2,p=1$' || repeat('A', 22) || '$' || repeat('A', 43), false)`, user)
	d.Member(t, w.A2, user, []string{"tenant-admin"})

	if err := applyTo(t, d, 46); err != nil {
		t.Fatalf("the upgrade: %v", err)
	}
	for what, want := range map[string]struct{ sql, is string }{
		"the tenant issuer is the organization's": {`SELECT organization_id::text FROM pandokos.organization_issuer WHERE id = '` + issuer + `'`, w.OrgA.String()},
		"its mapping keeps its identifier":        {`SELECT tenant_id::text || ' ' || subject || ' ' || service_account_id::text FROM pandokos.identity_mapping WHERE id = '` + mapping + `'`, w.A2.String() + " left-subject " + sa},
		"the rule still names it":                 {`SELECT count(*)::text FROM pandokos.limit_rule WHERE subject_mapping_id = '` + mapping + `'`, "1"},
		"the listed identity stays":               {`SELECT tenant_id::text || ' ' || subject || ' ' || service_account_id::text FROM pandokos.identity_mapping WHERE id = '` + listed + `'`, w.B1.String() + " listed-subject " + saB},
		"the key has an account with its role": {`SELECT a.roles::text FROM pandokos.platform_key k JOIN pandokos.platform_key_account l ON l.key_id = k.id
			JOIN pandokos.platform_service_account a ON a.id = l.service_account_id WHERE k.key_id = 'pleftbehindaaaaaa'`, "{platform-auditor}"},
		"the user is a user of the organization with the role": {`SELECT string_agg(r.role, ',') FROM pandokos.organization_local_account a
			JOIN pandokos.membership_role r ON r.user_id = a.user_id WHERE a.username = 'split-me' AND r.tenant_id = '` + w.A2.String() + `'`, "tenant-admin"},
	} {
		if got := textOf(t, d, want.sql); got != want.is {
			t.Errorf("%s: %q, want %q", what, got, want.is)
		}
	}
}

// preflightCase seeds one state that needs a decision and returns the lines of the refusal.
type preflightCase struct {
	name string
	seed func(t *testing.T, d *dbtest.Database, w dbtest.ConvertedWorld) []string
}

func tenantName(t *testing.T, d *dbtest.Database, id tenant.ID) string {
	t.Helper()
	return textOf(t, d, `SELECT name FROM pandokos.tenant WHERE id = $1::uuid`, id.String())
}

func leftLine(t *testing.T, d *dbtest.Database, id tenant.ID, rows int) string {
	t.Helper()
	return fmt.Sprintf("tenant %s (%s) still has %d rows of v0.4 issuers and mappings", tenantName(t, d, id), id, rows)
}

func federatedMember(t *testing.T, d *dbtest.Database, tid tenant.ID) string {
	t.Helper()
	id := insertReturning(t, d, `INSERT INTO pandokos.app_user (sign_in, email) VALUES ('oidc', 'someone@example.test') RETURNING id::text`)
	d.Member(t, tid, id, []string{"tenant-admin"})
	return fmt.Sprintf("platform user someone@example.test (%s, sign-in oidc) is a member of a tenant", id)
}

// takenIssuer gives a tenant of the first organization an issuer whose name, and the name the conversion would give
// it instead, issuers of that organization hold.
func takenIssuer(t *testing.T, d *dbtest.Database, w dbtest.ConvertedWorld) []string {
	t.Helper()
	id := seedTrustedIssuer(t, d, w.A1, "taken")
	for i, name := range []string{"taken", "taken-" + id[len(id)-8:]} {
		execSeed(t, d, `INSERT INTO pandokos.organization_issuer (organization_id, name, issuer, audience)
			VALUES ($1::uuid, $2, $3, 'holder')`, w.OrgA.String(), name, fmt.Sprintf("https://holder-%d.example.test", i))
	}
	return []string{fmt.Sprintf("tenant issuer taken (%s) is not converted: mirror_conflict", id), leftLine(t, d, w.A1, 1)}
}

// heldMirror leaves an issuer of an organization that mirrors one of a tenant, because one of its mappings cannot
// be copied: the subject is taken under another identifier.
func heldMirror(t *testing.T, d *dbtest.Database, w dbtest.ConvertedWorld) []string {
	t.Helper()
	issuer := seedTrustedIssuer(t, d, w.A2, "held")
	sa := d.SeedServiceAccount(t, w.A2, "held")
	seedSubjectMapping(t, d, w.A2, issuer, false, sa, "held-subject")
	d.SuperExecReplica(t, "a mirror", `INSERT INTO pandokos.organization_issuer (organization_id, id, name, issuer, audience, legacy_source, legacy_tenant_id)
		SELECT $1::uuid, id, name, issuer, audience, 'tenant', tenant_id FROM pandokos.trusted_issuer WHERE id = $2::uuid`, w.OrgA.String(), issuer)
	d.SuperExecReplica(t, "a mapping that holds the subject", `INSERT INTO pandokos.identity_mapping (organization_id, issuer_id, subject, tenant_id, service_account_id)
		VALUES ($1::uuid, $2::uuid, 'held-subject', $3::uuid, $4::uuid)`, w.OrgA.String(), issuer, w.A2.String(), sa)
	return []string{
		fmt.Sprintf("tenant issuer held (%s) is not converted: mirror_conflict", issuer),
		fmt.Sprintf("subject held-subject of issuer held (%s): mirror_conflict", issuer),
		"1 issuers of organizations still mirror an issuer of v0.4",
		leftLine(t, d, w.A2, 2),
	}
}

// orphanMapping writes a mapping of a platform issuer that lists no tenant: a row that no reason names, which only
// the count of the rows themselves finds.
func orphanMapping(t *testing.T, d *dbtest.Database, w dbtest.ConvertedWorld) []string {
	t.Helper()
	issuer := seedListingIssuer(t, d, "lists-nobody")
	sa := d.SeedServiceAccount(t, w.B1, "orphan")
	seedSubjectMapping(t, d, w.B1, issuer, true, sa, "orphan-subject")
	return []string{leftLine(t, d, w.B1, 1)}
}

func severalOrganizations(t *testing.T, d *dbtest.Database, w dbtest.ConvertedWorld) []string {
	t.Helper()
	id := seedListingIssuer(t, d, "two-organizations", w.A2, w.B1)
	return []string{fmt.Sprintf("platform issuer two-organizations (%s) lists 2 tenants: several_organizations", id),
		leftLine(t, d, w.A2, 1), leftLine(t, d, w.B1, 1)}
}

func severalTenants(t *testing.T, d *dbtest.Database, w dbtest.ConvertedWorld) []string {
	t.Helper()
	// The two tenants hold the same subject: the issuer cannot become the organization's.
	a3 := d.SeedOrganizationTenant(t, w.OrgA, "preflight-a3")
	a4 := d.SeedOrganizationTenant(t, w.OrgA, "preflight-a4")
	id := seedListingIssuer(t, d, "shared-subject", a3, a4)
	for _, tid := range []tenant.ID{a3, a4} {
		seedSubjectMapping(t, d, tid, id, true, d.SeedServiceAccount(t, tid, "shared"), "shared")
	}
	return []string{
		fmt.Sprintf("platform issuer shared-subject (%s) lists 2 tenants: identity_in_several_tenants", id),
		fmt.Sprintf("subject shared of issuer shared-subject (%s): several_tenants", id),
		leftLine(t, d, a3, 2), leftLine(t, d, a4, 2),
	}
}

func unlinkedTenant(t *testing.T, d *dbtest.Database, _ dbtest.ConvertedWorld) []string {
	t.Helper()
	id := insertReturning(t, d, `INSERT INTO pandokos.tenant (name) VALUES ('without-organization') RETURNING id::text`)
	return []string{fmt.Sprintf("tenant without-organization (%s) has no organization", id)}
}

const notCompleteLine = `the upgrade to v0.7 is not complete: "pandokos upgrade complete" of v0.7 is not recorded (schema version 44)`

func notComplete(t *testing.T, d *dbtest.Database, _ dbtest.ConvertedWorld) []string {
	t.Helper()
	d.SuperExecReplica(t, "forget the completion", `DELETE FROM pandokos.upgrade_completed`)
	return []string{notCompleteLine}
}

// somethingToAdopt writes what the migration converts before it checks: a key without an account and an issuer of a
// tenant. A refusal rolls both back.
func somethingToAdopt(t *testing.T, d *dbtest.Database, w dbtest.ConvertedWorld) {
	t.Helper()
	execSeed(t, d, `INSERT INTO pandokos.platform_key (key_id, description, role, secret_hash)
		VALUES ('ppreflightaaaaaaa', 'v0.4', 'platform-admin', sha256('x'))`)
	issuer := seedTrustedIssuer(t, d, w.A2, "convertible")
	seedSubjectMapping(t, d, w.A2, issuer, false, d.SeedServiceAccount(t, w.A2, "convertible"), "convertible-subject")
}

// refused applies 0045 and checks that it refuses with exactly the lines and changes nothing.
func refused(t *testing.T, d *dbtest.Database, want []string) {
	t.Helper()
	before := stateDigest(t, d)
	err := applyTo(t, d, 46)
	var pg *pgconn.PgError
	if !errors.As(err, &pg) {
		t.Fatalf("the migration answered %v, want a refusal", err)
	}
	if pg.Code != "55000" || pg.ConstraintName != "removal_preflight" || pg.Hint != removalHint {
		t.Errorf("SQLSTATE %s, constraint %s, hint %q", pg.Code, pg.ConstraintName, pg.Hint)
	}
	if m := fmt.Sprintf(removalMessage, len(want)); pg.Message != m {
		t.Errorf("message %q, want %q", pg.Message, m)
	}
	got := strings.Split(pg.Detail, "\n")
	sort.Strings(got)
	sorted := slices.Clone(want)
	sort.Strings(sorted)
	if !slices.Equal(got, sorted) {
		t.Errorf("the detail is:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(sorted, "\n"))
	}
	if v := textOf(t, d, `SELECT max(version)::text FROM pandokos.schema_migration`); v != "44" {
		t.Errorf("the ledger is at %s, want 44", v)
	}
	after := stateDigest(t, d)
	if !slices.Equal(before, after) {
		t.Errorf("the refusal changed the database:\nbefore only: %v\nafter only: %v", without(before, after), without(after, before))
	}
}

// TestUpgrade0045Refuses is T-2099: each item alone and all together; nothing changes, the conversions that ran
// before the check included.
func TestUpgrade0045Refuses(t *testing.T) {
	t.Parallel()
	cases := []preflightCase{
		{"the upgrade is not complete", notComplete},
		{"a tenant without an organization", unlinkedTenant},
		{"a platform issuer that lists tenants", severalOrganizations},
		{"an identity mapped in several tenants", severalTenants},
		{"an issuer of a tenant not converted", takenIssuer},
		{"a federated user of the platform who is a member", func(t *testing.T, d *dbtest.Database, w dbtest.ConvertedWorld) []string {
			return []string{federatedMember(t, d, w.A1)}
		}},
		{"a local user of the platform whose username the organization holds", func(t *testing.T, d *dbtest.Database, w dbtest.ConvertedWorld) []string {
			id := insertReturning(t, d, `INSERT INTO pandokos.app_user (sign_in) VALUES ('local') RETURNING id::text`)
			execSeed(t, d, `INSERT INTO pandokos.local_account (user_id, username, password_hash, must_change)
				VALUES ($1::uuid, $2, '$argon2id$v=19$m=19456,t=2,p=1$' || repeat('A', 22) || '$' || repeat('A', 43), false)`, id, w.OrganizationUser.Username)
			d.Member(t, w.A2, id, []string{"tenant-admin"})
			return []string{fmt.Sprintf("platform user %s (%s, sign-in local) is a member of a tenant", w.OrganizationUser.Username, id)}
		}},
		{"a row that no reason names", orphanMapping},
		{"a mirror that is still a mirror", heldMirror},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			d, w := convertedAt44(t)
			// Without the completion nothing is converted, so there is nothing that a refusal would roll back.
			if c.name != "the upgrade is not complete" {
				somethingToAdopt(t, d, w)
			}
			refused(t, d, c.seed(t, d, w))
		})
	}
	t.Run("all together", func(t *testing.T) {
		t.Parallel()
		d, w := convertedAt44(t)
		somethingToAdopt(t, d, w)
		var want []string
		for _, seed := range []func(*testing.T, *dbtest.Database, dbtest.ConvertedWorld) []string{
			unlinkedTenant, takenIssuer, heldMirror, severalTenants,
		} {
			want = append(want, seed(t, d, w)...)
		}
		id := seedListingIssuer(t, d, "two-organizations", w.B1, w.A2)
		orphan := seedListingIssuer(t, d, "lists-nobody")
		seedSubjectMapping(t, d, w.B1, orphan, true, d.SeedServiceAccount(t, w.B1, "orphan"), "orphan-subject")
		want = append(want, fmt.Sprintf("platform issuer two-organizations (%s) lists 2 tenants: several_organizations", id),
			federatedMember(t, d, w.A1))
		// One line per tenant counts its rows: the tenants that several states share are counted once.
		want = slices.DeleteFunc(want, func(l string) bool {
			return strings.Contains(l, "still has") && (strings.Contains(l, w.A2.String()) || strings.Contains(l, w.B1.String()))
		})
		want = append(want, leftLine(t, d, w.A2, 3), leftLine(t, d, w.B1, 2))
		refused(t, d, want)
	})
	t.Run("all together before the upgrade is complete", func(t *testing.T) {
		t.Parallel()
		d, w := convertedAt44(t)
		want := notComplete(t, d, w)
		want = append(want, unlinkedTenant(t, d, w)...)
		want = append(want, federatedMember(t, d, w.A1))
		orphan := orphanMapping(t, d, w)
		refused(t, d, append(want, orphan...))
	})
}

// TestUpgrade0045Completion is T-2100: an installation that holds a tenant or an organization needs the completion of
// v0.7; an empty one does not.
func TestUpgrade0045Completion(t *testing.T) {
	t.Parallel()
	t.Run("an organization without a tenant and no completion", func(t *testing.T) {
		t.Parallel()
		d := dbtest.New(t)
		d.MigrateTo(t, 44)
		dbtest.NewOrganization(t, d)
		refused(t, d, []string{notCompleteLine})
		d.CompleteUpgrade(t)
		if err := applyTo(t, d, 46); err != nil {
			t.Errorf("with the completion recorded: %v", err)
		}
	})
	t.Run("an empty installation", func(t *testing.T) {
		t.Parallel()
		d := dbtest.New(t)
		d.MigrateTo(t, 44)
		if err := applyTo(t, d, 46); err != nil {
			t.Errorf("an empty installation: %v", err)
		}
	})
}

// TestUpgrade0045ClosingTenant is T-2101: what v0.4 left of a tenant whose deletion has begun goes with the
// migration, its mirrors included, and the erasure then ends with no residue.
func TestUpgrade0045ClosingTenant(t *testing.T) {
	t.Parallel()
	d, w := convertedAt44(t)
	closing := d.SeedOrganizationTenant(t, w.OrgA, "closing")
	sa := d.SeedServiceAccount(t, closing, "closing")
	issuer := seedTrustedIssuer(t, d, closing, "closing")
	mapping := seedSubjectMapping(t, d, closing, issuer, false, sa, "closing-subject")
	d.SuperExecReplica(t, "a mirror of the issuer", `INSERT INTO pandokos.organization_issuer (organization_id, id, name, issuer, audience, legacy_source, legacy_tenant_id)
		SELECT $1::uuid, id, name, issuer, audience, 'tenant', tenant_id FROM pandokos.trusted_issuer WHERE id = $2::uuid`, w.OrgA.String(), issuer)
	d.SuperExecReplica(t, "a mirror of the mapping", `INSERT INTO pandokos.identity_mapping (organization_id, id, issuer_id, subject, tenant_id, service_account_id, legacy)
		VALUES ($1::uuid, $2::uuid, $3::uuid, 'closing-subject', $4::uuid, $5::uuid, true)`, w.OrgA.String(), mapping, issuer, closing.String(), sa)
	d.SeedLimitRule(t, closing, "key", mapping, "requests_per_day", 3)
	d.ActivateKEK(t, "v1")
	d.BeginDeletion(t, closing)

	if err := applyTo(t, d, 46); err != nil {
		t.Fatalf("the upgrade with a closing tenant: %v", err)
	}
	for what, sql := range map[string]string{
		"mirrored issuers":                `SELECT count(*)::text FROM pandokos.organization_issuer WHERE id = '` + issuer + `'`,
		"mirrored mappings":               `SELECT count(*)::text FROM pandokos.identity_mapping WHERE id = '` + mapping + `'`,
		"tenant issuers in the directory": `SELECT count(*)::text FROM pandokos.issuer_directory WHERE scope = 'tenant'`,
	} {
		if got := textOf(t, d, sql); got != "0" {
			t.Errorf("%s: %s, want none", what, got)
		}
	}
	d.CompleteDeletion(t, closing)
	if got := textOf(t, d, `SELECT COALESCE((detail -> 'residue')::text, 'none') FROM pandokos.platform_audit_event WHERE action = 'tenant.delete_complete' AND resource_id = $1`, closing.String()); got != "0" {
		t.Errorf("the residue of the erasure is %s, want 0", got)
	}
}

// TestUpgrade0045Lock is T-2102: a writer that holds a row makes the migration give up after the lock timeout of the
// migrator, with nothing changed; once it ends, the migration passes.
func TestUpgrade0045Lock(t *testing.T) {
	t.Parallel()
	d, _ := convertedAt44(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	tx, err := d.Super(t).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	before := stateDigest(t, d)
	// A writer of the previous release, in the middle of a change of a membership.
	changed, err := tx.Exec(ctx, `UPDATE pandokos.membership SET source = source`)
	if err != nil || changed.RowsAffected() == 0 {
		t.Fatalf("the writer holds no row: %v %v", changed, err)
	}
	err = applyTo(t, d, 46)
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "55P03" {
		t.Fatalf("the migration with a writer: %v, want a lock timeout (55P03)", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if after := stateDigest(t, d); !slices.Equal(before, after) {
		t.Errorf("the failed migration changed the database: %v %v", without(before, after), without(after, before))
	}
	if err := applyTo(t, d, 46); err != nil {
		t.Errorf("once the writer ended: %v", err)
	}
}

// TestUpgrade0045Rules is T-2103: after the migration a tenant cannot be committed without an organization, a member
// of a tenant is a user of it or of its organization, and an organization still creates tenants.
func TestUpgrade0045Rules(t *testing.T) {
	t.Parallel()
	d, w := convertedAt44(t)
	if err := applyTo(t, d, 46); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	super := d.Super(t)
	want := func(err error, code, constraint string) {
		t.Helper()
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != code || pg.ConstraintName != constraint {
			t.Errorf("%v, want SQLSTATE %s and the constraint %s", err, code, constraint)
		}
	}

	// A tenant without a link is refused when its transaction commits, not before.
	tx, err := super.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO pandokos.tenant (name) VALUES ('unlinked')`); err != nil {
		t.Fatalf("the insert itself: %v", err)
	}
	want(tx.Commit(ctx), "23503", "tenant_organization")
	if _, err := super.Exec(ctx, `WITH t AS (INSERT INTO pandokos.tenant (name) VALUES ('linked') RETURNING id)
		INSERT INTO pandokos.organization_tenant (tenant_id, organization_id) SELECT id, $1::uuid FROM t`, w.OrgA.String()); err != nil {
		t.Errorf("a tenant with its link: %v", err)
	}

	platform := insertReturning(t, d, `INSERT INTO pandokos.app_user (sign_in) VALUES ('oidc') RETURNING id::text`)
	other := d.SeedOrganizationUser(t, w.OrgB, "of-the-other-organization", "organization-admin")
	for who, id := range map[string]string{"a user of the platform": platform, "a user of another organization": other.ID} {
		_, err := super.Exec(ctx, `INSERT INTO pandokos.membership (tenant_id, user_id) VALUES ($1::uuid, $2::uuid)`, w.A1.String(), id)
		if err == nil {
			t.Errorf("%s became a member", who)
			continue
		}
		want(err, "23514", "membership_user_of_the_organization")
	}

	err = d.InOrganization(t, store.RoleAdmin, w.OrgA, func(ctx context.Context, tx store.Tx) error {
		var id string
		return tx.QueryRow(ctx, `SELECT pandokos.organization_tenant_create('made-by-the-organization', '', '', '')::text`).Scan(&id)
	})
	if err != nil {
		t.Errorf("organization_tenant_create: %v", err)
	}
}

// removedBy0045 and addedBy0045 are what the migration changes in the catalog: what belongs to a table that goes is
// covered by the table. The two counts of a cell pinned to a tenant go too: nothing calls them.
var removedBy0045 = []string{
	"column identity_mapping.legacy",
	"column issuer_directory.tenant_id",
	"column organization_issuer.legacy_source",
	"column organization_issuer.legacy_tenant_id",
	"column platform_issuer.tenant_claim",
	"column platform_key.role",
	"constraint issuer_directory.issuer_directory_scope_tenant",
	"constraint issuer_directory.issuer_directory_tenant_fkey",
	"constraint organization_issuer.organization_issuer_legacy_valid",
	"constraint platform_issuer.platform_issuer_tenant_claim_format",
	"constraint platform_key.platform_key_role_format",
	"function cell_organization_of(p_tenant uuid)",
	"function cell_other_tenants(p_pinned uuid)",
	"function delete_platform_issuer_limit_rules(p_issuer_id uuid, p_tenant_ids uuid[], p_actor_id text, p_actor_name text, p_key_id text, p_request_id text)",
	"function identity_convert()",
	"function identity_legacy()",
	"function identity_split_pending()",
	"function issuer_lookup(p_issuer text, p_audiences text[])",
	"function organization_adopt_tenants()",
	"function platform_issuer_convert(p_issuer uuid)",
	"function platform_issuer_mapping_count(p_issuer_id uuid, p_tenant_ids uuid[])",
	"function platform_issuer_move(p_issuer uuid)",
	"function platform_issuer_tenant_lookup(p_issuer_id uuid, p_claim_value text)",
	"function platform_key_account_sync()",
	"function platform_key_role(p_roles text[])",
	"function platform_keys_adopt()",
	"function platform_user_lookup(p_user_id uuid, p_username text)",
	"policy identity_mapping.identity_mapping_mirror",
	"policy organization_issuer.organization_issuer_mirror",
	"policy platform_issuer.platform_issuer_identity",
	"policy platform_key.platform_key_identity_select",
	"policy platform_key.platform_key_identity_update",
	"table platform_issuer_tenant",
	"table subject_mapping",
	"table trusted_issuer",
	"trigger platform_key_account.platform_key_account_sync",
	"trigger platform_service_account.platform_service_account_sync",
}

var addedBy0045 = []string{
	"constraint tenant.tenant_organization",
	"function tenant_has_organization()",
	"policy platform_issuer.platform_issuer_owner_read",
	"trigger tenant.tenant_organization",
}
