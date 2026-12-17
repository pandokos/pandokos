//go:build sprint134

package config

import (
	"strings"
	"testing"
)

// TestOrganizationSigninKeys is T-1618 (the sign-in keys): auth.organization_oidc.enabled (default true) needs
// auth.public_origin or reads as disabled with a line in config check; auth.organization_oidc.private_hosts has the
// format of auth.oidc.private_hosts.
func TestOrganizationSigninKeys(t *testing.T) {
	const enabled = "auth.organization_oidc.enabled"
	const hosts = "auth.organization_oidc.private_hosts"

	t.Run("defaults and keys", func(t *testing.T) {
		d := Defaults()
		if valueOf(d, enabled) != "true" || valueOf(d, hosts) != "" {
			t.Errorf("defaults: enabled %q, private_hosts %q; want true and empty", valueOf(d, enabled), valueOf(d, hosts))
		}
		for _, k := range Keys() {
			if (k.Name == enabled || k.Name == hosts) && (k.Env == "" || k.Type == "" || k.Description == "") {
				t.Errorf("incomplete key %+v", k)
			}
		}
		for _, k := range []string{enabled, hosts} {
			if _, ok := Fingerprint(d)[k]; !ok {
				t.Errorf("no fingerprint entry for %s", k)
			}
		}
	})

	t.Run("without auth.public_origin the key reads as disabled and the warning says so", func(t *testing.T) {
		c, ws, err := Load(validSource(t))
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if valueOf(c, enabled) != "true" {
			t.Errorf("the key as set: %q", valueOf(c, enabled))
		}
		if c.OrganizationOIDCActive() {
			t.Error("organization sign-in is active with no auth.public_origin")
		}
		said := false
		for _, w := range ws {
			if w.Key == enabled && strings.Contains(w.Message, "auth.public_origin") {
				said = true
			}
		}
		if !said {
			t.Errorf("no warning on %s that names auth.public_origin: %v", enabled, ws)
		}
	})

	t.Run("only serve and config check say it: a default does not warn on every command", func(t *testing.T) {
		src := validSource(t)
		for _, name := range []string{"worker", "gateway,worker"} {
			role, err := ParseRoles(name)
			if err != nil {
				t.Fatal(err)
			}
			src.Roles = role
			if _, ws, err := Load(src); err != nil || hasKey(ws, enabled) {
				t.Errorf("roles %v: err %v, warning %v", role, err, hasKey(ws, enabled))
			}
		}
		for _, p := range []Purpose{PurposeMigrate, PurposeInit} {
			src := validInitSource(t)
			src.Purpose = p
			if _, ws, err := Load(src); err == nil && hasKey(ws, enabled) {
				t.Errorf("purpose %v warns about %s", p, enabled)
			}
		}
	})

	t.Run("with auth.public_origin it is active; switched off it is not and says nothing", func(t *testing.T) {
		src := validSource(t)
		src.Environ = append(src.Environ, "PANDOKOS_AUTH_PUBLIC_ORIGIN=https://pandokos.example.test")
		c, ws, err := Load(src)
		if err != nil || !c.OrganizationOIDCActive() {
			t.Fatalf("with an origin: err %v, active %v", err, c != nil && c.OrganizationOIDCActive())
		}
		for _, w := range ws {
			if w.Key == enabled {
				t.Errorf("a warning on %s with an origin: %v", enabled, w)
			}
		}
		src.Environ = append(src.Environ, "PANDOKOS_AUTH_ORGANIZATION_OIDC_ENABLED=false")
		c, ws, err = Load(src)
		if err != nil || c.OrganizationOIDCActive() {
			t.Fatalf("switched off: err %v, active %v", err, c != nil && c.OrganizationOIDCActive())
		}
		for _, w := range ws {
			if w.Key == enabled {
				t.Errorf("a warning on %s when it is switched off: %v", enabled, w)
			}
		}
	})

	t.Run("private_hosts follows the format of auth.oidc.private_hosts", func(t *testing.T) {
		src := validSource(t)
		src.Environ = append(src.Environ, "PANDOKOS_AUTH_ORGANIZATION_OIDC_PRIVATE_HOSTS=Idp.Internal.Example, keycloak.internal.example")
		c, _, err := Load(src)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if got := valueOf(c, hosts); got != "idp.internal.example,keycloak.internal.example" && got != "[idp.internal.example keycloak.internal.example]" {
			t.Errorf("private_hosts lower-cased: %q", got)
		}
		for _, bad := range []string{"10.0.0.1", "*.example", "has space.example", "-bad.example"} {
			src := validSource(t)
			src.Environ = append(src.Environ, "PANDOKOS_AUTH_ORGANIZATION_OIDC_PRIVATE_HOSTS="+bad)
			_, _, err := Load(src)
			msg, ok := problemMessage(err, hosts)
			if !ok {
				t.Errorf("%q: want a problem under %s, got %v", bad, hosts, err)
			} else if strings.Contains(msg, bad) {
				t.Errorf("%q: the message quotes the host: %q", bad, msg)
			}
		}
	})
}

func hasKey(ws []Warning, key string) bool {
	for _, w := range ws {
		if w.Key == key {
			return true
		}
	}
	return false
}
