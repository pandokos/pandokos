package personal

import (
	"cmp"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
)

// Recognizer is a recognizer of personal data that finds what it is told to find, so that a suite of processes needs
// no model.
type Recognizer struct {
	srv   *httptest.Server
	mu    sync.Mutex
	marks []mark
}

type mark struct{ text, kind string }

// NewRecognizer starts one on loopback; it is stopped when the test ends.
func NewRecognizer(tb testing.TB) *Recognizer {
	tb.Helper()
	r := &Recognizer{}
	r.srv = httptest.NewServer(http.HandlerFunc(r.serve))
	tb.Cleanup(r.srv.Close)
	return r
}

// Env configures a process to use it.
func (r *Recognizer) Env() []string {
	return []string{"PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_ADDRESS=" + r.srv.URL}
}

// Person makes it find the text as the name of a person.
func (r *Recognizer) Person(text string) { r.add(text, "person") }

// Address makes it find the text as an address.
func (r *Recognizer) Address(text string) { r.add(text, "address") }

func (r *Recognizer) add(text, kind string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.marks = append(r.marks, mark{text, kind})
}

func (r *Recognizer) serve(w http.ResponseWriter, req *http.Request) {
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
		var all []span
		for _, m := range marks {
			for from := 0; ; {
				i := strings.Index(text[from:], m.text)
				if i < 0 {
					break
				}
				i += from
				start := utf8.RuneCountInString(text[:i])
				all = append(all, span{start, start + utf8.RuneCountInString(m.text), m.kind, 0.9})
				from = i + len(m.text)
			}
		}
		// Spans are in order and do not overlap.
		slices.SortFunc(all, func(a, b span) int { return cmp.Or(a.Start-b.Start, b.End-a.End) })
		spans, last := []span{}, 0
		for _, s := range all {
			if s.Start >= last {
				spans, last = append(spans, s), s.End
			}
		}
		results = append(results, map[string]any{"spans": spans})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"model": map[string]any{"name": "canary", "digest": "sha256:" + strings.Repeat("c", 64)}, "results": results})
}
