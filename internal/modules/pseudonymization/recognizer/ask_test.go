package recognizer_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/requestid"
)

// sentMembers are the members of the body the fake received, without timeout_ms, which is returned apart.
func sentMembers(t *testing.T, body []byte) (map[string]any, float64) {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatal(err)
	}
	ms, ok := m["timeout_ms"].(float64)
	if !ok {
		t.Fatalf("no timeout_ms in %s", body)
	}
	delete(m, "timeout_ms")
	return m, ms
}

// TestAskRequest is T-2745: the body of a request member by member, the time left, the two paths.
func TestAskRequest(t *testing.T) {
	ctx := context.Background()
	f := newStub(t)
	c, _, seen := client(t, f.URL)

	t.Run("every member", func(t *testing.T) {
		f.set(func(r *stub) {
			r.answer = replyOf(digestA, `{"findings":[],"verdicts":["name","not_a_name"]}`, `{"findings":[],"verdicts":[]}`)
		})
		id := requestid.New()
		// The candidates are byte offsets; they are sent in code points.
		_, err := c.Ask(ctx, recognizer.Question{
			Texts: []string{"😀 è Rosa De Luca <b>", "ok"}, Kinds: []string{"person", "phone"}, Language: "it", Country: "IT",
			Candidates: [][]recognizer.Candidate{{{Start: 8, End: 12}, {Start: 13, End: 20}}, {}},
		}, recognizer.WithRequestID(id))
		if err != nil {
			t.Fatalf("Ask: %v", err)
		}
		r := f.received()
		if r.Method != http.MethodPost || r.Path != pathAnalyze || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("%s %s with %q", r.Method, r.Path, r.Header.Get("Content-Type"))
		}
		if got := r.Header.Get(requestid.Header); got != id {
			t.Errorf("the request ID sent is %q, want %q", got, id)
		}
		got, _ := sentMembers(t, r.Body)
		var want map[string]any
		_ = json.Unmarshal([]byte(`{"texts":["😀 è Rosa De Luca <b>","ok"],"kinds":["person","phone"],"language":"it","country":"IT",
			"candidates":[[{"start":4,"end":8,"mark":"known"},{"start":9,"end":16,"mark":"known"}],[]]}`), &want)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("sent %v, want %v", got, want)
		}
	})

	t.Run("nothing optional", func(t *testing.T) {
		for name, q := range map[string]recognizer.Question{
			"nil":                    {},
			"empty candidate arrays": {Candidates: [][]recognizer.Candidate{}},
		} {
			f.set(func(r *stub) { r.answer = replyOf(digestA) })
			if _, err := c.Ask(ctx, q); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			got, _ := sentMembers(t, f.received().Body)
			if want := map[string]any{"texts": []any{}, "kinds": []any{}}; !reflect.DeepEqual(got, want) {
				t.Errorf("%s: sent %v", name, got)
			}
		}
		f.set(func(r *stub) { r.answer = replyOf(digestA, found()) })
		q := question([]string{"person"}, "ok")
		q.Candidates = [][]recognizer.Candidate{nil}
		if _, err := c.Ask(ctx, q); err != nil {
			t.Fatalf("no candidate in any text: %v", err)
		}
		if got, _ := sentMembers(t, f.received().Body); got["candidates"] != nil {
			t.Errorf("sent %v", got)
		}
		if v := f.received().Header.Get(requestid.Header); v != "" {
			t.Errorf("a request ID %q that was not given", v)
		}
	})

	t.Run("the info path", func(t *testing.T) {
		if _, err := c.Info(ctx); err != nil {
			t.Fatal(err)
		}
		if r := f.received(); r.Method != http.MethodGet || r.Path != pathInfo || len(r.Body) != 0 {
			t.Errorf("%s %s", r.Method, r.Path)
		}
	})

	if got := seen.all(); slices.ContainsFunc(got, func(o string) bool { return o != "ok" }) || len(got) != 4 {
		t.Errorf("observed %v, want one ok for each question", got)
	}

	// timeout_ms is the time left, of the context or of the request timeout, less 200 ms.
	for name, limit := range map[string]struct {
		request, deadline time.Duration
		left              float64
	}{"the request timeout": {3 * time.Second, 0, 3000}, "the deadline of the context": {30 * time.Second, 5 * time.Second, 5000}} {
		t.Run(name, func(t *testing.T) {
			ctx := ctx
			if limit.deadline > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, limit.deadline)
				defer cancel()
			}
			f := newStub(t)
			c, _, _ := client(t, f.URL, func(o *recognizer.Options) { o.RequestTimeout = limit.request })
			if _, err := c.Ask(ctx, question(nil, "ok")); err != nil {
				t.Fatalf("Ask: %v", err)
			}
			if _, ms := sentMembers(t, f.received().Body); ms > limit.left-200 || ms < limit.left-1200 {
				t.Errorf("timeout_ms %v with %v ms left", ms, limit.left)
			}
		})
	}
}

