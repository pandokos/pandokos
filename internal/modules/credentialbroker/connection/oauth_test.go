package connection_test

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
)

const clientCredentials = "oauth2_client_credentials" //nolint:gosec // the name of a scheme

func ccScheme() connection.Scheme {
	return connection.Scheme{Type: clientCredentials, TokenURL: "https://auth.example.test/token", ClientID: "client-1", ClientAuth: "basic"}
}

const authorizationCode = "oauth2_authorization_code" //nolint:gosec // the name of a scheme

// with returns s changed.
func with(s connection.Scheme, change func(*connection.Scheme)) connection.Scheme {
	change(&s)
	return s
}

func sameScheme(a, b connection.Scheme) bool {
	return a.Type == b.Type && a.HeaderName == b.HeaderName && a.Username == b.Username && a.TokenURL == b.TokenURL &&
		a.ClientID == b.ClientID && a.ClientAuth == b.ClientAuth &&
		slices.Equal(a.Scopes, b.Scopes) && a.Application == b.Application
}

// T-1750: the closed list of five; the required members of the client-credentials type, the refused ones, the default
// of client_auth; the bounds of client_id; a member of the type belongs to no static type.
func TestRenewingSchemes(t *testing.T) {
	if want := []string{"api_key_header", "bearer", "basic", clientCredentials, authorizationCode}; !slices.Equal(connection.Types, want) {
		t.Errorf("Types = %v, want %v", connection.Types, want)
	}
	if connection.TypeOAuth2ClientCredentials != clientCredentials {
		t.Error("the constant of the renewing type is not its name")
	}
	accept := func(s, want connection.Scheme) {
		t.Helper()
		got, err := s.Canonical(false)
		if err != nil || !sameScheme(got, want) {
			t.Errorf("Canonical(%+v) = %+v, %v; want %+v", s, got, err, want)
		}
		if !got.OAuth() {
			t.Errorf("OAuth() of %s is false", got.Type)
		}
	}
	refuse := func(s connection.Scheme, field string) {
		t.Helper()
		if _, err := s.Canonical(false); err == nil || fieldOf(err) != field {
			t.Errorf("Canonical(%+v) = %v, want an error on %s", s, err, field)
		}
	}
	s := ccScheme()
	accept(s, s)
	accept(with(s, func(s *connection.Scheme) { s.ClientAuth = "" }), s)
	for _, change := range []func(*connection.Scheme){
		func(s *connection.Scheme) { s.ClientAuth = "post" },
		func(s *connection.Scheme) { s.Scopes = []string{"b", "a"} },
		func(s *connection.Scheme) { s.ClientID = strings.Repeat("c", 512) },
		func(s *connection.Scheme) { s.ClientID = " !~:=%" },
	} {
		ok := with(ccScheme(), change)
		accept(ok, ok)
	}
	// A token address is http only for a private connection.
	plain := with(s, func(s *connection.Scheme) { s.TokenURL = "http://auth.example.test/token" })
	refuse(plain, "scheme.token_url")
	if got, err := plain.Canonical(true); err != nil || got.TokenURL != plain.TokenURL {
		t.Errorf("an http token address of a private connection: %+v, %v", got, err)
	}
	refuse(with(s, func(s *connection.Scheme) { s.TokenURL = "" }), "scheme.token_url")
	refuse(with(s, func(s *connection.Scheme) { s.ClientID = "" }), "scheme.client_id")
	refuse(with(s, func(s *connection.Scheme) { s.ClientID = strings.Repeat("c", 513) }), "scheme.client_id")
	for _, bad := range []string{"a\nb", "a\tb", "é", "a\x7f", "a\x00"} {
		refuse(with(s, func(s *connection.Scheme) { s.ClientID = bad }), "scheme.client_id")
	}
	for _, bad := range []string{"none", "Basic", "POST", "client_secret_basic"} {
		refuse(with(s, func(s *connection.Scheme) { s.ClientAuth = bad }), "scheme.client_auth")
	}
	refuse(with(s, func(s *connection.Scheme) { s.HeaderName = "x-api-key" }), "scheme.header_name")
	refuse(with(s, func(s *connection.Scheme) { s.Username = "alice" }), "scheme.username")
	refuse(with(s, func(s *connection.Scheme) { s.Scopes = []string{"a", "a"} }), "scheme.scopes[1]")

	statics := []connection.Scheme{{Type: connection.SchemeBearer}, {Type: connection.SchemeBasic, Username: "alice"},
		{Type: connection.SchemeAPIKeyHeader, HeaderName: "x-api-key"}}
	for _, s := range statics {
		if got, err := s.Canonical(false); err != nil || got.OAuth() {
			t.Errorf("%s: OAuth() %v, %v", s.Type, got.OAuth(), err)
		}
		refuse(with(s, func(s *connection.Scheme) { s.TokenURL = "https://auth.example.test/token" }), "scheme.token_url")
		refuse(with(s, func(s *connection.Scheme) { s.ClientID = "c" }), "scheme.client_id")
		refuse(with(s, func(s *connection.Scheme) { s.ClientAuth = "basic" }), "scheme.client_auth")
		refuse(with(s, func(s *connection.Scheme) { s.Scopes = []string{"a"} }), "scheme.scopes")
	}
}

