package main

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeidp"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/valkeytest"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// roleProc is one in-process serve with --role.
type roleProc struct {
	logs   *testutil.LogBuffer
	cancel context.CancelFunc
	done   chan int
}

// serveRole starts serve --role <roles> on env with listeners on random loopback ports and a health listener.
func serveRole(t *testing.T, env []string, roles string) *roleProc {
	t.Helper()
	logs := &testutil.LogBuffer{}
	env = append(slices.Clone(env), "PATH=x",
		"PANDOKOS_LISTENERS_INFERENCE_ADDRESS=127.0.0.1:0",
		"PANDOKOS_LISTENERS_ADMIN_ADDRESS=127.0.0.1:0",
		"PANDOKOS_LISTENERS_HEALTH_ADDRESS=127.0.0.1:0",
		"PANDOKOS_LOG_LEVEL=info")
	ctx, cancel := context.WithCancel(context.Background())
	p := &roleProc{logs: logs, cancel: cancel, done: make(chan int, 1)}
	go func() { p.done <- runServe(ctx, []string{"--role", roles}, logs, logs, env) }()
	t.Cleanup(func() { p.stop(t) })
	return p
}

// stop ends the process and returns its exit code (once).
func (p *roleProc) stop(t *testing.T) int {
	t.Helper()
	p.cancel()
	select {
	case code := <-p.done:
		p.done <- code
		return code
	case <-time.After(30 * time.Second):
		t.Error("serve did not return")
		return -1
	}
}

// exited returns the exit code when serve has returned.
func (p *roleProc) exited() (int, bool) {
	select {
	case code := <-p.done:
		p.done <- code
		return code, true
	default:
		return 0, false
	}
}

// listening waits until the listeners are open and returns their addresses by name.
func (p *roleProc) listening(t *testing.T, listeners ...string) map[string]string {
	t.Helper()
	got := map[string]string{}
	testutil.Eventually(t, 30*time.Second, "the listeners "+strings.Join(listeners, ", "), func() bool {
		if code, ok := p.exited(); ok {
			t.Fatalf("serve exited with %d before it listened:\n%s", code, p.logs.String())
		}
		for _, l := range p.logs.Find(t, "listening") {
			got[l["listener"].(string)] = l["address"].(string)
		}
		for _, l := range listeners {
			if got[l] == "" {
				return false
			}
		}
		return true
	})
	return got
}

// startsAndFails waits for the exit and returns the code.
func (p *roleProc) exitCode(t *testing.T) int {
	t.Helper()
	select {
	case code := <-p.done:
		p.done <- code
		return code
	case <-time.After(30 * time.Second):
		t.Fatalf("serve did not return; the log:\n%s", p.logs.String())
		return -1
	}
}

// roleEnv is the environment of a role test: the database, and the counter store (a gateway without the
// worker role needs it).
func roleEnv(t *testing.T, d *dbtest.Database, extra map[string]string) []string {
	t.Helper()
	v := valkeytest.New(t)
	return append(d.EnvWith(t, extra), v.Env(v.Addr())...)
}

func wrongPassword(t *testing.T) string {
	return testutil.WriteSecret(t, "wrong", "a-password-the-database-refuses")
}

// TestProcessOpensOnlyItsPools is T-1224: for each single role, only that role's database user connects: the
// passwords of the others are wrong and the process starts.
func TestProcessOpensOnlyItsPools(t *testing.T) {
	for _, role := range []string{"gateway", "admin", "worker"} {
		t.Run(role, func(t *testing.T) {
			d := dbtest.NewMigrated(t)
			extra := map[string]string{"PANDOKOS_DATABASE_OWNER_PASSWORD_FILE": wrongPassword(t)}
			for _, other := range []string{"gateway", "admin", "worker"} {
				if other != role {
					extra["PANDOKOS_DATABASE_"+strings.ToUpper(other)+"_PASSWORD_FILE"] = wrongPassword(t)
				}
			}
			// The fixture keeps its own pool of the admin user (the seeds, the activation of the test key version):
			// only connections opened after this point are the process's.
			var started time.Time
			if err := d.Super(t).QueryRow(context.Background(), `SELECT clock_timestamp()`).Scan(&started); err != nil {
				t.Fatal(err)
			}
			p := serveRole(t, roleEnv(t, d, extra), role)
			want := map[string][]string{"gateway": {"inference", "health"}, "admin": {"admin", "health"}, "worker": {"health"}}[role]
			p.listening(t, want...)
			// Give the process the time to open whatever it would open late.
			time.Sleep(time.Second)

			users := map[string]bool{}
			rows, err := d.Super(t).Query(context.Background(),
				`SELECT DISTINCT usename::text FROM pg_stat_activity WHERE datname = $1 AND usename = ANY($2) AND backend_start >= $3`,
				d.Name, []string{d.User("gateway"), d.User("admin"), d.User("worker"), d.User("owner")}, started)
			if err != nil {
				t.Fatal(err)
			}
			for rows.Next() {
				var u string
				if err := rows.Scan(&u); err != nil {
					t.Fatal(err)
				}
				users[u] = true
			}
			rows.Close()
			if !users[d.User(role)] {
				t.Errorf("no connection of %s: %v", d.User(role), users)
			}
			for _, other := range []string{"gateway", "admin", "worker", "owner"} {
				if other != role && users[d.User(other)] {
					t.Errorf("the %s-only process holds a connection of the %s user", role, other)
				}
			}
			if n := len(p.logs.Find(t, "database ready")); n != 1 {
				t.Errorf("%d lines database ready, want one (the pool of the role): %v", n, p.logs.Find(t, "database ready"))
			}
			if l := p.logs.Find(t, "database ready"); len(l) == 1 && l[0]["role"] != role {
				t.Errorf("database ready for %v, want %s", l[0]["role"], role)
			}
			if l := p.logs.Find(t, "starting"); len(l) != 1 || l[0]["roles"] != role {
				t.Errorf("starting: %v, want roles %q", l, role)
			}
			if code := p.stop(t); code != 0 {
				t.Errorf("exit code %d:\n%s", code, p.logs.String())
			}
		})
	}
}

