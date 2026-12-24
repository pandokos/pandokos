package pattern_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/pattern"
)

// found gives what Find takes from the whole of text, as written.
func found(text string, kinds pattern.Kinds) []string {
	var out []string
	for _, m := range pattern.Find(text, 0, len(text), kinds) {
		out = append(out, string(m.Kind)+":"+text[m.Start:m.End])
	}
	return out
}

type writing struct {
	text string
	want string // the value found; empty when none is
}

func table(t *testing.T, kind canon.Kind, rows []writing) {
	t.Helper()
	for i, r := range rows {
		var want []string
		if r.want != "" {
			want = []string{string(kind) + ":" + r.want}
		}
		if got := found(r.text, pattern.Of(kind)); !reflect.DeepEqual(got, want) {
			t.Errorf("%s, row %d: found %d values, want %d; %v", kind, i, len(got), len(want), spans(r.text, kind))
		}
	}
}

// spans are the positions found, for a failure message that holds no value.
func spans(text string, kind canon.Kind) [][2]int {
	var out [][2]int
	for _, m := range pattern.Find(text, 0, len(text), pattern.Of(kind)) {
		out = append(out, [2]int{m.Start, m.End})
	}
	return out
}

// TestKinds is the set of the kinds with a pattern.
func TestKinds(t *testing.T) {
	six := []canon.Kind{canon.Email, canon.Phone, canon.TaxCode, canon.IBAN, canon.Card, canon.VAT}
	if pattern.Of(six...) != pattern.All {
		t.Error("the six kinds are not All")
	}
	if pattern.Of(canon.Name, canon.Address, canon.Other, canon.Text) != 0 {
		t.Error("a kind without a pattern is in a set")
	}
	for _, k := range six {
		s := pattern.Of(k)
		for _, other := range six {
			if s.Has(other) != (k == other) {
				t.Errorf("the set of %s and %s", k, other)
			}
		}
	}
}

// TestEmail is T-1976 for e-mail addresses.
func TestEmail(t *testing.T) {
	const v = "mario.rossi+casa@uffici.example.com"
	table(t, canon.Email, []writing{
		{v, v},
		{"scrivi a " + v + " oggi", v},
		{"<" + v + ">", v},
		{"(" + v + ").", v},
		{`"` + v + `"`, v},
		{"mailto:" + v, v},
		{"." + v + ".", v},
		{"MARIO@EXAMPLE.COM", "MARIO@EXAMPLE.COM"},
		{"nicol\u00f2@example.org", "nicol\u00f2@example.org"},
		{strings.Repeat("a", 64) + "@example.com", strings.Repeat("a", 64) + "@example.com"},
		{strings.Repeat("a", 65) + "@example.com", ""},
		// Of a run longer than an address can be, the longest part that can is taken.
		{"a@" + strings.Repeat("abcdefgh.", 28) + "com", "a@" + strings.Repeat("abcdefgh.", 27) + "abcdefgh"},
		{"mario@example", ""},
		{"mario@example.c", ""},
		{"mario@example.123", ""},
		{"mario@" + "example." + strings.Repeat("a", 25), ""},
		{"@mario_club", ""},
		{"mario@@example.com", ""},
		{"a@b@example.com", "b@example.com"},
		{"mario @ example.com", ""},
	})
}

// TestEmailDomain is T-1976: the domain is the longest part of what follows the @ that is written as a domain, and
// what is glued to it stays; a last label that runs into a digit is taken whole when no shorter part is a domain.
func TestEmailDomain(t *testing.T) {
	const v = "mario.rossi@example.com"
	table(t, canon.Email, []writing{
		{v + "-2024", v},
		{v + ".2 volte", v},
		{v + ".bak2", v},
		{v + ".x", v},
		{v + "-3951234567", v},
		{v + "-", v},
		{v + "..it", v},
		{v + ".-it", v},
		{v + "_old", v},
		{v + ".community", v + ".community"},
		{v + "-abc.example", v + "-abc.example"},
		{"mario@example.co-uk", "mario@example.co"},
		{v + "1", v + "1"},
		{v + "x1", v + "x1"},
		{v + "1abc", v + "1abc"},
		{v + "1.", v + "1"},
		{v + "1-2", v + "1"},
		// A shorter part that is a domain is preferred to a label that runs into a digit.
		{"mario@uffici.example.com1", "mario@uffici.example"},
		{"mario@example.c1", ""},
		{"mario@example.1com", ""},
		{"mario@com1", ""},
	})
	want := []string{"email:" + v, "phone:3951234567"}
	if got := found(v+"-3951234567", pattern.All); !reflect.DeepEqual(got, want) {
		t.Errorf("an address and a phone glued to it: %d values found", len(got))
	}
}

