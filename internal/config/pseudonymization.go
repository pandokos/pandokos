package config

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Pseudonymization configures the module of the same name.
type Pseudonymization struct {
	Recognizer Recognizer `yaml:"recognizer"`
}

// Recognizer configures the one recognizer of an installation; without an address there is none.
type Recognizer struct {
	Address         string        `yaml:"address"`
	LocalNetworks   []string      `yaml:"local_networks"`
	TLS             RecognizerTLS `yaml:"tls"`
	RequestTimeout  Duration      `yaml:"request_timeout"`
	MaxRequestBytes int           `yaml:"max_request_bytes"`
	ModelDigest     string        `yaml:"model_digest"`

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

func init() { keyTable = append(keyTable, recognizerKeys()...) }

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
		serveDef(recognizerPrefix+"max_request_bytes", "integer", "262144", "Largest body of a request sent to the recognizer, 1024 to 1048576",
			setInt(func(c *Config) *int { return &r(c).MaxRequestBytes })),
		serveDef(recognizerPrefix+"model_digest", "string", "", "When set, the only model accepted: sha256: and 64 hexadecimal digits",
			setString(func(c *Config) *string { return &r(c).ModelDigest })),
	}
}

var reModelDigest = regexp.MustCompile(`^sha256:[0-9a-fA-F]{64}$`)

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
			{"model_digest", r.ModelDigest != ""},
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
	if n := r.MaxRequestBytes; n < 1024 || n > 1048576 {
		add("max_request_bytes", "must be between 1024 and 1048576")
	}
	if r.ModelDigest != "" && !reModelDigest.MatchString(r.ModelDigest) {
		add("model_digest", "must be sha256: followed by 64 hexadecimal digits")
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
		b, err := os.ReadFile(path) //nolint:gosec // the path is operator configuration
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