// TestAskNotSent: a question that cannot be written in the contract, or that is over the limit of a body, sends
// nothing.
func TestAskNotSent(t *testing.T) {
	f := newStub(t)
	c, _, _ := client(t, f.URL, func(o *recognizer.Options) { o.MaxRequestBytes = 1024 })
	one := func(c ...recognizer.Candidate) [][]recognizer.Candidate { return [][]recognizer.Candidate{c} }
	for name, candidates := range map[string][][]recognizer.Candidate{
		"not as long as the texts": {{}, {}},
		"outside the text":         one(recognizer.Candidate{Start: 0, End: 9}),
		"before the text":          one(recognizer.Candidate{Start: -1, End: 2}),
		"empty":                    one(recognizer.Candidate{Start: 2, End: 2}),
		"inside a character":       one(recognizer.Candidate{Start: 1, End: 4}),
		"overlapping":              one(recognizer.Candidate{Start: 0, End: 4}, recognizer.Candidate{Start: 3, End: 5}),
	} {
		_, err := c.Ask(context.Background(), recognizer.Question{Texts: []string{"è Anna"}, Candidates: candidates})
		if !errors.Is(err, recognizer.ErrRefused) {
			t.Errorf("%s: %v, want ErrRefused", name, err)
		}
	}
	_, err := c.Ask(context.Background(), question(nil, strings.Repeat("a", 1100)))
	if !errors.Is(err, recognizer.ErrTooLarge) {
		t.Errorf("%v, want ErrTooLarge", err)
	}
	if info, answer := f.counts(); info+answer != 0 {
		t.Errorf("%d requests were sent", info+answer)
	}
}

