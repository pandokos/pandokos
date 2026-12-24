package detect_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

const digest = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// marked is what the fake recognizer marks: every place of a part of a text, as a person or an address.
type marked struct {
	part  string
	kind  string // "person" or "address"
	score float64
}

// fake is a recognizer of the test.
type fake struct {
	*httptest.Server
	count atomic.Int64
	mu    sync.Mutex
	texts []string // of the last request
}

func newFake(t *testing.T, h http.HandlerFunc) *fake {
	t.Helper()
	f := &fake{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.count.Add(1)
		h(w, r)
	}))
	t.Cleanup(func() {
		f.CloseClientConnections()
		f.Close()
	})
	return f
}

// marking is a fake that answers with these spans, in code points.
func marking(t *testing.T, marks ...marked) *fake {
	t.Helper()
	var f *fake
	f = newFake(t, func(w http.ResponseWriter, r *http.Request) {
		var request struct{ Texts []string }
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &request); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		f.texts = request.Texts
		f.mu.Unlock()
		var results []any
		for _, text := range request.Texts {
			spans := []any{}
			for _, m := range marks {
				if i := strings.Index(text, m.part); i >= 0 {
					start := utf8.RuneCountInString(text[:i])
					spans = append(spans, map[string]any{"start": start, "end": start + utf8.RuneCountInString(m.part), "kind": m.kind, "score": m.score})
				}
			}
			results = append(results, map[string]any{"spans": spans})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"model": map[string]string{"name": "test-model", "digest": digest}, "results": results})
	})
	return f
}

func client(t *testing.T, address string, change func(*recognizer.Options)) *recognizer.Client {
	t.Helper()
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	o := recognizer.Options{Transport: http.DefaultTransport, Address: u, RequestTimeout: 5 * time.Second, MaxRequestBytes: 1 << 20}
	if change != nil {
		change(&o)
	}
	return recognizer.New(o)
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
	return &vault{state: &scope.State{Lists: names.Load()}, shown: map[scope.Ref]scope.Shown{}}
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
	v := newVault()
	var p scope.Plan
	for _, x := range values {
		v.next++
		e := scope.NewEntry{Kind: canon.Kind(x.kind), Label: x.label, Number: v.next, Key: x.key, Shown: x.key, Part: x.part}
		p.Entries = append(p.Entries, e)
	}
	v.apply(p)
	return v
}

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

// find runs Scan and Find with no policy and no answer of the recognizer.
func find(t testing.TB, p *detect.Pipeline, vs []jsontext.View, known scope.Known) ([][]scope.Found, detect.Report) {
	t.Helper()
	out, _, report := p.Find(vs, detect.Spans{}, scan(t, p, vs, policy.Baseline()), known, near)
	return out, report
}

// found runs the two steps over the texts and gives the findings of each, sorted.
func found(t *testing.T, p *detect.Pipeline, mode string, v *vault, vs []jsontext.View) [][]scope.Found {
	t.Helper()
	spans, err := p.Recognize(context.Background(), detect.Mode(mode), vs)
	if err != nil {
		t.Fatalf("Recognize: %v", err)
	}
	out, _, _ := p.Find(vs, spans, scan(t, p, vs, policy.Baseline()), v.state.Known(), near)
	if len(out) != len(vs) {
		t.Fatalf("Find: %d lists for %d texts", len(out), len(vs))
	}
	for _, list := range out {
		slices.SortFunc(list, func(a, b scope.Found) int { return a.Start - b.Start })
		at := 0
		for _, f := range list {
			if f.Start < at || f.End <= f.Start {
				t.Fatalf("findings that overlap or are empty: %d to %d after %d", f.Start, f.End, at)
			}
			at = f.End
		}
	}
	return out
}

type want struct {
	part        string // the text of the finding in the view
	kind, label string
	asNumber    bool
	remainder   bool // what is left of an overlap: never looked for again
}

