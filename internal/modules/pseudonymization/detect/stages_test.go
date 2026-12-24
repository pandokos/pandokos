package detect_test

// The stages of a call under a policy (sprint.md §6.6 to §6.12): T-1984 to T-1989, and T-2014 on the findings.

import (
	"context"
	"encoding/base64"
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// Invented values. The tax code, the card and the VAT number have a right check.
const (
	mail    = "mario.rossi@example.com"
	phone   = "347 1234567"
	taxCode = "RSSMRA85M01H501Q"
	iban    = "IT60X0542811101000000123456"
	card    = "4111 1111 1111 1111"
	vat     = "IT01234567897"
)

var sixKinds = []canon.Kind{canon.Email, canon.Phone, canon.TaxCode, canon.IBAN, canon.Card, canon.VAT}

// ruled is a policy of these kinds and nothing else, compiled, after what with changes.
func ruled(t testing.TB, kinds []canon.Kind, with ...func(*policy.Policy)) *policy.Compiled {
	t.Helper()
	p := policy.Policy{Name: "main", Kinds: append([]canon.Kind{}, kinds...)}
	for _, f := range with {
		f(&p)
	}
	p = policy.Normalize(p)
	if faults := policy.Validate(p); len(faults) > 0 {
		t.Fatalf("the policy of the test is not valid: %v", faults)
	}
	c, err := policy.Compile(&p)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// custom adds expressions, each as a label and an expression.
func custom(pairs ...string) func(*policy.Policy) {
	return func(p *policy.Policy) {
		for i := 0; i < len(pairs); i += 2 {
			p.Content.Patterns = append(p.Content.Patterns, policy.Pattern{Label: pairs[i], Expression: pairs[i+1]})
		}
	}
}

func terms(label string, values ...string) func(*policy.Policy) {
	return func(p *policy.Policy) {
		p.Content.Terms = append(p.Content.Terms, policy.Terms{Label: label, Values: values})
	}
}

func allowed(values ...string) func(*policy.Policy) {
	return func(p *policy.Policy) { p.Content.Allow = append(p.Content.Allow, values...) }
}

func always(p *policy.Policy) { p.OrdinaryWords = "always" }

// under runs a call of one text as a handler does: the recognizer is asked when the rules list names.
func under(t testing.TB, r *policy.Compiled, v *vault, text string, marks []marked) (jsontext.View, []scope.Found, detect.Report) {
	t.Helper()
	p := &detect.Pipeline{Lists: names.Load()}
	mode := detect.ModeKnown
	if r.Names {
		mode = "all"
		p.Recognizer = client(t.(*testing.T), marking(t.(*testing.T), marks...).URL, nil)
	}
	vs := views(t, text)
	spans, err := p.Recognize(context.Background(), mode, vs)
	if err != nil {
		t.Fatal(err)
	}
	out, _, report := p.Find(vs, spans, scan(t, p, vs, r), v.state.Known(), near)
	at := 0
	for _, f := range out[0] {
		if f.Start < at || f.End <= f.Start || f.End > len(vs[0].Text()) {
			t.Fatalf("findings that overlap, are empty or out of the text: %d to %d after %d", f.Start, f.End, at)
		}
		at = f.End
	}
	return vs[0], out[0], report
}

// expect compares what is found, without the written form. A failure prints positions, never a text.
func expect(t testing.TB, what string, v jsontext.View, got []scope.Found, wants ...want) {
	t.Helper()
	var have []want
	var at []string
	for _, f := range got {
		have = append(have, want{v.Text()[f.Start:f.End], string(f.Kind), f.Label, f.AsNumber, f.Part})
		at = append(at, fmt.Sprintf("%d-%d %s %s number=%v part=%v", f.Start, f.End, f.Kind, f.Label, f.AsNumber, f.Part))
	}
	if !slices.Equal(have, wants) {
		t.Errorf("%s: found %q, want %d findings", what, at, len(wants))
	}
}

func labelled(label, part string) want { return want{part: part, kind: "other", label: label} }
func remainder(w want) want            { w.remainder = true; return w }
func email(part string) want           { return want{part: part, kind: "email"} }
func number(part string) want          { return want{part: part, kind: "phone"} }

type scene struct {
	what  string
	kinds []canon.Kind
	with  []func(*policy.Policy)
	known []value
	marks []marked
	text  string
	wants []want
}

func play(t *testing.T, scenes []scene) {
	t.Helper()
	for _, c := range scenes {
		v, got, _ := under(t, ruled(t, c.kinds, c.with...), holding(c.known...), c.text, c.marks)
		expect(t, c.what, v, got, c.wants...)
	}
}

var named = []canon.Kind{canon.Name, canon.Address}

// TestStagesOrder is T-1984: of two stages on one span the earlier one gives the finding.
func TestStagesOrder(t *testing.T) {
	play(t, []scene{
		{what: "known before checked", kinds: sixKinds, known: []value{other("CODE", phone)},
			text: "n " + phone, wants: []want{labelled("CODE", phone)}},
		{what: "checked before custom", kinds: sixKinds, with: []func(*policy.Policy){custom("MAIL", `a@example\.com`)},
			text: "a@example.com", wants: []want{email("a@example.com")}},
		{what: "custom before term", with: []func(*policy.Policy){custom("PRACTICE", "PR-[0-9]{6}"), terms("PROJECT", "PR-123456")},
			text: "vedi PR-123456", wants: []want{labelled("PRACTICE", "PR-123456")}},
		{what: "term before the recognizer", kinds: named, with: []func(*policy.Policy){terms("PROJECT", "Zzyzx")},
			marks: []marked{person("Zzyzx")}, text: "vedi Zzyzx", wants: []want{labelled("PROJECT", "Zzyzx")}},
		{what: "a known name word before the term", with: []func(*policy.Policy){terms("PROJECT", "Zzyzx")},
			known: []value{key("name", "zzyzx")}, text: "vedi Zzyzx", wants: []want{name("Zzyzx")}},
		{what: "a known value is replaced whatever the kinds", known: []value{key("phone", "3471234567")},
			text: "al " + phone, wants: []want{number(phone)}},
		{what: "a kind not listed is not looked for", kinds: []canon.Kind{canon.Email},
			text: phone + " e " + mail, wants: []want{email(mail)}},
	})
}

// TestStagesContainment is T-1984: a finding that contains another takes it whole, whichever stage found either.
func TestStagesContainment(t *testing.T) {
	pattern := func(label, e string) []func(*policy.Policy) { return []func(*policy.Policy){custom(label, e)} }
	term := func(values ...string) []func(*policy.Policy) {
		return []func(*policy.Policy){terms("PROJECT", values...)}
	}
	play(t, []scene{
		{what: "known holds checked", kinds: sixKinds, known: []value{other("CODE", "Zz "+phone+" Alfa")},
			text: "v Zz " + phone + " Alfa.", wants: []want{labelled("CODE", "Zz "+phone+" Alfa")}},
		{what: "checked holds a known surname", kinds: sixKinds, known: []value{key("name", "rossi")},
			text: "a " + mail, wants: []want{email(mail)}},
		{what: "known holds custom", with: pattern("PRACTICE", "PR-[0-9]{6}"), known: []value{other("CODE", "f PR-123456 bis")},
			text: "f PR-123456 bis", wants: []want{labelled("CODE", "f PR-123456 bis")}},
		{what: "custom holds known", with: pattern("PRACTICE", "PR-[0-9]{6}"), known: []value{other("CODE", "123456")},
			text: "PR-123456", wants: []want{labelled("PRACTICE", "PR-123456")}},
		{what: "known holds a term", with: term("zefiro"), known: []value{other("CODE", "Zz zefiro nord")},
			text: "Zz zefiro nord", wants: []want{labelled("CODE", "Zz zefiro nord")}},
		{what: "term holds a known name", with: term("Progetto Rossi"), known: []value{key("name", "rossi")},
			text: "il Progetto Rossi", wants: []want{labelled("PROJECT", "Progetto Rossi")}},
		{what: "known holds recognized", kinds: named, known: []value{key("address", "via mazzini 4")},
			marks: []marked{person("Mazzini")}, text: "in via Mazzini 4", wants: []want{address("via Mazzini 4")}},
		{what: "recognized holds known", kinds: named, known: []value{key("name", "roma")},
			marks: []marked{street("via Roma 12")}, text: "in via Roma 12", wants: []want{address("via Roma 12")}},
		{what: "checked holds custom", kinds: sixKinds, with: pattern("CODE", "rossi"),
			text: mail, wants: []want{email(mail)}},
		{what: "custom holds checked", kinds: sixKinds, with: pattern("CALL", "chiama [0-9]{3} [0-9]{7}"),
			text: "chiama " + phone, wants: []want{labelled("CALL", "chiama "+phone)}},
		{what: "checked holds a term", kinds: sixKinds, with: term("example"), text: mail, wants: []want{email(mail)}},
		{what: "term holds checked", kinds: sixKinds, with: term("Studio " + phone),
			text: "Studio " + phone, wants: []want{labelled("PROJECT", "Studio "+phone)}},
		{what: "checked holds recognized", kinds: append(slices.Clone(sixKinds), named...),
			marks: []marked{person("rossi")}, text: "a " + mail, wants: []want{email(mail)}},
		{what: "recognized holds checked", kinds: append(slices.Clone(sixKinds), named...),
			marks: []marked{street("via Roma " + phone)}, text: "in via Roma " + phone,
			wants: []want{address("via Roma " + phone)}},
		{what: "custom holds a term", with: []func(*policy.Policy){custom("PRACTICE", "PR-[0-9]{6}"), terms("PROJECT", "123456")},
			text: "PR-123456", wants: []want{labelled("PRACTICE", "PR-123456")}},
		{what: "term holds custom", with: []func(*policy.Policy){custom("PRACTICE", "PR-[0-9]{6}"), terms("PROJECT", "Zz PR-123456")},
			text: "Zz PR-123456", wants: []want{labelled("PROJECT", "Zz PR-123456")}},
		{what: "custom holds recognized", kinds: named, with: pattern("CASE", "caso Zzyzx [0-9]{3}"),
			marks: []marked{person("Zzyzx")}, text: "caso Zzyzx 123", wants: []want{labelled("CASE", "caso Zzyzx 123")}},
		{what: "recognized holds custom", kinds: named, with: pattern("CODE", "Roma"),
			marks: []marked{street("via Roma 12")}, text: "in via Roma 12", wants: []want{address("via Roma 12")}},
		{what: "term holds recognized", kinds: named, with: term("caso Zzyzx"), marks: []marked{person("Zzyzx")},
			text: "caso Zzyzx", wants: []want{labelled("PROJECT", "caso Zzyzx")}},
		{what: "recognized holds a term", kinds: named, with: term("Roma"), marks: []marked{street("via Roma 12")},
			text: "in via Roma 12", wants: []want{address("via Roma 12")}},
		{what: "two terms, the longest", with: term("zefiro", "zefiro nord"),
			text: "zefiro nord", wants: []want{labelled("PROJECT", "zefiro nord")}},
	})
}

// TestStagesOverlap is T-1984: of two that overlap the earlier stage keeps its span, and what is left is a part.
func TestStagesOverlap(t *testing.T) {
	play(t, []scene{
		{what: "a term and an address", kinds: named, with: []func(*policy.Policy){terms("PROJECT", "12 Alfa")},
			marks: []marked{street("via Roma 12")}, text: "in via Roma 12 Alfa",
			wants: []want{remainder(address("via Roma")), labelled("PROJECT", "12 Alfa")}},
		{what: "a custom and a term", with: []func(*policy.Policy){terms("PROJECT", "zefiro PR"), custom("PRACTICE", "PR-[0-9]{6}")},
			text:  "zefiro PR-123456",
			wants: []want{remainder(labelled("PROJECT", "zefiro")), labelled("PRACTICE", "PR-123456")}},
		{what: "a checked and a custom", kinds: sixKinds, with: []func(*policy.Policy){custom("ROOM", "1234567 sala [0-9]")},
			text:  phone + " sala 4",
			wants: []want{number(phone), remainder(labelled("ROOM", "sala 4"))}},
		{what: "two terms of one length", with: []func(*policy.Policy){terms("BBB", "due tre"), terms("AAA", "uno due")},
			text:  "uno due tre",
			wants: []want{remainder(labelled("AAA", "uno")), labelled("BBB", "due tre")}},
	})
}

// TestStagesWords is T-1984: what a stage finds is extended to the ends of the words it touches.
func TestStagesWords(t *testing.T) {
	play(t, []scene{
		{what: "custom inside a word", with: []func(*policy.Policy){custom("CODE", "AB[0-9]{3}")},
			text: "xAB123y fine", wants: []want{labelled("CODE", "xAB123y")}},
		{what: "a match inside a word of letters and digits", with: []func(*policy.Policy){custom("CODE", "[0-9]{6}")},
			text: "al AB123456cd ora", wants: []want{labelled("CODE", "AB123456cd")}},
		{what: "a term inside a word is none", with: []func(*policy.Policy){terms("PROJECT", "aurora")},
			text: "aurorale e Zzaurora"},
		{what: "never over a leaf", with: []func(*policy.Policy){custom("CODE", "AB[0-9]{3}"), terms("PROJECT", "uno due")},
			text: `["uno","due","AB","123"]`},
		{what: "a number is taken whole", with: []func(*policy.Policy){custom("CODE", "9[0-9]{4}")},
			text:  `{"n":91234.5}`,
			wants: []want{{part: "91234.5", kind: "other", label: "CODE", asNumber: true}}},
	})
}

// TestStagesTokens is T-1984: a token already in the text is never inside a custom match or a term.
func TestStagesTokens(t *testing.T) {
	token := func(s string) want { return want{part: s, kind: "text"} }
	play(t, []scene{
		{what: "a custom match over a token", with: []func(*policy.Policy){custom("REF", `ref [<>A-Z_0-9]{4,12} ok`)},
			text:  "ref <NAME_1> ok",
			wants: []want{remainder(labelled("REF", "ref")), token("<NAME_1>"), remainder(labelled("REF", "ok"))}},
		{what: "a term over a token", with: []func(*policy.Policy){terms("PROJECT", "codice <NAME_1> alfa")},
			text:  "codice <NAME_1> alfa",
			wants: []want{remainder(labelled("PROJECT", "codice")), token("<NAME_1>"), remainder(labelled("PROJECT", "alfa"))}},
		{what: "a match inside a token is none", with: []func(*policy.Policy){custom("REF", "NAME_[0-9]")},
			text: "<NAME_1>", wants: []want{token("<NAME_1>")}},
	})
}

// TestStagesKinds is T-1985: what the kinds ask for, and with no policy the findings of 16.2.
func TestStagesKinds(t *testing.T) {
	f := marking(t, person("Verdi"), street("via Roma 12"))
	p := &detect.Pipeline{Recognizer: client(t, f.URL, nil), Lists: names.Load()}
	vs := views(t, "sig. Verdi in via Roma 12")
	spans, err := p.Recognize(context.Background(), detect.ModeKnown, vs)
	if err != nil || f.count.Load() != 0 {
		t.Fatalf("without names: %v, %d requests", err, f.count.Load())
	}
	got, _, _ := p.Find(vs, spans, scan(t, p, vs, ruled(t, sixKinds)), newVault().state.Known(), near)
	expect(t, "without names nothing of the rules", vs[0], got[0])

	marks := []marked{person("Verdi"), street("via Roma 12")}
	play(t, []scene{
		{what: "names alone drop the addresses", kinds: []canon.Kind{canon.Name}, marks: marks,
			text: "sig. Verdi in via Roma 12", wants: []want{name("Verdi")}},
		{what: "names and addresses", kinds: named, marks: marks,
			text: "sig. Verdi in via Roma 12", wants: []want{name("Verdi"), address("via Roma 12")}},
		{what: "a term inside an address that is not listed", kinds: []canon.Kind{canon.Name}, marks: marks,
			with: []func(*policy.Policy){terms("PROJECT", "Roma")}, text: "in via Roma 12",
			wants: []want{labelled("PROJECT", "Roma")}},
	})

	// The texts of T-1923 and T-1954 with no policy, "detect: known" where no recognizer marks anything, and structured
	// values.
	known := holding(key("name", "mario"), key("name", "d'angelo"), key("name", "roma"), key("phone", "3331234567"),
		key("address", "via roma 12"), other("CODE", "X-77"))
	one(t, "a name", "known", known, "ciao MARIO!", nil, name("MARIO"))
	one(t, "apostrophes", "known", known, "D\u2019Angelo e D' Angelo", nil, name("D\u2019Angelo"), name("D' Angelo"))
	one(t, "a phone", "known", known, "al +39 333 123 4567 ore 9", nil, number("+39 333 123 4567"))
	one(t, "a labelled value", "known", known, "pratica X-77.", nil, labelled("CODE", "X-77"))
	one(t, "an address over a known word", "all", known, "consegna in via Roma 12 grazie",
		[]marked{street("via Roma 12")}, address("via Roma 12"))
	one(t, "a name and a surname", "all", newVault(), "Sono Mario Rossi", []marked{person("Mario Rossi")},
		name("Mario"), name("Rossi"))
	one(t, "an address", "all", newVault(), "abito in via Roma 12.", []marked{street("via Roma 12")}, address("via Roma 12"))
	one(t, "structured values", "known", newVault(), taxCode+" "+iban+" "+card+" "+vat+" "+phone+" "+mail, nil)
}

// TestStagesReport: the findings are counted by their stage.
func TestStagesReport(t *testing.T) {
	r := ruled(t, append(slices.Clone(sixKinds), named...), custom("PRACTICE", "PR-[0-9]{6}"), terms("PROJECT", "zefiro"))
	v := holding(other("CODE", "X-77"))
	_, _, report := under(t, r, v, "X-77, "+phone+", PR-123456, zefiro, Zzyzx <NAME_1>", []marked{person("Zzyzx")})
	for stage, n := range map[string]int{"known": 1, "pattern": 1, "custom": 1, "term": 1, "recognizer": 1} {
		if report.Stages[stage] != n {
			t.Errorf("stage %s: %d findings, want %d", stage, report.Stages[stage], n)
		}
	}
}

// TestScannedOnce: what Scan gave is used again on another state of the scope and is not changed.
func TestScannedOnce(t *testing.T) {
	r := ruled(t, sixKinds, custom("PRACTICE", "PR-[0-9]{6}"), terms("PROJECT", "zefiro"), allowed("PR-000000"))
	p := &detect.Pipeline{Lists: names.Load()}
	vs := views(t, "Zefiro PR-123456 PR-000000 "+phone)
	scanned := scan(t, p, vs, r)
	first, _, _ := p.Find(vs, detect.Spans{}, scanned, newVault().state.Known(), near)
	second, _, _ := p.Find(vs, detect.Spans{}, scanned, holding(other("CODE", "Zefiro PR-123456")).state.Known(), near)
	third, _, _ := p.Find(vs, detect.Spans{}, scanned, newVault().state.Known(), near)
	expect(t, "first", vs[0], first[0], labelled("PROJECT", "Zefiro"), labelled("PRACTICE", "PR-123456"), number(phone))
	expect(t, "a changed scope", vs[0], second[0], labelled("CODE", "Zefiro PR-123456"), number(phone))
	if !slices.Equal(first[0], third[0]) {
		t.Error("the second computation changed what Scan gave")
	}
}

// TestStagesTerms is T-1986.
func TestStagesTerms(t *testing.T) {
	project := []func(*policy.Policy){terms("PROJECT", "Aurora", "Citt\u00e0 Nuova", "rosa"), terms("PRODUCT", "aurora")}
	v := newVault()
	view, got, _ := under(t, ruled(t, nil, project...), v,
		"AURORA, aurorale, citt\u00e0.  NUOVA, citta nuova, una maglia rosa", nil)
	expect(t, "capitals, spacing, boundaries, accents, an ordinary word, the first list", view, got,
		labelled("PROJECT", "AURORA"), labelled("PROJECT", "citt\u00e0.  NUOVA"), labelled("PROJECT", "rosa"))
	written := func(found []scope.Found) (out []string) {
		for _, f := range found {
			out = append(out, f.Written)
		}
		return out
	}
	if got := written(got); !slices.Equal(got, []string{"Aurora", "Citt\u00e0 Nuova", "rosa"}) {
		t.Errorf("a normalized scope stores the writing of the policy: %d values differ", len(got))
	}
	exact := newVault()
	exact.state.Options.Restore = canon.Exact
	_, got, _ = under(t, ruled(t, nil, project...), exact, "AURORA e aurora", nil)
	if got := written(got); !slices.Equal(got, []string{"AURORA", "aurora"}) {
		t.Errorf("an exact scope stores the writing of the text: %q", got)
	}
	// In a number the writing is that of the text, or the document would not restore.
	_, got, _ = under(t, ruled(t, nil, terms("CODE", "12,5")), newVault(), `[12.5]`, nil)
	if len(got) != 1 || got[0].Written != "12.5" || !got[0].AsNumber {
		t.Errorf("a term in a number: %d findings", len(got))
	}

	// One entry for the writings of one term, which comes back as the policy writes it.
	view, got, _ = under(t, ruled(t, nil, project...), v, "AURORA e aurora", nil)
	repl, plan, _, err := v.state.Protect([]scope.Text{{View: view}}, [][]scope.Found{got})
	if err != nil || len(plan.Entries) != 1 || plan.Entries[0].Shown != "Aurora" || plan.Entries[0].Key != "Aurora" {
		t.Fatalf("%v, %d entries", err, len(plan.Entries))
	}
	if out, err := view.Rewrite(repl[0]); err != nil || out != "<PROJECT_1> e <PROJECT_1>" {
		t.Errorf("%v: %q", err, out)
	}
}

// TestStagesAllow is T-1987: what lies wholly inside an occurrence of an allow value is left.
func TestStagesAllow(t *testing.T) {
	with := func(values ...string) []func(*policy.Policy) { return []func(*policy.Policy){allowed(values...)} }
	left := []struct {
		scene
		allowed int
	}{
		{scene{what: "a known name", with: with("Studio Legale Rossi"), known: []value{key("name", "rossi")},
			text: "allo studio  legale, Rossi oggi"}, 1},
		{scene{what: "checked", kinds: sixKinds, with: with("info@example.com"), text: "a info@example.com"}, 1},
		{scene{what: "custom", with: append(with("PR-000001"), custom("PRACTICE", "PR-[0-9]{6}")), text: "PR-000001 e PR-000002",
			wants: []want{labelled("PRACTICE", "PR-000002")}}, 1},
		{scene{what: "term", with: append(with("zefiro"), terms("PROJECT", "zefiro", "boreale")), text: "Zefiro e boreale",
			wants: []want{labelled("PROJECT", "boreale")}}, 1},
		{scene{what: "a run of the recognizer is one value", kinds: named, with: with("Mario Rossi"),
			marks: []marked{person("Mario Rossi")}, text: "sono Mario Rossi"}, 1},
		{scene{what: "one value found by three stages", kinds: sixKinds, with: append(with(phone), terms("CALL", phone)),
			known: []value{key("phone", "3471234567")}, text: phone}, 1},
		{scene{what: "an address of the recognizer", kinds: named, with: with("via Roma 1, 70121 Bari"),
			marks: []marked{street("via Roma 1, 70121 Bari")}, text: "in via Roma 1 70121 Bari"}, 1},
		{scene{what: "a run that holds more than the allowed word", kinds: named, with: with("Rossi"),
			marks: []marked{person("Mario Rossi")}, text: "sono Mario Rossi", wants: []want{name("Mario"), name("Rossi")}}, 0},
		{scene{what: "another run", with: with("Rossi"), known: []value{key("name", "rossi"), key("name", "mario")},
			text: "vedi Rossi, Mario", wants: []want{name("Mario")}}, 1},
		{scene{what: "a finding that holds the occurrence", with: with("via Roma"),
			known: []value{key("address", "via roma 12")}, text: "in via Roma 12", wants: []want{address("via Roma 12")}}, 0},
		{scene{what: "a finding that overlaps an earlier allowed one is whole", with: append(with("Studio Zefiro"),
			terms("PROJECT", "Zefiro Nord")), known: []value{other("CODE", "Studio Zefiro")}, text: "Studio Zefiro Nord",
			wants: []want{labelled("PROJECT", "Zefiro Nord")}}, 0},
		{scene{what: "a finding that overlaps a later allowed one is whole", with: append(with("Studio Zefiro"),
			terms("PROJECT", "Studio Zefiro")), known: []value{other("CODE", "Zefiro Nord Est")}, text: "Studio Zefiro Nord Est",
			wants: []want{labelled("CODE", "Zefiro Nord Est")}}, 0},
		{scene{what: "what an overlap left is never left", kinds: named, with: append(with("via Roma"), terms("PROJECT", "12 Alfa")),
			marks: []marked{street("via Roma 12")}, text: "in via Roma 12 Alfa",
			wants: []want{remainder(address("via Roma")), labelled("PROJECT", "12 Alfa")}}, 0},
		{scene{what: "what a leaf cut is never left", kinds: named, with: with("via Roma", "12"),
			marks: []marked{street(`via Roma","12`)}, text: `["via Roma","12"]`,
			wants: []want{remainder(address("via Roma")), remainder(address("12"))}}, 0},
		{scene{what: "a part of a number", with: append(with("91234"), custom("CODE", "9[0-9]{4}")), text: `[91234.5]`,
			wants: []want{{part: "91234.5", kind: "other", label: "CODE", asNumber: true}}}, 0},
		{scene{what: "a token stays a token", with: with("<NAME_1>"), text: "<NAME_1>",
			wants: []want{{part: "<NAME_1>", kind: "text"}}}, 0},

		// The six kinds are left by their key, in another writing.
		{scene{what: "phone by key", kinds: sixKinds, with: with("+39 347 123 4567"), text: "al 347.123.4567"}, 1},
		{scene{what: "a known phone by key", with: with("0039 3471234567"), known: []value{key("phone", "3471234567")},
			text: "al " + phone}, 1},
		{scene{what: "tax code by key", kinds: sixKinds, with: with("rss mra 85m01 h501q"), text: taxCode}, 1},
		{scene{what: "iban by key", kinds: sixKinds, with: with("IT60 X054 2811 1010 0000 0123 456"), text: iban}, 1},
		{scene{what: "card by key", kinds: sixKinds, with: with("4111111111111111"), text: card}, 1},
		{scene{what: "vat by key", kinds: sixKinds, with: with("IT 01234567897"), text: "p.iva " + vat}, 1},
		{scene{what: "e-mail by key", kinds: sixKinds, with: with(" Info@Example.COM"), text: "info@example.com"}, 1},
		{scene{what: "a text with figures is no phone", kinds: sixKinds, with: with("sala 347, interno 1234567"),
			text: "al " + phone, wants: []want{number(phone)}}, 0},
		{scene{what: "a name never by key", with: with("D'Angelo"), known: []value{key("name", "d'angelo")},
			text: "sig. D\u2019Angelo", wants: []want{name("D\u2019Angelo")}}, 0},
		{scene{what: "a labelled value never by key", with: append(with("AB1234567"), custom("CODE", "AB [0-9]{7}")),
			text: "AB 1234567", wants: []want{labelled("CODE", "AB 1234567")}}, 0},
	}
	for _, c := range left {
		v := holding(c.known...)
		view, got, report := under(t, ruled(t, c.kinds, c.with...), v, c.text, c.marks)
		expect(t, c.what, view, got, c.wants...)
		if report.Allowed != c.allowed {
			t.Errorf("%s: %d allowed, want %d", c.what, report.Allowed, c.allowed)
		}
		if len(c.wants) == 0 {
			_, plan, _, err := v.state.Protect([]scope.Text{{View: view}}, [][]scope.Found{got})
			if err != nil || len(plan.Entries) != 0 {
				t.Errorf("%s: %v, %d entries created", c.what, err, len(plan.Entries))
			}
		}
	}
	// A run of name words that holds an allowed word is replaced whole, in a scope of each mode.
	for _, mode := range []canon.Mode{canon.Normalized, canon.Exact} {
		v := holding(key("name", "Mario"), key("name", "Rossi"))
		if mode == canon.Normalized {
			v = holding(key("name", "mario"), key("name", "rossi"))
		}
		v.state.Options.Restore = mode
		view, got, _ := under(t, ruled(t, nil, allowed("Rossi")), v, "Mario Rossi", nil)
		expect(t, fmt.Sprintf("mode %d", mode), view, got, name("Mario"), name("Rossi"))
	}
}

// TestStagesOrdinary is T-1988.
func TestStagesOrdinary(t *testing.T) {
	v := holding(key("name", "rosa"))
	for i, c := range []struct {
		rules *policy.Compiled
		wants []want
		left  int
	}{
		{policy.Baseline(), nil, 1},
		{ruled(t, sixKinds), nil, 1},
		{ruled(t, sixKinds, always), []want{name("rosa")}, 0},
		{ruled(t, named, always), []want{name("rosa")}, 0},
	} {
		view, got, report := under(t, c.rules, v, "oggi \u00e8 rosa", nil)
		expect(t, fmt.Sprintf("case %d", i), view, got, c.wants...)
		if report.OrdinaryLeft != c.left {
			t.Errorf("case %d: %d ordinary words left, want %d", i, report.OrdinaryLeft, c.left)
		}
	}
}

// TestStagesCustom is T-1989.
func TestStagesCustom(t *testing.T) {
	practice := custom("NUMBER", `(?i)pratica n\. ?(?P<value>[0-9]{4,10})`)
	play(t, []scene{
		{what: "the group value", with: []func(*policy.Policy){practice}, text: "Pratica n. 123456 chiusa",
			wants: []want{labelled("NUMBER", "123456")}},
		{what: "the group value in a word", with: []func(*policy.Policy){practice}, text: "pratica n.1234bis",
			wants: []want{labelled("NUMBER", "n.1234bis"[2:])}},
		{what: "two patterns on one span", with: []func(*policy.Policy){custom("BBB", "Z-[0-9]{3}"), custom("AAA", "Z-[0-9]{3}")},
			text: "Z-123", wants: []want{labelled("BBB", "Z-123")}},
		{what: "the longer of two patterns", with: []func(*policy.Policy){custom("BBB", "Z-[0-9]{3}"), custom("AAA", "Z-[0-9]{3}/[0-9]")},
			text: "Z-123/4", wants: []want{labelled("AAA", "Z-123/4")}},
		{what: "leaves and keys", with: []func(*policy.Policy){custom("CODE", `^Z-[0-9]{3}$`)},
			text: `{"Z-111":"Z-222","b":"x Z-333"}`, wants: []want{labelled("CODE", "Z-111"), labelled("CODE", "Z-222")}},
		{what: "a number", with: []func(*policy.Policy){custom("CODE", "7[0-9]{5}")}, text: `{"n":712345}`,
			wants: []want{{part: "712345", kind: "other", label: "CODE", asNumber: true}}},
		{what: "a phone announced by the key", kinds: sixKinds, text: `{"tel":"1234567"}`,
			wants: []want{{part: "1234567", kind: "phone"}}},
	})
}

// TestStagesLongValues is T-2014 on the findings: long runs are answered, no finding is over the limit of its kind,
// and none ends inside a word unless it is the match as the pattern gave it.
func TestStagesLongValues(t *testing.T) {
	r := ruled(t, sixKinds, custom("PRACTICE", "PR-[0-9]{6}"), terms("PROJECT", "zefiro nord"))
	blob := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("\x00\x10\x83\x10\x51\x87 zz", 900)))[:8000]
	signed := strings.Repeat("eyJh", 20) + "." + strings.Repeat("Qm9keQ", 300) + "." + strings.Repeat("c2ln", 30)
	for i, c := range []struct {
		text  string
		wants []want
	}{
		{blob, nil},
		{blob[:4000] + "@" + blob[4000:], nil},
		{signed, nil},
		{strings.Repeat("a", 300) + "@example.com", nil},
		{"zefiro" + strings.Repeat(" ", 300) + "nord", nil},
		{"zefiro" + strings.Repeat(" ", 200) + "nord", []want{labelled("PROJECT", "zefiro"+strings.Repeat(" ", 200)+"nord")}},
		{strings.Repeat("a", 400) + "PR-123456", []want{labelled("PRACTICE", "PR-123456")}},
		{strings.Repeat("a", 100) + "PR-123456", []want{labelled("PRACTICE", strings.Repeat("a", 100)+"PR-123456")}},
		{strings.Repeat("PR-123456x", 3000), nil},
		{strings.Repeat("z", 600) + " 3471234567 " + strings.Repeat("z", 600), []want{number("3471234567")}},
	} {
		v := newVault()
		view, got, _ := under(t, r, v, c.text, nil)
		for _, f := range got {
			limit := 512
			if f.Kind == canon.Other {
				limit = 256
			}
			if f.End-f.Start > limit {
				t.Errorf("case %d: a finding of %d bytes", i, f.End-f.Start)
			}
		}
		if i != 8 { // there every match is inside one long word
			expect(t, fmt.Sprintf("case %d", i), view, got, c.wants...)
		} else if len(got) == 0 {
			t.Errorf("case %d: nothing found", i)
		}
		if _, _, _, err := v.state.Protect([]scope.Text{{View: view}}, [][]scope.Found{got}); err != nil {
			t.Errorf("case %d: the call is refused: %v", i, err)
		}
	}
}

