package scope_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// place is a text that is one value, as a finding of detection gives it: given says that somebody gave the value
// it was found by.
func place(kind scope.Kind, canonical string, given bool) func(text string) scope.Found {
	return func(text string) scope.Found {
		return scope.Found{Start: 0, End: len(text), Kind: kind, Canonical: canonical, Given: given || canonical != ""}
	}
}

// one protects a text that is one value, and gives its token.
func (b *box) one(text string, f func(string) scope.Found) string {
	b.t.Helper()
	return b.found(text, f(text))
}

func (b *box) restoresTo(token, want string) {
	b.t.Helper()
	if got, _ := b.restore(token); got != want {
		b.t.Errorf("%s restores %q, want %q", token, got, want)
	}
}

// TestValuesAsWritten is T-2780: a value that nobody vouches for keeps every sign, so that two that have the same
// letters and digits are two values.
func TestValuesAsWritten(t *testing.T) {
	for kind, two := range map[scope.Kind][2]string{
		scope.KindDate:           {"1.12.2026", "11.2.2026"},
		scope.KindNetworkAddress: {"10.0.1.12", "10.0.11.2"},
	} {
		b := newBox(t, scope.Options{})
		first, second := b.one(two[0], place(kind, "", false)), b.one(two[1], place(kind, "", false))
		if first == second {
			t.Errorf("%s: one token for two values", kind)
		}
		b.restoresTo(first, two[0])
		b.restoresTo(second, two[1])
	}
	b := newBox(t, scope.Options{})
	first := b.one("Via Zeta 1, Rho", place(scope.KindAddress, "", false))
	expect(t, "other capitals", b.one("VIA ZETA 1,  RHO", place(scope.KindAddress, "", false)), first)
}

// TestAddressesOfElectronicMail is T-2780: a canonical form with a sign inside, and a declared address, are as
// written.
func TestAddressesOfElectronicMail(t *testing.T) {
	const dotted, plain = "j.doe1@example.com", "jdoe1@example.com"
	found := func(address string) func(string) scope.Found { return place(scope.KindEmail, address, false) }
	t.Run("both found", func(t *testing.T) {
		b := newBox(t, scope.Options{})
		one, two := b.one(dotted, found(dotted)), b.one(plain, found(plain))
		if one == two {
			t.Fatal("one token for two addresses")
		}
		b.restoresTo(one, dotted)
		b.restoresTo(two, plain)
	})
	for declared, other := range map[string]string{dotted: plain, plain: dotted} {
		b := newBox(t, scope.Options{})
		if _, err := b.register(scope.Person{ID: "a", Emails: []string{declared}}); err != nil {
			t.Fatal(err)
		}
		one, two := b.one(declared, found(declared)), b.one(other, found(other))
		expect(t, "the declared one", one, "<EMAIL_1>")
		expect(t, "the other", two, "<EMAIL_2>")
		b.restoresTo(one, declared)
		b.restoresTo(two, other)
		// Also without a canonical form: a declared address found by its characters, in other capitals.
		expect(t, "other capitals", b.one("J"+declared[1:], place(scope.KindEmail, "", false)), one)
	}
}