// check compares the findings of one text. A failure prints positions, never a text.
func check(t *testing.T, what string, v jsontext.View, got []scope.Found, wants ...want) {
	t.Helper()
	text := v.Text()
	var have []want
	var at []string
	for _, f := range got {
		if f.End > len(text) {
			t.Errorf("%s: a finding ends at %d of %d bytes", what, f.End, len(text))
			return
		}
		have = append(have, want{text[f.Start:f.End], string(f.Kind), f.Label, f.AsNumber, f.Part})
		at = append(at, fmt.Sprintf("%d-%d %s %s number=%v part=%v", f.Start, f.End, f.Kind, f.Label, f.AsNumber, f.Part))
		if f.Written != text[f.Start:f.End] {
			t.Errorf("%s: the written text of %d-%d is another", what, f.Start, f.End)
		}
	}
	if !slices.Equal(have, wants) {
		t.Errorf("%s: found %q, want %d findings", what, at, len(wants))
	}
}

// one runs a single text and compares.
func one(t *testing.T, what, mode string, v *vault, text string, marks []marked, wants ...want) {
	t.Helper()
	p := &detect.Pipeline{Lists: names.Load()}
	if mode == "all" {
		p.Recognizer = client(t, marking(t, marks...).URL, nil)
	}
	vs := views(t, text)
	check(t, what, vs[0], found(t, p, mode, v, vs)[0], wants...)
}

func name(part string) want       { return want{part: part, kind: "name"} }
func address(part string) want    { return want{part: part, kind: "address"} }
func token(part string) want      { return want{part: part, kind: "text"} }
func key(kind, k string) value    { return value{kind: kind, key: k} }
func other(label, k string) value { return value{kind: "other", label: label, key: k} }
func person(part string) marked   { return marked{part, "person", .9} }
func street(part string) marked   { return marked{part, "address", .9} }

// TestKnownValues is T-1923: the values of the scope are found when written differently, on the boundaries of words
// and numbers; the longest wins, then the kind, then the label.
func TestKnownValues(t *testing.T) {
	v := holding(key("name", "mario"), key("name", "nicol\u00f2"), key("name", "d'angelo"), key("name", "de luca"),
		key("phone", "3331234567"), key("email", "mario@example.com"), key("iban", "IT60X0542811101000000123456"),
		key("address", "via roma 12"), other("CODE", "X-77"))
	for i, c := range []struct {
		text  string
		wants []want
	}{
		{"ciao mario", []want{name("mario")}},
		{"ciao MARIO!", []want{name("MARIO")}},
		{"Mariolino e marionetta", nil},
		{"ecco Nicolo", []want{name("Nicolo")}},
		{"D\u2019Angelo e D' Angelo", []want{name("D\u2019Angelo"), name("D' Angelo")}},
		{"arriva De Luca", []want{name("De Luca")}},
		{"al +39 333 123 4567 ore 9", []want{{part: "+39 333 123 4567", kind: "phone"}}},
		{"al 333.123.4567", []want{{part: "333.123.4567", kind: "phone"}}},
		{"codice 13331234567890", nil},
		{"mail MARIO@Example.com ok", []want{{part: "MARIO@Example.com", kind: "email"}}},
		{"iban: it60 x054 2811 1010 0000 0123 456.", []want{{part: "it60 x054 2811 1010 0000 0123 456", kind: "iban"}}},
		{"in Via Roma, 12 domani", []want{address("Via Roma, 12")}},
		{"in via Roma 120", nil},
		{"pratica X-77.", []want{{part: "X-77", kind: "other", label: "CODE"}}},
		{"pratica X-778 o AX-77 o x-77", nil},
	} {
		one(t, fmt.Sprintf("case %d", i), "known", v, c.text, nil, c.wants...)
	}
	// Two entries that could answer for one span.
	for i, c := range []struct {
		values []value
		text   string
		want   want
	}{
		{[]value{other("CODE", "Roma 12"), key("address", "via roma 12")}, "in via Roma 12", address("via Roma 12")},
		{[]value{key("address", "via roma"), other("CODE", "via Roma 12")}, "in via Roma 12", want{part: "via Roma 12", kind: "other", label: "CODE"}},
		{[]value{other("BADGE", "3331234567"), key("phone", "3331234567")}, "n. 3331234567", want{part: "3331234567", kind: "phone"}},
		{[]value{other("BBB", "Z-9"), other("AAA", "Z-9")}, "n. Z-9", want{part: "Z-9", kind: "other", label: "AAA"}},
	} {
		one(t, fmt.Sprintf("two entries %d", i), "known", holding(c.values...), c.text, nil, c.want)
	}
}