// vaultRows returns the key versions of the database as id=state.
func vaultRows(t *testing.T, d *dbtest.Database) map[string]string {
	t.Helper()
	out := map[string]string{}
	rows, err := d.Super(t).Query(context.Background(), `SELECT id, state FROM pandokos.kek_version`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, state string
		if err := rows.Scan(&id, &state); err != nil {
			t.Fatal(err)
		}
		out[id] = state
	}
	return out
}

// TestVaultStartByRole is T-1225: a process without the admin role verifies and does not activate
// (not-attempted, or pending when the database does not know the version yet); a replaced version refuses in
// every role; the worker retires; the admin activates.
func TestVaultStartByRole(t *testing.T) {
	vaultReady := func(t *testing.T, p *roleProc) map[string]any {
		t.Helper()
		l := p.logs.Find(t, "vault ready")
		if len(l) != 1 {
			t.Fatalf("vault ready: %v\n%s", l, p.logs.String())
		}
		return l[0]
	}
	healthFor := func(roles string) []string {
		switch roles {
		case "admin":
			return []string{"admin"}
		case "worker":
			return []string{"health"}
		}
		return []string{"inference"}
	}

	t.Run("a known version: not-attempted without the admin role, unchanged with it", func(t *testing.T) {
		for roles, want := range map[string]string{"gateway": "not-attempted", "worker": "not-attempted", "gateway,worker": "not-attempted", "admin": "unchanged", "gateway,admin,worker": "unchanged"} {
			d := dbtest.NewMigrated(t)
			before := vaultRows(t, d)
			p := serveRole(t, roleEnv(t, d, nil), roles)
			p.listening(t, healthFor(roles)...)
			if got := vaultReady(t, p)["kek_activation"]; got != want {
				t.Errorf("%s: kek_activation %v, want %s", roles, got, want)
			}
			if after := vaultRows(t, d); !mapEqual(before, after) {
				t.Errorf("%s: the key versions changed: %v -> %v", roles, before, after)
			}
		}
	})

	t.Run("an unknown version: pending without the admin role, nothing written; activated by the admin", func(t *testing.T) {
		for roles, want := range map[string]string{"gateway": "pending", "worker": "pending", "admin": "activated", "gateway,admin,worker": "activated"} {
			d := dbtest.NewMigrated(t)
			if _, err := d.Super(t).Exec(context.Background(), `DELETE FROM pandokos.kek_version`); err != nil {
				t.Fatal(err)
			}
			p := serveRole(t, roleEnv(t, d, nil), roles)
			p.listening(t, healthFor(roles)...)
			if got := vaultReady(t, p)["kek_activation"]; got != want {
				t.Errorf("%s: kek_activation %v, want %s", roles, got, want)
			}
			rows := vaultRows(t, d)
			if want == "pending" && len(rows) != 0 {
				t.Errorf("%s activated a version it does not activate: %v", roles, rows)
			}
			if want == "activated" && rows[d.KEKVersion(t)] != "active" {
				t.Errorf("%s: the version is not active: %v", roles, rows)
			}
		}
	})

	t.Run("a replaced version refuses to start in every role", func(t *testing.T) {
		for _, roles := range []string{"gateway", "admin", "worker", "gateway,worker", "gateway,admin,worker"} {
			d := dbtest.NewMigrated(t)
			// Another version replaces the database's: the configured one is retiring.
			if got := d.ActivateKEK(t, "local-0123456789abcdef"); got != "activated" {
				t.Fatalf("activate: %s", got)
			}
			before := vaultRows(t, d)
			p := serveRole(t, roleEnv(t, d, nil), roles)
			if code := p.exitCode(t); code != 1 {
				t.Errorf("%s: exit code %d, want 1:\n%s", roles, code, p.logs.String())
			}
			if len(p.logs.Find(t, "startup failed")) != 1 || len(p.logs.Find(t, "listening")) != 0 {
				t.Errorf("%s: a process whose key version was replaced listens or does not say why:\n%s", roles, p.logs.String())
			}
			if after := vaultRows(t, d); !mapEqual(before, after) {
				t.Errorf("%s: the key versions changed: %v -> %v", roles, before, after)
			}
		}
	})

	t.Run("the worker retires a version that wraps no data key; the others do not", func(t *testing.T) {
		old := vaulttest.Keys(t, 1)[0]
		setup := func(t *testing.T) (*dbtest.Database, []string) {
			d := dbtest.NewMigrated(t)
			if _, err := d.Super(t).Exec(context.Background(),
				`INSERT INTO pandokos.kek_version (id, provider, state) VALUES ($1, 'local', 'retiring')`, old.Version); err != nil {
				t.Fatal(err)
			}
			return d, []string{"PANDOKOS_VAULT_KEK_LOCAL_UNWRAP_KEY_FILES=" + old.File}
		}
		for roles, retired := range map[string]bool{"gateway": false, "admin": false, "worker": true, "gateway,admin,worker": true} {
			d, unwrap := setup(t)
			p := serveRole(t, append(roleEnv(t, d, nil), unwrap...), roles)
			p.listening(t, healthFor(roles)...)
			testutil.Eventually(t, 10*time.Second, "the retirement", func() bool { return vaultRows(t, d)[old.Version] == "retired" || !retired })
			time.Sleep(300 * time.Millisecond)
			if got := vaultRows(t, d)[old.Version]; (got == "retired") != retired {
				t.Errorf("%s: the old version is %s, retired expected: %v", roles, got, retired)
			}
		}
	})
}

func mapEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// TestAdminOwnKeyCache is T-1227: an admin process alone with tokens.admin_listener accepts a token through its
// own issuer-key cache.
func TestAdminOwnKeyCache(t *testing.T) {
	idp := fakeidp.Start(t, fakeidp.Options{})
	d := dbtest.NewMigrated(t)
	tn := d.SeedTenant(t, "admin-own-cache")
	sa := d.SeedServiceAccount(t, tn, "token-admin")
	super := d.Super(t)
	const aud = "pandokos-admin-listener"
	if _, err := super.Exec(context.Background(), `INSERT INTO pandokos.role_assignment (tenant_id, service_account_id, role) VALUES ($1::uuid, $2::uuid, 'tenant-admin')`, tn.String(), sa); err != nil {
		t.Fatal(err)
	}
	org := d.OrganizationOf(t, tn)
	var issuer string
	if err := super.QueryRow(context.Background(), `INSERT INTO pandokos.organization_issuer (organization_id, name, issuer, audience) VALUES ($1::uuid, 'idp', $2, $3) RETURNING id::text`,
		org.String(), idp.Issuer(), aud).Scan(&issuer); err != nil {
		t.Fatal(err)
	}
	d.SeedTenantIdentityMapping(t, org, issuer, tn, sa, "ci")

	env := append(roleEnv(t, d, nil),
		"PANDOKOS_TOKENS_ENABLED=true", "PANDOKOS_TOKENS_ADMIN_LISTENER=true", "PANDOKOS_TOKENS_PRIVATE_HOSTS=localhost",
		"PANDOKOS_UPSTREAM_TLS_CA_FILE="+idp.CAFile())
	p := serveRole(t, env, "admin")
	addr := p.listening(t, "admin")["admin"]

	get := func(token string) (int, string) {
		req, _ := http.NewRequest(http.MethodGet, "http://"+addr+"/v1/tenants/"+tn.String()+"/virtual-keys", nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	token := idp.Sign("ES256", idp.Standard("ci", aud, 10*time.Minute))
	if code, body := get(token); code != 200 {
		t.Fatalf("a token of the registered issuer: %d %s\n%s", code, body, p.logs.String())
	}
	other := fakeidp.Start(t, fakeidp.Options{})
	bad := other.Sign("ES256", other.Standard("ci", aud, time.Minute).With("iss", idp.Issuer()))
	if code, _ := get(bad); code != 401 {
		t.Errorf("a token signed by another issuer: %d, want 401", code)
	}
	if code, _ := get(""); code != 401 {
		t.Errorf("no credential: %d, want 401", code)
	}
	if n, _ := idp.Requests(); n == 0 {
		t.Error("the issuer was never asked for its keys: the process did not fetch them itself")
	}
	if l := p.logs.Find(t, "starting"); len(l) != 1 || l[0]["roles"] != "admin" {
		t.Errorf("starting: %v", l)
	}
}