// held marks the bytes of letters and digits that the findings hold.
func held(text string, found []scope.Found) []bool {
	out := make([]bool, len(text))
	for _, f := range found {
		for i := f.Start; i < f.End; i++ {
			out[i] = true
		}
	}
	return out
}

// TestStagesNothingUncovered is T-1984 and T-1987 as a property: whatever stages overlap, what one stage alone
// replaces is replaced, but for what lies wholly inside an occurrence of an allow value.
func TestStagesNothingUncovered(t *testing.T) {
	words := []string{"Zzyzx", "Qwrt", mail, phone, "PR-123456", "zefiro", "nord", "via", "Roma", "12", "<NAME_1>",
		"3471234567", "a@example.com", "@", "PR-"}
	separators := []string{" ", " ", " ", "-", ", ", "", "."}
	knownValues := []value{key("name", "zzyzx"), key("name", "qwrt"), other("CODE", "zefiro nord"),
		other("CODE", "123456 via"), key("phone", "3471234567"), key("address", "via roma")}
	expressions := custom("PRACTICE", "PR-[0-9]{6}", "NORD", "nord.(via|Roma|12)", "PAIR", "[0-9]{2}.PR-")
	listed := terms("PROJECT", "nord via", "via Roma 12", "1234567", "Qwrt zefiro", "12 zefiro")
	marks := []marked{street("via Roma 12"), person("Zzyzx Qwrt")}
	all := append(slices.Clone(sixKinds), named...)
	allows := []string{"zefiro nord", "Zzyzx", "nord via Roma", phone, "Qwrt zefiro", "via"}

	stages := []struct {
		rules *policy.Compiled
		known []value
	}{
		{ruled(t, nil), knownValues},
		{ruled(t, sixKinds), nil},
		{ruled(t, nil, expressions), nil},
		{ruled(t, nil, listed), nil},
		{ruled(t, named), nil},
	}
	together := ruled(t, all, expressions, listed)
	random := rand.New(rand.NewPCG(16, 3))
	for n := range 600 {
		var b strings.Builder
		for range 2 + random.IntN(7) {
			b.WriteString(words[random.IntN(len(words))])
			b.WriteString(separators[random.IntN(len(separators))])
		}
		text := b.String()
		allow := []string{allows[random.IntN(len(allows))], allows[random.IntN(len(allows))]}
		view, plain, _ := under(t, together, holding(knownValues...), text, marks)
		_, permitted, _ := under(t, ruled(t, all, expressions, listed, allowed(allow...)), holding(knownValues...), text, marks)
		whole, left := held(view.Text(), plain), held(view.Text(), permitted)
		var occurrences [][2]int
		for _, a := range allow {
			// As a term is found: no capitals, and a run of spaces and of , . ; is one space.
			parts := strings.Fields(a)
			for i := range parts {
				parts[i] = regexp.QuoteMeta(parts[i])
			}
			re := regexp.MustCompile("(?i)" + strings.Join(parts, "[ ,.;]+"))
			for _, m := range re.FindAllStringIndex(view.Text(), -1) {
				occurrences = append(occurrences, [2]int{m[0], m[1]})
			}
		}
		for s, stage := range stages {
			_, alone, _ := under(t, stage.rules, holding(stage.known...), text, marks)
			for _, f := range alone {
				inside := slices.ContainsFunc(occurrences, func(o [2]int) bool { return o[0] <= f.Start && f.End <= o[1] })
				// A phone is also left by its key, in every writing.
				inside = inside || f.Kind == canon.Phone && slices.Contains(allow, phone)
				for i := f.Start; i < f.End; i++ {
					c := view.Text()[i]
					if (c < '0' || c > '9') && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') {
						continue
					}
					if !whole[i] {
						t.Fatalf("history %d, stage %d: byte %d of %d-%d is left", n, s, i, f.Start, f.End)
					}
					if !inside && !left[i] {
						t.Fatalf("history %d, stage %d: with an allow list byte %d of %d-%d is left", n, s, i, f.Start, f.End)
					}
				}
			}
		}
	}
}

