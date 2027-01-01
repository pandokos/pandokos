package personal

import (
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode"
	"unicode/utf8"
)

// Recognizer is a recognizer of personal data that finds what it is told to find and nothing else, so that a suite
// needs no model. It speaks version 2 of the contract (docs/reference/recognizer-contract.md) and, on the paths
// of /v1/, version 1.
type Recognizer struct {
	srv       *httptest.Server
	tb        testing.TB
	mu        sync.Mutex
	marks     []mark
	verdicts  []verdict
	catalogue Catalogue
	down      bool
	asked     []Asked
	marked    []Marked
}

// verdict is what a test said of a word; before is what stands before it, and mark is "" for any.
type verdict struct{ before, word, mark, say string }

type mark struct {
	text, kind, canonical string
	parts                 []Part
}

// Part is a word of a person's name, as registered: Role is given, family, name or title.
type Part struct{ Text, Role string }

// Catalogue is what /v2/info lists and a test can change.
type Catalogue struct {
	Digest    string                     `json:"digest"`
	Languages map[string]CatalogLanguage `json:"languages"`
	Countries []string                   `json:"countries"`
	Kinds     map[string]CatalogKind     `json:"kinds"`
}

// CatalogLanguage says what a language with lists of names allows.
type CatalogLanguage struct {
	Roles   bool `json:"roles"`
	Similar bool `json:"similar"`
}

// CatalogKind is a kind of the catalogue. Countries is set for a national kind alone.
type CatalogKind struct {
	Level     string   `json:"level"`
	Measured  []string `json:"measured,omitempty"`
	Countries []string `json:"countries,omitempty"`
}

// Asked is what one request of /v2/analyze asked for, without its texts.
type Asked struct {
	Kinds             []string
	Language, Country string
	Texts, Candidates int
}

// Marked is a candidate of a request of /v2/analyze: the word it points at and its mark.
type Marked struct{ Word, Mark string }

// DefaultCatalogue is the catalogue a Recognizer starts with, a new one at every call.
func DefaultCatalogue() Catalogue {
	c := Catalogue{Digest: "sha256:" + strings.Repeat("d", 64), Languages: map[string]CatalogLanguage{},
		Countries: []string{"DE", "ES", "FR", "GB", "IT", "US"}, Kinds: map[string]CatalogKind{}}
	for _, l := range []string{"de", "en", "es", "fr", "it"} {
		c.Languages[l] = CatalogLanguage{Roles: true, Similar: true}
	}
	for _, k := range strings.Fields("bank_account date organization account secret network_address url coordinates vehicle") {
		c.Kinds[k] = CatalogKind{Level: "declared"}
	}
	pairs := []string{"de-DE", "en-GB", "en-US", "es-ES", "fr-FR", "it-IT"}
	for _, k := range strings.Fields("person address place email phone card id_code") {
		c.Kinds[k] = CatalogKind{Level: "measured", Measured: slices.Clone(pairs)}
	}
	c.Kinds["tax_code"] = CatalogKind{Level: "measured", Measured: slices.Clone(pairs), Countries: slices.Clone(c.Countries)}
	c.Kinds["vat"] = CatalogKind{Level: "measured", Measured: []string{"de-DE", "en-GB", "es-ES", "fr-FR", "it-IT"},
		Countries: []string{"DE", "ES", "FR", "GB", "IT"}}
	c.Kinds["identity_document"] = CatalogKind{Level: "declared", Countries: []string{"ES", "FR", "GB", "US"}}
	return c
}

// NewRecognizer starts one on loopback; it is stopped when the test ends.
func NewRecognizer(tb testing.TB) *Recognizer {
	tb.Helper()
	r := &Recognizer{tb: tb, catalogue: DefaultCatalogue()}
	r.srv = httptest.NewServer(http.HandlerFunc(r.serve))
	tb.Cleanup(r.srv.Close)
	return r
}

// Env configures a process to use it.
func (r *Recognizer) Env() []string {
	return []string{"PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_ADDRESS=" + r.srv.URL}
}

// Value makes it find every occurrence of the text as a value of the kind, when that kind is asked. A person has
// the parts that Person gives it.
func (r *Recognizer) Value(kind, text string) {
	if kind == "person" {
		r.Person(text)
		return
	}
	r.add(mark{text: text, kind: kind})
}

