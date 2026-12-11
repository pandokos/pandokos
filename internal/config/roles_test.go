package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/test/testutil"
)

// allRoleSets is every non-empty subset of the three roles, in canonical spelling.
var allRoleSets = []string{
	"gateway", "admin", "worker",
	"gateway,admin", "gateway,worker", "admin,worker",
	"gateway,admin,worker",
}

func mustRoles(t *testing.T, s string) Roles {
	t.Helper()
	r, err := ParseRoles(s)
	if err != nil {
		t.Fatalf("ParseRoles(%q): %v", s, err)
	}
	return r
}

func hasRole(set string, r Role) bool {
	for _, p := range strings.Split(set, ",") {
		if Role(p) == r {
			return true
		}
	}
	return false
}

// TestParseRoles is T-1215: every subset parses in any order, with repetition; empty and unknown values are
// errors; String is canonical.
func TestParseRoles(t *testing.T) {
	t.Parallel()
	all := []Role{RoleGateway, RoleAdmin, RoleWorker}

	t.Run("every subset, in every order and with repetition", func(t *testing.T) {
		for _, set := range allRoleSets {
			parts := strings.Split(set, ",")
			variants := []string{
				set,
				strings.Join(parts, ", "),
				strings.Join(append(append([]string{}, parts...), parts...), ","),
			}
			rev := append([]string{}, parts...)
			for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
				rev[i], rev[j] = rev[j], rev[i]
			}
			variants = append(variants, strings.Join(rev, ","), strings.Join(append(rev, parts[0]), ","))
			for _, v := range variants {
				r, err := ParseRoles(v)
				if err != nil {
					t.Errorf("ParseRoles(%q): %v", v, err)
					continue
				}
				if got := r.String(); got != set {
					t.Errorf("ParseRoles(%q).String() = %q, want %q", v, got, set)
				}
				for _, role := range all {
					if got, want := r.Has(role), hasRole(set, role); got != want {
						t.Errorf("ParseRoles(%q).Has(%s) = %v, want %v", v, role, got, want)
					}
				}
			}
		}
	})

	t.Run("the zero value has the three roles", func(t *testing.T) {
		var z Roles
		for _, role := range all {
			if !z.Has(role) {
				t.Errorf("the zero Roles lacks %s", role)
			}
		}
		if z.String() != "gateway,admin,worker" {
			t.Errorf("the zero Roles is %q", z.String())
		}
	})

	t.Run("empty and unknown values are errors", func(t *testing.T) {
		for _, bad := range []string{"", " ", ",", "gateway,", ",admin", "gateway,,admin", "x", "Gateway", "gateway admin", "gateway;admin", "all", "gateway,x", "workers"} {
			if r, err := ParseRoles(bad); err == nil {
				t.Errorf("ParseRoles(%q) = %q, want an error", bad, r.String())
			}
		}
	})

	t.Run("the message of an unknown role names it and the three", func(t *testing.T) {
		_, err := ParseRoles("gateway,x")
		want := `unknown role "x": gateway, admin or worker`
		if err == nil || err.Error() != want {
			t.Errorf("error %v, want %q", err, want)
		}
	})
}

// roleSecrets is a serve source with every secret of every role set up and recognisable.
type roleSecrets struct {
	src                Source
	gw, ad, wk, valkey string
}

