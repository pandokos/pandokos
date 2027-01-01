package detect_test

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// protectUnder runs a call of one text under a policy and gives the protected text, and the text restored from it.
func protectUnder(t *testing.T, d detect.Analyzer, r *policy.Compiled, v *vault, text string) (string, string) {
	t.Helper()
	found, vs, _ := call(t, d, r, v, text)
	repl, plan, _, err := v.state.Protect([]scope.Text{{View: vs[0]}}, found)
	if err != nil {
		t.Fatal(err)
	}
	out, err := vs[0].Rewrite(repl[0])
	if err != nil {
		t.Fatal(err)
	}
	shown := maps.Clone(v.shown)
	for _, e := range plan.Entries {
		shown[scope.Ref{Kind: e.Kind, Label: e.Label, Number: e.Number}] = scope.Shown{Text: e.Shown, AsNumber: e.AsNumber}
	}
	return out, restore(t, out, shown)
}

// decodedBack is what is restored, when not the text: a value that the text writes with escapes comes back decoded.
var decodedBack = map[string]string{"a term the text writes with escapes": `{"m":"Nettuno"}`}

type escaped struct {
	what  string
	text  string
	clear []string // nothing of these may be left
	kept  []string // what stays of the text
}

func run(t *testing.T, d detect.Analyzer, r *policy.Compiled, mode canon.Mode, cases []escaped) {
	t.Helper()
	for _, c := range cases {
		v := newVault()
		v.state.Options.Restore = mode
		out, back := protectUnder(t, d, r, v, c.text)
		for _, s := range c.clear {
			if strings.Contains(out, s) {
				t.Errorf("%s: a value is left in clear: %s", c.what, out)
			}
		}
		for _, s := range c.kept {
			if !strings.Contains(out, s) {
				t.Errorf("%s: %q is not in %s", c.what, s, out)
			}
		}
		if want := cmp.Or(decodedBack[c.what], c.text); back != want {
			t.Errorf("%s: restored %q from %q", c.what, back, out)
		}
	}
}

// TestEveryReading: what a policy finds is searched in every reading of a text with backslashes, as known values are.
func TestEveryReading(t *testing.T) {
	d := marking()
	r := ruled(t, nil, custom("TICKET", "nx-[0-9]{4}"), terms("PROJECT", "nettuno", "Rocca"))
	run(t, d, r, canon.Exact, []escaped{
		{"a custom value", `u\nx-1234 ok`, []string{"1234", "x-"}, []string{`u\<TICKET_`, " ok"}},
		{"a term", `c:\nettuno\rocca`, []string{"ettuno", "occa"}, []string{`c:\<PROJECT_`, `\<PROJECT_`}},
		{"a term after an escape", `riga\nRocca`, []string{"occa"}, []string{`riga\n<PROJECT_`}},
		{"escaped twice", `log={\"m\":\"riga\\nRocca ` + `nx-1234\"}`, []string{"occa", "1234"}, []string{`riga\\n<PROJECT_`}},
		{"a string of a document", `{"m":"riga\\nRocca","u":"c:\\nettuno"}`, []string{"occa", "ettuno"},
			[]string{`riga\\n<PROJECT_`, `c:\\<PROJECT_`}},
		{"a term the text writes with escapes", `{"m":"\\u004eettuno"}`, []string{"ettuno"}, nil},
	})

	// The allow list is looked for in every reading too, and leaves a whole value or nothing.
	r = ruled(t, nil, terms("PROJECT", "nettuno", "Rocca"), allowed("nettuno", "Rocca"))
	run(t, d, r, canon.Exact, []escaped{
		{"allowed as written", `c:\nettuno`, nil, []string{`c:\nettuno`}},
		{"allowed after an escape", `riga\nRocca`, nil, []string{`riga\nRocca`}},
		{"allowed once more decoded", `{"m":"riga\\nRocca"}`, nil, []string{`riga\\nRocca`}},
	})
}

