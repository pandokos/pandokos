package authn

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testcert"
)

// columnForm is the check constraint of migration 0020 on client_certificate_authorities (the shape that
// CanonicalAuthorities writes).
var columnForm = regexp.MustCompile(`^(----` + `-BEGIN CERTIFICATE-----\n([A-Za-z0-9+/=]{1,64}\n)+-----END CERTIFICATE-----\n){0,8}$`)

// authorityPEM issues a self-signed authority with the given key and template changes.
func authorityPEM(t testing.TB, name string, pub, priv any, change func(*x509.Certificate)) []byte {
	t.Helper()
	now := time.Now()
	sn, _ := rand.Int(rand.Reader, big.NewInt(1<<62))
	tmpl := &x509.Certificate{
		SerialNumber: sn, Subject: pkix.Name{CommonName: name}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	if change != nil {
		change(tmpl)
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func ecAuthority(t testing.TB, name string, curve elliptic.Curve, change func(*x509.Certificate)) []byte {
	t.Helper()
	k, err := ecdsa.GenerateKey(curve, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return authorityPEM(t, name, &k.PublicKey, k, change)
}

func caPEM(t testing.TB) []byte {
	t.Helper()
	ca, err := testcert.NewCA(24 * time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return ca.CertPEM()
}

// TestParseAuthorities is T-1366: every rule of the validation table of section 5.3 with its typed error, the
// canonical form, and the shapes of input that are not a bundle of certificates.
func TestParseAuthorities(t *testing.T) {
	a, b, c := caPEM(t), caPEM(t), caPEM(t)
	join := func(parts ...[]byte) string { return string(joinBytes(parts...)) }

	accepts := func(t *testing.T, bundle string, n int) []*x509.Certificate {
		t.Helper()
		certs, err := ParseAuthorities(bundle)
		if err != nil {
			t.Fatalf("refused: %v", err)
		}
		if len(certs) != n {
			t.Fatalf("%d certificates, want %d", len(certs), n)
		}
		return certs
	}
	rules := map[string]bool{}
	refuses := func(t *testing.T, bundle string, index int) {
		t.Helper()
		certs, err := ParseAuthorities(bundle)
		if err == nil {
			t.Fatal("accepted")
		}
		var ae *AuthorityError
		if !errors.As(err, &ae) {
			t.Fatalf("err = %v (%T), want an *AuthorityError", err, err)
		}
		if ae.Index != index {
			t.Errorf("Index = %d, want %d", ae.Index, index)
		}
		if ae.Rule == "" {
			t.Error("the error names no rule")
		}
		if certs != nil {
			t.Error("certificates returned with an error")
		}
		if strings.Contains(err.Error(), "BEGIN") || strings.Contains(err.Error(), string(a[28:60])) {
			t.Error("the error text holds a value of the bundle")
		}
		rules[ae.Rule+"/"+string(rune('0'+min(index, 1)))] = true
	}

	t.Run("empty bundle is no authority", func(t *testing.T) {
		accepts(t, "", 0)
		if got := CanonicalAuthorities(nil); got != "" {
			t.Errorf("canonical form of nothing = %q", got)
		}
	})
	t.Run("one, and eight", func(t *testing.T) {
		accepts(t, string(a), 1)
		var eight [][]byte
		for i := 0; i < 8; i++ {
			eight = append(eight, caPEM(t))
		}
		accepts(t, join(eight...), 8)
	})

	t.Run("rule: only certificates, nothing else", func(t *testing.T) {
		key := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("not a key")})
		header := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Headers: map[string]string{"Proc-Type": "4,ENCRYPTED"}, Bytes: []byte{0x30, 0x00}})
		for name, bundle := range map[string]string{
			"leading text":                 "these are my authorities\n" + join(a),
			"trailing data":                join(a) + "and more\n",
			"trailing data without a line": join(a) + "x",
			"text between blocks":          join(a) + "# the second\n" + join(b),
			"a private key block":          join(a, key),
			"only a private key block":     string(key),
			"a certificate request block":  string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: a[:30]})),
			"a block with a header":        join(a, header),
			"not PEM at all":               "hello",
			"a truncated block":            string(a[:len(a)-30]),
			"a NUL":                        join(a) + "\x00",
			"larger than 65536 bytes":      join(a) + strings.Repeat(" ", 65536),
		} {
			t.Run(name, func(t *testing.T) { refuses(t, bundle, 0) })
		}
	})
	t.Run("rule: at most 8", func(t *testing.T) {
		var nine [][]byte
		for i := 0; i < 9; i++ {
			nine = append(nine, caPEM(t))
		}
		t.Run("nine", func(t *testing.T) { refuses(t, join(nine...), 0) })
	})
	t.Run("rule: each parses", func(t *testing.T) {
		bad := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("this is not DER")})
		t.Run("the first", func(t *testing.T) { refuses(t, join(bad, a), 1) })
		t.Run("the third", func(t *testing.T) { refuses(t, join(a, b, bad), 3) })
	})
	t.Run("rule: each is an authority", func(t *testing.T) {
		ca, _ := testcert.NewCA(time.Hour)
		leaf, _, _ := ca.IssueClient(nil, []string{"x.example.test"})
		k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		noCertSign := authorityPEM(t, "no cert sign", &k.PublicKey, k, func(c *x509.Certificate) { c.KeyUsage = x509.KeyUsageDigitalSignature })
		notCA := authorityPEM(t, "not ca", &k.PublicKey, k, func(c *x509.Certificate) { c.IsCA = false })
		noBasic := authorityPEM(t, "no basic constraints", &k.PublicKey, k, func(c *x509.Certificate) { c.IsCA, c.BasicConstraintsValid = false, false })
		t.Run("a client leaf", func(t *testing.T) { refuses(t, join(a, leaf), 2) })
		t.Run("basic constraints without CA", func(t *testing.T) { refuses(t, join(notCA), 1) })
		t.Run("no basic constraints", func(t *testing.T) { refuses(t, join(a, b, noBasic), 3) })
		t.Run("key usage without certificate signing", func(t *testing.T) { refuses(t, join(noCertSign), 1) })
		t.Run("no key usage extension is accepted", func(t *testing.T) {
			accepts(t, string(authorityPEM(t, "no key usage", &k.PublicKey, k, func(c *x509.Certificate) { c.KeyUsage = 0 })), 1)
		})
		t.Run("key usage with certificate signing among others is accepted", func(t *testing.T) {
			accepts(t, string(authorityPEM(t, "more usage", &k.PublicKey, k, func(c *x509.Certificate) {
				c.KeyUsage = x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature
			})), 1)
		})
	})
	t.Run("rule: accepted keys", func(t *testing.T) {
		rsa1024, _ := rsa.GenerateKey(rand.Reader, 1024)
		rsa2048, _ := rsa.GenerateKey(rand.Reader, 2048)
		_, edPriv, _ := ed25519.GenerateKey(rand.Reader)
		t.Run("RSA 1024", func(t *testing.T) {
			refuses(t, join(a, authorityPEM(t, "rsa1024", &rsa1024.PublicKey, rsa1024, nil)), 2)
		})
		t.Run("ECDSA P-224", func(t *testing.T) { refuses(t, join(ecAuthority(t, "p224", elliptic.P224(), nil)), 1) })
		t.Run("RSA 2048", func(t *testing.T) {
			accepts(t, string(authorityPEM(t, "rsa2048", &rsa2048.PublicKey, rsa2048, nil)), 1)
		})
		t.Run("ECDSA P-256, P-384, P-521", func(t *testing.T) {
			accepts(t, join(ecAuthority(t, "p256", elliptic.P256(), nil), ecAuthority(t, "p384", elliptic.P384(), nil), ecAuthority(t, "p521", elliptic.P521(), nil)), 3)
		})
		t.Run("Ed25519", func(t *testing.T) {
			accepts(t, string(authorityPEM(t, "ed25519", edPriv.Public(), edPriv, nil)), 1)
		})
	})
	t.Run("rule: none has expired", func(t *testing.T) {
		now := time.Now()
		expired := ecAuthority(t, "expired", elliptic.P256(), func(c *x509.Certificate) {
			c.NotBefore, c.NotAfter = now.Add(-48*time.Hour), now.Add(-time.Hour)
		})
		future := ecAuthority(t, "future", elliptic.P256(), func(c *x509.Certificate) {
			c.NotBefore, c.NotAfter = now.Add(24*time.Hour), now.Add(48*time.Hour)
		})
		t.Run("expired", func(t *testing.T) { refuses(t, join(a, expired), 2) })
		t.Run("not yet valid is accepted, for a prepared rotation", func(t *testing.T) { accepts(t, join(a, future), 2) })
	})
	t.Run("rule: no duplicates", func(t *testing.T) {
		t.Run("the same certificate twice", func(t *testing.T) { refuses(t, join(a, b, a), 3) })
		t.Run("adjacent", func(t *testing.T) { refuses(t, join(a, a), 2) })
	})

	t.Run("every rule has its own error", func(t *testing.T) {
		// bundle-level rules and certificate-level rules: at least the six distinct rules of the table
		// (the shape, the count, parsing, authority, key, expiry, duplicate) are told apart.
		distinct := map[string]bool{}
		for k := range rules {
			distinct[k[:len(k)-2]] = true
		}
		if len(distinct) < 7 {
			t.Errorf("only %d distinct rules are reported: %v", len(distinct), distinct)
		}
	})

	t.Run("canonical form", func(t *testing.T) {
		certs := accepts(t, join(a, b, c), 3)
		canon := CanonicalAuthorities(certs)
		if !columnForm.MatchString(canon) {
			t.Fatalf("the canonical form does not satisfy the column's constraint:\n%q", canon)
		}
		var want string
		for _, x := range certs {
			want += string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: x.Raw}))
		}
		if canon != want {
			t.Error("the canonical form is not each certificate re-encoded from its DER, in order")
		}
		if canon != join(a, b, c) {
			t.Error("the canonical form of a canonical input is not the input")
		}
		// stable: parsing the canonical form gives the same certificates and the same form
		again := accepts(t, canon, 3)
		if CanonicalAuthorities(again) != canon {
			t.Error("the canonical form is not stable")
		}
		for i := range certs {
			if !certs[i].Equal(again[i]) {
				t.Errorf("certificate %d changed", i+1)
			}
		}
		// the order given is kept
		rev := accepts(t, join(c, b, a), 3)
		if CanonicalAuthorities(rev) == canon || !rev[0].Equal(certs[2]) {
			t.Error("the order of the bundle is not kept")
		}
	})
	t.Run("input that differs in form only has the same canonical form", func(t *testing.T) {
		want := CanonicalAuthorities(accepts(t, join(a, b), 2))
		for name, in := range map[string]string{
			"CRLF line ends":               strings.ReplaceAll(join(a, b), "\n", "\r\n"),
			"blank lines between":          join(a) + "\n\n" + join(b),
			"white space around":           "\n  \t" + join(a) + "  \n" + join(b) + "\n\n",
			"CRLF and blank lines":         strings.ReplaceAll(join(a)+"\n"+join(b), "\n", "\r\n"),
			"lines of another length":      rewrap(join(a), 76) + rewrap(join(b), 76),
			"no final line feed":           strings.TrimRight(join(a, b), "\n"),
			"unusual spaces between lines": strings.ReplaceAll(join(a, b), "-----\n-----", "-----\n \n-----"),
		} {
			t.Run(name, func(t *testing.T) {
				certs, err := ParseAuthorities(in)
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				if got := CanonicalAuthorities(certs); got != want {
					t.Errorf("canonical form differs:\n%q\nwant\n%q", got, want)
				}
			})
		}
	})
}

func joinBytes(parts ...[]byte) []byte {
	var out []byte
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// rewrap writes the base64 lines of every block of a PEM text at another width.
func rewrap(text string, width int) string {
	var out strings.Builder
	for _, block := range strings.SplitAfter(text, "-----END CERTIFICATE-----\n") {
		if block == "" {
			continue
		}
		lines := strings.Split(strings.TrimSpace(block), "\n")
		body := strings.Join(lines[1:len(lines)-1], "")
		out.WriteString(lines[0] + "\n")
		for len(body) > width {
			out.WriteString(body[:width] + "\n")
			body = body[width:]
		}
		out.WriteString(body + "\n" + lines[len(lines)-1] + "\n")
	}
	return out.String()
}