// Canonical is Value for a value that a rule verified: the finding has the canonical form.
func (r *Recognizer) Canonical(kind, text, canonical string) {
	r.add(mark{text: text, kind: kind, canonical: canonical})
}

// Person makes it find the text as the name of a person, made of the parts in the order they are in the text.
// Without parts, each word that holds a letter is one, of the role name.
func (r *Recognizer) Person(text string, parts ...Part) {
	if len(parts) == 0 {
		for _, word := range strings.FieldsFunc(text, func(c rune) bool { return unicode.IsSpace(c) || c == ',' }) {
			if strings.ContainsFunc(word, unicode.IsLetter) {
				parts = append(parts, Part{word, "name"})
			}
		}
	}
	rest := text
	for _, p := range parts {
		var found bool
		if _, rest, found = strings.Cut(rest, p.Text); !found {
			r.tb.Error("a part is not in the person, or not in its order")
		}
	}
	r.add(mark{text: text, kind: "person", parts: parts})
}

// Address makes it find the text as an address.
func (r *Recognizer) Address(text string) { r.Value("address", text) }

// NotAName makes a candidate that is this word not a name; every candidate that no verdict was given for is one.
func (r *Recognizer) NotAName(word string) { r.Judge("", word, "", "not_a_name") }

// Judge makes say the verdict of a candidate that is this word, has this mark ("" for any) and has before standing
// before it in its text ("" for anywhere). Of two verdicts that hold, the later one is said. A known word is never
// misspelled.
func (r *Recognizer) Judge(before, word, mark, say string) {
	if !slices.Contains([]string{"", "known", "similar"}, mark) ||
		!slices.Contains([]string{"name", "misspelled", "not_a_name"}, say) || say == "misspelled" && mark != "similar" {
		r.tb.Error("the contract has no such mark or verdict")
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.verdicts = append(r.verdicts, verdict{before, word, mark, say})
}

// Marked are the candidates of the requests of /v2/analyze that were answered, in their order.
func (r *Recognizer) Marked() []Marked {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.marked)
}

// Catalogue changes what /v2/info lists, and so what a request may name.
func (r *Recognizer) Catalogue(c Catalogue) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.catalogue = c
}

// Down makes every path answer 503 not_ready, until it is called with false.
func (r *Recognizer) Down(down bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.down = down
}

// Asked is what the requests of /v2/analyze that were answered asked for, in their order.
func (r *Recognizer) Asked() []Asked {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.asked)
}

func (r *Recognizer) add(m mark) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.marks = append(r.marks, m)
}

// The limits of the contract.
const (
	maxBodyBytes  = 1 << 20
	maxTexts      = 256
	maxTextChars  = 20000
	maxTotalChars = 20000
	maxCandidates = 4096
	maxTimeoutMS  = 120000
)

// contractErrors are the status and the fixed message of each code the fake answers.
var contractErrors = map[string]struct {
	status  int
	message string
}{
	"unknown_kind":           {400, "the recognizer does not know a kind"},
	"unknown_language":       {400, "the recognizer does not know the language"},
	"unknown_country":        {400, "the recognizer does not know the country"},
	"country_required":       {400, "a kind needs a country"},
	"similar_unavailable":    {400, "similar words cannot be judged without a language that has lists of names"},
	"invalid_request":        {400, "the request is not valid"},
	"not_found":              {404, "no such path"},
	"method_not_allowed":     {405, "the method is not allowed"},
	"too_large":              {413, "the request is over a limit, or its length is not declared"},
	"unsupported_media_type": {415, "the content type is not application/json"},
	"not_ready":              {503, "the model is not loaded"},
}

// refusal is an error of the contract; value is a name the caller wrote, for the codes that give it back.
type refusal struct{ code, value string }

func answerJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func refuse(w http.ResponseWriter, e refusal) {
	x := contractErrors[e.code]
	body := map[string]string{"code": e.code, "message": x.message}
	if e.value != "" {
		body["value"] = e.value
	}
	answerJSON(w, x.status, map[string]any{"error": body})
}

