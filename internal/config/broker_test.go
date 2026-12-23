package config

import (
	"fmt"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

const brokerNetworksKey = "credential-broker.private_networks"

// brokerNetworks reads Config.CredentialBroker.PrivateNetworks, by name so that this file builds before the field
// exists (sprint 15.1, part C1).
func brokerNetworks(t *testing.T, c *Config) []netip.Prefix {
	t.Helper()
	section := reflect.ValueOf(c).Elem().FieldByName("CredentialBroker")
	if !section.IsValid() {
		t.Fatal("Config has no member CredentialBroker")
	}
	f := section.FieldByName("PrivateNetworks")
	if !f.IsValid() {
		t.Fatal("Config.CredentialBroker has no member PrivateNetworks")
	}
	p, ok := f.Interface().([]netip.Prefix)
	if !ok {
		t.Fatalf("Config.CredentialBroker.PrivateNetworks is %s, want []netip.Prefix", f.Type())
	}
	return p
}

// T-1652: credential-broker.private_networks loads from the file and from
// PANDOKOS_CREDENTIAL_BROKER_PRIVATE_NETWORKS; an entry that is not a prefix is refused naming the key; the default
// is empty; the scope is the installation's; every existing key keeps its variable name.
func TestBrokerPrivateNetworks(t *testing.T) {
	const env = "PANDOKOS_CREDENTIAL_BROKER_PRIVATE_NETWORKS"
	prefixes := func(s ...string) (out []netip.Prefix) {
		for _, p := range s {
			out = append(out, netip.MustParsePrefix(p))
		}
		return out
	}

	t.Run("the key exists with its variable, scope and no default", func(t *testing.T) {
		var found bool
		for _, k := range Keys() {
			if k.Name != brokerNetworksKey {
				continue
			}
			found = true
			if k.Env != env || k.Default != "" || k.Type == "" || k.Description == "" || k.Scope != ScopeInstallation {
				t.Errorf("the key is %+v", k)
			}
		}
		if !found {
			t.Fatalf("Keys() has no %s", brokerNetworksKey)
		}
		if _, ok := Fingerprint(Defaults())[brokerNetworksKey]; !ok {
			t.Errorf("no fingerprint entry for %s", brokerNetworksKey)
		}
		if p := brokerNetworks(t, Defaults()); len(p) != 0 {
			t.Errorf("default %v, want empty", p)
		}
	})

	t.Run("deprecated from the start", func(t *testing.T) {
		for _, k := range Keys() {
			if k.Name == brokerNetworksKey && !strings.HasPrefix(k.Description, "Deprecated") {
				t.Errorf("the description is %q, want one that starts with Deprecated", k.Description)
			}
		}
		warned := func(environ ...string) (found []string) {
			src := validSource(t)
			src.Environ = append(src.Environ, environ...)
			_, ws, err := Load(src)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			for _, w := range ws {
				if w.Key == brokerNetworksKey {
					found = append(found, w.Message)
				}
			}
			return found
		}
		if w := warned(); len(w) != 0 {
			t.Errorf("an empty list warns: %v", w)
		}
		if w := warned(env + "=10.0.0.0/8"); len(w) != 1 || !strings.HasPrefix(w[0], "deprecated") {
			t.Errorf("a set list: warnings %v, want one deprecation", w)
		}
	})

	t.Run("from the environment", func(t *testing.T) {
		src := validSource(t)
		src.Environ = append(src.Environ, env+"=10.1.2.3/16,fd12:3456::/32")
		c, _, err := Load(src)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if got, want := brokerNetworks(t, c), prefixes("10.1.0.0/16", "fd12:3456::/32"); !slices.Equal(got, want) {
			t.Errorf("networks %v, want %v, masked", got, want)
		}
	})

	t.Run("from the file", func(t *testing.T) {
		src := validSource(t)
		src.File = writeFile(t, "credential-broker:\n  private_networks: [\"10.1.0.0/16\", \"192.168.0.0/24\"]\n")
		c, _, err := Load(src)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if got, want := brokerNetworks(t, c), prefixes("10.1.0.0/16", "192.168.0.0/24"); !slices.Equal(got, want) {
			t.Errorf("networks %v, want %v", got, want)
		}
	})

	for i, bad := range []string{"10.1.2.3", "10.0.0.0/33", "private", "10.0.0.0/8,nonsense-entry"} {
		t.Run(fmt.Sprintf("invalid %d", i), func(t *testing.T) {
			for _, fromFile := range []bool{false, true} {
				src := validSource(t)
				if fromFile {
					src.File = writeFile(t, "credential-broker:\n  private_networks: [\""+strings.ReplaceAll(bad, ",", "\", \"")+"\"]\n")
				} else {
					src.Environ = append(src.Environ, env+"="+bad)
				}
				_, _, err := Load(src)
				if !hasProblem(err, brokerNetworksKey) {
					t.Errorf("file %v, %q: want a problem under %s, got %v", fromFile, bad, brokerNetworksKey, err)
				}
			}
		})
	}

	t.Run("a hyphen is an underscore in a variable and every other key keeps its name", func(t *testing.T) {
		hyphens := 0
		for _, k := range Keys() {
			want := "PANDOKOS_" + strings.ToUpper(strings.NewReplacer(".", "_", "-", "_").Replace(k.Name))
			if k.Env != want || strings.Contains(k.Env, "-") {
				t.Errorf("%s has the variable %s, want %s", k.Name, k.Env, want)
			}
			if strings.Contains(k.Name, "-") {
				hyphens++
				if !strings.HasPrefix(k.Name, "credential-broker.") {
					t.Errorf("%s: only the broker's section has a hyphen", k.Name)
				}
			}
		}
		if hyphens != 10 {
			t.Errorf("%d keys with a hyphen, want 10", hyphens)
		}
	})
}

// T-1742: the six keys of the brokered call: their variables, types, defaults, bounds and scope; max_duration below
// timeout is refused naming both; the descriptions say what the operator must know.
func TestBrokerCallKeys(t *testing.T) {
	const prefix = "credential-broker.call."
	keys := []struct {
		name, def, low, high string
		refused              []string
	}{
		{name: "enabled", def: "false", low: "false", high: "true", refused: []string{"perhaps"}},
		{name: "timeout", def: "60s", low: "1s", high: "10m", refused: []string{"999ms", "10m1s", "0", "soon"}},
		{name: "max_duration", def: "5m", low: "1m", high: "1h", refused: []string{"999ms", "1h1s", "0"}},
		{name: "max_request_body_bytes", def: "10485760", low: "1", high: "1073741824", refused: []string{"0", "-1", "1073741825", "1MB"}},
		{name: "max_concurrent", def: "128", low: "1", high: "10000", refused: []string{"0", "10001", "many"}},
		{name: "max_concurrent_per_tenant", def: "32", low: "1", high: "10000", refused: []string{"0", "10001", "many"}},
	}
	variable := func(name string) string { return "PANDOKOS_CREDENTIAL_BROKER_CALL_" + strings.ToUpper(name) }
	// value is the effective value of a key, under its name, as the file spells it.
	value := func(t *testing.T, c *Config, name string) string {
		t.Helper()
		v, ok := flatten(reflect.ValueOf(c), "", map[string]string{})[prefix+name]
		if !ok {
			t.Fatalf("the configuration has no %s%s", prefix, name)
		}
		return v
	}
	same := func(a, b string) bool {
		x, errX := time.ParseDuration(a)
		y, errY := time.ParseDuration(b)
		return a == b || errX == nil && errY == nil && x == y
	}
	load := func(t *testing.T, environ ...string) (*Config, error) {
		t.Helper()
		src := validSource(t)
		src.Environ = append(src.Environ, environ...)
		c, _, err := Load(src)
		return c, err
	}

	for _, k := range keys {
		t.Run(k.name, func(t *testing.T) {
			var found bool
			for _, got := range Keys() {
				if got.Name != prefix+k.name {
					continue
				}
				found = true
				if got.Env != variable(k.name) || !same(got.Default, k.def) || got.Type == "" || got.Description == "" || got.Scope != ScopeInstallation {
					t.Errorf("the key is %+v", got)
				}
			}
			if !found {
				t.Fatalf("Keys() has no %s", prefix+k.name)
			}
			if _, ok := Fingerprint(Defaults())[prefix+k.name]; !ok {
				t.Error("no fingerprint entry")
			}
			if got := value(t, Defaults(), k.name); !same(got, k.def) {
				t.Errorf("default %q, want %q", got, k.def)
			}
			for _, v := range []string{k.low, k.high} {
				environ := []string{variable(k.name) + "=" + v}
				// The two durations are bound to each other: the other one is set out of the way.
				if k.name == "timeout" {
					environ = append(environ, variable("max_duration")+"=1h")
				}
				c, err := load(t, environ...)
				if err != nil {
					t.Errorf("%q: %v", v, err)
				} else if got := value(t, c, k.name); !same(got, v) {
					t.Errorf("%q loads as %q", v, got)
				}
			}
			for _, v := range k.refused {
				if _, err := load(t, variable(k.name)+"="+v); !hasProblem(err, prefix+k.name) {
					t.Errorf("%q: want a problem under the key, got %v", v, err)
				}
			}
		})
	}

	t.Run("max_duration below timeout", func(t *testing.T) {
		_, err := load(t, variable("timeout")+"=2m", variable("max_duration")+"=1m")
		var said string
		for _, key := range []string{prefix + "timeout", prefix + "max_duration"} {
			if m, ok := problemMessage(err, key); ok {
				said = key + " " + m
			}
		}
		if !strings.Contains(said, "timeout") || !strings.Contains(said, "max_duration") {
			t.Errorf("want a problem that names both keys, got %v", err)
		}
		if _, err := load(t, variable("timeout")+"=2m", variable("max_duration")+"=2m"); err != nil {
			t.Errorf("equal values: %v", err)
		}
	})

	t.Run("from the file", func(t *testing.T) {
		src := validSource(t)
		src.File = writeFile(t, "credential-broker:\n  call:\n    enabled: true\n    timeout: 30s\n    max_concurrent: 7\n")
		c, _, err := Load(src)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if value(t, c, "enabled") != "true" || !same(value(t, c, "timeout"), "30s") || value(t, c, "max_concurrent") != "7" {
			t.Errorf("enabled %s, timeout %s, max_concurrent %s", value(t, c, "enabled"), value(t, c, "timeout"), value(t, c, "max_concurrent"))
		}
	})

	t.Run("the descriptions", func(t *testing.T) {
		descriptions := map[string]string{}
		for _, k := range Keys() {
			descriptions[k.Name] = k.Description
		}
		if d := descriptions["cache.credential_ttl"]; !strings.Contains(d, "provider credential") || !strings.Contains(d, "connection") {
			t.Errorf("cache.credential_ttl names one module only: %q", d)
		}
		if d := descriptions[prefix+"enabled"]; !strings.Contains(d, "upstream.proxy.url") || !strings.Contains(d, "internal") {
			t.Errorf("%senabled does not say what the proxy must refuse: %q", prefix, d)
		}
	})
}

// T-1807: the time of one token request: its variable, default, bounds and scope.
func TestBrokerTokenTimeoutKey(t *testing.T) {
	const name, variable = "credential-broker.oauth.token_timeout", "PANDOKOS_CREDENTIAL_BROKER_OAUTH_TOKEN_TIMEOUT"
	found := false
	for _, k := range Keys() {
		if k.Name != name {
			continue
		}
		found = true
		if k.Env != variable || k.Type == "" || k.Description == "" || k.Scope != ScopeInstallation {
			t.Errorf("the key is %+v", k)
		}
		if d, err := time.ParseDuration(k.Default); err != nil || d != 10*time.Second {
			t.Errorf("the default is %q, want 10s", k.Default)
		}
	}
	if !found {
		t.Fatalf("Keys() has no %s", name)
	}
	if _, ok := Fingerprint(Defaults())[name]; !ok {
		t.Error("no fingerprint entry")
	}
	if got := time.Duration(Defaults().CredentialBroker.OAuth.TokenTimeout); got != 10*time.Second {
		t.Errorf("default %v", got)
	}
	for _, c := range []struct {
		value string
		want  time.Duration // 0: refused
	}{{"1s", time.Second}, {"60s", time.Minute}, {"25s", 25 * time.Second}, {"999ms", 0}, {"61s", 0}, {"0", 0}, {"soon", 0}} {
		for _, fromFile := range []bool{false, true} {
			src := validSource(t)
			if fromFile {
				src.File = writeFile(t, "credential-broker:\n  oauth:\n    token_timeout: \""+c.value+"\"\n")
			} else {
				src.Environ = append(src.Environ, variable+"="+c.value)
			}
			cfg, _, err := Load(src)
			under := name
			if fromFile && c.value == "soon" {
				under = "file" // the file's reader refuses a text that is no duration before any key is checked
			}
			switch {
			case c.want == 0:
				if !hasProblem(err, under) {
					t.Errorf("%q, file %v: want a problem under the key, got %v", c.value, fromFile, err)
				}
			case err != nil:
				t.Errorf("%q, file %v: %v", c.value, fromFile, err)
			case time.Duration(cfg.CredentialBroker.OAuth.TokenTimeout) != c.want:
				t.Errorf("%q, file %v: %v", c.value, fromFile, time.Duration(cfg.CredentialBroker.OAuth.TokenTimeout))
			}
		}
	}
}

// T-1807, second half: the public origin of the return of a consent: its variable, the empty default, the rule of
// auth.public_origin, and the redirect address made of it. It is never taken from another key.
func TestBrokerPublicOriginKey(t *testing.T) {
	const name, variable = "credential-broker.oauth.public_origin", "PANDOKOS_CREDENTIAL_BROKER_OAUTH_PUBLIC_ORIGIN"
	found := false
	for _, k := range Keys() {
		if k.Name != name {
			continue
		}
		found = true
		if k.Env != variable || k.Type == "" || k.Description == "" || k.Scope != ScopeInstallation || k.Default != "" {
			t.Errorf("the key is %+v", k)
		}
	}
	if !found {
		t.Errorf("Keys() has no %s", name)
	}
	if got := Defaults().CredentialBroker.RedirectURI(); got != "" {
		t.Errorf("the redirect address without an origin is %q", got)
	}
	load := func(env ...string) (*Config, error) {
		src := validSource(t)
		src.Environ = append(src.Environ, env...)
		cfg, _, err := Load(src)
		return cfg, err
	}
	for _, v := range []string{"https://broker.example.test", "https://broker.example.test:8443", "http://127.0.0.1:8080", "http://localhost:8080"} {
		cfg, err := load(variable + "=" + v)
		if err != nil {
			t.Errorf("%q: %v", v, err)
			continue
		}
		if got := cfg.CredentialBroker.RedirectURI(); got != v+"/-/oauth/callback" {
			t.Errorf("%q: the redirect address is %q", v, got)
		}
	}
	for _, v := range []string{"http://broker.example.test", "broker.example.test", "https://broker.example.test/", "https://broker.example.test/path",
		"https://broker.example.test?x=1", "https://u@broker.example.test", "HTTPS://BROKER.EXAMPLE.TEST", "https://broker.example.test:0"} {
		if _, err := load(variable + "=" + v); !hasProblem(err, name) {
			t.Errorf("%q: want a problem under the key, got %v", v, err)
		}
	}
	cfg, err := load("PANDOKOS_AUTH_PUBLIC_ORIGIN=https://admin.example.test")
	if err != nil || cfg.CredentialBroker.RedirectURI() != "" {
		t.Errorf("the origin of the administration was taken: %v", err)
	}
}

// T-1839: how long the records of calls are kept: the variable, the default, the bounds in whole hours, and that
// only serve reads it.
func TestBrokerRecordRetentionKey(t *testing.T) {
	const name, variable = "credential-broker.call.record_retention", "PANDOKOS_CREDENTIAL_BROKER_CALL_RECORD_RETENTION"
	found := false
	for _, k := range Keys() {
		if k.Name != name {
			continue
		}
		found = true
		if k.Env != variable || k.Type != "duration" || k.Description == "" || k.Scope != ScopeInstallation {
			t.Errorf("the key is %+v", k)
		}
		if d, err := time.ParseDuration(k.Default); err != nil || d != 2160*time.Hour {
			t.Errorf("the default is %q, want 2160h", k.Default)
		}
	}
	if !found {
		t.Fatalf("Keys() has no %s", name)
	}
	if _, ok := Fingerprint(Defaults())[name]; !ok {
		t.Error("no fingerprint entry")
	}
	value := func(c *Config) time.Duration {
		t.Helper()
		v, ok := flatten(reflect.ValueOf(c), "", map[string]string{})[name]
		if !ok {
			t.Fatalf("the configuration has no %s", name)
		}
		d, err := time.ParseDuration(v)
		if err != nil {
			t.Fatalf("%q: %v", v, err)
		}
		return d
	}
	if got := value(Defaults()); got != 2160*time.Hour {
		t.Errorf("default %v", got)
	}
	for _, c := range []struct {
		value string
		want  time.Duration // 0: refused
	}{{"24h", 24 * time.Hour}, {"87600h", 87600 * time.Hour}, {"48h", 48 * time.Hour}, {"23h", 0}, {"87601h", 0}, {"25h30m", 0}, {"90m", 0}, {"0s", 0}, {"-24h", 0}, {"a week", 0}} {
		for _, fromFile := range []bool{false, true} {
			src := validSource(t)
			if fromFile {
				src.File = writeFile(t, "credential-broker:\n  call:\n    record_retention: \""+c.value+"\"\n")
			} else {
				src.Environ = append(src.Environ, variable+"="+c.value)
			}
			cfg, _, err := Load(src)
			under := name
			if fromFile && c.value == "a week" {
				under = "file"
			}
			switch {
			case c.want == 0:
				if !hasProblem(err, under) {
					t.Errorf("%q, file %v: want a problem under the key, got %v", c.value, fromFile, err)
				}
			case err != nil:
				t.Errorf("%q, file %v: %v", c.value, fromFile, err)
			case value(cfg) != c.want:
				t.Errorf("%q, file %v: %v", c.value, fromFile, value(cfg))
			}
		}
	}
	// Only serve reads it: the other commands do not check what they do not read.
	for _, purpose := range []Purpose{PurposeMigrate, PurposeInit} {
		src := validMigrateSource(t)
		src.Purpose = purpose
		src.Environ = append(src.Environ, variable+"=1h")
		if _, _, err := Load(src); hasProblem(err, name) {
			t.Errorf("purpose %v reports the key: %v", purpose, err)
		}
	}
}
