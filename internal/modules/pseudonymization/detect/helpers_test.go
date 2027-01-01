package detect_test

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

const digest = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// marked is what the recognizer of the test finds: every place of a text, as a value of the kind.
type marked struct {
	part, kind, canonical string
	words                 []word // of a person; without them each word of part is one, of the role name
}

// word is a word of the name of a person, as it is written in it.
type word struct {
	text string
	role recognizer.Role
}

func person(part string, words ...word) marked {
	return marked{part: part, kind: "person", words: words}
}
func street(part string) marked          { return marked{part: part, kind: "address"} }
func of(kind, part string) marked        { return marked{part: part, kind: kind} }
func given(s string) word                { return word{s, recognizer.Given} }
func family(s string) word               { return word{s, recognizer.Family} }
func title(s string) word                { return word{s, recognizer.Title} }
func verified(m marked, c string) marked { m.canonical = c; return m }

// double is a recognizer of version 2 that finds what it is told to, of the kinds asked, and says of every
// candidate that it is a name, but of the words it is told are none, and of the similar words it is told are written
// wrong. With noVerdicts it gives no verdict at all.
type double struct {
	marks      []marked
	notNames   []string
	misspelled []string
	noVerdicts bool
	fail       func(n int) error // of the request n, counted from 1

	mu        sync.Mutex
	questions []recognizer.Question
}

func marking(marks ...marked) *double { return &double{marks: marks} }

func (d *double) Ask(_ context.Context, q recognizer.Question, _ ...recognizer.AskOption) (recognizer.Answer, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.questions = append(d.questions, q)
	if d.fail != nil {
		if err := d.fail(len(d.questions)); err != nil {
			return recognizer.Answer{}, err
		}
	}
	answer := recognizer.Answer{Digest: digest, Results: make([]recognizer.Result, len(q.Texts))}
	for i, text := range q.Texts {
		r := &answer.Results[i]
		taken := make([]bool, len(text)) // the findings of an answer do not overlap: the first mark wins
		for _, m := range d.marks {
			if !slices.Contains(q.Kinds, m.kind) {
				continue
			}
			for at := 0; ; {
				n := strings.Index(text[at:], m.part)
				if n < 0 {
					break
				}
				start, end := at+n, at+n+len(m.part)
				at = end
				if slices.Contains(taken[start:end], true) {
					continue
				}
				f := recognizer.Finding{Start: start, End: end, Kind: m.kind, Canonical: m.canonical}
				if m.kind == "person" {
					f.Parts = parts(m, start)
				}
				for j := start; j < end; j++ {
					taken[j] = true
				}
				r.Findings = append(r.Findings, f)
			}
		}
		slices.SortFunc(r.Findings, func(a, b recognizer.Finding) int { return cmp.Compare(a.Start, b.Start) })
		if i < len(q.Candidates) && !d.noVerdicts {
			for _, c := range q.Candidates[i] {
				v := recognizer.VerdictName
				if c.Mark == recognizer.Similar && slices.Contains(d.misspelled, text[c.Start:c.End]) {
					v = recognizer.VerdictMisspelled
				}
				if slices.Contains(d.notNames, text[c.Start:c.End]) {
					v = recognizer.VerdictNotAName
				}
				r.Verdicts = append(r.Verdicts, v)
			}
		}
	}
	return answer, nil
}

// asked gives the questions of the calls so far.
func (d *double) asked() []recognizer.Question {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.questions)
}

// parts are the words of a person that starts at start.
func parts(m marked, start int) (out []recognizer.Part) {
	words := m.words
	if words == nil {
		for _, w := range strings.FieldsFunc(m.part, func(r rune) bool { return unicode.IsSpace(r) || r == ',' || r == '"' }) {
			if strings.ContainsFunc(w, unicode.IsLetter) {
				words = append(words, word{w, recognizer.Name})
			}
		}
	}
	at := 0
	for _, w := range words {
		n := at + strings.Index(m.part[at:], w.text)
		at = n + len(w.text)
		out = append(out, recognizer.Part{Start: start + n, End: start + at, Role: w.role})
	}
	return out
}

func near(label string) bool {
	return slices.Contains([]string{"PERSON", "NAME", "SURNAME", "ADDRESS", "EMAIL", "PHONE", "TAXCODE", "IBAN", "CARD", "VAT", "TEXT"}, label)
}

// vault is a scope with what a test put in it.
type vault struct {
	state *scope.State
	shown map[scope.Ref]scope.Shown
	next  int
}

