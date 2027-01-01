package scope_test

import (
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// TestAlmostAValue is T-2782: a place found by a stored value and not that value gets its own token and is restored
// as written.
func TestAlmostAValue(t *testing.T) {
	b := newBox(t, scope.Options{})
	b.declare("a", "Nicol\u00f2")
	word := func(text string) scope.Found {
		return scope.Found{Start: 0, End: len(text), Kind: scope.KindName, NameRun: 1}
	}
	one := b.one("Nicolo", word)
	expect(t, "almost", one, "<NAME_3>")
	b.restoresTo(one, "Nicolo")
	expect(t, "the declared one", b.one("NICOL\u00d2", word), "<PERSON_1:NAME_2>")
}

// TestShownAsWritten is T-2791: a declared name and a handle come back as declared, with their white space joined,
// and a part the recognizer gave a form of has its capitals.
func TestShownAsWritten(t *testing.T) {
	b := newBox(t, scope.Options{})
	b.entries(scope.Person{ID: "a", Names: []scope.Name{{Text: "mario  d' zeta"}}},
		scope.Person{ID: "b", Names: []scope.Name{{Text: "sofi_85"}}})
	var got []string
	for _, s := range b.shown {
		got = append(got, s.Text)
	}
	slices.Sort(got)
	if want := []string{"mario d' zeta", "sofi_85"}; !slices.Equal(got, want) {
		t.Errorf("shown %q, want %q", got, want)
	}
	for _, c := range []struct{ written, canonical, want string }{
		{"mczeno", "McZeno", "McZeno"}, {"zeno quarti", "", "zeno quarti"}, {"sofi 86", "", "sofi 86"},
	} {
		token := b.one(c.written, func(text string) scope.Found {
			return scope.Found{Start: 0, End: len(text), Kind: scope.KindName, Canonical: c.canonical, Given: c.canonical != "", NameRun: 1}
		})
		b.restoresTo(token, c.want)
	}
	// A value with white space of any kind.
	b.restoresTo(b.one("Via  Zeta\n1", place(scope.KindAddress, "", false)), "Via Zeta 1")
	// An exact scope keeps the writing of a value.
	b = newBox(t, scope.Options{Restore: canon.Exact})
	b.restoresTo(b.one("Via  Zeta 1", place(scope.KindAddress, "", false)), "Via  Zeta 1")
}
