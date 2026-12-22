package fakeidp

import (
	"net/http"
	"net/url"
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
