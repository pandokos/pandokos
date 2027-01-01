package scope_test

import (
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// A given value is found without the signs at its ends. Those that its stored writing has, where the text has them
// just there, go into the place, so that the writing does not come back with a sign twice.
func TestSignsAtTheEnds(t *testing.T) {
	b := newBox(t, scope.Options{})
	if _, err := b.register(scope.Person{ID: "p", Phones: []string{"+39 342 000 1234", "(343) 000 5678"},
		TaxCodes: []string{"ZX 12 (int. 4)"}, IBAN: []string{"344 000 9012+"}}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		before, found, after string
		kind                 scope.Kind
		want                 string
	}{
		{"+", "39 342 000 1234", "", scope.KindPhone, "<PHONE_1>"},
		{"(", "343) 000 5678", "", scope.KindPhone, "<PHONE_2>"},
		{"", "ZX 12 (int. 4", ")", scope.KindTaxCode, "<TAXCODE_1>"},
		{"al ", "344 000 9012", "+ e", scope.KindBankAccount, "al <BANKACCOUNT_1> e"},
		// A sign that the writing does not have stays outside, and one that it has is taken once.
		{"[+", "39.342.000.1234", "]", scope.KindPhone, "[<PHONE_1>]"},
		{"((", "343) 000 5678", "", scope.KindPhone, "(<PHONE_2>"},
		// A place that has the signs, and a text that has none of them.
		{"", "+39 342 000 1234", "", scope.KindPhone, "<PHONE_1>"},
		{"", "39 342 000 1234", "", scope.KindPhone, "<PHONE_1>"},
	} {
		text := c.before + c.found + c.after
		a := b.protect(input{text: text, spots: []spot{{start: len(c.before), end: len(c.before) + len(c.found), kind: string(c.kind)}}})
		if a.err != nil {
			t.Fatal(a.err)
		}
		if a.out[0] != c.want {
			t.Errorf("%q: %q, want %q", text, a.out[0], c.want)
		}
	}
}

// A new value whose writing has a sign that its place does not, as one found by a value learnt in the call, takes the
// sign into its place.
func TestSignsOfANewValue(t *testing.T) {
	b := newBox(t, scope.Options{})
	const text = "il numero +39 342 000 1234."
	v, err := jsontext.Decode(text, true)
	if err != nil {
		t.Fatal(err)
	}
	repl, _, _, err := b.s.Protect([]scope.Text{{View: v}}, [][]scope.Found{{{Start: 11, End: 26, Kind: scope.KindPhone,
		Written: "+39 342 000 1234", Canonical: "+393420001234", Given: true}}})
	if err != nil {
		t.Fatal(err)
	}
	if out, err := v.Rewrite(repl[0]); err != nil || out != "il numero <PHONE_1>." {
		t.Errorf("%q %v", out, err)
	}
}
