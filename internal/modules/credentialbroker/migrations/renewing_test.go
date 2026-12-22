package migrations_test

// Migration 0032, what the broker obtains for a connection (sprint 15.3, section 5.4): T-1761, T-1762, T-1763 and
// T-1766.

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/outbox"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

const (
	stateDenied        = "42501"
	stateCheck         = "23514"
	stateUnique        = "23505"
	stateRestrict      = "23001"
	stateSerialization = "40001"
)

func ctxOf(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	return c
}

// sqlError returns the SQLSTATE and the constraint of a database error, empty for none. By method and by name, so
// that the test does not import the driver (only the store may, T-R10).
func sqlError(err error) (state, constraint string) {
	var pe interface {
		error
		SQLState() string
	}
	if errors.As(err, &pe) {
		return pe.SQLState(), reflect.ValueOf(pe).Elem().FieldByName("ConstraintName").String()
	}
	return "", ""
}

// renewingWorld is a migrated database with a tenant and one client-credentials connection.
type renewingWorld struct {
	d    *dbtest.Database
	tid  tenant.ID
	conn string
}

func newRenewingWorld(t *testing.T) *renewingWorld {
	t.Helper()
	w := &renewingWorld{d: dbtest.NewMigrated(t)}
	w.tid = w.d.SeedTenant(t, "renewing-a")
	w.conn = w.connection(t, "crm", nil)
	return w
}

// columns are the members of a client-credentials connection, with those of change over them.
func columns(name string, change map[string]any) map[string]any {
	c := map[string]any{"name": name, "base_url": "https://api.example.test", "private": false, "scheme": "oauth2_client_credentials",
		"token_url": "https://auth.example.test/token", "client_id": "client-1", "client_auth": "basic", "scopes": []string{"read"}}
	for k, v := range change {
		c[k] = v
	}
	return c
}

func (w *renewingWorld) insert(t *testing.T, name string, change map[string]any) (string, error) {
	t.Helper()
	c := columns(name, change)
	var id string
	err := w.d.Super(t).QueryRow(ctxOf(t), `INSERT INTO pandokos.connection (tenant_id, name, base_url, private, scheme, token_url, client_id, client_auth, scopes, header_name)
		VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8, COALESCE($9::text[], '{}'), $10) RETURNING id::text`, w.tid.String(), c["name"], c["base_url"], c["private"],
		c["scheme"], c["token_url"], c["client_id"], c["client_auth"], c["scopes"], c["header_name"]).Scan(&id)
	return id, err
}

func (w *renewingWorld) connection(t *testing.T, name string, change map[string]any) string {
	t.Helper()
	id, err := w.insert(t, name, change)
	if err != nil {
		t.Fatalf("insert the connection %s: %v", name, err)
	}
	return id
}

func (w *renewingWorld) exec(t *testing.T, sql string, args ...any) error {
	t.Helper()
	_, err := w.d.Super(t).Exec(ctxOf(t), sql, args...)
	return err
}

func (w *renewingWorld) must(t *testing.T, sql string, args ...any) {
	t.Helper()
	if err := w.exec(t, sql, args...); err != nil {
		t.Fatalf("%v\n%s", err, sql)
	}
}

const (
	grantSQL = `INSERT INTO pandokos.connection_grant (tenant_id, connection_id, settings_version, key_version, access_id, access_sealed, access_obtained_at, access_expires_at)
		VALUES ($1::uuid, $2::uuid, 1, 1, pandokos.uuid_v7(), '\x00'::bytea, now(), now() + interval '1 hour')`
	storedSQL = `INSERT INTO pandokos.connection_credential (tenant_id, id, connection_id, key_version, sealed, fingerprint)
		VALUES ($1::uuid, pandokos.uuid_v7(), $2::uuid, 1, decode(repeat('00', 61), 'hex'), repeat('a', 32))`
)

func (w *renewingWorld) grants(t *testing.T, conn string) int {
	t.Helper()
	return w.d.Count(t, `SELECT count(*)::int FROM pandokos.connection_grant WHERE connection_id = $1::uuid`, conn)
}

// as runs sql as the role in the session of the tenant, in a transaction that is rolled back.
func (w *renewingWorld) as(t *testing.T, role string, tid tenant.ID, sql string, args ...any) (rows int64, err error) {
	t.Helper()
	ctx := ctxOf(t)
	tx, err := w.d.Connect(t, role).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.tenant_id', $1, true)`, tid.String()); err != nil {
		t.Fatal(err)
	}
	tag, err := tx.Exec(ctx, sql, args...)
	return tag.RowsAffected(), err
}

