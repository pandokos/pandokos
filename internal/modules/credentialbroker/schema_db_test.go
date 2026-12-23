package credentialbroker_test

// The tables of the module in the database (sprint 15.1, section 5.2): T-1658 to T-1661.

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
)

func testCtx(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	return c
}

// sqlError returns the SQLSTATE and the constraint of a database error, empty for none.
func sqlError(err error) (state, constraint string) {
	// By method and by name, so that the test does not import the driver (only the store may, T-R10).
	var pe interface {
		error
		SQLState() string
	}
	if errors.As(err, &pe) {
		return pe.SQLState(), reflect.ValueOf(pe).Elem().FieldByName("ConstraintName").String()
	}
	return "", ""
}

const (
	stateDenied = "42501"
	// stateSerialization is what a transaction that must be run again is refused with.
	stateSerialization = "40001"
	stateUnique        = "23505"
	stateCheck         = "23514"
	stateRestrict      = "23001"
	connectionSQL      = `INSERT INTO pandokos.connection (tenant_id, name, base_url, scheme) VALUES ($1::uuid, $2, 'https://api.example.test', 'bearer') RETURNING id::text`
	credentialSQL      = `INSERT INTO pandokos.connection_credential (tenant_id, id, connection_id, key_version, sealed, fingerprint)
		VALUES ($1::uuid, pandokos.uuid_v7(), $2::uuid, 1, decode(repeat('00', 61), 'hex'), repeat('a', 32))`
	admittedSQL = `INSERT INTO pandokos.connection_service_account (tenant_id, connection_id, service_account_id) VALUES ($1::uuid, $2::uuid, $3::uuid)`
)

// world is a database with a tenant, one connection with a credential and an admitted account.
type world struct {
	d             *dbtest.Database
	tid           tenant.ID
	conn, account string
}

func (w *world) exec(t *testing.T, sql string, args ...any) error {
	t.Helper()
	_, err := w.d.Super(t).Exec(testCtx(t), sql, args...)
	return err
}

func (w *world) must(t *testing.T, sql string, args ...any) {
	t.Helper()
	if err := w.exec(t, sql, args...); err != nil {
		t.Fatalf("%v\n%s", err, sql)
	}
}

func (w *world) newConnection(t *testing.T, tid tenant.ID, name string) string {
	t.Helper()
	var id string
	if err := w.d.Super(t).QueryRow(testCtx(t), connectionSQL, tid.String(), name).Scan(&id); err != nil {
		t.Fatalf("insert the connection %s: %v", name, err)
	}
	return id
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{d: dbtest.NewMigrated(t)}
	w.tid = w.d.SeedTenant(t, "schema-a")
	w.account = w.d.SeedServiceAccount(t, w.tid, "caller")
	w.conn = w.newConnection(t, w.tid, "crm")
	w.must(t, credentialSQL, w.tid.String(), w.conn)
	w.must(t, admittedSQL, w.tid.String(), w.conn, w.account)
	return w
}

// as runs sql as the role in the session of the tenant, in a transaction that is rolled back.
func (w *world) as(t *testing.T, role, sql string, args ...any) error {
	t.Helper()
	ctx := testCtx(t)
	conn := w.d.Connect(t, role)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.tenant_id', $1, true)`, w.tid.String()); err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(ctx, sql, args...)
	return err
}

func (w *world) denied(t *testing.T, role, sql string, args ...any) {
	t.Helper()
	err := w.as(t, role, sql, args...)
	if state, _ := sqlError(err); state != stateDenied {
		t.Errorf("%s: %q gave %v, want insufficient privilege", role, sql, err)
	}
}

func (w *world) allowed(t *testing.T, role, sql string, args ...any) {
	t.Helper()
	if err := w.as(t, role, sql, args...); err != nil {
		t.Errorf("%s: %q: %v", role, sql, err)
	}
}

