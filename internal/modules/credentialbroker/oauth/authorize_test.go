package oauth

import (
	"crypto/sha256"
	"encoding/base64"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var reRandom = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// T-1757: each parameter once, the redirect address exact, no scope for none, the challenge is S256 of the
// verifier, the extra parameters appended in the order of their names; state and verifier are 43 characters and
// differ at every call.
func TestAuthorizeURL(t *testing.T) {
	seen := map[string]bool{}
	var challenge string
	for range 50 {
		state, hash, err := NewState()
		if err != nil {
			t.Fatal(err)
		}
		if !reRandom.MatchString(state) || seen[state] || hash != sha256.Sum256([]byte(state)) {
			t.Fatalf("state %q (hash %x)", state, hash)
		}
		seen[state] = true
		if got, ok := HashState(state); !ok || got != hash {
			t.Errorf("HashState = %x, %v", got, ok)
		}
		v, err := NewVerifier()
		if err != nil {
			t.Fatal(err)
		}
		verifier := v.Reveal()
		if !reRandom.MatchString(verifier) || seen[verifier] {
			t.Fatalf("a verifier of %d characters, or one twice", len(verifier))
		}
		seen[verifier] = true
		sum := sha256.Sum256([]byte(verifier))
		challenge = base64.RawURLEncoding.EncodeToString(sum[:])
		if got := Challenge(v); got != challenge {
			t.Errorf("Challenge = %q, want %q", got, challenge)
		}
	}
	for _, bad := range []string{"", strings.Repeat("a", 42), strings.Repeat("a", 44), strings.Repeat("a", 42) + "=",
		strings.Repeat("a", 42) + "+", strings.Repeat("a", 42) + "/", strings.Repeat("a", 42) + " "} {
		if _, ok := HashState(bad); ok {
			t.Errorf("HashState takes %q", bad)
		}
	}

	redirect := "https://broker.example.test:8443/-/oauth/callback"
	req := AuthorizeRequest{AuthorizationURL: "https://auth.example.test/authorize/", ClientID: "a client&id", RedirectURI: redirect,
		State: strings.Repeat("s", 43), Challenge: challenge, Scopes: []string{"read", "a:b/c"}, Params: map[string]string{"prompt": "consent", "audience": "a&b=c d"}}
	check := func(r AuthorizeRequest, want url.Values) {
		t.Helper()
		got := AuthorizeURL(r)
		raw, ok := strings.CutPrefix(got, r.AuthorizationURL+"?")
		if !ok {
			t.Fatalf("AuthorizeURL = %q", got)
		}
		q, err := url.ParseQuery(raw)
		if err != nil {
			t.Fatal(err)
		}
		if len(q) != len(want) {
			t.Errorf("parameters %v, want %v", q, want)
		}
		for name, v := range want {
			if !slices.Equal(q[name], v) {
				t.Errorf("parameter %s = %q, want %q once", name, q[name], v)
			}
		}
	}
	want := url.Values{"response_type": {"code"}, "client_id": {"a client&id"}, "redirect_uri": {redirect}, "scope": {"read a:b/c"},
		"state": {req.State}, "code_challenge": {challenge}, "code_challenge_method": {"S256"}, "prompt": {"consent"}, "audience": {"a&b=c d"}}
	check(req, want)
	full := AuthorizeURL(req)
	last, a, p := strings.Index(full, "code_challenge_method="), strings.Index(full, "&audience="), strings.Index(full, "&prompt=")
	if a < last || p < a {
		t.Errorf("the extra parameters are not appended in the order of their names: %q", full)
	}
	req.Scopes, req.Params = nil, nil
	delete(want, "scope")
	delete(want, "prompt")
	delete(want, "audience")
	check(req, want)
}
