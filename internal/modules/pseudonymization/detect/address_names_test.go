package detect_test

import (
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
)

// TestNamesInAnAddress is T-1976: under a policy of names without addresses, a name that stands in an address which
// is dropped is still replaced, and the name of the street is not.
func TestNamesInAnAddress(t *testing.T) {
	r := ruled(t, []canon.Kind{canon.Name})
	for i, row := range []struct {
		text    string
		address string // what the recognizer takes for an address
		person  string // and for a person, inside it
		want    []string
	}{
		{"via Belsito 12 / Nicola", "via Belsito 12 / Nicola", "", []string{"Nicola"}},
		{`{"indirizzo":"via Belsito 12/Nicola"}`, "via Belsito 12/Nicola", "", []string{"Nicola"}},
		{"via Belsito 12 / Mario Rossi", "via Belsito 12 / Mario Rossi", "", []string{"Mario Rossi"}},
		{"via Belsito 12 / Mario De Luca", "via Belsito 12 / Mario De Luca", "", []string{"Mario De Luca"}},
		// The postcode and the town are the address's; the recognizer says that the word is a person.
		{"via Belsito 12, 70121 Qwzk", "", "Qwzk", []string{"Qwzk"}},
		{"via Belsito 12, 70121 Qwzk", "", "", nil},
		{"via Mario Rossi 12", "via Mario Rossi 12", "", nil},
		{"via Mario Rossi 12", "", "Mario Rossi", nil},
		{"Via Mario Rossi, 12", "Via Mario Rossi, 12", "", nil},
		{"piazza 4 Novembre 12", "piazza 4 Novembre 12", "", nil},
		{"via Mario Rossi", "via Mario Rossi", "", nil},
		{"via Mario Rossi / Nicola", "via Mario Rossi / Nicola", "", []string{"Nicola"}},
		{"via Mario Rossi 12 Nicola", "via Mario Rossi 12 Nicola", "", []string{"Nicola"}},
	} {
		var marks []marked
		if row.address != "" {
			marks = append(marks, street(row.address))
		}
		if row.person != "" {
			marks = append(marks, person(row.person))
		}
		view, found, _ := under(t, r, holding(), row.text, marks)
		var got []string
		for _, f := range found {
			if f.Kind != canon.Name {
				t.Errorf("row %d: a finding of the kind %s", i, f.Kind)
			}
			got = append(got, view.Text()[f.Start:f.End])
		}
		// The words of a name are a finding each.
		var want []string
		for _, w := range row.want {
			want = append(want, words(w)...)
		}
		if !slices.Equal(got, want) && !slices.Equal(got, row.want) {
			t.Errorf("row %d: %d findings, want %d", i, len(got), len(row.want))
		}
	}
}

func words(s string) []string { return canon.Words(s) }

// TestNamesBesideAnEscape is T-1976: under a policy of names alone a street after a written line break is left as
// after a real one, and a word for a street that begins no address hides no name.
func TestNamesBesideAnEscape(t *testing.T) {
	r := ruled(t, []canon.Kind{canon.Name})
	replaced := func(text string) []string {
		view, found, _ := under(t, r, holding(), text, nil)
		var out []string
		for _, f := range found {
			out = append(out, view.Text()[f.Start:f.End])
		}
		return out
	}
	for i, row := range []struct{ text, want string }{
		{"Mario Rossi\nvia Belsito 12", "Mario Rossi"},
		{`Mario Rossi\nvia Belsito 12`, "Mario Rossi"},
		{`Mario Rossi\r\nvia Belsito 12`, "Mario Rossi"},
		{`Mario Rossi\\nvia Belsito 12`, "Mario Rossi"},
		{`riga\tvia Mario Rossi 12`, ""},
		{`Nicola\nvia Mario Rossi 12`, "Nicola"},
		{`Nicola\\nvia Mario Rossi 12`, "Nicola"},
		{`{"a":"Nicola\nvia Mario Rossi 12"}`, "Nicola"},
		{`{"a":"Mario Rossi\nvia Belsito 12"}`, "Mario Rossi"},
		{`{"a":"Mario Rossi\\nvia Belsito 12"}`, "Mario Rossi"},
		{"risposta via email Mario Rossi", "Mario Rossi"},
		{"va via domani Mario Rossi", "Mario Rossi"},
	} {
		if got := replaced(row.text); !slices.Equal(got, words(row.want)) {
			t.Errorf("row %d: %d findings, want %d", i, len(got), len(words(row.want)))
		}
	}
}