// TestEmailLocal is T-1976: of the other characters of RFC 5322 the local part takes the apostrophe alone, straight
// or typographic, and only after a short piece of letters, as in an Italian surname.
func TestEmailLocal(t *testing.T) {
	const v = "mario@example.com"
	var rows []writing
	for _, c := range "!#$*^`~=/?&|{}" {
		rows = append(rows, writing{"ab" + string(c) + v, v}, writing{string(c) + v + string(c), v})
	}
	for _, q := range []string{"'", "\u2019"} {
		for _, s := range []string{"d@", "mario.d@", "dell@", "a_d@", "x-d@", "x+d@", "x%d@", "D@", "l@", "m@", "n@", "o@", "sant@", "de@", "degl@", "dagl@", "dall@", "DELL@"} {
			s = strings.TrimSuffix(s, "@") + q + "angelo@example.com"
			rows = append(rows, writing{s, s}, writing{q + s + q, s})
		}
		rows = append(rows,
			writing{"abcdefg" + q + v, v},
			writing{"Roma" + q + v, v},
			writing{"codice" + q + v, v},
			writing{"e" + q + v, v},
			writing{"mario.citta" + q + v, v},
			writing{"456" + q + v, v},
			writing{"a1" + q + v, v},
			writing{"mario.456" + q + v, v},
			writing{"vedi ..." + q + v + q, v},
			writing{"d" + q + q + v, v},
			writing{"l" + q + "indirizzo" + q + v, v},
		)
	}
	table(t, canon.Email, append(rows,
		writing{"citt\u00e0'x@example.com", "x@example.com"},
		writing{"{" + v + "}", v},
		writing{"**" + v + "**", v},
		writing{"-*" + v + "*", v},
		writing{"key=" + v, v},
		writing{"/" + v, v},
	))
	// Two addresses beside a separator stay two.
	two := []string{"email:a@example.com", "email:c@example.org"}
	for i, text := range []string{
		"?to=a@example.com&cc=c@example.org", "a@example.com|c@example.org", "'a@example.com','c@example.org'",
		"a@example.com/c@example.org", "{a@example.com}{c@example.org}",
	} {
		if got := found(text, pattern.Of(canon.Email)); !reflect.DeepEqual(got, two) {
			t.Errorf("two addresses, row %d: %v", i, spans(text, canon.Email))
		}
	}
}

// TestEmailTwoAts is T-1976: of two @ in one run the first address is taken, and what follows it when it is one too.
func TestEmailTwoAts(t *testing.T) {
	for i, r := range []struct {
		text string
		want []string
	}{
		{"a.b@x.example@y.example.org", []string{"email:a.b@x.example"}},
		{"a.b@example.com.c@example.org", []string{"email:a.b@example.com", "email:c@example.org"}},
		{"a@example.com-2024rossi@example.org", []string{"email:a@example.com", "email:2024rossi@example.org"}},
		{"a@b@example.com", []string{"email:b@example.com"}},
		{"@mario@example.com", []string{"email:mario@example.com"}},
		{"mario@example.com@", []string{"email:mario@example.com"}},
	} {
		if got := found(r.text, pattern.Of(canon.Email)); !reflect.DeepEqual(got, r.want) {
			t.Errorf("row %d: %d values found, want %d; %v", i, len(got), len(r.want), spans(r.text, canon.Email))
		}
	}
}

// TestTaxCode is T-1976 for tax codes: the check character and the letters that stand for digits.
func TestTaxCode(t *testing.T) {
	const v = "RSSMRA80A01A000C"
	table(t, canon.TaxCode, []writing{
		{v, v},
		{"cf " + strings.ToLower(v) + ".", strings.ToLower(v)},
		{"RSS MRA 80A01 A000C", "RSS MRA 80A01 A000C"},
		{"CF:" + v, v},
		{"VRDLGU75C12A000L", "VRDLGU75C12A000L"},
		{"RSSMRA8LA0MA000F", "RSSMRA8LA0MA000F"},
		{"RSSMRA80A01A000D", "RSSMRA80A01A000D"}, // a wrong check character: a near miss (O-8)
		{"RSSMRA80A01A0000", ""},                 // a digit where the check letter is
		{"RSSM RA80A01A000C", ""},                // a space that is not between two groups
		{"RSS-MRA-80A01-A000C", ""},
		{"RSSMRA80A01A000CX", ""},
		{"XRSSMRA80A01A000C", ""},
	})
	for code, want := range map[string]bool{v: true, "RSSMRA8LA0MA000F": true, "RSSMRA80A01A000D": false, "": false,
		"RSSMRA80A01A000": false} {
		if pattern.TaxCodeChecked(code) != want {
			t.Errorf("TaxCodeChecked of %d characters, want %v", len(code), want)
		}
	}
}

