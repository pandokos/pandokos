package config

import (
	"crypto/tls"
	"crypto/x509"
	"net/netip"
	"net/url"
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