// recorded is a recognizer that marks these. fail refuses the requests after the first.
func recorded(fail bool, marks ...marked) (*double, func() [][]string) {
	d := marking(marks...)
	if fail {
		d.fail = func(n int) error {
			if n > 1 {
				return recognizer.ErrUnavailable
			}
			return nil
		}
	}
	return d, func() (out [][]string) {
		for _, q := range d.asked() {
			out = append(out, q.Texts)
		}
		return out
	}
}

// TestEscapeAsWritten: a name the scope does not know, after a backslash, is found whole by the recognizer too, and
// an escape before a name is not taken into it.
func TestEscapeAsWritten(t *testing.T) {
	r := ruled(t, named)
	for _, c := range []struct {
		escaped
		marks []marked
	}{
		// A small letter after the escape may be the second of a word: the word as written is taken whole.
		{escaped{"a path", `c:\users\roberto`, []string{"oberto"}, []string{`c:\users\<`}},
			[]marked{person("roberto"), person("oberto")}},
		{escaped{"an account", `utente corp\nicola, 4`, []string{"icola"}, []string{`corp\<`, ", 4"}},
			[]marked{person("nicola")}},
		{escaped{"a new line", `riga\nMario Rossi`, []string{"Mario", "Rossi"}, []string{`riga\n<`}},
			[]marked{person("nMario Rossi"), person("Mario Rossi")}},
		{escaped{"a tab", `nome:\tMario`, []string{"Mario"}, []string{`nome:\t<`}},
			[]marked{person("tMario"), person("Mario")}},
		{escaped{"both", `da riga\nMario per corp\nicola`, []string{"Mario", "icola"}, []string{`riga\n<`, `corp\<`}},
			[]marked{person("nMario"), person("Mario"), person("nicola")}},
	} {
		for _, mode := range []canon.Mode{canon.Exact, canon.Normalized} {
			d, requests := recorded(false, c.marks...)
			v := newVault()
			v.state.Options.Restore = mode
			out, back := protectUnder(t, d, r, v, c.text)
			for _, s := range c.clear {
				if strings.Contains(out, s) {
					t.Errorf("%s: a value is left in clear: %s", c.what, out)
				}
			}
			for _, s := range c.kept {
				if !strings.Contains(out, s) {
					t.Errorf("%s: %q is not in %s", c.what, s, out)
				}
			}
			// A scope that restores normalized gives a name as its entry has it.
			if back != c.text && (mode == canon.Exact || !strings.EqualFold(back, c.text)) {
				t.Errorf("%s: restored %q from %q", c.what, back, out)
			}
			got := requests()
			if len(got) != 2 || len(got[1]) != 1 || got[1][0] != c.text {
				t.Errorf("%s: %d requests; want a second one with the text as written", c.what, len(got))
			}
		}
	}

	// The second request holds the texts with such an escape alone, and is made only for them.
	d, requests := recorded(false)
	p := &detect.Pipeline{Recognizer: d}
	request := detect.Request{Kinds: named}
	vs := views(t, "uno", `due\ntre`, `quattro\n cinque`, `sei\\nsette`, `{"m":"otto\nnove"}`, `dieci\/undici`)
	if _, err := p.Recognize(context.Background(), "all", vs, request); err != nil {
		t.Fatal(err)
	}
	if got := requests(); len(got) != 3 || len(got[0]) != len(vs) || len(got[1]) != 1 || got[1][0] != `due\ntre` ||
		len(got[2]) != 1 || got[2][0] != "sei\nsette" {
		t.Errorf("requests: %q", got)
	}
	d, requests = recorded(false)
	p.Recognizer = d
	if _, err := p.Recognize(context.Background(), "all", views(t, "uno", `sei\\ sette`, `quattro\n cinque`), request); err != nil {
		t.Fatal(err)
	}
	if got := requests(); len(got) != 1 {
		t.Errorf("%d requests without an escape before a letter, want 1", len(got))
	}
	// A second request that is not answered refuses the call.
	d, _ = recorded(true)
	p.Recognizer = d
	_, err := p.Recognize(context.Background(), "all", views(t, `corp\nicola`), request)
	var refused *detect.Error
	if !errors.As(err, &refused) || refused.Code != "recognizer_unavailable" ||
		refused.Outcome == recognizer.Outcome(nil) {
		t.Errorf("a failed second request: %v", err)
	}
}

