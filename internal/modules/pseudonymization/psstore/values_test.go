package psstore

import (
	"encoding/binary"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
)

// byV07 is a plaintext as v0.7 sealed it: the first form with no key, the second with one.
func byV07(t rowToken, key, shown string) []byte {
	if key == "" {
		return append(t.head(0x01), shown...)
	}
	b := binary.AppendUvarint(t.head(0x02), uint64(len(key)))
	return append(append(b, key...), shown...)
}

// TestThirdForm is T-2793: every row written says whether its value is given or as written, and holds the key only
// when the text does not give it back.
func TestThirdForm(t *testing.T) {
	tok := rowToken{kind: "phone", number: 3}
	for _, c := range []struct {
		asWritten  bool
		key, shown string
		held       bool
	}{
		{false, "3420001234", "342 000 1234", false},
		{false, "393420001234", "342 000 1234", true},
		{true, "ab-12", "Ab-12", false},
		{true, "ab@example.test", "Ab Example", true},
	} {
		plain := plaintext(tok, canon.Normalized, c.asWritten, c.key, c.shown)
		if plain[0] != 0x03 {
			t.Fatalf("form %#x", plain[0])
		}
		if held := len(plain) > len(tok.head(0x03))+1+len(c.shown); held != c.held {
			t.Errorf("%q: the key held is %v", c.shown, held)
		}
		key, shown, asWritten, ok := bound(tok, canon.Normalized, plain)
		if !ok || key != c.key || shown != c.shown || asWritten != c.asWritten {
			t.Errorf("%q: %q %q %v %v", c.shown, key, shown, asWritten, ok)
		}
	}
}

// TestRowsOfV07: a row of v0.7 is read as v0.7 compared it.
func TestRowsOfV07(t *testing.T) {
	for _, c := range []struct {
		kind, key, shown, want string
		asWritten              bool
	}{
		{"name", "", "D'Zeta", "d'zeta", false},
		{"phone", "", "+39 342 000 1234", "393420001234", false},
		{"phone", "3420001234", "+39 342 000 1234", "3420001234", false},
		{"tax_code", "", "ZTAQRS 80A01 H501U", "ztaqrs80a01h501u", false},
		{"iban", "", "IT60 X054 2811", "it60x0542811", false},
		{"card", "", "4111-1111-1111", "411111111111", false},
		{"vat", "", "IT 0123.456", "it0123456", false},
		{"email", "", "J.Doe1@Example.test", "j.doe1@example.test", true},
		{"address", "", "Via Zeta 1, 12", "via zeta 1, 12", true},
		{"other", "", "AB.1-2", "ab.1-2", true},
		{"other", "ab  12", "ab 12", "ab 12", true},
		{"text", "", "<NAME_1>", "<NAME_1>", true},
		// A row of a kind of 17.2, in a form of v0.7.
		{"bank_account", "", "IT60 X054 2811", "it60 x054 2811", true},
		{"date", "", "1.12.2026", "1.12.2026", true},
	} {
		tok := rowToken{kind: c.kind, number: 1}
		key, shown, asWritten, ok := bound(tok, canon.Normalized, byV07(tok, c.key, c.shown))
		if !ok || key != c.want || shown != c.shown || asWritten != c.asWritten {
			t.Errorf("%s %q: %q %q %v %v, want %q %v", c.kind, c.shown, key, shown, asWritten, ok, c.want, c.asWritten)
		}
	}
	// Two stored addresses with the same letters and digits stay two keys.
	tok := rowToken{kind: "address", number: 1}
	one, _, _, _ := bound(tok, canon.Normalized, byV07(tok, "", "Via Zeta 1, 12"))
	two, _, _, _ := bound(tok, canon.Normalized, byV07(tok, "", "Via Zeta 11, 2"))
	if one == two {
		t.Error("two stored addresses have one key")
	}
}

// TestExactRows: an exact scope keeps the text, but for the composition of a name word.
func TestExactRows(t *testing.T) {
	for kind, want := range map[string]string{"phone": "Ab  1", "name": "Ab  1"} {
		tok := rowToken{kind: kind, number: 1}
		for _, plain := range [][]byte{byV07(tok, "", "Ab  1"), plaintext(tok, canon.Exact, true, want, "Ab  1")} {
			key, shown, asWritten, ok := bound(tok, canon.Exact, plain)
			if !ok || key != want || shown != "Ab  1" || !asWritten {
				t.Errorf("%s: %q %q %v %v", kind, key, shown, asWritten, ok)
			}
		}
	}
	tok := rowToken{kind: "name", number: 1}
	if key, _, _, _ := bound(tok, canon.Exact, byV07(tok, "", "e\u0301")); key != "\u00e9" {
		t.Errorf("a name word of an exact scope: %q", key)
	}
}

// TestUnreadableForms: an unknown form, unknown flags, a key that is cut and the token of another row.
func TestUnreadableForms(t *testing.T) {
	tok := rowToken{kind: "phone", number: 1}
	good := plaintext(tok, canon.Normalized, false, "12", "1 2")
	for what, plain := range map[string][]byte{
		"empty":     nil,
		"form":      append(tok.head(0x04), "x"...),
		"flags":     append(tok.head(0x03), 0x04, 'x'),
		"no flags":  tok.head(0x03),
		"cut key":   append(tok.head(0x03), 0x02, 0x09, 'x'),
		"other row": plaintext(rowToken{kind: "phone", number: 2}, canon.Normalized, false, "12", "1 2"),
		// The two forms of 0.7: the text alone, and a key before the text.
		"first form":  append(tok.head(0x01), "x"...),
		"second form": append(tok.head(0x02), 0x01, '1', 'x'),
	} {
		if _, _, _, ok := bound(tok, canon.Normalized, plain); ok {
			t.Errorf("%s: read", what)
		}
	}
	if _, _, _, ok := bound(tok, canon.Normalized, good); !ok {
		t.Error("a good row is not read")
	}
}

// TestNumberRows: a number of v0.7 whose digits hold a sign is not the number without it.
func TestNumberRows(t *testing.T) {
	for shown, asWritten := range map[string]bool{"3420001234": false, "12.5": true, "-125": true} {
		tok := rowToken{kind: "phone", number: 1, asNumber: true}
		key, _, got, ok := bound(tok, canon.Normalized, byV07(tok, "", shown))
		if !ok || key != shown || got != asWritten {
			t.Errorf("%q: %q %v %v", shown, key, got, ok)
		}
	}
}
