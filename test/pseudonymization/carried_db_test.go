package pseudonymization_test

// A name given as one text, and what is looked for in one scope alone: T-2798 and T-2800.

import (
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/personal"
)

// T-2798: a nickname of several words, a handle and a short form, each declared as one text, are judged like any
// known word. Judged no name, all are left and counted; judged a name, all are replaced and restored; with no
// recognizer every occurrence is replaced.
func TestNamesDeclaredAsText(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	names := []string{"Mamma di Leo", "sofi_85", "Betta"}
	w.register(t, "c", obj{"id": "p1", "names": []obj{{"text": names[0]}, {"text": names[1]}, {"text": names[2]}}})
	text := "Ha chiamato Mamma di Leo, poi sofi_85, poi Betta e ancora Betta."

	for _, n := range names {
		w.rec.NotAName(n)
	}
	out := w.protect(t, "c", text)
	// One candidate for each place, the name whole.
	var asked []string
	for _, m := range w.rec.Marked() {
		if m.Mark != "known" {
			t.Errorf("a candidate marked %q", m.Mark)
		}
		asked = append(asked, m.Word)
	}
	if want := []string{names[0], names[1], names[2], names[2]}; !slices.Equal(asked, want) {
		t.Errorf("the candidates are %q, want %q", asked, want)
	}
	if out.Texts[0] != text || out.OrdinaryLeft != 4 {
		t.Errorf("judged no name: %q, %d left", out.Texts[0], out.OrdinaryLeft)
	}

	for _, n := range names {
		w.rec.Judge("", n, "known", "name")
	}
	// Another text: the answer of the recognizer about the first one is remembered.
	text += " Oggi."
	out = w.protect(t, "c", text)
	replaced := func(what string, out protectOut) {
		t.Helper()
		for _, n := range names {
			if strings.Contains(out.Texts[0], n) {
				t.Errorf("%s: a declared name is left in clear: %q", what, out.Texts[0])
			}
		}
		if len(tokensIn(out.Texts[0])) != 4 || out.OrdinaryLeft != 0 {
			t.Errorf("%s: %q, %d left", what, out.Texts[0], out.OrdinaryLeft)
		}
		if got := w.restored(t, "c", out.Texts[0]); got != text {
			t.Errorf("%s: restored %q", what, got)
		}
	}
	replaced("judged a name", out)

	// With no recognizer the verdicts said before do not count.
	for _, n := range names {
		w.rec.NotAName(n)
	}
	if r := w.send(t, "DELETE", "/policies/standard", nil); r.Status != 204 {
		t.Fatalf("delete: %d %q", r.Status, r.Problem())
	}
	var without protectOut
	w.with(newServer(t, w.d, nil)).must(t, "/protect", obj{"scope": "c", "texts": []obj{{"text": text}}}, &without)
	replaced("no recognizer", without)
}

// T-2800: the whole names and the words one slip from a name are those of one scope of one tenant: another scope of
// the tenant and the scope of the same name of another tenant find none of them, and each question points at the
// places of its own texts alone.
func TestNamesOfOneScopeAlone(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	other := worldOn(t, w.d, w.server).detecting(t)
	// The words are invented and of letters alone; the slip changes the last one.
	slip := func(word string) string {
		last := "z"
		if strings.HasSuffix(word, last) {
			last = "x"
		}
		return word[:len(word)-1] + last
	}
	type one struct {
		w           *world
		scope       string
		whole, word string
	}
	all := []one{{w: w, scope: "one"}, {w: w, scope: "two"}, {w: other, scope: "one"}}
	for i := range all {
		o := &all[i]
		o.whole, o.word = invented("Za")+" "+invented("Zb"), invented("Zc")
		o.w.must(t, "/scopes/configure", obj{"scope": o.scope, "similar_words": true}, nil)
		o.w.register(t, o.scope, obj{"id": "p1", "names": []obj{{"text": o.whole}, {"given": o.word, "family": invented("Zd")}}})
	}
	for i, at := range all {
		for j, of := range all {
			text := "scrive " + of.whole + " a " + slip(of.word)
			before := len(w.rec.Marked())
			var out protectOut
			at.w.must(t, "/protect", obj{"scope": at.scope, "language": "it", "texts": []obj{{"text": text}}}, &out)
			var words []personal.Marked
			words = append(words, w.rec.Marked()[before:]...)
			if i != j {
				if out.Texts[0] != text || len(out.SimilarWords) != 0 || len(words) != 0 {
					t.Errorf("scope %d finds the names of scope %d: %d similar, %d candidates", i, j, len(out.SimilarWords), len(words))
				}
				continue
			}
			if want := []personal.Marked{{Word: of.whole, Mark: "known"}, {Word: slip(of.word), Mark: "similar"}}; !slices.Equal(words, want) {
				t.Errorf("scope %d asks %v, want %v", i, words, want)
			}
			if strings.Contains(out.Texts[0], of.whole) {
				t.Errorf("scope %d: its whole name is left in clear", i)
			}
		}
	}
}
