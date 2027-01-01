package config

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/secret"
)

// Pseudonymization configures the module of the same name.
type Pseudonymization struct {
	Recognizer Recognizer     `yaml:"recognizer"`
	Gateway    ProtectedCalls `yaml:"gateway"`
}

// ProtectedCalls bounds the protection of the calls of the gateway.
type ProtectedCalls struct {
	ProtectTimeout        Duration `yaml:"protect_timeout"`
	MaxCharacters         int      `yaml:"max_characters"`
	MaxNewValues          int      `yaml:"max_new_values"`
	RecognizerConcurrency int      `yaml:"recognizer_concurrency"`
	RecognizerCache       int      `yaml:"recognizer_cache"`
}

// Recognizer configures the one recognizer of an installation; without an address there is none.
type Recognizer struct {
	Address         string        `yaml:"address"`
	LocalNetworks   []string      `yaml:"local_networks"`
	TLS             RecognizerTLS `yaml:"tls"`
	RequestTimeout  Duration      `yaml:"request_timeout"`
	MaxRequestBytes int           `yaml:"max_request_bytes"`
	Digest          string        `yaml:"digest"`

	RemovedRecognizer `yaml:",inline"`

	// Filled by Load.
	URL      *url.URL       `yaml:"-"`
	Networks []netip.Prefix `yaml:"-"`
}

// RecognizerTLS configures mutual TLS with a recognizer on another host.
type RecognizerTLS struct {
	CAFile         string `yaml:"ca_file"`
	ClientCertFile string `yaml:"client_cert_file"`
	ClientKeyFile  string `yaml:"client_key_file"`

	// Filled by Load.
	RootCAs     *x509.CertPool   `yaml:"-"`
	Certificate *tls.Certificate `yaml:"-"`
}

const recognizerPrefix = "pseudonymization.recognizer."

const gatewayPrefix = "pseudonymization.gateway."

// minRecognizerRequest holds the largest batch that the gateway sends to the recognizer: 3,000 characters of six
// bytes each at most, in up to 256 texts.
const minRecognizerRequest = 20480

func init() { keyTable = append(append(keyTable, recognizerKeys()...), protectedCallKeys()...) }

func protectedCallKeys() []keyDef {
	g := func(c *Config) *ProtectedCalls { return &c.Pseudonymization.Gateway }
	return []keyDef{
		serveDef(gatewayPrefix+"protect_timeout", "duration", "20s", "Time allowed to protect the request of one call, the recognizer included, from 1s to 120s",
			setDuration(func(c *Config) *Duration { return &g(c).ProtectTimeout })),
		serveDef(gatewayPrefix+"max_characters", "integer", "1000000", "Most characters of one protected call that are analysed, 1000 to 16000000",
			setInt(func(c *Config) *int { return &g(c).MaxCharacters })),
		serveDef(gatewayPrefix+"max_new_values", "integer", "2000", "Most new values that one call adds to a scope, 1 to 10000",
			setInt(func(c *Config) *int { return &g(c).MaxNewValues })),
		serveDef(gatewayPrefix+"recognizer_concurrency", "integer", "2", "Most requests at the recognizer at once, of protected calls and of the direct API, 1 to 64",
			setInt(func(c *Config) *int { return &g(c).RecognizerConcurrency })),
		serveDef(gatewayPrefix+"recognizer_cache", "integer", "67108864", "Memory in bytes for the answers of the recognizer about texts already read, 1048576 to 1073741824",
			setInt(func(c *Config) *int { return &g(c).RecognizerCache })),
	}
}

// validateProtectedCalls applies the ranges of the keys of the protected calls.
func validateProtectedCalls(c *Config) []Problem {
	var ps []Problem
	g := &c.Pseudonymization.Gateway
	if d := time.Duration(g.ProtectTimeout); d < time.Second || d > 120*time.Second {
		ps = append(ps, Problem{Key: gatewayPrefix + "protect_timeout", Message: "must be between 1s and 120s"})
	}
	for _, k := range []struct {
		name         string
		n, low, high int
	}{
		{"max_characters", g.MaxCharacters, 1000, 16000000},
		{"max_new_values", g.MaxNewValues, 1, 10000},
		{"recognizer_concurrency", g.RecognizerConcurrency, 1, 64},
		{"recognizer_cache", g.RecognizerCache, 1 << 20, 1 << 30},
	} {
		if k.n < k.low || k.n > k.high {
			ps = append(ps, Problem{Key: gatewayPrefix + k.name, Message: fmt.Sprintf("must be between %d and %d", k.low, k.high)})
		}
	}
	return ps
}

