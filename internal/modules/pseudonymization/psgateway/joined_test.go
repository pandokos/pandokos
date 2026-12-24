package psgateway

// The restorer and name words that a model writes in one pair of brackets without their person.

import (
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

func joinedSession() *Session {
	return newSession(map[scope.Ref]scope.Shown{
		scope.RefOf(token.Word{Label: "NOME", Number: 5}):    {Text: "Zelmira"},
		scope.RefOf(token.Word{Label: "COGNOME", Number: 6}): {Text: "Quantobelli"},
	})
}

// Whole, cut at every byte and a byte at a time, in prose, in a document and in the arguments of a tool.
func TestJoinedNameWords(t *testing.T) {
	for _, c := range []struct {
		name      string
		arguments bool
		text      string
		want      string
		left      []string
	}{
		{"prose", false, `a <NOME_5 COGNOME_6> b < NOME_5 COGNOME_6 > c \u003cNOME_5 COGNOME_6\u003e d <NOME_5 COGNOME_9> <NOME_5 TELEFONO_2>`,
			"a Zelmira Quantobelli b Zelmira Quantobelli c Zelmira Quantobelli d <NOME_5 COGNOME_9> <NOME_5 TELEFONO_2>",
			[]string{"<NOME_5 COGNOME_9>", "<NOME_5 TELEFONO_2>"}},
		{"document", false, `{"a":"<NOME_5 COGNOME_6>","b":["< NOME_5 COGNOME_6 >","<NOME_5 COGNOME_9>"]}`,
			`{"a":"Zelmira Quantobelli","b":["Zelmira Quantobelli","<NOME_5 COGNOME_9>"]}`, []string{"<NOME_5 COGNOME_9>"}},
		{"arguments", true, `{"a":"<NOME_5 COGNOME_6>","b":"NOME_5 COGNOME_6","c":"<NOME_5 COGNOME_9>"}`,
			`{"a":"Zelmira Quantobelli","b":"Zelmira Quantobelli","c":"<NOME_5 COGNOME_9>"}`, []string{"<NOME_5 COGNOME_9>"}},
	} {
		run := func(how string, restore func(x *Text) (string, error)) {
			t.Helper()
			s := joinedSession()
			got, err := restore(s.NewText(c.arguments, false))
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Fatalf("%s %s: %d bytes, %d wanted", c.name, how, len(got), len(c.want))
			}
			if r := s.Report(); !slices.Equal(r.NotRestored, c.left) || r.Unknown != len(c.left) || r.Incomplete != 0 {
				t.Fatalf("%s %s: %d unknown, %d listed", c.name, how, r.Unknown, len(r.NotRestored))
			}
		}
		pieces := func(parts ...string) func(*Text) (string, error) {
			return func(x *Text) (out string, err error) {
				for _, p := range parts {
					more, err := x.Feed(p)
					if err != nil {
						return "", err
					}
					out += more
				}
				return out + x.End(), nil
			}
		}
		run("whole", func(x *Text) (string, error) { return x.Whole(c.text), nil })
		for i := 1; i < len(c.text); i++ {
			run("cut", pieces(c.text[:i], c.text[i:]))
		}
		var each []string
		for i := range len(c.text) {
			each = append(each, c.text[i:i+1])
		}
		run("byte by byte", pieces(each...))
	}
}