// T-1761: on a database at 31 that holds a connection, migration 0032 adds the columns of the client-credentials
// type and their constraints, declares compatible-from 27 with no finding of the rolling lint, and lets the
// administration role write the new members.
func TestMigration0032(t *testing.T) {
	t.Parallel()
	all, err := module.Migrations(composition.Declared())
	if err != nil {
		t.Fatal(err)
	}
	if len(all) < 32 {
		t.Fatalf("the binary has %d migrations, want 0032", len(all))
	}
	d := dbtest.New(t)
	d.MigrateTo(t, 31)
	old := d.SeedTenant(t, "up32-tenant")
	ctx := ctxOf(t)
	var kept string
	if err := d.Super(t).QueryRow(ctx, `INSERT INTO pandokos.connection (tenant_id, name, base_url, scheme) VALUES ($1::uuid, 'kept', 'https://api.example.test', 'bearer') RETURNING id::text`, old.String()).Scan(&kept); err != nil {
		t.Fatal(err)
	}
	res, err := migrate.Apply(ctx, d.Connect(t, "owner"), all[:32], "v-test")
	if err != nil || len(res.Applied) != 1 || res.Applied[0].Version != 32 {
		t.Fatalf("the upgrade: %+v %v", res, err)
	}
	var row string
	if err := d.Super(t).QueryRow(ctx, `SELECT name || ':' || compatible_from FROM pandokos.schema_migration WHERE version = 32`).Scan(&row); err != nil || row != "renewing_credentials:27" {
		t.Errorf("row 32 is %q, %v; want renewing_credentials:27", row, err)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.connection WHERE id = $1::uuid AND settings_version = 1 AND scopes = '{}' AND token_url IS NULL`, kept); n != 1 {
		t.Error("the connection that existed did not take the defaults")
	}
	var earlier []string
	for _, e := range all[:31] {
		earlier = append(earlier, e.SQL)
	}
	for _, f := range isolation.LintRollingMigration(32, all[31].CompatibleFrom, all[31].SQL, earlier) {
		t.Errorf("%s %s: %s", f.Rule, f.Object, f.Detail)
	}

	w := &renewingWorld{d: d, tid: old}
	accepted := func(what, name string, change map[string]any) {
		t.Helper()
		if _, err := w.insert(t, name, change); err != nil {
			t.Errorf("%s: %v", what, err)
		}
	}
	refused := func(what, constraint string, change map[string]any) {
		t.Helper()
		_, err := w.insert(t, "refused", change)
		if state, got := sqlError(err); state != stateCheck || got != constraint {
			t.Errorf("%s: %v, want the constraint %s", what, err, constraint)
		}
	}
	many := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = "s" + strconv.Itoa(i)
		}
		return out
	}
	accepted("a plain client-credentials connection", "cc", nil)
	accepted("post, no scope", "cc-post", map[string]any{"client_auth": "post", "scopes": []string{}})
	accepted("64 scopes", "cc-scopes", map[string]any{"scopes": many(64)})
	accepted("a private http token address", "cc-private", map[string]any{"private": true, "token_url": "http://auth.example.test/token"})
	for what, url := range map[string]string{
		"http that is not private": "http://auth.example.test/token", "a query": "https://auth.example.test/token?a=1",
		"a fragment": "https://auth.example.test/token#a", "user information": "https://u@auth.example.test/token",
		"a space": "https://auth.example.test/a b", "no scheme": "auth.example.test", "2049 bytes": "https://auth.example.test/" + strings.Repeat("a", 2023),
	} {
		refused("a token address with "+what, "connection_oauth_valid", map[string]any{"token_url": url})
	}
	refused("an unknown client_auth", "connection_oauth_valid", map[string]any{"client_auth": "none"})
	for what, v := range map[string]string{"empty": "", "513 bytes": strings.Repeat("c", 513), "a newline": "a\nb", "a byte beyond ASCII": "é"} {
		refused("a client_id that is "+what, "connection_oauth_valid", map[string]any{"client_id": v})
	}
	refused("65 scopes", "connection_oauth_valid", map[string]any{"scopes": many(65)})
	refused("a null scope", "connection_oauth_valid", map[string]any{"scopes": []any{"a", nil}})
	for _, member := range []string{"token_url", "client_id", "client_auth"} {
		refused("without "+member, "connection_scheme_members", map[string]any{member: nil})
	}
	refused("with a header name", "connection_scheme_members", map[string]any{"header_name": "x-api-key"})
	bearer := map[string]any{"scheme": "bearer", "token_url": nil, "client_id": nil, "client_auth": nil, "scopes": []string{}}
	for member, v := range map[string]any{"token_url": "https://auth.example.test/token", "client_id": "c", "client_auth": "basic", "scopes": []string{"a"}} {
		change := map[string]any{}
		for k, x := range bearer {
			change[k] = x
		}
		change[member] = v
		refused("bearer with "+member, "connection_scheme_members", change)
	}
	refused("a type of the second half", "connection_scheme_valid", map[string]any{"scheme": "oauth2_authorization_code", "token_url": nil,
		"client_id": nil, "client_auth": nil, "scopes": []string{}})

	for _, sql := range []string{
		`INSERT INTO pandokos.connection (tenant_id, name, base_url, scheme, token_url, client_id, client_auth, scopes)
			VALUES ($1::uuid, 'by-admin', 'https://api.example.test', 'oauth2_client_credentials', 'https://auth.example.test/token', 'c', 'basic', '{a}')`,
		`UPDATE pandokos.connection SET token_url = token_url, client_id = client_id, client_auth = client_auth, scopes = scopes WHERE tenant_id = $1::uuid`,
	} {
		if _, err := w.as(t, "admin", old, sql, old.String()); err != nil && !strings.Contains(sql, "UPDATE") {
			t.Errorf("admin: %v", err)
		}
	}
	if _, err := w.as(t, "admin", old, `UPDATE pandokos.connection SET token_url = token_url, client_id = client_id, client_auth = client_auth, scopes = scopes`); err != nil {
		t.Errorf("the administration cannot update the members: %v", err)
	}
}

// T-1762: settings_version grows with every change of the destination and of the scopes and with nothing else, no
// role sets it, the change deletes the grant; the two guards of the client secret cover token_url, client_id and
// client_auth and allow scopes, also when the two transactions run at once.
func TestSettingsVersion(t *testing.T) {
	t.Parallel()
	w := newRenewingWorld(t)
	tid := w.tid.String()
	version := func(conn string) int {
		t.Helper()
		return w.d.Count(t, `SELECT settings_version FROM pandokos.connection WHERE id = $1::uuid`, conn)
	}
	type change struct {
		what, set      string
		grows, guarded bool
	}
	cc := []change{
		{"base_url", "base_url = 'https://other.example.test'", true, true},
		{"private", "private = true", true, true},
		{"token_url", "token_url = 'https://auth.example.test/other'", true, true},
		{"client_id", "client_id = 'client-2'", true, true},
		{"client_auth", "client_auth = 'post'", true, true},
		{"scopes", "scopes = '{read,write}'", true, false},
		{"the type", "scheme = 'bearer', token_url = NULL, client_id = NULL, client_auth = NULL, scopes = '{}'", true, true},
		{"description", "description = 'd'", false, false},
		{"enabled", "enabled = false", false, false},
		{"use_all", "use_all = true", false, false},
		{"the same values", "base_url = base_url, token_url = token_url, scopes = scopes", false, false},
		{"settings_version itself", "settings_version = 40", false, false},
	}
	static := []struct{ scheme, header, set string }{
		{"api_key_header", "x-api-key", "header_name = 'x-other'"},
	}
	for i, c := range cc {
		conn := w.connection(t, "v-"+strconv.Itoa(i), nil)
		w.must(t, grantSQL, tid, conn)
		w.must(t, storedSQL, tid, conn)
		update := `UPDATE pandokos.connection SET ` + c.set + ` WHERE id = $1::uuid`
		if c.guarded {
			if state, constraint := sqlError(w.exec(t, update, conn)); state != stateCheck || constraint != "connection_credential_bound" {
				t.Errorf("%s with a stored secret: %s %s, want connection_credential_bound", c.what, state, constraint)
			}
			if version(conn) != 1 || w.grants(t, conn) != 1 {
				t.Errorf("%s: the refused change left its mark", c.what)
			}
			w.must(t, `DELETE FROM pandokos.connection_credential WHERE connection_id = $1::uuid`, conn)
		}
		w.must(t, update, conn)
		want, grants := 1, 1
		if c.grows {
			want, grants = 2, 0
		}
		if got := version(conn); got != want {
			t.Errorf("%s: settings_version %d, want %d", c.what, got, want)
		}
		if got := w.grants(t, conn); got != grants {
			t.Errorf("%s: %d grants, want %d", c.what, got, grants)
		}
	}
	for _, c := range static {
		conn := w.connection(t, "static", map[string]any{"scheme": c.scheme, "header_name": c.header, "token_url": nil, "client_id": nil, "client_auth": nil, "scopes": []string{}})
		w.must(t, `UPDATE pandokos.connection SET `+c.set+` WHERE id = $1::uuid`, conn)
		if version(conn) != 2 {
			t.Errorf("%s: settings_version %d, want 2", c.set, version(conn))
		}
	}
	for _, role := range []string{"admin", "gateway", "worker"} {
		for _, sql := range []string{`UPDATE pandokos.connection SET settings_version = 2`,
			`INSERT INTO pandokos.connection (tenant_id, name, base_url, scheme, settings_version) VALUES (pandokos.current_tenant_id(), 'x', 'https://api.example.test', 'bearer', 2)`} {
			_, err := w.as(t, role, w.tid, sql)
			if state, _ := sqlError(err); state != stateDenied {
				t.Errorf("%s: %q gave %v, want insufficient privilege", role, sql, err)
			}
		}
	}

	// A secret written while the token address changes, and the other way round.
	for _, c := range []struct {
		what, set         string
		secretFirst       bool
		state, constraint string
	}{
		{"the secret first, the token address", "token_url = 'https://auth.example.test/moved'", true, stateCheck, "connection_credential_bound"},
		{"the token address first", "token_url = 'https://auth.example.test/moved'", false, stateSerialization, ""},
		{"the client identifier first", "client_id = 'moved'", false, stateSerialization, ""},
		{"client_auth first", "client_auth = 'post'", false, stateSerialization, ""},
	} {
		t.Run(c.what, func(t *testing.T) {
			ctx := ctxOf(t)
			id := w.connection(t, "race-"+strconv.Itoa(len(c.what)), nil)
			begin := func() (exec func(string, ...any) error, commit func() error) {
				tx, err := w.d.Connect(t, "admin").Begin(ctx)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
				if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.tenant_id', $1, true)`, tid); err != nil {
					t.Fatal(err)
				}
				return func(sql string, args ...any) error {
					_, err := tx.Exec(ctx, sql, args...)
					return err
				}, func() error { return tx.Commit(ctx) }
			}
			first, commitFirst := begin()
			second, commitSecond := begin()
			insert := func(exec func(string, ...any) error) error { return exec(storedSQL, tid, id) }
			update := func(exec func(string, ...any) error) error {
				return exec(`UPDATE pandokos.connection SET `+c.set+` WHERE id = $1::uuid`, id)
			}
			one, two := update, insert
			if c.secretFirst {
				one, two = insert, update
			}
			if err := one(first); err != nil {
				t.Fatalf("the first statement: %v", err)
			}
			done := make(chan error, 1)
			go func() { done <- two(second) }()
			var secondErr error
			ended := false
			for !ended {
				select {
				case secondErr = <-done:
					ended = true
					continue
				case <-time.After(50 * time.Millisecond):
				}
				if w.d.Count(t, `SELECT count(*)::int FROM pg_catalog.pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) > 0 {
					break
				}
			}
			if err := commitFirst(); err != nil {
				t.Fatalf("commit the first: %v", err)
			}
			if !ended {
				secondErr = <-done
			}
			if secondErr == nil {
				secondErr = commitSecond()
			}
			if state, constraint := sqlError(secondErr); state != c.state || constraint != c.constraint {
				t.Errorf("the second transaction: %v, want %s %s", secondErr, c.state, c.constraint)
			}
		})
	}
}

// T-1763: the table of grants: isolation per tenant and role, the privileges by column, the constraints, no row for a
// closed tenant, the cascade from the connection, and a notification on delete only.
func TestConnectionGrantTable(t *testing.T) {
	t.Parallel()
	w := newRenewingWorld(t)
	tid := w.tid.String()
	other := w.d.SeedTenant(t, "renewing-b")
	w.must(t, grantSQL, tid, w.conn)
	const table = "pandokos.connection_grant"

	visible := []string{"tenant_id", "connection_id", "settings_version", "key_version", "access_id", "access_obtained_at", "access_expires_at", "scope",
		"failure", "failed_at", "failures", "retry_at", "lease_token", "lease_until", "updated_at"}
	allowed := map[string][]string{
		"admin": {`SELECT ` + strings.Join(visible, ", ") + ` FROM ` + table, `UPDATE ` + table + ` SET failure = '', failed_at = NULL, failures = 0, retry_at = NULL`,
			`DELETE FROM ` + table},
		"gateway": {`SELECT * FROM ` + table, `UPDATE ` + table + ` SET lease_token = gen_random_uuid(), lease_until = now()`, `DELETE FROM ` + table},
	}
	for role, statements := range allowed {
		for _, sql := range statements {
			if n, err := w.as(t, role, w.tid, sql); err != nil || n != 1 {
				t.Errorf("%s: %q: %d rows, %v; want its one row", role, sql, n, err)
			}
			if n, err := w.as(t, role, other, sql); err != nil || n != 0 {
				t.Errorf("%s of another tenant: %q: %d rows, %v; want none", role, sql, n, err)
			}
		}
	}
	denied := map[string][]string{
		"admin": {`SELECT access_sealed FROM ` + table, `SELECT * FROM ` + table, `UPDATE ` + table + ` SET access_expires_at = now()`,
			`UPDATE ` + table + ` SET access_sealed = access_sealed`, `UPDATE ` + table + ` SET lease_until = NULL`,
			`INSERT INTO ` + table + ` (tenant_id, connection_id, settings_version) VALUES (pandokos.current_tenant_id(), gen_random_uuid(), 1)`},
		"worker": {`SELECT connection_id FROM ` + table, `DELETE FROM ` + table, `UPDATE ` + table + ` SET failures = 0`},
	}
	for role, statements := range denied {
		for _, sql := range statements {
			_, err := w.as(t, role, w.tid, sql)
			if state, _ := sqlError(err); state != stateDenied {
				t.Errorf("%s: %q gave %v, want insufficient privilege", role, sql, err)
			}
		}
	}
	second := w.connection(t, "second", nil)
	insert := `INSERT INTO ` + table + ` (tenant_id, connection_id, settings_version) VALUES ($1::uuid, $2::uuid, 1)`
	if _, err := w.as(t, "gateway", w.tid, insert, tid, second); err != nil {
		t.Errorf("the gateway cannot insert: %v", err)
	}
	if _, err := w.as(t, "gateway", other, insert, tid, second); err == nil {
		t.Error("the gateway inserts a row of another tenant")
	}

	for what, c := range map[string]struct{ set, constraint string }{
		"an access token without its sealed value": {"access_sealed = NULL", "connection_grant_access"},
		"an access token without its time":         {"access_obtained_at = NULL", "connection_grant_access"},
		"an expiry without a token":                {"access_id = NULL, access_sealed = NULL, access_obtained_at = NULL, key_version = NULL", "connection_grant_access"},
		"a token without a key version":            {"key_version = NULL", "connection_grant_key"},
		"a key version without a token":            {"access_id = NULL, access_sealed = NULL, access_obtained_at = NULL, access_expires_at = NULL", "connection_grant_key"},
		"an unknown failure":                       {"failure = 'invalid_grant', failed_at = now()", "connection_grant_failure"},
		"a failure without its time":               {"failure = 'refused'", "connection_grant_failure"},
		"a time without a failure":                 {"failed_at = now()", "connection_grant_failure"},
		"a negative count":                         {"failures = -1", "connection_grant_failure"},
		"a lease without its end":                  {"lease_token = gen_random_uuid()", "connection_grant_lease"},
		"a long scope":                             {"scope = repeat('s', 16385)", "connection_grant_scope"},
	} {
		if state, constraint := sqlError(w.exec(t, `UPDATE `+table+` SET `+c.set+` WHERE connection_id = $1::uuid`, w.conn)); state != stateCheck || constraint != c.constraint {
			t.Errorf("%s: %s %s, want %s", what, state, constraint, c.constraint)
		}
	}
	for _, class := range []string{"invalid_client", "refused", "status", "unreachable", "answer", "egress"} {
		if err := w.exec(t, `UPDATE `+table+` SET failure = $2, failed_at = now(), failures = 1 WHERE connection_id = $1::uuid`, w.conn, class); err != nil {
			t.Errorf("the failure %s: %v", class, err)
		}
	}
	if state, _ := sqlError(w.exec(t, grantSQL, tid, w.conn)); state != stateUnique {
		t.Errorf("a second grant of a connection: %s, want %s", state, stateUnique)
	}

	// Notifications: nothing on insert or update, vault:<tenant> on delete.
	ctx := ctxOf(t)
	listener := w.d.Connect(t, "gateway")
	if _, err := listener.Exec(ctx, `LISTEN pandokos_cache`); err != nil {
		t.Fatal(err)
	}
	sent := func(sql string, args ...any) (payloads []string) {
		t.Helper()
		w.must(t, sql, args...)
		w.must(t, `SELECT pg_catalog.pg_notify('pandokos_cache', 'marker')`)
		for {
			n, err := listener.WaitForNotification(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if n.Payload == "marker" {
				return payloads
			}
			payloads = append(payloads, n.Payload)
		}
	}
	if got := sent(insert, tid, second); len(got) != 0 {
		t.Errorf("an insert sent %q", got)
	}
	if got := sent(`UPDATE `+table+` SET access_expires_at = now(), failures = 2 WHERE connection_id = $1::uuid`, w.conn); len(got) != 0 {
		t.Errorf("an update sent %q", got)
	}
	if got := sent(`DELETE FROM `+table+` WHERE connection_id = $1::uuid`, second); !slices.Equal(got, []string{"vault:" + tid}) {
		t.Errorf("a delete sent %q", got)
	}
	w.must(t, `DELETE FROM pandokos.connection WHERE id = $1::uuid`, w.conn)
	if n := w.grants(t, w.conn); n != 0 {
		t.Error("the grant outlived its connection")
	}

	third := w.connection(t, "third", nil)
	w.d.BeginDeletion(t, w.tid)
	_, err := w.as(t, "gateway", w.tid, insert, tid, third)
	if state, constraint := sqlError(err); state != stateRestrict || constraint != "tenant_open" {
		t.Errorf("a grant for a tenant being deleted: %v, want tenant_open", err)
	}
}

// renewalFailedType is the module's event type, nil when it declares none.
func renewalFailedType(t *testing.T) *outbox.EventType {
	t.Helper()
	for _, m := range composition.Declared() {
		if m.Name() == "credential-broker" {
			for _, e := range m.EventTypes() {
				if e.Name == "io.pandokos.connection.renewal_failed.v1" {
					return &e
				}
			}
		}
	}
	return nil
}

// T-1766: a failure that becomes invalid_client or refused writes one event of the tenant, whose data validates
// against the schema; the same reason again and the passing classes write none; after a success the next refusal
// writes again.
func TestRenewalFailedEvent(t *testing.T) {
	t.Parallel()
	w := newRenewingWorld(t)
	w.must(t, grantSQL, w.tid.String(), w.conn)
	gateway, admin := w.d.Open(t, store.RoleGateway), w.d.Open(t, store.RoleAdmin)
	run := func(db *store.DB, sql string, args ...any) {
		t.Helper()
		if err := db.WithTenant(ctxOf(t), w.tid, func(ctx context.Context, tx store.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		}); err != nil {
			t.Fatalf("%v\n%s", err, sql)
		}
	}
	fail := func(class string) {
		t.Helper()
		run(gateway, `UPDATE pandokos.connection_grant SET failure = $2, failed_at = now(), failures = failures + 1 WHERE connection_id = $1::uuid`, w.conn, class)
	}
	clearFailure := `UPDATE pandokos.connection_grant SET failure = '', failed_at = NULL, failures = 0, retry_at = NULL WHERE connection_id = $1::uuid`
	var reasons []string
	steps := []struct {
		class   string
		written bool
	}{
		{"status", false}, {"unreachable", false}, {"answer", false}, {"egress", false},
		{"invalid_client", true}, {"invalid_client", false}, {"refused", true}, {"refused", false}, {"", false},
		{"refused", true}, {"", false}, {"invalid_client", true}, {"status", false}, {"invalid_client", true},
	}
	for i, s := range steps {
		if s.class == "" {
			run(admin, clearFailure, w.conn)
		} else {
			fail(s.class)
		}
		if s.written {
			reasons = append(reasons, s.class)
		}
		if got := len(w.d.OutboxEvents(t, w.tid)); got != len(reasons) {
			t.Fatalf("step %d (%q): %d events, want %d", i, s.class, got, len(reasons))
		}
	}

	typ := renewalFailedType(t)
	if typ == nil {
		t.Fatal("the module declares no renewal_failed event type")
	}
	var compiled map[string]any
	if err := json.Unmarshal(typ.Schema, &compiled); err != nil {
		t.Fatal(err)
	}
	for i, e := range w.d.OutboxEvents(t, w.tid) {
		if e.Type != typ.Name || e.Subject != w.conn || e.Seq != int64(i+1) {
			t.Errorf("event %d: type %s, subject %s, seq %d", i, e.Type, e.Subject, e.Seq)
		}
		var data map[string]any
		if err := json.Unmarshal(e.Data, &data); err != nil {
			t.Fatal(err)
		}
		if len(data) != 5 || data["connection_id"] != w.conn || data["connection_name"] != "crm" || data["grant"] != "client_credentials" ||
			data["reason"] != reasons[i] || data["failed_at"] == nil {
			t.Errorf("event %d: %s", i, e.Data)
		}
		envelope, err := json.Marshal(map[string]any{"specversion": "1.0", "id": e.ID, "source": "test", "type": e.Type, "subject": e.Subject,
			"time": e.OccurredAt.UTC().Format(time.RFC3339Nano), "datacontenttype": "application/json", "tenantid": w.tid.String(),
			"sequence": strconv.FormatInt(e.Seq, 10), "data": data})
		if err != nil {
			t.Fatal(err)
		}
		var value map[string]any
		if err := json.Unmarshal(envelope, &value); err != nil {
			t.Fatal(err)
		}
		if err := conforms(compiled, value); err != nil {
			t.Errorf("event %d does not validate: %v", i, err)
		}
		// The schema is closed over what this release writes.
		for member, bad := range map[string]any{"reason": "invalid_grant", "grant": "authorization_code", "token_url": "https://auth.example.test/token"} {
			changed := map[string]any{}
			if err := json.Unmarshal(envelope, &changed); err != nil {
				t.Fatal(err)
			}
			changed["data"].(map[string]any)[member] = bad
			if err := conforms(compiled, changed); err == nil {
				t.Errorf("the schema accepts data with %s = %v", member, bad)
			}
		}
	}
}

// conforms checks a value against the keywords the event schemas use; a keyword it does not know is an error, so
// that no constraint of a schema is silently skipped.
func conforms(schema map[string]any, value any) error {
	for keyword, want := range schema {
		switch keyword {
		case "$schema", "title", "description", "properties", "additionalProperties":
		case "type":
			if _, object := value.(map[string]any); want == "object" && !object {
				return errors.New("not an object")
			}
			if _, text := value.(string); want == "string" && !text {
				return errors.New("not a string")
			}
		case "const":
			if value != want {
				return errors.New("not the constant")
			}
		case "enum":
			if !slices.Contains(want.([]any), value) {
				return errors.New("not one of the values")
			}
		case "required":
			for _, name := range want.([]any) {
				if _, ok := value.(map[string]any)[name.(string)]; !ok {
					return errors.New("missing " + name.(string))
				}
			}
		case "minLength":
			if text, ok := value.(string); !ok || len(text) < int(want.(float64)) {
				return errors.New("too short")
			}
		case "pattern":
			if text, ok := value.(string); !ok || !regexp.MustCompile(want.(string)).MatchString(text) {
				return errors.New("does not match the pattern")
			}
		case "format":
			text, _ := value.(string)
			switch want {
			case "uuid":
				if !regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`).MatchString(text) {
					return errors.New("not a UUID")
				}
			case "date-time":
				if _, err := time.Parse(time.RFC3339Nano, text); err != nil {
					return err
				}
			default:
				return errors.New("unknown format")
			}
		default:
			return errors.New("the test does not know the keyword " + keyword)
		}
	}
	members, _ := value.(map[string]any)
	properties, _ := schema["properties"].(map[string]any)
	for name, member := range members {
		sub, ok := properties[name].(map[string]any)
		if !ok {
			if schema["additionalProperties"] == false {
				return errors.New("an additional member " + name)
			}
			continue
		}
		if err := conforms(sub, member); err != nil {
			return errors.New(name + ": " + err.Error())
		}
	}
	return nil
}
