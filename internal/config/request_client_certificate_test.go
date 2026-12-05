package config

import (
	"strings"
	"testing"
)

const (
	envRequestClientCert = "PANDOKOS_LISTENERS_INFERENCE_TLS_REQUEST_CLIENT_CERTIFICATE"
	keyRequestClientCert = "listeners.inference.tls.request_client_certificate"
	keyAdminRequestCert  = "listeners.admin.tls.request_client_certificate"
)

// TestRequestClientCertificateKey is T-1338: the key defaults to false, needs the listener's certificate and key,
// is refused on the administration listener, has installation scope and is in the settings fingerprint, and the
// two keys of the certificate credential of sprint 8.3 are unknown keys again.
func TestRequestClientCertificateKey(t *testing.T) {
	cert, key := validPair(t)
	cE, kE, _ := tlsKeys("inference")
	tlsEnv := []string{cE + "=" + cert, kE + "=" + key}
	load := func(env ...string) (*Config, []Warning, error) {
		src := validSource(t)
		src.Environ = append(src.Environ, env...)
		return Load(src)
	}

	t.Run("default: false", func(t *testing.T) {
		if Defaults().Listeners.Inference.TLS.RequestClientCertificate {
			t.Error("the default is true")
		}
		c, _, err := load(tlsEnv...)
		if err != nil {
			t.Fatal(err)
		}
		if c.Listeners.Inference.TLS.RequestClientCertificate {
			t.Error("not set, but true")
		}
	})
	t.Run("set with the certificate and key", func(t *testing.T) {
		c, _, err := load(append(tlsEnv, envRequestClientCert+"=true")...)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if !c.Listeners.Inference.TLS.RequestClientCertificate {
			t.Error("the key is not set")
		}
	})
	t.Run("false needs nothing", func(t *testing.T) {
		if _, _, err := load(envRequestClientCert + "=false"); err != nil {
			t.Fatalf("false without a certificate: %v", err)
		}
	})
	t.Run("true needs the listener's certificate and key", func(t *testing.T) {
		_, _, err := load(envRequestClientCert + "=true")
		if !hasProblem(err, keyRequestClientCert) {
			t.Fatalf("no certificate and key: %v", err)
		}
		_, _, err = load(cE+"="+cert, envRequestClientCert+"=true")
		if !hasProblem(err, keyRequestClientCert) && !hasProblem(err, "listeners.inference.tls.key_file") {
			t.Fatalf("certificate without key: %v", err)
		}
	})
	t.Run("not a boolean", func(t *testing.T) {
		if _, _, err := load(append(tlsEnv, envRequestClientCert+"=maybe")...); !hasProblem(err, keyRequestClientCert) {
			t.Fatalf("a value that is no boolean: %v", err)
		}
	})
	t.Run("refused on the administration listener", func(t *testing.T) {
		ac, ak, _ := tlsKeys("admin")
		_, _, err := load(append(tlsEnv, ac+"="+cert, ak+"="+key, "PANDOKOS_LISTENERS_ADMIN_TLS_REQUEST_CLIENT_CERTIFICATE=true")...)
		if !hasProblem(err, keyAdminRequestCert) {
			t.Fatalf("want a problem under %s, got %v", keyAdminRequestCert, err)
		}
		src := validSource(t)
		src.File = writeFile(t, "listeners:\n  admin:\n    tls:\n      request_client_certificate: true\n")
		if _, _, err := Load(src); !hasProblem(err, keyAdminRequestCert) {
			t.Fatalf("in a file: want a problem under %s, got %v", keyAdminRequestCert, err)
		}
	})

	t.Run("scope: installation, in the fingerprint", func(t *testing.T) {
		if got := scopeOf(keyRequestClientCert); got != ScopeInstallation {
			t.Errorf("scope = %v, want installation", got)
		}
		base := Fingerprint(Defaults())
		if _, ok := base[keyRequestClientCert]; !ok {
			t.Fatalf("no entry of %s in the fingerprint", keyRequestClientCert)
		}
		c := Defaults()
		c.Listeners.Inference.TLS.RequestClientCertificate = true
		got := Fingerprint(c)
		if got[keyRequestClientCert] == base[keyRequestClientCert] || FingerprintDigest(got) == FingerprintDigest(base) {
			t.Error("setting the key does not change the fingerprint")
		}
	})

	t.Run("client_ca_file and client_max_lifetime are unknown keys", func(t *testing.T) {
		for _, name := range []string{"listeners.inference.tls.client_ca_file", "listeners.inference.tls.client_max_lifetime"} {
			for _, k := range keyTable {
				if k.Name == name {
					t.Errorf("%s is still a key", name)
				}
			}
		}
		for _, member := range []string{"client_ca_file: /x/ca.pem", "client_max_lifetime: 1h"} {
			src := validSource(t)
			src.File = writeFile(t, "listeners:\n  inference:\n    tls:\n      "+member+"\n")
			_, _, err := Load(src)
			if !hasProblem(err, "file") {
				t.Errorf("%s: want an unknown key, got %v", member, err)
				continue
			}
			if msg, _ := problemMessage(err, "file"); !strings.Contains(msg, "unknown key") {
				t.Errorf("%s: problem %q", member, msg)
			}
		}
	})
}