// TestAskAnswer is T-2746: code points become bytes, with characters outside the first plane and combining marks.
func TestAskAnswer(t *testing.T) {
	texts := []string{"😀 Sono Jose\u0301 De Luca, tel. 342", "𝔸 👨‍👩‍👧 via Roma 5 e\u0300 Anna", ""}
	// at returns the byte offsets of sub in text i, and its code points as a finding or a part writes them.
	at := func(i int, sub string) (from, to, cpFrom, cpTo int) { return byteSpan(t, texts[i], sub) }
	var nameStart, nameEnd, givenStart, givenEnd, familyStart, familyEnd [2]int // bytes, code points
	set := func(i int, sub string, start, end *[2]int) {
		start[0], end[0], start[1], end[1] = at(i, sub)
	}
	set(0, "Jose\u0301 De Luca", &nameStart, &nameEnd)
	set(0, "Jose\u0301", &givenStart, &givenEnd)
	set(0, "De Luca", &familyStart, &familyEnd)
	phoneFrom, phoneTo, phoneCPFrom, phoneCPTo := at(0, "342")
	addressFrom, addressTo, addressCPFrom, addressCPTo := at(1, "via Roma 5")
	annaFrom, annaTo, annaCPFrom, annaCPTo := at(1, "Anna")

	part := func(start, end [2]int, more string) string {
		return strings.Replace(finding(start[1], end[1], "x", more), `,"kind":"x"`, "", 1)
	}
	f := newStub(t)
	f.set(func(r *stub) {
		r.answer = replyOf(digestA,
			`{"findings":[`+
				finding(nameStart[1], nameEnd[1], "person", `,"parts":[`+part(givenStart, givenEnd, `,"role":"given","canonical":"JOSÉ","later":1`)+
					`,`+part(familyStart, familyEnd, `,"role":"family"`)+`],"later":[]`)+`,`+
				finding(phoneCPFrom, phoneCPTo, "phone", `,"canonical":"+39342"`)+`],"later":true}`,
			found(finding(addressCPFrom, addressCPTo, "address", ""),
				finding(annaCPFrom, annaCPTo, "person", `,"parts":[`+part([2]int{0, annaCPFrom}, [2]int{0, annaCPTo}, `,"role":"name"`)+`]`)),
			found())
	})
	c, _, _ := client(t, f.URL)
	got, err := c.Ask(context.Background(), question([]string{"person", "phone", "address"}, texts...))
	if err != nil {
		t.Fatalf("Ask: %v", err)
	}
	want := recognizer.Answer{Digest: digestA, Results: []recognizer.Result{
		{Findings: []recognizer.Finding{
			{Start: nameStart[0], End: nameEnd[0], Kind: "person", Parts: []recognizer.Part{
				{Start: givenStart[0], End: givenEnd[0], Role: recognizer.Given, Canonical: "JOSE\u0301"},
				{Start: familyStart[0], End: familyEnd[0], Role: recognizer.Family},
			}},
			{Start: phoneFrom, End: phoneTo, Kind: "phone", Canonical: "+39342"},
		}},
		{Findings: []recognizer.Finding{
			{Start: addressFrom, End: addressTo, Kind: "address"},
			{Start: annaFrom, End: annaTo, Kind: "person", Parts: []recognizer.Part{{Start: annaFrom, End: annaTo, Role: recognizer.Name}}},
		}},
		{},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}

	t.Run("verdicts and a title", func(t *testing.T) {
		f.set(func(r *stub) {
			r.answer = replyOf(digestA, `{"findings":[`+finding(0, 8, "person",
				`,"parts":[{"start":0,"end":3,"role":"title"},{"start":4,"end":8,"role":"name"}]`)+
				`],"verdicts":["name","misspelled","not_a_name"]}`)
		})
		q := question([]string{"person"}, "Dr. Anna a b c")
		q.Candidates = [][]recognizer.Candidate{{{Start: 4, End: 8}, {Start: 9, End: 10}, {Start: 11, End: 12}}}
		got, err := c.Ask(context.Background(), q)
		if err != nil {
			t.Fatal(err)
		}
		want := []recognizer.Verdict{recognizer.VerdictName, recognizer.VerdictMisspelled, recognizer.VerdictNotAName}
		if !slices.Equal(got.Results[0].Verdicts, want) {
			t.Errorf("verdicts %v", got.Results[0].Verdicts)
		}
		if p := got.Results[0].Findings[0].Parts; len(p) != 2 || p[0].Role != recognizer.Title {
			t.Errorf("parts %+v", p)
		}
	})
}

// TestAskInvalid is T-2746: each broken answer is invalid_response and gives no finding.
func TestAskInvalid(t *testing.T) {
	const text = "Anna Neri, via Po 1" // 19 code points
	person := func(start, end int, parts string) string {
		return finding(start, end, "person", `,"parts":[`+parts+`]`)
	}
	anna := `{"start":0,"end":4,"role":"given"}`
	neri := `{"start":5,"end":9,"role":"family"}`
	address := finding(11, 19, "address", "")
	good := found(person(0, 9, anna+","+neri), address)
	asked := []string{"person", "address"}
	candidates := [][]recognizer.Candidate{{{Start: 0, End: 4}}}
	withVerdicts := func(v string) string { return `{"findings":[],"verdicts":` + v + `}` }
	f := newStub(t)
	c, _, _ := client(t, f.URL)
	ask := func(t *testing.T, body string, candidates [][]recognizer.Candidate) (recognizer.Answer, error) {
		t.Helper()
		f.set(func(r *stub) { r.answer = body })
		q := question(asked, text)
		q.Candidates = candidates
		return c.Ask(context.Background(), q)
	}
	if _, err := ask(t, replyOf(digestA, good), nil); err != nil {
		t.Fatalf("the good answer: %v", err)
	}
	if _, err := ask(t, replyOf(digestA, withVerdicts(`["name"]`)), candidates); err != nil {
		t.Fatalf("the good answer with verdicts: %v", err)
	}
	for name, body := range map[string]string{
		"not JSON":                 "<html>",
		"null":                     "null",
		"a second document":        replyOf(digestA, good) + "{}",
		"no results":               `{"digest":"` + digestA + `"}`,
		"too few results":          replyOf(digestA),
		"too many results":         replyOf(digestA, good, good),
		"no digest":                `{"results":[` + good + `]}`,
		"a digest of another form": replyOf("sha256:abc", good),
		"no findings":              replyOf(digestA, `{}`),
		"null findings":            replyOf(digestA, `{"findings":null}`),
		"no start":                 replyOf(digestA, found(`{"end":4,"kind":"address"}`)),
		"no end":                   replyOf(digestA, found(`{"start":4,"kind":"address"}`)),
		"no kind":                  replyOf(digestA, found(`{"start":0,"end":4}`)),
		"a negative start":         replyOf(digestA, found(finding(-1, 4, "address", ""))),
		"an empty finding":         replyOf(digestA, found(finding(4, 4, "address", ""))),
		"past the text":            replyOf(digestA, found(finding(11, 20, "address", ""))),
		"overlapping":              replyOf(digestA, found(finding(0, 6, "address", ""), finding(5, 9, "address", ""))),
		"out of order":             replyOf(digestA, found(address, finding(0, 4, "address", ""))),
		"a kind not asked":         replyOf(digestA, found(finding(0, 4, "phone", ""))),
		"an empty canonical":       replyOf(digestA, found(finding(0, 4, "address", `,"canonical":""`))),
		"another word as a name":   replyOf(digestA, found(person(0, 9, `{"start":0,"end":4,"role":"given","canonical":"Eve"},`+neri))),
		"more than the name":       replyOf(digestA, found(person(0, 9, `{"start":0,"end":4,"role":"given","canonical":"Anna, IBAN XX00"},`+neri))),
		"a person without parts":   replyOf(digestA, found(finding(0, 4, "person", ""))),
		"empty parts":              replyOf(digestA, found(person(0, 4, ""))),
		"a title alone":            replyOf(digestA, found(person(0, 4, `{"start":0,"end":4,"role":"title"}`))),
		"parts of an address":      replyOf(digestA, found(finding(0, 4, "address", `,"parts":[`+anna+`]`))),
		"a part before":            replyOf(digestA, found(person(5, 9, anna))),
		"a part after":             replyOf(digestA, found(person(0, 4, neri))),
		"a part past its finding":  replyOf(digestA, found(person(0, 7, neri))),
		"parts out of order":       replyOf(digestA, found(person(0, 9, neri+","+anna))),
		"parts overlapping":        replyOf(digestA, found(person(0, 9, anna+`,{"start":3,"end":9,"role":"family"}`))),
		"an empty part":            replyOf(digestA, found(person(0, 9, `{"start":0,"end":0,"role":"given"}`))),
		"a part without a start":   replyOf(digestA, found(person(0, 9, `{"end":4,"role":"given"}`))),
		"a part without a role":    replyOf(digestA, found(person(0, 9, `{"start":0,"end":4}`))),
		"another role":             replyOf(digestA, found(person(0, 9, `{"start":0,"end":4,"role":"nickname"}`))),
		"verdicts not asked":       replyOf(digestA, withVerdicts(`[]`)),
	} {
		t.Run(name, func(t *testing.T) {
			got, err := ask(t, body, nil)
			if !errors.Is(err, recognizer.ErrInvalidResponse) || recognizer.Outcome(err) != "invalid_response" || got.Results != nil {
				t.Errorf("%v with %+v", err, got.Results)
			}
		})
	}
	for name, result := range map[string]string{
		"no verdicts": found(), "too few": withVerdicts(`[]`), "too many": withVerdicts(`["name","name"]`),
		"another verdict": withVerdicts(`["perhaps"]`), "a null verdict": withVerdicts(`[null]`),
	} {
		t.Run("verdicts: "+name, func(t *testing.T) {
			got, err := ask(t, replyOf(digestA, result), candidates)
			if !errors.Is(err, recognizer.ErrInvalidResponse) || got.Results != nil {
				t.Errorf("%v with %+v", err, got.Results)
			}
		})
	}
	for name, contentType := range map[string]string{"another content type": "text/plain", "no content type": ""} {
		t.Run(name, func(t *testing.T) {
			other := newFake(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
				w.Header()["Content-Type"] = nil
				if contentType != "" {
					w.Header().Set("Content-Type", contentType)
				}
				_, _ = io.WriteString(w, replyOf(digestA, good))
			})
			c, _, _ := client(t, other.URL)
			if _, err := c.Ask(context.Background(), question(asked, text)); !errors.Is(err, recognizer.ErrInvalidResponse) {
				t.Errorf("%v, want ErrInvalidResponse", err)
			}
		})
	}
	t.Run("over 4 MiB", func(t *testing.T) {
		body := replyOf(digestA, good)
		if _, err := ask(t, body+strings.Repeat(" ", 3<<20), nil); err != nil {
			t.Errorf("3 MiB: %v", err)
		}
		if _, err := ask(t, body+strings.Repeat(" ", 4<<20+1-len(body)), nil); !errors.Is(err, recognizer.ErrInvalidResponse) {
			t.Errorf("over: %v", err)
		}
	})
}