func roleSource(t *testing.T) roleSecrets {
	t.Helper()
	rs := roleSecrets{gw: randomSecret(t), ad: randomSecret(t), wk: randomSecret(t), valkey: randomSecret(t)}
	cert, key := validPair(t)
	rs.src = Source{Environ: []string{
		envKEKFile + "=" + testutil.WriteKEK(t),
		"PANDOKOS_DATABASE_ADDRESS=127.0.0.1:5432",
		"PANDOKOS_DATABASE_TLS_MODE=disable",
		"PANDOKOS_DATABASE_GATEWAY_PASSWORD_FILE=" + testutil.WriteSecret(t, "db_gateway", rs.gw),
		"PANDOKOS_DATABASE_ADMIN_PASSWORD_FILE=" + testutil.WriteSecret(t, "db_admin", rs.ad),
		"PANDOKOS_DATABASE_WORKER_PASSWORD_FILE=" + testutil.WriteSecret(t, "db_worker", rs.wk),
		envNamed(t, "limits.store.kind") + "=valkey",
		envNamed(t, "limits.store.valkey.addresses") + "=127.0.0.1:6379",
		envNamed(t, "limits.store.valkey.password_file") + "=" + testutil.WriteSecret(t, "valkey", rs.valkey),
		envNamed(t, "listeners.inference.tls.cert_file") + "=" + cert,
		envNamed(t, "listeners.inference.tls.key_file") + "=" + key,
		envNamed(t, "listeners.admin.tls.cert_file") + "=" + cert,
		envNamed(t, "listeners.admin.tls.key_file") + "=" + key,
	}}
	return rs
}

func setEnv(environ []string, name, value string) []string {
	return append(without(environ, name), name+"="+value)
}