// TestPolicyReadingsInAnyText: as TestBothReadingsInAnyText, with the values of a policy besides those of a scope.
// Every value that stands on the boundaries of words in either reading is replaced, and restoring gives the text.
func TestPolicyReadingsInAnyText(t *testing.T) {
	declaredValues := []string{"Nicola", "Ferrari"}
	ofPolicy := []string{"nettuno", "Rocca", "nx-1234"}
	values := append(append([]string{}, declaredValues...), ofPolicy...)
	pieces := append([]string{`\`, `\\`, `\n`, `\r`, `\t`, `\b`, `\f`, `\/`, `\"`, `\u`, "n", "r", "t",
		"u", "a", "x", "4", " ", " ", ".", "-", ":", "@"}, values...)
	r := ruled(t, nil, custom("TICKET", "nx-[0-9]{4}"), terms("PROJECT", "nettuno", "Rocca"))
	p := &detect.Pipeline{}
	rnd := rand.New(rand.NewPCG(16, 3))
	for i := range 20000 {
		var b strings.Builder
		for range 1 + rnd.IntN(8) {
			b.WriteString(pieces[rnd.IntN(len(pieces))])
		}
		text := b.String()
		mode := []canon.Mode{canon.Exact, canon.Normalized}[i%2]
		v := declared(t, mode)
		vs := views(t, text)
		found, vs, _ := p.Find(vs, detect.Spans{}, scan(t, p, vs, r), v.state.Known(), near)
		covered := make([]bool, len(text))
		holds := false // a value holds an escape, which is then given back decoded
		for _, f := range found[0] {
			from, to := vs[0].Place(f.Start, f.End)
			holds = holds || vs[0].Text()[f.Start:f.End] != text[from:to]
			for at := from; at < to; at++ {
				covered[at] = true
			}
		}
		for _, reading := range []jsontext.View{jsontext.Literal(text), jsontext.Reading(text)} {
			s := reading.Text()
			for _, value := range values {
				for at := 0; ; at++ {
					j := strings.Index(s[at:], value)
					if j < 0 {
						break
					}
					at += j
					if canon.Joined(s, at, false) || canon.Joined(s, at+len(value), false) {
						continue
					}
					from, to := reading.Place(at, at+len(value))
					for k := from + 1; k < to; k++ {
						if !covered[k] && strings.ContainsRune("aceilmnoprstux@1234567", rune(text[k])) {
							t.Fatalf("text %d %q: the value %q at %d is not replaced", i, text, value, from)
						}
					}
				}
			}
		}
		// A declared value gets no new entry, however the text writes it.
		_, plan, _, err := v.state.Protect([]scope.Text{{View: vs[0]}}, found)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range plan.Entries {
			if slices.ContainsFunc(declaredValues, func(d string) bool { return strings.EqualFold(d, e.Shown) }) {
				t.Fatalf("text %d %q: a new entry for a declared value", i, text)
			}
		}
		out, back := protectUnder(t, marking(), r, v, text)
		// A scope that restores normalized gives a value as its entry has it.
		if mode == canon.Exact && back != text && (!holds || jsontext.Unescape(back) != jsontext.Unescape(text)) {
			t.Fatalf("text %d %q: protected %q restores as %q", i, text, out, back)
		}
	}
}