// TestIBAN is T-1976 for IBANs: the remainder and the length of the country.
func TestIBAN(t *testing.T) {
	const (
		v       = "IT18X9999900000000000000123"
		german  = "DE93999999990000000001"
		unknown = "ZZ18999999999999999999"
	)
	table(t, canon.IBAN, []writing{
		{v, v},
		{"sul conto " + v + " entro", v},
		{strings.ToLower(v), strings.ToLower(v)},
		{"IT18 X999 9900 0000 0000 0000 123", "IT18 X999 9900 0000 0000 0000 123"},
		{"IT18-X999-9900-0000-0000-0000-123 ora", "IT18-X999-9900-0000-0000-0000-123"},
		{"IBAN:" + v, v},
		{german, german},
		{"NL10ZZZZ0000000001", "NL10ZZZZ0000000001"},
		{"NO6099990000001", "NO6099990000001"},
		{unknown, unknown},
		{"IT19X9999900000000000000123", "IT19X9999900000000000000123"}, // a wrong remainder, Italian (O-8)
		{"IT68X999990000000000000012", ""},                             // right remainder, one short for the country
		{"DE2599999999000000000", ""},                                  // the same
		{"XX" + v, ""},
	})
	for key, want := range map[string]bool{v: true, german: true, unknown: true, "DE2599999999000000000": false,
		"IT19X9999900000000000000123": false, "": false, "IT18": false} {
		if pattern.IBANChecked(key) != want {
			t.Errorf("IBANChecked of %d characters, want %v", len(key), want)
		}
	}
}

// TestCard is T-1976 for card numbers: the Luhn digit, and the first digits and the length of a network. The
// numbers are those that the networks publish for tests, or made of zeros.
func TestCard(t *testing.T) {
	const v = "4111111111111111"
	table(t, canon.Card, []writing{
		{v, v},
		{"carta " + v + " scaduta", v},
		{"4111 1111 1111 1111", "4111 1111 1111 1111"},
		{"4111-1111-1111-1111", "4111-1111-1111-1111"},
		{`{"card": 5555555555554444}`, "5555555555554444"},
		{"3782 822463 10005", "3782 822463 10005"},
		{"2223003122003222", "2223003122003222"},
		{"6011111111111117", "6011111111111117"},
		{"36227206271667", "36227206271667"},
		{"3566002020360505", "3566002020360505"},
		{"6200000000000005", "6200000000000005"},
		{"4222222222222", "4222222222222"},
		{"4111111111111112", ""},         // wrong Luhn digit
		{"9111111111111110", ""},         // no network
		{"3782822463100057", ""},         // a length that the network does not have
		{"411111111111111111111111", ""}, // too long
		{"a4111111111111111", ""},
	})
	for key, want := range map[string]bool{v: true, "378282246310005": true, "4111111111111112": false,
		"9111111111111110": false, "": false, "411111111111111A": false} {
		if pattern.CardChecked(key) != want {
			t.Errorf("CardChecked of %d characters, want %v", len(key), want)
		}
	}
}

// TestVAT is T-1976 for VAT numbers: the check digit, the office code and the announcing words.
func TestVAT(t *testing.T) {
	const (
		v    = "23456780016" // office 001
		away = "34567899991" // office 999
		odd  = "78901232005" // an office code that no office has
	)
	if !pattern.VATChecked(odd) {
		t.Fatal("the number of no office has no right check digit")
	}
	table(t, canon.VAT, []writing{
		{v, v},
		{"IT" + v, "IT" + v},
		{"it " + v, "it " + v},
		{"num " + v + " del fornitore", v},
		{away, away},
		{`{"vat": ` + v + `}`, v},
		{"23456780017", ""}, // wrong check digit
		{odd, ""},
		{"p.iva " + odd, odd},
		{"P.IVA:" + odd, odd},
		{"Partita IVA: " + odd, odd},
		{"p. iva " + odd, odd},
		{"VAT " + odd, odd},
		{"c.f. " + odd, odd},
		{"p.iva del cliente " + odd, ""}, // the word is not just before
		{"privat " + odd, ""},            // no word of its own
		{"p.iva 23456780017", ""},
		{"2345678001", ""},
		{"234567800160", ""},
	})
	for key, want := range map[string]bool{v: true, "IT" + v: true, "23456780017": false, "": false, "2345678001A": false} {
		if pattern.VATChecked(key) != want {
			t.Errorf("VATChecked of %d characters, want %v", len(key), want)
		}
	}
}