func (r *Recognizer) serve(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	down := r.down
	r.mu.Unlock()
	methods := map[string]string{"/v2/info": http.MethodGet, "/v2/analyze": http.MethodPost}
	method, known := methods[req.URL.Path]
	switch {
	case !known && !strings.HasPrefix(req.URL.Path, "/v1/"):
		refuse(w, refusal{code: "not_found"})
	case known && req.Method != method:
		w.Header().Set("Allow", method)
		refuse(w, refusal{code: "method_not_allowed"})
	case down:
		refuse(w, refusal{code: "not_ready"})
	case !known:
		r.serveVersion1(w, req)
	case method == http.MethodGet:
		r.serveInfo(w)
	default:
		r.serveAnalyze(w, req)
	}
}

func (r *Recognizer) model() map[string]string {
	return map[string]string{"name": "canary", "digest": "sha256:" + strings.Repeat("c", 64)}
}

func (r *Recognizer) serveInfo(w http.ResponseWriter) {
	r.mu.Lock()
	defer r.mu.Unlock()
	answerJSON(w, http.StatusOK, struct {
		Contract string            `json:"contract"`
		Engine   map[string]string `json:"engine"`
		Model    map[string]string `json:"model"`
		Catalogue
		Limits map[string]int `json:"limits"`
	}{"2.0", map[string]string{"name": "pandokos-recognizer", "version": "2.0.0"}, r.model(), r.catalogue,
		map[string]int{"max_body_bytes": maxBodyBytes, "max_texts": maxTexts, "max_text_chars": maxTextChars,
			"max_total_chars": maxTotalChars, "max_candidates": maxCandidates}})
}

type candidate struct {
	start, end int // code points
	mark       string
}

type question struct {
	texts             []string
	kinds             []string
	language, country string
	candidates        [][]candidate // nil when the request has none
}

