package connection_test

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
)

// T-1649: the secrets of each scheme: length bounds, control characters, CR and LF, bytes outside 0x20 to 0x7E
// for the header schemes, UTF-8 for basic, spaces at the ends; a message never holds the value.
func TestCheckSecret(t *testing.T) {
	// The planted value is made at run time; every refused secret holds it.
	mark := "planted-" + strings.Repeat("Q", 12) + "-value"
	headers := []connection.Scheme{{Type: connection.SchemeAPIKeyHeader, HeaderName: "x-api-key"}, {Type: connection.SchemeBearer}}
	basic := connection.Scheme{Type: connection.SchemeBasic, Username: "alice"}
	all := append([]connection.Scheme{basic}, headers...)

	check := func(s connection.Scheme, v string, want bool, what string) {
		t.Helper()
		err := s.CheckSecret(secret.New(v))
		if (err == nil) != want {
			t.Errorf("%s, %s: accepted %v (%v), want %v", s.Type, what, err == nil, err, want)
		}
		if err != nil {
			if fieldOf(err) != "secret" {
				t.Errorf("%s, %s: the error %v does not name secret", s.Type, what, err)
			}
			if strings.Contains(err.Error(), mark) || (len(v) > 3 && strings.Contains(err.Error(), v)) {
				t.Errorf("%s, %s: the message holds the value", s.Type, what)
			}
		}
	}
	for _, s := range all {
		check(s, "a", true, "one byte")
		check(s, strings.Repeat("a", 8192), true, "8192 bytes")
		check(s, "a b c", true, "spaces inside")
		check(s, "", false, "empty")
		check(s, strings.Repeat("a", 8193), false, "8193 bytes")
		for _, bad := range []string{"\r", "\n", "\r\n", "\x00", "\t", "\x07", "\x1f", "\x7f"} {
			check(s, mark+bad+"tail", false, "a control character")
			check(s, mark+bad, false, "a control character at the end")
		}
	}
	for _, s := range headers {
		check(s, " "+mark, false, "a space at the start")
		check(s, mark+" ", false, "a space at the end")
		check(s, mark+"é", false, "a byte above 0x7E")
		check(s, mark+"\x80", false, "a byte above 0x7E")
		check(s, "!~}{|`_^]["+mark, true, "printable ASCII")
		check(s, "Token "+mark, true, "a word before the value")
	}
	check(basic, "pässword-"+mark, true, "UTF-8")
	check(basic, " "+mark+" ", true, "spaces at the ends of a password")
	check(basic, mark+"\xff\xfe", false, "not UTF-8")
	check(basic, mark+"\u0085", false, "a control character of Unicode")
}
