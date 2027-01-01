package recognizer_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/requestid"
)

type analyzeRequest struct {
	Texts     []string `json:"texts"`
	TimeoutMS *int     `json:"timeout_ms"`
}

// TestAnalyze is T-1874: the results are in the order of the texts, code points become bytes, the time left and the
// request ID are sent.
func TestAnalyze(t *testing.T) {
	texts := []string{"😀 Sono Maria Bianchi", "ok", "", "Giulia 👨‍👩‍👧 Neri e Jose\u0301 Verdi 😀", "𝔸 Anna 𝔹 via Roma 5"}
	wanted := [][]struct {
		sub  string
		kind recognizer.Kind
	}{
		{{"Maria Bianchi", recognizer.Person}},
		{},
		{},
		{{"Giulia", recognizer.Person}, {"Neri", recognizer.Person}, {"Jose\u0301 Verdi", recognizer.Person}},
		{{"Anna", recognizer.Person}, {"via Roma 5", recognizer.Address}},
	}
	var results []string
	var want []recognizer.SpanResult
	for i, text := range texts {
		spans, r := "", recognizer.SpanResult{}
		for j, w := range wanted[i] {
			from, to, cpFrom, cpTo := byteSpan(t, text, w.sub)
			if j > 0 {
				spans += ","
			}
			// A member the client does not know is ignored.
			spans += fmt.Sprintf(`{"start":%d,"end":%d,"kind":%q,"score":0.75,"later":1}`, cpFrom, cpTo, w.kind)
			r.Spans = append(r.Spans, recognizer.Span{Start: from, End: to, Kind: w.kind, Score: 0.75})
		}
		results, want = append(results, spans), append(want, r)
	}
	body := answerOf(digestA, results...)
	f := answering(t, http.StatusOK, body[:len(body)-1]+`,"later":{"a":1}}`)
	c, _, seen := client(t, f.URL)
	id := requestid.New()
	got, err := c.Analyze(context.Background(), texts, recognizer.WithRequestID(id))
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	if got.Model != (recognizer.Model{Name: modelName, Digest: digestA}) {
		t.Errorf("model %+v", got.Model)
	}
	if len(got.Results) != len(want) {
		t.Fatalf("%d results, want %d", len(got.Results), len(want))
	}
	for i := range want {
		if !slices.Equal(got.Results[i].Spans, want[i].Spans) {
			t.Errorf("text %d: %+v, want %+v", i, got.Results[i].Spans, want[i].Spans)
		}
	}
	r := f.received()
	if r.Method != http.MethodPost || r.Path != "/v1/analyze" || r.Header.Get("Content-Type") != "application/json" {
		t.Errorf("%s %s with %q", r.Method, r.Path, r.Header.Get("Content-Type"))
	}
	if got := r.Header.Get(requestid.Header); got != id {
		t.Errorf("the request ID sent is %q, want %q", got, id)
	}
	var sent analyzeRequest
	if err := json.Unmarshal(r.Body, &sent); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(sent.Texts, texts) {
		t.Errorf("the texts sent: %q", sent.Texts)
	}
	if got := seen.all(); !slices.Equal(got, []string{"ok"}) {
		t.Errorf("observed %v", got)
	}

	// timeout_ms is the time left, of the context or of the request timeout, less 200 ms.
	for name, limit := range map[string]struct {
		request, deadline time.Duration
		left              int
	}{"the request timeout": {3 * time.Second, 0, 3000}, "the deadline of the context": {30 * time.Second, 5 * time.Second, 5000}} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			if limit.deadline > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, limit.deadline)
				defer cancel()
			}
			f := answering(t, http.StatusOK, answerOf(digestA, ""))
			c, _, _ := client(t, f.URL, func(o *recognizer.Options) { o.RequestTimeout = limit.request })
			if _, err := c.Analyze(ctx, []string{"ok"}); err != nil {
				t.Fatalf("Analyze: %v", err)
			}
			var sent analyzeRequest
			if err := json.Unmarshal(f.received().Body, &sent); err != nil || sent.TimeoutMS == nil {
				t.Fatalf("no timeout_ms: %v", err)
			}
			if ms := *sent.TimeoutMS; ms > limit.left-200 || ms < limit.left-1200 {
				t.Errorf("timeout_ms %d with %d ms left", ms, limit.left)
			}
			if v := f.received().Header.Get(requestid.Header); v != "" {
				t.Errorf("a request ID %q that was not given", v)
			}
		})
	}
}
