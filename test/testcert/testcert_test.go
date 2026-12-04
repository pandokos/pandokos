package testcert_test

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testcert"
)

func TestIssueVerifiesAgainstTheCA(t *testing.T) {
	ca, err := testcert.NewCA(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	certPEM, keyPEM, err := ca.Issue([]string{"pandokos-test-db"}, []net.IP{net.ParseIP("127.0.0.1")}, now.Add(-time.Minute), now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(certPEM)
	if block == nil || block.Type != "CERTIFICATE" {
		t.Fatal("no certificate block")
	}
	if kb, _ := pem.Decode(keyPEM); kb == nil || kb.Type != "PRIVATE KEY" {
		t.Fatal("the key is not a PKCS #8 block")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca.CertPEM()) {
		t.Fatal("CA PEM not accepted")
	}
	for name, opts := range map[string]x509.VerifyOptions{
		"dns name": {Roots: pool, DNSName: "pandokos-test-db"},
		"ip":       {Roots: pool, DNSName: "127.0.0.1"},
	} {
		if _, err := leaf.Verify(opts); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: pool, DNSName: "localhost"}); err == nil {
		t.Error("a name that is not listed must not verify")
	}
}

func TestFilesWritesTheKeyPrivately(t *testing.T) {
	caFile, certFile, keyFile := testcert.Files(t, []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")})
	for _, f := range []string{caFile, certFile, keyFile} {
		if _, err := os.Stat(f); err != nil {
			t.Fatal(err)
		}
	}
	if runtime.GOOS != "windows" {
		st, err := os.Stat(keyFile)
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != 0o600 {
			t.Errorf("key mode = %v, want 0600", st.Mode().Perm())
		}
	}
}

func parseLeaf(t *testing.T, certPEM []byte) *x509.Certificate {
	t.Helper()
	block, _ := pem.Decode(certPEM)
	if block == nil {
		t.Fatal("no certificate block")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return leaf
}

func TestIssueClientVerifiesForClientAuth(t *testing.T) {
	ca, err := testcert.NewCA(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	other, err := testcert.NewCA(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM, err := ca.IssueClient([]string{"spiffe://example.org/ns/payments/sa/batch"}, []string{"batch.example.org"})
	if err != nil {
		t.Fatal(err)
	}
	if kb, _ := pem.Decode(keyPEM); kb == nil || kb.Type != "PRIVATE KEY" {
		t.Fatal("the key is not a PKCS #8 block")
	}
	leaf := parseLeaf(t, certPEM)
	if len(leaf.URIs) != 1 || leaf.URIs[0].String() != "spiffe://example.org/ns/payments/sa/batch" || len(leaf.DNSNames) != 1 {
		t.Fatalf("names: %v %v", leaf.URIs, leaf.DNSNames)
	}
	verify := func(bundle []byte) error {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(bundle) {
			t.Fatal("bundle not accepted")
		}
		_, err := leaf.Verify(x509.VerifyOptions{Roots: pool, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}})
		return err
	}
	if err := verify(ca.CertPEM()); err != nil {
		t.Errorf("own authority: %v", err)
	}
	if err := verify(other.CertPEM()); err == nil {
		t.Error("another authority must not verify")
	}
	if err := verify(ca.Bundle(other)); err != nil {
		t.Errorf("a bundle of both: %v", err)
	}
	if err := verify(other.Bundle(ca)); err != nil {
		t.Errorf("a bundle of both, the other first: %v", err)
	}
}

func TestIssueClientOptions(t *testing.T) {
	ca, err := testcert.NewCA(24 * time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	nb, na := now.Add(-48*time.Hour), now.Add(-24*time.Hour)
	certPEM, _, err := ca.IssueClient(nil, []string{"a.example.org"}, testcert.WithValidity(nb, na), testcert.WithCommonName("someone"), testcert.WithoutClientAuth())
	if err != nil {
		t.Fatal(err)
	}
	leaf := parseLeaf(t, certPEM)
	if !leaf.NotBefore.Equal(nb.Truncate(time.Second)) || !leaf.NotAfter.Equal(na.Truncate(time.Second)) {
		t.Errorf("validity %v to %v", leaf.NotBefore, leaf.NotAfter)
	}
	if leaf.Subject.CommonName != "someone" {
		t.Errorf("common name %q", leaf.Subject.CommonName)
	}
	for _, u := range leaf.ExtKeyUsage {
		if u == x509.ExtKeyUsageClientAuth {
			t.Error("WithoutClientAuth left the client-auth usage")
		}
	}
	if _, _, err := ca.IssueClient([]string{"://bad"}, nil); err == nil {
		t.Error("a URI that does not parse must be an error")
	}
}

func TestClientFilesWritesTheKeyPrivately(t *testing.T) {
	ca, err := testcert.NewCA(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	certFile, keyFile := testcert.ClientFiles(t, ca, []string{"spiffe://example.org/a"}, nil)
	for _, f := range []string{certFile, keyFile} {
		info, err := os.Stat(f)
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Errorf("%s: mode %v, want 0600", f, info.Mode().Perm())
		}
	}
	if _, err := tls.LoadX509KeyPair(certFile, keyFile); err != nil {
		t.Errorf("the pair does not load: %v", err)
	}
}
