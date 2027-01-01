package score_test

import (
	"slices"
	"testing"

	"github.com/pandokos/pandokos/test/recognizer2/score"
)

// Six texts written by hand, with invented people and codes that cannot exist, and the findings of an answer.
var lines = []struct {
	line     string
	findings []score.Finding
}{
	// A name found whole, and a harmless word marked as a place.
	{`{"id":"1","text":"Buongiorno sono Ada Neri","entities":[{"start":16,"end":24,"label":"person"}]}`,
		[]score.Finding{{Start: 16, End: 24, Kind: "person"}, {Start: 0, End: 10, Kind: "place"}}},
	// A name whose sign between the words is not covered is replaced; one found in part is not.
	{`{"id":"2","text":"Ada-Neri e Ugo Bassi","entities":[{"start":0,"end":8,"label":"person"},{"start":11,"end":20,"label":"person"}]}`,
		[]score.Finding{{Start: 0, End: 3, Kind: "person"}, {Start: 4, End: 8, Kind: "person"}, {Start: 11, End: 14, Kind: "person"}}},
	// A national code found as id_code has the right label; under another kind it is replaced and not right.
	{`{"id":"3","text":"CF 000 e IVA 111","entities":[{"start":3,"end":6,"label":"tax_code"},{"start":13,"end":16,"label":"vat"}]}`,
		[]score.Finding{{Start: 3, End: 6, Kind: "id_code"}, {Start: 13, End: 16, Kind: "phone"}}},
	// A document that is also a tax number, and a date of birth, which is a date.
	{`{"id":"4","text":"DNI 222 nato 1/2/1900","entities":[{"start":4,"end":7,"label":"identity_document","also":["tax_code"]},{"start":13,"end":21,"label":"birth_date"}]}`,
		[]score.Finding{{Start: 4, End: 7, Kind: "tax_code"}, {Start: 13, End: 21, Kind: "date"}}},
	// An optional value counts neither way: not a value, and its words are not harmless ones.
	{`{"id":"5","text":"CVV 999 ok","entities":[{"start":4,"end":7,"label":"card","optional":true}]}`,
		[]score.Finding{{Start: 4, End: 7, Kind: "card"}}},
	// Positions count code points; a word under two findings of a kind is one marked word.
	{`{"id":"6","text":"😀 città Bari","entities":[{"start":8,"end":12,"label":"place"}]}`,
		[]score.Finding{{Start: 2, End: 4, Kind: "person"}, {Start: 4, End: 7, Kind: "person"}, {Start: 8, End: 12, Kind: "address"}}},
}

func TestScore(t *testing.T) {
	table := score.New()
	for _, l := range lines {
		row, err := score.Line([]byte(l.line))
		if err != nil {
			t.Fatal(err)
		}
		table.Add(row, l.findings)
	}
	// Buongiorno sono; e; CF e IVA; DNI nato; CVV ok; città.
	if table.Words != 11 {
		t.Errorf("harmless words: %d", table.Words)
	}
	for kind, want := range map[string]score.Kind{
		"person":            {Values: 3, Replaced: 2, Right: 2, Harmless: 1},
		"tax_code":          {Values: 1, Replaced: 1, Right: 1},
		"vat":               {Values: 1, Replaced: 1},
		"id_code":           {Values: 2, Replaced: 2, Right: 1},
		"identity_document": {Values: 1, Replaced: 1, Right: 1},
		"date":              {Values: 1, Replaced: 1, Right: 1},
		"place":             {Values: 1, Replaced: 1, Harmless: 1},
		"card":              {},
	} {
		if got := table.Of(kind); got != want {
			t.Errorf("%s: %+v, want %+v", kind, got, want)
		}
	}
}

func TestBar(t *testing.T) {
	table := &score.Table{Words: 100, Kinds: map[string]*score.Kind{
		"person": {Values: 10, Replaced: 9, Harmless: 3},
		"place":  {Values: 100, Replaced: 89},
		"email":  {Values: 10, Replaced: 10, Harmless: 4},
		"phone":  {},
	}}
	for kind, want := range map[string]bool{"person": true, "place": false, "email": false, "phone": false, "card": false} {
		if got := table.Passes(kind); got != want {
			t.Errorf("%s passes: %v", kind, got)
		}
	}
}

func TestLineRefuses(t *testing.T) {
	if _, err := score.Line([]byte(`{"id":"x","text":"ab","entities":[{"start":1,"end":3,"label":"person"}]}`)); err == nil {
		t.Error("an entity past the end of its text was read")
	}
}

func TestWords(t *testing.T) {
	// A double first name, a particle with its word, an initial, two surnames and a particle with no word after it.
	text := []rune("Ana María J. de la Peña Ruiz, Luca d' Amato van")
	got := score.Words(text, []score.Part{
		{Start: 0, End: 12, Part: "given"}, {Start: 13, End: 28, Part: "family"},
		{Start: 30, End: 34, Part: "given"}, {Start: 35, End: 47, Part: "family"},
	}, []string{"de", "la", "van"})
	var words []string
	for _, p := range got {
		words = append(words, string(text[p.Start:p.End])+"/"+p.Part)
	}
	want := []string{"Ana/given", "María/given", "de la Peña/family", "Ruiz/family", "Luca/given", "d' Amato van/family"}
	if !slices.Equal(words, want) {
		t.Errorf("%q, want %q", words, want)
	}
}