// replySeeds are answers of /v2/analyze, good and broken, that FuzzDecode starts from.
func replySeeds() []string {
	person := finding(2, 6, "person", `,"parts":[{"start":2,"end":6,"role":"name"}]`)
	good := `{"findings":[` + person + `],"verdicts":["name"]}`
	return []string{
		replyOf(digestA, good), replyOf(digestA), replyOf(digestA, good, good), "null", "", `{"results":[`,
		replyOf(digestA, `{"findings":[`+person+","+person+`],"verdicts":["name"]}`),
		replyOf(digestA, `{"findings":[`+finding(-1, 99, "person", "")+`],"verdicts":[3]}`),
		replyOf(digestA, `{"findings":[`+finding(0, 1, "address", `,"canonical":"x"`)+`],"verdicts":["not_a_name"]}`),
	}
}

// fuzzAsk is the part of FuzzDecode for version 2, T-2746: whatever the body of an answer, Ask returns findings that
// are inside the text, sorted and not overlapping, of a kind asked, with as many verdicts as candidates, or no result.
func fuzzAsk(t *testing.T, u *url.URL, body string) {
	t.Helper()
	const text = "è Anna 😀"
	c := recognizer.New(recognizer.Options{Address: u, RequestTimeout: time.Minute, MaxRequestBytes: 262144,
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}},
				Body: io.NopCloser(bytes.NewReader([]byte(body)))}, nil
		})})
	q := question([]string{"person", "address"}, text)
	q.Candidates = [][]recognizer.Candidate{{{Start: 3, End: 7}}}
	got, err := c.Ask(context.Background(), q)
	if err != nil {
		if !errors.Is(err, recognizer.ErrInvalidResponse) || got.Results != nil {
			t.Fatalf("%q: %v with %+v", body, err, got.Results)
		}
		return
	}
	if len(got.Results) != 1 || len(got.Results[0].Verdicts) != 1 {
		t.Fatalf("%q: %+v", body, got.Results)
	}
	end := 0
	for _, s := range got.Results[0].Findings {
		if s.Start < end || s.End <= s.Start || s.End > len(text) || !utf8.ValidString(text[s.Start:s.End]) ||
			!slices.Contains(q.Kinds, s.Kind) || (s.Kind == "person") != (len(s.Parts) > 0) {
			t.Fatalf("%q: finding %+v", body, s)
		}
		end = s.End
		at := s.Start
		for _, p := range s.Parts {
			if p.Start < at || p.End <= p.Start || p.End > s.End || !utf8.ValidString(text[p.Start:p.End]) {
				t.Fatalf("%q: part %+v", body, p)
			}
			at = p.End
		}
	}
}
