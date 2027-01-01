package detect_test

// The words the scope knows and those one slip from them: what is asked about each and what its verdict does.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// withLists are the languages of a recognizer that has lists of names for Italian and none for French.
var withLists = map[string]recognizer.Language{"it": {Roles: true, Similar: true}, "fr": {Roles: true}}

// registered is a scope with similar words on where these people were registered.
func registered(t *testing.T, people ...scope.Person) *vault {
	t.Helper()
	v := newVault()
	v.state.Options.SimilarWords = true
	plan, _, err := v.state.Register(people)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	v.apply(plan)
	return v
}

func named1(id string, n scope.Name) scope.Person {
	return scope.Person{ID: id, Names: []scope.Name{n}}
}

// enrico is a person whose two words are long enough to be met written wrong.
func enrico(t *testing.T) *vault {
	return registered(t, named1("p", scope.Name{Given: "Enrico", Family: "Barbieri"}))
}

// outcome is what one call of some texts in a language gives.
type outcome struct {
	texts []string
	detect.Protected
}

// judged runs a call as a handler does, on the state of the vault, and does not change it.
func judged(t *testing.T, d detect.Analyzer, r *policy.Compiled, v *vault, language string, texts ...string) outcome {
	t.Helper()
	p := &detect.Pipeline{Recognizer: d}
	vs := views(t, texts...)
	scanned := scan(t, p, vs, r)
	spans, err := p.Recognize(context.Background(), "all", vs, detect.Request{Kinds: r.Kinds, Known: v.state.Known(),
		State: v.state, Scanned: scanned, Languages: withLists,
		Of: slices.Repeat([]detect.Pair{{Language: language}}, len(vs))})
	if err != nil {
		t.Fatalf("Recognize: %v", err)
	}
	all := make([]scope.Text, len(vs))
	for i, x := range vs {
		all[i] = scope.Text{View: x}
	}
	got, err := detect.Protect(p, v.state, all, spans, scanned, v.state.Known())
	if err != nil {
		t.Fatalf("Protect: %v", err)
	}
	out, err := jsontext.RewriteAll(got.Views, got.Replacements)
	if err != nil {
		t.Fatal(err)
	}
	return outcome{out, got}
}

func sent(t *testing.T, what string, got outcome, want ...string) {
	t.Helper()
	if !slices.Equal(got.texts, want) {
		t.Errorf("%s: sent %q, want %q", what, got.texts, want)
	}
}

// candidates are the words asked about, each with its mark.
func candidates(d *double) (out []string) {
	for _, q := range d.asked() {
		for i, list := range q.Candidates {
			for _, c := range list {
				mark := "known "
				if c.Mark == recognizer.Similar {
					mark = "similar "
				}
				out = append(out, mark+q.Texts[i][c.Start:c.End])
			}
		}
	}
	return out
}

func wereAsked(t *testing.T, what string, d *double, want ...string) {
	t.Helper()
	if got := candidates(d); !slices.Equal(got, want) {
		t.Errorf("%s: asked about %q, want %q", what, got, want)
	}
}

// T-2785: a name given as one text is one candidate and its verdict is obeyed both ways; a given and a family name
// are two; a term and a value of others are none.
func TestWhoDecidesOnADeclaredName(t *testing.T) {
	v := registered(t, named1("a", scope.Name{Text: "Mamma di Leo"}), named1("b", scope.Name{Text: "Rosa"}),
		scope.Person{ID: "c", Others: []scope.Value{{Label: "USER", Text: "sofi"}}})
	const text = "Mamma di Leo, Rosa, sofi e Aurora"
	rules := ruled(t, nil, terms("PROJECT", "Aurora"))
	d := &double{notNames: []string{"Mamma di Leo", "Rosa", "sofi", "Aurora"}}
	got := judged(t, d, rules, v, "it", text)
	wereAsked(t, "one text", d, "known Mamma di Leo", "known Rosa")
	sent(t, "not names", got, "Mamma di Leo, Rosa, <USER_1> e <PROJECT_1>")
	if got.Report.OrdinaryLeft != 2 {
		t.Errorf("%d words left", got.Report.OrdinaryLeft)
	}
	got = judged(t, &double{}, rules, v, "it", text)
	sent(t, "names", got, "<PERSON_1:NAME_2>, <PERSON_3:NAME_4>, <USER_1> e <PROJECT_1>")

	d = &double{}
	judged(t, d, ruled(t, nil), enrico(t), "it", "Enrico Barbieri")
	wereAsked(t, "given and family", d, "known Enrico", "known Barbieri")
}

// A known word inside a longer name that is judged not a name has no verdict of its own: it is replaced.
func TestAWordInsideANameThatIsNoName(t *testing.T) {
	v := registered(t, named1("a", scope.Name{Text: "Mamma di Leo"}), named1("b", scope.Name{Given: "Leo"}))
	got := judged(t, &double{notNames: []string{"Mamma di Leo"}}, ruled(t, nil), v, "it", "Mamma di Leo")
	sent(t, "inside", got, "Mamma di <PERSON_3:NAME_4>")
	if got.Report.OrdinaryLeft != 1 {
		t.Errorf("%d words left", got.Report.OrdinaryLeft)
	}
}

