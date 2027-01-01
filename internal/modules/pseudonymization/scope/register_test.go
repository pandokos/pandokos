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
	// A name found whole is the person's, until two people have declared it.
	expect(t, "a text", b.found("Mamma di Leo",
		scope.Found{Start: 0, End: 12, Kind: scope.KindName, NameRun: 1}), "<PERSON_1:NAME_2>")
	expect(t, "either order", b.found("De Luca Paolo",
		scope.Found{Start: 0, End: 7, Kind: scope.KindName, NameRun: 1},
		scope.Found{Start: 8, End: 13, Kind: scope.KindName, NameRun: 1}), "<PERSON_3:SURNAME_5 NAME_4>")
	b.entries(scope.Person{ID: "c", Names: []scope.Name{{Given: "Paolo", Family: "De Luca"}}})
	expect(t, "two people", b.found("Paolo De Luca",
		scope.Found{Start: 0, End: 5, Kind: scope.KindName, NameRun: 1},
		scope.Found{Start: 6, End: 13, Kind: scope.KindName, NameRun: 1}), "<NAME_4> <SURNAME_5>")
}

// TestDeclaredAgain is T-2784: a person declared again takes the new words, and keeps as their own those they had
// that a name declared now holds, so that erasing the person erases them.
func TestDeclaredAgain(t *testing.T) {
	b := newBox(t, scope.Options{})
	// Names as v0.7 stored them: one word each.
	b.apply(scope.Plan{
		People: []scope.NewPerson{{ID: "a", Number: 1}},
		Entries: []scope.NewEntry{
			{Kind: scope.KindName, Number: 2, Key: "paolo", Shown: "Paolo"},
			{Kind: scope.KindName, Number: 3, Key: "de luca", Shown: "De Luca"},
			{Kind: scope.KindName, Number: 4, Key: "zeno", Shown: "Zeno"},
		},
		Links: []scope.Link{
			{Person: "a", Form: 1, Position: 0, Ref: scope.Ref{Kind: scope.KindName, Number: 2}},
			{Person: "a", Form: 1, Position: 1, Ref: scope.Ref{Kind: scope.KindName, Number: 3}},
			{Person: "a", Form: 2, Position: 0, Ref: scope.Ref{Kind: scope.KindName, Number: 4}},
		},
	})
	p := scope.Person{ID: "a", Names: []scope.Name{{Text: "Paolo De Luca"}}}
	b.entries(p)
	b.entries(p)
	expect(t, "the old form is no longer a name", b.found("Paolo De Luca",
		scope.Found{Start: 0, End: 5, Kind: scope.KindName, NameRun: 1},
		scope.Found{Start: 6, End: 13, Kind: scope.KindName, NameRun: 1}), "<NAME_2> <NAME_3>")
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
		return scope.Found{Start: 0, End: len(text), Kind: scope.KindOther, Label: "PAGE", Given: true}
	}
	expect(t, "found", b.one(page, find), "<PAGE_1>")
}

// TestDeclaredAccountOfV07: an account the vault holds under the kind v0.7 wrote is that entry, so that erasing the
// person erases it.
func TestDeclaredAccountOfV07(t *testing.T) {
	const account = "IT60 X054 2811 1010"
	b := newBox(t, scope.Options{})
	b.apply(scope.Plan{Entries: []scope.NewEntry{{Kind: scope.KindIBAN, Number: 1, Key: "it60x05428111010", Shown: account}}})
	if got := b.entries(scope.Person{ID: "a", IBAN: []string{"it60.x054.2811.1010"}}); len(got) != 0 {
		t.Errorf("entries %q beside the stored one", got)
	}
	if rep := b.erase(scope.Selector{People: []string{"a"}}); rep.Entries != 1 {
		t.Errorf("%d entries erased with the person", rep.Entries)
	}
}

// TestDeclaredOverAValueAsWritten: a value held as written and now declared is the person's; the declaration makes
// the given value beside it when the two are not compared alike. An address is declared as written: no second entry.
func TestDeclaredOverAValueAsWritten(t *testing.T) {
	const code = "ZX 1, 12"
	old := scope.NewEntry{Kind: scope.KindTaxCode, Number: 1, Key: "zx 1, 12", Shown: code, AsWritten: true}
	b := newBox(t, scope.Options{})
	b.apply(scope.Plan{Entries: []scope.NewEntry{old}})
	if got := b.entries(scope.Person{ID: "a", TaxCodes: []string{code}}); len(got) != 1 {
		t.Errorf("entries %q, want the given value", got)
	}
	expect(t, "the writing keeps its token", b.one(code, place(scope.KindTaxCode, "", false)), "<TAXCODE_1>")
	if rep := b.erase(scope.Selector{People: []string{"a"}}); rep.Entries != 2 {
		t.Errorf("%d entries erased with the person, want 2", rep.Entries)
	}
	// With no digit the two are compared alike: one entry.
	b = newBox(t, scope.Options{})
	old.Key, old.Shown = "zx", "ZX"
	b.apply(scope.Plan{Entries: []scope.NewEntry{old}})
	if got := b.entries(scope.Person{ID: "a", TaxCodes: []string{"zx"}}); len(got) != 0 {
		t.Errorf("entries %q beside the stored one", got)
	}
	if rep := b.erase(scope.Selector{People: []string{"a"}}); rep.Entries != 1 {
		t.Errorf("%d entries erased with the person, want 1", rep.Entries)
	}
	const address = "Via Zeta 1, 12"
	b = newBox(t, scope.Options{})
	b.apply(scope.Plan{Entries: []scope.NewEntry{{Kind: scope.KindAddress, Number: 1, Key: "via zeta 1, 12", Shown: address,
		AsWritten: true}}})
	if got := b.entries(scope.Person{ID: "a", Addresses: []string{address}}); len(got) != 0 {
		t.Errorf("entries %q beside the stored address", got)
	}
}
