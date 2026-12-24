package config

import (
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testcert"
)

const recognizerKey = "pseudonymization.recognizer."

// recognizerSource is a valid serve configuration with the keys of the recognizer, given by their name after the
// prefix.
func recognizerSource(t *testing.T, keys map[string]string) Source {
	t.Helper()
	src := validSource(t)
	for k, v := range keys {
		src.Environ = append(src.Environ, "PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_"+strings.ToUpper(strings.ReplaceAll(k, ".", "_"))+"="+v)
	}
	return src
}

// TestRecognizerConfiguration is T-1882: the keys of the recognizer, their defaults and environment names, each rule
// of the design, and no message that quotes the address or a path.
func TestRecognizerConfiguration(t *testing.T) {
	caFile, certFile, keyFile := testcert.Files(t, []string{"recognizer.example"}, nil)
	const host = "secret-host.example"
	missing := filepath.Join(t.TempDir(), "no-such-file")
	notPEM := filepath.Join(t.TempDir(), "not-pem-file")
	if err := os.WriteFile(notPEM, []byte("nothing"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Run("the keys, their environment names and their defaults", func(t *testing.T) {
		want := map[string]struct{ env, def string }{
			"address":              {"PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_ADDRESS", ""},
			"local_networks":       {"PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_LOCAL_NETWORKS", ""},
			"tls.ca_file":          {"PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_TLS_CA_FILE", ""},
			"tls.client_cert_file": {"PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_TLS_CLIENT_CERT_FILE", ""},
			"tls.client_key_file":  {"PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_TLS_CLIENT_KEY_FILE", ""},
			"request_timeout":      {"PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_REQUEST_TIMEOUT", "10s"},
			"max_request_bytes":    {"PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_MAX_REQUEST_BYTES", "262144"},
			"model_digest":         {"PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_MODEL_DIGEST", ""},
		}
		found := 0
		for _, k := range Keys() {
			name, ok := strings.CutPrefix(k.Name, recognizerKey)
			if !ok {
				continue
			}
			found++
			w := want[name]
			if k.Env != w.env || k.Default != w.def || k.Type == "" || k.Description == "" {
				t.Errorf("%s: %+v, want env %s and default %q", k.Name, k, w.env, w.def)
			}
		}
		if found != len(want) {
			t.Errorf("%d keys of the recognizer in Keys(), want %d", found, len(want))
		}
		c, _ := mustLoad(t, validSource(t))
		r := c.Pseudonymization.Recognizer
		if r.Address != "" || r.URL != nil || len(r.Networks) != 0 || time.Duration(r.RequestTimeout) != 10*time.Second || r.MaxRequestBytes != 262144 {
			t.Errorf("defaults: %+v", r)
		}
	})

	t.Run("http", func(t *testing.T) {
		c, _ := mustLoad(t, recognizerSource(t, map[string]string{
			"address": "http://recognizer:8090", "local_networks": "172.31.254.3/29,fd00:1:2::9/64",
			"request_timeout": "100ms", "max_request_bytes": "20480", "model_digest": "sha256:" + strings.Repeat("0a", 32),
		}))
		r := c.Pseudonymization.Recognizer
		want := []netip.Prefix{netip.MustParsePrefix("172.31.254.0/29"), netip.MustParsePrefix("fd00:1:2::/64")}
		if r.URL == nil || r.URL.String() != "http://recognizer:8090" || !slices.Equal(r.Networks, want) ||
			r.TLS.Certificate != nil || r.MaxRequestBytes != 20480 || time.Duration(r.RequestTimeout) != 100*time.Millisecond {
			t.Errorf("%+v", r)
		}
	})

	t.Run("https", func(t *testing.T) {
		keys := map[string]string{"address": "https://recognizer.example:8090", "tls.client_cert_file": certFile,
			"tls.client_key_file": keyFile, "request_timeout": "120s", "max_request_bytes": "1048576"}
		c, _ := mustLoad(t, recognizerSource(t, keys))
		if r := c.Pseudonymization.Recognizer; r.URL == nil || r.TLS.Certificate == nil || r.TLS.RootCAs != nil {
			t.Errorf("without a CA file: %+v", r)
		}
		keys["tls.ca_file"] = caFile
		c, _ = mustLoad(t, recognizerSource(t, keys))
		if r := c.Pseudonymization.Recognizer; r.TLS.RootCAs == nil || r.TLS.Certificate == nil {
			t.Errorf("with a CA file: %+v", r)
		}
	})

	t.Run("from the file", func(t *testing.T) {
		src := validSource(t)
		src.File = writeFile(t, "pseudonymization:\n  recognizer:\n    address: http://127.0.0.1:8090\n    local_networks: [\"10.0.0.0/8\"]\n")
		c, _ := mustLoad(t, src)
		if r := c.Pseudonymization.Recognizer; r.URL == nil || r.URL.Host != "127.0.0.1:8090" || len(r.Networks) != 1 {
			t.Errorf("%+v", r)
		}
	})

	refused := func(t *testing.T, keys map[string]string, key string, forbidden ...string) string {
		t.Helper()
		_, _, err := Load(recognizerSource(t, keys))
		msg, ok := problemMessage(err, recognizerKey+key)
		if !ok || msg == "" {
			t.Errorf("%v: no problem of %s: %v", keys, key, err)
			return ""
		}
		for _, f := range forbidden {
			if f != "" && strings.Contains(err.Error(), f) {
				t.Errorf("%s: the error quotes %q", key, f)
			}
		}
		return msg
	}

	t.Run("a key without the address", func(t *testing.T) {
		for key, value := range map[string]string{
			"local_networks": "10.0.0.0/8", "tls.ca_file": caFile, "tls.client_cert_file": certFile, "tls.client_key_file": keyFile,
			"request_timeout": "11s", "max_request_bytes": "2048", "model_digest": "sha256:" + strings.Repeat("0a", 32),
		} {
			if msg := refused(t, map[string]string{key: value}, key, value); msg != "" && !strings.Contains(msg, recognizerKey+"address") {
				t.Errorf("%s: %q does not name the address key", key, msg)
			}
		}
	})

	t.Run("the address", func(t *testing.T) {
		for _, bad := range []string{
			host + ":8090", "ftp://" + host, "http://", "http://user:pw@" + host, "http://" + host + "/v1", "http://" + host + "?a=1",
			"http://" + host + "#f", "http://" + host + ":0", "http://" + host + ":70000", "http://" + host + ":port", "http://" + host + " :1",
		} {
			refused(t, map[string]string{"address": bad}, "address", host, "user:pw")
		}
	})

	t.Run("TLS", func(t *testing.T) {
		https := "https://" + host
		both := map[string]string{"address": https, "tls.client_cert_file": certFile, "tls.client_key_file": keyFile}
		with := func(key, value string) map[string]string {
			m := map[string]string{}
			for k, v := range both {
				m[k] = v
			}
			m[key] = value
			return m
		}
		refused(t, map[string]string{"address": https}, "tls.client_cert_file", host)
		refused(t, map[string]string{"address": https}, "tls.client_key_file", host)
		refused(t, map[string]string{"address": https, "tls.client_cert_file": certFile}, "tls.client_key_file", certFile)
		refused(t, with("tls.client_cert_file", missing), "tls.client_cert_file", missing, host)
		refused(t, with("tls.client_key_file", missing), "tls.client_key_file", missing, host)
		refused(t, with("tls.ca_file", missing), "tls.ca_file", missing)
		refused(t, with("tls.ca_file", notPEM), "tls.ca_file", notPEM)
		// A certificate where its key belongs: the pair does not load.
		if _, _, err := Load(recognizerSource(t, with("tls.client_key_file", certFile))); err == nil || strings.Contains(err.Error(), certFile) {
			t.Errorf("a key file that holds a certificate: %v", err)
		}
		for key, file := range map[string]string{"tls.ca_file": caFile, "tls.client_cert_file": certFile, "tls.client_key_file": keyFile} {
			refused(t, map[string]string{"address": "http://127.0.0.1:8090", key: file}, key, file)
		}
	})

	t.Run("networks, ranges and the digest", func(t *testing.T) {
		base := func(key, value string) map[string]string {
			return map[string]string{"address": "http://" + host, key: value}
		}
		for key, values := range map[string][]string{
			"local_networks":    {"10.0.0.1", "10.0.0.0/33", "recognizer", "10.0.0.0/8,nothing"},
			"request_timeout":   {"99ms", "121s", "0s", "-1s", "soon"},
			"max_request_bytes": {"1023", "20479", "1048577", "0", "-1", "many"},
			"model_digest": {strings.Repeat("0a", 32), "sha256:" + strings.Repeat("0a", 31), "sha256:" + strings.Repeat("0g", 32),
				"sha512:" + strings.Repeat("0a", 32), "sha256:" + strings.Repeat("0a", 33)},
		} {
			for _, v := range values {
				refused(t, base(key, v), key, host)
			}
		}
	})
}
