// Package testcert is the one certificate generator of the test suite: a throw-away certificate
// authority and the server certificates it signs. It uses only the standard library. Nothing it
// makes is ever committed: test/db/up.sh writes into the git-ignored local/ directory and tests
// write into their temporary directory.
package testcert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// CA is a throw-away certificate authority (ECDSA P-256).
type CA struct {
	cert *x509.Certificate
	der  []byte
	key  *ecdsa.PrivateKey
}

func serial() (*big.Int, error) {
	return rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
}

// NewCA returns a new authority that is valid from one minute ago for validFor.
func NewCA(validFor time.Duration) (*CA, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	sn, err := serial()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          sn,
		Subject:               pkix.Name{CommonName: "pandokos test CA"},
		NotBefore:             now.Add(-time.Minute),
		NotAfter:              now.Add(validFor),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	return &CA{cert: cert, der: der, key: key}, nil
}

// CertPEM returns the certificate of the authority as PEM.
func (c *CA) CertPEM() []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.der})
}

// Issue returns a server certificate and its key, as PEM, for the given DNS names and IP
// addresses, valid from notBefore to notAfter.
func (c *CA) Issue(dns []string, ips []net.IP, notBefore, notAfter time.Time) (certPEM, keyPEM []byte, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	sn, err := serial()
	if err != nil {
		return nil, nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: sn,
		Subject:      pkix.Name{CommonName: "pandokos test server"},
		NotBefore:    notBefore,
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     dns,
		IPAddresses:  ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, c.cert, &key.PublicKey, c.key)
	if err != nil {
		return nil, nil, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	return certPEM, keyPEM, nil
}

// WriteFiles writes ca.pem and server.pem (mode 0644) and server.key (mode 0600) into dir,
// which it creates (mode 0755) when it does not exist, and returns the three paths.
func WriteFiles(dir string, ca *CA, certPEM, keyPEM []byte) (caFile, certFile, keyFile string, err error) {
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // a certificate directory is read by the database container
		return "", "", "", err
	}
	caFile = filepath.Join(dir, "ca.pem")
	certFile = filepath.Join(dir, "server.pem")
	keyFile = filepath.Join(dir, "server.key")
	files := []struct {
		path string
		data []byte
		mode os.FileMode
	}{
		{caFile, ca.CertPEM(), 0o644},
		{certFile, certPEM, 0o644},
		{keyFile, keyPEM, 0o600},
	}
	for _, f := range files {
		if err := os.WriteFile(f.path, f.data, f.mode); err != nil {
			return "", "", "", err
		}
		if err := os.Chmod(f.path, f.mode); err != nil {
			return "", "", "", err
		}
	}
	return caFile, certFile, keyFile, nil
}

// Files writes ca.pem, server.pem and server.key (mode 0600) into tb.TempDir() for the given
// DNS names and IP addresses and returns the paths. The certificate is valid from one minute
// ago for one hour.
func Files(tb testing.TB, dns []string, ips []net.IP) (caFile, certFile, keyFile string) {
	tb.Helper()
	ca, err := NewCA(time.Hour)
	if err != nil {
		tb.Fatal(err)
	}
	now := time.Now()
	certPEM, keyPEM, err := ca.Issue(dns, ips, now.Add(-time.Minute), now.Add(time.Hour))
	if err != nil {
		tb.Fatal(err)
	}
	caFile, certFile, keyFile, err = WriteFiles(tb.TempDir(), ca, certPEM, keyPEM)
	if err != nil {
		tb.Fatal(err)
	}
	return caFile, certFile, keyFile
}

// ClientOption changes the client certificate IssueClient makes.
type ClientOption func(*clientSpec)

type clientSpec struct {
	notBefore, notAfter time.Time
	noClientAuth        bool
	commonName          string
}

// WithValidity sets the validity of the client certificate; the default is from one minute ago for one hour.
func WithValidity(notBefore, notAfter time.Time) ClientOption {
	return func(s *clientSpec) { s.notBefore, s.notAfter = notBefore, notAfter }
}

// WithoutClientAuth makes a certificate that is valid for servers only: its extended key usage lacks
// client authentication, so a server that verifies a client against it refuses it.
func WithoutClientAuth() ClientOption { return func(s *clientSpec) { s.noClientAuth = true } }

// WithCommonName sets the subject's common name (an identity is never taken from it).
func WithCommonName(cn string) ClientOption { return func(s *clientSpec) { s.commonName = cn } }

