package detect_test

// What is asked of the recognizer and what is done with its answer.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// asks gives each question as its language, country, kinds, and texts with their candidates in brackets.
func asks(d *double) (out []string) {
	for _, q := range d.asked() {
		var texts []string
		for i, text := range q.Texts {
			if i < len(q.Candidates) {
				for _, c := range q.Candidates[i] {
					text += " [" + q.Texts[i][c.Start:c.End] + "]"
				}
			}
			texts = append(texts, text)
		}
		out = append(out, q.Language+"-"+q.Country+" "+strings.Join(q.Kinds, ",")+": "+strings.Join(texts, " | "))
	}
	return out
}

func asked(t *testing.T, d *double, want ...string) {
	t.Helper()
	if got := asks(d); !slices.Equal(got, want) {
		t.Errorf("asked %q, want %q", got, want)
	}
}

// One question for each language and country, with the kinds and no candidate, and then one with no kind and the
// places of the known words; with no kind only the second is asked, and with neither nothing is.
func TestQuestions(t *testing.T) {
	known := holding(key("name", "mario")).state.Known()
	it, fr := detect.Pair{Language: "it", Country: "IT"}, detect.Pair{Language: "fr"}
	run := func(request detect.Request, texts ...string) *double {
		d := marking()
		p := &detect.Pipeline{Recognizer: d}
		if _, err := p.Recognize(context.Background(), "all", views(t, texts...), request); err != nil {
			t.Fatal(err)
		}
		return d
	}
	d := run(detect.Request{Kinds: named, Known: known, Of: []detect.Pair{it, fr, it}}, "ciao Mario", "salut", "addio")
	asked(t, d, "it-IT person,address: ciao Mario | addio", "fr- person,address: salut", "it-IT : ciao Mario [Mario]")
	d = run(detect.Request{Known: known}, "ciao Mario", "salut")
	asked(t, d, "- : ciao Mario [Mario]")
	if q := d.asked(); len(q) == 1 && q[0].Kinds == nil {
		t.Error("no list of kinds, want an empty one")
	}
	asked(t, run(detect.Request{Known: known}, "salut"))
	asked(t, run(detect.Request{}, "ciao Mario"))
}

// A word judged not to be a name stays where it was judged, and is counted; what is found there holds.
func TestNotAName(t *testing.T) {
	v := holding(key("name", "rosa"))
	d := &double{notNames: []string{"rosa"}}
	got, vs, report := call(t, d, ruled(t, nil), v, "una rosa", "ciao Rosa")
	expect(t, "judged no name", vs[0], got[0])
	expect(t, "judged a name", vs[1], got[1], name("Rosa"))
	if report.OrdinaryLeft != 1 {
		t.Errorf("%d words left", report.OrdinaryLeft)
	}
	d = &double{notNames: []string{"rosa"}, marks: []marked{street("via della rosa 3")}}
	got, vs, _ = call(t, d, ruled(t, named), v, "in via della rosa 3")
	expect(t, "inside an address", vs[0], got[0], address("via della rosa 3"))
}

// The words of names that an answer brings are asked about where they stand outside every finding: once, with no
// kind, and a word so judged stays there.
func TestSecondQuestion(t *testing.T) {
	d := &double{marks: []marked{person("Rosa Bianchi")}}
	// The finding is in the first text only.
	d.marks[0].part = "sig. Rosa Bianchi"
	d.marks[0].words = []word{title("sig."), given("Rosa"), family("Bianchi")}
	d.notNames = []string{"rosa"}
	got, vs, _ := call(t, d, ruled(t, named), newVault(), "sig. Rosa Bianchi", "una rosa per Bianchi", "niente")
	asked(t, d, "- address,person: sig. Rosa Bianchi | una rosa per Bianchi | niente", "- : una rosa per Bianchi [rosa] [Bianchi]")
	expect(t, "the finding", vs[0], got[0], name("Rosa"), name("Bianchi"))
	// The word left as no name is still replaced where it is the person's.
	expect(t, "elsewhere", vs[1], got[1])
}

// A known word is asked about where the first answer leaves it: in a second question, with that candidate alone.
func TestAKnownWordThatIsNotFound(t *testing.T) {
	d := marking(person("Rosa", given("Rosa")))
	v := holding(key("name", "rosa"), key("name", "mario"))
	got, vs, _ := call(t, d, ruled(t, named), v, "Rosa vede Mario", "niente")
	asked(t, d, "- address,person: Rosa vede Mario | niente", "- : Rosa vede Mario [Mario]")
	expect(t, "found and known", vs[0], got[0], name("Rosa"), name("Mario"))
}