func (r *Recognizer) serveAnalyze(w http.ResponseWriter, req *http.Request) {
	if t, _, err := mime.ParseMediaType(req.Header.Get("Content-Type")); err != nil || t != "application/json" {
		refuse(w, refusal{code: "unsupported_media_type"})
		return
	}
	if req.ContentLength < 0 || req.ContentLength > maxBodyBytes {
		refuse(w, refusal{code: "too_large"})
		return
	}
	body, err := io.ReadAll(req.Body)
	if err != nil {
		refuse(w, refusal{code: "invalid_request"})
		return
	}
	q, code := decodeQuestion(body)
	if code != "" {
		refuse(w, refusal{code: code})
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if e := r.unknown(q); e.code != "" {
		refuse(w, e)
		return
	}
	asked := Asked{Kinds: q.kinds, Language: q.language, Country: q.country, Texts: len(q.texts)}
	results := []any{}
	for i, text := range q.texts {
		findings := r.find(text, q)
		result := map[string]any{}
		if q.candidates != nil {
			asked.Candidates += len(q.candidates[i])
			findings, result["verdicts"] = r.judge([]rune(text), findings, q.candidates[i])
		}
		result["findings"] = findings
		results = append(results, result)
	}
	r.asked = append(r.asked, asked)
	answerJSON(w, http.StatusOK, map[string]any{"digest": r.catalogue.Digest, "model": r.model(), "results": results})
}

// What a name of a kind, a language or a country looks like. One that does not is no name, and is not repeated.
var (
	kindName     = regexp.MustCompile(`^[a-z][a-z_]{0,39}$`)
	languageName = regexp.MustCompile(`^[a-z]{2,3}$`)
	countryName  = regexp.MustCompile(`^[A-Z]{2}$`)
)

// wellFormed reports whether body is one JSON value that has no null and no member written twice.
func wellFormed(body []byte) bool {
	d := json.NewDecoder(bytes.NewReader(body))
	var value func() bool
	value = func() bool {
		t, err := d.Token()
		if err != nil || t == nil {
			return false
		}
		open, ok := t.(json.Delim)
		if !ok {
			return true
		}
		seen := map[json.Token]bool{}
		for d.More() {
			if open == '{' {
				name, err := d.Token()
				if err != nil || seen[name] {
					return false
				}
				seen[name] = true
			}
			if !value() {
				return false
			}
		}
		_, err = d.Token()
		return err == nil
	}
	if !utf8.Valid(body) || !value() {
		return false
	}
	_, err := d.Token()
	return err == io.EOF
}

// decodeQuestion is the request of a body, or the code it is refused with. An unpaired surrogate escape is not
// told apart from U+FFFD: a Go client writes none.
func decodeQuestion(body []byte) (q question, code string) {
	const invalid, tooLarge = "invalid_request", "too_large"
	var members map[string]json.RawMessage
	if !wellFormed(body) || json.Unmarshal(body, &members) != nil || members["texts"] == nil || members["kinds"] == nil {
		return q, invalid
	}
	timeout := 30000
	var pointed [][]map[string]json.RawMessage
	into := map[string]any{"texts": &q.texts, "kinds": &q.kinds, "language": &q.language, "country": &q.country,
		"candidates": &pointed, "timeout_ms": &timeout}
	for name, value := range members {
		if into[name] == nil || json.Unmarshal(value, into[name]) != nil {
			return q, invalid
		}
	}
	seen := map[string]bool{}
	for _, k := range q.kinds {
		if !kindName.MatchString(k) || seen[k] {
			return q, invalid
		}
		seen[k] = true
	}
	if timeout < 1 || timeout > maxTimeoutMS || members["language"] != nil && !languageName.MatchString(q.language) ||
		members["country"] != nil && !countryName.MatchString(q.country) {
		return q, invalid
	}
	total := 0
	for _, t := range q.texts {
		n := utf8.RuneCountInString(t)
		if n > maxTextChars {
			return q, tooLarge
		}
		total += n
	}
	if len(q.texts) > maxTexts || total > maxTotalChars {
		return q, tooLarge
	}
	if members["candidates"] == nil {
		return q, ""
	}
	if len(pointed) != len(q.texts) {
		return q, invalid
	}
	count := 0
	for _, words := range pointed {
		count += len(words)
	}
	if count > maxCandidates {
		return q, tooLarge
	}
	q.candidates = make([][]candidate, len(pointed))
	for i, words := range pointed {
		text, past := []rune(q.texts[i]), 0
		for _, w := range words {
			var c candidate
			if len(w) != 3 || json.Unmarshal(w["start"], &c.start) != nil || json.Unmarshal(w["end"], &c.end) != nil ||
				json.Unmarshal(w["mark"], &c.mark) != nil || c.mark != "known" && c.mark != "similar" ||
				c.start < past || c.end <= c.start || c.end > len(text) ||
				!slices.ContainsFunc(text[c.start:c.end], unicode.IsLetter) {
				return q, invalid
			}
			q.candidates[i], past = append(q.candidates[i], c), c.end
		}
	}
	return q, ""
}

// unknown is the refusal of a question that names what the catalogue does not have. The caller holds the lock.
func (r *Recognizer) unknown(q question) refusal {
	c := r.catalogue
	if _, ok := c.Languages[q.language]; q.language != "" && !ok {
		return refusal{"unknown_language", q.language}
	}
	if q.country != "" && !slices.Contains(c.Countries, q.country) {
		return refusal{"unknown_country", q.country}
	}
	for _, k := range q.kinds {
		if _, ok := c.Kinds[k]; !ok {
			return refusal{"unknown_kind", k}
		}
	}
	for _, k := range q.kinds {
		if c.Kinds[k].Countries != nil && q.country == "" {
			return refusal{"country_required", k}
		}
	}
	for _, words := range q.candidates {
		if !c.Languages[q.language].Similar && slices.ContainsFunc(words, func(w candidate) bool { return w.mark == "similar" }) {
			return refusal{"similar_unavailable", q.language}
		}
	}
	return refusal{}
}

type wirePart struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Role  string `json:"role"`
}

type finding struct {
	Start     int        `json:"start"`
	End       int        `json:"end"`
	Kind      string     `json:"kind"`
	Canonical string     `json:"canonical,omitempty"`
	Parts     []wirePart `json:"parts,omitempty"`
}

// occurrences are the places of sub in text, in code points.
func occurrences(text, sub string) (at [][2]int) {
	for from := 0; sub != ""; {
		i := strings.Index(text[from:], sub)
		if i < 0 {
			break
		}
		start := utf8.RuneCountInString(text[:from+i])
		at = append(at, [2]int{start, start + utf8.RuneCountInString(sub)})
		from += i + len(sub)
	}
	return at
}