// T-1658: the administration role cannot read sealed and cannot update a credential; the worker cannot read
// credentials; the gateway writes none of the three tables.
func TestColumnPrivileges(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	tid := w.tid.String()
	const cred = "pandokos.connection_credential"

	w.denied(t, "admin", `SELECT sealed FROM `+cred)
	w.denied(t, "admin", `SELECT * FROM `+cred)
	w.denied(t, "admin", `UPDATE `+cred+` SET fingerprint = repeat('b', 32)`)
	w.denied(t, "admin", `UPDATE `+cred+` SET sealed = sealed`)
	w.allowed(t, "admin", `SELECT tenant_id, id, connection_id, key_version, fingerprint, hint, created_at FROM `+cred)
	w.allowed(t, "admin", `DELETE FROM `+cred)
	w.allowed(t, "admin", `INSERT INTO pandokos.connection (tenant_id, name, base_url, scheme) VALUES ($1::uuid, 'other', 'https://a.example.test', 'bearer')`, tid)
	w.denied(t, "admin", `INSERT INTO pandokos.connection (tenant_id, id, name, base_url, scheme) VALUES ($1::uuid, pandokos.uuid_v7(), 'other', 'https://a.example.test', 'bearer')`, tid)
	for _, col := range []string{"name = 'renamed'", "id = id", "tenant_id = tenant_id", "created_at = now()", "updated_at = now()"} {
		w.denied(t, "admin", `UPDATE pandokos.connection SET `+col)
	}
	w.allowed(t, "admin", `UPDATE pandokos.connection SET description = 'd', enabled = false, use_all = true`)
	w.allowed(t, "admin", `DELETE FROM pandokos.connection`)
	w.denied(t, "admin", `UPDATE pandokos.connection_service_account SET created_at = now()`)

	w.denied(t, "worker", `SELECT id FROM `+cred)
	w.denied(t, "worker", `SELECT * FROM `+cred)
	w.denied(t, "worker", `DELETE FROM `+cred)
	w.denied(t, "worker", `SELECT * FROM pandokos.connection_service_account`)
	w.denied(t, "worker", `UPDATE pandokos.connection SET enabled = false`)
	w.denied(t, "worker", `INSERT INTO pandokos.connection (tenant_id, name, base_url, scheme) VALUES ($1::uuid, 'w', 'https://a.example.test', 'bearer')`, tid)
	w.allowed(t, "worker", `DELETE FROM pandokos.connection`)

	w.allowed(t, "gateway", `SELECT sealed, key_version, id FROM `+cred)
	w.allowed(t, "gateway", `SELECT * FROM pandokos.connection`)
	w.allowed(t, "gateway", `SELECT * FROM pandokos.connection_service_account`)
	for _, tbl := range carriedTables {
		if tbl == "connection_call" || tbl == "connection_grant" {
			continue // the gateway inserts the one and writes the other: T-1734, T-1763
		}
		w.denied(t, "gateway", `DELETE FROM pandokos.`+tbl)
		w.denied(t, "gateway", `INSERT INTO pandokos.`+tbl+` DEFAULT VALUES`)
		w.denied(t, "gateway", `UPDATE pandokos.`+tbl+` SET tenant_id = tenant_id`)
	}
}