// TestGivenValues is T-2781: a declared value, and a canonical form with no sign inside, are compared by their
// letters and digits.
func TestGivenValues(t *testing.T) {
	phone := "+39 342 000 1234"
	writings := []string{phone, "+39.342.000.1234", "39-342-000-1234", "(39) 342/000/1234", "39 3420001234"}
	b := newBox(t, scope.Options{})
	if _, err := b.register(scope.Person{ID: "a", Phones: writings[:1]}); err != nil {
		t.Fatal(err)
	}
	for _, w := range writings {
		expect(t, w, b.one(w, place(scope.KindPhone, "", true)), "<PHONE_1>")
		// Found by the recognizer alone, with no canonical form.
		expect(t, w+" found", b.one(w, place(scope.KindPhone, "", false)), "<PHONE_1>")
	}
	expect(t, "canonical", b.one("342 000 1234", place(scope.KindPhone, "+393420001234", false)), "<PHONE_1>")

	// Found first: the canonical form is the key, and the writing is another.
	b = newBox(t, scope.Options{})
	const national, e164 = "342 000 1234", "+393420001234"
	expect(t, "found", b.one(national, place(scope.KindPhone, e164, false)), "<PHONE_1>")
	expect(t, "by its text", b.one("342-000-1234", place(scope.KindPhone, "", true)), "<PHONE_1>")
	var keys []string
	for _, v := range b.s.Known().Values {
		if v.AsWritten {
			t.Errorf("a value with a sign-free canonical form is looked for as written")
		}
		keys = append(keys, v.Key)
	}
	slices.Sort(keys)
	if want := []string{"3420001234", "393420001234"}; !slices.Equal(keys, want) {
		t.Errorf("looked for %q, want %q", keys, want)
	}
	if _, err := b.register(scope.Person{ID: "a", Phones: []string{"+39 (342) 000-1234"}}); err != nil {
		t.Fatal(err)
	}
	expect(t, "declared after", b.one(phone, place(scope.KindPhone, "", true)), "<PHONE_1>")

	// Without a canonical form two writings are two values.
	b = newBox(t, scope.Options{})
	if one, two := b.one("AB-12", place(scope.KindIDCode, "", false)), b.one("AB 12", place(scope.KindIDCode, "", false)); one == two {
		t.Error("two writings that nobody vouches for are one token")
	}

	// An exact scope keeps the writing and does not use the canonical form.
	b = newBox(t, scope.Options{Restore: canon.Exact})
	one := b.one(national, place(scope.KindPhone, e164, false))
	if two := b.one("342-000-1234", place(scope.KindPhone, e164, false)); one == two {
		t.Error("an exact scope: two writings are one token")
	}
	expect(t, "exact again", b.one(national, place(scope.KindPhone, "", false)), one)
	for _, v := range b.s.Known().Values {
		if v.Key != national && v.Key != "342-000-1234" {
			t.Errorf("an exact scope looks for %q", v.Key)
		}
	}
}

// TestTwoStoredValuesWithOneKey is T-2783: the lowest number takes new texts, both tokens restore, and erasing the
// value erases both, in any order of the rows.
func TestTwoStoredValuesWithOneKey(t *testing.T) {
	entry := func(n int, shown string) scope.NewEntry {
		return scope.NewEntry{Kind: scope.KindOther, Label: "BADGE", Number: n, Key: "ab zq", Shown: shown, AsWritten: true}
	}
	rows := []scope.NewEntry{entry(1, "AB Zq"), entry(2, "ab zq")}
	find := func(text string) scope.Found {
		return scope.Found{Start: 0, End: len(text), Kind: scope.KindOther, Label: "BADGE"}
	}
	for range 2 {
		slices.Reverse(rows)
		fill := func() *box {
			b := newBox(t, scope.Options{})
			b.apply(scope.Plan{Entries: rows})
			return b
		}
		b := fill()
		expect(t, "the lowest", b.one("Ab Zq", find), "<BADGE_1>")
		b.restoresTo("<BADGE_1>", "AB Zq")
		b.restoresTo("<BADGE_2>", "ab zq")
		for name, sel := range map[string]scope.Selector{
			"by value": {Values: []scope.Value{{Text: "ab  ZQ"}}},
			"by token": {Tokens: []string{"<BADGE_2>"}},
		} {
			if rep := fill().erase(sel); rep.Entries != 2 {
				t.Errorf("%s: %d entries erased, want 2", name, rep.Entries)
			}
		}
		// The next lowest takes the place of one that goes.
		b.apply(scope.Plan{Deleted: scope.Deleted{Entries: []scope.Ref{{Kind: scope.KindOther, Label: "BADGE", Number: 1}}}})
		expect(t, "the next", b.one("Ab Zq", find), "<BADGE_2>")
	}
}

