package config

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/test/testutil"
)

func envNamed(t *testing.T, key string) string {
	t.Helper()
	for _, k := range Keys() {
		if k.Name == key {
			return k.Env
		}
	}
	t.Fatalf("no key %s", key)
	return ""
}

// storeSource is a serve source with the counter store on a Valkey.
func storeSource(t *testing.T, extra ...string) Source {
	t.Helper()
	src := validSource(t)
	src.Environ = append(src.Environ,
		envNamed(t, "limits.store.kind")+"=valkey",
		envNamed(t, "limits.store.valkey.addresses")+"=127.0.0.1:6379",
		envNamed(t, "limits.store.valkey.password_file")+"="+testutil.WriteSecret(t, "valkey", randomSecret(t)),
	)
	src.Environ = append(src.Environ, extra...)
	return src
}

func warningFor(ws []Warning, key string) (string, bool) {
	for _, w := range ws {
		if w.Key == key {
			return w.Message, true
		}
	}
	return "", false
}

// TestStoreKeys is T-1156: the keys of section 5.18 of sprint 8.1 parse and validate as stated, with their
// scopes, and the warnings have their texts.
func TestStoreKeys(t *testing.T) {
	t.Parallel()

	t.Run("names, defaults and scopes", func(t *testing.T) {
		want := map[string]struct{ typ, def, scope string }{
			"limits.store.kind":                          {"memory, valkey", "memory", ScopeInstallation},
			"limits.store.valkey.addresses":              {"list of host:port", "", ScopeInstallation},
			"limits.store.valkey.sentinel.master_name":   {"name", "", ScopeInstallation},
			"limits.store.valkey.sentinel.password_file": {"path", "", ScopeInstance},
			"limits.store.valkey.username":               {"name", "", ScopeInstallation},
			"limits.store.valkey.password_file":          {"path", "", ScopeInstance},
			"limits.store.valkey.tls.mode":               {"verify-full, disable", "verify-full", ScopeInstance},
			"limits.store.valkey.tls.ca_file":            {"path", "", ScopeInstance},
			"limits.store.valkey.key_prefix":             {"name", "pandokos", ScopeInstallation},
			"limits.store.valkey.timeout":                {"duration", "100ms", ScopeInstance},
			"limits.store.valkey.connect_timeout":        {"duration", "2s", ScopeInstance},
			"shutdown.readiness_delay":                   {"duration", "0s", ScopeInstance},
		}
		found := 0
		for _, k := range Keys() {
			w, ok := want[k.Name]
			if !ok {
				continue
			}
			found++
			if k.Default != w.def || k.Scope != w.scope || k.Description == "" || k.Env != envName(k.Name) {
				t.Errorf("%s: %+v, want default %q, scope %s", k.Name, k, w.def, w.scope)
			}
		}
		if found != len(want) {
			t.Errorf("%d of the %d keys of the counter store are in Keys()", found, len(want))
		}
	})

	t.Run("a valid Valkey configuration loads and the password is read, never kept in a problem", func(t *testing.T) {
		pw := randomSecret(t)
		src := validSource(t)
		src.Environ = append(src.Environ,
			envNamed(t, "limits.store.kind")+"=valkey",
			envNamed(t, "limits.store.valkey.addresses")+"=10.0.0.1:6379, 10.0.0.2:6379",
			envNamed(t, "limits.store.valkey.username")+"=pandokos",
			envNamed(t, "limits.store.valkey.password_file")+"="+testutil.WriteSecret(t, "valkey", pw),
			envNamed(t, "limits.store.valkey.key_prefix")+"=prod-eu1",
			envNamed(t, "limits.store.valkey.timeout")+"=250ms",
			envNamed(t, "limits.store.valkey.connect_timeout")+"=5s",
			envNamed(t, "shutdown.readiness_delay")+"=5s",
		)
		c, _ := mustLoad(t, src)
		v := c.Limits.Store.Valkey
		if c.Limits.Store.Kind != "valkey" || len(v.Addresses) != 2 || v.Addresses[0] != "10.0.0.1:6379" || v.Addresses[1] != "10.0.0.2:6379" ||
			v.Username != "pandokos" || v.KeyPrefix != "prod-eu1" || time.Duration(v.Timeout) != 250*time.Millisecond ||
			time.Duration(v.ConnectTimeout) != 5*time.Second || time.Duration(c.Shutdown.ReadinessDelay) != 5*time.Second {
			t.Errorf("loaded %+v, readiness delay %v", c.Limits.Store, c.Shutdown.ReadinessDelay)
		}
		if v.Password.Reveal() != pw {
			t.Error("the password was not read from its file")
		}
		src.Environ = append(src.Environ, envNamed(t, "limits.store.valkey.password_file")+"=/nonexistent/valkey-password")
		_, _, err := Load(src)
		if !hasProblem(err, "limits.store.valkey.password_file") {
			t.Errorf("an unreadable password file: %v", err)
		}
		if err != nil && strings.Contains(err.Error(), pw) {
			t.Error("a problem text holds the password")
		}
	})

	t.Run("kind valkey needs an address and a password file", func(t *testing.T) {
		src := validSource(t)
		src.Environ = append(src.Environ, envNamed(t, "limits.store.kind")+"=valkey")
		_, _, err := Load(src)
		for _, k := range []string{"limits.store.valkey.addresses", "limits.store.valkey.password_file"} {
			if !hasProblem(err, k) {
				t.Errorf("kind valkey without %s: %v", k, err)
			}
		}
		src = validSource(t)
		src.Environ = append(src.Environ, envNamed(t, "limits.store.kind")+"=redis")
		if _, _, err := Load(src); !hasProblem(err, "limits.store.kind") {
			t.Errorf("kind redis: %v", err)
		}
	})

	t.Run("a master name needs at least one address", func(t *testing.T) {
		src := validSource(t)
		src.Environ = append(src.Environ,
			envNamed(t, "limits.store.kind")+"=valkey",
			envNamed(t, "limits.store.valkey.password_file")+"="+testutil.WriteSecret(t, "valkey", randomSecret(t)),
			envNamed(t, "limits.store.valkey.sentinel.master_name")+"=pandokos")
		_, _, err := Load(src)
		if !hasProblem(err, "limits.store.valkey.sentinel.master_name") {
			t.Errorf("a master name with no Sentinel address: %v", err)
		}
		good := storeSource(t, envNamed(t, "limits.store.valkey.sentinel.master_name")+"=pandokos")
		if c, _ := mustLoad(t, good); c.Limits.Store.Valkey.Sentinel.MasterName != "pandokos" {
			t.Error("the master name was not kept")
		}
	})

	t.Run("bounds and patterns", func(t *testing.T) {
		bad := map[string][]string{
			"limits.store.valkey.key_prefix":      {"Pandokos", "1abc", "-a", "a_b", "a b", "a:b", strings.Repeat("a", 33)},
			"limits.store.valkey.timeout":         {"9ms", "5001ms", "6s", "0s", "-1s", "soon"},
			"limits.store.valkey.connect_timeout": {"99ms", "31s", "0s", "soon"},
			"limits.store.valkey.tls.mode":        {"verify-ca", "require", "off"},
			"shutdown.readiness_delay":            {"61s", "2m", "-1s", "soon"},
		}
		for key, values := range bad {
			for _, v := range values {
				src := storeSource(t, envNamed(t, key)+"="+v)
				if _, _, err := Load(src); !hasProblem(err, key) {
					t.Errorf("%s=%q was accepted: %v", key, v, err)
				}
			}
		}
		good := map[string][]string{
			"limits.store.valkey.key_prefix":      {"a", "pandokos", "prod-eu1", "a" + strings.Repeat("b", 31)},
			"limits.store.valkey.timeout":         {"10ms", "100ms", "5s"},
			"limits.store.valkey.connect_timeout": {"100ms", "2s", "30s"},
			"limits.store.valkey.tls.mode":        {"verify-full", "disable"},
			"shutdown.readiness_delay":            {"0s", "5s", "60s"},
		}
		for key, values := range good {
			for _, v := range values {
				if _, _, err := Load(storeSource(t, envNamed(t, key)+"="+v)); err != nil {
					t.Errorf("%s=%q was refused: %v", key, v, err)
				}
			}
		}
		msg, ok := problemMessage(func() error {
			_, _, err := Load(storeSource(t, envNamed(t, "limits.store.valkey.timeout")+"=9ms"))
			return err
		}(), "limits.store.valkey.timeout")
		if !ok || msg != "must be between 10ms and 5s" {
			t.Errorf("the timeout problem reads %q", msg)
		}
		msg, ok = problemMessage(func() error {
			_, _, err := Load(storeSource(t, envNamed(t, "shutdown.readiness_delay")+"=61s"))
			return err
		}(), "shutdown.readiness_delay")
		if !ok || msg != "must be between 0s and 60s" {
			t.Errorf("the readiness delay problem reads %q", msg)
		}
	})

	t.Run("a Valkey key with kind memory is a warning, not an error", func(t *testing.T) {
		src := validSource(t)
		src.Environ = append(src.Environ, envNamed(t, "limits.store.valkey.addresses")+"=10.0.0.1:6379")
		_, ws, err := Load(src)
		if err != nil {
			t.Fatalf("a Valkey key with kind memory: %v", err)
		}
		msg, ok := warningFor(ws, "limits.store.valkey.addresses")
		if !ok || !strings.Contains(msg, "limits.store.kind") || !strings.Contains(msg, "memory") {
			t.Errorf("warnings %v: want one naming the key and the kind that makes it unused", ws)
		}
		_, ws, _ = Load(validSource(t))
		for _, w := range ws {
			if strings.HasPrefix(w.Key, "limits.store.") {
				t.Errorf("a warning without any Valkey key set: %v", w)
			}
		}
	})

	t.Run("on_store_failure allow names both causes", func(t *testing.T) {
		src := validSource(t)
		src.Environ = append(src.Environ, envNamed(t, "limits.on_store_failure")+"=allow")
		_, ws, err := Load(src)
		if err != nil {
			t.Fatal(err)
		}
		msg, ok := warningFor(ws, "limits.on_store_failure")
		if !ok || !strings.Contains(msg, "ledger") || !strings.Contains(msg, "counter store") {
			t.Errorf("the warning reads %q: it must name the ledger and the counter store", msg)
		}
	})
}

