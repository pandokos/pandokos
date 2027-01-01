package detect_test

// The stages of a call under a policy: what the scope knows, the expressions and terms of the tenant, what the
// recognizer finds and the known name words.

import (
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// TestStagesOrder: of two stages on one span the earlier one gives the finding: the known values that are no name
// words, the expressions, the terms, the recognizer, the known name words.
func TestStagesOrder(t *testing.T) {
	play(t, []scene{
		{what: "known before recognized", kinds: sixKinds, known: []value{other("TICKET", phone)},
			marks: []marked{of("phone", phone)}, text: "n " + phone, wants: []want{labelled("TICKET", phone)}},
		{what: "custom before recognized", kinds: sixKinds, with: []func(*policy.Policy){custom("MAIL", `a@example\.com`)},
			marks: []marked{of("email", "a@example.com")}, text: "a@example.com", wants: []want{labelled("MAIL", "a@example.com")}},
		{what: "custom before term", with: []func(*policy.Policy){custom("PRACTICE", "PR-[0-9]{6}"), terms("PROJECT", "PR-123456")},
			text: "vedi PR-123456", wants: []want{labelled("PRACTICE", "PR-123456")}},
		{what: "term before the recognizer", kinds: named, with: []func(*policy.Policy){terms("PROJECT", "Zzyzx")},
			marks: []marked{person("Zzyzx")}, text: "vedi Zzyzx", wants: []want{labelled("PROJECT", "Zzyzx")}},
		{what: "a term before a known name word", with: []func(*policy.Policy){terms("PROJECT", "Zzyzx")},
			known: []value{key("name", "zzyzx")}, text: "vedi Zzyzx", wants: []want{labelled("PROJECT", "Zzyzx")}},
		{what: "a known value is replaced whatever the kinds", known: []value{key("phone", "3471234567")},
			text: "al " + phone, wants: []want{number(phone)}},
		{what: "a kind not listed is not asked", kinds: []canon.Kind{canon.Email},
			marks: []marked{of("phone", phone), of("email", mail)}, text: phone + " e " + mail, wants: []want{email(mail)}},
	})
}

// TestStagesContainment: a finding that contains another takes it whole, whichever stage found either, but for a
// known value that is no name word, which the recognizer takes nothing from.
func TestStagesContainment(t *testing.T) {
	pattern := func(label, e string) []func(*policy.Policy) { return []func(*policy.Policy){custom(label, e)} }
	term := func(values ...string) []func(*policy.Policy) {
		return []func(*policy.Policy){terms("PROJECT", values...)}
	}
	play(t, []scene{
		{what: "known holds custom", with: pattern("PRACTICE", "PR-[0-9]{6}"), known: []value{other("TICKET", "f PR-123456 bis")},
			text: "f PR-123456 bis", wants: []want{labelled("TICKET", "f PR-123456 bis")}},
		{what: "custom holds known", with: pattern("PRACTICE", "PR-[0-9]{6}"), known: []value{other("TICKET", "123456")},
			text: "PR-123456", wants: []want{labelled("PRACTICE", "PR-123456")}},
		{what: "known holds a term", with: term("zefiro"), known: []value{other("TICKET", "Zz zefiro nord")},
			text: "Zz zefiro nord", wants: []want{labelled("TICKET", "Zz zefiro nord")}},
		{what: "term holds a known name", with: term("Progetto Rossi"), known: []value{key("name", "rossi")},
			text: "il Progetto Rossi", wants: []want{labelled("PROJECT", "Progetto Rossi")}},
		{what: "known holds recognized", kinds: named, known: []value{key("address", "via mazzini 4")},
			marks: []marked{person("Mazzini")}, text: "in via Mazzini 4", wants: []want{address("via Mazzini 4")}},
		{what: "recognized holds a known name", kinds: named, known: []value{key("name", "roma")},
			marks: []marked{street("via Roma 12")}, text: "in via Roma 12", wants: []want{address("via Roma 12")}},
		{what: "recognized holds a known value", kinds: named, known: []value{key("address", "via roma 3")},
			marks: []marked{street("Via Roma 3, 20100 Milano")}, text: "in Via Roma 3, 20100 Milano ora",
			wants: []want{address("Via Roma 3"), remainder(address("20100 Milano"))}},
		{what: "recognized holds a known value in its middle", kinds: named, known: []value{other("TICKET", "B-2")},
			marks: []marked{street("via Alfa B-2 interno 7")}, text: "in via Alfa B-2 interno 7",
			wants: []want{remainder(address("via Alfa")), labelled("TICKET", "B-2"), remainder(address("interno 7"))}},
		{what: "recognized holds a known e-mail", kinds: sixKinds, known: []value{key("email", "ada@example.com")},
			marks: []marked{of("email", "d'ada@example.com")}, text: "d'ada@example.com",
			wants: []want{remainder(email("d")), email("ada@example.com")}},
		// The known value keeps its own span and its token; a sign around it is no value and stays.
		{what: "recognized is a known e-mail with signs around it", kinds: sixKinds,
			known: []value{key("email", "ada@example.com")}, marks: []marked{of("email", "<ada@example.com>")},
			text: "x <ada@example.com>", wants: []want{email("ada@example.com")}},
		{what: "what is recognized is a known value with signs around it", kinds: sixKinds,
			known: []value{key("phone", "012345678")}, marks: []marked{of("phone", "(0)12-345.678")}, text: "al (0)12-345.678",
			wants: []want{number("0)12-345.678")}},
		{what: "a known value of another kind with signs around it", kinds: sixKinds, known: []value{other("TICKET", "B-2")},
			marks: []marked{of("phone", "(B-2)")}, text: "(B-2)", wants: []want{labelled("TICKET", "B-2")}},
		{what: "custom holds recognized", kinds: named, with: pattern("CASE", "caso Zzyzx [0-9]{3}"),
			marks: []marked{person("Zzyzx")}, text: "caso Zzyzx 123", wants: []want{labelled("CASE", "caso Zzyzx 123")}},
		{what: "recognized holds custom", kinds: named, with: pattern("TICKET", "Roma"),
			marks: []marked{street("via Roma 12")}, text: "in via Roma 12", wants: []want{address("via Roma 12")}},
		{what: "term holds recognized", kinds: named, with: term("caso Zzyzx"), marks: []marked{person("Zzyzx")},
			text: "caso Zzyzx", wants: []want{labelled("PROJECT", "caso Zzyzx")}},
		{what: "recognized holds a term", kinds: named, with: term("Roma"), marks: []marked{street("via Roma 12")},
			text: "in via Roma 12", wants: []want{address("via Roma 12")}},
		{what: "custom holds a term", with: []func(*policy.Policy){custom("PRACTICE", "PR-[0-9]{6}"), terms("PROJECT", "123456")},
			text: "PR-123456", wants: []want{labelled("PRACTICE", "PR-123456")}},
		{what: "term holds custom", with: []func(*policy.Policy){custom("PRACTICE", "PR-[0-9]{6}"), terms("PROJECT", "Zz PR-123456")},
			text: "Zz PR-123456", wants: []want{labelled("PROJECT", "Zz PR-123456")}},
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
		{what: "a custom and a finding", kinds: sixKinds, with: []func(*policy.Policy){custom("ROOM", "1234567 sala [0-9]")},
			marks: []marked{of("phone", phone)}, text: phone + " sala 4",
			wants: []want{remainder(number("347")), labelled("ROOM", "1234567 sala 4")}},
		{what: "two terms of one length", with: []func(*policy.Policy){terms("BBB", "due tre"), terms("AAA", "uno due")},
			text:  "uno due tre",
			wants: []want{remainder(labelled("AAA", "uno")), labelled("BBB", "due tre")}},
	})
}

// TestStagesWords is T-1984: what a stage finds is extended to the ends of the words it touches.
func TestStagesWords(t *testing.T) {
	play(t, []scene{
		{what: "custom inside a word", with: []func(*policy.Policy){custom("TICKET", "AB[0-9]{3}")},
			text: "xAB123y fine", wants: []want{labelled("TICKET", "xAB123y")}},
		{what: "a match inside a word of letters and digits", with: []func(*policy.Policy){custom("TICKET", "[0-9]{6}")},
			text: "al AB123456cd ora", wants: []want{labelled("TICKET", "AB123456cd")}},
		{what: "a term inside a word is none", with: []func(*policy.Policy){terms("PROJECT", "aurora")},
			text: "aurorale e Zzaurora"},
		{what: "never over a leaf", with: []func(*policy.Policy){custom("TICKET", "AB[0-9]{3}"), terms("PROJECT", "uno due")},
			text: `["uno","due","AB","123"]`},
		{what: "a number is taken whole", with: []func(*policy.Policy){custom("TICKET", "9[0-9]{4}")},
			text:  `{"n":91234.5}`,
			wants: []want{{part: "91234.5", kind: "other", label: "TICKET", asNumber: true}}},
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

// TestStagesReport: the findings are counted by their stage.
func TestStagesReport(t *testing.T) {
	r := ruled(t, append(slices.Clone(sixKinds), named...), custom("PRACTICE", "PR-[0-9]{6}"), terms("PROJECT", "zefiro"))
	v := holding(other("TICKET", "X-77"))
	_, _, report := under(t, r, v, "X-77, PR-123456, zefiro, Zzyzx <NAME_1>", []marked{person("Zzyzx")})
	for stage, n := range map[string]int{"known": 1, "custom": 1, "term": 1, "recognizer": 1} {
		if report.Stages[stage] != n {
			t.Errorf("stage %s: %d findings, want %d", stage, report.Stages[stage], n)
		}
	}
}

// TestScannedOnce: what Scan gave is used again on another state of the scope and is not changed.
func TestScannedOnce(t *testing.T) {
	r := ruled(t, nil, custom("PRACTICE", "PR-[0-9]{6}"), terms("PROJECT", "zefiro"), allowed("PR-000000"))
	p := &detect.Pipeline{}
	vs := views(t, "Zefiro PR-123456 PR-000000")
	scanned := scan(t, p, vs, r)
	first, _, _ := p.Find(vs, detect.Spans{}, scanned, newVault().state.Known(), near)
	second, _, _ := p.Find(vs, detect.Spans{}, scanned, holding(other("TICKET", "Zefiro PR-123456")).state.Known(), near)
	third, _, _ := p.Find(vs, detect.Spans{}, scanned, newVault().state.Known(), near)
	expect(t, "first", vs[0], first[0], labelled("PROJECT", "Zefiro"), labelled("PRACTICE", "PR-123456"))
	expect(t, "a changed scope", vs[0], second[0], labelled("TICKET", "Zefiro PR-123456"))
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
	_, got, _ = under(t, ruled(t, nil, terms("TICKET", "12,5")), newVault(), `[12.5]`, nil)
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
		{scene{what: "recognized", kinds: sixKinds, with: with("info@example.com"),
			marks: []marked{of("email", "info@example.com")}, text: "a info@example.com"}, 1},
		{scene{what: "custom", with: append(with("PR-000001"), custom("PRACTICE", "PR-[0-9]{6}")), text: "PR-000001 e PR-000002",
			wants: []want{labelled("PRACTICE", "PR-000002")}}, 1},
		{scene{what: "term", with: append(with("zefiro"), terms("PROJECT", "zefiro", "boreale")), text: "Zefiro e boreale",
			wants: []want{labelled("PROJECT", "boreale")}}, 1},
		{scene{what: "a person of the recognizer is one value", kinds: named, with: with("Mario Rossi"),
			marks: []marked{person("Mario Rossi")}, text: "sono Mario Rossi"}, 1},
		{scene{what: "one value found by three stages", kinds: sixKinds, with: append(with(phone), terms("CALL", phone)),
			known: []value{key("phone", "3471234567")}, marks: []marked{of("phone", phone)}, text: phone}, 1},
		{scene{what: "an address of the recognizer", kinds: named, with: with("via Roma 1, 70121 Bari"),
			marks: []marked{street("via Roma 1 70121 Bari")}, text: "in via Roma 1 70121 Bari"}, 1},
		{scene{what: "a run that holds more than the allowed word", kinds: named, with: with("Rossi"),
			marks: []marked{person("Mario Rossi")}, text: "sono Mario Rossi", wants: []want{name("Mario"), name("Rossi")}}, 0},
		{scene{what: "another run", with: with("Rossi"), known: []value{key("name", "rossi"), key("name", "mario")},
			text: "vedi Rossi, Mario", wants: []want{name("Mario")}}, 1},
		{scene{what: "a finding that holds the occurrence", with: with("via Roma"),
			known: []value{key("address", "via roma 12")}, text: "in via Roma 12", wants: []want{address("via Roma 12")}}, 0},
		{scene{what: "a finding that holds an allowed known value is whole", kinds: named, with: with("via Roma 3"),
			known: []value{key("address", "via roma 3")}, marks: []marked{street("via Roma 3, Bari")}, text: "in via Roma 3, Bari",
			wants: []want{address("via Roma 3, Bari")}}, 0},
		{scene{what: "a finding that overlaps an earlier allowed one is whole", with: append(with("Studio Zefiro"),
			terms("PROJECT", "Zefiro Nord")), known: []value{other("TICKET", "Studio Zefiro")}, text: "Studio Zefiro Nord",
			wants: []want{labelled("PROJECT", "Zefiro Nord")}}, 0},
		{scene{what: "a finding that overlaps a later allowed one is whole", with: append(with("Studio Zefiro"),
			terms("PROJECT", "Studio Zefiro")), known: []value{other("TICKET", "Zefiro Nord Est")}, text: "Studio Zefiro Nord Est",
			wants: []want{labelled("TICKET", "Zefiro Nord Est")}}, 0},
		{scene{what: "what an overlap left is never left", kinds: named, with: append(with("via Roma"), terms("PROJECT", "12 Alfa")),
			marks: []marked{street("via Roma 12")}, text: "in via Roma 12 Alfa",
			wants: []want{remainder(address("via Roma")), labelled("PROJECT", "12 Alfa")}}, 0},
		{scene{what: "what a leaf cut is never left", kinds: named, with: with("via Roma", "12"),
			marks: []marked{street(`via Roma","12`)}, text: `["via Roma","12"]`,
			wants: []want{remainder(address("via Roma")), remainder(address("12"))}}, 0},
		{scene{what: "a part of a number", with: append(with("91234"), custom("TICKET", "9[0-9]{4}")), text: `[91234.5]`,
			wants: []want{{part: "91234.5", kind: "other", label: "TICKET", asNumber: true}}}, 0},
		{scene{what: "a token stays a token", with: with("<NAME_1>"), text: "<NAME_1>",
			wants: []want{{part: "<NAME_1>", kind: "text"}}}, 0},

		// A value is left as the list writes it, whatever its kind: another writing of it is replaced.
		{scene{what: "a phone written another way", kinds: sixKinds, with: with("+39 347 123 4567"),
			marks: []marked{of("phone", "347.123.4567")}, text: "al 347.123.4567", wants: []want{number("347.123.4567")}}, 0},
		{scene{what: "a phone as written", kinds: sixKinds, with: with("347.123.4567"),
			marks: []marked{of("phone", "347.123.4567")}, text: "al 347.123.4567"}, 1},
		{scene{what: "e-mail whatever its capitals", kinds: sixKinds, with: with(" Info@Example.COM"),
			marks: []marked{of("email", "info@example.com")}, text: "info@example.com"}, 1},
		{scene{what: "a name", with: with("D'Angelo"), known: []value{key("name", "d'angelo")},
			text: "sig. D\u2019Angelo", wants: []want{name("D\u2019Angelo")}}, 0},
		{scene{what: "a labelled value", with: append(with("AB1234567"), custom("TICKET", "AB [0-9]{7}")),
			text: "AB 1234567", wants: []want{labelled("TICKET", "AB 1234567")}}, 0},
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
		{what: "leaves and keys", with: []func(*policy.Policy){custom("TICKET", `^Z-[0-9]{3}$`)},
			text: `{"Z-111":"Z-222","b":"x Z-333"}`, wants: []want{labelled("TICKET", "Z-111"), labelled("TICKET", "Z-222")}},
		{what: "a number", with: []func(*policy.Policy){custom("TICKET", "7[0-9]{5}")}, text: `{"n":712345}`,
			wants: []want{{part: "712345", kind: "other", label: "TICKET", asNumber: true}}},
	})
}

// TestStagesLongValues: what the expressions and terms find is no longer than a value may be.
func TestStagesLongValues(t *testing.T) {
	r := ruled(t, nil, custom("PRACTICE", "PR-[0-9]{6}"), terms("PROJECT", "zefiro nord"))
	for i, c := range []struct {
		text  string
		wants []want
	}{
		{"zefiro" + strings.Repeat(" ", 300) + "nord", nil},
		{"zefiro" + strings.Repeat(" ", 200) + "nord", []want{labelled("PROJECT", "zefiro"+strings.Repeat(" ", 200)+"nord")}},
		{strings.Repeat("a", 400) + "PR-123456", []want{labelled("PRACTICE", "PR-123456")}},
		{strings.Repeat("a", 100) + "PR-123456", []want{labelled("PRACTICE", strings.Repeat("a", 100)+"PR-123456")}},
		{strings.Repeat("PR-123456x", 3000), nil},
	} {
		v := newVault()
		view, got, _ := under(t, r, v, c.text, nil)
		for _, f := range got {
			if f.End-f.Start > 256 {
				t.Errorf("case %d: a finding of %d bytes", i, f.End-f.Start)
			}
		}
		if i != 4 { // there every match is inside one long word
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
	knownValues := []value{key("name", "zzyzx"), key("name", "qwrt"), other("TICKET", "zefiro nord"),
		other("TICKET", "123456 via"), key("phone", "3471234567"), key("address", "via roma")}
	expressions := custom("PRACTICE", "PR-[0-9]{6}", "NORD", "nord.(via|Roma|12)", "PAIR", "[0-9]{2}.PR-")
	listed := terms("PROJECT", "nord via", "via Roma 12", "1234567", "Qwrt zefiro", "12 zefiro")
	marks := []marked{street("via Roma 12"), person("Zzyzx Qwrt"), of("phone", phone), of("email", mail),
		of("email", "a@example.com")}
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
