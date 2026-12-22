package config

import (
	"fmt"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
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
				if k.Name != brokerNetworksKey {
					t.Errorf("%s: only the broker's section has a hyphen", k.Name)
				}
			}
		}
		if hyphens != 1 {
			t.Errorf("%d keys with a hyphen, want 1", hyphens)
		}
	})
}