var fingerprintValue = regexp.MustCompile(`^[0-9a-f]{16}$`)

// altValue returns a value for a key different from its default.
func altValue(k keyDef) string {
	switch k.Type {
	case "duration":
		if k.Default == "7h13m" {
			return "9h"
		}
		return "7h13m"
	case "integer":
		if k.Default == "123456" {
			return "654321"
		}
		return "123456"
	case "boolean":
		if k.Default == "true" {
			return "false"
		}
		return "true"
	case "decimal":
		return "0.123"
	}
	return "changed-" + k.Name
}

// TestInstallationFingerprint is T-1157: the fingerprint covers exactly the installation keys, changes with
// each of them and not with an instance key, holds no value, and reads no secret.
func TestInstallationFingerprint(t *testing.T) {
	t.Parallel()
	base := Fingerprint(Defaults())
	var installation, instance []keyDef
	for _, k := range keyTable {
		if scopeOf(k.Name) == ScopeInstallation {
			installation = append(installation, k)
		} else {
			instance = append(instance, k)
		}
	}
	if len(base) != len(installation) {
		t.Fatalf("the fingerprint has %d entries, there are %d installation keys", len(base), len(installation))
	}
	for _, k := range installation {
		v, ok := base[k.Name]
		if !ok {
			t.Errorf("no entry for the installation key %s", k.Name)
			continue
		}
		if !fingerprintValue.MatchString(v) {
			t.Errorf("%s: %q is not 16 hexadecimal characters", k.Name, v)
		}
	}
	for name := range base {
		if scopeOf(name) != ScopeInstallation {
			t.Errorf("the fingerprint covers %s, which is not an installation key", name)
		}
	}

	t.Run("it changes with each installation key, and only that entry", func(t *testing.T) {
		for _, k := range installation {
			c := Defaults()
			if err := k.set(c, altValue(k)); err != nil {
				t.Fatalf("%s: cannot set %q: %v", k.Name, altValue(k), err)
			}
			got := Fingerprint(c)
			for name, v := range base {
				if (got[name] != v) != (name == k.Name) {
					t.Errorf("setting %s changed the entry of %s: %q -> %q", k.Name, name, v, got[name])
				}
			}
			if FingerprintDigest(got) == FingerprintDigest(base) {
				t.Errorf("setting %s did not change the digest", k.Name)
			}
		}
	})

	t.Run("not with an instance key", func(t *testing.T) {
		for _, k := range instance {
			c := Defaults()
			if err := k.set(c, altValue(k)); err != nil {
				continue // a value this type cannot take is no change at all
			}
			got := Fingerprint(c)
			if FingerprintDigest(got) != FingerprintDigest(base) {
				t.Errorf("setting the instance key %s changed the fingerprint", k.Name)
			}
		}
	})

	t.Run("it holds no value and reads no secret", func(t *testing.T) {
		c := Defaults()
		c.Limits.Store.Valkey.Username = "a-distinctive-username-0e5d"
		c.Vault.KEK.Local.KeyFile = "/nonexistent/kek-0e5d"
		c.Limits.Store.Valkey.Password = secret.New("the-valkey-password-0e5d")
		fp := Fingerprint(c)
		for name, v := range fp {
			for _, secretish := range []string{"a-distinctive-username-0e5d", "/nonexistent/kek-0e5d", "the-valkey-password-0e5d"} {
				if strings.Contains(v, secretish) || strings.Contains(name, secretish) {
					t.Errorf("the entry %s holds a value", name)
				}
			}
		}
		c2 := Defaults()
		c2.Limits.Store.Valkey.Username = "a-distinctive-username-0e5d"
		c2.Vault.KEK.Local.KeyFile = "/nonexistent/kek-0e5d"
		if FingerprintDigest(Fingerprint(c2)) != FingerprintDigest(fp) {
			t.Error("a loaded secret changed the fingerprint")
		}
	})

	t.Run("the digest does not depend on the order", func(t *testing.T) {
		a := map[string]string{"x": "1", "y": "2", "z": "3"}
		b := map[string]string{"z": "3", "x": "1", "y": "2"}
		if FingerprintDigest(a) == "" || FingerprintDigest(a) != FingerprintDigest(b) {
			t.Error("equal maps give different digests, or an empty one")
		}
		b["y"] = "4"
		if FingerprintDigest(a) == FingerprintDigest(b) {
			t.Error("different maps give one digest")
		}
	})
}