// With no recognizer every known word is replaced and nothing is asked; a recognizer that is there and does not
// answer refuses the call, when only verdicts are asked too.
func TestVerdictsWithoutAnAnswer(t *testing.T) {
	known := holding(key("name", "rosa")).state.Known()
	p := &detect.Pipeline{}
	vs := views(t, "una rosa")
	spans, err := p.Recognize(context.Background(), "all", vs, detect.Request{Known: known})
	if err != nil {
		t.Fatal(err)
	}
	got, _, _ := p.Find(vs, spans, scan(t, p, vs, ruled(t, nil)), known, near)
	expect(t, "no recognizer", vs[0], got[0], name("rosa"))
	p.Recognizer = &double{fail: func(int) error { return recognizer.ErrTimeout }}
	_, err = p.Recognize(context.Background(), "all", vs, detect.Request{Known: known})
	var e *detect.Error
	if !errors.As(err, &e) || e.Code != "recognizer_timeout" {
		t.Errorf("%v", err)
	}
}

// A person is its words but the titles, and a word with the role of a family name is marked as one; a value with a
// canonical form has it.
func TestPartsAndCanonicalForms(t *testing.T) {
	d := marking(person("dott. Zelda Quor", title("dott."), given("Zelda"), family("Quor")),
		verified(of("phone", "012 345 678"), "+44 12"))
	got, vs, _ := call(t, d, ruled(t, []canon.Kind{"person", canon.Phone}), newVault(), "dott. Zelda Quor, 012 345 678")
	expect(t, "parts", vs[0], got[0], name("Zelda"), name("Quor"), number("012 345 678"))
	if f := got[0]; len(f) == 3 && (f[0].Family || !f[1].Family || f[2].Canonical != "+44 12") {
		t.Errorf("family %v %v, canonical %d bytes", f[0].Family, f[1].Family, len(f[2].Canonical))
	}
}

// A known value that is also what was found keeps its token and has the canonical form; another writing of it, which
// the scope does not know as written, takes the token of that form.
func TestKnownAndCanonical(t *testing.T) {
	d := marking(verified(of("phone", "012 345 678"), "+4412345678"), verified(of("phone", "(44) 12345678"), "+4412345678"))
	r := ruled(t, []canon.Kind{canon.Phone})
	v := holding(key("phone", "012345678"))
	got, vs, _ := call(t, d, r, v, "012 345 678")
	expect(t, "known", vs[0], got[0], number("012 345 678"))
	if len(got[0]) == 1 && got[0][0].Canonical != "+4412345678" {
		t.Error("the canonical form is lost")
	}
	if out, _ := protectUnder(t, d, r, v, "012 345 678"); out != "<PHONE_1>" {
		t.Errorf("the known value: %q", out)
	}
	found, vs, _ := call(t, d, r, newVault(), "012 345 678", "(44) 12345678")
	repl, _, _, err := (&scope.State{}).Protect([]scope.Text{{View: vs[0]}, {View: vs[1]}}, found)
	if err != nil {
		t.Fatal(err)
	}
	if len(repl[0]) != 1 || len(repl[1]) != 1 || repl[0][0].With != repl[1][0].With {
		t.Error("two writings of one form are not one token")
	}
}

// Each kind of the recognizer is a value of that kind.
func TestEveryKindOfAFinding(t *testing.T) {
	kinds := []canon.Kind{canon.Address, canon.Place, canon.Email, canon.Phone, canon.Card, canon.BankAccount,
		canon.IDCode, canon.IdentityDocument, canon.Date, canon.Organization, canon.Account, canon.Secret,
		canon.NetworkAddress, canon.URL, canon.Coordinates, canon.Vehicle, canon.TaxCode, canon.VAT}
	for _, k := range kinds {
		view, got, _ := under(t, ruled(t, []canon.Kind{k}), newVault(), "x Zz-99 y", []marked{of(string(k), "Zz-99")})
		expect(t, string(k), view, got, want{part: "Zz-99", kind: string(k)})
	}
}

