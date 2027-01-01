package detect_test

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// back restores the texts of a call with what the vault and the call hold.
func back(t *testing.T, v *vault, got outcome) (out []string) {
	t.Helper()
	after := newVault()
	for ref, shown := range v.shown {
		after.shown[ref] = shown
	}
	after.apply(got.Plan)
	for _, text := range got.texts {
		out = append(out, restore(t, text, after.shown))
	}
	return out
}

// T-2781: a stored value is looked for by what was written, and its canonical form only tells that a finding is it. A
// phone learnt without its prefix is so restored as the number the text has, with its prefix or without.
func TestAPhoneLearntWithoutItsPrefix(t *testing.T) {
	const learnt, e164 = "342 000 1234", "+393420001234"
	vault := func() *vault {
		v := newVault()
		v.apply(scope.Plan{Entries: []scope.NewEntry{{Kind: scope.KindPhone, Number: 1, Key: "393420001234", Shown: learnt}}})
		return v
	}
	rules := ruled(t, []scope.Kind{scope.KindPhone})
	for _, c := range []struct{ text, sent, restored string }{
		{"+39 342 000 1234", "+39 <PHONE_1>", "+39 342 000 1234"},
		{"(+39) 342 000 1234", "(+39) <PHONE_1>", "(+39) 342 000 1234"},
		{"+39.342.000.1234", "+39.<PHONE_1>", "+39.342 000 1234"},
		{"342-000-1234", "<PHONE_1>", learnt},
	} {
		v := vault()
		got := judged(t, nil, ruled(t, nil), v, "it", "tel "+c.text+", ciao")
		sent(t, "no recognizer", got, "tel "+c.sent+", ciao")
		if r := back(t, v, got)[0]; r != "tel "+c.restored+", ciao" {
			t.Errorf("%s with no recognizer: restored %q", c.text, r)
		}
		// Found with its canonical form it is the stored value, and its place is that of the finding, whole.
		got = judged(t, marking(verified(of("phone", c.text), e164)), rules, v, "it", "tel "+c.text+", ciao")
		sent(t, "found", got, "tel <PHONE_1>, ciao")
		if r := back(t, v, got)[0]; r != "tel "+learnt+", ciao" {
			t.Errorf("%s found: restored %q", c.text, r)
		}
	}
	// Learnt at one place of a call and met at another with its prefix, whichever stands first.
	const again = "+39 342-000-1234"
	for _, texts := range [][]string{{learnt, again}, {again, learnt}} {
		v := newVault()
		got := judged(t, marking(verified(of("phone", learnt), e164)), rules, v, "it", texts...)
		if len(got.Plan.Entries) != 1 {
			t.Errorf("one call: %d entries", len(got.Plan.Entries))
		}
		for i, r := range back(t, v, got) {
			if strings.ReplaceAll(r, "-", " ") != strings.ReplaceAll(texts[i], "-", " ") {
				t.Errorf("one call: %q restored as %q", texts[i], r)
			}
		}
	}
}

// A declared phone that is part of a longer number found is another value: the finding is replaced whole.
func TestAFindingAroundADeclaredPhone(t *testing.T) {
	v := registered(t, scope.Person{ID: "a", Phones: []string{"342 000 1234"}})
	const text = "tel +39 342 000 1234"
	got := judged(t, marking(verified(of("phone", "+39 342 000 1234"), "+393420001234")),
		ruled(t, []scope.Kind{scope.KindPhone}), v, "it", text)
	sent(t, "found around it", got, "tel <PHONE_2>")
	if r := back(t, v, got)[0]; r != text {
		t.Errorf("restored %q", r)
	}
}

// T-2790: a term is stored and restored as the policy writes it, also where the search for what the call learnt finds
// it a second time.
func TestATermComesBackAsThePolicyWritesIt(t *testing.T) {
	v := newVault()
	got := judged(t, nil, ruled(t, nil, terms("PROJECT", "ORD 2024", "A%20B1")), v, "it", "see ORD-2024 and a%20b1")
	sent(t, "terms", got, "see <PROJECT_1> and <PROJECT_2>")
	if r := back(t, v, got)[0]; r != "see ORD 2024 and A%20B1" {
		t.Errorf("restored %q", r)
	}
	v.apply(got.Plan)
	sent(t, "the next call", judged(t, nil, ruled(t, nil, terms("PROJECT", "ORD 2024")), v, "it", "ord/2024"), "<PROJECT_1>")
}

// The signs at the ends of a declared name are in its place also where a document writes one as an escape.
func TestSignsOfANameInADocument(t *testing.T) {
	v := registered(t, named1("a", scope.Name{Text: "@sofi_85"}), named1("b", scope.Name{Text: `"Bet7"`}))
	got := judged(t, nil, ruled(t, nil), v, "it", `{"a":"\u0040sofi_85"}`, `{"a":"Bet7"}`)
	sent(t, "a document", got, `{"a":"<PERSON_1:NAME_2>"}`, `{"a":"<PERSON_3:NAME_4>"}`)
	if r := back(t, v, got)[0]; r != `{"a":"@sofi_85"}` {
		t.Errorf("restored %q", r)
	}
}
