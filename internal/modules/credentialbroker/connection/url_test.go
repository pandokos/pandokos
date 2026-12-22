package connection_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
)

// The check of the database, which the canonical form always passes (plan C2).
var databaseBaseURL = regexp.MustCompile(`^https?://[a-z0-9._:\[\]-]+(/[A-Za-z0-9._~-]+)*$`)

// T-1646: the table of section 5.4 (accepted forms and their canonical form, each refusal); the canonical form is
// idempotent and no error quotes the input.
func TestCanonicalBaseURL(t *testing.T) {
	long := "https://api.example.test/" + strings.Repeat("a", 2048-len("https://api.example.test/"))
	accepted := []struct {
		in, want string
		private  bool
	}{
		{"https://api.example.test", "https://api.example.test", false},
		{"HTTPS://API.Example.TEST", "https://api.example.test", false},
		{"https://api.example.test/", "https://api.example.test", false},
		{"https://api.example.test/v1/", "https://api.example.test/v1", false},
		{"https://api.example.test/V1/Items", "https://api.example.test/V1/Items", false},
		{"https://api.example.test:8443/a.b_c~d-e", "https://api.example.test:8443/a.b_c~d-e", false},
		{"https://192.0.2.10/v1", "https://192.0.2.10/v1", false},
		{"https://[2001:db8::1]:8443", "https://[2001:db8::1]:8443", false},
		{"https://xn--bcher-kva.example", "https://xn--bcher-kva.example", false},
		{"https://api.example.test/...", "https://api.example.test/...", false},
		{"http://inner.example.test:8080/x", "http://inner.example.test:8080/x", true},
		{"https://inner.example.test", "https://inner.example.test", true},
		{long, long, false},
	}
	for _, c := range accepted {
		got, err := connection.CanonicalBaseURL(c.in, c.private)
		if err != nil || got != c.want {
			t.Errorf("CanonicalBaseURL(%.80q, %v) = %.80q, %v; want %.80q", c.in, c.private, got, err, c.want)
			continue
		}
		if again, err := connection.CanonicalBaseURL(got, c.private); err != nil || again != got {
			t.Errorf("the canonical form %.80q is not a fixed point: %.80q, %v", got, again, err)
		}
		if !databaseBaseURL.MatchString(got) {
			t.Errorf("the canonical form %.80q fails the check of the database", got)
		}
	}

	// A marker that no error may quote.
	const mark = "zzmarkzz"
	refused := []struct {
		name, in string
		private  bool
	}{
		{"empty", "", false},
		{"no scheme", mark + ".example.test", false},
		{"another scheme", "ftp://" + mark + ".example.test", false},
		{"http that is not private", "http://" + mark + ".example.test", false},
		{"an empty host", "https:///" + mark, false},
		{"only a scheme", "https://", false},
		{"user information", "https://" + mark + ":pw@host.example.test", false},
		{"a user alone", "https://" + mark + "@host.example.test", false},
		{"a query", "https://host.example.test/a?q=" + mark, false},
		{"an empty query", "https://host.example.test/" + mark + "?", false},
		{"a fragment", "https://host.example.test/a#" + mark, false},
		{"a dot segment", "https://host.example.test/" + mark + "/./b", false},
		{"a dot dot segment", "https://host.example.test/" + mark + "/../b", false},
		{"a final dot dot", "https://host.example.test/" + mark + "/..", false},
		{"percent encoding", "https://host.example.test/" + mark + "%2Fb", false},
		{"percent encoded dots", "https://host.example.test/%2e%2e/" + mark, false},
		{"a space in the path", "https://host.example.test/" + mark + " b", false},
		{"a semicolon in the path", "https://host.example.test/" + mark + ";b", false},
		{"a backslash", `https://host.example.test\` + mark, false},
		{"a control character", "https://host.example.test/" + mark + "\n", false},
		{"not ASCII in the host", "https://bücher-" + mark + ".example", false},
		{"not ASCII in the path", "https://host.example.test/é" + mark, false},
		{"too long", long + "a", false},
	}
	for _, c := range refused {
		got, err := connection.CanonicalBaseURL(c.in, c.private)
		if err == nil {
			t.Errorf("%s: %.80q was accepted as %.80q", c.name, c.in, got)
			continue
		}
		if f := fieldOf(err); f != "base_url" && f != "private" {
			t.Errorf("%s: the error %v does not name base_url", c.name, err)
		}
		if strings.Contains(err.Error(), mark) || (c.in != "" && strings.Contains(err.Error(), c.in)) {
			t.Errorf("%s: the error quotes the input: %v", c.name, err)
		}
	}
}
