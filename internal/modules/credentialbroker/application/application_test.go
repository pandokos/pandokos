package application_test

import (
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/credentialbroker/application"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
)

func valid() application.Application {
	return application.Application{Name: "crm-app", BaseURL: "https://api.example.test/v1", AuthorizationURL: "https://auth.example.test/authorize",
		TokenURL: "https://auth.example.test/token", RevocationURL: "https://auth.example.test/revoke", ClientID: "client-1", ClientAuth: "basic",
		Scopes: []string{"read", "write"}, AuthorizationParams: map[string]string{"prompt": "consent"}, Enabled: true}
}

func with(change func(*application.Application)) application.Application {
	a := valid()
	a.Scopes, a.AuthorizationParams = slices.Clone(a.Scopes), maps.Clone(a.AuthorizationParams)
	change(&a)
	return a
}

// T-1752, the members of an application: the canonical forms, the defaults, each refusal with its field; the
// addresses that are dialled are public; the refused parameter names in any case.
func TestApplication(t *testing.T) {
	refused := []string{"response_type", "client_id", "redirect_uri", "scope", "state", "code_challenge", "code_challenge_method",
		"response_mode", "request", "request_uri", "nonce", "client_secret", "code", "code_verifier", "grant_type", "refresh_token"}
	got := slices.Clone(application.RefusedParams)
	slices.Sort(got)
	want := slices.Clone(refused)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("RefusedParams = %v", application.RefusedParams)
	}
	if application.Purpose != "credential-broker/oauth-application" {
		t.Errorf("Purpose = %q", application.Purpose)
	}

	c, err := with(func(a *application.Application) {
		a.BaseURL, a.TokenURL, a.ClientAuth = "HTTPS://API.Example.TEST/v1/", "HTTPS://Auth.Example.TEST/token/", ""
		a.RevocationURL = ""
	}).Canonical()
	if err != nil || c.BaseURL != "https://api.example.test/v1" || c.TokenURL != "https://auth.example.test/token/" || c.ClientAuth != "basic" || c.RevocationURL != "" {
		t.Fatalf("Canonical = %+v, %v", c, err)
	}
	// The authorization address is opened by the person's browser and is not dialled: a literal address passes it.
	if _, err := with(func(a *application.Application) { a.AuthorizationURL = "https://10.1.2.3/authorize" }).Canonical(); err != nil {
		t.Errorf("a private authorization address: %v", err)
	}

	refuse := func(what, field string, change func(*application.Application)) {
		t.Helper()
		_, err := with(change).Canonical()
		var e *connection.Error
		if !errors.As(err, &e) || e.Field != field {
			t.Errorf("%s: %v, want an error on %s", what, err, field)
		}
		if err != nil && strings.Contains(err.Error(), "zzmark") {
			t.Errorf("%s: the message quotes the value", what)
		}
	}
	refuse("a name", "name", func(a *application.Application) { a.Name = "Bad Name" })
	refuse("a long description", "description", func(a *application.Application) { a.Description = strings.Repeat("d", 501) })
	for _, bad := range []string{"", "http://api.example.test", "https://zzmark@api.example.test", "https://api.example.test?zzmark", "https://10.1.2.3", "https://127.0.0.1", "https://169.254.169.254", "https://[::1]"} {
		refuse("base_url "+bad, "base_url", func(a *application.Application) { a.BaseURL = bad })
	}
	for _, field := range []string{"authorization_url", "token_url", "revocation_url"} {
		set := func(v string) func(*application.Application) {
			return func(a *application.Application) {
				*map[string]*string{"authorization_url": &a.AuthorizationURL, "token_url": &a.TokenURL, "revocation_url": &a.RevocationURL}[field] = v
			}
		}
		for _, bad := range []string{"http://auth.example.test/x", "https://auth.example.test/x#zzmark", "https://auth.example.test/x?zzmark", "https://zzmark:p@auth.example.test"} {
			refuse(field+" "+bad, field, set(bad))
		}
		if field != "revocation_url" {
			refuse("no "+field, field, set(""))
		}
		if field != "authorization_url" {
			for _, bad := range []string{"https://10.1.2.3/x", "https://127.0.0.1/x", "https://192.168.1.1/x"} {
				refuse("a private "+field, field, set(bad))
			}
		}
	}
	refuse("no client", "client_id", func(a *application.Application) { a.ClientID = "" })
	refuse("a long client", "client_id", func(a *application.Application) { a.ClientID = strings.Repeat("c", 513) })
	refuse("client_auth", "client_auth", func(a *application.Application) { a.ClientAuth = "none" })
	refuse("a repeated scope", "scopes[1]", func(a *application.Application) { a.Scopes = []string{"a", "a"} })

	params := func(p map[string]string) func(*application.Application) {
		return func(a *application.Application) { a.AuthorizationParams = p }
	}
	for _, name := range refused {
		for _, spelled := range []string{name, strings.ToUpper(name)} {
			refuse("parameter "+spelled, "authorization_params", params(map[string]string{spelled: "zzmark"}))
		}
	}
	for _, name := range []string{"", "1a", "A", "a-b", "a b", strings.Repeat("a", 65)} {
		refuse("a parameter named "+name, "authorization_params", params(map[string]string{name: "v"}))
	}
	for _, value := range []string{"", strings.Repeat("v", 256), "zzmark\n", "é"} {
		refuse("a parameter value", "authorization_params", params(map[string]string{"a": value}))
	}
	many := map[string]string{}
	for i := range 17 {
		many["p"+strconv.Itoa(i)] = "v"
	}
	refuse("seventeen parameters", "authorization_params", params(many))
	delete(many, "p0")
	many["a_b.c9"] = " ~ "
	delete(many, "p1")
	if _, err := with(params(many)).Canonical(); err != nil {
		t.Errorf("sixteen parameters at the bounds: %v", err)
	}
}

// T-1752: what voids the consents and what carries the secret again, member by member.
func TestApplicationChanges(t *testing.T) {
	for _, c := range []struct {
		what           string
		change         func(*application.Application)
		version, moved bool
	}{
		{"base_url", func(a *application.Application) { a.BaseURL += "2" }, true, false},
		{"authorization_url", func(a *application.Application) { a.AuthorizationURL += "2" }, true, false},
		{"token_url", func(a *application.Application) { a.TokenURL += "2" }, true, true},
		{"revocation_url", func(a *application.Application) { a.RevocationURL = "" }, true, true},
		{"client_id", func(a *application.Application) { a.ClientID = "client-2" }, true, true},
		{"scopes", func(a *application.Application) { a.Scopes = []string{"read"} }, true, false},
		{"scopes order", func(a *application.Application) { slices.Reverse(a.Scopes) }, false, false},
		{"client_auth", func(a *application.Application) { a.ClientAuth = "post" }, false, false},
		{"authorization_params", func(a *application.Application) { a.AuthorizationParams = nil }, false, false},
		{"description", func(a *application.Application) { a.Description = "d" }, false, false},
		{"enabled", func(a *application.Application) { a.Enabled = false }, false, false},
		{"nothing", func(*application.Application) {}, false, false},
	} {
		next := with(c.change)
		if got := valid().VersionChanged(next); got != c.version {
			t.Errorf("%s: VersionChanged = %v, want %v", c.what, got, c.version)
		}
		if got := valid().SecretMoved(next); got != c.moved {
			t.Errorf("%s: SecretMoved = %v, want %v", c.what, got, c.moved)
		}
	}
}