// TestBackslashesCostUnderAPolicy: the other readings keep the cost in proportion to the length.
func TestBackslashesCostUnderAPolicy(t *testing.T) {
	r := ruled(t, append(append([]canon.Kind{}, sixKinds...), named...), custom("TICKET", "nx-[0-9]{4}"),
		terms("PROJECT", "nettuno"), allowed("Rocca"))
	d, _ := recorded(false, person("nicola"))
	text := strings.Repeat(`c:\nettuno\nicola\x \\srv\nx-1234 `, 1700) // 57,800 characters
	start := time.Now()
	out, back := protectUnder(t, d, r, declared(t, canon.Exact), text)
	if took := time.Since(start); took > 30*time.Second {
		t.Fatalf("took %v", took)
	}
	for _, s := range []string{"ettuno", "1234", "icola"} {
		if i := strings.Index(out, s); i >= 0 {
			t.Fatalf("%q is left in clear: %s", s, out[max(0, i-40):min(len(out), i+40)])
		}
	}
	if back != text {
		t.Error("the text does not restore")
	}
}

// holdingPerson is a scope where one person was registered.
func holdingPerson(t *testing.T, mode canon.Mode, person scope.Person) *vault {
	t.Helper()
	v := newVault()
	v.state.Options.Restore = mode
	plan, _, err := v.state.Register([]scope.Person{person})
	if err != nil {
		t.Fatal(err)
	}
	v.apply(plan)
	return v
}

// TestKnownWinsAfterAnEscape: where the decoded reading has a value that the scope holds right after the letter of
// an escape, and what the text as written has is that letter and the value, the value keeps its token.
func TestKnownWinsAfterAnEscape(t *testing.T) {
	r := ruled(t, append(append([]canon.Kind{}, sixKinds...), named...), custom("TICKET", "nx-[0-9]{4}"))
	held := scope.Person{ID: "one", Names: []scope.Name{{Given: "Mario", Family: "Rossi"}}, Emails: []string{"mario@example.com"},
		Others: []scope.Value{{Label: "REF", Text: "x-1234"}}}
	for _, c := range []struct {
		what, text, want string
		marks            []marked
	}{
		{"an address", `riga\nmario@example.com`, `riga\n<EMAIL_1>`,
			[]marked{of("email", "nmario@example.com"), of("email", "mario@example.com")}},
		{"an address of a document", `{"log":"riga\\nmario@example.com"}`, `riga\\n<EMAIL_1>`,
			[]marked{of("email", "nmario@example.com"), of("email", "mario@example.com")}},
		{"a custom pattern", `u\nx-1234`, `u\n<REF_1>`, nil},
		{"a custom pattern of a document", `{"m":"u\\nx-1234"}`, `u\\n<REF_1>`, nil},
		{"the recognizer", `riga\nMario, 4`, `riga\n<NAME_`, []marked{person("nMario")}},
		{"the recognizer in a document", `{"m":"riga\\nMario, 4"}`, `riga\\n<NAME_`, []marked{person("nMario")}},
	} {
		for _, mode := range []canon.Mode{canon.Exact, canon.Normalized} {
			d, _ := recorded(false, c.marks...)
			v := holdingPerson(t, mode, held)
			out, back := protectUnder(t, d, r, v, c.text)
			if !strings.Contains(out, c.want) {
				t.Errorf("%s, mode %d: protected as %s", c.what, mode, out)
			}
			if back != c.text {
				t.Errorf("%s, mode %d: restored %q", c.what, mode, back)
			}
		}
	}
	// What the scope does not hold is taken with the letter, as either reading may be right.
	d := marking(of("email", "nada@example.com"), of("email", "ada@example.com"))
	out, _ := protectUnder(t, d, r, holdingPerson(t, canon.Exact, held), `riga\nada@example.com`)
	if !strings.HasPrefix(out, `riga\<EMAIL_`) {
		t.Errorf("an unknown address: %s", out)
	}
}

