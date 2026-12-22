package migrations_test

// Migration 0034, the applications of an organization, the consent and the queue of revocations (sprint 15.3,
// sections 5.3 to 5.6 and 5.11): T-1761 to T-1766 (second half), T-1818, T-1822, T-1828 and T-1834.

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

const (
	applications = "pandokos.organization_oauth_application"
	consents     = "pandokos.connection_consent"
	revocations  = "pandokos.connection_revocation"
)

// appWorld is a database with an organization that has a key, an application with its secret, a tenant of the
// organization and a connection of the application; and a second organization with its own.
type appWorld struct {
	*renewingWorld
	org, otherOrg organization.ID
	other         tenant.ID // of the other organization
	app, otherApp string
}

func newAppWorld(t *testing.T) *appWorld {
	t.Helper()
	w := &appWorld{renewingWorld: &renewingWorld{d: dbtest.NewMigrated(t)}}
	w.org, w.otherOrg = dbtest.NewOrganization(t, w.d), dbtest.NewOrganization(t, w.d)
	w.d.SeedOrganizationKEK(t, w.org)
	w.d.SeedOrganizationKEK(t, w.otherOrg)
	w.tid, w.other = w.d.SeedOrganizationTenant(t, w.org, "apps-a"), w.d.SeedOrganizationTenant(t, w.otherOrg, "apps-b")
	w.app, w.otherApp = w.application(t, w.org, "crm-app"), w.application(t, w.otherOrg, "crm-app")
	w.conn = w.consented(t, w.tid, "crm", w.app)
	return w
}

// application inserts an application with the record of its secret.
func (w *appWorld) application(t *testing.T, org organization.ID, name string) string {
	t.Helper()
	var id string
	w.d.SuperQueryRow(t, `SELECT pandokos.uuid_v7()::text`, &id)
	w.must(t, `INSERT INTO pandokos.organization_secret (organization_id, id, purpose, sealed, key_version)
		VALUES ($1::uuid, $2::uuid, 'credential-broker/oauth-application', decode(repeat('00', 40), 'hex'), 1)`, org.String(), id)
	w.must(t, `INSERT INTO `+applications+` (organization_id, id, name, base_url, authorization_url, token_url, revocation_url, client_id, scopes)
		VALUES ($1::uuid, $2::uuid, $3, 'https://api.example.test', 'https://auth.example.test/authorize', 'https://auth.example.test/token',
		'https://auth.example.test/revoke', 'client-1', '{read}')`, org.String(), id, name)
	return id
}

const consentedSQL = `INSERT INTO pandokos.connection (tenant_id, name, scheme, application_id) VALUES ($1::uuid, $2, 'oauth2_authorization_code', $3::uuid) RETURNING id::text`

func (w *appWorld) consented(t *testing.T, tid tenant.ID, name, app string) string {
	t.Helper()
	var id string
	if err := w.d.Super(t).QueryRow(ctxOf(t), consentedSQL, tid.String(), name, app).Scan(&id); err != nil {
		t.Fatalf("a connection of the application: %v", err)
	}
	return id
}

const (
	appGrantSQL = `INSERT INTO pandokos.connection_grant (tenant_id, connection_id, settings_version, application_version, key_version,
		refresh_id, refresh_sealed, access_id, access_sealed, access_obtained_at, access_expires_at, consented_at)
		SELECT c.tenant_id, c.id, c.settings_version, a.version, 1, pandokos.uuid_v7(), '\x01'::bytea, pandokos.uuid_v7(), '\x02'::bytea, now(), now() + interval '1 hour', now()
		FROM pandokos.connection c JOIN ` + applications + ` a ON a.id = c.application_id WHERE c.id = $1::uuid`
	consentSQL = `INSERT INTO ` + consents + ` (tenant_id, connection_id, id, settings_version, application_version, state_hash, key_version,
		verifier_sealed, redirect_uri, return_url, expires_at)
		SELECT c.tenant_id, c.id, pandokos.uuid_v7(), c.settings_version, 1, sha256($2::text::bytea), 1, '\x03'::bytea,
		'https://broker.example.test/-/oauth/callback', 'https://app.example.test/back', now() + make_interval(secs => $3)
		FROM pandokos.connection c WHERE c.id = $1::uuid`
	revocationSQL = `INSERT INTO ` + revocations + ` (tenant_id, id, connection_id, connection_name, application_id, application_version,
		key_version, token_id, token_sealed, refresh) VALUES ($1::uuid, pandokos.uuid_v7(), $2::uuid, 'crm', $3::uuid, 1, 1, pandokos.uuid_v7(), '\x04'::bytea, true)`
)

