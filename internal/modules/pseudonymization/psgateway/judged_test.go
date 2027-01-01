package psgateway_test

// The names and the similar words that the recognizer judges, in the calls of the gateway.

import (
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psgateway"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/test/personal"
)

// T-2798: a name declared as one text is judged as a whole, and the verdict is obeyed both ways.
func TestNamesDeclaredAsTextAreJudged(t *testing.T) {
	const text = "Mamma di Leo, sofi_85 e Betta"
	names := []string{"Mamma di Leo", "sofi_85", "Betta"}
	var people []scope.Person
	for _, n := range names {
		people = append(people, scope.Person{ID: n, Names: []scope.Name{{Text: n}}})
	}
	not := asking(t, []string{})
	not.declare(t, people...)
	for _, n := range names {
		not.recognizer.NotAName(n)
	}
	expect(t, "not names", not.one(t, text), text)

	w := asking(t, []string{})
	w.declare(t, people...)
	s := begin(t, w.Gateway, call("s1", text))
	expect(t, "names", s.Texts()[0], "<PERSON_1:NAME_2>, <PERSON_3:NAME_4> e <PERSON_5:NAME_6>")
	expect(t, "restored", s.NewText(false).Whole(s.Texts()[0]), text)
}

// A known word in a kept part or a metadata value refuses the call unless it is judged not a name.
func TestKnownWordsThatAreSearchedAreJudged(t *testing.T) {
	rosa := scope.Person{ID: "p", Names: []scope.Name{{Text: "Rosa"}}}
	places := map[string]func(*psgateway.Call){
		"kept":     func(c *psgateway.Call) { c.Searched = []string{"a Rosa wall"} },
		"metadata": func(c *psgateway.Call) { c.Metadata = []string{"a Rosa wall"} },
	}
	for place, put := range places {
		c := call("s1", "hello")
		put(&c)
		w := asking(t, []string{})
		w.declare(t, rosa)
		refused(t, w, place+", a name", c, psgateway.Refusal{Code: "content_not_protectable", Reason: "searched"})
		w = asking(t, []string{})
		w.declare(t, rosa)
		w.recognizer.NotAName("Rosa")
		begin(t, w.Gateway, c)
		if got := w.recognizer.Marked(); !slices.Equal(got, []personal.Marked{{Word: "Rosa", Mark: "known"}}) {
			t.Errorf("%s: asked %+v", place, got)
		}
	}
}

// T-2802 with the double: a similar word judged written wrong takes the token of the known word, and is that word
// in the next call.
func TestSimilarWordsOfACall(t *testing.T) {
	w := asking(t, []string{})
	w.store.applied.Language = "it"
	w.declare(t, scope.Person{ID: "p1", Names: []scope.Name{{Family: "Barbieri"}}})
	w.store.scopes["s1"].Options.SimilarWords = true
	w.recognizer.Judge("", "Barbier", "similar", "misspelled")
	expect(t, "misspelled", w.one(t, "sig. Barbier"), "sig. <PERSON_1:SURNAME_2>")
	expect(t, "known afterwards", w.one(t, "Barbier ancora"), "<PERSON_1:SURNAME_2> ancora")
	want := []personal.Marked{{Word: "Barbier", Mark: "similar"}, {Word: "Barbier", Mark: "known"}}
	if got := w.recognizer.Marked(); !slices.Equal(got, want) {
		t.Errorf("asked %+v", got)
	}
}
