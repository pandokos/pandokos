package oauth

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

var (
	reRandom = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	reTenant = regexp.MustCompile(`^[A-Za-z0-9_-]{64}$`)
)

// T-1757: each parameter once, the redirect address exact, no scope for none, the challenge is S256 of the
// verifier, the extra parameters appended in the order of their names; state and verifier differ at every call. The
// state is the tenant's identifier and 256 random bits in 64 characters, the verifier 43 characters.
func TestAuthorizeURL(t *testing.T) {
	seen := map[string]bool{}
	var challenge string
	tid, err := tenant.ParseID("0192f0f0-1234-7abc-8def-0123456789ab")
	if err != nil {
		t.Fatal(err)
	}
	for range 50 {
		state, hash, err := NewState(tid)
		if err != nil {
			t.Fatal(err)
		}
		if !reTenant.MatchString(state) || seen[state] || hash != sha256.Sum256([]byte(state)) {
			t.Fatalf("state %q (hash %x)", state, hash)
		}
		seen[state] = true
		if raw, err := base64.RawURLEncoding.DecodeString(state); err != nil || len(raw) != 48 || !bytes.Equal(raw[:16], tid[:]) {
			t.Errorf("the state does not hold the tenant: %v", err)
		}
		if got, gotHash, ok := ParseState(state); !ok || got != tid || gotHash != hash {
			t.Errorf("ParseState = %s %x, %v", got, gotHash, ok)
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
	zero := base64.RawURLEncoding.EncodeToString(append(make([]byte, 16), bytes.Repeat([]byte{1}, 32)...))
	short := strings.Repeat("a", 63)
	for _, bad := range []string{"", strings.Repeat("a", 43), short, short + "aa", short + "=", short + "+", short + "/", short + " ", short + "\n", short + "a=", zero} {
		if _, _, ok := ParseState(bad); ok {
			t.Errorf("ParseState takes %q", bad)
		}
	}

	redirect := "https://broker.example.test:8443/-/oauth/callback"
	req := AuthorizeRequest{AuthorizationURL: "https://auth.example.test/authorize/", ClientID: "a client&id", RedirectURI: redirect,
		State: strings.Repeat("s", 64), Challenge: challenge, Scopes: []string{"read", "a:b/c"}, Params: map[string]string{"prompt": "consent", "audience": "a&b=c d"}}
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