// TestVATFirstDigit is T-1976: the rule does not look at the first digit (sprint 16.3, section 10).
func TestVATFirstDigit(t *testing.T) {
	const body = "345678001"
	for first := byte('0'); first <= '9'; first++ {
		number := string(first) + body
		sum := 0
		for i := range number {
			d := int(number[i] - '0')
			if i%2 == 1 {
				if d *= 2; d > 9 {
					d -= 9
				}
			}
			sum += d
		}
		number += string(rune('0' + (10-sum%10)%10))
		if !pattern.VATChecked(number) {
			t.Errorf("first digit %c: the check refuses", first)
		}
		if got := pattern.Find(number, 0, len(number), pattern.Of(canon.VAT)); len(got) != 1 {
			t.Errorf("first digit %c: %d values found", first, len(got))
		}
	}
}

// TestKindsOnOneSpan is T-1976: of two kinds on one span the longest wins, then the order of the table.
func TestKindsOnOneSpan(t *testing.T) {
	const iban = "IT18 X999 9900 0000 0000 0000 123"
	for i, r := range []struct {
		text string
		want []string
	}{
		{iban, []string{"iban:" + iban}},
		// The eleven digits of the tax code of a company are a VAT number.
		{"23456780016", []string{"vat:23456780016"}},
		// A VAT number that reads as a phone too.
		{"tel 03456780018", []string{"vat:03456780018"}},
		{"a@example.com e 3951234567", []string{"email:a@example.com", "phone:3951234567"}},
	} {
		if got := found(r.text, pattern.All); !reflect.DeepEqual(got, r.want) {
			t.Errorf("row %d: %d values found, want %d", i, len(got), len(r.want))
		}
	}
}

// TestGroupSeparators is T-1976: the groups of a value are parted by a tab, a line break or a space of any width as by
// a plain space, and the match is where the value is in the text.
func TestGroupSeparators(t *testing.T) {
	for i, sep := range []string{"\t", "\n", "\r\n", "\u00a0", "\u202f", "\u2009"} {
		for kind, v := range map[canon.Kind]string{
			canon.Card:    "4111 1111 1111 1111",
			canon.IBAN:    "IT18 X999 9900 0000 0000 0000 123",
			canon.TaxCode: "RSS MRA 80A01 A000C",
			canon.Phone:   "395 123 4567",
			canon.VAT:     "IT 23456780016",
		} {
			value := strings.ReplaceAll(v, " ", sep)
			text := "\u00e8\u00a0qui: " + value + sep + "ora"
			want := []string{string(kind) + ":" + value}
			if got := found(text, pattern.Of(kind)); !reflect.DeepEqual(got, want) {
				t.Errorf("separator %d, %s: %d values found", i, kind, len(got))
			}
		}
	}
	table(t, canon.Phone, []writing{
		// Two numbers on two lines stay two numbers, and an amount with spaces of another width stays an amount.
		{"tel\n123456", "123456"},
		{"8\u00a0832\u00a0297 euro", ""},
		{"8\u202f832\u202f297", ""},
		{"395  123 4567", ""},
	})
	two := "347 123 4567\n348 765 4321"
	if got := found(two, pattern.Of(canon.Phone)); len(got) != 2 {
		t.Errorf("two numbers on two lines: %d found", len(got))
	}
}

// TestPartOfAText is T-1976: Find stays inside the part asked, and reads before it for an announcing word only.
func TestPartOfAText(t *testing.T) {
	const text = `{"tel":"123456","b":"3951234567"}`
	at := strings.Index(text, "123456")
	got := pattern.Find(text, at, at+6, pattern.All)
	if len(got) != 1 || got[0] != (pattern.Match{Start: at, End: at + 6, Kind: canon.Phone}) {
		t.Errorf("the announced number of a leaf: %v", got)
	}
	if got := pattern.Find(text, 0, at, pattern.All); len(got) != 0 {
		t.Errorf("before the leaf: %v", got)
	}
	if got := pattern.Find(text, at, at+6, pattern.Of(canon.Email)); len(got) != 0 {
		t.Errorf("another kind: %v", got)
	}
}