// TestOrder is T-1923: the order of the steps, what a finding takes whole, and a token that is not analysed.
func TestOrder(t *testing.T) {
	one(t, "a token is not analysed", "all", holding(other("CODE", "1"), key("name", "mario")),
		"scrivi <NAME_1> e <name 1> a Mario", []marked{person("NAME_1")},
		token("<NAME_1>"), token("<name 1>"), name("Mario"))
	one(t, "an address holds a known word", "all", holding(key("name", "roma")),
		"consegna in via Roma 12 grazie", []marked{street("via Roma 12")}, address("via Roma 12"))
	one(t, "a known value holds a finding", "all", holding(key("address", "via mazzini 4")),
		"vivo in via Mazzini 4 da un anno", []marked{person("Mazzini")}, address("via Mazzini 4"))
	// The rules run with "all" alone.
	one(t, "with the rules", "all", newVault(), "chiedo del sig. Verdi domani", []marked{person("Verdi")}, name("Verdi"))
	one(t, "with known values alone", "known", newVault(), "chiedo del sig. Verdi domani", nil)

	// The recognizer is asked once for all the texts, and each finding is in its own.
	f := marking(t, person("Mario"), person("Luca"))
	p := &detect.Pipeline{Recognizer: client(t, f.URL, nil), Lists: names.Load()}
	// A second request is made for escapes directly before a letter alone (TestEscapeAsWritten).
	vs := views(t, "sono Mario", `ciao\n Luca`)
	got := found(t, p, "all", newVault(), vs)
	check(t, "first of two texts", vs[0], got[0], name("Mario"))
	check(t, "second of two texts", vs[1], got[1], name("Luca"))
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.count.Load() != 1 || !slices.Equal(f.texts, []string{vs[0].Text(), vs[1].Text()}) {
		t.Errorf("%d requests with %d texts; want one with the views of the two", f.count.Load(), len(f.texts))
	}
}

// TestParts is T-1923: a partial overlap leaves a part, which is replaced, restores, and is not found in the next
// text.
func TestParts(t *testing.T) {
	v := holding(other("CODE", "12 Alfa"))
	const text = "consegna in via Roma 12 Alfa grazie"
	p := &detect.Pipeline{Recognizer: client(t, marking(t, street("via Roma 12")).URL, nil), Lists: names.Load()}
	vs := views(t, text)
	got := found(t, p, "all", v, vs)
	check(t, "the known value keeps its span", vs[0], got[0],
		want{part: "via Roma", kind: "address", remainder: true}, want{part: "12 Alfa", kind: "other", label: "CODE"})

	repl, plan, _, err := v.state.Protect([]scope.Text{{View: vs[0]}}, got)
	if err != nil || len(repl) != 1 {
		t.Fatalf("Protect: %v, %d texts", err, len(repl))
	}
	v.apply(plan)
	out, err := vs[0].Rewrite(repl[0])
	if err != nil || out != "consegna in <ADDRESS_1> <CODE_1> grazie" {
		t.Fatalf("Protect: %v, %d bytes", err, len(out))
	}
	back := views(t, out)
	r, _ := scope.Restore(back, v.shown, near)
	if len(r) != 1 {
		t.Fatalf("Restore: %d texts", len(r))
	}
	if restored, err := back[0].Rewrite(r[0]); err != nil || restored != text {
		t.Errorf("the text does not restore: %v, %d bytes", err, len(restored))
	}
	// The remainder is in the scope now, and is not looked for.
	one(t, "a part in a later text", "known", v, "via Roma e basta", nil)
	one(t, "parts of one word", "known", holding(value{kind: "address", key: "via", part: true}, value{kind: "other", label: "CODE", key: "12", part: true}), "via Roma 12", nil)
}

