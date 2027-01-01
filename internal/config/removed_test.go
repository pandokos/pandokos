package config

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/testutil"
)

// TestRemovedKeys is T-2108: a key of an earlier version that is set, and a tenant: target of a group rule, are
// problems that say what to use.
func TestRemovedKeys(t *testing.T) {
	const key = "tenancy.pinned_tenant"
	const want = "removed in v1.0.0: set tenancy.pinned_organization to the organization of the tenant"
	const env = "PANDOKOS_TENANCY_PINNED_TENANT"
	const tenantID = "0194d3c6-9a52-7c3e-8f4b-2d9a5c1e7b60"

	refused := func(t *testing.T, src Source) {
		t.Helper()
		_, _, err := Load(src)
		if got, ok := problemMessage(err, key); !ok || got != want {
			t.Errorf("problem under %s is %q (%v), want %q", key, got, err, want)
		}
	}
	t.Run("in the file", func(t *testing.T) {
		src := validSource(t)
		src.File = writeFile(t, "tenancy:\n  pinned_tenant: "+tenantID+"\n")
		refused(t, src)
	})
	t.Run("in the environment", func(t *testing.T) {
		src := validSource(t)
		src.Environ = append(src.Environ, env+"="+tenantID)
		refused(t, src)
	})
	t.Run("empty in the environment", func(t *testing.T) {
		src := validSource(t)
		src.Environ = append(src.Environ, env+"=")
		refused(t, src)
	})
	t.Run("out of the key registry", func(t *testing.T) {
		for _, k := range Keys() {
			if k.Name == key {
				t.Errorf("Keys() still lists %s", key)
			}
		}
		if _, ok := Fingerprint(Defaults())[key]; ok {
			t.Errorf("the settings fingerprint still holds %s", key)
		}
	})

	oidc := []string{
		"PANDOKOS_AUTH_OIDC_ENABLED=true", "PANDOKOS_AUTH_OIDC_ISSUER=https://idp.example.test/", "PANDOKOS_AUTH_OIDC_CLIENT_ID=pandokos",
		"PANDOKOS_AUTH_OIDC_CLIENT_SECRET_FILE=" + testutil.WriteSecret(t, "oidc", "a-client-secret-of-enough-bytes"),
		"PANDOKOS_AUTH_PUBLIC_ORIGIN=https://admin.example.test",
	}
	load := func(t *testing.T, mappings string) error {
		t.Helper()
		src := validSource(t)
		src.Environ = append(append(src.Environ, oidc...), "PANDOKOS_AUTH_OIDC_GROUP_MAPPINGS="+mappings)
		_, _, err := Load(src)
		return err
	}
	t.Run("a tenant target of a group rule", func(t *testing.T) {
		err := load(t, "platform:platform-admin=admins,tenant:acme:tenant-admin=acme-admins")
		want := "mapping 2: tenant: targets were removed in v1.0.0: an organization gives roles to its own people; " +
			"a platform mapping is platform:<role>=<group>"
		got, ok := problemMessage(err, "auth.oidc.group_mappings")
		if !ok || !strings.Contains(got, want) {
			t.Errorf("problem under auth.oidc.group_mappings is %q (%v), want %q", got, err, want)
		}
	})
	t.Run("platform targets still parse", func(t *testing.T) {
		if err := load(t, "platform:platform-admin=admins,platform:platform-auditor=cn=auditors,ou=x"); err != nil {
			t.Errorf("Load: %v", err)
		}
	})
	t.Run("a role that no person holds is no target", func(t *testing.T) {
		if got, ok := problemMessage(load(t, "platform:platform-metrics=scrapers"), "auth.oidc.group_mappings"); !ok || !strings.Contains(got, "a role that a user cannot hold") {
			t.Errorf("problem under auth.oidc.group_mappings is %q (%v)", got, ok)
		}
	})
}

// TestRemovedModelDigest: the pin of the model is gone. A file or an environment that still sets it is refused with
// the name of the key that pins the recognizer, whatever the value.
func TestRemovedModelDigest(t *testing.T) {
	const key = "pseudonymization.recognizer.model_digest"
	const want = "removed in v1.0.0: set pseudonymization.recognizer.digest to the digest of the recognizer, not of its model"
	const env = "PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_MODEL_DIGEST"
	pin := "sha256:" + strings.Repeat("0a", 32)
	for name, set := range map[string]func(*Source){
		"in the file": func(s *Source) {
			s.File = writeFile(t, "pseudonymization:\n  recognizer:\n    model_digest: "+pin+"\n")
		},
		"in the environment":       func(s *Source) { s.Environ = append(s.Environ, env+"="+pin) },
		"empty in the environment": func(s *Source) { s.Environ = append(s.Environ, env+"=") },
	} {
		t.Run(name, func(t *testing.T) {
			src := validSource(t)
			set(&src)
			_, _, err := Load(src)
			if got, ok := problemMessage(err, key); !ok || got != want {
				t.Errorf("problem under %s is %q (%v), want %q", key, got, err, want)
			}
		})
	}
	for _, k := range Keys() {
		if k.Name == key {
			t.Errorf("Keys() still lists %s", key)
		}
	}
}