// T-1659: a name is unique in the tenant; a scheme has its members; http only when private; the shape of the base
// address; one credential per connection; the cascades from the connection and from the service account.
func TestConstraints(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	tid := w.tid.String()
	insert := func(name, baseURL, scheme string, header, username any, private bool) error {
		return w.exec(t, `INSERT INTO pandokos.connection (tenant_id, name, base_url, private, scheme, header_name, username)
			VALUES ($1::uuid, $2, $3, $4, $5, $6, $7)`, tid, name, baseURL, private, scheme, header, username)
	}
	refused := func(what, constraint string, err error) {
		t.Helper()
		state, got := sqlError(err)
		want := stateCheck
		if constraint == "connection_name_key" || constraint == "connection_credential_connection_key" {
			want = stateUnique
		}
		if state != want || got != constraint {
			t.Errorf("%s: %v (state %s, constraint %s), want %s %s", what, err, state, got, want, constraint)
		}
	}
	const good = "https://api.example.test/v1"
	refused("a taken name", "connection_name_key", insert("crm", good, "bearer", nil, nil, false))
	if other := w.d.SeedTenant(t, "schema-b"); w.newConnection(t, other, "crm") == "" {
		t.Error("another tenant cannot use the name")
	}
	for _, name := range []string{"Crm", "-crm", "crm-", "a b", ""} {
		refused("the name "+name, "connection_name_format", insert(name, good, "bearer", nil, nil, false))
	}
	refused("an unknown scheme", "connection_scheme_valid", insert("x1", good, "oauth2", nil, nil, false))
	refused("api_key_header without a header", "connection_scheme_members", insert("x2", good, "api_key_header", nil, nil, false))
	refused("bearer with a header", "connection_scheme_members", insert("x3", good, "bearer", "x-api-key", nil, false))
	refused("bearer with a username", "connection_scheme_members", insert("x4", good, "bearer", nil, "alice", false))
	refused("basic without a username", "connection_scheme_members", insert("x5", good, "basic", nil, nil, false))
	refused("an upper case header", "connection_header_name_format", insert("x6", good, "api_key_header", "X-Api-Key", nil, false))
	refused("a username with a colon", "connection_username_format", insert("x7", good, "basic", nil, "a:b", false))
	refused("a username with a control character", "connection_username_format", insert("x8", good, "basic", nil, "a\n", false))
	refused("http that is not private", "connection_plain_http_private", insert("x9", "http://api.example.test", "bearer", nil, nil, false))
	if err := insert("plain", "http://inner.example.test", "bearer", nil, nil, true); err != nil {
		t.Errorf("a private http connection: %v", err)
	}
	for i, bad := range []string{"https://API.example.test", "https://api.example.test/", "https://u@api.example.test", "https://api.example.test/a?b",
		"https://api.example.test/a#b", "https://api.example.test/a%2F", "ftp://api.example.test", "api.example.test"} {
		refused("the address "+bad, "connection_base_url_format", insert("bad"+string(rune('a'+i)), bad, "bearer", nil, nil, true))
	}
	refused("a second credential", "connection_credential_connection_key", w.exec(t, credentialSQL, tid, w.conn))

	count := func(table string) int {
		t.Helper()
		return w.d.Count(t, `SELECT count(*)::int FROM pandokos.`+table+` WHERE tenant_id = $1::uuid`, tid)
	}
	other := w.d.SeedServiceAccount(t, w.tid, "second")
	w.must(t, admittedSQL, tid, w.conn, other)
	w.must(t, `DELETE FROM pandokos.service_account WHERE id = $1::uuid`, other)
	if n := count("connection_service_account"); n != 1 {
		t.Errorf("%d access rows after the deletion of an account, want 1", n)
	}
	w.must(t, `DELETE FROM pandokos.connection WHERE id = $1::uuid`, w.conn)
	if c, a := count("connection_credential"), count("connection_service_account"); c != 0 || a != 0 {
		t.Errorf("%d credentials and %d access rows after the deletion of the connection, want none", c, a)
	}
}

// T-1660: none of base_url, private, scheme, header_name and username changes while a credential is stored, each
// changes without one; the name never; description, enabled and use_all change with a credential.
func TestGuard(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	tid := w.tid.String()
	cases := []struct{ name, scheme, header, user, set string }{
		{"base_url", "bearer", "", "", "base_url = 'https://other.example.test'"},
		{"private", "bearer", "", "", "private = true"},
		{"scheme", "bearer", "", "", "scheme = 'api_key_header', header_name = 'x-api-key'"},
		{"header_name", "api_key_header", "x-api-key", "", "header_name = 'x-other'"},
		{"username", "basic", "", "alice", "username = 'bob'"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var id string
			nullable := func(s string) any {
				if s == "" {
					return nil
				}
				return s
			}
			if err := w.d.Super(t).QueryRow(testCtx(t), `INSERT INTO pandokos.connection (tenant_id, name, base_url, scheme, header_name, username)
				VALUES ($1::uuid, $2, 'https://api.example.test', $3, $4, $5) RETURNING id::text`, tid, "g-"+c.name[:4], c.scheme, nullable(c.header), nullable(c.user)).Scan(&id); err != nil {
				t.Fatal(err)
			}
			w.must(t, credentialSQL, tid, id)
			update := `UPDATE pandokos.connection SET ` + c.set + ` WHERE id = $1::uuid`
			if state, constraint := sqlError(w.exec(t, update, id)); state != stateCheck || constraint != "connection_credential_bound" {
				t.Errorf("with a credential: state %s, constraint %s; want check_violation connection_credential_bound", state, constraint)
			}
			w.must(t, `DELETE FROM pandokos.connection_credential WHERE connection_id = $1::uuid`, id)
			w.must(t, update, id)
		})
	}
	if state, _ := sqlError(w.exec(t, `UPDATE pandokos.connection SET name = 'renamed' WHERE id = $1::uuid`, w.conn)); state != stateCheck {
		t.Errorf("a change of the name: state %s, want %s", state, stateCheck)
	}
	w.must(t, `DELETE FROM pandokos.connection_credential WHERE connection_id = $1::uuid`, w.conn)
	if state, _ := sqlError(w.exec(t, `UPDATE pandokos.connection SET name = 'renamed' WHERE id = $1::uuid`, w.conn)); state != stateCheck {
		t.Errorf("a change of the name without a credential: state %s, want %s", state, stateCheck)
	}
	w.must(t, credentialSQL, tid, w.conn)
	w.must(t, `UPDATE pandokos.connection SET description = 'changed', enabled = false, use_all = true WHERE id = $1::uuid`, w.conn)
}