// TestOrdinaryWords is T-1923: a known word that is also an ordinary word needs a second sign.
func TestOrdinaryWords(t *testing.T) {
	if l := names.Load(); !l.Common("rosa") || l.Common("mario") {
		t.Fatal("the lists no longer have rosa as an ordinary word and mario as none")
	}
	v := holding(key("name", "rosa"), key("name", "mario"), key("name", "rossi"))
	for i, c := range []struct {
		text  string
		wants []want
	}{
		{"una maglia rosa", nil},
		{"Rosa è arrivata", nil}, // a capital at the start of a sentence says nothing
		{"chiama Rosa domani", []want{name("Rosa")}},
		{"la sig.ra rosa arriva", []want{name("rosa")}},
		{"mario rosa arriva", []want{name("mario"), name("rosa")}},
		{"rosa rossi arriva", []want{name("rosa"), name("rossi")}},
		{"ciao mario", []want{name("mario")}}, // no ordinary word: no sign needed
	} {
		one(t, fmt.Sprintf("case %d", i), "known", v, c.text, nil, c.wants...)
	}
	// Each word left is counted; one that has a sign is not.
	p := &detect.Pipeline{Lists: names.Load()}
	for i, c := range []struct {
		text string
		left int
	}{{"una maglia rosa e una borsa rosa", 2}, {"chiama Rosa domani", 0}, {"ciao mario", 0}} {
		if _, report := find(t, p, views(t, c.text), v.state.Known()); report.OrdinaryLeft != c.left {
			t.Errorf("case %d: %d ordinary words left, want %d", i, report.OrdinaryLeft, c.left)
		}
	}
	for _, c := range []struct {
		score float64
		wants []want
	}{{.14, nil}, {.15, []want{name("rosa")}}, {.9, []want{name("rosa")}}} {
		one(t, fmt.Sprintf("a span of score %v", c.score), "all", v, "oggi è rosa", []marked{{"rosa", "person", c.score}}, c.wants...)
	}
}

// TestRuns is T-1923: name words one space apart are a run, which a declared name can make a person.
func TestRuns(t *testing.T) {
	v := newVault()
	plan, _, err := v.state.Register([]scope.Person{{ID: "c1", Names: []scope.Name{{Text: "Mario Barbieri"}}}})
	if err != nil {
		t.Fatal(err)
	}
	v.apply(plan)
	p := &detect.Pipeline{Lists: names.Load()}
	for i, c := range []struct {
		text   string
		person bool
	}{{"sono Mario Barbieri", true}, {"sono Mario, Barbieri", false}, {"sono Mario  Barbieri", false}, {`{"a":"Mario","b":"Barbieri"}`, false}} {
		vs := views(t, c.text)
		got := found(t, p, "known", v, vs)
		repl, _, _, err := v.state.Protect([]scope.Text{{View: vs[0]}}, got)
		if err != nil || len(repl) != 1 {
			t.Fatalf("case %d: %v, %d texts", i, err, len(repl))
		}
		out, err := vs[0].Rewrite(repl[0])
		if err != nil || strings.Contains(out, "<PERSON_1:") != c.person || !strings.Contains(out, "NAME_") {
			t.Errorf("case %d: %v; a person: %v, want %v, in %d bytes", i, err, strings.Contains(out, "<PERSON_1:"), c.person, len(out))
		}
	}
}