// T-1751: the accepted endpoint addresses and their canonical form (a trailing slash kept), each refusal; the rules
// of the private mark apply to a token address; no error quotes the input.
func TestCanonicalEndpointURL(t *testing.T) {
	for _, c := range []struct {
		in, want string
		private  bool
	}{
		{"https://auth.example.test", "https://auth.example.test", false},
		{"https://auth.example.test/", "https://auth.example.test/", false},
		{"HTTPS://Auth.Example.TEST/oauth/Token", "https://auth.example.test/oauth/Token", false},
		{"https://auth.example.test/o/oauth2/token/", "https://auth.example.test/o/oauth2/token/", false},
		{"https://auth.example.test:8443/token", "https://auth.example.test:8443/token", false},
		{"https://[2001:db8::1]:8443/token", "https://[2001:db8::1]:8443/token", false},
		{"https://10.1.2.3/authorize", "https://10.1.2.3/authorize", false},
		{"http://inner.example.test:8080/token", "http://inner.example.test:8080/token", true},
	} {
		got, err := connection.CanonicalEndpointURL(c.in, c.private)
		if err != nil || got != c.want {
			t.Errorf("CanonicalEndpointURL(%q, %v) = %q, %v; want %q", c.in, c.private, got, err, c.want)
			continue
		}
		if again, err := connection.CanonicalEndpointURL(got, c.private); err != nil || again != got {
			t.Errorf("%q is not a fixed point: %q, %v", got, again, err)
		}
	}
	const mark = "zzmarkzz"
	refused := []string{"", mark + ".example.test", "ftp://" + mark + ".example.test", "http://" + mark + ".example.test", "https://", "https:///" + mark,
		"https://" + mark + ":pw@auth.example.test/token", "https://" + mark + "@auth.example.test/token",
		"https://auth.example.test/token?tenant=" + mark, "https://auth.example.test/" + mark + "?", "https://auth.example.test/token#" + mark,
		"https://auth.example.test/" + mark + "%2F", "https://auth.example.test/" + mark + "/../token", "https://auth.example.test/./" + mark,
		"https://auth.example.test//" + mark, "https://auth.example.test/" + mark + "//", "https://auth.example.test/" + mark + " x",
		"https://127.1/" + mark, "https://0x7f.1/" + mark, "https://2130706433/" + mark, "https://" + mark + ".example.1/token",
		"https://auth.example.test/" + strings.Repeat("a", 2048)}
	for _, in := range refused {
		got, err := connection.CanonicalEndpointURL(in, false)
		if err == nil {
			t.Errorf("%.80q was accepted as %.80q", in, got)
			continue
		}
		if strings.Contains(err.Error(), mark) || (in != "" && strings.Contains(err.Error(), in)) {
			t.Errorf("the error quotes the input: %v", err)
		}
	}
	// The token address is dialled by the broker: the rules of the private mark hold for it.
	nets := []netip.Prefix{netip.MustParsePrefix("10.1.0.0/16")}
	for _, c := range []struct {
		in      string
		private bool
		ok      bool
	}{{"https://169.254.169.254/token", false, false}, {"https://10.1.2.3/token", false, false}, {"https://10.1.2.3/token/", true, true}, {"https://10.2.0.1/token", true, false}} {
		got, err := connection.CanonicalEndpointURL(c.in, c.private)
		if err != nil {
			t.Errorf("CanonicalEndpointURL(%q): %v", c.in, err)
			continue
		}
		if err := connection.CheckAddress(got, c.private, nets); (err == nil) != c.ok {
			t.Errorf("CheckAddress(%q, %v) = %v", got, c.private, err)
		}
	}
}

