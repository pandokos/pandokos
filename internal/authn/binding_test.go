package authn

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testcert"
)

// thumb is a thumbprint of 32 bytes (the SHA-256 of a made-up certificate) and its unpadded base64url form.
func thumb() ([32]byte, string) {
	sum := sha256.Sum256([]byte("a client certificate"))
	return sum, base64.RawURLEncoding.EncodeToString(sum[:])
}

func rawClaims(t testing.TB, cnf string) map[string]json.RawMessage {
	t.Helper()
	m := map[string]json.RawMessage{"sub": json.RawMessage(`"s"`)}
	if cnf != "" {
		m["cnf"] = json.RawMessage(cnf)
	}
	return m
}

// TestConfirmationClaim is T-1340: the table of section 5.5. Only a well-formed x5t#S256 binds; a cnf without it
// is an unbound token; anything that looks like a confirmation and is not one is refused, never read as unbound.
func TestConfirmationClaim(t *testing.T) {
	sum, enc := thumb()
	// The last character of 43 carries four bits and two that must be zero: the next character of the alphabet
	// has the same four leading bits and non-zero trailing bits (a second spelling of the same bytes), which a
	// strict decoder refuses.
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	nonCanonical := enc[:42] + string(alphabet[strings.IndexByte(alphabet, enc[42])+1])
	// 32 bytes whose standard base64 has + and /: the same length as a thumbprint, in the wrong alphabet.
	std := strings.TrimRight(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0xfb, 0xff}, 16)), "=")
	for _, c := range []struct {
		name  string
		cnf   string // the JSON of the cnf member; "" omits it
		bound bool
		ok    bool
	}{
		{"absent", "", false, true},
		{"valid", `{"x5t#S256":"` + enc + `"}`, true, true},
		{"valid with other members", `{"jkt":"abc","x5t#S256":"` + enc + `","other":{"a":1}}`, true, true},
		{"only jkt: unbound", `{"jkt":"0ZcOCORZNYy-DWpqq30jZyJGHTN0d2HglBV3uiguA4I"}`, false, true},
		{"empty object: unbound", `{}`, false, true},
		{"42 characters", `{"x5t#S256":"` + enc[:42] + `"}`, false, false},
		{"44 characters", `{"x5t#S256":"` + enc + `A"}`, false, false},
		{"padded", `{"x5t#S256":"` + enc + `="}`, false, false},
		{"43 characters with padding bits set", `{"x5t#S256":"` + nonCanonical + `"}`, false, false},
		{"standard alphabet plus", `{"x5t#S256":"` + strings.Repeat("A", 42) + `+"}`, false, false},
		{"standard alphabet slash", `{"x5t#S256":"` + strings.Repeat("A", 42) + `/"}`, false, false},
		{"standard alphabet of the same bytes", `{"x5t#S256":"` + std + `"}`, false, false},
		{"empty string", `{"x5t#S256":""}`, false, false},
		{"number", `{"x5t#S256":42}`, false, false},
		{"null", `{"x5t#S256":null}`, false, false},
		{"array", `{"x5t#S256":["` + enc + `"]}`, false, false},
		{"object", `{"x5t#S256":{"a":"` + enc + `"}}`, false, false},
		{"cnf is a string", `"` + enc + `"`, false, false},
		{"cnf is a number", `1`, false, false},
		{"cnf is an array", `[{"x5t#S256":"` + enc + `"}]`, false, false},
		{"cnf is true", `true`, false, false},
		{"duplicate member", `{"x5t#S256":"` + enc + `","x5t#S256":"` + enc + `"}`, false, false},
		{"duplicate member, the second is bad", `{"x5t#S256":"` + enc + `","x5t#S256":"x"}`, false, false},
		{"valid and a bad other member is still valid", `{"x5t#S256":"` + enc + `","jkt":5}`, true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			tp, bound, ok := confirmation(rawClaims(t, c.cnf))
			if ok != c.ok || bound != c.bound {
				t.Fatalf("ok=%v bound=%v, want ok=%v bound=%v", ok, bound, c.ok, c.bound)
			}
			if bound && tp != sum {
				t.Errorf("thumbprint %x, want %x", tp, sum)
			}
			if !bound && tp != ([32]byte{}) {
				t.Errorf("a thumbprint %x for a token that is not bound", tp)
			}
		})
	}
}

// pki is a tiny hierarchy for the chains testcert cannot make: deep chains and a leaf without a usage extension.
type node struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

func mint(t testing.TB, parent *node, tmpl *x509.Certificate) *node {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sn, _ := rand.Int(rand.Reader, big.NewInt(1<<62))
	tmpl.SerialNumber = sn
	signer, signerKey := tmpl, key
	if parent != nil {
		signer, signerKey = parent.cert, parent.key
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, signer, &key.PublicKey, signerKey)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return &node{cert, key}
}

func caTemplate(name string, now time.Time) *x509.Certificate {
	return &x509.Certificate{
		Subject: pkix.Name{CommonName: name}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, MaxPathLen: -1, KeyUsage: x509.KeyUsageCertSign,
	}
}

func leafTemplate(now time.Time, eku ...x509.ExtKeyUsage) *x509.Certificate {
	return &x509.Certificate{
		Subject: pkix.Name{CommonName: "workload"}, NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: eku,
	}
}

func poolOf(certs ...*x509.Certificate) *x509.CertPool {
	p := x509.NewCertPool()
	for _, c := range certs {
		p.AddCert(c)
	}
	return p
}