func recognizerKeys() []keyDef {
	r := func(c *Config) *Recognizer { return &c.Pseudonymization.Recognizer }
	return []keyDef{
		serveDef(recognizerPrefix+"address", "URL", "", "Address of the recognizer of personal data: http or https, a host and an optional port; empty: there is no recognizer",
			setString(func(c *Config) *string { return &r(c).Address })),
		serveDef(recognizerPrefix+"local_networks", "list", "", "Networks (CIDR prefixes, separated by commas in the environment), on the same host, on which the recognizer may be reached over http besides loopback",
			func(c *Config, v string) error { r(c).LocalNetworks = listValue(v); return nil }),
		serveDef(recognizerPrefix+"tls.ca_file", "path", "", "PEM file with the only certificate authorities trusted for the recognizer; https only",
			setString(func(c *Config) *string { return &r(c).TLS.CAFile })),
		serveDef(recognizerPrefix+"tls.client_cert_file", "path", "", "PEM file with the client certificate shown to the recognizer (required with https)",
			setString(func(c *Config) *string { return &r(c).TLS.ClientCertFile })),
		serveDef(recognizerPrefix+"tls.client_key_file", "path", "", "PEM file with the private key of the client certificate (required with https)",
			setString(func(c *Config) *string { return &r(c).TLS.ClientKeyFile })),
		serveDef(recognizerPrefix+"request_timeout", "duration", "10s", "Time allowed to one request to the recognizer, connection included, from 100ms to 120s",
			setDuration(func(c *Config) *Duration { return &r(c).RequestTimeout })),
		serveDef(recognizerPrefix+"max_request_bytes", "integer", "262144", "Largest body of a request sent to the recognizer, 20480 to 1048576",
			setInt(func(c *Config) *int { return &r(c).MaxRequestBytes })),
		serveDef(recognizerPrefix+"digest", "string", "", "When set, the only recognizer accepted: sha256: and 64 hexadecimal digits",
			setString(func(c *Config) *string { return &r(c).Digest })),
	}
}

var reDigest = regexp.MustCompile(`^sha256:[0-9a-fA-F]{64}$`)

