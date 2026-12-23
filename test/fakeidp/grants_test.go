package fakeidp

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// The client credentials grant of sprint 15.3, its switches and the faults of the token endpoint. The tests of the
// credential broker stand on these.
func TestClientCredentialsGrant(t *testing.T) {
	s := Start(t, Options{})
	post := func(form url.Values) (int, map[string]any) {
		return postToken(t, s, form, s.ClientID(), s.ClientSecret())
	}
	grant := url.Values{"grant_type": {"client_credentials"}, "scope": {"a b"}}
	st, first := post(grant)
	if st != http.StatusOK || first["scope"] != "a b" || first["refresh_token"] != nil || first["id_token"] != nil || first["expires_in"] != float64(3600) {
		t.Fatalf("a token: %d %v", st, first)
	}
	s.SetExpiresIn(nil)
	s.SetGrantedScope("a")
	if st, out := post(grant); st != http.StatusOK || out["expires_in"] != nil || out["scope"] != "a" || out["access_token"] == first["access_token"] {
		t.Errorf("without a lifetime, with a granted scope: %d %v", st, out)
	}
	s.SetExpiresIn("60")
	s.SetTokenValue("chosen-value")
	if st, out := post(grant); st != http.StatusOK || out["access_token"] != "chosen-value" || out["expires_in"] != "60" || len(s.Issued()) != 3 {
		t.Errorf("a chosen token: %d %v", st, out)
	}
	s.SetTokenError(http.StatusTooManyRequests, `{"error":"slow_down"}`)
	if st, out := post(grant); st != http.StatusTooManyRequests || out["error"] != "slow_down" {
		t.Errorf("a chosen answer: %d %v", st, out)
	}
	arrived, release := s.HoldTokens()
	s.SetTokenError(0, "")
	done := make(chan int)
	go func() {
		st, _ := post(grant)
		done <- st
	}()
	<-arrived
	release()
	if st := <-done; st != http.StatusOK {
		t.Errorf("a held request: %d", st)
	}
	if forms := s.TokenForms(); len(forms) != 5 || forms[0].Get("scope") != "a b" || forms[0].Get("Authorization") == "" {
		t.Errorf("%d forms received", len(forms))
	}
	s.Reset()
	if s.TokenRequests() != 0 || len(s.TokenForms()) != 0 {
		t.Error("Reset kept the requests")
	}
}

// The consent, its refresh and its revocation: a code asked without openid gives no ID token, the refresh takes
// the current token only, a revoked consent is invalid_grant.
func TestConsentGrant(t *testing.T) {
	s := Start(t, Options{})
	s.RegisterRedirectURI("https://broker.example.test/cb")
	verifier := "a-verifier-of-the-test-with-enough-characters-1"
	sum := sha256.Sum256([]byte(verifier))
	q, _ := s.Authorize(s.AuthorizeURL() + "?" + url.Values{"response_type": {"code"}, "client_id": {s.ClientID()}, "redirect_uri": {"https://broker.example.test/cb"},
		"scope": {"read"}, "state": {"s"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}}.Encode())
	post := func(f url.Values) (int, map[string]any) { return postToken(t, s, f, s.ClientID(), s.ClientSecret()) }
	st, first := post(url.Values{"grant_type": {"authorization_code"}, "code": {q.Get("code")}, "redirect_uri": {"https://broker.example.test/cb"}, "code_verifier": {verifier}})
	old, _ := first["refresh_token"].(string)
	if st != http.StatusOK || old == "" || first["id_token"] != nil || first["scope"] != "read" {
		t.Fatalf("a consent: %d %v", st, first)
	}
	refresh := func(token string) (int, map[string]any) {
		return post(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {token}})
	}
	s.SetRotateRefresh(true)
	st, next := refresh(old)
	current, _ := next["refresh_token"].(string)
	if st != http.StatusOK || current == "" || current == old {
		t.Fatalf("a refresh that replaces: %d %v", st, next)
	}
	if st, out := refresh(old); st != http.StatusBadRequest || out["error"] != "invalid_grant" {
		t.Errorf("a replaced token: %d %v", st, out)
	}
	revoke := func(pass string) int {
		req, _ := http.NewRequest(http.MethodPost, s.RevocationURL(), strings.NewReader(url.Values{"token": {current}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.SetBasicAuth(s.ClientID(), pass)
		resp, err := (&http.Client{Transport: s.Transport()}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}
	if st := revoke("wrong"); st != http.StatusUnauthorized {
		t.Errorf("a wrong client: %d", st)
	}
	if st := revoke(s.ClientSecret()); st != http.StatusOK || len(s.RevokeRequests()) != 2 {
		t.Errorf("a revocation: %d", st)
	}
	if st, _ := refresh(current); st != http.StatusBadRequest {
		t.Errorf("a revoked consent: %d", st)
	}
}