// T-1661: an insert in each table for a closed tenant is refused. The guard reads the tenant of the session, so the
// inserts run as the administration role in that session.
func TestClosedTenantTakesNoRow(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	tid := w.tid.String()
	w.d.BeginDeletion(t, w.tid)
	for what, err := range map[string]error{
		"connection":                 w.as(t, "admin", connectionSQL, tid, "late"),
		"connection_credential":      w.as(t, "admin", credentialSQL, tid, w.conn),
		"connection_service_account": w.as(t, "admin", admittedSQL, tid, w.conn, w.account),
	} {
		if state, constraint := sqlError(err); state != stateRestrict || constraint != "tenant_open" {
			t.Errorf("insert into %s for a tenant being deleted: %v, want tenant_open", what, err)
		}
	}
}

// T-1700: a change of the destination of a connection and the insert of its credential, in two transactions at
// once, do not both commit, whichever comes first.
func TestCredentialAndDestinationDoNotRace(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	const change = `UPDATE pandokos.connection SET base_url = 'https://other.example.test' WHERE id = $1::uuid`
	for _, c := range []struct {
		name              string
		credentialFirst   bool
		state, constraint string // of the second statement
	}{
		{"credential first", true, stateCheck, "connection_credential_bound"},
		{"change first", false, stateSerialization, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := testCtx(t)
			id := w.newConnection(t, w.tid, "race-"+strconv.FormatBool(c.credentialFirst))
			// Each statement in a transaction of the administration role, in the tenant's session.
			begin := func() (exec func(string, ...any) error, commit func() error) {
				conn := w.d.Connect(t, "admin")
				tx, err := conn.Begin(ctx)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
				if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.tenant_id', $1, true)`, w.tid.String()); err != nil {
					t.Fatal(err)
				}
				return func(sql string, args ...any) error {
						_, err := tx.Exec(ctx, sql, args...)
						return err
					}, func() error {
						return tx.Commit(ctx)
					}
			}
			first, commitFirst := begin()
			second, commitSecond := begin()
			insert := func(exec func(string, ...any) error) error { return exec(credentialSQL, w.tid.String(), id) }
			update := func(exec func(string, ...any) error) error { return exec(change, id) }
			one, two := update, insert
			if c.credentialFirst {
				one, two = insert, update
			}
			if err := one(first); err != nil {
				t.Fatalf("the first statement: %v", err)
			}
			done := make(chan error, 1)
			go func() { done <- two(second) }()
			// The second either waits for the first or, without a lock, ends at once.
			var secondErr error
			ended := false
			for !ended {
				select {
				case secondErr = <-done:
					ended = true
					continue
				case <-time.After(50 * time.Millisecond):
				}
				var waiting int
				if err := w.d.Super(t).QueryRow(ctx, `SELECT count(*)::int FROM pg_catalog.pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
					t.Fatal(err)
				}
				if waiting > 0 {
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
				t.Errorf("the second transaction: %v (%s %s), want %s %s", secondErr, state, constraint, c.state, c.constraint)
			}
		})
	}
}

const callSQL = `INSERT INTO pandokos.connection_call (tenant_id, request_id, connection_id, connection_name, actor_id, actor_name, key_id, method)
	VALUES ($1::uuid, $2, pandokos.uuid_v7(), $3, $4, $5, $6, $7)`

// T-1734: the record of a call: the gateway writes it and can do nothing else with it, the administration reads it,
// the worker reads and deletes it; its constraints; no record for a closed tenant.
func TestCallRecords(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	tid, rid := w.tid.String(), strings.Repeat("0a", 16)
	const table = "pandokos.connection_call"
	row := []any{tid, rid, "crm", "account", "caller", "key", "GET"}

	w.allowed(t, "gateway", callSQL, row...)
	w.denied(t, "gateway", `SELECT request_id FROM `+table)
	w.denied(t, "gateway", `UPDATE `+table+` SET method = 'PUT'`)
	w.denied(t, "gateway", `DELETE FROM `+table)
	for _, column := range []string{"id", "started_at"} {
		w.denied(t, "gateway", `INSERT INTO `+table+` (tenant_id, `+column+`) VALUES ($1::uuid, DEFAULT)`, tid)
	}
	w.allowed(t, "admin", `SELECT * FROM `+table)
	w.denied(t, "admin", callSQL, row...)
	w.denied(t, "admin", `UPDATE `+table+` SET method = 'PUT'`)
	w.denied(t, "admin", `DELETE FROM `+table)
	w.allowed(t, "worker", `SELECT * FROM `+table)
	w.allowed(t, "worker", `DELETE FROM `+table)
	w.denied(t, "worker", callSQL, row...)
	w.denied(t, "worker", `UPDATE `+table+` SET method = 'PUT'`)

	insert := func(column int, value string) error {
		args := slices.Clone(row)
		args[column] = value
		return w.exec(t, callSQL, args...)
	}
	for _, method := range []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "PROPFIND", "REPORT"} {
		if err := insert(6, method); err != nil {
			t.Errorf("the method %s: %v", method, err)
		}
	}
	for _, c := range []struct {
		what, constraint, value string
		column                  int
	}{
		{"a short request ID", "connection_call_request_id_format", "0a", 1},
		{"an upper case request ID", "connection_call_request_id_format", strings.Repeat("0A", 16), 1},
		{"another method", "connection_call_method_valid", "TRACE", 6},
		{"no connection name", "connection_call_text_lengths", "", 2},
		{"a long connection name", "connection_call_text_lengths", strings.Repeat("a", 64), 2},
		{"no actor", "connection_call_text_lengths", "", 3},
		{"a long actor", "connection_call_text_lengths", strings.Repeat("a", 129), 3},
		{"a long actor name", "connection_call_text_lengths", strings.Repeat("a", 256), 4},
		{"a long key ID", "connection_call_text_lengths", strings.Repeat("a", 129), 5},
	} {
		err := insert(c.column, c.value)
		if state, got := sqlError(err); state != stateCheck || got != c.constraint {
			t.Errorf("%s: %v (state %s, constraint %s), want %s", c.what, err, state, got, c.constraint)
		}
	}

	// The record does not hold its connection: deleting it keeps the records.
	w.must(t, `DELETE FROM pandokos.connection`)
	if n := w.d.Count(t, `SELECT count(*)::int FROM `+table); n != 9 {
		t.Errorf("%d records after the deletion of the connections, want 9", n)
	}

	w.d.BeginDeletion(t, w.tid)
	if err := w.as(t, "gateway", callSQL, row...); err == nil {
		t.Error("a record of a closed tenant was accepted")
	} else if state, _ := sqlError(err); state == "" || state == stateDenied {
		t.Errorf("a record of a closed tenant: %v", err)
	}
}

// The scopes of a connection are a set: their order alone leaves the settings version, and with it the grant.
func TestSettingsVersionOfScopes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	var id string
	if err := w.d.Super(t).QueryRow(testCtx(t), `INSERT INTO pandokos.connection (tenant_id, name, base_url, scheme, token_url, client_id, client_auth, scopes)
		VALUES ($1::uuid, 'renewing', 'https://api.example.test', 'oauth2_client_credentials', 'https://auth.example.test/token', 'client-1', 'basic', '{read,write}')
		RETURNING id::text`, w.tid.String()).Scan(&id); err != nil {
		t.Fatal(err)
	}
	version := func() int {
		return w.d.Count(t, `SELECT settings_version FROM pandokos.connection WHERE id = $1::uuid`, id)
	}
	set := func(scopes string) {
		w.must(t, `UPDATE pandokos.connection SET scopes = $2::text[] WHERE id = $1::uuid`, id, scopes)
	}
	set("{write,read}")
	if v := version(); v != 1 {
		t.Errorf("another order: version %d, want 1", v)
	}
	set("{write}")
	set("{write,admin}")
	if v := version(); v != 3 {
		t.Errorf("a scope less, then one more: version %d, want 3", v)
	}
}
