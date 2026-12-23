package fakeidp

import (
	"encoding/json"
	"html"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"time"
)

// The grants of a client that keeps what it obtains (sprint 15.3): the client credentials grant, the exchange of
// a code asked without the scope openid (a consent, not a sign-in), the refresh of a consent and the revocation
// of a token (RFC 7009). Every token is new, unless the test chose the next access token with SetTokenValue.

// consent is what a person gave: it lives until it is revoked, and one refresh token at a time is its own.
type consent struct {
	current string
	revoked bool
}

type grantState struct {
	rotateRefresh, noRefresh bool
	refresh                  map[string]*consent // every refresh token ever issued
	access                   map[string]*consent // the consent of each access token of a consent
	issuedRefresh            []string
	revokeStatus             int
	revokeDelay              time.Duration
	revocations              []url.Values

	expiresIn    any
	grantedScope string
	nextAccess   string
	issuedAccess []string
	errorStatus  int
	errorBody    []byte
	arrived      chan struct{}
	hold         chan struct{}
	answer       *heldAnswer
}

// heldAnswer is the hold of one answer of the token endpoint.
type heldAnswer struct{ arrived, release chan struct{} }

func newGrantState() grantState {
	return grantState{expiresIn: 3600, refresh: map[string]*consent{}, access: map[string]*consent{}}
}

// SetRotateRefresh makes a refresh replace the refresh token, with no grace for the old one.
func (s *Server) SetRotateRefresh(on bool) { s.grants(func(g *grantState) { g.rotateRefresh = on }) }

// SetNoRefresh makes the exchange of a code and a refresh answer without a refresh token.
func (s *Server) SetNoRefresh(on bool) { s.grants(func(g *grantState) { g.noRefresh = on }) }

// SetRevokeStatus makes the revocation endpoint answer with the status and end nothing; 0 restores it.
func (s *Server) SetRevokeStatus(status int) {
	s.grants(func(g *grantState) { g.revokeStatus = status })
}

// SetRevokeDelay makes the revocation endpoint wait before it answers.
func (s *Server) SetRevokeDelay(d time.Duration) { s.grants(func(g *grantState) { g.revokeDelay = d }) }

// RevokeGrants ends every consent given so far: its refresh tokens are answered invalid_grant.
func (s *Server) RevokeGrants() {
	s.grants(func(g *grantState) {
		for _, c := range g.refresh {
			c.revoked = true
		}
	})
}

// IssuedRefresh returns every refresh token issued, oldest first.
func (s *Server) IssuedRefresh() []string {
	s.flow.mu.Lock()
	defer s.flow.mu.Unlock()
	return slices.Clone(s.flow.grants.issuedRefresh)
}

// RevocationURL names the revocation endpoint.
func (s *Server) RevocationURL() string { return "https://" + s.Host() + s.base + "/revoke" }

// RevokeRequests returns the forms the revocation endpoint received, oldest first; the member "Authorization"
// holds the header of the request, when it had one.
func (s *Server) RevokeRequests() []url.Values {
	s.flow.mu.Lock()
	defer s.flow.mu.Unlock()
	return slices.Clone(s.flow.grants.revocations)
}

// LoopbackTokenURL names the token endpoint by 127.0.0.1, for a connection that reaches the provider through the
// egress guard with the network of loopback listed.
func (s *Server) LoopbackTokenURL() string { return "https://" + s.addr + s.base + "/token" }

func (s *Server) grants(change func(g *grantState)) {
	s.flow.mu.Lock()
	defer s.flow.mu.Unlock()
	change(&s.flow.grants)
}

// SetExpiresIn is the member expires_in of the next answers: a number, a string, or nil for none.
func (s *Server) SetExpiresIn(v any) { s.grants(func(g *grantState) { g.expiresIn = v }) }

// SetGrantedScope is the scope of the next answers; "" says the scope that was asked, if any.
func (s *Server) SetGrantedScope(v string) { s.grants(func(g *grantState) { g.grantedScope = v }) }

