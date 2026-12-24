package pattern_test

import (
	"encoding/base64"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/pattern"
)

// TestNearMiss is T-1976: an Italian tax code or IBAN with one wrong character is found, in the same writings as a
// right one. A missing or an added character makes another shape, which is not.
func TestNearMiss(t *testing.T) {
	const code, iban = "RSSMRA80A01A000C", "IT18X9999900000000000000123"
	table(t, canon.TaxCode, []writing{
		{"RSSMRA80A01A000D", "RSSMRA80A01A000D"},       // the check letter
		{"cf rssmra81a01a000c.", "rssmra81a01a000c"},   // a digit
		{"RSS MRB 80A01 A000C", "RSS MRB 80A01 A000C"}, // a letter, in groups
		{"RSSMRA8LA0MA000G", "RSSMRA8LA0MA000G"},       // a letter that stands for a digit
		{"RSSMRA80A01A000", ""},                        // one missing
		{"RSSMRA80A01A000CC", ""},                      // one added
		{"RSSMRA80A01A0000", ""},                       // a digit where a letter stands
		{"RSSMRAA0A01A000C", ""},                       // a letter that stands for no digit
		{"RSSM RA80A01A000D", ""},                      // a space that is not between two groups
		{strings.ToLower(code[:15]) + "d ok", "rssmra80a01a000d"},
	})
	table(t, canon.IBAN, []writing{
		{"IT19X9999900000000000000123", "IT19X9999900000000000000123"},
		{"IT18 X999 9900 0000 0000 0000 124", "IT18 X999 9900 0000 0000 0000 124"},
		{"IT18-Y999-9900-0000-0000-0000-123", "IT18-Y999-9900-0000-0000-0000-123"},
		{iban[:26], ""},  // one missing
		{iban + "4", ""}, // one added
		{"IT18X999990000000000000A123", "IT18X999990000000000000A123"}, // a letter in the account
		{"IT1AX9999900000000000000123", ""},                            // a letter among the check digits
		{"IT1819999900000000000000123", ""},                            // a digit for the letter
		{"IT18X9999A00000000000000124", ""},                            // a letter among the bank digits
		{"DE94999999990000000001", ""},                                 // another country keeps the check
	})
}

// TestNearMissFalsePositives is T-1976: order numbers, product codes, hashes and base64 give at most 6 texts of
// 3,000 with a tax code or an IBAN, the ceiling of section 10.
func TestNearMissFalsePositives(t *testing.T) {
	r := rand.New(rand.NewPCG(1634, 8)) //nolint:gosec // the texts of a test
	draw := func(alphabet string, n int) string {
		b := make([]byte, n)
		for i := range b {
			b[i] = alphabet[r.IntN(len(alphabet))]
		}
		return string(b)
	}
	const digits, upper, lower, hexa = "0123456789", "ABCDEFGHIJKLMNOPQRSTUVWXYZ", "abcdefghijklmnopqrstuvwxyz", "0123456789abcdef"
	of := []func() string{
		func() string { return "ordine " + draw(digits, 8+r.IntN(10)) },
		func() string { return "ordine " + draw(upper, 2) + "-" + draw(digits, 4) + "-" + draw(digits, 6) },
		func() string { return "codice " + draw(upper+digits, 8+r.IntN(13)) },
		func() string { return "codice " + draw(upper+digits, 16) },
		func() string {
			return "articolo " + draw(upper, 3) + " " + draw(upper, 3) + " " + draw(upper+digits, 5)
		},
		func() string { return "sha " + draw(hexa, []int{16, 32, 40, 64}[r.IntN(4)]) },
		func() string {
			return "id " + draw(hexa, 8) + "-" + draw(hexa, 4) + "-" + draw(hexa, 4) + "-" + draw(hexa, 12)
		},
		func() string {
			return "token " + base64.StdEncoding.EncodeToString([]byte(draw(upper+lower+digits, 9+r.IntN(30))))
		},
		func() string { return "key " + draw(upper+lower+digits+"+/", 16+r.IntN(48)) },
		func() string { return "IT" + draw(digits, 2+r.IntN(20)) + " rif " + draw(upper+digits, 27) },
	}
	found := map[canon.Kind]int{}
	for i := range 3000 {
		text := of[i%len(of)]()
		for _, kind := range []canon.Kind{canon.TaxCode, canon.IBAN} {
			if len(pattern.Find(text, 0, len(text), pattern.Of(kind))) > 0 {
				found[kind]++
			}
		}
	}
	t.Logf("texts of 3000 with a finding: tax_code %d, iban %d", found[canon.TaxCode], found[canon.IBAN])
	if found[canon.TaxCode] > 6 || found[canon.IBAN] > 6 {
		t.Error("over the ceiling of 6")
	}
}