// TestSecretsByRole is T-1216: for each subset, the secret files of its roles are required and read, the
// others are never opened: their paths are directories, which would fail.
func TestSecretsByRole(t *testing.T) {
	t.Parallel()
	pwEnv := map[Role]string{
		RoleGateway: envNamed(t, "database.gateway.password_file"),
		RoleAdmin:   envNamed(t, "database.admin.password_file"),
		RoleWorker:  envNamed(t, "database.worker.password_file"),
	}
	valkeyEnv := envNamed(t, "limits.store.valkey.password_file")
	infCert, infKey := envNamed(t, "listeners.inference.tls.cert_file"), envNamed(t, "listeners.inference.tls.key_file")
	admCert, admKey := envNamed(t, "listeners.admin.tls.cert_file"), envNamed(t, "listeners.admin.tls.key_file")

	t.Run("the fixture loads with every role", func(t *testing.T) {
		rs := roleSource(t)
		c, _ := mustLoad(t, rs.src)
		if c.Database.Gateway.Password.Reveal() != rs.gw || c.Database.Worker.Password.Reveal() != rs.wk {
			t.Fatal("the passwords of the three roles are read when the roles are not given")
		}
	})

	for _, set := range allRoleSets {
		t.Run(set, func(t *testing.T) {
			t.Parallel()
			roles := mustRoles(t, set)
			rs := roleSource(t)
			rs.src.Roles = roles
			dir := t.TempDir()
			asDir := func(name string) string {
				p := filepath.Join(dir, name)
				if err := os.Mkdir(p, 0o700); err != nil {
					t.Fatal(err)
				}
				return p
			}
			for role, env := range pwEnv {
				if !roles.Has(role) {
					rs.src.Environ = setEnv(rs.src.Environ, env, asDir("pw-"+string(role)))
				}
			}
			if !roles.Has(RoleGateway) && !roles.Has(RoleWorker) {
				rs.src.Environ = setEnv(rs.src.Environ, valkeyEnv, asDir("valkey"))
			}
			if !roles.Has(RoleGateway) {
				rs.src.Environ = setEnv(setEnv(rs.src.Environ, infCert, asDir("inf-cert")), infKey, asDir("inf-key"))
			}
			if !roles.Has(RoleAdmin) {
				rs.src.Environ = setEnv(setEnv(rs.src.Environ, admCert, asDir("adm-cert")), admKey, asDir("adm-key"))
			}
			c, _, err := Load(rs.src)
			if err != nil {
				t.Fatalf("a file of a role the process does not run was opened: %v", err)
			}
			want := map[Role]string{RoleGateway: rs.gw, RoleAdmin: rs.ad, RoleWorker: rs.wk}
			got := map[Role]secret.Secret{RoleGateway: c.Database.Gateway.Password, RoleAdmin: c.Database.Admin.Password, RoleWorker: c.Database.Worker.Password}
			for role, pw := range want {
				if roles.Has(role) && got[role].Reveal() != pw {
					t.Errorf("the password of %s was not read", role)
				}
				if !roles.Has(role) && !got[role].IsZero() {
					t.Errorf("the password of %s was read by a process without that role", role)
				}
			}
			if roles.Has(RoleGateway) || roles.Has(RoleWorker) {
				if c.Limits.Store.Valkey.Password.Reveal() != rs.valkey {
					t.Error("the counter store's password was not read")
				}
			} else if !c.Limits.Store.Valkey.Password.IsZero() {
				t.Error("the counter store's password was read by an admin-only process")
			}
			if (c.Listeners.Inference.TLS.Certificate != nil) != roles.Has(RoleGateway) {
				t.Errorf("inference certificate loaded: %v, gateway role: %v", c.Listeners.Inference.TLS.Certificate != nil, roles.Has(RoleGateway))
			}
			if (c.Listeners.Admin.TLS.Certificate != nil) != roles.Has(RoleAdmin) {
				t.Errorf("admin certificate loaded: %v, admin role: %v", c.Listeners.Admin.TLS.Certificate != nil, roles.Has(RoleAdmin))
			}
			if c.Vault.KEK.Local.Key.IsZero() {
				t.Error("the key-encryption key is needed by every role and was not read")
			}

			// The secrets of the roles it has are required.
			for role, env := range pwEnv {
				if !roles.Has(role) {
					continue
				}
				s := roleSource(t)
				s.src.Roles = roles
				s.src.Environ = without(s.src.Environ, env)
				_, _, err := Load(s.src)
				if msg, ok := problemMessage(err, "database."+string(role)+".password_file"); !ok || msg != "must be set" {
					t.Errorf("%s password file not set: %q %v", role, msg, err)
				}
			}
		})
	}

	t.Run("the OIDC client secret is the admin role's", func(t *testing.T) {
		t.Parallel()
		for _, set := range allRoleSets {
			roles := mustRoles(t, set)
			rs := roleSource(t)
			rs.src.Roles = roles
			dir := t.TempDir()
			p := filepath.Join(dir, "oidc")
			if err := os.Mkdir(p, 0o700); err != nil {
				t.Fatal(err)
			}
			rs.src.Environ = append(rs.src.Environ,
				envNamed(t, "auth.oidc.enabled")+"=true",
				envNamed(t, "auth.oidc.issuer")+"=https://idp.example.test",
				envNamed(t, "auth.oidc.client_id")+"=pandokos",
				envNamed(t, "auth.public_origin")+"=https://pandokos.example.test",
				envNamed(t, "auth.oidc.client_secret_file")+"="+p,
			)
			_, _, err := Load(rs.src)
			if roles.Has(RoleAdmin) && !hasProblem(err, "auth.oidc.client_secret_file") {
				t.Errorf("%s: a client secret that cannot be read is not a problem: %v", set, err)
			}
			if !roles.Has(RoleAdmin) && hasProblem(err, "auth.oidc.client_secret_file") {
				t.Errorf("%s: the client secret was read by a process without the admin role: %v", set, err)
			}
		}
	})
}

