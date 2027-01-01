package scope_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// entries registers people and gives the entries the call creates, as "kind shown".
func (b *box) entries(p ...scope.Person) []string {
	b.t.Helper()
	plan, _, err := b.s.Register(p)
	if err != nil {
		b.t.Fatalf("Register: %v", err)
	}
	b.apply(plan)
	var out []string
	for _, e := range plan.Entries {
		out = append(out, string(e.Kind)+" "+e.Shown)
	}
	return out
}

// TestDeclaredNames is T-2784: a name given as a text is one word, whole; a first name and a surname are one each.
func TestDeclaredNames(t *testing.T) {
	b := newBox(t, scope.Options{})
	got := b.entries(scope.Person{ID: "a", Names: []scope.Name{{Text: " Mamma  di\tLeo "}}},
		scope.Person{ID: "b", Names: []scope.Name{{Given: "Paolo", Family: "De  Luca"}}})
	want := []string{"name Mamma di Leo", "name Paolo", "name De Luca"}
	if !slices.Equal(got, want) {
		t.Fatalf("entries %q, want %q", got, want)
	}
	if got, want := b.s.Known().Names, []string{"de luca", "mamma di leo", "paolo"}; !slices.Equal(got, want) {
		t.Errorf("looked for %q, want %q", got, want)
	}
	name := func(n int) scope.Ref { return scope.Ref{Kind: canon.Name, Number: n} }
	// The people took the numbers 1 and 3.
	text, given, family := name(2), name(4), name(5)
	for what, c := range map[string]struct {
		words []scope.Ref
		whole bool
	}{
		"a text":         {[]scope.Ref{text}, true},
		"both":           {[]scope.Ref{given, family}, true},
		"either order":   {[]scope.Ref{family, given}, true},
		"one of two":     {[]scope.Ref{given}, false},
		"with another":   {[]scope.Ref{given, family, text}, false},
		"nothing at all": {nil, false},
	} {
		if got := b.s.Whole(c.words); got != c.whole {
			t.Errorf("%s: whole %v", what, got)
		}
	}
	// The same words declared by two people are whole too.
	b.entries(scope.Person{ID: "c", Names: []scope.Name{{Given: "Paolo", Family: "De Luca"}}})
	if !b.s.Whole([]scope.Ref{given, family}) {
		t.Error("a name of two people is not whole")
	}
	b.remove("b", "c")
	if b.s.Whole([]scope.Ref{given, family}) {
		t.Error("the name of removed people is whole")
	}
}

// TestDeclaredAgain is T-2784: a person declared again takes the new words, and keeps as their own those they had
// that a name declared now holds, so that erasing the person erases them.
func TestDeclaredAgain(t *testing.T) {
	b := newBox(t, scope.Options{})
	// Names as v0.7 stored them: one word each.
	b.apply(scope.Plan{
		People: []scope.NewPerson{{ID: "a", Number: 1}},
		Entries: []scope.NewEntry{
			{Kind: canon.Name, Number: 2, Key: "paolo", Shown: "Paolo"},
			{Kind: canon.Name, Number: 3, Key: "de luca", Shown: "De Luca"},
			{Kind: canon.Name, Number: 4, Key: "zeno", Shown: "Zeno"},
		},
		Links: []scope.Link{
			{Person: "a", Form: 1, Position: 0, Ref: scope.Ref{Kind: canon.Name, Number: 2}},
			{Person: "a", Form: 1, Position: 1, Ref: scope.Ref{Kind: canon.Name, Number: 3}},
			{Person: "a", Form: 2, Position: 0, Ref: scope.Ref{Kind: canon.Name, Number: 4}},
		},
	})
	p := scope.Person{ID: "a", Names: []scope.Name{{Text: "Paolo De Luca"}}}
	b.entries(p)
	b.entries(p)
	if b.s.Whole([]scope.Ref{{Kind: canon.Name, Number: 2}, {Kind: canon.Name, Number: 3}}) {
		t.Error("the words of the old form are still a declared name")
	}
	// Zeno is in no name declared now: it is no longer the person's.
	if rep := b.erase(scope.Selector{People: []string{"a"}}); rep.Entries != 3 {
		t.Errorf("%d entries erased with the person, want 3", rep.Entries)
	}
}