// TestDocuments is T-1923: a finding is cut at the leaves of a document, and a number is marked as one.
func TestDocuments(t *testing.T) {
	one(t, "a name over two strings", "all", newVault(), `["Mario","Rossi"]`, []marked{person(`Mario","Rossi`)}, name("Mario"), name("Rossi"))
	one(t, "an address over two strings", "all", newVault(), `["via Roma","12"]`, []marked{street(`via Roma","12`)},
		want{part: "via Roma", kind: "address", remainder: true}, want{part: "12", kind: "address", remainder: true})
	v := holding(key("phone", "3331234567"))
	one(t, "a number", "known", v, `{"phone":3331234567}`, nil, want{part: "3331234567", kind: "phone", asNumber: true})
	one(t, "a number in a string", "known", v, `{"phone":"3331234567"}`, nil, want{part: "3331234567", kind: "phone"})
}

type blocked struct{}

func (blocked) Error() string         { return "refused" }
func (blocked) BlockedReason() string { return "private address" }

type refusing struct{}

func (refusing) RoundTrip(*http.Request) (*http.Response, error) { return nil, blocked{} }

// TestRefusals is T-1924: with "all", no recognizer and each failure of the client give their code and no text of
// the call.
func TestRefusals(t *testing.T) {
	status := func(code int, body string) *fake {
		return newFake(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			_, _ = io.WriteString(w, body)
		})
	}
	release := make(chan struct{})
	slow := newFake(t, func(http.ResponseWriter, *http.Request) { <-release })
	t.Cleanup(func() { close(release) }) // before the fake is closed
	good := marking(t)
	gone := status(200, "{}")
	gone.Close()
	for _, c := range []struct {
		what       string
		recognizer *recognizer.Client
		code       string
	}{
		{"no recognizer", nil, "recognizer_not_configured"},
		{"a request over the limit", client(t, good.URL, func(o *recognizer.Options) { o.MaxRequestBytes = 10 }), "recognizer_too_large"},
		{"status 413", client(t, status(413, `{}`).URL, nil), "recognizer_too_large"},
		{"status 504", client(t, status(504, `{}`).URL, nil), "recognizer_timeout"},
		{"no answer in time", client(t, slow.URL, func(o *recognizer.Options) { o.RequestTimeout = 100 * time.Millisecond }), "recognizer_timeout"},
		{"status 500", client(t, status(500, `{}`).URL, nil), "recognizer_unavailable"},
		{"overloaded", client(t, status(503, `{"error":{"code":"overloaded"}}`).URL, nil), "recognizer_unavailable"},
		{"an invalid answer", client(t, status(200, `{"model":`).URL, nil), "recognizer_unavailable"},
		{"nobody listens", client(t, gone.URL, nil), "recognizer_unavailable"},
		{"a refused address", client(t, good.URL, func(o *recognizer.Options) { o.Transport = refusing{} }), "recognizer_unavailable"},
		{"another model", client(t, good.URL, func(o *recognizer.Options) { o.ModelDigest = "sha256:" + strings.Repeat("b", 64) }), "recognizer_unavailable"},
	} {
		p := &detect.Pipeline{Recognizer: c.recognizer, Lists: names.Load()}
		const text = "sono Mario Zzyzxq"
		_, err := p.Recognize(context.Background(), detect.Mode("all"), views(t, text))
		var e *detect.Error
		if !errors.As(err, &e) || e.Code != c.code {
			t.Errorf("%s: %v, want %s", c.what, err, c.code)
			continue
		}
		if strings.Contains(err.Error(), "Zzyzxq") {
			t.Errorf("%s: the error holds a text of the call", c.what)
		}
	}
	// With "known" the recognizer counts no request, and needs not be there.
	f := marking(t, person("Mario"))
	for _, r := range []*recognizer.Client{client(t, f.URL, nil), nil} {
		p := &detect.Pipeline{Recognizer: r, Lists: names.Load()}
		vs := views(t, "sono Mario")
		got := found(t, p, "known", holding(key("name", "mario")), vs)
		check(t, "with known", vs[0], got[0], name("Mario"))
	}
	if n := f.count.Load(); n != 0 {
		t.Errorf("%d requests with known", n)
	}
}
