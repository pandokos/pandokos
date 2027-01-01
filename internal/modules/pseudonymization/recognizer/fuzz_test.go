package recognizer_test

import (
	"net/url"
	"testing"
)

// FuzzDecode is T-1881: whatever the body of an answer, Ask returns what fuzzAsk accepts or one of the errors of the
// package.
func FuzzDecode(f *testing.F) {
	for _, s := range replySeeds() {
		f.Add(s)
	}
	u, err := url.Parse("http://127.0.0.1:1")
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, body string) { fuzzAsk(t, u, body) })
}