// A finding longer than a value may be is divided, never inside a character, and nothing of it is left.
func TestLongFindings(t *testing.T) {
	for _, kind := range []canon.Kind{canon.URL, canon.Secret} {
		long := "a" + strings.Repeat("è/", 600)
		text := "see " + long + " now"
		view, got, _ := under(t, ruled(t, []canon.Kind{kind}), newVault(), text, []marked{of(string(kind), long)})
		var whole strings.Builder
		for _, f := range got {
			part := view.Text()[f.Start:f.End]
			if len(part) > 512 || !strings.HasPrefix(long[whole.Len():], part) {
				t.Fatalf("%s: a piece of %d bytes at %d", kind, len(part), f.Start)
			}
			whole.WriteString(part)
		}
		// The sign at the end of an address is no part of its last piece.
		if whole.String() != strings.TrimSuffix(long, "/") && whole.String() != long {
			t.Errorf("%s: %d bytes of %d replaced", kind, whole.Len(), len(long))
		}
		v := newVault()
		out, back := protectUnder(t, marking(of(string(kind), long)), ruled(t, []canon.Kind{kind}), v, text)
		if back != text || strings.Contains(out, "è/è") {
			t.Errorf("%s: protected and restored, %d and %d bytes", kind, len(out), len(back))
		}
	}
}

// A secret that holds a known value gives way on it, and the rest of it is replaced, signs too.
func TestKnownValueInASecret(t *testing.T) {
	v := holding(other("TICKET", "abc123"))
	view, got, _ := under(t, ruled(t, []canon.Kind{canon.Secret}), v, "key ##abc123!! end", []marked{of("secret", "##abc123!!")})
	expect(t, "around the known value", view, got, remainder(want{part: "##", kind: "secret"}),
		labelled("TICKET", "abc123"), remainder(want{part: "!!", kind: "secret"}))
}

// The answers of some views of a call are those of those views, and of what is certain there are the findings that a
// rule verified alone.
func TestSpans(t *testing.T) {
	d := marking(of("phone", "111 222"), verified(of("email", "a@b.it"), "a@b.it"))
	p := &detect.Pipeline{Recognizer: d}
	vs := views(t, "al 111 222", "a a@b.it", "niente")
	r := ruled(t, []canon.Kind{canon.Phone, canon.Email})
	spans, err := p.Recognize(context.Background(), "all", vs, detect.Request{Kinds: r.Kinds})
	if err != nil {
		t.Fatal(err)
	}
	got, _, _ := p.Find(vs, spans.Certain(), scan(t, p, vs, r), scope.Known{}, near)
	if len(got[0]) != 0 || len(got[2]) != 0 {
		t.Error("a finding that no rule verified is certain")
	}
	expect(t, "what was verified", vs[1], got[1], email("a@b.it"))
	got, _, _ = p.Find(vs[1:], spans.Part(1, 3), scan(t, p, vs[1:], r), scope.Known{}, near)
	expect(t, "the second view", vs[1], got[0], email("a@b.it"))
	(detect.Spans{}).Certain()

	// A kind that is named counts also when no rule verified it, and a finding that lost its canonical form to a cut
	// stays certain.
	d = marking(person("Olaf"), of("phone", "333"))
	p = &detect.Pipeline{Recognizer: d}
	vs = views(t, "Olaf 333")
	r = ruled(t, []canon.Kind{"person", canon.Phone})
	spans, err = p.Recognize(context.Background(), "all", vs, detect.Request{Kinds: r.Kinds})
	if err != nil {
		t.Fatal(err)
	}
	got, _, _ = p.Find(vs, spans.Certain("person"), scan(t, p, vs, r), scope.Known{}, near)
	expect(t, "persons count", vs[0], got[0], name("Olaf"))
}

// A view that is only searched has no candidate, and the words of the names found in it are asked nowhere.
func TestViewsThatAreSearched(t *testing.T) {
	d := marking(of("person", "Olaf"))
	p := &detect.Pipeline{Recognizer: d}
	known := scope.Known{Mode: canon.Normalized, Names: []string{canon.Key(canon.Name, canon.Normalized, "Ada")}}
	_, err := p.Recognize(context.Background(), "all", views(t, "hello Olaf said Ada", "Ada and Olaf", "Olaf"),
		detect.Request{Kinds: []canon.Kind{"person"}, Known: known, Searched: 2})
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range d.asked() {
		for i, text := range q.Texts {
			if text != "hello Olaf said Ada" && len(q.Candidates) > 0 && len(q.Candidates[i]) > 0 {
				t.Errorf("a searched text has candidates")
			}
		}
	}
	// The text, and then the known word of the first view: nothing for the words of the names found.
	if len(d.asked()) != 2 {
		t.Errorf("%d questions", len(d.asked()))
	}
}