// longestFirst drops what overlaps a longer finding and returns the rest in the order of the text.
func longestFirst(all []finding) []finding {
	slices.SortStableFunc(all, func(a, b finding) int { return cmp.Or((b.End-b.Start)-(a.End-a.Start), a.Start-b.Start) })
	kept := []finding{}
	for _, f := range all {
		if !slices.ContainsFunc(kept, func(k finding) bool { return f.Start < k.End && k.Start < f.End }) {
			kept = append(kept, f)
		}
	}
	slices.SortFunc(kept, func(a, b finding) int { return a.Start - b.Start })
	return kept
}

// find are the findings of a text among the kinds asked. The caller holds the lock.
func (r *Recognizer) find(text string, q question) []finding {
	var all []finding
	for _, m := range r.marks {
		countries := r.catalogue.Kinds[m.kind].Countries
		if !slices.Contains(q.kinds, m.kind) || countries != nil && !slices.Contains(countries, q.country) {
			continue
		}
		for _, at := range occurrences(text, m.text) {
			f := finding{Start: at[0], End: at[1], Kind: m.kind, Canonical: m.canonical}
			rest, past := m.text, at[0]
			for _, p := range m.parts {
				before, after, _ := strings.Cut(rest, p.Text)
				start := past + utf8.RuneCountInString(before)
				rest, past = after, start+utf8.RuneCountInString(p.Text)
				// Only a language with lists tells the roles apart.
				role := p.Role
				if !r.catalogue.Languages[q.language].Roles {
					role = "name"
				}
				f.Parts = append(f.Parts, wirePart{start, past, role})
			}
			all = append(all, f)
		}
	}
	return longestFirst(all)
}

// judge gives each candidate its verdict, and takes from the findings of another kind than person the words judged
// a name. A candidate that is a word of a longer such finding is not one. The caller holds the lock.
func (r *Recognizer) judge(text []rune, findings []finding, words []candidate) ([]finding, []string) {
	verdicts := []string{}
	for _, w := range words {
		inside := slices.ContainsFunc(findings, func(f finding) bool {
			return f.Kind != "person" && f.Start <= w.start && w.end <= f.End && f.End-f.Start > w.end-w.start
		})
		word, say := string(text[w.start:w.end]), "name"
		r.marked = append(r.marked, Marked{word, w.mark})
		for _, v := range r.verdicts {
			if v.word == word && (v.mark == "" || v.mark == w.mark) && strings.HasSuffix(string(text[:w.start]), v.before) {
				say = v.say
			}
		}
		if inside {
			say = "not_a_name"
		}
		verdicts = append(verdicts, say)
		if say == "not_a_name" {
			continue
		}
		left := []finding{}
		for _, f := range findings {
			if f.Kind == "person" || f.End <= w.start || w.end <= f.Start {
				left = append(left, f)
				continue
			}
			for _, side := range [][2]int{{f.Start, w.start}, {w.end, f.End}} {
				from, to := side[0], side[1]
				for from < to && unicode.IsSpace(text[from]) {
					from++
				}
				for from < to && unicode.IsSpace(text[to-1]) {
					to--
				}
				if from < to {
					left = append(left, finding{Start: from, End: to, Kind: f.Kind})
				}
			}
		}
		findings = left
	}
	return findings, verdicts
}

// serveVersion1 answers a request of version 1 with the persons and addresses it was told of.
func (r *Recognizer) serveVersion1(w http.ResponseWriter, req *http.Request) {
	body, _ := io.ReadAll(req.Body)
	var in struct{ Texts []string }
	_ = json.Unmarshal(body, &in)
	r.mu.Lock()
	marks := slices.Clone(r.marks)
	r.mu.Unlock()
	type span struct {
		Start int     `json:"start"`
		End   int     `json:"end"`
		Kind  string  `json:"kind"`
		Score float64 `json:"score"`
	}
	results := []any{}
	for _, text := range in.Texts {
		var all []finding
		for _, m := range marks {
			if m.kind == "person" || m.kind == "address" {
				for _, at := range occurrences(text, m.text) {
					all = append(all, finding{Start: at[0], End: at[1], Kind: m.kind})
				}
			}
		}
		spans := []span{}
		for _, f := range longestFirst(all) {
			spans = append(spans, span{f.Start, f.End, f.Kind, 0.9})
		}
		results = append(results, map[string]any{"spans": spans})
	}
	answerJSON(w, http.StatusOK, map[string]any{"model": r.model(), "results": results})
}