// IssueClient returns a client certificate and its key, as PEM, with the given URI and DNS names as subject
// alternative names. The extended key usage is client authentication unless WithoutClientAuth says
// otherwise. A URI that does not parse is an error.
func (c *CA) IssueClient(uris []string, dns []string, opts ...ClientOption) (certPEM, keyPEM []byte, err error) {
	now := time.Now()
	spec := clientSpec{notBefore: now.Add(-time.Minute), notAfter: now.Add(time.Hour), commonName: "pandokos test client"}
	for _, o := range opts {
		o(&spec)
	}
	var us []*url.URL
	for _, s := range uris {
		u, err := url.Parse(s)
		if err != nil {
			return nil, nil, err
		}
		us = append(us, u)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	sn, err := serial()
	if err != nil {
		return nil, nil, err
	}
	eku := x509.ExtKeyUsageClientAuth
	if spec.noClientAuth {
		eku = x509.ExtKeyUsageServerAuth
	}
	tmpl := &x509.Certificate{
		SerialNumber: sn,
		Subject:      pkix.Name{CommonName: spec.commonName},
		NotBefore:    spec.notBefore,
		NotAfter:     spec.notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{eku},
		URIs:         us,
		DNSNames:     dns,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, c.cert, &key.PublicKey, c.key)
	if err != nil {
		return nil, nil, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	return certPEM, keyPEM, nil
}

// Bundle returns the PEM of this authority followed by the PEM of each of the others: the file a server
// reads as its client authorities.
func (c *CA) Bundle(others ...*CA) []byte {
	out := c.CertPEM()
	for _, o := range others {
		out = append(out, o.CertPEM()...)
	}
	return out
}

// ClientFiles issues a client certificate as IssueClient does and writes client.pem and client.key (both
// mode 0600) into tb.TempDir().
func ClientFiles(tb testing.TB, ca *CA, uris, dns []string, opts ...ClientOption) (certFile, keyFile string) {
	tb.Helper()
	certPEM, keyPEM, err := ca.IssueClient(uris, dns, opts...)
	if err != nil {
		tb.Fatal(err)
	}
	dir := tb.TempDir()
	certFile, keyFile = filepath.Join(dir, "client.pem"), filepath.Join(dir, "client.key")
	for path, data := range map[string][]byte{certFile: certPEM, keyFile: keyPEM} {
		if err := os.WriteFile(path, data, 0o600); err != nil {
			tb.Fatal(err)
		}
		if err := os.Chmod(path, 0o600); err != nil {
			tb.Fatal(err)
		}
	}
	return certFile, keyFile
}

// IssueIntermediate returns an authority signed by c (a certificate authority with a path length of
// zero), for the chain cases of the tests: it signs client certificates but no further authority.
func (c *CA) IssueIntermediate() (*CA, error) { return c.IssueIntermediateAt(time.Now()) }

// IssueIntermediateAt is IssueIntermediate with its validity counted from now (from a minute before it, for an
// hour): for a test whose clock is not the real one.
func (c *CA) IssueIntermediateAt(now time.Time) (*CA, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	sn, err := serial()
	if err != nil {
		return nil, err
	}
	notAfter := now.Add(time.Hour)
	if c.cert.NotAfter.Before(notAfter) {
		notAfter = c.cert.NotAfter
	}
	tmpl := &x509.Certificate{
		SerialNumber:          sn,
		Subject:               pkix.Name{CommonName: "pandokos test intermediate CA"},
		NotBefore:             now.Add(-time.Minute),
		NotAfter:              notAfter,
		IsCA:                  true,
		BasicConstraintsValid: true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, c.cert, &key.PublicKey, c.key)
	if err != nil {
		return nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	return &CA{cert: cert, der: der, key: key}, nil
}

// Thumbprint returns the x5t#S256 value of the first certificate of certPEM: the unpadded base64url of the
// SHA-256 of its DER encoding (RFC 8705, section 3.1).
func Thumbprint(certPEM []byte) (string, error) {
	block, _ := pem.Decode(certPEM)
	if block == nil || block.Type != "CERTIFICATE" {
		return "", errors.New("testcert: no certificate in the PEM")
	}
	sum := sha256.Sum256(block.Bytes)
	return base64.RawURLEncoding.EncodeToString(sum[:]), nil
}