// T-2786: a person finding over a declared name of several words leaves the name its one token.
func TestAPersonOverADeclaredName(t *testing.T) {
	v := registered(t, named1("a", scope.Name{Text: "Mamma di Leo"}))
	d := &double{marks: []marked{person("Mamma di Leo Verdi")}, notNames: []string{"Mamma di Leo"}}
	sent(t, "a person over it", judged(t, d, ruled(t, named), v, "it", "ciao Mamma di Leo Verdi"), "ciao <NAME_2> <NAME_3>")
	wereAsked(t, "under a finding", d)
}

// T-2787: with no recognizer every occurrence of a name word is replaced and nothing is left.
func TestNamesWithoutARecognizer(t *testing.T) {
	v := registered(t, named1("a", scope.Name{Text: "Rosa"}), named1("p", scope.Name{Family: "Barbieri"}))
	got := judged(t, nil, ruled(t, nil), v, "it", "una rosa, Rosa, Barbier")
	sent(t, "no recognizer", got, "una <PERSON_1:NAME_2>, <PERSON_1:NAME_2>, Barbier")
	if got.Report.OrdinaryLeft != 0 {
		t.Errorf("%d words left", got.Report.OrdinaryLeft)
	}
}

// T-2788, T-2789: a word one slip from a stored name is asked about as similar, and the verdict decides: misspelled
// takes the token of the known word and is reported, name is a new word, not_a_name and no verdict leave it.
func TestSimilarVerdicts(t *testing.T) {
	const text = "chiama Barbier, Barbier"
	for _, c := range []struct {
		what    string
		d       *double
		want    string
		similar int
	}{
		{"misspelled", &double{misspelled: []string{"Barbier"}}, "chiama <SURNAME_3>, <SURNAME_3>", 1},
		{"name", &double{}, "chiama <NAME_4>, <NAME_4>", 0},
		{"not a name", &double{notNames: []string{"Barbier"}}, text, 0},
		{"no verdict", &double{noVerdicts: true}, text, 0},
	} {
		got := judged(t, c.d, ruled(t, nil), enrico(t), "it", text)
		wereAsked(t, c.what, c.d, "similar Barbier", "similar Barbier")
		sent(t, c.what, got, c.want)
		links := 0
		for _, e := range got.Plan.Entries {
			if e.AliasOf == 3 {
				links++
			}
		}
		if links != c.similar || len(got.Scope.SimilarWords) != c.similar || got.Report.OrdinaryLeft != 0 {
			t.Errorf("%s: %d links, %d reported, %d left", c.what, links, len(got.Scope.SimilarWords), got.Report.OrdinaryLeft)
		}
	}
}

// A similar word is asked about also under a finding; misspelled there too it takes the token of the known word.
func TestSimilarUnderAFinding(t *testing.T) {
	d := &double{marks: []marked{person("sig. Barbier", title("sig."), family("Barbier"))}, misspelled: []string{"Barbier"}}
	got := judged(t, d, ruled(t, named), enrico(t), "it", "sig. Barbier")
	wereAsked(t, "under", d, "similar Barbier")
	sent(t, "under", got, "sig. <SURNAME_3>")
	d = &double{marks: []marked{person("sig. Barbier", title("sig."), family("Barbier"))}}
	sent(t, "a name under it", judged(t, d, ruled(t, named), enrico(t), "it", "sig. Barbier"), "sig. <SURNAME_4>")
}

// A word judged misspelled in one place is the known word in every place of the call.
func TestSimilarInTwoTexts(t *testing.T) {
	d := &double{misspelled: []string{"Barbier"}}
	sent(t, "two texts", judged(t, d, ruled(t, nil), enrico(t), "it", "Barbier", `{"a":"x Barbier"}`),
		"<SURNAME_3>", `{"a":"x <SURNAME_3>"}`)
}

// T-2789: where the recognizer says once that a word is a name, the call makes no link: the word is its own entry at
// every place, whichever is met first and whether a finding holds it or not.
func TestSimilarJudgedANameOnce(t *testing.T) {
	for _, texts := range [][]string{{"Barbier", "BARBIER"}, {"BARBIER", "Barbier"}, {"Barbier e BARBIER"}} {
		for _, marks := range [][]marked{nil, {person("Barbier")}} {
			got := judged(t, &double{marks: marks, misspelled: []string{"Barbier"}}, ruled(t, named), enrico(t), "it", texts...)
			for _, text := range got.texts {
				if text != "<NAME_4>" && text != "<NAME_4> e <NAME_4>" {
					t.Errorf("%q: sent %q", texts, text)
				}
			}
			if len(got.Scope.SimilarWords) != 0 || len(got.Plan.Entries) != 1 || got.Plan.Entries[0].AliasOf != 0 {
				t.Errorf("%q: a link", texts)
			}
		}
	}
}