// TestEraseByEveryKey: a value to erase is compared as given and as written, and a value with a canonical form is
// found by both its keys, also in another scope of the group.
func TestEraseByEveryKey(t *testing.T) {
	b := newBox(t, scope.Options{})
	b.one("342 000 1234", place(scope.KindPhone, "+393420001234", false))
	b.one("Ab-12", place(scope.KindIDCode, "", false))
	if rep := b.erase(scope.Selector{Values: []scope.Value{{Text: "342.000.1234"}, {Text: "AB-12"}}}); rep.Entries != 2 || len(rep.Unmatched) != 0 {
		t.Errorf("%d entries erased, unmatched %v", rep.Entries, rep.Unmatched)
	}
	b.one("342 000 1234", place(scope.KindPhone, "+393420001234", false))
	other := newBox(t, scope.Options{})
	other.one("342-000-1234", place(scope.KindPhone, "", false))
	keys := b.s.Keys(scope.Selector{Values: []scope.Value{{Text: "+39 342 000 1234"}}})
	for i := range keys {
		keys[i].Shown = "" // as one mode reads the keys of its own
	}
	if rep := other.erase(scope.Selector{Keys: keys}); rep.Entries != 0 {
		t.Errorf("a writing with other signs, as written: %d erased", rep.Entries)
	}
	other = newBox(t, scope.Options{})
	other.one("342 000 1234", place(scope.KindPhone, "", true))
	if rep := other.erase(scope.Selector{Keys: keys}); rep.Entries != 1 {
		t.Errorf("the other scope: %d erased, want 1", rep.Entries)
	}
}

// TestNumbersAsTheyStand: a JSON number is known by its digits as they stand, so that a sign in it makes it
// another number, whatever was declared.
func TestNumbersAsTheyStand(t *testing.T) {
	number := func(text string) scope.Found {
		return scope.Found{Start: 0, End: len(text), Kind: scope.KindOther, Label: "BADGE", AsNumber: true, Given: true}
	}
	for _, two := range [][2]string{{"125", "12.5"}, {"125", "-125"}, {"1e5", "1E+5"}} {
		for _, order := range [][2]string{two, {two[1], two[0]}} {
			b := newBox(t, scope.Options{})
			if _, err := b.register(scope.Person{ID: "a", Others: []scope.Value{{Label: "BADGE", Text: two[0]}}}); err != nil {
				t.Fatal(err)
			}
			one, other := b.one(order[0], number), b.one(order[1], number)
			if one == other {
				t.Errorf("%q: one token for two numbers", order)
			}
			b.restoresTo(one, order[0])
			b.restoresTo(other, order[1])
			expect(t, "again", b.one(order[0], number), one)
		}
	}
	// A recognizer's form is not what a number is known by.
	b := newBox(t, scope.Options{})
	form := func(text string) scope.Found {
		f := number(text)
		f.Canonical = "+39125"
		return f
	}
	if one, other := b.one("125", form), b.one("12.5", form); one == other {
		t.Error("two numbers with one canonical form are one token")
	}
}

// A declared value keeps its signs at the ends: where a text has it with the same signs around what was found, they
// are part of what is replaced, and the value comes back exactly. A sign that the stored writing does not have there
// stays outside.
func TestSignsAtTheEnds(t *testing.T) {
	for _, c := range []struct{ declared, text, found, want string }{
		{"+39 342 000 1234", "al +39 342.000.1234.", "39 342.000.1234", "al <PHONE_1>."},
		{"(342) 000 1234", "al (342) 000 1234.", "342) 000 1234", "al <PHONE_1>."},
		{"+39 342 000 1234", "al +39 342 000 1234", "+39 342 000 1234", "al <PHONE_1>"},
		{"+39 342 000 1234", "al ++39 342 000 1234", "39 342 000 1234", "al +<PHONE_1>"},
		{"39 342 000 1234", "al +39 342 000 1234", "39 342 000 1234", "al +<PHONE_1>"},
		{"342 000 1234+", "al 342 000 1234+ e", "342 000 1234", "al <PHONE_1> e"},
		{"+39 342 000 1234", "39 342 000 1234", "39 342 000 1234", "<PHONE_1>"},
	} {
		b := newBox(t, scope.Options{})
		if _, err := b.register(scope.Person{ID: "a", Phones: []string{c.declared}}); err != nil {
			t.Fatal(err)
		}
		v, err := jsontext.Decode(c.text, false)
		if err != nil {
			t.Fatal(err)
		}
		at := strings.Index(c.text, c.found)
		repl, _, _, err := b.s.Protect([]scope.Text{{View: v}}, [][]scope.Found{{{Start: at, End: at + len(c.found),
			Kind: scope.KindPhone, Written: c.found, Given: true}}})
		if err != nil {
			t.Fatal(err)
		}
		if got, err := v.Rewrite(repl[0]); err != nil || got != c.want {
			t.Errorf("%q in %q: %q, %v", c.declared, c.text, got, err)
		}
	}
}
