package psstore

import (
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// TestSealedForm is T-2793: every row written says whether its value is given or as written, and holds the key only
// when the text does not give it back.
func TestSealedForm(t *testing.T) {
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
		if held := len(plain) > len(tok.head())+1+len(c.shown); held != c.held {
			t.Errorf("%q: the key held is %v", c.shown, held)
		}
		key, shown, asWritten, ok := bound(tok, canon.Normalized, plain)
		if !ok || key != c.key || shown != c.shown || asWritten != c.asWritten {
			t.Errorf("%q: %q %q %v %v", c.shown, key, shown, asWritten, ok)
		}
	}
	// Two addresses with the same letters and digits stay two keys.
	address := rowToken{kind: "address", number: 1}
	read := func(shown string) string {
		key, _, _, ok := bound(address, canon.Normalized, plaintext(address, canon.Normalized, true,
			scope.KeyAs(canon.Normalized, true, shown), shown))
		if !ok {
			t.Fatalf("%q is not read", shown)
		}
		return key
	}
	if read("Via Zeta 1, 12") == read("Via Zeta 11, 2") {
		t.Error("two addresses have one key")
	}
}

// TestExactRows: an exact scope keeps the text, but for the composition of a name word.
func TestExactRows(t *testing.T) {
	for kind, want := range map[string]string{"phone": "Ab  1", "name": "Ab  1"} {
		tok := rowToken{kind: kind, number: 1}
		key, shown, asWritten, ok := bound(tok, canon.Exact, plaintext(tok, canon.Exact, true, want, "Ab  1"))
		if !ok || key != want || shown != "Ab  1" || !asWritten {
			t.Errorf("%s: %q %q %v %v", kind, key, shown, asWritten, ok)
		}
	}
	tok := rowToken{kind: "name", number: 1}
	if key, _, _, _ := bound(tok, canon.Exact, plaintext(tok, canon.Exact, true, "\u00e9", "e\u0301")); key != "\u00e9" {
		t.Errorf("a name word of an exact scope: %q", key)
	}
}

// TestUnreadableForms: an unknown form, unknown flags, a key that is cut and the token of another row.
func TestUnreadableForms(t *testing.T) {
	tok := rowToken{kind: "phone", number: 1}
	good := plaintext(tok, canon.Normalized, false, "12", "1 2")
	for what, plain := range map[string][]byte{
		"empty":     nil,
		"form":      append([]byte{0x04}, tok.head()[1:]...),
		"flags":     append(tok.head(), 0x04, 'x'),
		"no flags":  tok.head(),
		"cut key":   append(tok.head(), 0x02, 0x09, 'x'),
		"other row": plaintext(rowToken{kind: "phone", number: 2}, canon.Normalized, false, "12", "1 2"),
		// The two forms of 0.7: the text alone, and a key before the text.
		"first form":  append(append([]byte{0x01}, tok.head()[1:]...), 'x'),
		"second form": append(append([]byte{0x02}, tok.head()[1:]...), 0x01, '1', 'x'),
	} {
		if _, _, _, ok := bound(tok, canon.Normalized, plain); ok {
			t.Errorf("%s: read", what)
		}
	}
	if _, _, _, ok := bound(tok, canon.Normalized, good); !ok {
		t.Error("a good row is not read")
	}
}

// TestNumberRows: a number is read as it was stored, and one with a sign is compared as written.
func TestNumberRows(t *testing.T) {
	for shown, asWritten := range map[string]bool{"3420001234": false, "12.5": true, "-125": true} {
		tok := rowToken{kind: "phone", number: 1, asNumber: true}
		key, _, got, ok := bound(tok, canon.Normalized, plaintext(tok, canon.Normalized, asWritten, shown, shown))
		if !ok || key != shown || got != asWritten {
			t.Errorf("%q: %q %v %v", shown, key, got, ok)
		}
	}
}