// T-2789: a word that a finding holds at one place and not at another is asked about as known at the second: the "name"
// given there says that it is a name, not that it is another person's, and the link stays.
func TestSimilarInAFindingAndOutsideIt(t *testing.T) {
	d := &double{marks: []marked{person("Barbier Rossi")}, misspelled: []string{"Barbier"}}
	got := judged(t, d, ruled(t, named), enrico(t), "it", "ecco Barbier Rossi, poi Barbier torna")
	wereAsked(t, "both", d, "similar Barbier", "known Barbier")
	sent(t, "both", got, "ecco <SURNAME_3> <NAME_4>, poi <SURNAME_3> torna")
}

// A similar word is judged place by place, as a known one is: where it is no name it stays, whatever it is elsewhere.
func TestSimilarPlaceByPlace(t *testing.T) {
	for _, c := range []struct {
		what string
		d    *double
		want string
	}{
		{"misspelled", &double{misspelled: []string{"Barbier"}, notNames: []string{"barbier"}}, "<SURNAME_3> dal barbier"},
		{"name", &double{notNames: []string{"barbier"}}, "<NAME_4> dal barbier"},
	} {
		got := judged(t, c.d, ruled(t, nil), enrico(t), "it", "Barbier dal barbier")
		sent(t, c.what, got, c.want)
		if got.Report.OrdinaryLeft != 1 {
			t.Errorf("%s: %d left, want 1", c.what, got.Report.OrdinaryLeft)
		}
	}
}

// T-2788: each condition for a similar word, one at a time, and what is already found is never one.
func TestNoSimilarCandidate(t *testing.T) {
	off := enrico(t)
	off.state.Options.SimilarWords = false
	for _, c := range []struct {
		what, language, text string
		v                    *vault
		rules                *policy.Compiled
	}{
		{"off", "it", "Barbier", off, ruled(t, nil)},
		{"no language", "", "Barbier", enrico(t), ruled(t, nil)},
		{"no lists", "fr", "Barbier", enrico(t), ruled(t, nil)},
		{"inside a term", "it", "progetto Barbier", enrico(t), ruled(t, nil, terms("PROJECT", "progetto Barbier"))},
		{"inside an expression", "it", "cod Barbier", enrico(t), ruled(t, nil, custom("PRACTICE", "cod [A-Za-z]{1,20}"))},
		{"inside a known value", "it", "Barbier@example.org", registered(t, named1("p", scope.Name{Family: "Barbieri"}),
			scope.Person{ID: "q", Emails: []string{"barbier@example.org"}}), ruled(t, nil)},
		{"a token", "it", "<PERSON_9>", registered(t, named1("p", scope.Name{Family: "Persona"})), ruled(t, nil)},
		{"an escape before it", "it", `c:\users\Barbieri`, enrico(t), ruled(t, nil)},
		{"an escape in its text", "it", `c:\tmp ha scritto Barbier`, enrico(t), ruled(t, nil)},
		{"an escape left in a document", "it", `{"a":"c:\\tmp ha scritto Barbier"}`, enrico(t), ruled(t, nil)},
	} {
		d := &double{misspelled: []string{"Barbier", "arbieri"}}
		judged(t, d, c.rules, c.v, c.language, c.text)
		for _, asked := range candidates(d) {
			if strings.HasPrefix(asked, "similar") {
				t.Errorf("%s: asked about %q", c.what, asked)
			}
		}
	}
}

// A view that is only searched has its known words asked about, and no similar one; the last of them, which are
// names of participants, have no candidate.
func TestCandidatesOfSearchedViews(t *testing.T) {
	v := enrico(t)
	d := &double{notNames: []string{"Enrico"}}
	p := &detect.Pipeline{Recognizer: d}
	vs := views(t, "ciao", "Enrico e Barbier", "Enrico")
	spans, err := p.Recognize(context.Background(), "all", vs, detect.Request{Known: v.state.Known(), State: v.state,
		Languages: withLists, Of: slices.Repeat([]detect.Pair{{Language: "it"}}, 3), Searched: 2, Unjudged: 1})
	if err != nil {
		t.Fatal(err)
	}
	wereAsked(t, "searched", d, "known Enrico")
	found, _, _ := p.Find(vs[1:2], spans.Part(1, 2).Certain(), scan(t, p, vs[1:2], ruled(t, nil)), v.state.Known(), near)
	if len(found[0]) != 0 {
		t.Errorf("a word judged no name is found in what is certain: %d", len(found[0]))
	}
}

// A recognizer that is down refuses a call with a similar word to judge.
func TestSimilarWithARecognizerDown(t *testing.T) {
	v := enrico(t)
	p := &detect.Pipeline{Recognizer: &double{fail: func(int) error { return recognizer.ErrTimeout }}}
	_, err := p.Recognize(context.Background(), "all", views(t, "Barbier"), detect.Request{Known: v.state.Known(),
		State: v.state, Languages: withLists, Of: []detect.Pair{{Language: "it"}}})
	var e *detect.Error
	if !errors.As(err, &e) {
		t.Errorf("%v", err)
	}
}
