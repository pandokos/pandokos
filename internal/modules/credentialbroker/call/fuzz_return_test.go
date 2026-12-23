package call

// The fuzz target of the query of a consent's return (sprint 15.3, section 5.6).

import (
	"net/url"
	"strings"
	"testing"
)

// For an accepted query: the state is given exactly once, code and error at most once, a code is 1 to 2048 printable
// bytes, and what is read is what a standard reader reads.
func FuzzParseReturn(f *testing.F) {
	for _, seed := range []string{"state=s&code=c", "state=s&error=access_denied&error_description=x", "state=s&state=t", "code=c",
		"state=s;code=c", "state=%zz", "st%61te=s&code=a+b", "state=s&code=%00", "state=s&code=&x", "&&=&state=" + strings.Repeat("A", 64)} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		q, ok := parseReturn(raw)
		if !ok {
			return
		}
		std, err := url.ParseQuery(raw)
		if err != nil || len(raw) > maxQuery {
			t.Fatalf("%q is accepted: %v", raw, err)
		}
		for _, m := range []struct {
			name, value string
			present     bool
		}{{"state", q.state, true}, {"code", q.code, q.hasCode}, {"error", q.problem, q.hasProblem}} {
			switch got := std[m.name]; {
			case !m.present && len(got) != 0:
				t.Fatalf("%q: %s is missed", raw, m.name)
			case m.present && (len(got) != 1 || got[0] != m.value):
				t.Fatalf("%q: %s is %q, a standard reader reads %q", raw, m.name, m.value, got)
			}
		}
		if q.hasCode && (q.code == "" || len(q.code) > maxCode || strings.ContainsFunc(q.code, func(r rune) bool { return r < 0x20 || r > 0x7e })) {
			t.Fatalf("%q: an unusable code is accepted", raw)
		}
	})
}
