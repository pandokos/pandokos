package fakeidp

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
)

// The client credentials grant (sprint 15.3): every token it issues is new, unless the test chose its value with
// SetTokenValue.

type grantState struct {
	expiresIn    any
	grantedScope string
	nextAccess   string
	issuedAccess []string
	errorStatus  int
	errorBody    []byte
	arrived      chan struct{}
	hold         chan struct{}
}

func newGrantState() grantState { return grantState{expiresIn: 3600} }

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
}

// clientGrant answers grant_type=client_credentials.
func (s *Server) clientGrant(w http.ResponseWriter, form url.Values) {
	s.flow.mu.Lock()
	defer s.flow.mu.Unlock()
	g := &s.flow.grants
	access := g.nextAccess
	g.nextAccess = ""
	if access == "" {
		access = "at-" + strconv.Itoa(len(g.issuedAccess)) + "-" + randomToken(s.tb, 20)
	}
	g.issuedAccess = append(g.issuedAccess, access)
	out := map[string]any{"access_token": access, "token_type": "Bearer"}
	if g.expiresIn != nil {
		out["expires_in"] = g.expiresIn
	}
	scope := g.grantedScope
	if scope == "" {
		scope = form.Get("scope")
	}
	if scope != "" {
		out["scope"] = scope
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(out)
}
