package detect_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// fake is a server that stands for a recognizer in the tests of its failures.
type fake struct{ *httptest.Server }

func newFake(t *testing.T, h http.HandlerFunc) fake {
	t.Helper()
	f := fake{httptest.NewServer(h)}
	t.Cleanup(func() {
		f.CloseClientConnections()
		f.Close()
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

// TestKnownValues is T-1923: the values of the scope are found when written differently, on the boundaries of words
// and numbers; the longest wins, then the kind, then the label.
func TestKnownValues(t *testing.T) {
	v := holding(key("name", "mario"), key("name", "nicol\u00f2"), key("name", "d'angelo"), key("name", "de luca"),
		key("phone", "3331234567"), key("email", "mario@example.com"), key("bank_account", "IT60X0542811101000000123456"),
		key("address", "via roma 12"), other("TICKET", "X-77"))
	for i, c := range []struct {
		text  string
		wants []want
	}{
		{"ciao mario", []want{name("mario")}},
		{"ciao MARIO!", []want{name("MARIO")}},
		{"Mariolino e marionetta", nil},
		{"ecco Nicolo", []want{name("Nicolo")}},
		{"D\u2019Angelo e D' Angelo", []want{name("D\u2019Angelo")}},
		{"arriva De Luca", []want{name("De Luca")}},
		{"al +39 333 123 4567 ore 9", []want{{part: "333 123 4567", kind: "phone"}}},
		{"al 333.123.4567", []want{{part: "333.123.4567", kind: "phone"}}},
		{"codice 13331234567890", nil},
		{"mail MARIO@Example.com ok", []want{{part: "MARIO@Example.com", kind: "email"}}},
		{"iban: it60 x054 2811 1010 0000 0123 456.", []want{{part: "it60 x054 2811 1010 0000 0123 456", kind: "bank_account"}}},
		{"in Via Roma, 12 domani", []want{address("Via Roma, 12")}},
		{"in via Roma 120", nil},
		{"pratica X-77.", []want{{part: "X-77", kind: "other", label: "TICKET"}}},
		{"pratica X-778 o AX-77 o x-77", []want{{part: "x-77", kind: "other", label: "TICKET"}}},
	} {
		one(t, fmt.Sprintf("case %d", i), v, c.text, nil, c.wants...)
	}
	// Two entries that could answer for one span.
	for i, c := range []struct {
		values []value
		text   string
		want   want
	}{
		{[]value{other("TICKET", "Roma 12"), key("address", "via roma 12")}, "in via Roma 12", address("via Roma 12")},
		{[]value{key("address", "via roma"), other("TICKET", "via Roma 12")}, "in via Roma 12", want{part: "via Roma 12", kind: "other", label: "TICKET"}},
		{[]value{other("BADGE", "3331234567"), key("phone", "3331234567")}, "n. 3331234567", want{part: "3331234567", kind: "phone"}},
		{[]value{other("BBB", "Z-9"), other("AAA", "Z-9")}, "n. Z-9", want{part: "Z-9", kind: "other", label: "AAA"}},
	} {
		one(t, fmt.Sprintf("two entries %d", i), holding(c.values...), c.text, nil, c.want)
	}
}

// TestOrder: the order of the steps, what a finding takes whole, and a token that is not analysed.
func TestOrder(t *testing.T) {
	one(t, "a token is not analysed", holding(other("TICKET", "1"), key("name", "mario")),
		"scrivi <NAME_1> e <name 1> a Mario", []marked{person("NAME_1")},
		token("<NAME_1>"), token("<name 1>"), name("Mario"))
	one(t, "an address holds a known word", holding(key("name", "roma")),
		"consegna in via Roma 12 grazie", []marked{street("via Roma 12")}, address("via Roma 12"))
	one(t, "a known value holds a finding", holding(key("address", "via mazzini 4")),
		"vivo in via Mazzini 4 da un anno", []marked{person("Mazzini")}, address("via Mazzini 4"))

	// The recognizer is asked once for all the texts, and each finding is in its own.
	d := marking(person("Mario"), person("Luca"))
	got, vs, _ := call(t, d, ruled(t, named), newVault(), "sono Mario", `ciao\n Luca`)
	expect(t, "first of two texts", vs[0], got[0], name("Mario"))
	expect(t, "second of two texts", vs[1], got[1], name("Luca"))
	// A second request is made for escapes directly before a letter alone (TestEscapeAsWritten).
	if q := d.asked(); len(q) != 1 || !slices.Equal(q[0].Texts, []string{vs[0].Text(), vs[1].Text()}) {
		t.Errorf("%d questions; want one with the views of the two", len(q))
	}
}

// TestParts is T-1923: a partial overlap leaves a part, which is replaced, restores, and is not found in the next
// text.
func TestParts(t *testing.T) {
	v := holding(other("TICKET", "12 Alfa"))
	const text = "consegna in via Roma 12 Alfa grazie"
	got, vs, _ := call(t, marking(street("via Roma 12")), ruled(t, named), v, text)
	expect(t, "the known value keeps its span", vs[0], got[0],
		remainder(address("via Roma")), labelled("TICKET", "12 Alfa"))

	repl, plan, _, err := v.state.Protect([]scope.Text{{View: vs[0]}}, got)
	if err != nil || len(repl) != 1 {
		t.Fatalf("Protect: %v, %d texts", err, len(repl))
	}
	v.apply(plan)
	out, err := vs[0].Rewrite(repl[0])
	if err != nil || out != "consegna in <ADDRESS_1> <TICKET_1> grazie" {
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
	one(t, "a part in a later text", v, "via Roma e basta", nil)
	one(t, "parts of one word", holding(value{kind: "address", key: "via", part: true}, value{kind: "other", label: "TICKET", key: "12", part: true}), "via Roma 12", nil)
}

// TestRuns is T-1923: name words one space apart are a run, which a declared name can make a person.
func TestRuns(t *testing.T) {
	v := newVault()
	plan, _, err := v.state.Register([]scope.Person{{ID: "c1", Names: []scope.Name{{Given: "Mario", Family: "Barbieri"}}}})
	if err != nil {
		t.Fatal(err)
	}
	v.apply(plan)
	for i, c := range []struct {
		text   string
		person bool
	}{{"sono Mario Barbieri", true}, {"sono Mario, Barbieri", false}, {"sono Mario  Barbieri", false}, {`{"a":"Mario","b":"Barbieri"}`, false}} {
		got, vs, _ := call(t, marking(), ruled(t, nil), v, c.text)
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

// TestDocuments: a finding is cut at the leaves of a document, and a number is marked as one.
func TestDocuments(t *testing.T) {
	one(t, "a name over two strings", newVault(), `["Mario","Rossi"]`, []marked{person(`Mario","Rossi`)}, name("Mario"), name("Rossi"))
	one(t, "an address over two strings", newVault(), `["via Roma","12"]`, []marked{street(`via Roma","12`)},
		remainder(address("via Roma")), remainder(address("12")))
	v := holding(key("phone", "3331234567"))
	one(t, "a number", v, `{"phone":3331234567}`, nil, want{part: "3331234567", kind: "phone", asNumber: true})
	one(t, "a number in a string", v, `{"phone":"3331234567"}`, nil, number("3331234567"))
	view, got, _ := under(t, ruled(t, sixKinds), newVault(), `{"n":91234.5}`, []marked{of("phone", "1234")})
	expect(t, "a finding in a number takes it whole", view, got, want{part: "91234.5", kind: "phone", asNumber: true})
}

type blocked struct{}

func (blocked) Error() string         { return "refused" }
func (blocked) BlockedReason() string { return "private address" }

type refusing struct{}

func (refusing) RoundTrip(*http.Request) (*http.Response, error) { return nil, blocked{} }

// TestRefusals is T-1924: with kinds to ask, no recognizer and each failure of the client give their code and no
// text of the call.
func TestRefusals(t *testing.T) {
	status := func(code int, body string) fake {
		return newFake(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			_, _ = io.WriteString(w, body)
		})
	}
	release := make(chan struct{})
	slow := newFake(t, func(http.ResponseWriter, *http.Request) { <-release })
	t.Cleanup(func() { close(release) }) // before the fake is closed
	good := status(200, `{"digest":"`+digest+`","results":[{"findings":[]}]}`)
	gone := status(200, "{}")
	gone.Close()
	request := detect.Request{Kinds: named}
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
		{"an invalid answer", client(t, status(200, `{"digest":`).URL, nil), "recognizer_unavailable"},
		{"nobody listens", client(t, gone.URL, nil), "recognizer_unavailable"},
		{"a refused address", client(t, good.URL, func(o *recognizer.Options) { o.Transport = refusing{} }), "recognizer_unavailable"},
		{"another digest", client(t, good.URL, func(o *recognizer.Options) { o.Digest = "sha256:" + strings.Repeat("b", 64) }), "recognizer_unavailable"},
	} {
		p := &detect.Pipeline{Recognizer: c.recognizer}
		const text = "sono Mario Zzyzxq"
		_, err := p.Recognize(context.Background(), "all", views(t, text), request)
		var e *detect.Error
		if !errors.As(err, &e) || e.Code != c.code {
			t.Errorf("%s: %v, want %s", c.what, err, c.code)
			continue
		}
		if strings.Contains(err.Error(), "Zzyzxq") {
			t.Errorf("%s: the error holds a text of the call", c.what)
		}
	}
	// With "known" the recognizer is not asked, and needs not be there.
	d := marking(person("Mario"))
	for _, r := range []detect.Analyzer{d, nil} {
		p := &detect.Pipeline{Recognizer: r}
		vs := views(t, "sono Mario")
		known := holding(key("name", "mario")).state.Known()
		spans, err := p.Recognize(context.Background(), detect.ModeKnown, vs, detect.Request{Kinds: named, Known: known})
		if err != nil {
			t.Fatal(err)
		}
		got, _, _ := p.Find(vs, spans, scan(t, p, vs, ruled(t, nil)), known, near)
		expect(t, "with known", vs[0], got[0], name("Mario"))
	}
	if n := len(d.asked()); n != 0 {
		t.Errorf("%d requests with known", n)
	}
}