// TestEscapeInDocuments: a string that once decoded still has an escape directly before a letter is read by the
// recognizer once more decoded too.
func TestEscapeInDocuments(t *testing.T) {
	r := ruled(t, named)
	for _, c := range []struct {
		what, text, again, kept string
		clear                   []string
		marks                   []marked
	}{
		{"a new line", `{"m":"riga\\nMario Rossi"}`, "{\"m\":\"riga\nMario Rossi\"}", `riga\\n<`,
			[]string{"Mario", "Rossi"}, []marked{person("nMario Rossi"), person("Mario Rossi")}},
		{"a path", `{"p":"c:\\users\\roberto"}`, "{\"p\":\"c:\\users\roberto\"}", `c:\\users\\<`, []string{"oberto"}, []marked{person("roberto"), person("oberto")}},
		{"an account", `{"u":"corp\\nicola"}`, "{\"u\":\"corp\nicola\"}", `corp\\<`, []string{"icola"},
			[]marked{person("nicola")}},
		{"escaped twice", `log={\"m\":\"riga\\nMario, 4\"}`, "log={\"m\":\"riga\nMario, 4\"}", `riga\\n<`,
			[]string{"Mario"}, []marked{person("nMario"), person("Mario")}},
		{"only the other reading", `{"m":"a\\tZzyzx, 4"}`, "{\"m\":\"a\tZzyzx, 4\"}", `a\\t<`, []string{"Zzyzx"},
			[]marked{person("Zzyzx")}},
	} {
		for _, mode := range []canon.Mode{canon.Exact, canon.Normalized} {
			d, requests := recorded(false, c.marks...)
			v := newVault()
			v.state.Options.Restore = mode
			out, _ := protectUnder(t, d, r, v, c.text)
			for _, s := range c.clear {
				if strings.Contains(out, s) {
					t.Errorf("%s: a value is left in clear: %s", c.what, out)
				}
			}
			if !strings.Contains(out, c.kept) {
				t.Errorf("%s: %q is not in %s", c.what, c.kept, out)
			}
			got := requests()
			if last := got[len(got)-1]; len(got) < 2 || len(last) != 1 || last[0] != c.again {
				t.Errorf("%s: requests %q", c.what, got)
			}
		}
	}
}

// TestScanWorkBound: the expressions of a policy run over at most MaxWork instructions times characters, those of
// every reading counted; a call over it is refused.
func TestScanWorkBound(t *testing.T) {
	if detect.MaxWork != policy.MaxPolicyInstructions*90000 {
		t.Fatalf("MaxWork is %d", detect.MaxWork)
	}
	p := &detect.Pipeline{}
	r := slowest(t)
	// Three readings: as written, decoded and once more decoded.
	three := func(n int) string { return strings.Repeat("a", n) + `\\n` }
	for _, c := range []struct {
		what    string
		text    string
		refused bool
	}{
		{"one reading, the most characters of a call", strings.Repeat("a", 60000), false},
		{"three readings within the bound", three(detect.MaxWork/r.Instructions/3 - 10), false},
		{"three readings over it", three(detect.MaxWork/r.Instructions/3 + 10), true},
		{"a string of a document, twice over", `{"m":"` + strings.Repeat("a", 50000) + `\\n"}`, true},
	} {
		_, err := p.Scan(views(t, c.text), r)
		if c.refused != errors.Is(err, detect.ErrTooMuch) || !c.refused && err != nil {
			t.Errorf("%s: %v", c.what, err)
		}
	}
	// With no expression there is nothing to bound, and a small policy is never refused.
	for _, r := range []*policy.Compiled{ruled(t, sixKinds), ruled(t, sixKinds, custom("TICKET", "nx-[0-9]{4}"))} {
		if _, err := p.Scan(views(t, three(59000)), r); err != nil {
			t.Errorf("%d instructions: %v", r.Instructions, err)
		}
	}
}
