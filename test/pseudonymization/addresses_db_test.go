package pseudonymization_test

// An address is compared with its signs, as a value of others and an e-mail address are: two that differ by a sign are
// two values, so that neither is ever restored as the other.

import (
	"strings"
	"testing"
)

// T-2780 for addresses: declared ones, found by what the scope knows.
func TestDeclaredAddressesKeepTheirSigns(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	const half, twelve = "Via Roma 1/2", "Via Roma 12"
	w.register(t, "c", obj{"id": "p1", "addresses": []string{half, twelve}})
	text := "da " + half + " a " + twelve + "."
	out := w.protected(t, "c", text)
	tokens := tokensIn(out)
	if len(tokens) != 2 || tokens[0] == tokens[1] || strings.Contains(out, "Roma") {
		t.Fatalf("two addresses: %q", out)
	}
	if got := w.restored(t, "c", out); got != text {
		t.Errorf("restored %q", got)
	}
	// Capitals and white space do not count: the token is that of the address, which comes back as declared.
	if got := w.protected(t, "c", "VIA  ROMA\u00a012"); got != tokens[1] {
		t.Errorf("other capitals and spaces: %q, want %s", got, tokens[1])
	}
	// Accents do not count to find it, and what is found comes back as it is written.
	if got := w.protected(t, "c", "via r\u00f3ma 12"); strings.Contains(got, "12") || w.restored(t, "c", got) != "via r\u00f3ma 12" {
		t.Errorf("an accent: %q", got)
	}
	for _, other := range []string{"Via Roma 1-2", "Via Roma 1 2", "Via Roma, 12", "Via Roma 1.2"} {
		if got := w.protected(t, "c", other); got != other {
			t.Errorf("other signs are found: %q became %q", other, got)
		}
	}
}

// An address that the recognizer finds, with a canonical form or without one, is never one entry with an address that
// differs by a sign.
func TestFoundAddressesKeepTheirSigns(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	// One canonical form for two writings, with a sign inside and without any.
	w.rec.Canonical("address", "Via Zeta 1/2", "viazeta12")
	w.rec.Canonical("address", "Via Zeta 12", "viazeta12")
	w.rec.Canonical("address", "Via Rho 3/4", "via rho 34")
	w.rec.Canonical("address", "Via Rho 34", "via rho 34")
	w.rec.addresses("Via Tau 5/6", "Via Tau 56")
	for _, two := range [][2]string{{"Via Zeta 1/2", "Via Zeta 12"}, {"Via Rho 3/4", "Via Rho 34"}, {"Via Tau 5/6", "Via Tau 56"}} {
		first, second := w.protected(t, "c", two[0]), w.protected(t, "c", two[1])
		if first == second || first == two[0] || second == two[1] {
			t.Errorf("%q and %q: %q and %q", two[0], two[1], first, second)
		}
		for i, token := range []string{first, second} {
			if got := w.restored(t, "c", token); got != two[i] {
				t.Errorf("%q is restored as %q", two[i], got)
			}
		}
	}
}