func parsePEM(t testing.TB, data []byte) *x509.Certificate {
	t.Helper()
	b, _ := pem.Decode(data)
	if b == nil {
		t.Fatal("not PEM")
		return nil
	}
	c, err := x509.ParseCertificate(b.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// TestVerifyClientCertificate is T-1342: what a chain must be to satisfy a registration, section 5.5. presented
// is the intermediates of the connection (peer[1:]).
func TestVerifyClientCertificate(t *testing.T) {
	now := time.Now()
	ca, err := testcert.NewCA(24 * time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	other, err := testcert.NewCA(24 * time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	inter, err := ca.IssueIntermediate()
	if err != nil {
		t.Fatal(err)
	}
	root, otherRoot, interCert := parsePEM(t, ca.CertPEM()), parsePEM(t, other.CertPEM()), parsePEM(t, inter.CertPEM())
	issue := func(c *testcert.CA, opts ...testcert.ClientOption) *x509.Certificate {
		t.Helper()
		p, _, err := c.IssueClient(nil, []string{"workload.example.test"}, opts...)
		if err != nil {
			t.Fatal(err)
		}
		return parsePEM(t, p)
	}
	accepts := func(t *testing.T, leaf *x509.Certificate, presented []*x509.Certificate, roots *x509.CertPool, at time.Time) {
		t.Helper()
		if err := verifyClientCertificate(leaf, presented, roots, at); err != nil {
			t.Errorf("refused: %v", err)
		}
	}
	refuses := func(t *testing.T, leaf *x509.Certificate, presented []*x509.Certificate, roots *x509.CertPool, at time.Time) {
		t.Helper()
		if err := verifyClientCertificate(leaf, presented, roots, at); err == nil {
			t.Error("accepted")
		}
	}

	t.Run("the right authority", func(t *testing.T) { accepts(t, issue(ca), nil, poolOf(root), now) })
	t.Run("another authority", func(t *testing.T) { refuses(t, issue(other), nil, poolOf(root), now) })
	t.Run("the other authority of a rotation", func(t *testing.T) {
		pool := poolOf(root, otherRoot)
		accepts(t, issue(ca), nil, pool, now)
		accepts(t, issue(other), nil, pool, now)
		third, _ := testcert.NewCA(time.Hour)
		refuses(t, issue(third), nil, pool, now)
	})
	t.Run("an intermediate sent with the leaf, the root registered", func(t *testing.T) {
		accepts(t, issue(inter), []*x509.Certificate{interCert}, poolOf(root), now)
	})
	t.Run("the intermediate registered, the root not", func(t *testing.T) {
		accepts(t, issue(inter), nil, poolOf(interCert), now)
	})
	t.Run("the intermediate registered trusts only what it issued", func(t *testing.T) {
		refuses(t, issue(ca), nil, poolOf(interCert), now)
	})
	t.Run("a missing intermediate", func(t *testing.T) { refuses(t, issue(inter), nil, poolOf(root), now) })
	t.Run("an intermediate of another authority", func(t *testing.T) {
		otherInter, _ := other.IssueIntermediate()
		refuses(t, issue(inter), []*x509.Certificate{parsePEM(t, otherInter.CertPEM())}, poolOf(root), now)
	})

	t.Run("at most eight intermediates", func(t *testing.T) {
		build := func(n int) (*x509.Certificate, []*x509.Certificate, *x509.Certificate) {
			r := mint(t, nil, caTemplate("root", now))
			parent := r
			var chain []*x509.Certificate
			for i := 0; i < n; i++ {
				parent = mint(t, parent, caTemplate("intermediate", now))
				chain = append([]*x509.Certificate{parent.cert}, chain...)
			}
			leaf := mint(t, parent, leafTemplate(now, x509.ExtKeyUsageClientAuth))
			return leaf.cert, chain, r.cert
		}
		leaf, chain, r := build(8)
		accepts(t, leaf, chain, poolOf(r), now)
		leaf, chain, r = build(9)
		refuses(t, leaf, chain, poolOf(r), now)
	})

	t.Run("server-only usage", func(t *testing.T) {
		refuses(t, issue(ca, testcert.WithoutClientAuth()), nil, poolOf(root), now)
	})
	t.Run("no usage extension", func(t *testing.T) {
		r := mint(t, nil, caTemplate("root", now))
		accepts(t, mint(t, r, leafTemplate(now)).cert, nil, poolOf(r.cert), now)
	})
	t.Run("usage of client and server", func(t *testing.T) {
		r := mint(t, nil, caTemplate("root", now))
		accepts(t, mint(t, r, leafTemplate(now, x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth)).cert, nil, poolOf(r.cert), now)
	})
	t.Run("an expired authority", func(t *testing.T) {
		old, err := testcert.NewCA(-time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		refuses(t, issue(old), nil, poolOf(parsePEM(t, old.CertPEM())), now)
	})
	t.Run("an expired intermediate", func(t *testing.T) {
		long := issue(inter, testcert.WithValidity(now.Add(-time.Minute), now.Add(10*time.Hour)))
		accepts(t, long, []*x509.Certificate{interCert}, poolOf(root), now.Add(30*time.Minute))
		refuses(t, long, []*x509.Certificate{interCert}, poolOf(root), now.Add(2*time.Hour))
	})
	t.Run("an expired or not yet valid leaf", func(t *testing.T) {
		leaf := issue(ca)
		refuses(t, leaf, nil, poolOf(root), now.Add(2*time.Hour))
		refuses(t, leaf, nil, poolOf(root), now.Add(-time.Hour))
	})
	t.Run("an empty pool trusts nothing", func(t *testing.T) {
		refuses(t, issue(ca), nil, x509.NewCertPool(), now)
		refuses(t, issue(ca), []*x509.Certificate{interCert}, x509.NewCertPool(), now)
	})
}
