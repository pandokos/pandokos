package config

import (
	"strings"
	"testing"
)

// TestTenancyKeys is T-1284: the defaults of the two keys of the pin, a value that is not a UUID and a bad
// cell name are problems of their own keys, and both are in the settings fingerprint of the member registry.
func TestTenancyKeys(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		c := Defaults()
		if c.Tenancy.PinnedTenant != "" || c.Tenancy.CellName != "" {
			t.Fatalf("defaults: %+v, want both empty (a pool cell)", c.Tenancy)
		}
		c, _ = mustLoad(t, validSource(t))
		if c.Tenancy.PinnedTenant != "" || c.Tenancy.CellName != "" {
			t.Fatalf("loaded defaults: %+v", c.Tenancy)
		}
	})

	const pinned = "tenancy.pinned_tenant"
	const name = "tenancy.cell_name"
	uuid := "0194d3c6-9a52-7c3e-8f4b-2d9a5c1e7b60"
	valid := []struct{ key, env, value string }{
		{pinned, "PANDOKOS_TENANCY_PINNED_TENANT", uuid},
		{name, "PANDOKOS_TENANCY_CELL_NAME", "silo-acme"},
		{name, "PANDOKOS_TENANCY_CELL_NAME", "a"},
		{name, "PANDOKOS_TENANCY_CELL_NAME", strings.Repeat("a", 63)},
		{name, "PANDOKOS_TENANCY_CELL_NAME", "0a-b9"},
	}
	for _, v := range valid {
		t.Run("valid "+v.key+"="+v.value, func(t *testing.T) {
			src := validSource(t)
			src.Environ = append(src.Environ, v.env+"="+v.value)
			c, _, err := Load(src)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			got := c.Tenancy.PinnedTenant
			if v.key == name {
				got = c.Tenancy.CellName
			}
			if got != v.value {
				t.Errorf("%s = %q, want %q", v.key, got, v.value)
			}
		})
	}
	invalid := []struct{ key, env, value string }{
		{pinned, "PANDOKOS_TENANCY_PINNED_TENANT", "acme"},
		{pinned, "PANDOKOS_TENANCY_PINNED_TENANT", "0194d3c6-9a52-7c3e-8f4b"},
		{pinned, "PANDOKOS_TENANCY_PINNED_TENANT", "0194D3C6-9A52-7C3E-8F4B-2D9A5C1E7B60"}, // not canonical (upper case)
		{pinned, "PANDOKOS_TENANCY_PINNED_TENANT", "0194d3c69a527c3e8f4b2d9a5c1e7b60"},
		{pinned, "PANDOKOS_TENANCY_PINNED_TENANT", "00000000-0000-0000-0000-000000000000"},
		{name, "PANDOKOS_TENANCY_CELL_NAME", "Silo"},
		{name, "PANDOKOS_TENANCY_CELL_NAME", "-silo"},
		{name, "PANDOKOS_TENANCY_CELL_NAME", "silo-"},
		{name, "PANDOKOS_TENANCY_CELL_NAME", "si lo"},
		{name, "PANDOKOS_TENANCY_CELL_NAME", "silo_1"},
		{name, "PANDOKOS_TENANCY_CELL_NAME", strings.Repeat("a", 64)},
	}
	for _, v := range invalid {
		t.Run("invalid "+v.key+"="+v.value, func(t *testing.T) {
			src := validSource(t)
			src.Environ = append(src.Environ, v.env+"="+v.value)
			_, _, err := Load(src)
			if !hasProblem(err, v.key) {
				t.Fatalf("want a problem under %s, got %v", v.key, err)
			}
			for _, k := range problemKeys(err) {
				if k != v.key {
					t.Errorf("unexpected problem under %s", k)
				}
			}
			if msg, _ := problemMessage(err, v.key); strings.Contains(msg, v.value) && len(v.value) > 8 {
				t.Errorf("the message repeats the value: %q", msg)
			}
		})
	}

	t.Run("both keys are in the fingerprint", func(t *testing.T) {
		base := Fingerprint(Defaults())
		for _, k := range []string{pinned, name} {
			if _, ok := base[k]; !ok {
				t.Fatalf("no fingerprint entry for %s", k)
			}
			c := Defaults()
			val := uuid
			if k == name {
				val = "silo-acme"
			}
			if err := findKey(t, k).set(c, val); err != nil {
				t.Fatal(err)
			}
			got := Fingerprint(c)
			if got[k] == base[k] {
				t.Errorf("setting %s does not change its entry", k)
			}
			for other, v := range base {
				if other != k && got[other] != v {
					t.Errorf("setting %s changed the entry of %s", k, other)
				}
			}
		}
	})
	t.Run("the keys are installation keys and the pin is read by serve, config check and tenant-move", func(t *testing.T) {
		for _, k := range []string{pinned, name, "listeners.inference.tls.client_max_lifetime"} {
			if scopeOf(k) != ScopeInstallation {
				t.Errorf("%s: scope %q, want installation", k, scopeOf(k))
			}
		}
		if scopeOf("listeners.inference.tls.client_ca_file") != ScopeInstance {
			t.Error("client_ca_file is a path, an instance key")
		}
	})
}

func findKey(t *testing.T, name string) keyDef {
	t.Helper()
	for _, k := range keyTable {
		if k.Name == name {
			return k
		}
	}
	t.Fatalf("no key %s", name)
	return keyDef{}
}