// T-1752: the bytes, count, length and repetition of scopes; an empty list is accepted.
func TestScopes(t *testing.T) {
	const mark = "zzmarkzz"
	scopes := func(v []string, ok bool, field string) {
		t.Helper()
		err := connection.CheckScopes(v)
		if (err == nil) != ok || (!ok && fieldOf(err) != field) {
			t.Errorf("CheckScopes(%.60q) = %v, want accepted %v on %s", v, err, ok, field)
		}
		if err != nil && strings.Contains(err.Error(), mark) {
			t.Errorf("the message quotes the value: %v", err)
		}
	}
	many := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("s%d", i)
		}
		return out
	}
	scopes(nil, true, "")
	scopes([]string{}, true, "")
	scopes([]string{"!", "#", "[", "]", "~", "https://api.example.test/auth/read:all"}, true, "")
	scopes(many(64), true, "")
	scopes(many(65), false, "scheme.scopes")
	scopes([]string{strings.Repeat("a", 255)}, true, "")
	scopes([]string{strings.Repeat("a", 256)}, false, "scheme.scopes[0]")
	scopes([]string{"a", ""}, false, "scheme.scopes[1]")
	scopes([]string{"a", "b", "a"}, false, "scheme.scopes[2]")
	for _, bad := range []string{" ", `"`, `\`, "\x7f", "é", "\n", "\x00"} {
		scopes([]string{"ok", mark + bad}, false, "scheme.scopes[1]")
	}
}

// T-1753: the client secret of the renewing type and a token of the provider: length, bytes outside 0x20 to
// 0x7E, CR and LF, spaces at the ends; no message holds the value.
func TestCheckClientSecretAndToken(t *testing.T) {
	mark := "planted-" + strings.Repeat("Q", 12) + "-value"
	checks := map[string]func(string) error{
		"client credentials": func(v string) error { return ccScheme().CheckSecret(secret.New(v)) },
		"a provider's token": func(v string) error { return connection.CheckToken([]byte(v)) },
	}
	for what, check := range checks {
		accept := func(v string) {
			t.Helper()
			if err := check(v); err != nil {
				t.Errorf("%s: refused %.40q: %v", what, v, err)
			}
		}
		refuse := func(v string) {
			t.Helper()
			err := check(v)
			if err == nil {
				t.Errorf("%s: accepted %.40q", what, v)
				return
			}
			if strings.Contains(err.Error(), mark) || (len(v) > 8 && strings.Contains(err.Error(), v)) {
				t.Errorf("%s: the message holds the value", what)
			}
		}
		accept("a")
		accept(strings.Repeat("a", 8192))
		accept("a b")
		accept("!~}{|`_^][/+=." + mark)
		refuse("")
		refuse(strings.Repeat("a", 8193))
		refuse(" " + mark)
		refuse(mark + " ")
		for _, bad := range []string{"\r", "\n", "\r\n", "\x00", "\t", "\x1f", "\x7f", "\x80", "é"} {
			refuse(mark + bad + "tail")
			refuse(mark + bad)
		}
	}
}

// T-1754: the table of the states of the client-credentials type, in its order.
func TestStatusOfRenewing(t *testing.T) {
	now := time.Now()
	past, future := now.Add(-time.Hour), now.Add(time.Hour)
	usable := connection.Grant{Present: true, HasAccess: true, AccessExpiresAt: &future}
	expired := connection.Grant{Present: true, HasAccess: true, AccessExpiresAt: &past}
	endless := connection.Grant{Present: true, HasAccess: true}
	failed := func(g connection.Grant, class string) connection.Grant {
		g.Present, g.Failure, g.FailedAt = true, class, &now
		return g
	}
	check := func(what string, enabled, stored bool, g connection.Grant, want string) {
		t.Helper()
		if got := connection.StatusOf(enabled, stored, clientCredentials, g); got != want {
			t.Errorf("%s: StatusOf = %q, want %q", what, got, want)
		}
	}
	check("disabled first", false, false, failed(expired, "invalid_client"), "disabled")
	check("no client secret", true, false, failed(connection.Grant{}, "invalid_client"), "no_credential")
	check("a usable token", true, true, usable, "ready")
	check("a token without lifetime", true, true, endless, "ready")
	check("never called", true, true, connection.Grant{}, "ready")
	check("an expired token", true, true, expired, "ready")
	for _, class := range []string{"invalid_client", "refused", "status", "unreachable", "answer", "egress"} {
		check("failure "+class, true, true, failed(expired, class), "renewal_failing")
		check("failure "+class+" with a usable token", true, true, failed(usable, class), "renewal_failing")
		check("failure "+class+" and no token", true, true, failed(connection.Grant{}, class), "renewal_failing")
	}
}