// setPasswordFiles sets every string field whose key ends in password_file to value and returns how many.
func setPasswordFiles(v reflect.Value, value string) int {
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return 0
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return 0
	}
	n := 0
	for i := range v.NumField() {
		tag, _, _ := strings.Cut(v.Type().Field(i).Tag.Get("yaml"), ",")
		fv := v.Field(i)
		switch {
		case !v.Type().Field(i).IsExported():
		case strings.HasSuffix(tag, "password_file") && fv.Kind() == reflect.String:
			fv.SetString(value)
			n++
		case fv.Kind() == reflect.Struct || fv.Kind() == reflect.Pointer:
			n += setPasswordFiles(fv, value)
		}
	}
	return n
}

// TestFingerprintIgnoresPasswordFiles: configurations that differ only in their password_file keys have one
// fingerprint, and the values the walk collects hold no key that is not an installation key.
func TestFingerprintIgnoresPasswordFiles(t *testing.T) {
	t.Parallel()
	a, b := Defaults(), Defaults()
	if n := setPasswordFiles(reflect.ValueOf(a), "/run/a/password"); n == 0 {
		t.Fatal("no password_file field found")
	}
	setPasswordFiles(reflect.ValueOf(b), "/run/b/password")
	if !reflect.DeepEqual(Fingerprint(a), Fingerprint(b)) {
		t.Error("the fingerprint depends on a password_file key")
	}
	values := flatten(reflect.ValueOf(a), "", map[string]string{})
	if len(values) == 0 {
		t.Fatal("flatten collected nothing")
	}
	for name, v := range values {
		if scopeOf(name) != ScopeInstallation || strings.HasSuffix(name, "password_file") {
			t.Errorf("flatten read %s, which is not an installation key", name)
		}
		if strings.Contains(v, "/run/a/password") {
			t.Errorf("flatten holds a password file path under %s", name)
		}
	}
}

