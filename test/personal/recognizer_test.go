// The fake recognizer is held to the page of the contract, docs/reference/recognizer-contract.md: what it accepts,
// what it refuses and how it writes what it was told to find.
package personal_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/personal"
)

type object = map[string]any

func address(r *personal.Recognizer) string {
	return strings.TrimPrefix(r.Env()[0], "PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_ADDRESS=")
}

func call(t *testing.T, r *personal.Recognizer, method, path, contentType string, body io.Reader) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, address(r)+path, body)
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, data
}

func post(t *testing.T, r *personal.Recognizer, body []byte) (int, []byte) {
	t.Helper()
	return call(t, r, http.MethodPost, "/v2/analyze", "application/json", bytes.NewReader(body))
}

func request(texts, kinds []string, more object) []byte {
	body := object{"texts": texts, "kinds": kinds}
	maps.Copy(body, more)
	data, _ := json.Marshal(body)
	return data
}

type part struct {
	Start, End int
	Role       string
	Canonical  string
}

type finding struct {
	Start, End int
	Kind       string
	Canonical  string
	Parts      []part
}

type result struct {
	Findings []finding
	Verdicts []string
}

func ask(t *testing.T, r *personal.Recognizer, text string, kinds []string, more object) result {
	t.Helper()
	status, data := post(t, r, request([]string{text}, kinds, more))
	var answer struct {
		Digest  string
		Model   struct{ Name, Digest string }
		Results []result
	}
	if err := json.Unmarshal(data, &answer); err != nil || status != 200 || len(answer.Results) != 1 ||
		len(answer.Digest) != 71 || len(answer.Model.Digest) != 71 || answer.Model.Name == "" {
		t.Fatalf("status %d, %s", status, data)
	}
	return answer.Results[0]
}

type errorOf struct{ Code, Message, Value string }

func refused(t *testing.T, r *personal.Recognizer, status int, body []byte) errorOf {
	t.Helper()
	got, data := post(t, r, body)
	var answer struct{ Error errorOf }
	if err := json.Unmarshal(data, &answer); err != nil || got != status {
		t.Fatalf("status %d, not %d: %s", got, status, data)
	}
	return answer.Error
}

func candidate(start, end int) object { return object{"start": start, "end": end, "mark": "known"} }

func TestRecognizerCatalogue(t *testing.T) {
	r := personal.NewRecognizer(t)
	type info struct {
		Contract  string
		Engine    struct{ Name, Version string }
		Digest    string
		Languages map[string]struct{ Roles, Similar *bool }
		Countries []string
		Kinds     map[string]struct {
			Level               string
			Measured, Countries []string
		}
		Limits map[string]int
	}
	read := func() (i info) {
		t.Helper()
		status, data := call(t, r, http.MethodGet, "/v2/info", "", nil)
		if err := json.Unmarshal(data, &i); err != nil || status != 200 {
			t.Fatalf("status %d, %s", status, data)
		}
		return i
	}
	i := read()
	if !strings.HasPrefix(i.Contract, "2.") || i.Engine.Name == "" || i.Engine.Version == "" || len(i.Digest) != 71 {
		t.Errorf("contract %q, engine %+v, digest %q", i.Contract, i.Engine, i.Digest)
	}
	if got := slices.Sorted(maps.Keys(i.Languages)); !slices.Equal(got, []string{"de", "en", "es", "fr", "it"}) {
		t.Errorf("languages %v", got)
	}
	if !slices.Equal(i.Countries, []string{"DE", "ES", "FR", "GB", "IT", "US"}) {
		t.Errorf("countries %v", i.Countries)
	}
	want := strings.Fields(`account address bank_account card coordinates date email id_code identity_document ` +
		`network_address organization person phone place secret tax_code url vat vehicle`)
	if got := slices.Sorted(maps.Keys(i.Kinds)); !slices.Equal(got, want) {
		t.Errorf("kinds %v", got)
	}
	for name, k := range i.Kinds {
		national := slices.Contains([]string{"tax_code", "vat", "identity_document"}, name)
		if (k.Level == "measured") != (len(k.Measured) > 0) || (k.Level != "measured" && k.Level != "declared") || (len(k.Countries) > 0) != national {
			t.Errorf("%s: %+v", name, k)
		}
	}
	limits := map[string]int{"max_body_bytes": 1048576, "max_texts": 256, "max_text_chars": 20000,
		"max_total_chars": 20000, "max_candidates": 4096}
	if !maps.Equal(i.Limits, limits) {
		t.Errorf("limits %v", i.Limits)
	}

	c := personal.DefaultCatalogue()
	c.Digest = "sha256:" + strings.Repeat("e", 64)
	c.Countries = []string{"IT"}
	delete(c.Kinds, "vehicle")
	delete(c.Languages, "de")
	r.Catalogue(c)
	if i := read(); i.Digest != c.Digest || len(i.Countries) != 1 || len(i.Kinds) != 18 || len(i.Languages) != 4 {
		t.Errorf("the catalogue was not changed: %+v", i)
	}
	if e := refused(t, r, 400, request([]string{"ok"}, []string{"vehicle"}, nil)); e.Code != "unknown_kind" {
		t.Errorf("%+v", e)
	}
	if len(personal.DefaultCatalogue().Kinds) != 19 {
		t.Error("a change reached the default catalogue")
	}

	// The paths of version 1 still answer, for the suites that run a Pandokos of that contract.
	r.Person("Mario Rossi")
	status, data := call(t, r, http.MethodPost, "/v1/analyze", "application/json", strings.NewReader(`{"texts":["io, Mario Rossi"]}`))
	if status != 200 || !bytes.Contains(data, []byte(`"kind":"person"`)) {
		t.Errorf("version 1: %d %s", status, data)
	}
	if status, _ := call(t, r, http.MethodGet, "/v2/other", "", nil); status != 404 {
		t.Errorf("another path: %d", status)
	}
}

