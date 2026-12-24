package pseudonymization_test

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// A model that drops the brackets of a token: the caller reads the value, in a whole answer and in every event of a
// stream, those that say a text again included. The answer holds no bracket and no escape.
func TestGatewayTokenWithoutBrackets(t *testing.T) {
	t.Parallel()
	g := newGateway(t)
	a := g.bound(t, withNames())
	g.ai.people("Quantobelli")
	brackets := regexp.MustCompile(`<([A-Z]+_[0-9]+)>`)
	g.up.answer(func(w http.ResponseWriter, r *http.Request, body []byte) bool {
		echo(w, r.URL.Path, brackets.ReplaceAll(body, []byte("$1")))
		return true
	})
	for _, path := range []string{chatPath, respPath, msgPath} {
		for _, stream := range []bool{false, true} {
			r := g.call(t, a, path, bodyFor(path, "il signor Quantobelli, oggi", stream))
			g.served(t, path, r, "Quantobelli")
			if sent := g.up.last(t).body; !brackets.MatchString(strings.NewReplacer(`\u003c`, "<", `\u003e`, ">").Replace(sent)) {
				t.Fatalf("%s: the provider received no token", path)
			}
			if got := textOf(path, r); got != "il signor Quantobelli, oggi" {
				t.Errorf("%s, stream %t: the text has %d bytes", path, stream, len(got))
			}
			if regexp.MustCompile(`[A-Z]+_[0-9]+`).MatchString(r.body) {
				t.Errorf("%s, stream %t: a token is left in the answer", path, stream)
			}
		}
	}
}
