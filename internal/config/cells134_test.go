//go:build sprint134

package config

import (
	"reflect"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

func valueOf(c *Config, key string) string {
	return flatten(reflect.ValueOf(c), "", map[string]string{})[key]
}

// TestPinnedOrganization is T-1585: tenancy.pinned_organization accepts the canonical text of an organization ID
// only, both keys set is refused on the key of the tenant, the tenant key alone loads with a warning, and no message
// quotes a value.
func TestPinnedOrganization(t *testing.T) {
	const pinned = "tenancy.pinned_organization"
	const legacy = "tenancy.pinned_tenant"
	org := "0194d3c6-9a52-7c3e-8f4b-2d9a5c1e7b61"
	ten := "0194d3c6-9a52-7c3e-8f4b-2d9a5c1e7b60"

	t.Run("the key exists, empty by default, in the fingerprint and in Keys", func(t *testing.T) {
		if v := valueOf(Defaults(), pinned); v != "" {
			t.Errorf("default %q, want empty (a pool cell)", v)
		}
		if _, ok := Fingerprint(Defaults())[pinned]; !ok {
			t.Errorf("no fingerprint entry for %s", pinned)
		}
		found := false
		for _, k := range Keys() {
			if k.Name == pinned && k.Env == "PANDOKOS_TENANCY_PINNED_ORGANIZATION" && k.Type != "" && k.Description != "" {
				found = true
			}
		}
		if !found {
			t.Errorf("Keys() has no complete row for %s with the environment name PANDOKOS_TENANCY_PINNED_ORGANIZATION", pinned)
		}
	})

	t.Run("an ID is accepted and pins the organization", func(t *testing.T) {
		src := validSource(t)
		src.Environ = append(src.Environ, "PANDOKOS_TENANCY_PINNED_ORGANIZATION="+org)
		c, ws, err := Load(src)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		id, _ := organization.ParseID(org)
		if p := c.Pin(); p.Kind() != tenant.PinOrganization || p.Organization() != id {
			t.Errorf("Pin: kind %v, organization %v; want the organization %v", p.Kind(), p.Organization(), id)
		}
		for _, w := range ws {
			if w.Key == legacy {
				t.Errorf("a warning on %s for a cell pinned by organization: %v", legacy, w)
			}
		}
	})

	for _, bad := range []string{"acme", "0194d3c6-9a52-7c3e-8f4b", "0194D3C6-9A52-7C3E-8F4B-2D9A5C1E7B61", "0194d3c69a527c3e8f4b2d9a5c1e7b61", "00000000-0000-0000-0000-000000000000"} {
		t.Run("invalid "+bad, func(t *testing.T) {
			src := validSource(t)
			src.Environ = append(src.Environ, "PANDOKOS_TENANCY_PINNED_ORGANIZATION="+bad)
			_, _, err := Load(src)
			if !hasProblem(err, pinned) {
				t.Fatalf("want a problem under %s, got %v", pinned, err)
			}
			if msg, _ := problemMessage(err, pinned); strings.Contains(msg, bad) && len(bad) > 8 {
				t.Errorf("the message repeats the value: %q", msg)
			}
		})
	}

	t.Run("both keys set is refused", func(t *testing.T) {
		src := validSource(t)
		src.Environ = append(src.Environ, "PANDOKOS_TENANCY_PINNED_ORGANIZATION="+org, "PANDOKOS_TENANCY_PINNED_TENANT="+ten)
		_, _, err := Load(src)
		msg, ok := problemMessage(err, legacy)
		if !ok || !strings.Contains(msg, "tenancy.pinned_organization") {
			t.Fatalf("want a problem on %s that says to set tenancy.pinned_organization only, got %v", legacy, err)
		}
		if strings.Contains(msg, ten) || strings.Contains(msg, org) {
			t.Errorf("the message quotes a value: %q", msg)
		}
	})

	t.Run("the tenant key alone loads with a deprecation warning and still pins the tenant", func(t *testing.T) {
		src := validSource(t)
		src.Environ = append(src.Environ, "PANDOKOS_TENANCY_PINNED_TENANT="+ten)
		c, ws, err := Load(src)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		var got string
		for _, w := range ws {
			if w.Key == legacy {
				got = w.Message
			}
		}
		if got == "" || !strings.Contains(got, "deprecated") || !strings.Contains(got, "tenancy.pinned_organization") || strings.Contains(got, ten) {
			t.Errorf("warning on %s: %q, want one that says deprecated, names tenancy.pinned_organization and quotes no value", legacy, got)
		}
		if p := c.Pin(); p.Kind() != tenant.PinTenant || p.ID().String() != ten {
			t.Errorf("Pin: kind %v, tenant %v; want the tenant pin of v0.4", p.Kind(), p.ID())
		}
	})
}

// TestOrganizationTransitKeys is T-1618 (the transit keys): vault.kek.transit.organization_keys.enabled needs the transit
// provider and vault.kek.transit.organization_keys.prefix has a format and is not the installation's key name.
func TestOrganizationTransitKeys(t *testing.T) {
	const enabled = "vault.kek.transit.organization_keys.enabled"
	const prefix = "vault.kek.transit.organization_keys.prefix"

	t.Run("defaults and keys", func(t *testing.T) {
		d := Defaults()
		if valueOf(d, enabled) != "false" || valueOf(d, prefix) != "pandokos-org-" {
			t.Errorf("defaults: enabled %q, prefix %q; want false and pandokos-org-", valueOf(d, enabled), valueOf(d, prefix))
		}
		for _, k := range []string{enabled, prefix} {
			if _, ok := Fingerprint(d)[k]; !ok {
				t.Errorf("no fingerprint entry for %s", k)
			}
		}
	})

	with := func(t *testing.T, extra ...string) (*Config, error) {
		t.Helper()
		src := transitSource(t, "token")
		src.Environ = append(src.Environ, extra...)
		c, _, err := Load(src)
		return c, err
	}

	t.Run("enabled with the transit provider", func(t *testing.T) {
		c, err := with(t, "PANDOKOS_VAULT_KEK_TRANSIT_ORGANIZATION_KEYS_ENABLED=true")
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if valueOf(c, enabled) != "true" || valueOf(c, prefix) != "pandokos-org-" {
			t.Errorf("enabled %q, prefix %q", valueOf(c, enabled), valueOf(c, prefix))
		}
	})

	t.Run("enabled without the transit provider is refused", func(t *testing.T) {
		src := validSource(t)
		src.Environ = append(src.Environ, "PANDOKOS_VAULT_KEK_TRANSIT_ORGANIZATION_KEYS_ENABLED=true")
		_, _, err := Load(src)
		if !hasProblem(err, enabled) {
			t.Errorf("want a problem under %s, got %v", enabled, err)
		}
	})

	for _, bad := range []string{"-org-", "pandokos org", "pandokos/org-", strings.Repeat("a", 41), "é-"} {
		t.Run("invalid prefix "+bad, func(t *testing.T) {
			_, err := with(t, "PANDOKOS_VAULT_KEK_TRANSIT_ORGANIZATION_KEYS_ENABLED=true", "PANDOKOS_VAULT_KEK_TRANSIT_ORGANIZATION_KEYS_PREFIX="+bad)
			msg, ok := problemMessage(err, prefix)
			if !ok {
				t.Fatalf("want a problem under %s, got %v", prefix, err)
			}
			if strings.Contains(msg, bad) && len(bad) > 8 {
				t.Errorf("the message repeats the value: %q", msg)
			}
		})
	}

	t.Run("a prefix that equals the installation's key name, or of which the key name is a continuation, is refused", func(t *testing.T) {
		for name, prefixValue := range map[string]string{"equal": "pandokos", "the key name continues it": "pando"} {
			_, err := with(t, "PANDOKOS_VAULT_KEK_TRANSIT_ORGANIZATION_KEYS_ENABLED=true", "PANDOKOS_VAULT_KEK_TRANSIT_ORGANIZATION_KEYS_PREFIX="+prefixValue)
			if !hasProblem(err, prefix) {
				t.Errorf("%s: want a problem under %s, got %v", name, prefix, err)
			}
		}
		if _, err := with(t, "PANDOKOS_VAULT_KEK_TRANSIT_ORGANIZATION_KEYS_ENABLED=true", "PANDOKOS_VAULT_KEK_TRANSIT_ORGANIZATION_KEYS_PREFIX=pandokos-org-"); err != nil {
			t.Errorf("the default prefix beside the key name pandokos: %v", err)
		}
	})
}