// TestRecognizerRequests sends the requests of T-2727 that need no model.
func TestRecognizerRequests(t *testing.T) {
	r := personal.NewRecognizer(t)
	ok, person := []string{"ok"}, []string{"person"}
	for _, x := range []struct {
		kinds []string
		more  object
		want  errorOf
	}{
		{[]string{"person", "horoscope"}, nil, errorOf{"unknown_kind", "the recognizer does not know a kind", "horoscope"}},
		{person, object{"language": "pt"}, errorOf{"unknown_language", "the recognizer does not know the language", "pt"}},
		{person, object{"country": "PT"}, errorOf{"unknown_country", "the recognizer does not know the country", "PT"}},
		{[]string{"horoscope"}, object{"language": "pt", "country": "PT"}, errorOf{"unknown_language", "the recognizer does not know the language", "pt"}},
		{[]string{"tax_code"}, nil, errorOf{"country_required", "a kind needs a country", "tax_code"}},
	} {
		if e := refused(t, r, 400, request(ok, x.kinds, x.more)); e != x.want {
			t.Errorf("%+v, not %+v", e, x.want)
		}
	}
	r.Value("vat", "123")
	if got := ask(t, r, "VAT GB 123", []string{"vat"}, object{"country": "US"}); len(got.Findings) != 0 {
		t.Errorf("vat in US: %+v", got.Findings)
	}
	ask(t, r, "ok", []string{"id_code"}, nil)

	invalid := errorOf{Code: "invalid_request", Message: "the request is not valid"}
	for i, change := range []object{
		{"kinds": nil}, {"kinds": "person"}, {"kinds": []string{"person", "person"}}, {"kinds": []int{1}},
		{"kinds": []string{"Mario Rossi"}}, {"language": "italiano"}, {"language": nil}, {"country": "it"},
		{"country": "Mario Rossi"}, {"timeout_ms": 0}, {"timeout_ms": 1.5}, {"timeout_ms": 120001}, {"other": 1},
		{"texts": "ok"}, {"texts": []any{nil}}, {"candidates": []any{}}, {"candidates": []any{[]any{}, []any{}}},
		{"candidates": []any{[]any{object{"start": 0}}}},
	} {
		if e := refused(t, r, 400, request([]string{"Mario Rossi"}, person, change)); e != invalid {
			t.Errorf("change %d: %+v", i, e)
		}
	}
	for _, body := range []string{`{"texts":["ok"]}`, `{"texts": [], "texts": [], "kinds": []}`, `{"texts":[],"kinds":[]} {}`,
		`{"texts":[NaN],"kinds":[]}`, "{\"texts\":[\"\xff\"],\"kinds\":[]}", `[]`} {
		if e := refused(t, r, 400, []byte(body)); e != invalid {
			t.Errorf("%q: %+v", body, e)
		}
	}
	for i, x := range [][3]any{{0, 6, "maybe"}, {0, 0, "known"}, {3, 2, "known"}, {-1, 3, "known"}, {0, 99, "known"},
		{true, 3, "known"}, {5, 6, "known"}, {12, 14, "known"}} {
		more := object{"candidates": [][]object{{{"start": x[0], "end": x[1], "mark": x[2]}}}}
		if e := refused(t, r, 400, request([]string{"Mario Rossi 12"}, person, more)); e != invalid {
			t.Errorf("candidate %d: %+v", i, e)
		}
	}
	two := func(a, b object) []byte {
		return request([]string{"Mario Rossi"}, person, object{"candidates": [][]object{{a, b}}})
	}
	if got := ask(t, r, "Mario Rossi", person, object{"candidates": [][]object{{candidate(0, 5), candidate(6, 11)}}}); len(got.Verdicts) != 2 {
		t.Errorf("verdicts %v", got.Verdicts)
	}
	for _, wrong := range [][]byte{two(candidate(6, 11), candidate(0, 5)), two(candidate(0, 5), candidate(0, 5)), two(candidate(0, 5), candidate(4, 11))} {
		if e := refused(t, r, 400, wrong); e != invalid {
			t.Errorf("%+v", e)
		}
	}
	similar := object{"candidates": [][]object{{{"start": 0, "end": 5, "mark": "similar"}}}}
	if e := refused(t, r, 400, request([]string{"Mario"}, person, similar)); e.Code != "similar_unavailable" {
		t.Errorf("%+v", e)
	}

	var many []object
	for i := range 4097 {
		many = append(many, candidate(2*i, 2*i+1))
	}
	for i, body := range [][]byte{
		request([]string{strings.Repeat("a", 20001)}, person, nil),
		request([]string{strings.Repeat("a", 10001), strings.Repeat("a", 10000)}, person, nil),
		request(make([]string, 257), person, nil),
		request([]string{strings.Repeat("a ", 4097)}, person, object{"candidates": [][]object{many}}),
		request([]string{strings.Repeat("a", 1<<20)}, person, nil),
	} {
		if e := refused(t, r, 413, body); e.Code != "too_large" {
			t.Errorf("over limit %d: %+v", i, e)
		}
	}
	// A body whose length is not declared.
	if status, data := call(t, r, http.MethodPost, "/v2/analyze", "application/json", io.MultiReader(bytes.NewReader(request(ok, person, nil)))); status != 413 {
		t.Errorf("chunked: %d %s", status, data)
	}
	if status, _ := call(t, r, http.MethodPost, "/v2/analyze", "text/plain", strings.NewReader(`{}`)); status != 415 {
		t.Errorf("text/plain: %d", status)
	}
	if status, _ := call(t, r, http.MethodGet, "/v2/analyze", "", nil); status != 405 {
		t.Errorf("GET: %d", status)
	}
	if status, _ := call(t, r, http.MethodPost, "/v2/info", "application/json", strings.NewReader(`{}`)); status != 405 {
		t.Errorf("POST of the description: %d", status)
	}
}