// T-1755: for each member, alone and combined, what a change discards; another spelling of one value is no change.
func TestDiscardOf(t *testing.T) {
	const base = "https://api.example.test"
	none, grant, both := connection.Discard{}, connection.Discard{Grant: true}, connection.Discard{Credential: true, Grant: true}
	old := with(ccScheme(), func(s *connection.Scheme) { s.Scopes = []string{"read", "write"} })
	check := func(what string, got, want connection.Discard) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %+v, want %+v", what, got, want)
		}
	}
	change := func(f func(*connection.Scheme)) connection.Discard {
		return connection.DiscardOf(base, false, old, base, false, with(old, f))
	}
	check("nothing", change(func(*connection.Scheme) {}), none)
	check("base_url", connection.DiscardOf(base, false, old, base+"/v2", false, old), both)
	check("private", connection.DiscardOf(base, false, old, base, true, old), both)
	destination := map[string]func(*connection.Scheme){
		"scheme.type": func(s *connection.Scheme) { *s = connection.Scheme{Type: connection.SchemeBearer} },
		"header_name": func(s *connection.Scheme) { s.HeaderName = "x-api-key" },
		"username":    func(s *connection.Scheme) { s.Username = "alice" },
		"token_url":   func(s *connection.Scheme) { s.TokenURL += "/" },
		"client_id":   func(s *connection.Scheme) { s.ClientID = "client-2" },
		"client_auth": func(s *connection.Scheme) { s.ClientAuth = "post" },
	}
	scopes := map[string]func(*connection.Scheme){
		"fewer scopes": func(s *connection.Scheme) { s.Scopes = []string{"read"} },
		"no scopes":    func(s *connection.Scheme) { s.Scopes = nil },
	}
	for name, f := range destination {
		check(name, change(f), both)
		if old.Equal(with(old, f)) {
			t.Errorf("%s: Equal does not see the change", name)
		}
		for other, g := range scopes {
			check(name+" with "+other, change(func(s *connection.Scheme) { g(s); f(s) }), both)
		}
	}
	for name, f := range scopes {
		check(name, change(f), grant)
		if old.Equal(with(old, f)) {
			t.Errorf("%s: Equal does not see the change", name)
		}
	}
	// The scopes are a set: another order says the same.
	reordered := func(s *connection.Scheme) { s.Scopes = []string{"write", "read"} }
	check("scopes order", change(reordered), none)
	if !old.Equal(with(old, reordered)) {
		t.Error("scopes order: Equal is false")
	}
	same := func(s *connection.Scheme) { s.Scopes = []string{"read", "write"} }
	check("equal scopes", change(same), none)
	if !old.Equal(with(old, same)) {
		t.Error("equal scopes: Equal is false")
	}
	// An empty list is the same as none.
	bare := ccScheme()
	empty := with(bare, func(s *connection.Scheme) { s.Scopes = []string{} })
	if !bare.Equal(empty) {
		t.Error("an empty list is not equal to none")
	}
	check("empty and none", connection.DiscardOf(base, false, bare, base, false, empty), none)
	// Another spelling of the same settings, once canonical, discards nothing.
	spelled := with(bare, func(s *connection.Scheme) { s.TokenURL, s.ClientAuth = "HTTPS://Auth.Example.TEST/token", "" })
	a, errA := bare.Canonical(false)
	b, errB := spelled.Canonical(false)
	if errA != nil || errB != nil {
		t.Fatalf("Canonical: %v, %v", errA, errB)
	}
	check("another spelling", connection.DiscardOf(base, false, a, base, false, b), none)
}