// TestStagesTermRestores is T-1986: what a term replaces and what is stored for it give the text back, also for a
// term with punctuation at its end and for one that holds a plus sign.
func TestStagesTermRestores(t *testing.T) {
	r := ruled(t, nil, terms("PRODUCT", "Alfa S.p.A.", "C++", "gruppo A+", "Aurora Boreale"))
	for i, c := range []struct{ text, protected string }{
		{"la Alfa S.p.A. qui", "la <PRODUCT_1>. qui"},
		{"la Alfa S.p.A", "la <PRODUCT_1>"},
		{"scrive C++, poi c++", "scrive <PRODUCT_1>, poi <PRODUCT_1>"},
		{"il punto c resta", "il punto c resta"},
		{"sangue gruppo A+ oggi", "sangue <PRODUCT_1> oggi"},
		{"q=Aurora+Boreale", "q=<PRODUCT_1>"},
	} {
		v := newVault()
		view, got, _ := under(t, r, v, c.text, nil)
		repl, plan, _, err := v.state.Protect([]scope.Text{{View: view}}, [][]scope.Found{got})
		if err != nil {
			t.Fatal(err)
		}
		v.apply(plan)
		out, err := view.Rewrite(repl[0])
		if err != nil || out != c.protected {
			t.Errorf("case %d: %v: %q", i, err, out)
			continue
		}
		back := views(t, out)
		restore, _ := scope.Restore(back, v.shown, near)
		restored, err := back[0].Rewrite(restore[0])
		// The last case comes back as the policy writes the term.
		if want := strings.ReplaceAll(c.text, "Aurora+Boreale", "Aurora Boreale"); i != 2 && (err != nil || restored != want) {
			t.Errorf("case %d: %v: restored %q", i, err, restored)
		}
	}
}

// TestStagesRunsAcrossStages is T-1987: a word of a run of name words is not left alone because another stage takes
// its neighbour.
func TestStagesRunsAcrossStages(t *testing.T) {
	play(t, []scene{
		{what: "a neighbour inside a longer finding",
			with:  []func(*policy.Policy){custom("CASE", "caso Rossi"), allowed("Mario")},
			known: []value{key("name", "rossi"), key("name", "mario")}, text: "vedi caso Rossi Mario",
			wants: []want{labelled("CASE", "caso Rossi"), name("Mario")}},
	})
}