func TestRecognizerFindings(t *testing.T) {
	r := personal.NewRecognizer(t)
	it := object{"language": "it", "country": "IT"}
	text := "😀 Mario De Luca, via Rosa 3, Roma; tel 06 123"
	at := func(s string) (int, int) {
		before, _, ok := strings.Cut(text, s)
		if !ok {
			t.Fatalf("%q is not in the text", s)
		}
		start := len([]rune(before))
		return start, start + len([]rune(s))
	}
	found := func(s, kind, canonical string) finding {
		start, end := at(s)
		return finding{Start: start, End: end, Kind: kind, Canonical: canonical}
	}
	piece := func(s, role string) part {
		start, end := at(s)
		return part{Start: start, End: end, Role: role}
	}
	check := func(name string, got result, want ...finding) {
		t.Helper()
		if fmt.Sprint(got.Findings) != fmt.Sprint(want) {
			t.Errorf("%s: %+v, not %+v", name, got.Findings, want)
		}
	}
	r.Person("Mario De Luca", personal.Part{Text: "Mario", Role: "given"}, personal.Part{Text: "De Luca", Role: "family"})
	r.Address("via Rosa 3")
	r.Value("place", "Roma")
	r.Value("organization", "Rosa")
	r.Canonical("phone", "06 123", "+3906123")

	person := found("Mario De Luca", "person", "")
	person.Parts = []part{piece("Mario", "given"), piece("De Luca", "family")}
	all := []string{"person", "address", "place", "organization", "phone"}
	got := ask(t, r, text, all, it)
	check("every kind, the longer of two that overlap", got, person, found("via Rosa 3", "address", ""),
		found("Roma", "place", ""), found("06 123", "phone", "+3906123"))
	if got.Verdicts != nil {
		t.Errorf("verdicts without candidates: %v", got.Verdicts)
	}
	check("the kinds asked alone", ask(t, r, text, []string{"organization"}, it), found("Rosa", "organization", ""))

	// Without a language no first name is told from a surname.
	unknown := person
	unknown.Parts = []part{piece("Mario", "name"), piece("De Luca", "name")}
	check("no language", ask(t, r, text, []string{"person"}, nil), unknown)

	// A word the caller points at.
	word := func(s string) object { return candidate(at(s)) }
	r.NotAName("Luca")
	got = ask(t, r, text, all, object{"language": "it", "country": "IT",
		"candidates": [][]object{{word("Luca"), word("Rosa"), word("Roma")}}})
	if want := []string{"not_a_name", "not_a_name", "name"}; !slices.Equal(got.Verdicts, want) {
		t.Errorf("verdicts %v, not %v", got.Verdicts, want)
	}
	check("a name is found of no other kind, and a word of an address stays in it", got, person,
		found("via Rosa 3", "address", ""), found("06 123", "phone", "+3906123"))

	// A person told without parts has one for each word, however it was told.
	r.Value("person", "Anna, Conti")
	status, data := post(t, r, request([]string{"Anna, Conti"}, []string{"person"}, it))
	if status != 200 || !bytes.Contains(data, []byte(`"parts":[{"start":0,"end":4,"role":"name"},{"start":6,"end":11,"role":"name"}]`)) {
		t.Errorf("%d %s", status, data)
	}
}