// TestStoreTLSWarning is the warning the threat model review of December 2026 added (TB-9): a process that
// connects to the counter store with limits.store.valkey.tls.mode disable, to an address that is not loopback,
// is warned that the connection is not encrypted, as for the database; loopback, verify-full and a process
// without the gateway and worker roles are not.
func TestStoreTLSWarning(t *testing.T) {
	t.Parallel()
	const key, want = "limits.store.valkey.tls.mode", "the connection to the counter store is not encrypted"
	addresses, mode := envNamed(t, "limits.store.valkey.addresses"), envNamed(t, key)
	warn := func(roles, addrs, tlsMode string) (string, bool) {
		rs := roleSource(t)
		rs.src.Roles = mustRoles(t, roles)
		rs.src.Environ = setEnv(rs.src.Environ, addresses, addrs)
		rs.src.Environ = setEnv(rs.src.Environ, mode, tlsMode)
		_, ws, err := Load(rs.src)
		if err != nil {
			t.Fatalf("%s %s %s: %v", roles, addrs, tlsMode, err)
		}
		return warningFor(ws, key)
	}
	for _, c := range []struct{ roles, addrs string }{
		{"gateway,admin,worker", "valkey.example.test:6379"},
		{"gateway", "10.0.0.5:6379"},
		{"worker", "127.0.0.1:6379,10.0.0.6:6379"},
	} {
		if m, ok := warn(c.roles, c.addrs, "disable"); !ok || m != want {
			t.Errorf("disable, %s, %s: %q %v", c.roles, c.addrs, m, ok)
		}
	}
	for _, c := range []struct{ roles, addrs, mode string }{
		{"gateway,admin,worker", "127.0.0.1:6379", "disable"},
		{"gateway,admin,worker", "[::1]:6379,localhost:6380", "disable"},
		{"gateway,admin,worker", "valkey.example.test:6379", "verify-full"},
		{"admin", "valkey.example.test:6379", "disable"},
	} {
		if m, ok := warn(c.roles, c.addrs, c.mode); ok {
			t.Errorf("%s, %s, %s warned: %s", c.mode, c.roles, c.addrs, m)
		}
	}
}