// TestDeclaredValues is T-2792.
func TestDeclaredValues(t *testing.T) {
	p := scope.Person{ID: "a", Phones: []string{"12", "interno 4", "395 123 4567 (moglie)", "---"}, IBAN: []string{"IT60 X054 2811"}}
	want := []string{"phone 12", "phone interno 4", "phone 395 123 4567 (moglie)", "phone ---", "bank_account IT60 X054 2811"}
	for _, mode := range []canon.Mode{canon.Normalized, canon.Exact} {
		b := newBox(t, scope.Options{Restore: mode})
		if got := b.entries(p); !slices.Equal(got, want) {
			t.Errorf("entries %q, want %q", got, want)
		}
	}
	b := newBox(t, scope.Options{})
	b.entries(scope.Person{ID: "a", Phones: []string{"---"}})
	if v := b.s.Known().Values; len(v) != 1 || v[0].Key != "---" {
		t.Errorf("a value of signs alone is looked for as %v", v)
	}
	for field, p := range map[string]scope.Person{
		"people[0].phones[1]":    {Phones: []string{"1", "  "}},
		"people[0].emails[0]":    {Emails: []string{strings.Repeat("a", 513)}},
		"people[0].ibans[0]":     {IBAN: []string{""}},
		"people[0].names[0]":     {Names: []scope.Name{{Text: " "}}},
		"people[0].names[1]":     {Names: []scope.Name{{Text: "Zeno"}, {Text: strings.Repeat("a", 513)}}},
		"people[0].others[0]":    {Others: []scope.Value{{Label: "PET", Text: ""}}},
		"people[0].addresses[0]": {Addresses: []string{"\n"}},
	} {
		p.ID = "x"
		_, _, err := b.s.Register([]scope.Person{p})
		var e *scope.Error
		if !errors.As(err, &e) || e.Code != "invalid_request" || e.Field != field {
			t.Errorf("%s: %v", field, err)
		}
	}
}

// TestDeclaredWithAPercentEscape: a declared value that holds one is as written, since the view of letters and
// digits parts it at the escape.
func TestDeclaredWithAPercentEscape(t *testing.T) {
	const page = "https://example.test/a%20B1"
	b := newBox(t, scope.Options{})
	b.entries(scope.Person{ID: "a", Others: []scope.Value{{Label: "PAGE", Text: page}}})
	v := b.s.Known().Values
	if len(v) != 1 || !v[0].AsWritten || v[0].Key != "https://example.test/a%20b1" {
		t.Errorf("looked for as %+v", v)
	}
	find := func(text string) scope.Found {
		return scope.Found{Start: 0, End: len(text), Kind: canon.Other, Label: "PAGE", Given: true}
	}
	expect(t, "found", b.one(page, find), "<PAGE_1>")
}

// TestDeclaredAccountOfV07: an account the vault holds under the kind v0.7 wrote is that entry, so that erasing the
// person erases it.
func TestDeclaredAccountOfV07(t *testing.T) {
	const account = "IT60 X054 2811 1010"
	b := newBox(t, scope.Options{})
	b.apply(scope.Plan{Entries: []scope.NewEntry{{Kind: canon.IBAN, Number: 1, Key: "it60x05428111010", Shown: account}}})
	if got := b.entries(scope.Person{ID: "a", IBAN: []string{"it60.x054.2811.1010"}}); len(got) != 0 {
		t.Errorf("entries %q beside the stored one", got)
	}
	if rep := b.erase(scope.Selector{People: []string{"a"}}); rep.Entries != 1 {
		t.Errorf("%d entries erased with the person", rep.Entries)
	}
}

// TestDeclaredOverAValueAsWritten: a value held as written and now declared, as a row of v0.7 of an address is, is
// the person's; the declaration makes the given value beside it when the two are not compared alike.
func TestDeclaredOverAValueAsWritten(t *testing.T) {
	const address = "Via Zeta 1, 12"
	old := scope.NewEntry{Kind: canon.Address, Number: 1, Key: "via zeta 1, 12", Shown: address, AsWritten: true}
	b := newBox(t, scope.Options{})
	b.apply(scope.Plan{Entries: []scope.NewEntry{old}})
	if got := b.entries(scope.Person{ID: "a", Addresses: []string{address}}); len(got) != 1 {
		t.Errorf("entries %q, want the given value", got)
	}
	expect(t, "the writing keeps its token", b.one(address, place(canon.Address, "", false)), "<ADDRESS_1>")
	if rep := b.erase(scope.Selector{People: []string{"a"}}); rep.Entries != 2 {
		t.Errorf("%d entries erased with the person, want 2", rep.Entries)
	}
	// With no digit the two are compared alike: one entry.
	b = newBox(t, scope.Options{})
	old.Key, old.Shown = "via zeta", "Via Zeta"
	b.apply(scope.Plan{Entries: []scope.NewEntry{old}})
	if got := b.entries(scope.Person{ID: "a", Addresses: []string{"via zeta"}}); len(got) != 0 {
		t.Errorf("entries %q beside the stored one", got)
	}
	if rep := b.erase(scope.Selector{People: []string{"a"}}); rep.Entries != 1 {
		t.Errorf("%d entries erased with the person, want 1", rep.Entries)
	}
}