// T-1750, second half: the authorization-code type takes the name of an application and no other member of a
// scheme, nor a base address or the private mark; no other type takes an application.
func TestApplicationScheme(t *testing.T) {
	if connection.TypeOAuth2AuthorizationCode != authorizationCode {
		t.Fatal("the constant of the type is not its name")
	}
	s := connection.Scheme{Type: authorizationCode, Application: "crm-app"}
	if got, err := s.Canonical(false); err != nil || !sameScheme(got, s) || !got.OAuth() {
		t.Errorf("Canonical(%+v) = %+v, %v, OAuth %v", s, got, err, got.OAuth())
	}
	refuse := func(s connection.Scheme, field string) {
		t.Helper()
		if _, err := s.Canonical(false); err == nil || fieldOf(err) != field {
			t.Errorf("Canonical(%+v) = %v, want an error on %s", s, err, field)
		}
	}
	refuse(connection.Scheme{Type: authorizationCode}, "scheme.application")
	for field, change := range map[string]func(*connection.Scheme){
		"scheme.header_name": func(s *connection.Scheme) { s.HeaderName = "x-api-key" },
		"scheme.username":    func(s *connection.Scheme) { s.Username = "alice" },
		"scheme.token_url":   func(s *connection.Scheme) { s.TokenURL = "https://auth.example.test/token" },
		"scheme.client_id":   func(s *connection.Scheme) { s.ClientID = "c" },
		"scheme.client_auth": func(s *connection.Scheme) { s.ClientAuth = "basic" },
		"scheme.scopes":      func(s *connection.Scheme) { s.Scopes = []string{"a"} },
	} {
		refuse(with(s, change), field)
	}
	for _, other := range []connection.Scheme{{Type: connection.SchemeBearer}, ccScheme()} {
		refuse(with(other, func(s *connection.Scheme) { s.Application = "crm-app" }), "scheme.application")
	}
	base := "https://api.example.test"
	if err := connection.CheckApplicationConnection(nil, false); err != nil {
		t.Errorf("without a base address and public: %v", err)
	}
	for _, c := range []struct {
		base    *string
		private bool
		field   string
	}{{&base, false, "base_url"}, {new(string), false, "base_url"}, {nil, true, "private"}} {
		if err := connection.CheckApplicationConnection(c.base, c.private); err == nil || fieldOf(err) != c.field {
			t.Errorf("CheckApplicationConnection(%v, %v) = %v, want an error on %s", c.base, c.private, err, c.field)
		}
	}
}

// T-1754, second half: the states of a connection of an application, on the database's time the row was read at.
func TestStatusOfApplication(t *testing.T) {
	now := time.Now()
	past, future := now.Add(-time.Hour), now.Add(time.Hour)
	renewable := connection.Grant{Present: true, HasAccess: true, HasRefresh: true, AccessExpiresAt: &past, Now: now}
	access := func(until *time.Time) connection.Grant {
		return connection.Grant{Present: true, HasAccess: true, AccessExpiresAt: until, Now: now}
	}
	failed := func(g connection.Grant, class string) connection.Grant {
		g.Failure, g.FailedAt = class, &now
		return g
	}
	dropped := connection.Grant{Present: true, Now: now}
	for _, c := range []struct {
		what            string
		enabled, usable bool // usable: the application is enabled
		g               connection.Grant
		want            string
	}{
		{"disabled first", false, false, connection.Grant{}, "disabled"},
		{"a disabled application", true, false, renewable, "no_credential"},
		{"never consented", true, true, connection.Grant{}, "consent_required"},
		{"an expired token that can be refreshed", true, true, renewable, "ready"},
		{"a valid token without a refresh token", true, true, access(&future), "ready"},
		{"a token without a lifetime", true, true, access(nil), "ready"},
		{"an expired token without a refresh token", true, true, access(&past), "consent_required"},
		{"a refused refresh", true, true, failed(dropped, "invalid_grant"), "consent_required"},
		{"a recorded expiry", true, true, failed(dropped, "expired"), "consent_required"},
		{"a refused client", true, true, failed(renewable, "invalid_client"), "renewal_failing"},
		{"a provider that is down", true, true, failed(renewable, "status"), "renewal_failing"},
	} {
		if got := connection.StatusOf(c.enabled, c.usable, authorizationCode, c.g); got != c.want {
			t.Errorf("%s: StatusOf = %q, want %q", c.what, got, c.want)
		}
	}
	if connection.StatusConsentRequired != "consent_required" {
		t.Error("the constant of the status is not its name")
	}
}

// T-1755, second half: naming another application discards the grant, and nothing else of such a connection can
// change.
func TestDiscardOfApplication(t *testing.T) {
	old := connection.Scheme{Type: authorizationCode, Application: "crm-app"}
	other := with(old, func(s *connection.Scheme) { s.Application = "mail-app" })
	if got := connection.DiscardOf("", false, old, "", false, other); !got.Grant {
		t.Errorf("another application: %+v", got)
	}
	if got := connection.DiscardOf("", false, old, "", false, old); got != (connection.Discard{}) {
		t.Errorf("the same application: %+v", got)
	}
	if old.Equal(other) || !old.Equal(old) {
		t.Error("Equal does not compare the application")
	}
}