// TestRoleValidation is T-1217: V1 to V3 of section 5.2, each with its key and message.
func TestRoleValidation(t *testing.T) {
	t.Parallel()
	kind := envNamed(t, "limits.store.kind")
	health := envNamed(t, "listeners.health.address")

	t.Run("V1: a gateway without the worker role needs the shared counter store", func(t *testing.T) {
		t.Parallel()
		const want = "a gateway without the worker role needs the shared counter store"
		for _, set := range []string{"gateway", "gateway,admin"} {
			rs := roleSource(t)
			rs.src.Roles = mustRoles(t, set)
			rs.src.Environ = setEnv(rs.src.Environ, kind, "memory")
			_, _, err := Load(rs.src)
			if msg, ok := problemMessage(err, "limits.store.kind"); !ok || msg != want {
				t.Errorf("%s with memory: %q %v", set, msg, err)
			}
			rs.src.Environ = setEnv(rs.src.Environ, kind, "valkey")
			if _, _, err := Load(rs.src); err != nil {
				t.Errorf("%s with valkey: %v", set, err)
			}
		}
		for _, set := range []string{"gateway,worker", "gateway,admin,worker", "admin", "worker"} {
			rs := roleSource(t)
			rs.src.Roles = mustRoles(t, set)
			rs.src.Environ = setEnv(rs.src.Environ, kind, "memory")
			if _, _, err := Load(rs.src); hasProblem(err, "limits.store.kind") {
				t.Errorf("%s with memory: %v", set, err)
			}
		}
		// A process without the flag has the three roles and is unaffected.
		src := validSource(t)
		if _, _, err := Load(src); err != nil {
			t.Errorf("no roles given: %v", err)
		}
	})

	t.Run("V2: a worker without the gateway role and with the memory store warns", func(t *testing.T) {
		t.Parallel()
		const want = "this worker reconciles no counters"
		for _, tc := range []struct {
			set  string
			kind string
			warn bool
		}{
			{"worker", "memory", true},
			{"admin,worker", "memory", true},
			{"worker", "valkey", false},
			{"gateway,worker", "memory", false},
			{"gateway,admin,worker", "memory", false},
			{"admin", "memory", false},
		} {
			rs := roleSource(t)
			rs.src.Roles = mustRoles(t, tc.set)
			rs.src.Environ = setEnv(rs.src.Environ, kind, tc.kind)
			_, ws, err := Load(rs.src)
			if err != nil {
				t.Errorf("%s with %s: %v", tc.set, tc.kind, err)
				continue
			}
			var got string
			for _, w := range ws {
				if w.Message == want {
					got = w.Key
				}
			}
			if tc.warn && got == "" {
				t.Errorf("%s with %s: no warning %q in %v", tc.set, tc.kind, want, ws)
			}
			if !tc.warn && got != "" {
				t.Errorf("%s with %s: unexpected warning on %s", tc.set, tc.kind, got)
			}
		}
	})

	t.Run("V3: a process with neither listener needs the health address", func(t *testing.T) {
		t.Parallel()
		const want = "this process has no listener and cannot be probed"
		rs := roleSource(t)
		rs.src.Roles = mustRoles(t, "worker")
		_, ws, err := Load(rs.src)
		if err != nil {
			t.Fatal(err)
		}
		if msg, ok := warningFor(ws, "listeners.health.address"); !ok || msg != want {
			t.Errorf("worker without a health address: %q %v", msg, ws)
		}
		rs.src.Environ = setEnv(rs.src.Environ, health, "0.0.0.0:8082")
		if _, ws, err = Load(rs.src); err != nil {
			t.Fatal(err)
		} else if _, ok := warningFor(ws, "listeners.health.address"); ok {
			t.Errorf("worker with a health address still warns: %v", ws)
		}
		for _, set := range []string{"gateway", "admin", "gateway,admin,worker", "gateway,worker"} {
			rs := roleSource(t)
			rs.src.Roles = mustRoles(t, set)
			if _, ws, err := Load(rs.src); err != nil {
				t.Errorf("%s: %v", set, err)
			} else if _, ok := warningFor(ws, "listeners.health.address"); ok {
				t.Errorf("%s has a listener and must not warn: %v", set, ws)
			}
		}
	})
}

