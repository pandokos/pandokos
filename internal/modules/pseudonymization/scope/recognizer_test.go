package scope_test

import (
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// found protects one text with these findings, and gives it with its tokens.
func (b *box) found(text string, f ...scope.Found) string {
	b.t.Helper()
	v, err := jsontext.Decode(text, true)
	if err != nil {
		b.t.Fatalf("Decode: %v", err)
	}
	for i := range f {
		f[i].Written = text[f[i].Start:f[i].End]
	}
	repl, plan, _, err := b.s.Protect([]scope.Text{{View: v}}, [][]scope.Found{f})
	if err != nil {
		b.t.Fatalf("Protect: %v", err)
	}
	out, err := v.Rewrite(repl[0])
	if err != nil {
		b.t.Fatalf("Rewrite: %v", err)
	}
	b.apply(plan)
	return out
}

// TestRolesAreThoseOfTheFinding: a word is a first name or a surname as the finding says the first time, and stays so.
func TestRolesAreThoseOfTheFinding(t *testing.T) {
	b := newBox(t, scope.Options{Labels: token.Italian})
	expect(t, "first",
		b.found("Zeno Quarti",
			scope.Found{Start: 0, End: 4, Kind: canon.Name, Family: true, NameRun: 1},
			scope.Found{Start: 5, End: 11, Kind: canon.Name, NameRun: 1}),
		"<COGNOME_1> <NOME_2>")
	expect(t, "again", b.found("Quarti Zeno",
		scope.Found{Start: 0, End: 6, Kind: canon.Name, Family: true, NameRun: 1},
		scope.Found{Start: 7, End: 11, Kind: canon.Name, NameRun: 1}),
		"<NOME_2> <COGNOME_1>")
}

// TestPartOfKnownWords: a part is one word; one that the scope does not have whole and that is made only of words it
// has takes those.
func TestPartOfKnownWords(t *testing.T) {
	b := newBox(t, scope.Options{})
	expect(t, "whole", b.found("De Quarti", scope.Found{Start: 0, End: 9, Kind: canon.Name, Family: true, NameRun: 1}),
		"<SURNAME_1>")
	expect(t, "two words", b.found("Anna Lia", scope.Found{Start: 0, End: 4, Kind: canon.Name, NameRun: 1},
		scope.Found{Start: 5, End: 8, Kind: canon.Name, NameRun: 1}), "<NAME_2> <NAME_3>")
	expect(t, "made of them", b.found("LIA ANNA", scope.Found{Start: 0, End: 8, Kind: canon.Name, NameRun: 1}),
		"<NAME_3> <NAME_2>")
	expect(t, "one unknown", b.found("Anna Bo", scope.Found{Start: 0, End: 7, Kind: canon.Name, NameRun: 1}),
		"<NAME_4>")
}

// TestCanonicalForm: two writings with one canonical form are one value in a normalized scope, which restores a value
// as it was first written and a word of a name in its canonical form; an exact scope keeps both as written.
func TestCanonicalForm(t *testing.T) {
	for _, mode := range []canon.Mode{canon.Normalized, canon.Exact} {
		b := newBox(t, scope.Options{Restore: mode})
		phone := func(text string) string {
			return b.found(text, scope.Found{Start: 0, End: len(text), Kind: canon.Phone, Canonical: "+990012345678"})
		}
		first, second := phone("012 345 678"), phone("12 345 678 bis")
		word := b.found("ZENONE", scope.Found{Start: 0, End: 6, Kind: canon.Name, Canonical: "Zenone", NameRun: 1})
		back, _ := b.restore(first + " " + word)
		if mode == canon.Normalized {
			expect(t, "one token", second, first)
			expect(t, "restored", back, "012 345 678 Zenone")
			continue
		}
		if first == second {
			t.Error("an exact scope gave two writings one token")
		}
		expect(t, "exact", back, "012 345 678 ZENONE")
	}
}

// TestKnownAsWritten: a value kept under its canonical form is still looked for as it was first written, and erased
// when it is named that way.
func TestKnownAsWritten(t *testing.T) {
	b := newBox(t, scope.Options{})
	b.found("012 345 678", scope.Found{Start: 0, End: 11, Kind: canon.Phone, Canonical: "+990012345678"})
	var keys []string
	for _, v := range b.s.Known().Values {
		keys = append(keys, v.Key)
	}
	slices.Sort(keys)
	if !slices.Equal(keys, []string{"012345678", "990012345678"}) {
		t.Errorf("%d keys are looked for, or other ones", len(keys))
	}
	expect(t, "found without the canonical form", b.found("012-345-678",
		scope.Found{Start: 0, End: 11, Kind: canon.Phone}), "<PHONE_1>")
	if rep := b.erase(scope.Selector{Values: []scope.Value{{Text: "012 345 678"}}}); rep.Entries != 1 || len(rep.Unmatched) != 0 {
		t.Errorf("%d entries erased", rep.Entries)
	}
}

// TestKindsOfTheRecognizer: each kind has its token.
func TestKindsOfTheRecognizer(t *testing.T) {
	b := newBox(t, scope.Options{})
	for i, c := range []struct{ kind, token string }{
		{"place", "<PLACE_1>"}, {"bank_account", "<BANKACCOUNT_1>"}, {"identity_document", "<DOCUMENT_1>"},
		{"id_code", "<IDCODE_1>"}, {"date", "<DATE_1>"}, {"organization", "<ORGANIZATION_1>"},
		{"account", "<ACCOUNT_1>"}, {"secret", "<SECRET_1>"}, {"network_address", "<NETADDRESS_1>"},
		{"url", "<URL_1>"}, {"coordinates", "<COORDINATES_1>"}, {"vehicle", "<VEHICLE_1>"},
	} {
		text := "value" + string(rune('a'+i))
		expect(t, c.kind, b.found(text, scope.Found{Start: 0, End: len(text), Kind: canon.Kind(c.kind)}), c.token)
		expect(t, c.kind+" restored", first(b.restore(c.token)), text)
	}
}

func first(s string, _ scope.RestoreReport) string { return s }

// TestDeclaredNamesWithoutARole: a given and a family name are each one word whole; a name given as a text is divided
// at white space, and no role is guessed.
func TestDeclaredNamesWithoutARole(t *testing.T) {
	b := newBox(t, scope.Options{})
	if _, err := b.register(scope.Person{ID: "a", Names: []scope.Name{{Given: "Anna  Lia", Family: "De Quarti"}}}); err != nil {
		t.Fatal(err)
	}
	expect(t, "whole", first(b.restore("<NAME_2> <SURNAME_3>")), "Anna Lia De Quarti")
	if _, err := b.register(scope.Person{ID: "b", Names: []scope.Name{{Text: "Zeno Dal Bo"}}}); err != nil {
		t.Fatal(err)
	}
	expect(t, "text", first(b.restore("<NAME_5> <NAME_6> <NAME_7>")), "Zeno Dal Bo")
}

// TestStoredSimilarWord: no new word is taken for a known one, and a link a scope already holds goes on restoring.
func TestStoredSimilarWord(t *testing.T) {
	b := newBox(t, scope.Options{SimilarWords: true})
	b.declare("a", "Elisabetta")
	expect(t, "one slip", b.found("Elisabeta", scope.Found{Start: 0, End: 9, Kind: canon.Name, NameRun: 1}), "<NAME_3>")
	b.apply(scope.Plan{Entries: []scope.NewEntry{{
		Kind: canon.Name, Number: 4, AliasOf: 2, Key: "elisabettaa", Shown: "Elisabettaa",
	}}})
	expect(t, "stored link", b.found("Elisabettaa", scope.Found{Start: 0, End: 11, Kind: canon.Name, NameRun: 1}),
		"<NAME_2>")
}
