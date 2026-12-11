package authn

import (
	"crypto/elliptic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testcert"
)

// FuzzParseAuthorities is T-1367: never a panic, and what parses has a canonical form that parses to the same
// certificates and satisfies the check constraint of the column.
func FuzzParseAuthorities(f *testing.F) {
	ca, err := testcert.NewCA(time.Hour)
	if err != nil {
		f.Fatal(err)
	}
	other, err := testcert.NewCA(time.Hour)
	if err != nil {
		f.Fatal(err)
	}
	a, b := string(ca.CertPEM()), string(other.CertPEM())
	for _, s := range []string{
		"", a, a + b, a + a, "x" + a, a + "x", a[:len(a)/2], a + "\n\n" + b, "\n" + a, b + "----" + "-BEGIN CERTIFICATE-----\n",
		"----" + "-BEGIN CERTIFICATE-----\n-----END CERTIFICATE-----\n", "----" + "-BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n",
		"----" + "-BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n", string(ecAuthority(f, "p256", elliptic.P256(), nil)),
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, bundle string) {
		certs, err := ParseAuthorities(bundle)
		if err != nil {
			if certs != nil {
				t.Fatal("certificates with an error")
			}
			return
		}
		if len(certs) > 8 {
			t.Fatalf("%d certificates", len(certs))
		}
		canon := CanonicalAuthorities(certs)
		if !columnForm.MatchString(canon) || len(canon) > 65536 {
			t.Fatalf("the canonical form does not satisfy the column's constraint: %q", canon)
		}
		again, err := ParseAuthorities(canon)
		if err != nil {
			t.Fatalf("the canonical form does not parse: %v", err)
		}
		if len(again) != len(certs) {
			t.Fatalf("%d certificates, then %d", len(certs), len(again))
		}
		for i := range certs {
			if !certs[i].Equal(again[i]) {
				t.Fatalf("certificate %d changed", i+1)
			}
		}
		if CanonicalAuthorities(again) != canon {
			t.Fatal("the canonical form is not stable")
		}
	})
}
