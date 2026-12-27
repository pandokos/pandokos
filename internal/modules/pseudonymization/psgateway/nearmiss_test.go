package psgateway

// The near misses of an answer: listed and counted with the unknown tokens, and held back no more than a token.

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

func TestNearMissesReported(t *testing.T) {
	long := "<name 5 " + strings.Repeat("x", 120) + ">"
	for _, c := range []struct {
		name     string
		document bool
		text     string
		left     []string
	}{
		{"prose", false, "a <name_5> b <nome 5 Rossi> <NOME_5> <name_5> <COGNOME_9> <NOME 5>",
			[]string{"<name_5>", "<nome 5 Rossi>", "<COGNOME_9>", "<NOME 5>"}},
		{"escaped", false, `a \u003cnome 5 Rossi\u003e b <nome 5 Ross\u00ec>`,
			[]string{"<nome 5 Rossi>", `<nome 5 Ross\u00ec>`}},
		{"none", false, "<NOME_5> <h1> 3 < 4 > 2 <name@example.com> <nome 5 < x> <nome 5", nil},
		{"too long", false, long + " b", nil},
		{"document", true, `{"a":"<nome 5 Rossi>","b":["x <name_5>","` + long + `"]}`, []string{"<nome 5 Rossi>", "<name_5>"}},
	} {
		run := func(how string, parts ...string) {
			t.Helper()
			s := joinedSession()
			x := s.NewText(false)
			sent, got := "", ""
			for _, p := range parts {
				out, err := x.Feed(p)
				if err != nil {
					t.Fatal(err)
				}
				sent, got = sent+p, got+out
				// Only what can still be a token is held, or half an escape of one: nothing of a near miss.
				if !c.document {
					held := strings.ReplaceAll(sent, "<NOME_5>", "Zelmira")[len(got):]
					if held != "" && held[0] != '\\' && !token.Viable(held) {
						t.Fatalf("%s %s: %d bytes are held that can be no token", c.name, how, len(held))
					}
				}
			}
			got += x.End()
			if want := strings.ReplaceAll(c.text, "<NOME_5>", "Zelmira"); got != want {
				t.Fatalf("%s %s: %d bytes, %d wanted", c.name, how, len(got), len(want))
			}
			if r := s.Report(); !slices.Equal(r.NotRestored, c.left) || r.Unknown != len(c.left) {
				t.Fatalf("%s %s: %d unknown, %d listed, want %d", c.name, how, r.Unknown, len(r.NotRestored), len(c.left))
			}
		}
		run("whole", c.text)
		for i := 1; i < len(c.text); i++ {
			run("cut", c.text[:i], c.text[i:])
		}
		var each []string
		for i := range len(c.text) {
			each = append(each, c.text[i:i+1])
		}
		run("byte by byte", each...)

		s := joinedSession()
		s.NewText(false).Whole(c.text)
		if r := s.Report(); !slices.Equal(r.NotRestored, c.left) {
			t.Errorf("%s as a text that is there whole: %d listed", c.name, len(r.NotRestored))
		}
		s = joinedSession()
		s.NewText(true).Whole(c.text)
		if r := s.Report(); r.Unknown != 0 || len(r.NotRestored) != 0 {
			t.Errorf("%s: an echo of the request is counted", c.name)
		}
	}

	s := joinedSession()
	var text strings.Builder
	for i := range maxListed + 3 {
		text.WriteString("<name 5" + strings.Repeat("x", i) + "> ")
	}
	s.NewText(false).Whole(text.String())
	if r := s.Report(); r.Unknown != maxListed+3 || len(r.NotRestored) != maxListed {
		t.Errorf("%d unknown, %d listed", r.Unknown, len(r.NotRestored))
	}
}

// The tokens left that are remembered have a bound: those past it are still counted, each time.
func TestNearMissesRememberedHaveABound(t *testing.T) {
	s := joinedSession()
	var text strings.Builder
	for i := range maxTold + 100 {
		text.WriteString("<name" + strconv.Itoa(i+1) + "> ")
	}
	s.NewText(false).Whole(text.String())
	if r := s.Report(); r.Unknown != maxTold+100 || len(r.NotRestored) != maxListed || len(s.seen) != maxTold {
		t.Errorf("%d unknown, %d listed, %d remembered", r.Unknown, len(r.NotRestored), len(s.seen))
	}
	s.NewText(false).Whole("<name1> <name" + strconv.Itoa(maxTold+1) + "> <name" + strconv.Itoa(maxTold+1) + ">")
	if r := s.Report(); r.Unknown != maxTold+102 || len(s.seen) != maxTold {
		t.Errorf("again: %d unknown, %d remembered", r.Unknown, len(s.seen))
	}
}

func TestUnknownTokensRememberedHaveABound(t *testing.T) {
	s := joinedSession()
	var text strings.Builder
	for i := range maxTold + 100 {
		text.WriteString("<NAME_" + strconv.Itoa(i+1000) + "> ")
	}
	s.NewText(false).Whole(text.String())
	if r := s.Report(); r.Unknown != maxTold+100 || len(s.seen) != maxTold {
		t.Errorf("%d unknown, %d remembered", r.Unknown, len(s.seen))
	}
}

// The tokens restored that are told apart have a bound. Past it each is counted when it is written, and only the words
// of it are kept for the audit, which are those the call issued.
func TestRestoredTokensRememberedHaveABound(t *testing.T) {
	const bound, more = 10_000, 3_000
	s := newSession(map[scope.Ref]scope.Shown{{Kind: canon.Name, Number: 1}: {Text: "Mario"}, {Kind: canon.Name, Number: 2}: {Text: "Rossi"}})
	write := func(from, to int) {
		var text strings.Builder
		for i := from; i <= to; i++ {
			text.WriteString("<PERSON_" + strconv.Itoa(i) + ":NAME_1 SURNAME_2> ")
		}
		s.NewText(false).Whole(text.String())
	}
	write(1, bound)
	write(1, bound)
	if r := s.Report(); r.Restored != bound || len(s.written) != bound {
		t.Fatalf("%d restored, %d for the audit", r.Restored, len(s.written))
	}
	write(bound+1, bound+more)
	write(bound+1, bound+more)
	if r := s.Report(); r.Restored != bound+2*more || len(s.seen) != bound+2 || len(s.written) != bound+2 {
		t.Errorf("%d restored, %d remembered, %d for the audit", r.Restored, len(s.seen), len(s.written))
	}
	if words := s.written[min(bound, len(s.written)-1):]; !slices.Equal(words, []string{"<NAME_1>", "<SURNAME_2>"}) {
		t.Errorf("past the bound the audit is given %q...", words[:min(3, len(words))])
	}
}
