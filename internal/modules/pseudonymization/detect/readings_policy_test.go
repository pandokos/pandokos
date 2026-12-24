package detect_test

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/pattern"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// protectUnder runs a call of one text under a policy and gives the protected text, and the text restored from it.
func protectUnder(t *testing.T, p *detect.Pipeline, r *policy.Compiled, v *vault, text string) (string, string) {
	t.Helper()
	vs := views(t, text)
	mode := detect.ModeKnown
	if p.Recognizer != nil && r.Names {
		mode = "all"
	}
	spans, err := p.Recognize(context.Background(), mode, vs)
	if err != nil {
		t.Fatal(err)
	}
	found, vs, _ := p.Find(vs, spans, scan(t, p, vs, r), v.state.Known(), near)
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

func run(t *testing.T, p *detect.Pipeline, r *policy.Compiled, mode canon.Mode, cases []escaped) {
	t.Helper()
	for _, c := range cases {
		v := newVault()
		v.state.Options.Restore = mode
		out, back := protectUnder(t, p, r, v, c.text)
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
	p := &detect.Pipeline{Lists: names.Load()}
	r := ruled(t, sixKinds, custom("CODE", "nx-[0-9]{4}"), terms("PROJECT", "nettuno", "Rocca"))
	run(t, p, r, canon.Exact, []escaped{
		{"an address after a backslash", `from:\nicola.ferrari@example.com`, []string{"icola", "errari", "example"},
			[]string{`from:\<EMAIL_`}},
		{"an address after a new line", `riga\nmario.rossi@example.com`, []string{"ario", "ossi", "example"}, []string{`riga\`}},
		{"a custom value", `u\nx-1234 ok`, []string{"1234", "x-"}, []string{`u\<CODE_`, " ok"}},
		{"a term", `c:\nettuno\rocca`, []string{"ettuno", "occa"}, []string{`c:\<PROJECT_`, `\<PROJECT_`}},
		{"a term after an escape", `riga\nRocca`, []string{"occa"}, []string{`riga\n<PROJECT_`}},
		{"escaped twice", `log={\"m\":\"riga\\nRocca ` + `nx-1234\"}`, []string{"occa", "1234"}, []string{`riga\\n<PROJECT_`}},
		{"a string of a document", `{"m":"riga\\nRocca","u":"c:\\nettuno"}`, []string{"occa", "ettuno"},
			[]string{`riga\\n<PROJECT_`, `c:\\<PROJECT_`}},
		{"a term the text writes with escapes", `{"m":"\\u004eettuno"}`, []string{"ettuno"}, nil},
	})

	// The allow list is looked for in every reading too, and leaves a whole value or nothing.
	r = ruled(t, sixKinds, terms("PROJECT", "nettuno", "Rocca"), allowed("nettuno", "Rocca", "nicola.ferrari@example.com"))
	run(t, p, r, canon.Exact, []escaped{
		{"allowed as written", `c:\nettuno`, nil, []string{`c:\nettuno`}},
		{"allowed after an escape", `riga\nRocca`, nil, []string{`riga\nRocca`}},
		{"an allowed address", `from:\nicola.ferrari@example.com`, nil, []string{`from:\nicola.ferrari@example.com`}},
		{"allowed once more decoded", `{"m":"riga\\nRocca"}`, nil, []string{`riga\\nRocca`}},
	})
	r = ruled(t, sixKinds, allowed("icola.ferrari@example.com"))
	run(t, p, r, canon.Exact, []escaped{
		{"a part is not uncovered", `from:\nicola.ferrari@example.com`, []string{"icola", "errari"}, []string{`from:\<EMAIL_`}},
	})
}

// recorded is a fake that marks every place of a part, and keeps the texts of every request. fail refuses the
// requests after the first.
func recorded(t *testing.T, fail bool, marks ...marked) (*detect.Pipeline, func() [][]string) {
	t.Helper()
	var mu sync.Mutex
	var requests [][]string
	f := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		var request struct{ Texts []string }
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &request); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		requests = append(requests, request.Texts)
		n := len(requests)
		mu.Unlock()
		if fail && n > 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		var results []any
		for _, text := range request.Texts {
			spans := []any{}
			taken := 0 // the answer of a recognizer has no spans that overlap: the first mark wins
			for _, m := range marks {
				for at := 0; ; {
					i := strings.Index(text[at:], m.part)
					if i < 0 {
						break
					}
					if at+i < taken {
						at += i + len(m.part)
						continue
					}
					taken = at + i + len(m.part)
					start := utf8.RuneCountInString(text[:at+i])
					spans = append(spans, map[string]any{"start": start, "end": start + utf8.RuneCountInString(m.part),
						"kind": m.kind, "score": m.score})
					at += i + len(m.part)
				}
			}
			results = append(results, map[string]any{"spans": spans})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"model": map[string]string{"name": "test-model", "digest": digest},
			"results": results})
	})
	p := &detect.Pipeline{Recognizer: client(t, f.URL, nil), Lists: names.Load()}
	return p, func() [][]string {
		mu.Lock()
		defer mu.Unlock()
		return requests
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
		// The lists know oberto too: the word as written is a name and is taken whole, with no span of the recognizer.
		{escaped{"a path", `c:\users\roberto`, []string{"oberto"}, []string{`c:\users\<`}}, nil},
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
			p, requests := recorded(t, false, c.marks...)
			v := newVault()
			v.state.Options.Restore = mode
			out, back := protectUnder(t, p, r, v, c.text)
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
	p, requests := recorded(t, false)
	vs := views(t, "uno", `due\ntre`, `quattro\n cinque`, `sei\\nsette`, `{"m":"otto\nnove"}`, `dieci\/undici`)
	if _, err := p.Recognize(context.Background(), "all", vs); err != nil {
		t.Fatal(err)
	}
	if got := requests(); len(got) != 2 || len(got[0]) != len(vs) || len(got[1]) != 1 || got[1][0] != `due\ntre` {
		t.Errorf("requests: %q", got)
	}
	p, requests = recorded(t, false)
	if _, err := p.Recognize(context.Background(), "all", views(t, "uno", `sei\\nsette`, `quattro\n cinque`)); err != nil {
		t.Fatal(err)
	}
	if got := requests(); len(got) != 1 {
		t.Errorf("%d requests without an escape before a letter, want 1", len(got))
	}
	// A second request that is not answered refuses the call.
	p, _ = recorded(t, true)
	_, err := p.Recognize(context.Background(), "all", views(t, `corp\nicola`))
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
	ofPolicy := []string{"nettuno", "Rocca", "nx-1234", "tina@example.com", "347 1234567"}
	values := append(append([]string{}, declaredValues...), ofPolicy...)
	pieces := append([]string{`\`, `\\`, `\n`, `\r`, `\t`, `\b`, `\f`, `\/`, `\"`, `\u`, "n", "r", "t",
		"u", "a", "x", "4", " ", " ", ".", "-", ":", "@"}, values...)
	r := ruled(t, sixKinds, custom("CODE", "nx-[0-9]{4}"), terms("PROJECT", "nettuno", "Rocca"))
	p := &detect.Pipeline{Lists: names.Load()}
	rnd := rand.New(rand.NewPCG(16, 3))
	for i := range 20000 {
		var b strings.Builder
		for range 1 + rnd.IntN(8) {
			b.WriteString(pieces[rnd.IntN(len(pieces))])
		}
		text := b.String()
		v := declared(t, canon.Exact)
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
					// An address or a number is one where its pattern says so: not before a second @, say.
					if (strings.Contains(value, "@") || value == "347 1234567") && !slices.ContainsFunc(
						pattern.Find(s, 0, len(s), pattern.Of(sixKinds...)),
						func(m pattern.Match) bool { return m.Start <= at && at+len(value) <= m.End }) {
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
		out, back := protectUnder(t, p, r, v, text)
		if back != text && (!holds || jsontext.Unescape(back) != jsontext.Unescape(text)) {
			t.Fatalf("text %d %q: protected %q restores as %q", i, text, out, back)
		}
	}
}

// TestBackslashesCostUnderAPolicy: the other readings keep the cost in proportion to the length.
func TestBackslashesCostUnderAPolicy(t *testing.T) {
	r := ruled(t, append(append([]canon.Kind{}, sixKinds...), named...), custom("CODE", "nx-[0-9]{4}"),
		terms("PROJECT", "nettuno"), allowed("Rocca"))
	p, _ := recorded(t, false, person("nicola"))
	text := strings.Repeat(`c:\nettuno\nicola\x \\srv\nx-1234 `, 1700) // 57,800 characters
	start := time.Now()
	out, back := protectUnder(t, p, r, declared(t, canon.Exact), text)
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
