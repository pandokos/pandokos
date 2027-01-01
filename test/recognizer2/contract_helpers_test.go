//go:build recognizer2

package recognizer2_test

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

var digestForm = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// allKinds are the nineteen kinds of the contract.
var allKinds = []string{"person", "address", "place", "email", "phone", "card", "bank_account", "date", "organization",
	"account", "secret", "network_address", "url", "coordinates", "vehicle", "id_code", "tax_code", "vat", "identity_document"}

var (
	languageCodes = []string{"de", "en", "es", "fr", "it"}
	countryCodes  = []string{"DE", "ES", "FR", "GB", "IT", "US"}
)

type part struct {
	Start     int    `json:"start"`
	End       int    `json:"end"`
	Role      string `json:"role"`
	Canonical string `json:"canonical,omitempty"`
}

type finding struct {
	Start     int    `json:"start"`
	End       int    `json:"end"`
	Kind      string `json:"kind"`
	Canonical string `json:"canonical,omitempty"`
	Parts     []part `json:"parts,omitempty"`
}

type result struct {
	Findings []finding `json:"findings"`
	Verdicts *[]string `json:"verdicts,omitempty"`
}

type errorOf struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Value   string `json:"value,omitempty"`
}

type modelOf struct {
	Name   string `json:"name"`
	Digest string `json:"digest"`
}

type reply struct {
	Digest  string   `json:"digest"`
	Model   modelOf  `json:"model"`
	Results []result `json:"results"`
	Error   *errorOf `json:"error"`
	raw     string
}

// fields are the members of a request as a test writes them, right or wrong.
type fields map[string]any

func marshal(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// post sends a body to a path of the API, and returns the status and what was read.
func (c *container) post(t *testing.T, path string, body []byte, headers map[string]string) (int, reply) {
	t.Helper()
	method := http.MethodPost
	if body == nil {
		method = http.MethodGet
	}
	status, _, out, err := call(http.DefaultClient, method, "http://"+c.API+path, body, headers)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	var r reply
	if err := json.Unmarshal(out, &r); err != nil {
		t.Fatalf("%s: %d, an answer that is not JSON", path, status)
	}
	r.raw = string(out)
	return status, r
}

// ask sends texts and kinds with further members, and expects 200.
func (c *container) ask(t *testing.T, texts []string, kinds []string, more fields) []result {
	t.Helper()
	status, r := c.post(t, "/v2/analyze", marshal(t, request(texts, kinds, more)), nil)
	if status != http.StatusOK || len(r.Results) != len(texts) {
		t.Fatalf("%d for %d texts: %.300s", status, len(texts), r.raw)
	}
	return r.Results
}

// refused expects a status and returns the error.
func (c *container) refused(t *testing.T, status int, texts []string, kinds []string, more fields) errorOf {
	t.Helper()
	got, r := c.post(t, "/v2/analyze", marshal(t, request(texts, kinds, more)), nil)
	if got != status || r.Error == nil {
		t.Fatalf("%d, want %d: %.300s", got, status, r.raw)
	}
	return *r.Error
}

func request(texts []string, kinds []string, more fields) fields {
	body := fields{"texts": texts, "kinds": kinds}
	if texts == nil {
		body["texts"] = []string{}
	}
	if kinds == nil {
		body["kinds"] = []string{}
	}
	for k, v := range more {
		body[k] = v
	}
	return body
}

// italian is what goes with a request of an Italian text.
func italian(more ...fields) fields {
	out := fields{"language": "it", "country": "IT"}
	for _, m := range more {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

type kindInfo struct {
	Level     string    `json:"level"`
	Measured  *[]string `json:"measured"`
	Countries *[]string `json:"countries"`
}

type infoOf struct {
	Contract string `json:"contract"`
	Engine   struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"engine"`
	Digest    string  `json:"digest"`
	Model     modelOf `json:"model"`
	Languages map[string]struct {
		Roles   *bool `json:"roles"`
		Similar *bool `json:"similar"`
	} `json:"languages"`
	Countries []string            `json:"countries"`
	Kinds     map[string]kindInfo `json:"kinds"`
	Limits    struct {
		Body       int `json:"max_body_bytes"`
		Texts      int `json:"max_texts"`
		Text       int `json:"max_text_chars"`
		Total      int `json:"max_total_chars"`
		Candidates int `json:"max_candidates"`
	} `json:"limits"`
}

func (c *container) info(t *testing.T) infoOf {
	t.Helper()
	status, _, body, err := call(http.DefaultClient, http.MethodGet, "http://"+c.API+"/v2/info", nil, nil)
	if err != nil || status != http.StatusOK {
		t.Fatalf("/v2/info: %d %v", status, err)
	}
	var i infoOf
	if err := json.Unmarshal(body, &i); err != nil {
		t.Fatalf("/v2/info: %v", err)
	}
	return i
}

// kindsOf are all the kinds that can be asked for a country.
func (i infoOf) kindsOf(country string) []string {
	var out []string
	for kind, k := range i.Kinds {
		if k.Countries == nil || slices.Contains(*k.Countries, country) {
			out = append(out, kind)
		}
	}
	slices.Sort(out)
	return out
}

// cut is the text of [start, end), in code points.
func cut(text string, start, end int) string {
	r := []rune(text)
	if start < 0 || end > len(r) || start > end {
		return "\x00outside"
	}
	return string(r[start:end])
}

// at is where piece stands in text, in code points.
func at(t *testing.T, text, piece string) (int, int) {
	t.Helper()
	i := strings.Index(text, piece)
	if i < 0 {
		t.Fatalf("%q is not in the text of the test", piece)
	}
	a := len([]rune(text[:i]))
	return a, a + len([]rune(piece))
}

type found struct{ Text, Kind string }

func shown(text string, r result) []found {
	out := []found{}
	for _, f := range r.Findings {
		out = append(out, found{cut(text, f.Start, f.End), f.Kind})
	}
	return out
}

// verdict asks for one word of text as a candidate.
func (c *container) verdict(t *testing.T, text, word, mark string, kinds ...string) (string, []finding) {
	t.Helper()
	a, b := at(t, text, word)
	r := c.ask(t, []string{text}, kinds, italian(fields{"candidates": [][]candidate{{{a, b, mark}}}}))[0]
	if r.Verdicts == nil || len(*r.Verdicts) != 1 {
		t.Fatalf("no verdict for the candidate")
	}
	return (*r.Verdicts)[0], r.Findings
}

// raw sends bytes on a connection of their own and returns what comes back until it is closed.
func (c *container) raw(t *testing.T, sent string) string {
	t.Helper()
	conn, err := net.Dial("tcp", c.API)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	if _, err := io.WriteString(conn, sent); err != nil {
		t.Fatal(err)
	}
	out, _ := io.ReadAll(conn)
	return string(out)
}
