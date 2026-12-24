package isolation

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
)

const (
	schema         = "pandokos"
	ownerRole      = "pandokos_owner"
	canonicalCheck = "(tenant_id = ( SELECT pandokos.current_tenant_id() AS current_tenant_id))"
)

var (
	runtimeRoleNames = []string{"pandokos_gateway", "pandokos_admin", "pandokos_worker"}
	privilegeRoles   = []string{ownerRole, "pandokos_gateway", "pandokos_admin", "pandokos_worker"}
)

type relation struct {
	name, kind, owner string
	rls, forced       bool
	options           []string // pg_class.reloptions
}

type policyRow struct {
	name, cmd       string
	permissive      bool
	roles           []string
	using, withChek string
}

type constraint struct {
	name, kind string
	cols       []string
	refTable   string
	refCols    []string
}

// Lint reads the system catalogues of schema pandokos through the connection (a superuser's, so
// that it can read every privilege) and returns one finding per violation of the rules L-01 to
// L-16 of sprint 1.2, section 6.1, L-19 of sprint 2.1, L-20 of sprint 3.2, L-21 and L-22 of
// sprint 6.3, L-23 of sprint 6.4 and L-25 and L-26 of sprint 13.1 (twenty-six rules; L-24 reads migration text, see LintRollingMigration), sorted by rule and object. A table is
// tenant-scoped unless spec.Global or spec.Organization lists it.
func Lint(ctx context.Context, conn *pgx.Conn, spec Spec) ([]Finding, error) {
	var findings []Finding
	add := func(rule, object, format string, args ...any) {
		findings = append(findings, Finding{Rule: rule, Object: schema + "." + object, Detail: fmt.Sprintf(format, args...)})
	}

	rels, err := readRelations(ctx, conn)
	if err != nil {
		return nil, err
	}
	tables := map[string]bool{}
	for _, r := range rels {
		if r.kind == "r" || r.kind == "p" {
			tables[r.name] = true
		}
	}
	orgTables := map[string]bool{}
	for _, o := range spec.Organization {
		orgTables[o.Table] = true
	}
	scoped := func(name string) bool {
		_, global := spec.Global[name]
		return tables[name] && !global && !orgTables[name]
	}
	allowedViews := map[string]bool{}
	for _, v := range spec.Views {
		allowedViews[v] = true
	}

	for _, r := range rels {
		if r.owner != ownerRole {
			add("L-01", r.name, "owned by %s, not by %s", r.owner, ownerRole)
		}
		switch r.kind {
		case "v":
			if !allowedViews[r.name] {
				add("L-02", r.name, "a view that is not listed in Spec.Views")
			}
			if !contains(r.options, "security_invoker=true") {
				add("L-19", r.name, "a view without security_invoker=true")
			}
		case "m":
			add("L-02", r.name, "a materialized view; they are never allowed")
		case "f":
			add("L-02", r.name, "a foreign table; they are never allowed")
		}
		if global, ok := spec.Global[r.name]; ok && global.Restricted {
			pols, err := readPolicies(ctx, conn, r.name)
			if err != nil {
				return nil, err
			}
			if !r.rls {
				add("L-13", r.name, "row-level security is not enabled")
			}
			if !r.forced {
				add("L-13", r.name, "row-level security is not forced")
			}
			if len(pols) == 0 {
				add("L-13", r.name, "no policy")
			}
		}
		if r.kind != "r" && r.kind != "p" || !scoped(r.name) {
			continue
		}

		// Tenant-scoped table.
		if !r.rls {
			add("L-05", r.name, "row-level security is not enabled")
		}
		if !r.forced {
			add("L-06", r.name, "row-level security is not forced")
		}
		var notNull bool
		var typ string
		err := conn.QueryRow(ctx, `SELECT a.attnotnull, pg_catalog.format_type(a.atttypid, a.atttypmod)
  FROM pg_catalog.pg_attribute a
 WHERE a.attrelid = $1::regclass AND a.attname = 'tenant_id' AND NOT a.attisdropped`, qualified(r.name)).Scan(&notNull, &typ)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			add("L-03", r.name, "no column tenant_id")
		case err != nil:
			return nil, err
		case typ != "uuid":
			add("L-03", r.name, "tenant_id has type %s, not uuid", typ)
		case !notNull:
			add("L-03", r.name, "tenant_id is nullable")
		}

		cons, err := readConstraints(ctx, conn, r.name)
		if err != nil {
			return nil, err
		}
		hasTenantFK, pkHasTenant := false, false
		for _, c := range cons {
			switch c.kind {
			case "p":
				pkHasTenant = contains(c.cols, "tenant_id")
			case "f":
				if c.refTable == "tenant" && equal(c.cols, []string{"tenant_id"}) && equal(c.refCols, []string{"id"}) {
					hasTenantFK = true
				}
				if scoped(c.refTable) && !pairsTenant(c) {
					add("L-11", r.name, "foreign key %s to %s does not pair tenant_id with tenant_id", c.name, c.refTable)
				}
			}
		}
		if !hasTenantFK {
			add("L-04", r.name, "no foreign key from (tenant_id) to tenant (id)")
		}
		if !pkHasTenant {
			add("L-10", r.name, "the primary key does not include tenant_id")
		}

		pols, err := readPolicies(ctx, conn, r.name)
		if err != nil {
			return nil, err
		}
		found := false
		for _, p := range pols {
			if p.name != "tenant_isolation" {
				if !narrows(r.name, p) {
					add("L-09", r.name, "policy %s besides tenant_isolation", p.name)
				}
				continue
			}
			found = true
			switch {
			case p.cmd != "*":
				add("L-08", r.name, "tenant_isolation is not for all commands (polcmd %q)", p.cmd)
			case !p.permissive:
				add("L-08", r.name, "tenant_isolation is not permissive")
			case !equal(p.roles, []string{"public"}):
				add("L-08", r.name, "tenant_isolation is for %v, not for PUBLIC", p.roles)
			case collapse(p.using) != canonicalCheck:
				add("L-08", r.name, "tenant_isolation USING is %q", collapse(p.using))
			case collapse(p.withChek) != canonicalCheck:
				add("L-08", r.name, "tenant_isolation WITH CHECK is %q", collapse(p.withChek))
			}
		}
		if !found {
			add("L-07", r.name, "no policy named tenant_isolation")
		}
		if _, ok := spec.Fixtures[r.name]; !ok {
			add("L-16", r.name, "no entry in Spec.Fixtures: the table has no isolation tests")
		}
	}

	if err := lintPrivileges(ctx, conn, spec, rels, add); err != nil {
		return nil, err
	}
	if err := lintFunctions(ctx, conn, spec, add); err != nil {
		return nil, err
	}
	if err := lintRoles(ctx, conn, add); err != nil {
		return nil, err
	}
	if err := lintAppendOnly(ctx, conn, spec, add); err != nil {
		return nil, err
	}
	if err := lintPartitions(ctx, conn, spec, rels, add); err != nil {
		return nil, err
	}
	if err := lintTenantOpen(ctx, conn, add); err != nil {
		return nil, err
	}
	if err := lintSettingPolicies(ctx, conn, add); err != nil {
		return nil, err
	}
	if err := lintOutboxTriggers(ctx, conn, add); err != nil {
		return nil, err
	}
	if err := lintOrganization(ctx, conn, spec, rels, scoped, add); err != nil {
		return nil, err
	}

	for name := range spec.Global {
		if !tables[name] {
			add("L-16", name, "Spec.Global names a table that does not exist")
		}
	}
	for name := range spec.Grants {
		if !tables[name] && !isRelation(rels, name) {
			add("L-16", name, "Spec.Grants names a table that does not exist")
		}
	}
	for name := range spec.Fixtures {
		if !tables[name] {
			add("L-16", name, "Spec.Fixtures names a table that does not exist")
		}
	}
	for name := range orgTables {
		if !tables[name] {
			add("L-16", name, "Spec.Organization names a table that does not exist")
		}
	}

	sort.SliceStable(findings, func(i, j int) bool {
		if findings[i].Rule != findings[j].Rule {
			return findings[i].Rule < findings[j].Rule
		}
		if findings[i].Object != findings[j].Object {
			return findings[i].Object < findings[j].Object
		}
		return findings[i].Detail < findings[j].Detail
	})
	return findings, nil
}