// TestHealthListenerKeys is T-1218: defaults, scope instance, V4; the token is a secret.Secret and absent from
// the dump.
func TestHealthListenerKeys(t *testing.T) {
	t.Parallel()
	addr := envNamed(t, "listeners.health.address")
	tokFile := envNamed(t, "listeners.health.metrics_token_file")

	t.Run("names, defaults and scope", func(t *testing.T) {
		want := map[string]struct{ typ, def string }{
			"listeners.health.address":            {"host:port", ""},
			"listeners.health.metrics_token_file": {"path", ""},
		}
		found := 0
		for _, k := range Keys() {
			w, ok := want[k.Name]
			if !ok {
				continue
			}
			found++
			if k.Type != w.typ || k.Default != w.def || k.Scope != ScopeInstance || k.Description == "" {
				t.Errorf("%s: %+v, want type %q default %q scope %q", k.Name, k, w.typ, w.def, ScopeInstance)
			}
		}
		if found != len(want) {
			t.Errorf("%d of the two keys are in Keys()", found)
		}
		d := Defaults()
		if d.Listeners.Health.Address != "" || d.Listeners.Health.MetricsTokenFile != "" || !d.Listeners.Health.MetricsToken.IsZero() {
			t.Errorf("defaults: %+v", d.Listeners.Health)
		}
	})

	t.Run("V4: a token shorter than 32 bytes after trimming is an error that does not quote it", func(t *testing.T) {
		for _, short := range []string{"short-token", strings.Repeat("a", 31), strings.Repeat("a", 31) + "\n  \n", ""} {
			src := validSource(t)
			src.Environ = append(src.Environ, addr+"=0.0.0.0:8082", tokFile+"="+testutil.WriteSecret(t, "tok", short))
			_, _, err := Load(src)
			if err == nil || !hasProblem(err, "listeners.health.metrics_token_file") {
				t.Errorf("%q: %v", short, err)
				continue
			}
			if short != "" {
				testutil.AssertAbsent(t, "error text", err.Error(), short)
			}
		}
		src := validSource(t)
		src.Environ = append(src.Environ, tokFile+"=/nonexistent/token")
		if _, _, err := Load(src); !hasProblem(err, "listeners.health.metrics_token_file") {
			t.Errorf("a token file that cannot be read: %v", err)
		}
	})

	t.Run("a token of 32 bytes is read, kept as a secret and trimmed", func(t *testing.T) {
		tok := strings.Repeat("t", 32)
		src := validSource(t)
		src.Environ = append(src.Environ, addr+"=0.0.0.0:8082", tokFile+"="+testutil.WriteSecret(t, "tok", tok+"\n"))
		c, _ := mustLoad(t, src)
		if c.Listeners.Health.MetricsToken.Reveal() != tok {
			t.Error("the token was not read")
		}
		if c.Listeners.Health.Address != "0.0.0.0:8082" || c.Listeners.Health.MetricsTokenFile == "" {
			t.Errorf("%+v", c.Listeners.Health)
		}
	})

	t.Run("no token without the file, and migrate and init never read it", func(t *testing.T) {
		src := validSource(t)
		if c, _ := mustLoad(t, src); !c.Listeners.Health.MetricsToken.IsZero() {
			t.Error("a token without a file")
		}
		msrc := validMigrateSource(t)
		msrc.Environ = append(msrc.Environ, tokFile+"=/nonexistent/token")
		if c, _ := mustLoad(t, msrc); !c.Listeners.Health.MetricsToken.IsZero() {
			t.Error("migrate read the scrape token")
		}
	})

	t.Run("the token is absent from the dump of the configuration", func(t *testing.T) {
		tok := "scrape-" + strings.Repeat("z", 40)
		src := validSource(t)
		src.Environ = append(src.Environ, addr+"=0.0.0.0:8082", tokFile+"="+testutil.WriteSecret(t, "tok", tok))
		c, _ := mustLoad(t, src)
		for _, verb := range []string{"%v", "%+v", "%#v", "%s"} {
			testutil.AssertAbsent(t, "dump of the configuration ("+verb+")", sprintf(verb, c.Listeners.Health), tok)
			testutil.AssertAbsent(t, "dump of the configuration ("+verb+")", sprintf(verb, c), tok)
		}
		testutil.AssertAbsent(t, "the table of keys", sprintf("%v", Keys()), tok)
	})
}

var sprintf = fmt.Sprintf
