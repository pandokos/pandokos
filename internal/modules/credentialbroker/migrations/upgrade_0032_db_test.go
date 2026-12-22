package migrations_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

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