// SetTokenValue chooses the next access token; "" leaves it to the server.
func (s *Server) SetTokenValue(access string) {
	s.grants(func(g *grantState) { g.nextAccess = access })
}

// SetTokenError makes the token endpoint answer every request with the status and the body; 0 restores it.
func (s *Server) SetTokenError(status int, body string) {
	s.grants(func(g *grantState) { g.errorStatus, g.errorBody = status, []byte(body) })
}

// HoldTokens makes every later token request wait: arrived receives one value for each that waits, and release
// lets all of them, and those that follow, go on.
func (s *Server) HoldTokens() (arrived <-chan struct{}, release func()) {
	a, h := make(chan struct{}, 4096), make(chan struct{})
	s.grants(func(g *grantState) { g.arrived, g.hold = a, h })
	s.tb.Cleanup(func() { s.releaseHold(h) })
	return a, func() { s.releaseHold(h) }
}

func (s *Server) releaseHold(h chan struct{}) {
	s.flow.mu.Lock()
	defer s.flow.mu.Unlock()
	if s.flow.grants.hold == h {
		s.flow.grants.hold, s.flow.grants.arrived = nil, nil
		close(h)
	}
}

// HoldNextAnswer serves the next token request as any other and keeps its answer back: arrived receives when the
// request was served (a refresh token it replaces is replaced then), and release lets the answer go. A later call
// holds a later request, so that a test chooses the order of two answers.
func (s *Server) HoldNextAnswer() (arrived <-chan struct{}, release func()) {
	h := &heldAnswer{arrived: make(chan struct{}, 1), release: make(chan struct{})}
	s.grants(func(g *grantState) { g.answer = h })
	var once sync.Once
	release = func() { once.Do(func() { close(h.release) }) }
	s.tb.Cleanup(release)
	return h.arrived, release
}

// held serves a request whose answer is kept back, when one is to be; it reports whether it did.
func (s *Server) held(w http.ResponseWriter, r *http.Request) bool {
	s.flow.mu.Lock()
	h := s.flow.grants.answer
	s.flow.grants.answer = nil
	s.flow.mu.Unlock()
	if h == nil {
		return false
	}
	rec := httptest.NewRecorder()
	s.handleToken(rec, r)
	h.arrived <- struct{}{}
	select {
	case <-h.release:
	case <-r.Context().Done():
		return true
	}
	maps.Copy(w.Header(), rec.Header())
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(rec.Code)
	_, _ = w.Write(rec.Body.Bytes())
	return true
}

// Issued returns every access token the client credentials grant issued, oldest first.
func (s *Server) Issued() []string {
	s.flow.mu.Lock()
	defer s.flow.mu.Unlock()
	return slices.Clone(s.flow.grants.issuedAccess)
}

// TokenForms returns the forms the token endpoint received, oldest first; the member "Authorization" holds the
// header of the request, when it had one.
func (s *Server) TokenForms() []url.Values {
	var out []url.Values
	for _, r := range s.TokenRequestLog() {
		f := url.Values{}
		for k, v := range r.Form {
			f[k] = slices.Clone(v)
		}
		if v := r.Header.Get("Authorization"); v != "" {
			f.Set("Authorization", v)
		}
		out = append(out, f)
	}
	return out
}

// Reset forgets the requests received and restores the switches of the grant and the faults of the token
// endpoint.
func (s *Server) Reset() {
	s.flow.mu.Lock()
	defer s.flow.mu.Unlock()
	f := &s.flow
	f.requests = nil
	f.tokenRequests.Store(0)
	f.authorizeRequests.Store(0)
	f.tokenStatus, f.tokenBody, f.tokenDelay, f.tokenRedirect, f.callbackError, f.callbackIss = 0, nil, 0, "", nil, nil
	g := &f.grants
	g.expiresIn, g.grantedScope = 3600, ""
	g.nextAccess, g.errorStatus, g.errorBody = "", 0, nil
	g.rotateRefresh, g.noRefresh, g.revokeStatus, g.revokeDelay, g.revocations = false, false, 0, 0, nil
}