func qualified(table string) string { return pgx.Identifier{schema, table}.Sanitize() }

func collapse(s string) string { return strings.Join(strings.Fields(s), " ") }

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func isRelation(rels []relation, name string) bool {
	for _, r := range rels {
		if r.name == name {
			return true
		}
	}
	return false
}

// pairsTenant reports whether the foreign key pairs tenant_id with tenant_id.
func pairsTenant(c constraint) bool {
	for i := range c.cols {
		if c.cols[i] == "tenant_id" && i < len(c.refCols) && c.refCols[i] == "tenant_id" {
			return true
		}
	}
	return false
}

func readRelations(ctx context.Context, conn *pgx.Conn) ([]relation, error) {
	rows, err := conn.Query(ctx, `SELECT c.relname::text, c.relkind::text, pg_catalog.pg_get_userbyid(c.relowner)::text, c.relrowsecurity, c.relforcerowsecurity, COALESCE(c.reloptions, '{}')::text[]
  FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
 WHERE n.nspname = 'pandokos' AND c.relkind IN ('r', 'p', 'v', 'm', 'f') AND NOT c.relispartition
 ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (relation, error) {
		var x relation
		err := r.Scan(&x.name, &x.kind, &x.owner, &x.rls, &x.forced, &x.options)
		return x, err
	})
}

// narrows reports whether a policy is the one admitted besides tenant_isolation, with exactly this form: restrictive,
// so that it can only take rows away, it keeps the deletions of the gateway role to the entries of token-shaped input.
func narrows(table string, p policyRow) bool {
	return table == "pseudonymization_entry" && p.name == "pseudonymization_entry_gateway_delete" && p.cmd == "d" &&
		!p.permissive && slices.Equal(p.roles, []string{"pandokos_gateway"}) && p.using == "(kind = 'text'::text)" && p.withChek == ""
}

func readPolicies(ctx context.Context, conn *pgx.Conn, table string) ([]policyRow, error) {
	rows, err := conn.Query(ctx, `SELECT p.polname::text, p.polcmd::text, p.polpermissive,
       ARRAY(SELECT CASE WHEN r = 0 THEN 'public' ELSE pg_catalog.pg_get_userbyid(r)::text END
               FROM unnest(p.polroles) AS r ORDER BY 1)::text[],
       COALESCE(pg_catalog.pg_get_expr(p.polqual, p.polrelid), ''),
       COALESCE(pg_catalog.pg_get_expr(p.polwithcheck, p.polrelid), '')
  FROM pg_catalog.pg_policy p
 WHERE p.polrelid = $1::regclass
 ORDER BY 1`, qualified(table))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (policyRow, error) {
		var x policyRow
		err := r.Scan(&x.name, &x.cmd, &x.permissive, &x.roles, &x.using, &x.withChek)
		return x, err
	})
}

func readConstraints(ctx context.Context, conn *pgx.Conn, table string) ([]constraint, error) {
	rows, err := conn.Query(ctx, `SELECT con.conname::text, con.contype::text,
       ARRAY(SELECT a.attname::text FROM unnest(con.conkey) WITH ORDINALITY AS k(attnum, ord)
               JOIN pg_catalog.pg_attribute a ON a.attrelid = con.conrelid AND a.attnum = k.attnum
              ORDER BY k.ord)::text[],
       COALESCE(fc.relname::text, ''),
       ARRAY(SELECT a.attname::text FROM unnest(con.confkey) WITH ORDINALITY AS k(attnum, ord)
               JOIN pg_catalog.pg_attribute a ON a.attrelid = con.confrelid AND a.attnum = k.attnum
              ORDER BY k.ord)::text[]
  FROM pg_catalog.pg_constraint con LEFT JOIN pg_catalog.pg_class fc ON fc.oid = con.confrelid
 WHERE con.conrelid = $1::regclass AND con.contype IN ('p', 'u', 'f')
 ORDER BY 1`, qualified(table))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (constraint, error) {
		var x constraint
		err := r.Scan(&x.name, &x.kind, &x.cols, &x.refTable, &x.refCols)
		return x, err
	})
}

// lintPrivileges is L-12: the table-level and column-level privileges of the runtime roles and
// PUBLIC equal the matrix of the spec, and nobody else holds any.
func lintPrivileges(ctx context.Context, conn *pgx.Conn, spec Spec, rels []relation, add func(rule, object, format string, args ...any)) error {
	held := map[string]map[string][]string{} // table -> grantee -> privileges

	rows, err := conn.Query(ctx, `SELECT c.relname::text, CASE WHEN a.grantee = 0 THEN 'public' ELSE pg_catalog.pg_get_userbyid(a.grantee)::text END, a.privilege_type
  FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace,
       LATERAL aclexplode(COALESCE(c.relacl, acldefault('r', c.relowner))) AS a
 WHERE n.nspname = 'pandokos' AND c.relkind IN ('r', 'p', 'v', 'm', 'f')
 ORDER BY 1, 2, 3`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var table, grantee, priv string
		if err := rows.Scan(&table, &grantee, &priv); err != nil {
			return err
		}
		if held[table] == nil {
			held[table] = map[string][]string{}
		}
		held[table][grantee] = append(held[table][grantee], priv)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	rows, err = conn.Query(ctx, `SELECT c.relname::text, a.privilege_type,
       CASE WHEN a.grantee = 0 THEN 'public' ELSE pg_catalog.pg_get_userbyid(a.grantee)::text END,
       string_agg(att.attname::text, ',' ORDER BY att.attname)
  FROM pg_catalog.pg_attribute att
  JOIN pg_catalog.pg_class c ON c.oid = att.attrelid
  JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace,
       LATERAL aclexplode(att.attacl) AS a
 WHERE n.nspname = 'pandokos' AND att.attnum > 0 AND NOT att.attisdropped
 GROUP BY 1, 2, 3
 ORDER BY 1, 3, 2`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var table, priv, grantee, cols string
		if err := rows.Scan(&table, &priv, &grantee, &cols); err != nil {
			return err
		}
		if held[table] == nil {
			held[table] = map[string][]string{}
		}
		held[table][grantee] = append(held[table][grantee], priv+"("+cols+")")
	}
	if err := rows.Err(); err != nil {
		return err
	}

	checked := append(append([]string{}, runtimeRoleNames...), "public")
	for _, r := range rels {
		for grantee, privs := range held[r.name] {
			if grantee != ownerRole && !contains(checked, grantee) {
				add("L-12", r.name, "%s holds privileges (%s): only the runtime roles and the owner may", grantee, strings.Join(privs, ", "))
			}
		}
		for _, grantee := range checked {
			got := append([]string(nil), held[r.name][grantee]...)
			want := append([]string(nil), spec.Grants[r.name][grantee]...)
			sort.Strings(got)
			sort.Strings(want)
			if !equal(got, want) {
				add("L-12", r.name, "%s holds [%s], the matrix says [%s]", grantee, strings.Join(got, ", "), strings.Join(want, ", "))
			}
		}
	}
	return nil
}

// settingInheritors are the definer functions that run under the pandokos.erasure and
// pandokos.retention of their caller (L-22): audit_seal_tenant, the trigger that seals a row of a
// tenant's log, through which tenant_erasure_step writes the closing row of a closed tenant. It is
// reached only through an INSERT into audit_event, whose statement guard tenant_open has judged the
// caller first. Every other definer function starts with both settings off, so that a runtime role
// that sets one before the call gains nothing.
var settingInheritors = []string{"audit_seal_tenant"}

var (
	// settingsOff is the first declaration of a definer function's body (migration 0016, section 1):
	// both settings off for the function.
	settingsOff = regexp.MustCompile(`^\s*DECLARE\s+v_settings\s+text\[\]\s*:=\s*pandokos\.definer_settings_off\(\);`)
	// settingsRestore puts the caller's values back.
	settingsRestore = regexp.MustCompile(`PERFORM\s+pandokos\.definer_settings_restore\(v_settings\);`)
	// settingRead is a guard that reads one of the settings; ownerCheck the test of who runs the
	// statement that it must hold beside it, since any role may set either (definer_settings_off
	// only saves them).
	settingRead = regexp.MustCompile(`current_setting\('pandokos\.(erasure|retention)'`)
	ownerCheck  = regexp.MustCompile(`current_user\s*(=|<>)\s*'pandokos_owner'`)
	// settingSet is a function that turns one of the settings on itself: it ends with both off.
	settingSet = regexp.MustCompile(`set_config\('pandokos\.(erasure|retention)',\s*'on'`)
)

// lintDefinerSettings is L-22 of sprint 6.3 (review): a definer function runs as the owner, for whom
// the guards, policies and triggers of migration 0016 admit a row under pandokos.erasure or
// pandokos.retention, which any role may set. Unless it is one of settingInheritors (a trigger
// function), its body starts by turning both off, and, unless it sets one itself, it puts the
// caller's values back before it returns. The owner cannot attach a SET clause for a parameter that
// no module defines, so the body does what the clause would.
func lintDefinerSettings(name, source string, trigger bool, add func(rule, object, format string, args ...any)) {
	if contains(settingInheritors, name) {
		if !trigger {
			add("L-22", name, "inherits the settings of its caller and is not a trigger function")
		}
		return
	}
	if !settingsOff.MatchString(source) {
		add("L-22", name, "SECURITY DEFINER whose body does not start with v_settings text[] := pandokos.definer_settings_off()")
		return
	}
	if !settingSet.MatchString(source) && !settingsRestore.MatchString(source) {
		add("L-22", name, "SECURITY DEFINER that does not put back its caller's settings (pandokos.definer_settings_restore)")
	}
}

// lintFunctions is L-14, L-18 and L-22.
func lintFunctions(ctx context.Context, conn *pgx.Conn, spec Spec, add func(rule, object, format string, args ...any)) error {
	rows, err := conn.Query(ctx, `SELECT p.proname::text, p.prosecdef, pg_catalog.pg_get_userbyid(p.proowner)::text,
       ARRAY(SELECT CASE WHEN a.grantee = 0 THEN 'public' ELSE pg_catalog.pg_get_userbyid(a.grantee)::text END
               FROM aclexplode(COALESCE(p.proacl, acldefault('f', p.proowner))) AS a
              WHERE a.privilege_type = 'EXECUTE' ORDER BY 1)::text[],
       COALESCE('search_path=pg_catalog, pg_temp' = ANY (p.proconfig), false),
       p.prosrc, p.prorettype = 'pg_catalog.trigger'::pg_catalog.regtype
  FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
 WHERE n.nspname = 'pandokos'
 ORDER BY 1`)
	if err != nil {
		return err
	}
	type fn struct {
		name, owner string
		definer     bool
		executors   []string

		hasSearchPath, trigger bool
		source                 string
	}
	funcs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (fn, error) {
		var f fn
		err := r.Scan(&f.name, &f.definer, &f.owner, &f.executors, &f.hasSearchPath, &f.source, &f.trigger)
		return f, err
	})
	if err != nil {
		return err
	}
	for _, f := range funcs {
		if f.definer && !f.hasSearchPath {
			add("L-18", f.name, "SECURITY DEFINER without search_path = pg_catalog, pg_temp")
		}
		if f.definer {
			lintDefinerSettings(f.name, f.source, f.trigger, add)
		}
		if settingRead.MatchString(f.source) && !ownerCheck.MatchString(f.source) && f.name != "definer_settings_off" {
			add("L-22", f.name, "reads pandokos.erasure or pandokos.retention without checking that current_user is %s", ownerRole)
		}
		if f.definer && !contains(spec.SecurityDefiner, f.name) {
			add("L-14", f.name, "SECURITY DEFINER and not listed in Spec.SecurityDefiner")
		}
		if contains(f.executors, "public") {
			add("L-14", f.name, "executable by PUBLIC")
		}
		if f.owner != ownerRole {
			add("L-14", f.name, "owned by %s, not by %s", f.owner, ownerRole)
		}
	}
	return nil
}

// lintRoles is L-15.
func lintRoles(ctx context.Context, conn *pgx.Conn, add func(rule, object, format string, args ...any)) error {
	rows, err := conn.Query(ctx, `SELECT r.rolname::text, r.rolsuper, r.rolbypassrls, r.rolcreaterole, r.rolcreatedb, r.rolreplication
  FROM pg_catalog.pg_roles r
 WHERE r.rolname = ANY($1)`, privilegeRoles)
	if err != nil {
		return err
	}
	for rows.Next() {
		var name string
		var super, bypass, createRole, createDB, repl bool
		if err := rows.Scan(&name, &super, &bypass, &createRole, &createDB, &repl); err != nil {
			return err
		}
		for attr, set := range map[string]bool{"rolsuper": super, "rolbypassrls": bypass, "rolcreaterole": createRole, "rolcreatedb": createDB, "rolreplication": repl} {
			if set {
				add("L-15", name, "the role has %s", attr)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}

	// No role of the product is a member of another. The one exception is the transfer user of a move of a tenant
	// (sprint 8.3, section 5.4): the database administrator makes it a member of pandokos_owner for the time of a
	// move, and the test suites do the same under the name "pandokos_transfer_<random>" while other packages run on
	// the same cluster. Only a member of pandokos_owner with that prefix is skipped: a runtime role, or a member
	// of any other role, is still a finding.
	rows, err = conn.Query(ctx, `SELECT pg_catalog.pg_get_userbyid(m.roleid)::text, pg_catalog.pg_get_userbyid(m.member)::text
  FROM pg_catalog.pg_auth_members m
 WHERE pg_catalog.pg_get_userbyid(m.roleid) LIKE 'pandokos\_%'
   AND pg_catalog.pg_get_userbyid(m.member) LIKE 'pandokos\_%'
   AND NOT (pg_catalog.pg_get_userbyid(m.roleid) = 'pandokos_owner'
            AND pg_catalog.pg_get_userbyid(m.member) LIKE 'pandokos\_transfer\_%')`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var role, member string
		if err := rows.Scan(&role, &member); err != nil {
			return err
		}
		add("L-15", member, "the role is a member of %s", role)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	for _, role := range runtimeRoleNames {
		var owned int
		var createSchema, createDB bool
		if err := conn.QueryRow(ctx, `SELECT (SELECT count(*) FROM pg_catalog.pg_class WHERE pg_catalog.pg_get_userbyid(relowner) = $1)
     + (SELECT count(*) FROM pg_catalog.pg_proc WHERE pg_catalog.pg_get_userbyid(proowner) = $1)
     + (SELECT count(*) FROM pg_catalog.pg_namespace WHERE pg_catalog.pg_get_userbyid(nspowner) = $1),
       pg_catalog.has_schema_privilege($1, 'pandokos', 'CREATE'),
       pg_catalog.has_database_privilege($1, pg_catalog.current_database(), 'CREATE')`, role).Scan(&owned, &createSchema, &createDB); err != nil {
			return err
		}
		if owned > 0 {
			add("L-15", role, "the role owns %d objects", owned)
		}
		if createSchema {
			add("L-15", role, "the role has CREATE on schema pandokos")
		}
		if createDB {
			add("L-15", role, "the role has CREATE on the database")
		}
	}
	return nil
}

// lintAppendOnly is L-17: no runtime role or PUBLIC can change or remove a row of an append-only
// table, and the table has the enabled triggers that stop everybody else.
func lintAppendOnly(ctx context.Context, conn *pgx.Conn, spec Spec, add func(rule, object, format string, args ...any)) error {
	for _, table := range spec.AppendOnly {
		for _, grantee := range append(append([]string{}, runtimeRoleNames...), "public") {
			var held bool
			who := grantee
			if err := conn.QueryRow(ctx, `SELECT pg_catalog.has_any_column_privilege($2, $1::regclass, 'UPDATE')
    OR pg_catalog.has_table_privilege($2, $1::regclass, 'UPDATE')
    OR pg_catalog.has_table_privilege($2, $1::regclass, 'DELETE')
    OR pg_catalog.has_table_privilege($2, $1::regclass, 'TRUNCATE')`, schema+"."+pgx.Identifier{table}.Sanitize(), who).Scan(&held); err != nil {
				return err
			}
			if held {
				add("L-17", table, "%s holds UPDATE, DELETE or TRUNCATE on an append-only table", grantee)
			}
		}
		rows, err := conn.Query(ctx, `SELECT t.tgtype::int, p.proname::text, t.tgenabled::text
  FROM pg_catalog.pg_trigger t JOIN pg_catalog.pg_proc p ON p.oid = t.tgfoid
 WHERE t.tgrelid = $1::regclass AND NOT t.tgisinternal`, schema+"."+pgx.Identifier{table}.Sanitize())
		if err != nil {
			return err
		}
		rowTrigger, truncTrigger := false, false
		for rows.Next() {
			var tgtype int
			var fn, enabled string
			if err := rows.Scan(&tgtype, &fn, &enabled); err != nil {
				return err
			}
			if fn != "append_only" || enabled == "D" {
				continue
			}
			const row, before, del, upd, trunc = 1, 2, 8, 16, 32
			if tgtype&row != 0 && tgtype&before != 0 && tgtype&del != 0 && tgtype&upd != 0 {
				rowTrigger = true
			}
			if tgtype&row == 0 && tgtype&before != 0 && tgtype&trunc != 0 {
				truncTrigger = true
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if !rowTrigger {
			add("L-17", table, "no enabled BEFORE UPDATE OR DELETE row trigger that executes pandokos.append_only()")
		}
		if !truncTrigger {
			add("L-17", table, "no enabled BEFORE TRUNCATE statement trigger that executes pandokos.append_only()")
		}
	}
	return nil
}

// lintPartitions is rule L-20 of sprint 3.2, section 5.7: for every relation with relispartition,
// (a) it is owned by pandokos_owner, (b) no runtime role and not PUBLIC holds a table or column
// privilege, (c) when the parent is tenant-scoped, row-level security is enabled and forced and
// exactly one policy exists, the canonical tenant_isolation, and (d) when the parent is in
// Spec.AppendOnly, an enabled BEFORE TRUNCATE trigger executes append_only().
func lintPartitions(ctx context.Context, conn *pgx.Conn, spec Spec, rels []relation, add func(rule, object, format string, args ...any)) error {
	type part struct {
		name, owner, parent string
		rls, forced         bool
	}
	rows, err := conn.Query(ctx, `SELECT c.relname::text, pg_catalog.pg_get_userbyid(c.relowner)::text, c.relrowsecurity, c.relforcerowsecurity, p.relname::text
  FROM pg_catalog.pg_class c
  JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
  JOIN pg_catalog.pg_inherits i ON i.inhrelid = c.oid
  JOIN pg_catalog.pg_class p ON p.oid = i.inhparent
 WHERE n.nspname = 'pandokos' AND c.relispartition AND c.relkind IN ('r', 'p')
 ORDER BY 1`)
	if err != nil {
		return err
	}
	parts, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (part, error) {
		var x part
		err := r.Scan(&x.name, &x.owner, &x.rls, &x.forced, &x.parent)
		return x, err
	})
	if err != nil {
		return err
	}
	appendOnly := map[string]bool{}
	for _, t := range spec.AppendOnly {
		appendOnly[t] = true
	}
	for _, p := range parts {
		if p.owner != ownerRole {
			add("L-20", p.name, "(a) partition owned by %s, not by %s", p.owner, ownerRole)
		}

		var holders []string
		for _, grantee := range append(append([]string{}, runtimeRoleNames...), "public") {
			if grantee == p.owner { // an owner holds every privilege; rule (a) reports it
				continue
			}
			var held bool
			if err := conn.QueryRow(ctx, `SELECT pg_catalog.has_table_privilege($2, $1::regclass, 'SELECT, INSERT, UPDATE, DELETE, TRUNCATE, REFERENCES, TRIGGER')
    OR pg_catalog.has_any_column_privilege($2, $1::regclass, 'SELECT, INSERT, UPDATE, REFERENCES')`, qualified(p.name), grantee).Scan(&held); err != nil {
				return err
			}
			if held {
				holders = append(holders, grantee)
			}
		}
		if len(holders) > 0 {
			add("L-20", p.name, "(b) %s hold a table or column privilege on the partition", strings.Join(holders, ", "))
		}

		parentScoped := false
		for _, r := range rels {
			if r.name == p.parent && (r.kind == "r" || r.kind == "p") {
				_, global := spec.Global[r.name]
				parentScoped = !global
			}
		}
		if parentScoped {
			if !p.rls {
				add("L-20", p.name, "(c) row-level security is not enabled on the partition")
			}
			if !p.forced {
				add("L-20", p.name, "(c) row-level security is not forced on the partition")
			}
			pols, err := readPolicies(ctx, conn, p.name)
			if err != nil {
				return err
			}
			switch {
			case len(pols) == 0:
				add("L-20", p.name, "(c) the partition has no policy")
			case len(pols) > 1:
				var names []string
				for _, pol := range pols {
					names = append(names, pol.name)
				}
				add("L-20", p.name, "(c) the partition has %d policies (%s), want only tenant_isolation", len(pols), strings.Join(names, ", "))
			default:
				pol := pols[0]
				if pol.name != "tenant_isolation" || pol.cmd != "*" || !pol.permissive || !equal(pol.roles, []string{"public"}) ||
					collapse(pol.using) != canonicalCheck || collapse(pol.withChek) != canonicalCheck {
					add("L-20", p.name, "(c) the policy %s of the partition is not the canonical tenant_isolation", pol.name)
				}
			}
		}

		if appendOnly[p.parent] {
			trows, err := conn.Query(ctx, `SELECT t.tgtype::int, p.proname::text, t.tgenabled::text
  FROM pg_catalog.pg_trigger t JOIN pg_catalog.pg_proc p ON p.oid = t.tgfoid
 WHERE t.tgrelid = $1::regclass AND NOT t.tgisinternal`, qualified(p.name))
			if err != nil {
				return err
			}
			found := false
			for trows.Next() {
				var tgtype int
				var fn, enabled string
				if err := trows.Scan(&tgtype, &fn, &enabled); err != nil {
					trows.Close()
					return err
				}
				const row, before, trunc = 1, 2, 32
				if fn == "append_only" && enabled != "D" && tgtype&row == 0 && tgtype&before != 0 && tgtype&trunc != 0 {
					found = true
				}
			}
			trows.Close()
			if err := trows.Err(); err != nil {
				return err
			}
			if !found {
				add("L-20", p.name, "(d) no enabled BEFORE TRUNCATE trigger that executes pandokos.append_only()")
			}
		}
	}
	return nil
}

// rowGuardTables are the global tables that carry a tenant column and are guarded by the row
// trigger tenant_open_row (L-21).
var rowGuardTables = []string{"app_user", "model_tenant_grant", "platform_issuer_tenant", "platform_limit_rule", "support_action"}

// lintTenantOpen is rule L-21 of sprint 6.3, section 6: every table that is not a partition and
// has a policy named tenant_isolation, and idempotency_key, has an enabled BEFORE INSERT statement
// trigger <table>_tenant_open that executes tenant_open; each of the global tables in
// rowGuardTables has an enabled BEFORE INSERT row trigger of that name that executes
// tenant_open_row. A table that took no new row once its tenant is closed would let a deletion be
// undone.
func lintTenantOpen(ctx context.Context, conn *pgx.Conn, add func(rule, object, format string, args ...any)) error {
	rows, err := conn.Query(ctx, `SELECT DISTINCT c.relname::text
  FROM pg_catalog.pg_class c
  JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
  LEFT JOIN pg_catalog.pg_policy p ON p.polrelid = c.oid AND p.polname = 'tenant_isolation'
 WHERE n.nspname = 'pandokos' AND c.relkind IN ('r', 'p') AND NOT c.relispartition
   AND (p.oid IS NOT NULL OR c.relname = 'idempotency_key')
 ORDER BY 1`)
	if err != nil {
		return err
	}
	statement, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	check := func(table, fn string, wantRow bool) error {
		trows, err := conn.Query(ctx, `SELECT t.tgtype::int, p.proname::text, t.tgenabled::text
  FROM pg_catalog.pg_trigger t JOIN pg_catalog.pg_proc p ON p.oid = t.tgfoid
 WHERE t.tgrelid = $1::regclass AND t.tgname = $2 AND NOT t.tgisinternal`, qualified(table), table+"_tenant_open")
		if err != nil {
			return err
		}
		defer trows.Close()
		for trows.Next() {
			var tgtype int
			var name, enabled string
			if err := trows.Scan(&tgtype, &name, &enabled); err != nil {
				return err
			}
			const row, before, insert = 1, 2, 4
			if name == fn && enabled != "D" && (tgtype&row != 0) == wantRow && tgtype&before != 0 && tgtype&insert != 0 {
				return nil
			}
		}
		if err := trows.Err(); err != nil {
			return err
		}
		kind := "statement"
		if wantRow {
			kind = "row"
		}
		add("L-21", table, "no enabled BEFORE INSERT %s trigger %s_tenant_open that executes pandokos.%s()", kind, table, fn)
		return nil
	}
	for _, table := range statement {
		if contains(rowGuardTables, table) {
			continue
		}
		if err := check(table, "tenant_open", false); err != nil {
			return err
		}
	}
	for _, table := range rowGuardTables {
		if err := check(table, "tenant_open_row", true); err != nil {
			return err
		}
	}
	return nil
}

// lintOutboxTriggers is L-23 of sprint 6.4: the facts that are events are written by the database
// in the statement that records them. usage_record has the enabled AFTER INSERT statement trigger
// usage_record_outbox and limit_event the enabled AFTER INSERT row trigger limit_event_outbox; a
// table that lost its trigger would record facts that no destination ever hears of.
func lintOutboxTriggers(ctx context.Context, conn *pgx.Conn, add func(rule, object, format string, args ...any)) error {
	for _, want := range []struct {
		table, name string
		row         bool
	}{{"usage_record", "usage_record_outbox", false}, {"limit_event", "limit_event_outbox", true}} {
		rows, err := conn.Query(ctx, `SELECT t.tgtype::int, t.tgenabled::text
  FROM pg_catalog.pg_trigger t
 WHERE t.tgrelid = $1::regclass AND t.tgname = $2 AND NOT t.tgisinternal`, qualified(want.table), want.name)
		if err != nil {
			return err
		}
		ok := false
		for rows.Next() {
			var tgtype int
			var enabled string
			if err := rows.Scan(&tgtype, &enabled); err != nil {
				rows.Close()
				return err
			}
			const row, before, insert = 1, 2, 4
			ok = ok || (enabled == "O" && (tgtype&row != 0) == want.row && tgtype&before == 0 && tgtype&insert != 0)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if !ok {
			kind := "statement"
			if want.row {
				kind = "row"
			}
			add("L-23", want.table, "no enabled AFTER INSERT %s trigger %s", kind, want.name)
		}
	}
	return nil
}

// lintSettingPolicies is the part of L-22 about policies: a policy whose expression reads
// pandokos.erasure or pandokos.retention applies to the owner alone, since any role may set them.
func lintSettingPolicies(ctx context.Context, conn *pgx.Conn, add func(rule, object, format string, args ...any)) error {
	rows, err := conn.Query(ctx, `SELECT c.relname::text, p.polname::text,
	       ARRAY(SELECT CASE WHEN r = 0 THEN 'public' ELSE pg_catalog.pg_get_userbyid(r)::text END FROM pg_catalog.unnest(p.polroles) r ORDER BY 1)::text[]
	  FROM pg_catalog.pg_policy p
	  JOIN pg_catalog.pg_class c ON c.oid = p.polrelid
	  JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
	 WHERE n.nspname = 'pandokos'
	   AND (COALESCE(pg_catalog.pg_get_expr(p.polqual, p.polrelid), '') ~ 'pandokos\.(erasure|retention)'
	        OR COALESCE(pg_catalog.pg_get_expr(p.polwithcheck, p.polrelid), '') ~ 'pandokos\.(erasure|retention)')
	 ORDER BY 1, 2`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var table, name string
		var roles []string
		if err := rows.Scan(&table, &name, &roles); err != nil {
			return err
		}
		if len(roles) != 1 || roles[0] != ownerRole {
			add("L-22", table, "the policy %s reads pandokos.erasure or pandokos.retention and applies to %s, not to %s alone", name, strings.Join(roles, ", "), ownerRole)
		}
	}
	return rows.Err()
}

// Fragments of the expressions of the organization policies (as pg_get_expr prints them, spaces collapsed).
const (
	organizationScopeCall  = "pandokos.organization_scope()"
	organizationIDCheck    = "organization_id = ( SELECT pandokos.current_organization_id() AS current_organization_id)"
	organizationIDFunction = "current_organization_id()"
)

// lintOrganization is L-25 and L-26 of sprint 13.1. L-25: every table of Spec.Organization has forced row-level
// security and a policy organization_isolation whose USING names the organization scope and the organization of
// the transaction; the one that lists NoPolicy has no policy that names either; a table with a column
// organization_id that no list of the harness names is a finding. L-26: no policy of a tenant-scoped table or of a
// table of Spec.Global (but for those that give an OrganizationPolicy reason) names the organization scope or
// the organization of the transaction: an organization reaches a tenant's rows only
// through the definer functions and the tenant of its transaction (ORG-06).
func lintOrganization(ctx context.Context, conn *pgx.Conn, spec Spec, rels []relation, scoped func(string) bool, add func(rule, object, format string, args ...any)) error {
	namesOrganization := func(p policyRow) bool {
		return strings.Contains(p.using+p.withChek, "organization_scope()") || strings.Contains(p.using+p.withChek, organizationIDFunction)
	}
	listed := map[string]bool{}
	for _, o := range spec.Organization {
		listed[o.Table] = true
		var r *relation
		for i := range rels {
			if rels[i].name == o.Table {
				r = &rels[i]
			}
		}
		if r == nil {
			continue
		}
		pols, err := readPolicies(ctx, conn, o.Table)
		if err != nil {
			return err
		}
		if !r.rls || !r.forced {
			add("L-25", o.Table, "row-level security is not enabled and forced")
		}
		if o.NoPolicy != "" {
			for _, p := range pols {
				if namesOrganization(p) {
					add("L-25", o.Table, "the policy %s names the organization scope, and the table is listed as having none", p.name)
				}
			}
			continue
		}
		found := false
		for _, p := range pols {
			if p.name != "organization_isolation" {
				continue
			}
			found = true
			using := collapse(p.using)
			if !strings.Contains(using, organizationScopeCall) || !strings.Contains(using, organizationIDCheck) {
				add("L-25", o.Table, "organization_isolation USING is %q", using)
			}
			// A policy without WITH CHECK applies its USING to new rows; one that has it must say the same.
			if check := collapse(p.withChek); check != "" &&
				(!strings.Contains(check, organizationScopeCall) || !strings.Contains(check, organizationIDCheck)) {
				add("L-25", o.Table, "organization_isolation WITH CHECK is %q", check)
			}
		}
		if !found {
			add("L-25", o.Table, "no policy named organization_isolation")
		}
	}
	rows, err := conn.Query(ctx, `SELECT c.relname::text
  FROM pg_catalog.pg_attribute a
  JOIN pg_catalog.pg_class c ON c.oid = a.attrelid JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
 WHERE n.nspname = 'pandokos' AND c.relkind IN ('r', 'p') AND NOT c.relispartition
   AND a.attname = 'organization_id' AND NOT a.attisdropped
 ORDER BY 1`)
	if err != nil {
		return err
	}
	have, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, table := range have {
		_, global := spec.Global[table]
		_, fixture := spec.Fixtures[table]
		if !listed[table] && !global && !fixture {
			add("L-25", table, "a column organization_id, and the table is in no list of the harness")
		}
	}
	for _, r := range rels {
		if r.kind != "r" && r.kind != "p" {
			continue
		}
		if g, isGlobal := spec.Global[r.name]; isGlobal {
			if g.OrganizationPolicy != "" {
				continue
			}
		} else if !scoped(r.name) {
			continue
		}
		pols, err := readPolicies(ctx, conn, r.name)
		if err != nil {
			return err
		}
		for _, p := range pols {
			if namesOrganization(p) {
				add("L-26", r.name, "the policy %s of a tenant-scoped or global table names the organization scope", p.name)
			}
		}
	}
	return nil
}

// LintRollingMigration is rule L-24 of sprint 8.2, section 5.9: the findings of one migration of the given
// version that declares compatible-from K (compatibleFrom). A migration with K equal to its version declares
// that the upgrade does not roll and has no findings. With a lower K, the statements that an older binary may
// not survive are findings: a DROP of what an earlier migration created, a RENAME, an ALTER COLUMN TYPE, SET NOT
// NULL or DROP DEFAULT, an ADD COLUMN NOT NULL without DEFAULT, a new CHECK, UNIQUE, FOREIGN KEY or trigger on an
// existing table (CREATE OR REPLACE TRIGGER of a trigger that exists, with the same table, timing, level and
// function, is not new: replacesTrigger), a REVOKE, a CREATE OR REPLACE FUNCTION with another signature, and a DELETE, UPDATE or
// TRUNCATE of the rows of an existing table. earlier is the SQL of the migrations before this one, in order. It
// reads text, not a database. Objects that the migrations above compatibleFrom (earlier[compatibleFrom:]) created are
// treated as created here: no binary built for schema compatibleFrom knows them, unless a migration up to
// compatibleFrom created them first (L-24 as amended by sprint 13.2). And a foreign key of an existing table may be
// replaced by constraint triggers of its name, on the referencing and the referenced tables, in the same migration
// (replacedForeignKeys, L-24 as amended by sprint 13.2: the gateway's reference to an identity). And the check of
// reserved names of a custom role may be replaced by one with a wider list, NOT VALID (L-24 as amended by
// sprint 15.1: widensReservedNames). And the closed list of the event types of a destination may give way to
// the check of their form (L-24 as amended by sprint 15.3: formsEventTypes).
func LintRollingMigration(version, compatibleFrom int, sql string, earlier []string) []Finding {
	if compatibleFrom >= version {
		return nil
	}
	stmts := splitStatements(sql)
	created := map[string]bool{} // what this migration and the ones above compatibleFrom create: no binary built for that schema holds it
	known := map[string]bool{}   // what the migrations up to compatibleFrom create: a binary of that schema holds it
	collect := func(into map[string]bool, sts []string) {
		for _, st := range sts {
			if m := reCreateObject.FindStringSubmatch(st); m != nil {
				into[normName(m[2])] = true
			}
		}
	}
	if compatibleFrom >= 0 && compatibleFrom < len(earlier) {
		for _, e := range earlier[:compatibleFrom] {
			collect(known, splitStatements(e))
		}
		for _, e := range earlier[compatibleFrom:] {
			collect(created, splitStatements(e))
		}
	}
	collect(created, stmts)
	for name := range known {
		delete(created, name)
	}
	replaced := replacedForeignKeys(stmts, earlier)
	var out []Finding
	for _, st := range stmts {
		if why := rollingProblem(st, created, earlier, replaced); why != "" {
			out = append(out, Finding{Rule: "L-24", Object: fmt.Sprintf("migration %04d", version),
				Detail: fmt.Sprintf("declares compatible-from %d but %s: %s", compatibleFrom, why, firstWords(st))})
		}
	}
	return out
}

var (
	reCreateObject = regexp.MustCompile(`(?is)^CREATE\s+(?:OR\s+REPLACE\s+)?(?:UNLOGGED\s+|TEMP(?:ORARY)?\s+|MATERIALIZED\s+|UNIQUE\s+)*(TABLE|VIEW|INDEX|FUNCTION|TYPE|SEQUENCE)\s+(?:IF\s+NOT\s+EXISTS\s+)?([^\s(]+)`)
	reDrop         = regexp.MustCompile(`(?is)^DROP\s+(TABLE|VIEW|MATERIALIZED\s+VIEW|INDEX|FUNCTION|PROCEDURE|TYPE|DOMAIN|SEQUENCE|POLICY|TRIGGER|RULE|SCHEMA|EXTENSION)\s+(?:IF\s+EXISTS\s+)?(\S+?)(?:\s+ON\s+(\S+))?(?:\s|\(|;|$)`)
	reAlterTable   = regexp.MustCompile(`(?is)^ALTER\s+TABLE\s+(?:IF\s+EXISTS\s+)?(?:ONLY\s+)?(\S+)\s+(.*)$`)
	reTrigger      = regexp.MustCompile(`(?is)^CREATE\s+(?:OR\s+REPLACE\s+)?(?:CONSTRAINT\s+)?TRIGGER\s+\S+.*?\sON\s+(\S+)`)
	reFunction     = regexp.MustCompile(`(?is)^CREATE\s+OR\s+REPLACE\s+FUNCTION\s+(\S+?)\s*\((.*?)\)\s*(?:RETURNS|AS|LANGUAGE|$)`)
	reRevokeObject = regexp.MustCompile(`(?is)^REVOKE\s+.*?\sON\s+(?:TABLE\s+|FUNCTION\s+)?(\S+?)(?:\(|\s)`)
	reRows         = regexp.MustCompile(`(?is)^(?:DELETE\s+FROM\s+(?:ONLY\s+)?|UPDATE\s+(?:ONLY\s+)?|TRUNCATE\s+(?:TABLE\s+)?(?:ONLY\s+)?)(\S+)`)
)

// normName lowercases a possibly qualified, possibly quoted name and drops the schema and any argument list.
func normName(n string) string {
	n = strings.TrimSuffix(strings.TrimSpace(n), ";")
	if i := strings.IndexByte(n, '('); i >= 0 {
		n = n[:i]
	}
	n = strings.ToLower(strings.ReplaceAll(n, `"`, ""))
	return strings.TrimPrefix(n, schema+".")
}

func firstWords(st string) string {
	st = strings.Join(strings.Fields(st), " ")
	if len(st) > 80 {
		st = st[:80] + "..."
	}
	return st
}

var (
	reDropOneConstraint = regexp.MustCompile(`(?is)^ALTER\s+TABLE\s+(?:IF\s+EXISTS\s+)?(?:ONLY\s+)?(\S+)\s+DROP\s+CONSTRAINT\s+(\S+?)\s*;?$`)
	reAfterDelete       = regexp.MustCompile(`(?is)^CREATE\s+CONSTRAINT\s+TRIGGER\s+\S+\s+AFTER\s+(?:\S+\s+OR\s+)*DELETE\b`)
	reConstraintTrigger = regexp.MustCompile(`(?is)^CREATE\s+CONSTRAINT\s+TRIGGER\s+(\S+)\s+AFTER\s+.*?\sON\s+(\S+)`)
)

// replacedForeignKeys returns the foreign keys that the statements replace by constraint triggers, by name: a
// statement ALTER TABLE t DROP CONSTRAINT c where an earlier migration defined c as a FOREIGN KEY of t, a
// statement CREATE CONSTRAINT TRIGGER c AFTER ... ON t, and a statement CREATE CONSTRAINT TRIGGER c AFTER DELETE
// ... ON r, r being the table that the key referenced. The triggers hold the reference instead (the drop and the
// triggers commit together); that they refuse no row the key accepted is for the tests of the migration to show.
func replacedForeignKeys(stmts []string, earlier []string) map[string]bool {
	dropped, onTable, onDelete := map[string]string{}, map[string]bool{}, map[string]bool{}
	for _, st := range stmts {
		st = strings.Join(strings.Fields(st), " ")
		if m := reDropOneConstraint.FindStringSubmatch(st); m != nil {
			dropped[normName(m[2])] = normName(m[1])
		}
		if m := reConstraintTrigger.FindStringSubmatch(st); m != nil {
			onTable[normName(m[1])+"|"+normName(m[2])] = true
			if reAfterDelete.MatchString(st) {
				onDelete[normName(m[1])+"|"+normName(m[2])] = true
			}
		}
	}
	out := map[string]bool{}
	for name, table := range dropped {
		if !onTable[name+"|"+table] {
			continue
		}
		reKey := regexp.MustCompile(`(?is)CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?(?:pandokos\.)?` + regexp.QuoteMeta(table) +
			`\s*\(.*?\bCONSTRAINT\s+"?` + regexp.QuoteMeta(name) + `"?\s+FOREIGN\s+KEY\b[^;]*?\bREFERENCES\s+(\S+)`)
		reAdd := regexp.MustCompile(`(?is)ALTER\s+TABLE\s+(?:ONLY\s+)?(?:pandokos\.)?` + regexp.QuoteMeta(table) +
			`\s[^;]*?\bADD\s+CONSTRAINT\s+"?` + regexp.QuoteMeta(name) + `"?\s+FOREIGN\s+KEY\b[^;]*?\bREFERENCES\s+(\S+)`)
		for _, e := range earlier {
			e = stripComments(e)
			for _, re := range []*regexp.Regexp{reKey, reAdd} {
				if m := re.FindStringSubmatch(e); m != nil && onDelete[name+"|"+normName(m[1])] {
					out[name] = true
				}
			}
		}
	}
	return out
}

// rollingProblem says why a statement of a migration that claims to roll is not allowed, or "".
func rollingProblem(st string, created map[string]bool, earlier []string, replaced map[string]bool) string {
	st = strings.Join(strings.Fields(st), " ")
	up := strings.ToUpper(st)
	if m := reDropOneConstraint.FindStringSubmatch(st); m != nil && replaced[normName(m[2])] {
		return ""
	}
	if m := reConstraintTrigger.FindStringSubmatch(st); m != nil && replaced[normName(m[1])] {
		return ""
	}
	switch {
	case strings.HasPrefix(up, "REVOKE "):
		// A privilege of an object this migration creates (the default grant of EXECUTE to PUBLIC on a new
		// function) was never held by an older binary: the migration may take it back (sprint 8.3).
		if m := reRevokeObject.FindStringSubmatch(st); m != nil && created[normName(m[1])] {
			return ""
		}
		return "it revokes a privilege"
	case strings.HasPrefix(up, "DROP "):
		m := reDrop.FindStringSubmatch(st + " ")
		if m == nil {
			return "it drops an object"
		}
		target := normName(m[2])
		if m[3] != "" { // a policy or trigger: the table it is on
			target = normName(m[3])
		}
		if created[target] {
			return ""
		}
		return "it drops " + strings.ToLower(m[1]) + " " + normName(m[2])
	case reTrigger.MatchString(st):
		if created[normName(reTrigger.FindStringSubmatch(st)[1])] {
			return ""
		}
		if replacesTrigger(st, earlier) {
			return ""
		}
		return "it adds a trigger to an existing table"
	case strings.HasPrefix(up, "CREATE OR REPLACE FUNCTION"):
		m := reFunction.FindStringSubmatch(st)
		if m == nil {
			return "it replaces a function the lint cannot read"
		}
		name, args := normName(m[1]), normArgs(m[2])
		known, same := false, false
		re := regexp.MustCompile(`(?is)CREATE\s+(?:OR\s+REPLACE\s+)?FUNCTION\s+(\S+?)\s*\((.*?)\)\s*(?:RETURNS|AS|LANGUAGE|\z)`)
		for _, e := range earlier {
			for _, em := range re.FindAllStringSubmatch(stripComments(e), -1) {
				if normName(em[1]) == name {
					known = true
					same = same || normArgs(em[2]) == args
				}
			}
		}
		if known && !same {
			return "it replaces " + name + " with another signature"
		}
		return ""
	}
	if m := reRows.FindStringSubmatch(st); m != nil {
		if created[normName(m[1])] {
			return ""
		}
		return "it changes or removes rows of an existing table"
	}
	if m := reAlterTable.FindStringSubmatch(st); m != nil {
		if created[normName(m[1])] {
			return ""
		}
		actions := splitTopLevel(m[2])
		if widensCheck(actions, earlier) || widensReservedNames(actions, earlier) || formsEventTypes(actions) {
			return ""
		}
		for _, action := range actions {
			if why := alterProblem(strings.Join(strings.Fields(action), " ")); why != "" {
				return why
			}
		}
	}
	return ""
}

// reTriggerParts reads the name, the timing, the table, the level and the function of a CREATE [OR REPLACE]
// TRIGGER statement.
var reTriggerParts = regexp.MustCompile(`(?is)^CREATE\s+(OR\s+REPLACE\s+)?TRIGGER\s+(\S+)\s+(BEFORE|AFTER|INSTEAD\s+OF)\s+.*?\sON\s+(\S+)\s+FOR\s+EACH\s+(ROW|STATEMENT)\s+EXECUTE\s+(?:FUNCTION|PROCEDURE)\s+(\S+?)\s*\(`)

// replacesTrigger is the one change of a trigger that a rolling migration may make (L-24 as amended by sprint
// 13.1): CREATE OR REPLACE TRIGGER of a trigger that an earlier migration created, on the same table, with the
// same timing, level and function. Only the events and the columns it watches change; the check the function
// makes is the one a binary built for the earlier schema already meets.
func replacesTrigger(st string, earlier []string) bool {
	m := reTriggerParts.FindStringSubmatch(st)
	if m == nil || m[1] == "" {
		return false
	}
	key := func(m []string) string {
		return strings.ToLower(normName(m[2]) + "|" + strings.Join(strings.Fields(m[3]), " ") + "|" + normName(m[4]) + "|" + m[5] + "|" + normName(m[6]))
	}
	want := key(m)
	for _, e := range earlier {
		for _, es := range splitStatements(stripComments(e)) {
			if em := reTriggerParts.FindStringSubmatch(strings.Join(strings.Fields(es), " ")); em != nil && key(em) == want {
				return true
			}
		}
	}
	return false
}

var (
	reDropConstraint = regexp.MustCompile(`(?is)^DROP\s+CONSTRAINT\s+(\S+)$`)
	reAddCheckIn     = regexp.MustCompile(`(?is)^ADD\s+CONSTRAINT\s+(\S+)\s+CHECK\s*\(\s*(\w+)\s+IN\s*\((.*)\)\s*\)$`)
)

// widensCheck is the one change of an existing constraint that a rolling migration may make (L-24 as amended by
// sprint 13.1): the two actions DROP CONSTRAINT c, ADD CONSTRAINT c CHECK (col IN (...)) of one statement, where
// an earlier migration defined c as CHECK (col IN (...)) on the same column and the new list holds every value
// of the old one. The constraint is never absent, and a binary that wrote a value of the old list still can.
func widensCheck(actions []string, earlier []string) bool {
	if len(actions) != 2 {
		return false
	}
	drop := reDropConstraint.FindStringSubmatch(strings.Join(strings.Fields(actions[0]), " "))
	add := reAddCheckIn.FindStringSubmatch(strings.Join(strings.Fields(actions[1]), " "))
	if drop == nil || add == nil || normName(drop[1]) != normName(add[1]) {
		return false
	}
	reOld := regexp.MustCompile(`(?is)CONSTRAINT\s+"?` + regexp.QuoteMeta(normName(add[1])) + `"?\s+CHECK\s*\(\s*(\w+)\s+IN\s*\(([^)]*)\)\s*\)`)
	var oldCol, oldList string
	for _, e := range earlier { // the last definition is the one in force
		for _, m := range reOld.FindAllStringSubmatch(stripComments(e), -1) {
			oldCol, oldList = m[1], m[2]
		}
	}
	if oldCol == "" || !strings.EqualFold(oldCol, add[2]) {
		return false
	}
	have := map[string]bool{}
	for _, v := range splitTopLevel(add[3]) {
		have[strings.TrimSpace(v)] = true
	}
	for _, v := range splitTopLevel(oldList) {
		if !have[strings.TrimSpace(v)] {
			return false
		}
	}
	return true
}

var reAddEventTypes = regexp.MustCompile(`(?is)^ADD\s+CONSTRAINT\s+(\S+)\s+CHECK\s*\((.*)\)\s*;?$`)

// formsEventTypes is the change of the check of the event types of a destination that a rolling migration may
// make (L-24 as amended by sprint 15.3): the two actions DROP CONSTRAINT event_destination_event_types_valid,
// ADD CONSTRAINT of the same name, of one statement, where the new check keeps the bound of 16 names and holds
// no list. A binary of the earlier schema writes only names it knows, which have the form of a type.
func formsEventTypes(actions []string) bool {
	const name = "event_destination_event_types_valid"
	if len(actions) != 2 {
		return false
	}
	drop := reDropConstraint.FindStringSubmatch(strings.Join(strings.Fields(actions[0]), " "))
	add := reAddEventTypes.FindStringSubmatch(strings.Join(strings.Fields(actions[1]), " "))
	return drop != nil && add != nil && normName(drop[1]) == name && normName(add[1]) == name &&
		strings.Contains(add[2], "cardinality(event_types) <= 16") && !strings.Contains(add[2], "<@")
}

// reservedNameChecks are the checks of reserved names whose violation a binary of an earlier release reports as
// a client error: it answers the name as it answers those it knows.
var reservedNameChecks = map[string]bool{"tenant_role_name_not_builtin": true}

var (
	reAddCheckNotValid = regexp.MustCompile(`(?is)^ADD\s+CONSTRAINT\s+(\S+)\s+CHECK\s*\(\s*(\w+)\s+NOT\s+IN\s*\(([^()]*)\)(.*)\)\s*NOT\s+VALID\s*;?$`)
)

// widensReservedNames is the other change of an existing constraint that a rolling migration may make (L-24 as
// amended by sprint 15.1): the two actions DROP CONSTRAINT c, ADD CONSTRAINT c CHECK (col NOT IN (...) rest)
// NOT VALID of one statement, c being one of reservedNameChecks, where the last earlier definition of c has the
// same column and the same rest and the new list holds every value of its list. A binary of the earlier schema
// is refused only the new names, which it reports as a client error; no existing row is checked.
func widensReservedNames(actions []string, earlier []string) bool {
	if len(actions) != 2 {
		return false
	}
	drop := reDropConstraint.FindStringSubmatch(strings.Join(strings.Fields(actions[0]), " "))
	add := reAddCheckNotValid.FindStringSubmatch(strings.Join(strings.Fields(actions[1]), " "))
	if drop == nil || add == nil || normName(drop[1]) != normName(add[1]) || !reservedNameChecks[normName(add[1])] {
		return false
	}
	reOld := regexp.MustCompile(`(?is)CONSTRAINT\s+"?` + regexp.QuoteMeta(normName(add[1])) + `"?\s+CHECK\s*\(\s*(\w+)\s+NOT\s+IN\s*\(([^()]*)\)(.*)`)
	var oldCol, oldList, oldRest string
	for _, e := range earlier { // the last definition is the one in force
		for _, st := range splitStatements(stripComments(e)) {
			if m := reOld.FindStringSubmatch(strings.Join(strings.Fields(st), " ")); m != nil {
				oldCol, oldList, oldRest = m[1], m[2], checkRest(m[3])
			}
		}
	}
	if oldCol == "" || !strings.EqualFold(oldCol, add[2]) || oldRest != strings.TrimSpace(add[4]) {
		return false
	}
	have := map[string]bool{}
	for _, v := range splitTopLevel(add[3]) {
		have[strings.TrimSpace(v)] = true
	}
	for _, v := range splitTopLevel(oldList) {
		if !have[strings.TrimSpace(v)] {
			return false
		}
	}
	return true
}

// checkRest is what follows the list of a check up to the parenthesis that closes the check: s is the text of
// the statement after that list.
func checkRest(s string) string {
	depth, quoted := 0, false
	for i, r := range s {
		switch {
		case r == '\'':
			quoted = !quoted
		case quoted:
		case r == '(':
			depth++
		case r == ')':
			if depth == 0 {
				return strings.TrimSpace(s[:i])
			}
			depth--
		}
	}
	return strings.TrimSpace(s)
}

var (
	reAlterType  = regexp.MustCompile(`(?i)^ALTER (?:COLUMN )?\S+ (?:SET DATA )?TYPE\b`)
	reInlineRule = regexp.MustCompile(`(?i)\b(CHECK|UNIQUE|REFERENCES|PRIMARY KEY)\b`)
)

// alterProblem judges one action of an ALTER TABLE of an existing table.
func alterProblem(a string) string {
	up := strings.ToUpper(a)
	switch {
	case strings.HasPrefix(up, "RENAME "):
		return "it renames"
	case strings.HasPrefix(up, "DROP "):
		if strings.Contains(up, " NOT NULL") && strings.HasPrefix(up, "DROP NOT NULL") {
			return ""
		}
		return "it drops a column, constraint or default"
	case strings.Contains(up, " DROP DEFAULT"):
		return "it drops a default"
	case reAlterType.MatchString(a):
		return "it changes the type of a column"
	case strings.Contains(up, " SET NOT NULL"):
		return "it sets NOT NULL on a column"
	case strings.HasPrefix(up, "ADD COLUMN ") || (strings.HasPrefix(up, "ADD ") && !strings.HasPrefix(up, "ADD CONSTRAINT") && !strings.HasPrefix(up, "ADD CHECK") && !strings.HasPrefix(up, "ADD UNIQUE") && !strings.HasPrefix(up, "ADD FOREIGN") && !strings.HasPrefix(up, "ADD PRIMARY")):
		if strings.Contains(up, "NOT NULL") && !strings.Contains(up, "DEFAULT") {
			return "it adds a NOT NULL column without a default"
		}
		if reInlineRule.MatchString(a) {
			return "it adds a column with a CHECK, UNIQUE, PRIMARY KEY or REFERENCES constraint"
		}
	case strings.HasPrefix(up, "ADD "):
		if reInlineRule.MatchString(a) || strings.Contains(up, "FOREIGN KEY") {
			return "it adds a CHECK, UNIQUE, PRIMARY KEY or FOREIGN KEY constraint"
		}
	}
	return ""
}

// normArgs makes the argument list of a function comparable: lower case, one space, the schema and the
// defaults dropped.
func normArgs(a string) string {
	var out []string
	for _, p := range splitTopLevel(a) {
		p = strings.ToLower(strings.Join(strings.Fields(p), " "))
		if i := strings.Index(p, " default "); i >= 0 {
			p = p[:i]
		}
		if i := strings.Index(p, " = "); i >= 0 {
			p = p[:i]
		}
		out = append(out, strings.ReplaceAll(p, schema+".", ""))
	}
	return strings.Join(out, ",")
}

// splitTopLevel splits s at commas outside parentheses and quotes.
func splitTopLevel(s string) []string {
	var out []string
	depth, start := 0, 0
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '(':
			depth++
		case c == ')':
			depth--
		case c == ',' && depth == 0:
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

// stripComments removes -- and /* */ comments outside strings.
func stripComments(sql string) string {
	var b strings.Builder
	for i := 0; i < len(sql); i++ {
		switch {
		case sql[i] == '\'':
			j := i + 1
			for j < len(sql) && (sql[j] != '\'' || (j+1 < len(sql) && sql[j+1] == '\'')) {
				if sql[j] == '\'' {
					j++
				}
				j++
			}
			if j >= len(sql) {
				j = len(sql) - 1
			}
			b.WriteString(sql[i : j+1])
			i = j
		case strings.HasPrefix(sql[i:], "--"):
			for i < len(sql) && sql[i] != '\n' {
				i++
			}
			b.WriteByte('\n')
		case strings.HasPrefix(sql[i:], "/*"):
			end := strings.Index(sql[i+2:], "*/")
			if end < 0 {
				return b.String()
			}
			i += end + 3
			b.WriteByte(' ')
		default:
			b.WriteByte(sql[i])
		}
	}
	return b.String()
}

// splitStatements splits migration text at semicolons outside strings and dollar quotes, comments removed.
// A dollar-quoted body (a function) stays whole inside its statement.
func splitStatements(sql string) []string {
	sql = stripComments(sql)
	var out []string
	start := 0
	for i := 0; i < len(sql); i++ {
		switch sql[i] {
		case '\'':
			for i++; i < len(sql); i++ {
				if sql[i] == '\'' {
					if i+1 < len(sql) && sql[i+1] == '\'' {
						i++
						continue
					}
					break
				}
			}
		case '$':
			if m := reDollar.FindString(sql[i:]); m != "" {
				if end := strings.Index(sql[i+len(m):], m); end >= 0 {
					i += len(m) + end + len(m) - 1
				} else {
					i = len(sql)
				}
			}
		case ';':
			if st := strings.TrimSpace(sql[start:i]); st != "" {
				out = append(out, st)
			}
			start = i + 1
		}
	}
	if st := strings.TrimSpace(sql[start:]); st != "" {
		out = append(out, st)
	}
	return out
}

var reDollar = regexp.MustCompile(`^\$[A-Za-z_]*\$`)
