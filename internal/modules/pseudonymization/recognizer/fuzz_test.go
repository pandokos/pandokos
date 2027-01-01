package recognizer_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

// FuzzDecode is T-1881: whatever the body of an answer, Analyze returns spans that are inside the texts, sorted
// and not overlapping, or one of the errors of the package.
func FuzzDecode(f *testing.F) {
	good := `{"start":2,"end":6,"kind":"person","score":0.9}`
	for _, s := range []string{
		answerOf(digestA, good), answerOf(digestA, ""), answerOf(digestA), answerOf(digestB, good, good),
		answerOf(digestA, `{"start":-1,"end":99,"kind":"x","score":2}`), answerOf(digestA, good+","+good),
		answerOf(digestA, `{"start":2,"end":2,"kind":"person","score":0.9}`), "null", "", "<html>", `{"results":[`,
		answerOf(digestA, good) + "{}", answerOf(digestA, `{"start":2,"end":6,"kind":"person","score":NaN}`),
	} {
		f.Add(s)
	}
	for _, s := range replySeeds() {
		f.Add(s)
	}
	u, err := url.Parse("http://127.0.0.1:1")
	if err != nil {
		f.Fatal(err)
	}
	const text = "è Anna 😀"
	f.Fuzz(func(t *testing.T, body string) {
		fuzzAsk(t, u, body)
		c := recognizer.New(recognizer.Options{Address: u, RequestTimeout: time.Minute, MaxRequestBytes: 262144,
			Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}},
					Body: io.NopCloser(bytes.NewReader([]byte(body)))}, nil
			})})
		got, err := c.Analyze(context.Background(), []string{text})
		if err != nil {
			if !errors.Is(err, recognizer.ErrInvalidResponse) || got.Results != nil {
				t.Fatalf("%q: %v with %+v", body, err, got.Results)
			}
			return
		}
		if len(got.Results) != 1 {
			t.Fatalf("%q: %d results", body, len(got.Results))
		}
		end := 0
		for _, s := range got.Results[0].Spans {
			if s.Start < end || s.End <= s.Start || s.End > len(text) || !utf8.ValidString(text[s.Start:s.End]) || !(s.Score >= 0 && s.Score <= 1) {
				t.Fatalf("%q: span %+v", body, s)
			}
			if s.Kind != recognizer.Person && s.Kind != recognizer.Address && s.Kind != recognizer.Other {
				t.Fatalf("%q: kind %q", body, s.Kind)
			}
			end = s.End
		}
	})
}