// issue answers with a new access token, and with the refresh token when refresh is not empty. The caller holds
// the lock of the flow.
func (s *Server) issue(w http.ResponseWriter, c *consent, refresh, scope string) {
	g := &s.flow.grants
	access := g.nextAccess
	g.nextAccess = ""
	if access == "" {
		access = "at-" + strconv.Itoa(len(g.issuedAccess)) + "-" + randomToken(s.tb, 20)
	}
	g.issuedAccess = append(g.issuedAccess, access)
	if c != nil {
		g.access[access] = c
	}
	out := map[string]any{"access_token": access, "token_type": "Bearer"}
	if g.expiresIn != nil {
		out["expires_in"] = g.expiresIn
	}
	if refresh != "" {
		out["refresh_token"] = refresh
	}
	// The scope is the one value of the request that the answer repeats. Code scanning follows it through
	// http.ResponseWriter into every writer of the program, so it is escaped here, where it enters.
	scope = html.EscapeString(scope)
	if g.grantedScope != "" {
		scope = g.grantedScope
	}
	if scope != "" {
		out["scope"] = scope
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(out)
}

// newRefresh makes c's next refresh token; "" when the server gives none. The caller holds the lock of the flow.
func (s *Server) newRefresh(c *consent) string {
	g := &s.flow.grants
	if g.noRefresh {
		return ""
	}
	token := "rt-" + strconv.Itoa(len(g.issuedRefresh)) + "-" + randomToken(s.tb, 20)
	g.issuedRefresh = append(g.issuedRefresh, token)
	g.refresh[token] = c
	c.current = token
	return token
}

// clientGrant answers grant_type=client_credentials.
func (s *Server) clientGrant(w http.ResponseWriter, form url.Values) {
	s.flow.mu.Lock()
	defer s.flow.mu.Unlock()
	s.issue(w, nil, "", form.Get("scope"))
}

// consentGrant answers the exchange of a code that was asked without openid.
func (s *Server) consentGrant(w http.ResponseWriter, scope string) {
	s.flow.mu.Lock()
	defer s.flow.mu.Unlock()
	c := &consent{}
	s.issue(w, c, s.newRefresh(c), scope)
}

// refreshGrant answers grant_type=refresh_token; false when the token is not the current one of a live consent.
func (s *Server) refreshGrant(w http.ResponseWriter, form url.Values) bool {
	s.flow.mu.Lock()
	defer s.flow.mu.Unlock()
	g := &s.flow.grants
	token := form.Get("refresh_token")
	c := g.refresh[token]
	if c == nil || c.revoked || c.current != token {
		return false
	}
	next := ""
	if g.rotateRefresh {
		next = s.newRefresh(c)
	}
	s.issue(w, c, next, "")
	return true
}

// handleRevoke is the revocation endpoint: it authenticates the client, ends the consent of the token and answers
// 200 also for a token it does not know.
func (s *Server) handleRevoke(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	form, _ := url.ParseQuery(string(body))
	seen := url.Values{}
	for k, v := range form {
		seen[k] = slices.Clone(v)
	}
	id, secret := form.Get("client_id"), form.Get("client_secret")
	if u, p, ok := r.BasicAuth(); ok {
		id, secret = u, p
		seen.Set("Authorization", r.Header.Get("Authorization"))
	}
	s.flow.mu.Lock()
	g := &s.flow.grants
	g.revocations = append(g.revocations, seen)
	status, delay := g.revokeStatus, g.revokeDelay
	s.flow.mu.Unlock()
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-r.Context().Done():
			return
		}
	}
	switch {
	case status != 0:
		w.WriteHeader(status)
		return
	case id != s.flow.clientID || secret != s.flow.clientSecret:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid_client"}`))
		return
	}
	s.flow.mu.Lock()
	defer s.flow.mu.Unlock()
	for _, m := range []map[string]*consent{g.refresh, g.access} {
		if c := m[form.Get("token")]; c != nil {
			c.revoked = true
		}
	}
}
