package recognizer_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

// TestInvalidAnswers is T-1877: an answer that fails a check is refused whole.
func TestInvalidAnswers(t *testing.T) {
	// The text of the calls: 8 code points, 11 bytes.
	const text = "è Anna 😀"
	span := func(s string) string { return answerOf(digestA, s) }
	const good = `{"start":2,"end":6,"kind":"person","score":0.9}`
	for name, body := range map[string]string{
		"too few results":          answerOf(digestA),
		"too many results":         answerOf(digestA, good, ""),
		"end outside the text":     span(`{"start":2,"end":9,"kind":"person","score":0.9}`),
		"negative start":           span(`{"start":-1,"end":3,"kind":"person","score":0.9}`),
		"start outside the text":   span(`{"start":8,"end":9,"kind":"person","score":0.9}`),
		"empty span":               span(`{"start":2,"end":2,"kind":"person","score":0.9}`),
		"start after end":          span(`{"start":5,"end":2,"kind":"person","score":0.9}`),
		"overlapping":              span(good + `,{"start":5,"end":8,"kind":"person","score":0.9}`),
		"unsorted":                 span(`{"start":6,"end":8,"kind":"person","score":0.9},` + good),
		"score over 1":             span(`{"start":2,"end":6,"kind":"person","score":1.1}`),
		"score under 0":            span(`{"start":2,"end":6,"kind":"person","score":-0.1}`),
		"score not a number":       span(`{"start":2,"end":6,"kind":"person","score":NaN}`),
		"score a string":           span(`{"start":2,"end":6,"kind":"person","score":"0.9"}`),
		"start not an integer":     span(`{"start":2.5,"end":6,"kind":"person","score":0.9}`),
		"not JSON":                 "<html></html>",
		"empty":                    "",
		"cut":                      `{"model":{"name":"m","digest":"` + digestA + `"},"results":[`,
		"data after the document":  span(good) + `{}`,
		"text after the document":  span(good) + ` x`,
		"null":                     "null",
		"no results":               `{"model":{"name":"m","digest":"` + digestA + `"}}`,
		"no model":                 `{"results":[{"spans":[]}]}`,
		"results of another shape": `{"model":{"name":"m","digest":"` + digestA + `"},"results":{}}`,
	} {
		t.Run(name, func(t *testing.T) {
			c, _, seen := client(t, answering(t, http.StatusOK, body).URL)
			got, err := c.Analyze(context.Background(), []string{text})
			if !errors.Is(err, recognizer.ErrInvalidResponse) {
				t.Fatalf("%v, want ErrInvalidResponse", err)
			}
			if got.Results != nil {
				t.Errorf("results with an error: %+v", got.Results)
			}
			if o := seen.all(); len(o) != 1 || o[0] != "invalid_response" {
				t.Errorf("observed %v", o)
			}
		})
	}
	for name, contentType := range map[string]string{"another content type": "text/plain", "no content type": ""} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
				w.Header()["Content-Type"] = nil
				if contentType != "" {
					w.Header().Set("Content-Type", contentType)
				}
				_, _ = io.WriteString(w, span(good))
			})
			c, _, _ := client(t, f.URL)
			if _, err := c.Analyze(context.Background(), []string{text}); !errors.Is(err, recognizer.ErrInvalidResponse) {
				t.Errorf("%v, want ErrInvalidResponse", err)
			}
		})
	}
	t.Run("an unknown kind is Other, touching spans are accepted", func(t *testing.T) {
		body := span(`{"start":0,"end":2,"kind":"vehicle","score":0},{"start":2,"end":8,"kind":"person","score":1}`)
		c, _, _ := client(t, answering(t, http.StatusOK, body).URL)
		got, err := c.Analyze(context.Background(), []string{text})
		if err != nil {
			t.Fatalf("Analyze: %v", err)
		}
		want := []recognizer.Span{{Start: 0, End: 3, Kind: recognizer.Other, Score: 0}, {Start: 3, End: 12, Kind: recognizer.Person, Score: 1}}
		if len(got.Results) != 1 || len(got.Results[0].Spans) != 2 || got.Results[0].Spans[0] != want[0] || got.Results[0].Spans[1] != want[1] {
			t.Errorf("%+v, want %+v", got.Results, want)
		}
	})
}
