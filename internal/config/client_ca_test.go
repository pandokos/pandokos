package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testcert"
)

const (
	envClientCA  = "PANDOKOS_LISTENERS_INFERENCE_TLS_CLIENT_CA_FILE"
	envClientMax = "PANDOKOS_LISTENERS_INFERENCE_TLS_CLIENT_MAX_LIFETIME"
	keyClientCA  = "listeners.inference.tls.client_ca_file"
	keyClientMax = "listeners.inference.tls.client_max_lifetime"
)

func writeBundle(t *testing.T, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "client-ca.pem")
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestClientCAKeys is T-1315: the bundle needs the listener's certificate, an unreadable, empty,
// non-authority or expired bundle is refused, the expiry is warned, the lifetime has bounds.
func TestClientCAKeys(t *testing.T) {
	cert, key := validPair(t)
	cE, kE, _ := tlsKeys("inference")
	tlsEnv := []string{cE + "=" + cert, kE + "=" + key}
	ca, err := testcert.NewCA(30 * 24 * time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	other, _ := testcert.NewCA(60 * 24 * time.Hour)
	expiredCA, _ := testcert.NewCA(-time.Hour)
	soonCA, _ := testcert.NewCA(5 * 24 * time.Hour)
	leafPEM, _, err := ca.IssueClient([]string{"spiffe://example.org/a"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	load := func(t *testing.T, env ...string) (*Config, []Warning, error) {
		src := validSource(t)
		src.Environ = append(src.Environ, env...)
		return Load(src)
	}

	t.Run("default: off", func(t *testing.T) {
		c, _, err := load(t, tlsEnv...)
		if err != nil {
			t.Fatal(err)
		}
		if c.Listeners.Inference.TLS.ClientCAFile != "" || time.Duration(c.Listeners.Inference.TLS.ClientMaxLifetime) != 0 {
			t.Errorf("defaults: %+v", c.Listeners.Inference.TLS)
		}
	})
	t.Run("valid bundle with two authorities", func(t *testing.T) {
		f := writeBundle(t, ca.Bundle(other))
		c, ws, err := load(t, append(tlsEnv, envClientCA+"="+f)...)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if c.Listeners.Inference.TLS.ClientCAFile != f {
			t.Errorf("ClientCAFile = %q", c.Listeners.Inference.TLS.ClientCAFile)
		}
		for _, w := range ws {
			if w.Key == keyClientCA {
				t.Errorf("unexpected warning %q", w.Message)
			}
		}
	})
	t.Run("needs the listener's certificate and key", func(t *testing.T) {
		f := writeBundle(t, ca.Bundle())
		_, _, err := load(t, envClientCA+"="+f)
		if !hasProblem(err, keyClientCA) {
			t.Fatalf("no certificate and key: %v", err)
		}
		_, _, err = load(t, cE+"="+cert, envClientCA+"="+f) // the key is missing too
		if !hasProblem(err, keyClientCA) && !hasProblem(err, "listeners.inference.tls.key_file") {
			t.Fatalf("certificate without key: %v", err)
		}
	})
	refused := map[string][]byte{
		"empty file":               {},
		"no certificate":           []byte("not a certificate\n"),
		"a leaf, not an authority": leafPEM,
		"expired authority":        expiredCA.Bundle(),
		"one good, one expired":    ca.Bundle(expiredCA),
		"one good, one leaf":       append(ca.Bundle(), leafPEM...),
	}
	for name, data := range refused {
		t.Run("refused: "+name, func(t *testing.T) {
			f := writeBundle(t, data)
			_, _, err := load(t, append(tlsEnv, envClientCA+"="+f)...)
			msg, ok := problemMessage(err, keyClientCA)
			if !ok {
				t.Fatalf("want a problem under %s, got %v", keyClientCA, err)
			}
			if strings.Contains(err.Error(), "BEGIN") {
				t.Error("the error holds file content")
			}
			_ = msg
		})
	}
	t.Run("refused: unreadable", func(t *testing.T) {
		_, _, err := load(t, append(tlsEnv, envClientCA+"=/nonexistent/ca.pem")...)
		msg, ok := problemMessage(err, keyClientCA)
		if !ok || !strings.HasPrefix(msg, "cannot read the file: ") {
			t.Fatalf("problem %q (%v)", msg, ok)
		}
	})
	t.Run("expiry warning 14 days before", func(t *testing.T) {
		f := writeBundle(t, soonCA.Bundle(ca))
		c, ws, err := load(t, append(tlsEnv, envClientCA+"="+f)...)
		if err != nil {
			t.Fatal(err)
		}
		if c.Listeners.Inference.TLS.ClientCAFile != f {
			t.Error("the bundle was not accepted")
		}
		found := false
		for _, w := range ws {
			if w.Key == keyClientCA && strings.Contains(w.Message, "expires") {
				found = true
			}
		}
		if !found {
			t.Errorf("no expiry warning: %+v", ws)
		}
	})
	t.Run("migrate and init purposes do not open the file", func(t *testing.T) {
		for _, src := range []Source{validMigrateSource(t), validInitSource(t)} {
			src.Environ = append(src.Environ, envClientCA+"=/nonexistent/ca.pem")
			if _, _, err := Load(src); hasProblem(err, keyClientCA) && strings.HasPrefix(problemMessageOr(err, keyClientCA), "cannot read") {
				t.Errorf("the file was opened for purpose %v: %v", src.Purpose, err)
			}
		}
	})

	t.Run("lifetime bounds", func(t *testing.T) {
		ok := map[string]time.Duration{"0": 0, "1m": time.Minute, "90m": 90 * time.Minute, "8760h": 8760 * time.Hour}
		for in, want := range ok {
			c, _, err := load(t, envClientMax+"="+in)
			if err != nil {
				t.Errorf("%s: %v", in, err)
				continue
			}
			if got := time.Duration(c.Listeners.Inference.TLS.ClientMaxLifetime); got != want {
				t.Errorf("%s: %v, want %v", in, got, want)
			}
		}
		for _, in := range []string{"30s", "59s", "8761h", "-1h", "forever"} {
			if _, _, err := load(t, envClientMax+"="+in); !hasProblem(err, keyClientMax) {
				t.Errorf("%s: want a problem under %s, got %v", in, keyClientMax, err)
			}
		}
	})
}

func problemMessageOr(err error, key string) string {
	m, _ := problemMessage(err, key)
	return m
}