func TestRecognizerDownAndAsked(t *testing.T) {
	r := personal.NewRecognizer(t)
	r.Down(true)
	if e := refused(t, r, 503, request([]string{"ok"}, []string{"person"}, nil)); e.Code != "not_ready" {
		t.Errorf("%+v", e)
	}
	if status, _ := call(t, r, http.MethodGet, "/v2/info", "", nil); status != 503 {
		t.Errorf("the description of one that is down: %d", status)
	}
	r.Down(false)
	ask(t, r, "Mario", []string{"person", "email"}, object{"language": "it", "country": "IT",
		"candidates": [][]object{{candidate(0, 5)}}})
	want := []personal.Asked{{Kinds: []string{"person", "email"}, Language: "it", Country: "IT", Texts: 1, Candidates: 1}}
	if got := r.Asked(); !reflect.DeepEqual(got, want) {
		t.Errorf("asked %+v", got)
	}
}

// A test says the verdict of a word, at a place and for a mark; the fake keeps what it was asked about.
func TestRecognizerJudges(t *testing.T) {
	r := personal.NewRecognizer(t)
	r.Judge("", "Giovani", "similar", "misspelled")
	r.Judge("ho visto ", "Rosa", "known", "not_a_name")
	r.Judge("", "Anna", "", "not_a_name")
	r.Judge("cara ", "Anna", "known", "name") // the later of two that hold
	text := "Rosa, ho visto Rosa; Giovani, Anna, cara Anna"
	at := func(before, word, mark string) object {
		t.Helper()
		head, _, ok := strings.Cut(text, before+word)
		if !ok {
			t.Fatalf("%q is not in the text", before+word)
		}
		start := len(head + before)
		return object{"start": start, "end": start + len(word), "mark": mark}
	}
	got := ask(t, r, text, []string{}, object{"language": "it", "candidates": [][]object{{
		at("", "Rosa", "known"), at("visto ", "Rosa", "known"), at("", "Giovani", "similar"), at("", "Anna", "similar"),
		at("cara ", "Anna", "known")}}})
	want := []string{"name", "not_a_name", "misspelled", "not_a_name", "name"}
	if !slices.Equal(got.Verdicts, want) {
		t.Errorf("verdicts %v, not %v", got.Verdicts, want)
	}
	// A verdict for one mark says nothing of the other.
	got = ask(t, r, "Giovani", []string{}, object{"candidates": [][]object{{candidate(0, 7)}}})
	if !slices.Equal(got.Verdicts, []string{"name"}) {
		t.Errorf("a known word: %v", got.Verdicts)
	}
	// A question that is refused was not answered: nothing of it is kept.
	similar := object{"candidates": [][]object{{{"start": 0, "end": 7, "mark": "similar"}}}}
	if e := refused(t, r, 400, request([]string{"Giovani"}, []string{}, similar)); e.Code != "similar_unavailable" {
		t.Errorf("%+v", e)
	}
	sent := []personal.Marked{{"Rosa", "known"}, {"Rosa", "known"}, {"Giovani", "similar"}, {"Anna", "similar"},
		{"Anna", "known"}, {"Giovani", "known"}}
	if got := r.Marked(); !slices.Equal(got, sent) {
		t.Errorf("sent %v, not %v", got, sent)
	}
}

// A misspelled word with a finding of another kind over it is a name, as one judged name is.
func TestRecognizerMisspelledInAFinding(t *testing.T) {
	r := personal.NewRecognizer(t)
	r.Value("organization", "Chiarra")
	r.Judge("", "Chiarra", "similar", "misspelled")
	got := ask(t, r, "Chiarra", []string{"organization"},
		object{"language": "it", "candidates": [][]object{{{"start": 0, "end": 7, "mark": "similar"}}}})
	if len(got.Findings) != 0 || !slices.Equal(got.Verdicts, []string{"misspelled"}) {
		t.Errorf("%+v", got)
	}
}
