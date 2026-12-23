package oauth

import (
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
)

// T-1756: an answer never panics the parser; an accepted one has tokens that may go in a header and a lifetime
// within a year.
func FuzzTokenAnswer(f *testing.F) {
	for _, s := range []string{`{"access_token":"a","token_type":"Bearer","expires_in":3600,"scope":"x"}`,
		`{"access_token":"a","expires_in":"60"}`, `{"error":"invalid_client"}`, `{"access_token":"a\n"}`, `[]`, `{`, ``} {
		f.Add(200, []byte(s))
		f.Add(400, []byte(s))
	}
	// The seeds are not vacuous: a plain answer is accepted.
	if _, err := parseAnswer(200, []byte(`{"access_token":"a"}`)); err != nil {
		f.Fatalf("a plain answer is refused: %v", err)
	}
	f.Fuzz(func(t *testing.T, status int, body []byte) {
		got, err := parseAnswer(status, body)
		if err != nil {
			return
		}
		if status != 200 {
			t.Fatalf("status %d is accepted", status)
		}
		if err := connection.CheckToken([]byte(got.Access.Reveal())); err != nil {
			t.Fatalf("an accepted access token: %v", err)
		}
		if got.Lifetime < 0 || got.Lifetime > 31536000*time.Second {
			t.Fatalf("a lifetime of %v", got.Lifetime)
		}
	})
}
