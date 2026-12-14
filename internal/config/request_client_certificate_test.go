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
// is a key of the administration listener too, which also needs tokens.admin_listener (T-1498), has installation scope and is in the settings fingerprint, and the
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
	t.Run("on the administration listener: needs its certificate, key and tokens.admin_listener", func(t *testing.T) {
		// T-1498: sprint 13.2 makes the key a key of the administration listener too.
		ac, ak, _ := tlsKeys("admin")
		adminTLS := []string{ac + "=" + cert, ak + "=" + key}
		tokens := []string{"PANDOKOS_TOKENS_ENABLED=true", "PANDOKOS_TOKENS_ADMIN_LISTENER=true"}
		const envAdmin = "PANDOKOS_LISTENERS_ADMIN_TLS_REQUEST_CLIENT_CERTIFICATE"
		c, _, err := load(append(append(append([]string{}, adminTLS...), tokens...), envAdmin+"=true")...)
		if err != nil {
			t.Fatalf("with the certificate, the key and tokens.admin_listener: %v", err)
		}
		if !c.Listeners.Admin.TLS.RequestClientCertificate || c.Listeners.Inference.TLS.RequestClientCertificate {
			t.Error("the key of the administration listener is not set alone")
		}
		for name, env := range map[string][]string{
			"without the certificate":       append(append([]string{}, tokens...), envAdmin+"=true"),
			"without the key":               append(append([]string{ac + "=" + cert}, tokens...), envAdmin+"=true"),
			"without tokens.admin_listener": append(append([]string{}, adminTLS...), "PANDOKOS_TOKENS_ENABLED=true", envAdmin+"=true"),
			"with tokens off":               append(append([]string{}, adminTLS...), envAdmin+"=true"),
			"not a boolean":                 append(append(append([]string{}, adminTLS...), tokens...), envAdmin+"=maybe"),
		} {
			if _, _, err := load(env...); !hasProblem(err, keyAdminRequestCert) && !hasProblem(err, "listeners.admin.tls.key_file") {
				t.Errorf("%s: want a problem under %s, got %v", name, keyAdminRequestCert, err)
			}
		}
		src := validSource(t)
		src.File = writeFile(t, "listeners:\n  admin:\n    tls:\n      request_client_certificate: true\n")
		if _, _, err := Load(src); !hasProblem(err, keyAdminRequestCert) {
			t.Fatalf("in a file, with nothing else: want a problem under %s, got %v", keyAdminRequestCert, err)
		}
		if got := scopeOf(keyAdminRequestCert); got != ScopeInstallation {
			t.Errorf("scope of the key of the administration listener = %v, want installation", got)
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