func newVault() *vault {
	return &vault{state: &scope.State{}, shown: map[scope.Ref]scope.Shown{}}
}

func (v *vault) apply(p scope.Plan) {
	v.state.Apply(p)
	for _, e := range p.Entries {
		v.shown[scope.Ref{Kind: e.Kind, Label: e.Label, Number: e.Number}] = scope.Shown{Text: e.Shown, AsNumber: e.AsNumber}
	}
}

// value is an entry the scope already has.
type value struct {
	kind, label, key string
	part             bool
}

func holding(values ...value) *vault {
	return newVault().hold(values...)
}

// hold adds the entries to the scope, as its options say how they are compared.
func (v *vault) hold(values ...value) *vault {
	var p scope.Plan
	for _, x := range values {
		v.next++
		e := scope.NewEntry{Kind: canon.Kind(x.kind), Label: x.label, Number: v.next, Key: x.key, Shown: x.key, Part: x.part}
		p.Entries = append(p.Entries, e)
	}
	v.apply(p)
	return v
}

func key(kind, k string) value    { return value{kind: kind, key: k} }
func other(label, k string) value { return value{kind: "other", label: label, key: k} }

func views(t testing.TB, texts ...string) (out []jsontext.View) {
	t.Helper()
	for _, s := range texts {
		v, err := jsontext.Decode(s, true)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, v)
	}
	return out
}

// scan runs Scan, which does not refuse the texts of these tests.
func scan(t testing.TB, p *detect.Pipeline, vs []jsontext.View, r *policy.Compiled) detect.Scanned {
	t.Helper()
	scanned, err := p.Scan(vs, r)
	if err != nil {
		t.Fatal(err)
	}
	return scanned
}

// call runs the steps of a call over the texts, as a handler does, and gives the findings of each, the views that
// they are places of, and the report.
func call(t testing.TB, d detect.Analyzer, r *policy.Compiled, v *vault,
	texts ...string) ([][]scope.Found, []jsontext.View, detect.Report) {
	t.Helper()
	p := &detect.Pipeline{Recognizer: d}
	vs := views(t, texts...)
	known := v.state.Known()
	spans, err := p.Recognize(context.Background(), "all", vs, detect.Request{Kinds: r.Kinds, Known: known})
	if err != nil {
		t.Fatalf("Recognize: %v", err)
	}
	out, read, report := p.Find(vs, spans, scan(t, p, vs, r), known, near)
	if len(out) != len(vs) {
		t.Fatalf("Find: %d lists for %d texts", len(out), len(vs))
	}
	for i, list := range out {
		at := 0
		for _, f := range list {
			if f.Start < at || f.End <= f.Start || f.End > len(read[i].Text()) {
				t.Fatalf("findings that overlap, are empty or out of the text: %d to %d after %d", f.Start, f.End, at)
			}
			at = f.End
		}
	}
	return out, read, report
}

// under is call of one text.
func under(t testing.TB, r *policy.Compiled, v *vault, text string, marks []marked) (jsontext.View, []scope.Found, detect.Report) {
	t.Helper()
	out, read, report := call(t, marking(marks...), r, v, text)
	return read[0], out[0], report
}

type want struct {
	part        string // the text of the finding in the view
	kind, label string
	asNumber    bool
	remainder   bool // what is left of an overlap: never looked for again
}

func name(part string) want            { return want{part: part, kind: "name"} }
func address(part string) want         { return want{part: part, kind: "address"} }
func token(part string) want           { return want{part: part, kind: "text"} }
func email(part string) want           { return want{part: part, kind: "email"} }
func number(part string) want          { return want{part: part, kind: "phone"} }
func labelled(label, part string) want { return want{part: part, kind: "other", label: label} }
func remainder(w want) want            { w.remainder = true; return w }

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

// one runs a single text with the kinds person and address, and compares.
func one(t testing.TB, what string, v *vault, text string, marks []marked, wants ...want) {
	t.Helper()
	view, got, _ := under(t, ruled(t, named), v, text, marks)
	expect(t, what, view, got, wants...)
}

const (
	mail    = "mario.rossi@example.com"
	phone   = "347 1234567"
	taxCode = "RSSMRA85M01H501Q"
	iban    = "IT60X0542811101000000123456"
	card    = "4111 1111 1111 1111"
	vat     = "IT01234567897"
)

var (
	named    = []canon.Kind{"person", canon.Address}
	sixKinds = []canon.Kind{canon.Email, canon.Phone, canon.TaxCode, canon.BankAccount, canon.Card, canon.VAT}
)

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