// validateRecognizer applies the rules of the keys of the recognizer; only serve reads them. It fills the parsed
// address and networks. No message quotes the address, which may hold user information, or a file.
func validateRecognizer(c *Config) []Problem {
	var ps []Problem
	add := func(key, msg string) { ps = append(ps, Problem{Key: recognizerPrefix + key, Message: msg}) }
	r := &c.Pseudonymization.Recognizer
	d := Defaults().Pseudonymization.Recognizer

	if r.Address == "" {
		for _, k := range []struct {
			name string
			set  bool
		}{
			{"local_networks", len(r.LocalNetworks) > 0},
			{"tls.ca_file", r.TLS.CAFile != ""},
			{"tls.client_cert_file", r.TLS.ClientCertFile != ""},
			{"tls.client_key_file", r.TLS.ClientKeyFile != ""},
			{"request_timeout", r.RequestTimeout != d.RequestTimeout},
			{"max_request_bytes", r.MaxRequestBytes != d.MaxRequestBytes},
			{"digest", r.Digest != ""},
		} {
			if k.set {
				add(k.name, "must not be set without "+recognizerPrefix+"address")
			}
		}
		return ps
	}

	u, err := url.Parse(r.Address)
	switch {
	case err != nil || strings.ContainsAny(r.Address, " \t\r\n") || u.Host == "" || u.Hostname() == "":
		add("address", "must be a URL with a scheme and a host")
	case u.Scheme != "http" && u.Scheme != "https":
		add("address", "must be an http or https URL")
	case u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(r.Address, "#"):
		add("address", "must have no user information, path, query or fragment")
	default:
		if _, _, e := net.SplitHostPort(u.Host); e != nil && strings.Contains(u.Host, ":") && !strings.HasPrefix(u.Host, "[") {
			add("address", "must be a URL with a scheme and a host")
			break
		}
		if p := u.Port(); p != "" {
			if n, ok := atoiPort(p); !ok || n < 1 || n > 65535 {
				add("address", "must have a port between 1 and 65535")
				break
			}
		}
		r.URL = u
	}

	r.Networks = nil
	if slices.ContainsFunc(r.LocalNetworks, func(v string) bool {
		if v = strings.TrimSpace(v); v == "" {
			return false
		}
		p, err := netip.ParsePrefix(v)
		if err != nil {
			return true
		}
		r.Networks = append(r.Networks, p.Masked())
		return false
	}) {
		add("local_networks", "must be a list of networks in CIDR notation")
	}

	switch {
	case r.URL == nil:
	case r.URL.Scheme == "https":
		if r.TLS.ClientCertFile == "" {
			add("tls.client_cert_file", "must be set with an https address")
		}
		if r.TLS.ClientKeyFile == "" {
			add("tls.client_key_file", "must be set with an https address")
		}
	default:
		for _, k := range []struct{ name, value string }{
			{"tls.ca_file", r.TLS.CAFile}, {"tls.client_cert_file", r.TLS.ClientCertFile}, {"tls.client_key_file", r.TLS.ClientKeyFile},
		} {
			if k.value != "" {
				add(k.name, "must not be set with an http address")
			}
		}
	}

	if d := time.Duration(r.RequestTimeout); d < 100*time.Millisecond || d > 120*time.Second {
		add("request_timeout", "must be between 100ms and 120s")
	}
	if n := r.MaxRequestBytes; n < minRecognizerRequest || n > 1048576 {
		add("max_request_bytes", "must be between 20480 and 1048576")
	}
	if r.Digest != "" && !reDigest.MatchString(r.Digest) {
		add("digest", "must be sha256: followed by 64 hexadecimal digits")
	}
	return ps
}

// loadRecognizerSecrets reads the CA file and the client certificate and key of an https recognizer.
func loadRecognizerSecrets(c *Config) []Problem {
	r := &c.Pseudonymization.Recognizer
	if r.URL == nil || r.URL.Scheme != "https" {
		return nil
	}
	var ps []Problem
	read := func(key, path string) []byte {
		if path == "" {
			return nil // already a problem of validateRecognizer, or not set
		}
		f, err := os.Open(path) //nolint:gosec // the path is operator configuration
		var b []byte
		if err == nil {
			defer func() { _ = f.Close() }()
			if key == "tls.client_key_file" {
				ps = append(ps, openToOthers(recognizerPrefix+key, c.Security.StrictSecretFiles && secret.OpenToOthers(f))...)
			}
			b, err = io.ReadAll(f)
		}
		if err != nil {
			ps = append(ps, Problem{Key: recognizerPrefix + key, Message: "cannot read the file"})
		}
		return b
	}
	if b := read("tls.ca_file", r.TLS.CAFile); b != nil {
		pool := x509.NewCertPool()
		if pool.AppendCertsFromPEM(b) {
			r.TLS.RootCAs = pool
		} else {
			ps = append(ps, Problem{Key: recognizerPrefix + "tls.ca_file", Message: "must hold at least one PEM certificate"})
		}
	}
	certPEM := read("tls.client_cert_file", r.TLS.ClientCertFile)
	keyPEM := read("tls.client_key_file", r.TLS.ClientKeyFile)
	if certPEM != nil && keyPEM != nil {
		if pair, err := tls.X509KeyPair(certPEM, keyPEM); err != nil {
			ps = append(ps, Problem{Key: recognizerPrefix + "tls.client_key_file", Message: "the certificate and the key are not a valid pair"})
		} else {
			r.TLS.Certificate = &pair
		}
	}
	return ps
}