// session runs statements as a role in the session of an organization, or of none, in a transaction rolled back.
func (w *appWorld) orgSession(t *testing.T, role string, org organization.ID, sql string, args ...any) (rows int64, err error) {
	t.Helper()
	ctx := ctxOf(t)
	tx, err := w.d.Connect(t, role).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('app.scope', 'organization', true), set_config('app.organization_id', $1, true)`, org.String()); err != nil {
		t.Fatal(err)
	}
	tag, err := tx.Exec(ctx, sql, args...)
	return tag.RowsAffected(), err
}

// commit runs one statement as a role in the session of the tenant (none when tid is zero) and commits it.
func (w *appWorld) commit(t *testing.T, role string, tid tenant.ID, scan []any, sql string, args ...any) error {
	t.Helper()
	ctx := ctxOf(t)
	tx, err := w.d.Connect(t, role).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if tid != (tenant.ID{}) {
		if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tid.String()); err != nil {
			t.Fatal(err)
		}
	}
	if scan != nil {
		err = tx.QueryRow(ctx, sql, args...).Scan(scan...)
	} else {
		_, err = tx.Exec(ctx, sql, args...)
	}
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (w *appWorld) count(t *testing.T, table, where string, args ...any) int {
	t.Helper()
	return w.d.Count(t, `SELECT count(*)::int FROM `+table+` WHERE `+where, args...)
}

// T-1761, second half: on a database at 33 that holds a client-credentials connection, migration 0034 applies with
// compatible-from 27 and a clean rolling lint; a connection names an application for its type only, has then no
// base address and is not private.
func TestMigration0034(t *testing.T) {
	t.Parallel()
	all, err := module.Migrations(composition.Declared())
	if err != nil {
		t.Fatal(err)
	}
	if len(all) < 34 {
		t.Fatalf("the binary has %d migrations, want 0034", len(all))
	}
	d := dbtest.New(t)
	d.MigrateTo(t, 33)
	w := &renewingWorld{d: d, tid: d.SeedTenant(t, "up34")}
	kept := w.connection(t, "kept", nil)
	res, err := migrate.Apply(ctxOf(t), d.Connect(t, "owner"), all[:34], "v-test")
	if err != nil || len(res.Applied) != 1 || res.Applied[0].Version != 34 {
		t.Fatalf("the upgrade: %+v %v", res, err)
	}
	var row string
	d.SuperQueryRow(t, `SELECT name || ':' || compatible_from FROM pandokos.schema_migration WHERE version = 34`, &row)
	if row != "oauth_applications:27" {
		t.Errorf("row 34 is %q", row)
	}
	var earlier []string
	for _, e := range all[:33] {
		earlier = append(earlier, e.SQL)
	}
	for _, f := range isolation.LintRollingMigration(34, all[33].CompatibleFrom, all[33].SQL, earlier) {
		t.Errorf("%s %s: %s", f.Rule, f.Object, f.Detail)
	}
	if n := w.d.Count(t, `SELECT count(*)::int FROM pandokos.connection WHERE id = $1::uuid AND application_id IS NULL AND base_url IS NOT NULL`, kept); n != 1 {
		t.Error("the connection that existed changed")
	}

	a := newAppWorld(t)
	for what, c := range map[string]struct{ set, constraint string }{
		"no application":   {"application_id = NULL", "connection_application_members"},
		"a base address":   {"base_url = 'https://api.example.test'", "connection_application_members"},
		"the private mark": {"private = true", "connection_application_members"},
	} {
		if state, got := sqlError(a.exec(t, `UPDATE pandokos.connection SET `+c.set+` WHERE id = $1::uuid`, a.conn)); state != stateCheck || got != c.constraint {
			t.Errorf("%s: %s %s, want %s", what, state, got, c.constraint)
		}
	}
	_, err = a.insert(t, "bearer-with-app", map[string]any{"scheme": "bearer", "token_url": nil, "client_id": nil, "client_auth": nil, "scopes": []string{}})
	if err != nil {
		t.Fatal(err)
	}
	if state, got := sqlError(a.exec(t, `UPDATE pandokos.connection SET application_id = $1::uuid WHERE name = 'bearer-with-app'`, a.app)); state != stateCheck || got != "connection_application_members" {
		t.Errorf("a bearer connection with an application: %s %s", state, got)
	}
	if state, got := sqlError(a.exec(t, `UPDATE pandokos.connection SET base_url = NULL WHERE name = 'bearer-with-app'`)); state != stateCheck || got != "connection_application_members" {
		t.Errorf("a bearer connection without a base address: %s %s", state, got)
	}
}

// T-1762, second half: naming another application grows the settings version and deletes the grant and the started
// consent, queueing no revocation.
func TestSettingsVersionOfApplication(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	second := w.application(t, w.org, "mail-app")
	w.must(t, appGrantSQL, w.conn)
	w.must(t, consentSQL, w.conn, "state", 600)
	version := func() int {
		return w.d.Count(t, `SELECT settings_version FROM pandokos.connection WHERE id = $1::uuid`, w.conn)
	}
	w.must(t, `UPDATE pandokos.connection SET description = 'd', enabled = false, application_id = application_id WHERE id = $1::uuid`, w.conn)
	if version() != 1 || w.grants(t, w.conn) != 1 || w.count(t, consents, "connection_id = $1::uuid", w.conn) != 1 {
		t.Error("a change that keeps the application discarded something")
	}
	w.must(t, `UPDATE pandokos.connection SET application_id = $2::uuid WHERE id = $1::uuid`, w.conn, second)
	if version() != 2 || w.grants(t, w.conn) != 0 || w.count(t, consents, "connection_id = $1::uuid", w.conn) != 0 {
		t.Error("another application kept the grant or the started consent")
	}
	if w.count(t, revocations, "true") != 0 {
		t.Error("a change of settings queued a revocation")
	}
}

// T-1763, second half: isolation per tenant and role of the started consents and the queue, their privileges by
// column, constraints, no row for a closed tenant, the cascade from the connection (which the queue survives).
func TestConsentTables(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	tid := w.tid.String()
	w.must(t, appGrantSQL, w.conn)
	w.must(t, consentSQL, w.conn, "state", 600)
	w.must(t, revocationSQL, tid, w.conn, w.app)

	allowed := map[string][]string{
		"admin": {`SELECT tenant_id, connection_id, id, settings_version, application_version, state_hash, key_version, redirect_uri, return_url, expires_at, created_at FROM ` + consents,
			`DELETE FROM ` + consents, `SELECT tenant_id, id, connection_id, application_id FROM ` + revocations, `DELETE FROM ` + revocations,
			`SELECT refresh_id, consented_at, application_version FROM pandokos.connection_grant`},
		"gateway": {`SELECT * FROM ` + revocations, `UPDATE ` + revocations + ` SET attempts = 1, next_at = now(), lease_until = NULL`, `DELETE FROM ` + revocations},
	}
	for role, statements := range allowed {
		for _, sql := range statements {
			if n, err := w.as(t, role, w.tid, sql); err != nil || n != 1 {
				t.Errorf("%s: %q: %d rows, %v", role, sql, n, err)
			}
			if n, err := w.as(t, role, w.other, sql); err != nil || n != 0 {
				t.Errorf("%s of another tenant: %q: %d rows, %v", role, sql, n, err)
			}
		}
	}
	for role, statements := range map[string][]string{
		"admin": {`SELECT verifier_sealed FROM ` + consents, `SELECT token_sealed FROM ` + revocations, `SELECT * FROM ` + revocations,
			`SELECT refresh_sealed FROM pandokos.connection_grant`, `UPDATE ` + revocations + ` SET attempts = 0`, `UPDATE ` + consents + ` SET expires_at = now()`},
		"gateway": {`SELECT * FROM ` + consents, `DELETE FROM ` + consents, `SELECT * FROM ` + applications},
		"worker":  {`SELECT * FROM ` + consents, `SELECT token_sealed FROM pandokos.connection_grant`},
	} {
		for _, sql := range statements {
			_, err := w.as(t, role, w.tid, sql)
			if state, _ := sqlError(err); state != stateDenied {
				t.Errorf("%s: %q gave %v, want insufficient privilege", role, sql, err)
			}
		}
	}

	for _, c := range []struct{ table, set, constraint string }{
		{consents, "state_hash = '\\x00'", ""},
		{consents, "return_url = 'https://x.example.test/' || repeat('a', 2048)", ""},
		{revocations, "attempts = 4", ""},
		{revocations, "attempts = -1", ""},
		{"pandokos.connection_grant", "refresh_sealed = NULL", "connection_grant_refresh"},
		{"pandokos.connection_grant", "key_version = NULL", "connection_grant_key"},
	} {
		state, constraint := sqlError(w.exec(t, `UPDATE `+c.table+` SET `+c.set))
		if state != stateCheck || c.constraint != "" && constraint != c.constraint {
			t.Errorf("%s SET %s: %s %s", c.table, c.set, state, constraint)
		}
	}
	for _, class := range []string{"invalid_grant", "expired"} {
		w.must(t, `UPDATE pandokos.connection_grant SET failure = $2, failed_at = now() WHERE connection_id = $1::uuid`, w.conn, class)
	}
	w.must(t, `UPDATE pandokos.connection_grant SET access_id = NULL, access_sealed = NULL, access_obtained_at = NULL, access_expires_at = NULL`) // the refresh token keeps the key version
	second := w.consented(t, w.tid, "second", w.app)
	if state, _ := sqlError(w.exec(t, consentSQL, second, "state", 600)); state != stateUnique {
		t.Errorf("a state hash twice: %s", state)
	}
	w.must(t, `DELETE FROM pandokos.connection WHERE id = $1::uuid`, w.conn)
	if w.grants(t, w.conn) != 0 || w.count(t, consents, "true") != 0 || w.count(t, revocations, "true") != 1 {
		t.Error("the cascade: grant and consent go with the connection, the queued revocation stays")
	}
	w.d.BeginDeletion(t, w.tid)
	for _, sql := range []string{consentSQL, revocationSQL} {
		args := []any{second, "other", 600}
		if sql == revocationSQL {
			args = []any{tid, second, w.app}
		}
		if state, constraint := sqlError(w.exec(t, sql, args...)); state != stateRestrict || constraint != "tenant_open" {
			t.Errorf("a row for a tenant being deleted: %s %s, want tenant_open", state, constraint)
		}
	}
}

// T-1764: the take returns the row once and deletes it, nothing for another hash, says expired and tenant not
// active; it runs without a session and for the gateway role only.
func TestConsentTake(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	w.must(t, consentSQL, w.conn, "state", 600)
	expired := w.consented(t, w.tid, "expired", w.app)
	w.must(t, consentSQL, expired, "old", -1)
	const take = `SELECT tenant_id::text, connection_id::text, settings_version, application_version, key_version, verifier_sealed, redirect_uri, return_url, expired, tenant_active
		FROM pandokos.connection_consent_take(sha256($1::text::bytea))`
	type row struct {
		tid, conn, redirect, ret   string
		settings, application, key int
		sealed                     []byte
		expired, active            bool
	}
	get := func(state string) (r row, err error) {
		err = w.commit(t, "gateway", tenant.ID{}, []any{&r.tid, &r.conn, &r.settings, &r.application, &r.key, &r.sealed, &r.redirect, &r.ret, &r.expired, &r.active}, take, state)
		return r, err
	}
	if _, err := get("unknown"); err == nil {
		t.Error("another hash returned a row")
	}
	if _, err := w.as(t, "admin", w.tid, take, "state"); err == nil {
		t.Error("the administration took a consent")
	} else if state, _ := sqlError(err); state != stateDenied {
		t.Errorf("admin: %v", err)
	}
	r, err := get("state")
	if err != nil || r.tid != w.tid.String() || r.conn != w.conn || r.settings != 1 || r.application != 1 || r.key != 1 || r.expired || !r.active ||
		r.redirect != "https://broker.example.test/-/oauth/callback" || r.ret != "https://app.example.test/back" || len(r.sealed) != 1 {
		t.Errorf("the row %+v, %v", r, err)
	}
	if _, err := get("state"); err == nil {
		t.Error("a state was taken twice")
	}
	if r, err := get("old"); err != nil || !r.expired {
		t.Errorf("an expired consent: %+v %v", r, err)
	}
	w.must(t, consentSQL, w.conn, "frozen", 600)
	w.must(t, `UPDATE pandokos.tenant SET state = 'suspended' WHERE id = $1::uuid`, w.tid.String())
	if r, err := get("frozen"); err != nil || r.active {
		t.Errorf("a suspended tenant: %+v %v", r, err)
	}
	if err := w.commit(t, "gateway", tenant.ID{}, nil, `SELECT * FROM pandokos.connection_consent_take('\x01')`); err == nil {
		t.Error("a hash that is not 32 bytes was taken")
	}
}

// T-1765: one audit row of the session's tenant, actor anonymous, the name read from the connection; an unknown
// outcome, a malformed request ID and a connection of another tenant are refused; the chain verifies.
func TestConsentRecord(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	request := strings.Repeat("a", 32)
	record := func(tid tenant.ID, conn, rid, outcome, scope string) error {
		return w.commit(t, "gateway", tid, nil, `SELECT pandokos.connection_consent_record($1::uuid, $2, $3, true, $4)`, conn, rid, outcome, scope)
	}
	for what, err := range map[string]error{
		"an unknown outcome":             record(w.tid, w.conn, request, "surprise", ""),
		"a malformed request ID":         record(w.tid, w.conn, "not an id", "connected", ""),
		"a connection of another tenant": record(w.other, w.conn, request, "connected", ""),
		"a long scope":                   record(w.tid, w.conn, request, "connected", strings.Repeat("s", 16385)),
	} {
		if err == nil {
			t.Errorf("%s was recorded", what)
		}
	}
	for _, outcome := range []string{"connected", "denied", "provider_error", "expired", "connection_changed", "exchange_failed", "unavailable"} {
		if err := record(w.tid, w.conn, request, outcome, "read write"); err != nil {
			t.Fatalf("%s: %v", outcome, err)
		}
	}
	var n int
	w.d.SuperQueryRow(t, `SELECT count(*)::int FROM pandokos.audit_event WHERE tenant_id = $1::uuid AND action = 'connection_consent.complete'
		AND actor_type = 'anonymous' AND resource_type = 'connection' AND resource_id = $2 AND request_id = $3 AND detail->>'name' = 'crm'
		AND (outcome = 'success') = (detail->>'outcome' = 'connected')`, &n, w.tid.String(), w.conn, request)
	if n != 7 {
		t.Errorf("%d audit rows with the members wanted, want 7", n)
	}
	var detail string
	w.d.SuperQueryRow(t, `SELECT detail::text FROM pandokos.audit_event WHERE tenant_id = $1::uuid AND detail->>'outcome' = 'connected'`, &detail, w.tid.String())
	var members map[string]any
	if err := json.Unmarshal([]byte(detail), &members); err != nil || members["renewable"] != true || members["scopes"] == nil {
		t.Errorf("the detail of a success: %s", detail)
	}
	if res, _ := w.d.VerifyAuditChain(t, "tenant:"+w.tid.String()); len(res.Breaks) != 0 {
		t.Errorf("the chain: %+v", res.Breaks)
	}
}

// T-1766, second half: invalid_grant and expired of a connection of an application write an event with the
// application's name and consent_required; the other two reasons without it.
func TestApplicationRenewalFailedEvent(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	w.must(t, appGrantSQL, w.conn)
	typ := renewalFailedType(t)
	var schema map[string]any
	if typ == nil || json.Unmarshal(typ.Schema, &schema) != nil {
		t.Fatal("no schema of the event")
	}
	steps := []struct {
		class   string
		consent bool
	}{{"invalid_grant", true}, {"invalid_client", false}, {"expired", true}, {"refused", false}}
	for i, s := range steps {
		w.must(t, `UPDATE pandokos.connection_grant SET failure = $2, failed_at = now() WHERE connection_id = $1::uuid`, w.conn, s.class)
		events := w.d.OutboxEvents(t, w.tid)
		if len(events) != i+1 {
			t.Fatalf("%s: %d events, want %d", s.class, len(events), i+1)
		}
		var data map[string]any
		if err := json.Unmarshal(events[i].Data, &data); err != nil {
			t.Fatal(err)
		}
		if data["grant"] != "authorization_code" || data["application"] != "crm-app" || data["reason"] != s.class || data["consent_required"] != s.consent ||
			data["connection_name"] != "crm" || len(data) != 7 {
			t.Errorf("%s: %s", s.class, events[i].Data)
		}
		envelope := map[string]any{"specversion": "1.0", "id": events[i].ID, "source": "test", "type": events[i].Type, "subject": events[i].Subject,
			"time": "2026-01-01T00:00:00Z", "datacontenttype": "application/json", "tenantid": w.tid.String(), "sequence": strconv.Itoa(i + 1), "data": data}
		if err := conforms(schema, envelope); err != nil {
			t.Errorf("%s does not validate: %v", s.class, err)
		}
	}
}

// T-1818: the application's table: constraints, isolation in the organization scope, privileges by column; version
// grows with the six members and nothing else; no role sets it; client_refused_at changes only through
// oauth_application_client.
func TestApplicationTable(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	version := func() int { return w.d.Count(t, `SELECT version FROM `+applications+` WHERE id = $1::uuid`, w.app) }
	for _, set := range []string{"base_url = 'https://other.example.test'", "authorization_url = 'https://auth.example.test/a2'", "token_url = 'https://auth.example.test/t2'",
		"revocation_url = NULL", "client_id = 'client-2'", "scopes = '{read,write}'"} {
		before := version()
		w.must(t, `UPDATE `+applications+` SET `+set+` WHERE id = $1::uuid`, w.app)
		if version() != before+1 {
			t.Errorf("%s: version %d, want %d", set, version(), before+1)
		}
	}
	for _, set := range []string{"client_auth = 'post'", "authorization_params = '{\"a\":\"b\"}'", "description = 'd'", "enabled = false",
		"base_url = base_url", "version = 90", "client_refused_at = now()"} {
		before := version()
		w.must(t, `UPDATE `+applications+` SET `+set+` WHERE id = $1::uuid`, w.app)
		if version() != before {
			t.Errorf("%s: version %d, want %d", set, version(), before)
		}
	}
	if w.count(t, applications, "client_refused_at IS NOT NULL") != 0 {
		t.Error("an update set client_refused_at")
	}
	for _, set := range []string{"name = 'other'", "id = gen_random_uuid()"} {
		if err := w.exec(t, `UPDATE `+applications+` SET `+set+` WHERE id = $1::uuid`, w.app); err == nil {
			t.Errorf("%s was accepted", set)
		}
	}
	for _, set := range []string{"base_url = 'http://api.example.test'", "token_url = 'http://auth.example.test'", "revocation_url = 'https://a.example.test/?q'",
		"authorization_url = 'https://u@auth.example.test'", "client_auth = 'none'", "client_id = ''", "scopes = array_fill('a'::text, ARRAY[65])",
		"authorization_params = '[]'", "name = 'Bad Name'", "description = repeat('d', 501)"} {
		if state, _ := sqlError(w.exec(t, `UPDATE `+applications+` SET `+set+` WHERE id = $1::uuid`, w.app)); state != stateCheck {
			t.Errorf("%s: %s, want a check violation", set, state)
		}
	}
	for _, sql := range []string{`SELECT * FROM ` + applications, `UPDATE ` + applications + ` SET description = 'x'`, `DELETE FROM ` + applications + ` WHERE false`} {
		if _, err := w.orgSession(t, "admin", w.org, sql); err != nil {
			t.Errorf("admin: %q: %v", sql, err)
		}
	}
	if n, err := w.orgSession(t, "admin", w.org, `SELECT * FROM `+applications); err != nil || n != 1 {
		t.Errorf("an organization sees %d applications, %v; want its own", n, err)
	}
	for _, c := range []struct{ role, sql string }{
		{"admin", `UPDATE ` + applications + ` SET version = 9`}, {"admin", `UPDATE ` + applications + ` SET client_refused_at = NULL`},
		{"gateway", `SELECT * FROM ` + applications}, {"gateway", `UPDATE ` + applications + ` SET enabled = true`},
		{"worker", `UPDATE ` + applications + ` SET enabled = true`},
	} {
		_, err := w.orgSession(t, c.role, w.org, c.sql)
		if state, _ := sqlError(err); state != stateDenied {
			t.Errorf("%s: %q gave %v, want insufficient privilege", c.role, c.sql, err)
		}
	}
	mark := func(tid tenant.ID, refused bool) {
		if err := w.commit(t, "gateway", tid, nil, `SELECT pandokos.oauth_application_client($1::uuid, $2)`, w.app, refused); err != nil {
			t.Fatalf("oauth_application_client: %v", err)
		}
	}
	at := func() (s string) {
		w.d.SuperQueryRow(t, `SELECT COALESCE(client_refused_at::text, '') FROM `+applications+` WHERE id = $1::uuid`, &s, w.app)
		return s
	}
	before := version()
	mark(w.other, true)
	if at() != "" {
		t.Error("a tenant of another organization marked the application")
	}
	mark(w.tid, true)
	first := at()
	mark(w.tid, true)
	if first == "" || at() != first || version() != before {
		t.Errorf("the mark: %q then %q, version %d", first, at(), version())
	}
	mark(w.tid, false)
	if at() != "" {
		t.Error("the mark was not cleared")
	}
}

// T-1822: in a tenant's session the two functions give the applications of its organization only and the table
// nothing; a connection naming another organization's application is refused; an organization's session reads no
// connection, grant, consent or revocation.
func TestApplicationFromATenant(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	w.must(t, appGrantSQL, w.conn)
	for _, c := range []struct {
		role, sql string
		args      []any
		rows      int64
		tid       tenant.ID
	}{
		{"admin", `SELECT * FROM pandokos.tenant_oauth_applications()`, nil, 1, w.tid},
		{"admin", `SELECT * FROM pandokos.tenant_oauth_application($1::uuid)`, []any{w.app}, 1, w.tid},
		{"gateway", `SELECT * FROM pandokos.tenant_oauth_application($1::uuid)`, []any{w.app}, 1, w.tid},
		{"admin", `SELECT * FROM pandokos.tenant_oauth_application($1::uuid)`, []any{w.otherApp}, 0, w.tid},
		{"gateway", `SELECT * FROM pandokos.tenant_oauth_application($1::uuid)`, []any{w.app}, 0, w.other},
	} {
		if n, err := w.as(t, c.role, c.tid, c.sql, c.args...); err != nil || n != c.rows {
			t.Errorf("%s: %q: %d rows, %v; want %d", c.role, c.sql, n, err, c.rows)
		}
	}
	for _, c := range []struct{ role, sql string }{{"gateway", `SELECT * FROM pandokos.tenant_oauth_applications()`}, {"worker", `SELECT * FROM pandokos.tenant_oauth_applications()`}} {
		_, err := w.as(t, c.role, w.tid, c.sql)
		if state, _ := sqlError(err); state != stateDenied {
			t.Errorf("%s: %q gave %v", c.role, c.sql, err)
		}
	}
	for _, role := range []string{"admin", "gateway"} {
		if err := w.commit(t, role, tenant.ID{}, nil, `SELECT * FROM pandokos.tenant_oauth_application($1::uuid)`, w.app); err == nil {
			t.Errorf("%s without a tenant's session read an application", role)
		}
	}
	if n, err := w.as(t, "admin", w.tid, `SELECT * FROM `+applications); err == nil && n != 0 {
		t.Error("a tenant's session reads the table")
	}
	_, err := w.as(t, "admin", w.tid, `INSERT INTO pandokos.connection (tenant_id, name, scheme, application_id) VALUES (pandokos.current_tenant_id(), 'x', 'oauth2_authorization_code', $1::uuid)`, w.otherApp)
	if state, constraint := sqlError(err); state != stateCheck || constraint != "connection_application_unknown" {
		t.Errorf("inserted with another organization's application: %v", err)
	}
	_, err = w.as(t, "admin", w.tid, `UPDATE pandokos.connection SET application_id = $2::uuid WHERE id = $1::uuid`, w.conn, w.otherApp)
	if state, constraint := sqlError(err); state != stateCheck || constraint != "connection_application_unknown" {
		t.Errorf("updated to another organization's application: %v", err)
	}
	for _, table := range []string{"pandokos.connection", "pandokos.connection_grant", consents, revocations} {
		column := "tenant_id"
		if n, err := w.orgSession(t, "admin", w.org, `SELECT `+column+` FROM `+table); err == nil && n != 0 {
			t.Errorf("an organization's session reads %d rows of %s", n, table)
		}
	}
}

// T-1828: in one transaction the grant and the started consent are gone and one row of the queue holds the sealed
// refresh token under its record (the access token without one); without a revocation address, or with nothing to
// revoke, nothing is queued; a connection with neither, or of no application, gives NULL.
func TestGrantRevoke(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	revoke := func(conn string) (out string) {
		t.Helper()
		var got *string
		if err := w.commit(t, "admin", w.tid, []any{&got}, `SELECT pandokos.connection_grant_revoke($1::uuid)`, conn); err != nil {
			t.Fatalf("connection_grant_revoke: %v", err)
		}
		if got == nil {
			return "NULL"
		}
		return *got
	}
	queued := func(token, record string, refresh bool) {
		t.Helper()
		if n := w.count(t, revocations, "connection_id = $1::uuid AND connection_name = 'crm' AND application_id = $2::uuid AND application_version = 1 AND encode(token_sealed, 'hex') = $3 AND token_id::text = $4 AND refresh = $5 AND attempts = 0",
			w.conn, w.app, token, record, refresh); n != 1 {
			t.Errorf("the queued row (refresh %v) is not the token under its record", refresh)
		}
		w.must(t, `DELETE FROM `+revocations)
	}
	record := func(column string) (s string) {
		w.d.SuperQueryRow(t, `SELECT `+column+`::text FROM pandokos.connection_grant WHERE connection_id = $1::uuid`, &s, w.conn)
		return s
	}
	gone := func(what string) {
		t.Helper()
		if w.grants(t, w.conn) != 0 || w.count(t, consents, "connection_id = $1::uuid", w.conn) != 0 {
			t.Errorf("%s: the grant or the started consent stayed", what)
		}
	}
	w.must(t, appGrantSQL, w.conn)
	w.must(t, consentSQL, w.conn, "s", 600)
	id := record("refresh_id")
	if got := revoke(w.conn); got != "queued" {
		t.Errorf("with a refresh token: %s", got)
	}
	gone("queued")
	queued("01", id, true)

	w.must(t, appGrantSQL, w.conn)
	w.must(t, `UPDATE pandokos.connection_grant SET refresh_id = NULL, refresh_sealed = NULL`)
	id = record("access_id")
	if got := revoke(w.conn); got != "queued" {
		t.Errorf("with an access token only: %s", got)
	}
	queued("02", id, false)

	w.must(t, consentSQL, w.conn, "s2", 600)
	if got := revoke(w.conn); got != "nothing_to_revoke" {
		t.Errorf("a started consent alone: %s", got)
	}
	gone("nothing to revoke")
	w.must(t, appGrantSQL, w.conn)
	w.must(t, `UPDATE pandokos.connection_grant SET application_version = 0`)
	if got := revoke(w.conn); got != "nothing_to_revoke" {
		t.Errorf("a grant of another version: %s", got)
	}
	w.must(t, `UPDATE `+applications+` SET revocation_url = NULL WHERE id = $1::uuid`, w.app)
	w.must(t, appGrantSQL, w.conn)
	if got := revoke(w.conn); got != "not_configured" {
		t.Errorf("without a revocation address: %s", got)
	}
	gone("not configured")
	if got := revoke(w.conn); got != "NULL" {
		t.Errorf("with neither: %s", got)
	}
	bearer := w.create(t)
	w.must(t, grantSQL, w.tid.String(), bearer)
	if got := revoke(bearer); got != "NULL" || w.grants(t, bearer) != 1 {
		t.Errorf("a connection of no application: %s", got)
	}
	if w.count(t, revocations, "true") != 0 {
		t.Error("something else was queued")
	}
}

// create inserts a client-credentials connection of the tenant.
func (w *appWorld) create(t *testing.T) string {
	t.Helper()
	return w.connection(t, "cc", nil)
}

// T-1834: the worker's job deletes queued revocations older than fifteen minutes whatever the state of their
// tenant, without an audit row, and grants of another version of their application; for the worker only.
func TestConnectionHygiene(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	suspended := w.d.SeedOrganizationTenant(t, w.org, "apps-frozen")
	frozenConn := w.consented(t, suspended, "crm", w.app)
	w.must(t, revocationSQL, w.tid.String(), w.conn, w.app)
	w.must(t, revocationSQL, suspended.String(), frozenConn, w.app)
	w.must(t, `UPDATE `+revocations+` SET created_at = now() - interval '16 minutes'`)
	w.must(t, revocationSQL, w.tid.String(), w.conn, w.app)
	w.must(t, `UPDATE `+revocations+` SET created_at = now() - interval '14 minutes' WHERE created_at > now() - interval '1 minute'`)
	w.must(t, appGrantSQL, w.conn)
	w.must(t, appGrantSQL, frozenConn)
	w.must(t, `UPDATE pandokos.connection_grant SET application_version = 0 WHERE connection_id = $1::uuid`, frozenConn)
	w.must(t, `UPDATE pandokos.tenant SET state = 'suspended' WHERE id = $1::uuid`, suspended.String())
	for _, role := range []string{"admin", "gateway"} {
		_, err := w.as(t, role, w.tid, `SELECT * FROM pandokos.connection_hygiene()`)
		if state, _ := sqlError(err); state != stateDenied {
			t.Errorf("%s: %v", role, err)
		}
	}
	audits := w.d.Count(t, `SELECT count(*)::int FROM pandokos.audit_event`)
	var deleted []int64
	var r, g int64
	if err := w.commit(t, "worker", tenant.ID{}, []any{&r, &g}, `SELECT revocations, grants FROM pandokos.connection_hygiene()`); err != nil {
		t.Fatal(err)
	}
	deleted = []int64{r, g}
	if !slices.Equal(deleted, []int64{2, 1}) || w.count(t, revocations, "true") != 1 || w.grants(t, w.conn) != 1 || w.grants(t, frozenConn) != 0 {
		t.Errorf("deleted %v", deleted)
	}
	if w.d.Count(t, `SELECT count(*)::int FROM pandokos.audit_event`) != audits {
		t.Error("the job wrote an audit row")
	}
}

// T-1816: the erasure of an organization whose tenants had connections naming its applications removes its secrets
// and its applications before its keys; another organization's are untouched.
func TestEraseOrganizationWithApplications(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	w.must(t, `DELETE FROM pandokos.connection WHERE tenant_id = $1::uuid`, w.tid.String()) // the deleter's work
	w.d.CompleteDeletion(t, w.tid)
	w.d.RequestOrganizationDeletion(t, w.org)
	w.d.EraseOrganization(t, w.org)
	for _, table := range []string{"pandokos.organization_secret", applications} {
		if n := w.count(t, table, "organization_id = $1::uuid", w.org.String()); n != 0 {
			t.Errorf("%d rows of %s survive the erasure", n, table)
		}
		if n := w.count(t, table, "organization_id = $1::uuid", w.otherOrg.String()); n != 1 {
			t.Errorf("another organization has %d rows of %s", n, table)
		}
	}
}
